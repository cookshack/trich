package logic

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Descriptor-based filesystem helpers for the service file operations.
//
// A confinedRoot (the name is retained for compatibility) opens a base
// directory (the launch cwd) and walks user-supplied paths with openat,
// resolving absolute paths, `..` and symlinks with normal OS semantics.
// Access is controlled by OS permissions, filesystem mounts and container
// mount selection (D25), not by an app-level workspace allow-list. Mutating
// operations still use directory descriptors (openat/mkdirat/renameat/
// unlinkat/renameat2) and O_NOFOLLOW for final names so atomics, no-partial-copy
// and symlink-swap checks remain intact.
//
// Linux hardlinks are not distinguishable from ordinary files by path
// operations. Service operations never create hardlinks, delete only the named
// link, and save/save-as replace the target name atomically rather than writing
// through it.

const (
	fsOpath       = 0x200000 // Linux O_PATH
	fsAtRemoveDir = 0x200    // Linux AT_REMOVEDIR
	fsRenameNoRep = 0x1      // Linux RENAME_NOREPLACE
	fsAtSymNoFoll = 0x100    // Linux AT_SYMLINK_NOFOLLOW
)

var (
	errConfineEscape = errors.New("path escapes workspace")
	errConfineLoop   = errors.New("too many symlinks")
	errConfinePath   = errors.New("invalid path")
)

type confinedRoot struct {
	fd       int
	baseAbs  string
	rootReal string
	dev      uint64
	ino      uint64
}

func openConfinedRoot(workRoot string) (*confinedRoot, error) {
	base := workRoot
	if base == "" {
		base = "."
	}
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	baseAbs = filepath.Clean(baseAbs)
	rootReal := baseAbs
	if resolved, rerr := filepath.EvalSymlinks(baseAbs); rerr == nil {
		rootReal = filepath.Clean(resolved)
	}
	fd, err := syscall.Open(rootReal, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		_ = syscall.Close(fd)
		return nil, syscall.ENOTDIR
	}
	return &confinedRoot{
		fd: fd, baseAbs: baseAbs, rootReal: rootReal,
		dev: uint64(st.Dev), ino: uint64(st.Ino),
	}, nil
}

func (r *confinedRoot) Close() {
	if r != nil && r.fd >= 0 {
		_ = syscall.Close(r.fd)
		r.fd = -1
	}
}

func fstatFd(fd int) (syscall.Stat_t, error) {
	var st syscall.Stat_t
	err := syscall.Fstat(fd, &st)
	return st, err
}

