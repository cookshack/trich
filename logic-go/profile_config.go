package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

const (
	profileConfigSchema    = "trich-init/v1"
	profileConfigMaxBytes  = 1 << 20
	profileConfigMaxName   = 128
	profileConfigMaxPath   = 4096
	profileConfigMaxDetail = 1024
)

type profileCommand struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Key          *string `json:"key,omitempty"`
	Description  string  `json:"description,omitempty"`
	Path         string  `json:"path,omitempty"`
	ResolvedPath string  `json:"resolved_path,omitempty"`
	Place        bool    `json:"place,omitempty"`
}

type profileBinding struct {
	Key     string `json:"key"`
	Command string `json:"command"`
}

type profilePlace struct {
	Name         string `json:"name"`
	Path         string `json:"path,omitempty"`
	ResolvedPath string `json:"resolved_path"`
}

type profileWarning struct {
	Code string `json:"code"`
}

// profileConfig is the service-side parsed form of the declarative
// trich-init/v1 JSON emitted by bin/trich-init.mjs. Entries are
// normalized, deduplicated and sorted so malformed input is handled
// deterministically. Options are retained for the service but are never logged.
type ProfileConfig struct {
	Schema   string           `json:"schema"`
	Profile  string           `json:"profile,omitempty"`
	InitFile string           `json:"init_file,omitempty"`
	Options  map[string]any   `json:"options"`
	Commands []profileCommand `json:"commands"`
	Bindings []profileBinding `json:"bindings"`
	Places   []profilePlace   `json:"places"`
	Roots    []string         `json:"roots"`
	Warnings []profileWarning `json:"warnings"`
}

func profileConfigSafeText(s string, max int) (string, bool) {
	if s == "" || len(s) > max || servicePathHasControl(s) {
		return "", false
	}
	return s, true
}

