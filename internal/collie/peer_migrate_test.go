package collie

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeValidLargePNGAvatarDataURL(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var seed uint32 = 0x12345678
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			seed = seed*1664525 + 1013904223
			img.Set(x, y, color.RGBA{R: uint8(seed >> 24), G: uint8(seed >> 16), B: uint8(seed >> 8), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	if len(dataURL) <= 256 {
		t.Fatalf("expected large avatar data URL > 256 bytes, got %d", len(dataURL))
	}
	return dataURL
}

func importZipRaw(t *testing.T, hub *testPeerHub, mode string, zipBytes []byte) (*http.Response, []byte) {
	t.Helper()
	u := hub.http.URL + "/api/memory/import"
	if mode != "" {
		u += "?mode=" + mode
	}
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(zipBytes))
	if err != nil {
		t.Fatalf("new import req: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+hub.token)
	req.Header.Set("Content-Type", "application/zip")
	resp, err := hub.client.Do(req)
	if err != nil {
		t.Fatalf("do import req: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func postRebindDirect(t *testing.T, targetURL, bearer string, body PeerRebindRequest) (*http.Response, []byte) {
	t.Helper()
	rawReq, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal rebind req: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, targetURL+"/api/peer/rebind", bytes.NewReader(rawReq))
	if err != nil {
		t.Fatalf("new rebind req: %v", err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do rebind req: %v", err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)
	return resp, rawResp
}

func pairDirectForMigrateTest(t *testing.T, hubA, hubB *testPeerHub) (bIDOnA, aIDOnB string) {
	t.Helper()
	respInv, rawInv := hubA.doOwner(http.MethodPost, "/api/super/peers/invite", map[string]any{"mode": "advise"})
	if respInv.StatusCode != http.StatusOK {
		t.Fatalf("invite failed: %d %s", respInv.StatusCode, rawInv)
	}
	var inv PeerInviteResult
	if err := json.Unmarshal(rawInv, &inv); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	respPair, rawPair := hubB.doOwner(http.MethodPost, "/api/super/peers/pair", map[string]any{
		"invite_code": inv.InviteCode,
		"mode":        "advise",
	})
	if respPair.StatusCode != http.StatusOK {
		t.Fatalf("pair failed: %d %s", respPair.StatusCode, rawPair)
	}
	var pairRes struct {
		Peer PeerView `json:"peer"`
	}
	_ = json.Unmarshal(rawPair, &pairRes)
	aIDOnB = pairRes.Peer.ID

	peersA, err := hubA.sup.peers.ListPeers()
	if err != nil {
		t.Fatalf("list peers A: %v", err)
	}
	for _, p := range peersA {
		if p.HubID == hubB.sup.peers.hubID {
			bIDOnA = p.ID
			break
		}
	}
	if bIDOnA == "" {
		t.Fatalf("peer B not found on hub A")
	}
	respApp, rawApp := hubA.doOwner(http.MethodPost, "/api/super/peers/"+bIDOnA+"/approve", map[string]any{})
	if respApp.StatusCode != http.StatusOK {
		t.Fatalf("approve failed: %d %s", respApp.StatusCode, rawApp)
	}
	return bIDOnA, aIDOnB
}

func cloneHubViaMemoryExport(t *testing.T, oldHub *testPeerHub, newName string) *testPeerHub {
	t.Helper()
	// Ensure at least one memory file exists so export zip is non-empty.
	_ = os.MkdirAll(oldHub.sup.memDir(), 0o700)
	_ = os.WriteFile(filepath.Join(oldHub.sup.memDir(), "instructions.md"), []byte("# Migrate\n"), 0o600)

	expResp, zipBytes := oldHub.doOwner(http.MethodGet, "/api/memory/export", nil)
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("export failed: %d %s", expResp.StatusCode, zipBytes)
	}
	newHub := newTestPeerHub(t, newName)
	impResp, impRaw := importZipRaw(t, newHub, "replace", zipBytes)
	if impResp.StatusCode != http.StatusOK {
		t.Fatalf("import replace failed: %d %s", impResp.StatusCode, impRaw)
	}
	var impRes MemoryImportResult
	if err := json.Unmarshal(impRaw, &impRes); err != nil {
		t.Fatalf("decode import res: %v", err)
	}
	if !impRes.OK || impRes.PeersImported == 0 || !impRes.AnnounceSuggested {
		t.Fatalf("expected peers restored with announce_suggested=true, got %+v", impRes)
	}
	return newHub
}

// Group 1: Direct rebind E2E, status preservation (paused), auth_failed self-healing,
// nonce idempotency (duplicate / 409 conflict / unchanged), status rejections, and 4-way fan-out.
func TestPeerMigrateDirectRebindAndIdempotency(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubA1 := newTestPeerHub(t, "AliceOld")
	hubB := newTestPeerHub(t, "Bob")
	hubB.sup.peers.allowLoopbackRebind = true

	bIDOnA, aIDOnB := pairDirectForMigrateTest(t, hubA1, hubB)

	// Move Hub A to a new address via existing memory export/import.
	hubA2 := cloneHubViaMemoryExport(t, hubA1, "AliceNew")
	// Shut down old Hub A to guarantee zero reliance on old address.
	hubA1.http.Close()

	// Run Owner migrate on Hub A2.
	respMig, rawMig := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	if respMig.StatusCode != http.StatusOK {
		t.Fatalf("migrate failed: %d %s", respMig.StatusCode, rawMig)
	}
	var migRes PeerMigrateResult
	if err := json.Unmarshal(rawMig, &migRes); err != nil {
		t.Fatalf("decode migrate result: %v", err)
	}
	if !migRes.OK || migRes.Summary.Total != 1 || migRes.Summary.Updated != 1 || migRes.PendingRebindCount != 0 {
		t.Fatalf("unexpected migrate summary: %+v", migRes)
	}
	if len(migRes.Results) != 1 || migRes.Results[0].Status != "updated" || migRes.Results[0].ChosenAddr != hubA2.http.URL {
		t.Fatalf("unexpected migrate item: %+v", migRes.Results)
	}

	// Verify Hub B updated peers.addrs and can immediately ping Hub A2.
	pAOnB, err := hubB.sup.peers.GetPeer(aIDOnB)
	if err != nil || pAOnB == nil {
		t.Fatalf("GetPeer(A on B): %v %v", pAOnB, err)
	}
	if !slices.Equal(pAOnB.Addrs, []string{hubA2.http.URL}) {
		t.Fatalf("Hub B addrs = %v, want [%s]", pAOnB.Addrs, hubA2.http.URL)
	}
	pingRes, pingCode := hubB.sup.peers.PingPeer(context.Background(), aIDOnB)
	if pingCode != http.StatusOK || !pingRes.OK || pingRes.Addr != hubA2.http.URL {
		t.Fatalf("Hub B ping Hub A2 after rebind failed: code=%d res=%+v", pingCode, pingRes)
	}

	// Verify 1 summary event written to main timeline on Hub A2.
	var migEvents int
	hubA2.sup.mu.Lock()
	for _, e := range hubA2.sup.st.Entries {
		if e.Ref == "peers:migrate" {
			migEvents++
		}
	}
	hubA2.sup.mu.Unlock()
	if migEvents != 1 {
		t.Fatalf("expected 1 peers:migrate timeline event, got %d", migEvents)
	}

	// Idempotency checks on Hub B (lift rate limit for this sub-check so we can test all 3 cases back-to-back).
	hubB.sup.peers.rebindRateMax = 20
	pBOnA2, _ := hubA2.sup.peers.GetPeer(bIDOnA)
	outTokA2 := hubA2.sup.secrets.GetKey("peer:"+bIDOnA, "outbound_token")
	keyHBA, err := peerRebindHMACKeyFromInboundHash(pBOnA2.InboundHash)
	if err != nil {
		t.Fatalf("derive H_BA: %v", err)
	}

	// Fresh rebind to hubA3 first so we have a known nonce to replay.
	hubA3 := cloneHubViaMemoryExport(t, hubA2, "Alice3")
	ts1 := hubA3.sup.peers.nextRebindTSMs()
	nonce1 := "rb_idem_nonce_0001"
	addrsA3 := []string{hubA3.http.URL}
	req1 := PeerRebindRequest{
		HubID: hubA3.sup.peers.hubID,
		Addrs: addrsA3,
		TS:    ts1,
		Nonce: nonce1,
		Sig:   computePeerRebindSig(keyHBA, hubA3.sup.peers.hubID, hubB.sup.peers.hubID, ts1, nonce1, addrsA3),
	}
	r1, b1 := postRebindDirect(t, hubB.http.URL, outTokA2, req1)
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("rebind #1 failed: %d %s", r1.StatusCode, b1)
	}

	// (a) Same nonce + same addrs -> 200 duplicate:true.
	rDup, bDup := postRebindDirect(t, hubB.http.URL, outTokA2, req1)
	var dupResp PeerRebindResponse
	_ = json.Unmarshal(bDup, &dupResp)
	if rDup.StatusCode != http.StatusOK || !dupResp.OK || !dupResp.Duplicate {
		t.Fatalf("same nonce + same addrs: status=%d resp=%+v", rDup.StatusCode, dupResp)
	}

	// (b) Same nonce + different addrs -> 409 Conflict.
	diffAddrs := []string{hubA2.http.URL}
	reqConflict := PeerRebindRequest{
		HubID: hubA3.sup.peers.hubID,
		Addrs: diffAddrs,
		TS:    ts1,
		Nonce: nonce1,
		Sig:   computePeerRebindSig(keyHBA, hubA3.sup.peers.hubID, hubB.sup.peers.hubID, ts1, nonce1, diffAddrs),
	}
	rConf, bConf := postRebindDirect(t, hubB.http.URL, outTokA2, reqConflict)
	if rConf.StatusCode != http.StatusConflict {
		t.Fatalf("same nonce + diff addrs: status=%d want 409 (body=%s)", rConf.StatusCode, bConf)
	}

	// (c) New nonce + same addrs -> 200 unchanged:true.
	ts2 := hubA3.sup.peers.nextRebindTSMs()
	nonce2 := "rb_idem_nonce_0002"
	reqUnchanged := PeerRebindRequest{
		HubID: hubA3.sup.peers.hubID,
		Addrs: addrsA3,
		TS:    ts2,
		Nonce: nonce2,
		Sig:   computePeerRebindSig(keyHBA, hubA3.sup.peers.hubID, hubB.sup.peers.hubID, ts2, nonce2, addrsA3),
	}
	rUnch, bUnch := postRebindDirect(t, hubB.http.URL, outTokA2, reqUnchanged)
	var unchResp PeerRebindResponse
	_ = json.Unmarshal(bUnch, &unchResp)
	if rUnch.StatusCode != http.StatusOK || !unchResp.OK || !unchResp.Unchanged || unchResp.Duplicate {
		t.Fatalf("new nonce + same addrs: status=%d resp=%+v", rUnch.StatusCode, unchResp)
	}

	// (d) Receiver paused -> stays paused while updating addrs.
	if _, err := hubB.sup.db.Exec(`UPDATE peers SET status='paused' WHERE id=?`, aIDOnB); err != nil {
		t.Fatal(err)
	}
	ts3 := hubA2.sup.peers.nextRebindTSMs()
	if ts3 <= ts2 {
		ts3 = ts2 + 1
	}
	nonce3 := "rb_paused_keep_0003"
	reqPaused := PeerRebindRequest{
		HubID: hubA2.sup.peers.hubID,
		Addrs: []string{hubA2.http.URL},
		TS:    ts3,
		Nonce: nonce3,
		Sig:   computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, ts3, nonce3, []string{hubA2.http.URL}),
	}
	rPau, bPau := postRebindDirect(t, hubB.http.URL, outTokA2, reqPaused)
	if rPau.StatusCode != http.StatusOK {
		t.Fatalf("rebind while paused failed: %d %s", rPau.StatusCode, bPau)
	}
	pPaused, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if pPaused.Status != "paused" || !slices.Equal(pPaused.Addrs, []string{hubA2.http.URL}) {
		t.Fatalf("paused peer must stay paused with updated addrs, got status=%q addrs=%v", pPaused.Status, pPaused.Addrs)
	}

	// (e) Receiver auth_failed -> self-heals to active upon valid rebind.
	if _, err := hubB.sup.db.Exec(`UPDATE peers SET status='auth_failed', last_error='HTTP 401', revoked_reason='ping_401' WHERE id=?`, aIDOnB); err != nil {
		t.Fatal(err)
	}
	ts4 := ts3 + 1
	nonce4 := "rb_heal_auth_0004"
	reqHeal := PeerRebindRequest{
		HubID: hubA3.sup.peers.hubID,
		Addrs: []string{hubA3.http.URL},
		TS:    ts4,
		Nonce: nonce4,
		Sig:   computePeerRebindSig(keyHBA, hubA3.sup.peers.hubID, hubB.sup.peers.hubID, ts4, nonce4, []string{hubA3.http.URL}),
	}
	rHeal, bHeal := postRebindDirect(t, hubB.http.URL, outTokA2, reqHeal)
	if rHeal.StatusCode != http.StatusOK {
		t.Fatalf("rebind while auth_failed failed: %d %s", rHeal.StatusCode, bHeal)
	}
	pHealed, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if pHealed.Status != "active" || pHealed.LastError != "" || pHealed.RevokedReason != "" || !slices.Equal(pHealed.Addrs, []string{hubA3.http.URL}) {
		t.Fatalf("auth_failed peer did not self-heal cleanly: %+v", pHealed)
	}

	// (f) Disallowed peer statuses strictly rejected by peerAuthRebind.
	for _, tc := range []struct {
		status   string
		wantCode int
	}{
		{"pending_incoming", http.StatusForbidden},
		{"pending_outgoing", http.StatusForbidden},
		{"blocked", http.StatusForbidden},
		{"revoked_by_peer", http.StatusUnauthorized},
	} {
		if _, err := hubB.sup.db.Exec(`UPDATE peers SET status=? WHERE id=?`, tc.status, aIDOnB); err != nil {
			t.Fatal(err)
		}
		tsBad := ts4 + 10
		nonceBad := "rb_disallowed_" + tc.status
		reqBad := PeerRebindRequest{
			HubID: hubA3.sup.peers.hubID,
			Addrs: []string{hubA3.http.URL},
			TS:    tsBad,
			Nonce: nonceBad,
			Sig:   computePeerRebindSig(keyHBA, hubA3.sup.peers.hubID, hubB.sup.peers.hubID, tsBad, nonceBad, []string{hubA3.http.URL}),
		}
		rDis, bDis := postRebindDirect(t, hubB.http.URL, outTokA2, reqBad)
		if rDis.StatusCode != tc.wantCode {
			t.Fatalf("status=%s: got HTTP %d, want %d (body=%s)", tc.status, rDis.StatusCode, tc.wantCode, bDis)
		}
	}

	// (g) 4-way concurrent fan-out with 6 direct peers preserves order and updates all 6.
	hubFanSrc := newTestPeerHub(t, "FanSrc")
	var fanPeers []*testPeerHub
	for i := 0; i < 6; i++ {
		f := newTestPeerHub(t, fmt.Sprintf("FanFriend%d", i))
		f.sup.peers.allowLoopbackRebind = true
		pairDirectForMigrateTest(t, hubFanSrc, f)
		fanPeers = append(fanPeers, f)
	}
	hubFanDst := cloneHubViaMemoryExport(t, hubFanSrc, "FanDst")
	hubFanSrc.http.Close()
	respFan, rawFan := hubFanDst.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	var fanRes PeerMigrateResult
	_ = json.Unmarshal(rawFan, &fanRes)
	if respFan.StatusCode != http.StatusOK || fanRes.Summary.Total != 6 || fanRes.Summary.Updated != 6 {
		t.Fatalf("6-peer concurrent migrate failed: status=%d res=%+v", respFan.StatusCode, fanRes)
	}
	for i, f := range fanPeers {
		list, _ := f.sup.peers.ListPeers()
		if len(list) != 1 || !slices.Equal(list[0].Addrs, []string{hubFanDst.http.URL}) {
			t.Fatalf("fan peer %d not updated: %+v", i, list)
		}
	}
}

// Group 2: HMAC verification, anti-replay time window & monotonic watermark,
// SSRF IP filtering & DNS rebinding & 3xx redirect block, two-step preflight
// anti-token-leak oracle protection, and 3 req/min per-peer rate limit.
func TestPeerRebindSecurityHMACReplaySSRFPreflightAndRateLimit(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "SecAlice")
	hubB := newTestPeerHub(t, "SecBob")
	bIDOnA, aIDOnB := pairDirectForMigrateTest(t, hubA, hubB)

	pBOnA, _ := hubA.sup.peers.GetPeer(bIDOnA)
	outTokA := hubA.sup.secrets.GetKey("peer:"+bIDOnA, "outbound_token")
	keyHBA, err := peerRebindHMACKeyFromInboundHash(pBOnA.InboundHash)
	if err != nil {
		t.Fatalf("derive H_BA: %v", err)
	}

	// Use controllable clock on Hub B.
	var muNow sync.Mutex
	curNow := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	hubB.sup.peers.nowFn = func() time.Time {
		muNow.Lock()
		defer muNow.Unlock()
		return curNow
	}
	advanceClock := func(d time.Duration) {
		muNow.Lock()
		curNow = curNow.Add(d)
		muNow.Unlock()
	}

	// Lift rate limit during HMAC/replay/SSRF/preflight checks; test exact 3/min at end.
	hubB.sup.peers.rebindRateMax = 100

	// 1) Invalid / tampered HMAC signatures must return 403 before touching state or probing.
	tsBase := curNow.UnixMilli()
	goodAddrs := []string{"http://192.168.10.20:7788"}
	validSig := computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, tsBase, "rb_sec_sig_0001", goodAddrs)

	for _, tc := range []struct {
		name string
		req  PeerRebindRequest
	}{
		{
			name: "missing_sig",
			req:  PeerRebindRequest{HubID: hubA.sup.peers.hubID, Addrs: goodAddrs, TS: tsBase, Nonce: "rb_sec_sig_0001", Sig: ""},
		},
		{
			name: "wrong_key",
			req: PeerRebindRequest{
				HubID: hubA.sup.peers.hubID, Addrs: goodAddrs, TS: tsBase, Nonce: "rb_sec_sig_0001",
				Sig: computePeerRebindSig(bytes.Repeat([]byte{0xab}, 32), hubA.sup.peers.hubID, hubB.sup.peers.hubID, tsBase, "rb_sec_sig_0001", goodAddrs),
			},
		},
		{
			name: "tampered_addrs",
			req:  PeerRebindRequest{HubID: hubA.sup.peers.hubID, Addrs: []string{"http://192.168.10.99:7788"}, TS: tsBase, Nonce: "rb_sec_sig_0001", Sig: validSig},
		},
		{
			name: "tampered_ts",
			req:  PeerRebindRequest{HubID: hubA.sup.peers.hubID, Addrs: goodAddrs, TS: tsBase + 1, Nonce: "rb_sec_sig_0001", Sig: validSig},
		},
	} {
		r, body := postRebindDirect(t, hubB.http.URL, outTokA, tc.req)
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("HMAC %s: status=%d, want 403 (body=%s)", tc.name, r.StatusCode, body)
		}
	}

	// 2) Time window ±10 minutes.
	for _, tc := range []struct {
		name  string
		delta time.Duration
	}{
		{"too_old", -11 * time.Minute},
		{"too_future", +11 * time.Minute},
	} {
		ts := curNow.Add(tc.delta).UnixMilli()
		nonce := "rb_win_" + tc.name
		req := PeerRebindRequest{
			HubID: hubA.sup.peers.hubID, Addrs: goodAddrs, TS: ts, Nonce: nonce,
			Sig: computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, ts, nonce, goodAddrs),
		}
		r, body := postRebindDirect(t, hubB.http.URL, outTokA, req)
		if r.StatusCode != http.StatusBadRequest {
			t.Fatalf("window %s: status=%d, want 400 (body=%s)", tc.name, r.StatusCode, body)
		}
	}

	// 3) SSRF IP policy unit check: block loopback/unspecified/link-local/metadata/multicast/198.18,
	//    allow LAN/VPN/Tailscale private IPs.
	blockedIPs := []string{
		"127.0.0.1", "127.1.2.3", "::1", "::ffff:127.0.0.1",
		"0.0.0.0", "0.1.2.3", "::",
		"169.254.169.254", "169.254.0.1", "::ffff:169.254.169.254", "fe80::1",
		"198.18.0.1", "198.19.255.254", "::ffff:198.18.0.1",
		"224.0.0.1", "239.255.255.250", "ff02::1", "255.255.255.255",
	}
	for _, s := range blockedIPs {
		ip := net.ParseIP(s)
		if ip == nil {
			t.Fatalf("bad test IP %q", s)
		}
		if err := checkPeerRebindIP(ip, false); err == nil {
			t.Fatalf("checkPeerRebindIP(%s, false) = nil, want blocked", s)
		}
	}
	allowedIPs := []string{
		"10.0.0.5", "172.16.12.34", "192.168.1.42",
		"100.64.1.2", "100.100.5.9", // Tailscale CGNAT range
		"fd7a:115c:a1e0::1", // Tailscale IPv6 ULA
		"203.0.113.10", "2001:db8::1",
	}
	for _, s := range allowedIPs {
		ip := net.ParseIP(s)
		if err := checkPeerRebindIP(ip, false); err != nil {
			t.Fatalf("checkPeerRebindIP(%s, false) = %v, want allowed", s, err)
		}
	}

	// Literal SSRF URLs rejected on POST /api/peer/rebind with 422 (allowLoopbackRebind == false by default).
	for i, badURL := range []string{
		"http://127.0.0.1:7788",
		"http://[::1]:7788",
		"http://localhost:7788",
		"http://198.18.0.1:7788",
		"http://198.19.1.2:7788",
	} {
		ts := curNow.UnixMilli() + int64(i+1)
		nonce := fmt.Sprintf("rb_ssrf_lit_%04d", i)
		addrs := []string{badURL}
		req := PeerRebindRequest{
			HubID: hubA.sup.peers.hubID, Addrs: addrs, TS: ts, Nonce: nonce,
			Sig: computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, ts, nonce, addrs),
		}
		r, body := postRebindDirect(t, hubB.http.URL, outTokA, req)
		if r.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("SSRF literal %s: status=%d, want 422 (body=%s)", badURL, r.StatusCode, body)
		}
	}

	// DNS Rebinding attack: hostname resolves to cloud metadata 169.254.169.254 or mixed [public, 169.254.169.254].
	hubB.sup.peers.rebindLookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("203.0.113.55"), net.ParseIP("169.254.169.254")}, nil
	}
	tsDNS := curNow.UnixMilli() + 20
	dnsAddrs := []string{"http://rebind-attack.example.test:7788"}
	reqDNS := PeerRebindRequest{
		HubID: hubA.sup.peers.hubID, Addrs: dnsAddrs, TS: tsDNS, Nonce: "rb_dns_rebind_01",
		Sig: computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, tsDNS, "rb_dns_rebind_01", dnsAddrs),
	}
	rDNS, bDNS := postRebindDirect(t, hubB.http.URL, outTokA, reqDNS)
	if rDNS.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("DNS rebinding: status=%d, want 422 (body=%s)", rDNS.StatusCode, bDNS)
	}
	hubB.sup.peers.rebindLookupIP = nil

	// 4) Two-step preflight anti-token-leak oracle tests + 3xx redirect block.
	hubB.sup.peers.allowLoopbackRebind = true
	var trapAuthSeen atomic.Int32
	var trapMode atomic.Int32 // 1=200 on step1, 2=wrong hub_id on 401, 3=wrong X-Collie-Auth on 401, 4=302 redirect, 5=pass step1 but wrong hub_id on step2
	trapSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "" {
			trapAuthSeen.Add(1)
		}
		switch trapMode.Load() {
		case 1: // returns 200 without 401 preflight
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hub_id": hubA.sup.peers.hubID})
		case 2: // 401 with wrong X-Collie-Hub-ID
			w.Header().Set(peerHubIDHeaderName, "hub_wrong_attacker")
			w.Header().Set(peerAuthHeaderName, peerAuthValUnauthorized)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		case 3: // 401 with missing/wrong X-Collie-Auth
			w.Header().Set(peerHubIDHeaderName, hubA.sup.peers.hubID)
			w.Header().Set(peerAuthHeaderName, "other_auth")
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		case 4: // 302 redirect to real hubA
			http.Redirect(w, r, hubA.http.URL+"/api/peer/ping", http.StatusFound)
		case 5: // passes step1, fails step2 hub_id check
			if auth == "" {
				w.Header().Set(peerHubIDHeaderName, hubA.sup.peers.hubID)
				w.Header().Set(peerAuthHeaderName, peerAuthValUnauthorized)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hub_id": "hub_mismatch_body"})
		}
	}))
	defer trapSrv.Close()

	for _, mode := range []int32{1, 2, 3, 4} {
		trapAuthSeen.Store(0)
		trapMode.Store(mode)
		ts := curNow.UnixMilli() + int64(100+mode)
		nonce := fmt.Sprintf("rb_trap_mode_%02d", mode)
		addrs := []string{trapSrv.URL}
		req := PeerRebindRequest{
			HubID: hubA.sup.peers.hubID, Addrs: addrs, TS: ts, Nonce: nonce,
			Sig: computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, ts, nonce, addrs),
		}
		r, body := postRebindDirect(t, hubB.http.URL, outTokA, req)
		if r.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("trap mode %d: status=%d, want 422 (body=%s)", mode, r.StatusCode, body)
		}
		if got := trapAuthSeen.Load(); got != 0 {
			t.Fatalf("CRITICAL: trap mode %d leaked tok_B_to_A %d time(s) after failed preflight!", mode, got)
		}
	}
	// Mode 5: Step 2 body hub_id mismatch -> 422, peer addrs untouched.
	trapMode.Store(5)
	tsM5 := curNow.UnixMilli() + 150
	reqM5 := PeerRebindRequest{
		HubID: hubA.sup.peers.hubID, Addrs: []string{trapSrv.URL}, TS: tsM5, Nonce: "rb_trap_mode_05",
		Sig: computePeerRebindSig(keyHBA, hubA.sup.peers.hubID, hubB.sup.peers.hubID, tsM5, "rb_trap_mode_05", []string{trapSrv.URL}),
	}
	rM5, _ := postRebindDirect(t, hubB.http.URL, outTokA, reqM5)
	if rM5.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("trap mode 5: status=%d, want 422", rM5.StatusCode)
	}
	pCheck, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if slices.Contains(pCheck.Addrs, trapSrv.URL) {
		t.Fatalf("trap URL must never be saved to peers.addrs")
	}

	// 5) Monotonic watermark persisted in kv['peer_rebind_wm_v1'].
	hubA2 := cloneHubViaMemoryExport(t, hubA, "SecAlice2")
	tsWM := curNow.UnixMilli() + 500
	reqWM := PeerRebindRequest{
		HubID: hubA2.sup.peers.hubID, Addrs: []string{hubA2.http.URL}, TS: tsWM, Nonce: "rb_wm_accept_01",
		Sig: computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, tsWM, "rb_wm_accept_01", []string{hubA2.http.URL}),
	}
	rWM, bWM := postRebindDirect(t, hubB.http.URL, outTokA, reqWM)
	if rWM.StatusCode != http.StatusOK {
		t.Fatalf("watermark baseline rebind failed: %d %s", rWM.StatusCode, bWM)
	}
	// Verify kv['peer_rebind_wm_v1'] exists and stores tsWM.
	var wmRaw string
	if err := hubB.sup.db.QueryRow(`SELECT v FROM kv WHERE k = ?`, peerRebindWMKVKey).Scan(&wmRaw); err != nil {
		t.Fatalf("kv[%s] missing: %v", peerRebindWMKVKey, err)
	}
	wmParsed := map[string]int64{}
	_ = json.Unmarshal([]byte(wmRaw), &wmParsed)
	if wmParsed[aIDOnB] != tsWM {
		t.Fatalf("watermark = %d, want %d", wmParsed[aIDOnB], tsWM)
	}
	// Replaying with older or equal ts and a new nonce must return 409.
	for _, replayTS := range []int64{tsWM - 1, tsWM} {
		nonce := fmt.Sprintf("rb_wm_replay_%d", replayTS)
		reqRep := PeerRebindRequest{
			HubID: hubA2.sup.peers.hubID, Addrs: []string{hubA2.http.URL}, TS: replayTS, Nonce: nonce,
			Sig: computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, replayTS, nonce, []string{hubA2.http.URL}),
		}
		rRep, bRep := postRebindDirect(t, hubB.http.URL, outTokA, reqRep)
		if rRep.StatusCode != http.StatusConflict {
			t.Fatalf("watermark replay ts=%d: status=%d, want 409 (body=%s)", replayTS, rRep.StatusCode, bRep)
		}
	}

	// 6) Per-peer rate limit: exactly 3 requests / minute, 4th returns 429 + Retry-After, recovers after 61s.
	hubB.sup.peers.mu.Lock()
	hubB.sup.peers.rebindRateMax = 3
	hubB.sup.peers.rebindRateWindow = time.Minute
	hubB.sup.peers.rebindLimiters = map[string]*peerRebindRateLimiter{}
	hubB.sup.peers.mu.Unlock()

	for i := 1; i <= 3; i++ {
		ts := tsWM + int64(i)
		nonce := fmt.Sprintf("rb_rl_ok_%02d", i)
		req := PeerRebindRequest{
			HubID: hubA2.sup.peers.hubID, Addrs: []string{hubA2.http.URL}, TS: ts, Nonce: nonce,
			Sig: computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, ts, nonce, []string{hubA2.http.URL}),
		}
		r, b := postRebindDirect(t, hubB.http.URL, outTokA, req)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("rate-limit req #%d: status=%d, want 200 (body=%s)", i, r.StatusCode, b)
		}
	}
	ts4 := tsWM + 4
	reqRL4 := PeerRebindRequest{
		HubID: hubA2.sup.peers.hubID, Addrs: []string{hubA2.http.URL}, TS: ts4, Nonce: "rb_rl_hit_04",
		Sig: computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, ts4, "rb_rl_hit_04", []string{hubA2.http.URL}),
	}
	rRL4, bRL4 := postRebindDirect(t, hubB.http.URL, outTokA, reqRL4)
	if rRL4.StatusCode != http.StatusTooManyRequests || rRL4.Header.Get("Retry-After") == "" {
		t.Fatalf("rate-limit req #4: status=%d Retry-After=%q, want 429 (body=%s)", rRL4.StatusCode, rRL4.Header.Get("Retry-After"), bRL4)
	}
	advanceClock(61 * time.Second)
	ts5 := curNow.UnixMilli()
	reqRL5 := PeerRebindRequest{
		HubID: hubA2.sup.peers.hubID, Addrs: []string{hubA2.http.URL}, TS: ts5, Nonce: "rb_rl_recover_05",
		Sig: computePeerRebindSig(keyHBA, hubA2.sup.peers.hubID, hubB.sup.peers.hubID, ts5, "rb_rl_recover_05", []string{hubA2.http.URL}),
	}
	rRL5, bRL5 := postRebindDirect(t, hubB.http.URL, outTokA, reqRL5)
	if rRL5.StatusCode != http.StatusOK {
		t.Fatalf("rate-limit recovery after 61s: status=%d, want 200 (body=%s)", rRL5.StatusCode, bRL5)
	}
}

