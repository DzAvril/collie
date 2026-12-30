package collie

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// ---------------------------------------------------------------- authentication (narrow peerAuth)

func (pm *PeerManager) registerPendingToken(tok, hubID string) {
	h := hashToken(tok)
	now := pm.now()
	pm.mu.Lock()
	for k, v := range pm.pendingTokens {
		if now.After(v.expires) {
			delete(pm.pendingTokens, k)
		}
	}
	pm.pendingTokens[h] = peerPendingToken{hubID: hubID, expires: now.Add(peerPendingPairTTL)}
	pm.mu.Unlock()
}

func (pm *PeerManager) unregisterPendingToken(tok string) {
	h := hashToken(tok)
	pm.mu.Lock()
	delete(pm.pendingTokens, h)
	pm.mu.Unlock()
}

// Authenticate checks an incoming `Authorization: Bearer clp_...` token against
// the isolated `peers` table according to the endpoint scope.
func (pm *PeerManager) Authenticate(tok string, scope peerAuthScope) peerAuthOutcome {
	return pm.AuthenticateContext(context.Background(), tok, scope)
}

// AuthenticateContext is like Authenticate but propagates request context to
// the dedicated read-only SQLite pool (`roDB`, falling back to `pm.db`).
// Any non-sql.ErrNoRows DB or context error returns 503 Service Unavailable
// rather than 401 Unauthorized so SQLite lock/checkpoint jitter never triggers
// false peer revocation.
func (pm *PeerManager) AuthenticateContext(ctx context.Context, tok string, scope peerAuthScope) peerAuthOutcome {
	if pm == nil {
		return peerAuthOutcome{statusCode: http.StatusServiceUnavailable, errMsg: "peer inbox unavailable"}
	}
	if !isValidPeerTokenFormat(tok) {
		return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "unauthorized", authHeader: peerAuthValUnauthorized}
	}
	gotHash := hashToken(tok)

	if scope == peerAuthPing {
		now := pm.now()
		pm.mu.Lock()
		for h, p := range pm.pendingTokens {
			if now.After(p.expires) {
				delete(pm.pendingTokens, h)
				continue
			}
			if subtle.ConstantTimeCompare([]byte(h), []byte(gotHash)) == 1 {
				pm.mu.Unlock()
				return peerAuthOutcome{pending: true, statusCode: http.StatusOK}
			}
		}
		pm.mu.Unlock()
	}

	rdb := pm.readDB()
	if rdb == nil {
		return peerAuthOutcome{statusCode: http.StatusServiceUnavailable, errMsg: "peer auth store unavailable"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	row := rdb.QueryRowContext(ctx, `SELECT `+peerSelectCols+` FROM peers WHERE inbound_hash = ?`, gotHash)
	p, err := scanPeer(row.Scan)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("peer auth read error (returning 503): %v", err)
		return peerAuthOutcome{statusCode: http.StatusServiceUnavailable, errMsg: "peer auth temporarily unavailable"}
	}
	if err == nil && p != nil && subtle.ConstantTimeCompare([]byte(p.InboundHash), []byte(gotHash)) == 1 {
		switch scope {
		case peerAuthActivate:
			if p.Status == "pending_outgoing" {
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			}
			return peerAuthOutcome{peer: p, statusCode: http.StatusConflict, errMsg: "peer not pending activation"}
		case peerAuthRevoke:
			switch p.Status {
			case "active", "paused", "auth_failed", "pending_outgoing", "pending_incoming":
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "blocked":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer blocked", authHeader: peerAuthValBlocked}
			default:
				return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "peer revoked", authHeader: peerAuthValRevoked}
			}
		case peerAuthPoll:
			switch p.Status {
			case "active":
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "auth_failed":
				pm.healAuthFailedPeer(p)
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "pending_incoming":
				if normalizePeerLinkMode(p.LinkMode) == peerLinkPullServer {
					return peerAuthOutcome{peer: p, pending: true, statusCode: http.StatusOK}
				}
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
			case "paused":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer paused", authHeader: peerAuthValPaused}
			case "blocked":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer blocked", authHeader: peerAuthValBlocked}
			case "pending_outgoing":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
			default:
				return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "peer revoked", authHeader: peerAuthValRevoked}
			}
		case peerAuthRebind:
			switch p.Status {
			case "active", "paused", "auth_failed":
				// Defer auth_failed healing until HMAC + two-step reverse probe succeed.
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "pending_incoming", "pending_outgoing":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
			case "blocked":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer blocked", authHeader: peerAuthValBlocked}
			default:
				return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "peer revoked", authHeader: peerAuthValRevoked}
			}
		default: // peerAuthInbox, peerAuthPing
			switch p.Status {
			case "active":
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "auth_failed":
				pm.healAuthFailedPeer(p)
				return peerAuthOutcome{peer: p, statusCode: http.StatusOK}
			case "pending_incoming", "pending_outgoing":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
			case "paused":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer paused", authHeader: peerAuthValPaused}
			case "blocked":
				return peerAuthOutcome{peer: p, statusCode: http.StatusForbidden, errMsg: "peer blocked", authHeader: peerAuthValBlocked}
			default:
				return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "peer revoked", authHeader: peerAuthValRevoked}
			}
		}
	}

	// Check staged pending renewal tokens (approval-first boundary: pull_server
	// renewal tokens may ONLY hang on GET /api/peer/poll via an isolated repair
	// waiter; inbox/ping remain strictly 403-blocked until the owner approves).
	repair, repairErr := pm.getPendingRepairByInboundHash(ctx, rdb, gotHash)
	if repairErr != nil {
		log.Printf("peer auth pending-repair read error (returning 503): %v", repairErr)
		return peerAuthOutcome{statusCode: http.StatusServiceUnavailable, errMsg: "peer auth temporarily unavailable"}
	}
	if repair != nil && subtle.ConstantTimeCompare([]byte(repair.InboundHash), []byte(gotHash)) == 1 {
		synthetic := &Peer{
			ID:          repair.PeerID,
			HubID:       repair.HubID,
			Name:        repair.RemoteName,
			Status:      "pending_incoming",
			LinkMode:    repair.LinkMode,
			InboundHash: repair.InboundHash,
			ProtocolVer: repair.ProtocolVer,
		}
		switch scope {
		case peerAuthPoll:
			if normalizePeerLinkMode(repair.LinkMode) == peerLinkPullServer {
				return peerAuthOutcome{peer: synthetic, pending: true, pendingRepair: true, statusCode: http.StatusOK}
			}
			return peerAuthOutcome{peer: synthetic, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
		case peerAuthInbox, peerAuthPing, peerAuthRebind:
			return peerAuthOutcome{peer: synthetic, statusCode: http.StatusForbidden, errMsg: "peer pending approval", authHeader: peerAuthValPending}
		default:
			return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "unauthorized", authHeader: peerAuthValUnauthorized}
		}
	}

	// Check if this token belonged to a blocked hub so blocked peers get 403 immediately.
	var blockedHash string
	blkErr := rdb.QueryRowContext(ctx, `SELECT token_hash FROM peer_blocklist WHERE token_hash = ? AND token_hash != ''`, gotHash).Scan(&blockedHash)
	if blkErr == nil && subtle.ConstantTimeCompare([]byte(blockedHash), []byte(gotHash)) == 1 {
		return peerAuthOutcome{statusCode: http.StatusForbidden, errMsg: "peer blocked", authHeader: peerAuthValBlocked}
	}
	if blkErr != nil && !errors.Is(blkErr, sql.ErrNoRows) {
		log.Printf("peer auth blocklist read error (returning 503): %v", blkErr)
		return peerAuthOutcome{statusCode: http.StatusServiceUnavailable, errMsg: "peer auth temporarily unavailable"}
	}

	return peerAuthOutcome{statusCode: http.StatusUnauthorized, errMsg: "unauthorized", authHeader: peerAuthValUnauthorized}
}

