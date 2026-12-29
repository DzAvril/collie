package collie

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClaudeRefusalAndSafetyClassifierTranscriptParsing(t *testing.T) {
	t.Parallel()

	writeAndParse := func(t *testing.T, lines []string) (*transcript, string) {
		t.Helper()
		p := filepath.Join(t.TempDir(), "session.jsonl")
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tr := newTranscript(p, "claude")
		tr.update()
		return tr, p
	}

	t.Run("stop_reason refusal with empty content", func(t *testing.T) {
		t.Parallel()
		tr, p := writeAndParse(t, []string{
			`{"type":"user","timestamp":"2026-12-29T09:00:00Z","message":{"content":"#t1 · chat\nAnalyze this"}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:02Z","message":{"id":"m1","stop_reason":"refusal","content":[]}}`,
			`{"type":"system","subtype":"turn_duration","durationMs":1200}`,
		})
		if tr.turnEndClean {
			t.Fatalf("stop_reason=refusal must NOT set turnEndClean=true")
		}
		if transcriptTailCleanAfterUser(tr.msgs, 0) {
			t.Fatalf("transcriptTailCleanAfterUser = true, want false for stop_reason=refusal")
		}
		if reason := transcriptTurnRefusalError(tr.msgs, 0); reason == "" {
			t.Fatalf("transcriptTurnRefusalError = empty, want refusal reason")
		}
		if tailReason := readClaudeTailContentBlockError(p); tailReason == "" {
			t.Fatalf("readClaudeTailContentBlockError = empty, want refusal reason")
		}
	})

	t.Run("stop_reason refusal with partial text and streamed empty tail", func(t *testing.T) {
		t.Parallel()
		tr, _ := writeAndParse(t, []string{
			`{"type":"user","timestamp":"2026-12-29T09:00:00Z","message":{"content":"#t2 · chat\nDraft response"}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:01Z","message":{"id":"m2","stop_reason":null,"content":[{"type":"text","text":"Sure, let me explain"}]}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:02Z","message":{"id":"m2","stop_reason":"refusal","content":[]}}`,
			`{"type":"result","subtype":"success","is_error":false}`,
		})
		if tr.turnEndClean {
			t.Fatalf("streamed refusal followed by HTTP-200 result must NOT set turnEndClean=true")
		}
		if transcriptTailCleanAfterUser(tr.msgs, 0) {
			t.Fatalf("transcriptTailCleanAfterUser = true, want false for streamed refusal")
		}
		last := tr.msgs[len(tr.msgs)-1]
		if !last.Error || last.Status != "refusal" {
			t.Fatalf("last msg = %+v, want Error=true Status=refusal", last)
		}
		if reason := transcriptTurnRefusalError(tr.msgs, 0); reason == "" {
			t.Fatalf("transcriptTurnRefusalError = empty, want non-empty")
		}
	})

	t.Run("safety classifier tool_result marks refusal error", func(t *testing.T) {
		t.Parallel()
		tr, p := writeAndParse(t, []string{
			`{"type":"user","timestamp":"2026-12-29T09:00:00Z","message":{"content":"#t3 · chat\nRun check"}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:01Z","message":{"id":"m3","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"collie reply hi"}}]}}`,
			`{"type":"user","timestamp":"2026-12-29T09:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","is_error":true,"content":"Not run: tool execution was stopped by a safety classifier."}]}}`,
			`{"type":"system","subtype":"turn_duration","durationMs":1500}`,
		})
		if tr.turnEndClean {
			t.Fatalf("safety classifier tool_result must NOT set turnEndClean=true")
		}
		if transcriptTailCleanAfterUser(tr.msgs, 0) {
			t.Fatalf("transcriptTailCleanAfterUser = true, want false")
		}
		reason := transcriptTurnRefusalError(tr.msgs, 0)
		if !strings.Contains(strings.ToLower(reason), "safety classifier") {
			t.Fatalf("transcriptTurnRefusalError = %q, want safety classifier reason", reason)
		}
		if tailReason := readClaudeTailContentBlockError(p); !strings.Contains(strings.ToLower(tailReason), "safety classifier") {
			t.Fatalf("readClaudeTailContentBlockError = %q, want safety classifier reason", tailReason)
		}
	})

	t.Run("assistant text Output blocked by content filtering policy without isApiErrorMessage", func(t *testing.T) {
		t.Parallel()
		tr, p := writeAndParse(t, []string{
			`{"type":"user","timestamp":"2026-12-29T09:00:00Z","message":{"content":"#t4 · chat\nHello"}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:02Z","isApiErrorMessage":false,"message":{"id":"m4","stop_reason":"end_turn","content":[{"type":"text","text":"Output blocked by content filtering policy"}]}}`,
			`{"type":"result","subtype":"success","is_error":false}`,
		})
		if tr.turnEndClean {
			t.Fatalf("content filtering policy banner must NOT set turnEndClean=true")
		}
		if transcriptTailCleanAfterUser(tr.msgs, 0) {
			t.Fatalf("transcriptTailCleanAfterUser = true, want false")
		}
		reason := transcriptTurnRefusalError(tr.msgs, 0)
		if !strings.Contains(strings.ToLower(reason), "content filtering policy") {
			t.Fatalf("transcriptTurnRefusalError = %q, want content filtering policy", reason)
		}
		if tailReason := readClaudeTailContentBlockError(p); !strings.Contains(strings.ToLower(tailReason), "content filtering policy") {
			t.Fatalf("readClaudeTailContentBlockError = %q, want content filtering policy", tailReason)
		}
	})

	t.Run("normal prose and successful test stdout never false-positive", func(t *testing.T) {
		t.Parallel()
		tr, p := writeAndParse(t, []string{
			`{"type":"user","timestamp":"2026-12-29T09:00:00Z","message":{"content":"#t5 · chat\nFix safety classifier bug"}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:01Z","message":{"id":"m5a","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu5","name":"Bash","input":{"command":"go test ./..."}}]}}`,
			`{"type":"user","timestamp":"2026-12-29T09:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"tu5","is_error":false,"content":"ok  collie/internal/collie (tested Output blocked by content filtering policy and stopped by a safety classifier)"}]}}`,
			`{"type":"assistant","timestamp":"2026-12-29T09:00:03Z","message":{"id":"m5b","stop_reason":"end_turn","content":[{"type":"text","text":"I fixed the bug where Output blocked by content filtering policy and stopped by a safety classifier triggered silent ack."}]}}`,
			`{"type":"system","subtype":"turn_duration","durationMs":3000}`,
		})
		if !tr.turnEndClean {
			t.Fatalf("clean narrative reply discussing safety classifier must set turnEndClean=true")
		}
		if !transcriptTailCleanAfterUser(tr.msgs, 0) {
			t.Fatalf("transcriptTailCleanAfterUser = false, want true for clean narrative reply")
		}
		if reason := transcriptTurnRefusalError(tr.msgs, 0); reason != "" {
			t.Fatalf("transcriptTurnRefusalError = %q, want empty", reason)
		}
		if tailReason := readClaudeTailContentBlockError(p); tailReason != "" {
			t.Fatalf("readClaudeTailContentBlockError = %q, want empty", tailReason)
		}
	})
}

