package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// pairTestPeerHubs pairs hubA <-> hubB via permanent business card + approve and
// returns (peerBOnA, peerAOnB).
func pairTestPeerHubs(t *testing.T, hubA, hubB *testPeerHub, modeA, modeB string) (string, string) {
	t.Helper()
	if modeA == "" {
		modeA = "advise"
	}
	if modeB == "" {
		modeB = "advise"
	}
	resp, raw := hubA.doOwner("POST", "/api/super/peers/invite", map[string]any{"mode": modeA})
	if resp.StatusCode != 200 {
		t.Fatalf("invite on A: %d %s", resp.StatusCode, raw)
	}
	var inv PeerInviteResult
	if err := json.Unmarshal(raw, &inv); err != nil {
		t.Fatalf("unmarshal invite: %v", err)
	}
	resp, raw = hubB.doOwner("POST", "/api/super/peers/pair", map[string]any{
		"invite_code": inv.InviteCode,
		"mode":        modeB,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("pair B->A: %d %s", resp.StatusCode, raw)
	}
	var pairRes struct {
		Peer PeerView `json:"peer"`
	}
	_ = json.Unmarshal(raw, &pairRes)
	peerAOnB := pairRes.Peer.ID

	_, raw = hubA.doOwner("GET", "/api/super/peers", nil)
	var listA struct {
		Peers []PeerView `json:"peers"`
	}
	_ = json.Unmarshal(raw, &listA)
	hubBID, _, _ := hubB.sup.peers.Identity()
	var peerBOnA string
	for _, p := range listA.Peers {
		if p.HubID == hubBID {
			peerBOnA = p.ID
			break
		}
	}
	if peerBOnA == "" {
		t.Fatalf("peer B not found on A: %+v", listA.Peers)
	}
	resp, raw = hubA.doOwner("POST", "/api/super/peers/"+peerBOnA+"/approve", map[string]any{"mode": modeA})
	if resp.StatusCode != 200 {
		t.Fatalf("approve B on A: %d %s", resp.StatusCode, raw)
	}
	return peerBOnA, peerAOnB
}

func setPeerAutoApproveDirectForTest(t *testing.T, hub *testPeerHub, peerID string, on bool) {
	t.Helper()
	val := 0
	if on {
		val = 1
	}
	if _, err := hub.sup.db.Exec(`UPDATE peers SET auto_approve_send=? WHERE id=?`, val, peerID); err != nil {
		t.Fatalf("set auto_approve_send: %v", err)
	}
}

func issueAndActivateBroadcastApproval(t *testing.T, sp *Super, circleID, payloadSHA string) string {
	t.Helper()
	scope, err := normalizeApprovalScope(
		approvalActionPeerBroadcast,
		"circle:"+circleID,
		payloadSHA,
		[]string{"1"},
		[]string{"确认广播", "取消"},
	)
	if err != nil {
		t.Fatalf("normalizeApprovalScope: %v", err)
	}
	e, _, _, _, err := sp.postReplyWithRemind(
		mainThread,
		"批量广播审批草稿",
		"",
		"",
		[]string{"确认广播", "取消"},
		false,
		nil,
		SourceMeta{},
		false,
		false,
		"",
		nil,
		"",
		"",
		nil,
		scope,
	)
	if err != nil {
		t.Fatalf("postReplyWithRemind: %v", err)
	}
	sp.mu.Lock()
	tok, ok := sp.activateApprovalOnPickLocked(e.ID, "确认广播", "t-bc-approve", sp.now())
	sp.mu.Unlock()
	if !ok || tok == "" {
		t.Fatalf("failed to activate broadcast approval token for %s", e.ID)
	}
	return tok
}

func TestPeerCirclesCRUDAndBackupRoundtrip(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Alice")
	hubB := newTestPeerHub(t, "Bob")
	hubC := newTestPeerHub(t, "Carol")

	bobID, _ := pairTestPeerHubs(t, hubA, hubB, "advise", "advise")
	carolID, _ := pairTestPeerHubs(t, hubA, hubC, "advise", "advise")

	// Zero circles -> session-start context has no "Pal circles" block.
	if ctx0 := hubA.sup.activePalsStartContext(); strings.Contains(ctx0, "Pal circles") {
		t.Fatalf("unexpected Pal circles in start context when empty: %s", ctx0)
	}

	// Reject unknown member or empty name.
	resp, _ := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"name":       "Core Team",
		"member_ids": []string{"nonexistent"},
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for unknown member, got %d", resp.StatusCode)
	}
	resp, _ = hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"name":       "   ",
		"member_ids": []string{bobID},
	})
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 for blank name, got %d", resp.StatusCode)
	}

	// Create circle via HTTP API.
	resp, raw := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id":         "pipeline-core",
		"name":       "Pipeline Core",
		"topic":      "pipeline-v2",
		"member_ids": []string{bobID, bobID}, // deduped
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create circle: %d %s", resp.StatusCode, raw)
	}
	var createRes struct {
		OK     bool           `json:"ok"`
		Circle PeerCircleView `json:"circle"`
	}
	if err := json.Unmarshal(raw, &createRes); err != nil {
		t.Fatalf("unmarshal createRes: %v", err)
	}
	if !createRes.OK || createRes.Circle.ID != "pipeline-core" || createRes.Circle.Topic != "pipeline-v2" || createRes.Circle.MemberCount != 1 {
		t.Fatalf("unexpected circle created: %+v", createRes)
	}
	// Ensure zero cut fields exist in serialized JSON.
	for _, cut := range []string{`"audience_mode"`, `"unpaired_members"`, `"recv_policy"`, `"baseline"`, `"rev"`} {
		if strings.Contains(string(raw), cut) {
			t.Fatalf("circle JSON must not expose cut field %s: %s", cut, raw)
		}
	}

	// Duplicate explicit ID -> 409 Conflict.
	resp, _ = hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id":         "pipeline-core",
		"name":       "Dup",
		"member_ids": []string{bobID},
	})
	if resp.StatusCode != 409 {
		t.Fatalf("expected 409 for duplicate circle id, got %d", resp.StatusCode)
	}

	// Incremental add_members + rename + topic update via PATCH.
	resp, raw = hubA.doOwner("PATCH", "/api/super/peers/circles/pipeline-core", map[string]any{
		"name":        "Data Core",
		"topic":       "schema-v3",
		"add_members": []string{carolID},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("patch circle: %d %s", resp.StatusCode, raw)
	}
	var patchRes struct {
		Circle PeerCircleView `json:"circle"`
	}
	_ = json.Unmarshal(raw, &patchRes)
	if patchRes.Circle.Name != "Data Core" || patchRes.Circle.Topic != "schema-v3" || patchRes.Circle.MemberCount != 2 || patchRes.Circle.ActiveCount != 2 {
		t.Fatalf("unexpected patched circle: %+v", patchRes.Circle)
	}

	// GET /api/super/peers includes circles.
	resp, raw = hubA.doOwner("GET", "/api/super/peers", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/super/peers: %d %s", resp.StatusCode, raw)
	}
	var peersRes struct {
		Circles []PeerCircleView `json:"circles"`
	}
	_ = json.Unmarshal(raw, &peersRes)
	if len(peersRes.Circles) != 1 || peersRes.Circles[0].ID != "pipeline-core" {
		t.Fatalf("expected 1 circle in /api/super/peers, got %+v", peersRes.Circles)
	}

	// Session-start context includes compact Pal circles block (0 B static ROUTER.md growth).
	startCtx := hubA.sup.activePalsStartContext()
	if !strings.Contains(startCtx, "Pal circles") || !strings.Contains(startCtx, "pipeline-core | Data Core | #schema-v3") {
		t.Fatalf("missing Pal circles in start context:\n%s", startCtx)
	}

	// Export -> Parse -> Import backup roundtrip preserves circles.
	bundle, err := exportPeerBackupBundle(hubA.sup.db, hubA.sup.secrets)
	if err != nil || bundle == nil || len(bundle.Circles) != 1 {
		t.Fatalf("exportPeerBackupBundle: err=%v bundle=%+v", err, bundle)
	}
	rawBundle, _ := json.Marshal(bundle)
	parsed, err := parsePeerBackupBundle(rawBundle)
	if err != nil || len(parsed.Circles) != 1 || parsed.Circles[0].ID != "pipeline-core" {
		t.Fatalf("parsePeerBackupBundle: err=%v parsed=%+v", err, parsed)
	}
	hubImport := newTestPeerHub(t, "RestoreHub")
	if _, err := importPeerBackupBundle(hubImport.sup.db, hubImport.sup.secrets, parsed, "replace", time.Now()); err != nil {
		t.Fatalf("importPeerBackupBundle: %v", err)
	}
	restoredCircles, err := hubImport.sup.peers.ListCircles()
	if err != nil || len(restoredCircles) != 1 || restoredCircles[0].Name != "Data Core" || len(restoredCircles[0].MemberIDs) != 2 {
		t.Fatalf("restored circles mismatch: err=%v circles=%+v", err, restoredCircles)
	}

	// Revoking Carol automatically prunes Carol from the circle.
	resp, _ = hubA.doOwner("DELETE", "/api/super/peers/"+carolID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("revoke carol: %d", resp.StatusCode)
	}
	cAfter, err := hubA.sup.peers.GetCircle("pipeline-core")
	if err != nil || cAfter == nil || len(cAfter.MemberIDs) != 1 || cAfter.MemberIDs[0] != bobID {
		t.Fatalf("expected carol pruned after revoke, got %+v (err=%v)", cAfter, err)
	}

	// Delete circle.
	resp, _ = hubA.doOwner("DELETE", "/api/super/peers/circles/pipeline-core", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("delete circle: %d", resp.StatusCode)
	}
	if left, _ := hubA.sup.peers.ListCircles(); len(left) != 0 {
		t.Fatalf("expected 0 circles after delete, got %+v", left)
	}
}

