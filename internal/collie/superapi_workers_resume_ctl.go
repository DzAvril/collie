package collie

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func resumeWorkerSpawnParams(old *Worker, reqThread string) (thread, model, effort, by string, sub bool) {
	thread = orStr(strings.TrimSpace(reqThread), old.Thread)
	if thread == "" {
		thread = mainThread
	}
	model, effort = old.Model, old.Effort
	if model == "" && effort == "" && old.Run != nil {
		model, effort = old.Run[0], old.Run[1]
	}
	by = normalizeWorkerCreatedBy(old.CreatedBy)
	if by == "" {
		by = routerName
	}
	sub = thread != mainThread
	return thread, model, effort, by, sub
}

func (sp *Super) stopWorkerSendResumes() {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	sp.workerSendResumeClosed = true
	sp.mu.Unlock()
	sp.workerSendResumeWG.Wait()
}

func (sp *Super) resumeHibernatedWorkerForPendingTriggers(old *Worker, task, reqThread string, subs []string, hibernatedAt time.Time) {
	defer sp.workerSendResumeWG.Done()
	var releaseOnce sync.Once
	releaseResuming := func(resumeErr error) (shouldArchive bool) {
		releaseOnce.Do(func() {
			sp.mu.Lock()
			delete(sp.workerSendResuming, old.Name)
			if resumeErr != nil {
				cur := sp.st.Workers[old.Name]
				if strings.TrimSpace(old.Session) != "" && (cur == nil || (cur.Ended && !cur.Stopped)) {
					shouldArchive = true
				}
				sp.notifyPendingSendResumeFailureLocked(old, resumeErr)
			}
			sp.changedLocked()
			sp.mu.Unlock()
		})
		return shouldArchive
	}
	defer func() { releaseResuming(nil) }()

	sp.mu.Lock()
	hook := sp.workerSendResumeHook
	sp.mu.Unlock()
	if hook != nil {
		hook(old.Name)
	}

	thread, model, effort, by, sub := resumeWorkerSpawnParams(old, reqThread)
	if strings.TrimSpace(task) == "" {
		task = firstNonEmpty(strings.TrimSpace(old.Task), "continue")
	}
	_, _, err := sp.spawnWithOptions(
		old.Kind, old.Cwd, task, thread, old.Name, old.Label, by, old.Machine,
		model, effort, sub, strings.TrimSpace(old.Session), old.OriginEntry, cleanTopic(old.Topic),
		spawnOpts{
			oneShot:            old.OneShot,
			noTurnEndWake:      old.NoTurnEndWake,
			requireEndedResume: true,
			expectedEndedGen:   old.generation,
			skipBrief:          true,
		},
	)
	shouldArchive := releaseResuming(err)
	if err != nil {
		if shouldArchive {
			sp.archiveWorkerSession(old, subs, "hibernated", hibernatedAt)
		}
		if !errors.Is(err, errWorkerResumeConflict) {
			log.Printf("worker %s: auto-resume for pending triggers failed: %v", old.Name, err)
		}
	}
}

func (s *Server) superSendResumeHibernated(w http.ResponseWriter, old *Worker, session, text, reqThread string) {
	sp := s.sup
	var releaseOnce sync.Once
	releaseResuming := func(resumeErr error) {
		releaseOnce.Do(func() {
			sp.mu.Lock()
			delete(sp.workerSendResuming, old.Name)
			if resumeErr != nil {
				sp.notifyPendingSendResumeFailureLocked(old, resumeErr)
			}
			sp.changedLocked()
			sp.mu.Unlock()
		})
	}
	defer func() { releaseResuming(nil) }()

	sp.mu.Lock()
	hook := sp.workerSendResumeHook
	sp.mu.Unlock()
	if hook != nil {
		hook(old.Name)
	}

	thread, model, effort, by, sub := resumeWorkerSpawnParams(old, reqThread)
	wk, started, err := sp.spawnWithOptions(
		old.Kind, old.Cwd, text, thread, old.Name, old.Label, by, old.Machine,
		model, effort, sub, session, old.OriginEntry, cleanTopic(old.Topic),
		spawnOpts{oneShot: old.OneShot, noTurnEndWake: old.NoTurnEndWake, requireEndedResume: true, expectedEndedGen: old.generation},
	)
	releaseResuming(err)
	if err != nil {
		if errors.Is(err, errWorkerResumeConflict) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "worker changed, retry send"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	status := "starting"
	select {
	case err := <-started:
		if err != nil {
			var he *HerdrError
			if errors.As(err, &he) && he.Code == "agent_name_taken" {
				res := map[string]any{
					"error": "worker " + wk.Name + " failed to resume: " + err.Error(),
					"code":  he.Code,
				}
				if cands := parseNameTakenCandidates(he.Message, wk.Machine); len(cands) > 0 {
					res["candidates"] = cands
				}
				writeJSON(w, http.StatusConflict, res)
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "worker " + wk.Name + " failed to resume: " + err.Error()})
			return
		}
		status = "started"
	case <-time.After(8 * time.Second):
	}
	var trigID string
	sp.mu.Lock()
	for i := len(sp.st.Triggers) - 1; i >= 0; i-- {
		t := sp.st.Triggers[i]
		if t != nil && t.Meta[triggerMetaKind] == workerTriggerBrief && workerIDMatches(wk, t.Meta[triggerMetaWorkerID]) {
			trigID = t.ID
			break
		}
	}
	wkMachine := wk.Machine
	sp.mu.Unlock()
	if wkMachine == "" {
		wkMachine = "hub"
	}
	res := map[string]any{
		"worker":        wk.Name,
		"kind":          wk.Kind,
		"machine":       wkMachine,
		"thread":        wk.Thread,
		"worker_status": status,
		"status":        "resumed",
		"resumed":       true,
		"session":       session,
		"queued":        1,
	}
	if trigID != "" {
		res["trigger"] = trigID
	}
	writeJSON(w, http.StatusAccepted, res)
}

