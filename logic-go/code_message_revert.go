package logic

// Code context-menu Remove From Here (Bred `remove from here`).
//
// The live HTTP adapter owns the server protocol (stage with files:false,
// commit, history reload); other adapters opt in through this interface like
// the optional MessageJSON fetcher. The service validates the target row and
// idle state, replaces the transcript from the returned history events, and
// keeps session configuration/queued prompts intact.

type codeMessageReverter interface {
	RevertMessage(sessionID, messageID string) ([]OpenCodeEvent, error)
}

func externalCodeBusy(ext *externalViewState) bool {
	if ext == nil {
		return false
	}
	if ext.Prompt.Active {
		return true
	}
	return ext.Status == "busy" || ext.Status == "running"
}

type externalTranscriptMeta struct {
	agent    string
	model    string
	provider string
	variant  string
	thinking string
	title    string
	status   string
	lastTurn string
	reattach string
	promptOn bool
}

// resetExternalTranscript drops transcript-owned state before a history replay.
// Metadata, permissions/questions, queued prompts and selection identity stay
// on the view so they can be preserved or reconciled after the replay.
func resetExternalTranscript(ext *externalViewState) {
	if ext == nil {
		return
	}
	ext.Parts = []*externalPart{}
	ext.partIdx = make(map[string]int)
	ext.toolNames = make(map[string]string)
	ext.toolInputs = make(map[string]any)
	ext.toolStreaming = make(map[string]bool)
	ext.toolFragments = make(map[string]string)
	ext.toolDetailState = make(map[string]int8)
	ext.noteDetailState = make(map[string]int8)
	ext.dirtyParts = nil
	ext.activeCompaction = ""
	ext.openPart = nil
	ext.openPartValid = false
	ext.previewFirst = ""
	ext.previewLast = ""
	ext.previewValid = false
	ext.awaitingUser = false
	ext.awaitingKind = ""
	ext.awaitingPartID = ""
	ext.awaitingRowID = ""
	ext.awaitingRestored = false
	ext.activeErrorPart = ""
	ext.Error = ""
	ext.RetryAttempt = 0
	ext.RetryMessage = ""
	ext.stopped = false
	ext.Prompt.Last = ""
	ext.Prompt.LastID = ""
	ext.Prompt.LastAgent = ""
	ext.LastTokens = 0
	ext.invalidateRenderCache()
	ext.partsRev++
	ext.partsContentRev++
}

func (s *contextService) reloadExternalTranscriptAfterRevert(rec *serviceViewRec, events []OpenCodeEvent) {
	if s == nil || rec == nil || rec.External == nil {
		return
	}
	ext := rec.External
	saved := externalTranscriptMeta{
		agent: ext.Agent, model: ext.Model, provider: ext.Provider,
		variant: ext.Variant, thinking: ext.Thinking, title: ext.Title,
		status: ext.Status, lastTurn: ext.LastTurn, reattach: ext.Reattach,
		promptOn: ext.Prompt.Active,
	}
	adapterID := s.adapterRefForExt(ext)
	resetExternalTranscript(ext)
	s.extBatchDepth++
	for _, ev := range events {
		if ev.AdapterID == "" {
			ev.AdapterID = adapterID
		}
		s.applyOpenCodeEventQuiet(ev)
	}
	s.extBatchDepth--
	s.flushExternalPendingTexts()
	// History replay may carry historical agent/model selections and execution
	// state; keep the live session's current metadata and idle status.
	ext.Agent = saved.agent
	ext.Model = saved.model
	ext.Provider = saved.provider
	ext.Variant = saved.variant
	ext.Thinking = saved.thinking
	ext.Title = saved.title
	ext.Status = saved.status
	ext.LastTurn = saved.lastTurn
	ext.Reattach = saved.reattach
	ext.Prompt.Active = saved.promptOn
	ext.refreshDerived()
	rows, _ := buildExternalRows(ext)
	if len(rows) > 0 {
		ext.reconcileRowSelection(rows)
	} else {
		ext.rowCursor = 0
		ext.rowSelectedID = ""
	}
	s.pinCodeViewBottom(rec.ID)
}

// truncateExternalTranscriptFromPart is the fail-safe local update when a
// revert committed on the server but the history reload failed: drop the
// clicked user message and everything after it so removed messages do not stay
// visible.
func truncateExternalTranscriptFromPart(ext *externalViewState, target *externalPart) bool {
	if ext == nil || target == nil {
		return false
	}
	idx := -1
	for i, p := range ext.Parts {
		if p == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	kept := make([]*externalPart, idx)
	copy(kept, ext.Parts[:idx])
	ext.Parts = kept
	ext.partIdx = make(map[string]int, len(kept))
	for i, p := range kept {
		if p != nil {
			p.dirtyQueued = false
			ext.partIdx[p.ID] = i
		}
	}
	ext.dirtyParts = nil
	ext.activeErrorPart = ""
	ext.invalidateRenderCache()
	ext.partsRev++
	ext.partsContentRev++
	ext.refreshDerived()
	rows, _ := buildExternalRows(ext)
	if len(rows) > 0 {
		ext.reconcileRowSelection(rows)
	} else {
		ext.rowCursor = 0
		ext.rowSelectedID = ""
	}
	return true
}