func TestPeerBroadcastApprovalHashPinningAndMixedAutoSend(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Alice")
	hubB := newTestPeerHub(t, "Bob")
	hubC := newTestPeerHub(t, "Carol")

	bobID, _ := pairTestPeerHubs(t, hubA, hubB, "advise", "advise")
	carolID, _ := pairTestPeerHubs(t, hubA, hubC, "advise", "advise")

	resp, raw := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id":         "release-sync",
		"name":       "Release Sync",
		"topic":      "release-v2",
		"member_ids": []string{bobID, carolID},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create circle: %d %s", resp.StatusCode, raw)
	}

	// Mixed auto-send: Bob ON, Carol OFF -> MUST fail closed (0 delivered to Bob!).
	setPeerAutoApproveDirectForTest(t, hubA, bobID, true)
	setPeerAutoApproveDirectForTest(t, hubA, carolID, false)

	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":    "fyi",
		"subject": "Schema v2 冻结",
		"body":    "字段 source_id 改为 string，今晚 20:00 切流。",
		"confirm": true,
	})
	if resp.StatusCode != 403 {
		t.Fatalf("mixed auto-send must fail closed with 403, got %d %s", resp.StatusCode, raw)
	}
	if msgsB, _ := hubB.sup.peers.ListPeerMessages(bobID, 10); len(msgsB) != 0 {
		t.Fatalf("Bob must not receive draft when Carol is unapproved")
	}
	if len(hubB.sup.st.Triggers) != 0 {
		t.Fatalf("Bob must have 0 triggers on rejected mixed auto-send, got %d", len(hubB.sup.st.Triggers))
	}

	// Preview computes canonical payload_sha256 without sending.
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":    "fyi",
		"subject": "Schema v2 冻结",
		"body":    "字段 source_id 改为 string，今晚 20:00 切流。",
		"preview": true,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("preview: %d %s", resp.StatusCode, raw)
	}
	var prev PeerCircleSendResult
	_ = json.Unmarshal(raw, &prev)
	if !prev.Preview || prev.AutoSendEligible || prev.ApprovalAction != approvalActionPeerBroadcast || prev.ApprovalTarget != "circle:release-sync" || len(prev.PayloadSHA256) != 64 {
		t.Fatalf("unexpected preview: %+v", prev)
	}

	// peer_broadcast scope MUST require payload_sha256.
	if _, err := normalizeApprovalScope(approvalActionPeerBroadcast, "circle:release-sync", "", []string{"1"}, []string{"确认", "取消"}); err == nil {
		t.Fatalf("peer_broadcast scope without payload_sha256 must fail")
	}

	// Generic 1v1 approval token cannot authorize peer_broadcast.
	genericTok := hubA.approveSend()
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "Schema v2 冻结",
		"body":           "字段 source_id 改为 string，今晚 20:00 切流。",
		"approval_token": genericTok,
	})
	if resp.StatusCode != 403 {
		t.Fatalf("generic approval token must be rejected for broadcast, got %d %s", resp.StatusCode, raw)
	}

	// Issue exact batch approval token locked to canonical payload_sha256.
	batchTok := issueAndActivateBroadcastApproval(t, hubA.sup, "release-sync", prev.PayloadSHA256)

	// Tamper 1 character in body -> 403 approval_payload_mismatch!
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "Schema v2 冻结",
		"body":           "字段 source_id 改为 string，今晚 21:00 切流。",
		"approval_token": batchTok,
	})
	if resp.StatusCode != 403 || !strings.Contains(string(raw), "approval_payload_mismatch") {
		t.Fatalf("body tamper must fail with approval_payload_mismatch, got %d %s", resp.StatusCode, raw)
	}

	// Secret leak guard blocks before sending to any member (0 delivered).
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "Leak",
		"body":           "token=" + hubA.token,
		"approval_token": batchTok,
	})
	if resp.StatusCode != 400 {
		t.Fatalf("secret leak must fail with 400, got %d %s", resp.StatusCode, raw)
	}

	// Exact approved broadcast succeeds to both Bob & Carol concurrently!
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "Schema v2 冻结",
		"body":           "字段 source_id 改为 string，今晚 20:00 切流。",
		"approval_token": batchTok,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("approved broadcast failed: %d %s", resp.StatusCode, raw)
	}
	var sendRes PeerCircleSendResult
	_ = json.Unmarshal(raw, &sendRes)
	if !sendRes.OK || sendRes.DeliveredCount != 2 || sendRes.FailedCount != 0 || !strings.HasPrefix(sendRes.BroadcastID, "bc_") {
		t.Fatalf("unexpected broadcast send result: %+v", sendRes)
	}
	// Replaying the same batch approval token fails with approval_used.
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "Schema v2 冻结",
		"body":           "字段 source_id 改为 string，今晚 20:00 切流。",
		"approval_token": batchTok,
	})
	if resp.StatusCode != 403 || !strings.Contains(string(raw), "approval_used") {
		t.Fatalf("reused batch token must fail with approval_used, got %d %s", resp.StatusCode, raw)
	}

	// Tampering circle membership between approval and send -> approval_payload_mismatch.
	hubD := newTestPeerHub(t, "Dave")
	daveID, _ := pairTestPeerHubs(t, hubA, hubD, "advise", "advise")
	prev2, _, err := hubA.sup.peers.SendToCircle(context.Background(), "release-sync", PeerCircleSendRequest{
		Kind: "fyi", Subject: "v3", Body: "body v3", Preview: true,
	}, hubA.token)
	if err != nil {
		t.Fatalf("preview2: %v", err)
	}
	tok2 := issueAndActivateBroadcastApproval(t, hubA.sup, "release-sync", prev2.PayloadSHA256)
	// Add Dave to circle AFTER approval!
	resp, _ = hubA.doOwner("PATCH", "/api/super/peers/circles/release-sync", map[string]any{
		"add_members": []string{daveID},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("add dave: %d", resp.StatusCode)
	}
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":           "fyi",
		"subject":        "v3",
		"body":           "body v3",
		"approval_token": tok2,
	})
	if resp.StatusCode != 403 || !strings.Contains(string(raw), "approval_payload_mismatch") {
		t.Fatalf("membership drift must trigger approval_payload_mismatch, got %d %s", resp.StatusCode, raw)
	}

	// 100% auto-send members + human turn succeeds up to circle rate limit (4 / 10m), then 429.
	for _, h := range []*testPeerHub{hubB, hubC, hubD} {
		h.sup.peers.mu.Lock()
		h.sup.peers.peerBurst = 10
		h.sup.peers.mu.Unlock()
	}
	setPeerAutoApproveDirectForTest(t, hubA, carolID, true)
	setPeerAutoApproveDirectForTest(t, hubA, daveID, true)
	for i := 1; i <= peerCircleAutoSendMax; i++ {
		resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
			"kind":    "fyi",
			"subject": fmt.Sprintf("auto-%d", i),
			"body":    fmt.Sprintf("auto broadcast body #%d", i),
			"confirm": true,
		})
		if resp.StatusCode != 200 {
			t.Fatalf("auto broadcast %d failed: %d %s", i, resp.StatusCode, raw)
		}
	}
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/release-sync/send", map[string]any{
		"kind":    "fyi",
		"subject": "auto-5",
		"body":    "auto broadcast body #5",
		"confirm": true,
	})
	if resp.StatusCode != 429 {
		t.Fatalf("5th auto broadcast in 10m must hit 429 rate limit, got %d %s", resp.StatusCode, raw)
	}
}

