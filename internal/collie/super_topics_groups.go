package collie

import (
	"regexp"
	"sort"
	"strings"
	"time"
)

func buildTopicGroups(es []*Entry, workers map[string]*Worker) []SuperTopicView {
	byID := make(map[string]*Entry, len(es))
	idxByID := make(map[string]int, len(es))
	knownWorkers := map[string]bool{}
	addKnownWorker := func(raw string) {
		name := strings.TrimSpace(raw)
		if !isIgnoredThreadWorkerName(name) {
			knownWorkers[name] = true
		}
	}

	// Deterministic worker ordering for tie-breaking when two workers share OriginEntry.
	workerNames := make([]string, 0, len(workers))
	for name := range workers {
		workerNames = append(workerNames, name)
	}
	sort.Strings(workerNames)

	workerTopicByName := map[string]string{}
	workerOriginByName := map[string]string{}
	type originTopicMeta struct {
		topic     string
		ended     bool
		createdAt time.Time
		name      string
	}
	workerTopicByOrigin := map[string]originTopicMeta{}
	workersByTopic := map[string][]string{}
	workersByOrigin := map[string][]string{}
	for _, name := range workerNames {
		w := workers[name]
		if w == nil || isIgnoredThreadWorkerName(name) {
			continue
		}
		addKnownWorker(name)
		wt := cleanTopic(w.Topic)
		if wt != "" {
			workerTopicByName[name] = wt
			tk := normalizeTopicKey(wt)
			workersByTopic[tk] = append(workersByTopic[tk], name)
		}
		wo := strings.TrimSpace(w.OriginEntry)
		if wo != "" {
			workerOriginByName[name] = wo
			workersByOrigin[wo] = append(workersByOrigin[wo], name)
			if wt != "" {
				ended := w.Ended || w.Stopped
				prev, ok := workerTopicByOrigin[wo]
				better := !ok || (prev.ended && !ended) ||
					(prev.ended == ended && (w.CreatedAt.After(prev.createdAt) || (w.CreatedAt.Equal(prev.createdAt) && name < prev.name)))
				if better {
					workerTopicByOrigin[wo] = originTopicMeta{topic: wt, ended: w.Ended || w.Stopped, createdAt: w.CreatedAt, name: name}
				}
			}
		}
	}

	eventsByReEntry := map[string][]*Entry{}
	for i, e := range es {
		if !entryInThread(e, mainThread) {
			continue
		}
		byID[e.ID] = e
		idxByID[e.ID] = i
		if e.Role == "event" {
			addKnownWorker(e.Ref)
			if e.Re != nil && e.Re.Entry != "" {
				eventsByReEntry[e.Re.Entry] = append(eventsByReEntry[e.Re.Entry], e)
			}
		} else if e.Role == "collie" && e.Re != nil {
			addKnownWorker(e.Re.Worker)
		}
	}

	lookupEntry := func(id string) *Entry { return byID[id] }

	replyQuoteWorker := func(m *Entry) string {
		if m == nil || m.Role != "collie" || m.Re == nil {
			return ""
		}
		q := m.Re
		pick := func(raw string, requireKnown bool) string {
			name := strings.TrimSpace(raw)
			if isIgnoredThreadWorkerName(name) {
				return ""
			}
			if requireKnown && !knownWorkers[name] {
				return ""
			}
			return name
		}
		if w := pick(q.Worker, false); w != "" {
			return w
		}
		if q.Entry != "" {
			if target := byID[q.Entry]; target != nil && target.Role == "event" {
				if w := pick(target.Ref, false); w != "" {
					return w
				}
			}
		}
		if q.Entry == "" || byID[q.Entry] == nil {
			if w := pick(q.Who, true); w != "" {
				return w
			}
		}
		return ""
	}

	parentOf := func(m *Entry) string {
		if m == nil || m.Re == nil || m.Re.Entry == "" {
			return ""
		}
		pid := m.Re.Entry
		if target := byID[pid]; target != nil {
			if target.Role == "user" || target.Role == "collie" {
				return pid
			}
			return ""
		}
		if m.Re.Worker != "" {
			who := strings.TrimSpace(m.Re.Who)
			if who != "你" && who != "你选择了" && who != "You" && who != "You picked" {
				return ""
			}
		}
		if knownWorkers[strings.TrimSpace(m.Re.Who)] {
			return ""
		}
		return pid
	}

	peerThreadOf := func(m *Entry) string {
		if m == nil {
			return ""
		}
		if direct := peerThreadKeyGo(m.Ref); direct != "" {
			return direct
		}
		if m.Re != nil && m.Re.Entry != "" {
			if target := byID[m.Re.Entry]; target != nil {
				return peerThreadKeyGo(target.Ref)
			}
		}
		return ""
	}

	missingRoots := map[string]*Quote{}
	mergedRoot := map[string]string{}
	workerReportOf := map[string]string{}
	originRootByWorker := map[string]string{}
	originRootByPeer := map[string]string{}
	resolvedCache := map[string]string{}

	resolveRoot := func(id string) string {
		if r, ok := resolvedCache[id]; ok {
			return r
		}
		curID := id
		seen := map[string]bool{}
		for curID != "" && !seen[curID] {
			seen[curID] = true
			if r, ok := resolvedCache[curID]; ok {
				curID = r
				break
			}
			if mr, ok := mergedRoot[curID]; ok {
				curID = mr
				continue
			}
			cur := byID[curID]
			if cur == nil {
				break
			}
			pid := parentOf(cur)
			if pid == "" {
				break
			}
			if byID[pid] == nil {
				if missingRoots[pid] == nil && cur.Re != nil {
					quote := *cur.Re
					quote.Text = clip(quote.Text, 300)
					missingRoots[pid] = &quote
				}
			}
			curID = pid
		}
		resolvedCache[id] = curID
		return curID
	}

	recordOrigin := func(rawName, rootID, entryTopicKey string) {
		name := strings.TrimSpace(rawName)
		if name == "" || rootID == "" || !knownWorkers[name] {
			return
		}
		if entryTopicKey != "" {
			if wTk := normalizeTopicKey(workerTopicByName[name]); wTk != "" && wTk != entryTopicKey {
				return
			}
		}
		if _, exists := originRootByWorker[name]; !exists {
			originRootByWorker[name] = rootID
		}
	}

	var baseOrder []string
	baseGroups := map[string][]*Entry{}

	workerMentions := make(map[string][]string)
	for _, m := range es {
		if !entryInThread(m, mainThread) || (m.Role != "user" && m.Role != "collie") {
			continue
		}
		directPid := parentOf(m)
		repW := ""
		if directPid == "" {
			repW = replyQuoteWorker(m)
		}
		currentWorker := repW
		if w := workers[repW]; w != nil && workerStartedAfterEvent(w, quotedWorkerEventAt(m.Re, m.At, lookupEntry), lookupEntry) {
			currentWorker = ""
		}
		if repW != "" {
			workerReportOf[m.ID] = repW
		}
		peerTh := peerThreadOf(m)
		var r string
		if currentWorker != "" {
			origID := workerOriginByName[repW]
			var existingOrigin string
			if origEntry := byID[origID]; pinnableEntry(origEntry) && origID != m.ID && !topicsConflict(workerTopicByName[repW], origEntry.Topic) {
				existingOrigin = resolveRoot(origID)
			} else {
				existingOrigin = originRootByWorker[repW]
			}
			if existingOrigin != "" {
				r = existingOrigin
				mergedRoot[m.ID] = r
				resolvedCache[m.ID] = r
			} else {
				r = resolveRoot(m.ID)
				originRootByWorker[repW] = r
			}
		} else if directPid == "" && peerTh != "" {
			if existingPeer, ok := originRootByPeer[peerTh]; ok {
				r = existingPeer
				mergedRoot[m.ID] = r
				resolvedCache[m.ID] = r
			} else {
				r = resolveRoot(m.ID)
				originRootByPeer[peerTh] = r
			}
		} else {
			r = resolveRoot(m.ID)
			if peerTh != "" {
				if _, ok := originRootByPeer[peerTh]; !ok {
					originRootByPeer[peerTh] = r
				}
			}
		}
		mTopicKey := normalizeTopicKey(m.Topic)
		recordOrigin(m.Ref, r, mTopicKey)
		if m.Re != nil && (repW == "" || currentWorker != "") {
			recordOrigin(m.Re.Worker, r, mTopicKey)
		}
		// Older dispatch receipts may have only a worker name in the prose.
		if len(workers) > 0 && m.Text != "" {
			body := m.Text
			if m.Role == "user" {
				body = humanText(body)
			}
			for _, name := range topicWorkerTokens(body) {
				w := workers[name]
				if w == nil || workerStartedAfterEvent(w, m.At, lookupEntry) {
					continue
				}
				workerMentions[m.ID] = append(workerMentions[m.ID], name)
				if workerOriginByName[name] == "" && !topicsConflict(workerTopicByName[name], m.Topic) {
					recordOrigin(name, r, mTopicKey)
				}
			}
		}
		if len(baseGroups[r]) == 0 {
			baseOrder = append(baseOrder, r)
		}
		baseGroups[r] = append(baseGroups[r], m)
	}

	type finalGroup struct {
		rootID         string
		list           []*Entry
		topic          string
		topicKey       string
		missingRoot    *Quote
		hasDirectTopic bool
	}
	var finalGroups []*finalGroup
	topicGroupByKey := map[string]*finalGroup{}

	explicitTopicOf := func(m *Entry) string {
		if direct := cleanTopic(m.Topic); direct != "" {
			return direct
		}
		repW := workerReportOf[m.ID]
		if repW == "" {
			repW = replyQuoteWorker(m)
		}
		if repW != "" {
			if w := workers[repW]; w != nil && workerStartedAfterEvent(w, quotedWorkerEventAt(m.Re, m.At, lookupEntry), lookupEntry) {
				return ""
			}
			if wt := workerTopicByName[repW]; wt != "" {
				return wt
			}
		}
		return ""
	}

	for _, baseRootID := range baseOrder {
		list := baseGroups[baseRootID]
		chainFirstTopic := ""
		type topicHit struct {
			tp       string
			isDirect bool
		}
		topicByID := make(map[string]topicHit, len(list))
		listIDSet := make(map[string]bool, len(list))
		for _, m := range list {
			listIDSet[m.ID] = true
			rawDirect := cleanTopic(m.Topic)
			tp := rawDirect
			if tp == "" {
				tp = explicitTopicOf(m)
			}
			if tp != "" {
				topicByID[m.ID] = topicHit{tp: tp, isDirect: rawDirect != ""}
				if chainFirstTopic == "" {
					chainFirstTopic = tp
				}
			}
		}
		if chainFirstTopic == "" {
			if wt, ok := workerTopicByOrigin[baseRootID]; ok && wt.topic != "" {
				chainFirstTopic = wt.topic
			} else {
				for _, m := range list {
					if wt, ok := workerTopicByOrigin[m.ID]; ok && wt.topic != "" {
						chainFirstTopic = wt.topic
						break
					}
				}
			}
		}
		missingRoot := missingRoots[baseRootID]
		if chainFirstTopic == "" {
			finalGroups = append(finalGroups, &finalGroup{
				rootID:      baseRootID,
				list:        list,
				missingRoot: missingRoot,
			})
			continue
		}
		type partGroup struct {
			tk       string
			display  string
			isDirect bool
			list     []*Entry
		}
		partOrder := []string{}
		partsByTk := map[string]*partGroup{}
		for _, m := range list {
			chosen, ok := topicByID[m.ID]
			if !ok {
				cur := m
				seen := map[string]bool{m.ID: true}
				for cur != nil {
					pid := parentOf(cur)
					if pid == "" || !listIDSet[pid] || seen[pid] {
						break
					}
					seen[pid] = true
					if hit, hok := topicByID[pid]; hok {
						chosen = hit
						ok = true
						break
					}
					cur = byID[pid]
				}
				// Descendants can reuse this result instead of walking the
				// entire chain back to the first tagged ancestor each time.
				if !ok {
					chosen.tp = chainFirstTopic
				}
				topicByID[m.ID] = chosen
			}
			tp, isDirect := chosen.tp, chosen.isDirect
			tk := normalizeTopicKey(tp)
			part, pok := partsByTk[tk]
			if !pok {
				part = &partGroup{tk: tk, display: tp, isDirect: isDirect}
				partsByTk[tk] = part
				partOrder = append(partOrder, tk)
			} else if isDirect {
				part.display = tp
				part.isDirect = true
			}
			part.list = append(part.list, m)
		}
		for _, tk := range partOrder {
			part := partsByTk[tk]
			coversBase := len(part.list) == len(list) || part.list[0].ID == baseRootID || (missingRoot != nil && part.list[0] == list[0])
			candRootID := part.list[0].ID
			var candMR *Quote
			if coversBase {
				candRootID = baseRootID
				candMR = missingRoot
			}
			if tg, exists := topicGroupByKey[tk]; !exists {
				tg = &finalGroup{
					rootID:         candRootID,
					list:           append([]*Entry(nil), part.list...),
					topic:          part.display,
					topicKey:       tk,
					missingRoot:    candMR,
					hasDirectTopic: part.isDirect,
				}
				topicGroupByKey[tk] = tg
				finalGroups = append(finalGroups, tg)
			} else {
				tg.list = append(tg.list, part.list...)
				if part.isDirect || !tg.hasDirectTopic {
					tg.topic = part.display
					if part.isDirect {
						tg.hasDirectTopic = true
					}
				}
			}
		}
	}

	groups := make([]SuperTopicView, 0, len(finalGroups))
	for _, g := range finalGroups {
		// Interleaved chains need one sort after all same-name merges.
		if g.topicKey != "" && len(g.list) > 1 {
			sort.Slice(g.list, func(i, j int) bool {
				return idxByID[g.list[i].ID] < idxByID[g.list[j].ID]
			})
		}
		latest := g.list[len(g.list)-1]
		root := byID[g.rootID]
		total := len(g.list)
		if g.missingRoot != nil {
			total++
		}
		v := SuperTopicView{
			RootID: g.rootID, Topic: g.topic,
			LatestID: latest.ID, LatestAt: latest.At, LatestRole: latest.Role,
			TotalCount: total, ReplyCount: total - 1, MissingRoot: g.missingRoot,
			fromTail: len(es) - idxByID[latest.ID],
		}
		v.Title, v.FullTitle, v.Preview = topicSummaries(g.topic, root, g.missingRoot, g.list[0], latest)
		if v.FullTitle == v.Title {
			v.FullTitle = ""
		}
		addWorker := func(name, focus string, at time.Time, structured bool) {
			name = strings.TrimSpace(name)
			w := workers[name]
			if w == nil || isIgnoredThreadWorkerName(name) || workerStartedAfterEvent(w, at, lookupEntry) {
				return
			}
			if v.WorkerLinks == nil {
				v.WorkerLinks = map[string]topicWorkerLink{}
			}
			link, exists := v.WorkerLinks[name]
			if !exists {
				v.Workers = append(v.Workers, name)
				key := normalizeTopicKey(w.Topic)
				link.Owns = key == "" || key == g.topicKey
				link.TopicMatch = key != "" && key == g.topicKey
			}
			if link.EntryID == "" || (!at.IsZero() && idxByID[focus] > idxByID[link.EntryID]) {
				link.EntryID = focus
			}
			if at.After(link.MentionAt) {
				link.MentionAt = at
			}
			link.Structured = link.Structured || structured
			v.WorkerLinks[name] = link
		}
		for i, e := range g.list {
			v.EntryIDs = append(v.EntryIDs, e.ID)
			v.HasInPlace = v.HasInPlace || e.InPlace
			if pid := parentOf(e); pid != "" {
				if v.ParentIDs == nil {
					v.ParentIDs = map[string]string{}
				}
				v.ParentIDs[e.ID] = pid
				if i > 0 && pid != g.list[i-1].ID {
					v.BranchCount++
				}
			}
			if wn := workerReportOf[e.ID]; wn != "" {
				if v.WorkerReports == nil {
					v.WorkerReports = map[string]string{}
				}
				v.WorkerReports[e.ID] = wn
			}
			addWorker(e.Ref, e.ID, e.At, true)
			if e.Re != nil {
				addWorker(e.Re.Worker, e.ID, quotedWorkerEventAt(e.Re, e.At, lookupEntry), true)
				if target := byID[e.Re.Entry]; target != nil && target.Role == "event" {
					addWorker(target.Ref, e.ID, target.At, true)
				}
			}
			for _, name := range workerMentions[e.ID] {
				addWorker(name, e.ID, e.At, false)
			}
		}
		for _, id := range append([]string{g.rootID}, v.EntryIDs...) {
			for _, ev := range eventsByReEntry[id] {
				addWorker(ev.Ref, id, ev.At, true)
			}
			for _, wn := range workersByOrigin[id] {
				if tk := normalizeTopicKey(workerTopicByName[wn]); tk == "" || tk == g.topicKey {
					addWorker(wn, id, time.Time{}, true)
				}
			}
		}
		for _, wn := range workersByTopic[g.topicKey] {
			addWorker(wn, latest.ID, time.Time{}, true)
		}
		sort.Strings(v.Workers)
		groups = append(groups, v)
	}
	return groups
}

