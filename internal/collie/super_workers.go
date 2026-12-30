package collie

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ---------------------------------------------------------------- workers

func (sp *Super) workerSpawnOriginLocked(ref, fallback string) string {
	id := strings.TrimPrefix(ref, "#")
	var w *Worker
	if e := sp.findEntryLocked(id); e != nil {
		if e.Role != "event" || e.WorkerID == "" {
			return fallback
		}
		w = sp.workerForIdentityLocked(e.Ref, e.WorkerID, e.At)
	} else if t := sp.findTriggerLocked(id); t != nil && t.Source == "worker" && t.Meta[triggerMetaWorkerID] != "" {
		w = sp.workerForTriggerLocked(t)
	} else {
		return fallback
	}
	if w == nil {
		return ""
	}
	return strings.TrimSpace(w.OriginEntry)
}

func workerBriefMatches(t *Trigger, w *Worker) bool {
	id := t.Meta[triggerMetaWorkerID]
	return t.Meta[triggerMetaKind] != workerTriggerBrief || id == "" || workerIDMatches(w, id)
}

var workerNameRe = regexp.MustCompile(`[^a-z0-9_-]+`)

const (
	workerTriggerReport       = "report"
	workerTriggerTurn         = "turn"
	workerTriggerBlocked      = "blocked"
	workerTriggerError        = "error"
	workerTriggerStartFailure = "start_failed"
	workerTriggerExited       = "exited"
	workerTriggerRestored     = "restored"
	workerTriggerHibernated   = "hibernated"
	workerTriggerWatchdog     = "watchdog"
	workerTriggerQueueStalled = "queue_stalled"
	workerTriggerBrief        = "brief"
)

type engineSlotWaiter struct {
	ref   workerRef
	canon string
	ch    chan struct{}
}

func (sp *Super) engineMaxConcurrentLocked(kind string) int {
	if sp == nil || sp.st == nil || len(sp.st.Settings.EngineMaxConcurrent) == 0 {
		return 0
	}
	canon := canonicalEngineKind(kind)
	if canon == "" {
		return 0
	}
	if n := sp.st.Settings.EngineMaxConcurrent[canon]; n > 0 {
		return n
	}
	if raw := strings.ToLower(strings.TrimSpace(kind)); raw != "" && raw != canon {
		if n := sp.st.Settings.EngineMaxConcurrent[raw]; n > 0 {
			return n
		}
	}
	return 0
}

func (sp *Super) isWorkerSlotWaitingLocked(w *Worker) bool {
	if sp == nil || w == nil || w.Name == "" {
		return false
	}
	gen, ok := sp.workerSlotWaiting[w.Name]
	return ok && gen == w.generation
}

