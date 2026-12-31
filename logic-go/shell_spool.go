package logic

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

/* ------------------------------------------------------------------------- */
/* Shell/compile full output spool + incremental ANSI control renderer        */

const (
	shellSpoolMaxBytes     = 64 << 20
	shellSpoolMaxLineBytes = 1 << 20
	shellMaxStdinBytes     = 4096

	shellPTYRows = 24
	shellPTYCols = 80

	tiocSPTLCK = 0x40045431
	tiocGPTN   = 0x80045430
	tiocSWINSZ = 0x5414
)

const (
	ansiStateNormal = iota
	ansiStateEsc
	ansiStateCSI
	ansiStateOSC
	ansiStateOSCEsc
	ansiStateCharset
)

// shellSpool is a private transient disk-backed rendered output transcript.
// PTY bytes flow through a bounded ANSI control-sequence handler; finalized
// lines are appended to a 0600 temp file and only line windows are read for
// snapshots/ranges, so output size does not grow live snapshot memory.
type shellSpool struct {
	mu        sync.Mutex
	file      *os.File
	path      string
	limit     int64
	starts    []int64 // start byte offset of each line; last entry is current line
	size      int64   // finalized bytes in file (includes newlines)
	cur       []rune
	curBytes  int
	col       int
	savedCol  int
	truncated bool

	ansiState int
	csi       []byte
	oscLen    int
	utf8buf   []byte
}

func newShellSpool(limit int64, initial string) (*shellSpool, error) {
	f, err := os.CreateTemp("", "trich-shell-*.log")
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0600); err != nil {
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return nil, err
	}
	if limit <= 0 {
		limit = shellSpoolMaxBytes
	}
	s := &shellSpool{file: f, path: f.Name(), limit: limit, starts: []int64{0}}
	if initial != "" {
		s.writeLocked([]byte(initial))
	}
	return s, nil
}

func (s *shellSpool) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	if s.path != "" {
		_ = os.Remove(s.path)
		s.path = ""
	}
}

func (s *shellSpool) isTruncated() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.truncated
}

func (s *shellSpool) byteCount() int64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size + int64(s.curBytes)
}

func (s *shellSpool) lineCountLocked() int {
	if len(s.starts) == 0 {
		return 1
	}
	return len(s.starts)
}

