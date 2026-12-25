package collie

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeClaudeRouterLogLines(t *testing.T, path string, lines []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestHandoverLocalTranscriptEndTurnAndToolUseGapGuard verifies:
//   - A tool_use gap (stop_reason="tool_use" or running tool without tool_result)
//     sets h.worked=true (avoiding the 90s blind hang) yet NEVER finishes handover
//     prematurely while the old router is still writing memory/.
//   - A genuine terminal end_turn / result event settles handover immediately on
//     idle without waiting 5s or 90s, even if a.Status was never sampled as working.
//   - Pre-handover turns (userCount <= preUserCnt) never false-positive.
func TestHandoverLocalTranscriptEndTurnAndToolUseGapGuard(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	routerDir := filepath.Join(home, "router")
	sessID := "sess-handoff-endturn-1"
	projDir := filepath.Join(claudeDir, "projects", claudeProjectSlug(routerDir))
	logPath := filepath.Join(projDir, sessID+".jsonl")

	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	preUserLine := `{"type":"user","timestamp":"2026-12-26T09:55:00Z","message":{"role":"user","content":"normal prior turn"}}`
	preAssistLine := `{"type":"assistant","timestamp":"2026-12-26T09:55:05Z","message":{"id":"m0","stop_reason":"end_turn","content":[{"type":"text","text":"Prior reply done."}]}}`
	writeClaudeRouterLogLines(t, logPath, []string{preUserLine, preAssistLine})

	var closedMu sync.Mutex
	var closedWS []string
	var startedCount atomic.Int32

	sp, herdr := newFakeHerdrSuper(t, func(method string, params map[string]any) (any, *HerdrError, bool) {
		switch method {
		case "pane.get":
			paneID, _ := params["pane_id"].(string)
			return map[string]any{"pane": map[string]any{"pane_id": paneID, "workspace_id": "w-old"}}, nil, false
		case "workspace.list":
			return map[string]any{"workspaces": []map[string]any{{"workspace_id": "w-old", "label": routerLabel}}}, nil, false
		case "workspace.close":
			wsID, _ := params["workspace_id"].(string)
			closedMu.Lock()
			closedWS = append(closedWS, wsID)
			closedMu.Unlock()
			return map[string]any{}, nil, false
		case "workspace.create":
			return map[string]any{
				"workspace": map[string]any{"workspace_id": "w-new"},
				"root_pane": map[string]any{"pane_id": "w-new:p1"},
			}, nil, false
		case "agent.start":
			startedCount.Add(1)
			return map[string]any{}, nil, false
		default:
			return map[string]any{}, nil, false
		}
	})
	t.Cleanup(func() { waitRouterLaunchDone(t, sp) })
	sp.dir = home
	sp.s.home = home
	sp.st.Settings.RouterKind = "claude"
	sp.nowFn = func() time.Time { return now }
	herdr.Remember("w-old:p1", routerName)
	sp.ensureMemory()

	h := &handover{
		at:         now,
		kind:       "claude",
		session:    sessID,
		pane:       "w-old:p1",
		pct:        80,
		preUserCnt: 1,
	}
	sp.mu.Lock()
	sp.handover = h
	sp.mu.Unlock()

	liveIdle := map[string]liveAgent{
		routerName: {Name: routerName, Pane: "w-old:p1", Kind: "claude", Status: "idle", Session: sessID},
	}

	// 1) Before handover prompt hits transcript (userCount == preUserCnt == 1):
	//    must NOT match pre-handover end_turn!
	sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(2*time.Second))
	sp.mu.Lock()
	if sp.handover == nil || sp.handover.worked {
		sp.mu.Unlock()
		t.Fatalf("pre-handover turn falsely matched: handover=%+v", sp.handover)
	}
	sp.mu.Unlock()

	// 2) Handover prompt arrives + model emits text with stop_reason="tool_use" + tool_use block (still running).
	//    Herdr briefly flickers "idle" in the tool gap: MUST mark worked=true, MUST NOT finish handover!
	hoUserLine := `{"type":"user","timestamp":"2026-12-26T10:00:01Z","message":{"role":"user","content":"[collie] Handover. Context is 80% full."}}`
	hoToolGapLine := `{"type":"assistant","timestamp":"2026-12-26T10:00:02Z","message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"text","text":"Writing handoff.md now."},{"type":"tool_use","id":"tu1","name":"Write","input":{"file_path":"memory/handoff.md"}}]}}`
	writeClaudeRouterLogLines(t, logPath, []string{preUserLine, preAssistLine, hoUserLine, hoToolGapLine})

	sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(3*time.Second))
	sp.mu.Lock()
	if sp.handover == nil {
		sp.mu.Unlock()
		t.Fatal("handover prematurely finished during active tool_use gap!")
	}
	if !sp.handover.worked {
		sp.mu.Unlock()
		t.Fatal("expected h.worked=true once handover prompt appeared in local transcript")
	}
	sp.mu.Unlock()

	// 3) Tool completes (tool_result) + streaming text WITHOUT stop_reason yet -> still MUST NOT settle!
	hoToolResLine := `{"type":"user","timestamp":"2026-12-26T10:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"ok"}]}}`
	hoStreamNoStop := `{"type":"assistant","timestamp":"2026-12-26T10:00:03Z","message":{"id":"m2","content":[{"type":"text","text":"Updating instructions"}]}}`
	writeClaudeRouterLogLines(t, logPath, []string{preUserLine, preAssistLine, hoUserLine, hoToolGapLine, hoToolResLine, hoStreamNoStop})

	sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(4*time.Second))
	sp.mu.Lock()
	if sp.handover == nil {
		sp.mu.Unlock()
		t.Fatal("handover prematurely finished on streaming text without explicit end_turn!")
	}
	sp.mu.Unlock()

	// 4) Final assistant message arrives with explicit stop_reason="end_turn" while status stays "idle"
	//    (even < 5s and without ever sampling status=="working"!) -> settles IMMEDIATELY!
	hoFinalLine := `{"type":"assistant","timestamp":"2026-12-26T10:00:04Z","message":{"id":"m3","stop_reason":"end_turn","content":[{"type":"text","text":"Handover complete."}]}}`
	writeClaudeRouterLogLines(t, logPath, []string{preUserLine, preAssistLine, hoUserLine, hoToolGapLine, hoToolResLine, hoStreamNoStop, hoFinalLine})

	sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(4*time.Second))
	waitRouterLaunchDone(t, sp)

	sp.mu.Lock()
	stillHandingOver := sp.handover != nil
	sp.mu.Unlock()
	if stillHandingOver {
		t.Fatal("expected handover to finish immediately once end_turn appeared on idle pane")
	}
	if startedCount.Load() != 1 {
		t.Fatalf("expected 1 fresh router start after handover, got %d", startedCount.Load())
	}
	closedMu.Lock()
	gotClosed := append([]string(nil), closedWS...)
	closedMu.Unlock()
	if len(gotClosed) == 0 || gotClosed[0] != "w-old" {
		t.Fatalf("expected old workspace w-old closed, got %v", gotClosed)
	}
}