// fstatatNoFollow statts one name relative to dirfd without following a final
// symlink, matching openat(O_PATH|O_NOFOLLOW)+fstat in one syscall. The buffer
// is caller-owned and reused across a directory scan to avoid per-entry
// allocations in the large-Dir listing hot path.
func fstatatNoFollow(dirfd int, name string, st *syscall.Stat_t, buf *[256]byte) error {
	if len(name) >= len(buf) {
		return syscall.ENAMETOOLONG
	}
	copy(buf[:], name)
	buf[len(name)] = 0
	_, _, errno := syscall.Syscall6(syscall.SYS_NEWFSTATAT,
		uintptr(dirfd), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(st)), uintptr(fsAtSymNoFoll), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func readlinkAt(dirfd int, name string) (string, error) {
	namep, err := syscall.BytePtrFromString(name)
	if err != nil {
		return "", err
	}
	buf := make([]byte, 4096)
	for {
		n, _, errno := syscall.Syscall6(syscall.SYS_READLINKAT,
			uintptr(dirfd), uintptr(unsafe.Pointer(namep)),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
		if errno == syscall.ERANGE && len(buf) < 1<<20 {
			buf = make([]byte, len(buf)*2)
			continue
		}
		if errno != 0 {
			return "", errno
		}
		return string(buf[:n]), nil
	}
}

func unlinkAt(dirfd int, name string, flags int) error {
	namep, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(syscall.SYS_UNLINKAT,
		uintptr(dirfd), uintptr(unsafe.Pointer(namep)), uintptr(flags), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func renameat2Trap() uintptr {
	switch runtime.GOARCH {
	case "arm64", "riscv64", "loong64":
		return 276
	case "386":
		return 353
	default:
		return 316 // linux/amd64
	}
}

func renameNoReplaceAt(oldDir int, oldName string, newDir int, newName string) error {
	oldp, err := syscall.BytePtrFromString(oldName)
	if err != nil {
		return err
	}
	newp, err := syscall.BytePtrFromString(newName)
	if err != nil {
		return err
	}
	_, _, errno := syscall.Syscall6(renameat2Trap(),
		uintptr(oldDir), uintptr(unsafe.Pointer(oldp)),
		uintptr(newDir), uintptr(unsafe.Pointer(newp)),
		uintptr(fsRenameNoRep), 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func splitRelTokens(p string) []string {
	slash := filepath.ToSlash(p)
	if slash == "" || slash == "." {
		return nil
	}
	return strings.Split(slash, "/")
}

func validateRootRel(rel string) (string, error) {
	if rel == "" {
		return ".", nil
	}
	if servicePathHasControl(rel) {
		return "", errConfinePath
	}
	if len(rel) >= 2 && isAlphaASCII(rel[0]) && rel[1] == ':' {
		return "", errConfinePath
	}
	clean := path.Clean(filepath.ToSlash(rel))
	if clean == "" {
		clean = "."
	}
	return clean, nil
}

// resolveAbs maps a service path attempt onto the absolute OS path. Absolute
// paths are used directly; relative paths (including `..`) resolve under the
// base directory with normal OS symlink semantics.
func (r *confinedRoot) resolveAbs(rel string) (string, error) {
	norm, err := validateRootRel(rel)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(norm) {
		return filepath.Clean(norm), nil
	}
	if norm == "." || norm == "" {
		return r.baseAbs, nil
	}
	return filepath.Clean(filepath.Join(r.baseAbs, filepath.FromSlash(norm))), nil
}

func (r *confinedRoot) openRootDup() (int, error) {
	return syscall.Openat(r.fd, ".", syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
}

// openDirPath opens an absolute or base-relative directory using normal OS
// resolution (following symlinks, permissions and mounts).
func (r *confinedRoot) openDirPath(dirRel string) (int, string, error) {
	abs, err := r.resolveAbs(dirRel)
	if err != nil {
		return -1, "", err
	}
	fd, oerr := syscall.Open(abs, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if oerr != nil {
		return -1, "", oerr
	}
	return fd, abs, nil
}

// openParent resolves the parent directory of rel using normal OS semantics
// and returns the parent directory fd plus the final base name.
func (r *confinedRoot) openParent(rel string) (int, string, string, error) {
	norm, err := validateRootRel(rel)
	if err != nil {
		return -1, "", "", err
	}
	if norm == "." || norm == "/" {
		return -1, "", "", errConfinePath
	}
	abs, err := r.resolveAbs(norm)
	if err != nil {
		return -1, "", "", err
	}
	if abs == "/" || abs == r.baseAbs || abs == r.rootReal {
		return -1, "", "", errConfinePath
	}
	parent := filepath.Dir(abs)
	base := filepath.Base(abs)
	if base == "." || base == ".." || base == "/" || base == "" || strings.ContainsAny(base, "/") {
		return -1, "", "", errConfinePath
	}
	fd, canon, derr := r.openDirPath(parent)
	if derr != nil {
		return -1, "", "", derr
	}
	return fd, base, canon, nil
}

func (r *confinedRoot) readSymlinkAt(parentFd int, base string) (string, bool) {
	st, exists, err := r.statAtNoFollow(parentFd, base)
	if err != nil || exists == false || st.Mode&syscall.S_IFMT != syscall.S_IFLNK {
		return "", false
	}
	target, lerr := readlinkAt(parentFd, base)
	if lerr != nil {
		return "", false
	}
	return target, true
}

// openPathFollow opens rel using normal OS symlink resolution. Final opens
// keep O_NOFOLLOW so a last-moment swap to a symlink fails cleanly.
func (r *confinedRoot) openPathFollow(rel string, flags int, mode uint32) (int, string, error) {
	abs, err := r.resolveAbs(rel)
	if err != nil {
		return -1, "", err
	}
	current := abs
	for links := 0; links <= 40; links++ {
		if current == "/" {
			fd, oerr := syscall.Open(current, flags, mode)
			return fd, current, oerr
		}
		fi, lerr := os.Lstat(current)
		if lerr != nil {
			return -1, "", lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			target, rerr := os.Readlink(current)
			if rerr != nil {
				return -1, "", rerr
			}
			if filepath.IsAbs(target) {
				current = filepath.Clean(target)
			} else {
				current = filepath.Clean(filepath.Join(filepath.Dir(current), target))
			}
			continue
		}
		parent := filepath.Dir(current)
		base := filepath.Base(current)
		if parent == current {
			fd, oerr := syscall.Open(current, flags, mode)
			return fd, current, oerr
		}
		parentFd, _, derr := r.openDirPath(parent)
		if derr != nil {
			return -1, "", derr
		}
		fd, oerr := syscall.Openat(parentFd, base, flags|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, mode)
		_ = syscall.Close(parentFd)
		if oerr == syscall.ELOOP {
			// The final name became a symlink between lstat and openat.
			// Retry the normal resolution loop rather than escaping.
			continue
		}
		return fd, current, oerr
	}
	return -1, "", errConfineLoop
}

// statPathFollow stats rel using normal OS symlink resolution.
func (r *confinedRoot) statPathFollow(rel string) (syscall.Stat_t, error) {
	abs, err := r.resolveAbs(rel)
	if err != nil {
		return syscall.Stat_t{}, err
	}
	current := abs
	for links := 0; links <= 40; links++ {
		var st syscall.Stat_t
		if serr := syscall.Lstat(current, &st); serr != nil {
			return syscall.Stat_t{}, serr
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFLNK {
			return st, nil
		}
		target, lerr := os.Readlink(current)
		if lerr != nil {
			return syscall.Stat_t{}, lerr
		}
		if filepath.IsAbs(target) {
			current = filepath.Clean(target)
		} else {
			current = filepath.Clean(filepath.Join(filepath.Dir(current), target))
		}
	}
	return syscall.Stat_t{}, errConfineLoop
}

func (r *confinedRoot) statAtNoFollow(parentFd int, base string) (syscall.Stat_t, bool, error) {
	fd, err := syscall.Openat(parentFd, base, fsOpath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return syscall.Stat_t{}, false, nil
		}
		return syscall.Stat_t{}, false, err
	}
	st, serr := fstatFd(fd)
	_ = syscall.Close(fd)
	if serr != nil {
		return syscall.Stat_t{}, false, serr
	}
	return st, true, nil
}

// openDirNoFollow opens rel as a directory using normal OS symlink resolution
// (the legacy name is retained for callers).
func (r *confinedRoot) openDirNoFollow(rel string) (int, string, error) {
	norm, err := validateRootRel(rel)
	if err != nil {
		return -1, "", err
	}
	if norm == "." {
		fd, derr := r.openRootDup()
		return fd, r.baseAbs, derr
	}
	return r.openPathFollow(norm, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
}

func readDirNamesFd(fd int) ([]string, error) {
	return readDirNamesFdLimit(fd, -1)
}

// readDirNamesFdLimit reads at most limit entry names from a duplicated fd.
// The limited read lets the service loop detect an oversized directory after
// reading only entryBudget+1 names instead of draining/sorting the whole
// listing just to decide to run the full read on the async worker.
func readDirNamesFdLimit(fd int, limit int) ([]string, error) {
	dup, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), "dir")
	names, rerr := f.Readdirnames(limit)
	_ = f.Close()
	if rerr != nil && rerr != io.EOF {
		return nil, rerr
	}
	return names, nil
}

func readDirFd(fd int) ([]os.DirEntry, error) {
	dup, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), "dir")
	entries, rerr := f.ReadDir(-1)
	_ = f.Close()
	if rerr != nil {
		return nil, rerr
	}
	return entries, nil
}

func (r *confinedRoot) readDirFollow(rel string) ([]os.DirEntry, error) {
	fd, _, err := r.openPathFollow(rel, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(fd)
	st, serr := fstatFd(fd)
	if serr != nil {
		return nil, serr
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, syscall.ENOTDIR
	}
	return readDirFd(fd)
}

func (r *confinedRoot) statDirEntriesFromFd(rel string, dirFd int) ([]dirEntry, error) {
	entries, _, err := r.statDirEntriesFromFdBudget(rel, dirFd, 0, 0)
	return entries, err
}

// statDirEntriesFromFdBudget lists one directory with optional entry and time
// budgets. When a budget is exceeded it returns complete=false and no partial
// entries so the serialized service loop can hand large listings to a worker
// without advertising a partial result.
func (r *confinedRoot) statDirEntriesFromFdBudget(rel string, dirFd int, entryBudget int, durBudget time.Duration) ([]dirEntry, bool, error) {
	return r.statDirEntriesFromFdBudgetCancel(rel, dirFd, entryBudget, durBudget, nil)
}

func (r *confinedRoot) statDirEntriesFromFdBudgetCancel(rel string, dirFd int, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) ([]dirEntry, bool, error) {
	limit := -1
	if entryBudget > 0 {
		limit = entryBudget + 1
	}
	names, err := readDirNamesFdLimit(dirFd, limit)
	if err != nil {
		return nil, false, err
	}
	if entryBudget > 0 && len(names) > entryBudget {
		return nil, false, nil
	}
	sortStrings(names)
	valid := make([]string, 0, len(names))
	for _, name := range names {
		if name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
			continue
		}
		valid = append(valid, name)
	}
	start := time.Now()
	// Large flat directories dominate Dir open/navigation latency. fstatat and
	// readlinkat on the same open directory fd are independent per name, so
	// fan out a bounded worker pool while preserving sorted output order.
	const parallelThreshold = 64
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}
	if len(valid) < parallelThreshold || workers < 2 {
		out := make([]dirEntry, len(valid))
		var nameBuf [256]byte
		for idx, name := range valid {
			if cancel != nil {
				select {
				case <-cancel:
					return nil, false, errDirReadCanceled
				default:
				}
			}
			if durBudget > 0 && idx%64 == 0 && time.Since(start) >= durBudget {
				return nil, false, nil
			}
			out[idx] = r.statDirEntryFromFd(dirFd, rel, name, &nameBuf)
		}
		return out, true, nil
	}
	out := make([]dirEntry, len(valid))
	var next int64
	var canceled int32
	var overBudget int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			var nameBuf [256]byte
			for {
				if atomic.LoadInt32(&canceled) != 0 || atomic.LoadInt32(&overBudget) != 0 {
					return
				}
				i := int(atomic.AddInt64(&next, 1) - 1)
				if i >= len(valid) {
					return
				}
				if cancel != nil {
					select {
					case <-cancel:
						atomic.StoreInt32(&canceled, 1)
						return
					default:
					}
				}
				if durBudget > 0 && i%64 == 0 && time.Since(start) >= durBudget {
					atomic.StoreInt32(&overBudget, 1)
					return
				}
				out[i] = r.statDirEntryFromFd(dirFd, rel, valid[i], &nameBuf)
			}
		}()
	}
	wg.Wait()
	if atomic.LoadInt32(&canceled) != 0 {
		return nil, false, errDirReadCanceled
	}
	if atomic.LoadInt32(&overBudget) != 0 {
		return nil, false, nil
	}
	return out, true, nil
}

// statDirEntryFromFd stats one directory child relative to an open dir fd.
// The caller owns nameBuf (one per goroutine/loop), keeping the hot path
// allocation-free.
func (r *confinedRoot) statDirEntryFromFd(dirFd int, rel, name string, nameBuf *[256]byte) dirEntry {
	childRel := dirChildPath(rel, name)
	kind := "file"
	var size, mtime int64
	var mode, uid, gid uint32
	var user, group, linkTarget string
	var linkBroken bool
	var st syscall.Stat_t
	oerr := fstatatNoFollow(dirFd, name, &st, nameBuf)
	if oerr == nil {
		mode = uint32(st.Mode)
		uid = uint32(st.Uid)
		gid = uint32(st.Gid)
		user = dirUserName(uid)
		group = dirGroupName(gid)
		if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
			kind = "dir"
		}
		size = st.Size
		mtime = st.Mtim.Sec*1e9 + st.Mtim.Nsec
		if st.Mode&syscall.S_IFMT == syscall.S_IFLNK {
			if target, lerr := readlinkAt(dirFd, name); lerr == nil {
				linkTarget = target
				if _, ferr := r.statPathFollow(childRel); ferr != nil {
					linkBroken = true
				}
			}
		}
	}
	return dirEntry{
		Name: name, Path: childRel, Kind: kind, Size: size, Mtime: mtime,
		Mode: mode, Uid: uid, Gid: gid, User: user, Group: group,
		LinkTarget: linkTarget, LinkBroken: linkBroken,
		Hidden: dirEntryHidden(name), Backup: dirEntryBackup(name),
	}
}

func (r *confinedRoot) readDirEntries(rel string) ([]dirEntry, error) {
	entries, _, err := r.readDirEntriesBudget(rel, 0, 0)
	return entries, err
}

func (r *confinedRoot) readDirEntriesBudget(rel string, entryBudget int, durBudget time.Duration) ([]dirEntry, bool, error) {
	return r.readDirEntriesBudgetCancel(rel, entryBudget, durBudget, nil)
}

func (r *confinedRoot) readDirEntriesBudgetCancel(rel string, entryBudget int, durBudget time.Duration, cancel <-chan struct{}) ([]dirEntry, bool, error) {
	if cancel != nil {
		select {
		case <-cancel:
			return nil, false, errDirReadCanceled
		default:
		}
	}
	fd, _, err := r.openPathFollow(rel, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, false, err
	}
	defer syscall.Close(fd)
	st, serr := fstatFd(fd)
	if serr != nil {
		return nil, false, serr
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, false, syscall.ENOTDIR
	}
	return r.statDirEntriesFromFdBudgetCancel(rel, fd, entryBudget, durBudget, cancel)
}

// fdWithinAncestor reports whether dirFd is ancestorDev/ancestorIno or is
// nested inside that directory inode. It walks ".." on descriptor paths so it
// also detects aliases reached through symlinks or bind-like directory paths.
func fdWithinAncestor(dirFd int, ancestorDev, ancestorIno uint64) bool {
	cur, err := syscall.Openat(dirFd, ".", fsOpath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return true
	}
	defer syscall.Close(cur)
	for i := 0; i < 256; i++ {
		st, serr := fstatFd(cur)
		if serr != nil {
			return true
		}
		if uint64(st.Dev) == ancestorDev && uint64(st.Ino) == ancestorIno {
			return true
		}
		next, oerr := syscall.Openat(cur, "..", fsOpath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if oerr != nil {
			return true
		}
		pst, perr := fstatFd(next)
		if perr != nil || (pst.Dev == st.Dev && pst.Ino == st.Ino) {
			_ = syscall.Close(next)
			return false
		}
		_ = syscall.Close(cur)
		cur = next
	}
	return true
}

func removeAllAt(parentFd int, name string) error {
	fd, err := syscall.Openat(parentFd, name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EINVAL) {
			uerr := unlinkAt(parentFd, name, 0)
			if errors.Is(uerr, syscall.ENOENT) {
				return nil
			}
			return uerr
		}
		if errors.Is(err, syscall.ENOENT) {
			return nil
		}
		return err
	}
	names, rerr := readDirNamesFd(fd)
	if rerr != nil {
		_ = syscall.Close(fd)
		return rerr
	}
	for _, child := range names {
		if cerr := removeAllAt(fd, child); cerr != nil {
			_ = syscall.Close(fd)
			return cerr
		}
	}
	_ = syscall.Close(fd)
	uerr := unlinkAt(parentFd, name, fsAtRemoveDir)
	if errors.Is(uerr, syscall.ENOENT) {
		return nil
	}
	return uerr
}

func copyFileAt(srcParentFd int, srcBase string, dstParentFd int, dstBase string, perm os.FileMode) error {
	inFd, err := syscall.Openat(srcParentFd, srcBase, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(srcBase, 120))
		}
		return newDirOpErr("event_failed", "cannot read %s: %s", TruncBytes(srcBase, 80), StrerrorLike(err))
	}
	inSt, serr := fstatFd(inFd)
	if serr != nil {
		_ = syscall.Close(inFd)
		return newDirOpErr("event_failed", "cannot inspect source entry: %s", StrerrorLike(serr))
	}
	if inSt.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(inFd)
		return newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(srcBase, 120))
	}
	outFd, oerr := syscall.Openat(dstParentFd, dstBase, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, uint32(perm.Perm()))
	if oerr != nil {
		_ = syscall.Close(inFd)
		if errors.Is(oerr, syscall.EEXIST) {
			return newDirOpErr("already_exists", "destination already exists")
		}
		return newDirOpErr("event_failed", "cannot create destination: %s", StrerrorLike(oerr))
	}
	inFile := os.NewFile(uintptr(inFd), srcBase)
	outFile := os.NewFile(uintptr(outFd), dstBase)
	_, cerr := io.Copy(outFile, inFile)
	_ = syscall.Fchmod(outFd, uint32(perm.Perm()))
	serr = outFile.Close()
	_ = inFile.Close()
	if cerr != nil || serr != nil {
		_ = unlinkAt(dstParentFd, dstBase, 0)
		if cerr != nil {
			return newDirOpErr("event_failed", "cannot copy file: %s", StrerrorLike(cerr))
		}
		return newDirOpErr("event_failed", "cannot copy file: %s", StrerrorLike(serr))
	}
	return nil
}