func (s *shellSpool) lineCount() int {
	if s == nil {
		return 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lineCountLocked()
}

func (s *shellSpool) lineRangeLocked(i int) (start int, end int, ok bool) {
	if s == nil || i < 0 || i >= len(s.starts) {
		return 0, 0, false
	}
	start = int(s.starts[i])
	if i+1 < len(s.starts) {
		end = int(s.starts[i+1]) - 1 // omit the line's trailing '\n'
	} else {
		end = int(s.size) + s.curBytes
	}
	if end < start {
		end = start
	}
	return start, end, true
}

func (s *shellSpool) lineRange(i int) (start int, end int, ok bool) {
	if s == nil {
		return 0, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lineRangeLocked(i)
}

func (s *shellSpool) offsetToLineCol(off int) (int, int) {
	if s == nil {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	total := int(s.size + int64(s.curBytes))
	if off < 0 {
		off = 0
	}
	if off > total {
		off = total
	}
	lo, hi := 0, len(s.starts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if int(s.starts[mid]) <= off {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	line := lo
	col := off - int(s.starts[line])
	if line < len(s.starts)-1 {
		end := int(s.starts[line+1]) - 1
		if col > end-int(s.starts[line]) {
			col = end - int(s.starts[line])
		}
	} else if col > s.curBytes {
		col = s.curBytes
	}
	if col < 0 {
		col = 0
	}
	return line, col
}

func (s *shellSpool) lineColOffset(line, col int) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if line < 0 {
		line, col = 0, 0
	}
	if line >= len(s.starts) {
		return int(s.size + int64(s.curBytes))
	}
	start := int(s.starts[line])
	end := int(s.size) + s.curBytes
	if line+1 < len(s.starts) {
		end = int(s.starts[line+1]) - 1
	}
	max := end - start
	if max < 0 {
		max = 0
	}
	if col < 0 {
		col = 0
	}
	if col > max {
		col = max
	}
	return start + col
}

func (s *shellSpool) lineAt(i int) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i < 0 || i >= len(s.starts) {
		return ""
	}
	if i == len(s.starts)-1 {
		return string(s.cur)
	}
	start, end, ok := s.lineRangeLocked(i)
	if !ok || end <= start || s.file == nil {
		return ""
	}
	buf := make([]byte, end-start)
	n, err := s.file.ReadAt(buf, int64(start))
	if err != nil && n == 0 {
		return ""
	}
	if n < len(buf) {
		buf = buf[:n]
	}
	return string(buf)
}

func (s *shellSpool) linesCopy() []string {
	if s == nil {
		return []string{""}
	}
	s.mu.Lock()
	n := s.lineCountLocked()
	out := make([]string, 0, n)
	if n == 1 {
		out = append(out, string(s.cur))
		s.mu.Unlock()
		return out
	}
	// Snapshot offsets/size/current under lock, then read via ReadAt.
	starts := append([]int64(nil), s.starts...)
	size := s.size
	cur := string(s.cur)
	file := s.file
	s.mu.Unlock()
	for i := 0; i < len(starts); i++ {
		if i == len(starts)-1 {
			out = append(out, cur)
			break
		}
		start := int(starts[i])
		end := int(starts[i+1]) - 1
		if end < start {
			end = start
		}
		if end <= start || file == nil {
			out = append(out, "")
			continue
		}
		// size is captured for consistency; offsets are always <= size.
		_ = size
		buf := make([]byte, end-start)
		n, _ := file.ReadAt(buf, int64(start))
		if n < len(buf) {
			buf = buf[:n]
		}
		out = append(out, string(buf))
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func (s *shellSpool) text() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	if s.file != nil && s.size > 0 {
		buf := make([]byte, s.size)
		n, _ := s.file.ReadAt(buf, 0)
		b.Write(buf[:n])
	}
	b.WriteString(string(s.cur))
	return b.String()
}

func (s *shellSpool) write(data []byte) {
	if s == nil || len(data) == 0 {
		return
	}
	s.mu.Lock()
	s.writeLocked(data)
	s.mu.Unlock()
}

func (s *shellSpool) writeLocked(data []byte) {
	for _, b := range data {
		if s.truncated {
			continue
		}
		s.feedByte(b)
	}
}

// appendRenderedLine appends a service marker/status line (truncation,
// compile exit). It terminates any current partial line first.
func (s *shellSpool) appendRenderedLine(line string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cur) > 0 {
		s.finalizeLineLocked()
	}
	s.cur = []rune(line)
	s.col = len(s.cur)
	s.recalcCurLocked()
}

func (s *shellSpool) curBytesLen() int64 { return int64(s.curBytes) }

func (s *shellSpool) recalcCurLocked() int {
	s.curBytes = 0
	for _, r := range s.cur {
		s.curBytes += utf8.RuneLen(r)
	}
	return s.curBytes
}

func (s *shellSpool) atLimitLocked(extra int) bool {
	if s.size+int64(s.curBytes)+int64(extra) > s.limit ||
		s.curBytes+extra > shellSpoolMaxLineBytes {
		s.truncated = true
		return true
	}
	return false
}

func (s *shellSpool) putRuneLocked(r rune) {
	extra := utf8.RuneLen(r)
	if extra < 0 {
		extra = 1
	}
	if s.atLimitLocked(extra) {
		return
	}
	if s.col > len(s.cur) {
		for len(s.cur) < s.col {
			s.putRuneLocked(' ')
		}
	}
	if s.col == len(s.cur) {
		s.cur = append(s.cur, r)
		s.curBytes += extra
	} else if s.col >= 0 {
		old := s.cur[s.col]
		s.cur[s.col] = r
		oldLen := utf8.RuneLen(old)
		if oldLen < 0 {
			oldLen = 1
		}
		s.curBytes += extra - oldLen
	}
	s.col++
}

func (s *shellSpool) putSpacesLocked(n int) {
	if n <= 0 {
		return
	}
	for i := 0; i < n; i++ {
		s.putRuneLocked(' ')
	}
}

func (s *shellSpool) finalizeLineLocked() {
	line := string(s.cur)
	data := append([]byte(line), '\n')
	at := s.size
	if s.file != nil && len(data) > 0 {
		n, err := s.file.WriteAt(data, at)
		if err == nil && n > 0 {
			at += int64(n)
		}
	}
	s.size = at
	s.starts = append(s.starts, s.size)
	s.cur = s.cur[:0]
	s.curBytes = 0
	s.col = 0
	s.savedCol = 0
}

func (s *shellSpool) flushUTF8Locked(final bool) {
	if len(s.utf8buf) == 0 {
		return
	}
	if utf8.FullRune(s.utf8buf) {
		r, sz := utf8.DecodeRune(s.utf8buf)
		if r != utf8.RuneError || sz > 1 {
			s.putRuneLocked(r)
			s.utf8buf = append(s.utf8buf[:0], s.utf8buf[sz:]...)
			return
		}
	}
	if final || len(s.utf8buf) >= utf8.UTFMax {
		s.putRuneLocked(utf8.RuneError)
		s.utf8buf = s.utf8buf[:0]
	}
}

func (s *shellSpool) feedByte(b byte) {
	switch s.ansiState {
	case ansiStateNormal:
		if len(s.utf8buf) > 0 && b < 0x80 {
			s.utf8buf = s.utf8buf[:0]
		}
		switch {
		case b == 0x1b:
			s.ansiState = ansiStateEsc
		case b == '\n':
			// CRLF from PTY: a preceding '\r' already reset column 0.
			s.finalizeLineLocked()
		case b == '\r':
			s.col = 0
		case b == '\b':
			if s.col > 0 {
				s.col--
			}
		case b == '\t':
			adv := 8 - (s.col % 8)
			s.putSpacesLocked(adv)
		case b == 0x07:
			// bell
		case b < 0x20 || b == 0x7f:
			// ignore other C0 controls (PTY line discipline can echo ^C etc)
		case b < 0x80:
			s.putRuneLocked(rune(b))
		default:
			s.utf8buf = append(s.utf8buf, b)
			s.flushUTF8Locked(false)
		}
	case ansiStateEsc:
		switch b {
		case '[':
			s.ansiState = ansiStateCSI
			s.csi = s.csi[:0]
		case ']':
			s.ansiState = ansiStateOSC
			s.oscLen = 0
		case 'P', '^', '_':
			s.ansiState = ansiStateOSC
			s.oscLen = 0
		case '(', ')', '*', '+', '#':
			s.ansiState = ansiStateCharset
		default:
			// Two-byte escape (e.g. ESC c): ignore.
			s.ansiState = ansiStateNormal
		}
	case ansiStateCSI:
		switch {
		case b == 0x1b:
			s.ansiState = ansiStateEsc
			s.csi = s.csi[:0]
		case b >= 0x40 && b <= 0x7e:
			s.applyCSILocked(s.csi, b)
			s.csi = s.csi[:0]
			s.ansiState = ansiStateNormal
		case b >= 0x20 && b <= 0x3f:
			if len(s.csi) < 256 {
				s.csi = append(s.csi, b)
			} else {
				s.csi = s.csi[:0]
				s.ansiState = ansiStateNormal
			}
		case b == '\n':
			s.ansiState = ansiStateNormal
			s.csi = s.csi[:0]
			s.finalizeLineLocked()
		case b == '\r':
			s.ansiState = ansiStateNormal
			s.csi = s.csi[:0]
			s.col = 0
		default:
			// Ignore controls/interruption inside a partial CSI.
			s.ansiState = ansiStateNormal
			s.csi = s.csi[:0]
		}
	case ansiStateOSC:
		s.oscLen++
		if b == 0x07 {
			s.ansiState = ansiStateNormal
		} else if b == 0x1b {
			s.ansiState = ansiStateOSCEsc
		} else if s.oscLen > 4096 {
			s.ansiState = ansiStateNormal
		}
	case ansiStateOSCEsc:
		if b == '\\' {
			s.ansiState = ansiStateNormal
		} else if b != 0x1b {
			s.ansiState = ansiStateOSC
		}
	case ansiStateCharset:
		s.ansiState = ansiStateNormal
	}
}

func (s *shellSpool) csiParamsLocked(raw []byte) []int {
	sraw := string(raw)
	// Strip private-mode prefixes like ? > ! and intermediate bytes.
	sraw = strings.TrimLeft(sraw, "?>=<!")
	parts := strings.Split(sraw, ";")
	out := make([]int, len(parts))
	for i, p := range parts {
		p = strings.TrimSpace(p)
		// Drop intermediate bytes from the token if present.
		for j := 0; j < len(p); j++ {
			if p[j] >= 0x20 && p[j] <= 0x2f {
				p = p[:j]
				break
			}
		}
		if p == "" {
			out[i] = -1
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			out[i] = -1
			continue
		}
		out[i] = n
	}
	return out
}

func csiParam(params []int, i, def int) int {
	if i >= len(params) || params[i] < 0 {
		return def
	}
	return params[i]
}

func (s *shellSpool) eraseToEndLocked() {
	if s.col < len(s.cur) {
		s.cur = s.cur[:s.col]
		s.recalcCurLocked()
	}
}

func (s *shellSpool) eraseFromStartLocked() {
	n := s.col
	if n > len(s.cur) {
		n = len(s.cur)
	}
	for i := 0; i < n; i++ {
		s.cur[i] = ' '
	}
	s.recalcCurLocked()
}

func (s *shellSpool) applyCSILocked(raw []byte, final byte) {
	params := s.csiParamsLocked(raw)
	switch final {
	case 'K': // EL erase in line
		switch csiParam(params, 0, 0) {
		case 0:
			s.eraseToEndLocked()
		case 1:
			s.eraseFromStartLocked()
		case 2:
			s.cur = s.cur[:0]
			s.curBytes = 0
			s.col = 0
		}
	case 'J': // ED erase in display (scrollback stays; active line cleared)
		switch csiParam(params, 0, 0) {
		case 0:
			s.eraseToEndLocked()
		case 1:
			s.eraseFromStartLocked()
		default:
			s.cur = s.cur[:0]
			s.curBytes = 0
			s.col = 0
		}
	case 'C': // cursor forward (spaces are materialized only when written)
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		s.col += n
	case 'D': // cursor back
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		s.col -= n
		if s.col < 0 {
			s.col = 0
		}
	case 'G': // cursor horizontal absolute (1-based)
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		s.col = n - 1
	case 'H', 'f': // cursor position: only column movement on the active line
		row := csiParam(params, 0, 1)
		col := csiParam(params, 1, 1)
		if row <= 1 {
			if col < 1 {
				col = 1
			}
			s.col = col - 1
		}
	case 'P': // delete characters at cursor
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		if s.col < len(s.cur) {
			end := s.col + n
			if end > len(s.cur) {
				end = len(s.cur)
			}
			s.cur = append(s.cur[:s.col], s.cur[end:]...)
			s.recalcCurLocked()
		}
	case '@': // insert blank characters
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		if s.col > len(s.cur) {
			for len(s.cur) < s.col {
				s.putRuneLocked(' ')
			}
		}
		if s.col <= len(s.cur) {
			ins := make([]rune, n)
			for i := range ins {
				ins[i] = ' '
			}
			s.cur = append(s.cur[:s.col], append(ins, s.cur[s.col:]...)...)
			s.recalcCurLocked()
		}
	case 'X': // erase characters at cursor (replace with spaces)
		n := csiParam(params, 0, 1)
		if n < 1 {
			n = 1
		}
		for i := 0; i < n && s.col+i < len(s.cur); i++ {
			s.cur[s.col+i] = ' '
		}
		s.recalcCurLocked()
	case 's':
		s.savedCol = s.col
	case 'u':
		s.col = s.savedCol
	case 'm':
		// SGR colors/styles are intentionally plain-text in this view.
	case 'A', 'B', 'E', 'F', 'd', 'L', 'M':
		// Multi-line/scroll-region movement is outside the basic line renderer.
	}
}

/* ------------------------------------------------------------------------- */
/* PTY allocation (Linux devpts)                                              */

func shellSyscallIoctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func openShellPTY(rows, cols uint16) (*os.File, *os.File, error) {
	fd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open pty master: %w", err)
	}
	unlock := int32(0)
	if err := shellSyscallIoctl(uintptr(fd), tiocSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		_ = syscall.Close(fd)
		return nil, nil, fmt.Errorf("unlock pty: %w", err)
	}
	var ptyNum uint32
	if err := shellSyscallIoctl(uintptr(fd), tiocGPTN, unsafe.Pointer(&ptyNum)); err != nil {
		_ = syscall.Close(fd)
		return nil, nil, fmt.Errorf("pty number: %w", err)
	}
	slavePath := "/dev/pts/" + strconv.Itoa(int(ptyNum))
	sfd, err := syscall.Open(slavePath, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = syscall.Close(fd)
		return nil, nil, fmt.Errorf("open pty slave: %w", err)
	}
	if rows == 0 {
		rows = shellPTYRows
	}
	if cols == 0 {
		cols = shellPTYCols
	}
	var ws struct {
		Rows, Cols, Xpixel, Ypixel uint16
	}
	ws.Rows, ws.Cols = rows, cols
	_ = shellSyscallIoctl(uintptr(fd), tiocSWINSZ, unsafe.Pointer(&ws))
	master := os.NewFile(uintptr(fd), "ptmx")
	slave := os.NewFile(uintptr(sfd), slavePath)
	if master == nil || slave == nil {
		if master != nil {
			_ = master.Close()
		} else {
			_ = syscall.Close(fd)
		}
		if slave != nil {
			_ = slave.Close()
		} else {
			_ = syscall.Close(sfd)
		}
		return nil, nil, fmt.Errorf("open pty files")
	}
	return master, slave, nil
}

func shellEnvPTY() []string {
	env := shellEnv()
	out := make([]string, 0, len(env)+2)
	hasTerm := false
	for _, item := range env {
		if strings.HasPrefix(item, "TERM=") {
			out = append(out, "TERM=xterm-256color")
			hasTerm = true
			continue
		}
		out = append(out, item)
	}
	if !hasTerm {
		out = append(out, "TERM=xterm-256color")
	}
	return out
}
