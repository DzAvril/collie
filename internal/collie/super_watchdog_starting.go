package collie

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (sp *Super) hasStartingRecoveryPending() bool {
	if sp == nil {
		return false
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.startingRecoveryPending
}

// recoverStartingWorkers reconciles DB-loaded workers stuck in "starting"
// across a Hub restart. For each non-ended, non-stopped starting worker whose
// machine answered, it locates the surviving herdr pane by PaneID, WorkspaceID,
// or workspace label (ws.Label == w.Name && machineOf(ws.ID) == w.Machine):
//   - Found: re-binds PaneID/WorkspaceID, calls agent.rename + herdr.Remember,
//     reads detection screen, and handles auth wall (fail), blocked/screenAsks
//     (workerSettled blocked=true), or adopts its live status.
//   - Not found: converges to failed/StartupFailed=true and notifies the Router.
func (sp *Super) recoverStartingWorkers(ctx context.Context) {
	sp.recoverStartingWorkersBatch(ctx, 0)
}

func (sp *Super) recoverStartingWorkersBatch(ctx context.Context, limit int) {
	if sp == nil || sp.s == nil || sp.s.herdr == nil || sp.st == nil {
		return
	}
	sp.mu.Lock()
	var candidates []workerRef
	claimedPane := map[string]string{}
	claimedWS := map[string]string{}
	for _, w := range sp.st.Workers {
		if w == nil || w.Ended || w.Stopped || sp.isQuarantinedWorkerLocked(w) {
			continue
		}
		if w.PaneID != "" {
			claimedPane[w.PaneID] = w.Name
		}
		if w.WorkspaceID != "" {
			claimedWS[w.WorkspaceID] = w.Name
		}
		if w.Status == "starting" && !sp.isWorkerSpawningLocked(w) {
			candidates = append(candidates, sp.workerRefLocked(w))
		}
	}
	if len(candidates) == 0 {
		sp.startingRecoveryPending = false
		sp.mu.Unlock()
		return
	}
	sp.mu.Unlock()

	qctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Share the discovery snapshot across the batch but reserve time for the
	// per-worker checks even if a remote machine does not answer.
	listCtx, cancelList := context.WithTimeout(qctx, workerRecoveryListBudget)
	agents, answered, agentsErr := sp.s.herdr.listAgents(listCtx, false, false)
	cancelList()
	if agentsErr != nil {
		sp.mu.Lock()
		sp.startingRecoveryPending = true
		sp.mu.Unlock()
		return
	}
	listCtx, cancelList = context.WithTimeout(qctx, workerRecoveryListBudget)
	var wss []Workspace
	workspacesAnswered, wsErr := sp.s.herdr.listTickResources(listCtx, "workspace.list", &struct {
		Workspaces *[]Workspace `json:"workspaces"`
	}{&wss})
	cancelList()
	listCtx, cancelList = context.WithTimeout(qctx, workerRecoveryListBudget)
	var panes []Pane
	panesAnswered, paneErr := sp.s.herdr.listTickResources(listCtx, "pane.list", &struct {
		Panes *[]Pane `json:"panes"`
	}{&panes})
	cancelList()
	if wsErr != nil && paneErr != nil {
		sp.mu.Lock()
		sp.startingRecoveryPending = true
		sp.mu.Unlock()
		return
	}

	agentByPane := make(map[string]Agent, len(agents))
	agentByNameMachine := make(map[string]Agent, len(agents))
	agentsByWS := make(map[string][]Agent, len(agents))
	for _, a := range agents {
		if a.PaneID != "" {
			agentByPane[a.PaneID] = a
		}
		if a.WorkspaceID != "" {
			agentsByWS[a.WorkspaceID] = append(agentsByWS[a.WorkspaceID], a)
		}
		if a.Name != nil && *a.Name != "" {
			agentByNameMachine[*a.Name+"\x00"+machineOf(a.PaneID)] = a
		}
	}
	paneByID := make(map[string]Pane, len(panes))
	panesByWS := make(map[string][]Pane, len(panes))
	for _, p := range panes {
		if p.ID != "" {
			paneByID[p.ID] = p
		}
		if p.WorkspaceID != "" {
			panesByWS[p.WorkspaceID] = append(panesByWS[p.WorkspaceID], p)
		}
	}

	now := sp.now()
	unanswered := false
	anyChanged := false
	deadline, _ := qctx.Deadline()
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].name < candidates[j].name })
	start := sort.Search(len(candidates), func(i int) bool { return candidates[i].name > sp.startingRecoveryCursor })
	for i := range candidates {
		if limit > 0 && (i >= limit || (i > 0 && time.Until(deadline) < workerProbeBudget)) {
			unanswered = true
			sp.recordWorkerProbeYield()
			break
		}
		if probeExpired(qctx) {
			unanswered = true
			if limit > 0 && qctx.Err() == context.DeadlineExceeded {
				sp.recordWorkerProbeYield()
			}
			break
		}
		ref := candidates[(start+i)%len(candidates)]
		sp.startingRecoveryCursor = ref.name
		wName, wPane, wWS := ref.name, ref.paneID, ref.workspaceID
		wMachine := firstNonEmpty(ref.machine, machineOf(wPane))

		if !answered[wMachine] {
			unanswered = true
			continue
		}

		var foundPane, foundWS string
		var foundAgent *Agent
		var foundPaneObj *Pane

		// 1. Direct PaneID lookup.
		if wPane != "" {
			if ag, ok := agentByPane[wPane]; ok {
				cp := ag
				foundAgent = &cp
				foundPane = wPane
				foundWS = firstNonEmpty(ag.WorkspaceID, wWS)
			}
			if p, ok := paneByID[wPane]; ok {
				cp := p
				foundPaneObj = &cp
				foundPane = wPane
				foundWS = firstNonEmpty(foundWS, p.WorkspaceID, wWS)
			}
		}

		// 2. Direct WorkspaceID lookup.
		if foundPane == "" && wWS != "" {
			for _, p := range panesByWS[wWS] {
				if owner := claimedPane[p.ID]; owner != "" && owner != wName {
					continue
				}
				cp := p
				foundPaneObj = &cp
				foundPane = p.ID
				foundWS = wWS
				if ag, ok := agentByPane[p.ID]; ok {
					acp := ag
					foundAgent = &acp
				}
				break
			}
		}

		// 3. Fallback workspace lookup by label + machine (never stealing another active worker's ws).
		var emptyMatchedWS string
		if foundPane == "" && !isHubSystemName(wName) {
			for _, ws := range wss {
				if ws.ID == "" || ws.Label != wName || machineOf(ws.ID) != wMachine {
					continue
				}
				if owner := claimedWS[ws.ID]; owner != "" && owner != wName {
					continue
				}
				ownedByOther := false
				for _, ag := range agentsByWS[ws.ID] {
					if ag.Name != nil && *ag.Name != "" && !herdrNameMatches(*ag.Name, wName) {
						ownedByOther = true
						break
					}
					if owner := claimedPane[ag.PaneID]; owner != "" && owner != wName {
						ownedByOther = true
						break
					}
				}
				if ownedByOther {
					continue
				}
				for _, p := range panesByWS[ws.ID] {
					if owner := claimedPane[p.ID]; owner != "" && owner != wName {
						ownedByOther = true
						break
					}
				}
				if ownedByOther {
					continue
				}
				if ps := panesByWS[ws.ID]; len(ps) > 0 {
					cp := ps[0]
					foundPaneObj = &cp
					foundPane = cp.ID
					foundWS = ws.ID
					if ag, ok := agentByPane[cp.ID]; ok {
						acp := ag
						foundAgent = &acp
					}
					break
				}
				if as := agentsByWS[ws.ID]; len(as) > 0 {
					acp := as[0]
					foundAgent = &acp
					foundPane = acp.PaneID
					foundWS = ws.ID
					break
				}
				if emptyMatchedWS == "" {
					emptyMatchedWS = ws.ID
				}
			}
		}

		// 4. Fallback live agent lookup by name + machine (matching both
		// canonical 64-char names and folded 32-char Herdr aliases).
		if foundPane == "" {
			ag, ok := agentByNameMachine[wName+"\x00"+wMachine]
			if !ok {
				if folded := herdrAgentName(wName); folded != wName {
					ag, ok = agentByNameMachine[folded+"\x00"+wMachine]
				}
			}
			if ok && ag.PaneID != "" {
				if (claimedPane[ag.PaneID] == "" || claimedPane[ag.PaneID] == wName) &&
					(ag.WorkspaceID == "" || claimedWS[ag.WorkspaceID] == "" || claimedWS[ag.WorkspaceID] == wName) {
					acp := ag
					foundAgent = &acp
					foundPane = ag.PaneID
					foundWS = firstNonEmpty(ag.WorkspaceID, wWS)
					if p, ok := paneByID[foundPane]; ok {
						cp := p
						foundPaneObj = &cp
					}
				}
			}
		}

		if foundPane == "" {
			if !panesAnswered[wMachine] || !workspacesAnswered[wMachine] {
				unanswered = true
				continue
			}
			if emptyMatchedWS != "" && sp.workerRefCurrent(ref) {
				closeCtx, closeCancel := context.WithTimeout(qctx, 5*time.Second)
				_ = sp.s.herdr.Call(closeCtx, "workspace.close", map[string]any{"workspace_id": emptyMatchedWS}, nil)
				closeCancel()
			}
			if probeExpired(qctx) {
				unanswered = true
				break
			}
			sp.failStartingWorker(ref, "worker pane was lost across hub restart during startup", "", false, now)
			anyChanged = true
			continue
		}

		claimedPane[foundPane] = wName
		if foundWS != "" {
			claimedWS[foundWS] = wName
		}

		sp.mu.Lock()
		w := sp.startingWorkerLocked(ref)
		if w == nil || sp.isWorkerSpawningLocked(w) {
			sp.mu.Unlock()
			continue
		}
		session := ""
		if foundAgent != nil && foundAgent.Session != nil && w.Session == "" {
			if sid := sessionID(foundAgent.Session.Kind, foundAgent.Session.Value); sid != "" &&
				!sp.sessionOwnedByOtherWorkerLocked(wMachine, w.Kind, sid, wName) {
				session = sid
			}
		}
		sp.bindWorkerLocked(w, foundPane, foundWS, session)
		obs := sp.observeWorkerLocked(w)
		sp.changedLocked()
		sp.mu.Unlock()
		anyChanged = true

		if !sp.workerObservationCurrent(obs) {
			continue
		}
		_ = sp.s.herdr.Call(qctx, "agent.rename", map[string]any{"target": foundPane, "name": herdrAgentName(wName)}, nil)
		sp.rememberActiveWorkerPane(obs.workerRef)

		rr, rerr := sp.s.herdr.Read(qctx, foundPane, "detection", "text", 0)
		if probeExpired(qctx) {
			unanswered = true
			if limit > 0 && qctx.Err() == context.DeadlineExceeded {
				sp.recordWorkerProbeYield()
			}
			break
		}
		if rerr == nil {
			sampleAt := sp.now()
			if matched, confirmed := sp.handleWorkerScreenAuthWall(obs, foundPane, rr.Text, sampleAt); matched {
				if !confirmed {
					unanswered = true
				}
				continue
			}
			if sp.handleWorkerQuotaDialog(qctx, obs, foundPane, rr.Text, "init") {
				continue
			}
			if matched, confirmed := sp.handleWorkerScreenStartupQuota(obs, foundPane, rr.Text, sampleAt); matched {
				if !confirmed {
					unanswered = true
				}
				continue
			}
		}

		liveKind, liveStatus := "", ""
		if foundAgent != nil {
			liveKind = deref(foundAgent.Agent)
			liveStatus = foundAgent.AgentStatus
		}
		if foundPaneObj != nil {
			if liveKind == "" {
				liveKind = deref(foundPaneObj.Agent)
			}
			if liveStatus == "" {
				liveStatus = foundPaneObj.AgentStatus
			}
		}
		if rerr == nil && isClaudeAgentKind(liveKind) && (liveStatus == "idle" || liveStatus == "done") && hasClaudeBackgroundShell(rr.Text) {
			liveStatus = "working"
		}

		if liveStatus == "blocked" || (rerr == nil && screenAsks(rr.Text)) {
			sp.mu.Lock()
			if w := sp.observedWorkerLocked(obs); sp.transitionWorkerLiveLocked(w, workerStatusBlocked, workerTransitionStartupRecoverBlock, "", now) {
				fin := tickFinishedWorker{worker: sp.observeWorkerLocked(w), blocked: true}
				sp.changedLocked()
				sp.mu.Unlock()
				sp.workerSettled(qctx, fin)
			} else {
				sp.mu.Unlock()
			}
			continue
		}

		sp.mu.Lock()
		if w := sp.observedWorkerLocked(obs); w != nil {
			if sp.workerSeenLive == nil {
				sp.workerSeenLive = map[string]bool{}
			}
			sp.workerSeenLive[wName] = true
			delete(sp.workerMissed, wName)
			if liveKind != "" {
				switch liveStatus {
				case workerStatusWorking:
					sp.transitionWorkerLiveLocked(w, workerStatusWorking, workerTransitionStartupRecoverWork, "", now)
				case workerStatusIdle, workerStatusDone:
					if sp.transitionWorkerLiveLocked(w, liveStatus, workerTransitionStartupRecoverReady, "", now) {
						if sp.workerReadyAt == nil {
							sp.workerReadyAt = map[string]time.Time{}
						}
						sp.workerReadyAt[wName] = now
					}
				}
			}
			sp.changedLocked()
		}
		sp.mu.Unlock()
	}

	sp.mu.Lock()
	sp.startingRecoveryPending = unanswered
	hasDB := sp.db != nil
	sp.mu.Unlock()
	if anyChanged && hasDB {
		sp.flush()
	}
}

