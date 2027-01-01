package logic

import (
	"fmt"
	"sort"
	"time"
)

// Bounded local opencode.db transcript seed for restored/reopened Code views.
// The seed is applied through the normal adapter-event path before HTTP/SSE
// history replay starts, so the first restored frame already has transcript
// rows. Subsequent authoritative HTTP history/events update the same stable
// part IDs in place; older history arriving later is inserted in order.
const (
	opencodeSeedMaxMessages = 64
	opencodeSeedMaxParts    = 512
	opencodeSeedMaxBytes    = 1 << 20
	opencodeSeedMaxRowBytes = 256 << 10
	opencodeSeedMaxDuration = 25 * time.Millisecond
)

type opencodeSeedLimits struct {
	MaxMessages int
	MaxParts    int
	MaxBytes    int64
	Deadline    time.Time
}

func defaultOpenCodeSeedLimits(now time.Time) opencodeSeedLimits {
	return opencodeSeedLimits{
		MaxMessages: opencodeSeedMaxMessages,
		MaxParts:    opencodeSeedMaxParts,
		MaxBytes:    opencodeSeedMaxBytes,
		Deadline:    now.Add(opencodeSeedMaxDuration),
	}
}

type opencodeSeedMessage struct {
	ID          string
	SessionID   string
	Type        string
	TimeCreated int64
	Data        map[string]any
	Content     []any
}

type openCodeSeedOrder struct {
	Created   int64
	MessageID string
	Seq       int
}

func (o openCodeSeedOrder) less(other openCodeSeedOrder) bool {
	if o.Created != other.Created {
		return o.Created < other.Created
	}
	if o.MessageID != other.MessageID {
		return o.MessageID < other.MessageID
	}
	return o.Seq < other.Seq
}

type openCodeSeedPlan struct {
	Events     []OpenCodeEvent
	PartOrders map[string]openCodeSeedOrder
}

// openCodeSeedPlanForView is implemented by the cgo SQLite reader; non-cgo
// builds return no plan (current HTTP-only restore behavior).
// (declaration is implicit through build-tagged files)

func opencodeSeedMessageCreated(msg opencodeSeedMessage) int64 {
	if t, ok := MapGet(msg.Data, "time"); ok {
		if c := int64(GetInt(t, "created")); c > 0 {
			return c
		}
	}
	if c := int64(GetInt(msg.Data, "created")); c > 0 {
		return c
	}
	return msg.TimeCreated
}

func opencodeSeedToolContent(state map[string]any) []any {
	if content, ok := state["content"].([]any); ok && len(content) > 0 {
		return content
	}
	if out := GetStr(state, "output"); out != "" {
		return []any{map[string]any{"type": "text", "text": out}}
	}
	if errv := state["error"]; errv != nil {
		if msg := ErrorText(errv); msg != "" {
			return []any{map[string]any{"type": "text", "text": msg}}
		}
	}
	return []any{}
}