// Group 3: pull_client skip, pull_server old-machine outbox event_type="rebind"
// (HMAC + reverse probe + ACK + poller switch to new hub), pull_server manual_required,
// and CLI parsePeerMigrate coverage.
func TestPeerMigratePullClientAndPullServerOutboxOrManual(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubOld := newTestPeerHub(t, "PullSrvOld")
	hubClient := newTestPeerHub(t, "PullCliBob")
	hubOld.sup.peers.pollWaitSec = 1
	hubClient.sup.peers.pollWaitSec = 1
	hubClient.sup.peers.pollBackoffBase = 50 * time.Millisecond
	hubClient.sup.peers.allowLoopbackRebind = true

	// Force pull_server <-> pull_client by advertising an unreachable local addr from hubClient.
	respInv, rawInv := hubOld.doOwner(http.MethodPost, "/api/super/peers/invite", map[string]any{"mode": "advise"})
	if respInv.StatusCode != http.StatusOK {
		t.Fatalf("invite: %d %s", respInv.StatusCode, rawInv)
	}
	var inv PeerInviteResult
	_ = json.Unmarshal(rawInv, &inv)

	// Pair with empty selfAddrs so hubOld accepts in pull_server mode and hubClient enters pull_client mode.
	viewOnCli, codePair, err := hubClient.sup.peers.PairWithInvite(context.Background(), inv.InviteCode, "", "advise", nil)
	if err != nil || codePair != http.StatusOK || viewOnCli.LinkMode != peerLinkPullClient {
		t.Fatalf("pull pair failed: code=%d err=%v view=%+v", codePair, err, viewOnCli)
	}
	peersOnOld, _ := hubOld.sup.peers.ListPeers()
	if len(peersOnOld) != 1 || peersOnOld[0].LinkMode != peerLinkPullServer {
		t.Fatalf("expected 1 pull_server peer on hubOld, got %+v", peersOnOld)
	}
	cliIDOnOld := peersOnOld[0].ID
	oldIDOnCli := viewOnCli.ID

	respApp, rawApp := hubOld.doOwner(http.MethodPost, "/api/super/peers/"+cliIDOnOld+"/approve", map[string]any{})
	if respApp.StatusCode != http.StatusOK {
		t.Fatalf("approve pull_server failed: %d %s", respApp.StatusCode, rawApp)
	}

	// Start pull_client poller so it activates and connects to hubOld.
	hubClient.sup.peers.Start(context.Background())
	t.Cleanup(func() { hubClient.sup.peers.Stop(2 * time.Second) })

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, _ := hubClient.sup.peers.GetPeer(oldIDOnCli)
		if p != nil && p.Status == "active" && hubOld.sup.peers.isPullOnline(cliIDOnOld) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !hubOld.sup.peers.isPullOnline(cliIDOnOld) {
		t.Fatalf("pull_client did not come online on hubOld")
	}

	// 1) pull_client running migrate skips pull_client peer cleanly.
	respSkip, rawSkip := hubClient.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	var skipRes PeerMigrateResult
	_ = json.Unmarshal(rawSkip, &skipRes)
	if respSkip.StatusCode != http.StatusOK || skipRes.Summary.SkippedPullClient != 1 || len(skipRes.Results) != 1 || skipRes.Results[0].Status != "skipped_pull_client" {
		t.Fatalf("pull_client migrate: status=%d res=%+v", respSkip.StatusCode, skipRes)
	}

	// 2) Clone hubOld -> hubNew (new pull_server URL) while hubOld is still online.
	hubNew := cloneHubViaMemoryExport(t, hubOld, "PullSrvNew")
	hubNew.sup.peers.pollWaitSec = 1

	// Run migrate on OLD hub with explicit --addr <hubNew.URL> -> enqueues outbox event_type="rebind".
	respQ, rawQ := hubOld.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"addr": hubNew.http.URL})
	var qRes PeerMigrateResult
	_ = json.Unmarshal(rawQ, &qRes)
	if respQ.StatusCode != http.StatusOK || qRes.Summary.QueuedOutbox != 1 || len(qRes.Results) != 1 || qRes.Results[0].Status != "queued_outbox" {
		t.Fatalf("old pull_server migrate --addr failed: status=%d res=%+v", respQ.StatusCode, qRes)
	}

	// Wait for hubClient poller to verify HMAC + probe hubNew + update addrs + ACK hubOld + switch poller to hubNew!
	deadline = time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		p, _ := hubClient.sup.peers.GetPeer(oldIDOnCli)
		var outboxLeft int
		_ = hubOld.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_outbox WHERE peer_id = ?`, cliIDOnOld).Scan(&outboxLeft)
		if p != nil && slices.Equal(p.Addrs, []string{hubNew.http.URL}) && outboxLeft == 0 && hubNew.sup.peers.isPullOnline(cliIDOnOld) {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	pAfter, _ := hubClient.sup.peers.GetPeer(oldIDOnCli)
	var outboxLeft int
	_ = hubOld.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_outbox WHERE peer_id = ?`, cliIDOnOld).Scan(&outboxLeft)
	if pAfter == nil || !slices.Equal(pAfter.Addrs, []string{hubNew.http.URL}) {
		t.Fatalf("hubClient addrs did not switch to hubNew: got %+v want [%s]", pAfter, hubNew.http.URL)
	}
	if outboxLeft != 0 {
		t.Fatalf("expected hubOld peer_outbox acked & empty, got %d remaining", outboxLeft)
	}
	if !hubNew.sup.peers.isPullOnline(cliIDOnOld) {
		t.Fatalf("expected hubClient poller restarted and online on hubNew")
	}

	// 3) Old pull_server already shut down: running migrate on a new hub without --addr returns manual_required + command hint.
	hubOrphan := cloneHubViaMemoryExport(t, hubOld, "PullSrvOrphan")
	hubOld.http.Close()
	respMan, rawMan := hubOrphan.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	var manRes PeerMigrateResult
	_ = json.Unmarshal(rawMan, &manRes)
	if respMan.StatusCode != http.StatusOK || manRes.Summary.ManualRequired != 1 || len(manRes.Results) != 1 || manRes.Results[0].Status != "manual_required" {
		t.Fatalf("orphan pull_server migrate: status=%d res=%+v", respMan.StatusCode, manRes)
	}
	if !strings.Contains(manRes.Results[0].Hint, "collie peer addr") || !strings.Contains(manRes.Results[0].Hint, hubOrphan.http.URL) {
		t.Fatalf("expected ready-to-send collie peer addr hint, got %q", manRes.Results[0].Hint)
	}

	// 4) CLI parsePeerMigrate flag parsing coverage.
	retry, addrs, asJSON, err := parsePeerMigrate([]string{"--retry", "--addr", "http://192.168.1.50:7788/", "--json"}, io.Discard)
	if err != nil || !retry || !asJSON || !slices.Equal(addrs, []string{"http://192.168.1.50:7788"}) {
		t.Fatalf("parsePeerMigrate failed: retry=%v addrs=%v json=%v err=%v", retry, addrs, asJSON, err)
	}
	if _, _, _, err := parsePeerMigrate([]string{"unexpected-pos"}, io.Discard); err == nil {
		t.Fatalf("expected error on unexpected positional arg")
	}
}

