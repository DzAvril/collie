package collie

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	peerRebindWMKVKey           = "peer_rebind_wm_v1"
	peerRebindPendingKVKey      = "peer_rebind_pending_v1"
	peerRebindDedupSourcePrefix = "peer_rebind:"
	peerRebindPendingTTL        = 7 * 24 * time.Hour
	peerRebindRateMaxDefault    = 3
	peerRebindRateWindowDefault = time.Minute
	peerRebindConcurrency       = 4
	peerRebindProbeTimeout      = 6 * time.Second
	peerRebindPushTimeout       = 10 * time.Second
	peerRebindPiggybackTimeout  = 4 * time.Second
)

var peerRebindNonceRe = regexp.MustCompile(`^[A-Za-z0-9._-]{8,128}$`)

// PeerRebindRequest is the signed address-rebind payload exchanged over
// POST /api/peer/rebind (direct peers) and peer_outbox event_type="rebind"
// (pull_server -> pull_client peers).
type PeerRebindRequest struct {
	HubID string   `json:"hub_id"`
	Addrs []string `json:"addrs"`
	TS    int64    `json:"ts"`
	Nonce string   `json:"nonce"`
	Sig   string   `json:"sig"`
}

// PeerRebindResponse is the response returned by POST /api/peer/rebind.
type PeerRebindResponse struct {
	OK         bool     `json:"ok"`
	ChosenAddr string   `json:"chosen_addr,omitempty"`
	Addrs      []string `json:"addrs,omitempty"`
	Unchanged  bool     `json:"unchanged,omitempty"`
	Duplicate  bool     `json:"duplicate,omitempty"`
	Error      string   `json:"error,omitempty"`
	Code       string   `json:"code,omitempty"`
}

// PeerMigrateRequest configures an owner-initiated POST /api/super/peers/migrate run.
type PeerMigrateRequest struct {
	Retry  bool     `json:"retry,omitempty"`
	DryRun bool     `json:"dry_run,omitempty"`
	Addr   string   `json:"addr,omitempty"`
	Addrs  []string `json:"addrs,omitempty"`
}

// PeerMigrateItem reports the migration outcome for a single peer.
type PeerMigrateItem struct {
	PeerID     string `json:"peer_id"`
	PeerName   string `json:"peer_name"`
	HubID      string `json:"hub_id"`
	LinkMode   string `json:"link_mode"`
	Status     string `json:"status"` // updated | would_push | would_queue_outbox | queued_retry | queued_outbox | unsupported_remote | skipped_pull_client | manual_required | failed
	Unchanged  bool   `json:"unchanged,omitempty"`
	ChosenAddr string `json:"chosen_addr,omitempty"`
	RemoteAddr string `json:"remote_addr,omitempty"`
	Error      string `json:"error,omitempty"`
	Hint       string `json:"hint,omitempty"`
}

// PeerMigrateSummary aggregates per-status counts for a migration batch.
type PeerMigrateSummary struct {
	Total             int `json:"total"`
	Updated           int `json:"updated"`
	WouldPush         int `json:"would_push,omitempty"`
	WouldQueueOutbox  int `json:"would_queue_outbox,omitempty"`
	QueuedRetry       int `json:"queued_retry"`
	QueuedOutbox      int `json:"queued_outbox,omitempty"`
	UnsupportedRemote int `json:"unsupported_remote"`
	SkippedPullClient int `json:"skipped_pull_client"`
	ManualRequired    int `json:"manual_required"`
	Failed            int `json:"failed"`
}

// PeerMigrateResult is the response returned by POST /api/super/peers/migrate.
type PeerMigrateResult struct {
	OK                 bool               `json:"ok"`
	Retry              bool               `json:"retry,omitempty"`
	DryRun             bool               `json:"dry_run,omitempty"`
	Addrs              []string           `json:"addrs"`
	Summary            PeerMigrateSummary `json:"summary"`
	PendingRebindCount int                `json:"pending_rebind_count"`
	Results            []PeerMigrateItem  `json:"results"`
}

type peerRebindPendingEntry struct {
	PeerID    string   `json:"peer_id"`
	Addrs     []string `json:"addrs"`
	CreatedAt int64    `json:"created_at"`
	ExpiresAt int64    `json:"expires_at"`
	LastTryAt int64    `json:"last_try_at"`
	Attempts  int      `json:"attempts"`
	LastError string   `json:"last_error,omitempty"`
}

type peerRebindRateLimiter struct {
	timestamps []time.Time
}

// ---------------------------------------------------------------- HMAC & canonical signing

func peerRebindCanonical(senderHubID, targetHubID string, tsMs int64, nonce string, addrs []string) string {
	return "rebind\nv1\n" +
		senderHubID + "\n" +
		targetHubID + "\n" +
		strconv.FormatInt(tsMs, 10) + "\n" +
		nonce + "\n" +
		strings.Join(addrs, ",")
}

// peerRebindHMACKeyFromInboundHash derives the 32-byte shared key H_BA = SHA256(tok_B_to_A)
// on the migrating sender (Hub A), which already stores hex(SHA256(tok_B_to_A)) in peers.inbound_hash.
func peerRebindHMACKeyFromInboundHash(inboundHash string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(inboundHash))
	if err != nil || len(raw) != sha256.Size {
		return nil, errors.New("缺少或无效的对端入站凭证摘要")
	}
	return raw, nil
}

