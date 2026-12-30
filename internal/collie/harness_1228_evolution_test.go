package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestHarness1228SpawnResumeImplicitWarmSend(t *testing.T) {
	t.Parallel()

	t.Run("steady done and idle online workers implicitly route to warm send without or_send", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			status  string
			oneShot bool
		}{
			{"done_grace_oneshot", workerStatusDone, true},
			{"steady_idle", workerStatusIdle, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
				t.Cleanup(sp.cancelAllWorkerOneShotRetires)
				hits := attachRealAgentGetMock(srv, mock, nil)
				now := time.Now()
				wkName := "wk-" + tc.name
				sp.mu.Lock()
				wk := &Worker{
					Name: wkName, Kind: "codex", Cwd: sp.dir, Thread: "chat:warm",
					PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-" + tc.name,
					Status: tc.status, OneShot: tc.oneShot, CreatedAt: now.Add(-time.Minute),
				}
				if tc.oneShot {
					wk.ReportAt = now
					wk.ReportDoneAt = now
					wk.LastReport = "initial check done"
				}
				sp.st.Workers[wkName] = wk
				if tc.oneShot {
					sp.workerOneShotGrace = 2 * time.Minute
					sp.scheduleWorkerOneShotRetireLocked(wk, now)
					if !sp.workerOneShotRetireArmedLocked(wkName) {
						sp.mu.Unlock()
						t.Fatal("expected oneshot retire timer to be armed before implicit warm send")
					}
				}
				sp.mu.Unlock()

				mock.mu.Lock()
				mock.panes[0].name = wkName
				mock.panes[0].kind = "codex"
				mock.panes[0].status = "idle"
				mock.panes[0].session = "sess-" + tc.name
				mock.panes[0].cwd = sp.dir
				mock.mu.Unlock()

				// Empty task still returns 400 on implicit warm send.
				recEmpty := callSuperSpawn(t, srv, map[string]any{
					"resume": wkName,
					"task":   "   ",
				})
				if recEmpty.Code != http.StatusBadRequest || !strings.Contains(recEmpty.Body.String(), "task is required") {
					t.Fatalf("empty task implicit send: code=%d body=%s, want 400 task is required", recEmpty.Code, recEmpty.Body.String())
				}

				rec := callSuperSpawn(t, srv, map[string]any{
					"resume": wkName,
					"task":   "please verify edge cases too",
				})
				if rec.Code != http.StatusAccepted {
					t.Fatalf("got code=%d body=%s, want 202", rec.Code, rec.Body.String())
				}
				if *hits != 1 {
					t.Fatalf("expected agent.get probe hit=1, got %d", *hits)
				}
				var resp map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if resp["action"] != "send" || resp["sent"] != true || resp["worker"] != wkName || resp["status"] != "queued" || resp["busy"] != false {
					t.Fatalf("unexpected implicit warm send response: %+v", resp)
				}
				trigID, _ := resp["trigger"].(string)
				if trigID == "" {
					t.Fatalf("missing trigger id: %+v", resp)
				}
				sp.mu.Lock()
				trig := sp.st.trigger(trigID)
				retireStillArmed := sp.workerOneShotRetireArmedLocked(wkName)
				sp.mu.Unlock()
				if trig == nil || trig.Text != "please verify edge cases too" || !slices.Contains(trig.Targets, wkName) {
					t.Fatalf("unexpected queued trigger: %+v", trig)
				}
				if tc.oneShot && retireStillArmed {
					t.Fatal("implicit warm send must cancel pending oneshot retire timer")
				}
			})
		}
	})

	t.Run("active and error states without or_send stay 400 while explicit or_send still sends", func(t *testing.T) {
		t.Parallel()
		for _, status := range []string{
			workerStatusWorking,
			workerStatusStarting,
			workerStatusWaiting,
			workerStatusRetrying,
			workerStatusBlocked,
			workerStatusError,
		} {
			t.Run(status, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
				now := time.Now()
				wkName := "wk-" + status
				sp.mu.Lock()
				sp.st.Workers[wkName] = &Worker{
					Name: wkName, Kind: "codex", Cwd: sp.dir, Thread: mainThread,
					PaneID: "w1:p1", Session: "sess-" + status, Status: status, CreatedAt: now,
				}
				sp.mu.Unlock()
				mock.mu.Lock()
				mock.panes[0].name = wkName
				mock.panes[0].kind = "codex"
				mock.panes[0].status = "working"
				mock.panes[0].session = "sess-" + status
				mock.panes[0].cwd = sp.dir
				mock.mu.Unlock()

				rec := callSuperSpawn(t, srv, map[string]any{
					"resume": wkName,
					"task":   "do not interrupt active work",
				})
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status=%s without or_send: got code=%d body=%s, want 400", status, rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), "still running") || !strings.Contains(rec.Body.String(), "--or-send") {
					t.Fatalf("status=%s error missing clear guidance: %s", status, rec.Body.String())
				}
				sp.mu.Lock()
				trigCount := len(sp.st.Triggers)
				sp.mu.Unlock()
				if trigCount != 0 {
					t.Fatalf("status=%s rejected spawn must not queue trigger, got %d", status, trigCount)
				}
			})
		}

		// Explicit or_send on working worker still routes to send with busy=true.
		t.Run("working_with_explicit_or_send", func(t *testing.T) {
			t.Parallel()
			srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
			attachRealAgentGetMock(srv, mock, nil)
			now := time.Now()
			sp.mu.Lock()
			sp.st.Workers["wk-busy"] = &Worker{
				Name: "wk-busy", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
				PaneID: "w1:p1", Session: "sess-busy", Status: workerStatusWorking, CreatedAt: now,
			}
			sp.mu.Unlock()
			mock.mu.Lock()
			mock.panes[0].name = "wk-busy"
			mock.panes[0].kind = "codex"
			mock.panes[0].status = "working"
			mock.panes[0].session = "sess-busy"
			mock.panes[0].cwd = sp.dir
			mock.mu.Unlock()

			rec := callSuperSpawn(t, srv, map[string]any{
				"resume":  "wk-busy",
				"or_send": true,
				"task":    "explicitly queue follow-up",
			})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("working + or_send: got code=%d body=%s, want 202", rec.Code, rec.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if resp["action"] != "send" || resp["sent"] != true || resp["busy"] != true {
				t.Fatalf("unexpected explicit or_send response: %+v", resp)
			}
		})

		// Done worker with an already-queued trigger is not steady-state idle; stays 400 without or_send.
		t.Run("done_with_queued_trigger_stays_400", func(t *testing.T) {
			t.Parallel()
			srv, sp, _, _ := newQuotaFallbackTestEnv(t, "")
			now := time.Now()
			sp.mu.Lock()
			sp.st.Workers["wk-queued"] = &Worker{
				Name: "wk-queued", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
				PaneID: "w1:p1", Session: "sess-q", Status: workerStatusDone, CreatedAt: now,
			}
			sp.st.Triggers = append(sp.st.Triggers, &Trigger{
				ID: "t1", Source: "router", Thread: mainThread, Targets: []string{"wk-queued"},
				Text: "already pending", Status: "queued", At: now,
			})
			sp.mu.Unlock()

			rec := callSuperSpawn(t, srv, map[string]any{
				"resume": "wk-queued",
				"task":   "second message without or_send",
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("done with queued trigger: got code=%d body=%s, want 400", rec.Code, rec.Body.String())
			}
		})
	})

	t.Run("implicit warm send falls back to cold resume if worker hibernates during probe", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-race-implicit"] = &Worker{
			Name: "wk-race-implicit", Kind: "codex", Cwd: sp.dir, Thread: "chat:orig",
			PaneID: "w1:p1", Session: "sess-race-imp", Status: workerStatusDone, CreatedAt: now,
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].name = "wk-race-implicit"
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-race-imp"
		mock.panes[0].cwd = sp.dir
		mock.mu.Unlock()
		attachRealAgentGetMock(srv, mock, func(target string) {
			if target == "w1:p1" {
				sp.mu.Lock()
				w := sp.st.Workers["wk-race-implicit"]
				w.Ended = true
				w.PaneID = ""
				sp.mu.Unlock()
				mock.mu.Lock()
				mock.panes = nil
				mock.mu.Unlock()
			}
		})

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume": "wk-race-implicit",
			"task":   "continue after race",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("implicit race fallback: got code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp["action"] != "resume" || resp["sent"] == true {
			t.Fatalf("expected cold resume fallback, got %+v", resp)
		}
	})

	t.Run("concurrent_implicit_warm_sends_allow_only_one_and_reject_second_with_409", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-conc"] = &Worker{
			Name: "wk-conc", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-conc",
			Status: workerStatusDone, CreatedAt: now.Add(-time.Minute),
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].name = "wk-conc"
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-conc"
		mock.panes[0].cwd = sp.dir
		mock.mu.Unlock()

		// Synchronize both goroutines inside the live agent.get probe so both
		// pass resumeFrom() concurrently before entering superSendRequest's
		// final sp.mu critical section.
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

		codes := make([]int, 2)
		bodies := make([]string, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(idx int) {
				defer wg.Done()
				rec := callSuperSpawn(t, srv, map[string]any{
					"resume": "wk-conc",
					"task":   fmt.Sprintf("concurrent follow-up %d", idx),
				})
				codes[idx] = rec.Code
				bodies[idx] = rec.Body.String()
			}(i)
		}
		wg.Wait()

		n202, n409 := 0, 0
		for i, c := range codes {
			switch c {
			case http.StatusAccepted:
				n202++
			case http.StatusConflict:
				n409++
				if !strings.Contains(bodies[i], "message not queued") {
					t.Errorf("409 response missing 'message not queued': %s", bodies[i])
				}
			default:
				t.Errorf("unexpected status code[%d]=%d body=%s", i, c, bodies[i])
			}
		}
		if n202 != 1 || n409 != 1 {
			t.Fatalf("expected exactly one 202 and one 409 on concurrent implicit send, got codes=%v bodies=%v", codes, bodies)
		}
		sp.mu.Lock()
		queuedCount := len(sp.st.Triggers)
		sp.mu.Unlock()
		if queuedCount != 1 {
			t.Fatalf("expected strictly 1 queued trigger, got %d", queuedCount)
		}
	})

	t.Run("stale_cached_done_with_live_busy_error_or_probe_fail_rejects_409_and_preserves_LastError", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name        string
			liveStatus  string
			attachProbe bool
			toctouErr   bool
		}{
			{"live_working", "working", true, false},
			{"live_waiting", "waiting", true, false},
			{"live_blocked", "blocked", true, false},
			{"live_error", "error", true, false},
			{"live_unknown", "unknown", true, false},
			{"probe_failed", "idle", false, false},
			{"toctou_error_during_probe", "idle", true, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
				now := time.Now()
				wkName := "wk-" + tc.name
				sp.mu.Lock()
				sp.st.Workers[wkName] = &Worker{
					Name: wkName, Kind: "codex", Cwd: sp.dir, Thread: mainThread,
					PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-" + tc.name,
					Status: workerStatusDone, CreatedAt: now.Add(-time.Minute),
				}
				sp.mu.Unlock()
				mock.mu.Lock()
				mock.panes[0].name = wkName
				mock.panes[0].kind = "codex"
				mock.panes[0].status = tc.liveStatus
				mock.panes[0].session = "sess-" + tc.name
				mock.panes[0].cwd = sp.dir
				mock.mu.Unlock()
				if tc.attachProbe {
					var hook func(string)
					if tc.toctouErr {
						hook = func(target string) {
							if target == "w1:p1" {
								sp.mu.Lock()
								sp.st.Workers[wkName].Status = workerStatusError
								sp.st.Workers[wkName].LastError = "API Error: 429 rate limited"
								sp.mu.Unlock()
							}
						}
					}
					attachRealAgentGetMock(srv, mock, hook)
				}

				rec := callSuperSpawn(t, srv, map[string]any{
					"resume": wkName,
					"task":   "must reject when live pane is busy or errored",
				})
				if rec.Code != http.StatusConflict {
					t.Fatalf("%s: got code=%d body=%s, want 409", tc.name, rec.Code, rec.Body.String())
				}
				sp.mu.Lock()
				trigCount := len(sp.st.Triggers)
				lastErr := sp.st.Workers[wkName].LastError
				curStatus := sp.st.Workers[wkName].Status
				sp.mu.Unlock()
				if trigCount != 0 {
					t.Fatalf("%s: rejected implicit send must queue 0 triggers, got %d", tc.name, trigCount)
				}
				if tc.toctouErr && (lastErr != "API Error: 429 rate limited" || curStatus != workerStatusError) {
					t.Fatalf("%s: LastError/Status corrupted: status=%q lastErr=%q", tc.name, curStatus, lastErr)
				}
			})
		}
	})

	t.Run("conflicting_cold_resume_overrides_refuse_implicit_send_with_400_and_revive_closed_topic_on_match", func(t *testing.T) {
		t.Parallel()
		newOverrideEnv := func(t *testing.T, oneShot bool) (*Server, *Super) {
			t.Helper()
			srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
			attachRealAgentGetMock(srv, mock, nil)
			now := time.Now()
			sp.mu.Lock()
			sp.st.Workers["wk-ovr"] = &Worker{
				Name: "wk-ovr", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
				PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-ovr",
				Model: "o4-mini", Effort: "medium", Topic: "Topic A",
				Label: "v1", OriginEntry: "e10", OneShot: oneShot,
				Status: workerStatusDone, CreatedAt: now.Add(-time.Minute),
			}
			sp.st.Threads[mainThread] = &Thread{ID: mainThread, Subscribers: []string{routerName}}
			sp.mu.Unlock()
			mock.mu.Lock()
			mock.panes[0].name = "wk-ovr"
			mock.panes[0].kind = "codex"
			mock.panes[0].status = "idle"
			mock.panes[0].session = "sess-ovr"
			mock.panes[0].cwd = sp.dir
			mock.mu.Unlock()
			return srv, sp
		}

		conflictCases := []struct {
			name        string
			payload     map[string]any
			wantContain string
		}{
			{"model", map[string]any{"resume": "wk-ovr", "task": "check", "model": "o3"}, "model"},
			{"effort", map[string]any{"resume": "wk-ovr", "task": "check", "effort": "high"}, "effort"},
			{"name", map[string]any{"resume": "wk-ovr", "task": "check", "name": "wk-renamed"}, "name"},
			{"thread", map[string]any{"resume": "wk-ovr", "task": "check", "thread": "chat:other"}, "thread"},
			{"cwd", map[string]any{"resume": "wk-ovr", "task": "check", "cwd": "/tmp/different-dir"}, "cwd"},
			{"kind", map[string]any{"resume": "wk-ovr", "task": "check", "kind": "claude"}, "kind"},
			{"machine", map[string]any{"resume": "wk-ovr", "task": "check", "machine": "remote-box"}, "machine"},
			{"invalid_model", map[string]any{"resume": "wk-ovr", "task": "check", "model": "bad model; rm -rf"}, "invalid model or effort"},
		}
		for _, tc := range conflictCases {
			t.Run("reject_"+tc.name, func(t *testing.T) {
				t.Parallel()
				srv, sp := newOverrideEnv(t, false)
				rec := callSuperSpawn(t, srv, tc.payload)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("%s: got code=%d body=%s, want 400", tc.name, rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), tc.wantContain) {
					t.Fatalf("%s: body %q missing %q", tc.name, rec.Body.String(), tc.wantContain)
				}
				if tc.name != "invalid_model" && (!strings.Contains(rec.Body.String(), "collie stop wk-ovr") || !strings.Contains(rec.Body.String(), "--or-send")) {
					t.Fatalf("%s: override rejection missing stop/or-send guidance: %s", tc.name, rec.Body.String())
				}
				sp.mu.Lock()
				trigCount := len(sp.st.Triggers)
				sp.mu.Unlock()
				if trigCount != 0 {
					t.Fatalf("%s: rejected override must queue 0 triggers, got %d", tc.name, trigCount)
				}
			})
		}

		// Matching parameters succeed with implicit warm send AND revive a closed topic.
		t.Run("matching_params_warm_send_and_revive_closed_topic", func(t *testing.T) {
			t.Parallel()
			srv, sp := newOverrideEnv(t, true)
			sp.mu.Lock()
			sp.st.ClosedTopics = map[string]string{"topic a": "e10"}
			sp.mu.Unlock()

			rec := callSuperSpawn(t, srv, map[string]any{
				"resume":    "wk-ovr",
				"task":      "follow-up on same topic",
				"model":     "o4-mini",
				"effort":    "medium",
				"name":      "wk-ovr",
				"topic":     "topic a",
				"oneshot":   true,
				"label":     "v1",
				"origin":    "e10",
				"subscribe": false,
			})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("matching params implicit warm send: got code=%d body=%s, want 202", rec.Code, rec.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if resp["action"] != "send" || resp["sent"] != true {
				t.Fatalf("expected action=send, got %+v", resp)
			}
			sp.mu.Lock()
			_, stillClosed := sp.st.ClosedTopics["topic a"]
			sp.mu.Unlock()
			if stillClosed {
				t.Fatal("warm send to a worker on a closed topic must revive that closed topic")
			}
		})
	})
}

