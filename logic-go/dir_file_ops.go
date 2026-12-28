package logic

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

/* ------------------------------------------------------------------------- */
/* Dir metadata/link file operations (chmod/touch/link)                       */

const (
	dirAtSymlinkNofollow = 0x100 // Linux AT_SYMLINK_NOFOLLOW
	dirChmodMaxSpecBytes = 256
)

// chmod symbolic grammar ported from Electron Bred's js/main-chmod.mjs:
//
//	clause  := [ugoa]* opgroup+
//	opgroup := [-+=] ( [rwxXst]* | [ugo] )
//	mode    := clause [, clause]*
//
// A clause with no who applies to u/g/o and is masked by the process umask;
// an explicit who is not masked. `=` clears the selected class (and its set-id
// bit, except setuid/setgid on directories). `X` is evaluated against the mode
// after earlier groups. `s`/`t` affect only the classes they name, while the
// right-hand `[ugo]` form copies a class value. Numeric modes are accepted as
// 1..4 octal digits (for example "0644", "644", "4755").
type chmodWho struct {
	u, g, o bool
	omit    bool
}

type chmodParseCtx struct {
	umask    uint32
	isDir    bool
	mode     uint32
	specialS bool
	specialT bool
	pos      int
}

var chmodClassMask = map[byte]uint32{'u': 0o700, 'g': 0o070, 'o': 0o007}
var chmodClassShift = map[byte]uint32{'u': 6, 'g': 3, 'o': 0}

const (
	chmodSpecialU = 0o4000
	chmodSpecialG = 0o2000
	chmodSpecialT = 0o1000
)

var chmodUmaskMu sync.Mutex

func dirChmodFail(pos int, why string) error {
	return fmt.Errorf("at %d: %s", pos, why)
}

func parseChmodModePerm(spec string, pos int, ctx *chmodParseCtx) (uint32, error) {
	var value uint32
	i := pos
	for ; i < len(spec); i++ {
		ch := spec[i]
		if ch == ',' || ch == '+' || ch == '-' || ch == '=' {
			break
		}
		switch ch {
		case 'r':
			value |= 0o4
		case 'w':
			value |= 0o2
		case 'x':
			value |= 0o1
		case 'X':
			if ctx.isDir || (ctx.mode&0o111) != 0 {
				value |= 0o1
			}
		case 's':
			ctx.specialS = true
		case 't':
			ctx.specialT = true
		default:
			return 0, dirChmodFail(i, "not a permission")
		}
	}
	ctx.pos = i
	return value, nil
}

func parseChmodWho(spec string, pos int) (chmodWho, int) {
	who := chmodWho{omit: true}
	i := pos
	for ; i < len(spec); i++ {
		ch := spec[i]
		if ch == 'u' || ch == 'g' || ch == 'o' {
			if ch == 'u' {
				who.u = true
			} else if ch == 'g' {
				who.g = true
			} else {
				who.o = true
			}
			who.omit = false
		} else if ch == 'a' {
			who.u, who.g, who.o = true, true, true
			who.omit = false
		} else {
			break
		}
	}
	if who.omit {
		who.u, who.g, who.o = true, true, true
	}
	return who, i
}

func chmodSpecialBits(who chmodWho, ctx *chmodParseCtx) uint32 {
	var bits uint32
	if ctx.specialS {
		if who.u {
			bits |= chmodSpecialU
		}
		if who.g {
			bits |= chmodSpecialG
		}
	}
	if ctx.specialT && who.o {
		bits |= chmodSpecialT
	}
	return bits
}

func chmodClearSpecials(who chmodWho, ctx *chmodParseCtx) uint32 {
	var bits uint32
	if who.u && ctx.isDir == false {
		bits |= chmodSpecialU
	}
	if who.g && ctx.isDir == false {
		bits |= chmodSpecialG
	}
	if who.o {
		bits |= chmodSpecialT
	}
	return bits
}

