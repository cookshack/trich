package logic

// Go stdlib implementation of the shared native option schema/defaults/layer
// merge, kept in parity with bin/trich-option-schema.mjs via
// fixtures/option_schema_manifest.json and fixtures/option_schema_parity.json.
// Used by the Go launcher (085) for effective options and option_meta without
// running Node.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"sort"
	"strings"
)

const (
	OptionSchemaVersion      = "trich-option-schema/v1"
	OptionValueWarningCode   = "option_value_invalid"
	OptionMetaMaxKeys        = 128
	OptionMetaMaxLayerString = 4096
)

var (
	OptionSources              = []string{"default", "global", "global_init", "profile", "init"}
	OptionLayers               = []string{"global", "profile", "init"}
	OptionLayersWithGlobalInit = []string{"global", "global_init", "profile", "init"}
)

type OptionSpec struct {
	Type       string
	HasDefault bool
	Default    any
	Dynamic    bool
	Min        *int64
	Max        *int64
	Enum       []string
	Items      []string
	ValueType  string
	Mounts     bool
	Source     string
}

func i64ptr(v int64) *int64 { return &v }

var optionSchemaGo = map[string]OptionSpec{
	"code.agent": {
		Type: "str", HasDefault: true, Default: "planner", Source: "ext/code/code.mjs",
	},
	"code.model.agent": {
		Type: "str", HasDefault: true, Default: "deepseek-v4.1-flash:1214",
		Source: "ext/code/code.mjs",
	},
	"code.mounts.extra": {
		Type: "array", HasDefault: true, Default: []any{}, Dynamic: true, Mounts: true,
		Source: "ext/code/code.mjs (launcher mount validation stays authoritative)",
	},
	"code.provider.agent": {
		Type: "str", HasDefault: true, Default: "ollama", Source: "ext/code/code.mjs",
	},
	"code.thinking": {
		Type: "str", HasDefault: true, Default: "mid",
		Enum:   []string{"mid", "full", "zen"},
		Source: "ext/code/code.mjs (Bred buffer thinking default mid)",
	},
	"code.variant.agent": {
		Type: "str", HasDefault: true, Default: "", Source: "ext/code/code.mjs",
	},
	"core.fontSize": {
		Type: "int", Min: i64ptr(6), Max: i64ptr(128), Dynamic: true,
		Source: "host --size / display / saved zoom derivation",
	},
	"core.highlight.occurrences.enabled": {
		Type: "bool", HasDefault: true, Default: true, Source: "ext/core/core.mjs",
	},
	"core.highlight.occurrences.wholeWords": {
		Type: "bool", HasDefault: true, Default: false, Source: "ext/core/core.mjs",
	},
	"core.highlight.occurrences.wordAroundCursor": {
		Type: "bool", HasDefault: true, Default: true, Source: "ext/core/core.mjs",
	},
	"core.theme.mode": {
		Type: "str", Enum: []string{"dark", "light"}, Dynamic: true,
		Source: "host theme default (dark) / --theme flag",
	},
	"core.theme.palette": {
		Type: "str", Enum: []string{"solarized", "modern", "gruvbox",
			"catppuccin", "nord", "tokyo", "kanagawa", "everforest"}, Dynamic: true,
		Source: "host palette family default (solarized) / --theme flag",
	},
	"core.throwOnWarn.enabled": {
		Type: "bool", HasDefault: true, Default: false, Source: "js/opt.mjs",
	},
	"core.vc.github.pr.dirs": {
		Type: "struct", ValueType: "str", HasDefault: true, Default: map[string]any{},
		Source: "js/vc-options.mjs (owner/repo -> directory string)",
	},
	"minimap.enabled": {
		Type: "bool", HasDefault: true, Default: true, Source: "ext/minimap/minimap.mjs",
	},
	"minimap.text.type": {
		Type: "str", Enum: []string{"blocks", "characters"}, HasDefault: true, Default: "blocks",
		Source: "ext/minimap/minimap.mjs",
	},
	"query.model.local": {
		Type: "str", HasDefault: true, Default: "mistral", Source: "ext/query/query.mjs",
	},
	"query.search.url.prefix": {
		Type: "str", HasDefault: true, Default: "https://google.com/search?q=",
		Source: "ext/query/query.mjs",
	},
	"ruler.col": {
		Type: "int", HasDefault: true, Default: 100, Source: "ext/ruler/ruler.mjs",
	},
	"ruler.enabled": {
		Type: "bool", HasDefault: true, Default: true, Source: "ext/ruler/ruler.mjs",
	},
	"symbols.cache.enabled": {
		Type: "bool", HasDefault: true, Default: true,
		Source: "logic-go/lsp_config.go parseLSPConfig",
	},
	"symbols.lsp": {
		Type: "struct", Source: "logic-go/lsp_config.go",
	},
	"symbols.lsp.enabled": {
		Type: "bool", HasDefault: true, Default: false, Dynamic: true,
		Source: "logic-go/lsp_config.go",
	},
	"symbols.providers": {
		Type: "array", HasDefault: true, Default: []any{"lsp", "index", "tags", "fallback"},
		Source: "logic-go/lsp_config.go lspParseProviderOrder",
	},
	"top.commandMode": {
		Type: "str", Enum: []string{"full", "comm"}, HasDefault: true, Default: "full",
		Source: "built-in top displayed command mode (redacted cmdline stays bounded; PROCESSES.md §6.2)",
	},
	"top.hiddenColumns": {
		Type: "array", Items: []string{
			"pid", "user", "pr", "ni", "virt_bytes", "rss_bytes",
			"shr_bytes", "state", "cpu_pct", "mem_pct", "time", "comm",
			"profile", "context", "kind", "ref",
		}, HasDefault: true, Default: []any{},
		Source: "built-in top column visibility defaults (processesColumns keys)",
	},
	"top.intervalMs": {
		Type: "int", Min: i64ptr(100), Max: i64ptr(60000), HasDefault: true, Default: 1000,
		Source: "built-in top sampler default interval (explicit --proc-tick-ms wins)",
	},
	"top.showMemLines": {
		Type: "bool", HasDefault: true, Default: true,
		Source: "built-in top summary MiB Mem/MiB Swap lines default",
	},
	"top.showPerCpu": {
		Type: "bool", HasDefault: true, Default: true,
		Source: "built-in top summary per-CPU %Cpu lines default",
	},
	"top.sort.direction": {
		Type: "str", Enum: []string{"asc", "desc"}, Dynamic: true,
		Source: "built-in top sort direction default derived from top.sort.field",
	},
	"top.sort.field": {
		Type: "str", Enum: []string{
			"cpu_pct", "mem_pct", "rss_bytes", "pid", "ppid", "time",
			"comm", "state", "user", "pr", "ni", "virt_bytes", "shr_bytes",
			"threads", "profile", "context", "kind", "ref",
		}, HasDefault: true, Default: "cpu_pct",
		Source: "built-in top default sort key (processes sort keys)",
	},
	"top.units": {
		Type: "str", Enum: []string{"human", "bytes"}, HasDefault: true, Default: "human",
		Source: "built-in top memory/size cell units (host renderer)",
	},
	"ui.chromeIconStroke": {
		Type: "float", HasDefault: true, Default: 2.0, Dynamic: true,
		Source: "host-wayland/host_tuning.c chrome icon stroke logical px",
	},
	"ui.closeXRadius": {
		Type: "float", HasDefault: true, Default: 5.5, Dynamic: true,
		Source: "host-wayland/host_tuning.c close-x radius logical px",
	},
	"ui.confirmButtonScale": {
		Type: "float", HasDefault: true, Default: 1.2, Dynamic: true,
		Source: "host-wayland/host_tuning.c inline confirm button scale",
	},
	"ui.confirmMessageScale": {
		Type: "float", HasDefault: true, Default: 1.2, Dynamic: true,
		Source: "host-wayland/host_tuning.c inline confirm message scale",
	},
	"ui.scrollbarScale": {
		Type: "float", HasDefault: true, Default: 1.0, Dynamic: true,
		Source: "host-wayland/host_tuning.c scrollbar logical-px scale",
	},
}

