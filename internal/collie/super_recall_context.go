package collie

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
)

// showEntryWithContext renders ±ctxTurns surrounding conversation turns around
// an entry ID (or entry-backed trigger ID) within a hard 24 KiB budget.
// SQLite range scans execute strictly outside sp.mu via sp.readDB() using the
// entries_thread index, merged with the unflushed in-memory tail.
func (sp *Super) showEntryWithContext(id string, ctxTurns int, sameTopic, includeApprovalToken bool) (out string, badReq string, ok bool) {
	rawID := strings.TrimSpace(id)
	cleanID := strings.TrimPrefix(rawID, "#")
	if rawID == "" {
		return "", "", false
	}
	if ctxTurns < 1 || ctxTurns > maxShowContextTurns {
		return "", fmt.Sprintf("context must be an integer between 1 and %d", maxShowContextTurns), false
	}

	var (
		memTrig  *Trigger
		memEntry *Entry
	)
	sp.mu.Lock()
	switch {
	case sp.st.Workers[rawID] != nil:
		sp.mu.Unlock()
		return "", fmt.Sprintf("context is only supported for conversation entries and entry-backed triggers (got worker %q)", rawID), false
	case sp.st.Threads[rawID] != nil:
		sp.mu.Unlock()
		return "", fmt.Sprintf("context is only supported for conversation entries and entry-backed triggers (got thread %q)", rawID), false
	case sp.findTimerLocked(cleanID) != nil:
		sp.mu.Unlock()
		return "", fmt.Sprintf("context is only supported for conversation entries and entry-backed triggers (got timer %q)", cleanID), false
	case strings.HasPrefix(cleanID, approvalTokenPrefix):
		sp.mu.Unlock()
		return "", fmt.Sprintf("context is only supported for conversation entries and entry-backed triggers (got approval token %q)", cleanID), false
	}
	if t := sp.st.trigger(cleanID); t != nil {
		memTrig = cloneTrigger(t)
	} else if isValidEntryID(cleanID) {
		if e := sp.findEntryInMemLocked(cleanID); e != nil {
			memEntry = cloneEntry(e)
		}
	}
	sp.mu.Unlock()

	// SQLite fallback outside sp.mu.
	entryFallbackFrom := ""
	if memTrig == nil && memEntry == nil {
		if isValidEntryID(cleanID) {
			if e := loadEntryByID(sp.readDB(), cleanID); e != nil {
				sp.mu.Lock()
				sp.applyPendingSilentAckLocked(e)
				sp.mu.Unlock()
				memEntry = e
			} else if trigID := "t" + strings.TrimPrefix(cleanID, "e"); isSQLiteTriggerLookupID(trigID) {
				sp.mu.Lock()
				if t := sp.st.trigger(trigID); t != nil {
					memTrig = cloneTrigger(t)
				}
				sp.mu.Unlock()
				if memTrig == nil {
					memTrig = loadTriggerFromDB(sp.readDB(), trigID)
				}
				if memTrig != nil {
					entryFallbackFrom = cleanID
				}
			}
		} else if isSQLiteTriggerLookupID(cleanID) {
			memTrig = loadTriggerFromDB(sp.readDB(), cleanID)
		}
	}

	if memTrig != nil {
		eid := strings.TrimSpace(memTrig.Entry)
		if !isValidEntryID(eid) {
			if entryFallbackFrom != "" {
				return "", fmt.Sprintf("entry %s not found; trigger %s has no linked conversation entry for --context", entryFallbackFrom, memTrig.ID), false
			}
			return "", fmt.Sprintf("trigger %s has no linked conversation entry for --context", memTrig.ID), false
		}
		sp.mu.Lock()
		if e := sp.findEntryInMemLocked(eid); e != nil {
			memEntry = cloneEntry(e)
		}
		sp.mu.Unlock()
		if memEntry == nil {
			if e := loadEntryByID(sp.readDB(), eid); e != nil {
				sp.mu.Lock()
				sp.applyPendingSilentAckLocked(e)
				sp.mu.Unlock()
				memEntry = e
			}
		}
	}

	if memEntry == nil {
		return "", "", false
	}
	if memEntry.Role != "user" && memEntry.Role != "collie" && memEntry.Role != "event" {
		return "", fmt.Sprintf("entry %s (role=%s) is not a conversation entry", memEntry.ID, memEntry.Role), false
	}

	thread := orStr(memEntry.Thread, mainThread)
	targetN := idNum(memEntry.ID)
	dbLimit := showContextNeighborDBLimit
	if sameTopic {
		dbLimit = 240
	}

	byID := map[string]*Entry{}
	if rdb := sp.readDB(); rdb != nil {
		qBefore, argsBefore := entryHistoryQuery(thread, targetN, dbLimit)
		if err := loadEntryRowsWithN(rdb, qBefore, func(e *Entry) {
			if e != nil && e.ID != "" {
				byID[e.ID] = e
			}
		}, argsBefore...); err != nil {
			log.Printf("show context before %s: %v", memEntry.ID, err)
		}
		qAfter, argsAfter := entryHistoryAfterQuery(thread, targetN, dbLimit)
		if err := loadEntryRowsWithN(rdb, qAfter, func(e *Entry) {
			if e != nil && e.ID != "" {
				byID[e.ID] = e
			}
		}, argsAfter...); err != nil {
			log.Printf("show context after %s: %v", memEntry.ID, err)
		}
	}

	// Merge unflushed RAM tail for the same thread (RAM wins on duplicates).
	sp.mu.Lock()
	for _, e := range byID {
		sp.applyPendingSilentAckLocked(e)
	}
	if sp.st != nil {
		for _, e := range sp.st.Entries {
			if e != nil && e.ID != "" && orStr(e.Thread, mainThread) == thread {
				byID[e.ID] = cloneEntry(e)
			}
		}
	}
	sp.mu.Unlock()
	byID[memEntry.ID] = memEntry

	wantTopic := cleanTopic(memEntry.Topic)
	wantTopicKey := ""
	if sameTopic && wantTopic != "" {
		wantTopicKey = normalizeTopicKey(wantTopic)
	}

	var before, after []*Entry
	for _, e := range byID {
		if e == nil || e.ID == memEntry.ID {
			continue
		}
		if !isConversationEntryForMemory(e) {
			continue
		}
		if wantTopicKey != "" && normalizeTopicKey(cleanTopic(e.Topic)) != wantTopicKey {
			continue
		}
		n := idNum(e.ID)
		if n < targetN {
			before = append(before, e)
		} else if n > targetN {
			after = append(after, e)
		}
	}
	sort.Slice(before, func(i, j int) bool { return idNum(before[i].ID) < idNum(before[j].ID) })
	sort.Slice(after, func(i, j int) bool { return idNum(after[i].ID) < idNum(after[j].ID) })

	pickedBefore := pickContextBeforeTurns(before, ctxTurns, memEntry.Role == "collie")
	pickedAfter := pickContextAfterTurns(after, ctxTurns, memEntry.Role == "user")

	var head strings.Builder
	if entryFallbackFrom != "" && memTrig != nil {
		fmt.Fprintf(&head, "(note: entry %s not found; using trigger %s)\n", entryFallbackFrom, memTrig.ID)
	}
	fmt.Fprintf(&head, "context around entry %s (thread: %s, ±%d turns", memEntry.ID, thread, ctxTurns)
	if wantTopicKey != "" {
		fmt.Fprintf(&head, ", same-topic: %s", wantTopic)
	}
	if memTrig != nil {
		fmt.Fprintf(&head, ", via trigger %s", memTrig.ID)
	}
	head.WriteString(")\n")
	if memTrig != nil && includeApprovalToken {
		if tok := strings.TrimSpace(memTrig.ApprovalToken); tok != "" {
			action, target, payloadSHA := memTrig.Meta[triggerMetaApprovalAction], memTrig.Meta[triggerMetaApprovalTarget], memTrig.Meta[triggerMetaApprovalPayload]
			if action == "" {
				sp.mu.Lock()
				apv := cloneApprovalToken(sp.approvalTokens[tok])
				sp.mu.Unlock()
				if apv == nil {
					apv = loadApprovalTokenByToken(sp.readDB(), tok)
				}
				if apv != nil {
					action, target, payloadSHA = apv.Action, apv.Target, apv.PayloadSHA256
				}
			}
			if scope := formatApprovalScopeSummary(action, target, payloadSHA); scope != "" {
				fmt.Fprintf(&head, "approval_token: %s (%s)\n", tok, scope)
			} else {
				fmt.Fprintf(&head, "approval_token: %s\n", tok)
			}
		}
	}
	head.WriteByte('\n')

	const footerReserve = 96
	anchorBudget := showContextAnchorMaxBytes
	if maxAvail := showContextMaxBytes - head.Len() - footerReserve; anchorBudget > maxAvail {
		anchorBudget = maxAvail
	}
	anchorBlock := formatShowContextEntry(memEntry, true, includeApprovalToken, anchorBudget)

	type ctxBlock struct {
		n    int64
		text string
	}
	kept := []ctxBlock{{n: targetN, text: anchorBlock}}
	used := head.Len() + len(anchorBlock)
	budget := showContextMaxBytes - footerReserve

	// Expand outward from the anchor so budget pressure drops farthest context
	// first. When the anchor is a user message with a direct Collie reply
	// (pickedAfter[0]), reserve and place that paired reply before earlier
	// turns so a single huge preceding entry cannot starve it.
	bi, ai := len(pickedBefore)-1, 0
	omittedBefore, omittedAfter := 0, 0
	beforeDone, afterDone := false, false
	if memEntry.Role == "user" && len(pickedAfter) > 0 && pickedAfter[0].Role == "collie" {
		rem := budget - used - 1
		replyCap := rem
		if len(pickedBefore) > 0 && replyCap > showContextMaxBytes/2 {
			replyCap = showContextMaxBytes / 2
		}
		if replyCap >= 256 {
			if blk := formatShowContextEntry(pickedAfter[0], false, includeApprovalToken, replyCap); blk != "" && used+len(blk)+1 <= budget {
				kept = append(kept, ctxBlock{n: idNum(pickedAfter[0].ID), text: blk})
				used += len(blk) + 1
				ai = 1
			}
		}
	}
	for (bi >= 0 && !beforeDone) || (ai < len(pickedAfter) && !afterDone) {
		if bi >= 0 && !beforeDone {
			rem := budget - used - 1
			if rem < 256 {
				omittedBefore += bi + 1
				beforeDone = true
			} else {
				entryCap := rem
				// Never let the first preceding entry starve the first following entry.
				if ai == 0 && ai < len(pickedAfter) && !afterDone && entryCap > 1024 {
					reserve := min(4<<10, entryCap/2)
					entryCap -= reserve
				}
				blk := formatShowContextEntry(pickedBefore[bi], false, includeApprovalToken, entryCap)
				if blk != "" && used+len(blk)+1 <= budget {
					kept = append(kept, ctxBlock{n: idNum(pickedBefore[bi].ID), text: blk})
					used += len(blk) + 1
					bi--
				} else {
					omittedBefore += bi + 1
					beforeDone = true
				}
			}
		}
		if ai < len(pickedAfter) && !afterDone {
			rem := budget - used - 1
			if rem < 256 {
				omittedAfter += len(pickedAfter) - ai
				afterDone = true
			} else {
				blk := formatShowContextEntry(pickedAfter[ai], false, includeApprovalToken, rem)
				if blk != "" && used+len(blk)+1 <= budget {
					kept = append(kept, ctxBlock{n: idNum(pickedAfter[ai].ID), text: blk})
					used += len(blk) + 1
					ai++
				} else {
					omittedAfter += len(pickedAfter) - ai
					afterDone = true
				}
			}
		}
	}

	sort.Slice(kept, func(i, j int) bool { return kept[i].n < kept[j].n })

	var res strings.Builder
	res.WriteString(head.String())
	for i, blk := range kept {
		if i > 0 {
			res.WriteByte('\n')
		}
		res.WriteString(blk.text)
	}
	if omittedBefore > 0 || omittedAfter > 0 {
		fmt.Fprintf(&res, "\n(truncated to 24 KiB budget; %d earlier, %d later entries omitted)\n", omittedBefore, omittedAfter)
	}
	finalOut := res.String()
	if !includeApprovalToken {
		finalOut = redactApprovalTokens(finalOut)
	}
	if len(finalOut) > showContextMaxBytes {
		finalOut = clipUTF8Bytes(finalOut, showContextMaxBytes)
	}
	return finalOut, "", true
}