func chmodClassBits(who chmodWho, value uint32) uint32 {
	var bits uint32
	if who.u {
		bits |= value << chmodClassShift['u']
	}
	if who.g {
		bits |= value << chmodClassShift['g']
	}
	if who.o {
		bits |= value << chmodClassShift['o']
	}
	return bits
}

func chmodClassMaskFor(who chmodWho) uint32 {
	var bits uint32
	if who.u {
		bits |= chmodClassMask['u']
	}
	if who.g {
		bits |= chmodClassMask['g']
	}
	if who.o {
		bits |= chmodClassMask['o']
	}
	return bits
}

func chmodCharAt(spec string, pos int) (byte, bool) {
	if pos < 0 || pos >= len(spec) {
		return 0, false
	}
	return spec[pos], true
}

func updateChmodGroup(mode uint32, spec string, pos int, ctx *chmodParseCtx, who chmodWho) (uint32, int, error) {
	if pos >= len(spec) {
		return 0, pos, dirChmodFail(pos, "a who with no operator")
	}
	op := spec[pos]
	if op != '+' && op != '-' && op != '=' {
		return 0, pos, dirChmodFail(pos, "not an operator")
	}
	pos++
	ctx.mode = mode
	ctx.specialS = false
	ctx.specialT = false
	var value uint32
	ch, hasCh := chmodCharAt(spec, pos)
	next, hasNext := chmodCharAt(spec, pos+1)
	if hasCh && (ch == 'u' || ch == 'g' || ch == 'o') &&
		(hasNext == false || next == ',' || next == '+' || next == '-' || next == '=') {
		value = (mode & chmodClassMask[ch]) >> chmodClassShift[ch]
		pos++
	} else {
		var err error
		value, err = parseChmodModePerm(spec, pos, ctx)
		if err != nil {
			return 0, pos, err
		}
		pos = ctx.pos
	}
	bits := chmodClassBits(who, value)
	if who.omit {
		bits &^= ctx.umask
	}
	switch op {
	case '+':
		mode = (mode | bits) | chmodSpecialBits(who, ctx)
	case '-':
		mode = (mode &^ bits) &^ chmodSpecialBits(who, ctx)
	default:
		mode = (mode &^ chmodClassMaskFor(who) &^ chmodClearSpecials(who, ctx)) |
			bits | chmodSpecialBits(who, ctx)
	}
	return mode, pos, nil
}

func updateChmodSymbolic(mode uint32, spec string, isDir bool, umask uint32) (uint32, error) {
	if spec == "" {
		return 0, errors.New("empty mode")
	}
	ctx := &chmodParseCtx{umask: umask & 0o777, isDir: isDir}
	mode &= 0o7777
	pos := 0
	for {
		who, nextPos := parseChmodWho(spec, pos)
		pos = nextPos
		groups := 0
		for pos < len(spec) && spec[pos] != ',' {
			nextMode, next, err := updateChmodGroup(mode, spec, pos, ctx, who)
			if err != nil {
				return 0, err
			}
			mode = nextMode
			pos = next
			groups++
		}
		if groups == 0 {
			return 0, dirChmodFail(pos, "a who with no operator")
		}
		if pos >= len(spec) {
			break
		}
		pos++ // ','
		if pos >= len(spec) {
			return 0, dirChmodFail(pos-1, "a trailing separator")
		}
	}
	return mode & 0o7777, nil
}

func parseChmodModeFor(baseMode uint32, spec string, isDir bool, umask uint32) (uint32, error) {
	if spec == "" {
		return 0, errors.New("empty mode")
	}
	if len(spec) > dirChmodMaxSpecBytes {
		return 0, errors.New("mode is too long")
	}
	for i := 0; i < len(spec); i++ {
		if spec[i] < 0x20 || spec[i] == 0x7f {
			return 0, errors.New("mode contains control characters")
		}
	}
	allOctal := true
	for i := 0; i < len(spec); i++ {
		if spec[i] < '0' || spec[i] > '7' {
			allOctal = false
			break
		}
	}
	if allOctal {
		if len(spec) > 4 {
			return 0, errors.New("octal mode accepts 1 to 4 digits")
		}
		var value uint32
		for i := 0; i < len(spec); i++ {
			value = value*8 + uint32(spec[i]-'0')
		}
		return value & 0o7777, nil
	}
	return updateChmodSymbolic(baseMode, spec, isDir, umask)
}

