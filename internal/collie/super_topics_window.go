package collie

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"strings"
	"time"
)

func filterPendingByMaxAge(items []PendingItem, now time.Time, maxAge time.Duration) []PendingItem {
	if len(items) == 0 {
		return nil
	}
	if now.IsZero() || maxAge <= 0 {
		return slices.Clone(items)
	}
	var out []PendingItem
	for _, p := range items {
		if !p.At.IsZero() && now.Sub(p.At) > maxAge {
			continue
		}
		out = append(out, p)
	}
	return out
}

func mergeTopicPending(base24h, pending7d []PendingItem, now time.Time) []PendingItem {
	if len(pending7d) == 0 {
		return base24h
	}
	seen := make(map[string]bool, len(base24h)+len(pending7d))
	out := make([]PendingItem, 0, len(base24h)+len(pending7d))
	for _, p := range pending7d {
		if p.ID == "" || seen[p.ID] {
			continue
		}
		if !now.IsZero() && !p.At.IsZero() && now.Sub(p.At) > topicPendingMaxAge {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	for _, p := range base24h {
		if p.ID == "" || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out
}

// Include cold roots, 7-day open pending cards, 14-day unclosed named topics,
// pinned topics, active waiting-timer topics, and open memory/tasks/*.md linked
// topics from the read-only SQLite WAL pool.
func (sp *Super) topicWindowEntries(ctx context.Context, st *State, h historySnapshot, now time.Time, tasks []topicTaskRef) ([]*Entry, error) {
	entries := st.Entries
	rdb := sp.readDB()
	if rdb == nil {
		return entries, nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	seen := make(map[string]bool, len(entries))
	inMemChatTopics := make(map[string]bool)
	inMemTopicSpellings := make(map[string][]string)
	inMemSpellingSeen := make(map[string]bool)
	roots := slices.Clone(st.PendingIDs)
	for _, w := range st.Workers {
		if w != nil && !w.Ended && !w.Stopped {
			roots = append(roots, w.OriginEntry)
		}
	}
	for _, e := range entries {
		if e != nil && e.ID != "" {
			seen[e.ID] = true
		}
		if !entryInThread(e, mainThread) {
			continue
		}
		if e.Role == "user" || e.Role == "collie" {
			if rawTopic := cleanTopic(e.Topic); rawTopic != "" {
				if tk := normalizeTopicKey(rawTopic); tk != "" {
					inMemChatTopics[tk] = true
					if !inMemSpellingSeen[rawTopic] {
						inMemSpellingSeen[rawTopic] = true
						inMemTopicSpellings[tk] = append(inMemTopicSpellings[tk], rawTopic)
					}
				}
			}
		}
		if e.Role == "event" {
			if w := st.Workers[e.Ref]; w != nil {
				roots = append(roots, w.OriginEntry)
			}
		}
		if e.Re == nil {
			continue
		}
		roots = append(roots, e.Re.Entry)
		if w := st.Workers[e.Re.Worker]; w != nil {
			roots = append(roots, w.OriginEntry)
		}
	}

	wantedColdTopics := map[string]bool{}
	for _, pin := range normalizePinnedTopics(st.PinnedTopics) {
		if isValidEntryID(pin) {
			roots = append(roots, pin)
		} else if tk := normalizeTopicKey(pin); tk != "" {
			wantedColdTopics[tk] = true
		}
	}
	waitingTimerTopics := activeWaitingTimersByTopic(st)
	for tk := range waitingTimerTopics {
		wantedColdTopics[tk] = true
	}

	// Pull references from all open memory/tasks/*.md files (including files
	// without [ ] checkboxes).
	if len(tasks) > 0 {
		var triggerIDs []string
		for _, task := range tasks {
			roots = append(roots, task.entries...)
			triggerIDs = append(triggerIDs, task.triggers...)
			if task.topic != "" {
				wantedColdTopics[task.topic] = true
			} else if task.title != "" {
				wantedColdTopics[task.title] = true
			}
			for _, tok := range task.workers {
				if w := st.Workers[tok]; w != nil {
					if w.OriginEntry != "" {
						roots = append(roots, w.OriginEntry)
					}
					if tk := normalizeTopicKey(w.Topic); tk != "" {
						wantedColdTopics[tk] = true
					}
				}
			}
		}
		if len(triggerIDs) > 0 {
			if err := h.loadTriggers(ctx, rdb, triggerIDs); err == nil {
				for _, tid := range triggerIDs {
					if tr := h.triggers[tid]; tr != nil && normalizeThreadID(tr.Thread) == mainThread {
						if eid := firstNonEmpty(tr.Entry, chatTriggerEntryID(tr)); eid != "" {
							roots = append(roots, eid)
						}
					}
				}
			}
		}
	}

	// 1) Collect cold 7-day unanswered pending cards (--opt / --check) and walk
	// their forward reply descendants so already-answered cards never resurrect.
	pendingSince := now.Add(-topicPendingMaxAge).Unix() - 1
	pendingCandIDs, err := queryColdPendingCandidateIDs(ctx, rdb, pendingSince, seen, st.Dismissed)
	if err != nil {
		return entries, err
	}
	roots = append(roots, pendingCandIDs...)

	var cold []*Entry
	walkAncestors := func(seed []string) error {
		cur := seed
		for depth := 0; len(cur) > 0 && depth < 64; depth++ {
			if err := h.loadEntries(ctx, rdb, cur, st.offWindowAcks); err != nil {
				return err
			}
			var next []string
			for _, id := range cur {
				e := h.entries[id]
				if seen[id] || e == nil || !entryInThread(e, mainThread) {
					continue
				}
				seen[id] = true
				cold = append(cold, e)
				if e.Re != nil {
					next = append(next, e.Re.Entry)
					if w := st.Workers[e.Re.Worker]; w != nil {
						next = append(next, w.OriginEntry)
					}
				}
				if e.Role == "event" {
					if w := st.Workers[e.Ref]; w != nil {
						next = append(next, w.OriginEntry)
					}
				}
			}
			cur = next
		}
		return nil
	}
	if err := walkAncestors(roots); err != nil {
		return entries, err
	}

	// Walk forward descendants for cold pending candidates (and off-window
	// st.PendingIDs) via entries_reply_target so cold user replies resolve them.
	if len(pendingCandIDs) > 0 {
		descIDs, err := queryReplyDescendantIDs(ctx, rdb, pendingCandIDs)
		if err != nil {
			return entries, err
		}
		if err := walkAncestors(descIDs); err != nil {
			return entries, err
		}
		lookup := func(id string) *Entry { return h.entries[id] }
		for _, id := range pendingCandIDs {
			if e := h.entries[id]; e != nil {
				if tk := normalizeTopicKey(effectiveEntryTopicDisplay(e, st.Workers, lookup)); tk != "" {
					wantedColdTopics[tk] = true
				}
			}
		}
	}

	// 2) Supplement near-14-day unclosed explicit named topics + any wanted cold
	// topics (pinned, waiting timer, 7d pending, open tasks) using the covering
	// entries_topic_at index. Load at most 3 anchor entries per cold topic
	// (earliest + latest 2) so payload & query cost remain O(topics).
	closedTopics := normalizeClosedTopics(st.ClosedTopics)
	activeWorkerTopics := map[string]bool{}
	for _, w := range st.Workers {
		if w == nil || w.Ended || w.Stopped || w.Hibernating {
			continue
		}
		if st.warmGraceSnapshotted {
			if w.topicWarmGraceExempt {
				continue
			}
		} else if isSnapshotTopicWarmGraceExempt(w, st.Triggers) {
			continue
		}
		if tk := normalizeTopicKey(w.Topic); tk != "" {
			activeWorkerTopics[tk] = true
		}
	}

	recallSince := now.Add(-superTopicsRecallWindow).Unix() - 1
	recentSpellings, recentOrder, err := queryRecentNamedTopicSpellings(ctx, rdb, recallSince)
	if err != nil {
		return entries, err
	}

	coldTopicsToHydrate := map[string][]string{}
	addedRecent := 0
	for _, tk := range recentOrder {
		if inMemChatTopics[tk] {
			continue
		}
		spellings := recentSpellings[tk]
		if archivedID, isClosed := closedTopics[tk]; isClosed && !activeWorkerTopics[tk] && waitingTimerTopics[tk].Topic == "" {
			// Skip genuinely closed cold topics unless a newer main-thread chat
			// entry auto-revived them.
			maxN, err := queryTopicLatestChatEntryNum(ctx, rdb, spellings)
			if err != nil {
				return entries, err
			}
			if maxN == 0 || (archivedID != "" && maxN <= idNum(archivedID)) {
				continue
			}
		}
		coldTopicsToHydrate[tk] = spellings
		addedRecent++
		if addedRecent >= maxColdRecallTopics {
			break
		}
	}

	// Resolve spellings for older (>14d) pinned, waiting-timer, 7d-pending, or
	// open-task topics in one single covering-index pass if any are missing.
	var needAllSpellings []string
	for tk := range wantedColdTopics {
		if inMemChatTopics[tk] || len(coldTopicsToHydrate[tk]) > 0 {
			continue
		}
		if spList := recentSpellings[tk]; len(spList) > 0 {
			coldTopicsToHydrate[tk] = spList
		} else {
			needAllSpellings = append(needAllSpellings, tk)
		}
	}
	if len(needAllSpellings) > 0 {
		needSet := make(map[string]bool, len(needAllSpellings))
		for _, tk := range needAllSpellings {
			needSet[tk] = true
		}
		extra, err := queryTopicSpellingsBatch(ctx, rdb, needSet)
		if err != nil {
			return entries, err
		}
		for tk, spList := range extra {
			if len(spList) > 0 {
				coldTopicsToHydrate[tk] = spList
			}
		}
	}

	if len(coldTopicsToHydrate) > 0 || len(inMemChatTopics) > 0 {
		var anchorIDs []string
		earliestByTopic := make([]string, 0, len(coldTopicsToHydrate)+len(inMemChatTopics))
		anchorSeen := map[string]bool{}
		addAnchor := func(id string) {
			if id != "" && !seen[id] && !anchorSeen[id] {
				anchorSeen[id] = true
				anchorIDs = append(anchorIDs, id)
			}
		}
		hydrateKeys := make([]string, 0, len(coldTopicsToHydrate))
		for tk := range coldTopicsToHydrate {
			hydrateKeys = append(hydrateKeys, tk)
		}
		sort.Strings(hydrateKeys)
		for _, tk := range hydrateKeys {
			firstID, tailIDs, err := queryTopicAnchorEntryIDs(ctx, rdb, coldTopicsToHydrate[tk])
			if err != nil {
				return entries, err
			}
			if firstID != "" {
				addAnchor(firstID)
				earliestByTopic = append(earliestByTopic, firstID)
			}
			for _, id := range tailIDs {
				addAnchor(id)
			}
		}
		// Align root_id for in-memory cross-window named topics with /api/super/topics/view
		// by hydrating only each topic's earliest historical anchor (when older than the hot window).
		if len(inMemChatTopics) > 0 {
			inMemKeys := make([]string, 0, len(inMemChatTopics))
			for tk := range inMemChatTopics {
				inMemKeys = append(inMemKeys, tk)
			}
			sort.Strings(inMemKeys)
			for _, tk := range inMemKeys {
				spellings := inMemTopicSpellings[tk]
				if len(recentSpellings[tk]) > 0 {
					merged := slices.Clone(spellings)
					for _, spName := range recentSpellings[tk] {
						if !slices.Contains(merged, spName) {
							merged = append(merged, spName)
						}
					}
					spellings = merged
				}
				firstID, err := queryTopicEarliestEntryID(ctx, rdb, spellings)
				if err != nil {
					return entries, err
				}
				if firstID != "" && !seen[firstID] {
					addAnchor(firstID)
					earliestByTopic = append(earliestByTopic, firstID)
				}
			}
		}
		if len(anchorIDs) > 0 {
			if err := h.loadEntries(ctx, rdb, anchorIDs, st.offWindowAcks); err != nil {
				return entries, err
			}
			for _, id := range anchorIDs {
				if e := h.entries[id]; e != nil && !seen[id] && entryInThread(e, mainThread) {
					seen[id] = true
					cold = append(cold, e)
				}
			}
			// Walk parents only from each cold topic's earliest tagged entry so
			// untagged root user messages are preserved without pulling the full
			// middle of long historical threads.
			var rootParents []string
			for _, firstID := range earliestByTopic {
				if e := h.entries[firstID]; e != nil && e.Re != nil && e.Re.Entry != "" && !seen[e.Re.Entry] {
					rootParents = append(rootParents, e.Re.Entry)
				}
			}
			if len(rootParents) > 0 {
				if err := walkAncestors(rootParents); err != nil {
					return entries, err
				}
			}
		}
	}

	if len(cold) > 0 {
		entries = slices.Concat(cold, entries)
		sort.SliceStable(entries, func(i, j int) bool {
			a, b := entries[i], entries[j]
			if a == nil || b == nil {
				return a == nil && b != nil
			}
			return idNum(a.ID) < idNum(b.ID)
		})
	}
	return entries, nil
}

func queryColdPendingCandidateIDs(ctx context.Context, db *sql.DB, sinceUnix int64, seen, dismissed map[string]bool) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM entries
		WHERE at >= ? AND thread IN ('','chat:main') AND json_valid(data)
		  AND json_extract(data,'$.role') = 'collie'
		  AND json_extract(data,'$.pick') IS NULL
		  AND (json_extract(data,'$.check') = 1 OR COALESCE(json_array_length(data,'$.options'), 0) > 0)
		ORDER BY n ASC`, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id == "" || seen[id] || dismissed[id] {
			continue
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func queryReplyDescendantIDs(ctx context.Context, db *sql.DB, seed []string) ([]string, error) {
	visited := make(map[string]bool, len(seed))
	frontier := make([]string, 0, len(seed))
	for _, id := range seed {
		if id != "" && !visited[id] {
			visited[id] = true
			frontier = append(frontier, id)
		}
	}
	var descendants []string
	for depth := 0; len(frontier) > 0 && depth < 64; depth++ {
		var next []string
		for batch := range slices.Chunk(frontier, 400) {
			args := make([]any, len(batch))
			for i, id := range batch {
				args[i] = id
			}
			q := `SELECT id FROM entries INDEXED BY entries_reply_target
				WHERE json_valid(data)
				  AND json_extract(data,'$.re.entry') IS NOT NULL
				  AND json_extract(data,'$.re.entry') != ''
				  AND json_extract(data,'$.re.entry') IN (` +
				strings.Repeat("?,", len(batch)-1) + `?) AND thread IN ('','chat:main')`
			rows, err := db.QueryContext(ctx, q, args...)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return nil, err
				}
				if id != "" && !visited[id] {
					visited[id] = true
					descendants = append(descendants, id)
					next = append(next, id)
				}
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, err
			}
			rows.Close()
		}
		frontier = next
	}
	return descendants, nil
}

func queryRecentNamedTopicSpellings(ctx context.Context, db *sql.DB, sinceUnix int64) (map[string][]string, []string, error) {
	spellings := map[string][]string{}
	maxAtByKey := map[string]int64{}
	add := func(tp string, maxAt int64) {
		tk := normalizeTopicKey(tp)
		if tk == "" {
			return
		}
		if !slices.Contains(spellings[tk], tp) {
			spellings[tk] = append(spellings[tk], tp)
		}
		if prev, ok := maxAtByKey[tk]; !ok || maxAt > prev {
			maxAtByKey[tk] = maxAt
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT topic, MAX(at) FROM entries
		WHERE topic IS NOT NULL AND topic > '' AND at >= ?
		GROUP BY topic`, sinceUnix)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var tp string
		var maxAt int64
		if err := rows.Scan(&tp, &maxAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		add(tp, maxAt)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	// Fold any unmaterialized rows (topic IS NULL) via entries_topic_null.
	nullRows, err := db.QueryContext(ctx, `SELECT COALESCE(json_extract(data,'$.topic'),''), at
		FROM entries WHERE topic IS NULL AND json_valid(data) AND at >= ?`, sinceUnix)
	if err != nil {
		return nil, nil, err
	}
	for nullRows.Next() {
		var tp string
		var at int64
		if err := nullRows.Scan(&tp, &at); err != nil {
			nullRows.Close()
			return nil, nil, err
		}
		add(tp, at)
	}
	if err := nullRows.Err(); err != nil {
		nullRows.Close()
		return nil, nil, err
	}
	nullRows.Close()

	order := make([]string, 0, len(maxAtByKey))
	for tk := range maxAtByKey {
		order = append(order, tk)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := maxAtByKey[order[i]], maxAtByKey[order[j]]
		if a != b {
			return a > b
		}
		return order[i] < order[j]
	})
	return spellings, order, nil
}

func queryTopicSpellingsBatch(ctx context.Context, db *sql.DB, wantKeys map[string]bool) (map[string][]string, error) {
	if len(wantKeys) == 0 {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT topic FROM entries WHERE topic > ''
		UNION ALL SELECT DISTINCT json_extract(data,'$.topic') FROM entries
		WHERE topic IS NULL AND json_valid(data) AND json_extract(data,'$.topic') > ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if tk := normalizeTopicKey(name); wantKeys[tk] && !slices.Contains(out[tk], name) {
			out[tk] = append(out[tk], name)
		}
	}
	return out, rows.Err()
}

func queryTopicLatestChatEntryNum(ctx context.Context, db *sql.DB, spellings []string) (int64, error) {
	if len(spellings) == 0 {
		return 0, nil
	}
	args := make([]any, 0, len(spellings)*2)
	for _, s := range spellings {
		args = append(args, s)
	}
	ph := strings.Repeat("?,", len(spellings)-1) + "?"
	for _, s := range spellings {
		args = append(args, s)
	}
	q := `SELECT COALESCE(MAX(n), 0) FROM (
		SELECT n FROM entries INDEXED BY entries_topic_at
			WHERE topic IS NOT NULL AND topic IN (` + ph + `)
			  AND thread IN ('','chat:main') AND json_valid(data)
			  AND json_extract(data,'$.role') IN ('user','collie')
		UNION ALL
		SELECT n FROM entries INDEXED BY entries_topic_null
			WHERE topic IS NULL AND json_valid(data)
			  AND json_extract(data,'$.topic') IN (` + ph + `)
			  AND thread IN ('','chat:main')
			  AND json_extract(data,'$.role') IN ('user','collie')
	)`
	var maxN int64
	if err := db.QueryRowContext(ctx, q, args...).Scan(&maxN); err != nil {
		return 0, err
	}
	return maxN, nil
}

func topicAnchorBaseQuery(spellings []string) (string, []any) {
	ph := strings.Repeat("?,", len(spellings)-1) + "?"
	args := make([]any, 0, len(spellings)*2)
	for _, s := range spellings {
		args = append(args, s)
	}
	for _, s := range spellings {
		args = append(args, s)
	}
	base := `SELECT id, at, n FROM entries INDEXED BY entries_topic_at
		WHERE topic IS NOT NULL AND topic IN (` + ph + `)
		  AND thread IN ('','chat:main') AND json_valid(data)
		  AND json_extract(data,'$.role') IN ('user','collie')
		UNION ALL
		SELECT id, at, n FROM entries INDEXED BY entries_topic_null
		WHERE topic IS NULL AND json_valid(data)
		  AND json_extract(data,'$.topic') IN (` + ph + `)
		  AND thread IN ('','chat:main')
		  AND json_extract(data,'$.role') IN ('user','collie')`
	return base, args
}

func queryTopicEarliestEntryID(ctx context.Context, db *sql.DB, spellings []string) (string, error) {
	if len(spellings) == 0 {
		return "", nil
	}
	base, args := topicAnchorBaseQuery(spellings)
	var firstID string
	var dummyAt, dummyN int64
	if err := db.QueryRowContext(ctx, `SELECT id, at, n FROM (`+base+`) ORDER BY at ASC, n ASC LIMIT 1`, args...).Scan(&firstID, &dummyAt, &dummyN); err != nil && err != sql.ErrNoRows {
		return "", err
	}
	return firstID, nil
}

func queryTopicAnchorEntryIDs(ctx context.Context, db *sql.DB, spellings []string) (string, []string, error) {
	if len(spellings) == 0 {
		return "", nil, nil
	}
	base, args := topicAnchorBaseQuery(spellings)
	var firstID string
	var dummyAt, dummyN int64
	if err := db.QueryRowContext(ctx, `SELECT id, at, n FROM (`+base+`) ORDER BY at ASC, n ASC LIMIT 1`, args...).Scan(&firstID, &dummyAt, &dummyN); err != nil && err != sql.ErrNoRows {
		return "", nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, at, n FROM (`+base+`) ORDER BY at DESC, n DESC LIMIT 2`, args...)
	if err != nil {
		return firstID, nil, err
	}
	defer rows.Close()
	var tail []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &dummyAt, &dummyN); err != nil {
			return firstID, nil, err
		}
		if id != "" && id != firstID {
			tail = append(tail, id)
		}
	}
	return firstID, tail, rows.Err()
}