func TestPeerBroadcastPartialFailureAndTargetedRetry(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Alice")

	// Mock Bob (always online, counts requests) and Carol (toggles online/offline, records msg_ids).
	var bobHits atomic.Int32
	bobSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/peer/inbox" {
			bobHits.Add(1)
			writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "delivery": "advise"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}))
	t.Cleanup(bobSrv.Close)

	var carolOnline atomic.Bool
	var carolMu sync.Mutex
	var carolMsgIDs []string
	carolSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !carolOnline.Load() {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "temporary outage"})
			return
		}
		var payload PeerInboxPayload
		_ = json.NewDecoder(r.Body).Decode(&payload)
		carolMu.Lock()
		carolMsgIDs = append(carolMsgIDs, payload.MsgID)
		carolMu.Unlock()
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "delivery": "advise"})
	}))
	t.Cleanup(carolSrv.Close)

	// Seed Bob (direct), Carol (direct, initially failing), Dave (pull_server).
	seedPeer := func(id, hubID, name, addr, linkMode string) {
		now := time.Now().Unix()
		addrsJSON, _ := json.Marshal([]string{addr})
		if linkMode == peerLinkPullServer {
			addrsJSON = []byte("[]")
		}
		_, err := hubA.sup.db.Exec(`
			INSERT INTO peers(id, hub_id, name, note, avatar, addrs, mode, status, link_mode, auto_approve_send, inbound_hash, protocol_ver, last_ok_at, last_active_at, created_at, updated_at)
			VALUES(?, ?, ?, '', '', ?, 'advise', 'active', ?, 0, ?, 2, ?, ?, ?, ?)`,
			id, hubID, name, string(addrsJSON), linkMode, hashToken(newPeerToken()), now, now, now, now)
		if err != nil {
			t.Fatalf("seedPeer %s: %v", id, err)
		}
		if linkMode != peerLinkPullServer {
			_ = hubA.sup.secrets.Update("peer:"+id, map[string]string{"outbound_token": newPeerToken()})
		}
	}
	seedPeer("bob", "hub_bob_retry", "Bob", bobSrv.URL, peerLinkDirect)
	seedPeer("carol", "hub_carol_retry", "Carol", carolSrv.URL, peerLinkDirect)
	seedPeer("dave", "hub_dave_retry", "Dave", "", peerLinkPullServer)

	// 1) All-fail scenario (circle with only offline Carol): lease MUST be released so token stays active!
	resp, raw := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id": "only-carol", "name": "Only Carol", "topic": "ops", "member_ids": []string{"carol"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create only-carol: %d %s", resp.StatusCode, raw)
	}
	prevFail, _, err := hubA.sup.peers.SendToCircle(context.Background(), "only-carol", PeerCircleSendRequest{
		Kind: "fyi", Subject: "Down test", Body: "hello down", Preview: true,
	}, hubA.token)
	if err != nil {
		t.Fatalf("preview only-carol: %v", err)
	}
	tokRelease := issueAndActivateBroadcastApproval(t, hubA.sup, "only-carol", prevFail.PayloadSHA256)
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/only-carol/send", map[string]any{
		"kind": "fyi", "subject": "Down test", "body": "hello down", "approval_token": tokRelease,
	})
	if resp.StatusCode != 502 {
		t.Fatalf("all-fail broadcast must return 502, got %d %s", resp.StatusCode, raw)
	}
	// Bring Carol online -> the SAME approval token must still be active and succeed!
	carolOnline.Store(true)
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/only-carol/send", map[string]any{
		"kind": "fyi", "subject": "Down test", "body": "hello down", "approval_token": tokRelease,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("released token retry must succeed with 200, got %d %s", resp.StatusCode, raw)
	}

	// 2) Partial failure scenario: Bob delivered, Dave queued, Carol fails -> targeted retry hits ONLY Carol!
	carolOnline.Store(false)
	carolMu.Lock()
	carolMsgIDs = nil
	carolMu.Unlock()
	bobHits.Store(0)

	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id": "team-3", "name": "Team Three", "topic": "deploy", "member_ids": []string{"bob", "carol", "dave"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create team-3: %d %s", resp.StatusCode, raw)
	}
	prev3, _, err := hubA.sup.peers.SendToCircle(context.Background(), "team-3", PeerCircleSendRequest{
		Kind: "fyi", Subject: "Deploy v3", Body: "rollout starts at 20:00", Preview: true,
	}, hubA.token)
	if err != nil {
		t.Fatalf("preview team-3: %v", err)
	}
	tok3 := issueAndActivateBroadcastApproval(t, hubA.sup, "team-3", prev3.PayloadSHA256)
	resp, raw = hubA.doOwner("POST", "/api/super/peers/circles/team-3/send", map[string]any{
		"kind": "fyi", "subject": "Deploy v3", "body": "rollout starts at 20:00", "approval_token": tok3,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("partial broadcast failed: %d %s", resp.StatusCode, raw)
	}
	var res3 PeerCircleSendResult
	_ = json.Unmarshal(raw, &res3)
	if res3.DeliveredCount != 1 || res3.QueuedCount != 1 || res3.FailedCount != 1 {
		t.Fatalf("want delivered=1 queued=1 failed=1, got %+v", res3)
	}
	if bobHits.Load() != 1 {
		t.Fatalf("expected bobHits=1, got %d", bobHits.Load())
	}

	// Inspect broadcast view before retry.
	resp, raw = hubA.doOwner("GET", "/api/super/peer-broadcasts/"+res3.BroadcastID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("get broadcast view: %d %s", resp.StatusCode, raw)
	}
	var viewRes struct {
		Broadcast PeerBroadcastView `json:"broadcast"`
	}
	_ = json.Unmarshal(raw, &viewRes)
	if !viewRes.Broadcast.Retryable || viewRes.Broadcast.FailedCount != 1 {
		t.Fatalf("expected retryable=true failed=1, got %+v", viewRes.Broadcast)
	}
	var carolOrigMsgID string
	for _, r := range viewRes.Broadcast.Recipients {
		if r.PeerID == "carol" {
			carolOrigMsgID = r.MsgID
		}
	}

	// Bring Carol back online and run targeted retry.
	carolOnline.Store(true)
	resp, raw = hubA.doOwner("POST", "/api/super/peer-broadcasts/"+res3.BroadcastID+"/retry", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("retry broadcast: %d %s", resp.StatusCode, raw)
	}
	var retryRes PeerCircleSendResult
	_ = json.Unmarshal(raw, &retryRes)
	if retryRes.RetriedCount != 1 || retryRes.DeliveredCount != 2 || retryRes.QueuedCount != 1 || retryRes.FailedCount != 0 {
		t.Fatalf("unexpected retry result: %+v", retryRes)
	}
	// Bob MUST NOT have been re-sent!
	if bobHits.Load() != 1 {
		t.Fatalf("Bob must not be re-sent on partial retry, got bobHits=%d", bobHits.Load())
	}
	// Carol MUST receive the exact same deterministic msg_id!
	carolMu.Lock()
	gotCarolIDs := append([]string(nil), carolMsgIDs...)
	carolMu.Unlock()
	if len(gotCarolIDs) != 1 || gotCarolIDs[0] != carolOrigMsgID {
		t.Fatalf("Carol retry msg_id mismatch: got %v, want [%s]", gotCarolIDs, carolOrigMsgID)
	}
	// Re-running retry when failed==0 is an idempotent no-op.
	resp, raw = hubA.doOwner("POST", "/api/super/peer-broadcasts/"+res3.BroadcastID+"/retry", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("second retry no-op: %d %s", resp.StatusCode, raw)
	}
	var retryNoop PeerCircleSendResult
	_ = json.Unmarshal(raw, &retryNoop)
	if retryNoop.RetriedCount != 0 {
		t.Fatalf("expected 0 retried on already-settled broadcast, got %+v", retryNoop)
	}

	// Verify 2h retry window expiry returns 410 Gone.
	oldTime := time.Now().Add(-3 * time.Hour).Unix()
	_, _ = hubA.sup.db.Exec(`UPDATE peer_messages SET status='failed', created_at=? WHERE broadcast_id=? AND peer_id='carol'`, oldTime, res3.BroadcastID)
	_, _ = hubA.sup.db.Exec(`UPDATE peer_messages SET created_at=? WHERE broadcast_id=?`, oldTime, res3.BroadcastID)
	resp, _ = hubA.doOwner("POST", "/api/super/peer-broadcasts/"+res3.BroadcastID+"/retry", nil)
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("expired >2h retry must return 410 Gone, got %d", resp.StatusCode)
	}
}