// Group 4: Offline direct retry queue (kv['peer_rebind_pending_v1'] TTL 7d),
// GET /api/super/peers pending_rebind_count, --retry, PingPeer & SendToPeer
// auto-piggyback flush, and legacy 404 unsupported_remote without 401 degradation.
func TestPeerMigrateOfflineRetryPiggybackAndLegacy404NoDegrade(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "RetryAlice")
	hubB := newTestPeerHub(t, "RetryBob")
	hubC := newTestPeerHub(t, "RetryCarol")
	hubB.sup.peers.allowLoopbackRebind = true
	hubC.sup.peers.allowLoopbackRebind = true

	bIDOnA, aIDOnB := pairDirectForMigrateTest(t, hubA, hubB)
	pairDirectForMigrateTest(t, hubA, hubC)

	// Migrate Hub A -> Hub A2.
	hubA2 := cloneHubViaMemoryExport(t, hubA, "RetryAlice2")
	hubA.http.Close()

	// Controllable clock on Hub A2 initialized to wall time for TTL check.
	var muNow sync.Mutex
	curNow := time.Now().UTC()
	hubA2.sup.peers.nowFn = func() time.Time {
		muNow.Lock()
		defer muNow.Unlock()
		return curNow
	}

	// Temporarily point Bob to a closed local port to simulate offline peer.
	deadSrv := httptest.NewServer(http.NewServeMux())
	deadURL := deadSrv.URL
	deadSrv.Close()
	if _, err := hubA2.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, `["`+deadURL+`"]`, bIDOnA); err != nil {
		t.Fatal(err)
	}

	// First migrate: Carol updates, Bob queues for retry.
	resp1, raw1 := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	var res1 PeerMigrateResult
	_ = json.Unmarshal(raw1, &res1)
	if resp1.StatusCode != http.StatusOK || res1.Summary.Updated != 1 || res1.Summary.QueuedRetry != 1 || res1.PendingRebindCount != 1 {
		t.Fatalf("offline migrate #1: status=%d res=%+v", resp1.StatusCode, res1)
	}

	// GET /api/super/peers must surface pending_rebind_count == 1.
	respList1, rawList1 := hubA2.doOwner(http.MethodGet, "/api/super/peers", nil)
	var list1 map[string]any
	_ = json.Unmarshal(rawList1, &list1)
	if respList1.StatusCode != http.StatusOK || int(list1["pending_rebind_count"].(float64)) != 1 {
		t.Fatalf("GET /api/super/peers expected pending_rebind_count=1, got %s", rawList1)
	}

	// Bring Bob back online on Hub A2 and run --retry.
	if _, err := hubA2.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, `["`+hubB.http.URL+`"]`, bIDOnA); err != nil {
		t.Fatal(err)
	}
	respRetry, rawRetry := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"retry": true})
	var retryRes PeerMigrateResult
	_ = json.Unmarshal(rawRetry, &retryRes)
	if respRetry.StatusCode != http.StatusOK || retryRes.Summary.Total != 1 || retryRes.Summary.Updated != 1 || retryRes.PendingRebindCount != 0 {
		t.Fatalf("migrate --retry failed: status=%d res=%+v", respRetry.StatusCode, retryRes)
	}
	// GET /api/super/peers must omit pending_rebind_count when 0.
	_, rawList2 := hubA2.doOwner(http.MethodGet, "/api/super/peers", nil)
	var list2 map[string]any
	_ = json.Unmarshal(rawList2, &list2)
	if _, exists := list2["pending_rebind_count"]; exists {
		t.Fatalf("GET /api/super/peers must omit pending_rebind_count when 0, got %s", rawList2)
	}

	// Auto-piggyback flush on PingPeer success.
	hubA3 := cloneHubViaMemoryExport(t, hubA2, "RetryAlice3")
	hubA3.sup.peers.upsertPendingRebind(bIDOnA, []string{hubA3.http.URL}, "offline")
	if hubA3.sup.peers.PendingRebindCount() != 1 {
		t.Fatalf("expected 1 pending rebind before PingPeer")
	}
	pingRes, pingCode := hubA3.sup.peers.PingPeer(context.Background(), bIDOnA)
	if pingCode != http.StatusOK || !pingRes.OK {
		t.Fatalf("PingPeer failed: code=%d res=%+v", pingCode, pingRes)
	}
	if hubA3.sup.peers.PendingRebindCount() != 0 {
		t.Fatalf("expected PingPeer success to piggyback-flush pending rebind to 0")
	}
	pAOnB, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnB.Addrs, []string{hubA3.http.URL}) {
		t.Fatalf("PingPeer piggyback did not update Hub B addrs: got %v want [%s]", pAOnB.Addrs, hubA3.http.URL)
	}

	// Auto-piggyback flush on SendToPeer success.
	hubA4 := cloneHubViaMemoryExport(t, hubA3, "RetryAlice4")
	hubA4.sup.peers.upsertPendingRebind(bIDOnA, []string{hubA4.http.URL}, "offline")
	apvTok := hubA4.approveSend()
	sendRes, sendCode, sendErr := hubA4.sup.peers.SendToPeer(context.Background(), bIDOnA, PeerSendRequest{
		Kind:          "fyi",
		Subject:       "迁机通知",
		Body:          "测试顺带补推",
		Confirm:       true,
		ApprovalToken: apvTok,
	}, hubA4.token)
	if sendErr != nil || sendCode != http.StatusOK || !sendRes.OK {
		t.Fatalf("SendToPeer failed: code=%d err=%v res=%+v", sendCode, sendErr, sendRes)
	}
	if hubA4.sup.peers.PendingRebindCount() != 0 {
		t.Fatalf("expected SendToPeer success to piggyback-flush pending rebind to 0")
	}
	pAOnB2, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnB2.Addrs, []string{hubA4.http.URL}) {
		t.Fatalf("SendToPeer piggyback did not update Hub B addrs: got %v want [%s]", pAOnB2.Addrs, hubA4.http.URL)
	}

	// Pending TTL 7-day expiry prunes automatically.
	hubA2.sup.peers.upsertPendingRebind(bIDOnA, []string{hubA2.http.URL}, "offline")
	if hubA2.sup.peers.PendingRebindCount() != 1 {
		t.Fatalf("expected 1 pending entry before TTL expiry")
	}
	muNow.Lock()
	curNow = curNow.Add(7*24*time.Hour + time.Minute)
	muNow.Unlock()
	if got := hubA2.sup.peers.PendingRebindCount(); got != 0 {
		t.Fatalf("expected expired pending entry pruned to 0, got %d", got)
	}

	// Legacy remote returning 404 on POST /api/peer/rebind -> unsupported_remote, ZERO 401 degradation!
	hubLegacySrc := newTestPeerHub(t, "LegacySrc")
	hubLegacySrc.sup.peers.authFailMinGap = -1
	legacyHubID := "hub_legacy_old404"
	legacySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/peer/rebind" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/peer/ping" {
			w.Header().Set(peerHubIDHeaderName, legacyHubID)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hub_id": legacyHubID, "hub_name": "OldCollie"})
			return
		}
		http.NotFound(w, r)
	}))
	defer legacySrv.Close()

	legacyPeer := &Peer{
		ID:          "old-pal",
		HubID:       legacyHubID,
		Name:        "OldCollie",
		Addrs:       []string{legacySrv.URL},
		Mode:        "advise",
		Status:      "active",
		LinkMode:    peerLinkDirect,
		InboundHash: hashToken(newPeerToken()),
		ProtocolVer: 2,
		CreatedAt:   time.Now().Unix(),
		UpdatedAt:   time.Now().Unix(),
	}
	if err := hubLegacySrc.sup.peers.savePeer(legacyPeer); err != nil {
		t.Fatal(err)
	}
	if err := hubLegacySrc.sup.secrets.Update("peer:old-pal", map[string]string{"outbound_token": newPeerToken()}); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 5; i++ {
		respLeg, rawLeg := hubLegacySrc.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
		var legRes PeerMigrateResult
		_ = json.Unmarshal(rawLeg, &legRes)
		if respLeg.StatusCode != http.StatusOK || legRes.Summary.UnsupportedRemote != 1 || legRes.PendingRebindCount != 0 {
			t.Fatalf("legacy 404 run #%d: status=%d res=%+v", i+1, respLeg.StatusCode, legRes)
		}
	}
	pLegAfter, _ := hubLegacySrc.sup.peers.GetPeer("old-pal")
	if pLegAfter.Status != "active" || pLegAfter.RevokedReason != "" {
		t.Fatalf("legacy 404 must NEVER trigger 401 degradation, got status=%q reason=%q", pLegAfter.Status, pLegAfter.RevokedReason)
	}
}

