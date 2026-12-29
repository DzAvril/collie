package collie

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeInviteForAddrs(t *testing.T, hubA *testPeerHub, addrs []string) string {
	t.Helper()
	inv, err := hubA.sup.peers.CreateInviteWithReset("advise", addrs, true)
	if err != nil {
		t.Fatalf("CreateInviteWithReset: %v", err)
	}
	return inv.InviteCode
}

func newGatewayStubServer(t *testing.T, mode string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		switch mode {
		case "401_auth_required":
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "auth_required"})
		case "403_auth_required":
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "auth_required"})
		case "302_login":
			w.Header().Set("Location", "https://sso.example.com/login")
			w.WriteHeader(http.StatusFound)
		case "html_login_200":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body><form>Sign in</form></body></html>"))
		case "html_login_403":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("<html><body>Forbidden by gateway</body></html>"))
		case "www_auth_401":
			w.Header().Set("WWW-Authenticate", `Bearer realm="gateway"`)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		case "wrong_hub_400":
			w.Header().Set(peerHubIDHeaderName, "hub_wrong_target")
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "wrong hub"})
		default:
			t.Errorf("unknown gateway stub mode %q", mode)
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPairWithInviteGatewayFallback(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	modes := []string{
		"401_auth_required",
		"403_auth_required",
		"302_login",
		"html_login_200",
		"html_login_403",
		"www_auth_401",
		"wrong_hub_400",
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			hubA := newTestPeerHub(t, "HubA-"+mode)
			hubB := newTestPeerHub(t, "HubB-"+mode)
			var gwHits atomic.Int32
			gw := newGatewayStubServer(t, mode, &gwHits)

			rawInvite := makeInviteForAddrs(t, hubA, []string{gw.URL, hubA.http.URL})
			view, code, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL})
			if err != nil || code != http.StatusOK || view == nil {
				t.Fatalf("PairWithInvite(%s) failed: code=%d err=%v", mode, code, err)
			}
			if gwHits.Load() != 1 {
				t.Fatalf("expected gateway %s to be tried once, got %d", mode, gwHits.Load())
			}
			if len(view.Addrs) == 0 || view.Addrs[0] != hubA.http.URL {
				t.Fatalf("expected fallback hubA %s to be promoted to Addrs[0], got %v", hubA.http.URL, view.Addrs)
			}
		})
	}
}

func TestPairWithInviteRealHubRejectionDoesNotRetry(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	cases := []struct {
		name string
		fn   func(hubAID string, w http.ResponseWriter)
	}{
		{
			name: "target_hub_header_401",
			fn: func(hubAID string, w http.ResponseWriter) {
				w.Header().Set(peerHubIDHeaderName, hubAID)
				w.Header().Set(peerAuthHeaderName, peerAuthValUnauthorized)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "邀请码无效或已过期"})
			},
		},
		{
			name: "legacy_headerless_ok_false_400",
			fn: func(_ string, w http.ResponseWriter) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "邀请码已过期"})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hubA := newTestPeerHub(t, "HubAReject")
			hubB := newTestPeerHub(t, "HubBReject")
			hubAID, _, _ := hubA.sup.peers.Identity()

			var firstHits, secondHits atomic.Int32
			rejectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				firstHits.Add(1)
				tc.fn(hubAID, w)
			}))
			defer rejectSrv.Close()

			backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				secondHits.Add(1)
				writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			}))
			defer backupSrv.Close()

			rawInvite := makeInviteForAddrs(t, hubA, []string{rejectSrv.URL, backupSrv.URL})
			_, _, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL})
			if err == nil {
				t.Fatalf("expected error from genuine rejection %s", tc.name)
			}
			if firstHits.Load() != 1 || secondHits.Load() != 0 {
				t.Fatalf("genuine rejection must not retry backup: first=%d second=%d", firstHits.Load(), secondHits.Load())
			}
			if !strings.Contains(err.Error(), "邀请码") {
				t.Fatalf("expected genuine error message, got %v", err)
			}
		})
	}
}

func TestPairWithInviteAllFailGatewayReadableError(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "HubAGWOnly")
	hubB := newTestPeerHub(t, "HubBGWOnly")
	gw := newGatewayStubServer(t, "401_auth_required", nil)

	// Pick an unreachable local port for the second candidate.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := "http://" + ln.Addr().String()
	ln.Close()

	rawInvite := makeInviteForAddrs(t, hubA, []string{gw.URL, deadAddr})
	_, code, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL})
	if err == nil {
		t.Fatal("expected error when gateway blocks and direct addr is unreachable")
	}
	if code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", code)
	}
	if got := peerErrorCode(err); got != peerErrCodeGatewayAuthRequired {
		t.Fatalf("error code = %q, want %q (err=%v)", got, peerErrCodeGatewayAuthRequired, err)
	}
	if strings.TrimSpace(err.Error()) == "auth_required" || !strings.Contains(err.Error(), "鉴权") {
		t.Fatalf("expected clear human-readable gateway auth error, got %q", err.Error())
	}
}

