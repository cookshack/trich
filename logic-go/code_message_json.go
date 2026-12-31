package logic

import (
	"encoding/json"
	"fmt"
	"strings"
)

/* ------------------------------------------------------------------------- */
/* Code message JSON view (context-menu View JSON)                            */

// externalPartMessageID resolves the message id that owns a rendered Code
// part. Assistant text/reasoning part ids already embed the assistant message
// id (`msg_...:text:0`); tool/user parts carry the explicit runtime messageID
// populated from stream events/history.
func externalPartMessageID(p *externalPart) string {
	if p == nil {
		return ""
	}
	if p.messageID != "" {
		return p.messageID
	}
	if strings.HasPrefix(p.ID, "msg_") {
		if i := strings.IndexByte(p.ID, ':'); i > 0 {
			return p.ID[:i]
		}
	}
	return p.ID
}

// externalPartForRow maps a rendered row id (`part:<part-id>[:suffix]`) back
// to the owning external part using longest-part-id match.
func externalPartForRow(ext *externalViewState, rowID string) *externalPart {
	if ext == nil || !strings.HasPrefix(rowID, "part:") {
		return nil
	}
	base := strings.TrimPrefix(rowID, "part:")
	var best *externalPart
	bestLen := -1
	for _, p := range ext.Parts {
		if p == nil || p.ID == "" {
			continue
		}
		if base == p.ID || strings.HasPrefix(base, p.ID+":") {
			if len(p.ID) > bestLen {
				best = p
				bestLen = len(p.ID)
			}
		}
	}
	return best
}

const codeMessageMarkdownMaxBytes = 256 * 1024

// codeMessageMarkdownText returns the raw Markdown/text behind a clicked Code
// message row (Bred context-menu Copy As Markdown). Assistant/user/thinking
// message parts keep the server's raw text in externalPart.Text, preserving
// Markdown marks that the rendered transcript hides. Other message-part rows
// (tool labels, notes) fall back to the rendered part head/label text, like
// Bred's messageMarkdown innerText fallback.
func codeMessageMarkdownText(rows []viewRowItem, row viewRowItem, part *externalPart) string {
	if part == nil {
		return ""
	}
	switch part.Type {
	case "user", "text", "reasoning":
		return strings.TrimSpace(part.Text)
	}
	if part.ID != "" {
		base := "part:" + part.ID
		if head, ok := findRowByID(rows, base); ok && row.ID != base {
			if text := strings.TrimSpace(head.Text); text != "" {
				return text
			}
		}
	}
	return strings.TrimSpace(row.Text)
}

func externalPartJSONMap(p *externalPart) map[string]any {
	if p == nil {
		return nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func codeMessageJSONLocal(ext *externalViewState, msgID string, clicked *externalPart) map[string]any {
	parts := []any{}
	role := "assistant"
	now := int64(0)
	seenClicked := false
	msgAgent, msgModel, msgVariant := "", "", ""
	for _, p := range ext.Parts {
		if p == nil || externalPartMessageID(p) != msgID {
			continue
		}
		if p == clicked {
			seenClicked = true
		}
		if p.Type == "user" {
			role = "user"
		}
		if p.Agent != "" {
			msgAgent = p.Agent
		}
		if p.Model != "" {
			msgModel = p.Model
		}
		if p.Variant != "" {
			msgVariant = p.Variant
		}
		if m := externalPartJSONMap(p); m != nil {
			parts = append(parts, m)
		}
		if p.Time > now {
			now = p.Time
		}
	}
	if !seenClicked && clicked != nil {
		if clicked.Type == "user" {
			role = "user"
		}
		if m := externalPartJSONMap(clicked); m != nil {
			parts = append(parts, m)
		}
	}
	root := map[string]any{
		"id":        msgID,
		"sessionID": ext.SessionID,
		"role":      role,
		"parts":     parts,
	}
	if now != 0 {
		root["time"] = now
	}
	if msgAgent == "" {
		msgAgent = ext.Agent
	}
	if msgModel == "" {
		msgModel = ext.Model
	}
	if msgVariant == "" {
		msgVariant = ext.Variant
	}
	if msgAgent != "" {
		root["agent"] = msgAgent
	}
	if msgModel != "" {
		root["model"] = msgModel
	}
	if ext.Provider != "" {
		root["provider"] = ext.Provider
	}
	if msgVariant != "" {
		root["variant"] = msgVariant
	}
	return root
}

type codeMessageJSONFetcher interface {
	MessageJSON(sessionID, messageID string) (map[string]any, error)
}

func (s *contextService) codeMessageJSONObject(ext *externalViewState, msgID string, clicked *externalPart) map[string]any {
	if s != nil && ext != nil && s.adapters != nil {
		if entry := s.adapterEntryForID(s.adapterRefForExt(ext)); entry != nil && entry.Adapter != nil {
			if fetch, ok := entry.Adapter.(codeMessageJSONFetcher); ok {
				if m, err := fetch.MessageJSON(ext.SessionID, msgID); err == nil && m != nil {
					return m
				}
			}
		}
	}
	return codeMessageJSONLocal(ext, msgID, clicked)
}

func codeMessageJSONFileName(msgID string) string {
	base := strings.TrimPrefix(msgID, "msg_")
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	if b.Len() == 0 {
		b.WriteString("message")
	}
	return "code-msg-" + b.String() + ".json"
}

const codeMessageJSONMaxBytes = 4 << 20

func (s *contextService) openCodeMessageJSONView(source *serviceViewRec, msgID, jsonText string) (*serviceViewRec, string, string) {
	if s == nil || s.core == nil || s.vm == nil || source == nil {
		return nil, "event_failed", "no service view manager"
	}
	if len(jsonText) > codeMessageJSONMaxBytes {
		return nil, "invalid_request", fmt.Sprintf(
			"message JSON is too large (max %d bytes)", codeMessageJSONMaxBytes)
	}
	name := codeMessageJSONFileName(msgID)
	cwd := s.viewCurrentDirAttempt(source)
	if cwd == "" {
		cwd = "."
	}
	var b *Buffer
	idx := -1
	for i, cand := range s.core.Buffers {
		if cand != nil && cand.Name == name {
			idx = i
			b = cand
			break
		}
	}
	if b == nil {
		b = createBuffer(s.core, name, jsonText)
		b.Transient = true
		b.Mode = "json"
		b.Cwd = cwd
		b.Modified = false
		b.Point = 0
		idx = len(s.core.Buffers) - 1
	}
	s.core.Current = idx
	out := s.vm.syncEditableViews(s.core, true)
	if out == nil {
		return nil, "event_failed", "view JSON did not create an editable view"
	}
	out.currentDir = cwd
	return out, "", ""
}