func TestRouterScreenErrorDetectsRefusalAndSafetyClassifierToolBlock(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		screen string
		want   string
	}{
		{
			name: "bulleted content filtering policy",
			screen: strings.Join([]string{
				"[collie] 1 new event:",
				"#t1 · chat",
				"  please help",
				"⏺ Output blocked by content filtering policy",
				"❯ ",
			}, "\n"),
			want: "Output blocked by content filtering policy",
		},
		{
			name: "claude tool block safety classifier not run",
			screen: strings.Join([]string{
				"[collie] 1 new event:",
				"#t2 · chat",
				"  please reply",
				"● Bash(collie reply hello)",
				"  ⎿  Not run: tool execution was stopped by a safety classifier.",
				"❯ ",
			}, "\n"),
			want: "stopped by a safety classifier",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := routerScreenError(tc.screen)
			if !strings.Contains(strings.ToLower(got), strings.ToLower(tc.want)) {
				t.Fatalf("routerScreenError = %q, want substring %q", got, tc.want)
			}
			if !isWorkerContentBlockedError(got) {
				t.Fatalf("isWorkerContentBlockedError(%q) = false, want true", got)
			}
			if code := classifyRouterErrorCode(got); code != "refusal" {
				t.Fatalf("classifyRouterErrorCode(%q) = %q, want refusal", got, code)
			}
		})
	}

	// Normal bulleted prose discussing content filtering must NOT trigger screen error.
	proseScreen := strings.Join([]string{
		"[collie] 1 new event:",
		"#t3 · chat",
		"  summarize fix",
		"⏺ I added handling for Output blocked by content filtering policy and stopped by a safety classifier.",
		"❯ ",
	}, "\n")
	if got := routerScreenError(proseScreen); got != "" {
		t.Fatalf("routerScreenError(prose) = %q, want empty", got)
	}
}