// Group 5 (Backend): memory_io 3 bug fixes (large avatar data URL intact,
// p.Addrs validatePeerAddrs, non-empty target hub_id mismatch merge -> 409 Conflict),
// announce_suggested omitempty, and Owner-only 401 enforcement on /api/super/peers/migrate.
func TestMemoryIOFixesAndNonOwnerMigrate401(t *testing.T) {
	disableAuthDelaysForTest(t)

	// 1) Large PNG data URL avatar (> 256 bytes, far larger than old 128-rune cap) survives export/import intact.
	hubSrc := newTestPeerHub(t, "MemSrc")
	hubPeer := newTestPeerHub(t, "MemPeer")
	peerIDOnSrc, _ := pairDirectForMigrateTest(t, hubSrc, hubPeer)

	largeAvatar := makeValidLargePNGAvatarDataURL(t)
	if err := hubSrc.sup.peers.SetPeerAvatar(peerIDOnSrc, largeAvatar); err != nil {
		t.Fatalf("SetPeerAvatar: %v", err)
	}
	_ = os.MkdirAll(hubSrc.sup.memDir(), 0o700)
	_ = os.WriteFile(filepath.Join(hubSrc.sup.memDir(), "instructions.md"), []byte("# Keep\n"), 0o600)

	expResp, srcZip := hubSrc.doOwner(http.MethodGet, "/api/memory/export", nil)
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("export src: %d %s", expResp.StatusCode, srcZip)
	}

	// Import into fresh empty hub (merge allowed when target has 0 peers; adopts hub_id & preserves full avatar).
	hubFresh := newTestPeerHub(t, "MemFresh")
	impFreshResp, impFreshRaw := importZipRaw(t, hubFresh, "merge", srcZip)
	if impFreshResp.StatusCode != http.StatusOK {
		t.Fatalf("fresh merge import failed: %d %s", impFreshResp.StatusCode, impFreshRaw)
	}
	var freshRes MemoryImportResult
	_ = json.Unmarshal(impFreshRaw, &freshRes)
	if !freshRes.AnnounceSuggested || freshRes.PeersImported != 1 {
		t.Fatalf("expected announce_suggested=true & peers_imported=1, got %+v", freshRes)
	}
	restoredPeer, _ := hubFresh.sup.peers.GetPeer(peerIDOnSrc)
	if restoredPeer == nil || restoredPeer.Avatar != largeAvatar {
		t.Fatalf("large avatar data URL was truncated or altered! got len=%d want len=%d", len(restoredPeer.Avatar), len(largeAvatar))
	}

	// Pure .md import (no peers) must omit announce_suggested.
	mdOnlyZip := makeTestZip(t, []struct {
		name string
		body []byte
		mode fs.FileMode
	}{{name: "instructions.md", body: []byte("# Only MD\n")}})
	mdResp, mdRaw := importZipRaw(t, hubFresh, "merge", mdOnlyZip)
	if mdResp.StatusCode != http.StatusOK {
		t.Fatalf("md-only import failed: %d %s", mdResp.StatusCode, mdRaw)
	}
	var mdMap map[string]any
	_ = json.Unmarshal(mdRaw, &mdMap)
	if _, exists := mdMap["announce_suggested"]; exists {
		t.Fatalf("announce_suggested must be omitted when no peers imported, got %s", mdRaw)
	}

	// 2) p.Addrs in peers-config.json strictly validated via validatePeerAddrs.
	for _, badAddr := range []string{
		"http://user:pass@192.168.1.10:7788",
		"http://192.168.1.10:7788/subpath",
		"http://192.168.1.10:7788?foo=bar",
		"http://169.254.169.254:80",
		"http://0.0.0.0:7788",
		"http://192.168.1.10:99999",
	} {
		badBundle := PeerBackupBundle{
			SchemaVersion: memoryPeerBundleVersion,
			HubID:         "hub_bad_addr",
			Enabled:       true,
			Peers: []PeerBackupRecord{{
				ID:          "p1",
				HubID:       "hub_p1",
				Name:        "P1",
				Addrs:       []string{badAddr},
				Mode:        "advise",
				Status:      "active",
				LinkMode:    peerLinkDirect,
				InboundHash: hashToken(newPeerToken()),
				ProtocolVer: 2,
			}},
		}
		rawB, _ := json.Marshal(badBundle)
		if _, err := parsePeerBackupBundle(rawB); err == nil {
			t.Fatalf("parsePeerBackupBundle accepted invalid addr %q, want error", badAddr)
		}
	}
	// Empty addrs on pull_server peer remains valid.
	pullBundle := PeerBackupBundle{
		SchemaVersion: memoryPeerBundleVersion,
		HubID:         "hub_pull_valid",
		Enabled:       true,
		Peers: []PeerBackupRecord{{
			ID:          "pull-p1",
			HubID:       "hub_pull_p1",
			Name:        "PullP1",
			Addrs:       []string{},
			Mode:        "advise",
			Status:      "active",
			LinkMode:    peerLinkPullServer,
			InboundHash: hashToken(newPeerToken()),
			ProtocolVer: 2,
		}},
	}
	rawPullB, _ := json.Marshal(pullBundle)
	if _, err := parsePeerBackupBundle(rawPullB); err != nil {
		t.Fatalf("pull_server with empty addrs must be accepted, got err=%v", err)
	}

	// 3) Non-empty target Hub with local_hub_id != bundle.hub_id: merge MUST return 409 Conflict
	//    without creating backups or mutating memory/peers; --replace succeeds.
	hubBusy := newTestPeerHub(t, "MemBusy")
	hubOther := newTestPeerHub(t, "MemOther")
	pairDirectForMigrateTest(t, hubBusy, hubOther)
	origHubID := hubBusy.sup.peers.hubID
	_ = os.MkdirAll(hubBusy.sup.memDir(), 0o700)
	_ = os.WriteFile(filepath.Join(hubBusy.sup.memDir(), "instructions.md"), []byte("# BusyOrig\n"), 0o600)

	confResp, confRaw := importZipRaw(t, hubBusy, "merge", srcZip)
	if confResp.StatusCode != http.StatusConflict {
		t.Fatalf("cross-hub merge on non-empty target: status=%d, want 409 (body=%s)", confResp.StatusCode, confRaw)
	}
	if hubBusy.sup.peers.hubID != origHubID {
		t.Fatalf("hub_id mutated on rejected 409 merge")
	}
	if gotBytes, _ := os.ReadFile(filepath.Join(hubBusy.sup.memDir(), "instructions.md")); string(gotBytes) != "# BusyOrig\n" {
		t.Fatalf("memory file mutated on rejected 409 merge: %q", string(gotBytes))
	}
	if baks, err := os.ReadDir(filepath.Join(hubBusy.sup.routerDir(), "memory-backups")); err == nil && len(baks) > 0 {
		t.Fatalf("expected 0 backups created on rejected 409 merge, got %d", len(baks))
	}

	// Explicit replace succeeds and adopts hubSrc's hub_id.
	repResp, repRaw := importZipRaw(t, hubBusy, "replace", srcZip)
	if repResp.StatusCode != http.StatusOK {
		t.Fatalf("explicit replace on non-empty target failed: %d %s", repResp.StatusCode, repRaw)
	}
	if hubBusy.sup.peers.hubID != hubSrc.sup.peers.hubID {
		t.Fatalf("replace did not adopt hub_id: got %q want %q", hubBusy.sup.peers.hubID, hubSrc.sup.peers.hubID)
	}

	// Same hub_id merge on non-empty target succeeds.
	sameResp, sameRaw := importZipRaw(t, hubBusy, "merge", srcZip)
	if sameResp.StatusCode != http.StatusOK {
		t.Fatalf("same-hub merge should succeed: %d %s", sameResp.StatusCode, sameRaw)
	}

	// 4) Owner-only enforcement on POST /api/super/peers/migrate (excluded from pairedDeviceAllowed).
	// Unauthenticated -> 401.
	reqUnauth, _ := http.NewRequest(http.MethodPost, hubSrc.http.URL+"/api/super/peers/migrate", bytes.NewReader([]byte(`{}`)))
	respUnauth, err := hubSrc.client.Do(reqUnauth)
	if err != nil {
		t.Fatal(err)
	}
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated migrate: status=%d, want 401", respUnauth.StatusCode)
	}

	// Paired machine token (allowed on GET /api/super/peers, MUST be 401 on POST /api/super/peers/migrate).
	code, _ := hubSrc.srv.auths.newCode("machine")
	_, machineTok, err := hubSrc.srv.auths.redeem(code, "machine", "worker-node", "linux")
	if err != nil {
		t.Fatalf("redeem machine token: %v", err)
	}
	reqMachList, _ := http.NewRequest(http.MethodGet, hubSrc.http.URL+"/api/super/peers", nil)
	reqMachList.Header.Set("Authorization", "Bearer "+machineTok)
	respMachList, err := hubSrc.client.Do(reqMachList)
	if err != nil {
		t.Fatal(err)
	}
	respMachList.Body.Close()
	if respMachList.StatusCode != http.StatusOK {
		t.Fatalf("sanity check: machine token should access GET /api/super/peers, got %d", respMachList.StatusCode)
	}

	reqMachMig, _ := http.NewRequest(http.MethodPost, hubSrc.http.URL+"/api/super/peers/migrate", bytes.NewReader([]byte(`{}`)))
	reqMachMig.Header.Set("Authorization", "Bearer "+machineTok)
	reqMachMig.Header.Set("Content-Type", "application/json")
	respMachMig, err := hubSrc.client.Do(reqMachMig)
	if err != nil {
		t.Fatal(err)
	}
	respMachMig.Body.Close()
	if respMachMig.StatusCode != http.StatusUnauthorized {
		t.Fatalf("paired machine token on POST /api/super/peers/migrate: status=%d, want 401", respMachMig.StatusCode)
	}
}

