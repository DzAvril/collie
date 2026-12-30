package collie

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
)

type routerWorkerCounts struct {
	Known   bool
	Working int
	Idle    int
	Blocked int
	Errored int
	Unknown int
}

type routerEngineWorkerCount struct {
	Kind    string
	Working int
}

type routerNodeMeter struct {
	Label         string
	EffectiveCPUs int
	Load1         float64
	HasLoad1      bool
	AvailBytes    uint64
	HasMem        bool
	Working       int
}

// routerMeter holds live per-turn telemetry attached as cold numbers to the
// Router's dynamic "[collie] ..." event batch header (never the static prompt
// prefix, so prompt caching stays intact). Missing or unsampled fields are
// omitted rather than fabricated.
type routerMeter struct {
	Usage         ctxUsage
	RotateCap     int  // effective automatic-handover token cap; 0 = disabled/fallback to Usage.Window
	RotatingSoon  bool // true when usage crossed the 78% soft watermark below RotateCap
	Workers       routerWorkerCounts
	WorkersByKind []routerEngineWorkerCount // sorted active-working counts per engine kind
	Turn          int                       // 1-based turn in the current router session; 0 = unknown/omitted
	Nodes         []routerNodeMeter
}

func isActiveWorkingWorker(w *Worker) bool {
	if w == nil || w.Name == routerName || w.Ended || w.Stopped || w.Hibernating {
		return false
	}
	switch w.Status {
	case workerStatusGone, workerStatusFailed:
		return false
	case workerStatusWorking, workerStatusStarting, workerStatusWaiting, workerStatusRetrying:
		return true
	case workerStatusIdle, workerStatusDone, workerStatusBlocked, workerStatusError:
		return false
	default:
		return (w.Status == "" || w.Status == "shell") && isWorkerAgentKind(w.Kind)
	}
}

func (sp *Super) snapshotActiveWorkersByMachine() map[string]int {
	if sp == nil {
		return nil
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.snapshotActiveWorkersByMachineLocked()
}

func (sp *Super) snapshotActiveWorkersByMachineLocked() map[string]int {
	if sp == nil || sp.st == nil {
		return nil
	}
	out := map[string]int{}
	for _, w := range sp.st.Workers {
		if !isActiveWorkingWorker(w) || sp.isQuarantinedWorkerLocked(w) {
			continue
		}
		out[workerMachineID(w)]++
	}
	return out
}

func compactMachineToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n()") {
		return ""
	}
	return s
}

func routerNodeLabel(m Machine) string {
	if m.Local {
		return "hub"
	}
	return firstNonEmpty(compactMachineToken(m.Alias), compactMachineToken(m.Name), strings.TrimSpace(m.ID))
}

// populateRouterMeterNodes attaches compact per-machine cold numbers ONLY when
// more than one machine is online. Called outside Super.mu so Herdr.mu and
// memGuard.mu never nest with Super.mu.
func (sp *Super) populateRouterMeterNodes(meter *routerMeter, workingByMachine map[string]int) {
	if sp == nil || meter == nil || sp.s == nil || sp.s.herdr == nil {
		return
	}
	machines := sp.s.herdr.Machines()
	var online []Machine
	for _, m := range machines {
		if m.Local || m.Online {
			online = append(online, m)
		}
	}
	if len(online) <= 1 {
		meter.Nodes = nil
		return
	}
	metrics := sp.snapshotMachineMetrics()
	nodes := make([]routerNodeMeter, 0, len(online))
	for _, m := range online {
		nm := routerNodeMeter{
			Label:   routerNodeLabel(m),
			Working: workingByMachine[m.ID],
		}
		if ms, ok := metrics[m.ID]; ok && ms.valid {
			nm.EffectiveCPUs = ms.sample.EffectiveCPUs
			if ms.sample.Load1Sampled || ms.sample.Load1 > 0 {
				nm.Load1 = ms.sample.Load1
				nm.HasLoad1 = true
			}
			if ms.sample.TotalBytes > 0 {
				nm.AvailBytes = ms.sample.AvailableBytes
				nm.HasMem = true
			}
		}
		nodes = append(nodes, nm)
	}
	meter.Nodes = nodes
}

