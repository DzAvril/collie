package collie

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// degradePeerPayloadForV1 downgrades v2-only kinds ("assist", "fyi") and
// optional Pal Circle broadcast metadata so an older v1 Hub receives a clean,
// readable 1v1 message transparently.
func degradePeerPayloadForV1(env PeerInboxPayload) (PeerInboxPayload, bool) {
	out := env
	changed := false
	if out.Broadcast != nil {
		cname := strings.TrimSpace(out.Broadcast.CircleName)
		out.Broadcast = nil
		changed = true
		if cname != "" {
			prefix := "[" + cname + "]"
			sub := strings.TrimSpace(out.Subject)
			if !strings.HasPrefix(sub, prefix) {
				if sub == "" {
					sub = prefix
				} else {
					sub = prefix + " " + sub
				}
				if r := []rune(sub); len(r) > 200 {
					sub = string(r[:200])
				}
				out.Subject = sub
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(out.Kind)) {
	case "assist":
		out.Kind = "handoff"
		return out, true
	case "fyi":
		out.Kind = "ask"
		sub := strings.TrimSpace(out.Subject)
		upper := strings.ToUpper(sub)
		if !strings.HasPrefix(sub, "[知会]") && !strings.HasPrefix(upper, "[FYI]") {
			if sub == "" {
				sub = "[知会]"
			} else {
				sub = "[知会] " + sub
			}
		}
		if r := []rune(sub); len(r) > 200 {
			sub = string(r[:200])
		}
		out.Subject = sub
		return out, true
	default:
		return out, changed
	}
}

func sanitizePeerURL(raw string) (string, bool) {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	if s == "" || len(s) > 256 {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	host := u.Hostname()
	if host == "" || strings.Contains(host, "%") {
		return "", false
	}
	if strings.HasPrefix(u.Host, "[") {
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() != nil || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "", false
		}
		canonHost := "[" + ip.String() + "]"
		if port := u.Port(); port != "" {
			canonHost = net.JoinHostPort(ip.String(), port)
		}
		return u.Scheme + "://" + canonHost, true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() == nil || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "", false
		}
	}
	return u.Scheme + "://" + u.Host, true
}

const peerMaxAddrs = 6

func sanitizePeerAddrs(raw []string, limit int) []string {
	if limit <= 0 {
		limit = peerMaxAddrs
	}
	var out []string
	seen := map[string]bool{}
	for _, a := range raw {
		norm, ok := sanitizePeerURL(a)
		if !ok || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// validatePeerAddrURL strictly validates and canonicalizes one owner-supplied
// peer base URL (http(s)://host[:port], with no path, query, fragment, or
// userinfo, and a valid TCP port when specified).
func validatePeerAddrURL(raw string) (string, error) {
	norm, ok := sanitizePeerURL(raw)
	if !ok {
		return "", fmt.Errorf("无效的对端地址 %q（需为 http(s)://host[:port]，不含路径、参数、凭据或链路本地地址）", raw)
	}
	u, err := url.Parse(norm)
	if err != nil || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("无效的对端地址 %q（端口格式无效）", raw)
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("无效的对端地址 %q（端口需在 1–65535 之间）", raw)
		}
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		if port != "" {
			return u.Scheme + "://" + net.JoinHostPort(ip.String(), port), nil
		}
		return u.Scheme + "://[" + ip.String() + "]", nil
	}
	if port != "" {
		return u.Scheme + "://" + net.JoinHostPort(host, port), nil
	}
	return u.Scheme + "://" + host, nil
}

// validatePeerAddrs validates, canonicalizes, and deduplicates an explicit
// owner-supplied peer address list while preserving caller order (1..peerMaxAddrs).
func validatePeerAddrs(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("至少需要提供一个有效地址（格式 http(s)://host[:port]）")
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		norm, err := validatePeerAddrURL(item)
		if err != nil {
			return nil, err
		}
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
		if len(out) > peerMaxAddrs {
			return nil, fmt.Errorf("对端地址最多 %d 个（当前去重后超过上限）", peerMaxAddrs)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("至少需要提供一个有效地址（格式 http(s)://host[:port]）")
	}
	return out, nil
}

type peerAddrClass int

const (
	peerAddrPrimary  peerAddrClass = iota // non-loopback hostname or IPv4
	peerAddrIPv6                          // non-loopback routable IPv6 (global unicast or ULA)
	peerAddrLoopback                      // localhost, 127.0.0.0/8, or ::1
)

func classifyPeerAddr(raw string) peerAddrClass {
	u, err := url.Parse(raw)
	if err != nil {
		return peerAddrPrimary
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" {
		return peerAddrLoopback
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return peerAddrPrimary
	}
	if ip.IsLoopback() {
		return peerAddrLoopback
	}
	if ip.To4() == nil {
		return peerAddrIPv6
	}
	return peerAddrPrimary
}

// selectPeerAddrs sanitizes, deduplicates, and caps candidate peer URLs to
// limit while preserving dual-stack diversity: when both non-IPv6
// (hostname/IPv4) and routable IPv6 addresses exist, neither family is starved
// out by excess entries of the other family.
func selectPeerAddrs(raw []string, limit int) []string {
	if limit <= 0 {
		limit = 4
	}
	clean := sanitizePeerAddrs(raw, 16)
	if len(clean) <= limit || limit < 2 {
		if len(clean) > limit {
			return clean[:limit]
		}
		return clean
	}
	out := append([]string(nil), clean[:limit]...)
	hasPrimary, hasV6 := false, false
	for _, a := range out {
		switch classifyPeerAddr(a) {
		case peerAddrPrimary:
			hasPrimary = true
		case peerAddrIPv6:
			hasV6 = true
		}
	}
	if !hasV6 {
		for _, a := range clean[limit:] {
			if classifyPeerAddr(a) == peerAddrIPv6 {
				out[limit-1] = a
				break
			}
		}
	} else if !hasPrimary {
		for _, a := range clean[limit:] {
			if classifyPeerAddr(a) == peerAddrPrimary {
				out[limit-1] = a
				break
			}
		}
	}
	return out
}

func newPeerHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	// Peer Hub links are direct LAN / Tailscale / loopback connections and must
	// never be hijacked by outbound HTTP_PROXY environment variables.
	tr.Proxy = nil
	// Cap TCP dial time per candidate so a blackholed/firewalled IPv4 fails
	// over promptly to IPv6 while preserving the full timeout for the HTTP
	// response once connected (e.g. /pair/accept reverse probing).
	dialTimeout := 2500 * time.Millisecond
	if timeout < dialTimeout {
		dialTimeout = timeout
	}
	tr.DialContext = (&net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}).DialContext
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errPeerRedirectBlocked
		},
	}
}