func OptionSchemaSpec(name string) (OptionSpec, bool) {
	spec, ok := optionSchemaGo[name]
	return spec, ok
}

func OptionSchemaNames() []string {
	names := make([]string, 0, len(optionSchemaGo))
	for name := range optionSchemaGo {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (spec OptionSpec) ManifestMap() map[string]any {
	m := map[string]any{"type": spec.Type, "source": spec.Source}
	if spec.HasDefault {
		m["default"] = cloneOptionJSON(spec.Default)
	}
	if spec.Dynamic {
		m["dynamic"] = true
	}
	if spec.Mounts {
		m["mounts"] = true
	}
	if spec.Min != nil {
		m["min"] = *spec.Min
	}
	if spec.Max != nil {
		m["max"] = *spec.Max
	}
	if len(spec.Enum) > 0 {
		enums := make([]any, len(spec.Enum))
		for i, v := range spec.Enum {
			enums[i] = v
		}
		m["enum"] = enums
	}
	if len(spec.Items) > 0 {
		items := make([]any, len(spec.Items))
		for i, v := range spec.Items {
			items[i] = v
		}
		m["items"] = items
	}
	if spec.ValueType != "" {
		m["valueType"] = spec.ValueType
	}
	return m
}

func OptionSchemaManifest() map[string]any {
	out := map[string]any{}
	for name, spec := range optionSchemaGo {
		out[name] = spec.ManifestMap()
	}
	return out
}

func cloneOptionJSON(v any) any {
	switch x := v.(type) {
	case nil, bool, string, json.Number, float64, int, int64:
		return x
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneOptionJSON(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = cloneOptionJSON(item)
		}
		return out
	default:
		return v
	}
}

func inferOptionType(v any) string {
	if v == nil {
		return "null"
	}
	switch x := v.(type) {
	case bool:
		return "bool"
	case string:
		return "str"
	case int, int64, float64, json.Number:
		if _, isInt, ok := optionNumber(x); ok {
			if isInt {
				return "int"
			}
			return "float"
		}
		return "float"
	case []any:
		return "array"
	case map[string]any:
		return "struct"
	default:
		return "null"
	}
}

func optionNumber(v any) (float64, bool, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true, true
	case int64:
		return float64(x), true, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false, false
		}
		return x, math.Trunc(x) == x, true
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return float64(n), true, true
		}
		if f, err := x.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, math.Trunc(f) == f, true
		}
		return 0, false, false
	default:
		return 0, false, false
	}
}