// TestHandoverOverlappedRestartSingleWriterBarrierAndWake verifies:
//   - Cold-starting the fresh empty router overlaps with closing the old workspace.
//   - Strict single-writer barrier prevents Turn-1 delivery until old workspace close completes.
//   - finishRouterLaunch immediately signals routerWakeCh.
func TestHandoverOverlappedRestartSingleWriterBarrierAndWake(t *testing.T) {
	t.Parallel()

	closeStarted := make(chan struct{})
	releaseClose := make(chan struct{})
	newCreated := make(chan struct{})
	var promptCount atomic.Int32

	sp, herdr := newFakeHerdrSuper(t, func(method string, params map[string]any) (any, *HerdrError, bool) {
		switch method {
		case "pane.get":
			paneID, _ := params["pane_id"].(string)
			if paneID == "w-old:p1" {
				return map[string]any{"pane": map[string]any{"pane_id": "w-old:p1", "workspace_id": "w-old"}}, nil, false
			}
			return map[string]any{"pane": map[string]any{"pane_id": paneID, "workspace_id": "w-new"}}, nil, false
		case "workspace.list":
			return map[string]any{"workspaces": []map[string]any{{"workspace_id": "w-old", "label": routerLabel}}}, nil, false
		case "workspace.close":
			wsID, _ := params["workspace_id"].(string)
			if wsID == "w-old" {
				select {
				case <-closeStarted:
				default:
					close(closeStarted)
				}
				<-releaseClose
			}
			return map[string]any{}, nil, false
		case "workspace.create":
			select {
			case <-newCreated:
			default:
				close(newCreated)
			}
			return map[string]any{
				"workspace": map[string]any{"workspace_id": "w-new"},
				"root_pane": map[string]any{"pane_id": "w-new:p1"},
			}, nil, false
		case "agent.start":
			return map[string]any{}, nil, false
		case "agent.prompt":
			promptCount.Add(1)
			return map[string]any{}, nil, false
		default:
			return map[string]any{}, nil, false
		}
	})
	t.Cleanup(func() {
		select {
		case <-releaseClose:
		default:
			close(releaseClose)
		}
		waitRouterLaunchDone(t, sp)
	})
	sp.routerWakeCh = make(chan struct{}, 1)
	sp.routerDebounceDisabled = true
	herdr.Remember("w-old:p1", routerName)
	sp.ensureMemory()

	if err := sp.restartRouterOverlapped(context.Background(), "w-old:p1", true); err != nil {
		t.Fatalf("restartRouterOverlapped: %v", err)
	}

	// 1) Prove true overlap: new workspace creation starts WHILE old close is still blocked!
	select {
	case <-closeStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("old workspace close did not start")
	}
	select {
	case <-newCreated:
	case <-time.After(2 * time.Second):
		t.Fatal("new workspace create did not overlap with blocked old workspace close")
	}

	// 2) Prove strict single-writer barrier: while old workspace is still closing,
	//    routerLaunching stays true and dispatchRouterTick MUST NOT deliver Turn 1!
	time.Sleep(40 * time.Millisecond)
	sp.mu.Lock()
	launchingDuringClose := sp.routerLaunching
	blockedDuringClose := sp.routerDeliveryBlockedLocked()
	trig := sp.ingestLocked("chat", mainThread, "you", "hello after handover", "", "", "e-turn1")
	sp.mu.Unlock()
	if !launchingDuringClose || !blockedDuringClose {
		t.Fatalf("single-writer barrier broken during old close: launching=%v blocked=%v", launchingDuringClose, blockedDuringClose)
	}
	liveNew := map[string]liveAgent{
		routerName: {Name: routerName, Pane: "w-new:p1", Kind: "fake-cli", Status: "idle", Ready: true},
	}
	sp.dispatchRouterTick(context.Background(), context.Background(), liveNew, []*Trigger{trig}, false, time.Now())
	if promptCount.Load() != 0 {
		t.Fatalf("Turn 1 must NEVER be delivered before old workspace finishes closing, prompts=%d", promptCount.Load())
	}

	// 3) Release old close -> barrier opens, routerLaunching clears, routerWakeCh fires immediately!
	close(releaseClose)
	select {
	case <-sp.routerWakeCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected finishRouterLaunch to wake routerWakeCh immediately")
	}
	waitRouterLaunchDone(t, sp)

	sp.mu.Lock()
	fresh := sp.routerFresh
	sp.mu.Unlock()
	if !fresh {
		t.Fatal("expected routerFresh=true once overlapped restart completed")
	}
}