func profileConfigOptionNameValid(s string) bool {
	if s == "" || len(s) > profileConfigMaxName {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 {
			if alnum == false {
				return false
			}
			continue
		}
		if alnum == false && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func normalizeProfileConfigPath(raw string) (string, bool) {
	if raw == "" || len(raw) > profileConfigMaxPath || servicePathHasControl(raw) {
		return "", false
	}
	if filepath.IsAbs(raw) == false {
		return "", false
	}
	clean := filepath.Clean(raw)
	if clean == "/" || filepath.IsAbs(clean) == false {
		return "", false
	}
	return clean, true
}

func deriveProfileConfigRoot(rawPath, resolved string) (string, bool) {
	if resolved == "" || filepath.IsAbs(resolved) == false || resolved == "/" {
		return "", false
	}
	if fi, err := os.Stat(resolved); err == nil {
		if fi.IsDir() {
			return filepath.Clean(resolved), true
		}
		parent := filepath.Clean(filepath.Dir(resolved))
		if parent == "/" {
			return "", false
		}
		return parent, true
	}
	if strings.HasSuffix(rawPath, "/") || rawPath == "~" || rawPath == ":" || rawPath == "home:" {
		return filepath.Clean(resolved), true
	}
	parent := filepath.Clean(filepath.Dir(resolved))
	if parent == "/" {
		return "", false
	}
	return parent, true
}

func parseProfileConfig(data []byte) (*ProfileConfig, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid profile config JSON")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid profile config JSON")
	}
	root, ok := raw.(map[string]any)
	if ok == false {
		return nil, fmt.Errorf("invalid profile config JSON")
	}
	schema, _ := root["schema"].(string)
	if schema != profileConfigSchema {
		return nil, fmt.Errorf("unsupported profile config schema")
	}
	cfg := &ProfileConfig{
		Schema:   profileConfigSchema,
		Options:  map[string]any{},
		Commands: []profileCommand{},
		Bindings: []profileBinding{},
		Places:   []profilePlace{},
		Roots:    []string{},
		Warnings: []profileWarning{},
	}
	if profile, ok := profileConfigSafeText(rawStringField(root, "profile"), profileConfigMaxName); ok {
		cfg.Profile = profile
	}
	if initFile, ok := profileConfigSafeText(rawStringField(root, "init_file"), profileConfigMaxPath); ok {
		cfg.InitFile = initFile
	}
	if opts, ok := root["options"].(map[string]any); ok {
		for name, value := range opts {
			if profileConfigOptionNameValid(name) == false {
				continue
			}
			cfg.Options[name] = value
		}
	}

	rootSet := map[string]bool{}
	addRoot := func(p string) {
		if p == "" || p == "/" || servicePathHasControl(p) || len(p) > profileConfigMaxPath {
			return
		}
		rootSet[p] = true
	}
	if roots, ok := root["roots"].([]any); ok {
		for _, item := range roots {
			rawRoot, ok := item.(string)
			if ok == false {
				continue
			}
			norm, ok := normalizeProfileConfigPath(rawRoot)
			if ok == false {
				continue
			}
			addRoot(norm)
		}
	}

	commands := map[string]profileCommand{}
	if items, ok := root["commands"].([]any); ok {
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if ok == false {
				continue
			}
			name, ok := profileConfigSafeText(rawStringField(obj, "name"), profileConfigMaxName)
			if ok == false {
				continue
			}
			kind := rawStringField(obj, "kind")
			if kind != "go" {
				continue
			}
			resolvedRaw := rawStringField(obj, "resolved_path")
			resolved, ok := normalizeProfileConfigPath(resolvedRaw)
			if ok == false {
				continue
			}
			cmd := profileCommand{Name: name, Kind: kind, ResolvedPath: resolved}
			if pathRaw, ok := profileConfigSafeText(rawStringField(obj, "path"), profileConfigMaxPath); ok {
				cmd.Path = pathRaw
			}
			if desc, ok := profileConfigSafeText(rawStringField(obj, "description"), profileConfigMaxDetail); ok {
				cmd.Description = desc
			}
			if keyVal, present := obj["key"]; present && keyVal != nil {
				if keyStr, ok := keyVal.(string); ok {
					if key, ok := profileConfigSafeText(keyStr, profileConfigMaxName); ok {
						cmd.Key = &key
					}
				}
			}
			if place, ok := obj["place"].(bool); ok {
				cmd.Place = place
			}
			commands[name] = cmd
		}
	}
	for _, cmd := range commands {
		cfg.Commands = append(cfg.Commands, cmd)
		if derived, ok := deriveProfileConfigRoot(cmd.Path, cmd.ResolvedPath); ok {
			addRoot(derived)
		}
	}
	sort.Slice(cfg.Commands, func(i, j int) bool { return cfg.Commands[i].Name < cfg.Commands[j].Name })

	bindings := map[string]profileBinding{}
	if items, ok := root["bindings"].([]any); ok {
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if ok == false {
				continue
			}
			key, ok := profileConfigSafeText(rawStringField(obj, "key"), profileConfigMaxName)
			if ok == false {
				continue
			}
			command, ok := profileConfigSafeText(rawStringField(obj, "command"), profileConfigMaxName)
			if ok == false {
				continue
			}
			bindings[key] = profileBinding{Key: key, Command: command}
		}
	}
	for _, b := range bindings {
		cfg.Bindings = append(cfg.Bindings, b)
	}
	sort.Slice(cfg.Bindings, func(i, j int) bool { return cfg.Bindings[i].Key < cfg.Bindings[j].Key })

	places := map[string]profilePlace{}
	if items, ok := root["places"].([]any); ok {
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if ok == false {
				continue
			}
			name, ok := profileConfigSafeText(rawStringField(obj, "name"), profileConfigMaxName)
			if ok == false {
				continue
			}
			resolvedRaw := rawStringField(obj, "resolved_path")
			resolved, ok := normalizeProfileConfigPath(resolvedRaw)
			if ok == false {
				continue
			}
			place := profilePlace{Name: name, ResolvedPath: resolved}
			if pathRaw, ok := profileConfigSafeText(rawStringField(obj, "path"), profileConfigMaxPath); ok {
				place.Path = pathRaw
			}
			places[name] = place
		}
	}
	for _, place := range places {
		cfg.Places = append(cfg.Places, place)
		if derived, ok := deriveProfileConfigRoot(place.Path, place.ResolvedPath); ok {
			addRoot(derived)
		}
	}
	sort.Slice(cfg.Places, func(i, j int) bool { return cfg.Places[i].Name < cfg.Places[j].Name })

	for r := range rootSet {
		cfg.Roots = append(cfg.Roots, r)
	}
	sort.Strings(cfg.Roots)

	warnings := map[string]bool{}
	if items, ok := root["warnings"].([]any); ok {
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if ok == false {
				continue
			}
			code, ok := profileConfigSafeText(rawStringField(obj, "code"), profileConfigMaxName)
			if ok == false {
				continue
			}
			warnings[code] = true
		}
	}
	for code := range warnings {
		cfg.Warnings = append(cfg.Warnings, profileWarning{Code: code})
	}
	sort.Slice(cfg.Warnings, func(i, j int) bool { return cfg.Warnings[i].Code < cfg.Warnings[j].Code })
	return cfg, nil
}

func rawStringField(obj map[string]any, key string) string {
	if v, ok := obj[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func LoadProfileConfigFile(path string) (*ProfileConfig, error) {
	if path == "" || servicePathHasControl(path) {
		return nil, fmt.Errorf("invalid profile config path")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("profile config not found")
		}
		return nil, fmt.Errorf("cannot inspect profile config")
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("profile config must not be a symlink")
	}
	if fi.Mode().IsRegular() == false {
		return nil, fmt.Errorf("profile config must be a regular file")
	}
	if fi.Size() > profileConfigMaxBytes {
		return nil, fmt.Errorf("profile config is too large")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("profile config is not owned by the current user")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("profile config is group/other writable")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if err == syscall.ELOOP {
			return nil, fmt.Errorf("profile config must not be a symlink")
		}
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("profile config not found")
		}
		return nil, fmt.Errorf("cannot open profile config")
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	fst, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("cannot inspect profile config")
	}
	if fst.Mode().IsRegular() == false || os.SameFile(fi, fst) == false {
		return nil, fmt.Errorf("profile config must be a regular file")
	}
	if st, ok := fst.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("profile config is not owned by the current user")
	}
	if fst.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("profile config is group/other writable")
	}
	if fst.Size() > profileConfigMaxBytes {
		return nil, fmt.Errorf("profile config is too large")
	}
	data, err := io.ReadAll(io.LimitReader(f, profileConfigMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read profile config")
	}
	if len(data) > profileConfigMaxBytes {
		return nil, fmt.Errorf("profile config is too large")
	}
	return parseProfileConfig(data)
}