func TestApprovePeerActivateGatewayFallbackAndAllFail(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "ApproveA")
	hubB := newTestPeerHub(t, "ApproveB")
	rawInvite := makeInviteForAddrs(t, hubA, []string{hubA.http.URL})
	if _, code, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL}); err != nil || code != http.StatusOK {
		t.Fatalf("PairWithInvite: code=%d err=%v", code, err)
	}

	peersA, _ := hubA.sup.peers.ListViews()
	if len(peersA) != 1 {
		t.Fatalf("expected 1 pending incoming peer on A, got %d", len(peersA))
	}
	peerID := peersA[0].ID

	var gwHits atomic.Int32
	gw403 := newGatewayStubServer(t, "403_auth_required", &gwHits)
	gw302 := newGatewayStubServer(t, "302_login", nil)
	addrsJSON, _ := json.Marshal([]string{gw403.URL, gw302.URL, hubB.http.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerID); err != nil {
		t.Fatal(err)
	}

	view, code, err := hubA.sup.peers.ApprovePeer(context.Background(), peerID, "", "advise", nil, []string{hubA.http.URL})
	if err != nil || code != http.StatusOK || view == nil || view.Status != "active" {
		t.Fatalf("ApprovePeer must fall back past gateway 403/302: code=%d err=%v view=%+v", code, err, view)
	}
	if gwHits.Load() != 1 || len(view.Addrs) == 0 || view.Addrs[0] != hubB.http.URL {
		t.Fatalf("expected gateway hit=1 and hubB promoted: hits=%d addrs=%v", gwHits.Load(), view.Addrs)
	}
}

func TestApprovePeerAllFailGatewayError(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "ApproveFailA")
	hubB := newTestPeerHub(t, "ApproveFailB")
	rawInvite := makeInviteForAddrs(t, hubA, []string{hubA.http.URL})
	if _, code, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL}); err != nil || code != http.StatusOK {
		t.Fatalf("PairWithInvite: code=%d err=%v", code, err)
	}
	peersA, _ := hubA.sup.peers.ListViews()
	peerID := peersA[0].ID

	gw := newGatewayStubServer(t, "401_auth_required", nil)
	addrsJSON, _ := json.Marshal([]string{gw.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerID); err != nil {
		t.Fatal(err)
	}

	_, code, err := hubA.sup.peers.ApprovePeer(context.Background(), peerID, "", "advise", nil, []string{hubA.http.URL})
	if err == nil || code != http.StatusBadGateway || peerErrorCode(err) != peerErrCodeGatewayAuthRequired {
		t.Fatalf("expected 502 %s, got code=%d errCode=%q err=%v", peerErrCodeGatewayAuthRequired, code, peerErrorCode(err), err)
	}
}

func TestNotifyRemoteRevokeGatewayFallback(t *testing.T) {
	t.Parallel()

	var gwHits, realHits atomic.Int32
	gw := newGatewayStubServer(t, "401_auth_required", &gwHits)
	realSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		realHits.Add(1)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))
	defer realSrv.Close()

	notifyRemoteRevoke([]string{gw.URL, realSrv.URL}, "hub_target", "clp_test_tok", "removed")
	if gwHits.Load() != 1 || realHits.Load() != 1 {
		t.Fatalf("notifyRemoteRevoke must fall back past gateway 401: gw=%d real=%d", gwHits.Load(), realHits.Load())
	}
}

