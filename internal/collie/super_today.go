package collie

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Read-only Today view aggregation (`GET /api/super/today?date=YYYY-MM-DD`).
// Zero LLM calls, zero schema migrations: merges the target local day's
// entries (RAM + read-only SQLite WAL pool), explicit TopicMeta summaries,
// high-SNR fallback extraction, deliverable artifacts, and remaining timers.

type todayArtifactItem struct {
	Kind    string    `json:"kind,omitempty"`
	Path    string    `json:"path,omitempty"`
	URL     string    `json:"url,omitempty"`
	Name    string    `json:"name"`
	Title   string    `json:"title"`
	Ext     string    `json:"ext,omitempty"`
	EntryID string    `json:"entry_id,omitempty"`
	At      time.Time `json:"at,omitempty"`
}

type todayTopicItem struct {
	Topic         string              `json:"topic,omitempty"`
	Title         string              `json:"title"`
	RootID        string              `json:"root_id"`
	LatestID      string              `json:"latest_id"`
	LatestAt      time.Time           `json:"latest_at"`
	Time          string              `json:"time"`
	Summary       string              `json:"summary"`
	SummarySource string              `json:"summary_source,omitempty"` // "explicit" | "fallback"
	Status        string              `json:"status,omitempty"`         // "attn" | "running" | "unread" | "active" | "done"
	Unread        bool                `json:"unread,omitempty"`
	Closed        bool                `json:"closed,omitempty"`
	DoneReason    string              `json:"done_reason,omitempty"` // "closed" | "artifact"
	Artifacts     []todayArtifactItem `json:"artifacts,omitempty"`
}

type todayTimerItem struct {
	ID      string    `json:"id"`
	Time    string    `json:"time"`
	NextRun time.Time `json:"next_run"`
	Title   string    `json:"title"`
	Spec    string    `json:"spec,omitempty"`
	Topic   string    `json:"topic,omitempty"`
	RootID  string    `json:"root_id,omitempty"`
}

type todayStats struct {
	RecentCount         int  `json:"recent_count"`
	DoneCount           int  `json:"done_count"`
	ArtifactCount       int  `json:"artifact_count"`
	RemainingTimerCount int  `json:"remaining_timer_count"`
	OpenPendingCount    int  `json:"open_pending_count"`
	ActiveWorkerCount   int  `json:"active_worker_count"`
	WrappedUp           bool `json:"wrapped_up"`
}

type todayView struct {
	Date            string           `json:"date"`
	IsToday         bool             `json:"is_today"`
	PrevDate        string           `json:"prev_date"`
	NextDate        string           `json:"next_date,omitempty"`
	Recent          []todayTopicItem `json:"recent"`
	Done            []todayTopicItem `json:"done"`
	RemainingTimers []todayTimerItem `json:"remaining_timers"`
	Stats           todayStats       `json:"stats"`
}

const (
	maxTodayArtifactsPerTopic = 6
	todayFallbackMaxRunes     = 110
)

var (
	todayDetailsBlockRe = regexp.MustCompile(`(?is)<details\b[^>]*>.*?</details>`)
	todaySVGBlockRe     = regexp.MustCompile(`(?is)<svg\b[^>]*>.*?</svg>`)
	todayHTMLBreakRe    = regexp.MustCompile(`(?i)</?(?:br|p|div|li|tr|td|th|h[1-6])(?:\s[^<>]*)?/?>`)
	todayHTMLTagRe      = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9-]*(?:\s[^<>]*)?/?>`)
	todayRichBadgeRe    = regexp.MustCompile(`\[!(?:ok|warn|danger|info):([^\]]+)\]`)
	todayHighlightRe    = regexp.MustCompile(`==([^=\n]+)==`)
	todayHeadingRe      = regexp.MustCompile(`^\s*#{1,6}\s+`)
	todayQuoteRe        = regexp.MustCompile(`^\s*>\s*`)
	todayListPrefixRe   = regexp.MustCompile(`^\s*(?:[-*+•]\s*(?:\[[ xX~/!]\]\s*)?|\d+[.)]\s+)`)
	todayCalloutRe      = regexp.MustCompile(`(?i)^\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*$`)
	todayHRuleRe        = regexp.MustCompile(`^\s*(?:[-*_]\s*){3,}$`)
	todayTableSepRe     = regexp.MustCompile(`^\s*\|?(?:\s*:?-{2,}:?\s*\|)+\s*:?-{2,}:?\s*\|?\s*$`)
	todayEmphStripper   = strings.NewReplacer("**", "", "__", "", "~~", "", "`", "")
)

func (s *Server) superToday(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.sup == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "super unavailable"})
		return
	}
	now := s.sup.now()
	loc := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	todayStr := todayStart.Format("2006-01-02")

	rawDate := strings.TrimSpace(r.URL.Query().Get("date"))
	targetStart := todayStart
	targetStr := todayStr
	if rawDate != "" {
		parsed, err := time.ParseInLocation("2006-01-02", rawDate, loc)
		if err != nil || parsed.Format("2006-01-02") != rawDate {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "date must be YYYY-MM-DD"})
			return
		}
		targetStart = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, loc)
		targetStr = rawDate
	}

	view := s.buildTodayView(r.Context(), now, todayStart, targetStart, targetStr)
	writeJSONETag(w, r, view)
}