func setupClaudeRefusalTranscriptEnv(t *testing.T, sessionID string, makeLines func(trigID, userTS, asstTS string) []string, screen string) (*Server, *Super, *workerErrMockHerdr, string, string) {
	t.Helper()
	srv, sp, mock, _ := newQuotaFallbackTestEnv(t, screen)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(srv.home, ".claude"))
	rdir := sp.routerDir()
	if err := os.MkdirAll(rdir, 0o700); err != nil {
		t.Fatal(err)
	}
	projDir := filepath.Join(srv.claudeConfigDir(), "projects", claudeProjectSlug(rdir))
	if err := os.MkdirAll(projDir, 0o700); err != nil {
		t.Fatal(err)
	}

	mock.mu.Lock()
	mock.panes[0].kind = "claude"
	mock.panes[0].cwd = rdir
	mock.panes[0].screen = screen
	mock.mu.Unlock()

	sp.mu.Lock()
	sp.st.Settings.RouterKind = "claude"
	sp.st.Settings.RouterModel = "claude-opus-4-6"
	sp.setRouterLaunch(sp.routerLaunchConfigFor(sp.st.Settings))
	entry := sp.addEntryLocked("user", mainThread, "请帮我分析一下这个安全问题", "", "")
	trig := sp.ingestLocked("chat", mainThread, "you", entry.Text, "", "", entry.ID)
	trig.Entry = entry.ID
	trig.Status = "delivered"
	trig.Targets = []string{routerName}
	asked := time.Now().Add(-10 * time.Second)
	sp.routerAskedAt = asked
	sp.routerAskedChat = true
	sp.routerTurnTriggers = []string{trig.ID}
	sp.routerTurnPane = "w1:p1"
	sp.routerTurnSession = sessionID
	sp.mu.Unlock()

	userTS := asked.Add(1 * time.Second).UTC().Format(time.RFC3339)
	asstTS := asked.Add(3 * time.Second).UTC().Format(time.RFC3339)
	jsonlLines := makeLines(trig.ID, userTS, asstTS)
	txPath := filepath.Join(projDir, sessionID+".jsonl")
	if err := os.WriteFile(txPath, []byte(strings.Join(jsonlLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	return srv, sp, mock, entry.ID, trig.ID
}

func TestRouterRefusalNeverSilentAcksAndColdSwitchesToFallbackWithCooldown(t *testing.T) {
	now := time.Now().Add(-10 * time.Minute)
	sessID := newUUIDv4()
	// Clean PTY screen ("❯ "): only the local Claude transcript contains stop_reason="refusal".
	_, sp, mock, entryID, trigID := setupClaudeRefusalTranscriptEnv(t, sessID, func(tid, userTS, asstTS string) []string {
		return []string{
			`{"type":"user","timestamp":"` + userTS + `","message":{"content":"#` + tid + ` · chat\n请帮我分析一下这个安全问题"}}`,
			`{"type":"assistant","timestamp":"` + asstTS + `","message":{"id":"msg_ref1","stop_reason":"refusal","content":[]}}`,
			`{"type":"system","subtype":"turn_duration","durationMs":1500}`,
		}
	}, "❯ \n")

	sp.mu.Lock()
	sp.nowFn = func() time.Time { return now }
	sp.st.Settings.RouterFallbackKind = "codex"
	sp.st.Settings.RouterFallbackModel = "gpt-5.4"
	sp.mu.Unlock()

	sp.routerSettled(context.Background(), "w1:p1")
	waitRouterLaunchSettled(t, sp)

	sp.mu.Lock()
	// 1. NEVER silent-ack and NEVER in-session retry!
	uEntry := sp.findEntryLocked(entryID)
	if uEntry == nil || uEntry.SilentAck {
		sp.mu.Unlock()
		t.Fatalf("user entry must NOT be marked SilentAck on refusal: %+v", uEntry)
	}
	if sp.routerSilentAck != nil {
		sp.mu.Unlock()
		t.Fatalf("routerSilentAck must be nil on refusal, got %+v", sp.routerSilentAck)
	}
	if sp.routerRetrying || sp.routerRetries != 0 {
		sp.mu.Unlock()
		t.Fatalf("refusal must NOT schedule in-session retry: retrying=%v retries=%d", sp.routerRetrying, sp.routerRetries)
	}
	// 2. Fallback activated cleanly, primary preference untouched.
	fb := sp.routerFallbackLocked().clone()
	if fb == nil || !fb.Active || fb.ToKind != "codex" || fb.ToModel != "gpt-5.4" || !fb.AutoSwitchUsed {
		sp.mu.Unlock()
		t.Fatalf("expected active codex/gpt-5.4 fallback, got %+v", fb)
	}
	if sp.st.Settings.RouterKind != "claude" || sp.st.Settings.RouterModel != "claude-opus-4-6" {
		sp.mu.Unlock()
		t.Fatalf("primary settings mutated: %s/%s", sp.st.Settings.RouterKind, sp.st.Settings.RouterModel)
	}
	// 3. Unanswered trigger re-queued for the clean new session.
	trig := sp.st.trigger(trigID)
	if trig == nil || trig.Status != "queued" || !slices.Contains(trig.Targets, routerName) {
		sp.mu.Unlock()
		t.Fatalf("unanswered trigger not re-queued: %+v", trig)
	}
	// 4. Archived previous session marked refusal_switch and does NOT inject raw transcript tail.
	if sp.routerPrevUnflushed == nil || sp.routerPrevUnflushed.Reason != routerUnflushedReasonRefusalSwitch {
		sp.mu.Unlock()
		t.Fatalf("routerPrevUnflushed = %+v, want reason=%q", sp.routerPrevUnflushed, routerUnflushedReasonRefusalSwitch)
	}
	if sp.routerPrevUnflushed.usesTranscriptTail() {
		sp.mu.Unlock()
		t.Fatalf("refusal_switch must NOT inject raw pre-switch transcript tail into clean session")
	}
	sp.mu.Unlock()

	// 5. Verify old polluted workspace was closed, a clean codex session started, and NO retry prompt hit old pane.
	sp.mu.Lock()
	launched := sp.routerLaunchLocked()
	launchedFresh := sp.routerFresh
	sp.mu.Unlock()
	if launched == nil || launched.Kind != "codex" || launched.Model != "gpt-5.4" || !launchedFresh {
		t.Fatalf("expected clean fallback codex/gpt-5.4 router launch, launch=%+v fresh=%v", launched, launchedFresh)
	}
	mock.mu.Lock()
	closedOld := slices.Contains(mock.closedWS, "w1")
	promptCount := len(mock.prompts)
	mock.mu.Unlock()
	if !closedOld {
		t.Fatalf("expected old polluted workspace w1 to be closed, closedWS=%v", mock.closedWS)
	}
	if promptCount != 0 {
		t.Fatalf("must NOT send retry prompt to polluted session, got prompts=%+v", mock.prompts)
	}

	// 6. Anti-oscillation / cooldown guard: even if fallback is cleared right after
	//    (within 2m cooldown), a second refusal MUST NOT auto-switch again; it must
	//    post a clear recovery card instead.
	now = now.Add(30 * time.Second)
	sp.mu.Lock()
	sp.clearRouterFallbackLocked()
	sp.st.Settings.RouterKind = "claude"
	sp.st.Settings.RouterModel = "claude-opus-4-6"
	sp.setRouterLaunch(sp.routerLaunchConfigFor(sp.st.Settings))
	e2 := sp.addEntryLocked("user", mainThread, "再次触发拦截的消息", "", "")
	t2 := sp.ingestLocked("chat", mainThread, "you", e2.Text, "", "", e2.ID)
	t2.Entry = e2.ID
	t2.Status = "delivered"
	t2.Targets = []string{routerName}
	sp.routerAskedAt = now.Add(-10 * time.Second)
	sp.routerAskedChat = true
	sp.routerTurnTriggers = []string{t2.ID}
	sp.routerTurnPane = "w2:p2"
	sp.routerTurnSession = ""
	sp.routerFresh = false
	sp.mu.Unlock()

	mock.mu.Lock()
	mock.panes = append(mock.panes, workerErrMockPane{
		name:   routerName,
		paneID: "w2:p2",
		wsID:   "w2",
		kind:   "claude",
		status: "idle",
		cwd:    sp.routerDir(),
		screen: "[collie] 1 new event:\n#t2 · chat\n  再次触发拦截的消息\n⏺ Output blocked by content filtering policy\n❯ \n",
	})
	mock.mu.Unlock()

	sp.routerSettled(context.Background(), "w2:p2")

	sp.mu.Lock()
	if fb2 := sp.routerFallbackLocked(); fb2 != nil && fb2.Active {
		sp.mu.Unlock()
		t.Fatalf("cooldown violation: must NOT auto-switch within 2m cooldown, got %+v", fb2)
	}
	restartedDuringCooldown := sp.routerFresh || sp.routerLaunching
	var card *Entry
	for i := len(sp.st.Entries) - 1; i >= 0; i-- {
		if sp.st.Entries[i].Role == "collie" && len(sp.st.Entries[i].SwitchOptions) > 0 {
			card = sp.st.Entries[i]
			break
		}
	}
	sp.mu.Unlock()

	if card == nil {
		t.Fatalf("expected clear refusal recovery card during cooldown, none posted")
	}
	if !strings.Contains(card.Text, "安全分类器") || !strings.Contains(card.Text, "冷却期") {
		t.Fatalf("unexpected cooldown recovery card copy: %q", card.Text)
	}
	if restartedDuringCooldown {
		t.Fatalf("must NOT launch another auto-fallback during cooldown")
	}

	// 7. After the 2m anti-oscillation cooldown expires (and fallback cleared),
	//    auto cold-switch is eligible again.
	now = now.Add(3 * time.Minute)
	sp.mu.Lock()
	sp.clearRouterFallbackLocked()
	sp.st.Settings.RouterKind = "claude"
	sp.st.Settings.RouterModel = "claude-opus-4-6"
	sp.setRouterLaunch(sp.routerLaunchConfigFor(sp.st.Settings))
	e3 := sp.addEntryLocked("user", mainThread, "冷却期过后的消息", "", "")
	t3 := sp.ingestLocked("chat", mainThread, "you", e3.Text, "", "", e3.ID)
	t3.Entry = e3.ID
	t3.Status = "delivered"
	t3.Targets = []string{routerName}
	sp.routerAskedAt = now.Add(-10 * time.Second)
	sp.routerAskedChat = true
	sp.routerTurnTriggers = []string{t3.ID}
	sp.routerTurnPane = "w3:p3"
	sp.routerTurnSession = ""
	sp.routerFresh = false
	sp.mu.Unlock()

	mock.mu.Lock()
	mock.panes = append(mock.panes, workerErrMockPane{
		name:   routerName,
		paneID: "w3:p3",
		wsID:   "w3",
		kind:   "claude",
		status: "idle",
		cwd:    sp.routerDir(),
		screen: "[collie] 1 new event:\n#t3 · chat\n  冷却期过后的消息\n⏺ Output blocked by content filtering policy\n❯ \n",
	})
	mock.mu.Unlock()

	sp.routerSettled(context.Background(), "w3:p3")
	waitRouterLaunchSettled(t, sp)

	sp.mu.Lock()
	fb3 := sp.routerFallbackLocked().clone()
	t3Status := sp.st.trigger(t3.ID).Status
	sp.mu.Unlock()
	if fb3 == nil || !fb3.Active || fb3.ToKind != "codex" {
		t.Fatalf("after cooldown expiry, expected auto-switch to codex, got %+v", fb3)
	}
	if t3Status != "queued" {
		t.Fatalf("expected t3 re-queued after cooldown auto-switch, got status=%q", t3Status)
	}
}

func TestRouterRefusalWithoutFallbackPostsRecoveryCardAndCleanSessionRetryWorks(t *testing.T) {
	now := time.Now().Add(-10 * time.Minute)
	sessID := newUUIDv4()
	_, sp, mock, entryID, trigID := setupClaudeRefusalTranscriptEnv(t, sessID, func(tid, userTS, asstTS string) []string {
		return []string{
			`{"type":"user","timestamp":"` + userTS + `","message":{"content":"#` + tid + ` · chat\n请帮我分析一下这个安全问题"}}`,
			`{"type":"assistant","timestamp":"` + asstTS + `","message":{"id":"m1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tu1","name":"Bash","input":{"command":"collie reply test"}}]}}`,
			`{"type":"user","timestamp":"` + asstTS + `","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","is_error":true,"content":"Not run: tool execution was stopped by a safety classifier."}]}}`,
			`{"type":"system","subtype":"turn_duration","durationMs":1200}`,
		}
	}, "❯ \n")

	sp.mu.Lock()
	sp.nowFn = func() time.Time { return now }
	sp.st.Settings.RouterFallbackKind = ""
	sp.st.Settings.RouterFallbackModel = ""
	sp.mu.Unlock()

	sp.routerSettled(context.Background(), "w1:p1")

	sp.mu.Lock()
	uEntry := sp.findEntryLocked(entryID)
	if uEntry == nil || uEntry.SilentAck {
		sp.mu.Unlock()
		t.Fatalf("user entry must NOT be SilentAck when no fallback is configured")
	}
	if sp.routerMissed[entryID].Reason != "refusal" {
		sp.mu.Unlock()
		t.Fatalf("expected missed reason=refusal, got %+v", sp.routerMissed[entryID])
	}
	if sp.routerErr == nil || sp.routerErr.Code != "refusal" {
		sp.mu.Unlock()
		t.Fatalf("expected routerErr.Code=refusal, got %+v", sp.routerErr)
	}
	var card *Entry
	for i := len(sp.st.Entries) - 1; i >= 0; i-- {
		if sp.st.Entries[i].Role == "collie" && len(sp.st.Entries[i].SwitchOptions) > 0 {
			card = sp.st.Entries[i]
			break
		}
	}
	if card == nil {
		sp.mu.Unlock()
		t.Fatalf("expected immediate recovery card when no fallback is configured")
	}
	cardID := card.ID
	cleanIdx := -1
	hasAltEngine := false
	for i, opt := range card.SwitchOptions {
		if strings.Contains(opt.Label, "开干净新会话重试") && opt.Kind == "claude" && opt.Model == "claude-opus-4-6" {
			cleanIdx = i
		} else {
			hasAltEngine = true
		}
	}
	sp.mu.Unlock()

	if !strings.Contains(card.Text, "安全分类器") {
		t.Fatalf("recovery card must clearly explain safety classifier block: %q", card.Text)
	}
	if cleanIdx < 0 {
		t.Fatalf("recovery card missing clean-new-session retry option: %+v", card.SwitchOptions)
	}
	if !hasAltEngine {
		t.Fatalf("recovery card missing alternative model/engine option: %+v", card.SwitchOptions)
	}

	// Polluted workspace MUST have been closed immediately so follow-ups never enter it.
	mock.mu.Lock()
	closedW1 := slices.Contains(mock.closedWS, "w1")
	mock.mu.Unlock()
	if !closedW1 {
		t.Fatalf("polluted workspace w1 was not closed: closedWS=%v", mock.closedWS)
	}
	sp.mu.Lock()
	autoLaunchedBeforeClick := sp.routerLaunching || sp.routerFresh
	sp.mu.Unlock()
	if autoLaunchedBeforeClick {
		t.Fatalf("without fallback, must not auto-start before user picks an option")
	}

	// Clicking "开干净新会话重试" opens a fresh clean session and re-queues the blocked trigger.
	opt, requeued, err := sp.ApplyQuotaSwitchRecovery(context.Background(), cardID, cleanIdx)
	if err != nil {
		t.Fatalf("ApplyQuotaSwitchRecovery(clean new session): %v", err)
	}
	waitRouterLaunchSettled(t, sp)
	if opt == nil || opt.Kind != "claude" || opt.Model != "claude-opus-4-6" || requeued != 1 {
		t.Fatalf("unexpected recovery result: opt=%+v requeued=%d", opt, requeued)
	}
	sp.mu.Lock()
	trig := sp.st.trigger(trigID)
	stillMissed := sp.routerMissed[entryID]
	launchedClean := sp.routerFresh && sp.routerLaunchLocked() != nil && sp.routerLaunchLocked().Kind == "claude"
	sp.mu.Unlock()
	if trig == nil || trig.Status != "queued" {
		t.Fatalf("blocked trigger not re-queued after clean session retry click: %+v", trig)
	}
	if !stillMissed.At.IsZero() {
		t.Fatalf("missed marker should be cleared after re-queue: %+v", stillMissed)
	}
	if !launchedClean {
		t.Fatalf("expected fresh clean claude launch after clicking clean retry")
	}
}

func TestRouterArgsClaudeFallbackModelPassthroughAndConflictGuards(t *testing.T) {
	t.Parallel()

	newSP := func(st Settings) *Super {
		sp := &Super{st: &State{Settings: st}}
		return sp
	}

	t.Run("explicit --fallback-model passed through cleanly for claude", func(t *testing.T) {
		t.Parallel()
		sp := newSP(Settings{
			RouterKind:  "claude",
			RouterModel: "claude-opus-4-6",
			RouterArgs:  []string{"--fallback-model", "sonnet"},
		})
		args := sp.routerArgsLocked()
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--fallback-model sonnet") || !strings.Contains(joined, "--model claude-opus-4-6") {
			t.Fatalf("routerArgsLocked = %v, want --fallback-model sonnet and --model claude-opus-4-6", args)
		}
	})

	t.Run("explicit --fallback-model=csv prunes colliding active model", func(t *testing.T) {
		t.Parallel()
		sp := newSP(Settings{
			RouterKind:  "claude",
			RouterModel: "sonnet",
			RouterArgs:  []string{"--fallback-model=sonnet,haiku"},
		})
		args := sp.routerArgsLocked()
		if !slices.Contains(args, "--fallback-model=haiku") {
			t.Fatalf("routerArgsLocked = %v, want --fallback-model=haiku", args)
		}
		sp2 := newSP(Settings{
			RouterKind:  "claude",
			RouterModel: "sonnet",
			RouterArgs:  []string{"--fallback-model", "sonnet"},
		})
		args2 := sp2.routerArgsLocked()
		if slices.Contains(args2, "--fallback-model") {
			t.Fatalf("routerArgsLocked = %v, must prune colliding --fallback-model sonnet", args2)
		}
	})

	t.Run("non-claude engine strips --fallback-model while preserving other flags", func(t *testing.T) {
		t.Parallel()
		sp := newSP(Settings{
			RouterKind:  "codex",
			RouterModel: "gpt-5.4",
			RouterArgs:  []string{"--fallback-model", "sonnet", "--search"},
		})
		args := sp.routerArgsLocked()
		for _, a := range args {
			if a == "--fallback-model" || strings.HasPrefix(a, "--fallback-model=") || a == "sonnet" {
				t.Fatalf("non-claude routerArgsLocked leaked claude-only flag: %v", args)
			}
		}
		if !slices.Contains(args, "--search") {
			t.Fatalf("non-claude routerArgsLocked dropped non-fallback flag: %v", args)
		}
	})

	t.Run("same-engine claude fallback setting auto-passes --fallback-model when primary active", func(t *testing.T) {
		t.Parallel()
		sp := newSP(Settings{
			RouterKind:          "claude",
			RouterModel:         "claude-opus-4-6",
			RouterFallbackKind:  "claude",
			RouterFallbackModel: "sonnet",
		})
		args := sp.routerArgsLocked()
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--fallback-model sonnet") {
			t.Fatalf("routerArgsLocked = %v, want auto --fallback-model sonnet", args)
		}
		// Once temporary fallback activates onto sonnet, must not self-conflict.
		sp.setRouterFallbackLocked(&routerFallbackState{
			Active:         true,
			FromKind:       "claude",
			FromModel:      "claude-opus-4-6",
			ToKind:         "claude",
			ToModel:        "sonnet",
			AutoSwitchUsed: true,
		})
		argsActive := sp.routerArgsLocked()
		if slices.Contains(argsActive, "--fallback-model") {
			t.Fatalf("active fallback routerArgsLocked = %v, must not emit --fallback-model", argsActive)
		}
	})
}

