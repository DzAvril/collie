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
	sendKeysCount    int
	deliveredTexts   []string
	blockCreate      chan struct{}
	createStarted    chan struct{}
	createOnce       sync.Once
	createErr        *HerdrError
	onAgentGet       func(target string)
	onSendKeys       func(paneID string)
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
		sp.stopWorkerSendResumes()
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
						createErr := mock.createErr
						mock.mu.Unlock()
						if started != nil {
							mock.createOnce.Do(func() { close(started) })
						}
						if block != nil {
							<-block
						}
						if createErr != nil {
							resp, _ := json.Marshal(map[string]any{"id": req.ID, "ok": false, "error": createErr})
							_, _ = conn.Write(append(resp, '\n'))
							continue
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
					case "pane.send_keys":
						paneID, _ := req.Params["pane_id"].(string)
						mock.mu.Lock()
						mock.sendKeysCount++
						cb := mock.onSendKeys
						mock.mu.Unlock()
						if cb != nil {
							cb(paneID)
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
	// Immediate auto-resume must skip archiveWorkerSession so remote ExcludeSessions / txKind aren't polluted.
	if ended := srv.findEndedByName("wk-phase2"); ended != nil {
		t.Fatalf("immediate post-hibernation auto-resume must not archive session, got %+v", ended)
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

func TestSuperSendBarrierConcurrentBurstExercisesWorkerSendResumingPath(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{}
	srv, sp := newSendRaceTestEnv(t, mock)

	resumeEntered := make(chan struct{})
	releaseResume := make(chan struct{})
	var enterOnce sync.Once
	sp.mu.Lock()
	sp.workerSendResumeHook = func(name string) {
		if name == "wk-barrier" {
			enterOnce.Do(func() { close(resumeEntered) })
			<-releaseResume
		}
	}
	now := time.Now()
	wk := &Worker{
		Name: "wk-barrier", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-barrier-1", Status: workerStatusDone, Ended: true, EndedAt: now.Add(-time.Minute),
		CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.installWorkerGenerationLocked(wk)
	wk.Ended = true
	wk.EndedAt = now.Add(-time.Minute)
	wk.Status = workerStatusDone
	sp.mu.Unlock()

	var caller0Rec *httptest.ResponseRecorder
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		caller0Rec = postSuperSendJSON(srv, map[string]any{"to": "wk-barrier", "text": "barrier-msg-0"})
	}()

	select {
	case <-resumeEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for caller 0 to hold workerSendResuming")
	}

	// Verify worker is still Ended and workerSendResuming is genuinely held.
	sp.mu.Lock()
	stillEnded := sp.st.Workers["wk-barrier"].Ended
	stillResuming := sp.workerSendResuming["wk-barrier"]
	sp.mu.Unlock()
	if !stillEnded || !stillResuming {
		t.Fatalf("expected worker ended=%v resuming=%v while barrier held", stillEnded, stillResuming)
	}

	// if_busy=fail must reject with 409 worker_status=resuming without queueing.
	failRec := postSuperSendJSON(srv, map[string]any{"to": "wk-barrier", "text": "should-fail", "if_busy": "fail"})
	if failRec.Code != http.StatusConflict || !strings.Contains(failRec.Body.String(), `"worker_status":"resuming"`) {
		t.Fatalf("if_busy=fail while resuming = %d %s, want 409 resuming", failRec.Code, failRec.Body.String())
	}

	// Concurrent burst of 6 callers must all hit the workerSendResuming absorption path (202 worker_status=resuming).
	const followUps = 6
	recs := make([]*httptest.ResponseRecorder, followUps)
	var burstWG sync.WaitGroup
	for i := 0; i < followUps; i++ {
		i := i
		burstWG.Add(1)
		go func() {
			defer burstWG.Done()
			recs[i] = postSuperSendJSON(srv, map[string]any{
				"to":   "wk-barrier",
				"text": fmt.Sprintf("barrier-msg-%d", i+1),
			})
		}()
	}
	burstWG.Wait()

	for i, rec := range recs {
		if rec.Code != http.StatusAccepted {
			t.Fatalf("follow-up %d got HTTP %d (want 202): %s", i+1, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("follow-up %d decode: %v", i+1, err)
		}
		if out["worker_status"] != "resuming" || out["status"] != "queued" {
			t.Fatalf("follow-up %d did not hit workerSendResuming path: %+v", i+1, out)
		}
	}

	// A tick running while workerSendResuming is held must NOT discard absorbed triggers.
	sp.mu.Lock()
	midPlan := tickPlan{}
	sp.routeQueuedTriggersLocked(&midPlan)
	queuedDuringResume := sp.countQueuedWorkerTriggersLocked("wk-barrier")
	sp.mu.Unlock()
	if queuedDuringResume != followUps || len(midPlan.deliveries["wk-barrier"]) != 0 {
		t.Fatalf("during workerSendResuming: queued=%d deliveries=%d, want %d and 0", queuedDuringResume, len(midPlan.deliveries["wk-barrier"]), followUps)
	}

	close(releaseResume)
	wg.Wait()

	if caller0Rec.Code != http.StatusAccepted || !strings.Contains(caller0Rec.Body.String(), `"resumed":true`) {
		t.Fatalf("caller 0 = %d %s, want 202 resumed=true", caller0Rec.Code, caller0Rec.Body.String())
	}

	sp.mu.Lock()
	readyPlan := tickPlan{}
	sp.routeQueuedTriggersLocked(&readyPlan)
	list := append([]*Trigger(nil), readyPlan.deliveries["wk-barrier"]...)
	cur := sp.st.Workers["wk-barrier"]
	ref := sp.workerRefLocked(cur)
	sp.mu.Unlock()
	if len(list) != followUps+1 {
		t.Fatalf("expected %d deliverable triggers (1 brief + %d absorbed), got %d", followUps+1, followUps, len(list))
	}

	live := &liveAgent{Name: "wk-barrier", Pane: ref.paneID, Kind: "mocktui", Status: "idle", Ready: true}
	sp.deliverToSnapshot(context.Background(), "wk-barrier", list, live, false, ref)

	mock.mu.Lock()
	creates := mock.wsCreates
	var delivered string
	for _, txt := range mock.deliveredTexts {
		if strings.Contains(txt, "barrier-msg-0") {
			delivered = txt
		}
	}
	mock.mu.Unlock()
	if creates != 1 {
		t.Fatalf("expected 1 workspace.create, got %d", creates)
	}
	idx0 := strings.Index(delivered, "barrier-msg-0")
	if idx0 < 0 {
		t.Fatalf("delivered prompt missing barrier-msg-0:\n%s", delivered)
	}
	for i := 1; i <= followUps; i++ {
		needle := fmt.Sprintf("barrier-msg-%d", i)
		if idx := strings.Index(delivered, needle); idx < 0 || idx < idx0 {
			t.Fatalf("expected %s after barrier-msg-0 (idx0=%d, idx=%d):\n%s", needle, idx0, idx, delivered)
		}
	}
}

func TestSuperSendSyncResumeFailureNotifiesRouterAndArchivesOnPendingPath(t *testing.T) {
	t.Parallel()

	t.Run("phase2 pending auto-resume sync failure emits start_failed and archives session", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)

		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-syncfail", Kind: "mocktui", Machine: "disconnected-node", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-old:p1", WorkspaceID: "w-old", Session: "sess-syncfail",
			Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		if !sp.beginWorkerHibernationLocked(wk, "sess-syncfail", false) {
			sp.mu.Unlock()
			t.Fatal("beginWorkerHibernationLocked failed")
		}
		ref := sp.workerRefLocked(wk)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-syncfail", "text": "must surface failure"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("send while hibernating = %d %s, want 202", rec.Code, rec.Body.String())
		}

		if !sp.finalizeHibernatedWorker(ref, "长时间闲置", false, now) {
			t.Fatal("finalizeHibernatedWorker returned false")
		}
		sp.workerSendResumeWG.Wait()

		sp.mu.Lock()
		var failureTrig *Trigger
		for _, tr := range sp.st.Triggers {
			if tr != nil && tr.Source == "worker" && tr.From == "wk-syncfail" && tr.Meta[triggerMetaKind] == workerTriggerStartFailure {
				failureTrig = tr
				break
			}
		}
		stillResuming := sp.workerSendResuming["wk-syncfail"]
		sp.mu.Unlock()
		if stillResuming {
			t.Fatal("workerSendResuming must be cleared after sync resume failure")
		}
		if failureTrig == nil || !strings.Contains(failureTrig.Text, "1 queued send") {
			t.Fatalf("expected workerTriggerStartFailure for queued send, got %+v", failureTrig)
		}
		// Fallback archive must preserve the session when immediate resume fails.
		ended := srv.findEndedByName("wk-syncfail")
		if ended == nil || ended.Session != "sess-syncfail" || ended.Reason != "hibernated" {
			t.Fatalf("expected archived hibernated session on resume failure, got %+v", ended)
		}
	})

	t.Run("superSendResumeHibernated sync failure with absorbed concurrent send emits start_failed", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)

		resumeEntered := make(chan struct{})
		releaseResume := make(chan struct{})
		var enterOnce sync.Once
		sp.mu.Lock()
		sp.workerSendResumeHook = func(name string) {
			if name == "wk-conc-fail" {
				enterOnce.Do(func() { close(resumeEntered) })
				<-releaseResume
			}
		}
		now := time.Now()
		wk := &Worker{
			Name: "wk-conc-fail", Kind: "mocktui", Machine: "disconnected-node", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-conc-fail", Status: workerStatusDone, Ended: true, EndedAt: now.Add(-time.Minute),
			CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		wk.Ended = true
		wk.EndedAt = now.Add(-time.Minute)
		wk.Status = workerStatusDone
		sp.mu.Unlock()

		var rec1 *httptest.ResponseRecorder
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec1 = postSuperSendJSON(srv, map[string]any{"to": "wk-conc-fail", "text": "caller-1"})
		}()

		select {
		case <-resumeEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for workerSendResumeHook")
		}

		// Caller 2 gets 202 absorbed while Caller 1 is about to fail synchronously.
		rec2 := postSuperSendJSON(srv, map[string]any{"to": "wk-conc-fail", "text": "caller-2-absorbed"})
		if rec2.Code != http.StatusAccepted || !strings.Contains(rec2.Body.String(), `"worker_status":"resuming"`) {
			t.Fatalf("caller 2 = %d %s, want 202 resuming", rec2.Code, rec2.Body.String())
		}

		close(releaseResume)
		wg.Wait()

		if rec1.Code != http.StatusBadRequest {
			t.Fatalf("caller 1 = %d %s, want 400", rec1.Code, rec1.Body.String())
		}

		sp.mu.Lock()
		var failureTrig *Trigger
		for _, tr := range sp.st.Triggers {
			if tr != nil && tr.Source == "worker" && tr.From == "wk-conc-fail" && tr.Meta[triggerMetaKind] == workerTriggerStartFailure {
				failureTrig = tr
				break
			}
		}
		sp.mu.Unlock()
		if failureTrig == nil || !strings.Contains(failureTrig.Text, "1 queued send") {
			t.Fatalf("expected workerTriggerStartFailure for absorbed 202 send, got %+v", failureTrig)
		}
	})
}

