package logic

// Dependency-free versioned JSON profile/global store (stdlib only) matching
// bin/trich-profile-store.mjs. Used by the Go launcher (085) so no
// Node/node:sqlite process is needed to read or save launch state.
//
// On-disk format: trich-profile-store/v1 JSON, one file per scope:
//   profile.json (scope=profile, profile=<Name>, meta, opt, state, window, legacy)
//   global.json  (scope=global, meta, opt, legacy)
// Security: lstat regular/non-symlink/current-uid/0600-like checks, explicit
// lock file (O_CREAT|O_EXCL with stale pid breaking, compatible with the Node
// implementation), atomic temp+fsync+rename+dir fsync, bounded keys/depth/
// nodes/strings. Legacy profile.db/global.db must be migrated explicitly with
// native Go migration (trich-profile migrate); opening refuses to shadow them.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	ProfileStoreSchema          = "trich-profile-store/v1"
	ProfileStoreMetaVersion     = "1"
	ProfileStoreProfileFilename = "profile.json"
	ProfileStoreGlobalFilename  = "global.json"
	LegacyProfileDBFilename     = "profile.db"
	LegacyGlobalDBFilename      = "global.db"
	LegacyBackupSuffix          = ".bak"
	StoreLockSuffix             = ".lock"
	ProfileStoreMaxBytes        = 4 * 1024 * 1024
	ProfileStoreMaxKey          = 256
	ProfileStoreMaxDepth        = 32
	ProfileStoreMaxNodes        = 100000
	ProfileStoreMaxMapKeys      = 4096
	ProfileStoreMaxString       = 1024 * 1024
	StoreLockTimeout            = 10 * time.Second
	ProfileStoreMaxAssistWidth  = int64(1000)
	maxSafeInteger              = int64(9007199254740991)
)

var (
	storeProfileNamePattern = regexp.MustCompile(`^[A-Z][a-z]+$`)
	storeWindowsFields      = map[string]bool{"width": true, "height": true, "maximized": true, "fullscreen": true, "bounds": true, "assist": true, "assist_width": true}
	storeBoundsFields       = map[string]bool{"x": true, "y": true, "width": true, "height": true}
)