// peerRebindHMACKeyFromOutboundToken derives the identical 32-byte shared key
// H_BA = SHA256(tok_B_to_A) on the receiver (Hub B) from its outbound_token secret.
func peerRebindHMACKeyFromOutboundToken(outTok string) ([]byte, error) {
	tok := strings.TrimSpace(outTok)
	if tok == "" {
		return nil, errors.New("缺少发往对端的出站令牌")
	}
	sum := sha256.Sum256([]byte(tok))
	return sum[:], nil
}

func computePeerRebindSig(key []byte, senderHubID, targetHubID string, tsMs int64, nonce string, addrs []string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(peerRebindCanonical(senderHubID, targetHubID, tsMs, nonce, addrs)))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyPeerRebindSig(key []byte, senderHubID, targetHubID string, tsMs int64, nonce string, addrs []string, gotSig string) bool {
	got := strings.ToLower(strings.TrimSpace(gotSig))
	if len(got) != sha256.Size*2 {
		return false
	}
	want := computePeerRebindSig(key, senderHubID, targetHubID, tsMs, nonce, addrs)
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func peerRebindAddrsHash(addrs []string) string {
	return sha256HexString(strings.Join(addrs, ","))[:32]
}

func newPeerRebindNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "rb_" + hex.EncodeToString(b)
}

func (pm *PeerManager) nextRebindTSMs() int64 {
	nowMs := pm.now().UnixMilli()
	pm.mu.Lock()
	if nowMs <= pm.lastRebindTSMs {
		nowMs = pm.lastRebindTSMs + 1
	}
	pm.lastRebindTSMs = nowMs
	pm.mu.Unlock()
	return nowMs
}

// ---------------------------------------------------------------- SSRF & DNS rebinding protection

func checkPeerRebindIP(ip net.IP, allowLoopback bool) error {
	if ip == nil {
		return errors.New("无效的 IP 地址")
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("禁止反探未指定地址 %s", ip.String())
	}
	if ip.IsLoopback() {
		if !allowLoopback {
			return fmt.Errorf("禁止反探回环地址 %s", ip.String())
		}
		return nil
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return fmt.Errorf("禁止反探链路本地地址 %s", ip.String())
	}
	if ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("禁止反探组播地址 %s", ip.String())
	}
	if v4 := ip.To4(); v4 != nil {
		// 0.0.0.0/8 ("this network") routes to loopback on Linux.
		if v4[0] == 0 {
			return fmt.Errorf("禁止反探保留网段地址 %s", ip.String())
		}
		// 169.254.0.0/16 cloud metadata & link-local.
		if v4[0] == 169 && v4[1] == 254 {
			return fmt.Errorf("禁止反探云元数据/链路本地地址 %s", ip.String())
		}
		// 198.18.0.0/15 benchmarking / virtual fake-IP / cloud metadata range.
		if v4[0] == 198 && (v4[1] == 18 || v4[1] == 19) {
			return fmt.Errorf("禁止反探保留测试网段地址 %s", ip.String())
		}
		// 255.255.255.255 limited broadcast.
		if v4[0] == 255 && v4[1] == 255 && v4[2] == 255 && v4[3] == 255 {
			return fmt.Errorf("禁止反探广播地址 %s", ip.String())
		}
	}
	return nil
}

func validatePeerRebindURLs(addrs []string, allowLoopback bool) error {
	for _, raw := range addrs {
		u, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("无效的地址 %q", raw)
		}
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if host == "" {
			return fmt.Errorf("地址缺少主机名 %q", raw)
		}
		if isLoopbackHostname(host) && !allowLoopback {
			return fmt.Errorf("禁止反探回环主机 %q", host)
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := checkPeerRebindIP(ip, allowLoopback); err != nil {
				return err
			}
		}
	}
	return nil
}

func (pm *PeerManager) resolveRebindIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(host)
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if isLoopbackHostname(host) && !pm.allowLoopbackRebind {
		return nil, fmt.Errorf("禁止反探回环主机 %q", host)
	}
	pm.mu.Lock()
	lookup := pm.rebindLookupIP
	pm.mu.Unlock()
	if lookup != nil {
		return lookup(ctx, host)
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.IP)
	}
	return out, nil
}

func newPinnedPeerRebindClient(timeout time.Duration, pinnedIPs []net.IP, onDialed func(net.IP)) *http.Client {
	if timeout <= 0 {
		timeout = peerRebindProbeTimeout
	}
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.Proxy = nil
	tr.DisableKeepAlives = true
	dialTimeout := 2500 * time.Millisecond
	if timeout < dialTimeout {
		dialTimeout = timeout
	}
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range pinnedIPs {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				if onDialed != nil {
					onDialed(ip)
				}
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("no validated IP addresses to dial")
		}
		return nil, lastErr
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errPeerRedirectBlocked
		},
	}
}

