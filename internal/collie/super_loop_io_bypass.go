package collie

import (
	"context"
	"log"
	"strings"
	"time"
)

// runWorkerTickIO executes Phase 3 of tick() outside Super.mu so worker session
// archiving, hibernation reconciliation, turn settlement, ack verification, and
// no-agent/startup liveness checks never hold the state mutex across file/herdr I/O.
func (sp *Super) runWorkerTickIO(ctx context.Context, live map[string]liveAgent, plan *tickPlan, now time.Time) {
	for _, ga := range plan.goneArchives {
		if sp.workerRefCurrent(ga.ref) {
			sp.archiveWorkerSession(&ga.wk, ga.subs, "gone", now)
		}
	}
	for _, r := range plan.reconcile {
		sp.reconcileHibernatingWorker(ctx, r, now)
	}
	for _, f := range plan.fin {
		sp.workerSettled(ctx, f)
	}
	for _, sc := range plan.staleWorkingChecks {
		sp.reconcileStaleWorkingWorker(ctx, sc, plan.paused, now)
	}
	for _, ck := range plan.pendingAcks {
		sp.verifyWorkerPendingAck(ctx, ck.worker, ck.ack, ck.a)
	}
	for _, nc := range plan.noAgentChecks {
		sp.handleNoAgentTimeout(ctx, nc.worker, nc.a, nc.since, now)
	}
	for _, sw := range plan.startingChecks {
		sp.checkStartingWorkerAt(ctx, sw, live, now, true)
	}
}

const workerStaleQuotaBgActiveConfirm = 6 * time.Second