func formatRouterNodeMeter(n routerNodeMeter) string {
	var fields []string
	if n.EffectiveCPUs > 0 {
		fields = append(fields, fmt.Sprintf("%dc", n.EffectiveCPUs))
	}
	if n.HasLoad1 || n.Load1 > 0 {
		fields = append(fields, fmt.Sprintf("load=%.1f", n.Load1))
	}
	if n.HasMem || n.AvailBytes > 0 {
		fields = append(fields, "avail="+formatCompactMemBytes(n.AvailBytes))
	}
	fields = append(fields, fmt.Sprintf("w=%d", n.Working))
	return fmt.Sprintf("%s(%s)", n.Label, strings.Join(fields, ","))
}

func (sp *Super) snapshotRouterMeterLocked(fresh bool) routerMeter {
	if sp == nil {
		return routerMeter{}
	}
	var m routerMeter
	if !fresh {
		m.Usage = sp.routerUsage
		if m.Usage.Used > 0 && sp.st != nil {
			rotateAt := sp.rotateAtLocked()
			maxTokens := sp.rotateMaxTokensLocked()
			m.RotateCap = effectiveRouterRotateTokensWithCap(m.Usage, rotateAt, maxTokens)
			if m.RotateCap > 0 {
				m.RotatingSoon = shouldSoftPreRotateForSizeWithCap(m.Usage, rotateAt, maxTokens)
			}
		}
	}
	if sp.st != nil {
		m.Workers.Known = true
		byKind := map[string]int{}
		countWorking := func(w *Worker) {
			m.Workers.Working++
			if k := canonicalEngineKind(w.Kind); k != "" {
				byKind[k]++
			}
		}
		for _, w := range sp.st.Workers {
			if w == nil || w.Name == routerName || w.Ended || w.Stopped || w.Hibernating || sp.isQuarantinedWorkerLocked(w) {
				continue
			}
			switch w.Status {
			case workerStatusGone, workerStatusFailed:
				continue
			case workerStatusWorking, workerStatusStarting, workerStatusWaiting, workerStatusRetrying:
				countWorking(w)
			case workerStatusIdle, workerStatusDone:
				m.Workers.Idle++
			case workerStatusBlocked:
				m.Workers.Blocked++
			case workerStatusError:
				m.Workers.Errored++
			default:
				if (w.Status == "" || w.Status == "shell") && isWorkerAgentKind(w.Kind) {
					countWorking(w)
				} else {
					m.Workers.Unknown++
				}
			}
		}
		if len(byKind) > 0 {
			m.WorkersByKind = make([]routerEngineWorkerCount, 0, len(byKind))
			for k, n := range byKind {
				m.WorkersByKind = append(m.WorkersByKind, routerEngineWorkerCount{Kind: k, Working: n})
			}
			sort.Slice(m.WorkersByKind, func(i, j int) bool {
				if m.WorkersByKind[i].Working != m.WorkersByKind[j].Working {
					return m.WorkersByKind[i].Working > m.WorkersByKind[j].Working
				}
				return m.WorkersByKind[i].Kind < m.WorkersByKind[j].Kind
			})
		}
	}
	return m
}