func (s *Server) buildTodayView(ctx context.Context, now, todayStart, dayStart time.Time, dateStr string) todayView {
	sp := s.sup
	loc := dayStart.Location()
	dayEnd := dayStart.AddDate(0, 0, 1)
	isToday := dayStart.Equal(todayStart)
	prevDate := dayStart.AddDate(0, 0, -1).Format("2006-01-02")
	nextDate := ""
	if dayStart.Before(todayStart) {
		nextDate = dayEnd.Format("2006-01-02")
	}

	sp.mu.Lock()
	if sp.st == nil {
		sp.mu.Unlock()
		return todayView{
			Date:            dateStr,
			IsToday:         isToday,
			PrevDate:        prevDate,
			NextDate:        nextDate,
			Recent:          []todayTopicItem{},
			Done:            []todayTopicItem{},
			RemainingTimers: []todayTimerItem{},
		}
	}
	st, cached := sp.snapshotMessagesLocked()
	closedTopics := normalizeClosedTopics(sp.st.ClosedTopics)
	topicMeta := normalizeTopicMeta(sp.st.TopicMeta)
	readFloor := effectiveTopicReadFloor(sp.st)
	hasReadState := readFloor > 0 || idNum(sp.st.LastReadEntryID) > 0
	readCursors := cloneStringMap(sp.st.TopicReadCursors)
	workers := make([]*Worker, 0, len(sp.st.Workers))
	for _, wk := range sp.st.Workers {
		if wk != nil {
			workers = append(workers, cloneWorker(wk))
		}
	}
	timers := make([]*Timer, 0, len(sp.st.Timers))
	for _, tm := range sp.st.Timers {
		if tm == nil || !tm.Enabled || tm.NextRun.IsZero() || strings.TrimSpace(tm.For) != "" {
			continue
		}
		if tmThread := strings.TrimSpace(tm.Thread); tmThread != "" && normalizeThreadID(tmThread) != mainThread {
			continue
		}
		timers = append(timers, &Timer{
			ID:      tm.ID,
			Spec:    tm.Spec,
			Text:    tm.Text,
			For:     tm.For,
			Thread:  tm.Thread,
			NextRun: tm.NextRun,
			Target:  tm.Target,
			Topic:   tm.Topic,
			Owner:   tm.Owner,
			Enabled: true,
		})
	}
	rdb := sp.readDB()
	sp.mu.Unlock()

	h := indexHistory(st, cached)

	// Collect all entries on [dayStart, dayEnd): read-only SQLite WAL + in-memory entries.
	dayByID := make(map[string]*Entry, 64)
	addDayEntry := func(e *Entry) {
		if e == nil || e.ID == "" || e.At.IsZero() || !entryInThread(e, mainThread) {
			return
		}
		atLocal := e.At.In(loc)
		if atLocal.Before(dayStart) || !atLocal.Before(dayEnd) {
			return
		}
		if _, dup := dayByID[e.ID]; dup {
			return
		}
		dayByID[e.ID] = e
		if _, known := h.entries[e.ID]; !known {
			h.entries[e.ID] = e
		}
	}
	if rdb != nil {
		_ = loadEntryRows(rdb, `SELECT data, source_label, source_url, source_handoff FROM entries WHERE at >= ? AND at < ? ORDER BY n`, addDayEntry, dayStart.Unix(), dayEnd.Unix())
	}
	for _, e := range st.Entries {
		addDayEntry(e)
	}

	dayEntries := make([]*Entry, 0, len(dayByID))
	for _, e := range dayByID {
		dayEntries = append(dayEntries, e)
	}
	sort.Slice(dayEntries, func(i, j int) bool {
		if !dayEntries[i].At.Equal(dayEntries[j].At) {
			return dayEntries[i].At.Before(dayEntries[j].At)
		}
		return idNum(dayEntries[i].ID) < idNum(dayEntries[j].ID)
	})

	// Collect ancestor / closed / worker origin links so topic attribution and root IDs
	// work accurately even for conversations that started days earlier.
	var linkRoots []string
	linkRoots = append(linkRoots, pendingHistoryRoots(st)...)
	for _, e := range dayEntries {
		if e.Re != nil && e.Re.Entry != "" {
			linkRoots = append(linkRoots, e.Re.Entry)
		}
		if e.Re != nil && e.Re.Worker != "" {
			if w := st.Workers[e.Re.Worker]; w != nil && w.OriginEntry != "" {
				linkRoots = append(linkRoots, w.OriginEntry)
			}
		}
		if e.Role == "event" && isWorkerEntryRef(e.Ref) {
			if w := st.Workers[e.Ref]; w != nil && w.OriginEntry != "" {
				linkRoots = append(linkRoots, w.OriginEntry)
			}
		}
	}
	for tk, closedID := range closedTopics {
		if closedID != "" {
			if m, ok := topicMeta[tk]; ok && !m.ClosedAt.IsZero() {
				ca := m.ClosedAt.In(loc)
				if !ca.Before(dayStart) && ca.Before(dayEnd) {
					linkRoots = append(linkRoots, closedID)
				}
			}
		}
	}
	for _, wk := range workers {
		if wk != nil && strings.TrimSpace(wk.OriginEntry) != "" {
			linkRoots = append(linkRoots, strings.TrimSpace(wk.OriginEntry))
		}
	}
	_ = h.loadEntryLinks(ctx, rdb, st, linkRoots)
	hr := h.reader(st.Workers)

	// Open pending items & active workers (live signals for today).
	pendingItems, _ := pendingForThread(st, mainThread, now, pendingMaxAge, hr.entry)
	pendingByTopic := map[string]bool{}
	pendingByRoot := map[string]bool{}
	for _, p := range pendingItems {
		if tk := normalizeTopicKey(p.Topic); tk != "" {
			pendingByTopic[tk] = true
		}
		if pe := hr.entry(p.ID); pe != nil {
			if tk := normalizeTopicKey(hr.topic(pe)); tk != "" {
				pendingByTopic[tk] = true
			}
			if root := resolveTodayEntryRoot(pe, hr.entry); root != "" {
				pendingByRoot[root] = true
			}
		}
	}

	activeWorkersByTopic := map[string]bool{}
	blockedWorkersByTopic := map[string]bool{}
	activeWorkerCount := 0
	for _, wk := range workers {
		if wk == nil || isNotebookInactiveWorker(wk) {
			continue
		}
		activeWorkerCount++
		tp := cleanTopic(wk.Topic)
		if tp == "" && strings.TrimSpace(wk.OriginEntry) != "" {
			if orig := hr.entry(strings.TrimSpace(wk.OriginEntry)); orig != nil {
				tp = hr.topic(orig)
			}
		}
		if tk := normalizeTopicKey(tp); tk != "" {
			activeWorkersByTopic[tk] = true
			if wk.Status == "blocked" || wk.Status == "error" {
				blockedWorkersByTopic[tk] = true
			}
		}
	}

	// Build max known entry num per topic key (across loaded state) so we can verify
	// whether a closed_topics watermark is still closed (not auto-reopened by newer chat).
	maxChatEntryByTopic := map[string]int64{}
	knownRootByTopic := map[string]string{}
	knownTitleByTopic := map[string]string{}
	recordTopicEntry := func(e *Entry) {
		if e == nil || e.ID == "" || !entryInThread(e, mainThread) {
			return
		}
		tp := hr.topic(e)
		if tp == "" {
			if e.Role == "user" || e.Role == "collie" {
				if root := resolveTodayEntryRoot(e, hr.entry); root != "" {
					if rk := cleanClosedTopicKey(root); rk != "" {
						if n := idNum(e.ID); n > maxChatEntryByTopic[rk] {
							maxChatEntryByTopic[rk] = n
						}
					}
				}
			}
			return
		}
		tk := normalizeTopicKey(tp)
		if tk == "" {
			return
		}
		if knownTitleByTopic[tk] == "" {
			knownTitleByTopic[tk] = tp
		}
		if r := knownRootByTopic[tk]; r == "" || idNum(e.ID) < idNum(r) {
			knownRootByTopic[tk] = e.ID
		}
		if e.Role == "user" || e.Role == "collie" {
			if n := idNum(e.ID); n > maxChatEntryByTopic[tk] {
				maxChatEntryByTopic[tk] = n
			}
		}
	}
	for _, e := range st.Entries {
		recordTopicEntry(e)
	}
	for _, e := range dayEntries {
		recordTopicEntry(e)
	}

	isTopicStillClosed := func(tk string) bool {
		if tk == "" {
			return false
		}
		archivedID, ok := closedTopics[tk]
		if !ok {
			return false
		}
		if isToday && activeWorkersByTopic[tk] {
			return false
		}
		if archivedID != "" && maxChatEntryByTopic[tk] > idNum(archivedID) {
			return false
		}
		return true
	}

	type todayBucket struct {
		key                 string
		topic               string
		topicKey            string
		rootID              string
		latestID            string
		latestAt            time.Time
		latestChatID        string
		latestChatRole      string
		latestChatAt        time.Time
		latestChatSilentAck bool
		entries             []*Entry
		hasCollieReply      bool
		hasUserMsg          bool
		closedExplicit      bool
		closedAt            time.Time
	}

	buckets := map[string]*todayBucket{}
	bucketOrder := make([]string, 0, 16)
	getBucket := func(key, topic, topicKey, rootID string) *todayBucket {
		b, ok := buckets[key]
		if !ok {
			b = &todayBucket{key: key, topic: topic, topicKey: topicKey, rootID: rootID}
			buckets[key] = b
			bucketOrder = append(bucketOrder, key)
			return b
		}
		if b.topic == "" && topic != "" {
			b.topic = topic
		}
		if rootID != "" && (b.rootID == "" || idNum(rootID) < idNum(b.rootID)) {
			b.rootID = rootID
		}
		return b
	}

	for _, e := range dayEntries {
		if e.Role != "user" && e.Role != "collie" && !(e.Role == "event" && (e.Tone == "done" || len(e.Files) > 0)) {
			continue
		}
		tp := hr.topic(e)
		tk := normalizeTopicKey(tp)
		chainRoot := resolveTodayEntryRoot(e, hr.entry)
		if chainRoot == "" {
			chainRoot = e.ID
		}
		var bKey, rootID string
		if tk != "" {
			bKey = "t:" + tk
			rootID = knownRootByTopic[tk]
			if rootID == "" {
				rootID = chainRoot
			}
		} else {
			bKey = "r:" + chainRoot
			rootID = chainRoot
		}
		b := getBucket(bKey, tp, tk, rootID)
		b.entries = append(b.entries, e)
		if e.Role == "collie" {
			b.hasCollieReply = true
		} else if e.Role == "user" {
			b.hasUserMsg = true
		}
		if b.latestAt.IsZero() || e.At.After(b.latestAt) || (e.At.Equal(b.latestAt) && idNum(e.ID) > idNum(b.latestID)) {
			b.latestAt = e.At
			b.latestID = e.ID
		}
		if (e.Role == "user" || e.Role == "collie") && idNum(e.ID) > idNum(b.latestChatID) {
			b.latestChatID = e.ID
			b.latestChatRole = e.Role
			b.latestChatAt = e.At
			b.latestChatSilentAck = e.SilentAck
		}
	}

	// Include topics explicitly closed on target day even if their last message was earlier.
	for tk, closedID := range closedTopics {
		if !isTopicStillClosed(tk) {
			continue
		}
		meta, hasMeta := topicMeta[tk]
		if !hasMeta || meta.ClosedAt.IsZero() {
			continue
		}
		caLocal := meta.ClosedAt.In(loc)
		if caLocal.Before(dayStart) || !caLocal.Before(dayEnd) {
			continue
		}
		bKey := "t:" + tk
		if existing, ok := buckets[bKey]; ok {
			existing.closedExplicit = true
			existing.closedAt = meta.ClosedAt
			continue
		}
		if isDigitsRef(tk, 'e') {
			bKey = "r:" + tk
			if existing, ok := buckets[bKey]; ok {
				existing.closedExplicit = true
				existing.closedAt = meta.ClosedAt
				continue
			}
		}
		refEntry := hr.entry(closedID)
		displayTopic := knownTitleByTopic[tk]
		if displayTopic == "" && refEntry != nil {
			displayTopic = hr.topic(refEntry)
		}
		if displayTopic == "" && !isDigitsRef(tk, 'e') {
			displayTopic = tk
		}
		rootID := knownRootByTopic[tk]
		if rootID == "" && refEntry != nil {
			rootID = resolveTodayEntryRoot(refEntry, hr.entry)
		}
		if rootID == "" {
			rootID = closedID
		}
		if rootID == "" && isDigitsRef(tk, 'e') {
			rootID = tk
		}
		b := getBucket(bKey, displayTopic, tk, rootID)
		b.closedExplicit = true
		b.closedAt = meta.ClosedAt
		b.latestID = firstNonEmpty(closedID, rootID)
		b.latestAt = meta.ClosedAt
		if refEntry != nil {
			b.entries = append(b.entries, refEntry)
		}
	}

	// Load cold SQLite entries for any legacy closed topics (no ClosedAt) present
	// in today's buckets so we can check whether their closedID belongs to this day.
	var legacyClosedIDs []string
	for _, bKey := range bucketOrder {
		b := buckets[bKey]
		if b == nil || b.closedExplicit {
			continue
		}
		checkKey := b.topicKey
		if checkKey == "" {
			checkKey = cleanClosedTopicKey(b.rootID)
		}
		closedID, ok := closedTopics[checkKey]
		if !ok || closedID == "" {
			continue
		}
		if m, hasM := topicMeta[checkKey]; hasM && !m.ClosedAt.IsZero() {
			continue
		}
		if hr.entry(closedID) == nil {
			legacyClosedIDs = append(legacyClosedIDs, closedID)
		}
	}
	if len(legacyClosedIDs) > 0 {
		_ = h.loadEntryLinks(ctx, rdb, st, legacyClosedIDs)
	}

	recent := make([]todayTopicItem, 0, len(bucketOrder))
	done := make([]todayTopicItem, 0, len(bucketOrder))
	totalArtifacts := 0

	for _, bKey := range bucketOrder {
		b := buckets[bKey]
		if b == nil {
			continue
		}
		// Skip pure standalone untagged noise (e.g. a lone tiny user message without reply,
		// artifacts, or explicit close/summary).
		if b.topicKey == "" && !b.hasCollieReply && !b.closedExplicit {
			hasFiles := false
			for _, e := range b.entries {
				if len(e.Files) > 0 {
					hasFiles = true
					break
				}
			}
			if !hasFiles && len(b.entries) <= 1 {
				if len(b.entries) == 0 || isTodayShortReceipt(b.entries[0].Text) {
					continue
				}
			}
		}

		// Collect that day's deliverable artifacts for this topic.
		artCol := newArtifactCollector()
		for i := len(b.entries) - 1; i >= 0; i-- {
			e := b.entries[i]
			if e == nil || e.At.IsZero() {
				continue
			}
			atLocal := e.At.In(loc)
			if atLocal.Before(dayStart) || !atLocal.Before(dayEnd) {
				continue
			}
			if e.Role != "collie" && !(e.Role == "event" && e.Tone == "done") && len(e.Files) == 0 {
				continue
			}
			artCol.collectEntry(s, e, b.topic, b.rootID, true)
		}
		rawArtifacts := artCol.finish(maxTodayArtifactsPerTopic, true)
		artifacts := make([]todayArtifactItem, 0, len(rawArtifacts))
		for _, a := range rawArtifacts {
			artifacts = append(artifacts, todayArtifactItem{
				Kind:    a.Kind,
				Path:    a.Path,
				URL:     a.URL,
				Name:    a.Name,
				Title:   a.Title,
				Ext:     a.Ext,
				EntryID: a.EntryID,
				At:      a.At,
			})
		}

		// Resolve explicit summary vs high-SNR fallback summary.
		metaKey := b.topicKey
		if metaKey == "" {
			metaKey = cleanTopicMetaKey(b.rootID)
		}
		meta, hasMeta := topicMeta[metaKey]
		summary := ""
		summarySource := ""
		if hasMeta && meta.Summary != "" {
			// Use explicit summary if it belongs to this day or an earlier/unset timestamp
			// (avoid leaking a future day's summary onto yesterday's historical view).
			if meta.UpdatedAt.IsZero() || meta.UpdatedAt.In(loc).Before(dayEnd) {
				summary = meta.Summary
				summarySource = "explicit"
			}
		}
		if summary == "" {
			summary = extractTodayFallbackSummary(b.entries)
			if summary != "" {
				summarySource = "fallback"
			}
		}

		// Determine title.
		title := b.topic
		if title == "" {
			title = deriveTodayUntitledTopicTitle(b.entries, hr.entry, b.rootID)
		}
		if title == "" {
			title = b.rootID
		}
		if summary == "" {
			summary = title
			summarySource = "fallback"
		}

		// Closed check.
		closed := b.closedExplicit
		if !closed {
			checkKey := b.topicKey
			if checkKey == "" {
				checkKey = cleanClosedTopicKey(b.rootID)
			}
			if isTopicStillClosed(checkKey) {
				if hasMeta && !meta.ClosedAt.IsZero() {
					ca := meta.ClosedAt.In(loc)
					closed = !ca.Before(dayStart) && ca.Before(dayEnd)
				} else if closedID := closedTopics[checkKey]; closedID != "" {
					// Legacy closed topic without ClosedAt: verify closedID's timestamp belongs to this day.
					if ce := hr.entry(closedID); ce != nil && !ce.At.IsZero() {
						ca := ce.At.In(loc)
						closed = !ca.Before(dayStart) && ca.Before(dayEnd)
					}
				}
			}
		}

		hasPending := (b.topicKey != "" && pendingByTopic[b.topicKey]) || (b.rootID != "" && pendingByRoot[b.rootID])
		hasActiveWorker := b.topicKey != "" && activeWorkersByTopic[b.topicKey]
		hasBlockedWorker := b.topicKey != "" && blockedWorkersByTopic[b.topicKey]

		// Unread check aligned with projectTopicsWithBusy (super_topics.go:2825,2896):
		// requires latest chat entry from collie (non-silent-ack), established read state,
		// within read cursor max age, and newer than effective read cursor/floor.
		unread := false
		if isToday && !closed && hasReadState && b.latestChatRole == "collie" && !b.latestChatSilentAck && b.latestChatID != "" {
			inReadAge := b.latestChatAt.IsZero() || now.IsZero() || now.Sub(b.latestChatAt) <= topicReadCursorMaxAge
			cursorN := max(readFloor, lookupTopicReadCursorNum(readCursors, b.topic, b.rootID))
			unread = inReadAge && idNum(b.latestChatID) > cursorN
		}

		displayAt := b.latestAt
		if closed && !b.closedAt.IsZero() && b.closedAt.After(displayAt) {
			displayAt = b.closedAt
		}
		timeStr := ""
		if !displayAt.IsZero() {
			timeStr = displayAt.In(loc).Format("15:04")
		}

		item := todayTopicItem{
			Topic:         b.topic,
			Title:         title,
			RootID:        b.rootID,
			LatestID:      firstNonEmpty(b.latestID, b.rootID),
			LatestAt:      displayAt,
			Time:          timeStr,
			Summary:       summary,
			SummarySource: summarySource,
			Unread:        unread,
			Closed:        closed,
			Artifacts:     artifacts,
		}

		// Classify into done vs recent (mutually exclusive — zero duplicate rows).
		hasArtifacts := len(artifacts) > 0
		liveBlocking := isToday && (hasPending || hasActiveWorker || hasBlockedWorker)
		if closed {
			item.Status = "done"
			item.DoneReason = "closed"
			totalArtifacts += len(artifacts)
			done = append(done, item)
		} else if hasArtifacts && !liveBlocking {
			item.Status = "done"
			item.DoneReason = "artifact"
			totalArtifacts += len(artifacts)
			done = append(done, item)
		} else {
			switch {
			case isToday && (hasPending || hasBlockedWorker):
				item.Status = "attn"
			case isToday && hasActiveWorker:
				item.Status = "running"
			case unread:
				item.Status = "unread"
			default:
				item.Status = "active"
			}
			// Keep recent rows crisp (artifacts surface on done deliverables).
			item.Artifacts = nil
			recent = append(recent, item)
		}
	}

	sortTodayItems := func(list []todayTopicItem) {
		sort.SliceStable(list, func(i, j int) bool {
			if !list[i].LatestAt.Equal(list[j].LatestAt) {
				return list[i].LatestAt.After(list[j].LatestAt)
			}
			return idNum(list[i].LatestID) > idNum(list[j].LatestID)
		})
	}
	sortTodayItems(recent)
	sortTodayItems(done)

	// Remaining un-fired timers for today only (sorted by NextRun ASC).
	remainingTimers := make([]todayTimerItem, 0, 8)
	if isToday {
		for _, tm := range sortedTimers(timers) {
			if tm == nil || !tm.Enabled || tm.NextRun.IsZero() {
				continue
			}
			nextLocal := tm.NextRun.In(loc)
			if nextLocal.Before(now) || !nextLocal.Before(dayEnd) {
				continue
			}
			tmTopic := cleanTopic(tm.Topic)
			tmRoot := ""
			if tk := normalizeTopicKey(tmTopic); tk != "" {
				tmRoot = knownRootByTopic[tk]
			}
			title := clipRunes(stripMarkdownInline(oneLine(tm.Text)), 80)
			if title == "" {
				title = tmTopic
			}
			remainingTimers = append(remainingTimers, todayTimerItem{
				ID:      tm.ID,
				Time:    nextLocal.Format("15:04"),
				NextRun: tm.NextRun,
				Title:   title,
				Spec:    tm.Spec,
				Topic:   tmTopic,
				RootID:  tmRoot,
			})
		}
	}

	openPendingCount := 0
	if isToday {
		openPendingCount = len(pendingItems)
	} else {
		activeWorkerCount = 0
	}
	hasActionableRecent := false
	for _, it := range recent {
		if it.Unread || it.Status == "unread" || it.Status == "attn" || it.Status == "running" {
			hasActionableRecent = true
			break
		}
	}
	wrappedUp := isToday && len(done) > 0 && openPendingCount == 0 && activeWorkerCount == 0 && len(remainingTimers) == 0 && !hasActionableRecent

	return todayView{
		Date:            dateStr,
		IsToday:         isToday,
		PrevDate:        prevDate,
		NextDate:        nextDate,
		Recent:          recent,
		Done:            done,
		RemainingTimers: remainingTimers,
		Stats: todayStats{
			RecentCount:         len(recent),
			DoneCount:           len(done),
			ArtifactCount:       totalArtifacts,
			RemainingTimerCount: len(remainingTimers),
			OpenPendingCount:    openPendingCount,
			ActiveWorkerCount:   activeWorkerCount,
			WrappedUp:           wrappedUp,
		},
	}
}