type peer401Class int

const (
	// peer401Mismatch indicates the 401 came from a different Collie Hub
	// (mismatched X-Collie-Hub-ID) or a non-Collie proxy/gateway/WAF.
	peer401Mismatch peer401Class = iota
	// peer401ConfirmedCollie indicates a genuine /api/peer/* 401 from the
	// target Collie Hub (including legacy Collie Hubs without X-Collie-Auth).
	peer401ConfirmedCollie
)

func isRemoteHubMismatch(hdr http.Header, expectedHubID string) bool {
	if hdr == nil || strings.TrimSpace(expectedHubID) == "" {
		return false
	}
	got := strings.TrimSpace(hdr.Get(peerHubIDHeaderName))
	return got != "" && got != strings.TrimSpace(expectedHubID)
}

func classifyPeer401(hdr http.Header, body []byte, expectedHubID string) (peer401Class, string) {
	if isRemoteHubMismatch(hdr, expectedHubID) {
		got := strings.TrimSpace(hdr.Get(peerHubIDHeaderName))
		return peer401Mismatch, fmt.Sprintf("hub_id mismatch (%s != %s)", got, strings.TrimSpace(expectedHubID))
	}
	if hdr != nil {
		authVal := strings.ToLower(strings.TrimSpace(hdr.Get(peerAuthHeaderName)))
		if authVal != "" {
			if authVal == peerAuthValUnauthorized || authVal == peerAuthValRevoked {
				return peer401ConfirmedCollie, authVal
			}
			return peer401Mismatch, fmt.Sprintf("unexpected %s=%q", peerAuthHeaderName, authVal)
		}
		if strings.TrimSpace(hdr.Get("WWW-Authenticate")) != "" {
			return peer401Mismatch, "proxy/gateway WWW-Authenticate"
		}
		ct := strings.ToLower(strings.TrimSpace(hdr.Get("Content-Type")))
		if !strings.Contains(ct, "application/json") {
			return peer401Mismatch, "non-JSON proxy 401"
		}
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || len(obj) != 1 {
		return peer401Mismatch, "non-Collie 401 body"
	}
	rawErr, ok := obj["error"].(string)
	if !ok {
		return peer401Mismatch, "non-Collie JSON 401"
	}
	low := strings.ToLower(strings.TrimSpace(rawErr))
	if low == "unauthorized" || low == "peer revoked" {
		return peer401ConfirmedCollie, low
	}
	return peer401Mismatch, "non-Collie JSON 401"
}

func isConfirmedPeerBlocked403(hdr http.Header, body []byte, expectedHubID string) (confirmed bool, hubMismatch bool) {
	kind, mismatch := classifyPeer403(hdr, body, expectedHubID)
	return kind == "blocked", mismatch
}

// isKnownPeerAuthHeader reports whether val matches one of Collie's canonical
// X-Collie-Auth values emitted by /api/peer/* handlers.
func isKnownPeerAuthHeader(val string) bool {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case peerAuthValUnauthorized, peerAuthValRevoked, peerAuthValBlocked, peerAuthValPaused, peerAuthValPending:
		return true
	default:
		return false
	}
}