// Identity returns this hub's stable hub_id, display name, and global inbox switch.
func (pm *PeerManager) Identity() (hubID, hubName string, enabled bool) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.hubID, pm.hubName, pm.enabled
}

// NameAuto reports whether the current card nickname is still the
// auto-generated seed and has never been explicitly confirmed by the user.
// The owner UI uses it to show the lightweight first-run rename guidance.
func (pm *PeerManager) NameAuto() bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return !pm.hubNameConfirmed
}

// HubBio returns this hub's optional one-line business-card intro.
func (pm *PeerManager) HubBio() string {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.hubBio
}

// DefaultMode returns the persisted default inbound handling mode for this hub's business card.
func (pm *PeerManager) DefaultMode() string {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.cardMode == "" {
		return "advise"
	}
	return pm.cardMode
}

// UpdateSettings updates the global inbox enabled flag and/or hub display name.
func (pm *PeerManager) UpdateSettings(enabled *bool, hubName *string) (string, bool, error) {
	name, _, curEnabled, _, err := pm.UpdateSettingsFull(enabled, hubName, nil, nil)
	return name, curEnabled, err
}

// UpdateSettingsFull updates the global inbox enabled flag, hub display name,
// default inbound handling mode (cardMode), and/or the optional one-line bio.
// A nil bio leaves the stored bio untouched; a non-nil bio (including "")
// replaces it, so an explicit empty string clears the intro.
func (pm *PeerManager) UpdateSettingsFull(enabled *bool, hubName *string, defaultMode *string, bio *string) (string, string, bool, string, error) {
	var normMode string
	if defaultMode != nil {
		raw := strings.TrimSpace(*defaultMode)
		if raw == "" {
			return "", "", false, "", fmt.Errorf("不支持的接待级别 %q（可选 notify | advise | propose）", *defaultMode)
		}
		m, ok := normalizePeerMode(raw)
		if !ok {
			return "", "", false, "", fmt.Errorf("不支持的接待级别 %q（可选 notify | advise | propose）", *defaultMode)
		}
		normMode = m
	}

	var normBio string
	if bio != nil {
		normBio = normalizePeerBio(*bio)
	}

	pm.mu.Lock()
	if enabled != nil {
		pm.enabled = *enabled
		pm.invalidateSummaryCacheLocked()
	}
	if hubName != nil {
		n := strings.TrimSpace(*hubName)
		if r := []rune(n); len(r) > peerHubNameMaxRunes {
			n = string(r[:peerHubNameMaxRunes])
		}
		if n != "" {
			pm.hubName = n
			// Any explicit name save — including re-confirming the prefilled
			// auto seed via the first-run guidance — marks the name confirmed.
			pm.hubNameConfirmed = true
		}
	}
	if normMode != "" {
		pm.cardMode = normMode
	}
	if bio != nil {
		pm.hubBio = normBio
	}
	if pm.cardMode == "" {
		pm.cardMode = "advise"
	}
	curName := pm.hubName
	curBio := pm.hubBio
	curEnabled := pm.enabled
	curMode := pm.cardMode
	pm.mu.Unlock()

	if pm.db != nil {
		if enabled != nil {
			v := "0"
			if curEnabled {
				v = "1"
			}
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_enabled',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, v); err != nil {
				return curName, curBio, curEnabled, curMode, err
			}
		}
		if hubName != nil && strings.TrimSpace(*hubName) != "" {
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_hub_name',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, curName); err != nil {
				return curName, curBio, curEnabled, curMode, err
			}
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_hub_name_confirmed','1') ON CONFLICT(k) DO UPDATE SET v='1'`); err != nil {
				return curName, curBio, curEnabled, curMode, err
			}
		}
		if normMode != "" {
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_card_mode',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, curMode); err != nil {
				return curName, curBio, curEnabled, curMode, err
			}
		}
		if bio != nil {
			// Always upsert, including the empty string, so a cleared bio persists.
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_hub_bio',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, curBio); err != nil {
				return curName, curBio, curEnabled, curMode, err
			}
		}
	}
	if enabled != nil {
		pm.reconcilePollers()
	}
	pm.notifyChanged()
	return curName, curBio, curEnabled, curMode, nil
}