func parseChmodMode(spec string, isDir bool, umask uint32) (uint32, error) {
	return parseChmodModeFor(0, spec, isDir, umask)
}

func formatDirMode(mode uint32) string {
	return fmt.Sprintf("%04o", mode&0o7777)
}

// processUmask reads Linux's exported process umask without changing it, with
// a serialized syscall.Umask fallback for platforms without /proc.
func processUmask() uint32 {
	if data, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "Umask:") {
				fields := strings.Fields(strings.TrimPrefix(line, "Umask:"))
				if len(fields) > 0 {
					var value uint32
					for i := 0; i < len(fields[0]); i++ {
						c := fields[0][i]
						if c < '0' || c > '7' {
							value = 0
							break
						}
						value = value*8 + uint32(c-'0')
					}
					return value & 0o777
				}
			}
		}
	}
	chmodUmaskMu.Lock()
	old := syscall.Umask(0)
	syscall.Umask(old)
	chmodUmaskMu.Unlock()
	return uint32(old) & 0o777
}

// dirResolvePathFollow resolves rel using normal OS symlink semantics and
// returns the resolved absolute path plus its stat for descriptor-based
// chmod/utimens operations on the target object.
func dirResolvePathFollow(r *confinedRoot, rel string) (string, syscall.Stat_t, error) {
	abs, err := r.resolveAbs(rel)
	if err != nil {
		return "", syscall.Stat_t{}, err
	}
	current := abs
	for links := 0; links <= 40; links++ {
		var st syscall.Stat_t
		if serr := syscall.Lstat(current, &st); serr != nil {
			return "", syscall.Stat_t{}, serr
		}
		if st.Mode&syscall.S_IFMT != syscall.S_IFLNK {
			return current, st, nil
		}
		target, lerr := os.Readlink(current)
		if lerr != nil {
			return "", syscall.Stat_t{}, lerr
		}
		if filepath.IsAbs(target) {
			current = filepath.Clean(target)
		} else {
			current = filepath.Clean(filepath.Join(filepath.Dir(current), target))
		}
	}
	return "", syscall.Stat_t{}, errConfineLoop
}

func (s *contextService) dirResolveOpTarget(rec *serviceViewRec, req *JsonVal) (string, error) {
	d := rec.Dir
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", err
	}
	nameArg, err := dirReqOptString(req, "name")
	if err != nil {
		return "", err
	}
	var raw string
	if pathArg != nil {
		raw = *pathArg
	} else if nameArg != nil {
		raw = *nameArg
	} else {
		return s.dirSelectedEntryPath(d)
	}
	return s.dirResolveChild(d, raw)
}

func dirStatTypeSupported(st syscall.Stat_t) bool {
	typ := st.Mode & syscall.S_IFMT
	return typ == syscall.S_IFREG || typ == syscall.S_IFDIR
}

func dirResolveExistingTarget(s *contextService, rel string, action string) (*confinedRoot, string, string, syscall.Stat_t, error) {
	if _, exists, cerr := s.dirConfine(rel); cerr != nil {
		return nil, "", "", syscall.Stat_t{}, cerr
	} else if exists == false {
		return nil, "", "", syscall.Stat_t{}, newDirOpErr("not_found", "path not found: %s", TruncBytes(rel, 120))
	}
	root, trel, rerr := s.confinedRootForRel(rel)
	if rerr != nil {
		return nil, "", "", syscall.Stat_t{}, rerr
	}
	resolvedRel, st, ferr := dirResolvePathFollow(root, trel)
	if ferr != nil {
		root.Close()
		return nil, "", "", syscall.Stat_t{}, dirOpFsError(ferr, rel, action)
	}
	if resolvedRel == root.baseAbs || resolvedRel == root.rootReal || resolvedRel == "/" {
		root.Close()
		return nil, "", "", syscall.Stat_t{}, newDirOpErr("invalid_path", "base directory cannot be modified")
	}
	if dirStatTypeSupported(st) == false {
		root.Close()
		return nil, "", "", syscall.Stat_t{}, newDirOpErr("invalid_path", "unsupported file type: %s", TruncBytes(rel, 120))
	}
	return root, resolvedRel, trel, st, nil
}