func TestSuperSendProbeTransitionFencingAndInterruptConsistency(t *testing.T) {
	t.Parallel()

	t.Run("same-generation stopEpoch rollback and pane rebind are rejected with 409", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			mutate func(w *Worker)
		}{
			{
				name: "stopEpoch_changed_after_rollback",
				mutate: func(w *Worker) {
					w.stopEpoch++
				},
			},
			{
				name: "pane_rebound_same_generation",
				mutate: func(w *Worker) {
					w.PaneID = "w-rebound:p2"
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
							tc.mutate(sp.st.Workers["wk-fence"])
							sp.mu.Unlock()
						}
					},
				}
				srv, s := newSendRaceTestEnv(t, mock)
				sp = s
				now := time.Now()
				sp.mu.Lock()
				w := &Worker{
					Name: "wk-fence", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
					PaneID: "w-orig:p1", WorkspaceID: "w-orig", Session: "sess-fence",
					Status: workerStatusIdle, CreatedAt: now.Add(-5 * time.Minute),
				}
				sp.installWorkerGenerationLocked(w)
				sp.mu.Unlock()

				rec := postSuperSendJSON(srv, map[string]any{"to": "wk-fence", "text": "must respect fencing"})
				if rec.Code != http.StatusConflict {
					t.Fatalf("%s = %d %s, want 409", tc.name, rec.Code, rec.Body.String())
				}
				sp.mu.Lock()
				queued := sp.countQueuedWorkerTriggersLocked("wk-fence")
				sp.mu.Unlock()
				if queued != 0 {
					t.Fatalf("%s must not queue message, got queued=%d", tc.name, queued)
				}
			})
		}
	})

	t.Run("interrupt fallback recomputes worker_status/busy/busy_for_sec and skips direct deliver", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			mutate     func(sp *Super, w *Worker)
			wantStatus string
			wantBusy   bool
		}{
			{
				name: "working_to_hibernating",
				mutate: func(sp *Super, w *Worker) {
					w.Status = workerStatusIdle
					_ = sp.beginWorkerHibernationLocked(w, "sess-int-hib", false)
				},
				wantStatus: "hibernating",
				wantBusy:   false,
			},
			{
				name: "working_to_newer_resumed_generation",
				mutate: func(sp *Super, w *Worker) {
					next := &Worker{
						Name: w.Name, Kind: w.Kind, Cwd: w.Cwd, Thread: w.Thread,
						PaneID: "w-new:p1", WorkspaceID: "w-new", Session: w.Session,
						Status: workerStatusStarting, CreatedAt: time.Now(),
					}
					sp.installWorkerGenerationLocked(next)
				},
				wantStatus: workerStatusStarting,
				wantBusy:   true,
			},
		} {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				var sp *Super
				var switched atomic.Bool
				mock := &sendRaceMockHerdr{
					agentStatus: "working",
					onSendKeys: func(paneID string) {
						if switched.CompareAndSwap(false, true) {
							sp.mu.Lock()
							tc.mutate(sp, sp.st.Workers["wk-int-race"])
							sp.mu.Unlock()
						}
					},
				}
				srv, s := newSendRaceTestEnv(t, mock)
				sp = s
				sp.workerInterruptPollBudget = 60 * time.Millisecond
				now := time.Now()
				sp.mu.Lock()
				w := &Worker{
					Name: "wk-int-race", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
					PaneID: "w-int:p1", WorkspaceID: "w-int", Session: "sess-int-hib",
					Status: workerStatusWorking, CreatedAt: now.Add(-5 * time.Minute),
				}
				sp.installWorkerGenerationLocked(w)
				sp.workerTurnAt["wk-int-race"] = now.Add(-45 * time.Second)
				sp.mu.Unlock()

				rec := postSuperSendJSON(srv, map[string]any{"to": "wk-int-race", "text": "interrupt pivot", "interrupt": true})
				if rec.Code != http.StatusAccepted {
					t.Fatalf("%s = %d %s, want 202", tc.name, rec.Code, rec.Body.String())
				}
				var out map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if out["status"] != "queued" || out["worker_status"] != tc.wantStatus || out["busy"] != tc.wantBusy {
					t.Fatalf("%s unexpected response: %+v (want status=queued worker_status=%s busy=%v)", tc.name, out, tc.wantStatus, tc.wantBusy)
				}
				if tc.wantStatus == "hibernating" && out["busy_for_sec"] != float64(0) {
					t.Fatalf("%s expected recomputed busy_for_sec=0, got %v", tc.name, out["busy_for_sec"])
				}
				mock.mu.Lock()
				delivered := len(mock.deliveredTexts)
				mock.mu.Unlock()
				if delivered != 0 {
					t.Fatalf("%s must not call direct deliverToSnapshot, got delivered=%d", tc.name, delivered)
				}
			})
		}
	})

	t.Run("interrupt while worker is still spawning skips Esc and direct deliverToSnapshot", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{agentStatus: "idle"}
		srv, sp := newSendRaceTestEnv(t, mock)

		now := time.Now()
		sp.mu.Lock()
		w := &Worker{
			Name: "wk-int-spawn", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-boot:p1", WorkspaceID: "w-boot", Session: "sess-boot",
			Status: workerStatusStarting, CreatedAt: now,
		}
		ref := sp.installWorkerGenerationLocked(w)
		sp.registerWorkerSpawnLocked(ref, func() {})
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-int-spawn", "text": "early interrupt send", "interrupt": true})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("interrupt while spawning = %d %s, want 202", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["status"] != "queued" || out["worker_status"] != workerStatusStarting {
			t.Fatalf("unexpected response: %+v", out)
		}
		mock.mu.Lock()
		keys := mock.sendKeysCount
		delivered := len(mock.deliveredTexts)
		mock.mu.Unlock()
		if keys != 0 || delivered != 0 {
			t.Fatalf("spawning worker must skip Esc and direct deliverToSnapshot, got sendKeys=%d delivered=%d", keys, delivered)
		}
	})
}

