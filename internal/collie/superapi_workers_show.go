package collie

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	defaultShowScreenLines     = 80
	defaultShowWithScreenLines = 40
	maxShowScreenLines         = 2000
)

func normalizeShowScreenSource(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "_")
	switch s {
	case "", "visible", "recent_unwrapped", "recent", "detection", "transcript":
		return s, true
	case "full", "scrollback":
		return "recent_unwrapped", true
	default:
		return "", false
	}
}

func parseShowScreenQuery(q url.Values) (src string, lines int, errMsg string) {
	src, ok := normalizeShowScreenSource(q.Get("source"))
	if !ok {
		return "", 0, "invalid screen source (supported: visible | recent-unwrapped | full | scrollback | recent | detection | transcript)"
	}
	lines = -1
	if rawLines := strings.TrimSpace(q.Get("lines")); rawLines != "" {
		n, err := strconv.Atoi(rawLines)
		if err != nil || n <= 0 || n > maxShowScreenLines {
			return "", 0, fmt.Sprintf("lines must be an integer between 1 and %d", maxShowScreenLines)
		}
		lines = n
	}
	return src, lines, ""
}

func queryBoolTrue(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func (s *Server) readWorkerTranscriptFallback(wk *Worker, lines, defaultLines int) (string, int) {
	return s.readWorkerTranscriptTail(wk, lines, defaultLines, true)
}

func (s *Server) readWorkerTranscriptTail(wk *Worker, lines, defaultLines int, fallback bool) (string, int) {
	if s == nil || wk == nil || workerMachineID(wk) != "" || wk.Kind == "" {
		return "", 0
	}
	sess := strings.TrimSpace(wk.Session)
	if sess == "" {
		if ended := s.findEndedForWorker(wk); ended != nil && ended.Session != "" {
			sess = strings.TrimSpace(ended.Session)
		}
	}
	localPane, _ := split(wk.PaneID)
	txKind := s.resolveTranscriptKind(wk.Kind)
	isNative := txKind == "claude" || txKind == "codex" || txKind == "agy" || txKind == windowsCodexKind
	var txPath, txFormat string
	if sess != "" {
		// Avoid claiming a dead pane on native CLIs when reading an ended worker.
		lookupPane := localPane
		if isNative && fallback {
			lookupPane = ""
		}
		txPath, txFormat = s.findTranscript(txKind, "id", sess, lookupPane, wk.Cwd)
	} else if localPane != "" && !isNative {
		// Bridge/ACP kinds resolve by exact per-pane meta without heuristic cwd
		// guessing; never guess across cwd for ended native CLIs without a session.
		txPath, txFormat = s.findTranscript(txKind, "", "", localPane, wk.Cwd)
	} else if localPane != "" && !fallback {
		if claimedPath := claimedTranscriptForPane(localPane); claimedPath != "" {
			txPath, txFormat = claimedPath, txKind
		}
	}
	if txPath == "" {
		return "", 0
	}
	tr := newTranscript(txPath, txFormat)
	tr.openTail()
	msgs := tr.view()
	if len(msgs) == 0 {
		return "", 0
	}
	maxLines := lines
	if maxLines <= 0 {
		maxLines = defaultLines
	}
	if maxLines <= 0 {
		maxLines = defaultShowScreenLines
	}
	text := formatWorkerTranscriptTail(wk, sess, msgs, maxLines, fallback)
	if text == "" {
		return "", 0
	}
	return text, maxLines
}

func formatWorkerTranscriptFallback(wk *Worker, sess string, msgs []*Message, maxLines int) string {
	return formatWorkerTranscriptTail(wk, sess, msgs, maxLines, true)
}

func formatWorkerTranscriptTail(wk *Worker, sess string, msgs []*Message, maxLines int, fallback bool) string {
	if wk == nil || len(msgs) == 0 {
		return ""
	}
	if maxLines <= 0 {
		maxLines = defaultShowScreenLines
	}
	var bodyLines []string
	appendEntry := func(prefix, text string) {
		text = strings.TrimSpace(strings.ToValidUTF8(text, "\ufffd"))
		if text == "" {
			return
		}
		parts := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		for i, l := range parts {
			if i == 0 {
				bodyLines = append(bodyLines, prefix+l)
			} else {
				bodyLines = append(bodyLines, "  "+l)
			}
		}
	}
	for _, m := range msgs {
		if m == nil {
			continue
		}
		switch m.Kind {
		case "user":
			appendEntry("[user] ", clip(oneLine(m.Text), 240))
		case "assistant":
			tag := "[assistant] "
			if m.Error {
				tag = "[assistant error] "
			} else if m.Phase == "interim" {
				tag = "[assistant interim] "
			}
			appendEntry(tag, m.Text)
		case "tool":
			name := firstNonEmpty(strings.TrimSpace(m.Name), "tool")
			detail := firstNonEmpty(strings.TrimSpace(m.Summary), clip(oneLine(m.Input), 160))
			status := ""
			if m.Error {
				status = " [error]"
			}
			line := name + status
			if detail != "" {
				line += ": " + detail
			}
			appendEntry("[tool] ", line)
		case "ask":
			appendEntry("[ask] ", firstNonEmpty(m.Text, m.Input))
		}
	}
	if len(bodyLines) == 0 {
		return ""
	}
	if len(bodyLines) > maxLines {
		bodyLines = bodyLines[len(bodyLines)-maxLines:]
	}
	body := strings.Join(bodyLines, "\n")
	const maxWorkerTranscriptFallbackBytes = 128 << 10
	if len(body) > maxWorkerTranscriptFallbackBytes {
		cut := len(body) - maxWorkerTranscriptFallbackBytes
		for cut < len(body) && (body[cut]&0xC0) == 0x80 {
			cut++
		}
		body = "... (truncated)\n" + body[cut:]
	}
	var header string
	if fallback {
		header = fmt.Sprintf("[transcript fallback] worker %s has no live terminal pane (status=%s, session=%s)\n",
			wk.Name, workerDisplayStatusText(wk), orStr(sess, "-"))
	} else {
		header = fmt.Sprintf("[transcript] worker %s (status=%s, session=%s)\n",
			wk.Name, workerDisplayStatusText(wk), orStr(sess, "-"))
	}
	return header + body + "\n"
}

func (s *Server) readWorkerScreen(ctx context.Context, name, src string, lines, defaultLines int) (text, usedSrc string, usedLines, errStatus int, errMsg string, readErr error) {
	sp := s.sup
	sp.mu.Lock()
	wk := sp.st.Workers[name]
	if wk == nil {
		sp.mu.Unlock()
		return "", "", 0, http.StatusNotFound, "unknown worker " + name, nil
	}
	wkCopy := *cloneWorker(wk)
	ended := wk.Ended || wk.Stopped || wk.Hibernating
	paneID := wk.PaneID
	status := wk.Status
	sp.mu.Unlock()

	if src == "transcript" {
		if workerMachineID(&wkCopy) != "" {
			return "", "transcript", 0, http.StatusConflict, fmt.Sprintf("transcript source is only available for local workers (%s runs on %s)", name, wkCopy.Machine), nil
		}
		if txText, txLines := s.readWorkerTranscriptTail(&wkCopy, lines, defaultLines, ended || paneID == ""); txText != "" {
			return txText, "transcript", txLines, 0, "", nil
		}
		return "", "transcript", 0, http.StatusConflict, fmt.Sprintf("worker %s has no local transcript available (status=%s)", name, status), nil
	}
	if ended || paneID == "" {
		if status == workerStatusDone || status == workerStatusGone || (wkCopy.Ended && status == workerStatusIdle) {
			if fbText, fbLines := s.readWorkerTranscriptFallback(&wkCopy, lines, defaultLines); fbText != "" {
				return fbText, "transcript", fbLines, 0, "", nil
			}
		}
		return "", "", 0, http.StatusConflict, fmt.Sprintf("worker %s has no live terminal pane (status=%s)", name, status), nil
	}
	if s.herdr == nil {
		return "", "", 0, http.StatusServiceUnavailable, "herdr unavailable", nil
	}
	usedSrc = src
	if usedSrc == "" {
		if status == workerStatusWorking || status == workerStatusStarting {
			usedSrc = "visible"
		} else {
			usedSrc = "recent_unwrapped"
		}
	}
	usedLines = lines
	if usedLines < 0 {
		if usedSrc == "detection" {
			usedLines = 0
		} else {
			usedLines = defaultLines
		}
	}
	res, err := s.herdr.Read(ctx, paneID, usedSrc, "text", usedLines)
	if err != nil {
		return "", usedSrc, usedLines, http.StatusBadGateway, err.Error(), err
	}
	return res.Text, usedSrc, usedLines, 0, "", nil
}

func (s *Server) superShow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	owner := s.isOwnerInteraction(r)
	if strings.HasPrefix(strings.TrimPrefix(strings.TrimSpace(id), "#"), approvalTokenPrefix) && !owner {
		writeOwnerInteractionRequired(w)
		return
	}
	screenOnly := queryBoolTrue(q.Get("screen"))
	withScreen := queryBoolTrue(q.Get("with_screen"))

	ctxTurns := 0
	if rawCtx := strings.TrimSpace(q.Get("context")); rawCtx != "" {
		n, err := strconv.Atoi(rawCtx)
		if err != nil || n < 0 || n > maxShowContextTurns {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("context must be an integer between 0 and %d", maxShowContextTurns)})
			return
		}
		ctxTurns = n
	}
	sameTopic := queryBoolTrue(q.Get("same_topic"))
	if sameTopic && ctxTurns == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "same_topic requires context > 0"})
		return
	}
	if ctxTurns > 0 && (screenOnly || withScreen) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "context cannot be combined with screen or with_screen"})
		return
	}
	if ctxTurns > 0 {
		out, badReq, ok := s.sup.showEntryWithContext(id, ctxTurns, sameTopic, owner)
		if badReq != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": badReq})
			return
		}
		if !ok {
			http.Error(w, "nothing found for "+id+" (ids look like t12, e12, m12, a thread like chat:main, or a worker name)", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, out)
		return
	}

	if screenOnly {
		if !owner {
			writeOwnerInteractionRequired(w)
			return
		}
		s.superShowWorkerScreen(w, r, id)
		return
	}
	var screenSrc string
	screenLines := -1
	if withScreen {
		if !owner {
			writeOwnerInteractionRequired(w)
			return
		}
		var errMsg string
		screenSrc, screenLines, errMsg = parseShowScreenQuery(q)
		if errMsg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": errMsg})
			return
		}
	}
	foldTask := queryBoolTrue(q.Get("fold")) && !queryBoolTrue(q.Get("full")) && (withScreen || !strings.EqualFold(strings.TrimSpace(q.Get("source")), "full"))
	if out, ok := s.sup.showWithOptions(id, owner, foldTask); ok {
		if strings.HasPrefix(out, "thread ") {
			if older := threadHistory(s.sup.readDB(), id, 1<<62, 40); len(older) > 15 {
				out += fmt.Sprintf("  … %d older triggers in history (SQLite)\n", len(older)-15)
			}
		}
		if withScreen && strings.HasPrefix(out, "worker ") {
			text, usedSrc, usedLines, errStatus, errMsg, _ := s.readWorkerScreen(r.Context(), id, screenSrc, screenLines, defaultShowWithScreenLines)
			if errStatus == 0 {
				header := fmt.Sprintf("\nscreen (%s):\n", usedSrc)
				if usedLines > 0 {
					header = fmt.Sprintf("\nscreen (%s, %d lines):\n", usedSrc, usedLines)
				}
				out += header + text
				if text != "" && !strings.HasSuffix(text, "\n") {
					out += "\n"
				}
			} else if errStatus == http.StatusConflict {
				out += fmt.Sprintf("\nscreen: unavailable (%s)\n", errMsg)
			} else {
				out += fmt.Sprintf("\nscreen: error (%s)\n", errMsg)
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, out)
		return
	}
	http.Error(w, "nothing found for "+id+" (ids look like t12, e12, m12, apv_<token>, a thread like chat:main, or a worker name)", 404)
}