// Regression P2-1: Uppercase hostnames in selfAddrs / publicURLs must canonicalize
// identically to HandleRebind's validatePeerAddrs so HMAC never fails with 403,
// and isSelfOnlyAddrs must compare case-insensitively.
func TestPeerMigrateUppercaseHostHMACAndSelfOnlyNorm(t *testing.T) {
	disableAuthDelaysForTest(t)

	if !isSelfOnlyAddrs([]string{"http://myhub.example.test:7788"}, []string{"http://MyHub.EXAMPLE.TEST:7788/"}) {
		t.Fatalf("isSelfOnlyAddrs must match case-insensitively across uppercase/lowercase hostnames")
	}
	if !isSelfOnlyAddrs([]string{"http://MyHub.EXAMPLE.TEST:7788"}, []string{"http://myhub.example.test:7788"}) {
		t.Fatalf("isSelfOnlyAddrs must canonicalize targetAddrs host case as well")
	}
	if isSelfOnlyAddrs([]string{"http://other.example.test:7788"}, []string{"http://MyHub.EXAMPLE.TEST:7788"}) {
		t.Fatalf("isSelfOnlyAddrs must return false for distinct hosts")
	}

	hubA1 := newTestPeerHub(t, "UpperOld")
	hubB := newTestPeerHub(t, "UpperBob")
	hubB.sup.peers.allowLoopbackRebind = true

	_, aIDOnB := pairDirectForMigrateTest(t, hubA1, hubB)
	hubA2 := cloneHubViaMemoryExport(t, hubA1, "UpperNew")
	hubA1.http.Close()

	// Extract hubA2's ephemeral port and advertise it with an UPPERCASE hostname.
	_, portA2, err := net.SplitHostPort(strings.TrimPrefix(hubA2.http.URL, "http://"))
	if err != nil {
		t.Fatalf("split host port %q: %v", hubA2.http.URL, err)
	}
	upperURL := "http://MyHub.EXAMPLE.TEST:" + portA2
	lowerURL := "http://myhub.example.test:" + portA2
	hubA2.srv.publicURLs = []string{upperURL}
	hubB.sup.peers.rebindLookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		if strings.EqualFold(host, "myhub.example.test") {
			return []net.IP{net.ParseIP("127.0.0.1")}, nil
		}
		return nil, fmt.Errorf("unexpected lookup %q", host)
	}

	// Migrate without explicit --addr (uses hubA2.srv.publicURLs -> cleanSelf).
	resp, raw := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{})
	var res PeerMigrateResult
	_ = json.Unmarshal(raw, &res)
	if resp.StatusCode != http.StatusOK || res.Summary.Updated != 1 || len(res.Results) != 1 || res.Results[0].Status != "updated" {
		t.Fatalf("uppercase selfAddrs migrate failed (regression P2-1): status=%d res=%+v", resp.StatusCode, res)
	}
	pAOnB, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnB.Addrs, []string{lowerURL}) {
		t.Fatalf("Hub B addrs = %v, want [%s]", pAOnB.Addrs, lowerURL)
	}
}