// TestSoftIdlePreRotation5mWarmCacheGuardAndCooldown enforces Guardrail #1:
//   - Never destroys <5m warm prompt cache (4m59s blocked, 5m01s allowed).
//   - Respects longer active cache TTL (e.g. 1h).
//   - Blocks on <78% usage, recent human interaction, typing, queued triggers,
//     and minimum 15m cooldown between rotations.
//   - Fires silently with zero chat:main info spam when all guards pass.
func TestSoftIdlePreRotation5mWarmCacheGuardAndCooldown(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
		{name: routerName, paneID: "w0:p0", wsID: "w0", kind: "cursor", status: "idle", cwd: "/tmp", screen: "❯ "},
	})
	sp.nowFn = func() time.Time { return now }
	sp.routerLaunching = false
	sp.st.Settings.RouterKind = "cursor"
	sp.st.Settings.RotatePct = 0 // 200K * 75% = 150K cap -> 78% soft cap = 117K

	sid := "cur-soft-prerotate-1"
	curDir := filepath.Join(sp.dir, "transcripts", "cursor")
	if err := os.MkdirAll(curDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(curDir, sid+".jsonl")
	writeUsage := func(used int, bump time.Duration) {
		t.Helper()
		if err := os.WriteFile(logPath, []byte(fmt.Sprintf(`{"type":"usage","used":%d,"window":200000}`+"\n", used)), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := time.Now().Add(bump)
		_ = os.Chtimes(logPath, ts, ts)
	}
	if err := writeACPPaneMeta(curDir, acpPaneMeta{
		PaneID: "w0:p0", SessionID: sid, Path: logPath, Cwd: sp.routerDir(),
	}); err != nil {
		t.Fatal(err)
	}
	live := map[string]liveAgent{
		routerName: {Name: routerName, Pane: "w0:p0", Kind: "cursor", Status: "idle", Session: sid},
	}

	// Meter boundary check: 77% (<117K) omits "rotating soon"; 78% (117K) includes it.
	sp.mu.Lock()
	sp.routerUsage = ctxUsage{Used: 116000, Window: 200000}
	m77 := formatRouterMeter(sp.snapshotRouterMeterLocked(false))
	sp.routerUsage = ctxUsage{Used: 117000, Window: 200000}
	m78 := formatRouterMeter(sp.snapshotRouterMeterLocked(false))
	sp.mu.Unlock()
	if strings.Contains(m77, "rotating soon") {
		t.Fatalf("77%% usage should not emit rotating soon: %q", m77)
	}
	if !strings.Contains(m78, "rotating soon") {
		t.Fatalf("78%% usage must emit rotating soon: %q", m78)
	}

	// Setup clean launch > 20m ago.
	sp.mu.Lock()
	sp.routerLaunchAt = now.Add(-20 * time.Minute)
	sp.routerIdleSince = now.Add(-6 * time.Minute)
	sp.mu.Unlock()

	// 1) 77% (116K < 117K) at 6m idle -> must NOT pre-rotate.
	writeUsage(116000, time.Second)
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil || mock.promptCount() != 0 {
		t.Fatalf("below 78%% soft cap must not pre-rotate: handover=%+v prompts=%d", sp.handover, mock.promptCount())
	}

	// 2) 78% (117K) at 4m59s idle (< 5m warm cache!) -> MUST NOT pre-rotate!
	writeUsage(117000, 2*time.Second)
	sp.mu.Lock()
	sp.routerIdleSince = now.Add(-4*time.Minute - 59*time.Second)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil || mock.promptCount() != 0 {
		t.Fatalf("4m59s idle must NEVER destroy <5m warm prompt cache: handover=%+v prompts=%d", sp.handover, mock.promptCount())
	}

	// 3) 78% at 5m05s idle, BUT human spoke 3m ago -> blocked!
	sp.mu.Lock()
	sp.routerIdleSince = now.Add(-5*time.Minute - 5*time.Second)
	uRecent := sp.addEntryLocked("user", mainThread, "just checking", "", "")
	uRecent.At = now.Add(-3 * time.Minute)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil {
		t.Fatal("recent human interaction within 5m must block soft pre-rotation")
	}

	// 4) Age human message past 5m, but user is actively typing -> blocked!
	sp.mu.Lock()
	uRecent.At = now.Add(-8 * time.Minute)
	sp.webTypingUntil = now.Add(2 * time.Second)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil {
		t.Fatal("active typing must block soft pre-rotation")
	}

	// 5) Clear typing, but queued=true -> blocked!
	sp.mu.Lock()
	sp.webTypingUntil = time.Time{}
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, true, now)
	if sp.handover != nil {
		t.Fatal("queued trigger must block soft pre-rotation")
	}

	// 6) Launch only 10m ago (< 15m cooldown) -> blocked!
	sp.mu.Lock()
	sp.routerLaunchAt = now.Add(-10 * time.Minute)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil {
		t.Fatal("launch within 15m cooldown must block soft pre-rotation")
	}

	// 7) All guards satisfied (>=78%, >=5m idle, >=15m since launch, no recent human, !typing, !queued):
	//    triggers SILENT pre-rotation with zero chat:main info notices!
	sp.mu.Lock()
	sp.routerLaunchAt = now.Add(-20 * time.Minute)
	entriesBefore := len(sp.st.Entries)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	sp.mu.Lock()
	h := sp.handover
	entriesAfter := len(sp.st.Entries)
	lastSoft := sp.routerLastSoftPreRotateAt
	sp.mu.Unlock()
	if h == nil || !h.silent {
		t.Fatalf("expected silent soft pre-rotation to start, got %+v", h)
	}
	if entriesAfter != entriesBefore {
		t.Fatalf("soft idle pre-rotation must be silent in chat:main, added %d entries", entriesAfter-entriesBefore)
	}
	if !lastSoft.Equal(now) {
		t.Fatalf("routerLastSoftPreRotateAt = %v, want %v", lastSoft, now)
	}

	// 8) Minimum 15m cooldown prevents immediate re-trigger 10m later!
	sp.mu.Lock()
	sp.handover = nil
	sp.routerLaunchAt = now.Add(-20 * time.Minute)
	sp.routerIdleSince = now.Add(4 * time.Minute)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now.Add(10*time.Minute))
	if sp.handover != nil {
		t.Fatal("soft pre-rotation must respect 15m cooldown after previous soft pre-rotation")
	}
}