func isSensitiveOptionName(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	segments := strings.FieldsFunc(lower, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '/' || r == ':'
	})
	for _, seg := range segments {
		if seg == "key" || seg == "keys" || seg == "secret" || seg == "token" ||
			seg == "password" || seg == "passwd" || seg == "auth" || seg == "authorization" ||
			strings.Contains(seg, "secret") || strings.Contains(seg, "token") ||
			strings.Contains(seg, "password") || strings.Contains(seg, "passwd") ||
			strings.Contains(seg, "credential") || strings.Contains(seg, "apikey") {
			return true
		}
	}
	return false
}

func optionExpandHome(raw string) string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/home/matt"
	}
	if raw == "~" {
		return home
	}
	if strings.HasPrefix(raw, "~/") {
		return strings.TrimRight(home, "/") + "/" + raw[2:]
	}
	return raw
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func validMountPath(raw string) bool {
	if raw == "" || hasControlChar(raw) || strings.Contains(raw, ":") {
		return false
	}
	expanded := optionExpandHome(raw)
	if !strings.HasPrefix(expanded, "/") {
		return false
	}
	if hasControlChar(expanded) || strings.Contains(expanded, ":") {
		return false
	}
	for _, seg := range strings.Split(expanded, "/") {
		if seg == ".." {
			return false
		}
	}
	resolved := path.Clean(expanded)
	if resolved == "/" || resolved == "" {
		return false
	}
	return true
}

func validMountFlag(v any) bool {
	if _, ok := v.(bool); ok {
		return true
	}
	if n, isInt, ok := optionNumber(v); ok && isInt {
		return n == 0 || n == 1
	}
	return false
}

func validMountList(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	for _, entry := range list {
		if s, ok := entry.(string); ok {
			if !validMountPath(s) {
				return false
			}
			continue
		}
		obj, ok := entry.(map[string]any)
		if !ok {
			return false
		}
		rawPath, ok := obj["path"].(string)
		if !ok {
			return false
		}
		if !validMountPath(rawPath) {
			return false
		}
		if ro, present := obj["ro"]; present && !validMountFlag(ro) {
			return false
		}
		if value, present := obj["value"]; present && !validMountFlag(value) {
			return false
		}
	}
	return true
}

