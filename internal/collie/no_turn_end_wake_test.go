package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNoTurnEndWakeCLISpawnParse(t *testing.T) {
	t.Parallel()

	t.Run("omitted flag omits json key", func(t *testing.T) {
		t.Parallel()
		body, err := parseSpawn([]string{"--name", "wk-default", "run audit"}, nil, true)
		if err != nil {
			t.Fatalf("parseSpawn failed: %v", err)
		}
		if _, ok := body["no_turn_end_wake"]; ok {
			t.Fatalf("expected no_turn_end_wake to be omitted when flag is unset, got %+v", body)
		}
	})

	t.Run("flag before and after task enables no_turn_end_wake", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"--name", "wk-a", "--no-turn-end-wake", "run audit"},
			{"--name", "wk-a", "run audit", "--no-turn-end-wake"},
			{"--name", "wk-a", "--no-turn-end-wake=true", "run audit"},
		} {
			body, err := parseSpawn(args, nil, true)
			if err != nil {
				t.Fatalf("parseSpawn(%v) failed: %v", args, err)
			}
			if v, ok := body["no_turn_end_wake"]; !ok || v != true {
				t.Fatalf("parseSpawn(%v): no_turn_end_wake = (%v, %v), want (true, true)", args, v, ok)
			}
		}
	})

	t.Run("explicit =false override sets json key to false", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"--resume", "wk-a", "--no-turn-end-wake=false", "follow up"},
			{"--resume", "wk-a", "follow up", "--no-turn-end-wake=false"},
		} {
			body, err := parseSpawn(args, nil, true)
			if err != nil {
				t.Fatalf("parseSpawn(%v) failed: %v", args, err)
			}
			if v, ok := body["no_turn_end_wake"]; !ok || v != false {
				t.Fatalf("parseSpawn(%v): no_turn_end_wake = (%v, %v), want (false, true)", args, v, ok)
			}
		}
	})
}