func copyDirAt(srcParentFd int, srcBase string, dstParentFd int, dstBase string, perm os.FileMode) error {
	srcFd, err := syscall.Openat(srcParentFd, srcBase, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(srcBase, 120))
		}
		if errors.Is(err, syscall.ENOTDIR) {
			return newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(srcBase, 120))
		}
		return newDirOpErr("event_failed", "cannot read source directory: %s", StrerrorLike(err))
	}
	defer syscall.Close(srcFd)
	if err := syscall.Mkdirat(dstParentFd, dstBase, 0700); err != nil {
		if errors.Is(err, syscall.EEXIST) {
			return newDirOpErr("already_exists", "destination already exists")
		}
		return newDirOpErr("event_failed", "cannot create destination directory: %s", StrerrorLike(err))
	}
	dstFd, derr := syscall.Openat(dstParentFd, dstBase, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if derr != nil {
		return newDirOpErr("event_failed", "cannot open destination directory: %s", StrerrorLike(derr))
	}
	defer syscall.Close(dstFd)
	names, rerr := readDirNamesFd(srcFd)
	if rerr != nil {
		return newDirOpErr("event_failed", "cannot read source directory: %s", StrerrorLike(rerr))
	}
	sortStrings(names)
	for _, name := range names {
		sp, serr := syscall.Openat(srcFd, name, fsOpath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if serr != nil {
			return newDirOpErr("event_failed", "cannot inspect source entry: %s", StrerrorLike(serr))
		}
		st, ferr := fstatFd(sp)
		_ = syscall.Close(sp)
		if ferr != nil {
			return newDirOpErr("event_failed", "cannot inspect source entry: %s", StrerrorLike(ferr))
		}
		switch st.Mode & syscall.S_IFMT {
		case syscall.S_IFLNK:
			return newDirOpErr("invalid_path", "symlink entries are not copied: %s", TruncBytes(name, 120))
		case syscall.S_IFDIR:
			if cerr := copyDirAt(srcFd, name, dstFd, name, os.FileMode(st.Mode).Perm()); cerr != nil {
				return cerr
			}
		case syscall.S_IFREG:
			if cerr := copyFileAt(srcFd, name, dstFd, name, os.FileMode(st.Mode).Perm()); cerr != nil {
				return cerr
			}
		default:
			return newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(name, 120))
		}
	}
	_ = syscall.Fchmod(dstFd, uint32(perm.Perm()))
	return nil
}

