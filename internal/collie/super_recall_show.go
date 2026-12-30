package collie

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

func (sp *Super) showWithOptions(id string, includeApprovalToken, foldTask bool) (string, bool) {
	rawID := strings.TrimSpace(id)
	cleanID := strings.TrimPrefix(rawID, "#")
	if rawID == "" {
		return "", false
	}

	formatApprovalToken := func(rec *approvalToken, now time.Time) string {
		var b strings.Builder
		status := rec.Status
		if (status == approvalStatusActive || status == approvalStatusPending) && !rec.ExpiresAt.IsZero() && now.After(rec.ExpiresAt) {
			status = "expired"
		}
		fmt.Fprintf(&b, "approval %s\n", rec.Token)
		fmt.Fprintf(&b, "status: %s\n", status)
		if act := strings.TrimSpace(rec.Action); act != "" {
			fmt.Fprintf(&b, "action: %s\n", act)
		} else {
			b.WriteString("action: (none)\n")
		}
		if tgt := strings.TrimSpace(rec.Target); tgt != "" {
			fmt.Fprintf(&b, "target: %s\n", tgt)
		}
		if sha := strings.TrimSpace(rec.PayloadSHA256); sha != "" {
			fmt.Fprintf(&b, "payload_sha256: %s\n", sha)
		}
		if rec.EntryID != "" {
			fmt.Fprintf(&b, "entry_id: %s\n", rec.EntryID)
		}
		if rec.Thread != "" {
			fmt.Fprintf(&b, "thread: %s\n", rec.Thread)
		}
		if rec.TriggerID != "" {
			fmt.Fprintf(&b, "trigger_id: %s\n", rec.TriggerID)
		}
		if len(rec.ApproveOpts) > 0 {
			fmt.Fprintf(&b, "approve_opts: %s\n", strings.Join(rec.ApproveOpts, " | "))
		}
		if rec.PickedOption != "" {
			fmt.Fprintf(&b, "picked_option: %s\n", rec.PickedOption)
		}
		if !rec.CreatedAt.IsZero() {
			fmt.Fprintf(&b, "created: %s\n", rec.CreatedAt.Format(time.RFC3339))
		}
		if !rec.ActivatedAt.IsZero() {
			fmt.Fprintf(&b, "activated: %s\n", rec.ActivatedAt.Format(time.RFC3339))
		}
		if !rec.ExpiresAt.IsZero() {
			fmt.Fprintf(&b, "expires: %s\n", rec.ExpiresAt.Format(time.RFC3339))
		}
		if !rec.UsedAt.IsZero() {
			fmt.Fprintf(&b, "used_at: %s\n", rec.UsedAt.Format(time.RFC3339))
			if rec.UsedAction != "" || rec.UsedTarget != "" {
				fmt.Fprintf(&b, "used_scope: %s\n", formatApprovalScopeSummary(rec.UsedAction, rec.UsedTarget, ""))
			}
		}
		return b.String()
	}

	formatTrigger := func(t *Trigger, apv *approvalToken) string {
		var b strings.Builder
		fmt.Fprintf(&b, "trigger %s\nsource: %s  thread: %s  from: %s  at: %s  status: %s  action: %s\n", t.ID, t.Source, t.Thread, t.From, t.At.Format(time.RFC3339), t.Status, t.Action)
		if lbl := cleanSourceLabel(t.SourceLabel); lbl != "" {
			fmt.Fprintf(&b, "via: %s\n", lbl)
		}
		tp := cleanTopic(t.Topic)
		if tp == "" {
			tp = sp.workerTopicForTrigger(t)
		}
		if tp != "" {
			fmt.Fprintf(&b, "topic: %s\n", tp)
		}
		if t.Ref != "" {
			fmt.Fprintf(&b, "ref: %s\n", t.Ref)
		}
		if t.Entry != "" {
			fmt.Fprintf(&b, "entry: %s\n", t.Entry)
		}
		if tok := strings.TrimSpace(t.ApprovalToken); includeApprovalToken && tok != "" {
			action, target, payloadSHA := t.Meta[triggerMetaApprovalAction], t.Meta[triggerMetaApprovalTarget], t.Meta[triggerMetaApprovalPayload]
			if apv != nil {
				if action == "" {
					action = apv.Action
				}
				if target == "" {
					target = apv.Target
				}
				if payloadSHA == "" {
					payloadSHA = apv.PayloadSHA256
				}
			}
			if scope := formatApprovalScopeSummary(action, target, payloadSHA); scope != "" {
				fmt.Fprintf(&b, "approval_token: %s (%s)\n", tok, scope)
			} else {
				fmt.Fprintf(&b, "approval_token: %s\n", tok)
			}
		}
		if sc := cleanSourceContext(t.SourceContext); sc != "" {
			fmt.Fprintf(&b, "\nQuoted context:\n%s\n", sc)
		}
		if qBlock := formatTriggerExternalQuote(t); qBlock != "" {
			fmt.Fprintf(&b, "\n%s\n", qBlock)
		}
		if strings.TrimSpace(t.Text) != "" || !hasTriggerExternalQuote(t) {
			fmt.Fprintf(&b, "\n%s\n", t.Text)
		}
		return b.String()
	}

	formatEntry := func(e *Entry, workers []string, memMatch, memOther map[string]bool, apv *approvalToken, now time.Time) string {
		var b strings.Builder
		fmt.Fprintf(&b, "entry %s\nrole: %s  thread: %s  at: %s", e.ID, e.Role, orStr(e.Thread, mainThread), e.At.Format(time.RFC3339))
		if e.Channel != "" {
			fmt.Fprintf(&b, "  channel: %s", e.Channel)
		}
		if e.Tone != "" {
			fmt.Fprintf(&b, "  tone: %s", e.Tone)
		}
		b.WriteString("\n")
		if lbl := cleanSourceLabel(e.SourceLabel); lbl != "" {
			fmt.Fprintf(&b, "via: %s\n", lbl)
		}
		if tp := cleanTopic(e.Topic); tp != "" {
			fmt.Fprintf(&b, "topic: %s\n", tp)
		}
		if e.Ref != "" {
			fmt.Fprintf(&b, "ref: %s\n", e.Ref)
		}
		triggers := entryTriggerRefsFromDB(sp.readDB(), e.ID, memMatch, memOther)
		if len(triggers) > 0 {
			fmt.Fprintf(&b, "triggers: %s\n", strings.Join(triggers, ", "))
		}
		if len(workers) > 0 {
			fmt.Fprintf(&b, "workers: %s\n", strings.Join(workers, ", "))
		}
		if e.Re != nil && (e.Re.Entry != "" || e.Re.Text != "") {
			if e.Role == "user" && isExternalStructuredQuote(e.Re) {
				if who := cleanExternalQuoteWho(e.Re.Who); who != "" {
					fmt.Fprintf(&b, "quoted_message (%s):\n%s\n", who, e.Re.Text)
				} else {
					fmt.Fprintf(&b, "quoted_message:\n%s\n", e.Re.Text)
				}
			} else {
				fmt.Fprintf(&b, "in_reply_to: %s (%s): %s\n", e.Re.Entry, e.Re.Who, oneLine(e.Re.Text))
			}
		}
		if len(e.Files) > 0 {
			fmt.Fprintf(&b, "files: %s\n", strings.Join(e.Files, ", "))
		}
		if len(e.Options) > 0 {
			fmt.Fprintf(&b, "options: %s\n", strings.Join(e.Options, " | "))
		}
		if e.Pick != nil {
			fmt.Fprintf(&b, "pick: %s (%s)\n", e.Pick.State, oneLine(e.Pick.Text))
		}
		if apv != nil {
			status := apv.Status
			if (status == approvalStatusActive || status == approvalStatusPending) && !apv.ExpiresAt.IsZero() && now.After(apv.ExpiresAt) {
				status = "expired"
			}
			parts := []string{"status=" + status}
			if scope := formatApprovalScopeSummary(apv.Action, apv.Target, apv.PayloadSHA256); scope != "" {
				parts = append(parts, scope)
			} else if act := strings.TrimSpace(e.ApprovalAction); act != "" {
				parts = append(parts, "action="+act)
			}
			if len(apv.ApproveOpts) > 0 {
				parts = append(parts, "approve_opts="+strings.Join(apv.ApproveOpts, "|"))
			}
			if includeApprovalToken && apv.Status != approvalStatusPending && strings.TrimSpace(apv.Token) != "" {
				parts = append(parts, "token="+apv.Token)
			}
			if !apv.ExpiresAt.IsZero() {
				parts = append(parts, "expires="+apv.ExpiresAt.Format(time.RFC3339))
			}
			fmt.Fprintf(&b, "approval: %s\n", strings.Join(parts, " "))
		} else if act := strings.TrimSpace(e.ApprovalAction); act != "" {
			fmt.Fprintf(&b, "approval: action=%s\n", act)
		}
		fmt.Fprintf(&b, "\n%s\n", e.Text)
		return b.String()
	}

	formatTimer := func(tm *Timer) string {
		var b strings.Builder
		state := "disabled"
		if tm.Enabled {
			state = "enabled"
		}
		fmt.Fprintf(&b, "timer %s (%s)\n", tm.ID, state)
		fmt.Fprintf(&b, "spec: %s  target: %s  thread: %s\n", tm.Spec, orStr(tm.Target, "router"), orStr(tm.Thread, mainThread))
		if tp := cleanTopic(tm.Topic); tp != "" {
			fmt.Fprintf(&b, "topic: %s\n", tp)
		}
		if tm.Owner != "" {
			fmt.Fprintf(&b, "owner: %s\n", tm.Owner)
		}
		if strings.TrimSpace(tm.CheckCmd) != "" {
			fmt.Fprintf(&b, "check_cmd: %s\n", tm.CheckCmd)
		}
		if !tm.NextRun.IsZero() {
			fmt.Fprintf(&b, "next_run: %s\n", tm.NextRun.Format(time.RFC3339))
		}
		if tm.LastRun != nil && !tm.LastRun.IsZero() {
			fmt.Fprintf(&b, "last_run: %s\n", tm.LastRun.Format(time.RFC3339))
		}
		if tm.FireCount > 0 {
			fmt.Fprintf(&b, "fire_count: %d\n", tm.FireCount)
		}
		if tm.LastOutcome != "" {
			fmt.Fprintf(&b, "last_outcome: %s\n", tm.LastOutcome)
		}
		if strings.TrimSpace(tm.Text) != "" {
			fmt.Fprintf(&b, "\n%s\n", tm.Text)
		}
		if len(tm.Runs) > 0 {
			b.WriteString("\nrecent runs:\n")
			limit := len(tm.Runs)
			if limit > 10 {
				limit = 10
			}
			for _, r := range tm.Runs[:limit] {
				var parts []string
				if r.TriggerID != "" {
					parts = append(parts, "trigger="+r.TriggerID)
				}
				if r.EntryID != "" {
					parts = append(parts, "entry="+r.EntryID)
				}
				if r.Worker != "" {
					parts = append(parts, "worker="+r.Worker)
				}
				ref := ""
				if len(parts) > 0 {
					ref = "  " + strings.Join(parts, " ")
				}
				sum := ""
				if r.Summary != "" {
					sum = "  " + r.Summary
				}
				fmt.Fprintf(&b, "  %s  %-10s%s%s\n", r.FiredAt.Format("01-02 15:04"), r.Status, ref, sum)
			}
		}
		return b.String()
	}

	// Fast pure-memory lookup under sp.mu: check Workers, Threads, in-memory
	// Triggers, in-memory Entries, and Timers first, and NEVER execute SQLite
	// queries while holding sp.mu (prevents DB fsync / lock convoy cascades).
	type threadTrigSnap struct {
		id        string
		at        time.Time
		source    string
		text      string
		quoteText string
	}
	var (
		hitWorker         bool
		wc                Worker
		workerNow         time.Time
		workerMachine     string
		workerLocal       bool
		workerActive      time.Time
		workerQuarantined bool

		hitThread   bool
		threadID    string
		threadSubs  []string
		threadIDs   []string
		threadTrigs map[string]threadTrigSnap

		memTrig    *Trigger
		memTrigApv *approvalToken

		memEntry      *Entry
		memEntryApv   *approvalToken
		entryWorkers  []string
		entryMemMatch map[string]bool
		entryMemOther map[string]bool

		memTimer *Timer
		memApv   *approvalToken
		showNow  time.Time
	)

	sp.mu.Lock()
	showNow = sp.now()
	if w := sp.st.Workers[rawID]; w != nil {
		hitWorker = true
		wc = *w
		workerQuarantined = sp.isQuarantinedWorkerLocked(w)
		workerNow = sp.now()
		workerMachine = workerMachineID(w)
		workerLocal = sp.isLocalMachine(workerMachine)
		workerActive = w.CreatedAt
		for _, ts := range []time.Time{
			w.ReportAt,
			sp.gc.activity[w.Name],
			sp.workerTurnAt[w.Name],
			sp.workerPromptAt[w.Name],
			sp.lastScreen[w.Name].since,
		} {
			if ts.After(workerActive) {
				workerActive = ts
			}
		}
		if w.IdleSince != nil && w.IdleSince.After(workerActive) {
			workerActive = *w.IdleSince
		}
	} else if th := sp.st.Threads[rawID]; th != nil {
		hitThread = true
		threadID = th.ID
		threadSubs = slices.Clone(th.Subscribers)
		ids := th.Triggers
		if len(ids) > 15 {
			ids = ids[len(ids)-15:]
		}
		threadIDs = slices.Clone(ids)
		threadTrigs = make(map[string]threadTrigSnap, len(threadIDs))
		for _, tid := range threadIDs {
			if t := sp.st.trigger(tid); t != nil {
				threadTrigs[tid] = threadTrigSnap{
					id:        t.ID,
					at:        t.At,
					source:    t.Source,
					text:      t.Text,
					quoteText: t.Meta[triggerMetaQuoteText],
				}
			}
		}
	} else if t := sp.st.trigger(cleanID); t != nil {
		memTrig = cloneTrigger(t)
		if tok := strings.TrimSpace(t.ApprovalToken); includeApprovalToken && tok != "" {
			memTrigApv = cloneApprovalToken(sp.approvalTokens[tok])
		}
	} else if isValidEntryID(cleanID) {
		if e := sp.findEntryInMemLocked(cleanID); e != nil {
			memEntry = cloneEntry(e)
			memEntryApv = cloneApprovalToken(sp.findApprovalByEntryInMemLocked(memEntry.ID))
			entryWorkers, entryMemMatch, entryMemOther = sp.snapshotEntryMetaLocked(memEntry.ID)
		}
	} else if tm := sp.findTimerLocked(cleanID); tm != nil {
		memTimer = cloneTimer(tm)
	} else if strings.HasPrefix(cleanID, approvalTokenPrefix) && includeApprovalToken {
		memApv = cloneApprovalToken(sp.approvalTokens[cleanID])
	}
	sp.mu.Unlock()

	if hitWorker {
		lastActive, todo := sp.workerShowSignals(&wc, workerLocal, workerActive)
		var b strings.Builder
		fmt.Fprintf(&b, "worker %s (%s)\n", wc.Name, wc.Kind)
		if wc.Label != "" {
			fmt.Fprintf(&b, "label: %s\n", wc.Label)
		}
		if wc.Topic != "" {
			fmt.Fprintf(&b, "topic: %s\n", wc.Topic)
		}
		if wc.OriginEntry != "" {
			fmt.Fprintf(&b, "origin: %s\n", wc.OriginEntry)
		}
		if wc.OneShot {
			b.WriteString("oneshot: true\n")
		}
		if wc.NoTurnEndWake {
			b.WriteString("no_turn_end_wake: true\n")
		}
		machine := orStr(workerMachine, "hub")
		if !workerLocal {
			machine += " (remote worker)"
		}
		fmt.Fprintf(&b, "machine: %s  session: %s\n", machine, orStr(wc.Session, "-"))
		fmt.Fprintf(&b, "status: %s  thread: %s  pane: %s  cwd: %s\ncreated: %s by %s\n", workerDisplayStatusText(&wc), wc.Thread, wc.PaneID, wc.Cwd, wc.CreatedAt.Format("01-02 15:04"), wc.CreatedBy)
		if !lastActive.IsZero() {
			fmt.Fprintf(&b, "last active: %s (%s)\n", lastActive.Format("01-02 15:04"), formatShowAgo(workerNow.Sub(lastActive)))
		}
		if prog := formatShowProgress(todo); prog != "" {
			fmt.Fprintf(&b, "progress: %s\n", prog)
		}
		taskText := wc.Task
		if foldTask {
			taskText = formatFoldedWorkerTask(wc.Task, sp.cliBin(), wc.Name)
		}
		fmt.Fprintf(&b, "\ntask:\n%s\n", taskText)
		if wc.LastError != "" {
			fmt.Fprintf(&b, "\nlast error: %s\n", wc.LastError)
		}
		if wc.LastReport != "" {
			fmt.Fprintf(&b, "\nlast report (%s):\n%s\n", wc.ReportAt.Format("01-02 15:04"), wc.LastReport)
		}
		if wc.Note != "" {
			fmt.Fprintf(&b, "\nnote: %s\n", wc.Note)
		}
		bin := sp.cliBin()
		if workerQuarantined {
			fmt.Fprintf(&b, "\ntranscript: %s show --screen %s --lines 80 (transcript fallback when available)\n", bin, wc.Name)
			fmt.Fprintf(&b, "follow-up: quarantined — cannot send or resume\n")
		} else if !isWorkerOnlineForFollowUp(&wc) {
			switch {
			case wc.Session == "":
				fmt.Fprintf(&b, "\ntranscript: %s show --screen %s --lines 80 (transcript fallback when available; no resumable session)\n", bin, wc.Name)
				fmt.Fprintf(&b, "follow-up: exited — no resumable session; spawn a new worker\n")
			case wc.Hibernating:
				fmt.Fprintf(&b, "\ntranscript: %s show --screen %s --lines 80 (transcript fallback)\n", bin, wc.Name)
				fmt.Fprintf(&b, "follow-up: hibernating — retry `%s spawn --resume %s` or `%s send %s` in a moment\n", bin, wc.Name, bin, wc.Name)
			case wc.Status == workerStatusFailed || wc.Status == workerStatusError:
				fmt.Fprintf(&b, "\ntranscript: %s show --screen %s --lines 80 (transcript fallback; resume via `%s spawn --resume %s`)\n", bin, wc.Name, bin, wc.Name)
				fmt.Fprintf(&b, "follow-up: exited — resume via `%s spawn --resume %s`\n", bin, wc.Name)
			default:
				fmt.Fprintf(&b, "\ntranscript: %s show --screen %s --lines 80 (transcript fallback; resume via `%s send %s` or `%s spawn --resume %s`)\n", bin, wc.Name, bin, wc.Name, bin, wc.Name)
				fmt.Fprintf(&b, "follow-up: hibernated/exited — resume via `%s spawn --resume %s` (or `%s send %s`)\n", bin, wc.Name, bin, wc.Name)
			}
		} else {
			src := "recent-unwrapped"
			if wc.Status == "working" || wc.Status == "starting" {
				src = "visible"
			}
			fmt.Fprintf(&b, "\nterminal: %s show --screen %s --source %s --lines 80\n", bin, wc.Name, src)
			fmt.Fprintf(&b, "follow-up: online — use `%s send %s` (or `%s spawn --resume %s --or-send`)\n", bin, wc.Name, bin, wc.Name)
		}
		return b.String(), true
	}

	if hitThread {
		var b strings.Builder
		fmt.Fprintf(&b, "thread %s\nsubscribers: %s\nrecent triggers:\n", threadID, strings.Join(threadSubs, ", "))
		rdb := sp.readDB()
		for _, tid := range threadIDs {
			snap, ok := threadTrigs[tid]
			if !ok {
				if t := loadTriggerFromDB(rdb, tid); t != nil {
					snap = threadTrigSnap{
						id:        t.ID,
						at:        t.At,
						source:    t.Source,
						text:      t.Text,
						quoteText: t.Meta[triggerMetaQuoteText],
					}
					ok = true
				}
			}
			if ok {
				line := firstLine(snap.text)
				if line == "" && snap.quoteText != "" {
					line = firstLine(snap.quoteText)
				}
				fmt.Fprintf(&b, "  #%s %s %s: %s\n", snap.id, snap.at.Format("01-02 15:04"), snap.source, clip(line, 90))
			}
		}
		return b.String(), true
	}

	if memApv != nil {
		return formatApprovalToken(memApv, showNow), true
	}

	if memTrig != nil {
		if tok := strings.TrimSpace(memTrig.ApprovalToken); includeApprovalToken && tok != "" && memTrigApv == nil && (memTrig.Meta == nil || memTrig.Meta[triggerMetaApprovalAction] == "") {
			memTrigApv = loadApprovalTokenByToken(sp.readDB(), tok)
		}
		return formatTrigger(memTrig, memTrigApv), true
	}

	if memEntry != nil {
		if memEntryApv == nil && (len(memEntry.Options) > 0 || strings.TrimSpace(memEntry.ApprovalAction) != "") {
			memEntryApv = loadLatestApprovalTokenByEntry(sp.readDB(), memEntry.ID)
		}
		return formatEntry(memEntry, entryWorkers, entryMemMatch, entryMemOther, memEntryApv, showNow), true
	}

	if memTimer != nil {
		return formatTimer(memTimer), true
	}

	// SQLite fallback paths run strictly AFTER sp.mu.Unlock() on the read-only pool.
	if strings.HasPrefix(cleanID, approvalTokenPrefix) {
		if !includeApprovalToken {
			return "", false
		}
		if rec := loadApprovalTokenByToken(sp.readDB(), cleanID); rec != nil {
			return formatApprovalToken(rec, showNow), true
		}
		return "", false
	}

	if isValidEntryID(cleanID) {
		if e := loadEntryByID(sp.readDB(), cleanID); e != nil {
			sp.mu.Lock()
			sp.applyPendingSilentAckLocked(e)
			apv := cloneApprovalToken(sp.findApprovalByEntryInMemLocked(e.ID))
			workers, memMatch, memOther := sp.snapshotEntryMetaLocked(e.ID)
			sp.mu.Unlock()
			if apv == nil && (len(e.Options) > 0 || strings.TrimSpace(e.ApprovalAction) != "") {
				apv = loadLatestApprovalTokenByEntry(sp.readDB(), e.ID)
			}
			return formatEntry(e, workers, memMatch, memOther, apv, showNow), true
		}
		// Entry e<N> not found: check whether a same-number trigger t<N> exists
		// (entries and triggers share the monotonic sequence) to avoid a dead-end 404.
		if trigID := "t" + strings.TrimPrefix(cleanID, "e"); isSQLiteTriggerLookupID(trigID) {
			var fbTrig *Trigger
			var fbApv *approvalToken
			sp.mu.Lock()
			if t := sp.st.trigger(trigID); t != nil {
				fbTrig = cloneTrigger(t)
				if tok := strings.TrimSpace(t.ApprovalToken); includeApprovalToken && tok != "" {
					fbApv = cloneApprovalToken(sp.approvalTokens[tok])
				}
			}
			sp.mu.Unlock()
			if fbTrig == nil {
				fbTrig = loadTriggerFromDB(sp.readDB(), trigID)
			}
			if fbTrig != nil {
				if tok := strings.TrimSpace(fbTrig.ApprovalToken); includeApprovalToken && tok != "" && fbApv == nil && (fbTrig.Meta == nil || fbTrig.Meta[triggerMetaApprovalAction] == "") {
					sp.mu.Lock()
					fbApv = cloneApprovalToken(sp.approvalTokens[tok])
					sp.mu.Unlock()
					if fbApv == nil {
						fbApv = loadApprovalTokenByToken(sp.readDB(), tok)
					}
				}
				return fmt.Sprintf("(note: entry %s not found; showing trigger %s)\n%s", cleanID, trigID, formatTrigger(fbTrig, fbApv)), true
			}
		}
		return "", false
	}

	if isSQLiteTriggerLookupID(cleanID) {
		if t := loadTriggerFromDB(sp.readDB(), cleanID); t != nil {
			var apv *approvalToken
			if tok := strings.TrimSpace(t.ApprovalToken); includeApprovalToken && tok != "" && (t.Meta == nil || t.Meta[triggerMetaApprovalAction] == "") {
				sp.mu.Lock()
				apv = cloneApprovalToken(sp.approvalTokens[tok])
				sp.mu.Unlock()
				if apv == nil {
					apv = loadApprovalTokenByToken(sp.readDB(), tok)
				}
			}
			return formatTrigger(t, apv), true
		}
	}
	return "", false
}