type StoreWindowBounds struct {
	X      int64 `json:"x"`
	Y      int64 `json:"y"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

type StoreWindow struct {
	Width       int64              `json:"width"`
	Height      int64              `json:"height"`
	Maximized   bool               `json:"maximized"`
	Fullscreen  bool               `json:"fullscreen"`
	Bounds      *StoreWindowBounds `json:"bounds,omitempty"`
	Assist      bool               `json:"assist,omitempty"`
	AssistWidth int64              `json:"assist_width,omitempty"`
}

type ProfileStoreDoc struct {
	Schema  string
	Scope   string
	Profile string
	Meta    map[string]string
	Opt     map[string]json.RawMessage
	State   map[string]json.RawMessage
	Window  *StoreWindow
	Legacy  json.RawMessage
}

type StoreChange struct {
	Key   string
	Value any
}

type StoreManyChanges struct {
	Opt   []StoreChange
	State []StoreChange
}

type ProfileStore struct {
	mu      sync.Mutex
	path    string
	scope   string
	profile string
	closed  bool
}

func ValidateStoreProfileName(name string) error {
	if name == "" || len(name) > 256 || !storeProfileNamePattern.MatchString(name) {
		return errors.New("invalid profile name (expected ^[A-Z][a-z]+$)")
	}
	return nil
}

func validateStoreKeyGo(key string) error {
	if key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
		return errors.New("invalid store key")
	}
	return nil
}

func storeLabel(scope string) (file, dir string) {
	if scope == "global" {
		return "global option store", "global option store directory"
	}
	return "profile store", "profile directory"
}

func storeCorruptErr(scope string) error {
	if scope == "global" {
		return errors.New("global option store is corrupt or invalid")
	}
	return errors.New("profile store is corrupt or invalid")
}

func storeMigrationErr(scope string) error {
	if scope == "global" {
		return errors.New("legacy global option database requires migration; run trich-profile migrate --global first")
	}
	return errors.New("legacy profile database requires migration; run trich-profile migrate first")
}

func storeModeText(mode os.FileMode) string {
	return fmt.Sprintf("%03o", mode.Perm())
}

func validateStoreStatGo(fi os.FileInfo, scope, label string, expectDir bool) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must not be a symlink", label)
	}
	if expectDir {
		if !fi.IsDir() {
			return fmt.Errorf("%s must be a directory", label)
		}
	} else if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", label)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		if int(st.Uid) != os.Getuid() {
			return fmt.Errorf("%s is not owned by the current user", label)
		}
	}
	perm := fi.Mode().Perm()
	if scope == "global" {
		if perm&0o022 != 0 {
			if expectDir {
				return fmt.Errorf("%s permissions are unsafe (expected 0700)", label)
			}
			return fmt.Errorf("%s permissions are unsafe (expected 0600)", label)
		}
		if perm&0o077 != 0 {
			if expectDir {
				return fmt.Errorf("%s permissions are unsafe (expected 0700)", label)
			}
			return fmt.Errorf("%s permissions are unsafe (expected 0600)", label)
		}
	} else if perm&0o022 != 0 {
		return fmt.Errorf("%s is group/other writable (refusing unsafe permissions)", label)
	}
	return nil
}

func validateStoreDirGo(dir, scope string) (bool, error) {
	label := "profile directory"
	if scope == "global" {
		label = "global option store directory"
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("cannot inspect %s", label)
	}
	if err := validateStoreStatGo(fi, scope, label, true); err != nil {
		return true, err
	}
	return true, nil
}

func ensureStoreDirGo(dir, scope string) error {
	label := "profile directory"
	if scope == "global" {
		label = "global option store directory"
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("cannot inspect %s", label)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("cannot create %s", label)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("cannot create %s", label)
		}
		fi, err = os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("cannot inspect %s", label)
		}
	}
	if scope == "global" {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s must not be a symlink", label)
		}
		if !fi.IsDir() {
			return fmt.Errorf("%s must be a directory", label)
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
			return fmt.Errorf("%s is not owned by the current user", label)
		}
		if fi.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s permissions are unsafe (expected 0700)", label)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(dir, 0o700); err != nil {
				return fmt.Errorf("cannot tighten %s permissions", label)
			}
			fi, err = os.Lstat(dir)
			if err != nil {
				return fmt.Errorf("cannot inspect %s", label)
			}
		}
	}
	return validateStoreStatGo(fi, scope, label, true)
}

func storeLegacyExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, errors.New("cannot inspect legacy store")
}

func storeBoundsState() *struct {
	nodes int
} {
	return &struct{ nodes int }{}
}

func validateStoreBoundsGo(v any, state *struct{ nodes int }, depth int) error {
	if depth > ProfileStoreMaxDepth {
		return errors.New("store contains oversized or invalid data")
	}
	state.nodes++
	if state.nodes > ProfileStoreMaxNodes {
		return errors.New("store contains oversized or invalid data")
	}
	switch x := v.(type) {
	case nil, bool:
		return nil
	case string:
		if len(x) > ProfileStoreMaxString {
			return errors.New("store contains oversized or invalid data")
		}
		return nil
	case json.Number, float64:
		return nil
	case []any:
		if len(x) > ProfileStoreMaxNodes {
			return errors.New("store contains oversized or invalid data")
		}
		for _, item := range x {
			if err := validateStoreBoundsGo(item, state, depth+1); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		if len(x) > ProfileStoreMaxMapKeys {
			return errors.New("store contains oversized or invalid data")
		}
		for key, item := range x {
			if key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
				return errors.New("store contains oversized or invalid data")
			}
			if err := validateStoreBoundsGo(item, state, depth+1); err != nil {
				return err
			}
		}
		return nil
	default:
		return errors.New("store contains oversized or invalid data")
	}
}

func decodeStoreValueGo(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("invalid JSON value")
	}
	return v, nil
}

func validateStoreRawValueGo(raw json.RawMessage) error {
	v, err := decodeStoreValueGo(raw)
	if err != nil {
		return err
	}
	return validateStoreBoundsGo(v, storeBoundsState(), 0)
}

func encodeJSONNoEscapeGo(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	return b, nil
}

func safeIntGo(raw json.RawMessage) (int64, error) {
	v, err := decodeStoreValueGo(raw)
	if err != nil {
		return 0, err
	}
	num, ok := v.(json.Number)
	if !ok {
		return 0, errors.New("invalid number")
	}
	if n, err := strconv.ParseInt(string(num), 10, 64); err == nil {
		if n < -maxSafeInteger || n > maxSafeInteger {
			return 0, errors.New("invalid number")
		}
		return n, nil
	}
	f, err := strconv.ParseFloat(string(num), 64)
	if err != nil || f != float64(int64(f)) {
		return 0, errors.New("invalid number")
	}
	n := int64(f)
	if n < -maxSafeInteger || n > maxSafeInteger {
		return 0, errors.New("invalid number")
	}
	return n, nil
}

func parseStoreWindowRawGo(raw json.RawMessage) (*StoreWindow, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("invalid window state")
	}
	for key := range fields {
		if !storeWindowsFields[key] {
			return nil, errors.New("invalid window state")
		}
	}
	getInt := func(name string, positive bool) (int64, error) {
		val, ok := fields[name]
		if !ok {
			return 0, errors.New("missing window field")
		}
		n, err := safeIntGo(val)
		if err != nil {
			return 0, err
		}
		if positive && n <= 0 {
			return 0, errors.New("invalid window dimension")
		}
		return n, nil
	}
	getBool := func(name string) (bool, error) {
		val, ok := fields[name]
		if !ok {
			return false, errors.New("missing window field")
		}
		var b bool
		if err := json.Unmarshal(val, &b); err != nil {
			return false, err
		}
		return b, nil
	}
	width, err := getInt("width", true)
	if err != nil {
		return nil, err
	}
	height, err := getInt("height", true)
	if err != nil {
		return nil, err
	}
	maximized, err := getBool("maximized")
	if err != nil {
		return nil, err
	}
	fullscreen, err := getBool("fullscreen")
	if err != nil {
		return nil, err
	}
	w := &StoreWindow{Width: width, Height: height, Maximized: maximized, Fullscreen: fullscreen}
	if rawAssist, ok := fields["assist"]; ok {
		if string(bytes.TrimSpace(rawAssist)) == "null" {
			return nil, errors.New("invalid window assist")
		}
		var b bool
		if err := json.Unmarshal(rawAssist, &b); err != nil {
			return nil, errors.New("invalid window assist")
		}
		w.Assist = b
	}
	if rawAssistWidth, ok := fields["assist_width"]; ok {
		n, err := safeIntGo(rawAssistWidth)
		if err != nil {
			return nil, errors.New("invalid window assist width")
		}
		if n < 0 || n > ProfileStoreMaxAssistWidth {
			return nil, errors.New("invalid window assist width")
		}
		w.AssistWidth = n
	}
	if rawBounds, ok := fields["bounds"]; ok {
		if string(bytes.TrimSpace(rawBounds)) == "null" {
			return nil, errors.New("invalid window bounds")
		}
		var bf map[string]json.RawMessage
		if err := json.Unmarshal(rawBounds, &bf); err != nil || bf == nil {
			return nil, errors.New("invalid window bounds")
		}
		for key := range bf {
			if !storeBoundsFields[key] {
				return nil, errors.New("invalid window bounds")
			}
		}
		bounds := &StoreWindowBounds{}
		for _, name := range []string{"x", "y", "width", "height"} {
			if _, ok := bf[name]; !ok {
				return nil, errors.New("missing window bounds field")
			}
		}
		var bErr error
		if bounds.X, bErr = safeIntGo(bf["x"]); bErr != nil {
			return nil, bErr
		}
		if bounds.Y, bErr = safeIntGo(bf["y"]); bErr != nil {
			return nil, bErr
		}
		if bounds.Width, bErr = safeIntGo(bf["width"]); bErr != nil || bounds.Width <= 0 {
			if bErr == nil {
				bErr = errors.New("invalid window bounds")
			}
			return nil, bErr
		}
		if bounds.Height, bErr = safeIntGo(bf["height"]); bErr != nil || bounds.Height <= 0 {
			if bErr == nil {
				bErr = errors.New("invalid window bounds")
			}
			return nil, bErr
		}
		w.Bounds = bounds
	}
	return w, nil
}

func validateWindowStructGo(w *StoreWindow) (*StoreWindow, error) {
	if w == nil {
		return nil, nil
	}
	if w.Width <= 0 || w.Width > maxSafeInteger || w.Height <= 0 || w.Height > maxSafeInteger {
		return nil, errors.New("invalid window dimensions")
	}
	if w.AssistWidth < 0 || w.AssistWidth > ProfileStoreMaxAssistWidth {
		return nil, errors.New("invalid window assist width")
	}
	out := &StoreWindow{Width: w.Width, Height: w.Height, Maximized: w.Maximized, Fullscreen: w.Fullscreen,
		Assist: w.Assist, AssistWidth: w.AssistWidth}
	if w.Bounds != nil {
		b := w.Bounds
		if b.Width <= 0 || b.Width > maxSafeInteger || b.Height <= 0 || b.Height > maxSafeInteger {
			return nil, errors.New("invalid window bounds")
		}
		if b.X < -maxSafeInteger || b.X > maxSafeInteger || b.Y < -maxSafeInteger || b.Y > maxSafeInteger {
			return nil, errors.New("invalid window bounds")
		}
		out.Bounds = &StoreWindowBounds{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
	}
	return out, nil
}

func validateStoreMetaGo(meta map[string]string, scope, profile string) (map[string]string, error) {
	if meta == nil {
		return nil, storeCorruptErr(scope)
	}
	out := make(map[string]string, len(meta))
	for key, value := range meta {
		if key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
			return nil, storeCorruptErr(scope)
		}
		if len(value) > ProfileStoreMaxString {
			return nil, storeCorruptErr(scope)
		}
		out[key] = value
	}
	if out["schema_version"] != ProfileStoreMetaVersion {
		return nil, storeCorruptErr(scope)
	}
	if scope == "global" {
		if out["scope"] != "global" {
			return nil, storeCorruptErr(scope)
		}
	} else if out["profile_name"] != profile {
		return nil, storeCorruptErr(scope)
	}
	return out, nil
}

func validateStoreRawMapGo(raw json.RawMessage, scope string) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, storeCorruptErr(scope)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, storeCorruptErr(scope)
	}
	if len(m) > ProfileStoreMaxMapKeys {
		return nil, storeCorruptErr(scope)
	}
	out := make(map[string]json.RawMessage, len(m))
	for key, value := range m {
		if key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
			return nil, storeCorruptErr(scope)
		}
		if err := validateStoreRawValueGo(value); err != nil {
			return nil, storeCorruptErr(scope)
		}
		cp := append(json.RawMessage(nil), value...)
		out[key] = cp
	}
	return out, nil
}

func ParseStoreDocumentGo(data []byte, scope, profile string) (*ProfileStoreDoc, error) {
	if len(data) > ProfileStoreMaxBytes {
		_, label := storeLabel(scope)
		_ = label
		file, _ := storeLabel(scope)
		return nil, fmt.Errorf("%s is too large", file)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return nil, storeCorruptErr(scope)
	}
	allowed := map[string]bool{"schema": true, "scope": true, "meta": true, "opt": true, "legacy": true}
	if scope == "profile" {
		for _, key := range []string{"profile", "state", "window"} {
			allowed[key] = true
		}
	}
	for key := range root {
		if !allowed[key] {
			return nil, storeCorruptErr(scope)
		}
	}
	var schema, docScope string
	if err := json.Unmarshal(root["schema"], &schema); err != nil || schema != ProfileStoreSchema {
		return nil, storeCorruptErr(scope)
	}
	if err := json.Unmarshal(root["scope"], &docScope); err != nil || docScope != scope {
		return nil, storeCorruptErr(scope)
	}
	var meta map[string]string
	if err := json.Unmarshal(root["meta"], &meta); err != nil {
		return nil, storeCorruptErr(scope)
	}
	meta, err := validateStoreMetaGo(meta, scope, profile)
	if err != nil {
		return nil, err
	}
	rawOpt, ok := root["opt"]
	if !ok {
		return nil, storeCorruptErr(scope)
	}
	opt, err := validateStoreRawMapGo(rawOpt, scope)
	if err != nil {
		return nil, err
	}
	doc := &ProfileStoreDoc{
		Schema: profileStoreSchemaConst(),
		Scope:  scope,
		Meta:   meta,
		Opt:    opt,
	}
	if scope == "profile" {
		var docProfile string
		if err := json.Unmarshal(root["profile"], &docProfile); err != nil || docProfile != profile {
			return nil, storeCorruptErr(scope)
		}
		doc.Profile = profile
		if rawState, ok := root["state"]; ok {
			state, err := validateStoreRawMapGo(rawState, scope)
			if err != nil {
				return nil, err
			}
			doc.State = state
		} else {
			doc.State = map[string]json.RawMessage{}
		}
		if rawWindow, ok := root["window"]; ok && string(bytes.TrimSpace(rawWindow)) != "null" {
			window, err := parseStoreWindowRawGo(rawWindow)
			if err != nil {
				return nil, storeCorruptErr(scope)
			}
			doc.Window = window
		}
	}
	if rawLegacy, ok := root["legacy"]; ok {
		var legacyMap map[string]json.RawMessage
		if err := json.Unmarshal(rawLegacy, &legacyMap); err != nil || legacyMap == nil {
			return nil, storeCorruptErr(scope)
		}
		if err := validateStoreRawValueGo(rawLegacy); err != nil {
			return nil, storeCorruptErr(scope)
		}
		doc.Legacy = append(json.RawMessage(nil), rawLegacy...)
	}
	return doc, nil
}

func profileStoreSchemaConst() string { return ProfileStoreSchema }

func storeWindowMapGo(w *StoreWindow) map[string]any {
	if w == nil {
		return nil
	}
	m := map[string]any{
		"width":      json.Number(strconv.FormatInt(w.Width, 10)),
		"height":     json.Number(strconv.FormatInt(w.Height, 10)),
		"maximized":  w.Maximized,
		"fullscreen": w.Fullscreen,
	}
	if w.Assist || w.AssistWidth > 0 {
		m["assist"] = w.Assist
		m["assist_width"] = json.Number(strconv.FormatInt(w.AssistWidth, 10))
	}
	if w.Bounds != nil {
		m["bounds"] = map[string]any{
			"x":      json.Number(strconv.FormatInt(w.Bounds.X, 10)),
			"y":      json.Number(strconv.FormatInt(w.Bounds.Y, 10)),
			"width":  json.Number(strconv.FormatInt(w.Bounds.Width, 10)),
			"height": json.Number(strconv.FormatInt(w.Bounds.Height, 10)),
		}
	}
	return m
}

func storeRawMapToAnyGo(raw map[string]json.RawMessage) (map[string]any, error) {
	out := make(map[string]any, len(raw))
	for key, value := range raw {
		v, err := decodeStoreValueGo(value)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	return out, nil
}

func SerializeStoreDocumentGo(doc *ProfileStoreDoc, scope, profile string) ([]byte, error) {
	if doc == nil {
		return nil, storeCorruptErr(scope)
	}
	if doc.Schema != ProfileStoreSchema && doc.Schema != "" {
		return nil, storeCorruptErr(scope)
	}
	if doc.Scope != "" && doc.Scope != scope {
		return nil, storeCorruptErr(scope)
	}
	meta, err := validateStoreMetaGo(doc.Meta, scope, profile)
	if err != nil {
		return nil, err
	}
	if doc.Opt == nil {
		return nil, storeCorruptErr(scope)
	}
	if len(doc.Opt) > ProfileStoreMaxMapKeys {
		return nil, storeCorruptErr(scope)
	}
	for key, value := range doc.Opt {
		if err := validateStoreKeyGo(key); err != nil {
			return nil, storeCorruptErr(scope)
		}
		if err := validateStoreRawValueGo(value); err != nil {
			return nil, storeCorruptErr(scope)
		}
	}
	out := map[string]any{
		"schema": ProfileStoreSchema,
		"scope":  scope,
		"meta":   meta,
	}
	optAny, err := storeRawMapToAnyGo(doc.Opt)
	if err != nil {
		return nil, storeCorruptErr(scope)
	}
	out["opt"] = optAny
	if scope == "profile" {
		if doc.Profile != "" && doc.Profile != profile {
			return nil, storeCorruptErr(scope)
		}
		out["profile"] = profile
		stateAny := map[string]any{}
		if doc.State != nil {
			if len(doc.State) > ProfileStoreMaxMapKeys {
				return nil, storeCorruptErr(scope)
			}
			for key, value := range doc.State {
				if err := validateStoreKeyGo(key); err != nil {
					return nil, storeCorruptErr(scope)
				}
				if err := validateStoreRawValueGo(value); err != nil {
					return nil, storeCorruptErr(scope)
				}
			}
			stateAny, err = storeRawMapToAnyGo(doc.State)
			if err != nil {
				return nil, storeCorruptErr(scope)
			}
		}
		out["state"] = stateAny
		window, err := validateWindowStructGo(doc.Window)
		if err != nil {
			return nil, storeCorruptErr(scope)
		}
		if window == nil {
			out["window"] = nil
		} else {
			out["window"] = storeWindowMapGo(window)
		}
	}
	if len(doc.Legacy) > 0 {
		var legacyMap map[string]json.RawMessage
		if err := json.Unmarshal(doc.Legacy, &legacyMap); err != nil || legacyMap == nil {
			return nil, storeCorruptErr(scope)
		}
		if err := validateStoreRawValueGo(doc.Legacy); err != nil {
			return nil, storeCorruptErr(scope)
		}
		v, err := decodeStoreValueGo(doc.Legacy)
		if err != nil {
			return nil, storeCorruptErr(scope)
		}
		out["legacy"] = v
	}
	b, err := encodeJSONNoEscapeGo(out)
	if err != nil {
		return nil, err
	}
	if len(b) > ProfileStoreMaxBytes {
		file, _ := storeLabel(scope)
		return nil, fmt.Errorf("%s is too large", file)
	}
	return b, nil
}

func InitialProfileStoreDoc(profile string) *ProfileStoreDoc {
	return &ProfileStoreDoc{
		Schema:  ProfileStoreSchema,
		Scope:   "profile",
		Profile: profile,
		Meta:    map[string]string{"schema_version": ProfileStoreMetaVersion, "profile_name": profile},
		Opt:     map[string]json.RawMessage{},
		State:   map[string]json.RawMessage{},
	}
}

func InitialGlobalStoreDoc() *ProfileStoreDoc {
	return &ProfileStoreDoc{
		Schema: ProfileStoreSchema,
		Scope:  "global",
		Meta:   map[string]string{"schema_version": ProfileStoreMetaVersion, "scope": "global"},
		Opt:    map[string]json.RawMessage{},
	}
}

func readStoreDocumentGo(path, scope, profile string) (*ProfileStoreDoc, error) {
	fileLabel, _ := storeLabel(scope)
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot inspect %s", fileLabel)
	}
	if err := validateStoreStatGo(fi, scope, fileLabel, false); err != nil {
		return nil, err
	}
	if fi.Size() > ProfileStoreMaxBytes {
		return nil, fmt.Errorf("%s is too large", fileLabel)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if err == syscall.ELOOP || err == syscall.ENOTDIR {
			return nil, fmt.Errorf("%s must be a regular non-symlink file", fileLabel)
		}
		if err == syscall.ENOENT {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot open %s", fileLabel)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("cannot inspect %s", fileLabel)
	}
	if err := validateStoreStatGo(fst, scope, fileLabel, false); err != nil {
		return nil, err
	}
	sfi, _ := fi.Sys().(*syscall.Stat_t)
	sfs, _ := fst.Sys().(*syscall.Stat_t)
	if sfi != nil && sfs != nil && (sfi.Dev != sfs.Dev || sfi.Ino != sfs.Ino) {
		return nil, fmt.Errorf("%s changed while opening", fileLabel)
	}
	if fst.Size() > ProfileStoreMaxBytes {
		return nil, fmt.Errorf("%s is too large", fileLabel)
	}
	data, err := io.ReadAll(io.LimitReader(f, ProfileStoreMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read %s", fileLabel)
	}
	if len(data) > ProfileStoreMaxBytes {
		return nil, fmt.Errorf("%s is too large", fileLabel)
	}
	return ParseStoreDocumentGo(data, scope, profile)
}

func storeProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if pid == os.Getpid() {
		return true
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	if err == syscall.ESRCH {
		return false
	}
	return true
}

func tryBreakStaleLockGo(lockPath string) (bool, error) {
	fi, err := os.Lstat(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, errors.New("cannot inspect store lock")
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("store lock must not be a symlink")
	}
	if !fi.Mode().IsRegular() {
		return false, errors.New("store lock is unsafe")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return false, errors.New("store lock is not owned by the current user")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return false, errors.New("store lock is group/other writable (refusing unsafe permissions)")
	}
	fd, err := syscall.Open(lockPath, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if err == syscall.ENOENT {
			return true, nil
		}
		return false, errors.New("cannot open store lock")
	}
	f := os.NewFile(uintptr(fd), lockPath)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return false, nil
	}
	fiSys, _ := fi.Sys().(*syscall.Stat_t)
	fstSys, _ := fst.Sys().(*syscall.Stat_t)
	if fiSys == nil || fstSys == nil || fiSys.Dev != fstSys.Dev || fiSys.Ino != fstSys.Ino || !fst.Mode().IsRegular() {
		return false, nil
	}
	text, _ := io.ReadAll(io.LimitReader(f, 64))
	trimmed := strings.TrimSpace(string(text))
	pid, parseErr := strconv.Atoi(trimmed)
	if parseErr == nil && pid > 0 && storeProcessAlive(pid) {
		return false, nil
	}
	if parseErr != nil || pid <= 0 {
		age := time.Since(fi.ModTime())
		if age < 5*time.Second {
			return false, nil
		}
	}
	cur, err := os.Lstat(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, nil
	}
	curSys, _ := cur.Sys().(*syscall.Stat_t)
	if curSys == nil || fiSys == nil || curSys.Dev != fiSys.Dev || curSys.Ino != fiSys.Ino {
		return false, nil
	}
	if err := os.Remove(lockPath); err != nil {
		return false, nil
	}
	return true, nil
}

func acquireStoreLockGo(storePath string) (func(), error) {
	lockPath := storePath + StoreLockSuffix
	deadline := time.Now().Add(StoreLockTimeout)
	for {
		fd, err := syscall.Open(lockPath, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if err == nil {
			f := os.NewFile(uintptr(fd), lockPath)
			fst, statErr := f.Stat()
			if statErr != nil {
				f.Close()
				_ = os.Remove(lockPath)
				return nil, errors.New("cannot write store lock")
			}
			if err := validateStoreStatGo(fst, "profile", "store lock", false); err != nil {
				f.Close()
				_ = os.Remove(lockPath)
				return nil, err
			}
			_ = f.Chmod(0o600)
			line := []byte(strconv.Itoa(os.Getpid()) + "\n")
			if _, err := f.Write(line); err != nil {
				f.Close()
				_ = os.Remove(lockPath)
				return nil, errors.New("cannot write store lock")
			}
			_ = f.Sync()
			f.Close()
			lockStat, err := os.Lstat(lockPath)
			if err != nil {
				_ = os.Remove(lockPath)
				return nil, errors.New("cannot write store lock")
			}
			lockSys, _ := lockStat.Sys().(*syscall.Stat_t)
			release := func() {
				cur, err := os.Lstat(lockPath)
				if err != nil {
					return
				}
				curSys, _ := cur.Sys().(*syscall.Stat_t)
				if cur.Mode().IsRegular() && curSys != nil && lockSys != nil && curSys.Dev == lockSys.Dev && curSys.Ino == lockSys.Ino {
					_ = os.Remove(lockPath)
				}
			}
			return release, nil
		}
		if err == syscall.EEXIST {
			broke, berr := tryBreakStaleLockGo(lockPath)
			if berr != nil {
				return nil, berr
			}
			if broke {
				continue
			}
			if time.Now().After(deadline) {
				return nil, errors.New("store is locked by another writer")
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if err == syscall.ELOOP {
			return nil, errors.New("store lock must not be a symlink")
		}
		return nil, errors.New("cannot create store lock")
	}
}

func fsyncDirGo(dir string) {
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	_ = syscall.Fsync(fd)
	_ = syscall.Close(fd)
}

func atomicWriteStoreDocumentGo(path string, doc *ProfileStoreDoc, scope, profile string) error {
	fileLabel, _ := storeLabel(scope)
	data, err := SerializeStoreDocumentGo(doc, scope, profile)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil {
		if err := validateStoreStatGo(fi, scope, fileLabel, false); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot inspect %s", fileLabel)
	}
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	var temp string
	var fd int
	opened := false
	for attempt := 0; attempt < 16; attempt++ {
		var rnd [6]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return fmt.Errorf("cannot create temporary %s", fileLabel)
		}
		temp = filepath.Join(dir, "."+base+".tmp-"+strconv.Itoa(os.Getpid())+"-"+hex.EncodeToString(rnd[:]))
		fd, err = syscall.Open(temp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
		if err == nil {
			opened = true
			break
		}
		if err == syscall.EEXIST {
			continue
		}
		return fmt.Errorf("cannot create temporary %s", fileLabel)
	}
	if !opened {
		return fmt.Errorf("cannot create temporary %s", fileLabel)
	}
	cleanup := func() {
		_ = os.Remove(temp)
	}
	f := os.NewFile(uintptr(fd), temp)
	fst, err := f.Stat()
	if err != nil {
		f.Close()
		cleanup()
		return fmt.Errorf("cannot write %s", fileLabel)
	}
	if err := validateStoreStatGo(fst, scope, fileLabel, false); err != nil {
		f.Close()
		cleanup()
		return err
	}
	_ = f.Chmod(0o600)
	offset := 0
	for offset < len(data) {
		n, werr := f.Write(data[offset:])
		if werr != nil || n <= 0 {
			f.Close()
			cleanup()
			return fmt.Errorf("cannot write %s", fileLabel)
		}
		offset += n
	}
	if err := f.Sync(); err != nil {
		f.Close()
		cleanup()
		return fmt.Errorf("cannot write %s", fileLabel)
	}
	if fst2, err := f.Stat(); err != nil {
		f.Close()
		cleanup()
		return fmt.Errorf("cannot write %s", fileLabel)
	} else if err := validateStoreStatGo(fst2, scope, fileLabel, false); err != nil {
		f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return fmt.Errorf("cannot write %s", fileLabel)
	}
	if err := os.Rename(temp, path); err != nil {
		cleanup()
		return fmt.Errorf("cannot write %s", fileLabel)
	}
	fsyncDirGo(dir)
	return nil
}

func ensureStoreGo(path, scope, profile string) error {
	fileLabel, _ := storeLabel(scope)
	_ = fileLabel
	dir := filepath.Dir(path)
	if err := ensureStoreDirGo(dir, scope); err != nil {
		return err
	}
	release, err := acquireStoreLockGo(path)
	if err != nil {
		return err
	}
	defer release()
	current, err := readStoreDocumentGo(path, scope, profile)
	if err != nil {
		return err
	}
	if current != nil {
		return nil
	}
	legacy := LegacyProfileDBFilename
	if scope == "global" {
		legacy = LegacyGlobalDBFilename
	}
	exists, err := storeLegacyExists(filepath.Join(dir, legacy))
	if err != nil {
		return err
	}
	if exists {
		return storeMigrationErr(scope)
	}
	if scope == "global" {
		return atomicWriteStoreDocumentGo(path, InitialGlobalStoreDoc(), scope, profile)
	}
	return atomicWriteStoreDocumentGo(path, InitialProfileStoreDoc(profile), scope, profile)
}

func mutateStoreDocumentGo(path, scope, profile string, mutator func(*ProfileStoreDoc) (bool, any, error)) (any, error) {
	release, err := acquireStoreLockGo(path)
	if err != nil {
		return nil, err
	}
	defer release()
	doc, err := readStoreDocumentGo(path, scope, profile)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		legacy := LegacyProfileDBFilename
		if scope == "global" {
			legacy = LegacyGlobalDBFilename
		}
		exists, err := storeLegacyExists(filepath.Join(filepath.Dir(path), legacy))
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, storeMigrationErr(scope)
		}
		if scope == "global" {
			doc = InitialGlobalStoreDoc()
		} else {
			doc = InitialProfileStoreDoc(profile)
		}
	}
	changed, result, err := mutator(doc)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := atomicWriteStoreDocumentGo(path, doc, scope, profile); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func encodeStoreValueGo(key string, value any) (json.RawMessage, error) {
	if err := validateStoreKeyGo(key); err != nil {
		return nil, err
	}
	b, err := encodeJSONNoEscapeGo(value)
	if err != nil {
		return nil, errors.New("value is not JSON-serializable")
	}
	if err := validateStoreRawValueGo(b); err != nil {
		return nil, errors.New("value exceeds store bounds")
	}
	return json.RawMessage(b), nil
}

func decodeStoreRawJSON(raw json.RawMessage) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func newProfileStoreHandle(path, scope, profile string) *ProfileStore {
	return &ProfileStore{path: path, scope: scope, profile: profile}
}

func EnsureProfileStore(dir, profile string) (*ProfileStore, error) {
	if err := ValidateStoreProfileName(profile); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, ProfileStoreProfileFilename)
	if err := ensureStoreGo(path, "profile", profile); err != nil {
		return nil, err
	}
	return newProfileStoreHandle(path, "profile", profile), nil
}

func EnsureGlobalStore(path string) (*ProfileStore, error) {
	if err := ensureStoreGo(path, "global", ""); err != nil {
		return nil, err
	}
	return newProfileStoreHandle(path, "global", ""), nil
}

// ReadProfileStore returns the parsed profile store without creating or
// writing anything. It returns nil, nil when the directory/store is absent,
// and a migration error when only legacy profile.db exists.
func ReadProfileStore(dir, profile string) (*ProfileStoreDoc, error) {
	if err := ValidateStoreProfileName(profile); err != nil {
		return nil, err
	}
	exists, err := validateStoreDirGo(dir, "profile")
	if err != nil {
		return nil, err
	}
	if !exists {
		legacy, lerr := storeLegacyExists(filepath.Join(dir, LegacyProfileDBFilename))
		if lerr != nil {
			return nil, lerr
		}
		if legacy {
			return nil, storeMigrationErr("profile")
		}
		return nil, nil
	}
	path := filepath.Join(dir, ProfileStoreProfileFilename)
	doc, err := readStoreDocumentGo(path, "profile", profile)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		legacy, lerr := storeLegacyExists(filepath.Join(dir, LegacyProfileDBFilename))
		if lerr != nil {
			return nil, lerr
		}
		if legacy {
			return nil, storeMigrationErr("profile")
		}
	}
	return doc, nil
}

func ReadGlobalStore(path string) (*ProfileStoreDoc, error) {
	dir := filepath.Dir(path)
	exists, err := validateStoreDirGo(dir, "global")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	doc, err := readStoreDocumentGo(path, "global", "")
	if err != nil {
		return nil, err
	}
	if doc == nil {
		legacy, lerr := storeLegacyExists(filepath.Join(dir, LegacyGlobalDBFilename))
		if lerr != nil {
			return nil, lerr
		}
		if legacy {
			return nil, storeMigrationErr("global")
		}
	}
	return doc, nil
}

func (s *ProfileStore) Path() string {
	return s.path
}

func (s *ProfileStore) Name() string {
	return s.profile
}

func (s *ProfileStore) Scope() string {
	return s.scope
}

func (s *ProfileStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *ProfileStore) assertOpenLocked() error {
	if s.closed {
		return errors.New("profile store is closed")
	}
	return nil
}

func (s *ProfileStore) currentDocLocked() (*ProfileStoreDoc, error) {
	doc, err := readStoreDocumentGo(s.path, s.scope, s.profile)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, storeCorruptErr(s.scope)
	}
	return doc, nil
}

func (s *ProfileStore) GetOpt(key string) (any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, false, err
	}
	if err := validateStoreKeyGo(key); err != nil {
		return nil, false, err
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return nil, false, err
	}
	raw, ok := doc.Opt[key]
	if !ok {
		return nil, false, nil
	}
	v, err := decodeStoreRawJSON(raw)
	if err != nil {
		return nil, false, storeCorruptErr(s.scope)
	}
	return v, true, nil
}

func (s *ProfileStore) SetOpt(key string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return err
	}
	raw, err := encodeStoreValueGo(key, value)
	if err != nil {
		return err
	}
	_, err = mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		doc.Opt[key] = raw
		return true, nil, nil
	})
	return err
}

func (s *ProfileStore) DeleteOpt(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return false, err
	}
	if err := validateStoreKeyGo(key); err != nil {
		return false, err
	}
	res, err := mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		if _, ok := doc.Opt[key]; !ok {
			return false, false, nil
		}
		delete(doc.Opt, key)
		return true, true, nil
	})
	if err != nil {
		return false, err
	}
	return res.(bool), nil
}

func (s *ProfileStore) ListOpt() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, err
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(doc.Opt))
	for key, raw := range doc.Opt {
		v, err := decodeStoreRawJSON(raw)
		if err != nil {
			return nil, storeCorruptErr(s.scope)
		}
		out[key] = v
	}
	return out, nil
}

func (s *ProfileStore) GetState(key string) (any, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, false, err
	}
	if s.scope != "profile" {
		return nil, false, errors.New("state is only available for profiles")
	}
	if err := validateStoreKeyGo(key); err != nil {
		return nil, false, err
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return nil, false, err
	}
	raw, ok := doc.State[key]
	if !ok {
		return nil, false, nil
	}
	v, err := decodeStoreRawJSON(raw)
	if err != nil {
		return nil, false, storeCorruptErr(s.scope)
	}
	return v, true, nil
}

func (s *ProfileStore) SetState(key string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return err
	}
	if s.scope != "profile" {
		return errors.New("state is only available for profiles")
	}
	raw, err := encodeStoreValueGo(key, value)
	if err != nil {
		return err
	}
	_, err = mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		if doc.State == nil {
			doc.State = map[string]json.RawMessage{}
		}
		doc.State[key] = raw
		return true, nil, nil
	})
	return err
}

func (s *ProfileStore) DeleteState(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return false, err
	}
	if s.scope != "profile" {
		return false, errors.New("state is only available for profiles")
	}
	if err := validateStoreKeyGo(key); err != nil {
		return false, err
	}
	res, err := mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		if _, ok := doc.State[key]; !ok {
			return false, false, nil
		}
		delete(doc.State, key)
		return true, true, nil
	})
	if err != nil {
		return false, err
	}
	return res.(bool), nil
}

func (s *ProfileStore) ListState() (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, err
	}
	if s.scope != "profile" {
		return nil, errors.New("state is only available for profiles")
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(doc.State))
	for key, raw := range doc.State {
		v, err := decodeStoreRawJSON(raw)
		if err != nil {
			return nil, storeCorruptErr(s.scope)
		}
		out[key] = v
	}
	return out, nil
}

func (s *ProfileStore) SetMany(changes StoreManyChanges) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return 0, err
	}
	if s.scope != "profile" && len(changes.State) > 0 {
		return 0, errors.New("state is only available for profiles")
	}
	type op struct {
		table string
		key   string
		raw   json.RawMessage
	}
	ops := make([]op, 0, len(changes.Opt)+len(changes.State))
	for _, change := range changes.Opt {
		raw, err := encodeStoreValueGo(change.Key, change.Value)
		if err != nil {
			return 0, err
		}
		ops = append(ops, op{"opt", change.Key, raw})
	}
	for _, change := range changes.State {
		raw, err := encodeStoreValueGo(change.Key, change.Value)
		if err != nil {
			return 0, err
		}
		ops = append(ops, op{"state", change.Key, raw})
	}
	if len(ops) == 0 {
		return 0, nil
	}
	_, err := mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		if doc.State == nil {
			doc.State = map[string]json.RawMessage{}
		}
		for _, o := range ops {
			if o.table == "opt" {
				doc.Opt[o.key] = o.raw
			} else {
				doc.State[o.key] = o.raw
			}
		}
		return true, nil, nil
	})
	if err != nil {
		return 0, err
	}
	return len(ops), nil
}

func (s *ProfileStore) GetWindow() (*StoreWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, err
	}
	if s.scope != "profile" {
		return nil, errors.New("window state is only available for profiles")
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return nil, err
	}
	return validateWindowStructGo(doc.Window)
}

func (s *ProfileStore) SetWindow(w *StoreWindow) (*StoreWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return nil, err
	}
	if s.scope != "profile" {
		return nil, errors.New("window state is only available for profiles")
	}
	normalized, err := validateWindowStructGo(w)
	if err != nil {
		return nil, err
	}
	if normalized == nil {
		return nil, errors.New("window state must be a JSON object")
	}
	_, err = mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		doc.Window = normalized
		return true, nil, nil
	})
	if err != nil {
		return nil, err
	}
	return validateWindowStructGo(normalized)
}

func (s *ProfileStore) ClearWindow() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return false, err
	}
	if s.scope != "profile" {
		return false, errors.New("window state is only available for profiles")
	}
	res, err := mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		if doc.Window == nil {
			return false, false, nil
		}
		doc.Window = nil
		return true, true, nil
	})
	if err != nil {
		return false, err
	}
	return res.(bool), nil
}

func (s *ProfileStore) GetMeta(key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return "", false, err
	}
	if err := validateStoreKeyGo(key); err != nil {
		return "", false, err
	}
	doc, err := s.currentDocLocked()
	if err != nil {
		return "", false, err
	}
	v, ok := doc.Meta[key]
	return v, ok, nil
}

func (s *ProfileStore) SetMeta(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpenLocked(); err != nil {
		return err
	}
	if err := validateStoreKeyGo(key); err != nil {
		return err
	}
	if len(value) > ProfileStoreMaxString {
		return errors.New("meta value is too large")
	}
	_, err := mutateStoreDocumentGo(s.path, s.scope, s.profile, func(doc *ProfileStoreDoc) (bool, any, error) {
		doc.Meta[key] = value
		return true, nil, nil
	})
	return err
}

// SaveProfileStoreDoc writes a complete validated profile store document
// atomically under the cross-process lock (used by tests/tools).
func SaveProfileStoreDoc(dir, profile string, doc *ProfileStoreDoc) error {
	if err := ValidateStoreProfileName(profile); err != nil {
		return err
	}
	path := filepath.Join(dir, ProfileStoreProfileFilename)
	if err := ensureStoreDirGo(dir, "profile"); err != nil {
		return err
	}
	release, err := acquireStoreLockGo(path)
	if err != nil {
		return err
	}
	defer release()
	return atomicWriteStoreDocumentGo(path, doc, "profile", profile)
}

func SaveGlobalStoreDoc(path string, doc *ProfileStoreDoc) error {
	dir := filepath.Dir(path)
	if err := ensureStoreDirGo(dir, "global"); err != nil {
		return err
	}
	release, err := acquireStoreLockGo(path)
	if err != nil {
		return err
	}
	defer release()
	return atomicWriteStoreDocumentGo(path, doc, "global", "")
}