func isTargetHubHeaderMatch(hdr http.Header, expectedHubID string) bool {
	exp := strings.TrimSpace(expectedHubID)
	if hdr == nil || exp == "" {
		return false
	}
	return strings.TrimSpace(hdr.Get(peerHubIDHeaderName)) == exp
}

func containsWord(s, word string) bool {
	if s == "" || word == "" {
		return false
	}
	for off := 0; off < len(s); {
		i := strings.Index(s[off:], word)
		if i < 0 {
			return false
		}
		start := off + i
		end := start + len(word)
		leftOK := start == 0 || !isWordChar(s[start-1])
		rightOK := end == len(s) || !isWordChar(s[end])
		if leftOK && rightOK {
			return true
		}
		off = start + 1
	}
	return false
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isGatewayAuthErrorMsg(msg string) bool {
	low := strings.ToLower(strings.TrimSpace(msg))
	if low == "" {
		return false
	}
	if low == "unauthorized access" || low == "forbidden" {
		return true
	}
	return strings.Contains(low, "auth_required") ||
		strings.Contains(low, "auth required") ||
		strings.Contains(low, "authentication required") ||
		strings.Contains(low, "login required") ||
		containsWord(low, "sso")
}

// classifyPeer403 distinguishes genuine target Collie Hub 403 responses
// ("blocked" / "confirmed") from mismatched hubs ("mismatch") or outer
// reverse-proxy / SSO gateway 403 rejections ("gateway").
func classifyPeer403(hdr http.Header, body []byte, expectedHubID string) (kind string, hubMismatch bool) {
	if isRemoteHubMismatch(hdr, expectedHubID) {
		return "mismatch", true
	}
	if hdr != nil {
		if authVal := strings.ToLower(strings.TrimSpace(hdr.Get(peerAuthHeaderName))); authVal != "" {
			if authVal == peerAuthValBlocked {
				return "blocked", false
			}
			if isKnownPeerAuthHeader(authVal) {
				return "confirmed", false
			}
			return "gateway", false
		}
		if strings.TrimSpace(hdr.Get("WWW-Authenticate")) != "" {
			return "gateway", false
		}
		if isTargetHubHeaderMatch(hdr, expectedHubID) {
			return "confirmed", false
		}
		ct := strings.ToLower(strings.TrimSpace(hdr.Get("Content-Type")))
		if ct != "" && !strings.Contains(ct, "application/json") {
			return "gateway", false
		}
	}
	var obj struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &obj); err != nil {
		return "gateway", false
	}
	low := strings.ToLower(strings.TrimSpace(obj.Error))
	switch low {
	case "peer blocked":
		return "blocked", false
	case "peer paused", "peer inbox paused", "peer pending", "peer pending approval", "peer not in pull mode":
		return "confirmed", false
	}
	if isGatewayAuthErrorMsg(low) {
		return "gateway", false
	}
	if obj.OK != nil && !*obj.OK {
		return "confirmed", false
	}
	return "gateway", false
}