func formatMeterTokens(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func formatRouterMeter(m routerMeter) string {
	var parts []string
	if m.Usage.Used > 0 {
		denom := m.RotateCap
		if denom <= 0 {
			denom = m.Usage.Window
		}
		if denom > 0 {
			pct := int(int64(m.Usage.Used) * 100 / int64(denom))
			parts = append(parts, fmt.Sprintf("ctx %d%% (%s/%s)", pct, formatMeterTokens(m.Usage.Used), formatMeterTokens(denom)))
		} else {
			parts = append(parts, fmt.Sprintf("ctx %s", formatMeterTokens(m.Usage.Used)))
		}
	}
	if m.Workers.Known {
		var ws []string
		if m.Workers.Working > 0 {
			workingStr := fmt.Sprintf("%d working", m.Workers.Working)
			if len(m.WorkersByKind) > 0 {
				var kindParts []string
				for _, ek := range m.WorkersByKind {
					if ek.Kind != "" && ek.Working > 0 {
						kindParts = append(kindParts, fmt.Sprintf("%s:%d", ek.Kind, ek.Working))
					}
				}
				if len(kindParts) > 0 {
					workingStr += " (" + strings.Join(kindParts, " ") + ")"
				}
			}
			ws = append(ws, workingStr)
		}
		if m.Workers.Idle > 0 {
			ws = append(ws, fmt.Sprintf("%d idle", m.Workers.Idle))
		}
		if m.Workers.Blocked > 0 {
			ws = append(ws, fmt.Sprintf("%d blocked", m.Workers.Blocked))
		}
		if m.Workers.Errored > 0 {
			ws = append(ws, fmt.Sprintf("%d errored", m.Workers.Errored))
		}
		if m.Workers.Unknown > 0 {
			ws = append(ws, fmt.Sprintf("%d unknown", m.Workers.Unknown))
		}
		if len(ws) == 0 {
			parts = append(parts, "workers 0")
		} else {
			parts = append(parts, "workers "+strings.Join(ws, ", "))
		}
	}
	if m.Turn > 0 {
		parts = append(parts, fmt.Sprintf("turn %d", m.Turn))
	}
	if len(m.Nodes) > 1 {
		nodeParts := make([]string, 0, len(m.Nodes))
		for _, n := range m.Nodes {
			if n.Label == "" {
				continue
			}
			nodeParts = append(nodeParts, formatRouterNodeMeter(n))
		}
		if len(nodeParts) > 1 {
			parts = append(parts, "nodes "+strings.Join(nodeParts, " "))
		}
	}
	if m.RotatingSoon {
		parts = append(parts, "rotating soon")
	}
	return strings.Join(parts, " · ")
}

func formatDeliverPrompt(target string, fresh bool, sessionPreamble string, words int, bin string, list []*Trigger) string {
	return formatDeliverPromptWithMode(target, fresh, sessionPreamble, words, bin, list, routerMeter{}, false)
}

func formatDeliverPromptWithMeter(target string, fresh bool, sessionPreamble string, words int, bin string, list []*Trigger, meter routerMeter) string {
	return formatDeliverPromptWithMode(target, fresh, sessionPreamble, words, bin, list, meter, false)
}

func formatDeliverPromptWithMode(target string, fresh bool, sessionPreamble string, words int, bin string, list []*Trigger, meter routerMeter, midTurn bool) string {
	return formatDeliverPromptWithHints(target, fresh, sessionPreamble, words, bin, list, meter, midTurn, nil)
}

func formatDeliverPromptWithHints(target string, fresh bool, sessionPreamble string, words int, bin string, list []*Trigger, meter routerMeter, midTurn bool, reuseHints map[int]routerReuseCandidate) string {
	bin = orStr(strings.TrimSpace(bin), "collie")
	// Worker agents receive a plain, task-first prompt: the spawn brief is
	// the task itself followed by local collaboration notes, and later
	// follow-ups use a light [collie] header. The Router keeps the historical
	// "[collie] N new event(s)" batch envelope (or "[collie] N mid-turn event(s)"
	// when injected mid-turn), optionally carrying a thin cold-number meter on
	// the dynamic header line.
	if target != routerName {
		return formatWorkerDeliverPrompt(target, bin, list)
	}
	var b strings.Builder
	if fresh {
		b.WriteString(sessionPreamble)
		b.WriteString("\n")
	}
	if midTurn && !fresh {
		if len(list) == 1 {
			b.WriteString("[collie] 1 mid-turn event")
		} else {
			fmt.Fprintf(&b, "[collie] %d mid-turn events (batched)", len(list))
		}
	} else if len(list) == 1 {
		b.WriteString("[collie] 1 new event")
	} else {
		fmt.Fprintf(&b, "[collie] %d new events (batched)", len(list))
	}
	if line := formatRouterMeter(meter); line != "" {
		b.WriteString(" · ")
		b.WriteString(line)
	}
	b.WriteByte('\n')
	var dedup *batchQuoteDeduper
	if len(list) > 1 {
		dedup = newBatchQuoteDeduper()
	}
	for i, t := range list {
		fmt.Fprintf(&b, "\n#%s · %s · %s", t.ID, t.Thread, t.Source)
		if t.From != "" {
			fmt.Fprintf(&b, " · from %s", t.From)
		}
		if lbl := cleanSourceLabel(t.SourceLabel); lbl != "" {
			fmt.Fprintf(&b, " · via %s", lbl)
		}
		if tp := cleanTopic(t.Topic); tp != "" {
			fmt.Fprintf(&b, " · [topic: %s]", tp)
		}
		if t.Entry != "" {
			fmt.Fprintf(&b, " · entry %s", t.Entry)
		}
		if t.Action == "candidate" {
			b.WriteString(" · candidate")
		}
		if tag := formatTriggerOneShotTag(t); tag != "" {
			fmt.Fprintf(&b, " · %s", tag)
		}
		fmt.Fprintf(&b, " · %s\n", t.At.Format("15:04"))
		if tok := strings.TrimSpace(t.ApprovalToken); tok != "" {
			if scope := formatApprovalScopeSummary(t.Meta[triggerMetaApprovalAction], t.Meta[triggerMetaApprovalTarget], t.Meta[triggerMetaApprovalPayload]); scope != "" {
				fmt.Fprintf(&b, "  [approval_token: %s (%s) — valid for one confirmed external send via --confirm=%s or --approval-token %s]\n", tok, scope, tok, tok)
			} else {
				fmt.Fprintf(&b, "  [approval_token: %s — valid for one confirmed external send via --confirm=%s or --approval-token %s]\n", tok, tok, tok)
			}
		}
		if len(timerIDsForTrigger(t)) > 0 {
			fmt.Fprintf(&b, "  [if replying to this scheduled check, include `--re %s`]\n", t.ID)
		}
		text := formatTriggerBodyWithDeduper(target, t, bin, dedup)
		b.WriteString(indent(text, "  "))
		b.WriteString("\n")
		if cand, ok := reuseHints[i]; ok {
			if line := formatRouterReuseCandidate(cand); line != "" {
				b.WriteString("  ")
				b.WriteString(line)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func isBlockedWorkerReportTrigger(t *Trigger) bool {
	if t == nil {
		return false
	}
	if summary := strings.TrimSpace(t.Meta[triggerMetaSummary]); summary != "" && isBlockedWorkerReport(summary) {
		return true
	}
	body := strings.TrimSpace(t.Text)
	if strings.HasPrefix(body, "report from ") {
		if idx := strings.IndexByte(body, '\n'); idx >= 0 {
			body = body[idx+1:]
		}
	}
	return isBlockedWorkerReport(body)
}

func formatTriggerOneShotTag(t *Trigger) string {
	if t == nil || t.Source != "worker" || isBlockedWorkerReportTrigger(t) {
		return ""
	}
	switch strings.TrimSpace(t.Meta[triggerMetaOneShotState]) {
	case "auto-hibernating":
		return "oneshot(auto-hibernating)"
	case "hibernated":
		return "oneshot(hibernated)"
	default:
		return ""
	}
}

func (sp *Super) workerOneShotRetireArmedLocked(name string) bool {
	if sp == nil || name == "" {
		return false
	}
	return sp.workerOneShotTimers[name] != nil || sp.workerOneShotCancels[name] != nil
}

func (sp *Super) resolveRouterReportOneShotStateLocked(t *Trigger) string {
	if sp == nil || t == nil || t.Source != "worker" || isBlockedWorkerReportTrigger(t) {
		return ""
	}
	isReport := t.Meta[triggerMetaKind] == workerTriggerReport || strings.HasPrefix(strings.TrimSpace(t.Text), "report from ")
	if !isReport {
		return ""
	}
	w := sp.workerForTriggerLocked(t)
	cur := strings.TrimSpace(t.Meta[triggerMetaOneShotState])
	explicitDone := strings.TrimSpace(t.Meta[triggerMetaReportDone]) == "1"
	isOneShot := explicitDone || cur != "" || (w != nil && w.OneShot && !w.Keep)
	if !isOneShot {
		return ""
	}
	if w == nil {
		return cur
	}
	if w.Stopped || w.Keep || w.Status == workerStatusBlocked || w.Status == workerStatusError || w.Status == workerStatusFailed {
		return ""
	}
	if w.Ended && !w.Hibernating {
		return "hibernated"
	}
	if w.Hibernating || sp.workerOneShotRetireArmedLocked(w.Name) {
		return "auto-hibernating"
	}
	if explicitDone && sp.workerReportDoneActiveLocked(w) &&
		(t.At.IsZero() || w.ReportAt.IsZero() || w.ReportAt.Sub(t.At).Abs() <= 5*time.Second) {
		return "auto-hibernating"
	}
	return ""
}

// isWorkerInitialBrief reports whether a worker-directed trigger is the
// spawn-time first task brief. That brief is ingested as
// source=system/from=collie with the worker name as target and ref; no other
// worker-directed trigger shares the pair (send follow-ups are source
// "router", the stall watchdog is source "system" from "watchdog").
func isWorkerInitialBrief(t *Trigger) bool {
	return t != nil && t.Source == "system" && t.From == routerName
}

// formatWorkerDeliverPrompt renders prompts destined for a Worker agent
// without bracketed "[collie]" control headers or "#id · thread · source · from"
// metadata lines that tripped model safety classifiers as injected instructions.
// The lone initial brief is delivered verbatim (task body first, collaboration
// footer last); later follow-ups use a plain natural heading carrying only ref id.
func formatWorkerDeliverPrompt(target, bin string, list []*Trigger) string {
	if len(list) == 1 && isWorkerInitialBrief(list[0]) {
		return formatTriggerBody(target, list[0], bin)
	}
	var b strings.Builder
	if len(list) == 1 {
		t := list[0]
		fmt.Fprintf(&b, "Follow-up (ref #%s):\n%s\n", t.ID, formatTriggerBody(target, t, bin))
		return b.String()
	}
	dedup := newBatchQuoteDeduper()
	fmt.Fprintf(&b, "Follow-ups (%d):\n", len(list))
	for _, t := range list {
		fmt.Fprintf(&b, "\nRef #%s:\n%s\n", t.ID, formatTriggerBodyWithDeduper(target, t, bin, dedup))
	}
	return b.String()
}

const (
	defaultDeliveryBaselineTimeout      = 750 * time.Millisecond
	defaultDeliveryPromptTimeout        = 10 * time.Second
	defaultDeliveryBaselineWarnInterval = 30 * time.Second
)

func (sp *Super) deliveryBaselineBudget() time.Duration {
	if sp != nil && sp.deliveryBaselineTimeout > 0 {
		return sp.deliveryBaselineTimeout
	}
	return defaultDeliveryBaselineTimeout
}

func (sp *Super) deliveryPromptBudget() time.Duration {
	if sp != nil && sp.deliveryPromptTimeout > 0 {
		return sp.deliveryPromptTimeout
	}
	return defaultDeliveryPromptTimeout
}

func (sp *Super) deliveryBaselineWarnWindow() time.Duration {
	if sp != nil && sp.deliveryBaselineWarnInterval > 0 {
		return sp.deliveryBaselineWarnInterval
	}
	return defaultDeliveryBaselineWarnInterval
}

func (sp *Super) tryStartBaselineRead(key string) bool {
	if sp == nil {
		return false
	}
	sp.baselineMu.Lock()
	if sp.baselineInFlight == nil {
		sp.baselineInFlight = map[string]bool{}
	}
	if sp.baselineInFlight[key] {
		sp.baselineMu.Unlock()
		return false
	}
	sp.baselineInFlight[key] = true
	sp.baselineMu.Unlock()
	return true
}

func (sp *Super) finishBaselineRead(key string) {
	if sp == nil {
		return
	}
	sp.baselineMu.Lock()
	delete(sp.baselineInFlight, key)
	sp.baselineMu.Unlock()
}

func (sp *Super) warnDeliveryBaselineTimeout(key, target string, budget time.Duration, reason string) bool {
	if sp == nil {
		return false
	}
	now := sp.now()
	win := sp.deliveryBaselineWarnWindow()
	sp.baselineMu.Lock()
	if sp.baselineWarnAt == nil {
		sp.baselineWarnAt = map[string]time.Time{}
	}
	last := sp.baselineWarnAt[key]
	emit := last.IsZero() || now.Sub(last) >= win
	if emit {
		sp.baselineWarnAt[key] = now
	}
	sp.baselineMu.Unlock()
	if emit {
		log.Printf("deliver to %s: pre-delivery baseline skipped (%s, budget=%v); degrading to empty baseline", target, reason, budget)
	}
	return emit
}

func (sp *Super) readRouterTranscriptSnapBounded(ctx context.Context, srv *Server, kind, sess, pane, routerDir string) routerTranscriptSnap {
	if sp == nil || srv == nil {
		return routerTranscriptSnap{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return routerTranscriptSnap{}
	}
	budget := sp.deliveryBaselineBudget()
	key := "router:" + firstNonEmpty(pane, sess, routerName)
	if !sp.tryStartBaselineRead(key) {
		sp.warnDeliveryBaselineTimeout(key, routerName, budget, "previous baseline read still in flight")
		return routerTranscriptSnap{}
	}
	bctx, bcancel := context.WithTimeout(ctx, budget)
	defer bcancel()
	resCh := make(chan routerTranscriptSnap, 1)
	go func() {
		finished := false
		defer func() {
			if !finished {
				sp.finishBaselineRead(key)
			}
		}()
		snap := sp.readRouterTranscriptSnap(srv, kind, sess, pane, routerDir)
		finished = true
		sp.finishBaselineRead(key)
		resCh <- snap
	}()
	select {
	case snap := <-resCh:
		return snap
	case <-bctx.Done():
		sp.warnDeliveryBaselineTimeout(key, routerName, budget, bctx.Err().Error())
		return routerTranscriptSnap{}
	}
}

func (sp *Super) captureLocalWorkerBaselineBounded(ctx context.Context, w *Worker) workerTurnBaseline {
	if sp == nil || w == nil {
		return workerTurnBaseline{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return workerTurnBaseline{}
	}
	budget := sp.deliveryBaselineBudget()
	key := "worker:" + firstNonEmpty(w.Name, w.PaneID)
	if !sp.tryStartBaselineRead(key) {
		sp.warnDeliveryBaselineTimeout(key, w.Name, budget, "previous baseline read still in flight")
		return workerTurnBaseline{}
	}
	bctx, bcancel := context.WithTimeout(ctx, budget)
	defer bcancel()
	resCh := make(chan workerTurnBaseline, 1)
	go func() {
		finished := false
		defer func() {
			if !finished {
				sp.finishBaselineRead(key)
			}
		}()
		base := sp.captureLocalWorkerBaseline(bctx, w)
		finished = true
		sp.finishBaselineRead(key)
		resCh <- base
	}()
	select {
	case base := <-resCh:
		return base
	case <-bctx.Done():
		sp.warnDeliveryBaselineTimeout(key, w.Name, budget, bctx.Err().Error())
		return workerTurnBaseline{}
	}
}

// deliveryPromptContext returns a context for herdr.Prompt with an independent
// guaranteed budget (at least defaultDeliveryPromptTimeout) so slow earlier
// tick stages or baseline reads never starve prompt delivery. Explicit
// context.Canceled (such as Hub shutdown) still cancels promptly.
func (sp *Super) deliveryPromptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	budget := sp.deliveryPromptBudget()
	if ctx == nil {
		return context.WithTimeout(context.Background(), budget)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.WithTimeout(ctx, budget)
	}
	if dl, ok := ctx.Deadline(); !ok || time.Until(dl) >= budget {
		return context.WithTimeout(ctx, budget)
	}
	base := context.WithoutCancel(ctx)
	if ctx.Err() != nil {
		return context.WithTimeout(base, budget)
	}
	pctx, pcancel := context.WithTimeout(base, budget)
	stop := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			pcancel()
		}
	})
	return pctx, func() {
		stop()
		pcancel()
	}
}