func TestPingSendBroadcastAndPullGateway403Fallback(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Multi403A")
	hubB := newTestPeerHub(t, "Multi403B")
	peerBOnA, _ := pairDirectForRootcauseTest(t, hubA, hubB)

	var gwHits atomic.Int32
	gw403 := newGatewayStubServer(t, "403_auth_required", &gwHits)
	gwHTML := newGatewayStubServer(t, "html_login_403", nil)
	addrsJSON, _ := json.Marshal([]string{gw403.URL, gwHTML.URL, hubB.http.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerBOnA); err != nil {
		t.Fatal(err)
	}

	// PingPeer must fall back past gateway 403 instead of returning Paused: true.
	pingRes, pingCode := hubA.sup.peers.PingPeer(context.Background(), peerBOnA)
	if pingCode != http.StatusOK || !pingRes.OK || pingRes.Addr != hubB.http.URL {
		t.Fatalf("PingPeer 403 fallback failed: code=%d res=%+v", pingCode, pingRes)
	}

	// SendToPeer must fall back past gateway 403 instead of returning "paused".
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerBOnA); err != nil {
		t.Fatal(err)
	}
	sendRes, sendCode, sendErr := hubA.sup.peers.SendToPeer(context.Background(), peerBOnA, PeerSendRequest{
		TopicID:       "gw403-send",
		Kind:          "fyi",
		Subject:       "Gateway 403 fallback",
		Body:          "Should succeed via direct addr",
		Confirm:       true,
		ApprovalToken: hubA.approveSend(),
	}, "")
	if sendErr != nil || sendCode != http.StatusOK || !sendRes.OK || sendRes.Addr != hubB.http.URL {
		t.Fatalf("SendToPeer 403 fallback failed: code=%d err=%v res=%+v", sendCode, sendErr, sendRes)
	}

	// flushPullAck must fall back past gateway 403/401/200-HTML to real server.
	var ackHits atomic.Int32
	ackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ackHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer ackSrv.Close()
	gw401 := newGatewayStubServer(t, "401_auth_required", nil)
	gwHTML200 := newGatewayStubServer(t, "html_login_200", nil)
	if !hubA.sup.peers.flushPullAck(newPeerHTTPClient(2*time.Second), []string{gw403.URL, gw401.URL, gwHTML200.URL, ackSrv.URL}, "hub_target", "clp_tok", []string{"m1"}) {
		t.Fatal("flushPullAck must fall back past gateway 403/401/200-HTML to ackSrv")
	}
	if ackHits.Load() != 1 {
		t.Fatalf("ackSrv hits = %d, want 1", ackHits.Load())
	}
	if hubA.sup.peers.flushPullAck(newPeerHTTPClient(2*time.Second), []string{gwHTML200.URL}, "hub_target", "clp_tok", []string{"m1"}) {
		t.Fatal("flushPullAck must not treat 200 HTML login page as ACK success")
	}
}

func TestApprovePeerHTML200AndSuperApproveErrorCode(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "ApproveHTMLA")
	hubB := newTestPeerHub(t, "ApproveHTMLB")
	rawInvite := makeInviteForAddrs(t, hubA, []string{hubA.http.URL})
	if _, code, err := hubB.sup.peers.PairWithInvite(context.Background(), rawInvite, "", "advise", []string{hubB.http.URL}); err != nil || code != http.StatusOK {
		t.Fatalf("PairWithInvite: code=%d err=%v", code, err)
	}
	peersA, _ := hubA.sup.peers.ListViews()
	peerID := peersA[0].ID

	gwHTML200 := newGatewayStubServer(t, "html_login_200", nil)
	addrsJSON, _ := json.Marshal([]string{gwHTML200.URL})
	if _, err := hubA.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, string(addrsJSON), peerID); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/super/peers/"+peerID+"/approve", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+hubA.token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	hubA.http.Config.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("superPeersApprove status = %d, want 502 (body=%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal superPeersApprove body: %v", err)
	}
	if body.Code != peerErrCodeGatewayAuthRequired {
		t.Fatalf("superPeersApprove code = %q, want %q (body=%s)", body.Code, peerErrCodeGatewayAuthRequired, rec.Body.String())
	}
}

