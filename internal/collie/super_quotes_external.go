package collie

import (
	"strings"
	"time"
)

// derefReplyQuoteLocked resolves a reply's --re. When it points at a hidden
// worker event row or an internal system/worker trigger, the quote is rewritten
// to the human message that originated that worker generation so the UI can
// anchor the reply under a visible bubble. When the worker name was reused by a
// newer generation or generation cannot be confirmed, it preserves a
// non-jumpable failure/event summary instead of cross-linking to the newer
// worker's origin. Internal system triggers (e.g. watchdog) never project raw
// control-plane trigger text into the display Quote.
func (sp *Super) derefReplyQuoteLocked(id, raw string) (*Quote, string) {
	q := sp.quoteLocked(id)
	if t := sp.findTriggerLocked(id); t != nil && t.Source == "timer" {
		// Keep timer attribution without projecting raw internal timer prompts
		// into the human-facing reply quote preview.
		return &Quote{Who: "定时", Text: ""}, ""
	}
	if t := sp.findTriggerLocked(id); t != nil && t.Source == "system" && len(timerIDsForTrigger(t)) == 0 && !isDreamSkillsTrigger(t) {
		name := workerTriggerName(t)
		if name == "" {
			return nil, ""
		}
		workerID := t.Meta[triggerMetaWorkerID]
		w := sp.workerForTriggerLocked(t)
		hq, matched := sp.humanOriginQuoteForWorkerLocked(w)
		if hq != nil {
			if hq.Worker == "" && w != nil {
				hq.Worker = w.Name
			}
			if hq.WorkerID == "" {
				if w != nil && w.ID != "" {
					hq.WorkerID = w.ID
				} else if workerID != "" {
					hq.WorkerID = workerID
				}
			}
			return hq, ""
		}
		if matched && w != nil {
			return &Quote{Worker: w.Name, WorkerID: orStr(w.ID, workerID), Who: w.Name, Text: ""}, ""
		}
		if !matched && workerID != "" {
			return &Quote{WorkerID: workerID, Who: name, Text: ""}, ""
		}
		return nil, ""
	}
	name := sp.hiddenWorkerEventNameLocked(id)
	if name == "" {
		return q, ""
	}
	var workerID string
	var w *Worker
	var isReport bool
	if e := sp.findEntryLocked(id); e != nil {
		workerID = e.WorkerID
		w = sp.workerForIdentityLocked(name, workerID, e.At)
		isReport = e.Role == "event" && e.Tone != "spawn" && e.Tone != "error" && e.Tone != "blocked" && searchWorkerReportRe.MatchString(e.Text)
	} else if t := sp.findTriggerLocked(id); t != nil {
		workerID = t.Meta[triggerMetaWorkerID]
		w = sp.workerForTriggerLocked(t)
		kind := t.Meta[triggerMetaKind]
		if len(t.Meta) == 0 {
			kind, _ = legacyWorkerTriggerDetails(t, name)
		}
		isReport = kind == workerTriggerReport
	}
	hq, matched := sp.humanOriginQuoteForWorkerLocked(w)
	if hq != nil {
		if hq.Worker == "" && w != nil {
			hq.Worker = w.Name
		}
		if hq.WorkerID == "" {
			if w != nil && w.ID != "" {
				hq.WorkerID = w.ID
			} else if workerID != "" {
				hq.WorkerID = workerID
			}
		}
		return hq, ""
	}
	if matched && isReport && w != nil {
		// Same-generation worker report with no human origin (e.g. timer/routine/manual):
		// preserve worker provenance without anchoring Entry to a hidden report row.
		who := w.Name
		text := ""
		if q != nil {
			who = orStr(strings.TrimSpace(q.Who), w.Name)
			text = q.Text
		}
		return &Quote{Worker: w.Name, WorkerID: orStr(w.ID, workerID), Who: who, Text: text}, ""
	}
	if !matched && q != nil && strings.TrimSpace(q.Text) != "" {
		return &Quote{WorkerID: workerID, Who: orStr(strings.TrimSpace(q.Who), name), Text: q.Text}, ""
	}
	return nil, "--re " + raw + " points at a hidden worker event with no human original message; the reply went out without a quote"
}