func TestPeerBroadcastAntiStormAndConcurrency(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Alice")
	hubB := newTestPeerHub(t, "Bob")
	bobID, aliceIDOnB := pairTestPeerHubs(t, hubA, hubB, "advise", "advise")

	resp, _ := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id": "storm-check", "name": "Storm Check", "topic": "sync", "member_ids": []string{bobID},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create circle: %d", resp.StatusCode)
	}

	// 1) Outbound hard locks: hop=2, kind=reply/ack, in_reply_to -> 400.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"hop=2", map[string]any{"kind": "fyi", "hop": 2, "body": "x", "preview": true}},
		{"kind=reply", map[string]any{"kind": "reply", "body": "x", "preview": true}},
		{"kind=ack", map[string]any{"kind": "ack", "body": "x", "preview": true}},
		{"in_reply_to", map[string]any{"kind": "fyi", "in_reply_to": "pm_1234", "body": "x", "preview": true}},
	} {
		resp, raw := hubA.doOwner("POST", "/api/super/peers/circles/storm-check/send", tc.body)
		if resp.StatusCode != 400 {
			t.Fatalf("outbound lock %s: want 400, got %d %s", tc.name, resp.StatusCode, raw)
		}
	}

	// 2) Inbound hard locks on Bob's /api/peer/inbox: hop!=1, reply_policy!=sender_only, kind=reply, in_reply_to!="" -> 400.
	peerAOnB, err := hubB.sup.peers.GetPeer(aliceIDOnB)
	if err != nil || peerAOnB == nil {
		t.Fatalf("get peerAOnB: %v", err)
	}
	nowStr := time.Now().Format(time.RFC3339)
	badPayloads := []PeerInboxPayload{
		{MsgID: "pm_bad_hop0", TopicID: "sync", Kind: "fyi", Hop: 0, Body: "hi", SentAt: nowStr, Broadcast: &PeerBroadcastMeta{ID: "bc_0123456789abcdef", CircleID: "storm-check", CircleName: "Storm", ReplyPolicy: "sender_only", AudienceCnt: 1}},
		{MsgID: "pm_bad_hop2", TopicID: "sync", Kind: "fyi", Hop: 2, Body: "hi", SentAt: nowStr, Broadcast: &PeerBroadcastMeta{ID: "bc_0123456789abcdef", CircleID: "storm-check", CircleName: "Storm", ReplyPolicy: "sender_only", AudienceCnt: 1}},
		{MsgID: "pm_bad_kind", TopicID: "sync", Kind: "reply", Hop: 1, Body: "hi", SentAt: nowStr, Broadcast: &PeerBroadcastMeta{ID: "bc_0123456789abcdef", CircleID: "storm-check", CircleName: "Storm", ReplyPolicy: "sender_only", AudienceCnt: 1}},
		{MsgID: "pm_bad_pol", TopicID: "sync", Kind: "fyi", Hop: 1, Body: "hi", SentAt: nowStr, Broadcast: &PeerBroadcastMeta{ID: "bc_0123456789abcdef", CircleID: "storm-check", CircleName: "Storm", ReplyPolicy: "reply_all", AudienceCnt: 1}},
		{MsgID: "pm_bad_re", TopicID: "sync", Kind: "fyi", Hop: 1, InReplyTo: "pm_prev", Body: "hi", SentAt: nowStr, Broadcast: &PeerBroadcastMeta{ID: "bc_0123456789abcdef", CircleID: "storm-check", CircleName: "Storm", ReplyPolicy: "sender_only", AudienceCnt: 1}},
	}
	for _, bad := range badPayloads {
		_, code := hubB.sup.peers.HandleInbound(peerAOnB, bad)
		if code != http.StatusBadRequest {
			t.Fatalf("inbound lock %s: want 400, got %d", bad.MsgID, code)
		}
	}

	// 3) External untrusted turn blocks unattended auto-broadcast even when 100% members have auto-send!
	setPeerAutoApproveDirectForTest(t, hubA, bobID, true)
	hubA.sup.mu.Lock()
	hubA.sup.routerInstructionsGuard = &instructionsGuardSnapshot{Sources: []string{"peer:" + bobID}}
	hubA.sup.mu.Unlock()
	resp, raw := hubA.doOwner("POST", "/api/super/peers/circles/storm-check/send", map[string]any{
		"kind": "fyi", "subject": "loop", "body": "re-broadcast attempt", "confirm": true,
	})
	if resp.StatusCode != 403 {
		t.Fatalf("external turn must block auto-broadcast with 403, got %d %s", resp.StatusCode, raw)
	}
	hubA.sup.disarmInstructionsGuard()

	// 4) 24h inbound broadcast content-hash dedup (different msg_id & broadcast_id, same body -> duplicate).
	bc1 := PeerInboxPayload{
		MsgID: "pm_dedup_1", TopicID: "sync", Kind: "fyi", Hop: 1, Subject: "Same", Body: "Identical announcement body", SentAt: nowStr,
		Broadcast: &PeerBroadcastMeta{ID: "bc_1111111111111111", CircleID: "storm-check", CircleName: "Storm Check", ReplyPolicy: "sender_only", AudienceCnt: 2},
	}
	r1, code1 := hubB.sup.peers.HandleInbound(peerAOnB, bc1)
	if code1 != http.StatusAccepted || r1["duplicate"] == true {
		t.Fatalf("first broadcast ingest failed: %d %+v", code1, r1)
	}
	bc2 := bc1
	bc2.MsgID = "pm_dedup_2"
	bc2.Broadcast = &PeerBroadcastMeta{ID: "bc_2222222222222222", CircleID: "storm-check", CircleName: "Storm Check", ReplyPolicy: "sender_only", AudienceCnt: 2}
	r2, code2 := hubB.sup.peers.HandleInbound(peerAOnB, bc2)
	if code2 != http.StatusOK || r2["duplicate"] != true {
		t.Fatalf("second identical broadcast within 24h must dedup: %d %+v", code2, r2)
	}

	// 5) Unattended 1v1 clarify cap: at most 1 auto-send 1v1 reply per (peer_id, broadcast_id).
	setPeerAutoApproveDirectForTest(t, hubB, aliceIDOnB, true)
	resp, raw = hubB.doOwner("POST", "/api/super/peers/"+aliceIDOnB+"/send", map[string]any{
		"kind": "reply", "in_reply_to": "pm_dedup_1", "body": "1v1 clarify #1", "confirm": true,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("1st 1v1 clarify failed: %d %s", resp.StatusCode, raw)
	}
	resp, raw = hubB.doOwner("POST", "/api/super/peers/"+aliceIDOnB+"/send", map[string]any{
		"kind": "reply", "in_reply_to": "pm_dedup_1", "body": "1v1 clarify #2", "confirm": true,
	})
	if resp.StatusCode != 429 {
		t.Fatalf("2nd unattended 1v1 clarify for same broadcast must hit 429, got %d %s", resp.StatusCode, raw)
	}

	// 6) Concurrency stress test under -race: parallel circle reads/updates + concurrent fan-out.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = hubA.sup.peers.ListCircleViews()
			name := fmt.Sprintf("Storm Check %d", idx)
			_, _, _ = hubA.sup.peers.UpdateCircle("storm-check", &name, nil, nil, nil, nil)
		}(i)
	}
	wg.Wait()
}