// reconcileStaleWorkingWorker performs lock-free screen verification in Phase 3
// for an error/retrying worker whose herdr pane still reports "working".
func (sp *Super) reconcileStaleWorkingWorker(ctx context.Context, ck tickStaleWorkingCheck, paused bool, now time.Time) {
	if sp == nil || sp.s == nil || sp.s.herdr == nil || ck.a.Pane == "" {
		return
	}
	currentLocked := func() *Worker {
		w := sp.observedWorkerLocked(ck.worker)
		if w == nil || sp.workerRetryGen[w.Name] != ck.retryGen || sp.workerStaleWorking[w.Name] != ck.mark {
			return nil
		}
		return w
	}
	sp.mu.Lock()
	w := currentLocked()
	if w == nil {
		sp.mu.Unlock()
		return
	}
	snapshot := *cloneWorker(w)
	sp.mu.Unlock()
	res, err := sp.s.herdr.Read(ctx, ck.a.Pane, "detection", "text", 0)
	if err != nil {
		return
	}
	screen := res.Text
	hasBg := hasBackground(screen)
	if screenLooksActivelyWorking(screen) {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		cur := currentLocked()
		if cur == nil {
			return
		}
		// Debounce brief background-monitor wake pulses on an error(quota)
		// worker with active background tasks so a monitor -> 402 bounce
		// cannot flap error -> working -> error and spam router alerts.
		if cur.Status == workerStatusError && isQuotaExhaustedError(cur.LastError) && hasBg {
			mark := sp.workerStaleWorking[cur.Name]
			if mark.activeSince.IsZero() {
				mark.activeSince = now
				sp.workerStaleWorking[cur.Name] = mark
				return
			}
			if now.Sub(mark.activeSince) < workerStaleQuotaBgActiveConfirm {
				return
			}
		}
		if sp.transitionWorkerLiveLocked(cur, workerStatusWorking, workerTransitionStaleWorkingActive, "", now) {
			sp.changedLocked()
		}
		return
	}
	if ck.mark.bgDebounce && !hasBg {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		cur := currentLocked()
		if cur == nil {
			return
		}
		if sp.transitionWorkerLiveLocked(cur, workerStatusWorking, workerTransitionStaleWorkingActive, "", now) {
			sp.changedLocked()
		}
		return
	}
	if !ck.mark.activeSince.IsZero() {
		sp.mu.Lock()
		if cur := currentLocked(); cur != nil {
			mark := sp.workerStaleWorking[cur.Name]
			mark.activeSince = time.Time{}
			sp.workerStaleWorking[cur.Name] = mark
		}
		sp.mu.Unlock()
	}
	if ck.worker.status != "retrying" {
		return
	}
	retryAt := ck.sentAt
	if ck.mark.retriedAt.After(retryAt) {
		retryAt = ck.mark.retriedAt
	}
	if retryAt.IsZero() {
		if !ck.inFlight && !ck.hasTimer && !paused {
			sp.mu.Lock()
			defer sp.mu.Unlock()
			cur := currentLocked()
			if cur == nil || sp.st.Settings.Paused {
				return
			}
			if !sp.workerRetrySentAt[cur.Name].IsZero() || sp.workerRetryInFlight[cur.Name] || sp.workerRetryTimers[cur.Name] != nil {
				return
			}
			cls := classifyWorkerAPIError(cur.LastError)
			waits := sp.workerRetryWaitsFor(cls)
			if !cls.ContentBlocked && cur.RetryCount > 0 && cur.RetryCount <= len(waits) {
				sp.scheduleWorkerRetryLocked(cur.Name, waits[cur.RetryCount-1], cur.LastError)
			} else {
				sp.failWorkerAPIErrorLocked(cur, cur.LastError, "", cur.RetryCount)
			}
		}
		return
	}
	elapsed := now.Sub(retryAt)
	if elapsed < sp.fastSettleDelay() {
		return
	}
	screenHash := progressHash(screen)
	if screenLooksIdle(screen) {
		if errInfo, isErr := sp.detectWorkerStaleAPIError(ctx, &snapshot, screen, ck.a.TerminalTitle); isErr {
			sp.mu.Lock()
			defer sp.mu.Unlock()
			cur := currentLocked()
			if cur == nil {
				return
			}
			delete(sp.workerRetryInFlight, cur.Name)
			delete(sp.workerRetrySentAt, cur.Name)
			sp.handleWorkerStaleWorkingErrorLocked(cur, ck.a.Pane, errInfo, screenHash, now)
			return
		}
		if ck.mark.hash != "" && screenHash != ck.mark.hash {
			sp.workerSettled(ctx, tickFinishedWorker{worker: ck.worker, settledStatus: workerStatusIdle})
			return
		}
	}
	if elapsed >= workerStaleRetryStuckTimeout && (ck.mark.hash == "" || screenHash == ck.mark.hash) {
		fallbackMsg := firstNonEmpty(ck.mark.lastErr, snapshot.LastError, workerResendFallbackErrorText)
		errInfo := classifyWorkerAPIError(fallbackMsg)
		if errInfo.Message == "" {
			errInfo = workerAPIError{Message: workerResendFallbackErrorText, Retryable: true}
		}
		errInfo = sp.enrichWorkerAPIError(&snapshot, errInfo)
		sp.mu.Lock()
		defer sp.mu.Unlock()
		cur := currentLocked()
		if cur == nil {
			return
		}
		delete(sp.workerRetryInFlight, cur.Name)
		delete(sp.workerRetrySentAt, cur.Name)
		sp.handleWorkerStaleWorkingErrorLocked(cur, ck.a.Pane, errInfo, screenHash, now)
	}
}

