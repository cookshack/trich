package logic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func indexEntryForOrigin(ctx *symbolQueryCtx, o *symbolOrigin) *indexFile {
	if ctx == nil || ctx.index == nil || o == nil || o.abs == "" {
		return nil
	}
	entries := ctx.index.combinedEntries()
	for _, ent := range entries {
		if ent == nil {
			continue
		}
		if ent.canonAbs != "" && (ent.canonAbs == o.canon || ent.canonAbs == o.abs) {
			return ent
		}
	}
	return nil
}

func indexReadSource(ctx *symbolQueryCtx, absPath string) ([]byte, error) {
	if ctx != nil {
		canon := absPath
		if c, ok := resolveCanonicalAllowMissing(absPath); ok {
			canon = c
		}
		for _, b := range ctx.buffers {
			if b.Name == "" || strings.HasPrefix(b.Name, "*") {
				continue
			}
			babs := b.Name
			if !filepath.IsAbs(babs) {
				babs = filepath.Join(ctx.workAbs, filepath.FromSlash(b.Name))
			}
			babs = filepath.Clean(babs)
			bcanon := babs
			if c, ok := resolveCanonicalAllowMissing(babs); ok {
				bcanon = c
			}
			if babs == absPath || bcanon == canon || bcanon == absPath {
				if len(b.Text) <= indexMaxParseBytes {
					return []byte(b.Text), nil
				}
				return []byte(b.Text[:indexMaxParseBytes]), nil
			}
		}
	}
	return readPathBounded(absPath, indexMaxParseBytes)
}

func indexPathInsideAnyRoot(roots []symbolRoot, abs string) bool {
	clean := filepath.Clean(abs)
	for _, r := range roots {
		if pathInsideCanonical(r.Abs, clean) || pathInsideCanonical(r.Canon, clean) {
			return true
		}
	}
	return false
}

type compileCommandEntry struct {
	Directory string   `json:"directory"`
	Command   string   `json:"command"`
	Arguments []string `json:"arguments"`
	File      string   `json:"file"`
}

func compileCommandIncludeDirs(rootAbs string, roots []symbolRoot) []string {
	data, err := readPathBounded(filepath.Join(rootAbs, "compile_commands.json"), 1<<20)
	if err != nil {
		return nil
	}
	var entries []compileCommandEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for i, e := range entries {
		if i >= 256 {
			break
		}
		base := e.Directory
		if base == "" {
			base = rootAbs
		} else if !filepath.IsAbs(base) {
			base = filepath.Join(rootAbs, base)
		}
		args := e.Arguments
		if len(args) == 0 && e.Command != "" {
			args = strings.Fields(e.Command)
		}
		for j, a := range args {
			dir := ""
			if a == "-I" && j+1 < len(args) {
				dir = args[j+1]
			} else if strings.HasPrefix(a, "-I") && len(a) > 2 {
				dir = a[2:]
			}
			if dir == "" {
				continue
			}
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(base, filepath.FromSlash(dir))
			}
			dir = filepath.Clean(dir)
			if !indexPathInsideAnyRoot(roots, dir) {
				continue
			}
			if c, ok := resolveCanonicalAllowMissing(dir); ok {
				dir = c
			}
			if !seen[dir] {
				seen[dir] = true
				out = append(out, dir)
			}
			if len(out) >= 32 {
				return out
			}
		}
	}
	return out
}

func indexCanonicalFile(p string) (string, bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	c := filepath.Clean(p)
	if cc, ok := resolveCanonicalAllowMissing(c); ok {
		c = cc
	}
	return c, true
}

func indexCanonicalDir(p string) (string, bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return "", false
	}
	c := filepath.Clean(p)
	if cc, ok := resolveCanonicalAllowMissing(c); ok {
		c = cc
	}
	return c + "/", true
}

var jsResolveExtensions = []string{".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx"}

