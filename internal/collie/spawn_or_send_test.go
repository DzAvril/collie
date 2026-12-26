package collie

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestShowWorkerFollowUpHints(t *testing.T) {
	t.Parallel()
	_, sp, _, _ := newQuotaFallbackTestEnv(t, "")
	now := time.Now()
	sp.nowFn = func() time.Time { return now }

	sp.mu.Lock()
	sp.st.Workers["wk-working"] = &Worker{
		Name: "wk-working", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
		PaneID: "w1:p2", Session: "sess-work", Status: workerStatusWorking, CreatedAt: now.Add(-2 * time.Minute),
	}
	sp.st.Workers["wk-idle"] = &Worker{
		Name: "wk-idle", Kind: "claude", Cwd: sp.dir, Thread: mainThread,
		PaneID: "w1:p3", Session: "sess-idle", Status: workerStatusIdle, CreatedAt: now.Add(-5 * time.Minute),
	}
	sp.st.Workers["wk-hib"] = &Worker{
		Name: "wk-hib", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-hib", Status: workerStatusDone, Ended: true, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.st.Workers["wk-hibernating"] = &Worker{
		Name: "wk-hibernating", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-hibing", Status: workerStatusIdle, Hibernating: true, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.st.Workers["wk-failed"] = &Worker{
		Name: "wk-failed", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
		Session: "sess-fail", Status: workerStatusFailed, Ended: true, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.st.Workers["wk-nosess"] = &Worker{
		Name: "wk-nosess", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
		Status: workerStatusGone, Ended: true, Stopped: true, CreatedAt: now.Add(-10 * time.Minute),
	}
	sp.mu.Unlock()

	tests := []struct {
		name     string
		want     []string
		notWant  []string
	}{
		{
			name:    "wk-working",
			want:    []string{"terminal: collie show --screen wk-working --source visible --lines 80", "follow-up: online — use `collie send wk-working` (or `collie spawn --resume wk-working --or-send`)"},
			notWant: []string{"transcript:"},
		},
		{
			name:    "wk-idle",
			want:    []string{"terminal: collie show --screen wk-idle --source recent-unwrapped --lines 80", "follow-up: online — use `collie send wk-idle` (or `collie spawn --resume wk-idle --or-send`)"},
			notWant: []string{"transcript:"},
		},
		{
			name:    "wk-hib",
			want:    []string{"transcript: collie show --screen wk-hib --lines 80", "follow-up: hibernated/exited — resume via `collie spawn --resume wk-hib` (or `collie send wk-hib`)"},
			notWant: []string{"terminal:", "follow-up: online"},
		},
		{
			name:    "wk-hibernating",
			want:    []string{"transcript: collie show --screen wk-hibernating --lines 80", "follow-up: hibernating — retry `collie spawn --resume wk-hibernating` or `collie send wk-hibernating` in a moment"},
			notWant: []string{"terminal:", "follow-up: online"},
		},
		{
			name:    "wk-failed",
			want:    []string{"follow-up: exited — resume via `collie spawn --resume wk-failed`"},
			notWant: []string{"terminal:", "follow-up: online", "(or `collie send wk-failed`)"},
		},
		{
			name:    "wk-nosess",
			want:    []string{"no resumable session", "follow-up: exited — no resumable session; spawn a new worker"},
			notWant: []string{"terminal:", "follow-up: online"},
		},
	}

	for _, tc := range tests {
		out, ok := sp.Show(tc.name)
		if !ok {
			t.Fatalf("Show(%s) returned ok=false", tc.name)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("Show(%s) missing %q\noutput:\n%s", tc.name, w, out)
			}
		}
		for _, nw := range tc.notWant {
			if strings.Contains(out, nw) {
				t.Errorf("Show(%s) unexpectedly contained %q\noutput:\n%s", tc.name, nw, out)
			}
		}
	}
}

func TestParseSpawnOrSendValidation(t *testing.T) {
	t.Parallel()

	if _, err := parseSpawn([]string{"--or-send", "follow up"}, nil, true); err == nil || !strings.Contains(err.Error(), "--or-send requires --resume") {
		t.Fatalf("expected --or-send without --resume error, got %v", err)
	}

	body, err := parseSpawn([]string{"--resume", "wk-a", "--or-send", "follow up"}, nil, true)
	if err != nil {
		t.Fatalf("parseSpawn --resume --or-send failed: %v", err)
	}
	if body["resume"] != "wk-a" || body["or_send"] != true {
		t.Fatalf("unexpected body: %+v", body)
	}

	bodyTrail, err := parseSpawn([]string{"follow up", "--resume", "wk-a", "--or-send"}, nil, true)
	if err != nil {
		t.Fatalf("parseSpawn trailing --or-send failed: %v", err)
	}
	if bodyTrail["resume"] != "wk-a" || bodyTrail["or_send"] != true {
		t.Fatalf("unexpected trailing body: %+v", bodyTrail)
	}

	bodyDefault, err := parseSpawn([]string{"--resume", "wk-a", "follow up"}, nil, true)
	if err != nil {
		t.Fatalf("parseSpawn --resume without --or-send failed: %v", err)
	}
	if _, exists := bodyDefault["or_send"]; exists {
		t.Fatalf("expected or_send to be omitted when not passed, got %+v", bodyDefault)
	}
}

