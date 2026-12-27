package collie

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type sendRaceMockHerdr struct {
	mu               sync.Mutex
	wsCreates        int
	wsCloses         int
	deliveredTexts   []string
	blockCreate      chan struct{}
	createStarted    chan struct{}
	createOnce       sync.Once
	onAgentGet       func(target string)
	onWorkspaceClose func(wsID string)
	agentStatus      string
}

func newSendRaceTestEnv(t *testing.T, mock *sendRaceMockHerdr) (*Server, *Super) {
	t.Helper()
	local := &gcMockNode{}
	srv, sp := newWorkerGCTestEnv(t, local, nil)

	binDir := filepath.Join(srv.home, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	exe := writeExecutable(t, binDir, "fake-race-tui", "#!/bin/sh\nexit 0\n")
	agentsDir := filepath.Join(sp.dir, "agents")
	if err := os.MkdirAll(agentsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"mocktui","label":"Mock TUI","protocol":"tui","command":"` + exe + `"}`
	if err := os.WriteFile(filepath.Join(agentsDir, "mocktui.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	sock := filepath.Join(t.TempDir(), "send-race-herdr.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sp.cancelAllWorkerOneShotRetires()
		sp.workerSendResumeWG.Wait()
		sp.cancelAllWorkerSpawns()
		_ = ln.Close()
	})

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				sc := bufio.NewScanner(conn)
				sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
				for sc.Scan() {
					var req struct {
						ID     any            `json:"id"`
						Method string         `json:"method"`
						Params map[string]any `json:"params"`
					}
					if json.Unmarshal(sc.Bytes(), &req) != nil {
						continue
					}
					var res any = map[string]any{"ok": true}
					switch req.Method {
					case "workspace.create":
						mock.mu.Lock()
						mock.wsCreates++
						n := mock.wsCreates
						block := mock.blockCreate
						started := mock.createStarted
						mock.mu.Unlock()
						if started != nil {
							mock.createOnce.Do(func() { close(started) })
						}
						if block != nil {
							<-block
						}
						wsID := fmt.Sprintf("w-res-%d", n)
						res = map[string]any{
							"workspace": map[string]any{"workspace_id": wsID},
							"root_pane": map[string]any{"pane_id": wsID + ":p1"},
						}
					case "workspace.close":
						wsID, _ := req.Params["workspace_id"].(string)
						mock.mu.Lock()
						mock.wsCloses++
						cb := mock.onWorkspaceClose
						mock.mu.Unlock()
						if cb != nil {
							cb(wsID)
						}
					case "agent.prompt", "pane.send_input", "pane.send_text":
						text, _ := req.Params["text"].(string)
						mock.mu.Lock()
						mock.deliveredTexts = append(mock.deliveredTexts, text)
						mock.mu.Unlock()
					case "agent.get":
						target, _ := req.Params["target"].(string)
						mock.mu.Lock()
						cb := mock.onAgentGet
						st := firstNonEmpty(mock.agentStatus, "idle")
						mock.mu.Unlock()
						if cb != nil {
							cb(target)
						}
						res = map[string]any{"agent": map[string]any{
							"pane_id":      target,
							"agent":        "mocktui",
							"agent_status": st,
						}}
					case "pane.read":
						res = map[string]any{"read": map[string]any{"text": "❯ \n"}}
					}
					resp, _ := json.Marshal(map[string]any{"id": req.ID, "ok": true, "result": res})
					_, _ = conn.Write(append(resp, '\n'))
				}
			}(c)
		}
	}()
	srv.herdr = newHerdr(sock, "hub", srv.home)
	return srv, sp
}

func postSuperSendJSON(srv *Server, payload map[string]any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/super/send", bytes.NewReader(b))
	rec := httptest.NewRecorder()
	srv.superSend(rec, req)
	return rec
}

func TestSuperSendConcurrentBurstOnHibernatedWorkerAbsorbsWithout409(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{
		blockCreate:   make(chan struct{}),
		createStarted: make(chan struct{}),
	}
	srv, sp := newSendRaceTestEnv(t, mock)

	now := time.Now()
	sp.mu.Lock()
	wk := &Worker{
		Name: "wk-burst", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-burst-1", Status: workerStatusDone, Ended: true, EndedAt: now.Add(-time.Minute),
		CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.installWorkerGenerationLocked(wk)
	wk.Ended = true
	wk.EndedAt = now.Add(-time.Minute)
	wk.Status = workerStatusDone
	sp.mu.Unlock()

	const total = 8
	var wg sync.WaitGroup
	codes := make([]int, total)
	bodies := make([]string, total)

	// Start caller 0 first so workspace.create holds the resume open while callers 1..7 pile in.
	wg.Add(1)
	go func() {
		defer wg.Done()
		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-burst", "text": "burst-msg-0"})
		codes[0], bodies[0] = rec.Code, rec.Body.String()
	}()

	select {
	case <-mock.createStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first auto-resume to reach workspace.create")
	}

	// Launch concurrent callers while the first resume is mid-flight.
	for i := 1; i < total; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := postSuperSendJSON(srv, map[string]any{
				"to":   "wk-burst",
				"text": fmt.Sprintf("burst-msg-%d", i),
			})
			codes[i], bodies[i] = rec.Code, rec.Body.String()
		}()
	}

	// Verify routeQueuedTriggersLocked does NOT discard queued follow-ups while spawning/resuming.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sp.mu.Lock()
		queued := sp.countQueuedWorkerTriggersLocked("wk-burst")
		sp.mu.Unlock()
		if queued == total-1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	sp.mu.Lock()
	plan := tickPlan{}
	sp.routeQueuedTriggersLocked(&plan)
	queuedBeforeRelease := sp.countQueuedWorkerTriggersLocked("wk-burst")
	deliveredBeforeReady := len(plan.deliveries["wk-burst"])
	sp.mu.Unlock()
	if queuedBeforeRelease != total-1 {
		t.Fatalf("queued triggers while spawning = %d, want %d", queuedBeforeRelease, total-1)
	}
	if deliveredBeforeReady != 0 {
		t.Fatalf("must not dispatch queued follow-ups while spawn is still in progress, got %d", deliveredBeforeReady)
	}

	close(mock.blockCreate)
	wg.Wait()

	resumedCount := 0
	for i := 0; i < total; i++ {
		if codes[i] != http.StatusAccepted {
			t.Fatalf("caller %d got HTTP %d (want 202): %s", i, codes[i], bodies[i])
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(bodies[i]), &out); err != nil {
			t.Fatalf("caller %d invalid JSON: %v", i, err)
		}
		if out["resumed"] == true {
			resumedCount++
		}
	}
	if resumedCount != 1 {
		t.Fatalf("expected exactly 1 resumed caller, got %d", resumedCount)
	}

	mock.mu.Lock()
	creates := mock.wsCreates
	mock.mu.Unlock()
	if creates != 1 {
		t.Fatalf("expected exactly 1 workspace.create, got %d", creates)
	}

	// Route queued triggers now that spawn has finished and verify brief + all follow-ups are preserved
	// and ordered with the initial resume brief first.
	sp.mu.Lock()
	readyPlan := tickPlan{}
	sp.routeQueuedTriggersLocked(&readyPlan)
	list := append([]*Trigger(nil), readyPlan.deliveries["wk-burst"]...)
	sp.mu.Unlock()
	if len(list) != total {
		t.Fatalf("expected %d deliverable triggers (1 brief + %d follow-ups), got %d", total, total-1, len(list))
	}

	// Verify deliverToSnapshot sorts the resume brief ahead of follow-up triggers even though
	// follow-ups were ingested earlier while workspace.create was blocked.
	sp.mu.Lock()
	cur := sp.st.Workers["wk-burst"]
	ref := sp.workerRefLocked(cur)
	sp.mu.Unlock()
	live := &liveAgent{Name: "wk-burst", Pane: ref.paneID, Kind: "mocktui", Status: "idle", Ready: true}
	sp.deliverToSnapshot(context.Background(), "wk-burst", list, live, false, ref)

	sp.mu.Lock()
	for _, tr := range list {
		if tr.Status != "delivered" {
			t.Fatalf("trigger %s not delivered: status=%s text=%q", tr.ID, tr.Status, tr.Text)
		}
	}
	sp.mu.Unlock()

	mock.mu.Lock()
	var deliveredPrompt string
	for _, txt := range mock.deliveredTexts {
		if strings.Contains(txt, "burst-msg-0") {
			deliveredPrompt = txt
		}
	}
	mock.mu.Unlock()
	if deliveredPrompt == "" {
		t.Fatal("expected delivered prompt containing burst-msg-0")
	}
	idx0 := strings.Index(deliveredPrompt, "burst-msg-0")
	for i := 1; i < total; i++ {
		needle := fmt.Sprintf("burst-msg-%d", i)
		idx := strings.Index(deliveredPrompt, needle)
		if idx < 0 {
			t.Fatalf("delivered prompt missing %q:\n%s", needle, deliveredPrompt)
		}
		if idx < idx0 {
			t.Fatalf("expected initial resume brief (burst-msg-0 at %d) before follow-up %s (at %d)", idx0, needle, idx)
		}
	}
}

func TestSuperSendDuringPhase2HibernationTriggersAutoResumeWithoutDrop(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{}
	srv, sp := newSendRaceTestEnv(t, mock)

	now := time.Now()
	sp.mu.Lock()
	wk := &Worker{
		Name: "wk-phase2", Kind: "mocktui", Cwd: sp.dir, Thread: "chat:team",
		PaneID: "w-old:p1", WorkspaceID: "w-old", Session: "sess-phase2",
		Status: workerStatusDone, ReportAt: now.Add(-2 * time.Minute),
		OneShot: true, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.installWorkerGenerationLocked(wk)
	if !sp.beginWorkerHibernationLocked(wk, "sess-phase2", false) {
		sp.mu.Unlock()
		t.Fatal("beginWorkerHibernationLocked failed")
	}
	ref := sp.workerRefLocked(wk)
	sp.mu.Unlock()

	// Two sends arrive while Phase 2 workspace.close is already in flight (wk.Hibernating == true).
	rec1 := postSuperSendJSON(srv, map[string]any{"to": "wk-phase2", "text": "phase2-msg-1"})
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("send #1 while hibernating = %d %s, want 202", rec1.Code, rec1.Body.String())
	}
	rec2 := postSuperSendJSON(srv, map[string]any{"to": "wk-phase2", "text": "phase2-msg-2", "if_busy": "queue"})
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("send #2 while hibernating = %d %s, want 202", rec2.Code, rec2.Body.String())
	}

	var resp1, resp2 map[string]any
	_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp2)
	id1, _ := resp1["trigger"].(string)
	id2, _ := resp2["trigger"].(string)
	if id1 == "" || id2 == "" {
		t.Fatalf("expected trigger IDs from queued sends, got %q %q", id1, id2)
	}

	// Phase 2 hibernation finishes: must NOT drop queued triggers and must auto-resume cleanly.
	if !sp.finalizeHibernatedWorker(ref, "oneshot 自动休眠", false, now) {
		t.Fatal("finalizeHibernatedWorker returned false")
	}

	// Wait for the background auto-resume to install and start the new worker generation.
	sp.workerSendResumeWG.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sp.mu.Lock()
		cur := sp.st.Workers["wk-phase2"]
		ready := cur != nil && !cur.Ended && !cur.Hibernating && cur.Status == workerStatusIdle &&
			cur.PaneID != "" && !sp.isWorkerSpawningLocked(cur) && !sp.workerSendResuming["wk-phase2"]
		sp.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	sp.mu.Lock()
	cur := sp.st.Workers["wk-phase2"]
	if cur == nil || cur.Ended || cur.Hibernating || cur.Status != workerStatusIdle || cur.Session != "sess-phase2" || !cur.OneShot {
		sp.mu.Unlock()
		t.Fatalf("expected resumed active worker with preserved session/oneshot, got %+v", cur)
	}
	plan := tickPlan{}
	sp.routeQueuedTriggersLocked(&plan)
	list := plan.deliveries["wk-phase2"]
	sp.mu.Unlock()

	// Exactly the two queued triggers — no duplicate brief trigger injected!
	if len(list) != 2 {
		t.Fatalf("expected exactly 2 queued triggers (no duplicate brief), got %d: %+v", len(list), list)
	}
	if list[0].ID != id1 || list[1].ID != id2 {
		t.Fatalf("trigger order/IDs mismatch: got [%s, %s], want [%s, %s]", list[0].ID, list[1].ID, id1, id2)
	}
	if list[0].Status != "queued" || list[1].Status != "queued" {
		t.Fatalf("triggers unexpectedly mutated/discarded: %s, %s", list[0].Status, list[1].Status)
	}
}

func TestSuperSendDuringAgentGetProbeTransitionsAbsorbsHibernationAndPreservesGuards(t *testing.T) {
	t.Parallel()

	t.Run("online to hibernating during probe absorbs into queue", func(t *testing.T) {
		t.Parallel()
		var mock *sendRaceMockHerdr
		var sp *Super
		var switched atomic.Bool
		mock = &sendRaceMockHerdr{
			onAgentGet: func(target string) {
				if switched.CompareAndSwap(false, true) {
					sp.mu.Lock()
					w := sp.st.Workers["wk-p1"]
					_ = sp.beginWorkerHibernationLocked(w, "sess-p1", false)
					sp.mu.Unlock()
				}
			},
		}
		srv, s := newSendRaceTestEnv(t, mock)
		sp = s
		now := time.Now()
		sp.mu.Lock()
		w := &Worker{
			Name: "wk-p1", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-live:p1", WorkspaceID: "w-live", Session: "",
			Status: workerStatusIdle, CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(w)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-p1", "text": "catch phase1"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("online->hibernating during probe = %d %s, want 202", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["worker_status"] != "hibernating" || out["status"] != "queued" {
			t.Fatalf("unexpected response: %+v", out)
		}
		sp.mu.Lock()
		queued := sp.countQueuedWorkerTriggersLocked("wk-p1")
		act := sp.gc.activity["wk-p1"]
		sp.mu.Unlock()
		if queued != 1 || act.IsZero() {
			t.Fatalf("expected 1 queued trigger and recorded activity, got queued=%d act=%v", queued, act)
		}
	})

	t.Run("online to completed hibernation during probe auto-resumes", func(t *testing.T) {
		t.Parallel()
		var sp *Super
		var switched atomic.Bool
		mock := &sendRaceMockHerdr{
			onAgentGet: func(target string) {
				if switched.CompareAndSwap(false, true) {
					sp.mu.Lock()
					w := sp.st.Workers["wk-p2"]
					_ = sp.beginWorkerHibernationLocked(w, "sess-p2", false)
					ref := sp.workerRefLocked(w)
					_ = sp.completeWorkerHibernationLocked(ref, false, time.Now(), time.Now())
					sp.mu.Unlock()
				}
			},
		}
		srv, s := newSendRaceTestEnv(t, mock)
		sp = s
		now := time.Now()
		sp.mu.Lock()
		w := &Worker{
			Name: "wk-p2", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-live:p2", WorkspaceID: "w-live", Session: "sess-p2",
			Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(w)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-p2", "text": "catch completed hibernation"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("online->hibernated during probe = %d %s, want 202", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["resumed"] != true || out["status"] != "resumed" || out["session"] != "sess-p2" {
			t.Fatalf("unexpected auto-resume response: %+v", out)
		}
	})

	t.Run("online to same-session resumed new generation during probe queues onto new worker", func(t *testing.T) {
		t.Parallel()
		var sp *Super
		var switched atomic.Bool
		mock := &sendRaceMockHerdr{
			onAgentGet: func(target string) {
				if switched.CompareAndSwap(false, true) {
					sp.mu.Lock()
					next := &Worker{
						Name: "wk-p3", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
						PaneID: "w-new:p1", WorkspaceID: "w-new", Session: "sess-p3",
						Status: workerStatusStarting, CreatedAt: time.Now(),
					}
					sp.installWorkerGenerationLocked(next)
					sp.mu.Unlock()
				}
			},
		}
		srv, s := newSendRaceTestEnv(t, mock)
		sp = s
		now := time.Now()
		sp.mu.Lock()
		w := &Worker{
			Name: "wk-p3", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-old:p3", WorkspaceID: "w-old", Session: "sess-p3",
			Status: workerStatusIdle, CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(w)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-p3", "text": "follow up on resumed gen"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("online->same-session respawn during probe = %d %s, want 202", rec.Code, rec.Body.String())
		}
		sp.mu.Lock()
		queued := sp.countQueuedWorkerTriggersLocked("wk-p3")
		sp.mu.Unlock()
		if queued != 1 {
			t.Fatalf("expected 1 queued trigger on resumed generation, got %d", queued)
		}
	})

	t.Run("online to explicit Stopped or Failed during probe is rejected and never auto-resumed", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			mutate func(sp *Super, w *Worker)
		}{
			{
				name: "explicit_stopped",
				mutate: func(sp *Super, w *Worker) {
					w.Stopped = true
					w.Ended = true
					w.EndedAt = time.Now()
					w.Status = workerStatusGone
					w.PaneID = ""
					w.WorkspaceID = ""
				},
			},
			{
				name: "failed",
				mutate: func(sp *Super, w *Worker) {
					w.Ended = true
					w.EndedAt = time.Now()
					w.Status = workerStatusFailed
					w.PaneID = ""
					w.WorkspaceID = ""
				},
			},
		} {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var sp *Super
				var switched atomic.Bool
				mock := &sendRaceMockHerdr{
					onAgentGet: func(target string) {
						if switched.CompareAndSwap(false, true) {
							sp.mu.Lock()
							tc.mutate(sp, sp.st.Workers["wk-guard"])
							sp.mu.Unlock()
						}
					},
				}
				srv, s := newSendRaceTestEnv(t, mock)
				sp = s
				now := time.Now()
				sp.mu.Lock()
				w := &Worker{
					Name: "wk-guard", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
					PaneID: "w-g:p1", WorkspaceID: "w-g", Session: "sess-guard",
					Status: workerStatusIdle, CreatedAt: now.Add(-5 * time.Minute),
				}
				sp.installWorkerGenerationLocked(w)
				sp.mu.Unlock()

				rec := postSuperSendJSON(srv, map[string]any{"to": "wk-guard", "text": "must not resume"})
				if rec.Code != http.StatusConflict {
					t.Fatalf("mid-probe %s = %d %s, want 409", tc.name, rec.Code, rec.Body.String())
				}
				mock.mu.Lock()
				creates := mock.wsCreates
				mock.mu.Unlock()
				if creates != 0 {
					t.Fatalf("mid-probe %s must never spawn/resume workspace, got creates=%d", tc.name, creates)
				}
			})
		}
	})
}

func TestSuperSendExplicitStoppedAndFailedGuards(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{}
	srv, sp := newSendRaceTestEnv(t, mock)

	now := time.Now()
	sp.mu.Lock()
	sp.st.Workers["wk-stopped"] = &Worker{
		Name: "wk-stopped", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-stop", Status: workerStatusGone, Ended: true, Stopped: true,
		EndedAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.st.Workers["wk-failed"] = &Worker{
		Name: "wk-failed", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-fail", Status: workerStatusFailed, Ended: true,
		EndedAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.st.Workers["wk-error"] = &Worker{
		Name: "wk-error", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-err", Status: workerStatusError, Ended: true,
		EndedAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.mu.Unlock()

	for _, name := range []string{"wk-stopped", "wk-failed", "wk-error"} {
		rec := postSuperSendJSON(srv, map[string]any{"to": name, "text": "should be rejected"})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("send to %s = %d %s, want 404", name, rec.Code, rec.Body.String())
		}
	}

	// Even if workerSendResuming was somehow set, an explicitly Stopped worker must still reject.
	sp.mu.Lock()
	sp.workerSendResuming = map[string]bool{"wk-stopped": true}
	sp.mu.Unlock()
	if rec := postSuperSendJSON(srv, map[string]any{"to": "wk-stopped", "text": "still rejected"}); rec.Code != http.StatusNotFound {
		t.Fatalf("send to stopped worker with stale resuming flag = %d %s, want 404", rec.Code, rec.Body.String())
	}

	mock.mu.Lock()
	creates := mock.wsCreates
	mock.mu.Unlock()
	if creates != 0 {
		t.Fatalf("stopped/failed/error guards must never resume, got wsCreates=%d", creates)
	}
}

func TestSuperSendAcrossPhase2HibernationAndInFlightPendingResume(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{
		blockCreate:   make(chan struct{}),
		createStarted: make(chan struct{}),
	}
	srv, sp := newSendRaceTestEnv(t, mock)

	now := time.Now()
	sp.mu.Lock()
	wk := &Worker{
		Name: "wk-chain", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		PaneID: "w-old:p1", WorkspaceID: "w-old", Session: "sess-chain",
		Status: workerStatusIdle, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.installWorkerGenerationLocked(wk)
	if !sp.beginWorkerHibernationLocked(wk, "sess-chain", false) {
		sp.mu.Unlock()
		t.Fatal("beginWorkerHibernationLocked failed")
	}
	ref := sp.workerRefLocked(wk)
	sp.mu.Unlock()

	// Message 1 arrives while worker is Hibernating (Phase 2).
	rec1 := postSuperSendJSON(srv, map[string]any{"to": "wk-chain", "text": "chain-msg-1"})
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("msg 1 while hibernating = %d %s, want 202", rec1.Code, rec1.Body.String())
	}

	// Hibernation finishes -> triggers async auto-resume which blocks on workspace.create.
	if !sp.finalizeHibernatedWorker(ref, "长时间闲置", false, now) {
		t.Fatal("finalizeHibernatedWorker returned false")
	}
	select {
	case <-mock.createStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for post-hibernation auto-resume to reach workspace.create")
	}

	// Message 2 arrives while the post-hibernation auto-resume is starting (no 409!).
	rec2 := postSuperSendJSON(srv, map[string]any{"to": "wk-chain", "text": "chain-msg-2"})
	if rec2.Code != http.StatusAccepted {
		t.Fatalf("msg 2 while post-hibernation resuming = %d %s, want 202", rec2.Code, rec2.Body.String())
	}

	// Verify unreported hibernation alert was suppressed because pending sends immediately resumed it.
	sp.mu.Lock()
	for _, tr := range sp.st.Triggers {
		if tr != nil && tr.Meta[triggerMetaKind] == workerTriggerHibernated {
			sp.mu.Unlock()
			t.Fatalf("unexpected unreported hibernation alert when immediately auto-resuming: %+v", tr)
		}
	}
	sp.mu.Unlock()

	close(mock.blockCreate)
	sp.workerSendResumeWG.Wait()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sp.mu.Lock()
		cur := sp.st.Workers["wk-chain"]
		ready := cur != nil && !cur.Ended && !cur.Hibernating && cur.Status == workerStatusIdle &&
			cur.PaneID != "" && !sp.isWorkerSpawningLocked(cur) && !sp.workerSendResuming["wk-chain"]
		sp.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	sp.mu.Lock()
	cur := sp.st.Workers["wk-chain"]
	plan := tickPlan{}
	sp.routeQueuedTriggersLocked(&plan)
	list := append([]*Trigger(nil), plan.deliveries["wk-chain"]...)
	ref2 := sp.workerRefLocked(cur)
	sp.mu.Unlock()

	if len(list) != 2 {
		t.Fatalf("expected 2 queued triggers after chained hibernation->resume, got %d", len(list))
	}
	live := &liveAgent{Name: "wk-chain", Pane: ref2.paneID, Kind: "mocktui", Status: "idle", Ready: true}
	sp.deliverToSnapshot(context.Background(), "wk-chain", list, live, false, ref2)

	mock.mu.Lock()
	var delivered string
	for _, txt := range mock.deliveredTexts {
		if strings.Contains(txt, "chain-msg-1") {
			delivered = txt
		}
	}
	creates := mock.wsCreates
	mock.mu.Unlock()
	if creates != 1 {
		t.Fatalf("expected exactly 1 workspace.create, got %d", creates)
	}
	idx1 := strings.Index(delivered, "chain-msg-1")
	idx2 := strings.Index(delivered, "chain-msg-2")
	if idx1 < 0 || idx2 < 0 || idx1 >= idx2 {
		t.Fatalf("expected chain-msg-1 before chain-msg-2 in delivered prompt, got:\n%s", delivered)
	}
}
