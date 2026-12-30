package collie

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func doOwnerReqWithHeaders(t *testing.T, hub *testPeerHub, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, hub.http.URL+path, rd)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+hub.token)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp, buf.Bytes()
}

func TestApprovalTokenStrictSessionPaneThreadBindingAndReplay(t *testing.T) {
	t.Parallel()
	hub := newTestPeerHub(t, "approval-sess-bind")
	digest := testSHA256Hex("deploy release notes")

	// Simulate an active canonical router session S1 on pane p-router-1.
	hub.sup.mu.Lock()
	hub.sup.recordCanonicalRouterLaunchLocked("p-router-1", "claude", "sess-router-A", time.Now())
	hub.sup.st.Workers["wk-other"] = &Worker{
		ID: "w_other", Name: "wk-other", Kind: "codex", Thread: mainThread,
		PaneID: "p-worker-2", Session: "sess-worker-B", Status: workerStatusWorking,
	}
	hub.sup.mu.Unlock()

	// Issue an approval card from router session S1 (inherits canonical session & pane).
	entryID, pendRec := createReplyApprovalCard(t, hub, map[string]any{
		"text":                    "Publish release note?",
		"thread":                  mainThread,
		"options":                 []string{"Publish", "Cancel"},
		"approval_action":         "plugin:release:publish",
		"approval_target":         "repo:collie",
		"approval_payload_sha256": digest,
	})
	if pendRec.SessionID != "sess-router-A" || pendRec.PaneID != "p-router-1" {
		t.Fatalf("pending approval missing canonical session binding: %+v", pendRec)
	}

	// Cross-session card pick attempt must be rejected (409) without mutating/revoking card.
	if r, b := hub.doOwner("POST", "/api/super/say", map[string]any{
		"re":         entryID,
		"pick":       true,
		"text":       "Publish",
		"session_id": "sess-hijack-Z",
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"approval_session_mismatch"`) {
		t.Fatalf("cross-session pick expected 409 approval_session_mismatch, got %d %s", r.StatusCode, b)
	}
	if rec, ok := hub.sup.approvalStatusForEntry(entryID); !ok || rec.Status != approvalStatusPending {
		t.Fatalf("rejected cross-session pick mutated approval state: %+v", rec)
	}

	// Cross-thread card pick attempt must also be rejected without activating.
	if r, b := hub.doOwner("POST", "/api/super/say", map[string]any{
		"re":     entryID,
		"pick":   true,
		"text":   "Publish",
		"thread": "chat:other-thread",
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"approval_session_mismatch"`) {
		t.Fatalf("cross-thread pick expected 409 approval_session_mismatch, got %d %s", r.StatusCode, b)
	}

	// Valid human pick activates token (preserves session_id and pane_id in SQLite).
	actRec := activateReplyApprovalCard(t, hub, entryID, "Publish")
	if actRec.Status != approvalStatusActive || actRec.SessionID != "sess-router-A" || actRec.PaneID != "p-router-1" {
		t.Fatalf("activated approval lost session binding: %+v", actRec)
	}

	// Drop in-memory approval cache to prove session_id and pane_id survive SQLite reload.
	hub.sup.mu.Lock()
	hub.sup.approvalTokens = nil
	hub.sup.approvalLoaded = false
	hub.sup.mu.Unlock()

	// 1) Strict consume omitting session_id/pane_id -> 403 session_mismatch (fail closed, token remains active).
	if r, b := hub.doOwner("POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
	}); r.StatusCode != http.StatusForbidden || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("missing session_id expected 403 session_mismatch, got %d %s", r.StatusCode, b)
	}

	// 2) Cross-session consume (different session_id) -> 403 session_mismatch.
	if r, b := hub.doOwner("POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
		"session_id":     "sess-router-B",
	}); r.StatusCode != http.StatusForbidden || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("wrong session_id expected 403 session_mismatch, got %d %s", r.StatusCode, b)
	}

	// 3) Worker pane stealing Router's token via X-Collie-Pane-ID -> 403 session_mismatch.
	if r, b := doOwnerReqWithHeaders(t, hub, "POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
	}, map[string]string{headerColliePaneID: "p-worker-2"}); r.StatusCode != http.StatusForbidden || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("worker pane hijack expected 403 session_mismatch, got %d %s", r.StatusCode, b)
	}

	// 4) Cross-thread consume -> 403 thread_mismatch.
	if r, b := hub.doOwner("POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
		"session_id":     "sess-router-A",
		"thread":         "chat:other-thread",
	}); r.StatusCode != http.StatusForbidden || !strings.Contains(string(b), `"code":"thread_mismatch"`) {
		t.Fatalf("cross-thread consume expected 403 thread_mismatch, got %d %s", r.StatusCode, b)
	}

	// 5) Exact matching pane header (resolving to sess-router-A) succeeds -> 200 OK.
	rOK, bOK := doOwnerReqWithHeaders(t, hub, "POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
		"thread":         mainThread,
	}, map[string]string{headerColliePaneID: "p-router-1"})
	if rOK.StatusCode != http.StatusOK || !strings.Contains(string(bOK), `"session_id":"sess-router-A"`) {
		t.Fatalf("matching session consume expected 200 with session_id receipt, got %d %s", rOK.StatusCode, bOK)
	}

	// 6) Replay with exact same matching session -> 409 already_used.
	if rRep, bRep := doOwnerReqWithHeaders(t, hub, "POST", "/api/super/approvals/consume", map[string]any{
		"token":          actRec.Token,
		"action":         "plugin:release:publish",
		"target":         "repo:collie",
		"payload_sha256": digest,
		"session_id":     "sess-router-A",
	}, map[string]string{headerColliePaneID: "p-router-1"}); rRep.StatusCode != http.StatusConflict || !strings.Contains(string(bRep), `"code":"already_used"`) {
		t.Fatalf("replay consume expected 409 already_used, got %d %s", rRep.StatusCode, bRep)
	}

	// 7) Non-strict --confirm validation rejects a token after canonical router session rotated.
	entryRot, _ := createReplyApprovalCard(t, hub, map[string]any{
		"text":            "Send after rotation?",
		"options":         []string{"Send", "Cancel"},
		"approval_action": "feishu_reply",
		"approval_target": "oc_123:om_456",
	})
	actRot := activateReplyApprovalCard(t, hub, entryRot, "Send")
	hub.sup.mu.Lock()
	hub.sup.recordCanonicalRouterLaunchLocked("p-router-2", "codex", "sess-router-ROTATED", time.Now())
	hub.sup.mu.Unlock()
	if err := hub.sup.validateApprovalTokenWithContext(actRot.Token, approvalActionFeishuReply, "oc_123:om_456", "", approvalContext{}); approvalErrCode(err) != "approval_session_mismatch" {
		t.Fatalf("post-rotation validation expected approval_session_mismatch, got err=%v", err)
	}
}

