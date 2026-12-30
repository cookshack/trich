//go:build cgo

package logic

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

func legacyCellString(c legacySQLiteCell) (string, bool) {
	if c.Kind != legacyCellText {
		return "", false
	}
	return c.Text, true
}

func legacySQLiteIsBusy(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := sqliteOperationCode(err); ok {
		if code == 5 || code == 6 {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "database is busy")
}

func legacySQLiteClassify(err error, label string) error {
	if legacySQLiteIsBusy(err) {
		return fmt.Errorf("legacy %s is busy; close other writers and retry", label)
	}
	return fmt.Errorf("legacy %s is corrupt or unreadable", label)
}

func legacyDecodeJSONText(text, scope string) (any, error) {
	label := "profile database"
	if scope == "global" {
		label = "global option store"
	}
	invalid := fmt.Errorf("legacy %s contains invalid stored JSON", label)
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, invalid
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, invalid
	}
	return value, nil
}

func legacyQuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func legacyHasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}

func legacyCellToJSON(c legacySQLiteCell, _ string) any {
	switch c.Kind {
	case legacyCellNull:
		return nil
	case legacyCellInt:
		if c.Int >= -maxSafeInteger && c.Int <= maxSafeInteger {
			return json.Number(strconv.FormatInt(c.Int, 10))
		}
		return strconv.FormatInt(c.Int, 10)
	case legacyCellFloat:
		if math.IsNaN(c.Float) || math.IsInf(c.Float, 0) {
			return nil
		}
		return c.Float
	case legacyCellBlob:
		return map[string]any{"base64": base64.StdEncoding.EncodeToString(c.Blob)}
	default:
		return c.Text
	}
}

func legacyRowsToJSON(rows []map[string]legacySQLiteCell, scope string) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		m := make(map[string]any, len(row))
		for key, cell := range row {
			m[key] = legacyCellToJSON(cell, scope)
		}
		out = append(out, m)
	}
	return out
}

func legacyFloatSafeInt(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
		return 0, false
	}
	const limit = float64(int64(1) << 53)
	if f >= limit || f <= -limit {
		return 0, false
	}
	return int64(f), true
}

func legacyNumberText(text string) (float64, bool) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func legacyCellNumber(c legacySQLiteCell) (float64, bool) {
	switch c.Kind {
	case legacyCellNull:
		return 0, true
	case legacyCellInt:
		return float64(c.Int), true
	case legacyCellFloat:
		return c.Float, true
	case legacyCellText:
		return legacyNumberText(c.Text)
	default:
		return 0, false
	}
}

func legacyCellIsOne(c legacySQLiteCell) bool {
	n, ok := legacyCellNumber(c)
	return ok && n == 1
}

func legacyCellSafeInt(c legacySQLiteCell) (int64, bool) {
	switch c.Kind {
	case legacyCellNull:
		return 0, true
	case legacyCellInt:
		if c.Int < -maxSafeInteger || c.Int > maxSafeInteger {
			return 0, false
		}
		return c.Int, true
	case legacyCellFloat:
		return legacyFloatSafeInt(c.Float)
	case legacyCellText:
		f, ok := legacyNumberText(c.Text)
		if !ok {
			return 0, false
		}
		return legacyFloatSafeInt(f)
	default:
		return 0, false
	}
}

func legacyJSONSafeInt(value any) (int64, bool) {
	num, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	raw := string(num)
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if n < -maxSafeInteger || n > maxSafeInteger {
			return 0, false
		}
		return n, true
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	return legacyFloatSafeInt(f)
}

func legacyValidateBounds(value any) (*StoreWindowBounds, bool) {
	m, ok := value.(map[string]any)
	if !ok || m == nil {
		return nil, false
	}
	for key := range m {
		if !storeBoundsFields[key] {
			return nil, false
		}
	}
	for _, key := range []string{"x", "y", "width", "height"} {
		if _, exists := m[key]; !exists {
			return nil, false
		}
	}
	x, xok := legacyJSONSafeInt(m["x"])
	y, yok := legacyJSONSafeInt(m["y"])
	width, wok := legacyJSONSafeInt(m["width"])
	height, hok := legacyJSONSafeInt(m["height"])
	if !xok || !yok || !wok || !hok || width <= 0 || height <= 0 {
		return nil, false
	}
	return &StoreWindowBounds{X: x, Y: y, Width: width, Height: height}, true
}