// probeRebindTarget executes the two-step SSRF-hardened reverse probe against
// candidate addresses:
//  1. Unauthenticated GET <addr>/api/peer/ping using DNS-resolved + validated
//     pinned IP(s), requiring HTTP 401 + X-Collie-Hub-ID == p.HubID +
//     X-Collie-Auth == peer_unauthorized. Any mismatch aborts immediately
//     without ever transmitting tok_B_to_A.
//  2. Authenticated GET <addr>/api/peer/ping pinned strictly to the exact IP
//     verified in Step 1 (preventing TOCTOU DNS rebinding), with
//     Authorization: Bearer tok_B_to_A, requiring HTTP 200 + ok:true +
//     hub_id == p.HubID.
func (pm *PeerManager) probeRebindTarget(ctx context.Context, p *Peer, addrs []string, outTok string) (string, error) {
	if p == nil || strings.TrimSpace(p.HubID) == "" {
		return "", errors.New("缺少对端 Hub 标识")
	}
	if strings.TrimSpace(outTok) == "" {
		return "", errors.New("缺少发往对端的出站令牌")
	}
	var lastErr error
	for _, addr := range addrs {
		u, err := url.Parse(addr)
		if err != nil {
			lastErr = err
			continue
		}
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if host == "" {
			lastErr = fmt.Errorf("%s 缺少主机名", addr)
			continue
		}
		if isLoopbackHostname(host) && !pm.allowLoopbackRebind {
			lastErr = fmt.Errorf("禁止反探回环主机 %q", host)
			continue
		}
		ips, err := pm.resolveRebindIPs(ctx, host)
		if err != nil {
			lastErr = fmt.Errorf("解析 %s 失败：%w", host, err)
			continue
		}
		if len(ips) == 0 {
			lastErr = fmt.Errorf("解析 %s 未返回 IP", host)
			continue
		}
		// Reject the candidate if ANY resolved IP belongs to a forbidden range
		// (hard defense against multi-record DNS rebinding).
		blocked := false
		for _, ip := range ips {
			if err := checkPeerRebindIP(ip, pm.allowLoopbackRebind); err != nil {
				lastErr = err
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}

		// Step 1: unauthenticated preflight check (NEVER sends outTok).
		var dialedIP net.IP
		var dialedMu sync.Mutex
		step1Client := newPinnedPeerRebindClient(peerRebindProbeTimeout, ips, func(ip net.IP) {
			dialedMu.Lock()
			if dialedIP == nil {
				dialedIP = ip
			}
			dialedMu.Unlock()
		})
		req1, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"/api/peer/ping", nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp1, err := step1Client.Do(req1)
		if err != nil {
			step1Client.CloseIdleConnections()
			lastErr = fmt.Errorf("预检 %s 失败：%w", addr, err)
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp1.Body, peerMaxReqBytes))
		resp1.Body.Close()
		step1Client.CloseIdleConnections()

		gotHubID := strings.TrimSpace(resp1.Header.Get(peerHubIDHeaderName))
		gotAuth := strings.ToLower(strings.TrimSpace(resp1.Header.Get(peerAuthHeaderName)))
		if resp1.StatusCode != http.StatusUnauthorized || gotHubID != p.HubID || gotAuth != peerAuthValUnauthorized {
			lastErr = fmt.Errorf("预检校验未通过（%s 返回 HTTP %d，hub_id=%q，auth=%q），已中止以保护令牌", addr, resp1.StatusCode, gotHubID, gotAuth)
			continue
		}

		dialedMu.Lock()
		pinnedStep2 := dialedIP
		dialedMu.Unlock()
		if pinnedStep2 == nil {
			pinnedStep2 = ips[0]
		}
		if err := checkPeerRebindIP(pinnedStep2, pm.allowLoopbackRebind); err != nil {
			lastErr = err
			continue
		}

		// Step 2: authenticated ping pinned strictly to Step 1's verified IP.
		step2Client := newPinnedPeerRebindClient(peerRebindProbeTimeout, []net.IP{pinnedStep2}, nil)
		req2, err := http.NewRequestWithContext(ctx, http.MethodGet, addr+"/api/peer/ping", nil)
		if err != nil {
			lastErr = err
			continue
		}
		req2.Header.Set("Authorization", "Bearer "+outTok)
		resp2, err := step2Client.Do(req2)
		if err != nil {
			step2Client.CloseIdleConnections()
			lastErr = fmt.Errorf("认证反探 %s 失败：%w", addr, err)
			continue
		}
		raw2, _ := io.ReadAll(io.LimitReader(resp2.Body, peerMaxReqBytes))
		resp2.Body.Close()
		step2Client.CloseIdleConnections()
		if resp2.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("认证反探 %s 返回 HTTP %d", addr, resp2.StatusCode)
			continue
		}
		if h2 := strings.TrimSpace(resp2.Header.Get(peerHubIDHeaderName)); h2 != "" && h2 != p.HubID {
			lastErr = fmt.Errorf("认证反探 %s 响应头 hub_id 失配（%q != %q）", addr, h2, p.HubID)
			continue
		}
		var pr struct {
			OK    bool   `json:"ok"`
			HubID string `json:"hub_id"`
		}
		if err := json.Unmarshal(raw2, &pr); err != nil || !pr.OK || strings.TrimSpace(pr.HubID) != p.HubID {
			lastErr = fmt.Errorf("认证反探 %s 返回体 hub_id 校验失败", addr)
			continue
		}
		return addr, nil
	}
	if lastErr == nil {
		lastErr = errors.New("反探新地址失败")
	}
	return "", lastErr
}

// ---------------------------------------------------------------- Per-peer rate limit (3/min)