func optionExpectedText(spec OptionSpec) string {
	if spec.Type == "str" && len(spec.Enum) > 0 {
		return "one of " + strings.Join(spec.Enum, "|")
	}
	if spec.Type == "int" && spec.Min != nil && spec.Max != nil {
		return fmt.Sprintf("int in range %d..%d", *spec.Min, *spec.Max)
	}
	if spec.Mounts {
		return "array of mount paths or {path,ro?,value?} entries"
	}
	if spec.Type == "array" && len(spec.Items) > 0 {
		return "array of one of " + strings.Join(spec.Items, "|")
	}
	if spec.Type == "struct" && spec.ValueType == "str" {
		return "object of strings"
	}
	return spec.Type
}

// ValidateOptionValue validates a known schema value without echoing it.
func ValidateOptionValue(name string, value any) (bool, string, string) {
	spec, ok := optionSchemaGo[name]
	if !ok {
		return true, "", ""
	}
	valid := true
	switch spec.Type {
	case "bool":
		_, valid = value.(bool)
	case "int":
		if n, isInt, ok := optionNumber(value); !ok || !isInt {
			valid = false
		} else {
			if spec.Min != nil && n < float64(*spec.Min) {
				valid = false
			}
			if spec.Max != nil && n > float64(*spec.Max) {
				valid = false
			}
		}
	case "float":
		_, _, valid = optionNumber(value)
	case "str":
		s, ok := value.(string)
		if !ok {
			valid = false
		} else if len(spec.Enum) > 0 {
			found := false
			for _, allowed := range spec.Enum {
				if s == allowed {
					found = true
					break
				}
			}
			valid = found
		}
	case "array":
		if spec.Mounts {
			valid = validMountList(value)
		} else {
			list, isArr := value.([]any)
			valid = isArr
			if valid && len(spec.Items) > 0 {
				for _, item := range list {
					s, isStr := item.(string)
					if !isStr {
						valid = false
						break
					}
					found := false
					for _, allowed := range spec.Items {
						if s == allowed {
							found = true
							break
						}
					}
					if !found {
						valid = false
						break
					}
				}
			}
		}
	case "struct":
		obj, ok := value.(map[string]any)
		if !ok {
			if m, ok2 := value.(map[string]string); ok2 {
				if spec.ValueType == "str" {
					valid = true
				} else {
					valid = len(m) >= 0
				}
				obj = nil
				_ = obj
			} else {
				valid = false
			}
		} else if spec.ValueType == "str" {
			for _, v := range obj {
				if _, ok := v.(string); !ok {
					valid = false
					break
				}
			}
		}
	}
	if valid {
		return true, "", ""
	}
	return false, OptionValueWarningCode,
		"invalid value for option " + name + " (expected " + optionExpectedText(spec) + ")"
}

func staticDefaultGo(name string) (any, bool) {
	spec, ok := optionSchemaGo[name]
	if !ok || spec.Dynamic || !spec.HasDefault {
		return nil, false
	}
	return cloneOptionJSON(spec.Default), true
}

func validateOptionLayer(layer map[string]any, warnings map[string]bool) map[string]any {
	out := map[string]any{}
	if layer == nil {
		return out
	}
	keys := make([]string, 0, len(layer))
	for key := range layer {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := layer[key]
		if ok, code, _ := ValidateOptionValue(key, value); !ok {
			if code != "" {
				warnings[code] = true
			} else {
				warnings[OptionValueWarningCode] = true
			}
			continue
		}
		out[key] = cloneOptionJSON(value)
	}
	return out
}

func optionLayerSafeValue(value any, sensitive bool) any {
	if sensitive {
		return true
	}
	b, err := encodeJSONNoEscapeGo(value)
	if err != nil {
		return true
	}
	if len(b) > OptionMetaMaxLayerString {
		return true
	}
	return cloneOptionJSON(value)
}

