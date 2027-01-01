//go:build cgo

package logic

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func buildSessionSearchBenchFixture(tb testing.TB, sessions, msgs int) (string, string, *contextService) {
	tb.Helper()
	work := tb.TempDir()
	rt := tb.TempDir()
	tb.Setenv("HOME", filepath.Join(rt, "home"))
	tb.Setenv("XDG_STATE_HOME", filepath.Join(rt, "xdg-state"))
	tb.Setenv("XDG_DATA_HOME", filepath.Join(rt, "xdg-data"))
	tb.Setenv("TRICH_OPENCODE_RUNTIME", "")
	store := sessionSearchStorePath(rt, "buf-bench")
	fixture := make([]sessionSearchTestSession, 0, sessions)
	for i := 0; i < sessions; i++ {
		sid := "ses_bench_" + strconv.Itoa(i)
		fs := []sessionSearchTestMsg{}
		for m := 0; m < msgs; m++ {
			typ := "user"
			data := `{"text":"prompt ` + strconv.Itoa(m) + ` for ` + sid + ` with needle payload words and ordinary sentences"}`
			if m > 0 && m == msgs-1 {
				typ = "assistant"
				data = `{"content":[{"type":"text","text":"answer ` + strconv.Itoa(m) + ` for ` + sid + ` with needle payload words"}]}`
			}
			fs = append(fs, sessionSearchTestMsg{
				ID: sid + "-m" + strconv.Itoa(m), Type: typ, Seq: m + 1,
				Time: int64(i*100 + m + 1), Data: data,
			})
		}
		fixture = append(fixture, sessionSearchTestSession{
			ID: sid, Title: "Bench Session " + strconv.Itoa(i), Agent: "build",
			Work: work, Created: int64(i + 1), Updated: int64(i + 1),
			Msgs: fs,
		})
	}
	sessionSearchWriteFixture(tb, store, fixture)
	ioc := &revealCaptureIO{}
	svc := newContextService(sliceNew(work), ioc, "ctx-session-bench", "edit", 8)
	svc.runtimeDir = rt
	tb.Cleanup(func() { svc.closeAsync() })
	return rt, work, svc
}

func BenchmarkSessionSearchIndexBuild(b *testing.B) {
	rt, _, svc := buildSessionSearchBenchFixture(b, 120, 12)
	idxPath, ok := sessionSearchIndexPath(svc)
	if !ok {
		b.Fatal("index path unavailable")
	}
	terms := parseSessionSearchTerms("needle")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		_ = sessionSearchRemoveOwned(idxPath)
		b.StartTimer()
		out := svc.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 20, TimeoutMs: 30000}, terms, time.Now().Add(30*time.Second))
		if !out.Available || len(out.Sessions) == 0 {
			b.Fatalf("index build failed: available=%v reason=%s rows=%d", out.Available, out.Reason, len(out.Sessions))
		}
	}
	_ = rt
	_ = os.ErrNotExist
}

func BenchmarkSessionSearchWarmQuery(b *testing.B) {
	_, _, svc := buildSessionSearchBenchFixture(b, 300, 20)
	terms := parseSessionSearchTerms("needle")
	out := svc.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 50, TimeoutMs: 30000}, terms, time.Now().Add(30*time.Second))
	if !out.Available || len(out.Sessions) != 50 {
		b.Fatalf("warm prerequisite failed: available=%v reason=%s rows=%d", out.Available, out.Reason, len(out.Sessions))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := svc.runCodeSessionSearch(sessionSearchRequest{Query: "needle", Limit: 50, TimeoutMs: 30000}, terms, time.Now().Add(30*time.Second))
		if !out.Available || len(out.Sessions) != 50 || out.Updated != 0 {
			b.Fatalf("warm query failed: available=%v reason=%s rows=%d updated=%d", out.Available, out.Reason, len(out.Sessions), out.Updated)
		}
	}
}
