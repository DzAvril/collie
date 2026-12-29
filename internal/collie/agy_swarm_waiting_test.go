package collie

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHasBackgroundAgySwarmAndSubagentFixtures(t *testing.T) {
	t.Parallel()

	const divider = "───────────────────────────────────────────────────────────────────────────────────────────────────────────────────────"

	cases := []struct {
		name          string
		screen        string
		wantBg        bool
		wantSwarmTray bool
		wantIdle      bool
	}{
		{
			name: "live agy swarm capture with 1 subagent and active Agent + Swarm tray",
			screen: strings.Join([]string{
				"● Used 9 tools (PostMessage ×2, SwarmWait ×3, ReadBoard ×2, +1) (ctrl+o to expand)",
				divider,
				">",
				divider,
				"  ● Swarm(Release Checklist)  backend-author: @coordinator [done] tests green… · 10 posts · alt+s board · alt+x dismiss",
				"  ● Agent(worker: Swarm Worker (ui-author))  Editing files · 10m59s",
				divider,
				"? for shortcuts                                                               Gemini Neon · high · 1 subagent · /agents",
			}, "\n"),
			wantBg:        true,
			wantSwarmTray: true,
			wantIdle:      false,
		},
		{
			name: "narrow terminal truncating /agents below prompt still matches plural subagents",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"? for shortcuts   Gemini Neon · high · 2 subagents",
			}, "\n"),
			wantBg:        true,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name: "active Agent tray row below prompt without status-line subagent count",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"  ● Agent(worker: Swarm Worker (verifier))  Running command · 17s",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        true,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name: "4+ concurrent Agent tray rows push prompt past 5 lines (within 10-line scan window)",
			screen: strings.Join([]string{
				"● Dispatched 4 swarm workers.",
				divider,
				">",
				divider,
				"  ● Swarm(Release Checklist (v2))  coordinator: @verifier check all · 12 posts · alt+s board · alt+x dismiss",
				"  ● Agent(worker: Swarm Worker (ui-author))  Editing files · 4m12s",
				"  ● Agent(worker: Swarm Worker (backend-author))  Running command · 3m05s",
				"  ● Agent(worker: Swarm Worker (verifier))  Generating · 1m10s",
				"  ● Agent(worker: Swarm Worker (monitor))  Thinking · 25s",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        true,
			wantSwarmTray: true,
			wantIdle:      false,
		},
		{
			name: "prompt pushed past 10 lines still matches promptless status line with /agents",
			screen: strings.Join([]string{
				"  ● Agent(worker: Swarm Worker (w1))  Editing · 1m",
				"  ● Agent(worker: Swarm Worker (w2))  Editing · 1m",
				"  ● Agent(worker: Swarm Worker (w3))  Editing · 1m",
				"  ● Agent(worker: Swarm Worker (w4))  Editing · 1m",
				"  ● Agent(worker: Swarm Worker (w5))  Editing · 1m",
				"  ● Agent(worker: Swarm Worker (w6))  Editing · 1m",
				"? for shortcuts                                                               Gemini Neon · high · 6 subagents · /agents",
			}, "\n"),
			wantBg:        true,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name: "active Swarm tray alone with zero running subagents does NOT trigger standalone hasBackground",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"  ● Swarm(Release Checklist)  ui-author: @coordinator [done] review ready… · 11 posts · alt+s board · alt+x dismiss",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: true,
			wantIdle:      true,
		},
		{
			name: "finished Swarm tray showing leading Done never triggers waiting",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"  ● Swarm(Release Checklist)  Done · 15 posts · alt+s board · alt+x dismiss",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
		{
			name: "finished Swarm tray with nested parens and Done segment never triggers waiting",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"  ● Swarm(Release Checklist (v2))  15 posts · Done · alt+x dismiss",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
		{
			name: "zero subagents is not waiting",
			screen: strings.Join([]string{
				divider,
				">",
				divider,
				"? for shortcuts                                                               Gemini Neon · high · 0 subagents · /agents",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
		{
			name:          "promptless markdown table mentioning 1 subagent is ignored",
			screen:        "| Item | Status |\n| 1 subagent | ok |\n",
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name:          "promptless prose mentioning 2 subagents is ignored",
			screen:        "Summary:\n1. Launched 2 subagents earlier and both exited cleanly.\n",
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name:          "promptless bullet mimicking Agent tray row is ignored without prompt boundary",
			screen:        "● Agent(worker: Swarm Worker (demo)) finished its checks.\n",
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      false,
		},
		{
			name: "assistant prose above prompt quoting subagent footer and Agent/Swarm tray is ignored",
			screen: strings.Join([]string{
				"● Swarm(Demo)  coordinator: hello · 3 posts · alt+s board",
				"● Agent(worker: demo)  Editing files · 10s",
				"Footer showed: Gemini Neon · high · 1 subagent · /agents",
				divider,
				">",
				divider,
				"? for shortcuts                                                               Gemini Neon · high",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
		{
			name: "prose above footerless bare prompt mentioning 1 subagent is ignored",
			screen: strings.Join([]string{
				"1 subagent · /agents",
				"> ",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
		{
			name: "prose above bare prompt below finished Swarm tray does not cross prompt boundary",
			screen: strings.Join([]string{
				"1 background task running",
				">",
				"  ● Swarm(Demo)  Done · alt+x dismiss",
			}, "\n"),
			wantBg:        false,
			wantSwarmTray: false,
			wantIdle:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasBackground(tc.screen); got != tc.wantBg {
				t.Fatalf("hasBackground() = %v, want %v\nscreen:\n%s", got, tc.wantBg, tc.screen)
			}
			if got := hasActiveAgySwarmTray(tc.screen); got != tc.wantSwarmTray {
				t.Fatalf("hasActiveAgySwarmTray() = %v, want %v\nscreen:\n%s", got, tc.wantSwarmTray, tc.screen)
			}
			if got := screenLooksIdle(tc.screen); got != tc.wantIdle {
				t.Fatalf("screenLooksIdle() = %v, want %v\nscreen:\n%s", got, tc.wantIdle, tc.screen)
			}
			if hasClaudeBackgroundShell(tc.screen) {
				t.Fatalf("hasClaudeBackgroundShell() must be false for agy screen:\n%s", tc.screen)
			}
			if tc.wantBg && !screenHasActiveWork(tc.screen) {
				t.Fatalf("hierarchy violation: hasBackground=true but screenHasActiveWork=false\nscreen:\n%s", tc.screen)
			}
		})
	}
}

func writeAgySwarmTranscript(t *testing.T, home, sessionID string, lines []string) string {
	t.Helper()
	logsDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", sessionID, ".system_generated", "logs")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logsDir, "transcript.jsonl")
	writeJSONLLines(t, path, lines)
	return path
}

func TestAgySwarmWaitWorkerLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	const (
		divider          = "────────────────────────────────────────────────────────────────────────"
		swarmActiveAgent = "● Used SwarmWait (Waiting for @mentions after #10)\n" + divider + "\n>\n" + divider +
			"\n  ● Swarm(Release Checklist)  backend-author: @coordinator [done] tests green… · 10 posts · alt+s board · alt+x dismiss" +
			"\n  ● Agent(worker: Swarm Worker (ui-author))  Editing files · 10m59s\n" + divider +
			"\n? for shortcuts                                    Gemini Neon · high · 1 subagent · /agents\n"
		swarmActiveQuietGap = "● Used SwarmWait (Waiting for @mentions after #10)\n" + divider + "\n>\n" + divider +
			"\n  ● Swarm(Release Checklist)  backend-author: @coordinator [done] tests green… · 10 posts · alt+s board · alt+x dismiss\n" + divider +
			"\n? for shortcuts                                    Gemini Neon · high\n"
		swarmFinishedDone = "All deliverables verified.\n" + divider + "\n>\n" + divider +
			"\n  ● Swarm(Release Checklist)  Done · 15 posts · alt+s board · alt+x dismiss\n" + divider +
			"\n? for shortcuts                                    Gemini Neon · high\n"
	)

	t.Run("swarm_wait with live subagent enters waiting without empty-output alert then settles cleanly on report", func(t *testing.T) {
		t.Parallel()
		_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "swarm-coord", paneID: "w1:p1", wsID: "w1", kind: "antigravity", status: "working", cwd: "/tmp/proj", screen: "Working..."},
		})
		sp.workerFlushGrace = -1
		sp.workerBgRecheckInterval = 20 * time.Millisecond
		sp.workerWaitingConfirmDelay = 20 * time.Millisecond

		sid := "10000000-0000-4000-8000-000000000001"
		t0 := time.Date(2026, 12, 29, 13, 14, 0, 0, time.UTC)
		logPath := writeAgySwarmTranscript(t, sp.s.home, sid, []string{
			`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T13:06:31Z","content":"<USER_REQUEST>/swarm run checklist</USER_REQUEST>"}`,
			`{"step_index":55,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:14:27Z","tool_calls":[{"name":"post_message","args":{"text":"@verifier check"}},{"name":"swarm_wait","args":{"since":"10"}}]}`,
			`{"step_index":56,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\n{\"status\":\"posted\",\"seq\":11}"}`,
			`{"step_index":57,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\nWaiting for a message that calls on you by name, or on @all posted after #10."}`,
		})

		sp.st.Workers["swarm-coord"] = &Worker{
			Name: "swarm-coord", Kind: "antigravity", Cwd: "/tmp/proj", Task: "/swarm run checklist",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sid,
			CreatedBy: routerName, CreatedAt: t0.Add(-10 * time.Minute), Status: workerStatusWorking,
		}
		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["swarm-coord"] = t0
		sp.workerBaseline["swarm-coord"] = workerTurnBaseline{deliveredAt: t0}
		sp.mu.Unlock()

		// Coordinator finishes swarm_wait while subagent is running in LLM mode (no child shell).
		mock.setPane("swarm-coord", "done", swarmActiveAgent)
		sp.tick(ctx)

		sp.mu.Lock()
		w := sp.st.Workers["swarm-coord"]
		if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
			sp.mu.Unlock()
			t.Fatalf("expected status=waiting with 0 alerts during active swarm, got status=%q triggers=%+v", w.Status, sp.st.Triggers)
		}
		sp.mu.Unlock()

		// Periodic waiting recheck while subagent keeps running -> must stay waiting.
		time.Sleep(30 * time.Millisecond)
		sp.tick(ctx)
		sp.mu.Lock()
		if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
			sp.mu.Unlock()
			t.Fatalf("expected worker to remain waiting across recheck, got status=%q triggers=%+v", w.Status, sp.st.Triggers)
		}
		sp.mu.Unlock()

		// Subagent reports back -> coordinator wakes, calls collie report, kills swarm, outputs final reply.
		mock.setPane("swarm-coord", "working", "Finalizing release...")
		sp.tick(ctx)
		if err := sp.Report("swarm-coord", "Release checklist landed and verified."); err != nil {
			t.Fatalf("Report: %v", err)
		}
		writeJSONLLines(t, logPath, []string{
			`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T13:06:31Z","content":"<USER_REQUEST>/swarm run checklist</USER_REQUEST>"}`,
			`{"step_index":55,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:14:27Z","tool_calls":[{"name":"post_message","args":{"text":"@verifier check"}},{"name":"swarm_wait","args":{"since":"10"}}]}`,
			`{"step_index":56,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\n{\"status\":\"posted\",\"seq\":11}"}`,
			`{"step_index":57,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\nWaiting for a message that calls on you by name, or on @all posted after #10."}`,
			`{"step_index":58,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:25:00Z","content":"Release checklist landed and verified."}`,
		})
		mock.setPane("swarm-coord", "done", swarmFinishedDone)
		sp.tick(ctx)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if w.Status != workerStatusDone {
			t.Fatalf("expected status=done after closing report and Swarm Done, got %q", w.Status)
		}
		if len(sp.st.Triggers) != 1 || !strings.Contains(sp.st.Triggers[0].Text, "Release checklist landed and verified.") {
			t.Fatalf("expected exactly 1 closing report trigger, got %+v", sp.st.Triggers)
		}
	})

	t.Run("swarm_wait holds waiting across rechecks during zero-subagent gap then exits cleanly when Swarm shows Done", func(t *testing.T) {
		t.Parallel()
		_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "swarm-gap", paneID: "w2:p1", wsID: "w2", kind: "antigravity", status: "working", cwd: "/tmp/proj", screen: "Working..."},
		})
		sp.workerFlushGrace = -1
		sp.workerBgRecheckInterval = 20 * time.Millisecond
		sp.workerWaitingConfirmDelay = 20 * time.Millisecond

		sid := "10000000-0000-4000-8000-000000000002"
		t0 := time.Date(2026, 12, 29, 13, 14, 0, 0, time.UTC)
		writeAgySwarmTranscript(t, sp.s.home, sid, []string{
			`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T13:06:31Z","content":"<USER_REQUEST>/swarm run checklist</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:14:27Z","tool_calls":[{"name":"swarm_wait","args":{"since":"10"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\nWaiting for a message that calls on you by name, or on @all posted after #10."}`,
		})

		sp.st.Workers["swarm-gap"] = &Worker{
			Name: "swarm-gap", Kind: "antigravity", Cwd: "/tmp/proj", Task: "/swarm run checklist",
			Thread: mainThread, PaneID: "w2:p1", WorkspaceID: "w2", Session: sid,
			CreatedBy: routerName, CreatedAt: t0.Add(-10 * time.Minute), Status: workerStatusWorking,
		}
		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["swarm-gap"] = t0
		sp.workerBaseline["swarm-gap"] = workerTurnBaseline{deliveredAt: t0}
		sp.mu.Unlock()

		// Tick 1: zero running subagents on screen, only active non-Done Swarm tray + swarm_wait tail -> waiting.
		mock.setPane("swarm-gap", "done", swarmActiveQuietGap)
		sp.tick(ctx)
		sp.mu.Lock()
		w := sp.st.Workers["swarm-gap"]
		if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
			sp.mu.Unlock()
			t.Fatalf("tick 1: expected waiting with 0 triggers, got status=%q triggers=%+v", w.Status, sp.st.Triggers)
		}
		sp.mu.Unlock()

		// Tick 2: recheck after advanceBaseline moved past swarm_wait -> must still stay waiting.
		time.Sleep(30 * time.Millisecond)
		sp.tick(ctx)
		sp.mu.Lock()
		if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
			sp.mu.Unlock()
			t.Fatalf("tick 2 recheck: expected waiting to persist while Swarm tray is non-Done, got status=%q triggers=%+v", w.Status, sp.st.Triggers)
		}
		sp.mu.Unlock()

		// Swarm finishes on screen (Swarm row flips to Done) -> Beat 1 holds confirmation, Beat 2 exits waiting.
		mock.setPane("swarm-gap", "done", swarmFinishedDone)
		time.Sleep(30 * time.Millisecond)
		sp.tick(ctx)
		sp.mu.Lock()
		if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
			sp.mu.Unlock()
			t.Fatalf("beat 1 after Swarm Done must hold quiet confirmation, got status=%q triggers=%+v", w.Status, sp.st.Triggers)
		}
		sp.mu.Unlock()

		time.Sleep(30 * time.Millisecond)
		sp.tick(ctx)
		sp.mu.Lock()
		defer sp.mu.Unlock()
		if w.Status != workerStatusDone {
			t.Fatalf("beat 2 after Swarm Done: status=%q, want done (must not lock in waiting)", w.Status)
		}
		if len(sp.st.Triggers) != 1 || !strings.Contains(sp.st.Triggers[0].Text, "finished a turn") {
			t.Fatalf("expected 1 post-background finished-a-turn trigger, got %+v", sp.st.Triggers)
		}
	})

	t.Run("swarm_wait with Swarm Done tray on initial settle is NOT trapped in waiting", func(t *testing.T) {
		t.Parallel()
		_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "swarm-done-tray", paneID: "w3:p1", wsID: "w3", kind: "antigravity", status: "working", cwd: "/tmp/proj", screen: "Working..."},
		})
		sp.workerFlushGrace = -1

		sid := "10000000-0000-4000-8000-000000000003"
		t0 := time.Date(2026, 12, 29, 13, 14, 0, 0, time.UTC)
		writeAgySwarmTranscript(t, sp.s.home, sid, []string{
			`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T13:06:31Z","content":"<USER_REQUEST>/swarm run checklist</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:14:27Z","tool_calls":[{"name":"swarm_wait","args":{"since":"10"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\nWaiting for a message that calls on you by name, or on @all posted after #10."}`,
		})

		sp.st.Workers["swarm-done-tray"] = &Worker{
			Name: "swarm-done-tray", Kind: "antigravity", Cwd: "/tmp/proj", Task: "/swarm run checklist",
			Thread: mainThread, PaneID: "w3:p1", WorkspaceID: "w3", Session: sid,
			CreatedBy: routerName, CreatedAt: t0.Add(-10 * time.Minute), Status: workerStatusWorking,
		}
		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["swarm-done-tray"] = t0
		sp.workerBaseline["swarm-done-tray"] = workerTurnBaseline{deliveredAt: t0}
		sp.mu.Unlock()

		mock.setPane("swarm-done-tray", "done", swarmFinishedDone)
		sp.tick(ctx)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if sp.st.Workers["swarm-done-tray"].Status == workerStatusWaiting {
			t.Fatalf("Swarm Done tray must never trap worker in waiting")
		}
		if len(sp.st.Triggers) != 1 || !strings.Contains(sp.st.Triggers[0].Text, "settled with empty output and no report") {
			t.Fatalf("expected abnormal empty-output alert when Swarm is already Done, got %+v", sp.st.Triggers)
		}
	})

	t.Run("failed swarm_wait tool call does not trigger waiting via tailSwarmWait", func(t *testing.T) {
		t.Parallel()
		_, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "swarm-err-wait", paneID: "w4:p1", wsID: "w4", kind: "antigravity", status: "working", cwd: "/tmp/proj", screen: "Working..."},
		})
		sp.workerFlushGrace = -1

		sid := "10000000-0000-4000-8000-000000000004"
		t0 := time.Date(2026, 12, 29, 13, 14, 0, 0, time.UTC)
		writeAgySwarmTranscript(t, sp.s.home, sid, []string{
			`{"step_index":0,"source":"USER","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T13:06:31Z","content":"<USER_REQUEST>/swarm run checklist</USER_REQUEST>"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T13:14:27Z","tool_calls":[{"name":"swarm_wait","args":{"since":"10"}}]}`,
			`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T13:14:31Z","content":"Created At: 2026-12-29T13:14:31Z\nCompleted At: 2026-12-29T13:14:31Z\nexited with code 1: swarm not active"}`,
		})

		sp.st.Workers["swarm-err-wait"] = &Worker{
			Name: "swarm-err-wait", Kind: "antigravity", Cwd: "/tmp/proj", Task: "/swarm run checklist",
			Thread: mainThread, PaneID: "w4:p1", WorkspaceID: "w4", Session: sid,
			CreatedBy: routerName, CreatedAt: t0.Add(-10 * time.Minute), Status: workerStatusWorking,
		}
		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["swarm-err-wait"] = t0
		sp.workerBaseline["swarm-err-wait"] = workerTurnBaseline{deliveredAt: t0}
		sp.mu.Unlock()

		mock.setPane("swarm-err-wait", "done", swarmActiveQuietGap)
		sp.tick(ctx)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if sp.st.Workers["swarm-err-wait"].Status == workerStatusWaiting {
			t.Fatalf("failed swarm_wait must not transition to waiting")
		}
	})
}