func buildOptionMetaGo(effective map[string]any, layers map[string]map[string]any, candidateKeys map[string]bool) map[string]any {
	keys := make([]string, 0, len(candidateKeys))
	for key := range candidateKeys {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) > OptionMetaMaxKeys {
		keys = keys[:OptionMetaMaxKeys]
	}
	meta := map[string]any{}
	for _, key := range keys {
		spec, hasSpec := optionSchemaGo[key]
		sensitive := isSensitiveOptionName(key)
		_, globalHas := layers["global"][key]
		_, globalInitHas := layers["global_init"][key]
		_, profileHas := layers["profile"][key]
		_, initHas := layers["init"][key]
		source := "default"
		if initHas {
			source = "init"
		} else if profileHas {
			source = "profile"
		} else if globalInitHas {
			source = "global_init"
		} else if globalHas {
			source = "global"
		} else if _, hasEffective := effective[key]; hasEffective || hasSpec {
			source = "default"
		} else {
			continue
		}
		effectiveValue, hasEffective := effective[key]
		entryType := "null"
		if hasSpec {
			entryType = spec.Type
		} else if hasEffective {
			entryType = inferOptionType(effectiveValue)
		}
		entry := map[string]any{
			"type":      entryType,
			"source":    source,
			"shadowed":  false,
			"sensitive": sensitive,
			"layers":    map[string]any{},
		}
		if !sensitive && entryType == "null" {
			if globalHas {
				entry["type"] = inferOptionType(layers["global"][key])
			} else if globalInitHas {
				entry["type"] = inferOptionType(layers["global_init"][key])
			} else if profileHas {
				entry["type"] = inferOptionType(layers["profile"][key])
			} else if initHas {
				entry["type"] = inferOptionType(layers["init"][key])
			}
		}
		if hasSpec {
			if spec.HasDefault {
				entry["default"] = cloneOptionJSON(spec.Default)
			}
			if spec.Dynamic {
				entry["dynamic"] = true
			}
			if len(spec.Enum) > 0 {
				enums := make([]any, len(spec.Enum))
				for i, v := range spec.Enum {
					enums[i] = v
				}
				entry["enum"] = enums
			}
			if len(spec.Items) > 0 {
				items := make([]any, len(spec.Items))
				for i, v := range spec.Items {
					items[i] = v
				}
				entry["items"] = items
			}
			if spec.Min != nil {
				entry["min"] = *spec.Min
			}
			if spec.Max != nil {
				entry["max"] = *spec.Max
			}
			if spec.ValueType == "str" {
				entry["value_type"] = "str"
			}
		}
		layerOut := entry["layers"].(map[string]any)
		if globalHas {
			layerOut["global"] = optionLayerSafeValue(layers["global"][key], sensitive)
		}
		if globalInitHas {
			layerOut["global_init"] = optionLayerSafeValue(layers["global_init"][key], sensitive)
		}
		if profileHas {
			layerOut["profile"] = optionLayerSafeValue(layers["profile"][key], sensitive)
		}
		if initHas {
			layerOut["init"] = optionLayerSafeValue(layers["init"][key], sensitive)
		}
		shadowed := (source == "init" && (profileHas || globalInitHas || globalHas)) ||
			(source == "profile" && (globalInitHas || globalHas)) ||
			(source == "global_init" && globalHas)
		entry["shadowed"] = shadowed
		meta[key] = entry
	}
	return meta
}

type MergeOptionResult struct {
	Options    map[string]any            `json:"options"`
	OptionMeta map[string]any            `json:"option_meta"`
	Layers     map[string]map[string]any `json:"layers"`
	Warnings   []string                  `json:"warnings"`
}

// MergeOptionLayers mirrors trich-option-schema.mjs mergeOptionLayers (the
// original three-layer merge: defaults < global < profile < init).
func MergeOptionLayers(global, profile, init map[string]any) *MergeOptionResult {
	return mergeOptionLayersCore(global, nil, profile, init, false)
}

// MergeOptionLayersWithGlobalInit merges the global declarative init layer
// below profile options while keeping profile init on top:
// defaults < global < global_init < profile < init.
func MergeOptionLayersWithGlobalInit(global, globalInit, profile, init map[string]any) *MergeOptionResult {
	return mergeOptionLayersCore(global, globalInit, profile, init, true)
}

func mergeOptionLayersCore(global, globalInit, profile, init map[string]any, withGlobalInit bool) *MergeOptionResult {
	warnings := map[string]bool{}
	layers := map[string]map[string]any{
		"global":  validateOptionLayer(global, warnings),
		"profile": validateOptionLayer(profile, warnings),
		"init":    validateOptionLayer(init, warnings),
	}
	if withGlobalInit {
		layers["global_init"] = validateOptionLayer(globalInit, warnings)
	}
	effective := map[string]any{}
	candidateKeys := map[string]bool{}
	for _, key := range OptionSchemaNames() {
		candidateKeys[key] = true
		if def, ok := staticDefaultGo(key); ok {
			effective[key] = def
		}
	}
	order := OptionLayers
	if withGlobalInit {
		order = OptionLayersWithGlobalInit
	}
	for _, name := range order {
		for key, value := range layers[name] {
			candidateKeys[key] = true
			effective[key] = cloneOptionJSON(value)
		}
	}
	for key := range effective {
		candidateKeys[key] = true
	}
	options := map[string]any{}
	keys := make([]string, 0, len(effective))
	for key := range effective {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		options[key] = effective[key]
	}
	metaLayers := map[string]map[string]any{
		"global":  layers["global"],
		"profile": {},
		"init":    layers["init"],
	}
	if withGlobalInit {
		metaLayers["global_init"] = layers["global_init"]
	}
	for key, value := range layers["profile"] {
		metaLayers["profile"][key] = value
	}
	for key := range layers["init"] {
		delete(metaLayers["profile"], key)
	}
	optionMeta := buildOptionMetaGo(options, metaLayers, candidateKeys)
	warnList := make([]string, 0, len(warnings))
	for code := range warnings {
		warnList = append(warnList, code)
	}
	sort.Strings(warnList)
	return &MergeOptionResult{Options: options, OptionMeta: optionMeta, Layers: layers, Warnings: warnList}
}

