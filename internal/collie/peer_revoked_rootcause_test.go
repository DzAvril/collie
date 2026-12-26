package collie

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func pairDirectForRootcauseTest(t *testing.T, hubA, hubB *testPeerHub) (peerBOnA, peerAOnB string) {
	t.Helper()
	_, rawInv := hubA.doOwner("POST", "/api/super/peers/invite", map[string]any{"mode": "advise"})
	var inv PeerInviteResult
	if err := json.Unmarshal(rawInv, &inv); err != nil || inv.InviteCode == "" {
		t.Fatalf("create invite failed: err=%v raw=%s", err, rawInv)
	}
	resp, rawPair := hubB.doOwner("POST", "/api/super/peers/pair", map[string]any{"invite_code": inv.InviteCode})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair failed: %d %s", resp.StatusCode, rawPair)
	}
	var pairRes struct {
		Peer PeerView `json:"peer"`
	}
	_ = json.Unmarshal(rawPair, &pairRes)
	peerAOnB = pairRes.Peer.ID

	_, rawListA := hubA.doOwner("GET", "/api/super/peers", nil)
	var listA struct {
		Peers []PeerView `json:"peers"`
	}
	_ = json.Unmarshal(rawListA, &listA)
	hubBID, _, _ := hubB.sup.peers.Identity()
	for _, p := range listA.Peers {
		if p.HubID == hubBID {
			peerBOnA = p.ID
			break
		}
	}
	if peerBOnA == "" {
		t.Fatalf("pending peer for B not found on A: %s", rawListA)
	}
	resp, rawApp := hubA.doOwner("POST", "/api/super/peers/"+peerBOnA+"/approve", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve failed: %d %s", resp.StatusCode, rawApp)
	}
	return peerBOnA, peerAOnB
}

//  1. AuthenticateContext uses roDB and returns 503 (never 401) on transient DB / context errors,
//     while emitting X-Collie-Auth + X-Collie-Hub-ID on genuine 401/403 auth rejections.
func TestPeerAuthRODBTransientErrorReturns503AndHeaders(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "AuthSrvA")
	hubB := newTestPeerHub(t, "AuthCliB")
	peerBOnA, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)
	t.Cleanup(func() { hubA.sup.closeReadDB(); hubB.sup.closeReadDB() })

	if hubA.sup.peers.roDB == nil {
		t.Fatalf("expected PeerManager.roDB to be wired from Super.roDB")
	}

	outTokBToA := hubB.sup.secrets.GetKey("peer:"+peerAOnB, "outbound_token")
	if outTokBToA == "" {
		t.Fatalf("missing outbound token B->A")
	}
	hubAID, _, _ := hubA.sup.peers.Identity()

	// Genuine invalid token -> 401 with X-Collie-Auth: peer_unauthorized and X-Collie-Hub-ID.
	reqBad, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/ping", nil)
	reqBad.Header.Set("Authorization", "Bearer "+newPeerToken())
	respBad, err := hubB.client.Do(reqBad)
	if err != nil {
		t.Fatalf("bad token ping: %v", err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d, want 401", respBad.StatusCode)
	}
	if got := respBad.Header.Get(peerAuthHeaderName); got != peerAuthValUnauthorized {
		t.Fatalf("invalid token %s = %q, want %q", peerAuthHeaderName, got, peerAuthValUnauthorized)
	}
	if got := respBad.Header.Get(peerHubIDHeaderName); got != hubAID {
		t.Fatalf("invalid token %s = %q, want %q", peerHubIDHeaderName, got, hubAID)
	}

	// Missing Authorization header -> 401 with anti-spoofing headers.
	respNoAuth, err := hubB.client.Get(hubA.http.URL + "/api/peer/ping")
	if err != nil {
		t.Fatalf("missing auth ping: %v", err)
	}
	respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized || respNoAuth.Header.Get(peerAuthHeaderName) != peerAuthValUnauthorized || respNoAuth.Header.Get(peerHubIDHeaderName) != hubAID {
		t.Fatalf("missing auth headers mismatch: status=%d auth=%q hub=%q", respNoAuth.StatusCode, respNoAuth.Header.Get(peerAuthHeaderName), respNoAuth.Header.Get(peerHubIDHeaderName))
	}

	// Canceled request context -> 503 (never 401).
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctxRes := hubA.sup.peers.AuthenticateContext(canceledCtx, outTokBToA, peerAuthPing)
	if ctxRes.statusCode != http.StatusServiceUnavailable {
		t.Fatalf("canceled ctx AuthenticateContext = %d (%s), want 503", ctxRes.statusCode, ctxRes.errMsg)
	}

	// Simulate transient roDB failure (closed read-only handle / SQLITE_BUSY / locked error)
	// while primary write db remains intact: Authenticate MUST use roDB and return 503, NEVER 401!
	brokenRO, err := sql.Open("sqlite", t.TempDir()+"/broken-ro.db")
	if err != nil {
		t.Fatalf("open broken roDB: %v", err)
	}
	_ = brokenRO.Close()
	origRO := hubA.sup.peers.roDB
	hubA.sup.peers.roDB = brokenRO
	defer func() { hubA.sup.peers.roDB = origRO }()

	reqTransient, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/ping", nil)
	reqTransient.Header.Set("Authorization", "Bearer "+outTokBToA)
	resp503, err := hubB.client.Do(reqTransient)
	if err != nil {
		t.Fatalf("transient roDB ping: %v", err)
	}
	resp503.Body.Close()
	if resp503.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("transient roDB error status = %d, want 503 (never 401)", resp503.StatusCode)
	}
	if got := resp503.Header.Get(peerAuthHeaderName); got != "" {
		t.Fatalf("503 transient error must not set %s, got %q", peerAuthHeaderName, got)
	}

	// Restore roDB and verify revoked_by_peer row with lingering hash emits X-Collie-Auth: peer_revoked.
	hubA.sup.peers.roDB = origRO
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET status='revoked_by_peer' WHERE id=?`, peerBOnA); err != nil {
		t.Fatal(err)
	}
	reqRev, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/ping", nil)
	reqRev.Header.Set("Authorization", "Bearer "+outTokBToA)
	respRev, err := hubB.client.Do(reqRev)
	if err != nil {
		t.Fatalf("revoked row ping: %v", err)
	}
	respRev.Body.Close()
	if respRev.StatusCode != http.StatusUnauthorized || respRev.Header.Get(peerAuthHeaderName) != peerAuthValRevoked || respRev.Header.Get(peerHubIDHeaderName) != hubAID {
		t.Fatalf("revoked row expected 401 peer_revoked + hub_id, got status=%d auth=%q hub=%q",
			respRev.StatusCode, respRev.Header.Get(peerAuthHeaderName), respRev.Header.Get(peerHubIDHeaderName))
	}

	// Fallback when roDB == nil: Authenticate seamlessly falls back to pm.db.
	hubA.sup.peers.roDB = nil
	hubA.sup.roDB = nil
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET status='active' WHERE id=?`, peerBOnA); err != nil {
		t.Fatal(err)
	}
	okRes := hubA.sup.peers.Authenticate(outTokBToA, peerAuthPing)
	if okRes.statusCode != http.StatusOK || okRes.peer == nil || okRes.peer.ID != peerBOnA {
		t.Fatalf("nil roDB fallback failed: %+v", okRes)
	}
}