func (sp *Super) isWorkerSlotWaiting(name string) bool {
	if sp == nil || name == "" {
		return false
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.isWorkerSlotWaitingLocked(sp.st.Workers[name])
}

func (sp *Super) hasQueuedTriggerForWorkerLocked(name string) bool {
	if sp == nil || sp.st == nil || name == "" {
		return false
	}
	for _, t := range sp.st.Triggers {
		if t != nil && t.Status == "queued" && !sp.isQuarantinedTriggerLocked(t) && contains(t.Targets, name) {
			return true
		}
	}
	return false
}

func (sp *Super) activeEngineWorkersLocked(canon, excludeName string) int {
	if sp == nil || sp.st == nil || canon == "" {
		return 0
	}
	n := 0
	for _, w := range sp.st.Workers {
		if w == nil || w.Name == routerName || w.Name == excludeName || w.Ended || w.Stopped || w.Hibernating || sp.isQuarantinedWorkerLocked(w) {
			continue
		}
		if canonicalEngineKind(w.Kind) != canon {
			continue
		}
		if sp.isWorkerSlotWaitingLocked(w) {
			continue
		}
		if isActiveWorkingWorker(w) || ((w.Status == workerStatusIdle || w.Status == workerStatusDone) && sp.hasQueuedTriggerForWorkerLocked(w.Name)) {
			n++
		}
	}
	return n
}

func (sp *Super) enqueueEngineSlotWaiterLocked(w *Worker, ref workerRef, canon string, limit int) *engineSlotWaiter {
	if sp.workerSlotWaiting == nil {
		sp.workerSlotWaiting = map[string]uint64{}
	}
	if sp.engineSlotWaiters == nil {
		sp.engineSlotWaiters = map[string][]*engineSlotWaiter{}
	}
	sp.workerSlotWaiting[ref.name] = ref.generation
	if w != nil {
		sp.setWorkerNoteLocked(w, fmt.Sprintf("waiting for %s slot (limit %d)", canon, limit))
	}
	waiter := &engineSlotWaiter{
		ref:   ref,
		canon: canon,
		ch:    make(chan struct{}, 1),
	}
	sp.engineSlotWaiters[canon] = append(sp.engineSlotWaiters[canon], waiter)
	return waiter
}

func (sp *Super) removeEngineSlotWaiterLocked(waiter *engineSlotWaiter) {
	if sp == nil || waiter == nil {
		return
	}
	if gen, ok := sp.workerSlotWaiting[waiter.ref.name]; ok && gen == waiter.ref.generation {
		delete(sp.workerSlotWaiting, waiter.ref.name)
	}
	list := sp.engineSlotWaiters[waiter.canon]
	if len(list) == 0 {
		return
	}
	out := slices.DeleteFunc(list, func(x *engineSlotWaiter) bool { return x == waiter })
	if len(out) == 0 {
		delete(sp.engineSlotWaiters, waiter.canon)
	} else {
		sp.engineSlotWaiters[waiter.canon] = out
	}
}

func (sp *Super) notifyEngineSlotLocked() {
	if sp == nil || len(sp.engineSlotWaiters) == 0 {
		return
	}
	for canon, list := range sp.engineSlotWaiters {
		for len(list) > 0 && sp.spawningWorkerLocked(list[0].ref) == nil {
			head := list[0]
			if gen, ok := sp.workerSlotWaiting[head.ref.name]; ok && gen == head.ref.generation {
				delete(sp.workerSlotWaiting, head.ref.name)
			}
			list = list[1:]
		}
		if len(list) == 0 {
			delete(sp.engineSlotWaiters, canon)
			continue
		}
		sp.engineSlotWaiters[canon] = list
		select {
		case list[0].ch <- struct{}{}:
		default:
		}
	}
}

func (sp *Super) cancelAllWorkerSpawns() {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	for name := range sp.workerSpawnCancels {
		sp.cancelWorkerSpawnLocked(name)
	}
	sp.notifyEngineSlotLocked()
	sp.mu.Unlock()
}

func (sp *Super) waitForEngineSlot(ctx context.Context, waiter *engineSlotWaiter) error {
	if waiter == nil {
		return nil
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		sp.mu.Lock()
		w := sp.spawningWorkerLocked(waiter.ref)
		if w == nil || ctx.Err() != nil {
			sp.removeEngineSlotWaiterLocked(waiter)
			sp.notifyEngineSlotLocked()
			sp.mu.Unlock()
			return errors.New("worker stopped")
		}
		if !sp.st.Settings.Paused {
			// Prune cancelled/stale entries ahead of this waiter.
			list := sp.engineSlotWaiters[waiter.canon]
			for len(list) > 0 && list[0] != waiter && sp.spawningWorkerLocked(list[0].ref) == nil {
				head := list[0]
				if gen, ok := sp.workerSlotWaiting[head.ref.name]; ok && gen == head.ref.generation {
					delete(sp.workerSlotWaiting, head.ref.name)
				}
				list = list[1:]
			}
			sp.engineSlotWaiters[waiter.canon] = list
			isHead := len(list) > 0 && list[0] == waiter
			limit := sp.engineMaxConcurrentLocked(waiter.canon)
			if isHead && (limit <= 0 || sp.activeEngineWorkersLocked(waiter.canon, waiter.ref.name) < limit) {
				sp.removeEngineSlotWaiterLocked(waiter)
				if sp.workerSlotAcquiredAt == nil {
					sp.workerSlotAcquiredAt = map[string]time.Time{}
				}
				sp.workerSlotAcquiredAt[w.Name] = sp.now()
				if strings.HasPrefix(w.Note, "waiting for ") && strings.Contains(w.Note, " slot (limit ") {
					sp.setWorkerNoteLocked(w, "")
				}
				sp.changedLocked()
				sp.notifyEngineSlotLocked()
				sp.mu.Unlock()
				return nil
			}
		}
		sp.mu.Unlock()

		select {
		case <-ctx.Done():
			sp.mu.Lock()
			sp.removeEngineSlotWaiterLocked(waiter)
			sp.notifyEngineSlotLocked()
			sp.mu.Unlock()
			return errors.New("worker stopped")
		case <-waiter.ch:
		case <-ticker.C:
		}
	}
}

func workerTriggerMeta(w *Worker, kind, summary string) map[string]string {
	return map[string]string{
		triggerMetaKind:     kind,
		triggerMetaWorkerID: w.ID,
		triggerMetaSummary:  clip(strings.TrimSpace(strings.ToValidUTF8(summary, "\ufffd")), 600),
	}
}

// Spawn starts a worker session asynchronously (start() returns at once; the
// outcome arrives later as a trigger — the async ReAct pattern).
// model and effort are launch choices for this worker; "" falls back to the
// default worker settings when kind is the default kind, else the agent's own.
// resumeFrom is what `spawn --resume` carries over from a stopped worker:
// where it ran and the conversation to open again.
var (
	errWorkerStillRunning = errors.New("worker is still running")
	errWorkerOnlineIdle   = errors.New("worker is still online and idle")
)

func (sp *Super) isWorkerWarmIdleForResumeLocked(w *Worker) bool {
	if w == nil || !isWorkerOnlineForFollowUp(w) {
		return false
	}
	if sp.workerStopLocked(w) != nil || sp.isWorkerSpawningLocked(w) || sp.workerSendResuming[w.Name] {
		return false
	}
	if w.Status != workerStatusDone && w.Status != workerStatusIdle {
		return false
	}
	if !sp.workerPromptAt[w.Name].IsZero() || sp.hasQueuedTriggerForWorkerLocked(w.Name) {
		return false
	}
	return true
}

type implicitWarmSendParams struct {
	Name    string
	Model   string
	Effort  string
	Thread  string
	Cwd     string
	Kind    string
	Machine *string
}

type warmSendMetaUpdate struct {
	Origin        string
	Label         string
	Topic         string
	OneShot       bool
	NoTurnEndWake *bool
	Subscribe     *bool
}

// checkImplicitWarmSendOverrides compares caller-supplied process-level
// cold-resume flags against a warm idle/done worker's live configuration.
// Only flags that require recreating the underlying agent process (model,
// effort, name, thread, cwd, kind, machine) reject implicit warm send with
// 400; pure Hub metadata (origin, label, topic, oneshot, no_turn_end_wake,
// subscribe) is applied atomically in-place only after warm send succeeds.
func (sp *Super) checkImplicitWarmSendOverrides(name string, p implicitWarmSendParams) (conflicts []string, status string, stillWarm bool) {
	var (
		hasMachineReq bool
		wantMachine   string
		machines      []Machine
		localHome     string
	)
	if sp.s != nil {
		localHome = sp.s.home
	}
	if p.Machine != nil {
		hasMachineReq = true
		raw := strings.TrimSpace(*p.Machine)
		if sp.s != nil && sp.s.herdr != nil {
			wantMachine = sp.s.machineByName(raw)
		} else if raw != "" && raw != "hub" && raw != "local" {
			wantMachine = raw
		}
	}
	if strings.TrimSpace(p.Cwd) != "" && sp.s != nil && sp.s.herdr != nil {
		machines = sp.s.herdr.Machines()
	}

	sp.mu.Lock()
	defer sp.mu.Unlock()
	w := sp.st.Workers[name]
	if !sp.isWorkerWarmIdleForResumeLocked(w) {
		return nil, "", false
	}
	curModel, curEffort := w.Model, w.Effort
	if w.Run != nil {
		if curModel == "" {
			curModel = w.Run[0]
		}
		if curEffort == "" {
			curEffort = w.Run[1]
		}
	}
	if m := strings.TrimSpace(p.Model); m != "" && m != curModel {
		conflicts = append(conflicts, "model")
	}
	if e := strings.TrimSpace(p.Effort); e != "" && e != curEffort {
		conflicts = append(conflicts, "effort")
	}
	if n := strings.TrimSpace(p.Name); n != "" {
		normN := strings.Trim(workerNameRe.ReplaceAllString(strings.ToLower(n), "-"), "-")
		if n != w.Name && normN != w.Name {
			conflicts = append(conflicts, "name")
		}
	}
	if thr := strings.TrimSpace(p.Thread); thr != "" {
		if normalizeThreadID(thr) != normalizeThreadID(w.Thread) {
			conflicts = append(conflicts, "thread")
		}
	}
	if cwd := strings.TrimSpace(p.Cwd); cwd != "" {
		machineHome := ""
		for _, mc := range machines {
			if mc.ID == w.Machine || (w.Machine == "" && mc.Local) {
				machineHome = mc.Home
				break
			}
		}
		if machineHome == "" && w.Machine == "" {
			machineHome = localHome
		}
		wantCwd := path.Clean(expandIn(machineHome, cwd))
		curCwd := strings.TrimSpace(w.Cwd)
		if curCwd != "" {
			curCwd = path.Clean(expandIn(machineHome, curCwd))
		}
		if wantCwd != curCwd {
			conflicts = append(conflicts, "cwd")
		}
	}
	if k := strings.TrimSpace(p.Kind); k != "" && canonicalEngineKind(k) != canonicalEngineKind(w.Kind) {
		conflicts = append(conflicts, "kind")
	}
	if hasMachineReq && wantMachine != w.Machine {
		conflicts = append(conflicts, "machine")
	}
	return conflicts, w.Status, true
}

// applyWarmSendMetaLocked atomically updates pure Hub metadata on an online
// worker in-place after an implicit warm send has passed every delivery guard
// and is committing its trigger under sp.mu.
func (sp *Super) applyWarmSendMetaLocked(wk *Worker, reqThread string, meta *warmSendMetaUpdate) (messagesChanged bool) {
	if sp == nil || wk == nil || meta == nil {
		return false
	}
	if lbl := cleanWorkerLabel(meta.Label); lbl != "" {
		wk.Label = lbl
	}
	explicitOrigin := strings.TrimSpace(meta.Origin)
	originChanged := false
	resolvedOrigin := ""
	if explicitOrigin != "" {
		resolvedOrigin = sp.resolveExplicitOriginLocked(explicitOrigin)
		resolvedOrigin = sp.workerSpawnOriginLocked(explicitOrigin, resolvedOrigin)
		if resolvedOrigin != "" && resolvedOrigin != wk.OriginEntry {
			wk.OriginEntry = resolvedOrigin
			originChanged = true
		}
	}
	reqTP := cleanTopic(meta.Topic)
	var explicitOriginTopic string
	if explicitOrigin != "" {
		explicitOriginTopic = sp.explicitSpawnOriginTopicLocked(explicitOrigin, resolvedOrigin)
	}
	newTopic := ""
	switch {
	case reqTP != "":
		if explicitOriginTopic != "" && !topicsConflict(explicitOriginTopic, reqTP) {
			newTopic = explicitOriginTopic
		} else {
			newTopic = reqTP
		}
	case explicitOriginTopic != "":
		newTopic = explicitOriginTopic
	}
	topicChanged := false
	if newTopic != "" && newTopic != wk.Topic {
		wk.Topic = newTopic
		topicChanged = true
	}
	boundEntry := false
	if (topicChanged || originChanged) && wk.Topic != "" && wk.OriginEntry != "" {
		boundEntry = sp.bindEntryTopicLocked(wk.OriginEntry, wk.Topic)
	}
	if meta.OneShot {
		wk.OneShot = true
	}
	if meta.NoTurnEndWake != nil {
		wk.NoTurnEndWake = *meta.NoTurnEndWake
	}
	if meta.Subscribe != nil {
		thrID := orStr(strings.TrimSpace(reqThread), wk.Thread)
		if thrID == "" {
			thrID = mainThread
		}
		th := sp.threadLocked(thrID)
		if *meta.Subscribe {
			if !contains(th.Subscribers, wk.Name) {
				th.Subscribers = append(th.Subscribers, wk.Name)
			}
		} else {
			th.Subscribers = remove(th.Subscribers, wk.Name)
		}
	}
	return topicChanged || boundEntry
}

func (sp *Super) resumeFrom(name string) (*Worker, error) {
	sp.mu.Lock()
	w := sp.st.Workers[name]
	switch {
	case w != nil && sp.isQuarantinedWorkerLocked(w):
		sp.mu.Unlock()
		return nil, fmt.Errorf("%s is quarantined; cannot resume", name)
	case w != nil && w.Hibernating:
		sp.mu.Unlock()
		return nil, fmt.Errorf("%s is hibernating; retry in a moment", name)
	case w != nil && isWorkerOnlineForFollowUp(w):
		warmIdle := sp.isWorkerWarmIdleForResumeLocked(w)
		status := w.Status
		sp.mu.Unlock()
		if warmIdle {
			return nil, fmt.Errorf("%w: %w: %s is still warm (%s); use `collie send %s` or `collie spawn --resume %s --or-send`", errWorkerStillRunning, errWorkerOnlineIdle, name, status, name, name)
		}
		return nil, fmt.Errorf("%w: %s is still running; use `collie send %s` or `collie spawn --resume %s --or-send`", errWorkerStillRunning, name, name, name)
	case w != nil && w.Session != "":
		c := *w
		sp.mu.Unlock()
		return &c, nil
	}
	var fallback *Worker
	if w != nil {
		cp := *w
		fallback = &cp
	}
	srv := sp.s
	sp.mu.Unlock()

	if e := srv.findEndedByName(name); e != nil {
		res := &Worker{
			Name:      e.Name,
			Label:     e.Label,
			Kind:      e.Kind,
			Machine:   e.Machine,
			Cwd:       e.Cwd,
			Model:     e.Model,
			Effort:    e.Effort,
			Thread:    e.Thread,
			CreatedBy: e.CreatedBy,
			Session:   e.Session,
			Ended:     true,
		}
		if fallback != nil {
			if res.Label == "" {
				res.Label = fallback.Label
			}
			if res.Model == "" && res.Effort == "" {
				res.Model, res.Effort = fallback.Model, fallback.Effort
				res.Run = fallback.Run
			}
			if res.Thread == "" {
				res.Thread = fallback.Thread
			}
			if res.CreatedBy == "" {
				res.CreatedBy = fallback.CreatedBy
			}
			res.NoTurnEndWake = fallback.NoTurnEndWake
		}
		return res, nil
	}
	if fallback != nil {
		return nil, fmt.Errorf("%s left no conversation to resume; spawn a fresh worker", name)
	}
	return nil, fmt.Errorf("no worker named %s", name)
}

func (sp *Super) Spawn(kind, cwd, task, thread, name, label, by, machine, model, effort string, subscribe bool, resume string, origin ...string) (*Worker, <-chan error, error) {
	var explicitOrigin string
	if len(origin) > 0 {
		explicitOrigin = strings.TrimSpace(origin[0])
	}
	return sp.SpawnWithTopic(kind, cwd, task, thread, name, label, by, machine, model, effort, subscribe, resume, explicitOrigin, "")
}

var errWorkerResumeConflict = errors.New("worker state changed during resume")

type spawnOpts struct {
	oneShot            bool
	noTurnEndWake      bool
	requireEndedResume bool
	expectedEndedGen   uint64
	skipBrief          bool
}

// canAutoResumeWorkerLocked reports whether w is an ended/gone non-stopped,
// non-failed worker with a saved session that POST /api/super/send (or
// post-hibernation trigger recovery) may transparently resume.
func (sp *Super) canAutoResumeWorkerLocked(w *Worker) bool {
	if sp == nil || w == nil || sp.s == nil || sp.s.herdr == nil {
		return false
	}
	if w.Stopped || w.Hibernating || sp.workerStopLocked(w) != nil || sp.isQuarantinedWorkerLocked(w) {
		return false
	}
	if w.Status == workerStatusFailed || w.Status == workerStatusError {
		return false
	}
	if strings.TrimSpace(w.Session) == "" {
		return false
	}
	return w.Ended || w.Status == workerStatusGone
}

func (sp *Super) verifyEndedResumeTargetLocked(name string, opts spawnOpts) error {
	if !opts.requireEndedResume {
		return nil
	}
	w := sp.st.Workers[name]
	if !sp.canAutoResumeWorkerLocked(w) {
		return errWorkerResumeConflict
	}
	if opts.expectedEndedGen != 0 && w.generation != opts.expectedEndedGen {
		return errWorkerResumeConflict
	}
	return nil
}

func (sp *Super) SpawnWithTopic(kind, cwd, task, thread, name, label, by, machine, model, effort string, subscribe bool, resume, explicitOrigin, explicitTopic string) (*Worker, <-chan error, error) {
	return sp.spawnWithOptions(kind, cwd, task, thread, name, label, by, machine, model, effort, subscribe, resume, explicitOrigin, explicitTopic, spawnOpts{})
}