func legacyReadWindow(s *sqliteStore) (*StoreWindow, error) {
	rows, _, err := s.legacyQuery("SELECT width, height, maximized, fullscreen, bounds FROM window WHERE id = 1")
	if err != nil {
		return nil, fmt.Errorf("legacy profile database window table is unreadable")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	width, wok := legacyCellSafeInt(row["width"])
	height, hok := legacyCellSafeInt(row["height"])
	if !wok || width <= 0 || !hok || height <= 0 {
		return nil, fmt.Errorf("legacy profile database window state is invalid")
	}
	window := &StoreWindow{
		Width:      width,
		Height:     height,
		Maximized:  legacyCellIsOne(row["maximized"]),
		Fullscreen: legacyCellIsOne(row["fullscreen"]),
	}
	boundsCell, exists := row["bounds"]
	if exists && boundsCell.Kind != legacyCellNull {
		text, ok := legacyCellString(boundsCell)
		if !ok {
			return nil, fmt.Errorf("legacy profile database contains invalid stored JSON")
		}
		value, err := legacyDecodeJSONText(text, "profile")
		if err != nil {
			return nil, err
		}
		bounds, ok := legacyValidateBounds(value)
		if !ok {
			return nil, fmt.Errorf("legacy profile database window state is invalid")
		}
		window.Bounds = bounds
	}
	return window, nil
}

func legacyReadValueMap(s *sqliteStore, tables map[string]bool, table, scope string) (map[string]json.RawMessage, error) {
	label := migrationLabel(scope)
	out := map[string]json.RawMessage{}
	if !tables[table] {
		return out, nil
	}
	rows, _, err := s.legacyQuery("SELECT key, value FROM " + table + " ORDER BY key")
	if err != nil {
		return nil, fmt.Errorf("legacy %s %s table is unreadable", label, table)
	}
	for _, row := range rows {
		key, keyOk := legacyCellString(row["key"])
		if !keyOk || key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
			return nil, fmt.Errorf("legacy %s contains invalid keys", label)
		}
		valueText, valueOk := legacyCellString(row["value"])
		if !valueOk {
			return nil, fmt.Errorf("legacy %s contains invalid stored JSON", label)
		}
		value, err := legacyDecodeJSONText(valueText, scope)
		if err != nil {
			return nil, err
		}
		raw, err := encodeJSONNoEscapeGo(value)
		if err != nil {
			return nil, fmt.Errorf("legacy %s contains invalid stored JSON", label)
		}
		out[key] = json.RawMessage(raw)
	}
	return out, nil
}

func legacyReadTableDefs(s *sqliteStore) ([]legacyTableDef, map[string]bool, error) {
	rows, _, err := s.legacyQuery("SELECT name, sql FROM sqlite_master WHERE type = 'table' ORDER BY name")
	if err != nil {
		return nil, nil, err
	}
	defs := make([]legacyTableDef, 0, len(rows))
	tables := map[string]bool{}
	for _, row := range rows {
		def := legacyTableDef{}
		if name, ok := legacyCellString(row["name"]); ok {
			def.Name = name
			def.NameIsString = true
			tables[name] = true
		}
		if sqlText, ok := legacyCellString(row["sql"]); ok {
			def.SQL = sqlText
		}
		defs = append(defs, def)
	}
	return defs, tables, nil
}

type legacyTableDef struct {
	Name         string
	NameIsString bool
	SQL          string
}

func legacyTableColumns(s *sqliteStore, table, label, errMsg string) ([]string, error) {
	rows, _, err := s.legacyQuery("PRAGMA table_info(" + legacyQuoteIdent(table) + ")")
	if err != nil {
		return nil, fmt.Errorf("legacy %s %s", label, errMsg)
	}
	columns := make([]string, 0, len(rows))
	for _, row := range rows {
		if name, ok := legacyCellString(row["name"]); ok {
			columns = append(columns, name)
		}
	}
	return columns, nil
}