//  2. Mismatched X-Collie-Hub-ID or non-Collie proxy/gateway 401 falls back to remaining p.Addrs
//     and never degrades credentials; legacy headerless Collie JSON 401 still participates in 3-strike backoff.
func TestPeer401AntiSpoofMultiAddrFallbackAndLegacyCompat(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "MultiAddrA")
	hubB := newTestPeerHub(t, "MultiAddrB")
	peerBOnA, _ := pairDirectForRootcauseTest(t, hubA, hubB)

	// Fake candidate 1: wrong Collie hub returning 401 with mismatched X-Collie-Hub-ID.
	wrongHubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(peerAuthHeaderName, peerAuthValUnauthorized)
		w.Header().Set(peerHubIDHeaderName, "hub_someone_else")
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
	}))
	defer wrongHubSrv.Close()

	// Fake candidate 2: non-Collie proxy / SSO gateway returning HTML 401 with WWW-Authenticate.
	proxy401Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("WWW-Authenticate", `Basic realm="CorpProxy"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html><body>401 Proxy Auth Required</body></html>"))
	}))
	defer proxy401Srv.Close()

	// Put both bogus candidates BEFORE the real hubB URL.
	addrsJSON, _ := json.Marshal([]string{wrongHubSrv.URL, proxy401Srv.URL, hubB.http.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerBOnA); err != nil {
		t.Fatal(err)
	}

	// PingPeer must skip wrongHubSrv & proxy401Srv, succeed on hubB, and promote hubB to primary addr!
	pingRes, pingCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
	if pingCode != http.StatusOK || !pingRes.OK || pingRes.Addr != hubB.http.URL {
		t.Fatalf("PingPeer must fall back past mismatched/proxy 401 to real hubB: code=%d res=%+v", pingCode, pingRes)
	}
	pAfterPing, _ := hubA.sup.peers.GetPeer(peerBOnA)
	if pAfterPing == nil || pAfterPing.Status != "active" || len(pAfterPing.Addrs) == 0 || pAfterPing.Addrs[0] != hubB.http.URL {
		t.Fatalf("real hubB must be promoted to primary addr and stay active: %+v", pAfterPing)
	}

	// Same check for SendToPeer: put bogus candidates first again -> SendToPeer falls back to hubB.
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerBOnA); err != nil {
		t.Fatal(err)
	}
	sendRes, sendCode, sendErr := hubA.sup.peers.SendToPeer(context.Background(), peerBOnA, PeerSendRequest{
		TopicID:       "fallback-send",
		Kind:          "fyi",
		Subject:       "Fallback works",
		Body:          "Delivered via secondary addr",
		Confirm:       true,
		ApprovalToken: hubA.approveSend(),
	}, hubA.token)
	if sendErr != nil || sendCode != http.StatusOK || sendRes.Addr != hubB.http.URL {
		t.Fatalf("SendToPeer fallback failed: code=%d err=%v res=%+v", sendCode, sendErr, sendRes)
	}

	// When ALL candidates are non-Collie proxy / wrong-hub 401s (even 5 times), peer MUST NOT degrade to auth_failed or revoked_by_peer!
	hubA.sup.peers.authFailMinGap = -1
	onlyBadAddrs, _ := json.Marshal([]string{wrongHubSrv.URL, proxy401Srv.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(onlyBadAddrs), peerBOnA); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		res, _ := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
		if res.OK || res.Degraded {
			t.Fatalf("proxy/mismatch 401 attempt %d must not degrade peer: %+v", i+1, res)
		}
	}
	pProxy, _ := hubA.sup.peers.GetPeer(peerBOnA)
	if pProxy == nil || pProxy.Status != "active" || pProxy.InboundHash == "" || hubA.sup.secrets.GetKey("peer:"+peerBOnA, "outbound_token") == "" {
		t.Fatalf("proxy/mismatch 401 must keep status=active and preserve keys: %+v", pProxy)
	}

	// Legacy un-upgraded Collie Hub: no X-Collie-Auth / no X-Collie-Hub-ID, exact JSON {"error":"unauthorized"}.
	legacy401Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
	}))
	defer legacy401Srv.Close()

	legacyAddrs, _ := json.Marshal([]string{legacy401Srv.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(legacyAddrs), peerBOnA); err != nil {
		t.Fatal(err)
	}
	// 1st & 2nd strikes keep active; 3rd strike degrades to auth_failed (keys preserved).
	for i := 1; i <= 2; i++ {
		res, _ := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
		if res.Degraded || res.Status != "active" {
			t.Fatalf("legacy 401 strike %d should not degrade yet: %+v", i, res)
		}
	}
	res3, _ := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
	if !res3.Degraded || res3.Status != "auth_failed" {
		t.Fatalf("legacy 401 strike 3 must degrade to auth_failed: %+v", res3)
	}
	pLegacy, _ := hubA.sup.peers.GetPeer(peerBOnA)
	if pLegacy == nil || pLegacy.Status != "auth_failed" || pLegacy.RevokedReason != peerReasonPing401 || pLegacy.InboundHash == "" || hubA.sup.secrets.GetKey("peer:"+peerBOnA, "outbound_token") == "" {
		t.Fatalf("legacy 401 auth_failed must preserve keys and record ping_401: %+v", pLegacy)
	}
}

//  3. 3-strike backed-off 401 -> auth_failed (preserving keys), min-gap burst protection,
//     broadcast_401 tracking, and automatic self-healing via inbound request, ping, and pull_client slow-probe.
func TestPeerAuthFailedSelfHealingViaInboundPingAndPull(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	t.Run("direct_burst_guard_broadcast_and_inbound_ping_self_heal", func(t *testing.T) {
		t.Parallel()
		hubA := newTestPeerHub(t, "HealA")
		hubB := newTestPeerHub(t, "HealB")
		peerBOnA, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)

		// Put peerBOnA into a circle to also verify broadcast_401 and circle preservation.
		circle, code, err := hubA.sup.peers.CreateCircle("CoreSquad", "core-squad", "ops", []string{peerBOnA})
		if err != nil || code != http.StatusOK || circle == nil {
			t.Fatalf("CreateCircle: code=%d err=%v", code, err)
		}

		// Use controllable clock on hubA to verify backoff min-gap guards against same-moment bursts.
		curTime := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
		hubA.sup.peers.nowFn = func() time.Time { return curTime }
		hubA.sup.peers.authFailMinGap = 2 * time.Second

		// Temporarily break A's token hash on B so B returns confirmed 401.
		pAOnBOrig, _ := hubB.sup.peers.GetPeer(peerAOnB)
		origInboundHashOnB := pAOnBOrig.InboundHash
		origInboundHashOnA := func() string {
			p, _ := hubA.sup.peers.GetPeer(peerBOnA)
			return p.InboundHash
		}()
		origOutTokOnA := hubA.sup.secrets.GetKey("peer:"+peerBOnA, "outbound_token")

		if _, err := hubB.sup.db.Exec(`UPDATE peers SET inbound_hash='temp-mismatch' WHERE id=?`, peerAOnB); err != nil {
			t.Fatal(err)
		}

		// 3 pings within 100ms (same transient blip) must count as ONLY 1 strike!
		for i := 0; i < 3; i++ {
			res, _ := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
			if res.Degraded {
				t.Fatalf("burst ping %d within minGap must not degrade: %+v", i, res)
			}
			curTime = curTime.Add(50 * time.Millisecond)
		}
		pAfterBurst, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pAfterBurst.Status != "active" {
			t.Fatalf("status after burst = %q, want active", pAfterBurst.Status)
		}

		// Advance clock past minGap -> strike 2 via PingPeer (still active).
		curTime = curTime.Add(5 * time.Second)
		res2, _ := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
		if res2.Degraded || res2.Status != "active" {
			t.Fatalf("strike 2 must keep active: %+v", res2)
		}

		// Advance clock past minGap -> strike 3 via SendToCircle (broadcast_401) -> degrades to auth_failed!
		curTime = curTime.Add(5 * time.Second)
		bcPrev, prevCode, prevErr := hubA.sup.peers.SendToCircle(context.Background(), circle.ID, PeerCircleSendRequest{
			TopicID: "ops",
			Kind:    "fyi",
			Subject: "Broadcast check",
			Body:    "Testing broadcast 401",
			Preview: true,
		}, hubA.token)
		if prevErr != nil || prevCode != http.StatusOK || bcPrev.PayloadSHA256 == "" {
			t.Fatalf("SendToCircle preview: code=%d err=%v res=%+v", prevCode, prevErr, bcPrev)
		}
		bcTok := issueAndActivateBroadcastApproval(t, hubA.sup, circle.ID, bcPrev.PayloadSHA256)
		bcRes, bcCode, bcErr := hubA.sup.peers.SendToCircle(context.Background(), circle.ID, PeerCircleSendRequest{
			TopicID:       "ops",
			Kind:          "fyi",
			Subject:       "Broadcast check",
			Body:          "Testing broadcast 401",
			Confirm:       true,
			ApprovalToken: bcTok,
		}, hubA.token)
		if bcErr == nil || bcCode != http.StatusBadGateway || bcRes.FailedCount != 1 {
			t.Fatalf("SendToCircle expected 502 with 1 failed recipient: code=%d err=%v res=%+v", bcCode, bcErr, bcRes)
		}

		pFailed, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pFailed == nil || pFailed.Status != "auth_failed" {
			t.Fatalf("expected status=auth_failed after 3rd backed-off 401, got %+v", pFailed)
		}
		if pFailed.RevokedReason != peerReasonBroadcast401 || !strings.Contains(pFailed.LastError, hubB.http.URL) || pFailed.LastErrorAt == 0 {
			t.Fatalf("expected revoked_reason=broadcast_401 + triggering addr in last_error: %+v", pFailed)
		}
		if pFailed.InboundHash != origInboundHashOnA {
			t.Fatalf("auth_failed MUST preserve inbound_hash")
		}
		if gotTok := hubA.sup.secrets.GetKey("peer:"+peerBOnA, "outbound_token"); gotTok != origOutTokOnA {
			t.Fatalf("auth_failed MUST preserve outbound_token")
		}

		// Verify /api/super/peers API surfaces last_error, last_error_at, revoked_reason, and summary.auth_failed.
		_, rawAPI := hubA.doOwner("GET", "/api/super/peers", nil)
		var apiResp struct {
			Peers   []PeerView   `json:"peers"`
			Summary PeersSummary `json:"summary"`
		}
		if err := json.Unmarshal(rawAPI, &apiResp); err != nil {
			t.Fatalf("decode /api/super/peers: %v", err)
		}
		if apiResp.Summary.AuthFailed != 1 || apiResp.Summary.Revoked != 0 {
			t.Fatalf("summary expected auth_failed=1 revoked=0, got %+v", apiResp.Summary)
		}
		if len(apiResp.Peers) != 1 || apiResp.Peers[0].RevokedReason != peerReasonBroadcast401 || apiResp.Peers[0].LastError == "" || apiResp.Peers[0].LastErrorAt == nil {
			t.Fatalf("API peer view missing observability fields: %+v", apiResp.Peers)
		}

		// Self-heal path A: valid inbound request from B while A is auth_failed -> A heals back to active!
		pingFromB, codeFromB := hubB.sup.peers.PingPeer(context.Background(), peerAOnB)
		if codeFromB != http.StatusOK || !pingFromB.OK {
			t.Fatalf("valid inbound ping from B to auth_failed A must succeed: code=%d res=%+v", codeFromB, pingFromB)
		}
		pHealedInbound, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pHealedInbound == nil || pHealedInbound.Status != "active" || pHealedInbound.LastError != "" || pHealedInbound.LastErrorAt != 0 || pHealedInbound.RevokedReason != "" {
			t.Fatalf("inbound valid request must auto-heal auth_failed -> active & clear errors: %+v", pHealedInbound)
		}

		// Self-heal path B: put A into auth_failed again, restore B's inbound hash, then A runs PingPeer -> heals!
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET status='auth_failed', last_error='HTTP 401 (ping_401) @ http://stale', last_error_at=?, revoked_reason='ping_401' WHERE id=?`, curTime.Unix(), peerBOnA); err != nil {
			t.Fatal(err)
		}
		if _, err := hubB.sup.db.Exec(`UPDATE peers SET inbound_hash=? WHERE id=?`, origInboundHashOnB, peerAOnB); err != nil {
			t.Fatal(err)
		}
		// Also verify PATCH addrs works on auth_failed peer (not blocked with 409!).
		patchResp, patchRaw := hubA.doOwner("PATCH", "/api/super/peers/"+peerBOnA, map[string]any{"addrs": []string{hubB.http.URL}})
		if patchResp.StatusCode != http.StatusOK {
			t.Fatalf("PATCH addrs on auth_failed peer must succeed, got %d %s", patchResp.StatusCode, patchRaw)
		}
		healPing, healCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
		if healCode != http.StatusOK || !healPing.OK || healPing.Status != "active" {
			t.Fatalf("PingPeer on auth_failed after recovery must auto-heal: code=%d res=%+v", healCode, healPing)
		}
		pHealedPing, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pHealedPing == nil || pHealedPing.Status != "active" || pHealedPing.LastError != "" || pHealedPing.RevokedReason != "" {
			t.Fatalf("PingPeer auto-heal did not clear DB state: %+v", pHealedPing)
		}
	})

	t.Run("pull_client_3x_401_auth_failed_preserves_token_and_auto_heals_on_204", func(t *testing.T) {
		t.Parallel()
		hubA, hubB, peerBOnA, peerAOnB := setupPullPair(t, true)
		hubB.sup.peers.authFailMinGap = -1
		hubB.sup.peers.authFailBackoffBase = 15 * time.Millisecond
		hubB.sup.peers.pollAuthFailedInterval = 30 * time.Millisecond
		hubB.sup.peers.pollWaitSec = 1

		origOutTok := hubB.sup.secrets.GetKey("peer:"+peerAOnB.ID, "outbound_token")
		pBOnAOrig, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		origHashOnA := pBOnAOrig.InboundHash

		// Start B's poller and let the initial pull activation complete so B is truly active
		// before inducing 401s (pending_outgoing must never degrade to auth_failed).
		hubB.sup.peers.Start(context.Background())
		waitPeerPullCond(t, 4*time.Second, "pull_client activates before 401 fault injection", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "active"
		})

		// Temporarily mismatch B's inbound hash on A so /api/peer/poll returns confirmed 401.
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET inbound_hash='temp-pull-mismatch' WHERE id=?`, peerBOnA.ID); err != nil {
			t.Fatal(err)
		}

		// Wait until B transitions to auth_failed with reason=poll_401 (NOT revoked_by_peer, NOT reason="revoked").
		waitPeerPullCond(t, 4*time.Second, "pull_client degrades to auth_failed after 3x 401", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "auth_failed" && p.RevokedReason == peerReasonPoll401
		})
		if gotTok := hubB.sup.secrets.GetKey("peer:"+peerAOnB.ID, "outbound_token"); gotTok != origOutTok {
			t.Fatalf("pull_client auth_failed must preserve outbound_token")
		}
		if hubB.sup.peers.activePollerCount() != 1 {
			t.Fatalf("pull_client poller must remain alive in slow-probe mode during auth_failed, got %d", hubB.sup.peers.activePollerCount())
		}

		// Restore hash on A -> B's slow poller gets 204/200 and auto-heals back to active!
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET inbound_hash=? WHERE id=?`, origHashOnA, peerBOnA.ID); err != nil {
			t.Fatal(err)
		}
		waitPeerPullCond(t, 4*time.Second, "pull_client auto-heals back to active on 204/200", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "active" && p.LastError == "" && p.RevokedReason == ""
		})
	})
}