func (sp *Super) workerSendBusySnapshotLocked(w *Worker, live liveAgent, probeFailed bool, now time.Time) (status string, queued int, seconds int64) {
	name, prompt := w.Name, sp.workerPromptAt[w.Name]
	inFlight := !prompt.IsZero()
	for _, t := range sp.st.Triggers {
		if t != nil && t.Status == "queued" && slices.Contains(t.Targets, name) && !sp.isQuarantinedTriggerLocked(t) {
			queued++
			inFlight = inFlight || sp.workerQueueDelivering[queueTarget{t, name}] > 0
		}
	}
	status = firstNonEmpty(sp.workerDisplayStatusLocked(w, live.Status, now).status, workerStatusUnknown)
	idle := status == workerStatusIdle || status == workerStatusDone
	var since time.Time
	switch {
	case sp.workerStopLocked(w) != nil:
		return "stopping", queued, 0
	case w.Hibernating:
		return "hibernating", queued, 0
	case live.LaunchPending || status == workerStatusStarting || sp.isWorkerSpawningLocked(w):
		status, since = workerStatusStarting, w.CreatedAt
	case status == workerStatusWorking || (idle && inFlight):
		status, since = workerStatusWorking, prompt
		if w.Status == workerStatusWorking {
			since = sp.workerTurnAt[name]
		}
	case status == workerStatusBlocked:
		since = sp.workerBlockedAt[name]
	case idle && live.Status != "" && live.Status != workerStatusIdle && live.Status != workerStatusDone:
		status = live.Status
	case idle && probeFailed:
		status = workerStatusUnknown
	}
	if !since.IsZero() {
		seconds = max(0, int64(now.Sub(since)/time.Second))
	}
	return status, queued, seconds
}

func (s *Server) superQueueCancel(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if !decode(w, r, &body) {
		return
	}
	id := strings.TrimPrefix(strings.TrimSpace(body.ID), "#")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "trigger ID is required"})
		return
	}
	sp := s.sup
	sp.mu.Lock()
	t := sp.st.trigger(id)
	code, result := http.StatusOK, map[string]any{"ok": true, "trigger": id}
	switch {
	case t == nil || sp.isQuarantinedTriggerLocked(t):
		code, result = http.StatusNotFound, map[string]any{"error": "trigger not found"}
	case t.Status != "queued" || t.Source == "chat" || len(t.Targets) == 0 ||
		slices.ContainsFunc(t.Targets, func(name string) bool {
			return name == routerName || sp.workerQueueDelivering[queueTarget{t, name}] != 0
		}):
		code, result = http.StatusConflict, map[string]any{"error": "only undelivered worker messages can be canceled"}
	default:
		for _, target := range t.Targets {
			delete(sp.queueTimedOut, queueTarget{t, target})
		}
		t.Targets = nil
		sp.ignoreWorkerTriggerLocked(t, timerRunStatusSkipped, "queued message canceled", sp.now())
	}
	sp.mu.Unlock()
	writeJSON(w, code, result)
}