func TestDeliverToSnapshotFiltersStaleBriefsBeforeSortingAndSlicing(t *testing.T) {
	t.Parallel()
	mock := &sendRaceMockHerdr{}
	_, sp := newSendRaceTestEnv(t, mock)

	now := time.Now()
	sp.mu.Lock()
	wk := &Worker{
		Name: "wk-slice", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
		PaneID: "w-cur:p1", WorkspaceID: "w-cur", Session: "sess-slice",
		Status: workerStatusIdle, CreatedAt: now,
	}
	ref := sp.installWorkerGenerationLocked(wk)

	// Build maxDeliverBatchSize stale prior-generation briefs with earlier timestamps,
	// plus 1 current-generation brief (newest timestamp) and 2 valid follow-up triggers.
	list := make([]*Trigger, 0, maxDeliverBatchSize+3)
	for i := 0; i < maxDeliverBatchSize; i++ {
		tr := sp.ingestLocked("system", mainThread, routerName, fmt.Sprintf("stale-brief-%d", i), "", "wk-slice", "wk-slice", map[string]string{
			triggerMetaKind:     workerTriggerBrief,
			triggerMetaWorkerID: "w_stale_old",
		})
		tr.At = now.Add(-time.Duration(maxDeliverBatchSize-i) * time.Second)
		list = append(list, tr)
	}
	follow1 := sp.ingestLocked("router", mainThread, routerName, "valid-follow-1", "", "wk-slice", "")
	follow1.At = now.Add(1 * time.Second)
	follow2 := sp.ingestLocked("router", mainThread, routerName, "valid-follow-2", "", "wk-slice", "")
	follow2.At = now.Add(2 * time.Second)
	curBrief := sp.ingestLocked("system", mainThread, routerName, "current-gen-brief", "", "wk-slice", "wk-slice", workerTriggerMeta(wk, workerTriggerBrief, "current-gen-brief"))
	curBrief.At = now.Add(3 * time.Second)
	list = append(list, follow1, follow2, curBrief)
	sp.mu.Unlock()

	live := &liveAgent{Name: "wk-slice", Pane: ref.paneID, Kind: "mocktui", Status: "idle", Ready: true}
	sp.deliverToSnapshot(context.Background(), "wk-slice", list, live, false, ref)

	sp.mu.Lock()
	for _, tr := range []*Trigger{curBrief, follow1, follow2} {
		if tr.Status != "delivered" {
			sp.mu.Unlock()
			t.Fatalf("valid trigger %s (%q) was evicted or not delivered: status=%s", tr.ID, tr.Text, tr.Status)
		}
	}
	sp.mu.Unlock()

	mock.mu.Lock()
	var delivered string
	for _, txt := range mock.deliveredTexts {
		if strings.Contains(txt, "current-gen-brief") {
			delivered = txt
		}
	}
	mock.mu.Unlock()
	if strings.Contains(delivered, "stale-brief-") {
		t.Fatalf("stale prior-generation brief leaked into delivered prompt:\n%s", delivered)
	}
	iBrief := strings.Index(delivered, "current-gen-brief")
	iF1 := strings.Index(delivered, "valid-follow-1")
	iF2 := strings.Index(delivered, "valid-follow-2")
	if iBrief < 0 || iF1 < 0 || iF2 < 0 || !(iBrief < iF1 && iF1 < iF2) {
		t.Fatalf("expected brief < follow1 < follow2, got indices (%d, %d, %d):\n%s", iBrief, iF1, iF2, delivered)
	}
}