func (s *Server) superShowWorkerScreen(w http.ResponseWriter, r *http.Request, name string) {
	src, lines, errMsg := parseShowScreenQuery(r.URL.Query())
	if errMsg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errMsg})
		return
	}
	text, _, _, errStatus, errMsg, readErr := s.readWorkerScreen(r.Context(), name, src, lines, defaultShowScreenLines)
	if readErr != nil {
		fail(w, readErr)
		return
	}
	if errStatus != 0 {
		writeJSON(w, errStatus, map[string]any{"error": errMsg})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		io.WriteString(w, "\n")
	}
}

// superWorker returns the full, unslimmed detail for one worker (including full
// last_report, last_error, task, and session) plus its archived history entry
// when present. /api/super stays slimmed to 240-rune summaries for list views.
func (s *Server) superWorker(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing worker name"})
		return
	}
	sp := s.sup
	sp.mu.Lock()
	wk := sp.st.Workers[name]
	if wk == nil {
		sp.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown worker"})
		return
	}
	cp := cloneWorkerForDisplay(wk, sp.workerDisplayStatusLocked(wk, "", sp.now()))
	cp.TaskClipped = false
	cp.LastReportClipped = false
	cp.LastErrorClipped = false
	cp.NoteClipped = false
	sp.mu.Unlock()

	ended := s.findEndedForWorker(cp)
	if cp.Session == "" && ended != nil && ended.Session != "" {
		cp.Session = ended.Session
	}
	resp := map[string]any{"worker": cp}
	if ended != nil {
		resp["history"] = ended
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) superList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	activeOnly := queryBoolTrue(q.Get("active"))
	includeAll := queryBoolTrue(q.Get("all"))
	if activeOnly && includeAll {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "active and all are mutually exclusive"})
		return
	}
	limit := 0
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "limit must be a positive integer"})
			return
		}
		limit = n
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, s.sup.listWithOptions(listOpts{activeOnly: activeOnly, includeAll: includeAll, limit: limit}))
}