func dirOpenParentForResolved(root *confinedRoot, resolvedRel, rel, action string) (int, string, error) {
	parentRel := filepath.Dir(resolvedRel)
	base := filepath.Base(resolvedRel)
	if base == "." || base == ".." || base == "/" || strings.ContainsAny(base, "/") {
		return -1, "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(rel, 120))
	}
	parentFd, _, derr := root.openDirPath(parentRel)
	if derr != nil {
		return -1, "", dirOpFsError(derr, rel, action)
	}
	return parentFd, base, nil
}

func dirVerifyNoFollowTarget(root *confinedRoot, parentFd int, base, rel, action string, want syscall.Stat_t) error {
	cur, exists, serr := root.statAtNoFollow(parentFd, base)
	if serr != nil {
		return dirOpFsError(serr, rel, action)
	}
	if exists == false {
		return newDirOpErr("not_found", "path not found: %s", TruncBytes(rel, 120))
	}
	if cur.Mode&syscall.S_IFMT != want.Mode&syscall.S_IFMT || cur.Dev != want.Dev || cur.Ino != want.Ino {
		return newDirOpErr("event_failed", "path changed during %s: %s", action, TruncBytes(rel, 120))
	}
	return nil
}

func (s *contextService) dirOpChmod(rec *serviceViewRec, req *JsonVal) (string, string, error) {
	modeVal := jsonGet(req, "mode")
	if modeVal == nil || modeVal.Kind != JSONString {
		return "", "", newDirOpErr("invalid_request", "dir chmod needs a string mode")
	}
	targetRel, err := s.dirResolveOpTarget(rec, req)
	if err != nil {
		return "", "", err
	}
	root, resolvedRel, _, st, rerr := dirResolveExistingTarget(s, targetRel, "chmod")
	if rerr != nil {
		return "", "", rerr
	}
	defer root.Close()
	newMode, merr := parseChmodModeFor(uint32(st.Mode&0o7777), modeVal.Str, st.Mode&syscall.S_IFMT == syscall.S_IFDIR, processUmask())
	if merr != nil {
		return "", "", newDirOpErr("invalid_request", "invalid chmod mode: %s", merr.Error())
	}
	parentFd, base, oerr := dirOpenParentForResolved(root, resolvedRel, targetRel, "chmod")
	if oerr != nil {
		return "", "", oerr
	}
	defer syscall.Close(parentFd)
	if verr := dirVerifyNoFollowTarget(root, parentFd, base, targetRel, "chmod", st); verr != nil {
		return "", "", verr
	}
	if cerr := syscall.Fchmodat(parentFd, base, newMode&0o7777, dirAtSymlinkNofollow); cerr != nil {
		return "", "", dirOpFsError(cerr, targetRel, "chmod")
	}
	actualMode := newMode & 0o7777
	if afterSt, exists, aerr := root.statAtNoFollow(parentFd, base); aerr == nil && exists {
		actualMode = uint32(afterSt.Mode & 0o7777)
	}
	if rerr := s.dirRefreshAndSelect(rec, targetRel); rerr != nil {
		return "", "", rerr
	}
	return targetRel, formatDirMode(actualMode), nil
}