func (pm *PeerManager) allowRebindRate(peerID string, now time.Time) (bool, int) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	maxReq := pm.rebindRateMax
	if maxReq <= 0 {
		maxReq = peerRebindRateMaxDefault
	}
	win := pm.rebindRateWindow
	if win <= 0 {
		win = peerRebindRateWindowDefault
	}
	if pm.rebindLimiters == nil {
		pm.rebindLimiters = map[string]*peerRebindRateLimiter{}
	}
	lim := pm.rebindLimiters[peerID]
	if lim == nil {
		lim = &peerRebindRateLimiter{}
		pm.rebindLimiters[peerID] = lim
	}
	cutoff := now.Add(-win)
	kept := lim.timestamps[:0]
	for _, ts := range lim.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	lim.timestamps = kept
	if len(lim.timestamps) < maxReq {
		lim.timestamps = append(lim.timestamps, now)
		return true, 0
	}
	retry := lim.timestamps[0].Add(win).Sub(now)
	secs := int((retry + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	return false, secs
}

// ---------------------------------------------------------------- Watermark & nonce dedup helpers

func loadRebindWatermarksTx(q interface {
	QueryRow(query string, args ...any) *sql.Row
}) (map[string]int64, error) {
	wm := map[string]int64{}
	var raw string
	err := q.QueryRow(`SELECT v FROM kv WHERE k = ?`, peerRebindWMKVKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(raw) == "" {
		return wm, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &wm); err != nil {
		return map[string]int64{}, nil
	}
	return wm, nil
}

func saveRebindWatermarksTx(tx *sql.Tx, wm map[string]int64) error {
	raw, err := json.Marshal(wm)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, peerRebindWMKVKey, string(raw))
	return err
}

// lookupRebindNonce checks integration_dedup for an existing nonce belonging to peerID.
// Returns (found, sameAddrs, err).
func lookupRebindNonce(q interface {
	QueryRow(query string, args ...any) *sql.Row
}, peerID, nonce, addrsHash string) (bool, bool, error) {
	source := peerRebindDedupSourcePrefix + peerID
	lo := nonce + ":"
	hi := nonce + ";" // ASCII ';' immediately follows ':'
	var gotKey string
	err := q.QueryRow(
		`SELECT dedup_key FROM integration_dedup WHERE source = ? AND dedup_key >= ? AND dedup_key < ? LIMIT 1`,
		source, lo, hi,
	).Scan(&gotKey)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, gotKey == nonce+":"+addrsHash, nil
}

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

// ---------------------------------------------------------------- Outbound MigratePeers fan-out

func (pm *PeerManager) buildSignedRebindRequest(p *Peer, targetAddrs []string) (PeerRebindRequest, error) {
	if p == nil {
		return PeerRebindRequest{}, errors.New("nil peer")
	}
	cleanAddrs, err := validatePeerAddrs(targetAddrs)
	if err != nil {
		return PeerRebindRequest{}, err
	}
	key, err := peerRebindHMACKeyFromInboundHash(p.InboundHash)
	if err != nil {
		return PeerRebindRequest{}, err
	}
	selfHubID, _, _ := pm.Identity()
	tsMs := pm.nextRebindTSMs()
	nonce := newPeerRebindNonce()
	sig := computePeerRebindSig(key, selfHubID, p.HubID, tsMs, nonce, cleanAddrs)
	return PeerRebindRequest{
		HubID: selfHubID,
		Addrs: cleanAddrs,
		TS:    tsMs,
		Nonce: nonce,
		Sig:   sig,
	}, nil
}

func (pm *PeerManager) pushRebindToDirectPeer(ctx context.Context, p *Peer, targetAddrs []string) PeerMigrateItem {
	item := PeerMigrateItem{
		PeerID:   p.ID,
		PeerName: p.Name,
		HubID:    p.HubID,
		LinkMode: peerLinkDirect,
	}
	outTok := ""
	if pm.secrets != nil {
		outTok = strings.TrimSpace(pm.secrets.GetKey("peer:"+p.ID, "outbound_token"))
	}
	if outTok == "" {
		item.Status = "failed"
		item.Error = "缺少出站令牌，请恢复包含 --include-secrets 的备份或重新配对"
		return item
	}
	if len(p.Addrs) == 0 {
		item.Status = "failed"
		item.Error = "该好友未记录可达地址"
		return item
	}
	reqPayload, err := pm.buildSignedRebindRequest(p, targetAddrs)
	if err != nil {
		item.Status = "failed"
		item.Error = err.Error()
		return item
	}
	rawBody, _ := json.Marshal(reqPayload)

	client := newPeerHTTPClient(peerRebindPushTimeout)
	var (
		saw404Addr    string
		lastRetryErr  string
		lastFailedErr string
		failedAddr    string
	)
	for _, remoteAddr := range p.Addrs {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, remoteAddr+"/api/peer/rebind", bytes.NewReader(rawBody))
		if err != nil {
			lastRetryErr = err.Error()
			continue
		}
		req.Header.Set("Authorization", "Bearer "+outTok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			lastRetryErr = err.Error()
			continue
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, peerMaxReqBytes))
		resp.Body.Close()

		var parsed PeerRebindResponse
		_ = json.Unmarshal(respBytes, &parsed)

		if resp.StatusCode == http.StatusOK && parsed.OK {
			item.Status = "updated"
			item.Unchanged = parsed.Unchanged
			item.ChosenAddr = parsed.ChosenAddr
			item.RemoteAddr = remoteAddr
			return item
		}
		// Old Collie remote without /api/peer/rebind: 404/405 MUST NOT trigger 401 degradation.
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			if saw404Addr == "" {
				saw404Addr = remoteAddr
			}
			continue
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			msg := strings.TrimSpace(parsed.Error)
			if msg == "" {
				msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
			}
			lastRetryErr = msg
			continue
		}
		// Hub mismatch on a stale candidate address: keep trying other addresses.
		if isRemoteHubMismatch(resp.Header, p.HubID) {
			lastRetryErr = "对端地址指向不同 Hub"
			continue
		}
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		if lastFailedErr == "" {
			lastFailedErr = msg
			failedAddr = remoteAddr
		}
	}

	if saw404Addr != "" && lastFailedErr == "" {
		item.Status = "unsupported_remote"
		item.RemoteAddr = saw404Addr
		item.Hint = formatManualAddrHint(targetAddrs)
		item.Error = "对方 Collie 版本暂不支持自动换址"
		return item
	}
	if lastFailedErr != "" {
		item.Status = "failed"
		item.RemoteAddr = failedAddr
		item.Error = lastFailedErr
		return item
	}
	item.Status = "queued_retry"
	item.Error = orStr(lastRetryErr, "对方当前离线或不可达")
	return item
}

