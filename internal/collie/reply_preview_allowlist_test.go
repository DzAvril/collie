package collie

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newReplyPreviewAllowlistEnv(t *testing.T) (*Super, time.Time) {
	t.Helper()
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "herd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now()
	sp := &Super{
		db:   db,
		dir:  dir,
		st:   defaultState(dir),
		subs: map[chan struct{}]bool{},
	}
	return sp, now
}

func TestReplyPreviewAllowlist_ControlPlaneKeptAndDisplayPlaneSanitized(t *testing.T) {
	t.Parallel()
	sp, now := newReplyPreviewAllowlistEnv(t)

	sp.mu.Lock()
	humanMsg := sp.addEntryLocked("user", mainThread, "帮我把登录页暗色模式修一下", "", "")
	humanMsg.At = now.Add(-15 * time.Minute)
	optCard := sp.addEntryLocked("collie", mainThread, "要顺手补单测吗？", "", "")
	optCard.At = now.Add(-12 * time.Minute)
	optCard.Options = []string{"补单测", "先不补"}
	optCard.Pick = &DecisionPick{State: "picked", Text: "补单测", At: now.Add(-11 * time.Minute)}
	hiddenRouter := sp.addEntryLocked("event", mainThread, "internal router reload state", routerName, "info")
	hiddenRouter.At = now.Add(-10 * time.Minute)

	// Worker with a human origin.
	wHuman := &Worker{Name: "wk-human", ID: "w_human_1", Kind: "claude", Thread: mainThread, OriginEntry: humanMsg.ID, Status: workerStatusWorking}
	sp.st.Workers[wHuman.Name] = wHuman
	// Worker without a human origin (e.g. background/cron worker).
	wCron := &Worker{Name: "wk-cron", ID: "w_cron_1", Kind: "claude", Thread: mainThread, Status: workerStatusWorking}
	sp.st.Workers[wCron.Name] = wCron

	tHuman := &Trigger{ID: "t-human", Source: "chat", Thread: mainThread, From: "you", Ref: humanMsg.ID, Text: humanMsg.Text, At: now.Add(-15 * time.Minute), Status: "delivered"}
	tPick := &Trigger{ID: "t-pick", Source: "chat", Thread: mainThread, From: "you", Ref: optCard.ID, Text: "补单测", At: now.Add(-11 * time.Minute), Status: "delivered"}
	tFeishu := &Trigger{
		ID: "t-feishu", Source: "webhook:feishu", Thread: mainThread, From: "林同学", Ref: "oc_1",
		Text: "群反馈原文", At: now.Add(-10 * time.Minute), Status: "delivered",
		Meta: map[string]string{triggerMetaKind: feishuTriggerGroupFeedback, triggerMetaSummary: "按钮对比度太低"},
	}
	tWatchdogHuman := &Trigger{
		ID: "t-wd-human", Source: "system", Thread: mainThread, From: "watchdog", Ref: wHuman.Name,
		Text: "watchdog: worker wk-human no progress for 15m ('working'). Check `collie show wk-human`.",
		At:   now.Add(-5 * time.Minute), Status: "delivered",
		Meta: map[string]string{triggerMetaKind: workerTriggerWatchdog, triggerMetaWorkerID: wHuman.ID, triggerMetaSummary: "worker wk-human no progress for 15m ('working')."},
	}
	tWatchdogCron := &Trigger{
		ID: "t-wd-cron", Source: "system", Thread: mainThread, From: "watchdog", Ref: wCron.Name,
		Text: "watchdog: worker wk-cron stuck in 'starting' for 120s. Check `collie show wk-cron`.",
		At:   now.Add(-4 * time.Minute), Status: "delivered",
		Meta: map[string]string{triggerMetaKind: workerTriggerWatchdog, triggerMetaWorkerID: wCron.ID, triggerMetaSummary: "worker wk-cron stuck in 'starting' for 120s."},
	}
	tSystemBare := &Trigger{
		ID: "t-sys-bare", Source: "system", Thread: mainThread, From: "candidate", Ref: "",
		Text: "candidate queue_id=q_981 internal health probe failed",
		At:   now.Add(-3 * time.Minute), Status: "delivered",
	}
	tTimer := &Trigger{
		ID: "t-timer", Source: "timer", Thread: mainThread, From: "timer", Ref: "tm-1",
		Text: "每隔 15 分钟检查 worker:wk-cron 进展并执行 collie status",
		At:   now.Add(-2 * time.Minute), Status: "delivered",
	}
	tWorkerTurn := sp.ingestWorkerTurnLocked(wHuman, "internal turn end output")
	tWorkerTurn.Status = "delivered"

	sp.st.Triggers = append(sp.st.Triggers, tHuman, tPick, tFeishu, tWatchdogHuman, tWatchdogCron, tSystemBare, tTimer)
	sp.mu.Unlock()

	// 1. Human chat / option pick / external human message keep display preview.
	eHuman, warn := sp.Reply(mainThread, "收到，这就处理。", tHuman.ID, nil)
	if warn != "" || eHuman.Re == nil || eHuman.Re.Entry != humanMsg.ID || eHuman.Re.Who != "你" || eHuman.Re.Text != humanMsg.Text {
		t.Fatalf("human reply quote = (%+v, warn=%q), want human preview preserved", eHuman.Re, warn)
	}
	ePick, warn := sp.Reply(mainThread, "好的，会补上单测。", tPick.ID, nil)
	if warn != "" || ePick.Re == nil || ePick.Re.Entry != optCard.ID || ePick.Re.Who != "你选择了" || !strings.Contains(ePick.Re.Text, "补单测") {
		t.Fatalf("pick reply quote = (%+v, warn=%q), want pick preview preserved", ePick.Re, warn)
	}
	eFeishu, warn := sp.Reply(mainThread, "收到反馈，排期修复。", tFeishu.ID, nil)
	if warn != "" || eFeishu.Re == nil || eFeishu.Re.Who != "群反馈·林同学" || !strings.Contains(eFeishu.Re.Text, "按钮对比度太低") {
		t.Fatalf("feishu reply quote = (%+v, warn=%q), want external human preview preserved", eFeishu.Re, warn)
	}

	// 2. system/watchdog for a human-origin worker: dereferences to human message, keeps ReportWorkers, settles trigger.
	eWdHuman, warn := sp.Reply(mainThread, "检查过任务进度，仍在正常执行。", tWatchdogHuman.ID, nil)
	if warn != "" {
		t.Fatalf("watchdog(human) unexpected warn: %q", warn)
	}
	if eWdHuman.Re == nil || eWdHuman.Re.Entry != humanMsg.ID || eWdHuman.Re.Who != "你" || eWdHuman.Re.Text != humanMsg.Text {
		t.Fatalf("watchdog(human) quote = %+v, want dereferenced human quote without alert text", eWdHuman.Re)
	}
	if strings.Contains(eWdHuman.Re.Text, "watchdog") || strings.Contains(eWdHuman.Re.Text, "no progress") {
		t.Fatalf("watchdog(human) leaked raw alert text: %+v", eWdHuman.Re)
	}
	if len(eWdHuman.ReportWorkers) != 1 || eWdHuman.ReportWorkers[0].Name != wHuman.Name {
		t.Fatalf("watchdog(human) ReportWorkers = %+v, want [%s]", eWdHuman.ReportWorkers, wHuman.Name)
	}
	if sp.routerHandledTriggers[tWatchdogHuman.ID].IsZero() {
		t.Fatalf("watchdog(human) trigger was not marked handled")
	}

	// 3. system/watchdog for a worker with NO human origin: never leaks raw alert text; settles trigger & keeps worker attribution.
	eWdCron, warn := sp.Reply(mainThread, "后台巡检任务启动超时，已记录。", tWatchdogCron.ID, nil)
	if warn != "" {
		t.Fatalf("watchdog(cron) unexpected warn: %q", warn)
	}
	if eWdCron.Re == nil || eWdCron.Re.Text != "" || eWdCron.Re.Worker != wCron.Name || eWdCron.Re.WorkerID != wCron.ID {
		t.Fatalf("watchdog(cron) quote = %+v, want empty Text with preserved worker attribution", eWdCron.Re)
	}
	if len(eWdCron.ReportWorkers) != 1 || eWdCron.ReportWorkers[0].Name != wCron.Name {
		t.Fatalf("watchdog(cron) ReportWorkers = %+v, want [%s]", eWdCron.ReportWorkers, wCron.Name)
	}
	if sp.routerHandledTriggers[tWatchdogCron.ID].IsZero() {
		t.Fatalf("watchdog(cron) trigger was not marked handled")
	}

	// 4. Bare internal system trigger (no worker, no human origin): settles trigger, nil quote, no bogus warning.
	eSysBare, warn := sp.Reply(mainThread, "已处理内部事件。", tSystemBare.ID, nil)
	if warn != "" {
		t.Fatalf("bare system trigger unexpected warn: %q", warn)
	}
	if eSysBare.Re != nil {
		t.Fatalf("bare system trigger quote = %+v, want nil", eSysBare.Re)
	}
	if sp.routerHandledTriggers[tSystemBare.ID].IsZero() {
		t.Fatalf("bare system trigger was not marked handled")
	}

	// 5. Timer trigger: keeps "定时" tag but never leaks raw timer prompt.
	eTimer, warn := sp.Reply(mainThread, "巡检结果正常。", tTimer.ID, nil)
	if warn != "" {
		t.Fatalf("timer trigger unexpected warn: %q", warn)
	}
	if eTimer.Re == nil || eTimer.Re.Who != "定时" || eTimer.Re.Text != "" {
		t.Fatalf("timer trigger quote = %+v, want Who=定时 Text=\"\"", eTimer.Re)
	}
	if sp.routerHandledTriggers[tTimer.ID].IsZero() {
		t.Fatalf("timer trigger was not marked handled")
	}

	// 6. Hidden non-worker event entry (router info row): never leaks internal event text.
	sp.mu.Lock()
	qRouter := sp.quoteLocked(hiddenRouter.ID)
	sp.mu.Unlock()
	if qRouter != nil {
		t.Fatalf("hidden router event quote = %+v, want nil", qRouter)
	}

	// 7. Worker internal turn-end trigger with human origin: dereferences to human message, keeps ReportWorkers.
	eWorker, warn := sp.Reply(mainThread, "暗色模式已修完。", tWorkerTurn.ID, nil)
	if warn != "" || eWorker.Re == nil || eWorker.Re.Entry != humanMsg.ID || eWorker.Re.Who != "你" || eWorker.Re.Text != humanMsg.Text {
		t.Fatalf("worker turn quote = (%+v, warn=%q), want human-origin deref", eWorker.Re, warn)
	}
	if len(eWorker.ReportWorkers) != 1 || eWorker.ReportWorkers[0].Name != wHuman.Name {
		t.Fatalf("worker turn ReportWorkers = %+v, want [%s]", eWorker.ReportWorkers, wHuman.Name)
	}
}