func resolveJSRelativeFile(baseDir, spec string) []string {
	p := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(spec)))
	var out []string
	if c, ok := indexCanonicalFile(p); ok {
		out = append(out, c)
	}
	for _, ext := range jsResolveExtensions {
		if c, ok := indexCanonicalFile(p + ext); ok {
			if len(out) == 0 || out[0] != c {
				out = append(out, c)
			}
		}
		if c, ok := indexCanonicalFile(filepath.Join(p, "index"+ext)); ok {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		if d, ok := indexCanonicalDir(p); ok {
			out = append(out, d)
		}
	}
	return out
}

type packageJSON struct {
	Name    string          `json:"name"`
	Main    string          `json:"main"`
	Module  string          `json:"module"`
	Exports json.RawMessage `json:"exports"`
}

func packageJSONExportStrings(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 6 || len(out) > 32 {
			return
		}
		switch t := v.(type) {
		case string:
			out = append(out, t)
		case []any:
			for _, e := range t {
				walk(e, depth+1)
			}
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(t[k], depth+1)
			}
		}
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		walk(v, 0)
	}
	return out
}

func readPackageJSON(rootAbs string) *packageJSON {
	data, err := readPathBounded(filepath.Join(rootAbs, "package.json"), 512<<10)
	if err != nil {
		return nil
	}
	var pj packageJSON
	if json.Unmarshal(data, &pj) != nil {
		return nil
	}
	return &pj
}