func formatManualAddrHint(targetAddrs []string) string {
	addrStr := strings.Join(targetAddrs, " ")
	if addrStr == "" {
		addrStr = "<新地址>"
	}
	return fmt.Sprintf("请让对方在其 Collie 上执行：collie peer addr <对方列表中你的ID> %s", addrStr)
}

func canonicalizePeerAddrsBestEffort(raw []string, limit int) []string {
	selected := selectPeerAddrs(raw, limit)
	if len(selected) == 0 {
		return nil
	}
	out := make([]string, 0, len(selected))
	seen := make(map[string]bool, len(selected))
	for _, a := range selected {
		norm, err := validatePeerAddrURL(a)
		if err != nil || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

func isSelfOnlyAddrs(targetAddrs, selfAddrs []string) bool {
	if len(targetAddrs) == 0 || len(selfAddrs) == 0 {
		return false
	}
	selfSet := make(map[string]bool, len(selfAddrs))
	for _, a := range selfAddrs {
		if norm, err := validatePeerAddrURL(a); err == nil {
			selfSet[norm] = true
		}
	}
	if len(selfSet) == 0 {
		return false
	}
	for _, a := range targetAddrs {
		norm, err := validatePeerAddrURL(a)
		if err != nil || !selfSet[norm] {
			return false
		}
	}
	return true
}

func formatPeerMigrateDryRunSummary(sum PeerMigrateSummary, retry bool) string {
	prefix := "迁移预演（dry-run，未发送任何网络请求）"
	if retry {
		prefix = "重试迁移预演（dry-run，未发送任何网络请求）"
	}
	if sum.Total == 0 {
		if retry {
			return prefix + "：当前无待重试记录"
		}
		return prefix + "：当前没有可通知的好友"
	}
	var parts []string
	if sum.WouldPush > 0 {
		parts = append(parts, fmt.Sprintf("将直连推送 %d 位", sum.WouldPush))
	}
	if sum.WouldQueueOutbox > 0 {
		parts = append(parts, fmt.Sprintf("将写入拉取队列 %d 位", sum.WouldQueueOutbox))
	}
	if sum.Updated > 0 {
		parts = append(parts, fmt.Sprintf("已在线无需变更 %d 位", sum.Updated))
	}
	if sum.ManualRequired > 0 {
		parts = append(parts, fmt.Sprintf("需手动通知 %d 位", sum.ManualRequired))
	}
	if sum.SkippedPullClient > 0 {
		parts = append(parts, fmt.Sprintf("跳过主动拉取 %d 位", sum.SkippedPullClient))
	}
	if sum.Failed > 0 {
		parts = append(parts, fmt.Sprintf("条件缺失/预计失败 %d 位", sum.Failed))
	}
	if len(parts) == 0 {
		return prefix
	}
	return prefix + "：" + strings.Join(parts, "、")
}

func formatPeerMigrateTimelineSummary(sum PeerMigrateSummary, retry bool) string {
	prefix := "已向好狗友同步新地址"
	if retry {
		prefix = "已重试同步新地址给好狗友"
	}
	if sum.Total == 0 {
		if retry {
			return prefix + "：当前无待重试记录"
		}
		return prefix + "：当前没有可通知的好友"
	}
	var parts []string
	if sum.Updated > 0 {
		parts = append(parts, fmt.Sprintf("成功 %d 位", sum.Updated))
	}
	if sum.QueuedOutbox > 0 {
		parts = append(parts, fmt.Sprintf("已入拉取队列 %d 位", sum.QueuedOutbox))
	}
	if sum.QueuedRetry > 0 {
		parts = append(parts, fmt.Sprintf("离线待重试 %d 位", sum.QueuedRetry))
	}
	if sum.ManualRequired > 0 {
		parts = append(parts, fmt.Sprintf("需手动通知 %d 位", sum.ManualRequired))
	}
	if sum.UnsupportedRemote > 0 {
		parts = append(parts, fmt.Sprintf("旧版不支持 %d 位", sum.UnsupportedRemote))
	}
	if sum.SkippedPullClient > 0 {
		parts = append(parts, fmt.Sprintf("跳过主动拉取 %d 位", sum.SkippedPullClient))
	}
	if sum.Failed > 0 {
		parts = append(parts, fmt.Sprintf("失败 %d 位", sum.Failed))
	}
	if len(parts) == 0 {
		return prefix
	}
	return prefix + "：" + strings.Join(parts, "、")
}

// MigratePeers broadcasts this Hub's new address(es) to eligible peers:
//   - direct: 4-way concurrent POST /api/peer/rebind with offline pending queue
//   - pull_client: skipped (skipped_pull_client)
//   - pull_server: enqueues outbox event_type="rebind" when explicit target addr
//     points away from this Hub (old machine handoff), otherwise reports manual_required
//     with a ready-to-send command hint (or updated/unchanged if already polling here).
func (pm *PeerManager) MigratePeers(ctx context.Context, req PeerMigrateRequest, selfAddrs []string) (PeerMigrateResult, int, error) {
	if pm == nil || pm.db == nil {
		return PeerMigrateResult{}, http.StatusServiceUnavailable, errors.New("peer manager not ready")
	}
	var rawExplicit []string
	if a := strings.TrimSpace(req.Addr); a != "" {
		rawExplicit = append(rawExplicit, a)
	}
	for _, a := range req.Addrs {
		if s := strings.TrimSpace(a); s != "" {
			rawExplicit = append(rawExplicit, s)
		}
	}
	explicitAddrs := len(rawExplicit) > 0
	cleanSelf := canonicalizePeerAddrsBestEffort(selfAddrs, 4)

	var targetAddrs []string
	if explicitAddrs {
		v, err := validatePeerAddrs(rawExplicit)
		if err != nil {
			return PeerMigrateResult{}, http.StatusBadRequest, err
		}
		targetAddrs = v
	} else if !req.Retry {
		targetAddrs = cleanSelf
	}

	if len(targetAddrs) == 0 && !req.Retry {
		return PeerMigrateResult{}, http.StatusBadRequest, errors.New("当前 Hub 未检测到可用的可达地址，请使用 --addr 指定新地址")
	}
	if len(targetAddrs) > 0 && !pm.allowLoopbackInvite && !pm.allowLoopbackRebind && !hasNonLoopbackAddr(targetAddrs) {
		return PeerMigrateResult{}, http.StatusBadRequest, &peerCodedError{
			code: peerErrCodeLoopbackOnlyGenerate,
			msg:  "当前 Hub 只有本机回环地址，无法同步给跨机好友；请先配置可达的局域网/公网地址或通过 --addr 指定新地址",
		}
	}

	peers, err := pm.ListPeers()
	if err != nil {
		return PeerMigrateResult{}, http.StatusInternalServerError, err
	}

	nowUnix := pm.now().Unix()
	pm.mu.Lock()
	pm.prunePendingRebindsLocked(nowUnix)
	pendingSnap := make(map[string]peerRebindPendingEntry, len(pm.pendingRebindCache))
	for k, v := range pm.loadPendingRebindsLocked() {
		v.Addrs = append([]string(nil), v.Addrs...)
		pendingSnap[k] = v
	}
	pm.mu.Unlock()

	type targetPeer struct {
		peer  *Peer
		addrs []string
	}
	var targets []targetPeer
	for _, p := range peers {
		if p == nil || (p.Status != "active" && p.Status != "auth_failed") {
			continue
		}
		if req.Retry {
			ent, ok := pendingSnap[p.ID]
			if !ok {
				continue
			}
			var addrs []string
			if explicitAddrs {
				addrs = targetAddrs
			} else {
				addrs = canonicalizePeerAddrsBestEffort(ent.Addrs, peerMaxAddrs)
				if len(addrs) == 0 {
					addrs = cleanSelf
				}
			}
			if len(addrs) == 0 {
				continue
			}
			if !pm.allowLoopbackInvite && !pm.allowLoopbackRebind && !hasNonLoopbackAddr(addrs) {
				return PeerMigrateResult{}, http.StatusBadRequest, &peerCodedError{
					code: peerErrCodeLoopbackOnlyGenerate,
					msg:  "当前待重试记录只包含本机回环地址，无法同步给跨机好友；请通过 --addr 指定可达的局域网/公网地址",
				}
			}
			targets = append(targets, targetPeer{peer: p, addrs: addrs})
			continue
		}
		targets = append(targets, targetPeer{peer: p, addrs: targetAddrs})
	}

	results := make([]PeerMigrateItem, len(targets))
	sem := make(chan struct{}, peerRebindConcurrency)
	var wg sync.WaitGroup

	for idx, tp := range targets {
		p := tp.peer
		addrs := tp.addrs
		linkMode := normalizePeerLinkMode(p.LinkMode)
		switch linkMode {
		case peerLinkPullClient:
			results[idx] = PeerMigrateItem{
				PeerID:   p.ID,
				PeerName: p.Name,
				HubID:    p.HubID,
				LinkMode: peerLinkPullClient,
				Status:   "skipped_pull_client",
			}

		case peerLinkPullServer:
			if explicitAddrs && !isSelfOnlyAddrs(addrs, cleanSelf) {
				if req.DryRun {
					if _, keyErr := peerRebindHMACKeyFromInboundHash(p.InboundHash); keyErr != nil {
						results[idx] = PeerMigrateItem{
							PeerID:   p.ID,
							PeerName: p.Name,
							HubID:    p.HubID,
							LinkMode: peerLinkPullServer,
							Status:   "failed",
							Error:    keyErr.Error(),
						}
						continue
					}
					results[idx] = PeerMigrateItem{
						PeerID:   p.ID,
						PeerName: p.Name,
						HubID:    p.HubID,
						LinkMode: peerLinkPullServer,
						Status:   "would_queue_outbox",
						Hint:     "执行后将写入拉取队列，对方下次轮询自动切至新地址",
					}
					continue
				}
				rebindReq, signErr := pm.buildSignedRebindRequest(p, addrs)
				if signErr != nil {
					results[idx] = PeerMigrateItem{
						PeerID:   p.ID,
						PeerName: p.Name,
						HubID:    p.HubID,
						LinkMode: peerLinkPullServer,
						Status:   "failed",
						Error:    signErr.Error(),
					}
					continue
				}
				raw, _ := json.Marshal(rebindReq)
				if qErr := pm.enqueueOutboxRebind(p.ID, raw); qErr != nil {
					results[idx] = PeerMigrateItem{
						PeerID:   p.ID,
						PeerName: p.Name,
						HubID:    p.HubID,
						LinkMode: peerLinkPullServer,
						Status:   "failed",
						Error:    qErr.Error(),
					}
					continue
				}
				results[idx] = PeerMigrateItem{
					PeerID:   p.ID,
					PeerName: p.Name,
					HubID:    p.HubID,
					LinkMode: peerLinkPullServer,
					Status:   "queued_outbox",
					Hint:     "已写入拉取队列，对方下次轮询将验签并自动切至新地址",
				}
			} else if pm.isPullOnline(p.ID) {
				results[idx] = PeerMigrateItem{
					PeerID:    p.ID,
					PeerName:  p.Name,
					HubID:     p.HubID,
					LinkMode:  peerLinkPullServer,
					Status:    "updated",
					Unchanged: true,
				}
			} else {
				results[idx] = PeerMigrateItem{
					PeerID:   p.ID,
					PeerName: p.Name,
					HubID:    p.HubID,
					LinkMode: peerLinkPullServer,
					Status:   "manual_required",
					Hint:     formatManualAddrHint(addrs),
				}
			}

		default: // direct: 4-way concurrent fan-out
			if req.DryRun {
				item := PeerMigrateItem{
					PeerID:   p.ID,
					PeerName: p.Name,
					HubID:    p.HubID,
					LinkMode: peerLinkDirect,
				}
				outTok := ""
				if pm.secrets != nil {
					outTok = strings.TrimSpace(pm.secrets.GetKey("peer:"+p.ID, "outbound_token"))
				}
				switch {
				case outTok == "":
					item.Status = "failed"
					item.Error = "缺少出站令牌，请恢复包含 --include-secrets 的备份或重新配对"
				case len(p.Addrs) == 0:
					item.Status = "failed"
					item.Error = "该好友未记录可达地址"
				default:
					if _, keyErr := peerRebindHMACKeyFromInboundHash(p.InboundHash); keyErr != nil {
						item.Status = "failed"
						item.Error = keyErr.Error()
					} else {
						item.Status = "would_push"
						item.RemoteAddr = p.Addrs[0]
					}
				}
				results[idx] = item
				continue
			}
			wg.Add(1)
			go func(i int, peer *Peer, sendAddrs []string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				item := pm.pushRebindToDirectPeer(ctx, peer, sendAddrs)
				switch item.Status {
				case "updated", "unsupported_remote":
					pm.clearPendingRebind(peer.ID)
				case "queued_retry":
					pm.upsertPendingRebind(peer.ID, sendAddrs, item.Error)
				}
				results[i] = item
			}(idx, p, addrs)
		}
	}
	wg.Wait()

	sum := PeerMigrateSummary{Total: len(results)}
	for _, it := range results {
		switch it.Status {
		case "updated":
			sum.Updated++
		case "would_push":
			sum.WouldPush++
		case "would_queue_outbox":
			sum.WouldQueueOutbox++
		case "queued_retry":
			sum.QueuedRetry++
		case "queued_outbox":
			sum.QueuedOutbox++
		case "unsupported_remote":
			sum.UnsupportedRemote++
		case "skipped_pull_client":
			sum.SkippedPullClient++
		case "manual_required":
			sum.ManualRequired++
		default:
			sum.Failed++
		}
	}

	if !req.DryRun {
		if pm.sp != nil {
			tone := "done"
			if sum.Failed > 0 || sum.QueuedRetry > 0 || sum.ManualRequired > 0 || sum.UnsupportedRemote > 0 {
				tone = "info"
			}
			summaryText := formatPeerMigrateTimelineSummary(sum, req.Retry)
			pm.sp.mu.Lock()
			pm.sp.addEntryLocked("event", mainThread, summaryText, "peers:migrate", tone)
			pm.sp.mu.Unlock()
		}
		pm.notifyChanged()
	}

	outAddrs := targetAddrs
	if len(outAddrs) == 0 && len(results) > 0 {
		for _, tp := range targets {
			if len(tp.addrs) > 0 {
				outAddrs = tp.addrs
				break
			}
		}
	}

	return PeerMigrateResult{
		OK:                 true,
		Retry:              req.Retry,
		DryRun:             req.DryRun,
		Addrs:              outAddrs,
		Summary:            sum,
		PendingRebindCount: pm.PendingRebindCount(),
		Results:            results,
	}, http.StatusOK, nil
}

// superPeersMigrate serves Owner-only POST /api/super/peers/migrate.
// It is intentionally excluded from pairedDeviceAllowed.
func (s *Server) superPeersMigrate(w http.ResponseWriter, r *http.Request) {
	pm := s.sup.peerManager()
	if pm == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "peer manager not ready"})
		return
	}
	var req PeerMigrateRequest
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, code, err := pm.MigratePeers(ctx, req, s.peerAddrs(r))
	if err != nil {
		writePeerErrorJSON(w, code, err)
		return
	}
	writeJSON(w, code, res)
}