var (
	topicWorkerPath  = regexp.MustCompile(`(?:https?://|[~/][^\s]*/)[^\s]+`)
	topicSentenceEnd = regexp.MustCompile(`[。！？!?]|\.(?:\s|$)`)
	topicAck         = regexp.MustCompile(`(?i)^(?:好[的呀啊]?|收到[了啦]?|明白[了啦]?|了解了?|搞定了?|可以|谢谢|嗯+|ok(?:ay)?|got it|thanks|done|sure)(?:[，。！？、：,.!? :]\s*|$)`)
	topicWorkerTitle = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[-_][a-z0-9]+)+(?:\s*（([^）]+)）|\s*\(([^)]+)\))\s*[:：\-—· ]*(.*)$`)
	topicTableRow    = regexp.MustCompile(`^\s*\|.*\|\s*$`)
	topicPreviewPath = regexp.MustCompile(`(?:~?/|(?:[\w.-]+/){2,})(?:[\w.-]+/)+([\w.-]+)(?::\d+(?:-\d+)?)?`)
	topicPreviewWord = regexp.MustCompile(`[\p{L}\p{N}]`)
)

func topicWorkerTokens(text string) []string {
	if strings.Contains(text, "```") || strings.Contains(text, "~~~") {
		text = pendingFenceRe.ReplaceAllString(text, " ")
	}
	if strings.Contains(text, "](") {
		text = pendingLinkRe.ReplaceAllString(text, "$1")
	}
	if strings.ContainsAny(text, "/~") {
		text = topicWorkerPath.ReplaceAllString(text, " ")
	}
	var out []string
	forEachWordToken(text, func(tok string) bool {
		out = append(out, tok)
		return true
	})
	return out
}

