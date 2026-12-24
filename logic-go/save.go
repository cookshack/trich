package logic

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	saveTempPrefix = ".trich-save-"
	// Linux O_PATH (not exported by the syscall package). Used only to stat
	// and identify symlinks without following them or requiring read access.
	saveO_PATH       = 0x200000
	saveSymlinkLimit = 40
	saveBinaryMax    = 64 << 10
	saveBinarySample = 8192
)

var (
	errSaveBinary      = errors.New("save target is a binary file")
	errSaveEscapes     = errors.New("invalid save path")
	errSaveSymlinkSwap = errors.New("save target changed to a symlink")
	errSaveNotRegular  = errors.New("save target is not a regular file")
	errSaveFailed      = errors.New("save failed")
)

// saveFaultHook is an unexported deterministic test hook called at points in
// the save transaction. Production callers pass nil. A non-nil error aborts
// the save before rename (temp cleanup and original preservation still run).
type saveFaultHook func(step string) error

type saveResolvedTarget struct {
	parentFD int
	name     string
	existing bool
	perm     os.FileMode
	uid      uint32
	gid      uint32
	size     int64
	oldText  string
	hadOld   bool
}

func statSaveAtNoFollow(dirFD int, name string) (syscall.Stat_t, error) {
	var st syscall.Stat_t
	fd, err := syscall.Openat(dirFD, name, saveO_PATH|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return st, err
	}
	err = syscall.Fstat(fd, &st)
	_ = syscall.Close(fd)
	return st, err
}

func readlinkSaveAt(dirFD int, name string) (string, error) {
	buf := make([]byte, 4097)
	n, err := syscall.Readlink(fmt.Sprintf("/proc/self/fd/%d/%s", dirFD, name), buf)
	if err != nil {
		return "", err
	}
	if n >= len(buf) {
		return "", syscall.ENAMETOOLONG
	}
	return string(buf[:n]), nil
}

// resolveFollowPathAllowMissing resolves every existing symlink component of
// an absolute path using normal OS semantics and returns the resolved target
// path (missing trailing components are appended lexically). Symlink loops
// return ELOOP.
func resolveFollowPathAllowMissing(abs string) (string, error) {
	if abs == "" || servicePathHasControl(abs) {
		return "", errSaveEscapes
	}
	if filepath.IsAbs(abs) == false {
		return "", errSaveEscapes
	}
	queue := splitAbsPathSegments(filepath.Clean(abs))
	cur := "/"
	links := 0
	for len(queue) > 0 {
		seg := queue[0]
		queue = queue[1:]
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, seg)
		fi, err := os.Lstat(next)
		if err != nil {
			if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
				rest := append([]string{next}, queue...)
				return filepath.Clean(filepath.Join(rest...)), nil
			}
			if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
				// Preserve the OS-style denial for the missing/unreadable tail.
				return next, nil
			}
			return "", err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			links++
			if links > saveSymlinkLimit {
				return "", syscall.ELOOP
			}
			target, lerr := os.Readlink(next)
			if lerr != nil {
				return "", lerr
			}
			var targetSegs []string
			if filepath.IsAbs(target) {
				cur = "/"
				targetSegs = splitAbsPathSegments(filepath.Clean(target))
			} else {
				targetSegs = splitAbsPathSegments(filepath.Clean(target))
			}
			queue = append(targetSegs, queue...)
			continue
		}
		cur = next
	}
	return filepath.Clean(cur), nil
}