// 4) Explicit /api/peer/revoke and confirmed 403 blocked still wipe keys and enter revoked_by_peer with accurate reason.
func TestPeerExplicitRevokeAnd403BlockedStillWipeKeys(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "RevA")
	hubB := newTestPeerHub(t, "RevB")
	hubC := newTestPeerHub(t, "RevC")
	peerBOnA, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)
	peerCOnA, peerAOnC := pairDirectForRootcauseTest(t, hubA, hubC)

	// A: Hub B explicitly revokes Hub A -> sends POST /api/peer/revoke -> Hub A wipes keys, sets revoked_by_peer + remote_revoke.
	if _, code, err := hubB.sup.peers.RevokePeer(context.Background(), peerAOnB, false); err != nil || code != http.StatusOK {
		t.Fatalf("RevokePeer B->A: code=%d err=%v", code, err)
	}
	waitPeerPullCond(t, 3*time.Second, "Hub A receives explicit remote revoke", func() bool {
		p, _ := hubA.sup.peers.GetPeer(peerBOnA)
		return p != nil && p.Status == "revoked_by_peer" && p.RevokedReason == peerReasonRemoteRevoke
	})
	pRev, _ := hubA.sup.peers.GetPeer(peerBOnA)
	if pRev.InboundHash != "" || hubA.sup.secrets.GetKey("peer:"+peerBOnA, "outbound_token") != "" {
		t.Fatalf("explicit revoke must wipe inbound_hash & outbound_token: %+v", pRev)
	}

	// B: Hub C blocks Hub A while Hub A isn't notified (simulate offline block by inserting into peer_blocklist directly),
	//    then Hub A pings Hub C -> confirmed 403 peer_blocked -> Hub A wipes keys, sets revoked_by_peer + remote_blocked.
	pAOnC, _ := hubC.sup.peers.GetPeer(peerAOnC)
	if _, err := hubC.sup.db.Exec(`INSERT INTO peer_blocklist(hub_id, name, blocked_at, token_hash) VALUES(?,?,?,?)`,
		pAOnC.HubID, pAOnC.Name, time.Now().Unix(), pAOnC.InboundHash); err != nil {
		t.Fatal(err)
	}
	if _, err := hubC.sup.db.Exec(`DELETE FROM peers WHERE id=?`, peerAOnC); err != nil {
		t.Fatal(err)
	}
	pingBlk, codeBlk := hubA.sup.peers.PingPeer(context.Background(), peerCOnA)
	if codeBlk != http.StatusOK || pingBlk.OK || !pingBlk.Degraded || pingBlk.Status != "revoked_by_peer" {
		t.Fatalf("403 blocked ping must degrade to revoked_by_peer: code=%d res=%+v", codeBlk, pingBlk)
	}
	pBlk, _ := hubA.sup.peers.GetPeer(peerCOnA)
	if pBlk == nil || pBlk.Status != "revoked_by_peer" || pBlk.RevokedReason != peerReasonRemoteBlocked || pBlk.InboundHash != "" || hubA.sup.secrets.GetKey("peer:"+peerCOnA, "outbound_token") != "" {
		t.Fatalf("403 blocked must wipe keys and record remote_blocked: %+v", pBlk)
	}
}