func topicSummaries(topic string, root *Entry, missing *Quote, first, latest *Entry) (title, full, preview string) {
	if topic != "" {
		title, full = topic, topic
	} else {
		if root == nil {
			root = first
		}
		body := root.Text
		if root.Role == "user" {
			body = userEntryQuotePreview(root)
		}
		if missing != nil && missing.Text != "" {
			body = missing.Text
		}
		// Prefer the first substantive line or clause for an unnamed topic.
		body = pendingFenceRe.ReplaceAllString(body, "\n")
		full = clip(pendingSummary(body, nil), 120)
		for _, line := range strings.Split(body, "\n") {
			line = pendingSummary(line, nil)
			if line == "" {
				continue
			}
			title = strings.TrimSpace(topicAck.ReplaceAllString(line, ""))
			if title != "" {
				break
			}
		}
		if title == "" {
			title = full
		}
		if m := topicWorkerTitle.FindStringSubmatch(title); len(m) != 0 {
			title = firstNonEmpty(m[1], m[2])
			if rest := strings.TrimSpace(topicSentenceEnd.Split(m[3], 2)[0]); rest != "" {
				title += " · " + rest
			}
		} else if clause := topicSentenceEnd.Split(title, 2)[0]; len([]rune(clause)) > 4 {
			title = clause
		}
		title = clipRunes(title, 48)
	}
	if latest != root || topic != "" || latest.Check || len(latest.Options) > 0 {
		body := latest.Text
		if latest.Role == "user" {
			body = userEntryQuotePreview(latest)
		}
		body = pendingFenceRe.ReplaceAllString(body, "\n")
		lines := strings.Split(body, "\n")
		for i, line := range lines {
			if topicTableRow.MatchString(line) {
				lines[i] = ""
			}
		}
		body = pendingLinkRe.ReplaceAllString(strings.Join(lines, "\n"), "$1")
		body = nbURLStripRe.ReplaceAllString(body, " ")
		body = topicPreviewPath.ReplaceAllString(body, "$1")
		if topicPreviewWord.MatchString(body) {
			preview = clip(pendingSummary(body, nil), 100)
			withoutAck := normalizeDedupKey(topicAck.ReplaceAllString(preview, ""))
			if withoutAck != "" && (withoutAck == normalizeDedupKey(title) || withoutAck == normalizeDedupKey(full)) {
				preview = ""
			}
		}
	}
	return title, full, preview
}