// isConfirmedPeer403 distinguishes genuine target Collie Hub 403 responses
// from outer reverse-proxy or SSO gateway 403 rejections.
func isConfirmedPeer403(hdr http.Header, body []byte, expectedHubID string) (confirmed bool, hubMismatch bool) {
	kind, mismatch := classifyPeer403(hdr, body, expectedHubID)
	return kind == "blocked" || kind == "confirmed", mismatch
}

// isConfirmedPeerPairAuthError checks whether a 401/403 from /api/peer/pair/activate
// came from the genuine target Collie Hub rather than an outer authenticating proxy
// or a different Collie Hub.
func isConfirmedPeerPairAuthError(statusCode int, hdr http.Header, body []byte, expectedHubID string) (confirmed bool, gatewayAuth bool) {
	if statusCode == http.StatusUnauthorized {
		cls, _ := classifyPeer401(hdr, body, expectedHubID)
		if cls == peer401ConfirmedCollie {
			return true, false
		}
		return false, !isRemoteHubMismatch(hdr, expectedHubID)
	}
	if statusCode == http.StatusForbidden {
		conf, mismatch := isConfirmedPeer403(hdr, body, expectedHubID)
		if conf {
			return true, false
		}
		return false, !mismatch
	}
	return false, false
}

// classifyPeerAcceptFailure determines whether a non-success response from
// POST /api/peer/pair/accept should be retried against remaining candidate
// addresses (e.g. outer reverse-proxy/SSO gateway 401/403/302/HTML login page,
// wrong Hub, or 5xx) or treated as a genuine rejection from the target Hub
// (including legacy headerless 400/422 JSON responses without an "ok" field).
func classifyPeerAcceptFailure(statusCode int, hdr http.Header, body []byte, expectedHubID string) (retryable bool, gatewayAuth bool, msg string) {
	var parsed struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	jsonOK := json.Unmarshal(body, &parsed) == nil
	msg = strings.TrimSpace(parsed.Error)

	if isRemoteHubMismatch(hdr, expectedHubID) {
		return true, false, fmt.Sprintf("对端 Hub 标识不匹配（HTTP %d）", statusCode)
	}
	if statusCode >= 300 && statusCode < 400 {
		return true, true, fmt.Sprintf("被重定向拦截（HTTP %d）", statusCode)
	}
	if hdr != nil {
		if authVal := strings.TrimSpace(hdr.Get(peerAuthHeaderName)); authVal != "" {
			if isKnownPeerAuthHeader(authVal) {
				if msg == "" {
					msg = fmt.Sprintf("对端返回 HTTP %d", statusCode)
				}
				return false, false, msg
			}
			return true, statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden, fmt.Sprintf("命中异常网关响应（HTTP %d）", statusCode)
		}
		if strings.TrimSpace(hdr.Get("WWW-Authenticate")) != "" {
			return true, true, fmt.Sprintf("命中需要鉴权的反向代理或网关（HTTP %d）", statusCode)
		}
		if isTargetHubHeaderMatch(hdr, expectedHubID) {
			if msg == "" {
				msg = fmt.Sprintf("对端返回 HTTP %d", statusCode)
			}
			return false, false, msg
		}
		ct := strings.ToLower(strings.TrimSpace(hdr.Get("Content-Type")))
		if ct != "" && !strings.Contains(ct, "application/json") {
			isAuth := statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusOK
			return true, isAuth, fmt.Sprintf("命中非 JSON 网关响应（HTTP %d）", statusCode)
		}
	}
	if statusCode >= 500 {
		if msg == "" {
			msg = fmt.Sprintf("对端返回 HTTP %d", statusCode)
		}
		return true, false, msg
	}
	if !jsonOK {
		isAuth := statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || statusCode == http.StatusOK
		return true, isAuth, fmt.Sprintf("命中非 JSON 网关响应（HTTP %d）", statusCode)
	}

	explicitOKFalse := parsed.OK != nil && !*parsed.OK
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		if !explicitOKFalse || isGatewayAuthErrorMsg(msg) {
			if msg == "" {
				msg = fmt.Sprintf("HTTP %d", statusCode)
			}
			return true, true, fmt.Sprintf("命中需要鉴权的反向代理或网关（%s）", msg)
		}
	}
	if statusCode == http.StatusOK && (parsed.OK == nil || !*parsed.OK) {
		if !explicitOKFalse || isGatewayAuthErrorMsg(msg) {
			if msg == "" {
				msg = "响应缺少 Collie 协议标识"
			}
			return true, true, msg
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("对端返回 HTTP %d", statusCode)
	}
	return false, false, msg
}