// Regression P2-2: --retry without --addr must use persisted ent.Addrs (not overwrite
// with cleanSelf) and enforce the loopback gate against effective target addrs.
func TestPeerMigrateRetryPreservesPendingAddrsAndLoopbackGate(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubA1 := newTestPeerHub(t, "RetryKeep1")
	hubB := newTestPeerHub(t, "RetryKeepBob")
	hubB.sup.peers.allowLoopbackRebind = true

	bIDOnA, aIDOnB := pairDirectForMigrateTest(t, hubA1, hubB)
	hubA2 := cloneHubViaMemoryExport(t, hubA1, "RetryKeep2")
	hubA3 := cloneHubViaMemoryExport(t, hubA1, "RetryKeep3")
	hubA1.http.Close()

	// Point Bob to a closed port on hubA2, then run migrate --addr hubA3.URL so
	// peer_rebind_pending_v1 records [hubA3.URL] (distinct from hubA2's own cleanSelf).
	deadSrv := httptest.NewServer(http.NewServeMux())
	deadURL := deadSrv.URL
	deadSrv.Close()
	if _, err := hubA2.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, `["`+deadURL+`"]`, bIDOnA); err != nil {
		t.Fatal(err)
	}
	respQ, rawQ := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"addr": hubA3.http.URL})
	var resQ PeerMigrateResult
	_ = json.Unmarshal(rawQ, &resQ)
	if respQ.StatusCode != http.StatusOK || resQ.Summary.QueuedRetry != 1 {
		t.Fatalf("seed queued_retry failed: status=%d res=%+v", respQ.StatusCode, resQ)
	}

	// Retry while Bob is still offline WITHOUT --addr: ent.Addrs must stay [hubA3.URL], NOT overwritten by hubA2.URL.
	respStillOff, rawStillOff := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"retry": true})
	var resStillOff PeerMigrateResult
	_ = json.Unmarshal(rawStillOff, &resStillOff)
	if respStillOff.StatusCode != http.StatusOK || resStillOff.Summary.QueuedRetry != 1 {
		t.Fatalf("retry while offline failed: status=%d res=%+v", respStillOff.StatusCode, resStillOff)
	}
	if !slices.Equal(resStillOff.Addrs, []string{hubA3.http.URL}) {
		t.Fatalf("retry result addrs = %v, want preserved [%s] (not cleanSelf %s)", resStillOff.Addrs, hubA3.http.URL, hubA2.http.URL)
	}
	entAfter, ok := hubA2.sup.peers.getPendingRebind(bIDOnA)
	if !ok || !slices.Equal(entAfter.Addrs, []string{hubA3.http.URL}) {
		t.Fatalf("pending entry overwritten by cleanSelf! got %+v want [%s]", entAfter, hubA3.http.URL)
	}

	// Bring Bob online and run --retry WITHOUT --addr: Bob must switch to hubA3.URL (ent.Addrs), NOT hubA2.URL.
	if _, err := hubA2.sup.db.Exec(`UPDATE peers SET addrs=? WHERE id=?`, `["`+hubB.http.URL+`"]`, bIDOnA); err != nil {
		t.Fatal(err)
	}
	respRetry, rawRetry := hubA2.doOwner(http.MethodPost, "/api/super/peers/migrate", map[string]any{"retry": true})
	var resRetry PeerMigrateResult
	_ = json.Unmarshal(rawRetry, &resRetry)
	if respRetry.StatusCode != http.StatusOK || resRetry.Summary.Updated != 1 || resRetry.PendingRebindCount != 0 {
		t.Fatalf("retry online failed: status=%d res=%+v", respRetry.StatusCode, resRetry)
	}
	pAOnB, _ := hubB.sup.peers.GetPeer(aIDOnB)
	if !slices.Equal(pAOnB.Addrs, []string{hubA3.http.URL}) {
		t.Fatalf("retry pushed wrong addr to Bob: got %v want [%s]", pAOnB.Addrs, hubA3.http.URL)
	}

	// Loopback gate checks effective addrs on production-mode Hub (allowLoopbackInvite=false, allowLoopbackRebind=false).
	hubProd := newTestPeerHub(t, "ProdRetryGate")
	hubProd.sup.peers.allowLoopbackInvite = false
	hubProd.sup.peers.allowLoopbackRebind = false
	prodPeer := &Peer{
		ID:          "prod-pal",
		HubID:       "hub_prod_pal",
		Name:        "ProdPal",
		Addrs:       []string{deadURL},
		Mode:        "advise",
		Status:      "active",
		LinkMode:    peerLinkDirect,
		InboundHash: hashToken(newPeerToken()),
		ProtocolVer: 2,
		CreatedAt:   time.Now().Unix(),
		UpdatedAt:   time.Now().Unix(),
	}
	if err := hubProd.sup.peers.savePeer(prodPeer); err != nil {
		t.Fatal(err)
	}
	if err := hubProd.sup.secrets.Update("peer:prod-pal", map[string]string{"outbound_token": newPeerToken()}); err != nil {
		t.Fatal(err)
	}

	// (a) selfAddrs is loopback-only, but ent.Addrs is non-loopback -> allowed (queues retry, NOT 400 loopback error).
	hubProd.sup.peers.upsertPendingRebind("prod-pal", []string{"http://198.51.100.10:7788"}, "offline")
	resNonLoop, codeNonLoop, errNonLoop := hubProd.sup.peers.MigratePeers(context.Background(), PeerMigrateRequest{Retry: true}, []string{"http://127.0.0.1:7788"})
	if errNonLoop != nil || codeNonLoop != http.StatusOK || resNonLoop.Summary.QueuedRetry != 1 {
		t.Fatalf("retry with non-loopback ent.Addrs & loopback selfAddrs should pass gate: code=%d err=%v res=%+v", codeNonLoop, errNonLoop, resNonLoop)
	}

	// (b) ent.Addrs is loopback-only on production Hub -> rejected by loopback gate with 400.
	hubProd.sup.peers.upsertPendingRebind("prod-pal", []string{"http://127.0.0.1:7788"}, "offline")
	_, codeLoop, errLoop := hubProd.sup.peers.MigratePeers(context.Background(), PeerMigrateRequest{Retry: true}, []string{"http://198.51.100.99:7788"})
	if codeLoop != http.StatusBadRequest || peerErrorCode(errLoop) != peerErrCodeLoopbackOnlyGenerate {
		t.Fatalf("retry with loopback-only ent.Addrs must fail loopback gate with 400, got code=%d err=%v", codeLoop, errLoop)
	}
}