func TestHarness1228TopicCloseGraceOneShotExempt(t *testing.T) {
	t.Parallel()

	t.Run("allows topic close during 120s grace window for done oneshot or report --done without killing warm cache", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			oneShot    bool
			reportDone bool
		}{
			{"oneshot_flag_done", true, false},
			{"explicit_report_done", false, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				env := newTopicPinTestEnv(t)
				sp := env.sp
				t.Cleanup(sp.cancelAllWorkerOneShotRetires)
				now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
				sp.nowFn = func() time.Time { return now }
				sp.workerOneShotGrace = 2 * time.Minute

				sp.mu.Lock()
				e1 := &Entry{ID: sp.st.nextID("e"), Role: "user", Thread: mainThread, Topic: "Grace Topic", Text: "Run audit", At: now.Add(-10 * time.Minute)}
				e2 := &Entry{ID: sp.st.nextID("e"), Role: "collie", Thread: mainThread, Topic: "Grace Topic", Text: "Done.", Re: &Quote{Entry: e1.ID}, At: now.Add(-time.Minute)}
				sp.st.Entries = append(sp.st.Entries, e1, e2)
				wk := &Worker{
					Name: "wk-" + tc.name, Kind: "codex", Thread: mainThread, Topic: "Grace Topic",
					OriginEntry: e1.ID, PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-1",
					Status: workerStatusDone, OneShot: tc.oneShot,
					ReportAt: now.Add(-5 * time.Second), LastReport: "audit complete",
					CreatedAt: now.Add(-5 * time.Minute),
				}
				if tc.reportDone {
					wk.ReportDoneAt = wk.ReportAt
				}
				sp.st.Workers[wk.Name] = wk
				sp.scheduleWorkerOneShotRetireLocked(wk, wk.ReportAt)
				if !sp.workerOneShotRetireArmedLocked(wk.Name) {
					sp.mu.Unlock()
					t.Fatal("expected oneshot grace timer to be armed")
				}
				sp.changedLocked()
				sp.mu.Unlock()

				rec := env.call(http.MethodPost, topicClosePath, map[string]any{"topic": "Grace Topic", "closed": true})
				if rec.Code != http.StatusOK {
					t.Fatalf("close topic with grace-period done oneshot failed: status=%d body=%s", rec.Code, rec.Body.String())
				}
				res := topicTestDecode[topicCloseResult](t, rec)
				if !res.OK || !res.Closed || res.EntryID != e2.ID {
					t.Fatalf("unexpected close result: %+v", res)
				}

				// Worker's 120s warm keep-alive cache and grace timer MUST remain intact.
				sp.mu.Lock()
				cur := sp.st.Workers[wk.Name]
				armed := sp.workerOneShotRetireArmedLocked(wk.Name)
				sp.mu.Unlock()
				if cur == nil || cur.Ended || cur.Stopped || cur.Hibernating || cur.PaneID != "w1:p1" || !armed {
					t.Fatalf("topic close must not prematurely kill warm grace cache: wk=%+v armed=%v", cur, armed)
				}

				// Projection must immediately report Closed=true.
				snap := env.srv.superState(t.Context())
				idx := slices.IndexFunc(snap.Topics, func(v SuperTopicView) bool { return v.Topic == "Grace Topic" })
				if idx < 0 || !snap.Topics[idx].Closed {
					t.Fatalf("expected Grace Topic closed in projection, got %+v", snap.Topics)
				}
			})
		}
	})

	t.Run("strictly blocks topic close for working, waiting, BLOCKED, non-oneshot, keep, queued follow-up, and waiting timer", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 28, 12, 30, 0, 0, time.UTC)

		cases := []struct {
			name        string
			setup       func(sp *Super)
			wantBlocker string
		}{
			{
				name: "working_oneshot",
				setup: func(sp *Super) {
					sp.st.Workers["wk-work"] = &Worker{
						Name: "wk-work", Topic: "Guarded", Status: workerStatusWorking,
						OneShot: true, ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "done",
					}
				},
				wantBlocker: "active worker wk-work",
			},
			{
				name: "waiting_oneshot",
				setup: func(sp *Super) {
					sp.st.Workers["wk-wait"] = &Worker{
						Name: "wk-wait", Topic: "Guarded", Status: workerStatusWaiting,
						OneShot: true, ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "done",
					}
				},
				wantBlocker: "active worker wk-wait",
			},
			{
				name: "blocked_report_oneshot",
				setup: func(sp *Super) {
					sp.st.Workers["wk-blk"] = &Worker{
						Name: "wk-blk", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "BLOCKED: need credentials",
					}
				},
				wantBlocker: "active worker wk-blk",
			},
			{
				name: "blocked_status_oneshot",
				setup: func(sp *Super) {
					sp.st.Workers["wk-blks"] = &Worker{
						Name: "wk-blks", Topic: "Guarded", Status: workerStatusBlocked,
						OneShot: true, ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "done",
					}
				},
				wantBlocker: "active worker wk-blks",
			},
			{
				name: "non_oneshot_done",
				setup: func(sp *Super) {
					sp.st.Workers["wk-plain"] = &Worker{
						Name: "wk-plain", Topic: "Guarded", Status: workerStatusDone,
						OneShot: false, ReportAt: now.Add(-5 * time.Second), LastReport: "step 1 done",
					}
				},
				wantBlocker: "active worker wk-plain",
			},
			{
				name: "oneshot_keep_done",
				setup: func(sp *Super) {
					sp.st.Workers["wk-keep"] = &Worker{
						Name: "wk-keep", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, Keep: true, ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "done",
					}
				},
				wantBlocker: "active worker wk-keep",
			},
			{
				name: "oneshot_done_with_newer_queued_trigger",
				setup: func(sp *Super) {
					repAt := now.Add(-5 * time.Second)
					sp.st.Workers["wk-follow"] = &Worker{
						Name: "wk-follow", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, ReportAt: repAt, ReportDoneAt: repAt, LastReport: "done",
					}
					sp.st.Triggers = append(sp.st.Triggers, &Trigger{
						ID: "t99", Source: "router", Thread: mainThread, Targets: []string{"wk-follow"},
						Text: "one more check", Status: "queued", At: repAt.Add(time.Second),
					})
				},
				wantBlocker: "active worker wk-follow",
			},
			{
				name: "oneshot_done_with_older_queued_trigger_before_reportAt",
				setup: func(sp *Super) {
					repAt := now.Add(-5 * time.Second)
					sp.st.Workers["wk-preq"] = &Worker{
						Name: "wk-preq", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, ReportAt: repAt, ReportDoneAt: repAt, LastReport: "done",
					}
					sp.st.Triggers = append(sp.st.Triggers, &Trigger{
						ID: "t98", Source: "router", Thread: mainThread, Targets: []string{"wk-preq"},
						Text: "queued before report", Status: "queued", At: repAt.Add(-3 * time.Second),
					})
				},
				wantBlocker: "active worker wk-preq",
			},
			{
				name: "oneshot_done_with_lifecycleWorked",
				setup: func(sp *Super) {
					repAt := now.Add(-5 * time.Second)
					sp.st.Workers["wk-lcw"] = &Worker{
						Name: "wk-lcw", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, ReportAt: repAt, ReportDoneAt: repAt, LastReport: "done",
					}
					sp.initWorkerRetryMapsLocked()
					sp.workerReportState["wk-lcw"] = workerReportTrack{
						reportAt: repAt, oneShotDone: true, lifecycleWorked: true,
					}
				},
				wantBlocker: "active worker wk-lcw",
			},
			{
				name: "exempt_oneshot_plus_waiting_timer",
				setup: func(sp *Super) {
					repAt := now.Add(-5 * time.Second)
					sp.st.Workers["wk-ok"] = &Worker{
						Name: "wk-ok", Topic: "Guarded", Status: workerStatusDone,
						OneShot: true, ReportAt: repAt, ReportDoneAt: repAt, LastReport: "done",
					}
					sp.st.Timers = append(sp.st.Timers, &Timer{
						ID: "m1", Spec: "in 1h", Thread: mainThread, Topic: "Guarded",
						Text: "check back", Enabled: true, NextRun: now.Add(time.Hour),
					})
				},
				wantBlocker: "active waiting timer",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				env := newTopicPinTestEnv(t)
				sp := env.sp
				sp.nowFn = func() time.Time { return now }
				sp.mu.Lock()
				sp.st.Entries = append(sp.st.Entries, &Entry{
					ID: sp.st.nextID("e"), Role: "user", Thread: mainThread, Topic: "Guarded", Text: "work", At: now.Add(-time.Minute),
				})
				tc.setup(sp)
				sp.changedLocked()
				sp.mu.Unlock()

				rec := env.call(http.MethodPost, topicClosePath, map[string]any{"topic": "Guarded", "closed": true})
				if rec.Code != http.StatusConflict {
					t.Fatalf("%s: got code=%d body=%s, want 409", tc.name, rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), tc.wantBlocker) {
					t.Fatalf("%s: error body %q missing %q", tc.name, rec.Body.String(), tc.wantBlocker)
				}
			})
		}
	})

	t.Run("closed_topic_does_not_backflow_into_active_topics_handoff_or_cold_recall_during_120s_grace", func(t *testing.T) {
		t.Parallel()
		env := newTopicPinTestEnv(t)
		sp := env.sp
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)
		now := time.Date(2026, 12, 28, 12, 45, 0, 0, time.UTC)
		sp.nowFn = func() time.Time { return now }
		sp.workerOneShotGrace = 2 * time.Minute

		sp.mu.Lock()
		e1 := &Entry{ID: sp.st.nextID("e"), Role: "user", Thread: mainThread, Topic: "Grace Archived", Text: "run check", At: now.Add(-20 * time.Minute)}
		e2 := &Entry{ID: sp.st.nextID("e"), Role: "collie", Thread: mainThread, Topic: "Grace Archived", Text: "all done", Re: &Quote{Entry: e1.ID}, At: now.Add(-2 * time.Minute)}
		eOpen := &Entry{ID: sp.st.nextID("e"), Role: "user", Thread: mainThread, Topic: "Still Open", Text: "ongoing work", At: now.Add(-time.Minute)}
		sp.st.Entries = append(sp.st.Entries, e1, e2, eOpen)
		wk := &Worker{
			Name: "wk-grace-mem", Kind: "codex", Thread: mainThread, Topic: "Grace Archived",
			OriginEntry: e1.ID, PaneID: "w1:p1", WorkspaceID: "w1", Session: "sess-gm",
			Status: workerStatusDone, OneShot: true,
			ReportAt: now.Add(-5 * time.Second), ReportDoneAt: now.Add(-5 * time.Second), LastReport: "done",
			CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.st.Workers[wk.Name] = wk
		sp.scheduleWorkerOneShotRetireLocked(wk, wk.ReportAt)
		sp.changedLocked()
		sp.mu.Unlock()
		if err := sp.flushErr(); err != nil {
			t.Fatalf("flushErr: %v", err)
		}

		// Close topic while wk-grace-mem is still in its 120s warm grace window.
		rec := env.call(http.MethodPost, topicClosePath, map[string]any{"topic": "Grace Archived", "closed": true})
		if rec.Code != http.StatusOK {
			t.Fatalf("close Grace Archived failed: code=%d body=%s", rec.Code, rec.Body.String())
		}

		sp.mu.Lock()
		if !sp.buildClosedTopicFilterLocked().isClosed("Grace Archived") {
			sp.mu.Unlock()
			t.Fatal("buildClosedTopicFilterLocked must keep Grace Archived closed during 120s warm grace")
		}
		activeTopics := sp.recentActiveTopicsLocked(now)
		anchors := sp.buildSessionStartAnchorsLocked(now)
		sliding, _ := sp.buildSessionStartSlidingWindowLocked(now, nil, 8192)
		sp.mu.Unlock()

		if slices.Contains(activeTopics, "Grace Archived") {
			t.Fatalf("closed topic backflowed into Active topics during 120s grace: %v", activeTopics)
		}
		if !slices.Contains(activeTopics, "Still Open") {
			t.Fatalf("expected Still Open in Active topics, got %v", activeTopics)
		}
		if strings.Contains(anchors, "Grace Archived") || strings.Contains(anchors, "wk-grace-mem") {
			t.Fatalf("closed topic/grace worker leaked into handoff anchors:\n%s", anchors)
		}
		if strings.Contains(sliding, "Grace Archived") {
			t.Fatalf("closed topic entries leaked into sliding window:\n%s", sliding)
		}

		// Cold-topic recall (super_topics.go:topicWindowEntries) must not hydrate
		// Grace Archived from SQLite just because wk-grace-mem is still in 120s grace,
		// and must remain lock-free of sp.mu (no deadlock when caller holds sp.mu).
		coldSnap := &State{
			Entries:      []*Entry{eOpen},
			Workers:      map[string]*Worker{"wk-grace-mem": cloneWorker(wk)},
			ClosedTopics: map[string]string{"grace archived": e2.ID},
		}
		coldSnap.Workers["wk-grace-mem"].OriginEntry = ""
		sp.mu.Lock()
		snapState, _ := sp.snapshotMessagesLocked()
		snapState.Entries = []*Entry{eOpen}
		snapState.Workers["wk-grace-mem"].OriginEntry = ""
		entries, err := sp.topicWindowEntries(context.Background(), coldSnap, indexHistory(coldSnap, nil), now, nil)
		snapEntries, snapErr := sp.topicWindowEntries(context.Background(), snapState, indexHistory(snapState, nil), now, nil)
		sp.mu.Unlock()
		if err != nil {
			t.Fatalf("topicWindowEntries: %v", err)
		}
		if snapErr != nil {
			t.Fatalf("topicWindowEntries(snapshotMessagesLocked): %v", snapErr)
		}
		for _, e := range append(entries, snapEntries...) {
			if e != nil && strings.EqualFold(e.Topic, "Grace Archived") {
				t.Fatalf("topicWindowEntries unexpectedly recalled closed Grace Archived entry %s during 120s grace", e.ID)
			}
		}

		// Sanity contrast: once a pre-report queued trigger or lifecycleWorked appears,
		// worker is no longer exempt and buildClosedTopicFilterLocked / snapshotMessagesLocked see it as active.
		sp.mu.Lock()
		sp.initWorkerRetryMapsLocked()
		sp.workerReportState[wk.Name] = workerReportTrack{
			reportAt: wk.ReportAt, oneShotDone: true, lifecycleWorked: true,
		}
		stillClosed := sp.buildClosedTopicFilterLocked().isClosed("Grace Archived")
		workedSnap, _ := sp.snapshotMessagesLocked()
		workedExempt := workedSnap.Workers[wk.Name] != nil && workedSnap.Workers[wk.Name].topicWarmGraceExempt
		sp.mu.Unlock()
		if stillClosed {
			t.Fatal("lifecycleWorked worker must NOT remain warm-grace exempt")
		}
		if workedExempt {
			t.Fatal("snapshotMessagesLocked must mark lifecycleWorked worker as non-exempt")
		}
	})
}

