package logic

import (
	"strings"
	"testing"
)

func TestWarmBuildKeyUsable(t *testing.T) {
	for _, key := range []string{"", "dev", "dev-unkeyed"} {
		if warmKeyUsable(key) {
			t.Fatalf("warmKeyUsable(%q) = true, want false", key)
		}
	}
	for _, key := range []string{"v1-e8360d944a0c5a0aa910fb41", "v1-stale-test-old"} {
		if !warmKeyUsable(key) {
			t.Fatalf("warmKeyUsable(%q) = false, want true", key)
		}
	}
}

func TestWarmPoolRejectsMismatchedKeyAndTokenEnv(t *testing.T) {
	p := &warmPool{key: "v1-current-key", size: 0}

	resp := p.activate(warmActivateRequest{BuildKey: "v1-old-key"})
	if ok, _ := resp["ok"].(bool); ok {
		t.Fatalf("mismatched build key accepted: %v", resp)
	}
	if resp["code"] != "version_mismatch" {
		t.Fatalf("mismatched build key code = %v, want version_mismatch", resp["code"])
	}

	resp = p.activate(warmActivateRequest{
		BuildKey: "v1-current-key",
		TokenEnv: "TRICH_TOKEN",
	})
	if ok, _ := resp["ok"].(bool); ok {
		t.Fatalf("token-env activation accepted: %v", resp)
	}
	if resp["code"] != "unsupported_option" {
		t.Fatalf("token-env code = %v, want unsupported_option", resp["code"])
	}
}

func TestMinimalStandbyEnvHasNoSecretsOrDisplay(t *testing.T) {
	t.Setenv("OPENCODE_PASSWORD", "secret-password")
	t.Setenv("WAYLAND_DISPLAY", "wayland-secret")
	t.Setenv("DISPLAY", ":99")
	t.Setenv("TRICH_WARM_TEST_TOKEN", "context-secret-token")
	env := minimalStandbyEnv()
	for _, entry := range env {
		for _, bad := range []string{
			"OPENCODE_PASSWORD", "WAYLAND_DISPLAY", "DISPLAY",
			"TRICH_WARM_TEST_TOKEN", "secret-password", "context-secret-token",
		} {
			if strings.Contains(entry, bad) {
				t.Fatalf("standby env leaked %q in %q", bad, entry)
			}
		}
	}
}
