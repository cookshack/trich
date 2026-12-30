package logic

import "testing"

func TestHistoryReplayMatchesLiveTextAndReasoningPartIDs(t *testing.T) {
	work := t.TempDir()
	svc, _ := newRestoreAuditService(t, work, "edit", "ctx-code-history-ids", "", nil)
	_, ext := testExternalView(t, svc, work, "ses_hist", "buf-hist")
	ext.Parts = nil
	ext.partIdx = map[string]int{}
	svc.vm.adapterName = ext.AdapterID

	apply := func(typ string, data map[string]any) {
		svc.applyOpenCodeEventQuiet(OpenCodeEvent{
			AdapterID: ext.AdapterID,
			Type:      typ,
			Data:      data,
		})
	}
	apply("session.reasoning.ended", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0, "text": "thinking",
	})
	apply("session.text.started", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0,
	})
	apply("session.text.delta", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0, "delta": "yes",
	})
	apply("session.text.ended", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0, "text": "yes",
	})
	if len(ext.Parts) != 2 {
		t.Fatalf("live parts = %d want 2 (reasoning+text): %+v", len(ext.Parts), ext.Parts)
	}
	// Reattaching/history replaying an in-flight message must reuse the same
	// per-type part ids as the live stream instead of appending a duplicate
	// assistant response row.
	apply("session.reasoning.ended", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0, "text": "thinking",
	})
	apply("session.text.ended", map[string]any{
		"sessionID": "ses_hist", "assistantMessageID": "msg_1", "ordinal": 0, "text": "yes",
	})
	if len(ext.Parts) != 2 || ext.Parts[0].ID != "msg_1:reason:0" ||
		ext.Parts[1].ID != "msg_1:text:0" || ext.Parts[1].Text != "yes" {
		t.Fatalf("history replay duplicated/changed parts: %+v", ext.Parts)
	}
}