func (sp *Super) startingWorkerLocked(ref workerRef) *Worker {
	w := sp.activeWorkerForRefLocked(ref)
	if w == nil || w.Status != workerStatusStarting {
		return nil
	}
	return w
}

func (sp *Super) failStartingWorker(ref workerRef, reason, screenTail string, closeWS bool, now time.Time) {
	sp.mu.Lock()
	w := sp.startingWorkerLocked(ref)
	if w == nil {
		sp.mu.Unlock()
		return
	}
	name, paneID, wsID, kind := w.Name, w.PaneID, w.WorkspaceID, w.Kind
	errMsg := strings.TrimSpace(reason)
	if why := deathReason(screenTail); why != "" {
		errMsg = why
	}
	if !sp.endWorkerLocked(w, workerTransitionStartupFailed, paneID, wsID, w.WorkspaceHistory, errMsg, now) {
		sp.mu.Unlock()
		return
	}
	for _, tr := range sp.st.Triggers {
		if tr != nil && tr.Status == "queued" && len(tr.Targets) == 1 && tr.Targets[0] == name {
			sp.ignoreWorkerTriggerLocked(tr, timerRunStatusFailed, "目标任务启动失败："+name, now)
		}
	}
	trigBody := fmt.Sprintf("worker %s failed to start (%s): %s", name, kind, reason)
	if tail := strings.TrimSpace(screenTail); tail != "" {
		trigBody = fmt.Sprintf("worker %s failed to start (%s): %s\nScreen:\n%s", name, kind, reason, tail)
	}
	sp.ingestWorkerTriggerLocked(w, workerTriggerStartFailure, trigBody, "启动失败："+errMsg)
	sp.changedLocked()
	sp.mu.Unlock()

	if sp.s == nil || sp.s.herdr == nil {
		return
	}
	if !sp.workerRefCurrent(ref) {
		return
	}
	if closeWS && wsID != "" {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		cerr := sp.s.herdr.Call(closeCtx, "workspace.close", map[string]any{"workspace_id": wsID}, nil)
		closeCancel()
		if cerr == nil || isHerdrNotFoundErr(cerr) {
			sp.forgetWorkerPaneName(ref)
			sp.mu.Lock()
			if sp.clearFailedWorkerBindingLocked(ref) {
				sp.changedLocked()
			}
			sp.mu.Unlock()
		}
	} else if !closeWS && paneID == "" {
		sp.forgetWorkerPaneName(ref)
	}
}

