package collie

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- Inbound POST /api/peer/rebind & outbox handler

func (s *Server) peerRebind(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	pm := s.sup.peerManager()
	p := peerFromCtx(r)
	if pm == nil || p == nil {
		writePeerAuthError(w, pm, http.StatusUnauthorized, peerAuthValUnauthorized, "unauthorized")
		return
	}
	if hubID, _, _ := pm.Identity(); hubID != "" {
		w.Header().Set(peerHubIDHeaderName, hubID)
	}
	var req PeerRebindRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, peerMaxReqBytes)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, PeerRebindResponse{OK: false, Error: "invalid JSON body", Code: "bad_request"})
		return
	}
	resp, code, retryAfter := pm.HandleRebind(r.Context(), p, req, false)
	if code == http.StatusTooManyRequests && retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	writeJSON(w, code, resp)
}

// HandleRebind validates and applies a signed peer address-rebind request from
// either direct POST /api/peer/rebind (fromPull=false) or pull_server outbox
// event_type="rebind" (fromPull=true).
func (pm *PeerManager) HandleRebind(ctx context.Context, p *Peer, req PeerRebindRequest, fromPull bool) (PeerRebindResponse, int, int) {
	if pm == nil || pm.db == nil || p == nil {
		return PeerRebindResponse{OK: false, Error: "peer manager unavailable"}, http.StatusServiceUnavailable, 0
	}
	now := pm.now()

	// Per-peer rate limit (3 requests / minute) for HTTP rebind calls.
	if !fromPull {
		if ok, retrySec := pm.allowRebindRate(p.ID, now); !ok {
			return PeerRebindResponse{
				OK:    false,
				Error: fmt.Sprintf("换址请求过于频繁，请 %d 秒后重试", retrySec),
				Code:  "rate_limited",
			}, http.StatusTooManyRequests, retrySec
		}
	}

	// Status gate (defense in depth alongside peerAuthRebind).
	switch p.Status {
	case "active", "paused", "auth_failed":
	case "pending_incoming", "pending_outgoing":
		return PeerRebindResponse{OK: false, Error: "peer pending approval", Code: peerAuthValPending}, http.StatusForbidden, 0
	case "blocked":
		return PeerRebindResponse{OK: false, Error: "peer blocked", Code: peerAuthValBlocked}, http.StatusForbidden, 0
	default:
		return PeerRebindResponse{OK: false, Error: "peer revoked", Code: peerAuthValRevoked}, http.StatusUnauthorized, 0
	}

	reqHubID := strings.TrimSpace(req.HubID)
	if reqHubID == "" || reqHubID != p.HubID {
		return PeerRebindResponse{OK: false, Error: "hub_id mismatch", Code: "hub_id_mismatch"}, http.StatusBadRequest, 0
	}
	nonce := strings.TrimSpace(req.Nonce)
	if !peerRebindNonceRe.MatchString(nonce) {
		return PeerRebindResponse{OK: false, Error: "invalid nonce", Code: "invalid_nonce"}, http.StatusBadRequest, 0
	}
	if req.TS <= 0 {
		return PeerRebindResponse{OK: false, Error: "invalid timestamp", Code: "invalid_ts"}, http.StatusBadRequest, 0
	}
	cleanAddrs, err := validatePeerAddrs(req.Addrs)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: err.Error(), Code: "invalid_addrs"}, http.StatusBadRequest, 0
	}

	// Strong HMAC-SHA256 verification with H_BA = SHA256(tok_B_to_A) BEFORE any
	// state mutation or outbound network activity.
	outTok := ""
	if pm.secrets != nil {
		outTok = strings.TrimSpace(pm.secrets.GetKey("peer:"+p.ID, "outbound_token"))
	}
	key, err := peerRebindHMACKeyFromOutboundToken(outTok)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "missing outbound token for rebind verification", Code: "missing_outbound_token"}, http.StatusUnprocessableEntity, 0
	}
	selfHubID, _, _ := pm.Identity()
	if !verifyPeerRebindSig(key, p.HubID, selfHubID, req.TS, nonce, cleanAddrs, req.Sig) {
		return PeerRebindResponse{OK: false, Error: "invalid rebind signature", Code: "invalid_signature"}, http.StatusForbidden, 0
	}

	// SSRF literal guard on every proposed address.
	if err := validatePeerRebindURLs(cleanAddrs, pm.allowLoopbackRebind); err != nil {
		return PeerRebindResponse{OK: false, Error: err.Error(), Code: "ssrf_blocked"}, http.StatusUnprocessableEntity, 0
	}

	// Anti-replay time window (±10 min for direct; up to 7-day past window for pull outbox).
	tsTime := time.UnixMilli(req.TS)
	age := now.Sub(tsTime)
	if age < -peerClockSkewMax {
		return PeerRebindResponse{OK: false, Error: "rebind timestamp skew exceeds 10 minutes", Code: "ts_out_of_window"}, http.StatusBadRequest, 0
	}
	maxPast := peerClockSkewMax
	if fromPull {
		maxPast = peerOutboxTTL
	}
	if age > maxPast {
		return PeerRebindResponse{OK: false, Error: "rebind timestamp expired", Code: "ts_out_of_window"}, http.StatusBadRequest, 0
	}

	addrsHash := peerRebindAddrsHash(cleanAddrs)

	// Nonce idempotency check (integration_dedup):
	//   - same nonce + same addrs -> 200 duplicate:true
	//   - same nonce + diff addrs -> 409 conflict
	found, sameAddrs, err := lookupRebindNonce(pm.db, p.ID, nonce, addrsHash)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "dedup check failed"}, http.StatusInternalServerError, 0
	}
	if found {
		if sameAddrs {
			curPrimary := ""
			if len(p.Addrs) > 0 {
				curPrimary = p.Addrs[0]
			}
			return PeerRebindResponse{
				OK:         true,
				ChosenAddr: curPrimary,
				Addrs:      append([]string(nil), p.Addrs...),
				Duplicate:  true,
			}, http.StatusOK, 0
		}
		return PeerRebindResponse{
			OK:    false,
			Error: "nonce already used with different addresses",
			Code:  "nonce_conflict",
		}, http.StatusConflict, 0
	}

	// Per-peer monotonic watermark check (kv['peer_rebind_wm_v1']).
	wmMap, err := loadRebindWatermarksTx(pm.db)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "watermark check failed"}, http.StatusInternalServerError, 0
	}
	if prevWM := wmMap[p.ID]; req.TS <= prevWM {
		return PeerRebindResponse{
			OK:    false,
			Error: "rebind timestamp is not newer than last accepted watermark",
			Code:  "rebind_replay",
		}, http.StatusConflict, 0
	}

	// Fast path: new nonce + identical addrs (and not needing auth_failed healing).
	isUnchanged := slices.Equal(cleanAddrs, p.Addrs)
	chosenAddr := ""
	if isUnchanged && p.Status != "auth_failed" {
		chosenAddr = cleanAddrs[0]
	} else {
		// Two-step SSRF-hardened reverse probe (unauth 401 identity preflight -> auth 200 ping).
		probed, probeErr := pm.probeRebindTarget(ctx, p, cleanAddrs, outTok)
		if probeErr != nil {
			return PeerRebindResponse{
				OK:    false,
				Error: probeErr.Error(),
				Code:  "rebind_probe_failed",
			}, http.StatusUnprocessableEntity, 0
		}
		chosenAddr = probed
	}

	finalAddrs := moveAddrFirst(cleanAddrs, chosenAddr)
	addrsUnchanged := slices.Equal(finalAddrs, p.Addrs)

	// Atomic commit: re-check peer status, dedup, watermark, update peers.addrs.
	tx, err := beginWriteTx(pm.db)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "database transaction failed"}, http.StatusInternalServerError, 0
	}
	defer tx.Rollback()

	var curStatus, curName, curAddrsRaw string
	err = tx.QueryRow(`SELECT status, name, addrs FROM peers WHERE id = ?`, p.ID).Scan(&curStatus, &curName, &curAddrsRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return PeerRebindResponse{OK: false, Error: "peer revoked", Code: peerAuthValRevoked}, http.StatusUnauthorized, 0
	}
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "peer lookup failed"}, http.StatusInternalServerError, 0
	}
	if curStatus != "active" && curStatus != "paused" && curStatus != "auth_failed" {
		return PeerRebindResponse{OK: false, Error: "peer status disallowed for rebind"}, http.StatusForbidden, 0
	}

	// Re-check nonce dedup inside the write transaction to serialize races.
	txFound, txSame, err := lookupRebindNonce(tx, p.ID, nonce, addrsHash)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "dedup check failed"}, http.StatusInternalServerError, 0
	}
	if txFound {
		if txSame {
			var curAddrs []string
			_ = json.Unmarshal([]byte(curAddrsRaw), &curAddrs)
			curPrimary := ""
			if len(curAddrs) > 0 {
				curPrimary = curAddrs[0]
			}
			return PeerRebindResponse{
				OK:         true,
				ChosenAddr: curPrimary,
				Addrs:      curAddrs,
				Duplicate:  true,
			}, http.StatusOK, 0
		}
		return PeerRebindResponse{
			OK:    false,
			Error: "nonce already used with different addresses",
			Code:  "nonce_conflict",
		}, http.StatusConflict, 0
	}

	txWM, err := loadRebindWatermarksTx(tx)
	if err != nil {
		return PeerRebindResponse{OK: false, Error: "watermark read failed"}, http.StatusInternalServerError, 0
	}
	if prevWM := txWM[p.ID]; req.TS <= prevWM {
		return PeerRebindResponse{
			OK:    false,
			Error: "rebind timestamp is not newer than last accepted watermark",
			Code:  "rebind_replay",
		}, http.StatusConflict, 0
	}
	txWM[p.ID] = req.TS
	if err := saveRebindWatermarksTx(tx, txWM); err != nil {
		return PeerRebindResponse{OK: false, Error: "watermark update failed"}, http.StatusInternalServerError, 0
	}

	nowUnix := now.Unix()
	if _, err := tx.Exec(
		`INSERT INTO integration_dedup(source, dedup_key, seen_at) VALUES(?, ?, ?)`,
		peerRebindDedupSourcePrefix+p.ID, nonce+":"+addrsHash, nowUnix,
	); err != nil {
		return PeerRebindResponse{OK: false, Error: "dedup insert failed"}, http.StatusInternalServerError, 0
	}

	healed := curStatus == "auth_failed"
	addrsJSON, _ := json.Marshal(finalAddrs)
	if curStatus == "paused" {
		// Preserve paused status while updating addresses.
		if _, err := tx.Exec(`UPDATE peers SET addrs=?, updated_at=? WHERE id=?`, string(addrsJSON), nowUnix, p.ID); err != nil {
			return PeerRebindResponse{OK: false, Error: "peer address update failed"}, http.StatusInternalServerError, 0
		}
	} else {
		// active stays active; auth_failed self-heals to active.
		if _, err := tx.Exec(`
			UPDATE peers
			SET addrs=?, status='active', last_error='', last_error_at=0, revoked_reason='',
			    last_ok_at=?, updated_at=?
			WHERE id=?`,
			string(addrsJSON), nowUnix, nowUnix, p.ID,
		); err != nil {
			return PeerRebindResponse{OK: false, Error: "peer address update failed"}, http.StatusInternalServerError, 0
		}
	}

	if err := tx.Commit(); err != nil {
		return PeerRebindResponse{OK: false, Error: "commit failed"}, http.StatusInternalServerError, 0
	}

	if curStatus != "paused" {
		pm.clearAuthFailState(p.ID)
	}
	pm.invalidateSummaryCache()
	if healed && pm.sp != nil {
		pm.sp.mu.Lock()
		pm.sp.addEntryLocked("event", mainThread, fmt.Sprintf("%s 换址同步成功，连接鉴权已自动恢复", orStr(curName, p.ID)), "peer:"+p.ID, "done")
		pm.sp.mu.Unlock()
	}
	pm.notifyChanged()

	return PeerRebindResponse{
		OK:         true,
		ChosenAddr: chosenAddr,
		Addrs:      finalAddrs,
		Unchanged:  addrsUnchanged,
	}, http.StatusOK, 0
}