func (pm *PeerManager) summaryCacheTTL() time.Duration {
	if pm != nil && pm.summaryTTL > 0 {
		return pm.summaryTTL
	}
	return peerSummaryCacheTTL
}

func (pm *PeerManager) invalidateSummaryCacheLocked() {
	pm.summaryCached = false
	pm.summaryGen++
}

func (pm *PeerManager) invalidateSummaryCache() {
	if pm == nil {
		return
	}
	pm.mu.Lock()
	pm.invalidateSummaryCacheLocked()
	pm.mu.Unlock()
}

func (pm *PeerManager) notifyChanged() {
	if pm == nil {
		return
	}
	pm.invalidateSummaryCache()
	if pm.sp != nil {
		pm.sp.mu.Lock()
		pm.sp.changedLocked()
		pm.sp.mu.Unlock()
	}
}

// ---------------------------------------------------------------- invite encoding

func compactPeerAddrsForV2(addrs []string) []string {
	clean := sanitizePeerAddrs(addrs, 16)
	if len(clean) == 0 {
		return nil
	}
	var nonLoop, loopback []string
	var primaryCount, ipv6Count int
	for _, a := range clean {
		switch classifyPeerAddr(a) {
		case peerAddrLoopback:
			loopback = append(loopback, a)
		case peerAddrIPv6:
			nonLoop = append(nonLoop, a)
			ipv6Count++
		default:
			nonLoop = append(nonLoop, a)
			primaryCount++
		}
	}

	var chosen []string
	if len(nonLoop) > 0 {
		// Preserve caller order (e.g. explicit -url first) while keeping QR
		// payloads compact and dual-stack reachable:
		//   - Dual-stack (both primary and routable IPv6 present): keep up to 2
		//     primary + at least 1 routable IPv6 (cap 3 total).
		//   - Single-stack (only primary or only IPv6): keep up to 2 addresses.
		if primaryCount > 0 && ipv6Count > 0 {
			chosen = make([]string, 0, 3)
			usedPrimary, usedV6 := 0, 0
			maxV6 := 1
			if primaryCount == 1 {
				maxV6 = 2
			}
			for _, a := range nonLoop {
				if len(chosen) >= 3 {
					break
				}
				if classifyPeerAddr(a) == peerAddrIPv6 {
					if usedPrimary == 0 && len(chosen) >= 2 {
						continue
					}
					if usedV6 >= maxV6 {
						continue
					}
					chosen = append(chosen, a)
					usedV6++
				} else {
					if usedPrimary >= 2 {
						continue
					}
					chosen = append(chosen, a)
					usedPrimary++
				}
			}
		} else if len(nonLoop) > 2 {
			chosen = nonLoop[:2]
		} else {
			chosen = nonLoop
		}
	} else if len(loopback) > 2 {
		chosen = loopback[:2]
	} else {
		chosen = loopback
	}

	out := make([]string, 0, len(chosen))
	for _, a := range chosen {
		if strings.HasPrefix(a, "http://") {
			out = append(out, strings.TrimPrefix(a, "http://"))
		} else {
			out = append(out, a)
		}
	}
	return out
}