func TestHarness1228WaitingBgDoneNarrowedDedup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	type bgCase struct {
		name              string
		reportText        string
		reportDone        bool
		noTranscript      bool
		postToolAfterBg   bool
		newReplyAfterBg   string
		wantFinishedTurns int
		wantWakeContains  string
		wantRetireArmed   bool
	}

	cases := []bgCase{
		{
			name:              "explicit_done_with_clean_transcript_suppresses_hollow_waiting_wake",
			reportText:        "all checks passed",
			reportDone:        true,
			wantFinishedTurns: 0,
			wantRetireArmed:   true,
		},
		{
			name:              "ordinary_non_done_progress_report_still_wakes_after_bg",
			reportText:        "started background run",
			reportDone:        false,
			wantFinishedTurns: 1,
			wantWakeContains:  "background work finished; worker is now idle",
			wantRetireArmed:   false,
		},
		{
			name:              "blocked_report_still_wakes_after_bg",
			reportText:        "BLOCKED: waiting on external approval",
			reportDone:        true,
			wantFinishedTurns: 1,
			wantWakeContains:  "background work finished; worker is now idle",
			wantRetireArmed:   false,
		},
		{
			name:              "explicit_done_with_real_post_report_tool_still_wakes",
			reportText:        "all checks passed",
			reportDone:        true,
			postToolAfterBg:   true,
			wantFinishedTurns: 1,
			wantRetireArmed:   true,
		},
		{
			name:              "explicit_done_with_new_assistant_reply_after_bg_still_wakes",
			reportText:        "all checks passed",
			reportDone:        true,
			newReplyAfterBg:   "Background verification discovered a failure.",
			wantFinishedTurns: 1,
			wantWakeContains:  "Background verification discovered a failure.",
			wantRetireArmed:   true,
		},
		{
			name:              "explicit_done_without_transcript_stays_conservative_and_wakes",
			reportText:        "all checks passed",
			reportDone:        true,
			noTranscript:      true,
			wantFinishedTurns: 1,
			wantRetireArmed:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			t0 := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
			var clkMu sync.Mutex
			curNow := t0
			setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

			sessID := "sess-bg-" + tc.name
			srv, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
				{name: "wk-bg", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: sessID, cwd: "/tmp/work", screen: "Running..."},
			})
			t.Cleanup(sp.cancelAllWorkerOneShotRetires)
			sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
			sp.workerBgRecheckInterval = 5 * time.Second
			sp.workerWaitingConfirmDelay = 4 * time.Second
			sp.workerOneShotGrace = 2 * time.Minute

			txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-bg", sessID+".jsonl")
			u1 := claudeUserTextLine(t0.Add(-30*time.Second), "complete task and report")
			reportCmd := `collie report "` + tc.reportText + `"`
			if tc.reportDone {
				reportCmd = `collie report --done "` + tc.reportText + `"`
			}
			tuRep := claudeToolUseLine(t0.Add(-2*time.Second), "m1", "tu_rep", "Bash", map[string]any{"command": reportCmd})
			trRep := claudeToolResultLine(t0.Add(-1500*time.Millisecond), "tu_rep", `{"ok": true}`)
			a1 := claudeAssistantTextLine(t0.Add(-1*time.Second), "m2", "Reported completion.")
			if !tc.noTranscript {
				writeJSONLLines(t, txPath, []string{u1, tuRep, trRep, a1})
			}

			sp.mu.Lock()
			sp.st.Workers["wk-bg"] = &Worker{
				Name: "wk-bg", Kind: "claude", Cwd: "/tmp/work", Task: "complete task",
				Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
				CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
			}
			sp.initWorkerRetryMapsLocked()
			sp.workerTurnAt["wk-bg"] = t0.Add(-30 * time.Second)
			sp.mu.Unlock()

			// 1) Worker submits report at t0-2s.
			setNow(t0.Add(-2 * time.Second))
			if err := sp.reportWorkerWithOpts("wk-bg", "", tc.reportText, tc.reportDone); err != nil {
				t.Fatalf("reportWorkerWithOpts: %v", err)
			}

			// 2) Turn ends at t0 with transient background footer -> enters waiting (sets rt.waitingBg = true).
			setNow(t0)
			mock.setPane("wk-bg", "done", "Reported completion.\n❯ \n  ⏵⏵ bypass permissions on · 1 background task · ↓ to manage")
			sp.tick(ctx)
			sp.mu.Lock()
			if sp.st.Workers["wk-bg"].Status != workerStatusWaiting {
				sp.mu.Unlock()
				t.Fatalf("expected waiting after bg settle, got %q", sp.st.Workers["wk-bg"].Status)
			}
			if !sp.workerReportState["wk-bg"].waitingBg {
				sp.mu.Unlock()
				t.Fatal("expected rt.waitingBg=true after entering waiting")
			}
			sp.mu.Unlock()

			// 3) At +5s, background footer clears -> Beat 1 holds silently in waiting.
			setNow(t0.Add(5 * time.Second))
			mock.setPane("wk-bg", "done", "❯ \n  ⏵⏵ bypass permissions on (shift+tab to cycle)")
			if !tc.noTranscript {
				lines := []string{u1, tuRep, trRep, a1}
				if tc.postToolAfterBg {
					lines = append(lines,
						claudeToolUseLine(t0.Add(3*time.Second), "m3", "tu_post", "Edit", map[string]any{"file_path": "main.go"}),
						claudeToolResultLine(t0.Add(3500*time.Millisecond), "tu_post", "edited"),
					)
				}
				if tc.newReplyAfterBg != "" {
					lines = append(lines, claudeAssistantTextLine(t0.Add(4*time.Second), "m4", tc.newReplyAfterBg))
				}
				writeJSONLLines(t, txPath, lines)
			}
			sp.tick(ctx)

			// 4) At +9s (>= 4s confirm delay), Beat 2 settles out of waiting.
			setNow(t0.Add(9 * time.Second))
			sp.tick(ctx)

			sp.mu.Lock()
			defer sp.mu.Unlock()
			w := sp.st.Workers["wk-bg"]
			if w.Status != workerStatusDone {
				t.Fatalf("final status = %q, want %q", w.Status, workerStatusDone)
			}
			gotTurns := countFinishedTurnTriggers(sp.st.Triggers)
			if gotTurns != tc.wantFinishedTurns {
				t.Fatalf("finished-a-turn triggers = %d, want %d; triggers=%+v", gotTurns, tc.wantFinishedTurns, sp.st.Triggers)
			}
			if tc.wantWakeContains != "" {
				foundText := false
				for _, tr := range sp.st.Triggers {
					if tr != nil && tr.Meta[triggerMetaKind] == workerTriggerTurn && strings.Contains(tr.Text, tc.wantWakeContains) {
						foundText = true
						break
					}
				}
				if !foundText {
					t.Fatalf("expected finished-a-turn trigger containing %q, got %+v", tc.wantWakeContains, sp.st.Triggers)
				}
			}
			if gotArmed := sp.workerOneShotRetireArmedLocked("wk-bg"); gotArmed != tc.wantRetireArmed {
				t.Fatalf("workerOneShotRetireArmedLocked = %v, want %v", gotArmed, tc.wantRetireArmed)
			}
		})
	}

	// Direct check: rt.lifecycleWorked still overrides waitingBg even for explicit --done.
	t.Run("lifecycleWorked_still_vetoes_dedup_even_with_explicit_done", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 13, 30, 0, 0, time.UTC)
		sp := &Super{
			st: &State{Workers: map[string]*Worker{
				"wk-lc": {Name: "wk-lc", PaneID: "w1:p1", Status: workerStatusWaiting, ReportAt: t0, ReportDoneAt: t0, LastReport: "done"},
			}},
		}
		sp.initWorkerRetryMapsLocked()
		sp.workerReportState["wk-lc"] = workerReportTrack{
			reportAt: t0, oneShotDone: true, waitingBg: true, lifecycleWorked: true,
		}
		if sp.shouldSuppressSettledByReportLocked(sp.st.Workers["wk-lc"], t0.Add(-time.Minute), t0, t0.Add(5*time.Second), true, false, false, false, workerTurnActivity{}) {
			t.Fatal("lifecycleWorked=true must never be suppressed")
		}
	})

	// Blocker 4A (upgraded for cross-restart non-Claude persisted --done):
	// !hasTrack fallback respects turnAt, post-report sends, and in-process
	// post-baseline activity while allowing persisted local --done transcripts
	// across a Hub restart past the 90s TTL.
	t.Run("no_tracker_fallback_respects_turnAt_and_cross_restart_persisted_done", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 13, 40, 0, 0, time.UTC)
		newNoTrackSuper := func(status, paneID string) (*Super, *Worker) {
			wk := &Worker{
				Name: "wk-nt", PaneID: paneID, Status: status,
				ReportAt: t0, ReportDoneAt: t0, LastReport: "done",
			}
			return &Super{st: &State{Workers: map[string]*Worker{"wk-nt": wk}}}, wk
		}

		// 1) Older report strictly before turnAt must NEVER be suppressed, even in waiting.
		sp1, wk1 := newNoTrackSuper(workerStatusWaiting, "w1:p1")
		if sp1.shouldSuppressSettledByReportLocked(wk1, t0.Add(10*time.Second), t0, t0.Add(20*time.Second), true, false, false, false, workerTurnActivity{}) {
			t.Fatal("stale report before turnAt must never be suppressed when !hasTrack")
		}

		// 2) Cross-restart persisted --done suppresses past 90s TTL for both working (e.g. Codex) and waiting when local transcript is clean.
		sp2, wk2 := newNoTrackSuper(workerStatusWorking, "w1:p1")
		if !sp2.shouldSuppressSettledByReportLocked(wk2, time.Time{}, t0, t0.Add(120*time.Second), true, false, false, false, workerTurnActivity{}) {
			t.Fatal("cross-restart working worker past 90s TTL with clean persisted local --done transcript should suppress duplicate wake")
		}

		// 3) Cross-restart relaxation also suppresses waiting workers past 90s TTL with clean local --done transcript.
		sp3, wk3 := newNoTrackSuper(workerStatusWaiting, "w1:p1")
		if !sp3.shouldSuppressSettledByReportLocked(wk3, time.Time{}, t0, t0.Add(120*time.Second), true, false, false, false, workerTurnActivity{}) {
			t.Fatal("waiting worker past 90s TTL with clean local --done transcript should suppress hollow wake")
		}

		// 4) Once Turn 1 settled in-process (active baseline), post-baseline turnAct activity/tools vetoes suppression.
		sp3.workerBaseline = map[string]workerTurnBaseline{"wk-nt": {lastActivityAt: t0.UnixMilli(), msgCount: 4}}
		if sp3.shouldSuppressSettledByReportLocked(wk3, time.Time{}, t0, t0.Add(120*time.Second), true, false, false, false, workerTurnActivity{hasActivity: true, tools: 1}) {
			t.Fatal("post-baseline turnAct activity/tools must veto suppression")
		}
	})

	// Blocker 4B: multi-round waiting where a new assistant reply arrives while
	// background work is still active must NOT be absorbed and swallowed at final settle.
	t.Run("multi_round_waiting_with_intermediate_new_reply_still_wakes_router", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC)
		var clkMu sync.Mutex
		curNow := t0
		setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

		sessID := "sess-bg-multiround"
		srv, sp, mock := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-mr", paneID: "w1:p1", wsID: "w1", kind: "claude", status: "working", session: sessID, cwd: "/tmp/work", screen: "Running..."},
		})
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)
		sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
		sp.workerBgRecheckInterval = 5 * time.Second
		sp.workerWaitingConfirmDelay = 4 * time.Second
		sp.workerOneShotGrace = 2 * time.Minute

		txPath := filepath.Join(srv.claudeConfigDir(), "projects", "proj-mr", sessID+".jsonl")
		u1 := claudeUserTextLine(t0.Add(-30*time.Second), "run checks and report")
		tuRep := claudeToolUseLine(t0.Add(-2*time.Second), "m1", "tu_rep", "Bash", map[string]any{"command": `collie report --done "initial summary"`})
		trRep := claudeToolResultLine(t0.Add(-1500*time.Millisecond), "tu_rep", `{"ok": true}`)
		a1 := claudeAssistantTextLine(t0.Add(-1*time.Second), "m2", "Reported initial summary.")
		writeJSONLLines(t, txPath, []string{u1, tuRep, trRep, a1})

		sp.mu.Lock()
		sp.st.Workers["wk-mr"] = &Worker{
			Name: "wk-mr", Kind: "claude", Cwd: "/tmp/work", Task: "run checks",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
		}
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["wk-mr"] = t0.Add(-30 * time.Second)
		sp.mu.Unlock()

		// 1) Report --done, then enter waiting (round 1).
		setNow(t0.Add(-2 * time.Second))
		if err := sp.reportWorkerWithOpts("wk-mr", "", "initial summary", true); err != nil {
			t.Fatalf("reportWorkerWithOpts: %v", err)
		}
		setNow(t0)
		mock.setPane("wk-mr", "done", "Reported initial summary.\n❯ \n  ⏵⏵ bypass permissions on · 1 background task · ↓ to manage")
		sp.tick(ctx)

		// 2) Round 2 while STILL waiting (hasBg=true): new assistant text arrives
		//    with NO post-report tool call (probeWorked=false, foundNew=true) and
		//    gets absorbed into workerBaseline.
		setNow(t0.Add(5 * time.Second))
		a2 := claudeAssistantTextLine(t0.Add(4*time.Second), "m3", "Background job 1 found a regression; waiting on job 2.")
		writeJSONLLines(t, txPath, []string{u1, tuRep, trRep, a1, a2})
		sp.tick(ctx)

		sp.mu.Lock()
		if !sp.workerReportState["wk-mr"].lifecycleWorked {
			sp.mu.Unlock()
			t.Fatal("fromWaiting && hasBg && foundNew must mark lifecycleWorked so absorbed reply is never swallowed")
		}
		if sp.workerOneShotRetireArmedLocked("wk-mr") {
			sp.mu.Unlock()
			t.Fatal("fromWaiting && hasBg && foundNew must cancel oneshot retire timer")
		}
		sp.mu.Unlock()

		// 3) Background finally clears at +10s (Beat 1) and settles at +15s (Beat 2) with foundNew=false.
		setNow(t0.Add(10 * time.Second))
		mock.setPane("wk-mr", "done", "❯ \n  ⏵⏵ bypass permissions on (shift+tab to cycle)")
		sp.tick(ctx)
		setNow(t0.Add(15 * time.Second))
		sp.tick(ctx)

		sp.mu.Lock()
		defer sp.mu.Unlock()
		if gotTurns := countFinishedTurnTriggers(sp.st.Triggers); gotTurns != 1 {
			t.Fatalf("multi-round waiting absorbed reply must still wake router once, got %d triggers: %+v", gotTurns, sp.st.Triggers)
		}
	})

	// Blocker 4C: remote node pane (!isHubLocalPane) does not populate
	// txPostReportWorked via /api/panes/{id}/last, so waitingBg must NEVER
	// blindly suppress remote `--done` workers.
	t.Run("remote_node_waiting_done_never_blindly_suppressed", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)

		// Direct check on shouldSuppressSettledByReportLocked for remote pane.
		spDirect := &Super{
			st: &State{Workers: map[string]*Worker{
				"wk-rem": {Name: "wk-rem", PaneID: "w1:p1@remote-box", Status: workerStatusWaiting, ReportAt: t0, ReportDoneAt: t0, LastReport: "done"},
			}},
		}
		spDirect.initWorkerRetryMapsLocked()
		spDirect.workerReportState["wk-rem"] = workerReportTrack{
			reportAt: t0, oneShotDone: true, waitingBg: true,
		}
		if spDirect.shouldSuppressSettledByReportLocked(spDirect.st.Workers["wk-rem"], t0.Add(-time.Minute), t0, t0.Add(5*time.Second), true, false, false, false, workerTurnActivity{}) {
			t.Fatal("remote pane with waitingBg must never be suppressed without verified local txPostReportWorked")
		}

		// End-to-end check through inspectWorkerTurnOutcome's real remote HTTP path.
		var nodeHits int
		var nodeHitsMu sync.Mutex
		nodeAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/panes/") && strings.HasSuffix(r.URL.Path, "/last") {
				nodeHitsMu.Lock()
				nodeHits++
				nodeHitsMu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"has_transcript":true,"text":"","has_activity":false,"tool_count":0}`))
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(nodeAPI.Close)

		var clkMu sync.Mutex
		curNow := t0
		srv, sp, mock := newWorkerErrTestEnv(t, nil)
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)
		sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
		sp.workerWaitingConfirmDelay = -1
		sp.workerOneShotGrace = 2 * time.Minute

		remoteClient := &http.Client{
			Transport: harness1228RTFunc(func(req *http.Request) (*http.Response, error) {
				cloned := req.Clone(req.Context())
				cloned.URL.Scheme = "http"
				cloned.URL.Host = strings.TrimPrefix(nodeAPI.URL, "http://")
				return nodeAPI.Client().Transport.RoundTrip(cloned)
			}),
		}
		srv.herdr.attach(&Machine{
			ID: "remote-box", Name: "remote-box", Online: true, Since: t0,
			conn:   mock.conn(),
			client: remoteClient,
		})
		mock.mu.Lock()
		mock.panes = append(mock.panes, workerErrMockPane{
			name: "wk-remote", paneID: "w7:p1", wsID: "w7", kind: "claude",
			status: "done", session: "sess-rem", cwd: "/tmp/rem",
			screen: "❯ \n  ⏵⏵ bypass permissions on (shift+tab to cycle)",
		})
		mock.mu.Unlock()

		sp.mu.Lock()
		sp.st.Workers["wk-remote"] = &Worker{
			Name: "wk-remote", Kind: "claude", Machine: "remote-box", Cwd: "/tmp/rem",
			Task: "remote work", Thread: mainThread,
			PaneID: "w7:p1@remote-box", WorkspaceID: "w7@remote-box", Session: "sess-rem",
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute),
			Status: workerStatusWaiting, ReportAt: t0, ReportDoneAt: t0, LastReport: "done",
		}
		sp.initWorkerRetryMapsLocked()
		sp.workerTurnAt["wk-remote"] = t0.Add(-30 * time.Second)
		sp.workerReportState["wk-remote"] = workerReportTrack{
			reportAt: t0, turnAt: t0.Add(-30 * time.Second), paneID: "w7:p1@remote-box",
			oneShotDone: true, waitingBg: true,
		}
		obs := sp.observeWorkerLocked(sp.st.Workers["wk-remote"])
		sp.mu.Unlock()

		sp.workerSettled(ctx, tickFinishedWorker{worker: obs, settledStatus: workerStatusDone})

		nodeHitsMu.Lock()
		hits := nodeHits
		nodeHitsMu.Unlock()
		if hits == 0 {
			t.Fatal("expected inspectWorkerTurnOutcome to hit remote /api/panes/{id}/last")
		}
		sp.mu.Lock()
		defer sp.mu.Unlock()
		if gotTurns := countFinishedTurnTriggers(sp.st.Triggers); gotTurns != 1 {
			t.Fatalf("remote waiting --done worker must still wake router (remote /last lacks txPostReportWorked), got %d triggers: %+v", gotTurns, sp.st.Triggers)
		}
	})
}

func TestHarness1228NodeSingleInstanceLock(t *testing.T) {
	const (
		envMode   = "COLLIE_TEST_NODE_LOCK_MODE"
		envDir    = "COLLIE_TEST_NODE_LOCK_DIR"
		busyExit  = 43
		execOKMsg = "NODE_LOCK_HOT_EXEC_OK"
	)

	if mode := os.Getenv(envMode); mode != "" {
		dir := os.Getenv(envDir)
		switch mode {
		case "contend":
			lock, err := acquireNodeDirLock(dir, "dup-node")
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(busyExit)
			}
			defer lock.Close()
			os.Exit(0)

		case "exec_stage1":
			lock, err := acquireNodeDirLock(dir, "node-a")
			if err != nil {
				fmt.Fprintf(os.Stderr, "stage1 node lock failed: %v\n", err)
				os.Exit(2)
			}
			// Intentionally do NOT call lock.Close(): O_CLOEXEC must release
			// node.lock atomically across syscall.Exec.
			env := make([]string, 0, len(os.Environ())+1)
			for _, kv := range os.Environ() {
				if strings.HasPrefix(kv, envMode+"=") {
					continue
				}
				env = append(env, kv)
			}
			env = append(env, envMode+"=exec_stage2")
			if err := syscall.Exec(os.Args[0], []string{os.Args[0], "-test.run=^TestHarness1228NodeSingleInstanceLock$"}, env); err != nil {
				_ = lock.Close()
				fmt.Fprintf(os.Stderr, "stage1 syscall.Exec failed: %v\n", err)
				os.Exit(3)
			}

		case "exec_stage2":
			lock, err := acquireNodeDirLock(dir, "node-a")
			if err != nil {
				fmt.Fprintf(os.Stderr, "stage2 node lock after exec failed: %v\n", err)
				os.Exit(4)
			}
			defer lock.Close()
			fmt.Println(execOKMsg)
			os.Exit(0)
		}
		os.Exit(5)
	}

	dir := t.TempDir()
	lock1, err := acquireNodeDirLock(dir, "box-alpha")
	if err != nil {
		t.Fatalf("acquireNodeDirLock initial: %v", err)
	}
	wantPID := fmt.Sprintf("pid=%d", os.Getpid())

	if holder := readHubLockHolder(filepath.Join(dir, nodeLockFilename)); !strings.Contains(holder, wantPID) || !strings.Contains(holder, "name=box-alpha") {
		_ = lock1.Close()
		t.Fatalf("node.lock metadata = %q, want %q and name=box-alpha", holder, wantPID)
	}

	// Same-process second acquire on same dir fails fast with holder PID.
	if lock2, err := acquireNodeDirLock(dir, "box-beta"); err == nil {
		_ = lock2.Close()
		_ = lock1.Close()
		t.Fatal("second acquireNodeDirLock in same dir succeeded, want errNodeDirLocked")
	} else if !errors.Is(err, errNodeDirLocked) || !strings.Contains(err.Error(), wantPID) {
		_ = lock1.Close()
		t.Fatalf("second acquireNodeDirLock err = %v, want errNodeDirLocked containing %q", err, wantPID)
	}

	// Independent child process contending on the same dir exits immediately with holder PID.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	contendCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHarness1228NodeSingleInstanceLock$")
	contendCmd.Env = append(os.Environ(), envMode+"=contend", envDir+"="+dir)
	contendOut, contendErr := contendCmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(contendErr, &exitErr) || exitErr.ExitCode() != busyExit {
		_ = lock1.Close()
		t.Fatalf("contending child exit = %v, want code %d\noutput:\n%s", contendErr, busyExit, contendOut)
	}
	if !strings.Contains(string(contendOut), wantPID) || !strings.Contains(string(contendOut), "another collie node is already running") {
		_ = lock1.Close()
		t.Fatalf("contending child output missing holder %q:\n%s", wantPID, contendOut)
	}
	// Contender must not truncate active holder metadata.
	if holder := readHubLockHolder(filepath.Join(dir, nodeLockFilename)); !strings.Contains(holder, wantPID) {
		_ = lock1.Close()
		t.Fatalf("contender corrupted node.lock metadata: %q", holder)
	}

	// Independent isolated directory acquires its own node.lock concurrently with zero conflict.
	isoDir := t.TempDir()
	lockIso, err := acquireNodeDirLock(isoDir, "isolated-node")
	if err != nil {
		_ = lock1.Close()
		t.Fatalf("isolated dir lock failed while primary dir locked: %v", err)
	}
	if err := lockIso.Close(); err != nil {
		_ = lock1.Close()
		t.Fatalf("lockIso.Close: %v", err)
	}

	// Closing releases lock without unlinking node.lock, and re-acquire succeeds immediately.
	if err := lock1.Close(); err != nil {
		t.Fatalf("lock1.Close: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, nodeLockFilename)); statErr != nil {
		t.Fatalf("node.lock must stay on disk after Close to avoid inode races: %v", statErr)
	}
	lockRe, err := acquireNodeDirLock(dir, "box-alpha")
	if err != nil {
		t.Fatalf("re-acquire after Close failed: %v", err)
	}
	if err := lockRe.Close(); err != nil {
		t.Fatalf("lockRe.Close: %v", err)
	}

	// Hot relay self-restart via syscall.Exec releases FD_CLOEXEC atomically.
	if runtime.GOOS != "windows" {
		execCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHarness1228NodeSingleInstanceLock$")
		execCmd.Env = append(os.Environ(), envMode+"=exec_stage1", envDir+"="+dir)
		execOut, execErr := execCmd.CombinedOutput()
		if execErr != nil {
			t.Fatalf("hot syscall.Exec re-lock failed: %v\noutput:\n%s", execErr, execOut)
		}
		if !strings.Contains(string(execOut), execOKMsg) {
			t.Fatalf("hot syscall.Exec missing %q marker:\n%s", execOKMsg, execOut)
		}
	}
}

type harness1228RTFunc func(*http.Request) (*http.Response, error)

func (f harness1228RTFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fleetLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *fleetLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *fleetLogBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func (b *fleetLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestHarness1228FleetRapidReplaceWarning(t *testing.T) {
	// Not t.Parallel(): swaps process-global log output.
	origOut := log.Writer()
	buf := &fleetLogBuffer{}
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(origOut) })

	h := newHerdr("", "hub", t.TempDir())

	// 1) Replacing an active online connection younger than 60s logs a clear diagnostic warning.
	closedOld := false
	h.attach(&Machine{
		ID: "node-dup", Name: "workstation-a", Online: true,
		Since: time.Now().Add(-12 * time.Second), ip: "10.0.0.10",
		close: func() { closedOld = true },
	})
	h.attach(&Machine{
		ID: "node-dup", Name: "workstation-a", Online: true,
		Since: time.Now(), ip: "10.0.0.11",
	})
	if !closedOld {
		t.Fatal("expected Herdr.attach to close replaced old connection")
	}
	gotLog := buf.String()
	for _, want := range []string{"replaced active node node-dup", "workstation-a", "old_ip=10.0.0.10", "new_ip=10.0.0.11"} {
		if !strings.Contains(gotLog, want) {
			t.Fatalf("rapid replace log missing %q:\n%s", want, gotLog)
		}
	}

	// 2) Replacing an offline connection does NOT warn.
	buf.Reset()
	h.attach(&Machine{
		ID: "node-off", Name: "workstation-b", Online: false,
		Since: time.Now().Add(-5 * time.Second), ip: "10.0.0.20",
	})
	h.attach(&Machine{
		ID: "node-off", Name: "workstation-b", Online: true,
		Since: time.Now(), ip: "10.0.0.21",
	})
	if strings.Contains(buf.String(), "replaced active node") {
		t.Fatalf("offline reconnect must not warn, got:\n%s", buf.String())
	}

	// 3) Replacing an online connection >= 60s old does NOT warn.
	buf.Reset()
	h.attach(&Machine{
		ID: "node-old", Name: "workstation-c", Online: true,
		Since: time.Now().Add(-65 * time.Second), ip: "10.0.0.30",
	})
	h.attach(&Machine{
		ID: "node-old", Name: "workstation-c", Online: true,
		Since: time.Now(), ip: "10.0.0.31",
	})
	if strings.Contains(buf.String(), "replaced active node") {
		t.Fatalf("stale (>=60s) connection replacement must not warn, got:\n%s", buf.String())
	}

	// 4) Replacing an online connection with zero Since does NOT warn.
	buf.Reset()
	h.attach(&Machine{ID: "node-zero", Name: "workstation-d", Online: true})
	h.attach(&Machine{ID: "node-zero", Name: "workstation-d", Online: true, Since: time.Now()})
	if strings.Contains(buf.String(), "replaced active node") {
		t.Fatalf("zero-Since replacement must not warn, got:\n%s", buf.String())
	}
}
