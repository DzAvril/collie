package collie

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestHarness1229SpawnResumeWarmMetaAtomicUpdate(t *testing.T) {
	t.Parallel()

	newWarmEnv := func(t *testing.T) (*Server, *Super, *workerErrMockHerdr) {
		t.Helper()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)
		now := time.Now()
		sp.mu.Lock()
		sp.st.Entries = append(sp.st.Entries,
			&Entry{ID: "e10", Role: "user", Thread: mainThread, At: now.Add(-10 * time.Minute), Text: "first task", Topic: "Topic A"},
			&Entry{ID: "e20", Role: "user", Thread: mainThread, At: now.Add(-2 * time.Minute), Text: "second task"},
			&Entry{ID: "e21", Role: "user", Thread: mainThread, At: now.Add(-90 * time.Second), Text: "race task A"},
			&Entry{ID: "e22", Role: "user", Thread: mainThread, At: now.Add(-80 * time.Second), Text: "race task B"},
		)
		sp.st.Workers["wk-warm"] = &Worker{
			Name: "wk-warm", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-warm",
			Model: "o4-mini", Effort: "medium", Topic: "Topic A",
			Label: "v1", OriginEntry: "e10", OneShot: false, NoTurnEndWake: false,
			Status: workerStatusDone, ReportAt: now.Add(-time.Minute), ReportDoneAt: now.Add(-time.Minute),
			LastReport: "round 1 done", CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.st.Threads[mainThread] = &Thread{ID: mainThread, Subscribers: []string{routerName}}
		sp.workerOneShotGrace = 2 * time.Minute
		sp.scheduleWorkerOneShotRetireLocked(sp.st.Workers["wk-warm"], sp.st.Workers["wk-warm"].ReportAt)
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].name = "wk-warm"
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-warm"
		mock.panes[0].cwd = sp.dir
		mock.mu.Unlock()
		return srv, sp, mock
	}

	t.Run("pure_hub_metadata_updates_in_place_on_warm_send_and_revives_closed_topic", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock := newWarmEnv(t)
		attachRealAgentGetMock(srv, mock, nil)
		sp.mu.Lock()
		sp.st.ClosedTopics = map[string]string{"topic b": "e20"}
		sp.mu.Unlock()

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume":           "wk-warm",
			"task":             "run round 2 with updated metadata",
			"model":            "o4-mini",
			"effort":           "medium",
			"name":             "wk-warm",
			"thread":           mainThread,
			"cwd":              sp.dir,
			"kind":             "codex",
			"machine":          "hub",
			"origin":           "e20",
			"label":            "v2-audit",
			"topic":            "Topic B",
			"oneshot":          true,
			"no_turn_end_wake": true,
			"subscribe":        true,
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("warm send with pure Hub metadata: code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp["action"] != "send" || resp["sent"] != true || resp["label"] != "v2-audit" ||
			resp["topic"] != "Topic B" || resp["origin_entry"] != "e20" ||
			resp["oneshot"] != true || resp["no_turn_end_wake"] != true {
			t.Fatalf("unexpected warm send response: %+v", resp)
		}

		sp.mu.Lock()
		wk := sp.st.Workers["wk-warm"]
		_, closedStill := sp.st.ClosedTopics["topic b"]
		subscribed := slices.Contains(sp.st.Threads[mainThread].Subscribers, "wk-warm")
		e20 := sp.findEntryLocked("e20")
		retireArmed := sp.workerOneShotRetireArmedLocked("wk-warm")
		trigCount := len(sp.st.Triggers)
		sp.mu.Unlock()

		if wk.OriginEntry != "e20" || wk.Label != "v2-audit" || wk.Topic != "Topic B" || !wk.OneShot || !wk.NoTurnEndWake {
			t.Fatalf("Hub metadata not atomically updated in place: %+v", wk)
		}
		if !subscribed {
			t.Fatal("expected wk-warm added to thread subscribers")
		}
		if closedStill {
			t.Fatal("expected closed Topic B to be revived on warm send")
		}
		if e20 == nil || e20.Topic != "Topic B" {
			t.Fatalf("expected e20 bound to Topic B, got %+v", e20)
		}
		if retireArmed {
			t.Fatal("warm send must cancel pending oneshot retire timer")
		}
		if trigCount != 1 {
			t.Fatalf("expected 1 queued trigger, got %d", trigCount)
		}

		// Reset to idle with no queued triggers and verify explicit false toggles work.
		sp.mu.Lock()
		sp.st.Triggers = nil
		wk.Status = workerStatusDone
		delete(sp.workerPromptAt, wk.Name)
		sp.mu.Unlock()

		rec2 := callSuperSpawn(t, srv, map[string]any{
			"resume":           "wk-warm",
			"task":             "toggle flags off",
			"no_turn_end_wake": false,
			"subscribe":        false,
		})
		if rec2.Code != http.StatusAccepted {
			t.Fatalf("second warm send: code=%d body=%s, want 202", rec2.Code, rec2.Body.String())
		}
		sp.mu.Lock()
		gotNoWake := wk.NoTurnEndWake
		gotSub := slices.Contains(sp.st.Threads[mainThread].Subscribers, "wk-warm")
		gotOneShot := wk.OneShot
		sp.mu.Unlock()
		if gotNoWake || gotSub || !gotOneShot {
			t.Fatalf("flag toggle mismatch: no_turn_end_wake=%v sub=%v oneshot=%v", gotNoWake, gotSub, gotOneShot)
		}
	})

	t.Run("process_level_overrides_reject_400_without_dirty_writing_hub_metadata", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			field string
			val   any
		}{
			{"model", "o3"},
			{"effort", "high"},
			{"name", "wk-other"},
			{"thread", "chat:other"},
			{"cwd", "/tmp/another-workspace"},
			{"kind", "claude"},
			{"machine", "remote-node"},
		}
		for _, tc := range cases {
			t.Run(tc.field, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock := newWarmEnv(t)
				attachRealAgentGetMock(srv, mock, nil)
				sp.mu.Lock()
				sp.st.ClosedTopics = map[string]string{"dirty topic": "e20"}
				sp.mu.Unlock()

				payload := map[string]any{
					"resume":           "wk-warm",
					"task":             "should reject",
					"origin":           "e20",
					"label":            "dirty-label",
					"topic":            "Dirty Topic",
					"oneshot":          true,
					"no_turn_end_wake": true,
					"subscribe":        true,
					tc.field:           tc.val,
				}
				rec := callSuperSpawn(t, srv, payload)
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.field) {
					t.Fatalf("%s: got code=%d body=%s, want 400 mentioning %q", tc.field, rec.Code, rec.Body.String(), tc.field)
				}
				sp.mu.Lock()
				wk := sp.st.Workers["wk-warm"]
				_, closedStill := sp.st.ClosedTopics["dirty topic"]
				sub := slices.Contains(sp.st.Threads[mainThread].Subscribers, "wk-warm")
				trigCount := len(sp.st.Triggers)
				sp.mu.Unlock()
				if wk.Label != "v1" || wk.Topic != "Topic A" || wk.OriginEntry != "e10" || wk.OneShot || wk.NoTurnEndWake || sub || !closedStill || trigCount != 0 {
					t.Fatalf("%s: rejected 400 dirty-wrote state: wk=%+v sub=%v closed=%v triggers=%d", tc.field, wk, sub, closedStill, trigCount)
				}
			})
		}
	})

	t.Run("warm_send_failure_never_dirty_writes_hub_metadata", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name        string
			liveStatus  string
			attachProbe bool
			probeHook   func(sp *Super)
		}{
			{"live_working_409", "working", true, nil},
			{"live_error_409", "error", true, nil},
			{"probe_failed_409", "idle", false, nil},
			{"toctou_error_409", "idle", true, func(sp *Super) {
				sp.mu.Lock()
				sp.st.Workers["wk-warm"].Status = workerStatusError
				sp.st.Workers["wk-warm"].LastError = "429 rate limited"
				sp.mu.Unlock()
			}},
			{"toctou_hibernating_409", "idle", true, func(sp *Super) {
				sp.mu.Lock()
				sp.st.Workers["wk-warm"].Hibernating = true
				sp.mu.Unlock()
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock := newWarmEnv(t)
				sp.mu.Lock()
				sp.st.ClosedTopics = map[string]string{"dirty closed": "e20"}
				sp.mu.Unlock()
				mock.mu.Lock()
				mock.panes[0].status = tc.liveStatus
				mock.mu.Unlock()
				if tc.attachProbe {
					var hook func(string)
					if tc.probeHook != nil {
						hook = func(target string) {
							if target == "w1:p1" {
								tc.probeHook(sp)
							}
						}
					}
					attachRealAgentGetMock(srv, mock, hook)
				}

				rec := callSuperSpawn(t, srv, map[string]any{
					"resume":           "wk-warm",
					"task":             "must fail cleanly without dirty writes",
					"origin":           "e20",
					"label":            "dirty-label",
					"topic":            "Dirty Closed",
					"oneshot":          true,
					"no_turn_end_wake": true,
					"subscribe":        true,
				})
				if rec.Code != http.StatusConflict {
					t.Fatalf("%s: got code=%d body=%s, want 409", tc.name, rec.Code, rec.Body.String())
				}
				sp.mu.Lock()
				wk := sp.st.Workers["wk-warm"]
				_, closedStill := sp.st.ClosedTopics["dirty closed"]
				sub := slices.Contains(sp.st.Threads[mainThread].Subscribers, "wk-warm")
				trigCount := len(sp.st.Triggers)
				sp.mu.Unlock()
				if wk.Label != "v1" || wk.Topic != "Topic A" || wk.OriginEntry != "e10" || wk.OneShot || wk.NoTurnEndWake || sub || !closedStill || trigCount != 0 {
					t.Fatalf("%s: failed warm send dirty-wrote Hub metadata: wk=%+v sub=%v closed=%v triggers=%d", tc.name, wk, sub, closedStill, trigCount)
				}
			})
		}
	})

	t.Run("concurrent_warm_sends_with_distinct_metadata_commit_only_winner_atomically", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock := newWarmEnv(t)
		var arrMu sync.Mutex
		arrived := 0
		release := make(chan struct{})
		attachRealAgentGetMock(srv, mock, func(target string) {
			if target != "w1:p1" {
				return
			}
			arrMu.Lock()
			arrived++
			if arrived == 2 {
				close(release)
			}
			arrMu.Unlock()
			select {
			case <-release:
			case <-time.After(3 * time.Second):
			}
		})

		type reqSpec struct {
			label   string
			topic   string
			origin  string
			oneshot bool
			noWake  bool
			task    string
		}
		specs := []reqSpec{
			{label: "lbl-A", topic: "Topic Win A", origin: "e21", oneshot: true, noWake: false, task: "follow-up A"},
			{label: "lbl-B", topic: "Topic Win B", origin: "e22", oneshot: false, noWake: true, task: "follow-up B"},
		}
		codes := make([]int, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i, sc := range specs {
			go func(idx int, s reqSpec) {
				defer wg.Done()
				rec := callSuperSpawn(t, srv, map[string]any{
					"resume":           "wk-warm",
					"task":             s.task,
					"label":            s.label,
					"topic":            s.topic,
					"origin":           s.origin,
					"oneshot":          s.oneshot,
					"no_turn_end_wake": s.noWake,
				})
				codes[idx] = rec.Code
			}(i, sc)
		}
		wg.Wait()

		winner := -1
		n202, n409 := 0, 0
		for i, c := range codes {
			switch c {
			case http.StatusAccepted:
				n202++
				winner = i
			case http.StatusConflict:
				n409++
			default:
				t.Fatalf("unexpected status code[%d]=%d", i, c)
			}
		}
		if n202 != 1 || n409 != 1 || winner < 0 {
			t.Fatalf("expected exactly one 202 and one 409, got %v", codes)
		}
		want := specs[winner]
		sp.mu.Lock()
		wk := sp.st.Workers["wk-warm"]
		trigCount := len(sp.st.Triggers)
		sp.mu.Unlock()
		if trigCount != 1 {
			t.Fatalf("expected 1 trigger, got %d", trigCount)
		}
		if wk.Label != want.label || wk.Topic != want.topic || wk.OriginEntry != want.origin || wk.OneShot != want.oneshot || wk.NoTurnEndWake != want.noWake {
			t.Fatalf("torn or loser metadata observed: got (%q,%q,%q,oneshot=%v,noWake=%v), want winner %+v",
				wk.Label, wk.Topic, wk.OriginEntry, wk.OneShot, wk.NoTurnEndWake, want)
		}
	})

	t.Run("unresolvable_origin_never_bleeds_stale_origin_topic_onto_parallel_worker", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock := newWarmEnv(t)
		attachRealAgentGetMock(srv, mock, nil)
		// Parallel worker shares OriginEntry="e10" (Topic A) while owning distinct Topic="Topic B".
		sp.mu.Lock()
		sp.st.Workers["wk-warm"].OriginEntry = "e10"
		sp.st.Workers["wk-warm"].Topic = "Topic B"
		sp.st.Triggers = append(sp.st.Triggers, &Trigger{
			ID: "t999", Source: "timer", Thread: mainThread, From: "m1",
			Text: "scheduled check", Status: "delivered", At: time.Now().Add(-30 * time.Second),
		})
		sp.mu.Unlock()

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume": "wk-warm",
			"origin": "t999",
			"task":   "follow up from unattributed trigger",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("warm send with unresolvable trigger origin: code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		sp.mu.Lock()
		wk := sp.st.Workers["wk-warm"]
		gotOrigin, gotTopic := wk.OriginEntry, wk.Topic
		sp.mu.Unlock()
		if gotTopic != "Topic B" {
			t.Fatalf("unresolvable --origin bled stale OriginEntry topic: got Topic=%q, want %q", gotTopic, "Topic B")
		}
		if gotOrigin != "e10" {
			t.Fatalf("unresolvable --origin unexpectedly altered OriginEntry: got %q, want %q", gotOrigin, "e10")
		}
	})

	t.Run("origin_only_binding_syncs_messages_md", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock := newWarmEnv(t)
		attachRealAgentGetMock(srv, mock, nil)
		sp.mu.Lock()
		sp.st.Workers["wk-warm"].Topic = "Topic B"
		sp.mu.Unlock()

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume": "wk-warm",
			"origin": "e20",
			"task":   "bind e20 to existing Topic B",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("origin-only warm send: code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		sp.mu.Lock()
		e20 := sp.findEntryLocked("e20")
		sp.mu.Unlock()
		if e20 == nil || e20.Topic != "Topic B" {
			t.Fatalf("expected e20 bound to Topic B, got %+v", e20)
		}
		msgBytes, err := os.ReadFile(filepath.Join(sp.memDir(), "messages.md"))
		if err != nil {
			t.Fatalf("read memory/messages.md: %v", err)
		}
		if !strings.Contains(string(msgBytes), "Topic B") {
			t.Fatalf("expected memory/messages.md to reflect newly bound Topic B:\n%s", string(msgBytes))
		}
	})
}