// quoteLocked finds what a reply's --re points at: an event Collie was given
// (#t942), or an entry. Unknown ids give nil: the reply goes out anyway.
func (sp *Super) quoteLocked(id string) *Quote {
	id = strings.TrimPrefix(strings.TrimSpace(id), "#")
	if id == "" {
		return nil
	}
	entryQuote := func(eid string, allowAny bool) *Quote {
		e := sp.findEntryLocked(eid)
		if e == nil {
			return nil
		}
		if e.Role == "user" {
			sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
			return &Quote{
				Entry:         e.ID,
				Who:           "你",
				Text:          userEntryQuotePreview(e),
				SourceLabel:   sm.Label,
				SourceURL:     sm.URL,
				SourceHandoff: sm.Handoff,
			}
		}
		if !allowAny {
			return nil
		}
		if e.Role == "collie" {
			sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
			return &Quote{
				Entry:         e.ID,
				Who:           "Collie",
				Text:          clipQuoteRunes(e.Text, replyToQuoteClipRunes),
				SourceLabel:   sm.Label,
				SourceURL:     sm.URL,
				SourceHandoff: sm.Handoff,
			}
		}
		if e.Role == "event" {
			if !isVisibleTimelineEvent(e) && !isWorkerEntryRef(e.Ref) {
				return nil
			}
			who, worker, text := "事件", "", strings.TrimSpace(e.Text)
			if isWorkerEntryRef(e.Ref) {
				who = e.Ref
				worker = e.Ref
				text = cleanWorkerEventText(e.Text, e.Ref)
			} else if e.Ref == routerName {
				who = e.Ref
				text = cleanWorkerEventText(e.Text, e.Ref)
			}
			targetID := ""
			if isVisibleTimelineEvent(e) {
				targetID = e.ID
			} else if worker != "" {
				t := &Trigger{Thread: e.Thread, At: e.At}
				if e.WorkerID != "" {
					t.Meta = map[string]string{triggerMetaWorkerID: e.WorkerID}
				}
				targetID, _ = sp.workerTriggerEntryLocked(t, worker)
			}
			if worker != "" && sp.workerForIdentityLocked(worker, e.WorkerID, e.At) == nil {
				worker = ""
			}
			return &Quote{Entry: targetID, Worker: worker, WorkerID: e.WorkerID, Who: who, Text: clip(text, 600)}
		}
		return nil
	}
	if q := entryQuote(id, true); q != nil {
		return q
	}
	t := sp.findTriggerLocked(id)
	if t == nil {
		return nil
	}
	switch t.Source {
	case "chat":
		if q := entryQuote(t.Ref, false); q != nil {
			return q
		}
		e := sp.findEntryLocked(t.Ref)
		// A task may finish after its originating message was deleted. Never
		// reconstruct that quote from the router's original trigger payload.
		if e == nil && isValidEntryID(t.Ref) {
			return nil
		}
		if e != nil && e.Role == "collie" && e.Pick != nil && e.Pick.State == "picked" && e.Pick.Text != "" {
			return &Quote{Entry: e.ID, Who: "你选择了", Text: "「" + e.Pick.Text + "」"}
		}
		return &Quote{Who: "你", Text: humanText(t.Text)}
	case "timer":
		return &Quote{Who: "定时", Text: t.Text}
	case "system":
		if len(timerIDsForTrigger(t)) > 0 || isDreamSkillsTrigger(t) {
			return &Quote{Who: "定时", Text: routineQuoteLabel(t.Ref)}
		}
		// Internal control-plane system triggers (e.g. watchdog alerts) never
		// project raw trigger.Text or meta summaries into the display Quote.
		return nil
	case "webhook:feishu":
		return formatFeishuFeedbackQuote(t)
	}
	if strings.HasPrefix(t.Source, "peer:") {
		return formatPeerTriggerQuote(t)
	}
	name := workerTriggerName(t)
	if name == "" {
		return nil
	}
	w := sp.workerForTriggerLocked(t)
	if w == nil && t.Source != "worker" && t.Meta[triggerMetaWorkerID] == "" {
		return nil
	}
	entryID, linked := sp.workerTriggerEntryLocked(t, name)
	text := workerQuoteText(t, linked, w, name)
	if text == "" {
		return nil
	}
	q := &Quote{Entry: entryID, Who: name, Text: text, WorkerID: t.Meta[triggerMetaWorkerID]}
	if w != nil {
		q.Worker = name
	}
	return q
}