func (s *Server) superTriggers(w http.ResponseWriter, r *http.Request) {
	const recentLimit = 120
	const pageLimit = 2 * recentLimit
	queuedOnly := queryBoolTrue(r.URL.Query().Get("queued"))
	var before int64
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		before = idNum(cursor)
		if before <= 0 || cursor != "t"+strconv.FormatInt(before, 10) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid trigger cursor"})
			return
		}
	}
	owner := s.isOwnerInteraction(r)
	sp := s.sup
	sp.mu.Lock()
	ts := sp.st.Triggers
	cutoff := max(0, len(ts)-recentLimit)
	end := len(ts)
	if before != 0 {
		// Ingestion and restart recovery keep trigger IDs in ascending order.
		end = sort.Search(len(ts), func(i int) bool { return idNum(ts[i].ID) >= before })
	}
	out := make([]*Trigger, 0, min(end, pageLimit))
	var nextBefore string
	for i := end - 1; i >= 0; i-- {
		t := ts[i]
		if t == nil || (queuedOnly && (t.Status != "queued" || sp.isQuarantinedTriggerLocked(t))) {
			continue
		}
		// Keep recent history plus every queued trigger. Only the feed page is capped.
		if i < cutoff && t.Status != "queued" {
			continue
		}
		if len(out) == pageLimit {
			nextBefore = out[len(out)-1].ID
			break
		}
		cp := *t
		if !owner {
			cp.ApprovalToken = ""
		}
		cp.Targets = slices.Clone(t.Targets)
		cp.Text = clip(cp.Text, 600)
		// Keep summaries internal so the inbox's text preview stays bounded.
		if _, hasSummary := cp.Meta[triggerMetaSummary]; hasSummary {
			cp.Meta = cloneStringMap(cp.Meta)
			delete(cp.Meta, triggerMetaSummary)
		}
		out = append(out, &cp)
	}
	includeThreads := before == 0 && !queuedOnly
	ths := []*Thread{}
	if includeThreads {
		for _, th := range sp.st.Threads {
			cp := *th
			cp.Subscribers = slices.Clone(th.Subscribers)
			cp.Triggers = slices.Clone(th.Triggers)
			ths = append(ths, &cp)
		}
	}
	resp := map[string]any{"triggers": out}
	if queuedOnly {
		resp["queue_timeouts"] = sp.queueTimeoutsLocked(false)
	}
	sp.mu.Unlock()
	if nextBefore != "" {
		resp["next_before"] = nextBefore
	}
	if includeThreads {
		sort.Slice(ths, func(i, j int) bool { return ths[i].LastAt.After(ths[j].LastAt) })
		resp["threads"] = ths[:min(len(ths), 40)]
	}
	if includeThreads && sp.peers != nil {
		if peers, err := sp.peers.ListPeers(); err == nil && len(peers) > 0 {
			names := make(map[string]string, len(peers))
			for _, p := range peers {
				if id := strings.TrimSpace(p.ID); id != "" {
					if name := strings.TrimSpace(p.Name); name != "" {
						names[id] = name
					}
				}
			}
			if len(names) > 0 {
				resp["peer_names"] = names
			}
		}
	}
	w.Header().Add("Vary", "Authorization")
	w.Header().Add("Vary", "Cookie")
	writeJSONETag(w, r, resp)
}
