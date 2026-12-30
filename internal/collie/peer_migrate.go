package collie

import (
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
	"net"
	"net/http"
	"net/url"
	"regexp"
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