func TestPeerBroadcastSilentNoteAndConflictBubbling(t *testing.T) {
	t.Parallel()
	disableAuthDelaysForTest(t)

	hubA := newTestPeerHub(t, "Alice")
	hubB := newTestPeerHub(t, "Bob")
	bobID, aliceIDOnB := pairTestPeerHubs(t, hubA, hubB, "advise", "advise")

	// Seed instructions.md on Bob so we can verify external untrusted anti-tamper guard.
	instrPath := filepath.Join(hubB.sup.memDir(), "instructions.md")
	_ = os.MkdirAll(filepath.Dir(instrPath), 0o700)
	const origInstr = "# Owner rules\nAlways keep production safe.\n"
	if err := os.WriteFile(instrPath, []byte(origInstr), 0o600); err != nil {
		t.Fatalf("write instructions.md: %v", err)
	}

	resp, _ := hubA.doOwner("POST", "/api/super/peers/circles", map[string]any{
		"id": "pipeline-core", "name": "Pipeline Core", "topic": "pipeline-v2", "member_ids": []string{bobID},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create circle: %d", resp.StatusCode)
	}
	prev, _, err := hubA.sup.peers.SendToCircle(context.Background(), "pipeline-core", PeerCircleSendRequest{
		Kind: "fyi", Subject: "字段规范冻结", Body: "source_id 统一改为 string。", Preview: true,
	}, hubA.token)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	tok := issueAndActivateBroadcastApproval(t, hubA.sup, "pipeline-core", prev.PayloadSHA256)
	resp, raw := hubA.doOwner("POST", "/api/super/peers/circles/pipeline-core/send", map[string]any{
		"kind": "fyi", "subject": "字段规范冻结", "body": "source_id 统一改为 string。", "approval_token": tok,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("send broadcast: %d %s", resp.StatusCode, raw)
	}

	// Inspect Bob's inbound trigger & collapsible event line.
	hubB.sup.mu.Lock()
	var bcTrig *Trigger
	for _, tr := range hubB.sup.st.Triggers {
		if tr.Meta[triggerMetaCircleID] == "pipeline-core" {
			bcTrig = tr
			break
		}
	}
	var bcEvent *Entry
	for _, e := range hubB.sup.st.Entries {
		if e.Role == "event" && strings.Contains(e.Text, "Pipeline Core") {
			bcEvent = e
			break
		}
	}
	hubB.sup.mu.Unlock()

	if bcTrig == nil || bcEvent == nil {
		t.Fatalf("expected inbound broadcast trigger & event on Bob (trig=%v ev=%v)", bcTrig, bcEvent)
	}
	if !strings.Contains(bcTrig.Text, "notes/pipeline-v2.md") || !strings.Contains(bcTrig.Text, "静默") || !strings.Contains(bcTrig.Text, "1v1") {
		t.Fatalf("broadcast guard text missing silent-note / 1v1 guidance:\n%s", bcTrig.Text)
	}
	// Anti-tamper guard recognizes broadcast trigger as pure external untrusted turn and restores instructions.md.
	snap := hubB.sup.captureInstructionsGuardSnapshot([]*Trigger{bcTrig}, time.Now())
	if snap == nil {
		t.Fatalf("expected instructions guard snapshot to arm on broadcast trigger")
	}
	_ = os.WriteFile(instrPath, []byte("TAMPERED BY BROADCAST"), 0o600)
	if !hubB.sup.enforceInstructionsGuard(snap) {
		t.Fatalf("expected instructions guard to detect and revert tamper")
	}
	gotInstr, _ := os.ReadFile(instrPath)
	if string(gotInstr) != origInstr {
		t.Fatalf("instructions.md not restored: got %q", string(gotInstr))
	}

	// Conflict bubbling: when Bob's router calls Reply referencing bcTrig, SourceLabel auto-stamps "狗友圈 · Pipeline Core"!
	bubbled, _ := hubB.sup.ReplyWithTopic(mainThread, "与当前导出任务冲突，请确认是否切换口径", bcTrig.ID, []string{"接受并更新口径", "1v1 向 Alice 反馈异议"}, false, nil, SourceMeta{}, false, "pipeline-v2")
	if bubbled == nil || bubbled.SourceLabel != "狗友圈 · Pipeline Core" {
		t.Fatalf("expected auto SourceLabel '狗友圈 · Pipeline Core', got %+v", bubbled)
	}

	// Bob's messages API returns hydrated Broadcast view with local audience mapping.
	resp, raw = hubB.doOwner("GET", "/api/super/peers/"+aliceIDOnB+"/messages?entry_id="+bcEvent.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("get bob messages: %d %s", resp.StatusCode, raw)
	}
	var page PeerMessagesPage
	_ = json.Unmarshal(raw, &page)
	if len(page.Messages) == 0 || page.Messages[0].Broadcast == nil || page.Messages[0].Broadcast.CircleName != "Pipeline Core" {
		t.Fatalf("expected hydrated broadcast metadata in peer messages, got %+v", page.Messages)
	}

	// Notify mode XSS/Markdown neutralization.
	_, _ = hubB.sup.db.Exec(`UPDATE peers SET mode='notify' WHERE id=?`, aliceIDOnB)
	peerAOnB, _ := hubB.sup.peers.GetPeer(aliceIDOnB)
	rNote, codeNote := hubB.sup.peers.HandleInbound(peerAOnB, PeerInboxPayload{
		MsgID:   "pm_notify_xss",
		TopicID: "pipeline-v2",
		Kind:    "fyi",
		Hop:     1,
		Subject: "XSS <b>test</b>",
		Body:    "<script>alert(1)</script>\n```html-card\n<div>bad</div>\n```\n正文安全保留",
		SentAt:  time.Now().Format(time.RFC3339),
		Broadcast: &PeerBroadcastMeta{
			ID: "bc_abcdef0123456789", CircleID: "pipeline-core", CircleName: "Pipeline <img>Core",
			ReplyPolicy: "sender_only", AudienceCnt: 2,
		},
	})
	if codeNote != http.StatusAccepted || rNote["delivery"] != "notify" {
		t.Fatalf("notify mode broadcast ingest: %d %+v", codeNote, rNote)
	}
	hubB.sup.mu.Lock()
	var noteEntry *Entry
	for i := len(hubB.sup.st.Entries) - 1; i >= 0; i-- {
		if hubB.sup.st.Entries[i].Tone == "peer-note" {
			noteEntry = hubB.sup.st.Entries[i]
			break
		}
	}
	hubB.sup.mu.Unlock()
	if noteEntry == nil || strings.Contains(noteEntry.Text, "<script") || strings.Contains(noteEntry.Text, "```html-card") || !strings.Contains(noteEntry.Text, "正文安全保留") {
		t.Fatalf("notify broadcast note failed sanitization: %+v", noteEntry)
	}

	// V1 downgrade strips Broadcast and prefixes [CircleName].
	degraded, changed := degradePeerPayloadForV1(PeerInboxPayload{
		MsgID: "pm_v1", TopicID: "pipeline-v2", Kind: "fyi", Hop: 1, Subject: "Frozen", Body: "hi",
		Broadcast: &PeerBroadcastMeta{ID: "bc_12345678", CircleID: "pipeline-core", CircleName: "Pipeline Core", ReplyPolicy: "sender_only", AudienceCnt: 2},
	})
	if !changed || degraded.Broadcast != nil || degraded.Kind != "ask" || !strings.Contains(degraded.Subject, "[Pipeline Core]") {
		t.Fatalf("unexpected v1 degrade: changed=%v env=%+v", changed, degraded)
	}

	// CLI dispatch parser coverage.
	mode, target, payload, err := parsePeerSendDispatch([]string{"--circle", "pipeline-core", "--kind", "fyi", "--dry-run", "hello circle"}, bytes.NewReader(nil), true)
	if err != nil || mode != "circle" || target != "pipeline-core" || payload["preview"] != true || payload["confirm"] != false {
		t.Fatalf("parsePeerSendDispatch --circle --dry-run failed: mode=%q target=%q payload=%+v err=%v", mode, target, payload, err)
	}
	mode, target, _, err = parsePeerSendDispatch([]string{"--retry-broadcast", "bc_abcdef0123456789"}, bytes.NewReader(nil), true)
	if err != nil || mode != "retry_broadcast" || target != "bc_abcdef0123456789" {
		t.Fatalf("parsePeerSendDispatch --retry-broadcast failed: mode=%q target=%q err=%v", mode, target, err)
	}
}