func resolveTodayEntryRoot(e *Entry, lookup func(string) *Entry) string {
	if e == nil {
		return ""
	}
	cur := e
	seen := map[string]bool{cur.ID: true}
	for steps := 0; steps < 64 && cur.Re != nil && cur.Re.Entry != ""; steps++ {
		pid := strings.TrimSpace(cur.Re.Entry)
		if pid == "" || seen[pid] {
			break
		}
		seen[pid] = true
		parent := lookup(pid)
		if parent == nil {
			return pid
		}
		cur = parent
	}
	return cur.ID
}

func deriveTodayUntitledTopicTitle(entries []*Entry, lookup func(string) *Entry, rootID string) string {
	if rootID != "" {
		if root := lookup(rootID); root != nil {
			if t := extractFirstSentenceSummary(root.Text, 36); t != "" {
				return t
			}
		}
	}
	for _, e := range entries {
		if e != nil && e.Role == "user" {
			if t := extractFirstSentenceSummary(e.Text, 36); t != "" {
				return t
			}
		}
	}
	for _, e := range entries {
		if e != nil {
			if t := extractFirstSentenceSummary(e.Text, 36); t != "" {
				return t
			}
		}
	}
	return ""
}

// extractTodayFallbackSummary selects the latest non-short-receipt Collie reply
// from entries and extracts its cleaned first sentence without Markdown noise.
// Falls back cleanly to the latest Collie reply, user entry, or done event.
func extractTodayFallbackSummary(entries []*Entry) string {
	var shortFallback string
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e == nil || e.Role != "collie" {
			continue
		}
		cand := extractFirstSentenceSummary(e.Text, todayFallbackMaxRunes)
		if cand == "" {
			continue
		}
		if !isTodayShortReceipt(cand) {
			return cand
		}
		if shortFallback == "" {
			shortFallback = cand
		}
	}
	if shortFallback != "" {
		return shortFallback
	}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e == nil || (e.Role != "user" && e.Role != "event") {
			continue
		}
		if cand := extractFirstSentenceSummary(e.Text, todayFallbackMaxRunes); cand != "" {
			return cand
		}
	}
	return ""
}