func resolveImportSpec(ctx *symbolQueryCtx, originAbs, originRootID, lang string, spec indexImport, order []symbolRoot, includeDirs []string) []string {
	var out []string
	originDir := filepath.Dir(originAbs)
	addFile := func(p string) {
		if c, ok := indexCanonicalFile(p); ok {
			for _, e := range out {
				if e == c {
					return
				}
			}
			if len(out) < 8 {
				out = append(out, c)
			}
		}
	}
	addDir := func(p string) {
		if c, ok := indexCanonicalDir(p); ok {
			for _, e := range out {
				if e == c || e == strings.TrimSuffix(c, "/") {
					return
				}
			}
			if len(out) < 8 {
				out = append(out, c)
			}
		}
	}
	switch lang {
	case "c":
		specPath := spec.Path
		if specPath == "" {
			return nil
		}
		if !spec.Angled {
			relPath := filepath.Clean(filepath.Join(originDir, filepath.FromSlash(specPath)))
			addFile(relPath)
			// Unsaved/new overlay header that has not reached disk yet.
			for _, ent := range ctx.index.combinedEntries() {
				if ent == nil {
					continue
				}
				if ent.canonAbs != "" && (ent.canonAbs == relPath || strings.TrimSuffix(ent.canonAbs, "/") == relPath) {
					addFile(ent.canonAbs)
				}
			}
		}
		for _, inc := range includeDirs {
			addFile(filepath.Join(inc, filepath.FromSlash(specPath)))
		}
		for _, r := range order {
			addFile(filepath.Join(r.Abs, "include", filepath.FromSlash(specPath)))
			addFile(filepath.Join(r.Abs, filepath.FromSlash(specPath)))
		}
		// Parent/nested roots: match indexed headers by include-relative suffix
		// (e.g. configured parent root owning gvm-libs/include/gvm/base/foo.h).
		for _, r := range order {
			rkey := symbolIndexRootKey(rootKeyCanon(r))
			for _, ent := range ctx.index.combinedEntries() {
				if ent == nil || ent.RootKey != rkey || ent.canonAbs == "" {
					continue
				}
				rel := ent.RootRelPath
				if rel == "include/"+specPath || strings.HasSuffix(rel, "/include/"+specPath) ||
					rel == specPath || strings.HasSuffix(rel, "/"+specPath) {
					addFile(ent.canonAbs)
				}
			}
		}
	case "go":
		specPath := spec.Path
		if strings.HasPrefix(specPath, "./") || strings.HasPrefix(specPath, "../") {
			addDir(filepath.Join(originDir, filepath.FromSlash(specPath)))
			return out
		}
		for _, r := range order {
			mod := readGoModulePath(r.Abs)
			if mod == "" {
				continue
			}
			if specPath == mod || strings.HasPrefix(specPath, mod+"/") {
				rel := strings.TrimPrefix(strings.TrimPrefix(specPath, mod), "/")
				target := r.Abs
				if rel != "" {
					target = filepath.Join(r.Abs, filepath.FromSlash(rel))
				}
				addDir(target)
			}
		}
	case "js":
		specPath := spec.Path
		if strings.HasPrefix(specPath, ".") {
			for _, c := range resolveJSRelativeFile(originDir, specPath) {
				if strings.HasSuffix(c, "/") {
					addDir(c)
				} else {
					addFile(c)
				}
			}
		} else if specPath != "" {
			for _, r := range order {
				pj := readPackageJSON(r.Abs)
				matched := false
				if pj != nil && pj.Name != "" {
					if specPath == pj.Name {
						matched = true
						sub := pj.Main
						if sub == "" {
							sub = pj.Module
						}
						if sub == "" {
							sub = "."
						}
						for _, c := range resolveJSRelativeFile(r.Abs, sub) {
							if strings.HasSuffix(c, "/") {
								addDir(c)
							} else {
								addFile(c)
							}
						}
						for _, ex := range packageJSONExportStrings(pj.Exports) {
							if strings.HasPrefix(ex, "./") {
								for _, c := range resolveJSRelativeFile(r.Abs, ex[2:]) {
									if strings.HasSuffix(c, "/") {
										addDir(c)
									} else {
										addFile(c)
									}
								}
							}
						}
					} else if strings.HasPrefix(specPath, pj.Name+"/") {
						matched = true
						sub := strings.TrimPrefix(specPath, pj.Name+"/")
						for _, c := range resolveJSRelativeFile(r.Abs, sub) {
							if strings.HasSuffix(c, "/") {
								addDir(c)
							} else {
								addFile(c)
							}
						}
					}
				}
				if !matched {
					for _, c := range resolveJSRelativeFile(r.Abs, specPath) {
						if strings.HasSuffix(c, "/") {
							addDir(c)
						} else {
							addFile(c)
						}
					}
					for _, c := range resolveJSRelativeFile(filepath.Join(r.Abs, "src"), specPath) {
						if strings.HasSuffix(c, "/") {
							addDir(c)
						} else {
							addFile(c)
						}
					}
				}
			}
		}
	case "python":
		specPath := spec.Path
		if specPath == "" {
			return nil
		}
		rest := specPath
		dots := 0
		for strings.HasPrefix(rest, ".") {
			dots++
			rest = rest[1:]
		}
		modRel := strings.ReplaceAll(rest, ".", "/")
		tryModule := func(base string) {
			if modRel == "" {
				addFile(filepath.Join(base, "__init__.py"))
				return
			}
			p := filepath.Join(base, filepath.FromSlash(modRel))
			addFile(p + ".py")
			addFile(filepath.Join(p, "__init__.py"))
		}
		if dots > 0 {
			base := originDir
			for i := 1; i < dots; i++ {
				base = filepath.Dir(base)
			}
			tryModule(base)
		} else {
			for _, r := range order {
				tryModule(r.Abs)
			}
			tryModule(originDir)
		}
	}
	return out
}