func TestNoTurnEndWakeSpawnShowAndPersistence(t *testing.T) {
	t.Parallel()
	srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
	mock.mu.Lock()
	mock.panes = nil
	mock.mu.Unlock()

	t.Run("disabled by default omits field from spawn response and show", func(t *testing.T) {
		rec := callSuperSpawn(t, srv, map[string]any{
			"name": "wk-default",
			"kind": "codex",
			"cwd":  sp.dir,
			"task": "check logs",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("spawn status = %d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode spawn response: %v", err)
		}
		if _, ok := resp["no_turn_end_wake"]; ok {
			t.Fatalf("spawn response must omit no_turn_end_wake when false, got %+v", resp)
		}
		out, ok := sp.show("wk-default", true)
		if !ok {
			t.Fatal("show(wk-default) returned false")
		}
		if strings.Contains(out, "no_turn_end_wake") {
			t.Fatalf("show(wk-default) must not print no_turn_end_wake when false:\n%s", out)
		}
	})

	t.Run("enabled echoes in spawn response, show output, and persists across SQLite reload", func(t *testing.T) {
		rec := callSuperSpawn(t, srv, map[string]any{
			"name":             "wk-quiet",
			"kind":             "codex",
			"cwd":              sp.dir,
			"task":             "long quiet loop",
			"no_turn_end_wake": true,
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("spawn status = %d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode spawn response: %v", err)
		}
		if resp["no_turn_end_wake"] != true {
			t.Fatalf("spawn response must echo no_turn_end_wake=true, got %+v", resp)
		}
		out, ok := sp.show("wk-quiet", true)
		if !ok {
			t.Fatal("show(wk-quiet) returned false")
		}
		if !strings.Contains(out, "no_turn_end_wake: true\n") {
			t.Fatalf("show(wk-quiet) missing no_turn_end_wake: true:\n%s", out)
		}

		// Flush to SQLite and verify round-trip persistence.
		if err := sp.flushErr(); err != nil {
			t.Fatalf("flushErr: %v", err)
		}
		loaded := map[string]*Worker{}
		if err := loadWorkers(sp.readDB(), func(w *Worker) { loaded[w.Name] = w }); err != nil {
			t.Fatalf("loadWorkers: %v", err)
		}
		if loaded["wk-quiet"] == nil || !loaded["wk-quiet"].NoTurnEndWake {
			t.Fatalf("reloaded wk-quiet lost NoTurnEndWake: %+v", loaded["wk-quiet"])
		}
		if loaded["wk-default"] == nil || loaded["wk-default"].NoTurnEndWake {
			t.Fatalf("reloaded wk-default unexpectedly set NoTurnEndWake: %+v", loaded["wk-default"])
		}
	})
}

func TestNoTurnEndWakeResumeInheritanceAndOverride(t *testing.T) {
	t.Parallel()

	t.Run("spawn --resume inherits true by default and supports explicit false override", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-inherit"] = &Worker{
			Name: "wk-inherit", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-inherit", Status: workerStatusDone, Ended: true,
			NoTurnEndWake: true, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.st.Workers["wk-override-off"] = &Worker{
			Name: "wk-override-off", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-off", Status: workerStatusDone, Ended: true,
			NoTurnEndWake: true, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.st.Workers["wk-override-on"] = &Worker{
			Name: "wk-override-on", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-on", Status: workerStatusDone, Ended: true,
			NoTurnEndWake: false, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes = nil
		mock.mu.Unlock()

		// 1) Resume without specifying no_turn_end_wake -> inherits true.
		rec1 := callSuperSpawn(t, srv, map[string]any{
			"resume": "wk-inherit",
			"task":   "continue quiet work",
		})
		if rec1.Code != http.StatusAccepted {
			t.Fatalf("resume inherit status = %d body=%s", rec1.Code, rec1.Body.String())
		}
		var resp1 map[string]any
		_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)
		if resp1["no_turn_end_wake"] != true {
			t.Fatalf("expected resumed response to echo no_turn_end_wake=true, got %+v", resp1)
		}
		sp.mu.Lock()
		gotInherit := sp.st.Workers["wk-inherit"].NoTurnEndWake
		sp.mu.Unlock()
		if !gotInherit {
			t.Fatal("expected wk-inherit to preserve NoTurnEndWake=true on resume")
		}

		// 2) Resume with explicit no_turn_end_wake=false -> overrides to false.
		rec2 := callSuperSpawn(t, srv, map[string]any{
			"resume":           "wk-override-off",
			"task":             "resume with normal wake",
			"no_turn_end_wake": false,
		})
		if rec2.Code != http.StatusAccepted {
			t.Fatalf("resume override-off status = %d body=%s", rec2.Code, rec2.Body.String())
		}
		var resp2 map[string]any
		_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
		if _, ok := resp2["no_turn_end_wake"]; ok {
			t.Fatalf("expected override-off response to omit no_turn_end_wake, got %+v", resp2)
		}
		sp.mu.Lock()
		gotOff := sp.st.Workers["wk-override-off"].NoTurnEndWake
		sp.mu.Unlock()
		if gotOff {
			t.Fatal("expected wk-override-off NoTurnEndWake=false after explicit override")
		}
		if out, _ := sp.show("wk-override-off", true); strings.Contains(out, "no_turn_end_wake") {
			t.Fatalf("show(wk-override-off) must omit no_turn_end_wake after override:\n%s", out)
		}

		// 3) Resume with explicit no_turn_end_wake=true -> overrides false to true.
		rec3 := callSuperSpawn(t, srv, map[string]any{
			"resume":           "wk-override-on",
			"task":             "resume quietly",
			"no_turn_end_wake": true,
		})
		if rec3.Code != http.StatusAccepted {
			t.Fatalf("resume override-on status = %d body=%s", rec3.Code, rec3.Body.String())
		}
		var resp3 map[string]any
		_ = json.Unmarshal(rec3.Body.Bytes(), &resp3)
		if resp3["no_turn_end_wake"] != true {
			t.Fatalf("expected override-on response to echo no_turn_end_wake=true, got %+v", resp3)
		}
		sp.mu.Lock()
		gotOn := sp.st.Workers["wk-override-on"].NoTurnEndWake
		sp.mu.Unlock()
		if !gotOn {
			t.Fatal("expected wk-override-on NoTurnEndWake=true after explicit override")
		}
	})

	t.Run("spawn --resume --or-send hitting online worker preserves live flag", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-live"] = &Worker{
			Name: "wk-live", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w1:p1", Session: "sess-live", Status: workerStatusIdle,
			NoTurnEndWake: true, CreatedAt: now,
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].name = "wk-live"
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-live"
		mock.panes[0].cwd = sp.dir
		mock.mu.Unlock()
		attachRealAgentGetMock(srv, mock, nil)

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume":           "wk-live",
			"or_send":          true,
			"task":             "follow up on online worker",
			"no_turn_end_wake": false,
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("or_send status = %d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp["action"] != "send" || resp["sent"] != true {
			t.Fatalf("expected direct send on online worker, got %+v", resp)
		}
		sp.mu.Lock()
		got := sp.st.Workers["wk-live"].NoTurnEndWake
		sp.mu.Unlock()
		if !got {
			t.Fatal("spawn --resume --or-send on online worker must not mutate live NoTurnEndWake")
		}
	})

	t.Run("superSendResumeHibernated preserves NoTurnEndWake", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)
		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-send-hib", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-send-hib", Status: workerStatusDone, Ended: true,
			NoTurnEndWake: true, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{
			"to":   "wk-send-hib",
			"text": "wake up via send",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("send resume status = %d body=%s, want 202", rec.Code, rec.Body.String())
		}
		sp.mu.Lock()
		cur := sp.st.Workers["wk-send-hib"]
		sp.mu.Unlock()
		if cur == nil || cur.Ended || !cur.NoTurnEndWake {
			t.Fatalf("expected superSendResumeHibernated to preserve NoTurnEndWake=true, got %+v", cur)
		}
	})

	t.Run("resumeHibernatedWorkerForPendingTriggers preserves NoTurnEndWake", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)
		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-phase2-quiet", Kind: "mocktui", Cwd: sp.dir, Thread: "chat:team",
			PaneID: "w-old:p1", WorkspaceID: "w-old", Session: "sess-phase2-quiet",
			Status: workerStatusDone, ReportAt: now.Add(-2 * time.Minute),
			OneShot: true, NoTurnEndWake: true, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		if !sp.beginWorkerHibernationLocked(wk, "sess-phase2-quiet", false) {
			sp.mu.Unlock()
			t.Fatal("beginWorkerHibernationLocked failed")
		}
		ref := sp.workerRefLocked(wk)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{
			"to":   "wk-phase2-quiet",
			"text": "queued during hibernation",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("send during hibernation = %d body=%s, want 202", rec.Code, rec.Body.String())
		}
		if !sp.finalizeHibernatedWorker(ref, "oneshot 自动休眠", false, now) {
			t.Fatal("finalizeHibernatedWorker returned false")
		}
		sp.workerSendResumeWG.Wait()

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			sp.mu.Lock()
			cur := sp.st.Workers["wk-phase2-quiet"]
			ready := cur != nil && !cur.Ended && !cur.Hibernating && cur.PaneID != "" && !sp.isWorkerSpawningLocked(cur) && !sp.workerSendResuming["wk-phase2-quiet"]
			sp.mu.Unlock()
			if ready {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		sp.mu.Lock()
		cur := sp.st.Workers["wk-phase2-quiet"]
		sp.mu.Unlock()
		if cur == nil || cur.Ended || cur.Hibernating || !cur.OneShot || !cur.NoTurnEndWake {
			t.Fatalf("expected resumeHibernatedWorkerForPendingTriggers to preserve NoTurnEndWake=true, got %+v", cur)
		}
	})
}