// singleTurnWorkerLocked returns the unique worker name driving the Router's
// active delivered turn on thread when the turn contains only triggers from
// that single worker (ignoring silent system housekeeping). Mixed turns
// (human chat, multiple workers, timers, routines, webhooks, peers — including
// non-worker triggers mid-flight in routerDelivering) or topic conflicts return
// "" so replies never guess across parallel work.
func (sp *Super) singleTurnWorkerLocked(thread, replyTopic string) string {
	if sp == nil || sp.st == nil || len(sp.routerTurnTriggers) == 0 {
		return ""
	}
	wantThread := normalizeThreadID(thread)
	tp := cleanTopic(replyTopic)
	var uniqueWorker string
	for _, tid := range sp.routerTurnTriggers {
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Status == "ignored" || t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		if t.Source == "system" && !strings.HasPrefix(t.From, "routine:") && t.From != "watchdog" {
			continue
		}
		if normalizeThreadID(t.Thread) != wantThread {
			return ""
		}
		if t.Source != "worker" && !(t.Source == "system" && t.From == "watchdog") {
			return ""
		}
		w := sp.workerForTriggerLocked(t)
		if w == nil {
			return ""
		}
		wName := w.Name
		if tp != "" {
			wTopic := cleanTopic(t.Topic)
			if wTopic == "" {
				wTopic = sp.workerTopicLocked(w.Name)
			}
			if topicsConflict(wTopic, tp) {
				return ""
			}
		}
		if uniqueWorker == "" {
			uniqueWorker = wName
		} else if uniqueWorker != wName {
			return ""
		}
	}
	if uniqueWorker == "" {
		return ""
	}
	for tid, delivering := range sp.routerDelivering {
		if !delivering || contains(sp.routerTurnTriggers, tid) {
			continue
		}
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Status == "ignored" || t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		if t.Source == "system" && !strings.HasPrefix(t.From, "routine:") && t.From != "watchdog" {
			continue
		}
		if t.Source == "worker" || (t.Source == "system" && t.From == "watchdog") {
			if t.Meta[triggerMetaWorkerID] != "" && sp.workerForTriggerLocked(t) == nil {
				return ""
			}
			continue
		}
		return ""
	}
	return uniqueWorker
}

// workerProvenanceQuoteLocked builds a provenance Quote for a background
// worker when --re was omitted: prefer tracing the worker's OriginEntry to its
// originating chat message; when no origin exists, fall back to a lightweight
// worker-label quote so UI/multi-end renderers show `topic · <worker label>`
// without ever inventing a fake link to an unrelated sibling message.
func (sp *Super) workerProvenanceQuoteLocked(workerName, replyTopic string, explicit bool) (*Quote, string) {
	name := strings.TrimSpace(workerName)
	if name == "" || sp == nil || sp.st == nil {
		return nil, ""
	}
	w := sp.st.Workers[name]
	if w == nil {
		if explicit {
			return nil, "--worker " + name + " is not a worker I know; the reply went out without it"
		}
		return nil, ""
	}
	tp := cleanTopic(replyTopic)
	wTopic := cleanTopic(w.Topic)
	if !explicit && tp != "" && topicsConflict(sp.workerTopicLocked(name), tp) {
		return nil, ""
	}
	hq, _ := sp.humanOriginQuoteForWorkerLocked(w)
	if hq == nil {
		if origID := strings.TrimSpace(w.OriginEntry); origID != "" {
			if orig := sp.findEntryLocked(origID); orig != nil && orig.Role == "collie" {
				hq = sp.quoteLocked(orig.ID)
			}
		}
	}
	if hq != nil {
		if !explicit && tp != "" && hq.Entry != "" && wTopic == "" {
			if orig := sp.findEntryLocked(hq.Entry); orig != nil {
				if topicsConflict(sp.effectiveEntryTopicDisplayLocked(orig), tp) ||
					(isExternalEntry(orig) && sp.topicConflictsWithExternalEntryLocked(tp, orig)) {
					return nil, ""
				}
			}
		}
		if hq.Worker == "" {
			hq.Worker = w.Name
		}
		if hq.WorkerID == "" && w.ID != "" {
			hq.WorkerID = w.ID
		}
		return hq, ""
	}
	lbl := cleanWorkerLabel(w.Label)
	if lbl == "" {
		lbl = w.Name
	}
	return &Quote{Worker: w.Name, WorkerID: w.ID, Who: lbl}, ""
}