func entryTriggerRefsFromDB(db *sql.DB, entryID string, memMatch, memOther map[string]bool) []string {
	if entryID == "" {
		return nil
	}
	ids := map[string]bool{}
	if db != nil {
		rows, err := db.Query(
			`SELECT id FROM triggers WHERE json_valid(data) AND json_extract(data, '$.entry') IS NOT NULL AND json_extract(data, '$.entry') != '' AND json_extract(data, '$.entry') = ?`,
			entryID,
		)
		if err == nil {
			for rows.Next() {
				var id string
				if err = rows.Scan(&id); err != nil {
					break
				}
				ids[id] = true
			}
			if err == nil {
				err = rows.Err()
			}
			rows.Close()
		}
		if err != nil {
			log.Printf("show entry triggers: %v", err)
		}
	}
	for id := range memMatch {
		ids[id] = true
	}
	for id := range memOther {
		delete(ids, id)
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := idNum(out[i]), idNum(out[j])
		if ni != nj {
			return ni < nj
		}
		return out[i] < out[j]
	})
	for i, id := range out {
		out[i] = "#" + id
	}
	return out
}

func machineInstalledAgentsList(m Machine) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]string{m.Agents, m.PluginAgents} {
		for _, a := range list {
			a = strings.TrimSpace(a)
			if a == "" || seen[a] {
				continue
			}
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

type listOpts struct {
	activeOnly bool
	includeAll bool
	limit      int
}

func (sp *Super) List() string {
	return sp.listWithOptions(listOpts{})
}

func (sp *Super) listWithOptions(opts listOpts) string {
	var machines []Machine
	if sp.s != nil && sp.s.herdr != nil {
		machines = sp.s.herdr.Machines()
	}
	metrics := sp.snapshotMachineMetrics()

	sp.mu.Lock()
	defer sp.mu.Unlock()
	activeByMachine := sp.snapshotActiveWorkersByMachineLocked()
	machineLabels := make(map[string]string, len(machines))
	var b strings.Builder
	fmt.Fprintf(&b, "machines (pass the name to `%s spawn --machine`):\n", sp.cliBin())
	for _, m := range machines {
		online := m.Local || m.Online
		state := "online"
		if !online {
			state = "offline"
		}
		id := m.ID
		if m.Local {
			id = "hub"
		}
		machineLabels[m.ID] = routerNodeLabel(m)
		displayName := firstNonEmpty(strings.TrimSpace(m.Alias), strings.TrimSpace(m.Name), id)
		var extras []string
		if online {
			if ms, ok := metrics[m.ID]; ok && ms.valid {
				if ms.sample.EffectiveCPUs > 0 {
					extras = append(extras, fmt.Sprintf("%dc", ms.sample.EffectiveCPUs))
				}
				if ms.sample.Load1Sampled || ms.sample.Load1 > 0 {
					extras = append(extras, fmt.Sprintf("load=%.1f", ms.sample.Load1))
				}
				if ms.sample.TotalBytes > 0 {
					extras = append(extras, "avail="+formatCompactMemBytes(ms.sample.AvailableBytes))
				}
			}
			extras = append(extras, fmt.Sprintf("workers=%d", activeByMachine[m.ID]))
		} else if n := activeByMachine[m.ID]; n > 0 {
			extras = append(extras, fmt.Sprintf("workers=%d", n))
		}
		if agents := machineInstalledAgentsList(m); len(agents) > 0 {
			extras = append(extras, "agents="+strings.Join(agents, ","))
		}
		if len(extras) > 0 {
			fmt.Fprintf(&b, "  %-14s %-8s %s  home=%s  %s\n", id, state, displayName, m.Home, strings.Join(extras, "  "))
		} else {
			fmt.Fprintf(&b, "  %-14s %-8s %s  home=%s\n", id, state, displayName, m.Home)
		}
	}
	b.WriteString("workers:\n")
	names := make([]string, 0, len(sp.st.Workers))
	for n := range sp.st.Workers {
		names = append(names, n)
	}
	sort.Strings(names)
	now := sp.now()
	matchedWorkers := make([]*Worker, 0, len(names))
	for _, n := range names {
		w := sp.st.Workers[n]
		if opts.activeOnly {
			if w.Ended || w.Stopped || w.Hibernating {
				continue
			}
		} else if !opts.includeAll && w.Ended && now.Sub(w.CreatedAt) > 24*time.Hour {
			continue
		}
		matchedWorkers = append(matchedWorkers, w)
	}
	if len(matchedWorkers) == 0 {
		b.WriteString("  (none)\n")
	} else {
		shownWorkers := matchedWorkers
		omittedWorkers := 0
		if opts.limit > 0 && len(shownWorkers) > opts.limit {
			omittedWorkers = len(shownWorkers) - opts.limit
			shownWorkers = shownWorkers[:opts.limit]
		}
		for _, w := range shownWorkers {
			labelCol := ""
			if w.Label != "" {
				labelCol = fmt.Sprintf("label=%q  ", w.Label)
			}
			wMachine := workerMachineID(w)
			machineTag := machineLabels[wMachine]
			if machineTag == "" {
				if wMachine == "" {
					machineTag = "hub"
				} else {
					machineTag = wMachine
				}
			}
			fmt.Fprintf(&b, "  %-14s %-8s %-8s %-10s thread=%s  %s%s\n", w.Name, w.Kind, workerDisplayStatusText(w), "@"+machineTag, w.Thread, labelCol, clip(firstLine(w.Task), 70))
		}
		if omittedWorkers > 0 {
			fmt.Fprintf(&b, "  … (%d more)\n", omittedWorkers)
		}
	}
	b.WriteString("threads:\n")
	ths := make([]*Thread, 0, len(sp.st.Threads))
	for _, th := range sp.st.Threads {
		ths = append(ths, th)
	}
	sort.Slice(ths, func(i, j int) bool { return ths[i].LastAt.After(ths[j].LastAt) })
	threadCap := 12
	if opts.limit > 0 {
		threadCap = opts.limit
	}
	for i, th := range ths {
		if i >= threadCap {
			break
		}
		fmt.Fprintf(&b, "  %-28s last=%s subscribers=%s\n", th.ID, th.LastAt.Format("01-02 15:04"), strings.Join(th.Subscribers, ","))
	}
	if opts.limit > 0 && len(ths) > threadCap {
		fmt.Fprintf(&b, "  … (%d more)\n", len(ths)-threadCap)
	}
	b.WriteString("timers:\n")
	enabledTimers := make([]*Timer, 0, len(sp.st.Timers))
	for _, t := range sp.st.Timers {
		if t.Enabled {
			enabledTimers = append(enabledTimers, t)
		}
	}
	shownTimers := enabledTimers
	omittedTimers := 0
	if opts.limit > 0 && len(shownTimers) > opts.limit {
		omittedTimers = len(shownTimers) - opts.limit
		shownTimers = shownTimers[:opts.limit]
	}
	for _, t := range shownTimers {
		fmt.Fprintf(&b, "  %s %q next=%s → %s\n", t.ID, t.Spec, t.NextRun.Format("01-02 15:04"), clip(t.Text, 60))
	}
	if omittedTimers > 0 {
		fmt.Fprintf(&b, "  … (%d more)\n", omittedTimers)
	}
	return b.String()
}