func (s *Server) superReport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Worker string `json:"worker"`
		Pane   string `json:"pane"`
		Text   string `json:"text"`
		Done   bool   `json:"done"`
	}
	if !decode(w, r, &body) {
		return
	}
	name := body.Worker
	if name == "" && body.Pane != "" {
		// A worker on another computer reports through that computer's token.
		if _, d := s.identity(r); d != nil && d.Kind == "machine" {
			body.Pane = join(body.Pane, d.ID)
		}
	}
	if err := s.sup.reportWorkerWithOpts(name, body.Pane, strings.TrimSpace(body.Text), body.Done); err != nil {
		code := http.StatusNotFound
		if err == errWorkerReportUnknownPane {
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) superSubscribe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Worker string `json:"worker"`
		Thread string `json:"thread"`
		Off    bool   `json:"off"`
	}
	if !decode(w, r, &body) {
		return
	}
	sp := s.sup
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.st.Workers[body.Worker] == nil || body.Thread == "" {
		writeJSON(w, 400, map[string]any{"error": "worker and thread are required"})
		return
	}
	if body.Thread == mainThread && !body.Off {
		writeJSON(w, 400, map[string]any{"error": "chat:main always routes to the router"})
		return
	}
	th := sp.threadLocked(body.Thread)
	if body.Off {
		th.Subscribers = remove(th.Subscribers, body.Worker)
	} else if !contains(th.Subscribers, body.Worker) {
		th.Subscribers = append(th.Subscribers, body.Worker)
	}
	sp.changedLocked()
	writeJSON(w, 200, map[string]any{"thread": th.ID, "subscribers": th.Subscribers})
}