func expandPeerAddrsFromV2(raw []string) []string {
	expanded := make([]string, 0, len(raw))
	for _, a := range raw {
		s := strings.TrimSpace(a)
		if s == "" {
			continue
		}
		if !strings.Contains(s, "://") {
			if ip := net.ParseIP(s); ip != nil && ip.To4() == nil {
				s = "http://[" + s + "]"
			} else {
				s = "http://" + s
			}
		}
		expanded = append(expanded, s)
	}
	return selectPeerAddrs(expanded, 6)
}

func peerJoinURL(inviteCode string) string {
	s := strings.TrimSpace(inviteCode)
	if strings.HasPrefix(s, peerInvitePrefixV2) {
		payload := strings.TrimRight(strings.TrimSpace(strings.TrimPrefix(s, peerInvitePrefixV2)), "=")
		if payload == "" {
			return ""
		}
		return peerJoinBaseURL + "2." + payload
	}
	if strings.HasPrefix(s, peerInvitePrefix) {
		payload := strings.TrimRight(strings.TrimSpace(strings.TrimPrefix(s, peerInvitePrefix)), "=")
		if payload == "" {
			return ""
		}
		return peerJoinBaseURL + payload
	}
	return ""
}

func normalizePeerInviteToken(frag string) string {
	s := strings.TrimSpace(frag)
	if s == "" {
		return ""
	}
	if dec, err := url.QueryUnescape(s); err == nil && dec != "" {
		s = strings.TrimSpace(dec)
	}
	s = strings.TrimLeft(s, "#/")
	s = strings.TrimRight(s, ".,;!?)\"'】》」")
	if m := peerDirectInviteRe.FindStringSubmatch(s); len(m) == 3 {
		if m[1] == "v2" {
			return peerInvitePrefixV2 + m[2]
		}
		return peerInvitePrefix + m[2]
	}
	if m := peerV2FragRe.FindStringSubmatch(s); len(m) == 2 {
		return peerInvitePrefixV2 + m[1]
	}
	if peerRawB64Re.MatchString(s) {
		return peerInvitePrefix + s
	}
	return ""
}

// extractPeerInvite normalizes collie-peer://v2/..., collie-peer://v1/...,
// /join/#2.<v2b64>, /join/#<v1b64>, web+collie://join/..., ?peer_invite=...,
// or multi-line share text into canonical collie-peer://v2/<b64> or collie-peer://v1/<b64>.
func extractPeerInvite(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// 1. ?peer_invite=... (including URL-encoded web+collie://join/... from PWA protocol_handlers)
	if m := peerQueryInviteRe.FindStringSubmatch(s); len(m) == 2 {
		val := strings.TrimSpace(m[1])
		if dec, err := url.QueryUnescape(val); err == nil && dec != "" {
			val = strings.TrimSpace(dec)
		}
		if val != "" && val != s {
			if norm := extractPeerInvite(val); strings.HasPrefix(norm, peerInvitePrefixV2) || strings.HasPrefix(norm, peerInvitePrefix) {
				return norm
			}
		}
	}
	// 2. web+collie://join/<payload> or web+collie://<payload>
	if m := peerWebProtoInviteRe.FindStringSubmatch(s); len(m) == 2 {
		if norm := normalizePeerInviteToken(m[1]); norm != "" {
			return norm
		}
	}
	// 3. Direct collie-peer://v2/<b64> or collie-peer://v1/<b64>
	if m := peerDirectInviteRe.FindStringSubmatch(s); len(m) == 3 {
		if m[1] == "v2" {
			return peerInvitePrefixV2 + m[2]
		}
		return peerInvitePrefix + m[2]
	}
	// 4. /join/#2.<v2b64>, /join/#<v1b64>, /join/#collie-peer://v[12]/<b64>
	if m := peerJoinHashRe.FindStringSubmatch(s); len(m) == 2 {
		if norm := normalizePeerInviteToken(m[1]); norm != "" {
			return norm
		}
	}
	// 5. Bare 2.<v2b64> fragment
	if m := peerV2FragRe.FindStringSubmatch(s); len(m) == 2 {
		return peerInvitePrefixV2 + m[1]
	}
	return s
}