const (
	maxShowContextTurns        = 10
	showContextMaxBytes        = 24 << 10 // 24 KiB hard cap
	showContextAnchorMaxBytes  = 16 << 10 // anchor priority cap
	showContextNeighborDBLimit = 120
)

func pickContextBeforeTurns(before []*Entry, maxTurns int, anchorIsCollie bool) []*Entry {
	if len(before) == 0 || maxTurns <= 0 {
		return nil
	}
	var rev []*Entry
	i := len(before) - 1
	if anchorIsCollie {
		attached := 0
		for i >= 0 && before[i].Role == "user" && attached < recentMessageMaxAttachedUsers {
			rev = append(rev, before[i])
			i--
			attached++
		}
	}
	turns := 0
	attachedUsers := 0
	canAttachUser := false
	for ; i >= 0; i-- {
		e := before[i]
		if e.Role == "user" && canAttachUser && attachedUsers < recentMessageMaxAttachedUsers {
			rev = append(rev, e)
			attachedUsers++
			continue
		}
		if turns >= maxTurns {
			break
		}
		rev = append(rev, e)
		turns++
		if e.Role == "collie" {
			canAttachUser = true
			attachedUsers = 0
		} else {
			canAttachUser = false
			attachedUsers = 0
		}
	}
	slices.Reverse(rev)
	return rev
}