func (sp *Super) dispatchRouterTick(parent, ctx context.Context, live map[string]liveAgent, list []*Trigger, stale bool, now time.Time) {
	if len(list) == 0 || sp.handingOver() || sp.dreaming() || sp.isHubUpdating() || sp.routerIsOverlappedClosing() {
		return
	}
	a, alive := live[routerName]
	if sp.hasPendingEngineSwitch() && (!alive || isRouterDeadStatus(a.Status) || routerAtIdleBoundary(a.Status, stale)) {
		return
	}
	if !alive {
		sp.ensureRouter(ctx)
		return
	}
	if !sp.agentReadyForDelivery(ctx, routerName, a, stale) {
		return
	}
	sp.mu.Lock()
	retrying := sp.routerRetrying || sp.routerNudgeGraceActiveLocked()
	needNetRebuild := sp.routerNeedsNetRebuild || (sp.routerErr != nil && sp.routerErr.Code == "network")
	sp.mu.Unlock()
	busy := (a.Status == "working" && !stale) || retrying
	if busy {
		list = fromHuman(list)
		if len(list) == 0 {
			return
		}
		sp.refreshRouterUsage(ctx, a, now)
		if deferNonMain, deferMainHuman := sp.shouldDeferMidTurnForHandover(now); deferMainHuman {
			return
		} else if deferNonMain {
			// High watermark while busy (below hard blowup red line): defer
			// background/external mid-turn triggers while keeping direct
			// chat:main human interruptions pass-through.
			list = mainHumanTriggers(list)
			if len(list) == 0 {
				return
			}
		}
	}
	if wait := sp.routerDebounceRemaining(list, now); wait > 0 {
		sp.mu.Lock()
		sp.scheduleRouterDebounceWakeLocked(wait, now)
		sp.mu.Unlock()
		return
	}
	hasHuman := len(fromHuman(list)) > 0
	if needNetRebuild && hasHuman && a.Status != "starting" {
		rctx, rcancel := context.WithTimeout(parent, 90*time.Second)
		rebuilt, _, newPane, _ := sp.relaunchRouterLossless(rctx, a.Pane, a.Kind, a.Session, "network-recover", true)
		rcancel()
		if !rebuilt {
			sp.mu.Lock()
			sp.routerLaunchAt = sp.now()
			sp.mu.Unlock()
			return
		}
		sp.mu.Lock()
		sp.routerNeedsNetRebuild = false
		if sp.routerErr != nil && sp.routerErr.Code == "network" {
			sp.routerErr = nil
		}
		sp.routerRetries = 0
		sp.cancelRouterRetryLocked()
		sp.clearBlockedTriggersLocked()
		sp.changedLocked()
		sp.mu.Unlock()
		if newPane != "" {
			a.Pane = newPane
		}
		a.Status = "idle"
		a.Ready = true
		stale = false
		busy = false
		live[routerName] = a
	}
	if !busy && sp.shouldDeferDeliveryForHandover(hasHuman, now) {
		return
	}
	if !busy && sp.maybeRotateIdleColdRouter(ctx, live, stale, now) {
		return
	}
	sp.deliverWithLive(parent, routerName, list, &a, stale)
}