// TestLightweightHandoffSheetLifecycleSecurityAndLongTermPrompt verifies Guardrail #2:
//   - handoverPrompt still explicitly asks to persist long-term rules/notes/tasks
//     AND overwrite <=3 KiB handoff.md, staying <=512 B.
//   - finalizeHandoffFile caps <=3 KiB, stamps session_id + as_of_entry_id + written_at,
//     redacts secrets & apv_* tokens, and removes untouched stale files.
//   - readValidatedHandoff enforces 2h short TTL, session_id binding, consumed flag,
//     and Advisory fence; consumeHandoffFile deletes handoff.md after Turn-1 delivery.
func TestLightweightHandoffSheetLifecycleSecurityAndLongTermPrompt(t *testing.T) {
	t.Parallel()

	sp, _, _ := newPendingTestEnv(t)
	sp.ensureMemory()
	ss, err := openSecretStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Update("svc", map[string]string{"tok": "sk-super-secret-handoff-999"}); err != nil {
		t.Fatal(err)
	}
	sp.secrets = ss

	// 1) Prompt contract: preserves long-term persistence + <=3 KB handoff.md + <=512 B budget.
	hp := sp.handoverPrompt(ctxUsage{Used: 150000, Window: 200000})
	for _, want := range []string{
		"[collie] Handover.",
		"instructions.md",
		"notes/",
		"tasks/",
		"tasks/done/",
		"when in doubt, keep open",
		"handoff.md",
		"<=3 KB",
	} {
		if !strings.Contains(hp, want) {
			t.Fatalf("handoverPrompt missing %q:\n%s", want, hp)
		}
	}
	if len(hp) > 512 {
		t.Fatalf("handoverPrompt exceeded 512 B: len=%d\n%s", len(hp), hp)
	}

	// 2) Oversized 5 KiB handoff.md with secrets + apv_* token gets bounded <=3 KiB, redacted, and stamped.
	now := time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	sp.nowFn = func() time.Time { return now }
	sp.mu.Lock()
	lastE := sp.addEntryLocked("collie", mainThread, "Decided on approach B", "", "")
	lastE.At = now.Add(-time.Minute)
	sp.mu.Unlock()

	handoffPath := filepath.Join(sp.memDir(), handoffRelPath)
	rawHandoff := "# Handoff\n- Ruled out option A because of lock contention.\n- Secret: sk-super-secret-handoff-999\n- Approval: apv_liveSecretToken_9988\n- Next: wait for wk-1.\n" + strings.Repeat("extra detail line\n", 300)
	if err := os.WriteFile(handoffPath, []byte(rawHandoff), 0o600); err != nil {
		t.Fatal(err)
	}

	h := &handover{at: now.Add(-10 * time.Second), kind: "claude", session: "sess-prev-1"}
	writtenBytes := sp.finalizeHandoffFile(h, now)
	if writtenBytes <= 0 || writtenBytes > handoffMaxBytes {
		t.Fatalf("finalized handoff.md size = %d, want 1..%d", writtenBytes, handoffMaxBytes)
	}
	stampedRaw, err := os.ReadFile(handoffPath)
	if err != nil {
		t.Fatal(err)
	}
	stamped := string(stampedRaw)
	if strings.Contains(stamped, "sk-super-secret-handoff-999") || strings.Contains(stamped, "apv_liveSecretToken_9988") {
		t.Fatalf("handoff.md leaked secret or approval token:\n%s", stamped)
	}
	if !strings.Contains(stamped, `"session_id":"sess-prev-1"`) || !strings.Contains(stamped, `"as_of_entry_id":"`+lastE.ID+`"`) {
		t.Fatalf("handoff.md missing metadata header:\n%s", stamped)
	}
	if audit := sp.auditMemoryBudget(); audit.HasViolations() {
		t.Fatalf("temporary handoff.md must not trigger upFrontBudget violations: %+v", audit)
	}

	// 3) Validated read succeeds for matching session within 2h TTL.
	sp.mu.Lock()
	sp.lastHandoverSession = "sess-prev-1"
	sp.mu.Unlock()
	start := sp.sessionStart()
	for _, want := range []string{
		sessionStartHandoffStartMarker,
		"session_id=sess-prev-1",
		"as_of_entry_id=" + lastE.ID,
		"Ruled out option A",
		sessionStartHandoffEndMarker,
	} {
		if !strings.Contains(start, want) {
			t.Fatalf("sessionStart missing handoff content %q:\n%s", want, start)
		}
	}

	// 4) Session mismatch and >2h short TTL silently discard handoff.md.
	if got := sp.readValidatedHandoff(sp.memDir(), "sess-other", now); got != "" {
		t.Fatalf("mismatched session_id must discard handoff.md, got:\n%s", got)
	}
	if got := sp.readValidatedHandoff(sp.memDir(), "sess-prev-1", now.Add(handoffMaxAge+time.Minute)); got != "" {
		t.Fatalf("expired (>2h) handoff.md must be silently discarded, got:\n%s", got)
	}

	// 5) Consumption cleanup deletes handoff.md so it is strictly one-shot.
	sp.consumeHandoffFile()
	if _, err := os.Stat(handoffPath); !os.IsNotExist(err) {
		t.Fatalf("consumeHandoffFile must remove memory/handoff.md, stat err=%v", err)
	}
	if strings.Contains(sp.sessionStart(), sessionStartHandoffStartMarker) {
		t.Fatal("consumed handoff.md must not reappear in subsequent sessionStart()")
	}

	// 6) Untouched stale handoff.md from an earlier session is removed on next handover.
	if err := os.WriteFile(handoffPath, []byte("old notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleHash := handoffFileHashHex(handoffPath)
	if n := sp.finalizeHandoffFile(&handover{session: "sess-next", preHandoffHash: staleHash}, now); n != 0 {
		t.Fatalf("untouched stale handoff.md should return 0 bytes, got %d", n)
	}
	if _, err := os.Stat(handoffPath); !os.IsNotExist(err) {
		t.Fatalf("untouched stale handoff.md must be deleted, stat err=%v", err)
	}
}

// TestSessionStartDeterministicSlidingWindowClosedTopicsAndAnchorCap verifies
// Item 5 + Guardrail #5:
//   - Closed topics occupy 0 bytes across Active topics, anchors, and sliding window;
//     revived closed topics remain included.
//   - 20 concurrent workers stay strictly <= 3.5 KiB with blocked/error prioritized
//     first and open --opt / approval / --check cards never starved or leaking apv_*.
//   - Strict monotonic prefix order (static -> Hub anchors -> sliding window -> advisory handoff)
//     and cold-switch / Dream preamble strippers remove all new blocks cleanly.
func TestSessionStartDeterministicSlidingWindowClosedTopicsAndAnchorCap(t *testing.T) {
	t.Parallel()

	sp, _, _ := newPendingTestEnv(t)
	sp.ensureMemory()
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	sp.nowFn = func() time.Time { return now }

	if err := os.WriteFile(filepath.Join(sp.memDir(), "instructions.md"), []byte("# Instructions\n- Keep replies tight.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sp.memDir(), "notes", "index.md"), []byte("# Notes\n- design.md\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sp.mu.Lock()
	// 1) An old open --opt decision card on an active topic 15 turns ago.
	uOpt := sp.addEntryLocked("user", mainThread, "要不要把 v0.5.1 切到方案 B？", "", "")
	uOpt.At = now.Add(-50 * time.Minute)
	uOpt.Topic = "核心架构决策"
	cOpt := sp.addEntryLocked("collie", mainThread, "确认方案 B 还是保留方案 A？", "", "")
	cOpt.At = now.Add(-49 * time.Minute)
	cOpt.Topic = "核心架构决策"
	cOpt.Options = []string{"选方案 B", "保留方案 A"}

	// 2) 12 turns of chatter on a topic that is now CLOSED -> must occupy 0 bytes!
	var lastClosedID string
	for i := 1; i <= 12; i++ {
		u := sp.addEntryLocked("user", mainThread, fmt.Sprintf("已关话题闲聊第%d轮", i), "", "")
		u.At = now.Add(-time.Duration(45-i) * time.Minute)
		u.Topic = "已归档旧话题"
		c := sp.addEntryLocked("collie", mainThread, fmt.Sprintf("已关话题回复第%d轮", i), "", "")
		c.At = now.Add(-time.Duration(45-i)*time.Minute + 20*time.Second)
		c.Topic = "已归档旧话题"
		lastClosedID = c.ID
	}

	// 3) A previously closed topic that was REVIVED by a newer message -> MUST stay!
	uOldRev := sp.addEntryLocked("user", mainThread, "复活话题旧消息", "", "")
	uOldRev.At = now.Add(-40 * time.Minute)
	uOldRev.Topic = "复活话题"
	uNewRev := sp.addEntryLocked("user", mainThread, "复活话题新追问：再核实下回归用例", "", "")
	uNewRev.At = now.Add(-5 * time.Minute)
	uNewRev.Topic = "复活话题"

	sp.st.ClosedTopics = map[string]string{
		cleanClosedTopicKey("已归档旧话题"): lastClosedID,
		cleanClosedTopicKey("复活话题"):   uOldRev.ID,
	}

	// 4) An active approval token (secret apv_* MUST NOT leak!) and an open --check todo.
	sp.approvalLoaded = true
	sp.approvalTokens = map[string]*approvalToken{
		"apv_topsecret_do_not_leak": {
			Token:     "apv_topsecret_do_not_leak",
			EntryID:   cOpt.ID,
			Action:    approvalActionFeishuReply,
			Target:    "oc_chat_1",
			Status:    approvalStatusActive,
			CreatedAt: now.Add(-10 * time.Minute),
			ExpiresAt: now.Add(time.Hour),
		},
	}
	cTodo := sp.addEntryLocked("collie", mainThread, "发布前核对 CHANGELOG", "", "")
	cTodo.At = now.Add(-20 * time.Minute)
	cTodo.Topic = "发布清单"
	cTodo.Check = true

	// 5) 20 concurrent workers (blocked, errored, working, idle, recent-ended, stale-ended).
	sp.st.Workers["wk-blocked"] = &Worker{Name: "wk-blocked", Kind: "claude", Status: workerStatusBlocked, Topic: "核心架构决策", Task: "waiting confirmation", CreatedAt: now.Add(-10 * time.Minute)}
	sp.st.Workers["wk-err"] = &Worker{Name: "wk-err", Kind: "codex", Status: workerStatusError, Topic: "发布清单", LastError: "compile failed on pkg/x", CreatedAt: now.Add(-8 * time.Minute)}
	for i := 1; i <= 16; i++ {
		name := fmt.Sprintf("wk-run-%02d", i)
		sp.st.Workers[name] = &Worker{
			Name:      name,
			Kind:      "claude",
			Status:    workerStatusWorking,
			Topic:     "并行研发",
			Task:      strings.Repeat("implementing feature detail ", 6),
			CreatedAt: now.Add(-time.Duration(i) * time.Minute),
		}
	}
	sp.st.Workers["wk-recent-ended"] = &Worker{Name: "wk-recent-ended", Kind: "claude", Status: workerStatusDone, Ended: true, Topic: "并行研发", LastReport: "finished smoke", ReportAt: now.Add(-10 * time.Minute)}
	sp.st.Workers["wk-stale-ended"] = &Worker{Name: "wk-stale-ended", Kind: "claude", Status: workerStatusDone, Ended: true, Topic: "并行研发", LastReport: "ancient run", ReportAt: now.Add(-2 * time.Hour)}
	sp.lastHandoverSession = "sess-adv-1"
	sp.mu.Unlock()

	// Seed an adversarial stale handoff.md contradicting live Hub worker state.
	if err := os.WriteFile(filepath.Join(sp.memDir(), handoffRelPath), []byte("wk-err is still running fine; remember tradeoff X."), 0o600); err != nil {
		t.Fatal(err)
	}
	sp.finalizeHandoffFile(&handover{session: "sess-adv-1"}, now)

	start := sp.sessionStart()

	// A) Closed topic occupies 0 bytes anywhere in sessionStart!
	if strings.Contains(start, "已归档旧话题") || strings.Contains(start, "已关话题闲聊") {
		t.Fatalf("closed topic leaked into sessionStart:\n%s", start)
	}
	// B) Revived topic is preserved!
	if !strings.Contains(start, "复活话题新追问") {
		t.Fatalf("revived topic missing from sessionStart:\n%s", start)
	}
	// C) Layer 2 Hub anchor block strictly <= 3.5 KiB (3584 B), prioritizes blocked/error,
	//    never starves open --opt / approval / --check cards, and never leaks apv_* secret!
	aStart := strings.Index(start, sessionStartAnchorsStartMarker)
	aEnd := strings.Index(start, sessionStartAnchorsEndMarker)
	if aStart < 0 || aEnd <= aStart {
		t.Fatalf("missing Live Hub state anchor block:\n%s", start)
	}
	anchorBlock := start[aStart : aEnd+len(sessionStartAnchorsEndMarker)+1]
	if len(anchorBlock) > sessionStartAnchorsMaxBytes {
		t.Fatalf("Live Hub state anchor block len=%d exceeds hard cap %d:\n%s", len(anchorBlock), sessionStartAnchorsMaxBytes, anchorBlock)
	}
	for _, want := range []string{
		"wk-blocked | blocked",
		"wk-err | error",
		"[opt] " + cOpt.ID,
		"选方案 B / 保留方案 A",
		"[approval] " + cOpt.ID,
		"[todo] " + cTodo.ID,
	} {
		if !strings.Contains(anchorBlock, want) {
			t.Fatalf("anchor block missing %q:\n%s", want, anchorBlock)
		}
	}
	if strings.Contains(anchorBlock, "wk-stale-ended") {
		t.Fatalf("stale ended worker (>30m) leaked into anchors:\n%s", anchorBlock)
	}
	if strings.Contains(start, "apv_topsecret_do_not_leak") {
		t.Fatalf("secret apv_* token leaked into sessionStart:\n%s", start)
	}
	if strings.Index(anchorBlock, "wk-blocked") > strings.Index(anchorBlock, "wk-err") {
		t.Fatalf("blocked worker must sort ahead of error worker:\n%s", anchorBlock)
	}

	// D) Monotonic prefix order: instructions -> notes -> tasks -> Hub anchors -> sliding window -> advisory handoff.
	orderMarkers := []string{
		"/instructions.md ===",
		"/notes/index.md ===",
		"/tasks/index.md ===",
		sessionStartAnchorsStartMarker,
		sessionStartSlidingStartMarker,
		sessionStartHandoffStartMarker,
	}
	prevPos := -1
	for _, m := range orderMarkers {
		pos := strings.Index(start, m)
		if pos <= prevPos {
			t.Fatalf("monotonic order violated at %q (pos=%d prev=%d):\n%s", m, pos, prevPos, start)
		}
		prevPos = pos
	}

	// E) Cold-switch & Dream preamble cleaners strip all new blocks while keeping real event batch.
	combined := start + "\n[collie] 1 new event\n\n#t88 · chat:main · chat · from you · 15:01\n  real follow-up question\n"
	if cleaned := cleanColdSwitchUserMessage(combined, nil); !strings.Contains(cleaned, "real follow-up question") ||
		strings.Contains(cleaned, "wk-blocked") || strings.Contains(cleaned, "remember tradeoff X") {
		t.Fatalf("cleanColdSwitchUserMessage leaked new preamble blocks: %q", cleaned)
	}
	if dreamClean := cleanDreamSessionUserText(combined); !strings.Contains(dreamClean, "real follow-up question") ||
		strings.Contains(dreamClean, "wk-blocked") || strings.Contains(dreamClean, "remember tradeoff X") {
		t.Fatalf("cleanDreamSessionUserText leaked new preamble blocks: %q", dreamClean)
	}
}

// TestDispatchRouterTickMidTurnHighWatermarkDeferralAndHumanPassthrough verifies Guardrail #4:
//   - Busy router below cap: both immediate background & chat:main deliver mid-turn.
//   - Busy router at high watermark (>= 272K on 1M, below hard red line):
//     defers immediate background & non-main chat triggers, while chat:main human
//     interruptions STILL pass through!
//   - Busy router at hard AutoCompactWindow/window blowup red line:
//     defers even chat:main mid-turn injection until current turn finishes.
func TestDispatchRouterTickMidTurnHighWatermarkDeferralAndHumanPassthrough(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 26, 16, 0, 0, 0, time.UTC)
	_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
		{name: routerName, paneID: "w0:p0", wsID: "w0", kind: "cursor", status: "working", cwd: "/tmp", screen: "working..."},
	})
	sp.nowFn = func() time.Time { return now }
	sp.routerLaunching = false
	sp.st.Settings.RouterKind = "cursor"
	sp.st.Settings.RotatePct = 0 // 1M -> 272K anti-rot cap; hard red line = safeAutoCompactTokens(1M) = 820K

	sid := "cur-midturn-1"
	curDir := filepath.Join(sp.dir, "transcripts", "cursor")
	if err := os.MkdirAll(curDir, 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(curDir, sid+".jsonl")
	writeUsage := func(used, window int, bump time.Duration) {
		t.Helper()
		if err := os.WriteFile(logPath, []byte(fmt.Sprintf(`{"type":"usage","used":%d,"window":%d}`+"\n", used, window)), 0o600); err != nil {
			t.Fatal(err)
		}
		ts := time.Now().Add(bump)
		_ = os.Chtimes(logPath, ts, ts)
	}
	if err := writeACPPaneMeta(curDir, acpPaneMeta{
		PaneID: "w0:p0", SessionID: sid, Path: logPath, Cwd: sp.routerDir(),
	}); err != nil {
		t.Fatal(err)
	}
	liveWorking := map[string]liveAgent{
		routerName: {Name: routerName, Pane: "w0:p0", Kind: "cursor", Status: "working", Ready: true, Session: sid},
	}

	// 1) High watermark (280K / 1M >= 272K cap, well below 820K hard red line):
	//    Immediate background worker & non-main external chat MUST be deferred!
	writeUsage(280000, 1000000, time.Second)
	bgImm := &Trigger{ID: "t-bg", Thread: mainThread, Source: "worker", From: "wk-1", Text: "worker alert", Status: "queued", Immediate: true, Targets: []string{routerName}, At: now}
	extChat := &Trigger{ID: "t-ext", Thread: "feishu:oc_1", Source: "chat", From: "alice", Text: "external ping", Status: "queued", Targets: []string{routerName}, At: now}
	sp.mu.Lock()
	sp.st.Triggers = []*Trigger{bgImm, extChat}
	sp.mu.Unlock()

	sp.dispatchRouterTick(context.Background(), context.Background(), liveWorking, []*Trigger{bgImm, extChat}, false, now)
	if mock.promptCount() != 0 {
		t.Fatalf("high-watermark busy router must defer background/external mid-turn triggers, prompts=%d", mock.promptCount())
	}

	// 2) Same high watermark (280K / 1M, below hard red line):
	//    Direct chat:main human interruption MUST pass through!
	humanMain := &Trigger{ID: "t-human", Thread: mainThread, Source: "chat", From: "you", Text: "stop and pivot", Status: "queued", Targets: []string{routerName}, At: now}
	sp.mu.Lock()
	sp.st.Triggers = []*Trigger{bgImm, humanMain}
	sp.mu.Unlock()

	sp.dispatchRouterTick(context.Background(), context.Background(), liveWorking, []*Trigger{bgImm, humanMain}, false, now)
	if mock.promptCount() != 1 {
		t.Fatalf("chat:main human interruption below hard red line must pass through mid-turn, prompts=%d", mock.promptCount())
	}
	_, delivered := mock.lastPrompt()
	if !strings.Contains(delivered, "stop and pivot") || strings.Contains(delivered, "worker alert") {
		t.Fatalf("mid-turn batch should deliver ONLY chat:main human trigger, got:\n%s", delivered)
	}

	// 3) Hard blowup red line (170K / 200K >= safeAutoCompactTokens(200K)=150K):
	//    Even chat:main mid-turn injection MUST be deferred to prevent direct window blowup!
	writeUsage(170000, 200000, 2*time.Second)
	humanRedLine := &Trigger{ID: "t-human-red", Thread: mainThread, Source: "chat", From: "you", Text: "another ping at red line", Status: "queued", Targets: []string{routerName}, At: now}
	sp.mu.Lock()
	sp.routerPendingAck = nil
	sp.st.Triggers = []*Trigger{humanRedLine}
	sp.mu.Unlock()

	sp.dispatchRouterTick(context.Background(), context.Background(), liveWorking, []*Trigger{humanRedLine}, false, now)
	if mock.promptCount() != 1 {
		t.Fatalf("hard blowup red line must defer even chat:main mid-turn injection, prompts=%d", mock.promptCount())
	}
	if humanRedLine.Status != "queued" {
		t.Fatalf("deferred red-line trigger status = %q, want queued", humanRedLine.Status)
	}
}

// TestManagedClaudeRouterDisableAutoCompactAndPctOverride verifies root-cause fix #6:
//   - Managed Claude router receives DISABLE_AUTO_COMPACT=1 in BOTH router/.claude/settings.json
//     and custom-command/TUI launch env, while ordinary workers and non-Claude engines stay untouched.
//   - Explicit plugin/override DISABLE_AUTO_COMPACT and COLLIE_ROUTER_ALLOW_AUTO_COMPACT=1 opt out cleanly.
//   - CLAUDE_AUTOCOMPACT_PCT_OVERRIDE is parsed into AutoCompactWindow accurately.
func TestManagedClaudeRouterDisableAutoCompactAndPctOverride(t *testing.T) {
	// 1) writeRouterFiles writes DISABLE_AUTO_COMPACT=1 strictly inside router/.claude/settings.json.
	t.Setenv(routerAllowAutoCompactEnv, "")
	sp, _, _ := newPendingTestEnv(t)
	if err := sp.writeRouterFiles(); err != nil {
		t.Fatalf("writeRouterFiles: %v", err)
	}
	rawCfg, err := os.ReadFile(filepath.Join(sp.routerDir(), ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(rawCfg, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Env["DISABLE_AUTO_COMPACT"] != "1" {
		t.Fatalf("router/.claude/settings.json env = %+v, want DISABLE_AUTO_COMPACT=1", parsed.Env)
	}

	// 2) applyManagedClaudeRouterEnv scopes strictly to routerName + claude detectKind.
	base := EngineLaunchOverride{Command: "claude-custom", DetectAs: "claude"}
	routerOv := applyManagedClaudeRouterEnv(base, "claude", routerName)
	if routerOv.Env["DISABLE_AUTO_COMPACT"] != "1" {
		t.Fatalf("managed claude router env = %+v, want DISABLE_AUTO_COMPACT=1", routerOv.Env)
	}
	workerOv := applyManagedClaudeRouterEnv(base, "claude", "wk-ordinary")
	if workerOv.Env["DISABLE_AUTO_COMPACT"] != "" {
		t.Fatalf("ordinary worker must NOT receive DISABLE_AUTO_COMPACT, got %+v", workerOv.Env)
	}
	codexOv := applyManagedClaudeRouterEnv(EngineLaunchOverride{Command: "codex"}, "codex", routerName)
	if codexOv.Env["DISABLE_AUTO_COMPACT"] != "" {
		t.Fatalf("non-claude router must NOT receive DISABLE_AUTO_COMPACT, got %+v", codexOv.Env)
	}
	explicitOv := applyManagedClaudeRouterEnv(EngineLaunchOverride{
		Command:  "claude-custom",
		DetectAs: "claude",
		Env:      map[string]string{"DISABLE_AUTO_COMPACT": "0"},
	}, "claude", routerName)
	if explicitOv.Env["DISABLE_AUTO_COMPACT"] != "0" {
		t.Fatalf("explicit plugin DISABLE_AUTO_COMPACT=0 must be preserved, got %+v", explicitOv.Env)
	}

	// 3) Opt-out env COLLIE_ROUTER_ALLOW_AUTO_COMPACT=1 disables both layers.
	t.Setenv(routerAllowAutoCompactEnv, "1")
	optOutOv := applyManagedClaudeRouterEnv(base, "claude", routerName)
	if optOutOv.Env["DISABLE_AUTO_COMPACT"] != "" {
		t.Fatalf("opt-out env must leave DISABLE_AUTO_COMPACT unset, got %+v", optOutOv.Env)
	}
	if err := sp.writeRouterFiles(); err != nil {
		t.Fatalf("writeRouterFiles opt-out: %v", err)
	}
	rawOptOut, err := os.ReadFile(filepath.Join(sp.routerDir(), ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsedOptOut struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(rawOptOut, &parsedOptOut); err != nil {
		t.Fatal(err)
	}
	if parsedOptOut.Env["DISABLE_AUTO_COMPACT"] != "" {
		t.Fatalf("opt-out router/.claude/settings.json must omit DISABLE_AUTO_COMPACT, got %+v", parsedOptOut.Env)
	}

	// 4) CLAUDE_AUTOCOMPACT_PCT_OVERRIDE resolves percentage-based AutoCompactWindow.
	spec := contextWindowFromEnvMap(map[string]string{
		"CLAUDE_CODE_MAX_CONTEXT_TOKENS":  "1000000",
		"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE": "30",
	})
	if spec.ContextWindow != 1000000 || spec.AutoCompactWindow != 300000 {
		t.Fatalf("contextWindowFromEnvMap with PCT_OVERRIDE = %+v, want {1000000 300000}", spec)
	}
	if safe := safeAutoCompactTokens(spec.AutoCompactWindow); safe != 246000 {
		t.Fatalf("safeAutoCompactTokens(300000) = %d, want 246000", safe)
	}
}

// TestAsyncMemorySnapshotsFIFOAndConcurrentMemoryEditsNoLockCollision verifies
// Guardrail #3: serialized FIFO async git snapshots preserve point-in-time
// commit ordering without colliding with concurrent new-session memory/ edits
// or leaving behind .git/index.lock.
func TestAsyncMemorySnapshotsFIFOAndConcurrentMemoryEditsNoLockCollision(t *testing.T) {
	t.Parallel()
	requireGitForMemoryTest(t)

	sp, _, _ := newPendingTestEnv(t)
	sp.ensureMemory()
	insPath := filepath.Join(sp.memDir(), "instructions.md")
	if err := os.WriteFile(insPath, []byte("# Instructions\n- v1 baseline\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sp.snapshotMemoryHistoryAsync("handover: pre")
	// Immediately mutate memory/ before async git finishes -> pre snapshot MUST keep v1 only!
	if err := os.WriteFile(insPath, []byte("# Instructions\n- v2 post-handover\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sp.snapshotMemoryHistoryAsync("handover: post")

	// Concurrently write memory/notes while async git commits run (simulating Turn 1 edits).
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := filepath.Join(sp.memDir(), "notes", fmt.Sprintf("turn1-%d.md", i))
			for j := 0; j < 5; j++ {
				_ = os.WriteFile(p, []byte(fmt.Sprintf("# Turn1 %d-%d\n", i, j)), 0o600)
			}
		}()
	}
	wg.Wait()

	// Synchronous Dream snapshot drains async queue first so order stays strictly FIFO.
	if !sp.snapshotMemoryHistory(context.Background(), "dream: pre") {
		t.Fatal("expected dream: pre snapshot to commit Turn-1 note additions")
	}

	gitDir := sp.memoryHistoryDir()
	if _, err := os.Stat(filepath.Join(gitDir, "index.lock")); !os.IsNotExist(err) {
		t.Fatalf("unexpected leftover index.lock: %v", err)
	}
	runGitForMemoryTest(t, gitDir, "", "fsck", "--full")

	subjects := strings.Split(runGitForMemoryTest(t, gitDir, "", "log", "--reverse", "--format=%s"), "\n")
	if len(subjects) != 3 || subjects[0] != "handover: pre" || subjects[1] != "handover: post" || subjects[2] != "dream: pre" {
		t.Fatalf("unexpected async/sync snapshot order: %v", subjects)
	}
	// Verify handover: pre captured frozen v1, NOT v2!
	revs := strings.Split(runGitForMemoryTest(t, gitDir, "", "rev-list", "--reverse", "HEAD"), "\n")
	preIns := runGitForMemoryTest(t, gitDir, "", "show", revs[0]+":instructions.md")
	if !strings.Contains(preIns, "v1 baseline") || strings.Contains(preIns, "v2 post-handover") {
		t.Fatalf("handover: pre did not capture point-in-time v1 state:\n%s", preIns)
	}
}

// TestHandoverTurn1DeliveryConsumesHandoffFileEndToEnd verifies Guardrail #2
// end-to-end across deliverWithLive: failed Turn-1 prompt keeps handoff.md
// intact for retry, while successful Turn-1 delivery deletes handoff.md so it
// is strictly one-shot.
func TestHandoverTurn1DeliveryConsumesHandoffFileEndToEnd(t *testing.T) {
	t.Parallel()

	var failNext atomic.Bool
	failNext.Store(true)
	var promptsMu sync.Mutex
	var prompts []string

	sp, herdr := newFakeHerdrSuper(t, func(method string, params map[string]any) (any, *HerdrError, bool) {
		switch method {
		case "agent.prompt":
			if failNext.Load() {
				return nil, &HerdrError{Code: "agent_blocked", Message: "busy"}, false
			}
			txt, _ := params["text"].(string)
			if txt == "" {
				txt, _ = params["prompt"].(string)
			}
			promptsMu.Lock()
			prompts = append(prompts, txt)
			promptsMu.Unlock()
			return map[string]any{}, nil, false
		default:
			return map[string]any{}, nil, false
		}
	})
	sp.routerDebounceDisabled = true
	herdr.Remember("w1:p1", routerName)
	sp.ensureMemory()

	now := time.Now().UTC()
	handoffPath := filepath.Join(sp.memDir(), handoffRelPath)
	if err := os.WriteFile(handoffPath, []byte("Short-term note: retry path B if A flakes."), 0o600); err != nil {
		t.Fatal(err)
	}
	sp.finalizeHandoffFile(&handover{session: "sess-1"}, now)
	sp.mu.Lock()
	sp.lastHandoverSession = "sess-1"
	sp.routerFresh = true
	trig := sp.ingestLocked("chat", mainThread, "you", "proceed with plan", "", "", "e-go")
	sp.mu.Unlock()

	live := liveAgent{Name: routerName, Pane: "w1:p1", Kind: "fake-cli", Status: "idle", Ready: true}
	// 1) Failed Turn-1 prompt must preserve handoff.md for retry.
	sp.deliverWithLive(context.Background(), routerName, []*Trigger{trig}, &live, false)
	if _, err := os.Stat(handoffPath); err != nil {
		t.Fatalf("failed Turn-1 prompt must keep handoff.md intact for retry, err=%v", err)
	}

	// 2) Successful Turn-1 delivery injects handoff.md AND deletes it immediately.
	failNext.Store(false)
	sp.deliverWithLive(context.Background(), routerName, []*Trigger{trig}, &live, false)
	if _, err := os.Stat(handoffPath); !os.IsNotExist(err) {
		t.Fatalf("successful Turn-1 delivery must clean up handoff.md, stat err=%v", err)
	}
	promptsMu.Lock()
	gotPrompts := append([]string(nil), prompts...)
	promptsMu.Unlock()
	if len(gotPrompts) != 1 || !strings.Contains(gotPrompts[0], "retry path B if A flakes") {
		t.Fatalf("Turn-1 prompt did not carry handoff.md: %+v", gotPrompts)
	}
}

// TestSoftIdlePreRotationRespects1hPromptCacheTTL verifies Guardrail #1 when
// Claude enables a 1h prompt cache TTL: 5m-59m idle must NOT rotate; >=1h does.
func TestSoftIdlePreRotationRespects1hPromptCacheTTL(t *testing.T) {
	t.Setenv("ENABLE_PROMPT_CACHING_1H", "1")
	t.Setenv("DISABLE_PROMPT_CACHING", "")
	t.Setenv("DISABLE_PROMPT_CACHING_1H", "")
	t.Setenv("ENABLE_PROMPT_CACHING_5M", "")

	now := time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)
	_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
		{name: routerName, paneID: "w0:p0", wsID: "w0", kind: "claude", status: "idle", cwd: "/tmp", screen: "❯ "},
	})
	sp.nowFn = func() time.Time { return now }
	sp.routerLaunching = false
	sp.st.Settings.RouterKind = "claude"
	sp.st.Settings.RotatePct = 0 // 200K * 75% = 150K -> 78% soft = 117K

	sid := "sess-1h-cache"
	writeTestClaudeTranscriptUsage(t, sp.s.home, sp.routerDir(), sid, 1000, 118000, 1000)
	live := map[string]liveAgent{
		routerName: {Name: routerName, Pane: "w0:p0", Kind: "claude", Status: "idle", Session: sid},
	}

	sp.mu.Lock()
	sp.routerLaunchAt = now.Add(-2 * time.Hour)
	sp.routerIdleSince = now.Add(-30 * time.Minute)
	sp.mu.Unlock()

	// 30m idle with 1h cache TTL still warm -> MUST NOT pre-rotate!
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover != nil || mock.promptCount() != 0 {
		t.Fatalf("30m idle with 1h prompt cache must not pre-rotate: handover=%+v prompts=%d", sp.handover, mock.promptCount())
	}

	// 61m idle (past 1h cache expiry, within 25m post-expiry warm window) -> pre-rotates silently!
	sp.mu.Lock()
	sp.routerIdleSince = now.Add(-61 * time.Minute)
	sp.mu.Unlock()
	sp.checkHandoverAt(context.Background(), live, false, now)
	if sp.handover == nil || !sp.handover.silent || mock.promptCount() != 1 {
		t.Fatalf("61m idle past 1h cache TTL should trigger silent pre-rotation: handover=%+v prompts=%d", sp.handover, mock.promptCount())
	}
}

// TestRouterContextOverflowAutoColdSwitchAndLoopBreaker verifies the safety net
// paired with DISABLE_AUTO_COMPACT=1:
//   - First context_length_exceeded hit skips retries, archives the overflowed
//     session as Unflushed (reason=context_overflow) with 0 LLM flush calls,
//     re-queues the unanswered user trigger, arms sessionStart() cold-switch
//     pickup context, and restarts into a fresh session.
//   - A second hit within the 2m anti-loop cooldown degrades cleanly to the
//     permanent error notice instead of restarting forever.
func TestRouterContextOverflowAutoColdSwitchAndLoopBreaker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	screen := "Reply with `collie reply`.\nAPI Error: 400 invalid_request_error: maximum context length exceeded\n❯ \n"
	_, sp, mock, _ := newQuotaFallbackTestEnv(t, screen)
	t.Cleanup(func() {
		sp.cancelRouterRetry()
		waitRouterLaunchDone(t, sp)
	})

	now := time.Now().UTC().Add(-2 * time.Minute)
	sp.nowFn = func() time.Time { return now }

	sp.mu.Lock()
	uPrev := sp.addEntryLocked("user", mainThread, "超限前的关键决策：保留灰度白名单", "", "")
	uPrev.At = now.Add(-4 * time.Minute)
	cPrev := sp.addEntryLocked("collie", mainThread, "收到，白名单配置已确认。", "", "")
	cPrev.At = now.Add(-3 * time.Minute)
	trig := sp.ingestLocked("chat", mainThread, "you", "继续把刚才的超长日志分析完", "", "", "e-overflow-1")
	trig.Status = "delivered"
	trig.Targets = nil
	sp.routerAskedAt = now.Add(-15 * time.Second)
	sp.routerAskedChat = true
	sp.routerTurnTriggers = []string{trig.ID}
	sp.routerTurnPane = "w1:p1"
	sp.routerTurnSession = "sess-overflow-1"
	sp.mu.Unlock()

	// 1) First hit -> zero-LLM automatic cold-switch rescue!
	sp.routerSettled(ctx, "w1:p1")
	waitRouterLaunchDone(t, sp)

	sp.mu.Lock()
	retries := sp.routerRetries
	retrying := sp.routerRetrying
	rErr := sp.routerErr
	prevPtr := sp.routerPrevUnflushed
	trigStatus := trig.Status
	entries := append([]*Entry(nil), sp.st.Entries...)
	sp.mu.Unlock()

	mock.mu.Lock()
	promptCount := len(mock.prompts)
	mock.mu.Unlock()

	if retries != 0 || retrying || promptCount != 0 {
		t.Fatalf("context overflow cold-switch must do 0 retries and 0 LLM flush prompts: retries=%d retrying=%v prompts=%d", retries, retrying, promptCount)
	}
	if rErr != nil {
		t.Fatalf("expected routerErr cleared after automatic cold-switch rescue, got %+v", rErr)
	}
	if trigStatus != "queued" {
		t.Fatalf("unanswered trigger must be re-queued for fresh session, status=%q", trigStatus)
	}
	if prevPtr == nil || prevPtr.Reason != routerUnflushedReasonContextOverflow {
		t.Fatalf("routerPrevUnflushed = %+v, want reason=%q", prevPtr, routerUnflushedReasonContextOverflow)
	}
	foundNotice := false
	for _, e := range entries {
		if e != nil && e.Tone == "info" && strings.Contains(e.Text, "已自动零整理冷切至新会话") {
			foundNotice = true
			if strings.Contains(e.Text, "400") || strings.Contains(e.Text, "invalid_request_error") {
				t.Fatalf("cold-switch notice leaked raw API text: %q", e.Text)
			}
		}
	}
	if !foundNotice {
		t.Fatalf("expected cold-switch info notice in timeline, got %+v", entries)
	}

	// Verify fresh sessionStart carries context_overflow pickup note + prior conversation.
	start := sp.sessionStart()
	if !strings.Contains(start, "hit the context length limit and cold-switched without a memory handover") {
		t.Fatalf("sessionStart missing context_overflow note:\n%s", start)
	}
	if !strings.Contains(start, "保留灰度白名单") {
		t.Fatalf("sessionStart missing pre-overflow conversation pickup:\n%s", start)
	}

	// 2) Second hit 30s later (inside 2m anti-loop cooldown) -> breaks loop & surfaces error!
	sp.nowFn = func() time.Time { return now.Add(30 * time.Second) }
	sp.mu.Lock()
	sp.routerAskedAt = now.Add(20 * time.Second)
	sp.mu.Unlock()
	sp.routerSettled(ctx, "w1:p1")

	sp.mu.Lock()
	rErr2 := sp.routerErr
	lastEntry := sp.st.Entries[len(sp.st.Entries)-1]
	sp.mu.Unlock()
	if rErr2 == nil || lastEntry == nil || lastEntry.Tone != "error" || !strings.Contains(lastEntry.Text, "上下文超出模型限制") {
		t.Fatalf("second overflow inside 2m cooldown must stop looping and surface permanent error: rErr=%+v entry=%+v", rErr2, lastEntry)
	}
}