// resolveSaveTarget resolves the save target with normal OS symlink semantics
// (absolute paths, `..`, and symlinks outside the launch cwd are followed). Missing
// intermediate directories are created as the historical core save path did
// (0777 subject to umask). The final component is re-opened without following
// a symlink so a swap race is detected rather than written through.
func resolveSaveTarget(root, rel string) (*saveResolvedTarget, error) {
	base := root
	if base == "" {
		base = "."
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	baseAbs = filepath.Clean(baseAbs)
	abs := resolveWorkPath(baseAbs, rel)
	resolved, err := resolveFollowPathAllowMissing(abs)
	if err != nil {
		return nil, err
	}
	if resolved == "/" || resolved == baseAbs {
		return nil, syscall.EISDIR
	}
	parentAbs := filepath.Dir(resolved)
	baseName := filepath.Base(resolved)
	if baseName == "." || baseName == ".." || baseName == "/" || baseName == "" {
		return nil, syscall.EISDIR
	}
	if err := os.MkdirAll(parentAbs, 0777); err != nil {
		return nil, err
	}
	parentFD, err := syscall.Open(parentAbs, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	st, serr := statSaveAtNoFollow(parentFD, baseName)
	if serr != nil {
		if errors.Is(serr, syscall.ENOENT) {
			return &saveResolvedTarget{parentFD: parentFD, name: baseName, existing: false}, nil
		}
		_ = syscall.Close(parentFD)
		return nil, serr
	}
	if st.Mode&syscall.S_IFMT == syscall.S_IFLNK {
		_ = syscall.Close(parentFD)
		return nil, errSaveSymlinkSwap
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(parentFD)
		if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
			return nil, syscall.EISDIR
		}
		return nil, errSaveNotRegular
	}
	return &saveResolvedTarget{
		parentFD: parentFD,
		name:     baseName,
		existing: true,
		perm:     os.FileMode(st.Mode & 0777),
		uid:      st.Uid,
		gid:      st.Gid,
		size:     st.Size,
	}, nil
}

func prepareSaveTarget(t *saveResolvedTarget, rel, text string) error {
	if binaryFileExt(rel) || binaryFileExt(t.name) || binaryTextAt("", t.name, text) {
		return errSaveBinary
	}
	if !t.existing {
		return nil
	}
	fd, err := syscall.Openat(t.parentFD, t.name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err == nil {
		var st syscall.Stat_t
		if ferr := syscall.Fstat(fd, &st); ferr != nil {
			_ = syscall.Close(fd)
			return ferr
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
			_ = syscall.Close(fd)
			return errSaveNotRegular
		}
		if st.Size > saveBinaryMax {
			buf := make([]byte, saveBinarySample)
			n, _ := syscall.Pread(fd, buf, 0)
			if n > 0 && bytes.IndexByte(buf[:n], 0) >= 0 {
				_ = syscall.Close(fd)
				return errSaveBinary
			}
		}
		f := os.NewFile(uintptr(fd), t.name)
		data, rerr := io.ReadAll(f)
		_ = f.Close()
		if rerr == nil {
			t.oldText = string(data)
			t.hadOld = true
		}
	} else if errors.Is(err, syscall.ENOENT) {
		t.existing = false
		t.size = 0
		return nil
	} else if errors.Is(err, syscall.ELOOP) {
		return errSaveSymlinkSwap
	} else if !errors.Is(err, syscall.EACCES) && !errors.Is(err, syscall.EPERM) {
		return err
	}
	// Verify the existing target is writable (do not truncate or follow a
	// swapped symlink), preserving the old save permission semantics now that
	// the replacement itself is a directory-entry rename.
	wfd, werr := syscall.Openat(t.parentFD, t.name, syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if werr != nil {
		if errors.Is(werr, syscall.ELOOP) {
			return errSaveSymlinkSwap
		}
		return werr
	}
	var wst syscall.Stat_t
	ferr := syscall.Fstat(wfd, &wst)
	_ = syscall.Close(wfd)
	if ferr != nil {
		return ferr
	}
	if wst.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return errSaveNotRegular
	}
	return nil
}

func createSaveTemp(parentFD int) (string, int, error) {
	var rnd [8]byte
	for i := 0; i < 32; i++ {
		if _, err := rand.Read(rnd[:]); err != nil {
			return "", -1, err
		}
		name := saveTempPrefix + hex.EncodeToString(rnd[:])
		fd, err := syscall.Openat(parentFD, name,
			syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
		if err == nil {
			return name, fd, nil
		}
		if !errors.Is(err, syscall.EEXIST) {
			return "", -1, err
		}
	}
	return "", -1, syscall.EEXIST
}

func writeAllSaveFD(fd int, data []byte) error {
	for len(data) > 0 {
		n, err := syscall.Write(fd, data)
		if n > 0 {
			data = data[n:]
		}
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func recheckSaveTarget(parentFD int, name string) error {
	st, err := statSaveAtNoFollow(parentFD, name)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil
		}
		return err
	}
	switch st.Mode & syscall.S_IFMT {
	case syscall.S_IFLNK:
		return errSaveSymlinkSwap
	case syscall.S_IFREG:
		return nil
	case syscall.S_IFDIR:
		return syscall.EISDIR
	default:
		return errSaveNotRegular
	}
}

func normalizeSaveError(err error) error {
	if err == nil {
		return nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno
	}
	switch {
	case errors.Is(err, errSaveBinary):
		return errSaveBinary
	case errors.Is(err, errSaveEscapes):
		return errSaveEscapes
	case errors.Is(err, errSaveSymlinkSwap):
		return errSaveSymlinkSwap
	case errors.Is(err, errSaveNotRegular):
		return errSaveNotRegular
	}
	return errSaveFailed
}

// writeSaveFileAtomicHook is the single regular-buffer save writer. It
// resolves the target through workspace-rooted openat walks (O_NOFOLLOW),
// rejects escaping/binary/non-regular targets, writes a same-directory temp
// file with mode/ownership preservation, fsyncs it, rechecks for a symlink
// swap, and atomically renames it into place. Any failure before rename
// leaves the original file intact and removes the temp file. It returns the
// target's prior text/hadOld for core save diffs.
func writeSaveFileAtomicHook(root, rel, text string, hook saveFaultHook) (string, bool, error) {
	if !pathAttemptOK(rel) {
		return "", false, errSaveEscapes
	}
	t, err := resolveSaveTarget(root, rel)
	if err != nil {
		return "", false, normalizeSaveError(err)
	}
	parentFD := t.parentFD
	defer func() { _ = syscall.Close(parentFD) }()
	if hook != nil {
		if herr := hook("resolved"); herr != nil {
			return "", false, normalizeSaveError(herr)
		}
	}
	if err := prepareSaveTarget(t, rel, text); err != nil {
		return "", false, normalizeSaveError(err)
	}
	mode := uint32(0644)
	if t.existing {
		mode = uint32(t.perm)
	}
	tmpName, tmpFD, err := createSaveTemp(parentFD)
	if err != nil {
		return "", false, normalizeSaveError(err)
	}
	committed := false
	defer func() {
		if tmpFD >= 0 {
			_ = syscall.Close(tmpFD)
		}
		if !committed && tmpName != "" {
			_ = syscall.Unlinkat(parentFD, tmpName)
		}
	}()
	if t.existing && (t.uid != uint32(os.Geteuid()) || t.gid != uint32(os.Getegid())) {
		if cerr := syscall.Fchown(tmpFD, int(t.uid), int(t.gid)); cerr != nil &&
			!errors.Is(cerr, syscall.EPERM) && !errors.Is(cerr, syscall.EINVAL) {
			return "", false, normalizeSaveError(cerr)
		}
	}
	if cerr := syscall.Fchmod(tmpFD, mode); cerr != nil {
		return "", false, normalizeSaveError(cerr)
	}
	if hook != nil {
		if herr := hook("before-write"); herr != nil {
			return "", false, normalizeSaveError(herr)
		}
	}
	if werr := writeAllSaveFD(tmpFD, []byte(text)); werr != nil {
		return "", false, normalizeSaveError(werr)
	}
	if hook != nil {
		if herr := hook("after-write"); herr != nil {
			return "", false, normalizeSaveError(herr)
		}
		if herr := hook("before-sync"); herr != nil {
			return "", false, normalizeSaveError(herr)
		}
	}
	if serr := syscall.Fsync(tmpFD); serr != nil {
		return "", false, normalizeSaveError(serr)
	}
	if cerr := syscall.Close(tmpFD); cerr != nil {
		tmpFD = -1
		return "", false, normalizeSaveError(cerr)
	}
	tmpFD = -1
	if hook != nil {
		if herr := hook("before-rename"); herr != nil {
			return "", false, normalizeSaveError(herr)
		}
	}
	if rerr := recheckSaveTarget(parentFD, t.name); rerr != nil {
		return "", false, normalizeSaveError(rerr)
	}
	if rerr := syscall.Renameat(parentFD, tmpName, parentFD, t.name); rerr != nil {
		return "", false, normalizeSaveError(rerr)
	}
	committed = true
	tmpName = ""
	// Make the rename durable when the filesystem supports directory fsync.
	// The rename already committed, so a directory-sync failure must not turn a
	// successful save into a reported failure that leaves the buffer dirty.
	_ = syscall.Fsync(parentFD)
	return t.oldText, t.hadOld, nil
}

func writeSaveFileAtomic(root, rel, text string) (string, bool, error) {
	return writeSaveFileAtomicHook(root, rel, text, nil)
}