func TestApprovalTokenSessionBindingConcurrentConsumeRace(t *testing.T) {
	t.Parallel()
	hub := newTestPeerHub(t, "approval-sess-race")

	entryID, _ := createReplyApprovalCard(t, hub, map[string]any{
		"text":             "Approve single-use action?",
		"options":          []string{"Approve", "Cancel"},
		"approval_action":  "plugin:ops:run",
		"approval_session": "sess-exact-1",
	})
	act := activateReplyApprovalCard(t, hub, entryID, "Approve")

	const total = 16
	var okCount, mismatchCount, usedCount atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(total)
	for i := 0; i < total; i++ {
		i := i
		go func() {
			defer wg.Done()
			<-start
			sess := "sess-exact-1"
			if i%2 == 1 {
				sess = "sess-wrong-2"
			}
			r, b := hub.doOwner("POST", "/api/super/approvals/consume", map[string]any{
				"token":      act.Token,
				"action":     "plugin:ops:run",
				"session_id": sess,
			})
			switch {
			case r.StatusCode == http.StatusOK:
				okCount.Add(1)
			case r.StatusCode == http.StatusForbidden && strings.Contains(string(b), `"code":"session_mismatch"`):
				mismatchCount.Add(1)
			case r.StatusCode == http.StatusConflict && strings.Contains(string(b), `"code":"already_used"`):
				usedCount.Add(1)
			default:
				t.Errorf("unexpected response for worker %d (sess=%s): HTTP %d %s", i, sess, r.StatusCode, b)
			}
		}()
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 {
		t.Fatalf("concurrent consume okCount = %d, want strictly 1", okCount.Load())
	}
	if mismatchCount.Load() != total/2 {
		t.Fatalf("concurrent consume wrong-session mismatchCount = %d, want %d", mismatchCount.Load(), total/2)
	}
	if usedCount.Load() != total/2-1 {
		t.Fatalf("concurrent consume already_used count = %d, want %d", usedCount.Load(), total/2-1)
	}
}

func TestInteractiveAskBeforeToolSessionDialogBindingAndReplay(t *testing.T) {
	t.Parallel()

	promptA := strings.Join([]string{
		"────────────────────────────────────────",
		"Do you want to allow running `git status`?",
		"❯ 1. Yes, allow once",
		"  2. No, cancel",
		"Enter to confirm · Esc to cancel",
	}, "\n")
	promptB := strings.Join([]string{
		"────────────────────────────────────────",
		"Do you want to allow running `rm -rf ./dist`?",
		"❯ 1. Yes, allow once",
		"  2. No, cancel",
		"Enter to confirm · Esc to cancel",
	}, "\n")

	srv, sp, mock, _ := newQuotaFallbackTestEnv(t, promptA)
	wkPane := "w2:p2"
	mock.mu.Lock()
	mock.panes = append(mock.panes, workerErrMockPane{
		paneID:  wkPane,
		wsID:    "w2",
		name:    "wk-ask",
		kind:    "claude",
		status:  "blocked",
		session: "sess-wk-A",
		screen:  promptA,
	})
	mock.mu.Unlock()

	sp.mu.Lock()
	sp.st.Workers["wk-ask"] = &Worker{
		ID:        "w_ask_1",
		Name:      "wk-ask",
		Kind:      "claude",
		Cwd:       "/tmp/repo",
		Task:      "inspect",
		Thread:    mainThread,
		PaneID:    wkPane,
		Session:   "sess-wk-A",
		Status:    workerStatusBlocked,
		CreatedAt: sp.now().Add(-time.Minute),
	}
	sp.mu.Unlock()

	ts := httptest.NewServer(srv.Routes())
	defer ts.Close()
	call := func(method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		req, err := http.NewRequest(method, ts.URL+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+srv.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp, buf.Bytes()
	}

	// 1) GET /api/panes/{id}/ask emits pane_id, session_id, and dialog_id.
	rAsk, bAsk := call("GET", "/api/panes/"+wkPane+"/ask", nil)
	if rAsk.StatusCode != http.StatusOK {
		t.Fatalf("GET ask status=%d body=%s", rAsk.StatusCode, bAsk)
	}
	var askResp struct {
		Asking   bool     `json:"asking"`
		Approval Approval `json:"approval"`
	}
	if err := json.Unmarshal(bAsk, &askResp); err != nil {
		t.Fatalf("decode ask: %v", err)
	}
	if !askResp.Asking || askResp.Approval.PaneID != wkPane || askResp.Approval.SessionID != "sess-wk-A" || !strings.HasPrefix(askResp.Approval.DialogID, "dlg_") {
		t.Fatalf("unexpected ask approval binding: %+v", askResp)
	}
	dlgA := askResp.Approval.DialogID

	// 2) Cross-session answer on /api/super/answer is rejected (0 keystrokes sent).
	if r, b := call("POST", "/api/super/answer", map[string]any{
		"worker":     "wk-ask",
		"choice":     "1",
		"session_id": "sess-wk-OTHER",
		"pane_id":    wkPane,
		"dialog_id":  dlgA,
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("cross-session answer expected 409 session_mismatch, got %d %s", r.StatusCode, b)
	}

	// 3) Cross-pane answer on /api/super/answer is rejected.
	if r, b := call("POST", "/api/super/answer", map[string]any{
		"worker":     "wk-ask",
		"choice":     "1",
		"session_id": "sess-wk-A",
		"pane_id":    "w9:p9",
		"dialog_id":  dlgA,
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("cross-pane answer expected 409 session_mismatch, got %d %s", r.StatusCode, b)
	}

	// 4) Stale dialog_id when the pane switched to prompt B is rejected (prevents approving a different tool!).
	mock.mu.Lock()
	mock.panes[1].screen = promptB
	mock.mu.Unlock()
	if r, b := call("POST", "/api/super/answer", map[string]any{
		"worker":     "wk-ask",
		"choice":     "1",
		"session_id": "sess-wk-A",
		"pane_id":    wkPane,
		"dialog_id":  dlgA,
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"dialog_mismatch"`) {
		t.Fatalf("stale dialog answer expected 409 dialog_mismatch, got %d %s", r.StatusCode, b)
	}

	// Restore prompt A and verify valid matching answer succeeds once and blocks replay.
	mock.mu.Lock()
	mock.panes[1].screen = promptA
	mock.mu.Unlock()

	if r, b := call("POST", "/api/super/answer", map[string]any{
		"worker":     "wk-ask",
		"choice":     "1",
		"session_id": "sess-wk-A",
		"pane_id":    wkPane,
		"dialog_id":  dlgA,
	}); r.StatusCode != http.StatusOK {
		t.Fatalf("valid bound answer expected 200, got %d %s", r.StatusCode, b)
	}

	// Replay same dialog_id -> 409 approval_replayed.
	if r, b := call("POST", "/api/super/answer", map[string]any{
		"worker":     "wk-ask",
		"choice":     "1",
		"session_id": "sess-wk-A",
		"pane_id":    wkPane,
		"dialog_id":  dlgA,
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"approval_replayed"`) {
		t.Fatalf("replayed answer expected 409 approval_replayed, got %d %s", r.StatusCode, b)
	}

	// 5) Direct /api/panes/{id}/keys concurrent race with fresh prompt B: strictly 1 succeeds, others get 409 approval_replayed.
	mock.mu.Lock()
	mock.panes[1].screen = promptB
	mock.mu.Unlock()
	rAskB, bAskB := call("GET", "/api/panes/"+wkPane+"/ask", nil)
	if rAskB.StatusCode != http.StatusOK {
		t.Fatalf("GET ask B status=%d", rAskB.StatusCode)
	}
	var askB struct {
		Approval Approval `json:"approval"`
	}
	_ = json.Unmarshal(bAskB, &askB)
	dlgB := askB.Approval.DialogID
	if dlgB == "" || dlgB == dlgA {
		t.Fatalf("expected distinct dialog_id for prompt B, got %q (dlgA=%q)", dlgB, dlgA)
	}

	// Wrong session on /api/panes/{id}/text -> 409 session_mismatch.
	if r, b := call("POST", "/api/panes/"+wkPane+"/text", map[string]any{
		"text":       "1",
		"session_id": "sess-wk-WRONG",
		"dialog_id":  dlgB,
	}); r.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"code":"session_mismatch"`) {
		t.Fatalf("wrong session on /text expected 409 session_mismatch, got %d %s", r.StatusCode, b)
	}

	const N = 12
	var keysOK, keysReplayed atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(N)
	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			<-start
			r, b := call("POST", "/api/panes/"+wkPane+"/keys", map[string]any{
				"keys":       []string{"enter"},
				"session_id": "sess-wk-A",
				"dialog_id":  dlgB,
			})
			switch {
			case r.StatusCode == http.StatusOK:
				keysOK.Add(1)
			case r.StatusCode == http.StatusConflict && strings.Contains(string(b), `"code":"approval_replayed"`):
				keysReplayed.Add(1)
			default:
				t.Errorf("unexpected /keys race response: HTTP %d %s", r.StatusCode, b)
			}
		}()
	}
	close(start)
	wg.Wait()

	if keysOK.Load() != 1 || keysReplayed.Load() != N-1 {
		t.Fatalf("concurrent /keys race: ok=%d replayed=%d, want 1 and %d", keysOK.Load(), keysReplayed.Load(), N-1)
	}
}
