package logic

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateOpenCodeURLStrict(t *testing.T) {
	t.Parallel()
	valid := []string{
		"http://127.0.0.1:4096",
		"http://localhost:8080/api",
		"https://example.invalid/path",
	}
	for _, raw := range valid {
		got, err := ValidateOpenCodeURL(raw)
		if err != nil || got != raw {
			t.Fatalf("validateOpenCodeURL(%q) = %q, %v", raw, got, err)
		}
	}
	sentinel := "URL_SENTINEL_SECRET"
	bad := []struct {
		raw  string
		want string
	}{
		{"", "empty"},
		{"http://user:" + sentinel + "@127.0.0.1:1", "credentials"},
		{"http://127.0.0.1:1/?token=" + sentinel, "query"},
		{"http://127.0.0.1:1/#" + sentinel, "fragment"},
		{"ftp://127.0.0.1:1", "http or https"},
		{"http://", "host"},
		{"http://127.0.0.1:1/ bad", "whitespace"},
	}
	for _, tc := range bad {
		_, err := ValidateOpenCodeURL(tc.raw)
		if err == nil {
			t.Fatalf("validateOpenCodeURL(%q) unexpectedly succeeded", tc.raw)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("validateOpenCodeURL(%q) error %q missing %q", tc.raw, err.Error(), tc.want)
		}
		if strings.Contains(err.Error(), sentinel) {
			t.Fatalf("validateOpenCodeURL(%q) leaked sentinel in error", tc.raw)
		}
	}
}

func TestSameWorkspaceDirScope(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	other := t.TempDir()
	if !SameWorkspaceDir("", "") {
		t.Fatal("legacy empty/empty should match")
	}
	if !SameWorkspaceDir(work, "") {
		t.Fatal("empty adapter workRoot should keep legacy match")
	}
	if SameWorkspaceDir("", work) {
		t.Fatal("missing location directory must not match a scoped workRoot")
	}
	if !SameWorkspaceDir(work+"/.", work) {
		t.Fatal("clean equivalent workspace paths should match")
	}
	if SameWorkspaceDir(other, work) {
		t.Fatal("other workspace directory must not match")
	}
	if filepath.Clean(work) == filepath.Clean(other) {
		t.Fatal("test temp dirs unexpectedly equal")
	}
}

func TestSanitizeLiveToolMetadata(t *testing.T) {
	t.Parallel()
	raw := map[string]any{
		"filePath": "alpha.go",
		"line":     3,
		"bytes":    42,
		"token":    "META_SECRET_TOKEN",
		"password": "META_SECRET_PASS",
		"auth":     "Bearer META_SECRET_BEARER",
		"url":      "https://user:META_SECRET_URL@example.invalid/x",
		"secret":   "META_SECRET_VAL",
		"absPath":  "/home/alice/META_SECRET_PATH/file.go",
		"label":    "opened /tmp/META_SECRET_PATH",
		"nested":   map[string]any{"ok": "keep", "token": "META_SECRET_NESTED"},
	}
	got, ok := sanitizeLiveToolMetadata(raw).(map[string]any)
	if !ok {
		t.Fatal("expected sanitized map")
	}
	if got["filePath"] != "alpha.go" || got["line"] != 3 || got["bytes"] != 42 {
		t.Fatalf("safe metadata lost: %#v", got)
	}
	nested, _ := got["nested"].(map[string]any)
	if nested["ok"] != "keep" {
		t.Fatalf("safe nested metadata lost: %#v", got)
	}
	data, _ := json.Marshal(got)
	text := string(data)
	for _, bad := range []string{
		"META_SECRET_TOKEN", "META_SECRET_PASS", "META_SECRET_BEARER",
		"META_SECRET_URL", "META_SECRET_VAL", "META_SECRET_PATH", "META_SECRET_NESTED",
	} {
		if strings.Contains(text, bad) {
			t.Fatalf("sanitized tool metadata leaked %s: %s", bad, text)
		}
	}
	if _, has := got["token"]; has {
		t.Fatalf("token key survived: %s", text)
	}
	if _, has := got["url"]; has {
		t.Fatalf("url key survived: %s", text)
	}

	wide := map[string]any{}
	for i := 0; i < 40; i++ {
		wide["k"+string(rune('a'+i))] = i
	}
	wideItems := make([]any, 40)
	for i := range wideItems {
		wideItems[i] = i
	}
	cleanWide, _ := sanitizeLiveToolMetadata(wide).(map[string]any)
	if len(cleanWide) > 32 {
		t.Fatalf("metadata keys not capped: %d", len(cleanWide))
	}
	cleanList, _ := sanitizeLiveToolMetadata(map[string]any{"items": wideItems}).(map[string]any)
	if arr, ok := cleanList["items"].([]any); !ok || len(arr) > 32 {
		t.Fatalf("metadata array not capped: %#v", cleanList)
	}
}