func (sp *Super) watchStartingWorkersAt(ctx context.Context, live map[string]liveAgent, now time.Time) {
	if sp == nil || sp.s == nil || sp.s.herdr == nil || sp.st == nil {
		return
	}
	sp.mu.Lock()
	var starting []workerRef
	for _, w := range sp.st.Workers {
		if w != nil && !w.Ended && !w.Stopped && w.Status == "starting" && !sp.isWorkerSlotWaitingLocked(w) && !sp.isQuarantinedWorkerLocked(w) {
			starting = append(starting, sp.workerRefLocked(w))
		}
	}
	sp.mu.Unlock()
	for _, ref := range starting {
		sp.checkStartingWorker(ctx, ref, live, now)
	}
}

// checkStartingWorker enforces soft (default 75s) and hard (default 3m) startup
// watchdog thresholds for workers stuck in "starting":
//   - Past soft threshold with no live pane → fail + notify Router.
//   - Past soft threshold with live pane → read detection screen:
//   - auth wall → failWorkerCLIAuthWall
//   - screenAsks / blocked dialog → escalate to "blocked" + workerSettled(..., blocked=true) (never blindly press keys)
//   - past hard threshold (3m) with no active agent → fail + close workspace + notify Router
//   - otherwise → emit a deduplicated startup watchdog warning with screen tail.
func (sp *Super) checkStartingWorker(ctx context.Context, ref workerRef, live map[string]liveAgent, now time.Time) {
	sp.checkStartingWorkerAt(ctx, ref, live, now, false)
}