func TestRefusalFallbackPromptDetectionAndWatchdogHandling(t *testing.T) {
	t.Run("detection covers numbered, cursor-only, and rejects meta prose or tool perms", func(t *testing.T) {
		t.Parallel()
		numberedScreen := strings.Join([]string{
			"This model's safeguards flagged this message.",
			"Switch to a fallback model to retry?",
			"",
			"❯ 1. Switch to claude-sonnet-4-6 and retry",
			"  2. Cancel",
			"",
			"Enter to confirm · Esc to cancel",
		}, "\n")
		if !screenAsks(numberedScreen) {
			t.Fatalf("screenAsks(numbered refusal_fallback_prompt) = false, want true")
		}
		dlg, ok := detectRefusalFallbackDialog(numberedScreen, cliAuthDetectOptions{})
		if !ok || dlg.SwitchChoice == nil || dlg.DismissChoice == nil {
			t.Fatalf("detectRefusalFallbackDialog(numbered) = (%+v, %v), want switch & dismiss choices", dlg, ok)
		}

		cursorOnlyNoHint := strings.Join([]string{
			"This model's safeguards flagged this message.",
			"❯ Retry with Sonnet",
			"  Keep current model",
		}, "\n")
		if !screenAsks(cursorOnlyNoHint) {
			t.Fatalf("screenAsks(cursor-only refusal_fallback_prompt) = false, want true")
		}
		dlg2, ok2 := detectRefusalFallbackDialog(cursorOnlyNoHint, cliAuthDetectOptions{})
		if !ok2 || dlg2.SwitchChoice == nil || dlg2.DismissChoice == nil {
			t.Fatalf("detectRefusalFallbackDialog(cursor-only) = (%+v, %v), want both choices", dlg2, ok2)
		}

		metaQuestion := strings.Join([]string{
			"How should we handle \"This model's safeguards flagged this message.\" in tests?",
			"❯ 1. Switch to fallback automatically",
			"  2. Show a card",
			"Enter to confirm · Esc to cancel",
		}, "\n")
		if _, ok := detectRefusalFallbackDialog(metaQuestion, cliAuthDetectOptions{}); ok {
			t.Fatalf("meta/design question must NOT match detectRefusalFallbackDialog")
		}

		toolPerm := strings.Join([]string{
			"Run this command? (mentions safeguards flagged this message)",
			"❯ 1. Yes, allow once",
			"  2. Cancel",
			"Enter to confirm · Esc to cancel",
		}, "\n")
		if _, ok := detectRefusalFallbackDialog(toolPerm, cliAuthDetectOptions{}); ok {
			t.Fatalf("tool permission dialog must NOT match detectRefusalFallbackDialog")
		}
	})

	t.Run("bypass mode watchRouter auto-selects switch choice once and escalates on repeat", func(t *testing.T) {
		popupScreen := strings.Join([]string{
			"This model's safeguards flagged this message.",
			"❯ 1. Switch to claude-sonnet-4-6 and retry",
			"  2. Cancel",
			"Enter to confirm · Esc to cancel",
		}, "\n")
		now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
		_, sp, mock, _ := newQuotaFallbackTestEnv(t, popupScreen)
		mock.mu.Lock()
		mock.panes[0].kind = "claude"
		mock.panes[0].status = "working"
		mock.mu.Unlock()
		sp.mu.Lock()
		sp.nowFn = func() time.Time { return now }
		sp.st.Settings.RouterKind = "claude"
		sp.st.Settings.RouterModel = "claude-opus-4-6"
		sp.st.Settings.AskPermissions = false
		sp.setRouterLaunch(sp.routerLaunchConfigFor(sp.st.Settings))
		sp.mu.Unlock()

		live := map[string]liveAgent{
			routerName: {Name: routerName, Pane: "w1:p1", Kind: "claude", Status: "working"},
		}
		// 1st observation: bypass mode auto-selects choice 1 (Enter) without stalling.
		sp.watchRouter(context.Background(), live, 10*time.Minute, false, now)

		mock.mu.Lock()
		sentFirst := len(mock.sentKeys)
		mock.mu.Unlock()
		if sentFirst == 0 {
			t.Fatalf("expected bypass mode watchRouter to auto-answer refusal_fallback_prompt")
		}

		// 2nd observation 10s later on the SAME pane: must NOT loop forever;
		// dismisses and escalates to clean refusal recovery card.
		now = now.Add(10 * time.Second)
		sp.watchRouter(context.Background(), live, 10*time.Minute, false, now)

		sp.mu.Lock()
		var card *Entry
		for i := len(sp.st.Entries) - 1; i >= 0; i-- {
			if sp.st.Entries[i].Role == "collie" && len(sp.st.Entries[i].SwitchOptions) > 0 {
				card = sp.st.Entries[i]
				break
			}
		}
		sp.mu.Unlock()
		if card == nil {
			t.Fatalf("expected repeated refusal_fallback_prompt to escalate to recovery card")
		}
		mock.mu.Lock()
		closedW1 := slices.Contains(mock.closedWS, "w1")
		mock.mu.Unlock()
		if !closedW1 {
			t.Fatalf("expected escalation to close polluted workspace w1, closedWS=%v", mock.closedWS)
		}
	})

	t.Run("ask-before-tool mode surfaces clear card without pressing keys", func(t *testing.T) {
		popupScreen := strings.Join([]string{
			"This model's safeguards flagged this message.",
			"❯ 1. Switch to claude-sonnet-4-6 and retry",
			"  2. Cancel",
			"Enter to confirm · Esc to cancel",
		}, "\n")
		now := time.Date(2026, 12, 29, 12, 30, 0, 0, time.UTC)
		_, sp, mock, _ := newQuotaFallbackTestEnv(t, popupScreen)
		mock.mu.Lock()
		mock.panes[0].kind = "claude"
		mock.panes[0].status = "blocked"
		mock.mu.Unlock()
		sp.mu.Lock()
		sp.nowFn = func() time.Time { return now }
		sp.st.Settings.RouterKind = "claude"
		sp.st.Settings.RouterModel = "claude-opus-4-6"
		sp.st.Settings.AskPermissions = true
		sp.setRouterLaunch(sp.routerLaunchConfigFor(sp.st.Settings))
		sp.mu.Unlock()

		live := map[string]liveAgent{
			routerName: {Name: routerName, Pane: "w1:p1", Kind: "claude", Status: "blocked"},
		}
		plan := &tickPlan{blockedRouterPane: "w1:p1", blockedRouterKind: "claude"}
		sp.processBlockedRouterPane(context.Background(), live, plan, now)

		mock.mu.Lock()
		sentKeys := len(mock.sentKeys)
		closedCount := len(mock.closedWS)
		mock.mu.Unlock()
		if sentKeys != 0 {
			t.Fatalf("ask-before-tool mode must NOT send keys, got sentKeys=%d", sentKeys)
		}
		if closedCount != 0 {
			t.Fatalf("ask-before-tool mode must NOT kill pane silently, got closedWS=%v", mock.closedWS)
		}
		sp.mu.Lock()
		var card *Entry
		for i := len(sp.st.Entries) - 1; i >= 0; i-- {
			if sp.st.Entries[i].Role == "collie" && len(sp.st.Entries[i].SwitchOptions) > 0 {
				card = sp.st.Entries[i]
				break
			}
		}
		sp.mu.Unlock()
		if card == nil || !strings.Contains(card.Text, "安全分类器") {
			t.Fatalf("ask-before-tool mode must surface clear refusal dialog notice card, got %+v", card)
		}
	})
}