// synthesizeOpenCodeSeedEvents maps local opencode.db session_message/part
// rows into the same event stream that HTTP history replay emits, preserving
// message/part IDs, ordering, roles, agent/model metadata and token usage.
// It intentionally never emits permission/question/error/status events.
func synthesizeOpenCodeSeedEvents(sessionID string, msgs []opencodeSeedMessage) openCodeSeedPlan {
	plan := openCodeSeedPlan{PartOrders: map[string]openCodeSeedOrder{}}
	if sessionID == "" || len(msgs) == 0 {
		return plan
	}
	sort.SliceStable(msgs, func(i, j int) bool {
		ti, tj := opencodeSeedMessageCreated(msgs[i]), opencodeSeedMessageCreated(msgs[j])
		if ti != tj {
			return ti < tj
		}
		return msgs[i].ID < msgs[j].ID
	})
	histAgent := ""
	histModel := AdapterModelRef{}
	hasHistModel := false
	for _, msg := range msgs {
		data := msg.Data
		if data == nil {
			continue
		}
		typ := msg.Type
		msgAgent := SanitizeCatalogText(GetStr(data, "agent"), MaxOpenCodeCatalogID)
		msgModel, msgHasModel := ExternalModelRefFromData(data)
		if info, ok := MapGet(data, "info"); ok {
			if msgAgent == "" {
				msgAgent = SanitizeCatalogText(GetStr(info, "agent"), MaxOpenCodeCatalogID)
			}
			if msgHasModel == false {
				msgModel, msgHasModel = ExternalModelRefFromData(info)
			}
		}
		if msgAgent != "" && msgAgent != histAgent {
			histAgent = msgAgent
			plan.Events = append(plan.Events, OpenCodeEvent{
				Type: "session.agent.selected",
				Data: map[string]any{"sessionID": sessionID, "agent": histAgent},
			})
		}
		if msgHasModel && (hasHistModel == false || msgModel != histModel) {
			histModel = msgModel
			hasHistModel = true
			plan.Events = append(plan.Events, OpenCodeEvent{
				Type: "session.model.selected",
				Data: map[string]any{
					"sessionID": sessionID,
					"model": map[string]any{
						"id": histModel.ID, "providerID": histModel.ProviderID,
						"variant": histModel.Variant,
					},
				},
			})
		}
		mid := msg.ID
		msid := msg.SessionID
		if msid == "" {
			msid = sessionID
		}
		if mid == "" {
			continue
		}
		created := opencodeSeedMessageCreated(msg)
		switch typ {
		case "user":
			text := GetStr(data, "text")
			if text == "" {
				if payload, ok := MapGet(data, "payload"); ok {
					text = GetStr(payload, "text")
				}
			}
			msgHistAgent := histAgent
			if msgAgent != "" {
				msgHistAgent = msgAgent
			}
			if text != "" {
				enqData := map[string]any{
					"sessionID": msid, "inboxID": mid,
					"item": map[string]any{"type": "user", "payload": map[string]any{"text": text}},
				}
				if msgHistAgent != "" {
					enqData["agent"] = msgHistAgent
				}
				plan.Events = append(plan.Events,
					OpenCodeEvent{Type: "session.inbox.enqueued", Created: created, Data: enqData},
					OpenCodeEvent{Type: "session.inbox.delivered", Created: created, Data: map[string]any{
						"sessionID": msid, "inboxID": mid,
					}})
				plan.PartOrders[mid] = openCodeSeedOrder{Created: created, MessageID: mid}
			}
		case "synthetic":
			plan.Events = append(plan.Events, OpenCodeEvent{
				Type: "session.synthetic", Created: created,
				Data: map[string]any{
					"sessionID": msid, "id": mid,
					"text":        GetStr(data, "text"),
					"description": GetStr(data, "description"),
				},
			})
			plan.PartOrders[mid] = openCodeSeedOrder{Created: created, MessageID: mid}
		case "system":
			if text := GetStr(data, "text"); text != "" {
				plan.Events = append(plan.Events, OpenCodeEvent{
					Type: "session.instructions.updated", Created: created,
					Data: map[string]any{"sessionID": msid, "id": mid, "text": text},
				})
				plan.PartOrders[mid] = openCodeSeedOrder{Created: created, MessageID: mid}
			}
		case "assistant":
			textOrdinal := 0
			reasoningOrdinal := 0
			contentIndex := 0
			for _, cv := range msg.Content {
				cm, ok := cv.(map[string]any)
				if !ok {
					continue
				}
				ctype := GetStr(cm, "type")
				switch ctype {
				case "text":
					id := fmt.Sprintf("%s:text:%d", mid, textOrdinal)
					plan.Events = append(plan.Events, OpenCodeEvent{
						Type: "session.text.ended", Created: created,
						Data: map[string]any{
							"sessionID": msid, "assistantMessageID": mid,
							"ordinal": textOrdinal, "text": GetStr(cm, "text"),
						},
					})
					plan.PartOrders[id] = openCodeSeedOrder{Created: created, MessageID: mid, Seq: contentIndex}
					textOrdinal++
					contentIndex++
				case "reasoning":
					id := fmt.Sprintf("%s:reason:%d", mid, reasoningOrdinal)
					plan.Events = append(plan.Events, OpenCodeEvent{
						Type: "session.reasoning.ended", Created: created,
						Data: map[string]any{
							"sessionID": msid, "assistantMessageID": mid,
							"ordinal": reasoningOrdinal, "text": GetStr(cm, "text"),
						},
					})
					plan.PartOrders[id] = openCodeSeedOrder{Created: created, MessageID: mid, Seq: contentIndex}
					reasoningOrdinal++
					contentIndex++
				case "tool":
					tid := GetStr(cm, "id")
					name := GetStr(cm, "name")
					state, _ := MapGet(cm, "state")
					status := GetStr(state, "status")
					input := state["input"]
					if input == nil {
						input = map[string]any{}
					}
					md, _ := MapGet(state, "metadata")
					if md == nil {
						md = map[string]any{}
					}
					plan.Events = append(plan.Events, OpenCodeEvent{
						Type: "session.tool.called", Created: created,
						Data: map[string]any{
							"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
							"input": input, "metadata": md,
						},
					})
					content := opencodeSeedToolContent(state)
					if status == "completed" {
						plan.Events = append(plan.Events, OpenCodeEvent{
							Type: "session.tool.success", Created: created,
							Data: map[string]any{
								"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
								"content": content, "metadata": md,
							},
						})
					} else if status == "error" {
						plan.Events = append(plan.Events, OpenCodeEvent{
							Type: "session.tool.failed", Created: created,
							Data: map[string]any{
								"sessionID": msid, "assistantMessageID": mid, "id": tid, "name": name,
								"content": content, "error": state["error"], "metadata": md,
							},
						})
					}
					if tid != "" {
						plan.PartOrders[tid] = openCodeSeedOrder{Created: created, MessageID: mid, Seq: contentIndex}
					}
					contentIndex++
				}
			}
			var tokens any
			if tv, ok := data["tokens"]; ok && tv != nil {
				tokens = tv
			} else if info, ok := MapGet(data, "info"); ok {
				if tv, ok := info["tokens"]; ok && tv != nil {
					tokens = tv
				}
			}
			if tokens != nil {
				plan.Events = append(plan.Events, OpenCodeEvent{
					Type: "session.step.ended", Created: created,
					Data: map[string]any{
						"sessionID": msid, "assistantMessageID": mid, "tokens": tokens,
					},
				})
			}
		}
	}
	return plan
}