// ---------------------------------------------------------------- CLI `collie peer migrate`

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		*s = append(*s, trimmed)
	}
	return nil
}

type peerMigrateCLIOpts struct {
	Retry  bool
	DryRun bool
	Addrs  []string
	AsJSON bool
}

func parsePeerMigrateOpts(args []string, helpOut io.Writer) (peerMigrateCLIOpts, error) {
	const usage = "usage: collie peer migrate [--dry-run] [--retry] [--addr <new_url>] [--json]"
	errOut := helpOut
	if helpOut == nil {
		helpOut, errOut = os.Stdout, os.Stderr
	}
	fs := newCLIFlagSet("peer migrate", helpOut, errOut, usage+"\n\nBroadcast this Hub's new address(es) to paired pals.\n\n")
	dryRunFlag := fs.Bool("dry-run", false, "preview target addresses and affected pals without sending requests")
	retryFlag := fs.Bool("retry", false, "retry only offline direct pals queued in peer_rebind_pending_v1")
	jsonFlag := fs.Bool("json", false, "print raw JSON response")
	var addrFlags stringSliceFlag
	fs.Var(&addrFlags, "addr", "target Hub base URL to announce (repeatable; defaults to Hub's current addresses)")
	reordered := reorderKnownFlagsFirst(args,
		map[string]bool{"addr": true},
		map[string]bool{"dry-run": true, "retry": true, "json": true, "h": true, "help": true},
	)
	if err := fs.Parse(reordered); err != nil {
		return peerMigrateCLIOpts{}, err
	}
	if fs.NArg() > 0 {
		return peerMigrateCLIOpts{}, fmt.Errorf("unexpected arguments: %s\n%s", strings.Join(fs.Args(), " "), usage)
	}
	var addrs []string
	if len(addrFlags) > 0 {
		clean, err := validatePeerAddrs(addrFlags)
		if err != nil {
			return peerMigrateCLIOpts{}, err
		}
		addrs = clean
	}
	return peerMigrateCLIOpts{
		Retry:  *retryFlag,
		DryRun: *dryRunFlag,
		Addrs:  addrs,
		AsJSON: *jsonFlag,
	}, nil
}