func newGatewayAuthFallbackError(addrs []string, lastErr error) error {
	msg := fmt.Sprintf("对端候选地址命中了需要鉴权的反向代理或网关，且直连地址不可达（已探测 %s）。请确认双方网络可直连，或让对方配置无需网关鉴权的可达地址后重新生成名片。", strings.Join(addrs, ", "))
	if lastErr != nil {
		msg += fmt.Sprintf("（最后错误：%v）", lastErr)
	}
	return &peerCodedError{code: peerErrCodeGatewayAuthRequired, msg: msg}
}

func (pm *PeerManager) authFailMinGapDuration() time.Duration {
	if pm == nil {
		return peerAuthFailMinGap
	}
	pm.mu.Lock()
	d := pm.authFailMinGap
	pm.mu.Unlock()
	if d < 0 {
		return 0
	}
	if d == 0 {
		return peerAuthFailMinGap
	}
	return d
}

func (pm *PeerManager) authFailRetryDelay(count int) time.Duration {
	if pm == nil {
		return peerAuthFailRetryBase
	}
	pm.mu.Lock()
	base := pm.authFailBackoffBase
	if base <= 0 && pm.pollBackoffBase > 0 {
		base = 5 * pm.pollBackoffBase
	}
	pm.mu.Unlock()
	if base <= 0 {
		base = peerAuthFailRetryBase
	}
	if count <= 1 {
		return base
	}
	d := base * time.Duration(count+1)
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}