func readLegacySQLiteDatabase(path, scope, profileName string) (*legacySQLiteDatabase, error) {
	label := migrationLabel(scope)
	db, err := openLegacySQLiteReadOnly(path)
	if err != nil {
		return nil, legacySQLiteClassify(err, label)
	}
	defer db.close()
	if err := db.legacyExec("PRAGMA busy_timeout = 1000"); err != nil {
		return nil, legacySQLiteClassify(err, label)
	}
	if err := db.legacyExec("PRAGMA query_only = ON"); err != nil {
		return nil, legacySQLiteClassify(err, label)
	}
	integrityRows, _, err := db.legacyQuery("PRAGMA integrity_check")
	if err != nil {
		return nil, legacySQLiteClassify(err, label)
	}
	if len(integrityRows) == 0 {
		return nil, fmt.Errorf("legacy %s failed integrity check", label)
	}
	result, ok := legacyCellString(integrityRows[0]["integrity_check"])
	if !ok || result != "ok" {
		return nil, fmt.Errorf("legacy %s failed integrity check", label)
	}
	defs, tables, err := legacyReadTableDefs(db)
	if err != nil {
		return nil, fmt.Errorf("legacy %s schema is unreadable", label)
	}
	if !tables["meta"] || !tables["opt"] {
		return nil, fmt.Errorf("legacy %s schema is missing required tables", label)
	}
	meta := map[string]string{}
	metaRows, _, err := db.legacyQuery("SELECT key, value FROM meta")
	if err != nil {
		return nil, fmt.Errorf("legacy %s metadata is unreadable", label)
	}
	for _, row := range metaRows {
		key, keyOk := legacyCellString(row["key"])
		value, valueOk := legacyCellString(row["value"])
		if !keyOk || !valueOk || key == "" || len(key) > ProfileStoreMaxKey || strings.ContainsRune(key, '\x00') {
			return nil, fmt.Errorf("legacy %s contains invalid metadata", label)
		}
		meta[key] = value
	}
	if meta["schema_version"] != ProfileStoreMetaVersion {
		return nil, fmt.Errorf("legacy %s has unsupported schema version", label)
	}
	if scope == "global" {
		if meta["scope"] != "global" {
			return nil, fmt.Errorf("legacy %s has invalid scope metadata", label)
		}
	} else if profileVal, exists := meta["profile_name"]; exists && profileVal != profileName {
		return nil, fmt.Errorf("legacy %s belongs to a different profile", label)
	}
	opt, err := legacyReadValueMap(db, tables, "opt", scope)
	if err != nil {
		return nil, err
	}
	var state map[string]json.RawMessage
	if scope == "profile" {
		state, err = legacyReadValueMap(db, tables, "state", scope)
		if err != nil {
			return nil, err
		}
	}
	var window *StoreWindow
	if scope == "profile" && tables["window"] {
		window, err = legacyReadWindow(db)
		if err != nil {
			return nil, err
		}
	}
	core := map[string]bool{"meta": true, "opt": true, "state": true, "window": true}
	extraTables := map[string]any{}
	for _, def := range defs {
		if !def.NameIsString || strings.HasPrefix(def.Name, "sqlite_") || core[def.Name] {
			continue
		}
		if len(def.Name) == 0 || len(def.Name) > 128 || legacyHasControl(def.Name) {
			return nil, fmt.Errorf("legacy %s contains unsupported table names", label)
		}
		columns, err := legacyTableColumns(db, def.Name, label, "contains unreadable tables")
		if err != nil {
			return nil, err
		}
		rowRows, _, err := db.legacyQuery("SELECT * FROM " + legacyQuoteIdent(def.Name))
		if err != nil {
			return nil, fmt.Errorf("legacy %s contains unreadable tables", label)
		}
		extraTables[def.Name] = map[string]any{
			"sql":     def.SQL,
			"columns": columns,
			"rows":    legacyRowsToJSON(rowRows, scope),
		}
	}
	coreColumns := map[string]map[string]bool{
		"meta":   {"key": true, "value": true},
		"opt":    {"key": true, "value": true},
		"state":  {"key": true, "value": true},
		"window": {"id": true, "width": true, "height": true, "maximized": true, "fullscreen": true, "bounds": true},
	}
	coreExtra := map[string]any{}
	for _, table := range []string{"meta", "opt", "state", "window"} {
		if !tables[table] {
			continue
		}
		columns, err := legacyTableColumns(db, table, label, "table metadata is unreadable")
		if err != nil {
			return nil, err
		}
		unknown := false
		for _, name := range columns {
			if !coreColumns[table][name] {
				unknown = true
				break
			}
		}
		if !unknown {
			continue
		}
		rowRows, _, err := db.legacyQuery("SELECT * FROM " + legacyQuoteIdent(table))
		if err != nil {
			return nil, fmt.Errorf("legacy %s extra table columns are unreadable", label)
		}
		coreExtra[table] = map[string]any{
			"columns": columns,
			"rows":    legacyRowsToJSON(rowRows, scope),
		}
	}
	legacy := map[string]any{}
	if len(extraTables) > 0 {
		legacy["source"] = "sqlite"
		legacy["tables"] = extraTables
	}
	if len(coreExtra) > 0 {
		legacy["source"] = "sqlite"
		legacy["core_extra"] = coreExtra
	}
	return &legacySQLiteDatabase{
		Meta:             meta,
		Opt:              opt,
		State:            state,
		Window:           window,
		Legacy:           legacy,
		LegacyTableCount: len(extraTables),
	}, nil
}