func parsePeerMigrate(args []string, helpOut io.Writer) (retry bool, addrs []string, asJSON bool, err error) {
	opts, err := parsePeerMigrateOpts(args, helpOut)
	if err != nil {
		return false, nil, false, err
	}
	return opts.Retry, opts.Addrs, opts.AsJSON, nil
}

func formatPeerMigrateCLI(res PeerMigrateResult) string {
	var b strings.Builder
	if res.DryRun {
		fmt.Fprintf(&b, "%s\n", formatPeerMigrateDryRunSummary(res.Summary, res.Retry))
	} else {
		fmt.Fprintf(&b, "%s\n", formatPeerMigrateTimelineSummary(res.Summary, res.Retry))
	}
	if len(res.Addrs) > 0 {
		fmt.Fprintf(&b, "目标地址：%s\n", strings.Join(res.Addrs, ", "))
	}
	hasManualPullServer := false
	for _, it := range res.Results {
		name := orStr(it.PeerName, it.PeerID)
		line := fmt.Sprintf("  %-18s %-16s %-19s", name, it.PeerID, it.Status)
		if it.Unchanged {
			line += " (unchanged)"
		}
		if it.ChosenAddr != "" {
			line += " -> " + it.ChosenAddr
		} else if it.Status == "would_push" && it.RemoteAddr != "" {
			line += " -> " + it.RemoteAddr
		}
		if it.Error != "" {
			line += "  " + it.Error
		}
		b.WriteString(line + "\n")
		if it.Hint != "" && (it.Status == "manual_required" || it.Status == "unsupported_remote" || it.Status == "would_queue_outbox") {
			fmt.Fprintf(&b, "    提示：%s\n", it.Hint)
		}
		if it.Status == "manual_required" && it.LinkMode == peerLinkPullServer {
			hasManualPullServer = true
		}
	}
	if hasManualPullServer && len(res.Addrs) > 0 {
		fmt.Fprintf(&b, "提示：若旧 Hub 仍在运行，可在旧 Hub 上执行 `collie peer migrate --addr %s`，通过拉取队列自动迁移 NAT 好友。\n", res.Addrs[0])
	}
	if res.PendingRebindCount > 0 {
		fmt.Fprintf(&b, "尚有 %d 位好友待重试，可稍后运行 `collie peer migrate --retry`。\n", res.PendingRebindCount)
	}
	return b.String()
}