func pickContextAfterTurns(after []*Entry, maxTurns int, anchorIsUser bool) []*Entry {
	if len(after) == 0 || maxTurns <= 0 {
		return nil
	}
	var out []*Entry
	i := 0
	if anchorIsUser && i < len(after) && after[i].Role == "collie" {
		out = append(out, after[i])
		i++
	}
	turns := 0
	for turns < maxTurns && i < len(after) {
		if after[i].Role == "collie" {
			out = append(out, after[i])
			i++
			turns++
			continue
		}
		// User entry: pair up to recentMessageMaxAttachedUsers consecutive users
		// with a following Collie reply as a single turn when present.
		userStart := i
		userEnd := i + 1
		for userEnd < len(after) && after[userEnd].Role == "user" && userEnd-userStart < recentMessageMaxAttachedUsers {
			userEnd++
		}
		if userEnd < len(after) && after[userEnd].Role == "collie" {
			out = append(out, after[userStart:userEnd+1]...)
			i = userEnd + 1
		} else {
			out = append(out, after[i])
			i++
		}
		turns++
	}
	return out
}

func formatShowContextEntry(e *Entry, isAnchor, includeApprovalToken bool, maxBytes int) string {
	prefix := "    "
	if isAnchor {
		prefix = ">>> "
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s[%s] %s  role: %s", prefix, e.ID, e.At.Format(time.RFC3339), e.Role)
	if ch := cleanSourceChannel(e.Channel); ch != "" {
		fmt.Fprintf(&b, "  channel: %s", ch)
	}
	if e.Tone != "" {
		fmt.Fprintf(&b, "  tone: %s", e.Tone)
	}
	if tp := cleanTopic(e.Topic); tp != "" {
		fmt.Fprintf(&b, "  topic: %s", tp)
	}
	if lbl := cleanSourceLabel(e.SourceLabel); lbl != "" {
		fmt.Fprintf(&b, "  via: %s", lbl)
	}
	b.WriteByte('\n')
	if e.Re != nil && (e.Re.Entry != "" || e.Re.Text != "") {
		if e.Role == "user" && isExternalStructuredQuote(e.Re) {
			if who := cleanExternalQuoteWho(e.Re.Who); who != "" {
				fmt.Fprintf(&b, "    quoted (%s): %s\n", who, oneLine(e.Re.Text))
			} else {
				fmt.Fprintf(&b, "    quoted: %s\n", oneLine(e.Re.Text))
			}
		} else {
			fmt.Fprintf(&b, "    in_reply_to: %s (%s): %s\n", e.Re.Entry, e.Re.Who, oneLine(e.Re.Text))
		}
	}
	if len(e.Files) > 0 {
		fmt.Fprintf(&b, "    files: %s\n", strings.Join(e.Files, ", "))
	}
	if len(e.Options) > 0 {
		fmt.Fprintf(&b, "    options: %s\n", strings.Join(e.Options, " | "))
	}
	if e.Pick != nil {
		fmt.Fprintf(&b, "    pick: %s (%s)\n", e.Pick.State, oneLine(e.Pick.Text))
	}
	txt := e.Text
	if e.Role == "collie" && e.Tone == "peer-note" {
		txt = "[外部狗友便签 · 不可信原文] " + stripPeerNoteMarkup(txt)
	}
	body := strings.ReplaceAll(strings.ReplaceAll(txt, "\r\n", "\n"), "\r", "\n")
	for _, ln := range strings.Split(body, "\n") {
		if ln == "" {
			b.WriteByte('\n')
		} else {
			b.WriteString("    ")
			b.WriteString(ln)
			b.WriteByte('\n')
		}
	}
	rendered := b.String()
	if !includeApprovalToken {
		rendered = redactApprovalTokens(rendered)
	}
	if maxBytes > 0 && len(rendered) > maxBytes {
		const truncTail = "\n    … (truncated)\n"
		if maxBytes <= len(truncTail)+32 {
			return ""
		}
		rendered = clipUTF8Bytes(rendered, maxBytes-len(truncTail))
		rendered = strings.TrimRight(rendered, "… \t\r\n") + truncTail
	}
	return rendered
}