func (e *externalViewState) clearOpenCodeSeedState() {
	if e == nil {
		return
	}
	e.seedReconcile = false
	e.seedPartOrders = nil
	e.seedInitial = nil
	e.seedSeen = nil
}

// applyOpenCodeSeedPlan applies synthesized events quietly through the normal
// external event path, then arms seed reconciliation for the subsequent
// authoritative history replay.
func (s *contextService) applyOpenCodeSeedPlan(ext *externalViewState, adapterID string, plan openCodeSeedPlan) bool {
	if ext == nil || len(plan.Events) == 0 {
		return false
	}
	ext.clearOpenCodeSeedState()
	s.extBatchDepth++
	changed := false
	for _, ev := range plan.Events {
		ev.AdapterID = adapterID
		if s.applyOpenCodeEventCore(ev, false, false) {
			changed = true
		}
	}
	s.extBatchDepth--
	if s.extBatchDepth == 0 {
		s.flushExternalPendingTexts()
	}
	orders := make(map[string]openCodeSeedOrder, len(plan.PartOrders))
	initial := make(map[string]bool, len(plan.PartOrders))
	for id, ord := range plan.PartOrders {
		if _, ok := ext.partIdx[id]; ok {
			orders[id] = ord
			initial[id] = true
		}
	}
	if len(orders) > 0 {
		ext.seedReconcile = true
		ext.seedPartOrders = orders
		ext.seedInitial = initial
		ext.seedSeen = map[string]bool{}
	}
	return changed
}

// seedRestoredTranscripts seeds every restored/reopened external view for the
// adapter from the bounded local opencode.db transcript. Missing, malformed,
// unsafe or empty stores simply leave the view untouched so HTTP replay fills
// it as before.
func (s *contextService) seedRestoredTranscripts(adapterID string, sessions []string) {
	if s == nil || s.vm == nil || len(sessions) == 0 {
		return
	}
	seen := make(map[string]bool, len(sessions))
	for _, sid := range sessions {
		if sid == "" || seen[sid] {
			continue
		}
		seen[sid] = true
		rec := s.vm.findExternal(adapterID, sid)
		if rec == nil || rec.Kind != viewKindExternal || rec.External == nil {
			continue
		}
		ext := rec.External
		ext.clearOpenCodeSeedState()
		if len(ext.Parts) > 0 {
			continue
		}
		plan, ok := s.openCodeSeedPlanForView(ext)
		if !ok || len(plan.Events) == 0 {
			continue
		}
		s.applyOpenCodeSeedPlan(ext, adapterID, plan)
	}
}