func TestClassifyPeerAcceptFailureAndHelpers(t *testing.T) {
	t.Parallel()

	if retry, gw, _ := classifyPeerAcceptFailure(http.StatusUnauthorized, nil, []byte(`{"error":"auth_required"}`), "hub_a"); !retry || !gw {
		t.Fatalf("expected 401 auth_required to be retryable+gateway, got retry=%v gw=%v", retry, gw)
	}
	if retry, gw, _ := classifyPeerAcceptFailure(http.StatusFound, http.Header{"Location": {"https://sso.example.com"}}, nil, "hub_a"); !retry || !gw {
		t.Fatalf("expected 302 to be retryable+gateway, got retry=%v gw=%v", retry, gw)
	}
	if retry, gw, _ := classifyPeerAcceptFailure(http.StatusOK, http.Header{"Content-Type": {"text/html"}}, []byte("<html>login</html>"), "hub_a"); !retry || !gw {
		t.Fatalf("expected html 200 to be retryable+gateway, got retry=%v gw=%v", retry, gw)
	}
	if retry, _, _ := classifyPeerAcceptFailure(http.StatusBadRequest, http.Header{peerHubIDHeaderName: {"hub_a"}}, []byte(`{"ok":false,"error":"bad code"}`), "hub_a"); retry {
		t.Fatal("expected target hub rejection not to be retryable")
	}
	if retry, _, _ := classifyPeerAcceptFailure(http.StatusBadRequest, nil, []byte(`{"ok":false,"error":"expired"}`), "hub_a"); retry {
		t.Fatal("expected legacy headerless ok:false rejection not to be retryable")
	}
	if retry, gw, _ := classifyPeerAcceptFailure(http.StatusUnprocessableEntity, nil, []byte(`{"error":"双向连通性校验失败"}`), "hub_a"); retry || gw {
		t.Fatalf("expected legacy headerless 422 without ok field not to be retryable, got retry=%v gw=%v", retry, gw)
	}
	if err := newGatewayAuthFallbackError([]string{"https://gw.example.com"}, errors.New("401")); peerErrorCode(err) != peerErrCodeGatewayAuthRequired {
		t.Fatalf("unexpected error code: %q", peerErrorCode(err))
	}

	// All canonical Collie 403 error strings must be recognized as confirmed.
	for _, msg := range []string{"peer blocked", "peer paused", "peer inbox paused", "peer pending", "peer pending approval", "peer not in pull mode"} {
		body := []byte(`{"error":"` + msg + `"}`)
		if conf, mismatch := isConfirmedPeer403(http.Header{"Content-Type": {"application/json"}}, body, "hub_a"); !conf || mismatch {
			t.Fatalf("isConfirmedPeer403(%q) = (%v, %v), want (true, false)", msg, conf, mismatch)
		}
	}
	// Gateway auth word-boundary check: "sso" matches, "dissolved" or "lesson" does not.
	if !isGatewayAuthErrorMsg("sso login needed") || isGatewayAuthErrorMsg("association error") {
		t.Fatal("isGatewayAuthErrorMsg sso word boundary check failed")
	}
}

func TestPeerAddrsOrderingWithProxyHost(t *testing.T) {
	t.Parallel()

	lanIfaces := func() []lanIface {
		return []lanIface{
			{Name: "lo", Flags: net.FlagUp | net.FlagLoopback, IPs: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}},
			{Name: "eth0", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("10.1.2.3"), net.ParseIP("2001:db8::10")}},
		}
	}

	// Wildcard listen preserves non-loopback request host first so hookBaseURL
	// and public-only reverse-proxy callers stay compatible; peer requests rely
	// on gateway fallback to reach subsequent LAN/IPv6 candidates.
	srvDual := &Server{
		port:      7788,
		listenIP:  net.IPv6unspecified,
		lanIfaces: lanIfaces,
	}
	reqProxy := httptest.NewRequest(http.MethodGet, "https://hub-proxy.example.com/api/super/peers/invite", nil)
	reqProxy.Header.Set("X-Forwarded-Proto", "https")
	got := srvDual.peerAddrs(reqProxy)
	want := []string{"https://hub-proxy.example.com", "http://10.1.2.3:7788", "http://[2001:db8::10]:7788"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("peerAddrs via proxy host = %v, want %v", got, want)
	}

	// When bound strictly to 127.0.0.1 with no explicit -url, proxy-only
	// reachability must still advertise the browser's reverse-proxy domain.
	srvLoop := &Server{
		port:      7788,
		listenIP:  net.ParseIP("127.0.0.1"),
		lanIfaces: lanIfaces,
	}
	gotLoop := srvLoop.peerAddrs(reqProxy)
	wantLoop := []string{"https://hub-proxy.example.com"}
	if !reflect.DeepEqual(gotLoop, wantLoop) {
		t.Fatalf("loopback-bound peerAddrs via proxy host = %v, want %v", gotLoop, wantLoop)
	}

	// Explicit -url stays first and is deduplicated cleanly.
	srvExplicit := &Server{
		port:       7788,
		listenIP:   net.IPv6unspecified,
		publicURLs: []string{"https://hub-proxy.example.com"},
		lanIfaces:  lanIfaces,
	}
	gotExplicit := srvExplicit.peerAddrs(reqProxy)
	wantExplicit := []string{"https://hub-proxy.example.com", "http://10.1.2.3:7788", "http://[2001:db8::10]:7788"}
	if !reflect.DeepEqual(gotExplicit, wantExplicit) {
		t.Fatalf("explicit -url peerAddrs = %v, want %v", gotExplicit, wantExplicit)
	}
}