// Regression P2-3: memory_io replace mode must wipe old Hub's peer_rebind_pending_v1,
// peer_rebind_wm_v1, and peer_rebind integration_dedup rows plus clear in-memory cache.
func TestMemoryImportReplaceClearsRebindPendingAndWatermark(t *testing.T) {
	disableAuthDelaysForTest(t)

	hubSrc := newTestPeerHub(t, "RepSrc")
	hubPeer := newTestPeerHub(t, "RepPeer")
	hubPeer.sup.peers.allowLoopbackRebind = true
	peerIDOnSrc, srcIDOnPeer := pairDirectForMigrateTest(t, hubSrc, hubPeer)

	_ = os.MkdirAll(hubSrc.sup.memDir(), 0o700)
	_ = os.WriteFile(filepath.Join(hubSrc.sup.memDir(), "instructions.md"), []byte("# Src\n"), 0o600)
	expResp, srcZip := hubSrc.doOwner(http.MethodGet, "/api/memory/export", nil)
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("export src failed: %d", expResp.StatusCode)
	}

	// Prepare target Hub with stale pending_rebind, huge future watermark, and dedup nonce
	// under the SAME peer ID (`peerIDOnSrc`) before running mode=replace!
	hubTarget := newTestPeerHub(t, "RepTarget")
	hubTarget.sup.peers.allowLoopbackRebind = true
	stalePeer := &Peer{
		ID:          peerIDOnSrc,
		HubID:       "hub_stale_old",
		Name:        "StaleSameID",
		Addrs:       []string{"http://198.51.100.1:7788"},
		Mode:        "advise",
		Status:      "active",
		LinkMode:    peerLinkDirect,
		InboundHash: hashToken(newPeerToken()),
		ProtocolVer: 2,
		CreatedAt:   time.Now().Unix(),
		UpdatedAt:   time.Now().Unix(),
	}
	if err := hubTarget.sup.peers.savePeer(stalePeer); err != nil {
		t.Fatal(err)
	}
	hubTarget.sup.peers.upsertPendingRebind(peerIDOnSrc, []string{"http://198.51.100.2:7788"}, "stale-offline")
	if hubTarget.sup.peers.PendingRebindCount() != 1 {
		t.Fatalf("expected warmed pending cache == 1 before replace")
	}
	hugeFutureWM := time.Now().Add(24 * time.Hour).UnixMilli()
	wmJSON, _ := json.Marshal(map[string]int64{peerIDOnSrc: hugeFutureWM})
	if _, err := hubTarget.sup.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, peerRebindWMKVKey, string(wmJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err := hubTarget.sup.db.Exec(`INSERT INTO integration_dedup(source,dedup_key,seen_at) VALUES(?,?,?)`,
		peerRebindDedupSourcePrefix+peerIDOnSrc, "rb_stale_nonce:deadbeef", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}

	// Execute mode=replace import on hubTarget.
	repResp, repRaw := importZipRaw(t, hubTarget, "replace", srcZip)
	if repResp.StatusCode != http.StatusOK {
		t.Fatalf("replace import failed: %d %s", repResp.StatusCode, repRaw)
	}

	// Both kv keys and dedup rows must be gone, and PendingRebindCount cache must be 0.
	if got := hubTarget.sup.peers.PendingRebindCount(); got != 0 {
		t.Fatalf("PendingRebindCount after replace = %d, want 0", got)
	}
	var kvLeft int
	_ = hubTarget.sup.db.QueryRow(`SELECT COUNT(*) FROM kv WHERE k IN (?, ?)`, peerRebindPendingKVKey, peerRebindWMKVKey).Scan(&kvLeft)
	if kvLeft != 0 {
		t.Fatalf("expected 0 stale rebind kv rows after replace, got %d", kvLeft)
	}
	var dedupLeft int
	_ = hubTarget.sup.db.QueryRow(`SELECT COUNT(*) FROM integration_dedup WHERE source >= ? AND source < ?`, peerRebindDedupSourcePrefix, "peer_rebind;").Scan(&dedupLeft)
	if dedupLeft != 0 {
		t.Fatalf("expected 0 stale peer_rebind dedup rows after replace, got %d", dedupLeft)
	}

	// Verify hubPeer can now send a valid rebind with current ts (< hugeFutureWM) to hubTarget without 409!
	pOnPeer, _ := hubPeer.sup.peers.GetPeer(srcIDOnPeer)
	outTokFromPeer := hubPeer.sup.secrets.GetKey("peer:"+srcIDOnPeer, "outbound_token")
	keyH, err := peerRebindHMACKeyFromInboundHash(pOnPeer.InboundHash)
	if err != nil {
		t.Fatal(err)
	}
	tsNow := time.Now().UnixMilli()
	nonceNow := "rb_after_replace_01"
	reqNow := PeerRebindRequest{
		HubID: hubPeer.sup.peers.hubID,
		Addrs: []string{hubPeer.http.URL},
		TS:    tsNow,
		Nonce: nonceNow,
		Sig:   computePeerRebindSig(keyH, hubPeer.sup.peers.hubID, hubTarget.sup.peers.hubID, tsNow, nonceNow, []string{hubPeer.http.URL}),
	}
	rNow, bNow := postRebindDirect(t, hubTarget.http.URL, outTokFromPeer, reqNow)
	if rNow.StatusCode != http.StatusOK {
		t.Fatalf("rebind after replace failed with stale watermark? status=%d body=%s", rNow.StatusCode, bNow)
	}
}