func (s *contextService) dirOpTouch(rec *serviceViewRec, req *JsonVal) (string, error) {
	targetRel, err := s.dirResolveOpTarget(rec, req)
	if err != nil {
		return "", err
	}
	root, resolvedRel, _, st, rerr := dirResolveExistingTarget(s, targetRel, "touch")
	if rerr != nil {
		return "", rerr
	}
	defer root.Close()
	parentFd, base, oerr := dirOpenParentForResolved(root, resolvedRel, targetRel, "touch")
	if oerr != nil {
		return "", oerr
	}
	defer syscall.Close(parentFd)
	if verr := dirVerifyNoFollowTarget(root, parentFd, base, targetRel, "touch", st); verr != nil {
		return "", verr
	}
	basePtr, perr := syscall.BytePtrFromString(base)
	if perr != nil {
		return "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(targetRel, 120))
	}
	now := syscall.NsecToTimespec(time.Now().UnixNano())
	times := [2]syscall.Timespec{now, now}
	_, _, errno := syscall.Syscall6(syscall.SYS_UTIMENSAT,
		uintptr(parentFd), uintptr(unsafe.Pointer(basePtr)),
		uintptr(unsafe.Pointer(&times[0])), uintptr(dirAtSymlinkNofollow), 0, 0)
	if errno != 0 {
		return "", dirOpFsError(errno, targetRel, "touch")
	}
	if rerr := s.dirRefreshAndSelect(rec, targetRel); rerr != nil {
		return "", rerr
	}
	return targetRel, nil
}

func dirLinkAddValue(req *JsonVal, keys ...string) (*string, error) {
	for _, key := range keys {
		v, err := dirReqOptString(req, key)
		if err != nil {
			return nil, err
		}
		if v != nil {
			return v, nil
		}
	}
	return nil, nil
}

func dirLinkBaseName(p string) string {
	// Node path.basename semantics used by Bred's file.ln: trailing slashes
	// are ignored, and an all-slash path has an empty basename.
	trimmed := strings.TrimRight(filepath.ToSlash(p), "/")
	if trimmed == "" {
		return ""
	}
	return path.Base(trimmed)
}