func (pm *PeerManager) pollAuthFailedDuration() time.Duration {
	if pm == nil {
		return peerPollAuthFailedInterval
	}
	pm.mu.Lock()
	d := pm.pollAuthFailedInterval
	pm.mu.Unlock()
	if d > 0 {
		return d
	}
	return peerPollAuthFailedInterval
}

func (pm *PeerManager) clearAuthFailState(peerID string) {
	if pm == nil || peerID == "" {
		return
	}
	pm.mu.Lock()
	delete(pm.authFailStates, peerID)
	pm.mu.Unlock()
}

func formatPeerErrorWithAddr(prefix, addr string) string {
	prefix = strings.TrimSpace(prefix)
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return prefix
	}
	if prefix == "" {
		return addr
	}
	return prefix + " @ " + addr
}

// recordInferredAuth401 records a confirmed Collie 401 after all candidate
// addresses have been tried. Only `active` (or already `auth_failed`) peers
// may accumulate strikes or transition into self-healing `auth_failed`,
// preserving inbound_hash and outbound_token while strictly refusing to
// degrade `paused`, `pending_outgoing`, `pending_incoming`, `blocked`, or
// `revoked_by_peer`.
func (pm *PeerManager) recordInferredAuth401(p *Peer, source, addr, detail string) (degraded bool, count int) {
	if pm == nil || pm.db == nil || p == nil {
		return false, 0
	}
	errMsg := formatPeerErrorWithAddr(fmt.Sprintf("HTTP 401 (%s: %s)", source, orStr(strings.TrimSpace(detail), "unauthorized")), addr)
	if p.Status != "active" && p.Status != "auth_failed" {
		if p.Status == "paused" || p.Status == "pending_outgoing" {
			pm.recordTransientPeerError(p.ID, errMsg)
		}
		return false, 0
	}
	now := pm.now()
	nowUnix := now.Unix()
	minGap := pm.authFailMinGapDuration()

	pm.mu.Lock()
	if pm.authFailStates == nil {
		pm.authFailStates = map[string]*peerAuthFailState{}
	}
	st := pm.authFailStates[p.ID]
	if st == nil || now.Sub(st.lastAt) > peerAuthFailResetWindow {
		st = &peerAuthFailState{
			count:      1,
			firstAt:    now,
			lastAt:     now,
			lastSource: source,
			lastAddr:   addr,
		}
		pm.authFailStates[p.ID] = st
	} else {
		if minGap <= 0 || now.Sub(st.lastAt) >= minGap {
			st.count++
			st.lastAt = now
		}
		st.lastSource = source
		st.lastAddr = addr
	}
	count = st.count
	pm.mu.Unlock()

	alreadyAuthFailed := p.Status == "auth_failed"
	if count >= peerAuthFailThreshold || alreadyAuthFailed {
		res, err := pm.db.Exec(`
			UPDATE peers
			SET status='auth_failed', last_error=?, last_error_at=?, revoked_reason=?, updated_at=?
			WHERE id=? AND status IN ('active','auth_failed')`,
			errMsg, nowUnix, source, nowUnix, p.ID)
		if err != nil {
			log.Printf("peer %s: mark auth_failed: %v", p.ID, err)
			return alreadyAuthFailed, count
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			// Peer concurrently transitioned away from active/auth_failed (e.g. paused or revoked).
			return false, count
		}
		pm.invalidateSummaryCache()
		if !alreadyAuthFailed && pm.sp != nil {
			pm.sp.mu.Lock()
			pm.sp.addEntryLocked("event", mainThread,
				fmt.Sprintf("%s 连续鉴权失败，已标记为鉴权异常（保留凭据，可测试连通、更新地址或重新配对）", p.Name),
				"peer:"+p.ID, "info")
			pm.sp.mu.Unlock()
		}
		pm.notifyChanged()
		return true, count
	}

	_, _ = pm.db.Exec(`
		UPDATE peers
		SET last_error=?, last_error_at=?, updated_at=?
		WHERE id=? AND status = 'active'`,
		errMsg, nowUnix, nowUnix, p.ID)
	pm.notifyChanged()
	return false, count
}