// Regression P2-4 & KISS-3:
//  1. pull_client outbox deterministic 422 (ssrf_blocked / missing_outbound_token) MUST ACK
//     and skip instead of head-of-line blocking subsequent outbox events for 7 days, while
//     transient 422 (rebind_probe_failed) remains unacked for retry.
//  2. auth_failed peer with unchanged multi-addr list hitting a non-primary live addr MUST
//     promote the live addr to index 0 (not revert moveAddrFirst).
func TestPeerPullOutboxDeterministic422AndAuthFailedMultiAddrPromote(t *testing.T) {
	disableAuthDelaysForTest(t)

	// Part A: pull_server -> pull_client deterministic 422 does not block subsequent inbox event.
	hubSrv := newTestPeerHub(t, "Pull422Srv")
	hubCli := newTestPeerHub(t, "Pull422Cli")
	hubSrv.sup.peers.pollWaitSec = 1
	hubCli.sup.peers.pollWaitSec = 1
	hubCli.sup.peers.pollBackoffBase = 40 * time.Millisecond
	// Keep allowLoopbackRebind=false on hubCli so http://127.0.0.1:7788 triggers deterministic 422 ssrf_blocked!
	hubCli.sup.peers.allowLoopbackRebind = false

	_, rawInv := hubSrv.doOwner(http.MethodPost, "/api/super/peers/invite", map[string]any{"mode": "advise"})
	var inv PeerInviteResult
	_ = json.Unmarshal(rawInv, &inv)
	viewCli, codePair, err := hubCli.sup.peers.PairWithInvite(context.Background(), inv.InviteCode, "", "advise", nil)
	if err != nil || codePair != http.StatusOK {
		t.Fatalf("pull pair: code=%d err=%v", codePair, err)
	}
	peersSrv, _ := hubSrv.sup.peers.ListPeers()
	cliIDOnSrv := peersSrv[0].ID
	srvIDOnCli := viewCli.ID
	if respApp, rawApp := hubSrv.doOwner(http.MethodPost, "/api/super/peers/"+cliIDOnSrv+"/approve", map[string]any{}); respApp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", respApp.StatusCode, rawApp)
	}

	// Enqueue a validly signed rebind targeting forbidden loopback 127.0.0.1:7788 (deterministic 422 ssrf_blocked).
	pCliOnSrv, _ := hubSrv.sup.peers.GetPeer(cliIDOnSrv)
	ssrfRebindReq, err := hubSrv.sup.peers.buildSignedRebindRequest(pCliOnSrv, []string{"http://127.0.0.1:7788"})
	if err != nil {
		t.Fatal(err)
	}
	rawSSRF, _ := json.Marshal(ssrfRebindReq)
	if err := hubSrv.sup.peers.enqueueOutboxRebind(cliIDOnSrv, rawSSRF); err != nil {
		t.Fatal(err)
	}
	// Follow immediately with a normal inbox message in peer_outbox.
	apvTok := hubSrv.approveSend()
	if _, sendCode, sendErr := hubSrv.sup.peers.SendToPeer(context.Background(), cliIDOnSrv, PeerSendRequest{
		Kind:          "fyi",
		Subject:       "后续消息不阻塞",
		Body:          "验证确定性422不会队头阻塞",
		Confirm:       true,
		ApprovalToken: apvTok,
	}, hubSrv.token); sendErr != nil || sendCode != http.StatusOK {
		t.Fatalf("SendToPeer queued inbox failed: code=%d err=%v", sendCode, sendErr)
	}

	// Start pull_client poller and verify BOTH the poison 422 rebind is ACKed and the follow-up inbox is delivered!
	hubCli.sup.peers.Start(context.Background())
	t.Cleanup(func() { hubCli.sup.peers.Stop(2 * time.Second) })

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var outboxLeft int
		_ = hubSrv.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_outbox WHERE peer_id = ?`, cliIDOnSrv).Scan(&outboxLeft)
		var inboxRecv int
		_ = hubCli.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_messages WHERE peer_id = ? AND direction = 'in'`, srvIDOnCli).Scan(&inboxRecv)
		if outboxLeft == 0 && inboxRecv >= 1 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	var outboxLeft, inboxRecv int
	_ = hubSrv.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_outbox WHERE peer_id = ?`, cliIDOnSrv).Scan(&outboxLeft)
	_ = hubCli.sup.db.QueryRow(`SELECT COUNT(*) FROM peer_messages WHERE peer_id = ? AND direction = 'in'`, srvIDOnCli).Scan(&inboxRecv)
	if outboxLeft != 0 || inboxRecv < 1 {
		t.Fatalf("deterministic 422 blocked outbox queue! outboxLeft=%d inboxRecv=%d", outboxLeft, inboxRecv)
	}

	// Verify transient 422 (rebind_probe_failed) still returns ack=false, transient=true,
	// whereas missing_outbound_token returns ack=true, transient=false.
	curCli, _ := hubCli.sup.peers.GetPeer(srvIDOnCli)
	hubCli.sup.peers.allowLoopbackRebind = true
	deadSrv := httptest.NewServer(http.NewServeMux())
	deadURL := deadSrv.URL
	deadSrv.Close()
	transReq, err := hubSrv.sup.peers.buildSignedRebindRequest(pCliOnSrv, []string{deadURL})
	if err != nil {
		t.Fatal(err)
	}
	rawTrans, _ := json.Marshal(transReq)
	ackT, rebT, transT := hubCli.sup.peers.consumePollRebindEvent(context.Background(), curCli, rawTrans)
	if ackT || rebT || !transT {
		t.Fatalf("rebind_probe_failed must defer retry: got ack=%v rebound=%v transient=%v", ackT, rebT, transT)
	}

	// Simulate missing_outbound_token -> deterministic 422 -> MUST ACK (ack=true, transient=false).
	_ = hubCli.sup.secrets.Delete("peer:" + srvIDOnCli)
	ackM, rebM, transM := hubCli.sup.peers.consumePollRebindEvent(context.Background(), curCli, rawTrans)
	if !ackM || rebM || transM {
		t.Fatalf("missing_outbound_token must ACK & skip: got ack=%v rebound=%v transient=%v", ackM, rebM, transM)
	}

	// Part B (KISS-3): auth_failed peer with unchanged multi-addr list [deadURL, hubA.URL]
	// hitting non-primary live addr promotes hubA.URL to Addrs[0].
	hubMA := newTestPeerHub(t, "MultiAddrA")
	hubMB := newTestPeerHub(t, "MultiAddrB")
	hubMB.sup.peers.allowLoopbackRebind = true
	bID, aID := pairDirectForMigrateTest(t, hubMA, hubMB)
	multiAddrs := []string{deadURL, hubMA.http.URL}
	multiJSON, _ := json.Marshal(multiAddrs)
	if _, err := hubMB.sup.db.Exec(`UPDATE peers SET status='auth_failed', addrs=? WHERE id=?`, string(multiJSON), aID); err != nil {
		t.Fatal(err)
	}
	pBOnMA, _ := hubMA.sup.peers.GetPeer(bID)
	outTokMA := hubMA.sup.secrets.GetKey("peer:"+bID, "outbound_token")
	reqMulti, err := hubMA.sup.peers.buildSignedRebindRequest(pBOnMA, multiAddrs)
	if err != nil {
		t.Fatal(err)
	}
	rMulti, bMulti := postRebindDirect(t, hubMB.http.URL, outTokMA, reqMulti)
	var multiResp PeerRebindResponse
	_ = json.Unmarshal(bMulti, &multiResp)
	if rMulti.StatusCode != http.StatusOK || !multiResp.OK || multiResp.ChosenAddr != hubMA.http.URL || multiResp.Unchanged {
		t.Fatalf("auth_failed multi-addr promote failed: status=%d resp=%+v", rMulti.StatusCode, multiResp)
	}
	pHealedMulti, _ := hubMB.sup.peers.GetPeer(aID)
	if pHealedMulti.Status != "active" || !slices.Equal(pHealedMulti.Addrs, []string{hubMA.http.URL, deadURL}) {
		t.Fatalf("expected promoted addrs [%s %s] & active, got status=%q addrs=%v", hubMA.http.URL, deadURL, pHealedMulti.Status, pHealedMulti.Addrs)
	}
}