//  5. One-sided failure re-pair (both directions + pull mode) never hits 409 Conflict
//     and preserves local name, note, mode, auto_approve_send, and Pal Circle membership!
func TestPeerOneSidedRepairNo409PreservesNoteModeAutoApproveAndCircles(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	setupRichPair := func(t *testing.T) (hubA, hubB *testPeerHub, peerBOnA, peerAOnB string) {
		t.Helper()
		hubA = newTestPeerHub(t, "RepairA")
		hubB = newTestPeerHub(t, "RepairB")
		peerBOnA, peerAOnB = pairDirectForRootcauseTest(t, hubA, hubB)

		// Customize both sides: custom name, note, mode, auto_approve_send, and circle membership.
		nameOnA, noteOnA, modeOnA := "Bob自定义名", "核心后端搭档", "propose"
		autoTrue := true
		if _, _, code, err := hubA.sup.peers.UpdatePeerWithOptions(context.Background(), peerBOnA, peerUpdateOptions{
			Name: &nameOnA, Note: &noteOnA, Mode: &modeOnA, AutoApproveSend: &autoTrue,
		}); err != nil || code != http.StatusOK {
			t.Fatalf("customize A->B: code=%d err=%v", code, err)
		}
		if _, code, err := hubA.sup.peers.CreateCircle("SquadA", "squad-a", "release", []string{peerBOnA}); err != nil || code != http.StatusOK {
			t.Fatalf("CreateCircle A: code=%d err=%v", code, err)
		}

		nameOnB, noteOnB, modeOnB := "Alice自定义名", "核心算法搭档", "notify"
		if _, _, code, err := hubB.sup.peers.UpdatePeerWithOptions(context.Background(), peerAOnB, peerUpdateOptions{
			Name: &nameOnB, Note: &noteOnB, Mode: &modeOnB, AutoApproveSend: &autoTrue,
		}); err != nil || code != http.StatusOK {
			t.Fatalf("customize B->A: code=%d err=%v", code, err)
		}
		if _, code, err := hubB.sup.peers.CreateCircle("SquadB", "squad-b", "sync", []string{peerAOnB}); err != nil || code != http.StatusOK {
			t.Fatalf("CreateCircle B: code=%d err=%v", code, err)
		}
		return hubA, hubB, peerBOnA, peerAOnB
	}

	assertBothHealthyAndPreserved := func(t *testing.T, hubA, hubB *testPeerHub, peerBOnA, peerAOnB string, expectAutoOnA bool) {
		t.Helper()
		pA, _ := hubA.sup.peers.GetPeer(peerBOnA)
		pB, _ := hubB.sup.peers.GetPeer(peerAOnB)
		if pA == nil || pA.Status != "active" || pA.Name != "Bob自定义名" || pA.Note != "核心后端搭档" || pA.Mode != "propose" || pA.AutoApproveSend != expectAutoOnA {
			t.Fatalf("A peer state not preserved after re-pair: %+v (want auto=%v)", pA, expectAutoOnA)
		}
		if pB == nil || pB.Status != "active" || pB.Name != "Alice自定义名" || pB.Note != "核心算法搭档" || pB.Mode != "notify" || !pB.AutoApproveSend {
			t.Fatalf("B peer state not preserved after re-pair: %+v", pB)
		}
		cA, err := hubA.sup.peers.GetCircle("squad-a")
		if err != nil || cA == nil || len(cA.MemberIDs) != 1 || cA.MemberIDs[0] != peerBOnA {
			t.Fatalf("A circle membership lost after re-pair: %+v err=%v", cA, err)
		}
		cB, err := hubB.sup.peers.GetCircle("squad-b")
		if err != nil || cB == nil || len(cB.MemberIDs) != 1 || cB.MemberIDs[0] != peerAOnB {
			t.Fatalf("B circle membership lost after re-pair: %+v err=%v", cB, err)
		}
		// Bidirectional ping works with fresh credentials.
		if res, code := hubA.sup.peers.PingPeer(context.Background(), peerBOnA); code != http.StatusOK || !res.OK {
			t.Fatalf("ping A->B after re-pair failed: code=%d res=%+v", code, res)
		}
		if res, code := hubB.sup.peers.PingPeer(context.Background(), peerAOnB); code != http.StatusOK || !res.OK {
			t.Fatalf("ping B->A after re-pair failed: code=%d res=%+v", code, res)
		}
	}

	t.Run("direction1_broken_A_pastes_active_B_invite", func(t *testing.T) {
		t.Parallel()
		hubA, hubB, peerBOnA, peerAOnB := setupRichPair(t)

		// Put A in auth_failed (preserves auto_approve_send) while B stays active.
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET status='auth_failed', last_error='HTTP 401', revoked_reason='poll_401' WHERE id=?`, peerBOnA); err != nil {
			t.Fatal(err)
		}

		// B generates card; A calls PairWithInvite (hits B's AcceptPair where B is active -> MUST NOT 409!).
		_, rawInvB := hubB.doOwner("POST", "/api/super/peers/invite", map[string]any{})
		var invB PeerInviteResult
		_ = json.Unmarshal(rawInvB, &invB)

		resp, raw := hubA.doOwner("POST", "/api/super/peers/pair", map[string]any{"invite_code": invB.InviteCode})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("A re-pair with active B hit %d (want 200, no 409): %s", resp.StatusCode, raw)
		}

		// B approves re-pair request (without passing overrides -> preserves existing name/note/mode/auto_approve_send).
		appResp, appRaw := hubB.doOwner("POST", "/api/super/peers/"+peerAOnB+"/approve", map[string]any{})
		if appResp.StatusCode != http.StatusOK {
			t.Fatalf("B approve re-pair failed: %d %s", appResp.StatusCode, appRaw)
		}

		assertBothHealthyAndPreserved(t, hubA, hubB, peerBOnA, peerAOnB, true)
	})

	t.Run("direction2_active_B_pastes_revoked_A_invite", func(t *testing.T) {
		t.Parallel()
		hubA, hubB, peerBOnA, peerAOnB := setupRichPair(t)

		// Put A in revoked_by_peer (wipes keys & auto_approve_send on A) while B stays active.
		pBOnA, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if err := hubA.sup.peers.HandleRemoteRevoke(pBOnA, "revoked"); err != nil {
			t.Fatal(err)
		}

		// A shares A's invite link (the exact "复制邀请链接重配" button flow); B (still active!) pastes A's invite.
		_, rawInvA := hubA.doOwner("POST", "/api/super/peers/invite", map[string]any{})
		var invA PeerInviteResult
		_ = json.Unmarshal(rawInvA, &invA)

		resp, raw := hubB.doOwner("POST", "/api/super/peers/pair", map[string]any{"invite_code": invA.InviteCode})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("active B re-pair with revoked A hit %d (want 200, no 409): %s", resp.StatusCode, raw)
		}

		appResp, appRaw := hubA.doOwner("POST", "/api/super/peers/"+peerBOnA+"/approve", map[string]any{})
		if appResp.StatusCode != http.StatusOK {
			t.Fatalf("A approve re-pair failed: %d %s", appResp.StatusCode, appRaw)
		}

		assertBothHealthyAndPreserved(t, hubA, hubB, peerBOnA, peerAOnB, false)
	})

	t.Run("pull_mode_broken_client_repairs_with_active_server", func(t *testing.T) {
		t.Parallel()
		hubA, hubB, peerBOnA, peerAOnB := setupPullPair(t, true)
		hubB.sup.peers.Start(context.Background())
		waitPeerPullCond(t, 4*time.Second, "pull client initially active", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "active"
		})
		noteB, modeB := "拉取端备注", "propose"
		autoTrue := true
		if _, _, code, err := hubB.sup.peers.UpdatePeerWithOptions(context.Background(), peerAOnB.ID, peerUpdateOptions{
			Note: &noteB, Mode: &modeB, AutoApproveSend: &autoTrue,
		}); err != nil || code != http.StatusOK {
			t.Fatalf("customize pull client: code=%d err=%v", code, err)
		}
		noteA, modeA := "服务端备注", "notify"
		if _, _, code, err := hubA.sup.peers.UpdatePeerWithOptions(context.Background(), peerBOnA.ID, peerUpdateOptions{
			Note: &noteA, Mode: &modeA, AutoApproveSend: &autoTrue,
		}); err != nil || code != http.StatusOK {
			t.Fatalf("customize pull server: code=%d err=%v", code, err)
		}

		// Simulate B degraded to auth_failed while A stays active.
		if _, err := hubB.sup.db.Exec(`UPDATE peers SET status='auth_failed', revoked_reason='poll_401' WHERE id=?`, peerAOnB.ID); err != nil {
			t.Fatal(err)
		}

		invA, err := hubA.sup.peers.CreateInvite("advise", []string{hubA.http.URL})
		if err != nil {
			t.Fatalf("CreateInvite: %v", err)
		}
		// B re-pairs with A in pull mode (no 409!).
		vB, code, err := hubB.sup.peers.PairWithInvite(context.Background(), invA.InviteCode, "", "", nil)
		if err != nil || code != http.StatusOK || vB == nil || vB.Status != "pending_outgoing" {
			t.Fatalf("pull client re-pair failed: code=%d err=%v view=%+v", code, err, vB)
		}
		// A approves -> enqueues activate event -> B's restarted poller converges to active.
		if _, appCode, appErr := hubA.sup.peers.ApprovePeer(context.Background(), peerBOnA.ID, "", "", nil, []string{hubA.http.URL}); appErr != nil || appCode != http.StatusOK {
			t.Fatalf("pull server approve re-pair failed: code=%d err=%v", appCode, appErr)
		}
		waitPeerPullCond(t, 4*time.Second, "pull client re-pair converged to active", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "active"
		})
		pA, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		pB, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
		if pA.Note != noteA || pA.Mode != modeA || !pA.AutoApproveSend {
			t.Fatalf("pull server state lost on re-pair: %+v", pA)
		}
		if pB.Note != noteB || pB.Mode != modeB || !pB.AutoApproveSend {
			t.Fatalf("pull client state lost on re-pair: %+v", pB)
		}
	})
}

// 6) Verify SQLite schema migration adds last_error / last_error_at / revoked_reason cleanly on legacy DBs.
func TestPeerObservabilityColumnsMigration(t *testing.T) {
	t.Parallel()
	dbPath := t.TempDir() + "/legacy.db"
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`CREATE TABLE peers (
		id TEXT PRIMARY KEY,
		hub_id TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		addrs TEXT NOT NULL DEFAULT '[]',
		mode TEXT NOT NULL DEFAULT 'advise',
		status TEXT NOT NULL DEFAULT 'active',
		inbound_hash TEXT NOT NULL DEFAULT '',
		protocol_ver INTEGER NOT NULL DEFAULT 1,
		last_ok_at INTEGER NOT NULL DEFAULT 0,
		last_active_at INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);`)
	if err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	db, err := openDB(dbPath)
	if err != nil {
		t.Fatalf("openDB migrate legacy peers table: %v", err)
	}
	defer db.Close()

	for _, col := range []string{"last_error", "last_error_at", "revoked_reason"} {
		ok, err := tableHasColumn(db, "peers", col)
		if err != nil || !ok {
			t.Fatalf("expected migrated peers.%s column, ok=%v err=%v", col, ok, err)
		}
	}
}

// 7) Verify pull_client multi-addr fallback skips a wrong-hub 401 candidate and connects to real pull_server.
func TestPeerPullClientMultiAddrSkipsMismatch401(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA, hubB, _, peerAOnB := setupPullPair(t, true)
	var wrongHits atomic.Int32
	wrongSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrongHits.Add(1)
		w.Header().Set(peerAuthHeaderName, peerAuthValUnauthorized)
		w.Header().Set(peerHubIDHeaderName, "hub_wrong_pull_target")
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
	}))
	defer wrongSrv.Close()

	addrsJSON, _ := json.Marshal([]string{wrongSrv.URL, hubA.http.URL})
	if _, err := hubB.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerAOnB.ID); err != nil {
		t.Fatal(err)
	}
	hubB.sup.peers.pollWaitSec = 1
	hubB.sup.peers.Start(context.Background())

	waitPeerPullCond(t, 4*time.Second, "pull_client skips wrong-hub 401 and promotes real hubA", func() bool {
		p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
		return wrongHits.Load() >= 1 && p != nil && p.Status == "active" && len(p.Addrs) > 0 && p.Addrs[0] == hubA.http.URL
	})
}

//  8. R1 Blocker #1: AcceptPair for an existing online peer (active / paused / pull_server)
//     stages into peer_pending_repairs WITHOUT modifying live status, inbound_hash, addrs,
//     outbound_token, outbox, or Pal Circles before Approve; RejectPeer discards ONLY the
//     staged renewal and never deletes the online peer or prunes its circles.
func TestPeerStagedRepairNonDestructiveBeforeApproveAndSafeReject(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	t.Run("active_direct_peer_untouched_before_approve_and_preserved_on_reject", func(t *testing.T) {
		t.Parallel()
		hubA := newTestPeerHub(t, "LiveA")
		hubB := newTestPeerHub(t, "LiveB")
		peerBOnA, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)

		nameOnB, noteOnB, modeOnB := "LiveA自定义", "线上主力备注", "propose"
		autoTrue := true
		if _, _, code, err := hubB.sup.peers.UpdatePeerWithOptions(context.Background(), peerAOnB, peerUpdateOptions{
			Name: &nameOnB, Note: &noteOnB, Mode: &modeOnB, AutoApproveSend: &autoTrue,
		}); err != nil || code != http.StatusOK {
			t.Fatalf("customize B->A: code=%d err=%v", code, err)
		}
		if _, code, err := hubB.sup.peers.CreateCircle("LiveSquad", "live-squad", "ops", []string{peerAOnB}); err != nil || code != http.StatusOK {
			t.Fatalf("CreateCircle: code=%d err=%v", code, err)
		}

		origPeer, _ := hubB.sup.peers.GetPeer(peerAOnB)
		origOutTok := hubB.sup.secrets.GetKey("peer:"+peerAOnB, "outbound_token")

		// Fake requester (e.g. spoofed or reinstalled node holding B's public card) posts AcceptPair with hubA's hub_id.
		stagedTokFromRequester := newPeerToken()
		fakeReqSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/peer/ping" && r.Header.Get("Authorization") == "Bearer "+stagedTokFromRequester {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		}))
		defer fakeReqSrv.Close()

		_, rawInvB := hubB.doOwner("POST", "/api/super/peers/invite", map[string]any{})
		var invB PeerInviteResult
		_ = json.Unmarshal(rawInvB, &invB)
		hubAID, _, _ := hubA.sup.peers.Identity()

		acceptBody, _ := json.Marshal(peerPairAcceptReq{
			Code:              invB.Code,
			HubID:             hubAID,
			HubName:           "SpoofedName",
			Bio:               "SpoofedBio",
			Addrs:             []string{fakeReqSrv.URL},
			OutboundTokenForA: stagedTokFromRequester,
			ProtocolVer:       peerProtocolVer,
			RequestApproval:   true,
		})
		accResp, err := hubA.client.Post(hubB.http.URL+"/api/peer/pair/accept", "application/json", bytes.NewReader(acceptBody))
		if err != nil {
			t.Fatalf("staged AcceptPair: %v", err)
		}
		accResp.Body.Close()
		if accResp.StatusCode != http.StatusOK {
			t.Fatalf("staged AcceptPair status = %d, want 200", accResp.StatusCode)
		}

		// BEFORE Approve: live peer on B MUST be 100% untouched!
		beforeApp, _ := hubB.sup.peers.GetPeer(peerAOnB)
		if beforeApp == nil || beforeApp.Status != "active" || beforeApp.InboundHash != origPeer.InboundHash ||
			len(beforeApp.Addrs) != len(origPeer.Addrs) || beforeApp.Addrs[0] != origPeer.Addrs[0] ||
			beforeApp.Name != nameOnB || beforeApp.Note != noteOnB || beforeApp.Mode != modeOnB || !beforeApp.AutoApproveSend {
			t.Fatalf("live peer was mutated before Approve: got %+v, want %+v", beforeApp, origPeer)
		}
		if gotTok := hubB.sup.secrets.GetKey("peer:"+peerAOnB, "outbound_token"); gotTok != origOutTok {
			t.Fatalf("live outbound_token was overwritten before Approve")
		}
		// Existing online Hub A MUST still be able to ping & send to Hub B while renewal awaits approval!
		if pingRes, pingCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA); pingCode != http.StatusOK || !pingRes.OK {
			t.Fatalf("live Hub A ping to Hub B broke before Approve: code=%d res=%+v", pingCode, pingRes)
		}
		if _, sendCode, sendErr := hubA.sup.peers.SendToPeer(context.Background(), peerBOnA, PeerSendRequest{
			TopicID: "still-live", Kind: "fyi", Subject: "Still online", Body: "Uninterrupted",
			Confirm: true, ApprovalToken: hubA.approveSend(),
		}, hubA.token); sendErr != nil || sendCode != http.StatusOK {
			t.Fatalf("live Hub A send to Hub B broke before Approve: code=%d err=%v", sendCode, sendErr)
		}
		// GET /api/super/peers surfaces pending_repair=true and summary.pending_incoming=1 while status stays active.
		_, rawList := hubB.doOwner("GET", "/api/super/peers", nil)
		var listResp struct {
			Peers   []PeerView   `json:"peers"`
			Summary PeersSummary `json:"summary"`
		}
		_ = json.Unmarshal(rawList, &listResp)
		if listResp.Summary.PendingIncoming != 1 || listResp.Summary.Active != 1 {
			t.Fatalf("expected active=1 pending_incoming=1 during staged repair, got %+v", listResp.Summary)
		}
		if len(listResp.Peers) != 1 || !listResp.Peers[0].PendingRepair || listResp.Peers[0].Status != "active" {
			t.Fatalf("expected peer view status=active pending_repair=true, got %+v", listResp.Peers)
		}

		// RejectPeer (even if block=true is passed!) MUST discard ONLY the staged renewal and NEVER delete/block the live peer or prune Pal Circles!
		blocked, rejCode, rejErr := hubB.sup.peers.RejectPeer(context.Background(), peerAOnB, true)
		if rejErr != nil || rejCode != http.StatusOK || blocked {
			t.Fatalf("RejectPeer staged renewal: blocked=%v code=%d err=%v", blocked, rejCode, rejErr)
		}
		if r, _ := hubB.sup.peers.getPendingRepair(peerAOnB); r != nil {
			t.Fatalf("staged renewal row must be deleted on RejectPeer: %+v", r)
		}
		if hubB.sup.secrets.GetKey("peer-repair:"+peerAOnB, "outbound_token") != "" {
			t.Fatalf("staged repair secret must be deleted on RejectPeer")
		}
		afterRej, _ := hubB.sup.peers.GetPeer(peerAOnB)
		if afterRej == nil || afterRej.Status != "active" || afterRej.InboundHash != origPeer.InboundHash ||
			afterRej.Name != nameOnB || afterRej.Note != noteOnB || afterRej.Mode != modeOnB || !afterRej.AutoApproveSend {
			t.Fatalf("live peer was damaged or deleted by RejectPeer: %+v", afterRej)
		}
		if hubB.sup.peers.IsHubBlocked(hubAID) {
			t.Fatalf("RejectPeer on staged renewal must never block live peer hub_id")
		}
		if gotTok := hubB.sup.secrets.GetKey("peer:"+peerAOnB, "outbound_token"); gotTok != origOutTok {
			t.Fatalf("live outbound_token damaged on RejectPeer")
		}
		circle, err := hubB.sup.peers.GetCircle("live-squad")
		if err != nil || circle == nil || len(circle.MemberIDs) != 1 || circle.MemberIDs[0] != peerAOnB {
			t.Fatalf("Pal Circle membership was pruned by RejectPeer on staged renewal: %+v err=%v", circle, err)
		}
		if pingRes, pingCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA); pingCode != http.StatusOK || !pingRes.OK {
			t.Fatalf("live Hub A ping after staged RejectPeer failed: code=%d res=%+v", pingCode, pingRes)
		}
	})

	t.Run("paused_peer_untouched_before_approve_and_preserved_on_reject", func(t *testing.T) {
		t.Parallel()
		hubA := newTestPeerHub(t, "PausedA")
		hubB := newTestPeerHub(t, "PausedB")
		_, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)

		pausedSt := "paused"
		if _, _, code, err := hubB.sup.peers.UpdatePeer(context.Background(), peerAOnB, nil, nil, &pausedSt, nil); err != nil || code != http.StatusOK {
			t.Fatalf("pause peer: code=%d err=%v", code, err)
		}
		origPeer, _ := hubB.sup.peers.GetPeer(peerAOnB)

		_, rawInvB := hubB.doOwner("POST", "/api/super/peers/invite", map[string]any{})
		var invB PeerInviteResult
		_ = json.Unmarshal(rawInvB, &invB)
		hubAID, _, _ := hubA.sup.peers.Identity()

		// Pull fallback renewal request for paused peer.
		acceptBody, _ := json.Marshal(peerPairAcceptReq{
			Code:               invB.Code,
			HubID:              hubAID,
			HubName:            "PausedA",
			AcceptPullFallback: true,
			ProtocolVer:        peerProtocolVer,
			RequestApproval:    true,
		})
		accResp, err := hubA.client.Post(hubB.http.URL+"/api/peer/pair/accept", "application/json", bytes.NewReader(acceptBody))
		if err != nil {
			t.Fatalf("AcceptPair on paused peer: %v", err)
		}
		accResp.Body.Close()
		if accResp.StatusCode != http.StatusOK {
			t.Fatalf("AcceptPair on paused peer status = %d, want 200", accResp.StatusCode)
		}

		// Before approve: status MUST stay paused & inbound_hash untouched!
		cur, _ := hubB.sup.peers.GetPeer(peerAOnB)
		if cur == nil || cur.Status != "paused" || cur.InboundHash != origPeer.InboundHash {
			t.Fatalf("paused peer modified before approve: %+v", cur)
		}
		// RejectPeer discards staged renewal and preserves paused peer intact!
		if _, code, err := hubB.sup.peers.RejectPeer(context.Background(), peerAOnB, false); err != nil || code != http.StatusOK {
			t.Fatalf("RejectPeer on paused staged renewal: code=%d err=%v", code, err)
		}
		after, _ := hubB.sup.peers.GetPeer(peerAOnB)
		if after == nil || after.Status != "paused" || after.InboundHash != origPeer.InboundHash {
			t.Fatalf("paused peer damaged after RejectPeer: %+v", after)
		}
	})

	t.Run("pull_server_outbox_isolated_before_approve_and_safe_reject_then_approve", func(t *testing.T) {
		t.Parallel()
		hubA, hubB, peerBOnA, peerAOnB := setupPullPair(t, true)
		hubB.sup.peers.Start(context.Background())
		waitPeerPullCond(t, 4*time.Second, "pull client active", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && p.Status == "active"
		})
		hubB.sup.peers.Stop(2 * time.Second)

		// Queue an offline message on pull_server A for B.
		if _, code, err := hubA.sup.peers.SendToPeer(context.Background(), peerBOnA.ID, PeerSendRequest{
			TopicID: "queued-important", Kind: "fyi", Subject: "Queued", Body: "Must stay intact before approve",
			Confirm: true, ApprovalToken: hubA.approveSend(),
		}, hubA.token); err != nil || code != http.StatusOK {
			t.Fatalf("enqueue message on A: code=%d err=%v", code, err)
		}
		origRow, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		origOutboxCount := countOutboxRows(t, hubA.sup.db, peerBOnA.ID)
		if origOutboxCount == 0 {
			t.Fatalf("expected queued outbox rows before renewal")
		}

		// Submit a staged pull renewal for B's hub_id.
		invA, err := hubA.sup.peers.CreateInvite("advise", []string{hubA.http.URL})
		if err != nil {
			t.Fatal(err)
		}
		hubBID, _, _ := hubB.sup.peers.Identity()
		accResp, accCode, accErr := hubA.sup.peers.AcceptPair(context.Background(), peerPairAcceptReq{
			Code:               invA.Code,
			HubID:              hubBID,
			HubName:            "ReinstalledB",
			AcceptPullFallback: true,
			RequestApproval:    true,
			ProtocolVer:        peerProtocolVer,
		}, []string{hubA.http.URL})
		if accErr != nil || accCode != http.StatusOK || accResp.OutboundTokenForB == "" {
			t.Fatalf("staged pull AcceptPair: code=%d err=%v resp=%+v", accCode, accErr, accResp)
		}
		stagedTok := accResp.OutboundTokenForB

		// BEFORE Approve: live row & outbox MUST be intact, and stagedTok has ZERO inbox/ack/outbox access!
		curRow, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		if curRow.Status != "active" || curRow.InboundHash != origRow.InboundHash || countOutboxRows(t, hubA.sup.db, peerBOnA.ID) != origOutboxCount {
			t.Fatalf("live pull_server row or outbox mutated before Approve: row=%+v outbox=%d", curRow, countOutboxRows(t, hubA.sup.db, peerBOnA.ID))
		}
		// Staged token on /api/peer/ping -> 403 peer_pending.
		reqPing, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/ping", nil)
		reqPing.Header.Set("Authorization", "Bearer "+stagedTok)
		rPing, err := hubB.client.Do(reqPing)
		if err != nil {
			t.Fatal(err)
		}
		rPing.Body.Close()
		if rPing.StatusCode != http.StatusForbidden {
			t.Fatalf("staged pull token /ping status = %d, want 403", rPing.StatusCode)
		}
		// Staged token on /api/peer/poll?wait=0 -> 204 (ZERO outbox leaked!).
		reqPoll0, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/poll?wait=0", nil)
		reqPoll0.Header.Set("Authorization", "Bearer "+stagedTok)
		rPoll0, err := hubB.client.Do(reqPoll0)
		if err != nil {
			t.Fatal(err)
		}
		rPoll0.Body.Close()
		if rPoll0.StatusCode != http.StatusNoContent {
			t.Fatalf("staged pull token /poll?wait=0 status = %d, want 204 (no outbox leak)", rPoll0.StatusCode)
		}
		// Staged token with ack -> 403 peer_pending.
		reqAck, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/poll?wait=0&ack=po_fake", nil)
		reqAck.Header.Set("Authorization", "Bearer "+stagedTok)
		rAck, err := hubB.client.Do(reqAck)
		if err != nil {
			t.Fatal(err)
		}
		rAck.Body.Close()
		if rAck.StatusCode != http.StatusForbidden {
			t.Fatalf("staged pull token /poll with ack status = %d, want 403", rAck.StatusCode)
		}

		// Reject staged pull renewal -> live peer & outbox MUST remain 100% intact!
		if _, code, err := hubA.sup.peers.RejectPeer(context.Background(), peerBOnA.ID, false); err != nil || code != http.StatusOK {
			t.Fatalf("RejectPeer staged pull renewal: code=%d err=%v", code, err)
		}
		afterRejRow, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		if afterRejRow == nil || afterRejRow.Status != "active" || afterRejRow.InboundHash != origRow.InboundHash || countOutboxRows(t, hubA.sup.db, peerBOnA.ID) != origOutboxCount {
			t.Fatalf("live pull_server row or outbox damaged after RejectPeer: row=%+v outbox=%d", afterRejRow, countOutboxRows(t, hubA.sup.db, peerBOnA.ID))
		}

		// Now submit a legitimate pull renewal and APPROVE -> staged poller wakes immediately and gets activate first!
		accResp2, accCode2, accErr2 := hubA.sup.peers.AcceptPair(context.Background(), peerPairAcceptReq{
			Code:               invA.Code,
			HubID:              hubBID,
			HubName:            "ReinstalledB",
			AcceptPullFallback: true,
			RequestApproval:    true,
			ProtocolVer:        peerProtocolVer,
		}, []string{hubA.http.URL})
		if accErr2 != nil || accCode2 != http.StatusOK || accResp2.OutboundTokenForB == "" {
			t.Fatalf("second staged pull AcceptPair: code=%d err=%v", accCode2, accErr2)
		}
		pollCh := make(chan peerPollResp, 1)
		pollErrCh := make(chan error, 1)
		go func() {
			req, _ := http.NewRequest(http.MethodGet, hubA.http.URL+"/api/peer/poll?wait=10", nil)
			req.Header.Set("Authorization", "Bearer "+accResp2.OutboundTokenForB)
			resp, err := hubB.client.Do(req)
			if err != nil {
				pollErrCh <- err
				return
			}
			defer resp.Body.Close()
			var pr peerPollResp
			_ = json.NewDecoder(resp.Body).Decode(&pr)
			pollCh <- pr
		}()
		waitPeerPullCond(t, 2*time.Second, "staged repair poll waiter registered", func() bool {
			hubA.sup.peers.mu.Lock()
			defer hubA.sup.peers.mu.Unlock()
			return hubA.sup.peers.pollWaiters[repairPollWaiterKey(peerBOnA.ID)] != nil
		})
		if _, appCode, appErr := hubA.sup.peers.ApprovePeer(context.Background(), peerBOnA.ID, "", "", nil, []string{hubA.http.URL}); appErr != nil || appCode != http.StatusOK {
			t.Fatalf("ApprovePeer staged pull renewal: code=%d err=%v", appCode, appErr)
		}
		select {
		case err := <-pollErrCh:
			t.Fatalf("staged poll failed: %v", err)
		case pr := <-pollCh:
			if len(pr.Events) == 0 || pr.Events[0].Type != "activate" {
				t.Fatalf("expected activate event first upon approving staged pull renewal, got %+v", pr.Events)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for staged pull waiter to wake on ApprovePeer")
		}
	})
}

//  9. R1 Blocker #2: recordInferredAuth401 & self-heal paths MUST strictly never
//     degrade `paused` or `pending_outgoing` (or `pending_incoming`/`blocked`) into
//     `auth_failed`, preventing silent bypass of pause or approval gates.
func TestPeerInferred401StrictStateMachineNoPausedOrPendingBypass(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	t.Run("paused_peer_never_degrades_or_silently_heals_to_active", func(t *testing.T) {
		t.Parallel()
		hubA := newTestPeerHub(t, "GateA")
		hubB := newTestPeerHub(t, "GateB")
		peerBOnA, peerAOnB := pairDirectForRootcauseTest(t, hubA, hubB)

		pausedSt := "paused"
		if _, _, code, err := hubA.sup.peers.UpdatePeer(context.Background(), peerBOnA, nil, nil, &pausedSt, nil); err != nil || code != http.StatusOK {
			t.Fatalf("pause peer: code=%d err=%v", code, err)
		}
		hubA.sup.peers.authFailMinGap = -1

		// Break A's token hash on B so B returns confirmed 401.
		pAOnBOrig, _ := hubB.sup.peers.GetPeer(peerAOnB)
		origHashOnB := pAOnBOrig.InboundHash
		if _, err := hubB.sup.db.Exec(`UPDATE peers SET inbound_hash='paused-401-mismatch' WHERE id=?`, peerAOnB); err != nil {
			t.Fatal(err)
		}

		// 5 consecutive confirmed 401 pings MUST keep status == "paused" (never auth_failed!).
		for i := 0; i < 5; i++ {
			res, code := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
			if code != http.StatusOK || res.OK || res.Degraded || res.Status != "paused" {
				t.Fatalf("paused peer 401 ping %d must stay paused: code=%d res=%+v", i+1, code, res)
			}
		}
		pAfter401, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pAfter401 == nil || pAfter401.Status != "paused" || pAfter401.RevokedReason != "" {
			t.Fatalf("paused peer must never transition to auth_failed: %+v", pAfter401)
		}

		// Restore token on B -> PingPeer returns 200 OK, and status MUST STILL remain "paused"!
		if _, err := hubB.sup.db.Exec(`UPDATE peers SET inbound_hash=? WHERE id=?`, origHashOnB, peerAOnB); err != nil {
			t.Fatal(err)
		}
		okRes, okCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
		if okCode != http.StatusOK || !okRes.OK || okRes.Status != "paused" {
			t.Fatalf("paused peer 200 ping must preserve paused status: code=%d res=%+v", okCode, okRes)
		}
		if healed := hubA.sup.peers.markPeerAuthHealthy(peerBOnA); healed {
			t.Fatalf("markPeerAuthHealthy must never heal paused peer to active")
		}
		pFinal, _ := hubA.sup.peers.GetPeer(peerBOnA)
		if pFinal == nil || pFinal.Status != "paused" {
			t.Fatalf("paused peer silently bypassed to %q", pFinal.Status)
		}
	})

	t.Run("pending_outgoing_pull_client_never_degrades_or_bypasses_approval", func(t *testing.T) {
		t.Parallel()
		// Create an UNAPPROVED pull pair (approve=false): B is pending_outgoing!
		hubA, hubB, peerBOnA, peerAOnB := setupPullPair(t, false)
		hubB.sup.peers.authFailMinGap = -1
		hubB.sup.peers.pollBackoffBase = 10 * time.Millisecond
		hubB.sup.peers.authFailBackoffBase = 10 * time.Millisecond
		hubB.sup.peers.pollWaitSec = 1

		pBOnAOrig, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
		origHashOnA := pBOnAOrig.InboundHash
		// Temporarily mismatch hash on A so unapproved pull_client hits confirmed 401s.
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET inbound_hash='pending-out-401' WHERE id=?`, peerBOnA.ID); err != nil {
			t.Fatal(err)
		}

		hubB.sup.peers.Start(context.Background())
		// Wait until at least one transient 401 error was recorded, then verify status stayed pending_outgoing.
		waitPeerPullCond(t, 3*time.Second, "pending_outgoing recorded transient 401", func() bool {
			p, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
			return p != nil && strings.Contains(p.LastError, "401")
		})
		time.Sleep(120 * time.Millisecond)
		pMid, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
		if pMid == nil || pMid.Status != "pending_outgoing" {
			t.Fatalf("pending_outgoing pull_client degraded to %+v on 401 (must remain pending_outgoing)", pMid)
		}

		// Restore hash on A (still pending_incoming/unapproved!) -> poll gets 204 -> B MUST STILL remain pending_outgoing!
		if _, err := hubA.sup.db.Exec(`UPDATE peers SET inbound_hash=? WHERE id=?`, origHashOnA, peerBOnA.ID); err != nil {
			t.Fatal(err)
		}
		waitPeerPullCond(t, 3*time.Second, "B hanging on unapproved server poll", func() bool {
			return hubA.sup.peers.activeWaiterCount() == 1
		})
		pAfter204, _ := hubB.sup.peers.GetPeer(peerAOnB.ID)
		if pAfter204 == nil || pAfter204.Status != "pending_outgoing" {
			t.Fatalf("pending_outgoing bypassed approval to %+v", pAfter204)
		}
	})

	t.Run("pending_incoming_and_blocked_ignored_by_recordInferredAuth401", func(t *testing.T) {
		t.Parallel()
		hub := newTestPeerHub(t, "StateGuard")
		hub.sup.peers.authFailMinGap = -1
		nowUnix := time.Now().Unix()
		for _, tc := range []struct {
			id     string
			hubID  string
			status string
		}{
			{"p-in", "hub_in_1", "pending_incoming"},
			{"p-blk", "hub_blk_1", "blocked"},
		} {
			p := &Peer{
				ID: tc.id, HubID: tc.hubID, Name: tc.id, Addrs: []string{"http://198.51.100.5:7788"},
				Mode: "advise", Status: tc.status, LinkMode: peerLinkDirect, ProtocolVer: 2,
				CreatedAt: nowUnix, UpdatedAt: nowUnix,
			}
			if err := hub.sup.peers.savePeer(p); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 4; i++ {
				deg, cnt := hub.sup.peers.recordInferredAuth401(p, peerReasonPing401, "http://198.51.100.5:7788", "unauthorized")
				if deg || cnt != 0 {
					t.Fatalf("status=%s must ignore inferred 401: deg=%v cnt=%d", tc.status, deg, cnt)
				}
			}
			got, _ := hub.sup.peers.GetPeer(tc.id)
			if got == nil || got.Status != tc.status {
				t.Fatalf("status=%s mutated to %+v", tc.status, got)
			}
		}
	})
}