func sanitizeOptionMetaGo(rawMeta map[string]any, options map[string]any) map[string]any {
	out := map[string]any{}
	if rawMeta == nil {
		return out
	}
	keys := make([]string, 0, len(rawMeta))
	for key := range rawMeta {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) > OptionMetaMaxKeys {
		keys = keys[:OptionMetaMaxKeys]
	}
	validTypes := map[string]bool{"bool": true, "int": true, "float": true, "str": true, "array": true, "struct": true, "null": true}
	for _, key := range keys {
		raw, ok := rawMeta[key].(map[string]any)
		if !ok || key == "" || len(key) > 128 || hasControlChar(key) {
			continue
		}
		spec, hasSpec := optionSchemaGo[key]
		sensitive := raw["sensitive"] == true || isSensitiveOptionName(key)
		rawType := ""
		if t, ok := raw["type"].(string); ok && validTypes[t] {
			rawType = t
		} else if options != nil {
			rawType = inferOptionType(options[key])
		} else {
			rawType = "null"
		}
		source := "default"
		if s, ok := raw["source"].(string); ok {
			for _, allowed := range OptionSources {
				if s == allowed {
					source = s
					break
				}
			}
		}
		entry := map[string]any{
			"type":      rawType,
			"source":    source,
			"shadowed":  raw["shadowed"] == true,
			"sensitive": sensitive,
			"layers":    map[string]any{},
		}
		if def, present := raw["default"]; present && !sensitive {
			if cloned, ok := cloneOptionJSValueAllowUndefined(def); ok {
				entry["default"] = cloned
			}
		}
		if raw["dynamic"] == true {
			entry["dynamic"] = true
		}
		if rawEnum, ok := raw["enum"].([]any); ok {
			values := make([]any, 0, 16)
			for _, v := range rawEnum {
				if s, ok := v.(string); ok && len(values) < 32 {
					values = append(values, s)
				}
			}
			if len(values) > 0 {
				entry["enum"] = values
			}
		}
		if rawItems, ok := raw["items"].([]any); ok {
			values := make([]any, 0, 32)
			for _, v := range rawItems {
				if s, ok := v.(string); ok && len(values) < 32 {
					values = append(values, s)
				}
			}
			if len(values) > 0 {
				entry["items"] = values
			}
		}
		if v, _, ok := optionNumber(raw["min"]); ok {
			entry["min"] = raw["min"]
			_ = v
		}
		if v, _, ok := optionNumber(raw["max"]); ok {
			entry["max"] = raw["max"]
			_ = v
		}
		if (hasSpec && spec.ValueType == "str") || raw["value_type"] == "str" {
			entry["value_type"] = "str"
		}
		if rawLayers, ok := raw["layers"].(map[string]any); ok {
			layerOut := entry["layers"].(map[string]any)
			for _, name := range OptionLayersWithGlobalInit {
				value, present := rawLayers[name]
				if !present {
					continue
				}
				if sensitive {
					layerOut[name] = true
				} else if hasSpec {
					layerOut[name] = optionLayerSafeValue(value, false)
				} else {
					layerOut[name] = optionLayerSafeValue(value, false)
				}
			}
		}
		out[key] = entry
	}
	return out
}

func cloneOptionJSValueAllowUndefined(v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	return cloneOptionJSON(v), true
}

// OptionSchemaParityError is returned by fixture checks (tests).
var ErrOptionSchemaMismatch = errors.New("option schema manifest mismatch")