func resolveIndexOriginImports(ctx *symbolQueryCtx, o *symbolOrigin) {
	if ctx == nil || o == nil || o.abs == "" || ctx.index == nil || !ctx.index.isActive() {
		return
	}
	entries := ctx.index.combinedEntries()
	var originEnt *indexFile
	for _, ent := range entries {
		if ent != nil && ent.canonAbs != "" && (ent.canonAbs == o.canon || ent.canonAbs == o.abs) {
			originEnt = ent
			break
		}
	}
	lang := ""
	var imports []indexImport
	if originEnt != nil {
		lang = originEnt.Language
		imports = originEnt.Imports
	} else {
		lang = indexLanguageForPath(o.path)
		if lang == "" {
			return
		}
		if data, err := indexReadSource(ctx, o.abs); err == nil {
			imports = parseSourceIndex(lang, string(data)).Imports
		}
	}
	if lang == "" {
		return
	}
	order := rootSearchOrder(ctx.roots, o.rootID)
	originRoot := findRootByID(ctx.roots, o.rootID)
	var includeDirs []string
	if lang == "c" && originRoot != nil {
		includeDirs = compileCommandIncludeDirs(originRoot.Abs, ctx.roots)
	}
	addTarget := func(target string, level int) bool {
		if target == "" {
			return false
		}
		if target != strings.TrimSuffix(target, "/") && strings.HasSuffix(target, "/") {
			// directory prefix
			if _, ok := o.imports[target]; !ok {
				o.imports[target] = level
				o.importDirect = append(o.importDirect, target)
				return true
			}
			return false
		}
		canon := target
		if c, ok := resolveCanonicalAllowMissing(target); ok {
			canon = c
		}
		if _, ok := o.imports[canon]; ok {
			return false
		}
		o.imports[canon] = level
		o.importDirect = append(o.importDirect, canon)
		return true
	}
	for _, sp := range imports {
		if len(o.imports) > 256 {
			break
		}
		for _, t := range resolveImportSpec(ctx, o.abs, o.rootID, lang, sp, order, includeDirs) {
			addTarget(t, 2)
		}
	}
	// One-level transitive imports from direct resolved files.
	directCopy := append([]string(nil), o.importDirect...)
	for _, t := range directCopy {
		if len(o.imports) > 256 {
			break
		}
		if strings.HasSuffix(t, "/") {
			continue
		}
		data, err := indexReadSource(ctx, t)
		if err != nil || len(data) > 256<<10 {
			continue
		}
		tlang := indexLanguageForPath(t)
		if tlang == "" {
			tlang = lang
		}
		sub := parseSourceIndex(tlang, string(data))
		tRootID := originRootID(t, t, ctx.roots)
		tOrder := rootSearchOrder(ctx.roots, tRootID)
		for _, sp := range sub.Imports {
			for _, target := range resolveImportSpec(ctx, t, tRootID, tlang, sp, tOrder, includeDirs) {
				addTarget(target, 1)
			}
		}
	}
}

func classifyIndexOrigin(ctx *symbolQueryCtx, o *symbolOrigin, q SymbolQuery) {
	if ctx == nil || o == nil || ctx.index == nil || !ctx.index.isActive() {
		return
	}
	ent := indexEntryForOrigin(ctx, o)
	if ent == nil {
		return
	}
	if q.OriginLine > 0 && q.OriginCol > 0 {
		scope, kind := idxScopeAt(ent.Scopes, q.OriginLine, q.OriginCol)
		o.scope = scope
		o.scopeKind = kind
		// Locate the declaration/reference occurrence at the point.
		found := false
		for _, s := range ent.Symbols {
			if s.Line != q.OriginLine {
				continue
			}
			end := s.EndCol
			if end < s.Col {
				end = s.Col + len(s.Name) - 1
			}
			if q.OriginCol >= s.Col && q.OriginCol <= end+1 {
				o.expectedKind = s.Kind
				o.occurrenceKind = s.Role
				if s.Scope != "" {
					o.scope = s.Scope
					o.scopeKind = s.ScopeKind
				}
				found = true
				break
			}
		}
		if !found {
			for _, r := range ent.Refs {
				if r.Line != q.OriginLine {
					continue
				}
				end := r.EndCol
				if end < r.Col {
					end = r.Col + len(r.Name) - 1
				}
				if q.OriginCol >= r.Col && q.OriginCol <= end+1 {
					o.occurrenceKind = "reference"
					if r.Scope != "" {
						o.scope = r.Scope
					}
					if q.Word != "" {
						kind := indexBestKindForName(ctx.index.combinedEntries(), q.Word)
						if kind != "" {
							o.expectedKind = kind
						}
					}
					found = true
					break
				}
			}
		}
		if !found && q.Word != "" {
			// Cursor at identifier boundary not captured as ref (e.g. macro).
			if scope == "" && len(ent.Scopes) == 0 {
				o.occurrenceKind = "identifier"
			} else {
				o.occurrenceKind = "identifier"
			}
		}
	}
	_ = strings.TrimSpace
}
