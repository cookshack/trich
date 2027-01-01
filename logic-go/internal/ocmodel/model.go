package ocmodel

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

const (
	defaultOpenCodeAgent = "build"
	MaxOpenCodeAgents    = 64
	MaxOpenCodeModels    = 256
	MaxOpenCodeProviders = 64
	// Provider-scoped lazy model lists carry one provider only (the picker
	// fetches on provider selection), so they can keep a provider's full list.
	MaxOpenCodeProviderModels = 512
	MaxOpenCodeVariants       = 32
	MaxOpenCodeCatalogID      = 128
	MaxOpenCodeCatalogName    = 160
	MaxOpenCodeCatalogText    = 512
)

type AdapterAgentInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Description string `json:"description,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
}

type AdapterProviderInfo struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type AdapterModelInfo struct {
	ID           string   `json:"id"`
	ModelID      string   `json:"model_id,omitempty"`
	ProviderID   string   `json:"provider_id"`
	Name         string   `json:"name,omitempty"`
	Variants     []string `json:"variants,omitempty"`
	Status       string   `json:"status,omitempty"`
	Enabled      bool     `json:"enabled"`
	ContextLimit int64    `json:"context_limit,omitempty"`
}

type AdapterModelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"provider_id"`
	Variant    string `json:"variant,omitempty"`
}

func (m AdapterModelRef) EffectiveID() string {
	if m.ID != "" {
		return m.ID
	}
	return m.ProviderID
}