func sortStrings(items []string) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j] < items[j-1]; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func saveAsTempName() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return ".trich-save-" + hex.EncodeToString(raw[:]), nil
}

func writeSaveAsAtomicAt(parentFd int, base, text string, mode os.FileMode, exists bool) error {
	if exists == false || mode == 0 {
		mode = 0644
	}
	var tmpName string
	var fd int
	var err error
	for i := 0; i < 128; i++ {
		tmpName, err = saveAsTempName()
		if err != nil {
			return err
		}
		fd, err = syscall.Openat(parentFd, tmpName, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
		if err == nil {
			break
		}
		if errors.Is(err, syscall.EEXIST) == false {
			return err
		}
	}
	if err != nil {
		return err
	}
	tmp := os.NewFile(uintptr(fd), tmpName)
	cleanup := true
	defer func() {
		if cleanup {
			_ = unlinkAt(parentFd, tmpName, 0)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := syscall.Renameat(parentFd, tmpName, parentFd, base); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// confinedRootForRel opens the base root for an ordinary path attempt (or the
// home root for @home). The returned path is passed straight to the root
// helpers, which accept absolute paths and `..` with normal OS semantics.
func (s *contextService) confinedRootForRel(rel string) (*confinedRoot, string, error) {
	if isHomeAliasPath(rel) {
		if s.core == nil || s.core.homeRoot == "" {
			return nil, "", newDirOpErr("invalid_path", "home directory is not available")
		}
		sub, ok := s.core.homeAliasSubpath(rel)
		if ok == false {
			return nil, "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(rel, 120))
		}
		root, oerr := openConfinedRoot(s.core.homeRoot)
		if oerr != nil {
			return nil, "", newDirOpErr("event_failed", "cannot open home directory")
		}
		return root, sub, nil
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	root, err := openConfinedRoot(workRoot)
	if err != nil {
		return nil, "", newDirOpErr("event_failed", "cannot open workspace base")
	}
	if _, verr := validateRootRel(rel); verr != nil {
		root.Close()
		return nil, "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(rel, 120))
	}
	return root, rel, nil
}

func dirOpFsError(err error, rel, action string) error {
	if err == nil {
		return nil
	}
	if de, ok := err.(*dirOpErr); ok {
		return de
	}
	if errors.Is(err, errConfineLoop) || errors.Is(err, syscall.ELOOP) {
		return newDirOpErr("event_failed", "cannot %s %s: too many levels of symbolic links", action, TruncBytes(rel, 120))
	}
	if errors.Is(err, errConfinePath) || errors.Is(err, errConfineEscape) {
		return newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(rel, 120))
	}
	if errors.Is(err, syscall.ENOENT) {
		return newDirOpErr("not_found", "path not found: %s", TruncBytes(rel, 120))
	}
	if errors.Is(err, syscall.EEXIST) {
		return newDirOpErr("already_exists", "path already exists: %s", TruncBytes(rel, 120))
	}
	if errors.Is(err, syscall.ENOTDIR) {
		return newDirOpErr("invalid_path", "parent is not a directory: %s", TruncBytes(rel, 120))
	}
	if errors.Is(err, syscall.EISDIR) {
		return newDirOpErr("event_failed", "%s path is a directory: %s", action, TruncBytes(rel, 120))
	}
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
		return newDirOpErr("event_failed", "cannot %s %s: permission denied", action, TruncBytes(rel, 120))
	}
	return newDirOpErr("event_failed", "cannot %s %s: %s", action, TruncBytes(rel, 120), StrerrorLike(err))
}

// confinedPathError builds a bounded error label for a user path attempt.
func confinedPathError(prefix, raw string) string {
	label := TruncBytes(raw, 120)
	if label == "" {
		return prefix
	}
	return prefix + ": " + label
}

func binaryFileAtFd(fd int, rel string, size int64) bool {
	if binaryFileExt(rel) {
		return true
	}
	if size <= 64<<10 {
		return false
	}
	buf := make([]byte, 8192)
	n, _ := syscall.Pread(fd, buf, 0)
	if n <= 0 {
		return false
	}
	return bytes.IndexByte(buf[:n], 0) >= 0
}

func (s *contextService) removeWorkspacePathRel(rel string) {
	root, trel, err := s.confinedRootForRel(rel)
	if err != nil {
		return
	}
	defer root.Close()
	parentFd, base, _, oerr := root.openParent(trel)
	if oerr != nil {
		return
	}
	defer syscall.Close(parentFd)
	_ = unlinkAt(parentFd, base, 0)
}