func openCodeSeedEventMessageID(ev OpenCodeEvent) string {
	data := ev.Data
	if data == nil {
		return ""
	}
	switch ev.Type {
	case "session.inbox.enqueued", "session.inbox.delivered":
		if id := GetStr(data, "inboxID"); id != "" {
			return id
		}
		return GetStr(data, "inboxId")
	case "session.synthetic":
		return GetStr(data, "id")
	case "session.instructions.updated", "session.skill.activated":
		return GetStr(data, "id")
	case "session.text.started", "session.text.delta", "session.text.ended",
		"session.reasoning.started", "session.reasoning.delta", "session.reasoning.ended",
		"session.tool.input.started", "session.tool.input.delta",
		"session.tool.input.ended", "session.tool.called", "session.tool.progress",
		"session.tool.success", "session.tool.failed":
		if id := GetStr(data, "assistantMessageID"); id != "" {
			return id
		}
		return GetStr(data, "messageID")
	}
	return ""
}

// reconcileOpenCodeSeedNewParts moves transcript parts created by later HTTP
// history replay to their chronological position relative to the seeded suffix.
// Existing seeded/mainstream part IDs are updated in place by upsertPart and
// never duplicated.
func (e *externalViewState) reconcileOpenCodeSeedNewParts(ev OpenCodeEvent, before int) bool {
	if e == nil || !e.seedReconcile || before < 0 || before >= len(e.Parts) {
		return false
	}
	msgID := openCodeSeedEventMessageID(ev)
	if msgID == "" || ev.Created <= 0 {
		return false
	}
	newParts := append([]*externalPart(nil), e.Parts[before:]...)
	moved := false
	for _, p := range newParts {
		if p == nil {
			continue
		}
		if _, exists := e.seedPartOrders[p.ID]; exists {
			continue
		}
		seq := 0
		for _, ord := range e.seedPartOrders {
			if ord.MessageID != msgID {
				continue
			}
			if ord.Seq >= seq {
				seq = ord.Seq + 1
			}
		}
		ord := openCodeSeedOrder{Created: ev.Created, MessageID: msgID, Seq: seq}
		e.seedPartOrders[p.ID] = ord
		cur, ok := e.partIdx[p.ID]
		if !ok || cur <= 0 || cur >= len(e.Parts) {
			continue
		}
		idx := cur
		for i := 0; i < cur; i++ {
			q := e.Parts[i]
			if q == nil || q == p {
				continue
			}
			qord, has := e.seedPartOrders[q.ID]
			if !has {
				continue
			}
			if ord.less(qord) {
				idx = i
				break
			}
		}
		if idx == cur {
			continue
		}
		copy(e.Parts[idx+1:cur+1], e.Parts[idx:cur])
		e.Parts[idx] = p
		e.partIdx = make(map[string]int, len(e.Parts))
		for i, part := range e.Parts {
			if part != nil {
				e.partIdx[part.ID] = i
			}
		}
		e.partsRev++
		e.partsContentRev++
		moved = true
	}
	return moved
}

// reconcileOpenCodeSeedAuthoritative removes seeded parts that an
// authoritative HTTP history replay (one that actually delivered events) did
// not mention, e.g. a message reverted while Trich was closed. If history
// replay delivered nothing (network failure), the local seed is kept intact.
func (e *externalViewState) reconcileOpenCodeSeedAuthoritative() bool {
	if e == nil || !e.seedReconcile || len(e.seedInitial) == 0 || len(e.seedSeen) == 0 {
		return false
	}
	changed := false
	for id := range e.seedInitial {
		if e.seedSeen[id] {
			continue
		}
		if e.removePart(id) {
			changed = true
		}
	}
	return changed
}