type topicProgress struct {
	TaskID   string              `json:"task_id"`
	FilePath string              `json:"file_path,omitempty"`
	Done     int                 `json:"done"`
	Doing    int                 `json:"doing,omitempty"`
	Total    int                 `json:"total"`
	Current  string              `json:"current,omitempty"`
	Phases   []notebookTaskPhase `json:"phases,omitempty"`
}

type topicTaskRef struct {
	file         string
	filePath     string
	text         string
	mod          time.Time
	topic, title string
	topicDisplay string
	titleDisplay string
	note         string
	entries      []string
	triggers     []string
	workers      []string
	allPhases    []notebookTaskPhase
	progress     topicProgress
}

func (sp *Super) topicTaskRefs(sig string) []topicTaskRef {
	sp.topicsMu.Lock()
	defer sp.topicsMu.Unlock()
	cache := &sp.topicsCache
	if sig == "" {
		cache.tasksSig, cache.tasks = "", nil
		return nil
	}
	if cache.tasksSig != sig {
		var refs []topicTaskRef
		for _, file := range readNotebookTaskFiles(sp.memDir()) {
			if strings.HasPrefix(file.base, ".") || strings.TrimSpace(file.text) == "" {
				continue
			}
			task := file.parsed
			dispPath := taskDisplayFilePath(sp.s, file.path)
			ref := topicTaskRef{
				file: file.base, filePath: dispPath, text: file.text, mod: file.mod,
				topic: normalizeTopicKey(task.TopicHint), title: normalizeTopicKey(task.Title),
				topicDisplay: cleanTopic(task.TopicHint), titleDisplay: task.Title,
				note:    task.Note,
				entries: task.EntryRefs, triggers: task.TriggerRefs,
				allPhases: task.AllPhases,
				progress: topicProgress{
					TaskID:   file.stem,
					FilePath: dispPath,
					Done:     task.ProgressDone,
					Doing:    task.ProgressInProgress,
					Total:    task.ProgressTotal,
					Current:  topicProgressCurrent(task.AllPhases, task.ProgressDone, task.ProgressTotal, task.Note),
					Phases:   selectTopicProgressPhases(task.AllPhases, maxTopicProgressPhases),
				},
			}
			// Save whole tokens so task links can reflect a worker added later.
			forEachWordToken(file.stem, func(tok string) bool { ref.workers = append(ref.workers, tok); return true })
			forEachWordToken(file.text, func(tok string) bool { ref.workers = append(ref.workers, tok); return true })
			refs = append(refs, ref)
		}
		// An edit racing the read is retried on the next snapshot.
		if memoryTasksDirSig(sp.memDir()) == sig {
			cache.tasksSig, cache.tasks = sig, refs
		}
		return refs
	}
	return cache.tasks
}