func TestStopWorkerSendResumesPreventsShutdownAddWaitRace(t *testing.T) {
	t.Parallel()

	t.Run("closed gate skips post-hibernation auto-resume and archives normally", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)

		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-shutdown-closed", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-sd:p1", WorkspaceID: "w-sd", Session: "sess-sd-closed",
			Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		if !sp.beginWorkerHibernationLocked(wk, "sess-sd-closed", false) {
			sp.mu.Unlock()
			t.Fatal("beginWorkerHibernationLocked failed")
		}
		ref := sp.workerRefLocked(wk)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-shutdown-closed", "text": "arrived before shutdown"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("send while hibernating = %d %s, want 202", rec.Code, rec.Body.String())
		}

		sp.stopWorkerSendResumes()

		if !sp.finalizeHibernatedWorker(ref, "长时间闲置", false, now) {
			t.Fatal("finalizeHibernatedWorker returned false during shutdown")
		}

		sp.mu.Lock()
		resuming := sp.workerSendResuming["wk-shutdown-closed"]
		cur := sp.st.Workers["wk-shutdown-closed"]
		ended := cur != nil && cur.Ended && !cur.Hibernating
		sp.mu.Unlock()
		if resuming {
			t.Fatal("workerSendResuming must not be set after stopWorkerSendResumes")
		}
		if !ended {
			t.Fatalf("expected hibernated worker to end cleanly, got %+v", cur)
		}
		mock.mu.Lock()
		creates := mock.wsCreates
		mock.mu.Unlock()
		if creates != 0 {
			t.Fatalf("must not launch new worker after stopWorkerSendResumes, got wsCreates=%d", creates)
		}
		endedRec := srv.findEndedByName("wk-shutdown-closed")
		if endedRec == nil || endedRec.Session != "sess-sd-closed" || endedRec.Reason != "hibernated" {
			t.Fatalf("expected normal hibernated archive during shutdown, got %+v", endedRec)
		}
		// Idempotent second call must return immediately.
		sp.stopWorkerSendResumes()
	})

	t.Run("stopWorkerSendResumes waits for in-flight resume while blocking concurrent second Add", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)

		firstEntered := make(chan struct{})
		releaseFirst := make(chan struct{})
		var enterOnce sync.Once
		now := time.Now()
		sp.mu.Lock()
		sp.workerSendResumeHook = func(name string) {
			if name == "wk-sd-inflight-1" {
				enterOnce.Do(func() { close(firstEntered) })
				<-releaseFirst
			}
		}
		mkHibernating := func(name, sess string) workerRef {
			wk := &Worker{
				Name: name, Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
				PaneID: "w-" + name + ":p1", WorkspaceID: "w-" + name, Session: sess,
				Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
			}
			sp.installWorkerGenerationLocked(wk)
			if !sp.beginWorkerHibernationLocked(wk, sess, false) {
				t.Fatalf("beginWorkerHibernationLocked(%s) failed", name)
			}
			return sp.workerRefLocked(wk)
		}
		ref1 := mkHibernating("wk-sd-inflight-1", "sess-sd-if-1")
		ref2 := mkHibernating("wk-sd-inflight-2", "sess-sd-if-2")
		sp.mu.Unlock()

		for _, name := range []string{"wk-sd-inflight-1", "wk-sd-inflight-2"} {
			rec := postSuperSendJSON(srv, map[string]any{"to": name, "text": "pending-" + name})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("send %s while hibernating = %d %s, want 202", name, rec.Code, rec.Body.String())
			}
		}

		// First worker starts auto-resume (WG counter = 1) and pauses in hook.
		if !sp.finalizeHibernatedWorker(ref1, "长时间闲置", false, now) {
			t.Fatal("finalizeHibernatedWorker(ref1) returned false")
		}
		select {
		case <-firstEntered:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for first auto-resume to enter hook")
		}

		// Begin shutdown: sets workerSendResumeClosed=true then blocks in WG.Wait().
		stopDone := make(chan struct{})
		go func() {
			defer close(stopDone)
			sp.stopWorkerSendResumes()
		}()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			sp.mu.Lock()
			closed := sp.workerSendResumeClosed
			sp.mu.Unlock()
			if closed {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		select {
		case <-stopDone:
			t.Fatal("stopWorkerSendResumes returned before in-flight auto-resume finished")
		default:
		}

		// While stopWorkerSendResumes is actively blocked in Wait(), finalize second worker
		// concurrently with releasing the first worker (the exact WG Add/Done/Wait hazard).
		var raceWG sync.WaitGroup
		raceWG.Add(2)
		go func() {
			defer raceWG.Done()
			if !sp.finalizeHibernatedWorker(ref2, "长时间闲置", false, now) {
				t.Errorf("finalizeHibernatedWorker(ref2) returned false")
			}
		}()
		go func() {
			defer raceWG.Done()
			close(releaseFirst)
		}()
		raceWG.Wait()

		select {
		case <-stopDone:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for stopWorkerSendResumes to finish")
		}

		sp.mu.Lock()
		r1 := sp.workerSendResuming["wk-sd-inflight-1"]
		r2 := sp.workerSendResuming["wk-sd-inflight-2"]
		sp.mu.Unlock()
		if r1 || r2 {
			t.Fatalf("workerSendResuming not drained: r1=%v r2=%v", r1, r2)
		}
		ended2 := srv.findEndedByName("wk-sd-inflight-2")
		if ended2 == nil || ended2.Session != "sess-sd-if-2" || ended2.Reason != "hibernated" {
			t.Fatalf("second worker must fall back to normal archive during shutdown, got %+v", ended2)
		}
	})

	t.Run("concurrent finalizeHibernatedWorker and stopWorkerSendResumes has zero WaitGroup race", func(t *testing.T) {
		t.Parallel()
		for iter := 0; iter < 12; iter++ {
			mock := &sendRaceMockHerdr{}
			srv, sp := newSendRaceTestEnv(t, mock)

			now := time.Now()
			name := fmt.Sprintf("wk-sd-race-%d", iter)
			sess := fmt.Sprintf("sess-sd-race-%d", iter)
			sp.mu.Lock()
			wk := &Worker{
				Name: name, Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
				PaneID: "w-sd:p1", WorkspaceID: "w-sd", Session: sess,
				Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
			}
			sp.installWorkerGenerationLocked(wk)
			if !sp.beginWorkerHibernationLocked(wk, sess, false) {
				sp.mu.Unlock()
				t.Fatalf("iter %d: beginWorkerHibernationLocked failed", iter)
			}
			ref := sp.workerRefLocked(wk)
			sp.mu.Unlock()

			rec := postSuperSendJSON(srv, map[string]any{"to": name, "text": "pending before shutdown"})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("iter %d: send while hibernating = %d %s, want 202", iter, rec.Code, rec.Body.String())
			}

			start := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				sp.finalizeHibernatedWorker(ref, "长时间闲置", false, now)
			}()
			go func() {
				defer wg.Done()
				<-start
				sp.stopWorkerSendResumes()
			}()
			close(start)
			wg.Wait()

			sp.mu.Lock()
			stillResuming := sp.workerSendResuming[name]
			closedFlag := sp.workerSendResumeClosed
			sp.mu.Unlock()
			if !closedFlag {
				t.Fatalf("iter %d: expected workerSendResumeClosed=true", iter)
			}
			if stillResuming {
				t.Fatalf("iter %d: workerSendResuming must be drained after stopWorkerSendResumes", iter)
			}
		}
	})

	t.Run("Super.Run shutdown concurrently racing with background finalizeHibernatedWorker", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{}
		srv, sp := newSendRaceTestEnv(t, mock)
		srv.node = true // avoid external update check goroutine during test

		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-run-sd", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w-run:p1", WorkspaceID: "w-run", Session: "sess-run-sd",
			Status: workerStatusDone, ReportAt: now.Add(-time.Minute), CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		if !sp.beginWorkerHibernationLocked(wk, "sess-run-sd", false) {
			sp.mu.Unlock()
			t.Fatal("beginWorkerHibernationLocked failed")
		}
		ref := sp.workerRefLocked(wk)
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-run-sd", "text": "queued during run shutdown"})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("send while hibernating = %d %s, want 202", rec.Code, rec.Body.String())
		}

		ctx, cancel := context.WithCancel(context.Background())
		runDone := make(chan struct{})
		go func() {
			defer close(runDone)
			sp.Run(ctx)
		}()

		// Wait until Super.Run enters its live loop.
		deadline := time.Now().Add(3 * time.Second)
		for !sp.liveLoopRunning.Load() && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}

		// Simulate an untracked GC goroutine finalizing hibernation concurrently with Super.Run shutdown.
		start := make(chan struct{})
		gcDone := make(chan struct{})
		go func() {
			defer close(gcDone)
			<-start
			sp.finalizeHibernatedWorker(ref, "长时间闲置", false, now)
		}()
		close(start)
		cancel()

		select {
		case <-runDone:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for Super.Run to shut down")
		}
		select {
		case <-gcDone:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for background finalizeHibernatedWorker")
		}

		sp.mu.Lock()
		stillResuming := sp.workerSendResuming["wk-run-sd"]
		closedFlag := sp.workerSendResumeClosed
		sp.mu.Unlock()
		if !closedFlag || stillResuming {
			t.Fatalf("after Super.Run shutdown: closed=%v stillResuming=%v, want true/false", closedFlag, stillResuming)
		}
	})
}