func (sp *Super) checkStartingWorkerAt(ctx context.Context, ref workerRef, live map[string]liveAgent, now time.Time, useLiveClock bool) {
	if sp.s == nil || sp.s.herdr == nil {
		return
	}
	sp.mu.Lock()
	w := sp.startingWorkerLocked(ref)
	if w == nil || sp.isWorkerSlotWaitingLocked(w) {
		sp.mu.Unlock()
		return
	}
	soft := sp.startupSoftTimeout()
	hard := sp.startupHardTimeout()
	if hard < soft {
		hard = soft
	}
	createdAt := w.CreatedAt
	if acq := sp.workerSlotAcquiredAt[w.Name]; !acq.IsZero() && acq.After(createdAt) {
		createdAt = acq
	}
	if createdAt.IsZero() || now.Sub(createdAt) < soft {
		sp.mu.Unlock()
		return
	}
	name := w.Name
	paneID := w.PaneID
	wsID := w.WorkspaceID
	wMachine := workerMachineID(w)
	spawning := sp.isWorkerSpawningLocked(w)
	bin := sp.cliBin()
	otherActiveWS := map[string]bool{}
	otherActivePane := map[string]bool{}
	for _, ow := range sp.st.Workers {
		if ow == nil || ow.Name == name || ow.Ended || ow.Stopped {
			continue
		}
		if ow.WorkspaceID != "" {
			otherActiveWS[ow.WorkspaceID] = true
		}
		if ow.PaneID != "" {
			otherActivePane[ow.PaneID] = true
		}
	}
	sp.mu.Unlock()

	var liveAg liveAgent
	var hasLiveAgent, paneExists, herdrReachable bool
	if live != nil {
		if a, ok := live[name]; ok && a.Pane != "" && (paneID == "" || a.Pane == paneID) {
			paneID = a.Pane
			liveAg = a
			hasLiveAgent = a.Kind != ""
			paneExists = true
			herdrReachable = true
		}
	}
	if !paneExists || wsID == "" {
		if panes, perr := sp.s.herdr.PanesOnMachine(ctx, wMachine); perr == nil {
			herdrReachable = true
			for _, p := range panes {
				if (paneID != "" && p.ID == paneID) || (paneID == "" && wsID != "" && p.WorkspaceID == wsID && !otherActivePane[p.ID]) {
					paneID = p.ID
					if p.WorkspaceID != "" {
						wsID = p.WorkspaceID
					}
					paneExists = true
					if !hasLiveAgent && deref(p.Agent) != "" {
						hasLiveAgent = true
						liveAg = liveAgent{Name: name, Pane: p.ID, Status: p.AgentStatus, Kind: deref(p.Agent), TerminalTitle: deref(p.Title)}
					}
					break
				}
			}
			if !paneExists && !isHubSystemName(name) {
				if wss, werr := sp.s.herdr.workspacesOnMachine(ctx, wMachine); werr == nil {
					for _, ws := range wss {
						if ws.ID == "" || ws.Label != name || machineOf(ws.ID) != wMachine || otherActiveWS[ws.ID] {
							continue
						}
						for _, p := range panes {
							if p.WorkspaceID == ws.ID && !otherActivePane[p.ID] {
								paneID = p.ID
								wsID = ws.ID
								paneExists = true
								if deref(p.Agent) != "" {
									hasLiveAgent = true
									liveAg = liveAgent{Name: name, Pane: p.ID, Status: p.AgentStatus, Kind: deref(p.Agent), TerminalTitle: deref(p.Title)}
								}
								break
							}
						}
						if paneExists {
							break
						}
					}
				}
			}
		}
	}

	var rr ReadResult
	var haveScreen bool
	sampleAt := now
	if paneID != "" && (paneExists || !herdrReachable) {
		var rerr error
		rr, rerr = sp.s.herdr.Read(ctx, paneID, "detection", "text", 0)
		if rerr == nil {
			haveScreen = true
			paneExists = true
			herdrReachable = true
			if useLiveClock {
				sampleAt = sp.now()
			}
		} else if isHerdrNotFoundErr(rerr) {
			paneExists = false
			herdrReachable = true
		}
	}
	if !herdrReachable || probeExpired(ctx) {
		return
	}

	if !paneExists {
		sp.failStartingWorker(ref, fmt.Sprintf("no live pane found after %s in starting state", now.Sub(createdAt).Round(time.Second)), "", false, now)
		return
	}

	sp.mu.Lock()
	w = sp.startingWorkerLocked(ref)
	if w == nil {
		sp.mu.Unlock()
		return
	}
	if (w.PaneID == "" && paneID != "") || (w.WorkspaceID == "" && wsID != "") {
		sp.bindWorkerLocked(w, firstNonEmpty(w.PaneID, paneID), firstNonEmpty(w.WorkspaceID, wsID), "")
		sp.changedLocked()
	}
	obs := sp.observeWorkerLocked(w)
	sp.mu.Unlock()
	sp.rememberActiveWorkerPane(obs.workerRef)

	if haveScreen {
		if matched, _ := sp.handleWorkerScreenAuthWall(obs, paneID, rr.Text, sampleAt); matched {
			return
		}
		if sp.handleWorkerQuotaDialog(ctx, obs, paneID, rr.Text, "init") {
			return
		}
		if matched, _ := sp.handleWorkerScreenStartupQuota(obs, paneID, rr.Text, sampleAt); matched {
			return
		}
	}

	if liveAg.Status == "blocked" || (haveScreen && screenAsks(rr.Text)) {
		sp.mu.Lock()
		w := sp.observedWorkerLocked(obs)
		if w == nil {
			sp.mu.Unlock()
			return
		}
		sp.bindWorkerLocked(w, paneID, wsID, "")
		if !sp.transitionWorkerLiveLocked(w, workerStatusBlocked, workerTransitionStartupWatchdogBlock, "", now) {
			sp.mu.Unlock()
			return
		}
		fin := tickFinishedWorker{worker: sp.observeWorkerLocked(w), blocked: true}
		sp.changedLocked()
		sp.mu.Unlock()
		sp.workerSettled(ctx, fin)
		return
	}

	if now.Sub(createdAt) >= hard {
		activeWorking := hasLiveAgent && (liveAg.Status == "working" || (haveScreen && screenLooksActivelyWorking(rr.Text)))
		readyIdle := hasLiveAgent && (liveAg.Status == "idle" || liveAg.Status == "done")
		if !activeWorking && !readyIdle {
			tail := ""
			if haveScreen {
				tail = tailLines(rr.Text, 12)
			}
			sp.failStartingWorker(obs.workerRef, fmt.Sprintf("startup timed out after %s with no active agent", now.Sub(createdAt).Round(time.Second)), tail, true, now)
			return
		}
		if !spawning {
			sp.mu.Lock()
			if w := sp.observedWorkerLocked(obs); w != nil {
				if activeWorking {
					sp.transitionWorkerLiveLocked(w, workerStatusWorking, workerTransitionStartupWatchdogWork, "", now)
				} else {
					sp.transitionWorkerLiveLocked(w, liveAg.Status, workerTransitionStartupWatchdogReady, "", now)
				}
				sp.changedLocked()
			}
			sp.mu.Unlock()
		}
		return
	}

	sp.mu.Lock()
	w = sp.observedWorkerLocked(obs)
	if w == nil {
		sp.mu.Unlock()
		return
	}
	if sp.workerStartupWarned != nil && !sp.workerStartupWarned[name].IsZero() {
		sp.mu.Unlock()
		return
	}
	if sp.workerStartupWarned == nil {
		sp.workerStartupWarned = map[string]time.Time{}
	}
	sp.workerStartupWarned[name] = now
	defer sp.mu.Unlock()

	tail := ""
	if haveScreen {
		tail = tailLines(rr.Text, 12)
	}
	secs := int(now.Sub(createdAt).Seconds())
	summary := fmt.Sprintf("worker %s stuck in 'starting' for %ds.", name, secs)
	msg := fmt.Sprintf("watchdog: %s Check `%s show %s`.", summary, bin, name)
	if tail != "" {
		msg += "\nLast lines on its screen:\n" + tail
	}
	sp.ingestLocked("system", w.Thread, "watchdog", msg, "", "", name, workerTriggerMeta(w, workerTriggerWatchdog, summary))
}