func TestSanitizeRestoreStringList(t *testing.T) {
	t.Parallel()
	in := []string{
		"alpha.go",
		"go test ./...",
		"https://user:LIST_SECRET_URL@example.invalid/x",
		"token=LIST_SECRET_TOKEN",
		"/tmp/LIST_SECRET_PATH",
		"../LIST_SECRET_TRAVERSAL",
		"alpha.go",
	}
	got := sanitizeRestoreStringList(in)
	if len(got) != 2 || got[0] != "alpha.go" || got[1] != "go test ./..." {
		t.Fatalf("sanitizeRestoreStringList = %#v", got)
	}
}

func TestResolveRestoredAdapterRefCollision(t *testing.T) {
	t.Parallel()
	reg := newAdapterRegistry()
	reg.manifest = true
	reg.primary = "alpha"
	reg.add(&adapterEntry{ID: "alpha", Name: "beta"})
	reg.add(&adapterEntry{ID: "beta", Name: "Beta Display"})
	svc := &contextService{adapters: reg}

	if id, ok, ambiguous := svc.resolveRestoredAdapterRef("beta"); ok || !ambiguous || id != "" {
		t.Fatalf("ID/display collision not ambiguous: id=%q ok=%v ambiguous=%v", id, ok, ambiguous)
	}
	if id, ok, ambiguous := svc.resolveRestoredAdapterRef("alpha"); !ok || ambiguous || id != "alpha" {
		t.Fatalf("explicit ID failed: id=%q ok=%v ambiguous=%v", id, ok, ambiguous)
	}
	if id, ok, ambiguous := svc.resolveRestoredAdapterRef("Beta Display"); !ok || ambiguous || id != "beta" {
		t.Fatalf("display name failed: id=%q ok=%v ambiguous=%v", id, ok, ambiguous)
	}

	single := newAdapterRegistry()
	single.primary = legacyPrimaryAdapterID
	single.add(&adapterEntry{ID: legacyPrimaryAdapterID, Name: "fake-opencode"})
	svc.adapters = single
	if id, ok, ambiguous := svc.resolveRestoredAdapterRef("fake-opencode"); !ok || ambiguous || id != legacyPrimaryAdapterID {
		t.Fatalf("legacy alias failed: id=%q ok=%v ambiguous=%v", id, ok, ambiguous)
	}
}

func TestRebindRestoredAdapterDuplicateAlias(t *testing.T) {
	t.Parallel()
	reg := newAdapterRegistry()
	reg.manifest = true
	reg.primary = "alpha"
	reg.add(&adapterEntry{ID: "alpha", Name: "Adapter Alpha"})
	vm := newViewManager()
	vm.views = []*serviceViewRec{
		{
			ID: "view-0", Kind: viewKindExternal,
			External: &externalViewState{SessionID: "ses_dup", adapterRef: "alpha"},
		},
		{
			ID: "view-1", Kind: viewKindExternal,
			External: &externalViewState{SessionID: "ses_dup", adapterRef: "Adapter Alpha"},
		},
	}
	svc := &contextService{adapters: reg, vm: vm}
	err := svc.rebindRestoredExternalAdapters()
	if err == nil || !strings.Contains(err.Error(), "duplicate restore session id") {
		t.Fatalf("expected duplicate restore session error, got %v", err)
	}
}

func TestAttentionCollisionResolution(t *testing.T) {
	t.Parallel()
	items := []domainAttention{
		{Kind: "permission", ID: "perm_dup", RowID: "permission:perm_dup", View: "view-0", AdapterID: "alpha"},
		{Kind: "permission", ID: "perm_dup", RowID: "permission:perm_dup", View: "view-1", AdapterID: "beta"},
		{Kind: "question", ID: "form_unique", RowID: "question:form_unique", View: "view-1", AdapterID: "beta"},
	}
	if got := findAttentionMatches(items, "perm_dup"); len(got) != 2 {
		t.Fatalf("raw collision matches = %v, want 2", got)
	}
	if got := findAttentionMatches(items, "alpha|perm_dup"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("adapter|id matches = %v", got)
	}
	if got := findAttentionMatches(items, "beta|permission:perm_dup"); len(got) != 1 || got[0] != 1 {
		t.Fatalf("adapter|row_id matches = %v", got)
	}
	if got := findAttentionMatches(items, "alpha:permission:perm_dup"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("adapter:row_id matches = %v", got)
	}
	if got := findAttentionMatches(items, "form_unique"); len(got) != 1 || got[0] != 2 {
		t.Fatalf("unique id matches = %v", got)
	}
}