// ---------------------------------------------------------------- pull_server outbox enqueue for rebind

func (pm *PeerManager) enqueueOutboxRebind(peerID string, payload []byte) error {
	if pm == nil || pm.db == nil {
		return errors.New("peer db unavailable")
	}
	now := pm.now()
	nowUnix := now.Unix()
	expUnix := now.Add(peerOutboxTTL).Unix()

	tx, err := beginWriteTx(pm.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := pruneExpiredOutboxTx(tx, nowUnix); err != nil {
		return err
	}
	// Coalesce unacked rebind notices per peer so repeated runs keep only the latest target.
	if _, err := tx.Exec(`DELETE FROM peer_outbox WHERE peer_id = ? AND event_type = 'rebind'`, peerID); err != nil {
		return err
	}
	if err := checkOutboxQuotaTx(tx, peerID, int64(len(payload))); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO peer_outbox(id, peer_id, event_type, msg_id, payload, created_at, expires_at)
		VALUES(?,?,?,?,?,?,?)`,
		newPeerOutboxID(), peerID, "rebind", "", string(payload), nowUnix, expUnix,
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	pm.wakePollWaiter(peerID, pollWakeSignal{kind: pollWakeEvent})
	return nil
}

// ---------------------------------------------------------------- Pending retry queue (kv['peer_rebind_pending_v1'])

func (pm *PeerManager) loadPendingRebindsLocked() map[string]peerRebindPendingEntry {
	if pm.pendingRebindLoaded {
		if pm.pendingRebindCache == nil {
			pm.pendingRebindCache = map[string]peerRebindPendingEntry{}
		}
		return pm.pendingRebindCache
	}
	out := map[string]peerRebindPendingEntry{}
	if pm.db != nil {
		var raw string
		if pm.db.QueryRow(`SELECT v FROM kv WHERE k = ?`, peerRebindPendingKVKey).Scan(&raw) == nil && strings.TrimSpace(raw) != "" {
			_ = json.Unmarshal([]byte(raw), &out)
		}
	}
	pm.pendingRebindCache = out
	pm.pendingRebindLoaded = true
	return pm.pendingRebindCache
}

func (pm *PeerManager) persistPendingRebindsLocked(entries map[string]peerRebindPendingEntry) {
	if pm.db == nil {
		return
	}
	if len(entries) == 0 {
		_, _ = pm.db.Exec(`DELETE FROM kv WHERE k = ?`, peerRebindPendingKVKey)
		return
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return
	}
	_, _ = pm.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, peerRebindPendingKVKey, string(raw))
}

func (pm *PeerManager) prunePendingRebindsLocked(nowUnix int64) bool {
	entries := pm.loadPendingRebindsLocked()
	if len(entries) == 0 {
		return false
	}
	changed := false
	for pid, ent := range entries {
		if pid == "" || len(ent.Addrs) == 0 || (ent.ExpiresAt > 0 && nowUnix >= ent.ExpiresAt) {
			delete(entries, pid)
			changed = true
		}
	}
	if changed {
		pm.persistPendingRebindsLocked(entries)
	}
	return changed
}

// PendingRebindCount returns the number of active direct peers waiting for
// offline rebind retry in kv['peer_rebind_pending_v1'].
func (pm *PeerManager) PendingRebindCount() int {
	if pm == nil {
		return 0
	}
	nowUnix := pm.now().Unix()
	pm.mu.Lock()
	pm.prunePendingRebindsLocked(nowUnix)
	entries := pm.loadPendingRebindsLocked()
	if len(entries) == 0 {
		pm.mu.Unlock()
		return 0
	}
	ids := make([]string, 0, len(entries))
	for pid := range entries {
		ids = append(ids, pid)
	}
	pm.mu.Unlock()

	// Cross-check against live peers table so deleted/revoked peers never linger in the badge.
	valid := 0
	stale := false
	staleIDs := make([]string, 0)
	for _, pid := range ids {
		p, err := pm.GetPeer(pid)
		if err != nil {
			valid++
			continue
		}
		if p == nil || normalizePeerLinkMode(p.LinkMode) != peerLinkDirect || (p.Status != "active" && p.Status != "auth_failed") {
			stale = true
			staleIDs = append(staleIDs, pid)
			continue
		}
		valid++
	}
	if stale {
		pm.mu.Lock()
		m := pm.loadPendingRebindsLocked()
		for _, pid := range staleIDs {
			delete(m, pid)
		}
		pm.persistPendingRebindsLocked(m)
		pm.mu.Unlock()
	}
	return valid
}

func (pm *PeerManager) upsertPendingRebind(peerID string, addrs []string, lastErr string) {
	if pm == nil || peerID == "" || len(addrs) == 0 {
		return
	}
	now := pm.now()
	nowUnix := now.Unix()
	pm.mu.Lock()
	pm.prunePendingRebindsLocked(nowUnix)
	entries := pm.loadPendingRebindsLocked()
	prev, ok := entries[peerID]
	ent := peerRebindPendingEntry{
		PeerID:    peerID,
		Addrs:     append([]string(nil), addrs...),
		CreatedAt: nowUnix,
		ExpiresAt: now.Add(peerRebindPendingTTL).Unix(),
		LastTryAt: nowUnix,
		Attempts:  1,
		LastError: strings.TrimSpace(lastErr),
	}
	if ok && slices.Equal(prev.Addrs, addrs) && prev.ExpiresAt > nowUnix {
		ent.CreatedAt = prev.CreatedAt
		ent.ExpiresAt = prev.ExpiresAt
		ent.Attempts = prev.Attempts + 1
	}
	entries[peerID] = ent
	pm.persistPendingRebindsLocked(entries)
	pm.mu.Unlock()
}

func (pm *PeerManager) clearPendingRebind(peerID string) bool {
	if pm == nil || peerID == "" {
		return false
	}
	pm.mu.Lock()
	entries := pm.loadPendingRebindsLocked()
	_, existed := entries[peerID]
	if existed {
		delete(entries, peerID)
		pm.persistPendingRebindsLocked(entries)
	}
	pm.mu.Unlock()
	return existed
}

func (pm *PeerManager) getPendingRebind(peerID string) (peerRebindPendingEntry, bool) {
	if pm == nil || peerID == "" {
		return peerRebindPendingEntry{}, false
	}
	nowUnix := pm.now().Unix()
	pm.mu.Lock()
	pm.prunePendingRebindsLocked(nowUnix)
	entries := pm.loadPendingRebindsLocked()
	ent, ok := entries[peerID]
	if ok {
		ent.Addrs = append([]string(nil), ent.Addrs...)
	}
	pm.mu.Unlock()
	return ent, ok
}

// maybeFlushPendingRebind is called after a direct PingPeer or SendToPeer
// succeeds. When nothing is pending for peerID it returns immediately in O(1).
// When an offline rebind entry exists, it piggybacks POST /api/peer/rebind and
// clears the pending entry upon delivery (or 404 unsupported_remote).
func (pm *PeerManager) maybeFlushPendingRebind(ctx context.Context, peerID string) {
	if pm == nil || peerID == "" {
		return
	}
	ent, ok := pm.getPendingRebind(peerID)
	if !ok || len(ent.Addrs) == 0 {
		return
	}
	p, err := pm.GetPeer(peerID)
	if err != nil || p == nil || normalizePeerLinkMode(p.LinkMode) != peerLinkDirect {
		pm.clearPendingRebind(peerID)
		return
	}
	if p.Status != "active" && p.Status != "auth_failed" {
		pm.clearPendingRebind(peerID)
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pCtx, cancel := context.WithTimeout(ctx, peerRebindPiggybackTimeout)
	defer cancel()
	item := pm.pushRebindToDirectPeer(pCtx, p, ent.Addrs)
	switch item.Status {
	case "updated", "unsupported_remote":
		if pm.clearPendingRebind(peerID) {
			pm.notifyChanged()
		}
	case "queued_retry":
		pm.upsertPendingRebind(peerID, ent.Addrs, item.Error)
	}
}