func TestHarness1229DreamIndexShardingAndAutoCompactBudget(t *testing.T) {
	resetHistoryForTest(t)

	t.Run("auto_compact_window_clamps_dream_budget_and_context_window_spec", func(t *testing.T) {
		cases := []struct {
			name       string
			spec       contextWindowSpec
			wantTokens int
			wantBudget int
		}{
			{"1M_no_autocompact", contextWindowSpec{ContextWindow: 1000000}, 1000000, dreamSessionBudget1M},
			{"1M_with_350K_autocompact", contextWindowSpec{ContextWindow: 1000000, AutoCompactWindow: 350000}, safeAutoCompactTokens(350000), dreamSessionBudgetDefault},
			{"1M_with_500K_autocompact", contextWindowSpec{ContextWindow: 1000000, AutoCompactWindow: 500000}, safeAutoCompactTokens(500000), dreamSessionBudgetMid},
			{"512K_with_409K_autocompact", contextWindowSpec{ContextWindow: 512000, AutoCompactWindow: 409600}, safeAutoCompactTokens(409600), dreamSessionBudgetDefault},
			{"1M_with_40pct_override", contextWindowSpec{ContextWindow: 1000000, AutoCompactPct: 40}, safeAutoCompactTokens(400000), dreamSessionBudgetDefault},
			{"autocompact_only_400K", contextWindowSpec{AutoCompactWindow: 400000}, safeAutoCompactTokens(400000), dreamSessionBudgetDefault},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := dreamEffectiveWindowTokens(tc.spec); got != tc.wantTokens {
					t.Fatalf("dreamEffectiveWindowTokens(%+v) = %d, want %d", tc.spec, got, tc.wantTokens)
				}
				if got := dreamSessionLogBudgetForSpec(tc.spec); got != tc.wantBudget {
					t.Fatalf("dreamSessionLogBudgetForSpec(%+v) = %d, want %d", tc.spec, got, tc.wantBudget)
				}
			})
		}

		// dreamContextWindowLocked preserves full contextWindowSpec including AutoCompactWindow,
		// and merges runtime AutoCompactWindow from routerUsage/canonical/probe when configured
		// EngineOverrides only specifies ContextWindow.
		_, sp, _ := newWorkerErrTestEnv(t, nil)
		sp.mu.Lock()
		sp.st.Settings.RouterKind = "cursor"
		sp.routerUsage = ctxUsage{Used: 120000, Window: 1000000, AutoCompactWindow: 350000}
		gotSpec, same := sp.dreamContextWindowLocked()
		sp.mu.Unlock()
		if !same || gotSpec.ContextWindow != 1000000 || gotSpec.AutoCompactWindow != 350000 {
			t.Fatalf("dreamContextWindowLocked() = (%+v, %v), want ({1000000, 350000}, true)", gotSpec, same)
		}

		// Config override specifies ContextWindow=1M only -> still merges live AutoCompactWindow=350K.
		sp.mu.Lock()
		sp.st.Settings.EngineOverrides = map[string]EngineLaunchOverride{
			"cursor": {ContextWindow: 1000000},
		}
		gotCfgMerged, sameCfg := sp.dreamContextWindowLocked()
		sp.mu.Unlock()
		if !sameCfg || gotCfgMerged.ContextWindow != 1000000 || gotCfgMerged.AutoCompactWindow != 350000 {
			t.Fatalf("cfg override + routerUsage merge = (%+v, %v), want ({1000000, 350000}, true)", gotCfgMerged, sameCfg)
		}
		if gotBudget := dreamSessionLogBudgetForSpec(gotCfgMerged); gotBudget != dreamSessionBudgetDefault {
			t.Fatalf("merged budget = %d, want %d (240 KiB)", gotBudget, dreamSessionBudgetDefault)
		}

		// When routerUsage omits AutoCompactWindow, probe spec still supplies AutoCompactWindow.
		sp.mu.Lock()
		sp.routerUsage = ctxUsage{Used: 120000, Window: 1000000}
		sp.routerWindowProbe = &routerWindowProbeCache{
			found: true,
			spec:  contextWindowSpec{ContextWindow: 1000000, AutoCompactWindow: 350000},
		}
		gotProbeMerged, sameProbe := sp.dreamContextWindowLocked()
		sp.mu.Unlock()
		if !sameProbe || gotProbeMerged.ContextWindow != 1000000 || gotProbeMerged.AutoCompactWindow != 350000 {
			t.Fatalf("cfg override + probe merge = (%+v, %v), want ({1000000, 350000}, true)", gotProbeMerged, sameProbe)
		}
	})

	t.Run("large_input_and_single_giant_session_shard_strictly_under_200KiB_and_180KiB_and_clean_stale_shards", func(t *testing.T) {
		_, sp, _ := newWorkerErrTestEnv(t, nil)
		base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
		sp.setLastDream(base.Add(-time.Hour))

		// Seed >250 KiB of chat entries so dream/input.md itself must enforce <200 KiB.
		sp.mu.Lock()
		longMsg := strings.Repeat("中文对话内容 payload ", 20)
		for i := 0; i < 650; i++ {
			sp.st.Entries = append(sp.st.Entries, &Entry{
				ID: fmt.Sprintf("e%d", i+1), Role: "user", Thread: mainThread,
				At: base.Add(time.Duration(i) * time.Minute), Text: fmt.Sprintf("msg-%d %s", i, longMsg),
			})
		}
		sp.st.Settings.RouterKind = "cursor"
		sp.routerUsage = ctxUsage{Used: 150000, Window: 1000000}
		sp.mu.Unlock()

		// Pre-seed stale shards from a previous Dream run.
		staleDir := filepath.Join(sp.routerDir(), "dream", "sessions")
		if err := os.MkdirAll(staleDir, 0o700); err != nil {
			t.Fatal(err)
		}
		staleFile := filepath.Join(staleDir, "99-stale-leftover.md")
		if err := os.WriteFile(staleFile, []byte("STALE_SHARD_CONTENT"), 0o600); err != nil {
			t.Fatal(err)
		}

		// Create 1 giant unflushed session (>240 KiB formatted: one long multi-step
		// turn whose transcript retains all messages past 180 KiB so it must split
		// cleanly on UTF-8 boundaries into -p1/-p2 shards) plus 1 normal flushed session (~90 KiB).
		makeLongTurnMsgs := func(tag string, steps int, bodyUnit string, reps int) []map[string]any {
			chunk := strings.Repeat(bodyUnit+tag+" ", reps)
			msgs := make([]map[string]any, 0, steps+1)
			msgs = append(msgs, map[string]any{"type": "user", "text": "[collie] 1 new event\n\n#t1 · chat:main · chat · from you\n  start " + tag})
			for i := 0; i < steps; i++ {
				msgs = append(msgs, map[string]any{"type": "assistant", "text": fmt.Sprintf("step %d %s", i, chunk)})
			}
			return msgs
		}
		makeMultiTurnMsgs := func(tag string, turns int, bodyUnit string, reps int) []map[string]any {
			chunk := strings.Repeat(bodyUnit+tag+" ", reps)
			msgs := make([]map[string]any, 0, turns*2)
			for i := 0; i < turns; i++ {
				msgs = append(msgs,
					map[string]any{"type": "user", "text": fmt.Sprintf("[collie] 1 new event\n\n#t%d · chat:main · chat · from you\n  turn %d %s", i+1, i, chunk)},
					map[string]any{"type": "assistant", "text": fmt.Sprintf("reply %d %s", i, chunk)},
				)
			}
			return msgs
		}
		writeACPTestTranscript(t, sp, "cursor", "sess-giant-unflushed", "", makeLongTurnMsgs("GIANT_UNFLUSHED", 180, "长篇中文推理与工具上下文记录", 40))
		sp.s.remember(&Ended{
			Kind: "cursor", Cwd: sp.routerDir(), Name: routerName, Session: "sess-giant-unflushed",
			Ended: base.Add(2 * time.Hour), Title: "Router Giant", Unflushed: true,
		})
		writeACPTestTranscript(t, sp, "cursor", "sess-normal-flushed", "", makeMultiTurnMsgs("NORMAL_FLUSHED", 35, "detailed reasoning line ", 25))
		sp.s.remember(&Ended{
			Kind: "cursor", Cwd: sp.routerDir(), Name: routerName, Session: "sess-normal-flushed",
			Ended: base.Add(4 * time.Hour), Title: "Router Normal", Unflushed: false,
		})

		if err := sp.writeDreamInput(); err != nil {
			t.Fatalf("writeDreamInput(1M): %v", err)
		}
		inputRaw, err := os.ReadFile(filepath.Join(sp.routerDir(), "dream", "input.md"))
		if err != nil {
			t.Fatal(err)
		}
		if len(inputRaw) >= dreamInputMaxBytes {
			t.Fatalf("dream/input.md size=%d >= %d (200 KiB)", len(inputRaw), dreamInputMaxBytes)
		}
		if !utf8.Valid(inputRaw) {
			t.Fatal("dream/input.md is not valid UTF-8")
		}
		inputTxt := string(inputRaw)
		for _, want := range []string{
			"[unflushed — rotated without memory handover]",
			"dream/sessions/01-sess-giant-unflushed-p1.md",
			"dream/sessions/01-sess-giant-unflushed-p2.md",
			"dream/sessions/02-sess-normal-flushed.md",
		} {
			if !strings.Contains(inputTxt, want) {
				t.Fatalf("dream/input.md index missing %q", want)
			}
		}

		// Verify stale shard was cleaned and every current shard is strictly <180 KiB & valid UTF-8.
		if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
			t.Fatalf("expected stale shard %s removed, stat err=%v", staleFile, err)
		}
		entries, err := os.ReadDir(staleDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) < 3 {
			t.Fatalf("expected >=3 shard files (split giant + normal), got %d", len(entries))
		}
		for _, ent := range entries {
			b, err := os.ReadFile(filepath.Join(staleDir, ent.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if len(b) >= dreamSessionShardMaxBytes {
				t.Fatalf("shard %s size=%d >= %d (180 KiB)", ent.Name(), len(b), dreamSessionShardMaxBytes)
			}
			if !utf8.Valid(b) {
				t.Fatalf("shard %s is not valid UTF-8", ent.Name())
			}
		}

		// Now clamp with AutoCompactWindow=350K -> budget drops from 640 KiB to 240 KiB;
		// unflushed session stays prioritized while flushed session is omitted and old shards cleaned.
		sp.mu.Lock()
		sp.routerUsage = ctxUsage{Used: 150000, Window: 1000000, AutoCompactWindow: 350000}
		sp.mu.Unlock()
		if err := sp.writeDreamInput(); err != nil {
			t.Fatalf("writeDreamInput(1M+350K compact): %v", err)
		}
		clampedRaw, err := os.ReadFile(filepath.Join(sp.routerDir(), "dream", "input.md"))
		if err != nil {
			t.Fatal(err)
		}
		if len(clampedRaw) >= dreamInputMaxBytes {
			t.Fatalf("clamped dream/input.md size=%d >= 200 KiB", len(clampedRaw))
		}
		clampedTxt := string(clampedRaw)
		if !strings.Contains(clampedTxt, "older sessions left out for length") {
			t.Fatalf("1M+350K AutoCompactWindow should clamp budget to 240 KiB and omit flushed session")
		}
		if !strings.Contains(clampedTxt, "01-sess-giant-unflushed") {
			t.Fatal("clamped 240 KiB budget must prioritize unflushed session")
		}
		if strings.Contains(clampedTxt, "sess-normal-flushed") {
			t.Fatal("flushed session should be omitted under 240 KiB clamped budget")
		}
		clampedEntries, err := os.ReadDir(staleDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, ent := range clampedEntries {
			if strings.Contains(ent.Name(), "sess-normal-flushed") {
				t.Fatalf("stale flushed shard %s leaked after re-write under clamped budget", ent.Name())
			}
		}

		// Advancing lastDream past all sessions clears dream/sessions/ completely.
		sp.setLastDream(base.Add(10 * time.Hour))
		if err := sp.writeDreamInput(); err != nil {
			t.Fatalf("writeDreamInput(empty): %v", err)
		}
		emptyEntries, err := os.ReadDir(staleDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(emptyEntries) != 0 {
			t.Fatalf("expected 0 shards when no sessions exist, got %d", len(emptyEntries))
		}
	})

	t.Run("dreamPrompt_guides_on_demand_session_index_reading_and_unflushed_priority", func(t *testing.T) {
		p := renderDreamPrompt("2026-12-29-0400", "collie", upFrontBudget>>10, "", false)
		for _, want := range []string{"session index", "dream/sessions/", "unflushed"} {
			if !strings.Contains(p, want) {
				t.Fatalf("dreamPrompt missing %q:\n%s", want, p)
			}
		}
	})
}

func TestHarness1229TaskStopExemptAndPostDoneBgWakeSuppression(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("taskstop_exempt_while_bash_taskoutput_and_rw_tools_not_exempt", func(t *testing.T) {
		t.Parallel()
		for _, exempt := range []string{"TaskStop", "taskstop", "task_stop", "TodoWrite", "update_steps", "update_plan"} {
			if !isPostReportExemptToolName(exempt) {
				t.Fatalf("isPostReportExemptToolName(%q) = false, want true", exempt)
			}
		}
		// TaskStop must NOT be classified as a UI plan/checklist tool.
		for _, nonPlan := range []string{"TaskStop", "task_stop"} {
			if isPlanToolName(nonPlan) {
				t.Fatalf("isPlanToolName(%q) = true, want false (must not pollute plan card)", nonPlan)
			}
		}
		for _, nonExempt := range []string{"TaskOutput", "task_output", "Bash", "Read", "Write", "Edit", "MultiEdit"} {
			if isPostReportExemptToolName(nonExempt) {
				t.Fatalf("isPostReportExemptToolName(%q) = true, want false", nonExempt)
			}
		}

		t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
		reportAt := t0
		reportMsg := &Message{Kind: "tool", Name: "Bash", Input: `collie report --done "finished"`, StartedAt: t0.UnixMilli(), DurationMs: 100}

		// Transcript: TaskStop after report is exempt.
		msgsTaskStop := []*Message{
			{Kind: "user", Text: "run audit", StartedAt: t0.Add(-10 * time.Second).UnixMilli()},
			reportMsg,
			{Kind: "tool", Name: "TaskStop", Input: `{"task_id":"bg1"}`, StartedAt: t0.Add(3 * time.Second).UnixMilli(), DurationMs: 50},
		}
		if transcriptHasPostReportWork(msgsTaskStop, reportAt, t0.Add(-10*time.Second)) {
			t.Fatal("TaskStop after collie report must be exempt")
		}

		// Transcript: TaskOutput, Bash, Edit after report are NOT exempt.
		for _, toolName := range []string{"TaskOutput", "Bash", "Edit", "Write", "Read"} {
			msgs := []*Message{
				{Kind: "user", Text: "run audit", StartedAt: t0.Add(-10 * time.Second).UnixMilli()},
				reportMsg,
				{Kind: "tool", Name: toolName, Input: `{"x":"y"}`, StartedAt: t0.Add(3 * time.Second).UnixMilli(), DurationMs: 50},
			}
			if !transcriptHasPostReportWork(msgs, reportAt, t0.Add(-10*time.Second)) {
				t.Fatalf("%s after collie report must NOT be exempt", toolName)
			}
		}

		// Screen fallback: TaskStop exempt, TaskOutput/Bash NOT exempt.
		if _, after, _ := inspectScreenPostReportTools("⏺ Bash(collie report --done ok)\n⏺ TaskStop(bg1)\n❯ "); after {
			t.Fatal("screen TaskStop after collie report must be exempt")
		}
		if _, after, _ := inspectScreenPostReportTools("⏺ Bash(collie report --done ok)\n⏺ TaskOutput(bg1)\n❯ "); !after {
			t.Fatal("screen TaskOutput after collie report must NOT be exempt")
		}
		if _, after, _ := inspectScreenPostReportTools("⏺ Bash(collie report --done ok)\n⏺ Bash(ls -la)\n❯ "); !after {
			t.Fatal("screen Bash after collie report must NOT be exempt")
		}
	})

	t.Run("post_done_task_notification_suppression_matrix", func(t *testing.T) {
		t.Parallel()
		type bgCase struct {
			name            string
			reportDone      bool
			doReport        bool
			sendAfterReport bool
			bgToolName      string
			bgToolInput     map[string]any
			callFreshReport bool
			wantTurns       int
			wantStatus      string
		}
		cases := []bgCase{
			{
				name:       "done_zero_tool_task_notification_suppressed",
				reportDone: true, doReport: true,
				wantTurns: 0, wantStatus: workerStatusDone,
			},
			{
				name:       "done_taskstop_only_task_notification_suppressed",
				reportDone: true, doReport: true,
				bgToolName: "TaskStop", bgToolInput: map[string]any{"task_id": "bg-1"},
				wantTurns: 0, wantStatus: workerStatusDone,
			},
			{
				name:       "done_with_bash_tool_task_notification_wakes",
				reportDone: true, doReport: true,
				bgToolName: "Bash", bgToolInput: map[string]any{"command": "tail -n 20 job.log"},
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "done_with_taskoutput_tool_task_notification_wakes",
				reportDone: true, doReport: true,
				bgToolName: "TaskOutput", bgToolInput: map[string]any{"task_id": "bg-1"},
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "done_with_edit_tool_task_notification_wakes",
				reportDone: true, doReport: true,
				bgToolName: "Edit", bgToolInput: map[string]any{"file_path": "fix.go"},
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "progress_report_without_done_still_wakes",
				reportDone: false, doReport: true,
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "never_reported_still_wakes",
				reportDone: false, doReport: false,
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "done_with_external_send_after_report_still_wakes",
				reportDone: true, doReport: true, sendAfterReport: true,
				wantTurns: 1, wantStatus: workerStatusDone,
			},
			{
				name:       "done_with_fresh_non_done_report_in_bg_turn_wakes_via_report",
				reportDone: true, doReport: true,
				bgToolName: "Bash", bgToolInput: map[string]any{"command": `collie report "late update"`},
				callFreshReport: true,
				wantTurns:       0, wantStatus: workerStatusDone,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
				var clkMu sync.Mutex
				curNow := t0
				setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

				sessID := "sess-bg-" + tc.name
				srv, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-bg", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: sessID, cwd: "/tmp/work", screen: "Working..."},
				})
				t.Cleanup(sp.cancelAllWorkerOneShotRetires)
				sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
				sp.workerFlushGrace = -1
				sp.workerOneShotGrace = 2 * time.Minute

				txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-bg", sessID+".jsonl")
				u1 := claudeUserTextLine(t0.Add(-30*time.Second), "execute audit task")
				repCmd := `collie report "progress"`
				if tc.reportDone {
					repCmd = `collie report --done "audit finished"`
				}
				lines := []string{u1}
				if tc.doReport {
					lines = append(lines,
						claudeToolUseLine(t0.Add(-5*time.Second), "m1", "tu_rep", "Bash", map[string]any{"command": repCmd}),
						claudeToolResultLine(t0.Add(-4500*time.Millisecond), "tu_rep", `{"ok": true}`),
					)
				}
				lines = append(lines, claudeAssistantTextLine(t0.Add(-4*time.Second), "m2", "Round 1 reply."))
				writeJSONLLines(t, txPath, lines)

				sp.mu.Lock()
				sp.st.Workers["wk-bg"] = &Worker{
					Name: "wk-bg", Kind: "claude", Cwd: "/tmp/work", Task: "execute audit task",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
				}
				sp.initWorkerRetryMapsLocked()
				sp.workerTurnAt["wk-bg"] = t0.Add(-30 * time.Second)
				sp.mu.Unlock()

				// 1) Turn 1 report + settle to steady done.
				if tc.doReport {
					setNow(t0.Add(-5 * time.Second))
					if err := sp.reportWorkerWithOpts("wk-bg", "", "round 1 report", tc.reportDone); err != nil {
						t.Fatalf("reportWorkerWithOpts: %v", err)
					}
				}
				setNow(t0)
				mock.setPane("wk-bg", "done", "❯ ")
				sp.tick(ctx)

				// Clear Turn 1 triggers so we isolate Turn 2's notification behavior.
				sp.mu.Lock()
				sp.st.Triggers = nil
				if tc.sendAfterReport {
					sp.st.Triggers = append(sp.st.Triggers, &Trigger{
						ID: "t-ext-send", Source: "router", Thread: mainThread,
						Targets: []string{"wk-bg"}, Text: "follow up question", Status: "delivered",
						At: t0.Add(2 * time.Second),
					})
				}
				sp.mu.Unlock()

				// 2) Turn 2: `<task-notification>` arrives at t0+10s -> pane flips working -> done.
				setNow(t0.Add(10 * time.Second))
				lines = append(lines, claudeMonitorNotificationLine(t0.Add(10*time.Second), "task-notification"))
				if tc.bgToolName != "" {
					lines = append(lines,
						claudeToolUseLine(t0.Add(11*time.Second), "m3", "tu_bg", tc.bgToolName, tc.bgToolInput),
						claudeToolResultLine(t0.Add(11500*time.Millisecond), "tu_bg", "ok"),
					)
				}
				lines = append(lines, claudeAssistantTextLine(t0.Add(12*time.Second), "m4", "Background task notification acknowledged."))
				writeJSONLLines(t, txPath, lines)

				mock.setPane("wk-bg", "working", "Working...")
				sp.tick(ctx)

				if tc.callFreshReport {
					setNow(t0.Add(11 * time.Second))
					if err := sp.reportWorkerWithOpts("wk-bg", "", "late update", false); err != nil {
						t.Fatalf("fresh reportWorkerWithOpts: %v", err)
					}
				}

				setNow(t0.Add(13 * time.Second))
				mock.setPane("wk-bg", "done", "❯ ")
				sp.tick(ctx)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				w := sp.st.Workers["wk-bg"]
				if w.Status != tc.wantStatus {
					t.Fatalf("final status = %q, want %q", w.Status, tc.wantStatus)
				}
				gotTurns := countFinishedTurnTriggers(sp.st.Triggers)
				if gotTurns != tc.wantTurns {
					t.Fatalf("finished-a-turn triggers = %d, want %d; triggers=%+v", gotTurns, tc.wantTurns, sp.st.Triggers)
				}
				if tc.callFreshReport {
					foundReport := false
					for _, tr := range sp.st.Triggers {
						if tr != nil && tr.Meta[triggerMetaKind] == workerTriggerReport && strings.Contains(tr.Text, "late update") {
							foundReport = true
							break
						}
					}
					if !foundReport {
						t.Fatalf("expected fresh report trigger to wake router, triggers=%+v", sp.st.Triggers)
					}
				}
				if tc.reportDone && tc.bgToolName == "" && !tc.sendAfterReport && !tc.callFreshReport {
					if !sp.oneShotReportEligibleLocked(w) {
						t.Fatal("suppressed post-done zero-tool task-notification must preserve oneshot retire eligibility")
					}
				}
			})
		}
	})

	t.Run("waiting_working_waiting_done_post_done_bg_notification_excursion", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name            string
			bgToolName      string
			bgToolInput     map[string]any
			priorHardWork   bool
			wantTurns       int
			wantOneShotElig bool
			wantRetireArmed bool
		}{
			{
				name:            "zero_tool_bg_excursion_returns_to_waiting_and_settles_quietly",
				wantTurns:       0,
				wantOneShotElig: true,
				wantRetireArmed: true,
			},
			{
				name:            "taskstop_only_bg_excursion_returns_to_waiting_and_settles_quietly",
				bgToolName:      "TaskStop",
				bgToolInput:     map[string]any{"task_id": "bg-1"},
				wantTurns:       0,
				wantOneShotElig: true,
				wantRetireArmed: true,
			},
			{
				name:            "prior_hard_blocked_work_never_erased_by_later_zero_tool_bg_excursion",
				priorHardWork:   true,
				wantTurns:       1,
				wantOneShotElig: false,
				wantRetireArmed: false,
			},
			{
				name:            "substantive_bash_tool_during_bg_excursion_wakes_and_cancels_oneshot",
				bgToolName:      "Bash",
				bgToolInput:     map[string]any{"command": "cat bg1.log"},
				wantTurns:       1,
				wantOneShotElig: false,
				wantRetireArmed: false,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
				var clkMu sync.Mutex
				curNow := t0
				setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

				sessID := "sess-w2w-" + tc.name
				srv, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-w2w", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: sessID, cwd: "/tmp/work", screen: "Working..."},
				})
				t.Cleanup(sp.cancelAllWorkerOneShotRetires)
				sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
				sp.workerFlushGrace = -1
				sp.workerBgRecheckInterval = 5 * time.Second
				sp.workerWaitingConfirmDelay = 4 * time.Second
				sp.workerOneShotGrace = 2 * time.Minute

				txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-w2w", sessID+".jsonl")
				u1 := claudeUserTextLine(t0.Add(-30*time.Second), "run task with 2 background jobs")
				tuRep := claudeToolUseLine(t0.Add(-5*time.Second), "m1", "tu_rep", "Bash", map[string]any{"command": `collie report --done "audit finished"`})
				trRep := claudeToolResultLine(t0.Add(-4500*time.Millisecond), "tu_rep", `{"ok": true}`)
				a1 := claudeAssistantTextLine(t0.Add(-4*time.Second), "m2", "Reported completion.")
				lines := []string{u1, tuRep, trRep, a1}
				writeJSONLLines(t, txPath, lines)

				sp.mu.Lock()
				sp.st.Workers["wk-w2w"] = &Worker{
					Name: "wk-w2w", Kind: "claude", Cwd: "/tmp/work", Task: "run task",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
				}
				sp.initWorkerRetryMapsLocked()
				sp.workerTurnAt["wk-w2w"] = t0.Add(-30 * time.Second)
				sp.mu.Unlock()

				// 1) Report --done, then Turn 1 settles into `waiting` with 2 background tasks active.
				reportAt := t0.Add(-5 * time.Second)
				setNow(reportAt)
				if err := sp.reportWorkerWithOpts("wk-w2w", "", "audit finished", true); err != nil {
					t.Fatalf("reportWorkerWithOpts: %v", err)
				}
				setNow(t0)
				mock.setPane("wk-w2w", "done", "Reported completion.\n❯ \n  ⏵⏵ bypass permissions on · 2 background tasks · ↓ to manage")
				sp.tick(ctx)

				sp.mu.Lock()
				if sp.st.Workers["wk-w2w"].Status != workerStatusWaiting {
					sp.mu.Unlock()
					t.Fatalf("step 1: status=%q, want waiting", sp.st.Workers["wk-w2w"].Status)
				}
				sp.st.Triggers = nil
				if tc.priorHardWork {
					// Simulate an earlier hard post-report blocked dialog before the bg excursion.
					sp.markWorkerPostReportWorkLocked("wk-w2w")
					sp.cancelWorkerOneShotRetireLocked("wk-w2w")
				}
				sp.mu.Unlock()

				// 2) Background task #1 exits -> `<task-notification>` transitions waiting -> working.
				setNow(t0.Add(10 * time.Second))
				lines = append(lines, claudeMonitorNotificationLine(t0.Add(10*time.Second), "task-notification"))
				if tc.bgToolName != "" {
					lines = append(lines,
						claudeToolUseLine(t0.Add(11*time.Second), "m3", "tu_bg", tc.bgToolName, tc.bgToolInput),
						claudeToolResultLine(t0.Add(11500*time.Millisecond), "tu_bg", "ok"),
					)
				}
				lines = append(lines, claudeAssistantTextLine(t0.Add(12*time.Second), "m4", "Background task 1 exited; still waiting on task 2."))
				writeJSONLLines(t, txPath, lines)

				mock.setPane("wk-w2w", "working", "Working...")
				sp.tick(ctx)
				sp.mu.Lock()
				if sp.st.Workers["wk-w2w"].Status != workerStatusWorking {
					sp.mu.Unlock()
					t.Fatalf("step 2: status=%q, want working", sp.st.Workers["wk-w2w"].Status)
				}
				sp.mu.Unlock()

				// 3) `<task-notification>` turn ends while task #2 is STILL running (hasBg=true) -> working -> waiting.
				setNow(t0.Add(13 * time.Second))
				mock.setPane("wk-w2w", "done", "❯ \n  ⏵⏵ bypass permissions on · 1 background task · ↓ to manage")
				sp.tick(ctx)
				sp.mu.Lock()
				if sp.st.Workers["wk-w2w"].Status != workerStatusWaiting {
					sp.mu.Unlock()
					t.Fatalf("step 3: status=%q, want waiting", sp.st.Workers["wk-w2w"].Status)
				}
				if tc.wantOneShotElig {
					if sp.workerTurnAt["wk-w2w"].After(reportAt) {
						sp.mu.Unlock()
						t.Fatalf("step 3: workerTurnAt=%v remained after reportAt=%v", sp.workerTurnAt["wk-w2w"], reportAt)
					}
					if !sp.workerOneShotRetireArmedLocked("wk-w2w") {
						sp.mu.Unlock()
						t.Fatal("step 3: expected oneshot retire timer armed while back in waiting")
					}
				}
				sp.mu.Unlock()

				// 4) Background task #2 clears -> Beat 1 (t0+19s) -> Beat 2 (t0+24s) settles waiting -> done.
				setNow(t0.Add(19 * time.Second))
				mock.setPane("wk-w2w", "done", "❯ \n  ⏵⏵ bypass permissions on (shift+tab to cycle)")
				sp.tick(ctx)
				setNow(t0.Add(24 * time.Second))
				sp.tick(ctx)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				w := sp.st.Workers["wk-w2w"]
				if w.Status != workerStatusDone {
					t.Fatalf("final status=%q, want %q", w.Status, workerStatusDone)
				}
				gotTurns := countFinishedTurnTriggers(sp.st.Triggers)
				if gotTurns != tc.wantTurns {
					t.Fatalf("finished-a-turn triggers=%d, want %d; triggers=%+v", gotTurns, tc.wantTurns, sp.st.Triggers)
				}
				if gotElig := sp.oneShotReportEligibleLocked(w); gotElig != tc.wantOneShotElig {
					t.Fatalf("oneShotReportEligibleLocked=%v, want %v (turnAt=%v reportAt=%v)", gotElig, tc.wantOneShotElig, sp.workerTurnAt["wk-w2w"], w.ReportAt)
				}
				if gotArmed := sp.workerOneShotRetireArmedLocked("wk-w2w"); gotArmed != tc.wantRetireArmed {
					t.Fatalf("workerOneShotRetireArmedLocked=%v, want %v", gotArmed, tc.wantRetireArmed)
				}
			})
		}
	})
}