func (sp *Super) dispatchWorkerTick(parent, ctx context.Context, target string, list []*Trigger, ref workerRef, a liveAgent, alive bool) {
	if !alive {
		sp.rerouteToRouter(target, list, ref)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if ref.generation != 0 && ((ref.paneID != "" && ref.paneID != a.Pane) || !sp.activeWorkerRefCurrent(ref)) {
		return
	}
	if sp.agentReadyForDelivery(ctx, target, a, false) && ctx.Err() == nil {
		// A prompt may already have been accepted when the transport fails.
		// Reserve the normal prompt timeout once ready, independent of probes.
		sp.deliverToSnapshot(parent, target, list, &a, false, ref)
	}
}

func (sp *Super) finalizeRouterTick(ctx context.Context, live map[string]liveAgent, plan *tickPlan, routerStale bool, now time.Time) {
	if a, ok := live[routerName]; ok && routerAtIdleBoundary(a.Status, routerStale) {
		sp.routerSettled(ctx, a.Pane)
	}
	hasRouterDeliveries := len(plan.deliveries[routerName]) > 0
	sp.checkHandoverAt(ctx, live, hasRouterDeliveries, now)
	sp.checkDream(ctx, live, hasRouterDeliveries, routerStale)
	sp.mu.Lock()
	stall := time.Duration(sp.st.Settings.StallMinutes) * time.Minute
	sp.mu.Unlock()
	sp.watchRouter(ctx, live, stall, routerStale, now)
}

// reconcileLiveBypassFlags inspects unverified native CLI (agy/claude/codex)
// router and worker panes in bypass mode via herdr's pane.process_info.
// When herdr restarted and restored a bare resume command (such as
// `agy --conversation <id>`) without bypass/model flags, idle panes are
// losslessly relaunched with full flags immediately while active panes are
// flagged to self-heal as soon as their current turn settles.
// Returns true if the router pane was relaunched during this tick.
func (sp *Super) reconcileLiveBypassFlags(ctx context.Context, live map[string]liveAgent, localOK bool, now time.Time) bool {
	return sp.reconcileBypassFlags(ctx, ctx, live, localOK, now)
}

const defaultBypassRecheckInterval = 30 * time.Second

func (sp *Super) bypassRecheckEvery() time.Duration {
	if sp != nil && sp.bypassRecheckInterval > 0 {
		return sp.bypassRecheckInterval
	}
	return defaultBypassRecheckInterval
}

func (sp *Super) bypassNeedsCheckLocked(pane string, now time.Time) bool {
	if !sp.bypassVerified[pane] {
		return true
	}
	lastCheck := sp.bypassCheckedAt[pane]
	if sp.bypassVerifiedPID[pane] == 0 {
		return !lastCheck.IsZero() && !now.IsZero() && now.Sub(lastCheck) >= sp.bypassRecheckEvery()
	}
	return lastCheck.IsZero() || (!now.IsZero() && now.Sub(lastCheck) >= sp.bypassRecheckEvery())
}

func (sp *Super) reconcileBypassFlags(ctx, parent context.Context, live map[string]liveAgent, localOK bool, now time.Time) bool {
	if sp == nil || sp.s == nil || sp.s.herdr == nil {
		return false
	}
	type target struct {
		isRouter    bool
		worker      workerRef
		name        string
		pane        string
		kind        string
		status      string
		session     string
		wantModel   string
		prevPID     int
		needsHeal   bool
		canRelaunch bool
	}
	var checkList []target

	sp.mu.Lock()
	eff := sp.effectiveRouterSettingsLocked()
	if eff.AskPermissions {
		sp.mu.Unlock()
		return false
	}
	if ra, ok := live[routerName]; ok && localOK && !sp.workerRecoveryBlocked && ra.Pane != "" && !sp.routerLaunching && !ra.LaunchPending {
		if sp.routerNeedsBypassRelaunch && sp.routerBypassPane != "" && sp.routerBypassPane != ra.Pane {
			// A newer router pane already replaced the pane that needed bypass self-heal.
			sp.routerNeedsBypassRelaunch = false
			sp.routerBypassPane = ""
			sp.routerBypassSession = ""
		}
		rk := kinds[ra.Kind]
		if rk == "" {
			rk = kinds[eff.RouterKind]
		}
		needsHeal := sp.routerNeedsBypassRelaunch && (sp.routerBypassPane == "" || sp.routerBypassPane == ra.Pane)
		if isStandaloneCustomKind(eff.RouterKind) {
			// Standalone plugin router is managed by its plugin manifest rather than native CLI relaunch.
		} else if isNativeBypassCheckedKind(rk) && (needsHeal || sp.bypassNeedsCheckLocked(ra.Pane, now)) {
			idle := (ra.Status == "idle" || ra.Status == "done") && sp.routerAskedAt.IsZero() && !sp.routerRetrying && sp.routerNudgeInFlight == nil
			sess := strings.TrimSpace(ra.Session)
			if sess == "" && needsHeal && sp.routerBypassSession != "" {
				sess = sp.routerBypassSession
			}
			checkList = append(checkList, target{
				isRouter:    true,
				name:        routerName,
				pane:        ra.Pane,
				kind:        rk,
				status:      ra.Status,
				session:     sess,
				wantModel:   strings.TrimSpace(eff.RouterModel),
				prevPID:     sp.bypassVerifiedPID[ra.Pane],
				needsHeal:   needsHeal,
				canRelaunch: idle,
			})
		}
	}
	for name, a := range live {
		w := sp.st.Workers[name]
		if w == nil || w.Ended || w.Hibernating || w.Stopped || w.PaneID == "" || sp.bypassRelaunching[w.Name] || sp.isQuarantinedWorkerLocked(w) {
			continue
		}
		if a.Pane == "" || a.Pane != w.PaneID || a.LaunchPending {
			continue
		}
		if isStandaloneCustomKind(w.Kind) {
			continue
		}
		wk := kinds[a.Kind]
		if wk == "" {
			wk = kinds[w.Kind]
		}
		if !isNativeBypassCheckedKind(wk) {
			continue
		}
		needs := sp.workerNeedsBypassRelaunch[w.Name]
		if !needs && !sp.bypassNeedsCheckLocked(a.Pane, now) {
			continue
		}
		sess := strings.TrimSpace(a.Session)
		if sess == "" {
			sess = strings.TrimSpace(w.Session)
		}
		idle := (a.Status == "idle" || a.Status == "done") && (w.Status == "idle" || w.Status == "done") && sess != ""
		checkList = append(checkList, target{
			name:        w.Name,
			worker:      sp.workerRefLocked(w),
			pane:        a.Pane,
			kind:        wk,
			status:      a.Status,
			session:     sess,
			prevPID:     sp.bypassVerifiedPID[a.Pane],
			needsHeal:   needs,
			canRelaunch: idle,
		})
	}
	sp.mu.Unlock()

	routerRelaunched := false
	for _, c := range checkList {
		drifted := c.needsHeal
		if !drifted {
			pctx, pcancel := context.WithTimeout(ctx, 3*time.Second)
			pi, err := sp.s.herdr.ProcessInfo(pctx, c.pane)
			pcancel()
			if err != nil {
				continue
			}
			var matched *PaneProcess
			for i := range pi.ForegroundProcesses {
				if matchesNativeAgentProcess(c.kind, pi.ForegroundProcesses[i]) {
					matched = &pi.ForegroundProcesses[i]
					break
				}
			}
			if matched == nil {
				continue
			}
			if c.prevPID > 0 && matched.PID > 0 && matched.PID != c.prevPID {
				sp.mu.Lock()
				delete(sp.bypassVerified, c.pane)
				delete(sp.bypassVerifiedPID, c.pane)
				delete(sp.bypassCheckedAt, c.pane)
				sp.mu.Unlock()
				log.Printf("bypass self-heal: native process PID changed on %s (%s, pane=%s, pid=%d->%d); re-verifying launch flags",
					c.name, c.kind, c.pane, c.prevPID, matched.PID)
			}
			argv := processArgv(*matched)
			if len(argv) == 0 {
				continue
			}
			if c.session == "" {
				c.session = explicitSessionArg(c.kind, argv)
			}
			drifted = liveArgvMissingBypass(c.kind, argv)
			if !drifted && c.isRouter {
				drifted = liveArgvBareRestoreMissingModel(c.kind, c.wantModel, argv)
			}
			if !drifted {
				sp.mu.Lock()
				if c.isRouter || sp.activeWorkerForRefLocked(c.worker) != nil {
					if sp.bypassVerified == nil {
						sp.bypassVerified = map[string]bool{}
					}
					sp.bypassVerified[c.pane] = true
					if matched.PID > 0 {
						if sp.bypassVerifiedPID == nil {
							sp.bypassVerifiedPID = map[string]int{}
						}
						sp.bypassVerifiedPID[c.pane] = matched.PID
					}
					if !now.IsZero() {
						if sp.bypassCheckedAt == nil {
							sp.bypassCheckedAt = map[string]time.Time{}
						}
						sp.bypassCheckedAt[c.pane] = now
					}
				}
				sp.mu.Unlock()
				continue
			}
			log.Printf("bypass self-heal: detected stripped launch flags on %s (%s, pane=%s, status=%s, argv=%q)", c.name, c.kind, c.pane, c.status, strings.Join(argv, " "))
		}
		if c.isRouter {
			if c.canRelaunch {
				relaunched, retired, keep := sp.relaunchRouterWithFlagsResult(ctx, c.pane, c.kind, c.session)
				if relaunched || (retired && (keep == "" || live[routerName].Pane == c.pane)) {
					routerRelaunched = true
				}
			} else {
				if obsolete, reason, keep := sp.checkRouterSessionObsolete(ctx, c.pane, c.kind, c.session); obsolete {
					log.Printf("bypass self-heal: skipped deferring obsolete router (%s): pane=%s session=%s keep=%s", reason, c.pane, c.session, keep)
					sp.clearRouterBypassState(c.pane)
					continue
				}
				sp.mu.Lock()
				sp.routerNeedsBypassRelaunch = true
				sp.routerBypassPane = c.pane
				sp.routerBypassSession = c.session
				sp.mu.Unlock()
			}
		} else {
			if c.canRelaunch && ctx.Err() == nil {
				// A restart needs time to close the old pane and bind the new one.
				rctx, cancel := context.WithTimeout(parent, 20*time.Second)
				sp.relaunchWorkerWithBypass(rctx, c.worker, c.kind, c.session)
				cancel()
			} else {
				sp.mu.Lock()
				if sp.activeWorkerForRefLocked(c.worker) != nil {
					if sp.workerNeedsBypassRelaunch == nil {
						sp.workerNeedsBypassRelaunch = map[string]bool{}
					}
					sp.workerNeedsBypassRelaunch[c.name] = true
				}
				sp.mu.Unlock()
			}
		}
	}
	return routerRelaunched
}