func TestNoTurnEndWakeSuppressesTurnEndFallbackPaths(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("site 1: foundNew turn-end suppressed while status, IdleSince, baseline, and dirty update", func(t *testing.T) {
		t.Parallel()
		for _, noWake := range []bool{true, false} {
			name := "enabled"
			if !noWake {
				name = "disabled"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
				sessID := "sess-foundnew-" + name
				srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-1", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "done", session: sessID, cwd: "/tmp/work", screen: "❯ "},
				})
				sp.nowFn = func() time.Time { return t0 }

				txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-nw", sessID+".jsonl")
				writeJSONLLines(t, txPath, []string{
					claudeUserTextLine(t0.Add(-20*time.Second), "inspect repo"),
					claudeAssistantTextLine(t0.Add(-2*time.Second), "m-new-1", "Finished step 1 without calling collie report."),
				})

				sp.mu.Lock()
				sp.initWorkerRetryMapsLocked()
				w := &Worker{
					Name: "wk-1", Kind: "claude", Cwd: "/tmp/work", Task: "inspect repo",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
					NoTurnEndWake: noWake,
				}
				sp.st.Workers[w.Name] = w
				sp.workerTurnAt[w.Name] = t0.Add(-25 * time.Second)
				sp.dirty = false
				sp.mu.Unlock()

				sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				if w.Status != workerStatusIdle {
					t.Fatalf("status = %q, want %q", w.Status, workerStatusIdle)
				}
				if w.IdleSince == nil || !w.IdleSince.Equal(t0) {
					t.Fatalf("IdleSince = %v, want %v", w.IdleSince, t0)
				}
				if !sp.dirty {
					t.Fatal("expected changedLocked() to mark state dirty")
				}
				base := sp.workerBaseline[w.Name]
				if base.lastTurnID == "" || base.lastAssistantAt != t0.Add(-2*time.Second).UnixMilli() || base.rawAssistantCount != 1 {
					t.Fatalf("expected baseline to advance, got %+v", base)
				}
				if noWake {
					if len(sp.st.Triggers) != 0 {
						t.Fatalf("expected 0 triggers when NoTurnEndWake=true, got %+v", sp.st.Triggers)
					}
				} else {
					if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerTurn {
						t.Fatalf("expected 1 turn trigger when NoTurnEndWake=false, got %+v", sp.st.Triggers)
					}
				}
			})
		}
	})

	t.Run("site 2a: txPostReportWorked without foundNew suppressed when enabled", func(t *testing.T) {
		t.Parallel()
		for _, noWake := range []bool{true, false} {
			name := "enabled"
			if !noWake {
				name = "disabled"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 28, 10, 10, 0, 0, time.UTC)
				reportAt := t0.Add(-15 * time.Second)
				sessID := "sess-txpost-" + name
				srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-txpost", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "done", session: sessID, cwd: "/tmp/work", screen: "❯ "},
				})
				sp.nowFn = func() time.Time { return t0 }

				txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-txpost", sessID+".jsonl")
				writeJSONLLines(t, txPath, []string{
					claudeUserTextLine(t0.Add(-30*time.Second), "fix bug"),
					claudeAssistantTextLine(t0.Add(-20*time.Second), "m-before", "Initial analysis."),
					claudeToolUseLine(reportAt.Add(5*time.Second), "m-post-tool", "tu-post", "Bash", map[string]any{"command": "go test ./..."}),
					claudeToolResultLine(reportAt.Add(8*time.Second), "tu-post", "ok"),
				})

				sp.mu.Lock()
				sp.initWorkerRetryMapsLocked()
				w := &Worker{
					Name: "wk-txpost", Kind: "claude", Cwd: "/tmp/work", Task: "fix bug",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
					ReportAt: reportAt, LastReport: "interim progress",
					NoTurnEndWake: noWake,
				}
				sp.st.Workers[w.Name] = w
				sp.workerTurnAt[w.Name] = t0.Add(-35 * time.Second)
				// Seed baseline past m-before so foundNew == false while txPostReportWorked == true.
				sp.workerBaseline[w.Name] = workerTurnBaseline{
					lastTurnID:      "turn-0",
					lastAssistantAt: t0.Add(-20 * time.Second).UnixMilli(),
				}
				sp.dirty = false
				sp.mu.Unlock()

				sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				if w.Status != workerStatusIdle {
					t.Fatalf("status = %q, want %q", w.Status, workerStatusIdle)
				}
				if w.IdleSince == nil || !w.IdleSince.Equal(t0) {
					t.Fatalf("IdleSince = %v, want %v", w.IdleSince, t0)
				}
				if !sp.dirty {
					t.Fatal("expected changedLocked() to mark state dirty")
				}
				if noWake {
					if len(sp.st.Triggers) != 0 {
						t.Fatalf("expected 0 triggers when NoTurnEndWake=true, got %+v", sp.st.Triggers)
					}
				} else {
					if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerTurn {
						t.Fatalf("expected 1 turn trigger when NoTurnEndWake=false, got %+v", sp.st.Triggers)
					}
				}
			})
		}
	})

	t.Run("site 2b: screenToolAfter without transcript suppressed when enabled", func(t *testing.T) {
		t.Parallel()
		for _, noWake := range []bool{true, false} {
			name := "enabled"
			if !noWake {
				name = "disabled"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 28, 10, 20, 0, 0, time.UTC)
				reportAt := t0.Add(-15 * time.Second)
				screen := strings.Join([]string{
					"● Bash(collie report 'progress update')",
					"  ok",
					"● Bash(go test ./...)",
					"  PASS",
					"❯ ",
				}, "\n")
				_, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-scr", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "done", session: "sess-missing-tx-" + name, cwd: "/tmp/work", screen: screen},
				})
				sp.nowFn = func() time.Time { return t0 }

				sp.mu.Lock()
				sp.initWorkerRetryMapsLocked()
				w := &Worker{
					Name: "wk-scr", Kind: "claude", Cwd: "/tmp/work", Task: "fix bug",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-missing-tx-" + name,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
					ReportAt: reportAt, LastReport: "progress update",
					NoTurnEndWake: noWake,
				}
				sp.st.Workers[w.Name] = w
				sp.workerTurnAt[w.Name] = t0.Add(-30 * time.Second)
				// Mark baseline resumed so missing-transcript fallback returns foundNew=false
				// and workerSettled exercises the screenToolAfter branch directly.
				sp.workerBaseline[w.Name] = workerTurnBaseline{
					deliveredAt: t0.Add(-25 * time.Second),
					resumed:     true,
				}
				sp.dirty = false
				sp.mu.Unlock()

				sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				if w.Status != workerStatusIdle {
					t.Fatalf("status = %q, want %q", w.Status, workerStatusIdle)
				}
				if w.IdleSince == nil || !w.IdleSince.Equal(t0) {
					t.Fatalf("IdleSince = %v, want %v", w.IdleSince, t0)
				}
				if !sp.dirty {
					t.Fatal("expected changedLocked() to mark state dirty")
				}
				if noWake {
					if len(sp.st.Triggers) != 0 {
						t.Fatalf("expected 0 triggers when NoTurnEndWake=true, got %+v", sp.st.Triggers)
					}
				} else {
					if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerTurn {
						t.Fatalf("expected 1 turn trigger when NoTurnEndWake=false, got %+v", sp.st.Triggers)
					}
				}
			})
		}
	})

	t.Run("site 3: fromWaiting post-background idle settle suppressed when enabled", func(t *testing.T) {
		t.Parallel()
		for _, noWake := range []bool{true, false} {
			name := "enabled"
			if !noWake {
				name = "disabled"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				t0 := time.Date(2026, 12, 28, 10, 30, 0, 0, time.UTC)
				var clkMu sync.Mutex
				curNow := t0
				setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

				sessID := "sess-fromwait-" + name
				srv, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
					{name: "wk-wait", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: sessID, cwd: "/tmp/work", screen: "Running..."},
				})
				sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
				sp.workerBgRecheckInterval = 5 * time.Second
				sp.workerWaitingConfirmDelay = 4 * time.Second

				txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-fw", sessID+".jsonl")
				writeJSONLLines(t, txPath, []string{
					claudeUserTextLine(t0.Add(-30*time.Second), "run background job"),
					claudeAssistantTextLine(t0.Add(-5*time.Second), "m-bg-1", "Waiting for background task to finish."),
				})

				sp.mu.Lock()
				w := &Worker{
					Name: "wk-wait", Kind: "claude", Cwd: "/tmp/work", Task: "run background job",
					Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
					CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
					NoTurnEndWake: noWake,
				}
				sp.st.Workers[w.Name] = w
				sp.mu.Unlock()

				// 1) Turn settles while background job is still active -> waiting.
				mock.setPane("wk-wait", "done", "Waiting for background task to finish.\n❯ \n  ⏵⏵ bypass permissions on · 1 background task · ↓ to manage")
				sp.tick(ctx)
				sp.mu.Lock()
				if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
					sp.mu.Unlock()
					t.Fatalf("expected waiting with 0 triggers, got status=%q triggers=%d", w.Status, len(sp.st.Triggers))
				}
				sp.mu.Unlock()

				// 2) Background clears -> beat 1 arms waiting confirmation delay.
				setNow(t0.Add(5 * time.Second))
				mock.setPane("wk-wait", "done", "❯ \n  ⏵⏵ bypass permissions on (shift+tab to cycle)")
				sp.tick(ctx)

				// 3) Past confirmation delay -> settles out of waiting.
				setNow(t0.Add(10 * time.Second))
				sp.mu.Lock()
				sp.dirty = false
				sp.mu.Unlock()
				sp.tick(ctx)

				sp.mu.Lock()
				defer sp.mu.Unlock()
				if w.Status != workerStatusDone {
					t.Fatalf("final status = %q, want %q", w.Status, workerStatusDone)
				}
				if w.IdleSince == nil || !w.IdleSince.Equal(t0.Add(10*time.Second)) {
					t.Fatalf("IdleSince = %v, want %v", w.IdleSince, t0.Add(10*time.Second))
				}
				if !sp.dirty {
					t.Fatal("expected changedLocked() to mark state dirty")
				}
				if noWake {
					if len(sp.st.Triggers) != 0 {
						t.Fatalf("expected 0 triggers on fromWaiting when NoTurnEndWake=true, got %+v", sp.st.Triggers)
					}
				} else {
					if len(sp.st.Triggers) != 1 || !strings.Contains(sp.st.Triggers[0].Text, "background work finished; worker is now idle") {
						t.Fatalf("expected background-finished trigger when NoTurnEndWake=false, got %+v", sp.st.Triggers)
					}
				}
			})
		}
	})
}

