package logic

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func canonicalTestJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := encodeJSONNoEscapeGo(v)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return b
}

func decodeTestJSONUseNumber(t *testing.T, data []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return v
}

func TestOptionSchemaManifestParity(t *testing.T) {
	t.Parallel()
	path := filepath.Join("fixtures", "option_schema_manifest.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var fixture struct {
		Version string         `json:"version"`
		Options map[string]any `json:"options"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&fixture); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if fixture.Version != OptionSchemaVersion {
		t.Fatalf("version = %q, want %q", fixture.Version, OptionSchemaVersion)
	}
	got := OptionSchemaManifest()
	gotCanonical := canonicalTestJSON(t, decodeTestJSONUseNumber(t, canonicalTestJSON(t, got)))
	wantCanonical := canonicalTestJSON(t, decodeTestJSONUseNumber(t, canonicalTestJSON(t, fixture.Options)))
	if !bytes.Equal(gotCanonical, wantCanonical) {
		t.Fatalf("option schema manifest drift:\n got=%s\nwant=%s", gotCanonical, wantCanonical)
	}
	names := OptionSchemaNames()
	if !sort.StringsAreSorted(names) || len(names) != len(optionSchemaGo) {
		t.Fatalf("schema names unsorted/incomplete: %v", names)
	}
}

func TestOptionSchemaMergeParity(t *testing.T) {
	t.Parallel()
	path := filepath.Join("fixtures", "option_schema_parity.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read parity fixture: %v", err)
	}
	root := decodeTestJSONUseNumber(t, data).(map[string]any)
	cases := root["merge_cases"].([]any)
	if len(cases) == 0 {
		t.Fatal("no merge cases")
	}
	for _, rawCase := range cases {
		c := rawCase.(map[string]any)
		name, _ := c["name"].(string)
		t.Run(name, func(t *testing.T) {
			global, _ := c["global"].(map[string]any)
			profile, _ := c["profile"].(map[string]any)
			initLayer, _ := c["init"].(map[string]any)
			res := MergeOptionLayers(global, profile, initLayer)
			gotMap := map[string]any{
				"options":     res.Options,
				"option_meta": res.OptionMeta,
				"layers":      res.Layers,
				"warnings":    res.Warnings,
			}
			got := canonicalTestJSON(t, decodeTestJSONUseNumber(t, canonicalTestJSON(t, gotMap)))
			wantObj := c["expected"].(map[string]any)
			want := canonicalTestJSON(t, wantObj)
			if !bytes.Equal(got, want) {
				for i := 0; i < len(got) && i < len(want); i++ {
					if got[i] != want[i] {
						start := i - 120
						if start < 0 {
							start = 0
						}
						endGot := i + 200
						if endGot > len(got) {
							endGot = len(got)
						}
						endWant := i + 200
						if endWant > len(want) {
							endWant = len(want)
						}
						t.Fatalf("merge parity mismatch at %d:\n got=...%s...\nwant=...%s...", i, got[start:endGot], want[start:endWant])
					}
				}
				t.Fatalf("merge parity mismatch: len got=%d want=%d", len(got), len(want))
			}
		})
	}
	globalInitCases, _ := root["global_init_merge_cases"].([]any)
	if len(globalInitCases) == 0 {
		t.Fatal("no global_init merge cases")
	}
	for _, rawCase := range globalInitCases {
		c := rawCase.(map[string]any)
		name, _ := c["name"].(string)
		t.Run("global_init/"+name, func(t *testing.T) {
			global, _ := c["global"].(map[string]any)
			globalInit, _ := c["global_init"].(map[string]any)
			profile, _ := c["profile"].(map[string]any)
			initLayer, _ := c["init"].(map[string]any)
			res := MergeOptionLayersWithGlobalInit(global, globalInit, profile, initLayer)
			gotMap := map[string]any{
				"options":     res.Options,
				"option_meta": res.OptionMeta,
				"layers":      res.Layers,
				"warnings":    res.Warnings,
			}
			got := canonicalTestJSON(t, decodeTestJSONUseNumber(t, canonicalTestJSON(t, gotMap)))
			wantObj := c["expected"].(map[string]any)
			want := canonicalTestJSON(t, wantObj)
			if !bytes.Equal(got, want) {
				t.Fatalf("global_init merge parity mismatch:\n got=%s\nwant=%s", got, want)
			}
		})
	}
	sanitizeCases, _ := root["sanitize_cases"].([]any)
	for i, rawCase := range sanitizeCases {
		c := rawCase.(map[string]any)
		rawMeta, _ := c["raw"].(map[string]any)
		options, _ := c["options"].(map[string]any)
		got := sanitizeOptionMetaGo(rawMeta, options)
		gotCanonical := canonicalTestJSON(t, decodeTestJSONUseNumber(t, canonicalTestJSON(t, got)))
		wantCanonical := canonicalTestJSON(t, c["expected"])
		if !bytes.Equal(gotCanonical, wantCanonical) {
			t.Fatalf("sanitize parity mismatch case %d:\n got=%s\nwant=%s", i, gotCanonical, wantCanonical)
		}
	}
}

func TestValidateOptionValueGo(t *testing.T) {
	t.Parallel()
	valid := []struct {
		name  string
		value any
	}{
		{"core.fontSize", json.Number("18")},
		{"core.fontSize", float64(6)},
		{"core.theme.mode", "dark"},
		{"core.theme.palette", "modern"},
		{"core.theme.palette", "gruvbox"},
		{"core.theme.palette", "catppuccin"},
		{"core.theme.palette", "nord"},
		{"core.theme.palette", "tokyo"},
		{"core.theme.palette", "kanagawa"},
		{"core.theme.palette", "everforest"},
		{"code.mounts.extra", []any{"~/src", map[string]any{"path": "/mnt/a", "ro": json.Number("1"), "value": json.Number("0")}}},
		{"core.vc.github.pr.dirs", map[string]any{"o/r": "/tmp/p"}},
		{"unknown.key", map[string]any{"anything": true}},
		{"ruler.col", json.Number("80")},
		{"ruler.enabled", true},
		{"ruler.enabled", false},
	}
	for _, tc := range valid {
		if ok, code, msg := ValidateOptionValue(tc.name, tc.value); !ok {
			t.Fatalf("expected valid %s=%v: %s %s", tc.name, tc.value, code, msg)
		}
	}
	invalid := []struct {
		name  string
		value any
	}{
		{"core.fontSize", "18"},
		{"core.fontSize", json.Number("5")},
		{"core.fontSize", json.Number("129")},
		{"core.fontSize", json.Number("18.5")},
		{"core.theme.mode", "plaid"},
		{"core.theme.palette", "plaid"},
		{"core.throwOnWarn.enabled", json.Number("1")},
		{"minimap.text.type", "simple"},
		{"ruler.enabled", json.Number("1")},
		{"ruler.enabled", "true"},
		{"code.mounts.extra", []any{map[string]any{"path": "relative"}}},
		{"code.mounts.extra", []any{map[string]any{"path": "/ok", "ro": json.Number("2")}}},
		{"code.mounts.extra", []any{map[string]any{"path": "/"}}},
		{"code.mounts.extra", []any{map[string]any{"path": "/tmp/.."}}},
		{"core.vc.github.pr.dirs", map[string]any{"o/r": json.Number("7")}},
	}
	for _, tc := range invalid {
		ok, code, msg := ValidateOptionValue(tc.name, tc.value)
		if ok || code != OptionValueWarningCode || msg == "" {
			t.Fatalf("expected invalid %s=%v, got ok=%v code=%q msg=%q", tc.name, tc.value, ok, code, msg)
		}
	}
	// Error text never echoes the value.
	secret := "SECRET_SENTINEL_OPTION_9c1"
	_, _, msg := ValidateOptionValue("core.theme.mode", secret)
	if bytes.Contains([]byte(msg), []byte(secret)) {
		t.Fatalf("validation error leaked value: %q", msg)
	}
}

func TestOptionSchemaSensitiveNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"auth.secret", "apiKey", "user_token", "db.password", "x-credential", "authorization"} {
		if !isSensitiveOptionName(name) {
			t.Fatalf("%q should be sensitive", name)
		}
	}
	for _, name := range []string{"core.fontSize", "minimap.enabled", "keyboard.layout", "author"} {
		if isSensitiveOptionName(name) {
			t.Fatalf("%q should not be sensitive", name)
		}
	}
	if !reflect.DeepEqual(OptionSources, []string{"default", "global", "global_init", "profile", "init"}) {
		t.Fatal("option sources changed")
	}
	if !reflect.DeepEqual(OptionLayers, []string{"global", "profile", "init"}) {
		t.Fatal("option layers changed")
	}
	if !reflect.DeepEqual(OptionLayersWithGlobalInit, []string{"global", "global_init", "profile", "init"}) {
		t.Fatal("option layers with global init changed")
	}
}