func uniqueNonEmptyStrings(list []string) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func (s *Server) superStop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Worker  string   `json:"worker"`
		Workers []string `json:"workers,omitempty"`
		Force   bool     `json:"force,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	var rawTargets []string
	if strings.TrimSpace(body.Worker) != "" {
		rawTargets = append(rawTargets, body.Worker)
	}
	rawTargets = append(rawTargets, body.Workers...)
	targets := uniqueNonEmptyStrings(rawTargets)
	if len(targets) <= 1 {
		target := ""
		if len(targets) == 1 {
			target = targets[0]
		}
		code, res := s.stopWorker(r.Context(), target, body.Force)
		writeJSON(w, code, res)
		return
	}

	type batchItem struct {
		Worker string         `json:"worker"`
		OK     bool           `json:"ok"`
		Status int            `json:"status"`
		Result map[string]any `json:"result,omitempty"`
		Error  string         `json:"error,omitempty"`
	}
	results := make([]batchItem, len(targets))
	sem := make(chan struct{}, min(len(targets), 8))
	var wg sync.WaitGroup
	for i, name := range targets {
		wg.Add(1)
		go func(idx int, workerName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			code, res := s.stopWorker(r.Context(), workerName, body.Force)
			item := batchItem{
				Worker: workerName,
				OK:     code >= 200 && code < 300,
				Status: code,
			}
			if item.OK {
				item.Result = res
			} else if errMsg, _ := res["error"].(string); errMsg != "" {
				item.Error = errMsg
			} else {
				item.Error = fmt.Sprintf("HTTP %d", code)
			}
			results[idx] = item
		}(i, name)
	}
	wg.Wait()

	var stopped, failed []string
	firstErrCode := 0
	for _, item := range results {
		if item.OK {
			stopped = append(stopped, item.Worker)
		} else {
			failed = append(failed, item.Worker)
			if firstErrCode == 0 {
				firstErrCode = item.Status
			}
		}
	}
	respCode := http.StatusOK
	if len(failed) == len(results) && firstErrCode >= 400 {
		respCode = firstErrCode
	} else if len(failed) > 0 {
		respCode = http.StatusMultiStatus
	}
	writeJSON(w, respCode, map[string]any{
		"ok":      len(failed) == 0,
		"stopped": stopped,
		"failed":  failed,
		"results": results,
	})
}

// superAnswer: the router answers a dialog a worker is stuck on, by choice
// number, label words or "esc". Optional session_id, pane_id, and dialog_id
// bind the approval strictly to the worker's current session and exact prompt,
// rejecting cross-session answers, stale dialogs, and duplicate replays.
func (s *Server) superAnswer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Worker    string `json:"worker"`
		Choice    string `json:"choice"`
		SessionID string `json:"session_id,omitempty"`
		PaneID    string `json:"pane_id,omitempty"`
		DialogID  string `json:"dialog_id,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	sp := s.sup
	sp.mu.Lock()
	wk := sp.st.Workers[body.Worker]
	var ref workerRef
	var wkSession string
	valid := wk != nil && !wk.Ended && !wk.Stopped && !wk.Hibernating && wk.PaneID != ""
	if valid {
		ref = sp.workerRefLocked(wk)
		wkSession = strings.TrimSpace(wk.Session)
	}
	sp.mu.Unlock()
	if !valid {
		writeJSON(w, 404, map[string]any{"error": "no running worker " + body.Worker})
		return
	}
	paneID := ref.paneID
	if wantPane := strings.TrimSpace(body.PaneID); wantPane != "" && wantPane != paneID {
		writeJSON(w, http.StatusConflict, map[string]any{
			"code":  "session_mismatch",
			"error": fmt.Sprintf("worker %s pane changed (%s != %s); refusing cross-session approval", body.Worker, paneID, wantPane),
		})
		return
	}
	liveSession := firstNonEmpty(wkSession, s.paneCurrentSessionID(r.Context(), paneID))
	if wantSess := strings.TrimSpace(body.SessionID); wantSess != "" && wantSess != liveSession {
		writeJSON(w, http.StatusConflict, map[string]any{
			"code":  "session_mismatch",
			"error": fmt.Sprintf("worker %s session mismatch; refusing cross-session approval", body.Worker),
		})
		return
	}
	label := "Esc"
	dialogID := strings.TrimSpace(body.DialogID)
	var err error
	var rollbackDialog func()
	if strings.EqualFold(strings.TrimSpace(body.Choice), "esc") {
		if dialogID != "" {
			var rerr error
			rollbackDialog, rerr = sp.reserveAnsweredDialog(paneID, dialogID)
			if rerr != nil {
				writeApprovalError(w, rerr)
				return
			}
		}
		// Always allow escaping non-standard submenus/banners (e.g. Codex hooks
		// detail tables or startup overlays) even when screenAsks() is false.
		err = s.herdr.Call(r.Context(), "pane.send_keys", map[string]any{"pane_id": paneID, "keys": []string{"esc"}}, nil)
	} else {
		rr, readErr := s.herdr.Read(r.Context(), paneID, "detection", "text", 0)
		if readErr != nil {
			fail(w, readErr)
			return
		}
		if !screenAsks(rr.Text) {
			msg := body.Worker + " isn't showing a dialog now"
			if hasActiveCodexQuestion(rr.Text) {
				msg = body.Worker + " has a collapsed queued question without expanded options (press shift+← in the pane to expand it before answering)"
			}
			writeJSON(w, 409, map[string]any{"code": "dialog_mismatch", "error": msg})
			return
		}
		a := parseApproval(rr.Text)
		liveDialogID := approvalDialogID(paneID, liveSession, a)
		if dialogID != "" && dialogID != liveDialogID {
			writeJSON(w, http.StatusConflict, map[string]any{
				"code":  "dialog_mismatch",
				"error": "interactive approval dialog changed before answer; refusing stale approval",
			})
			return
		}
		c, ok := pickChoice(a, body.Choice)
		if !ok {
			var list []string
			for i, c := range a.Choices {
				list = append(list, fmt.Sprintf("%d. %s", i+1, c.Label))
			}
			writeJSON(w, 400, map[string]any{"error": "no single choice matches " + strconv.Quote(body.Choice), "choices": list})
			return
		}
		if !sp.activeWorkerRefCurrent(ref) {
			writeJSON(w, 409, map[string]any{"code": "session_mismatch", "error": "worker state changed before answer"})
			return
		}
		if dialogID != "" {
			var rerr error
			rollbackDialog, rerr = sp.reserveAnsweredDialog(paneID, dialogID)
			if rerr != nil {
				writeApprovalError(w, rerr)
				return
			}
		} else {
			dialogID = liveDialogID
		}
		label, err = strings.Join(strings.Fields(c.Label), " "), sp.choose(r.Context(), paneID, c)
	}
	if err != nil {
		if rollbackDialog != nil {
			rollbackDialog()
		}
		fail(w, err)
		return
	}
	sp.mu.Lock()
	if cur := sp.activeWorkerForRefLocked(ref); cur != nil {
		sp.noteAnsweredLocked(cur)
		sp.addEntryLocked("event", cur.Thread, "替 "+cur.Name+" 选了："+clip(label, 80), cur.Name, "info")
	}
	sp.mu.Unlock()
	resp := map[string]any{"ok": true, "picked": label}
	if liveSession != "" {
		resp["session_id"] = liveSession
	}
	if dialogID != "" {
		resp["dialog_id"] = dialogID
	}
	writeJSON(w, 200, resp)
}