func TestNoTurnEndWakePreservesSafetyEscalations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("explicit collie report (normal, BLOCKED, --done) still wakes router and arms oneshot", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)
		srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-rep", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: "sess-rep", cwd: "/tmp/work"},
		})
		sp.nowFn = func() time.Time { return t0 }
		sp.workerOneShotGrace = time.Hour
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)

		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		w := &Worker{
			Name: "wk-rep", Kind: "claude", Cwd: "/tmp/work", Task: "report test",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-rep",
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
			OneShot: true, NoTurnEndWake: true,
		}
		sp.st.Workers[w.Name] = w
		sp.workerTurnAt[w.Name] = t0.Add(-20 * time.Second)
		sp.mu.Unlock()

		postReport := func(payload map[string]any) *httptest.ResponseRecorder {
			b, _ := json.Marshal(payload)
			req := httptest.NewRequest(http.MethodPost, "/api/super/report", bytes.NewReader(b))
			rec := httptest.NewRecorder()
			srv.superReport(rec, req)
			return rec
		}

		// Normal explicit report wakes router.
		rec := postReport(map[string]any{"worker": "wk-rep", "text": "Milestone 1 ready."})
		if rec.Code != http.StatusOK {
			t.Fatalf("normal report status = %d body=%s", rec.Code, rec.Body.String())
		}
		// BLOCKED explicit report wakes router.
		rec = postReport(map[string]any{"worker": "wk-rep", "text": "BLOCKED: need prod approval"})
		if rec.Code != http.StatusOK {
			t.Fatalf("blocked report status = %d body=%s", rec.Code, rec.Body.String())
		}
		// Explicit report --done wakes router and arms oneshot retirement on settle.
		rec = postReport(map[string]any{"worker": "wk-rep", "text": "All done.", "done": true})
		if rec.Code != http.StatusOK {
			t.Fatalf("done report status = %d body=%s", rec.Code, rec.Body.String())
		}
		sp.testSettleWorker(ctx, w, false, workerStatusDone, false)

		sp.mu.Lock()
		reportCount := 0
		for _, tr := range sp.st.Triggers {
			if tr != nil && tr.Meta[triggerMetaKind] == workerTriggerReport {
				reportCount++
			}
		}
		oneshotArmed := sp.workerOneShotTimers["wk-rep"] != nil
		sp.mu.Unlock()
		if reportCount != 3 {
			t.Fatalf("expected 3 explicit report triggers with NoTurnEndWake=true, got %d", reportCount)
		}
		if !oneshotArmed {
			t.Fatal("expected report --done settle to arm oneshot retirement even with NoTurnEndWake=true")
		}
	})

	t.Run("interactive BLOCKED dialog still escalates", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 11, 5, 0, 0, time.UTC)
		_, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-blk", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "blocked", session: "sess-blk", cwd: "/tmp/work", screen: "Allow bash command?\n1. Yes\n2. No"},
		})
		sp.nowFn = func() time.Time { return t0 }
		sp.mu.Lock()
		sp.st.Settings.AskPermissions = true
		w := &Worker{
			Name: "wk-blk", Kind: "claude", Cwd: "/tmp/work", Task: "run cmd",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-blk",
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
			NoTurnEndWake: true,
		}
		sp.st.Workers[w.Name] = w
		sp.mu.Unlock()

		sp.testSettleWorker(ctx, w, true, workerStatusBlocked, false)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerBlocked {
			t.Fatalf("expected 1 blocked trigger with NoTurnEndWake=true, got %+v", sp.st.Triggers)
		}
	})

	t.Run("API error still escalates", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 11, 10, 0, 0, time.UTC)
		sessID := "sess-apierr"
		srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-err", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "done", session: sessID, cwd: "/tmp/work", screen: "API Error: 500 Internal Server Error"},
		})
		sp.nowFn = func() time.Time { return t0 }
		txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-err", sessID+".jsonl")
		writeJSONLLines(t, txPath, []string{
			claudeUserTextLine(t0.Add(-20*time.Second), "do work"),
			claudeAssistantTextLine(t0.Add(-2*time.Second), "m-err-1", "API Error: 400 invalid_request_error: model not found"),
		})

		sp.mu.Lock()
		w := &Worker{
			Name: "wk-err", Kind: "claude", Cwd: "/tmp/work", Task: "do work",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
			NoTurnEndWake: true,
		}
		sp.st.Workers[w.Name] = w
		sp.mu.Unlock()

		sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if w.Status != workerStatusError {
			t.Fatalf("expected status=%q on fatal API error, got %q", workerStatusError, w.Status)
		}
		if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerError {
			t.Fatalf("expected 1 error trigger on API error with NoTurnEndWake=true, got %+v", sp.st.Triggers)
		}
	})

	t.Run("abnormal empty-output settle (alertEmpty) still alerts router", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 11, 15, 0, 0, time.UTC)
		sessID := "sess-empty"
		srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-empty", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "done", session: sessID, cwd: "/tmp/work", screen: "❯ "},
		})
		sp.nowFn = func() time.Time { return t0 }

		// User turn recorded in transcript, zero assistant text, zero reports -> alertEmpty == true.
		txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-empty", sessID+".jsonl")
		writeJSONLLines(t, txPath, []string{
			claudeUserTextLine(t0.Add(-10*time.Second), "run migration"),
		})

		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		w := &Worker{
			Name: "wk-empty", Kind: "claude", Cwd: "/tmp/work", Task: "run migration",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
			NoTurnEndWake: true,
		}
		sp.st.Workers[w.Name] = w
		sp.workerTurnAt[w.Name] = t0.Add(-15 * time.Second)
		sp.mu.Unlock()

		sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if len(sp.st.Triggers) != 1 || sp.st.Triggers[0].Meta[triggerMetaKind] != workerTriggerError {
			t.Fatalf("expected 1 error trigger for alertEmpty with NoTurnEndWake=true, got %+v", sp.st.Triggers)
		}
		if !strings.Contains(sp.st.Triggers[0].Text, "settled with empty output and no report") {
			t.Fatalf("unexpected alertEmpty trigger text: %q", sp.st.Triggers[0].Text)
		}
	})
}