func (pm *PeerManager) recordTransientPeerError(peerID, errMsg string) {
	if pm == nil || pm.db == nil || peerID == "" || strings.TrimSpace(errMsg) == "" {
		return
	}
	nowUnix := pm.now().Unix()
	res, err := pm.db.Exec(`
		UPDATE peers SET last_error=?, last_error_at=?, updated_at=?
		WHERE id=? AND status IN ('active','pending_outgoing','paused','auth_failed')`,
		strings.TrimSpace(errMsg), nowUnix, nowUnix, peerID)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			pm.notifyChanged()
		}
	}
}

// markPeerAuthHealthy clears in-memory 401 strikes and heals ONLY `auth_failed`
// back to `active` (clearing last_error / last_error_at / revoked_reason)
// whenever a ping, poll, or send succeeds. It never transitions `paused` or
// `pending_outgoing` into `active`.
func (pm *PeerManager) markPeerAuthHealthy(peerID string) bool {
	if pm == nil || peerID == "" {
		return false
	}
	pm.clearAuthFailState(peerID)
	if pm.db == nil {
		return false
	}
	nowUnix := pm.now().Unix()
	var prevStatus, prevName, prevLinkMode string
	if err := pm.db.QueryRow(`SELECT status, name, link_mode FROM peers WHERE id = ?`, peerID).Scan(&prevStatus, &prevName, &prevLinkMode); err != nil {
		return false
	}
	if prevStatus != "active" && prevStatus != "auth_failed" {
		return false
	}
	res, err := pm.db.Exec(`
		UPDATE peers
		SET status = CASE WHEN status = 'auth_failed' THEN 'active' ELSE status END,
		    last_error = '', last_error_at = 0, revoked_reason = '',
		    last_ok_at = ?, updated_at = ?
		WHERE id = ? AND status IN ('active', 'auth_failed')
		  AND (status = 'auth_failed' OR last_error != '' OR revoked_reason != '')`,
		nowUnix, nowUnix, peerID)
	if err != nil {
		return false
	}
	healed := prevStatus == "auth_failed"
	if n, _ := res.RowsAffected(); n > 0 {
		pm.invalidateSummaryCache()
		if healed && pm.sp != nil {
			pm.sp.mu.Lock()
			pm.sp.addEntryLocked("event", mainThread, fmt.Sprintf("%s 的好狗友连接鉴权已自动恢复", orStr(prevName, peerID)), "peer:"+peerID, "done")
			pm.sp.mu.Unlock()
		}
		pm.notifyChanged()
		return healed
	}
	return false
}

// healAuthFailedPeer synchronously heals a peer from `auth_failed` to `active`
// upon receiving a valid authenticated inbound request from the remote peer.
func (pm *PeerManager) healAuthFailedPeer(p *Peer) {
	if pm == nil || p == nil || p.Status != "auth_failed" {
		return
	}
	pm.clearAuthFailState(p.ID)
	nowUnix := pm.now().Unix()
	if pm.db != nil {
		res, err := pm.db.Exec(`
			UPDATE peers
			SET status='active', last_error='', last_error_at=0, revoked_reason='',
			    last_ok_at=?, updated_at=?
			WHERE id=? AND status='auth_failed'`,
			nowUnix, nowUnix, p.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				pm.invalidateSummaryCache()
				if pm.sp != nil {
					pm.sp.mu.Lock()
					pm.sp.addEntryLocked("event", mainThread, fmt.Sprintf("%s 的好狗友连接鉴权已自动恢复", p.Name), "peer:"+p.ID, "done")
					pm.sp.mu.Unlock()
				}
				if normalizePeerLinkMode(p.LinkMode) == peerLinkPullClient {
					pm.restartPoller(p.ID)
				}
				pm.notifyChanged()
			}
		} else {
			log.Printf("peer %s: inbound heal failed: %v", p.ID, err)
		}
	}
	p.Status = "active"
	p.LastError = ""
	p.LastErrorAt = 0
	p.RevokedReason = ""
	p.LastOKAt = nowUnix
	p.UpdatedAt = nowUnix
}