func TestSuperSendAsyncResumeFailureAtomicallyNotifiesBeforeTickIgnoresQueuedSends(t *testing.T) {
	t.Parallel()

	t.Run("absorbed 202 send always receives start_failed even under tight routeQueuedTriggersLocked contention", func(t *testing.T) {
		t.Parallel()
		for iter := 0; iter < 10; iter++ {
			mock := &sendRaceMockHerdr{
				blockCreate:   make(chan struct{}),
				createStarted: make(chan struct{}),
				createErr:     &HerdrError{Code: "launch_failed", Message: "simulated async launch failure"},
			}
			srv, sp := newSendRaceTestEnv(t, mock)

			now := time.Now()
			name := fmt.Sprintf("wk-asyncfail-%d", iter)
			sp.mu.Lock()
			wk := &Worker{
				Name: name, Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
				Session: fmt.Sprintf("sess-asyncfail-%d", iter),
				Status:  workerStatusDone, Ended: true, EndedAt: now.Add(-time.Minute),
				CreatedAt: now.Add(-5 * time.Minute),
			}
			sp.installWorkerGenerationLocked(wk)
			wk.Ended = true
			wk.EndedAt = now.Add(-time.Minute)
			wk.Status = workerStatusDone
			sp.mu.Unlock()

			var rec1 *httptest.ResponseRecorder
			var caller1WG sync.WaitGroup
			caller1WG.Add(1)
			go func() {
				defer caller1WG.Done()
				rec1 = postSuperSendJSON(srv, map[string]any{"to": name, "text": "caller-1-initial"})
			}()

			select {
			case <-mock.createStarted:
			case <-time.After(5 * time.Second):
				t.Fatalf("iter %d: timed out waiting for workspace.create", iter)
			}

			// Caller 2 gets 202 queued while Caller 1 is waiting on <-started.
			rec2 := postSuperSendJSON(srv, map[string]any{"to": name, "text": "caller-2-absorbed"})
			if rec2.Code != http.StatusAccepted {
				t.Fatalf("iter %d: caller 2 = %d %s, want 202", iter, rec2.Code, rec2.Body.String())
			}

			// Hammer routeQueuedTriggersLocked continuously across the failure/unlock window
			// so any non-atomic post-unlock notify would see pending == 0 and silently drop.
			stopTick := make(chan struct{})
			var tickWG sync.WaitGroup
			tickWG.Add(1)
			go func() {
				defer tickWG.Done()
				for {
					select {
					case <-stopTick:
						return
					default:
						sp.mu.Lock()
						plan := tickPlan{}
						sp.routeQueuedTriggersLocked(&plan)
						sp.mu.Unlock()
					}
				}
			}()

			close(mock.blockCreate)
			caller1WG.Wait()
			close(stopTick)
			tickWG.Wait()

			if rec1.Code != http.StatusBadGateway || !strings.Contains(rec1.Body.String(), "simulated async launch failure") {
				t.Fatalf("iter %d: caller 1 = %d %s, want 502 launch_failed", iter, rec1.Code, rec1.Body.String())
			}

			// Wait for spawnWithOptions defer to clear workerSpawnCancels, then run one final route tick.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				sp.mu.Lock()
				spawning := sp.isWorkerSpawningLocked(sp.st.Workers[name])
				sp.mu.Unlock()
				if !spawning {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			sp.mu.Lock()
			finalPlan := tickPlan{}
			sp.routeQueuedTriggersLocked(&finalPlan)
			var failureTrigs []*Trigger
			for _, tr := range sp.st.Triggers {
				if tr != nil && tr.Source == "worker" && tr.From == name && tr.Meta[triggerMetaKind] == workerTriggerStartFailure {
					failureTrigs = append(failureTrigs, tr)
				}
			}
			sp.mu.Unlock()

			if len(failureTrigs) != 1 {
				t.Fatalf("iter %d: expected exactly 1 workerTriggerStartFailure, got %d (%+v)", iter, len(failureTrigs), failureTrigs)
			}
			if !strings.Contains(failureTrigs[0].Text, "1 queued send") || !strings.Contains(failureTrigs[0].Text, "simulated async launch failure") {
				t.Fatalf("iter %d: unexpected failure trigger text: %q", iter, failureTrigs[0].Text)
			}
		}
	})

	t.Run("solo async resume failure without absorbed sends emits no redundant start_failed trigger", func(t *testing.T) {
		t.Parallel()
		mock := &sendRaceMockHerdr{
			createErr: &HerdrError{Code: "launch_failed", Message: "solo async failure"},
		}
		srv, sp := newSendRaceTestEnv(t, mock)

		now := time.Now()
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-async-solo", Kind: "mocktui", Cwd: sp.dir, Thread: mainThread,
			Session: "sess-async-solo", Status: workerStatusDone, Ended: true, EndedAt: now.Add(-time.Minute),
			CreatedAt: now.Add(-5 * time.Minute),
		}
		sp.installWorkerGenerationLocked(wk)
		wk.Ended = true
		wk.EndedAt = now.Add(-time.Minute)
		wk.Status = workerStatusDone
		sp.mu.Unlock()

		rec := postSuperSendJSON(srv, map[string]any{"to": "wk-async-solo", "text": "only caller"})
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("solo async failure = %d %s, want 502", rec.Code, rec.Body.String())
		}

		sp.mu.Lock()
		var failureCount int
		for _, tr := range sp.st.Triggers {
			if tr != nil && tr.Source == "worker" && tr.From == "wk-async-solo" && tr.Meta[triggerMetaKind] == workerTriggerStartFailure {
				failureCount++
			}
		}
		sp.mu.Unlock()
		if failureCount != 0 {
			t.Fatalf("solo caller already got HTTP 502; expected 0 start_failed triggers, got %d", failureCount)
		}
	})
}