func SanitizeCatalogText(raw string, max int) string {
	if max <= 0 {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if b.Len()+len(string(r)) > max {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func CopyAdapterAgents(in []AdapterAgentInfo) []AdapterAgentInfo {
	if len(in) > MaxOpenCodeAgents {
		in = in[:MaxOpenCodeAgents]
	}
	out := make([]AdapterAgentInfo, 0, len(in))
	for _, a := range in {
		a.ID = SanitizeCatalogText(a.ID, MaxOpenCodeCatalogID)
		if a.ID == "" {
			continue
		}
		a.Name = SanitizeCatalogText(a.Name, MaxOpenCodeCatalogName)
		a.Mode = SanitizeCatalogText(a.Mode, 32)
		a.Description = SanitizeCatalogText(a.Description, MaxOpenCodeCatalogText)
		out = append(out, a)
	}
	return out
}

func CopyAdapterProviders(in []AdapterProviderInfo) []AdapterProviderInfo {
	out := make([]AdapterProviderInfo, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p.ID = SanitizeCatalogText(p.ID, MaxOpenCodeCatalogID)
		if p.ID == "" || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		p.Name = SanitizeCatalogText(p.Name, MaxOpenCodeCatalogName)
		out = append(out, p)
		if len(out) >= MaxOpenCodeProviders {
			break
		}
	}
	return out
}

func CopyAdapterModels(in []AdapterModelInfo) []AdapterModelInfo {
	return CopyAdapterModelsLimit(in, MaxOpenCodeModels)
}

// CopyAdapterModelsLimit sanitizes model catalog rows. limit > 0 bounds the
// result (picker/config catalog); limit == 0 keeps the full sanitized catalog
// for internal context-limit harvesting (response body size is already capped).
func CopyAdapterModelsLimit(in []AdapterModelInfo, limit int) []AdapterModelInfo {
	if limit > 0 && len(in) > limit {
		in = in[:limit]
	}
	out := make([]AdapterModelInfo, 0, len(in))
	for _, m := range in {
		m.ID = SanitizeCatalogText(m.ID, MaxOpenCodeCatalogID)
		m.ModelID = SanitizeCatalogText(m.ModelID, MaxOpenCodeCatalogID)
		m.ProviderID = SanitizeCatalogText(m.ProviderID, MaxOpenCodeCatalogID)
		if m.ID == "" {
			m.ID = m.ModelID
		}
		if m.ModelID == "" {
			m.ModelID = m.ID
		}
		if m.ID == "" || m.ProviderID == "" {
			continue
		}
		m.Name = SanitizeCatalogText(m.Name, MaxOpenCodeCatalogName)
		m.Status = SanitizeCatalogText(m.Status, 32)
		if m.ContextLimit < 0 {
			m.ContextLimit = 0
		}
		if len(m.Variants) > MaxOpenCodeVariants {
			m.Variants = m.Variants[:MaxOpenCodeVariants]
		}
		variants := make([]string, 0, len(m.Variants))
		seen := map[string]bool{}
		for _, v := range m.Variants {
			v = SanitizeCatalogText(v, 64)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			variants = append(variants, v)
		}
		m.Variants = variants
		out = append(out, m)
	}
	return out
}

type OpenCodeEvent struct {
	Type      string
	Data      map[string]any
	Created   int64
	Location  map[string]string
	AdapterID string
}

type AdapterResult struct {
	Adapter      string `json:"adapter"`
	Action       string `json:"action"`
	SessionID    string `json:"session_id,omitempty"`
	Title        string `json:"title,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
	RequestID    string `json:"request_id,omitempty"`
	Delivery     string `json:"delivery,omitempty"`
	Decision     string `json:"decision,omitempty"`
	Interrupted  *bool  `json:"interrupted,omitempty"`
	Answer       any    `json:"answer,omitempty"`
	Agent        string `json:"agent,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Variant      string `json:"variant,omitempty"`
}

// AdapterSessionInfo is one stored session row returned by a session list
// operation. It carries only bounded metadata (no transcript content).
type AdapterSessionInfo struct {
	SessionID string
	ParentID  string
	Title     string
	Agent     string
	Model     string
	Provider  string
	Variant   string
	Directory string
	CreatedAt int64
	UpdatedAt int64
}

type sessionLister interface {
	ListSessions(limit int) ([]AdapterSessionInfo, error)
}

type OpenCodeAdapter interface {
	Name() string
	InitialEvents() []OpenCodeEvent
	Start(emit func(OpenCodeEvent))
	Close()
	CreateSession(title, agent string) (AdapterResult, error)
	AttachSession(sessionID string) (AdapterResult, []OpenCodeEvent, error)
	Prompt(sessionID, text, delivery string) (AdapterResult, error)
	Interrupt(sessionID string) (AdapterResult, error)
	AnswerPermission(sessionID, requestID, decision string) (AdapterResult, error)
	AnswerQuestion(sessionID, formID string, answer map[string]any, cancel bool) (AdapterResult, error)
	ListAgents() ([]AdapterAgentInfo, error)
	ListModels() ([]AdapterModelInfo, error)
	ListProviders() ([]AdapterProviderInfo, error)
	ListProviderModels(providerID string) ([]AdapterModelInfo, error)
	SwitchAgent(sessionID, agent string) (AdapterResult, error)
	SwitchModel(sessionID string, model AdapterModelRef) (AdapterResult, error)
	CallCount() int
}

func OpenCodeEventFromMap(raw map[string]any) OpenCodeEvent {
	ev := OpenCodeEvent{}
	if t, ok := raw["type"].(string); ok {
		ev.Type = t
	}
	if data, ok := raw["data"].(map[string]any); ok {
		ev.Data = data
	} else {
		ev.Data = map[string]any{}
	}
	ev.Created = int64(GetInt(raw, "created"))
	if loc, ok := raw["location"].(map[string]any); ok {
		if dir, ok := loc["directory"].(string); ok {
			ev.Location = map[string]string{"directory": dir}
		}
	}
	return ev
}

func MapGet(m map[string]any, key string) (map[string]any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil, false
	}
	mm, ok := v.(map[string]any)
	return mm, ok
}

func GetStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func ExternalModelRefFromData(data map[string]any) (AdapterModelRef, bool) {
	if data == nil {
		return AdapterModelRef{}, false
	}
	ref := AdapterModelRef{}
	if mm, ok := MapGet(data, "model"); ok {
		ref.ID = GetStr(mm, "id")
		if ref.ID == "" {
			ref.ID = GetStr(mm, "modelID")
		}
		if ref.ID == "" {
			ref.ID = GetStr(mm, "model_id")
		}
		ref.ProviderID = GetStr(mm, "providerID")
		if ref.ProviderID == "" {
			ref.ProviderID = GetStr(mm, "provider_id")
		}
		ref.Variant = GetStr(mm, "variant")
	} else if s := GetStr(data, "model"); s != "" {
		ref.ID = s
	}
	if ref.ID == "" {
		ref.ID = GetStr(data, "modelID")
		if ref.ID == "" {
			ref.ID = GetStr(data, "model_id")
		}
	}
	if ref.ProviderID == "" {
		ref.ProviderID = GetStr(data, "providerID")
		if ref.ProviderID == "" {
			ref.ProviderID = GetStr(data, "provider_id")
		}
		if ref.ProviderID == "" {
			ref.ProviderID = GetStr(data, "provider")
		}
	}
	if ref.Variant == "" {
		ref.Variant = GetStr(data, "variant")
	}
	ref.ID = SanitizeCatalogText(ref.ID, MaxOpenCodeCatalogID)
	ref.ProviderID = SanitizeCatalogText(ref.ProviderID, MaxOpenCodeCatalogID)
	ref.Variant = SanitizeCatalogText(ref.Variant, 64)
	if ref.ID == "" && ref.ProviderID == "" {
		return AdapterModelRef{}, false
	}
	return ref, true
}

func GetInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func GetBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if b, ok := m[key].(bool); ok {
		return b
	}
	return false
}

func ErrorText(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if m, ok := v.(map[string]any); ok {
		if s := GetStr(m, "message"); s != "" {
			return s
		}
		if s := GetStr(m, "name"); s != "" {
			return s
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func OpenCodeEventSessionID(ev OpenCodeEvent) string {
	if ev.Data == nil {
		return ""
	}
	sid := GetStr(ev.Data, "sessionID")
	if sid == "" {
		sid = GetStr(ev.Data, "sessionId")
	}
	if sid == "" && ev.Type == "form.created" {
		if form, ok := MapGet(ev.Data, "form"); ok {
			sid = GetStr(form, "sessionID")
		}
	}
	if sid == "" && (ev.Type == "session.created" || ev.Type == "session.renamed" || ev.Type == "session.updated") {
		if info, ok := MapGet(ev.Data, "info"); ok {
			sid = GetStr(info, "id")
		}
	}
	return sid
}

func TruncBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func AuthHeaderFromValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	low := strings.ToLower(raw)
	if strings.HasPrefix(low, "basic ") || strings.HasPrefix(low, "bearer ") {
		return raw
	}
	if strings.Contains(raw, ":") {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
	}
	return "Bearer " + raw
}

func CleanDirPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	return clean
}

func ValidateOpenCodeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("opencode url is empty")
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return "", fmt.Errorf("opencode url must not contain whitespace or control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return "", fmt.Errorf("invalid opencode url")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("opencode url must use http or https")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("opencode url must include a host")
	}
	if u.User != nil {
		return "", fmt.Errorf("opencode url must not include credentials; use a token env")
	}
	if u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "?") {
		return "", fmt.Errorf("opencode url must not include a query string")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("opencode url must not include a fragment")
	}
	return raw, nil
}

func SameWorkspaceDir(a, b string) bool {
	if b == "" {
		return true
	}
	if a == "" {
		return false
	}
	return CleanDirPath(a) == CleanDirPath(b)
}

const (
	MaxCodeSessionList = 1000
)

var (
	ErrOpenCodeSessionNotFound    = errors.New("opencode session not found")
	ErrOpenCodeMessageNotFound    = errors.New("opencode message not found")
	ErrOpenCodeSessionBusy        = errors.New("opencode session busy")
	ErrOpenCodeRevertCommitted    = errors.New("opencode revert committed")
	ErrOpenCodeAgentNotFound      = errors.New("opencode agent not found")
	ErrOpenCodeModelNotFound      = errors.New("opencode model not found")
	ErrOpenCodeVariantUnsupported = errors.New("opencode model variant unsupported")
	ErrOpenCodeModelUnavailable   = errors.New("opencode model catalog unavailable")
)
