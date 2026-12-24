package logic

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Native goto-definition using Trich's ctags tables.
//
// Trich loads TAGS.mjs (one JSON tag object per line inside `export let tags = [`)
// and also understands classic ctags TAGS/tags files. Every tags file and tag
// target is read through the confined workspace root with explicit byte bounds;
// tag paths that are absolute, traverse out, or resolve through an escaping
// symlink are rejected and never opened or echoed.

const (
	gotoTagsMaxBytes   = 8 << 20
	gotoSourceMaxBytes = 4 << 20
)

type gotoTagEntry struct {
	Name      string
	Path      string
	Pattern   string
	Line      int
	Col       int
	Kind      string
	Scope     string
	ScopeKind string
	Type      string
	Role      string
	EndLine   int
	EndCol    int
}

type gotoTagSource struct {
	Rel    string
	Format string
}

func trichWordByte(b byte) bool {
	return b == '.' || b == '_' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9')
}

// trichDefAt mirrors js/bred.mjs defAt: identifier characters are
// [._a-zA-Z0-9], extended around the byte at point (falling back to the byte
// before point so a cursor sitting just after a word still resolves it).
func trichDefAt(text string, point int) string {
	if text == "" {
		return ""
	}
	if point < 0 {
		point = 0
	}
	if point > len(text) {
		point = len(text)
	}
	idx := -1
	if point < len(text) && trichWordByte(text[point]) {
		idx = point
	} else if point > 0 && trichWordByte(text[point-1]) {
		idx = point - 1
	}
	if idx < 0 {
		return ""
	}
	start := idx
	for start > 0 && trichWordByte(text[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(text) && trichWordByte(text[end]) {
		end++
	}
	return text[start:end]
}

func readWorkspaceFileBounded(workRoot, rel string, max int64) ([]byte, error) {
	if _, err := validateRootRel(rel); err != nil {
		return nil, err
	}
	root, err := openConfinedRoot(workRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fd, _, oerr := root.openPathFollow(rel, syscall.O_RDONLY, 0)
	if oerr != nil {
		return nil, oerr
	}
	st, serr := fstatFd(fd)
	if serr != nil {
		_ = syscall.Close(fd)
		return nil, serr
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("not a regular file")
	}
	if st.Size < 0 || st.Size > max {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("file too large")
	}
	f := os.NewFile(uintptr(fd), rel)
	data, rerr := io.ReadAll(io.LimitReader(f, max+1))
	_ = f.Close()
	if rerr != nil {
		return nil, rerr
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("file too large")
	}
	return data, nil
}

func findWorkspaceTagSource(workRoot string) (gotoTagSource, bool) {
	candidates := []gotoTagSource{
		{Rel: "TAGS.mjs", Format: "mjs"},
		{Rel: "tags", Format: "classic"},
		{Rel: "TAGS", Format: "classic"},
	}
	for _, cand := range candidates {
		root, err := openConfinedRoot(workRoot)
		if err != nil {
			continue
		}
		st, serr := root.statPathFollow(cand.Rel)
		root.Close()
		if serr == nil && st.Mode&syscall.S_IFMT == syscall.S_IFREG {
			return cand, true
		}
	}
	return gotoTagSource{}, false
}

func cleanTagPattern(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if len(p) >= 2 && (p[0] == '/' || p[0] == '?') && p[len(p)-1] == p[0] {
		delim := p[0]
		p = p[1 : len(p)-1]
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			if p[i] == '\\' && i+1 < len(p) && p[i+1] == delim {
				b.WriteByte(delim)
				i++
				continue
			}
			b.WriteByte(p[i])
		}
		p = b.String()
	}
	return p
}

func parseTagsMjs(data []byte) []gotoTagEntry {
	out := []gotoTagEntry{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "{") == false {
			continue
		}
		line = strings.TrimSpace(strings.TrimSuffix(line, ","))
		var obj struct {
			Name      string `json:"name"`
			Path      string `json:"path"`
			Pattern   string `json:"pattern"`
			Kind      string `json:"kind"`
			Line      int    `json:"line"`
			Col       int    `json:"col"`
			Scope     string `json:"scope"`
			ScopeKind string `json:"scopeKind"`
			ScopeK2   string `json:"scope_kind"`
			Type      string `json:"_type"`
			Type2     string `json:"type"`
			Role      string `json:"role"`
			EndLine   int    `json:"end_line"`
			EndCol    int    `json:"end_col"`
		}
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if obj.Name == "" || obj.Path == "" {
			continue
		}
		pat := cleanTagPattern(obj.Pattern)
		if pat == "" && obj.Line <= 0 {
			continue
		}
		scopeKind := obj.ScopeKind
		if scopeKind == "" {
			scopeKind = obj.ScopeK2
		}
		typ := obj.Type
		if typ == "" {
			typ = obj.Type2
		}
		out = append(out, gotoTagEntry{
			Name: obj.Name, Path: obj.Path, Pattern: pat,
			Kind: obj.Kind, Line: obj.Line, Col: obj.Col,
			Scope: obj.Scope, ScopeKind: scopeKind,
			Type: typ, Role: obj.Role,
			EndLine: obj.EndLine, EndCol: obj.EndCol,
		})
	}
	return out
}

func unescapeCtagsField(raw string) string {
	if strings.Contains(raw, "\\") == false {
		return raw
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			switch raw[i] {
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'n':
				b.WriteByte('\n')
			default:
				b.WriteByte(raw[i])
			}
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func parseClassicTags(data []byte) []gotoTagEntry {
	out := []gotoTagEntry{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if line == "" || strings.HasPrefix(line, "!_") {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		name := unescapeCtagsField(parts[0])
		file := unescapeCtagsField(parts[1])
		rest := parts[2]
		if name == "" || file == "" || rest == "" {
			continue
		}
		var pat string
		lineNo := 0
		cmdEnd := 0
		if rest[0] == '/' || rest[0] == '?' {
			delim := rest[0]
			var b strings.Builder
			i := 1
			for i < len(rest) {
				if rest[i] == '\\' && i+1 < len(rest) {
					if rest[i+1] == delim {
						b.WriteByte(delim)
					} else {
						b.WriteByte('\\')
						b.WriteByte(rest[i+1])
					}
					i += 2
					continue
				}
				if rest[i] == delim {
					cmdEnd = i + 1
					break
				}
				b.WriteByte(rest[i])
				i++
			}
			pat = b.String()
		} else if rest[0] >= '0' && rest[0] <= '9' {
			j := 0
			for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
				j++
			}
			if n, err := strconv.Atoi(rest[:j]); err == nil {
				lineNo = n
			}
			cmdEnd = j
		}
		if pat == "" && lineNo <= 0 {
			continue
		}
		entry := gotoTagEntry{Name: name, Path: file, Pattern: pat, Line: lineNo}
		// Classic ctags extension fields after the ex command, separated by
		// tab or `;"`. Recognized fields: kind, scope, scopeKind, _type/type,
		// line, col, role, end_line/end_col.
		if cmdEnd > 0 && cmdEnd < len(rest) {
			ext := strings.TrimPrefix(rest[cmdEnd:], "\"")
			ext = strings.TrimPrefix(ext, ";")
			for _, field := range strings.Split(ext, "\t") {
				field = strings.TrimSpace(field)
				field = strings.TrimPrefix(field, "\"")
				if field == "" {
					continue
				}
				kv := strings.SplitN(field, ":", 2)
				if len(kv) != 2 {
					if entry.Kind == "" && len(field) == 1 &&
						strings.ContainsRune("fmdscgveptxulz", rune(field[0])) {
						entry.Kind = field
					}
					continue
				}
				key := strings.ToLower(strings.TrimSpace(kv[0]))
				val := unescapeCtagsField(strings.TrimSpace(kv[1]))
				switch key {
				case "kind":
					if entry.Kind == "" {
						entry.Kind = val
					}
				case "scope":
					entry.Scope = val
				case "scopekind", "scope_kind":
					entry.ScopeKind = val
				case "_type", "type":
					entry.Type = val
				case "line":
					if n, err := strconv.Atoi(val); err == nil && n > 0 && entry.Line <= 0 {
						entry.Line = n
					}
				case "col", "column":
					if n, err := strconv.Atoi(val); err == nil && n > 0 {
						entry.Col = n
					}
				case "role":
					entry.Role = val
				case "end_line":
					if n, err := strconv.Atoi(val); err == nil && n > 0 {
						entry.EndLine = n
					}
				case "end_col":
					if n, err := strconv.Atoi(val); err == nil && n > 0 {
						entry.EndCol = n
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

func normalizeTagPath(raw string) (string, bool) {
	if raw == "" || servicePathHasControl(raw) {
		return "", false
	}
	if len(raw) >= 2 && isAlphaASCII(raw[0]) && raw[1] == ':' {
		return "", false
	}
	clean := path.Clean(filepath.ToSlash(raw))
	if clean == "." || clean == "" || isEphemeralAliasPath(clean) {
		return "", false
	}
	return clean, true
}

func lookupTrichTag(tags []gotoTagEntry, word string) (gotoTagEntry, bool) {
	if strings.Contains(word, ".") {
		split := strings.Split(word, ".")
		if len(split) >= 2 {
			needle := "/" + strings.ToLower(split[0]) + "."
			for _, t := range tags {
				p := "/" + strings.ToLower(filepath.ToSlash(t.Path))
				if t.Name == split[1] && strings.Contains(p, needle) {
					return t, true
				}
			}
		}
	}
	for _, t := range tags {
		if t.Name == word {
			return t, true
		}
	}
	return gotoTagEntry{}, false
}

func tagPatternMatcher(pattern string) func(string) bool {
	pat := strings.TrimSpace(pattern)
	if pat == "" {
		return nil
	}
	re, _ := regexp.Compile(pat)
	literal := pat
	anchoredStart := false
	anchoredEnd := false
	if strings.HasPrefix(literal, "^") {
		anchoredStart = true
		literal = literal[1:]
	}
	if strings.HasSuffix(literal, "$") {
		anchoredEnd = true
		literal = literal[:len(literal)-1]
	}
	return func(line string) bool {
		litMatch := false
		if literal == "" {
			litMatch = anchoredStart && anchoredEnd && line == ""
		} else if anchoredStart && anchoredEnd {
			litMatch = line == literal
		} else if anchoredStart {
			litMatch = strings.HasPrefix(line, literal)
		} else if anchoredEnd {
			litMatch = strings.HasSuffix(line, literal)
		} else {
			litMatch = strings.Contains(line, literal)
		}
		if litMatch {
			return true
		}
		return re != nil && re.MatchString(line)
	}
}

func isTagBoundaryByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') || b == '_'
}

func tagNameColumn(line, name string) int {
	if name == "" || line == "" {
		return 1
	}
	fallback := -1
	pos := 0
	for pos <= len(line) {
		i := strings.Index(line[pos:], name)
		if i < 0 {
			break
		}
		bi := pos + i
		before := bi > 0 && isTagBoundaryByte(line[bi-1])
		end := bi + len(name)
		after := end < len(line) && isTagBoundaryByte(line[end])
		if !before && !after {
			return utf8.RuneCountInString(line[:bi]) + 1
		}
		if fallback < 0 {
			fallback = bi
		}
		if len(name) == 0 {
			break
		}
		pos = end
	}
	if fallback >= 0 {
		return utf8.RuneCountInString(line[:fallback]) + 1
	}
	return 1
}

func resolveTagPosition(workRoot string, tag gotoTagEntry) (int, int, string) {
	rel, ok := normalizeTagPath(tag.Path)
	if ok == false {
		return 0, 0, "tag_path_escapes"
	}
	data, err := readWorkspaceFileBounded(workRoot, rel, gotoSourceMaxBytes)
	if err != nil {
		return 0, 0, "tag_unreadable"
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	lineNo := 0
	if tag.Line > 0 && tag.Line <= len(lines) {
		lineNo = tag.Line
	} else if match := tagPatternMatcher(tag.Pattern); match != nil {
		for i, line := range lines {
			if match(line) {
				lineNo = i + 1
				break
			}
		}
	}
	if lineNo <= 0 || lineNo > len(lines) {
		return 0, 0, "tag_not_found"
	}
	line := lines[lineNo-1]
	return lineNo, tagNameColumn(line, tag.Name), ""
}

func (s *contextService) handleGotoDefinition(req *JsonVal, id any, audit *auditMeta) {
	s.handleLegacyGotoDefinition(req, id, audit)
}