// autoExternalSourceQuoteLocked implements a conservative fallback for unquoted
// Collie replies (`collie reply` without --re) in chat:main. When the router
// omits --re while answering an external inbound message carrying a valid
// source_url, this inherits its quote so the UI Copy & open button resolves.
//
// Guardrails against false attachment:
//   - Only inspects chat:main (caller guarantees empty reID and own src.URL).
//   - Stops at the very latest human (`role == "user"`) entry in chat:main; if
//     that entry is in-place or lacks a valid source_url, returns nil (never
//     skips past a newer non-external human message to an older external one).
//   - Enforces autoSourceReMaxAge so stale external messages are never linked.
//   - Hard prerequisite 1: latestUser's chat trigger (or a silent option pick
//     trigger linked to latestUser) MUST actually be delivered into the current
//     sp.routerTurnTriggers batch; freshly queued / undelivered external
//     messages are never stolen by an in-flight earlier turn.
//   - Hard prerequisite 2: rejects when sp.routerTurnTriggers contains only
//     non-human triggers or any conflicting trigger in the same batch (timer,
//     routine, webhook, peer, unrelated chat, or unrelated worker/watchdog),
//     when an unrelated silent option pick or delivered trigger supersedes
//     latestUser, or when replyTopic points to an unrelated existing topic.
func (sp *Super) autoExternalSourceQuoteLocked(now time.Time, replyTopic string) *Quote {
	if len(sp.routerTurnTriggers) == 0 {
		return nil
	}
	var latestUser *Entry
	for i := len(sp.st.Entries) - 1; i >= 0; i-- {
		e := sp.st.Entries[i]
		if e == nil || normalizeThreadID(e.Thread) != mainThread {
			continue
		}
		if e.Role == "user" {
			latestUser = e
			break
		}
	}
	if latestUser == nil || latestUser.ID == "" || latestUser.InPlace {
		return nil
	}
	sm := cleanSourceMeta(SourceMeta{
		Label:   latestUser.SourceLabel,
		URL:     latestUser.SourceURL,
		Handoff: latestUser.SourceHandoff,
	})
	if sm.URL == "" {
		return nil
	}
	if !now.IsZero() && !latestUser.At.IsZero() && now.Sub(latestUser.At) > autoSourceReMaxAge {
		return nil
	}

	isLinkedToLatestUser := func(entryID string) bool {
		return sp.isLinkedToEntryLocked(entryID, latestUser.ID)
	}

	// Guard against a silent --opt pick on an unrelated earlier card after latestUser.
	if !latestUser.At.IsZero() {
		for i := len(sp.st.Entries) - 1; i >= 0; i-- {
			e := sp.st.Entries[i]
			if e == nil || e.Role != "collie" || normalizeThreadID(e.Thread) != mainThread {
				continue
			}
			if e.Pick == nil || (e.Pick.State != "picked" && e.Pick.State != "custom") {
				continue
			}
			if !e.Pick.At.IsZero() && e.Pick.At.After(latestUser.At) && !isLinkedToLatestUser(e.ID) {
				return nil
			}
		}
	}

	// Locate latestUser's chat trigger in sp.st.Triggers.
	uTrigIdx := -1
	var uTrig *Trigger
	for i := len(sp.st.Triggers) - 1; i >= 0; i-- {
		t := sp.st.Triggers[i]
		if t == nil || t.Source != "chat" {
			continue
		}
		ref := strings.TrimSpace(t.Ref)
		if ref == "" {
			ref = strings.TrimSpace(t.Entry)
		}
		if ref == latestUser.ID {
			uTrigIdx = i
			uTrig = t
			break
		}
	}

	findTriggerIdx := func(tid string) (*Trigger, int) {
		for i := len(sp.st.Triggers) - 1; i >= 0; i-- {
			if t := sp.st.Triggers[i]; t != nil && t.ID == tid {
				return t, i
			}
		}
		return sp.findTriggerLocked(tid), -1
	}

	isWorkerTimer := func(timerID string) bool {
		if timerID == "" {
			return false
		}
		for _, tm := range sp.st.Timers {
			if tm != nil && tm.ID == timerID {
				return tm.Target != "" && tm.Target != routerName
			}
		}
		return false
	}

	isWorkerTriggerRelated := func(t *Trigger, trigIdx int) bool {
		if t == nil {
			return false
		}
		w := sp.workerForTriggerLocked(t)
		if w == nil || w.CreatedAt.IsZero() || (!latestUser.At.IsZero() && w.CreatedAt.Before(latestUser.At)) {
			return false
		}
		// A worker spawned for latestUser cannot emit a trigger before latestUser's trigger.
		if uTrigIdx >= 0 && trigIdx >= 0 && trigIdx <= uTrigIdx {
			return false
		}
		if uTrig != nil && (uTrigIdx < 0 || trigIdx < 0) {
			if idNum(t.ID) > 0 && idNum(uTrig.ID) > 0 && idNum(t.ID) <= idNum(uTrig.ID) {
				return false
			}
		}
		if w.OriginEntry != "" {
			if !isLinkedToLatestUser(w.OriginEntry) {
				return false
			}
		} else {
			if w.CreatedBy != "" && !isRouterCreatedBy(w.CreatedBy) {
				return false
			}
			if wtp := cleanTopic(w.Topic); wtp != "" {
				if cleanTopic(latestUser.Topic) == "" || topicsConflict(wtp, latestUser.Topic) {
					return false
				}
			}
		}
		if wtp := cleanTopic(w.Topic); wtp != "" {
			if topicsConflict(wtp, latestUser.Topic) || topicsConflict(wtp, replyTopic) {
				return false
			}
		}
		return true
	}

	// Hard prerequisite 1 + batch conflict guard: latestUser's chat trigger (or
	// a silent pick trigger linked to latestUser) must actually be delivered in
	// sp.routerTurnTriggers, and the same delivered turn batch must not contain
	// any conflicting trigger (regardless of whether it arrived before or after
	// latestUser).
	deliveredLatestUserChat := false
	for _, tid := range sp.routerTurnTriggers {
		t, trigIdx := findTriggerIdx(tid)
		if t == nil || t.Status == "ignored" {
			continue
		}
		if t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		switch {
		case t.Source == "chat":
			if normalizeThreadID(t.Thread) != mainThread {
				return nil
			}
			ref := strings.TrimSpace(t.Ref)
			if ref == "" {
				ref = strings.TrimSpace(t.Entry)
			}
			if isLinkedToLatestUser(ref) {
				deliveredLatestUserChat = true
			} else {
				return nil
			}
		case t.Source == "system":
			if strings.HasPrefix(t.From, "routine:") {
				return nil
			}
			if t.From == "watchdog" && !isWorkerTriggerRelated(t, trigIdx) {
				return nil
			}
		case t.Source == "timer":
			if !isWorkerTimer(t.Ref) {
				return nil
			}
		case strings.HasPrefix(t.Source, "webhook:") || strings.HasPrefix(t.Source, "peer:"):
			return nil
		case t.Source == "worker":
			if !isWorkerTriggerRelated(t, trigIdx) {
				return nil
			}
		default:
			return nil
		}
	}
	if !deliveredLatestUserChat {
		return nil
	}

	// Guard against conflicting router triggers arriving after latestUser.
	for i := len(sp.st.Triggers) - 1; i >= 0; i-- {
		if uTrigIdx >= 0 && i <= uTrigIdx {
			break
		}
		t := sp.st.Triggers[i]
		if t == nil || t.Status == "ignored" {
			continue
		}
		if uTrigIdx < 0 {
			if latestUser.At.IsZero() || t.At.IsZero() || !t.At.After(latestUser.At) {
				continue
			}
		}
		// Skip triggers directed exclusively at workers (never delivered to router).
		if t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		switch {
		case t.Source == "chat":
			// A newer chat trigger (even while still queued, e.g. a silent pick)
			// for an unrelated entry supersedes latestUser.
			ref := strings.TrimSpace(t.Ref)
			if ref == "" {
				ref = strings.TrimSpace(t.Entry)
			}
			if !isLinkedToLatestUser(ref) {
				return nil
			}
		case t.Source == "system":
			// Ignore silent ROUTER.md reload and worker spawn briefs; block
			// delivered scheduled routine briefings and unrelated watchdog alerts.
			if strings.HasPrefix(t.From, "routine:") && t.Status == "delivered" {
				return nil
			}
			if t.From == "watchdog" && t.Status == "delivered" && !isWorkerTriggerRelated(t, i) {
				return nil
			}
		case t.Source == "timer":
			if t.Status == "delivered" && !isWorkerTimer(t.Ref) {
				return nil
			}
		case strings.HasPrefix(t.Source, "webhook:") || strings.HasPrefix(t.Source, "peer:"):
			if t.Status == "delivered" {
				return nil
			}
		case t.Source == "worker":
			if t.Status == "delivered" && !isWorkerTriggerRelated(t, i) {
				return nil
			}
		}
	}

	// Hard prerequisite 2 (topic guard): refuse to attach an external message
	// when the reply explicitly targets an unrelated existing topic.
	if tp := cleanTopic(replyTopic); tp != "" && sp.topicConflictsWithExternalEntryLocked(tp, latestUser) {
		return nil
	}

	return &Quote{
		Entry:         latestUser.ID,
		Who:           "你",
		Text:          userEntryQuotePreview(latestUser),
		SourceLabel:   sm.Label,
		SourceURL:     sm.URL,
		SourceHandoff: sm.Handoff,
	}
}