// encodePeerInviteV1 encodes the legacy v1 format (kept for compatibility testing).
func encodePeerInviteV1(p PeerInvitePayload) (string, error) {
	p.V = peerProtocolVer
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return peerInvitePrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// encodePeerInvite defaults to compact v2 encoding (collie-peer://v2/<b64url>).
func encodePeerInvite(p PeerInvitePayload) (string, error) {
	kind := strings.TrimSpace(p.Kind)
	if kind == "card" {
		kind = ""
	}
	compact := peerInviteCompactV2{
		H: strings.TrimSpace(p.HubID),
		N: strings.TrimSpace(p.HubName),
		B: normalizePeerBio(p.Bio),
		A: compactPeerAddrsForV2(p.Addrs),
		T: strings.TrimSpace(p.Code),
		K: kind,
		E: p.Exp,
	}
	b, err := json.Marshal(compact)
	if err != nil {
		return "", err
	}
	return peerInvitePrefixV2 + base64.RawURLEncoding.EncodeToString(b), nil
}

func decodePeerInvite(raw string, now time.Time) (*PeerInvitePayload, error) {
	s := extractPeerInvite(raw)
	isV2 := strings.HasPrefix(s, peerInvitePrefixV2)
	isV1 := !isV2 && strings.HasPrefix(s, peerInvitePrefix)
	if !isV2 && !isV1 {
		return nil, fmt.Errorf("邀请码格式无效，应以 %s 或 %s 开头或为有效的 /join/# 名片链接", peerInvitePrefixV2, peerInvitePrefix)
	}
	prefix := peerInvitePrefix
	if isV2 {
		prefix = peerInvitePrefixV2
	}
	encoded := strings.TrimSpace(strings.TrimPrefix(s, prefix))
	if encoded == "" || len(encoded) > 4096 {
		return nil, fmt.Errorf("邀请码内容长度异常")
	}
	b, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		// Tolerate padded base64url if copied through a tool that re-encoded it.
		b, err = base64.URLEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("邀请码解码失败，请检查是否复制完整")
		}
	}
	var p PeerInvitePayload
	if isV2 {
		var c peerInviteCompactV2
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("邀请码数据损坏")
		}
		kind := strings.TrimSpace(c.K)
		if kind == "" {
			kind = "card"
		}
		p = PeerInvitePayload{
			V:       2,
			Code:    strings.TrimSpace(c.T),
			HubID:   strings.TrimSpace(c.H),
			HubName: strings.TrimSpace(c.N),
			Bio:     strings.TrimSpace(c.B),
			Addrs:   expandPeerAddrsFromV2(c.A),
			Kind:    kind,
			Exp:     c.E,
		}
	} else {
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("邀请码数据损坏")
		}
		if p.V != peerProtocolVer {
			return nil, fmt.Errorf("不支持的邀请码版本 v%d", p.V)
		}
		p.Code = strings.TrimSpace(p.Code)
		p.HubID = strings.TrimSpace(p.HubID)
		p.HubName = strings.TrimSpace(p.HubName)
		p.Addrs = selectPeerAddrs(p.Addrs, 6)
		if p.Kind == "" {
			p.Kind = "card"
		}
	}
	// Bio is optional and absent in invites from older peers; normalize the
	// decoded value so downstream seeding always gets a bounded one-liner.
	p.Bio = normalizePeerBio(p.Bio)
	if p.Code == "" || p.HubID == "" || len(p.Addrs) == 0 {
		return nil, fmt.Errorf("邀请码缺少必要字段（code / hub_id / addrs）")
	}
	if p.Exp > 0 && now.Unix() > p.Exp {
		return nil, fmt.Errorf("该旧版邀请码已过期，请让对方分享新版长期有效 Collie 名片")
	}
	return &p, nil
}
