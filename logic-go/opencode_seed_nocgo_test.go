//go:build !cgo

package logic

import "testing"

func TestOpenCodeSeedNoCGOFallback(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-seed-nocgo", "", nil)
	rec, ext := testExternalView(t, svc, work, "ses_nocgo", "buf-nocgo")
	ext.Parts = nil
	ext.partIdx = map[string]int{}

	plan, ok := svc.openCodeSeedPlanForView(ext)
	if ok || len(plan.Events) != 0 || len(plan.PartOrders) != 0 {
		t.Fatalf("nocgo seed plan = ok:%v events:%d orders:%d", ok, len(plan.Events), len(plan.PartOrders))
	}
	svc.seedRestoredTranscripts(rec.External.AdapterID, []string{"ses_nocgo"})
	if len(ext.Parts) != 0 {
		t.Fatalf("nocgo fallback seeded parts: %v", ext.Parts)
	}

	// Pure event synthesis stays available/compiling without cgo.
	msgs := []opencodeSeedMessage{{
		ID: "msg_u", SessionID: "ses_nocgo", Type: "user", TimeCreated: 10,
		Data: map[string]any{"time": map[string]any{"created": 10}, "text": "hi"},
	}}
	p := synthesizeOpenCodeSeedEvents("ses_nocgo", msgs)
	if len(p.Events) == 0 {
		t.Fatal("nocgo synthesis produced no events")
	}
}