// isTodayShortReceipt reports whether cleaned text is a brief acknowledgment
// or dispatch receipt (e.g., "收到", "好的，马上看", "Got it") that should yield
// to an earlier substantive progress reply from the same day.
func isTodayShortReceipt(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return true
	}
	s = strings.TrimRight(s, "。！!.,，、；;~～…· ")
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	n := utf8.RuneCountInString(s)
	if n > 18 {
		return false
	}
	low := strings.ToLower(s)
	exact := map[string]bool{
		"收到": true, "好的": true, "好嘞": true, "好哒": true, "明白": true, "知道了": true,
		"了解": true, "已收到": true, "没问题": true, "可以": true, "行": true, "嗯": true,
		"嗯嗯": true, "马上看": true, "我来看看": true, "正在看": true, "处理中": true, "稍等": true,
		"稍后回复": true, "已开始": true, "已派发": true, "已启动": true, "已安排": true, "在做了": true,
		"正在处理": true, "收到，马上看": true, "收到，我来看看": true, "好的，马上看": true, "好的，我来处理": true,
		"ok": true, "okay": true, "got it": true, "roger": true, "noted": true, "sure": true,
		"will do": true, "on it": true, "working on it": true, "checking": true,
		"looking into it": true, "acknowledged": true, "understood": true,
		"sounds good": true, "copy that": true, "yes": true, "yep": true, "ack": true,
	}
	if exact[low] {
		return true
	}
	receiptTails := map[string]bool{
		"马上看": true, "马上看下": true, "看下": true, "我来看看": true, "来看看": true,
		"正在看": true, "马上处理": true, "我来处理": true, "处理中": true, "正在处理": true,
		"我去查": true, "我去查一下": true, "我查一下": true, "查一下": true, "已开始": true,
		"已派发": true, "已启动": true, "已安排": true, "在做了": true, "稍等": true,
		"稍后回复": true, "马上去看": true, "我去看下": true,
		"on it": true, "checking": true, "checking now": true, "looking into it": true,
		"working on it": true, "will do": true, "will check": true, "started": true,
		"dispatched": true, "in progress": true, "one sec": true, "one moment": true,
	}
	for _, pref := range []string{"收到，", "收到,", "好的，", "好的,", "明白，", "明白,", "了解，", "了解,", "got it,", "ok,", "okay,"} {
		if strings.HasPrefix(low, pref) {
			tail := strings.TrimSpace(strings.TrimPrefix(low, pref))
			if receiptTails[tail] {
				return true
			}
		}
	}
	return false
}

func isASCIIAlnumByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// stripMarkdownLinksAndImages converts inline Markdown links `[label](dest)`
// and images `![alt](dest)` to their visible text, supporting relative paths
// and balanced parentheses inside destinations (e.g. `Foo_(bar)`).
func stripMarkdownLinksAndImages(s string) string {
	if !strings.Contains(s, "](") {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	for i < len(s) {
		isImg := s[i] == '!' && i+1 < len(s) && s[i+1] == '['
		isLink := s[i] == '[' && (i == 0 || !isASCIIAlnumByte(s[i-1]))
		if !isImg && !isLink {
			out.WriteByte(s[i])
			i++
			continue
		}
		labelStart := i + 1
		if isImg {
			labelStart = i + 2
		}
		// Find matching ']' for the label (nesting-safe for brackets inside label).
		bracketDepth := 1
		j := labelStart
		for j < len(s) && bracketDepth > 0 {
			if s[j] == '\\' && j+1 < len(s) {
				j += 2
				continue
			}
			if s[j] == '[' {
				bracketDepth++
			} else if s[j] == ']' {
				bracketDepth--
				if bracketDepth == 0 {
					break
				}
			}
			j++
		}
		if bracketDepth != 0 || j+1 >= len(s) || s[j+1] != '(' {
			out.WriteByte(s[i])
			i++
			continue
		}
		// Find matching ')' for the destination with balanced parentheses.
		parenDepth := 1
		k := j + 2
		for k < len(s) && parenDepth > 0 {
			if s[k] == '\\' && k+1 < len(s) {
				k += 2
				continue
			}
			if s[k] == '(' {
				parenDepth++
			} else if s[k] == ')' {
				parenDepth--
				if parenDepth == 0 {
					break
				}
			}
			k++
		}
		if parenDepth != 0 {
			out.WriteByte(s[i])
			i++
			continue
		}
		label := s[labelStart:j]
		out.WriteString(label)
		i = k + 1
	}
	return out.String()
}

// stripPairedAsteriskItalics removes paired single-asterisk Markdown italic
// delimiters (`*word*`) while preserving globs (`*.go`), math (`2*3`, `a * b`),
// and unmatched asterisks.
func stripPairedAsteriskItalics(s string) string {
	if !strings.ContainsRune(s, '*') {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] != '*' {
			out.WriteByte(s[i])
			i++
			continue
		}
		// Reject opening '*' if adjacent to ASCII alnum on the left, followed by
		// space/'*'/EOS, or starting a file-glob extension like `*.go`.
		prevAlnum := i > 0 && isASCIIAlnumByte(s[i-1])
		nextSpaceOrStar := i+1 >= len(s) || s[i+1] == ' ' || s[i+1] == '\t' || s[i+1] == '*'
		nextGlobExt := i+2 < len(s) && s[i+1] == '.' && isASCIIAlnumByte(s[i+2])
		if prevAlnum || nextSpaceOrStar || nextGlobExt {
			out.WriteByte(s[i])
			i++
			continue
		}
		// Search for a valid closing '*'.
		closeIdx := -1
		for j := i + 1; j < len(s); j++ {
			if s[j] != '*' {
				continue
			}
			// Closing '*' must not be preceded by whitespace or '*'.
			if s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '*' {
				continue
			}
			// Closing '*' must not be immediately followed by ASCII alnum or a file-glob extension (`.ext`).
			if j+1 < len(s) {
				if isASCIIAlnumByte(s[j+1]) {
					continue
				}
				if s[j+1] == '.' && j+2 < len(s) && isASCIIAlnumByte(s[j+2]) {
					continue
				}
			}
			closeIdx = j
			break
		}
		if closeIdx > i+1 {
			out.WriteString(s[i+1 : closeIdx])
			i = closeIdx + 1
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

// extractFirstSentenceSummary strips Markdown/HTML/code noise and returns a
// single clean first sentence bounded to maxRunes.
func extractFirstSentenceSummary(raw string, maxRunes int) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = todayDetailsBlockRe.ReplaceAllString(text, "\n")
	text = todaySVGBlockRe.ReplaceAllString(text, "\n")
	text = stripMarkdownFencesForArtifacts(text)

	lines := strings.Split(text, "\n")
	var chosen string
	var pendingLabel string
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || todayHRuleRe.MatchString(line) || todayTableSepRe.MatchString(line) {
			continue
		}
		// Strip blockquote / heading / list / step markers.
		isHeading := todayHeadingRe.MatchString(line)
		for {
			next := todayQuoteRe.ReplaceAllString(line, "")
			next = todayHeadingRe.ReplaceAllString(next, "")
			next = todayListPrefixRe.ReplaceAllString(next, "")
			next = strings.TrimSpace(next)
			if next == line {
				break
			}
			line = next
		}
		if line == "" || todayCalloutRe.MatchString(line) {
			continue
		}
		// Clean inline Markdown and HTML tags.
		line = todayRichBadgeRe.ReplaceAllString(line, "$1")
		line = todayHighlightRe.ReplaceAllString(line, "$1")
		line = stripMarkdownLinksAndImages(line)
		line = todayHTMLBreakRe.ReplaceAllString(line, " ")
		line = todayHTMLTagRe.ReplaceAllString(line, "")
		line = todayEmphStripper.Replace(line)
		line = stripPairedAsteriskItalics(line)
		line = strings.Join(strings.Fields(line), " ")
		line = trimLeadingDecorEmoji(line)
		// Drop markdown table pipes at line edges.
		if strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|") {
			cells := strings.Split(strings.Trim(line, "|"), "|")
			parts := make([]string, 0, len(cells))
			for _, c := range cells {
				if ct := strings.TrimSpace(c); ct != "" {
					parts = append(parts, ct)
				}
			}
			line = strings.Join(parts, " · ")
		}
		if line == "" {
			continue
		}
		// Skip bare-URL-only lines when better prose follows.
		if strings.HasPrefix(strings.ToLower(line), "http://") || strings.HasPrefix(strings.ToLower(line), "https://") {
			if !strings.Contains(line, " ") {
				continue
			}
		}
		// If this line is just a short label ending in ":" / "：" or a short Markdown heading,
		// combine with the next substantive line so summaries never stop at a bare heading.
		isColonLabel := (strings.HasSuffix(line, ":") || strings.HasSuffix(line, "：")) && utf8.RuneCountInString(line) <= 18
		isShortHeading := isHeading && utf8.RuneCountInString(line) <= 24 && !strings.HasSuffix(line, "。") && !strings.HasSuffix(line, ".") && !strings.HasSuffix(line, "!") && !strings.HasSuffix(line, "！")
		if (isColonLabel || isShortHeading) && pendingLabel == "" {
			pendingLabel = line
			continue
		}
		if pendingLabel != "" {
			sep := " — "
			if strings.HasSuffix(pendingLabel, ":") || strings.HasSuffix(pendingLabel, "：") {
				sep = " "
			}
			chosen = pendingLabel + sep + line
			pendingLabel = ""
		} else {
			chosen = line
		}
		break
	}
	if chosen == "" {
		chosen = strings.TrimRight(pendingLabel, ":： ")
	}
	if chosen == "" {
		return ""
	}
	chosen = firstSentenceCut(chosen)
	return clipRunes(chosen, maxRunes)
}

func firstSentenceCut(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	for i, r := range runes {
		switch r {
		case '。', '！', '？', '；':
			if i >= 4 {
				return strings.TrimSpace(string(runes[:i+1]))
			}
		case '.', '!', '?', ';':
			// Only break on ASCII punctuation when followed by whitespace or end of string,
			// avoiding version strings (v0.5.1), decimals (3.14), and filenames (report.md).
			atEnd := i+1 >= len(runes)
			nextSpace := !atEnd && (runes[i+1] == ' ' || runes[i+1] == '\t')
			prevDigit := i > 0 && runes[i-1] >= '0' && runes[i-1] <= '9'
			if (atEnd || nextSpace) && i >= 6 && !(r == '.' && prevDigit && i < 10) {
				return strings.TrimSpace(string(runes[:i+1]))
			}
		}
	}
	return s
}