func TestSuperSpawnResumeOrSend(t *testing.T) {
	t.Parallel()

	t.Run("or_send without resume returns 400", func(t *testing.T) {
		t.Parallel()
		srv, _, _, _ := newQuotaFallbackTestEnv(t, "")
		rec := callSuperSpawn(t, srv, map[string]any{
			"or_send": true,
			"task":    "follow up task",
		})
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "or_send requires resume") {
			t.Fatalf("got code=%d body=%s, want 400 or_send requires resume", rec.Code, rec.Body.String())
		}
	})

	t.Run("online worker without or_send returns clear error", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-live"] = &Worker{
			Name: "wk-live", Kind: "codex", Cwd: sp.dir, Thread: mainThread,
			PaneID: "w1:p1", Session: "sess-live", Status: workerStatusIdle, CreatedAt: now,
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-live"
		mock.mu.Unlock()

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume": "wk-live",
			"task":   "follow up task",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got code=%d body=%s, want 400", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, want := range []string{"still running", "collie send wk-live", "collie spawn --resume wk-live --or-send"} {
			if !strings.Contains(body, want) {
				t.Errorf("error missing %q: %s", want, body)
			}
		}
	})

	t.Run("online worker with or_send routes to send", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-live"] = &Worker{
			Name: "wk-live", Kind: "codex", Cwd: sp.dir, Thread: "chat:topic-1",
			PaneID: "w1:p1", Session: "sess-live", Status: workerStatusIdle, CreatedAt: now,
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes[0].kind = "codex"
		mock.panes[0].status = "idle"
		mock.panes[0].session = "sess-live"
		mock.mu.Unlock()

		recEmpty := callSuperSpawn(t, srv, map[string]any{
			"resume":  "wk-live",
			"or_send": true,
			"task":    "   ",
		})
		if recEmpty.Code != http.StatusBadRequest || !strings.Contains(recEmpty.Body.String(), "task is required") {
			t.Fatalf("empty task with or_send: got code=%d body=%s, want 400", recEmpty.Code, recEmpty.Body.String())
		}

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume":  "wk-live",
			"or_send": true,
			"task":    "please also run vet",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("got code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp["action"] != "send" || resp["sent"] != true || resp["worker"] != "wk-live" || resp["status"] != "queued" {
			t.Fatalf("unexpected response: %+v", resp)
		}
		trigID, _ := resp["trigger"].(string)
		if trigID == "" {
			t.Fatalf("expected non-empty trigger id in response: %+v", resp)
		}
		sp.mu.Lock()
		trig := sp.st.trigger(trigID)
		sp.mu.Unlock()
		if trig == nil || trig.Text != "please also run vet" || len(trig.Targets) != 1 || trig.Targets[0] != "wk-live" {
			t.Fatalf("expected queued trigger targeting wk-live, got %+v", trig)
		}
	})

	t.Run("hibernated worker with or_send resumes normally", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "")
		now := time.Now()
		sp.mu.Lock()
		sp.st.Workers["wk-hib"] = &Worker{
			Name: "wk-hib", Kind: "codex", Cwd: sp.dir, Thread: "chat:topic-2",
			Session: "sess-hib", Status: workerStatusDone, Ended: true, CreatedAt: now.Add(-10 * time.Minute),
		}
		sp.mu.Unlock()
		mock.mu.Lock()
		mock.panes = nil
		mock.mu.Unlock()

		rec := callSuperSpawn(t, srv, map[string]any{
			"resume":  "wk-hib",
			"or_send": true,
			"task":    "continue the fix",
		})
		if rec.Code != http.StatusAccepted {
			t.Fatalf("got code=%d body=%s, want 202", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp["action"] != "resume" || resp["worker"] != "wk-hib" || resp["kind"] != "codex" {
			t.Fatalf("unexpected resume response: %+v", resp)
		}
		if resp["sent"] == true {
			t.Fatalf("expected hibernated resume not to set sent=true: %+v", resp)
		}
	})
}