// consumePollRebindEvent applies a pull_server -> pull_client outbox rebind event.
func (pm *PeerManager) consumePollRebindEvent(ctx context.Context, cur *Peer, raw json.RawMessage) (ack bool, rebound bool, transient bool) {
	var req PeerRebindRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		log.Printf("peer pull %s: skip malformed rebind event: %v", cur.ID, err)
		return true, false, false
	}
	pCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, code, _ := pm.HandleRebind(pCtx, cur, req, true)
	switch {
	case code == http.StatusOK:
		return true, !resp.Unchanged && !resp.Duplicate, false
	case code == http.StatusBadRequest || code == http.StatusForbidden || code == http.StatusConflict || code == http.StatusUnauthorized:
		log.Printf("peer pull %s: skip deterministic rejected rebind event (HTTP %d: %s)", cur.ID, code, resp.Error)
		return true, false, false
	case code == http.StatusUnprocessableEntity && (resp.Code == "ssrf_blocked" || resp.Code == "missing_outbound_token"):
		log.Printf("peer pull %s: skip deterministic 422 rebind event (%s: %s)", cur.ID, resp.Code, resp.Error)
		return true, false, false
	default:
		// Transient 422 (rebind_probe_failed, e.g. new hub temporarily unreachable) / 429 / 5xx: keep unacked and retry.
		log.Printf("peer pull %s: deferring rebind event retry (HTTP %d %s: %s)", cur.ID, code, resp.Code, resp.Error)
		return false, false, true
	}
}