func (s *contextService) dirOpLink(rec *serviceViewRec, req *JsonVal) (string, string, error) {
	d := rec.Dir
	targetArg, err := dirReqOptString(req, "target")
	if err != nil {
		return "", "", err
	}
	if targetArg == nil {
		targetArg, err = dirLinkAddValue(req, "from", "source")
		if err != nil {
			return "", "", err
		}
	}
	pathArg, err := dirReqOptString(req, "path")
	if err != nil {
		return "", "", err
	}
	destArg, err := dirLinkAddValue(req, "to", "link", "dest", "destination", "name")
	if err != nil {
		return "", "", err
	}
	var targetRaw, destRaw string
	haveTarget := false
	haveDest := false
	if targetArg != nil {
		targetRaw = *targetArg
		haveTarget = true
	} else if pathArg != nil && destArg != nil {
		targetRaw = *pathArg
		haveTarget = true
	}
	if destArg != nil {
		destRaw = *destArg
		haveDest = true
	} else if pathArg != nil {
		destRaw = *pathArg
		haveDest = true
	}
	if haveTarget == false {
		selected, serr := s.dirSelectedEntryPath(d)
		if serr != nil {
			return "", "", newDirOpErr("invalid_request", "dir link needs target")
		}
		targetRaw = selected
		haveTarget = true
	}
	if haveDest == false || destRaw == "" {
		return "", "", newDirOpErr("invalid_request", "dir link needs destination")
	}
	targetRel, err := s.dirResolveChild(d, targetRaw)
	if err != nil {
		return "", "", err
	}
	workRoot := "."
	if s.core != nil && s.core.WorkRoot != "" {
		workRoot = s.core.WorkRoot
	}
	targetAbs := filepath.Clean(resolveWorkPath(workRoot, targetRel))
	targetFile := dirLinkBaseName(targetAbs)

	// Bred Dir.link/file.ln destination rules:
	// - expand only leading `~`/`~/...` (and Loc.home's trailing slash for `~`);
	// - reject basename `.` as Link to self;
	// - a trailing `/` or basename `..` appends the target basename;
	// - absolute destinations store the absolute target pathname;
	// - relative destinations resolve against the target's dirname and store
	//   the target pathname relative to the link's directory.
	dest := destRaw
	trailingSlash := strings.HasSuffix(dest, "/") || dest == "~"
	if dest == "~" || strings.HasPrefix(dest, "~/") {
		expanded, ok := expandHomePathAttempt(dest)
		if !ok {
			return "", "", newDirOpErr("invalid_path", "home directory is not available")
		}
		dest = expanded
	}
	destBase := dirLinkBaseName(dest)
	if destBase == "." {
		return "", "", newDirOpErr("invalid_path", "Link to self")
	}
	if destBase == ".." {
		dest += "/"
	}
	if trailingSlash || strings.HasSuffix(dest, "/") {
		if targetFile != "" {
			dest = path.Join(dest, targetFile)
		}
	}
	absDest := strings.HasPrefix(dest, "/")
	var destRel string
	if absDest {
		destRel = path.Clean(dest)
	} else {
		// Bred prepends "./" to a relative destination and joins it onto the
		// target's dirname (Path.dirname(absTarget)).
		targetDir := path.Dir(targetRel)
		destRel = path.Clean(path.Join(targetDir, dest))
	}
	destFull, exists, cerr := s.dirConfine(destRel)
	if cerr != nil {
		return "", "", cerr
	} else if exists {
		return "", "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(destRel, 120))
	}
	root, trel, rerr := s.confinedRootForRel(destRel)
	if rerr != nil {
		return "", "", rerr
	}
	defer root.Close()
	var linkTarget string
	if absDest {
		// Absolute link destination (including `~/...`): Bred Fs.symlink stores
		// the absolute target pathname unchanged.
		linkTarget = filepath.ToSlash(targetAbs)
	} else {
		relTarget, rerr := filepath.Rel(filepath.Dir(destFull), targetAbs)
		if rerr != nil {
			return "", "", newDirOpErr("invalid_path", "invalid link target: %s", TruncBytes(targetRel, 120))
		}
		linkTarget = filepath.ToSlash(relTarget)
	}
	if servicePathHasControl(linkTarget) || linkTarget == "" {
		return "", "", newDirOpErr("invalid_path", "invalid link target: %s", TruncBytes(targetRel, 120))
	}
	parentFd, base, _, oerr := root.openParent(trel)
	if oerr != nil {
		return "", "", dirOpFsError(oerr, destRel, "link")
	}
	defer syscall.Close(parentFd)
	if _, exists, serr := root.statAtNoFollow(parentFd, base); serr != nil {
		return "", "", dirOpFsError(serr, destRel, "link")
	} else if exists {
		return "", "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(destRel, 120))
	}
	targetPtr, perr := syscall.BytePtrFromString(linkTarget)
	if perr != nil {
		return "", "", newDirOpErr("invalid_path", "invalid link target: %s", TruncBytes(targetRel, 120))
	}
	basePtr, perr := syscall.BytePtrFromString(base)
	if perr != nil {
		return "", "", newDirOpErr("invalid_path", "invalid path: %s", TruncBytes(destRel, 120))
	}
	_, _, errno := syscall.Syscall(syscall.SYS_SYMLINKAT,
		uintptr(unsafe.Pointer(targetPtr)), uintptr(parentFd), uintptr(unsafe.Pointer(basePtr)))
	if errno != 0 {
		if errno == syscall.EEXIST {
			return "", "", newDirOpErr("already_exists", "destination already exists: %s", TruncBytes(destRel, 120))
		}
		return "", "", dirOpFsError(errno, destRel, "link")
	}
	if rerr := s.dirRefreshAndSelect(rec, destRel); rerr != nil {
		_ = unlinkAt(parentFd, base, 0)
		return "", "", rerr
	}
	return destRel, targetRel, nil
}