// 10) R1 Medium findings:
//   - classifyPeer401 tightens headerless legacy JSON 401 fallback to exact 1-key object (len(obj)==1).
//   - HandlePoll heals auth_failed peers instead of falling into default 401 peer_revoked.
func TestPeerClassify401StrictSingleKeyAndHandlePollAuthFailedHeal(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	jsonHdr := http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}

	// Exact 1-key legacy Collie JSON -> confirmed.
	for _, body := range []string{`{"error":"unauthorized"}`, `{"error":"peer revoked"}`} {
		cls, _ := classifyPeer401(jsonHdr, []byte(body), "hub_target")
		if cls != peer401ConfirmedCollie {
			t.Fatalf("legacy 1-key body %s classified as %v, want peer401ConfirmedCollie", body, cls)
		}
	}
	// Multi-key headerless JSON (e.g. proxy/gateway/API wrapper) -> mismatch!
	for _, body := range []string{
		`{"error":"unauthorized","code":40100}`,
		`{"error":"unauthorized","provider":"sso"}`,
		`{}`,
	} {
		cls, _ := classifyPeer401(jsonHdr, []byte(body), "hub_target")
		if cls != peer401Mismatch {
			t.Fatalf("headerless multi/empty JSON %s classified as %v, want peer401Mismatch", body, cls)
		}
	}

	// HandlePoll directly invoked when DB row is auth_failed (race window after Authenticate):
	// MUST heal to active and return 200/204, NEVER 401 peer_revoked!
	hubA, hubB, peerBOnA, _ := setupPullPair(t, true)
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET status='auth_failed', last_error='HTTP 401', revoked_reason='ping_401' WHERE id=?`, peerBOnA.ID); err != nil {
		t.Fatal(err)
	}
	pAuthFailed, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/peer/poll?wait=0", nil)
	hubA.sup.peers.HandlePoll(rec, req, pAuthFailed)
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("HandlePoll on auth_failed peer returned %d (%s), want 200 or 204", rec.Code, rec.Body.String())
	}
	healed, _ := hubA.sup.peers.GetPeer(peerBOnA.ID)
	if healed == nil || healed.Status != "active" || healed.LastError != "" || healed.RevokedReason != "" {
		t.Fatalf("HandlePoll did not heal auth_failed peer: %+v", healed)
	}
	_ = hubB
}

// Ensure io import stays used if needed by quick raw body verification.
var _ = io.Discard
var _ = bytes.NewReader
