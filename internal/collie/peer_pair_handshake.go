package collie

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ---------------------------------------------------------------- pairing (permanent card + approval-first handshake)

func (pm *PeerManager) pruneInvitesLocked(now time.Time) {
	for k, inv := range pm.invites {
		if !inv.inFlight && now.After(inv.expires.Add(time.Hour)) {
			delete(pm.invites, k)
		}
	}
}

func (pm *PeerManager) CreateInvite(mode string, addrs []string) (PeerInviteResult, error) {
	return pm.CreateInviteWithReset(mode, addrs, false)
}

func (pm *PeerManager) CreateInviteWithReset(mode string, addrs []string, reset bool) (PeerInviteResult, error) {
	var m string
	if strings.TrimSpace(mode) != "" {
		norm, ok := normalizePeerMode(mode)
		if !ok {
			return PeerInviteResult{}, fmt.Errorf("不支持的接待级别 %q（可选 notify | advise | propose）", mode)
		}
		m = norm
	}
	cleanAddrs := selectPeerAddrs(addrs, 4)
	if len(cleanAddrs) == 0 {
		return PeerInviteResult{}, fmt.Errorf("当前 Hub 无可用直连地址，请使用 -url 指定或检查网络接口")
	}
	if !pm.allowLoopbackInvite {
		// A card must never ship loopback-only targets: the recipient's dial
		// would land back on their own Hub ("can't add your own Collie").
		// Mixed cards may still contain a loopback entry; drop it and keep the
		// LAN/public addresses.
		reachable := make([]string, 0, len(cleanAddrs))
		var loopback []string
		for _, a := range cleanAddrs {
			if classifyPeerAddr(a) == peerAddrLoopback {
				loopback = append(loopback, a)
				continue
			}
			reachable = append(reachable, a)
		}
		if len(reachable) == 0 {
			return PeerInviteResult{}, &peerCodedError{
				code: peerErrCodeLoopbackOnlyGenerate,
				msg:  fmt.Sprintf("当前 Hub 只有回环地址（%s），无法生成可跨机使用的名片。请先配置可达的局域网或公网地址（例如启动时用 -url 指定，或让 Hub 监听局域网地址）后再试。", strings.Join(loopback, "、")),
			}
		}
		cleanAddrs = reachable
	}

	pm.mu.Lock()
	if reset || pm.cardSecret == "" {
		pm.cardSecret = newPeerInviteCodeSecret()
		// Invalidating the card also clears any legacy in-memory invites.
		pm.invites = map[string]*peerInviteRecord{}
	}
	if m != "" {
		pm.cardMode = m
	} else if pm.cardMode == "" {
		pm.cardMode = "advise"
	}
	code := pm.cardSecret
	curMode := pm.cardMode
	hubID := pm.hubID
	hubName := pm.hubName
	hubBio := pm.hubBio
	pm.mu.Unlock()

	if pm.db != nil {
		if reset {
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_card_secret',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, code); err != nil {
				return PeerInviteResult{}, fmt.Errorf("保存名片密钥失败：%w", err)
			}
		}
		if m != "" {
			if _, err := pm.db.Exec(`INSERT INTO kv(k,v) VALUES('peer_card_mode',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, curMode); err != nil {
				return PeerInviteResult{}, fmt.Errorf("保存默认接待方式失败：%w", err)
			}
		}
	}

	payload := PeerInvitePayload{
		V:       peerProtocolVer,
		Code:    code,
		HubID:   hubID,
		HubName: hubName,
		Bio:     hubBio,
		Addrs:   cleanAddrs,
	}
	encoded, err := encodePeerInvite(payload)
	if err != nil {
		return PeerInviteResult{}, err
	}
	return PeerInviteResult{
		InviteCode: encoded,
		JoinURL:    peerJoinURL(encoded),
		Code:       code,
		HubID:      hubID,
		HubName:    hubName,
		HubBio:     hubBio,
		Mode:       curMode,
		Addrs:      cleanAddrs,
		Permanent:  true,
	}, nil
}

// AcceptPair handles Side A's `POST /api/peer/pair/accept` when Side B submits
// a friend request using Side A's permanent business card (or a legacy invite).
// It NEVER activates inbound inbox permissions directly: the peer is recorded
// as `pending_incoming` until Side A explicitly clicks Approve.
func (pm *PeerManager) AcceptPair(ctx context.Context, req peerPairAcceptReq, selfAddrs []string) (*peerPairAcceptResp, int, error) {
	if !pm.allowPairAccept(pm.now()) {
		return nil, http.StatusTooManyRequests, fmt.Errorf("配对请求过于频繁，请稍后再试")
	}
	code := strings.TrimSpace(req.Code)
	remoteHubID := strings.TrimSpace(req.HubID)
	remoteName := strings.TrimSpace(req.HubName)
	remoteBio := normalizePeerBio(req.Bio)
	remoteAvatar := SanitizePeerAvatar(req.Avatar)
	remoteAddrs := selectPeerAddrs(req.Addrs, 6)
	outboundForA := strings.TrimSpace(req.OutboundTokenForA)

	if code == "" || remoteHubID == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("配对请求参数不完整或令牌格式无效")
	}
	if !req.AcceptPullFallback {
		if len(remoteAddrs) == 0 || !isValidPeerTokenFormat(outboundForA) {
			return nil, http.StatusBadRequest, fmt.Errorf("配对请求参数不完整或令牌格式无效")
		}
	} else if outboundForA != "" && !isValidPeerTokenFormat(outboundForA) {
		return nil, http.StatusBadRequest, fmt.Errorf("配对请求参数不完整或令牌格式无效")
	}
	if remoteName == "" {
		remoteName = "好友的 Collie"
	}
	if r := []rune(remoteName); len(r) > 40 {
		remoteName = string(r[:40])
	}

	selfHubID, selfHubName, _ := pm.Identity()
	selfHubBio := pm.HubBio()
	selfAvatar := pm.localAssistantAvatar()
	if remoteHubID == selfHubID {
		return nil, http.StatusBadRequest, errPeerSelfAdd
	}
	if pm.IsHubBlocked(remoteHubID) {
		return nil, http.StatusForbidden, fmt.Errorf("对方已将该 Hub 加入黑名单，拒绝配对")
	}

	// Validate against permanent cardSecret (reusable by multiple requesters until
	// manually reset), or fall back to any legacy one-time invite record.
	now := pm.now()
	pm.mu.Lock()
	pm.pruneInvitesLocked(now)
	inviteMode := pm.cardMode
	if inviteMode == "" {
		inviteMode = "advise"
	}
	matchedPermanent := pm.cardSecret != "" && len(code) == len(pm.cardSecret) &&
		subtle.ConstantTimeCompare([]byte(code), []byte(pm.cardSecret)) == 1
	if !matchedPermanent && pm.cardSecret != "" && len(code) == len(pm.cardSecret) {
		upper := strings.ToUpper(code)
		matchedPermanent = subtle.ConstantTimeCompare([]byte(upper), []byte(pm.cardSecret)) == 1
	}
	var legacyInv *peerInviteRecord
	if !matchedPermanent {
		inv, ok := pm.invites[code]
		if !ok {
			inv, ok = pm.invites[strings.ToUpper(code)]
		}
		if !ok {
			pm.mu.Unlock()
			return nil, http.StatusUnauthorized, fmt.Errorf("名片密钥无效或已重置，请让对方分享最新名片")
		}
		if !inv.usedAt.IsZero() {
			pm.mu.Unlock()
			return nil, http.StatusUnauthorized, fmt.Errorf("邀请码已被使用，请让对方分享最新名片")
		}
		if inv.inFlight {
			pm.mu.Unlock()
			return nil, http.StatusConflict, fmt.Errorf("邀请码正在处理中，请稍候")
		}
		if now.After(inv.expires) {
			pm.mu.Unlock()
			return nil, http.StatusUnauthorized, fmt.Errorf("邀请码已过期，请让对方分享最新名片")
		}
		inv.inFlight = true
		inviteMode = inv.mode
		legacyInv = inv
	}
	pm.mu.Unlock()

	committed := false
	if legacyInv != nil {
		defer func() {
			pm.mu.Lock()
			if cur, exists := pm.invites[code]; exists {
				cur.inFlight = false
				if committed {
					cur.usedAt = pm.now()
				}
			}
			pm.mu.Unlock()
		}()
	}

	existing, err := pm.GetPeerByHubID(remoteHubID)
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("读取好友记录失败：%w", err)
	}
	// Allow in-place re-pair / credential renewal when an already-paired hub_id
	// presents a valid business card secret (going through approval-first
	// pending_incoming to preserve security and avoid one-sided 409 deadlocks).
	if existing == nil && pm.countPendingIncoming() >= peerMaxPendingIncoming {
		return nil, http.StatusTooManyRequests, fmt.Errorf("待审批好友申请数量已达上限（%d 条），请先处理现有申请", peerMaxPendingIncoming)
	}

	// Reverse connectivity check: verify A can actually reach B's /api/peer/ping
	// using the token B just offered. If B has no reachable inbound address and
	// opted into pull fallback, transparently degrade to pull_server mode.
	linkMode := peerLinkDirect
	chosenBAddr := ""
	if len(remoteAddrs) > 0 && isValidPeerTokenFormat(outboundForA) {
		addr, probeErr := probeRemotePing(ctx, remoteAddrs, outboundForA, 2*time.Second)
		if probeErr == nil {
			chosenBAddr = addr
		} else if req.AcceptPullFallback {
			linkMode = peerLinkPullServer
		} else {
			return nil, http.StatusUnprocessableEntity, fmt.Errorf("双向连通性校验失败（对方无法被反向访问，请检查防火墙或端口可达性；已探测 %s）：%v", strings.Join(remoteAddrs, ", "), probeErr)
		}
	} else {
		linkMode = peerLinkPullServer
	}

	// Approval-first security boundary:
	// - pull_server: mint a single 256-bit token now so Side B can long-poll
	//   GET /api/peer/poll while pending_incoming (strictly blocked from /inbox,
	//   /card, /ping, and poll ACK until Side A clicks Approve).
	// - Modern direct v0.3.3+ requesters (RequestApproval=true): mint ZERO inbound
	//   credentials now; `tokForB` is minted and delivered via /pair/activate
	//   only after owner A explicitly clicks Approve.
	// - Legacy direct v0.3.0-v0.3.2 requesters (RequestApproval=false): still stored as
	//   `pending_incoming` (strictly 403-blocked on /inbox and /ping until A
	//   clicks Approve), with a gated token returned so older clients can complete
	//   once approved without forcing an immediate upgrade first.
	var (
		tokForB            string
		inboundHash        string
		orderedRemoteAddrs []string
	)
	if linkMode == peerLinkPullServer {
		tokForB = newPeerToken()
		inboundHash = hashToken(tokForB)
		orderedRemoteAddrs = []string{}
	} else {
		if !req.RequestApproval {
			tokForB = newPeerToken()
			inboundHash = hashToken(tokForB)
		}
		orderedRemoteAddrs = moveAddrFirst(remoteAddrs, chosenBAddr)
	}

	nowUnix := pm.now().Unix()
	remoteProtoVer := req.ProtocolVer
	if remoteProtoVer <= 0 {
		remoteProtoVer = 1
	}

	// Non-destructive staged renewal path: when this hub_id already exists on
	// our side (active / paused / auth_failed / revoked_by_peer / pending_outgoing),
	// NEVER overwrite the live peers row, secrets["peer:<id>"], peer_outbox, or
	// active pollWaiter before the owner explicitly clicks Approve. Stage the
	// request in peer_pending_repairs + secrets["peer-repair:<id>"] instead so
	// unapproved or spoofed requests cannot disrupt an online peer and RejectPeer
	// cleanly discards only the staged renewal without touching the live peer or
	// its Pal Circle memberships.
	if existing != nil && existing.Status != "pending_incoming" {
		prevRepair, _ := pm.getPendingRepair(existing.ID)
		alreadyPendingRepair := prevRepair != nil
		repairRec := &peerPendingRepair{
			PeerID:          existing.ID,
			HubID:           remoteHubID,
			RemoteName:      remoteName,
			RemoteBio:       remoteBio,
			RemoteAvatar:    remoteAvatar,
			Addrs:           orderedRemoteAddrs,
			LinkMode:        linkMode,
			InboundHash:     inboundHash,
			ProtocolVer:     remoteProtoVer,
			RequestApproval: req.RequestApproval,
			CreatedAt:       nowUnix,
		}
		if err := pm.savePendingRepair(repairRec); err != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("保存好友重配申请失败：%w", err)
		}
		pm.closePollWaiter(repairPollWaiterKey(existing.ID))
		if pm.secrets != nil {
			if linkMode == peerLinkPullServer {
				_ = pm.secrets.Delete("peer-repair:" + existing.ID)
			} else if err := pm.secrets.Update("peer-repair:"+existing.ID, map[string]string{"outbound_token": outboundForA}); err != nil {
				return nil, http.StatusInternalServerError, fmt.Errorf("保存重配握手令牌失败：%w", err)
			}
		}
		committed = true
		cleanSelfAddrs := selectPeerAddrs(selfAddrs, 4)
		if pm.sp != nil && !alreadyPendingRepair {
			fallbackBase := ""
			if len(cleanSelfAddrs) > 0 {
				fallbackBase = cleanSelfAddrs[0]
			}
			storedName := orStr(existing.Name, remoteName)
			pm.sp.notifyEventImmediate(
				mainThread,
				fmt.Sprintf("%s发来好狗友重配申请，点此审批", storedName),
				"peer-req:"+existing.ID,
				"blocked",
				fallbackBase,
			)
		}
		pm.notifyChanged()
		return &peerPairAcceptResp{
			OK:                true,
			Status:            "pending",
			HubID:             selfHubID,
			HubName:           selfHubName,
			Bio:               selfHubBio,
			Avatar:            selfAvatar,
			Addrs:             cleanSelfAddrs,
			ChosenAddr:        chosenBAddr,
			OutboundTokenForB: tokForB,
			LinkMode:          linkMode,
			ProtocolVer:       peerProtocolVer,
		}, http.StatusOK, nil
	}

	peerID := pm.uniquePeerID(remoteName, remoteHubID)
	createdAt := nowUnix
	alreadyPending := existing != nil && existing.Status == "pending_incoming"
	if existing != nil {
		peerID = existing.ID
		createdAt = existing.CreatedAt
		if inviteMode == "" {
			inviteMode = existing.Mode
		}
	}
	if inviteMode == "" {
		inviteMode = "advise"
	}

	// The requester's one-line bio seeds this pal's local note. A fresh bio
	// refreshes the seed on repeated requests; when the peer sends no bio
	// (older client or empty card), any note already stored on the pending row
	// is preserved. The owner can edit the note again on the approval card.
	seedNote := ""
	if existing != nil {
		seedNote = existing.Note
	}
	if remoteBio != "" {
		seedNote = remoteBio
	}
	seedNote = normalizePeerNote(seedNote)
	// A fresh avatar snapshot wins; an omitted/empty field (older requester or
	// default avatar) keeps the avatar already stored on a re-requested row.
	seedAvatar := remoteAvatar
	if seedAvatar == "" && existing != nil {
		seedAvatar = existing.Avatar
	}

	p := &Peer{
		ID:            peerID,
		HubID:         remoteHubID,
		Name:          remoteName,
		Note:          seedNote,
		Avatar:        seedAvatar,
		Addrs:         orderedRemoteAddrs,
		Mode:          inviteMode,
		Status:        "pending_incoming",
		LinkMode:      linkMode,
		InboundHash:   inboundHash,
		ProtocolVer:   remoteProtoVer,
		LastOKAt:      nowUnix,
		LastActiveAt:  nowUnix,
		LastError:     "",
		LastErrorAt:   0,
		RevokedReason: "",
		CreatedAt:     createdAt,
		UpdatedAt:     nowUnix,
	}
	if err := pm.savePeer(p); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("保存好友申请失败：%w", err)
	}
	pm.clearAuthFailState(peerID)
	if linkMode == peerLinkPullServer {
		if pm.secrets != nil {
			_ = pm.secrets.Delete("peer:" + peerID)
		}
		if pm.db != nil {
			_, _ = pm.db.Exec(`DELETE FROM peer_outbox WHERE peer_id = ?`, peerID)
		}
		pm.closePollWaiter(peerID)
	} else if pm.secrets != nil {
		if err := pm.secrets.Update("peer:"+peerID, map[string]string{"outbound_token": outboundForA}); err != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("保存握手令牌失败：%w", err)
		}
	}
	committed = true
	cleanSelfAddrs := selectPeerAddrs(selfAddrs, 4)
	if pm.sp != nil && !alreadyPending {
		fallbackBase := ""
		if len(cleanSelfAddrs) > 0 {
			fallbackBase = cleanSelfAddrs[0]
		}
		pm.sp.notifyEventImmediate(
			mainThread,
			// 只展示狗友昵称/机器名；探测到的裸 IPv6 地址不得进入事件正文，
			// 否则会原样透传到飞书审批卡片（见 sanitizeFeishuCardText 兜底）。
			fmt.Sprintf("%s发来好狗友申请，点此审批", remoteName),
			"peer-req:"+peerID,
			"blocked",
			fallbackBase,
		)
	}
	pm.notifyChanged()

	return &peerPairAcceptResp{
		OK:                true,
		Status:            "pending",
		HubID:             selfHubID,
		HubName:           selfHubName,
		Bio:               selfHubBio,
		Avatar:            selfAvatar,
		Addrs:             cleanSelfAddrs,
		ChosenAddr:        chosenBAddr,
		OutboundTokenForB: tokForB,
		LinkMode:          linkMode,
		ProtocolVer:       peerProtocolVer,
	}, http.StatusOK, nil
}

// PairWithInvite initiates the handshake from Side B after clicking a /join/#
// link, scanning a QR business card, or pasting an invite code.
func (pm *PeerManager) PairWithInvite(ctx context.Context, rawInvite, nameOverride, mode string, selfAddrs []string) (*PeerView, int, error) {
	now := pm.now()
	inv, err := decodePeerInvite(rawInvite, now)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	modeExplicit := strings.TrimSpace(mode) != ""
	m, ok := normalizePeerMode(mode)
	if !ok {
		return nil, http.StatusBadRequest, fmt.Errorf("不支持的接待级别 %q（可选 notify | advise | propose）", mode)
	}

	selfHubID, selfHubName, _ := pm.Identity()
	if inv.HubID == selfHubID {
		return nil, http.StatusBadRequest, errPeerSelfAdd
	}
	if pm.IsHubBlocked(inv.HubID) {
		return nil, http.StatusForbidden, fmt.Errorf("该边牧在黑名单中，请先解除拉黑再配对")
	}

	existing, err := pm.GetPeerByHubID(inv.HubID)
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("检查好友记录失败：%w", err)
	}
	if existing != nil && existing.Status == "pending_incoming" {
		return nil, http.StatusConflict, fmt.Errorf("%s 已向你发来好友申请，请直接在列表中点击「通过」", existing.Name)
	}

	cleanSelfAddrs := selectPeerAddrs(selfAddrs, 4)
	advertisedSelfAddrs := cleanSelfAddrs
	// When pairing with a remote hub while this node only has loopback addrs,
	// omit local addrs so the remote hub skips the futile 2s reverse probe and
	// falls back immediately.
	if hasNonLoopbackAddr(inv.Addrs) && !hasNonLoopbackAddr(cleanSelfAddrs) {
		advertisedSelfAddrs = nil
	}

	var tokBIn string
	if len(advertisedSelfAddrs) > 0 {
		// Mint B's inbound token and temporarily allow ONLY /api/peer/ping during reverse probe.
		tokBIn = newPeerToken()
		pm.registerPendingToken(tokBIn, inv.HubID)
		defer pm.unregisterPendingToken(tokBIn)
	}

	reqBody, _ := json.Marshal(peerPairAcceptReq{
		Code:               inv.Code,
		HubID:              selfHubID,
		HubName:            selfHubName,
		Bio:                pm.HubBio(),
		Avatar:             pm.localAssistantAvatar(),
		Addrs:              advertisedSelfAddrs,
		OutboundTokenForA:  tokBIn,
		ProtocolVer:        peerProtocolVer,
		RequestApproval:    true,
		AcceptPullFallback: true,
	})

	client := newPeerHTTPClient(8 * time.Second)
	var (
		chosenAAddr string
		acceptResp  peerPairAcceptResp
		lastDialErr error
		gatewayHit  bool
		// loopbackSelfHit records that a loopback candidate answered with this
		// machine's own hub_id. That proves the card's loopback address points
		// back at us rather than at a sibling Collie instance (which would
		// return its own distinct hub_id and be accepted normally).
		loopbackSelfHit bool
	)
	for _, addr := range inv.Addrs {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, addr+"/api/peer/pair/accept", bytes.NewReader(reqBody))
		if err != nil {
			lastDialErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, errPeerRedirectBlocked) {
				gatewayHit = true
			}
			lastDialErr = err
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, peerMaxReqBytes))
		resp.Body.Close()
		var parsed peerPairAcceptResp
		_ = json.Unmarshal(raw, &parsed)
		if resp.StatusCode == http.StatusOK && parsed.OK && !isRemoteHubMismatch(resp.Header, inv.HubID) {
			chosenAAddr = addr
			acceptResp = parsed
			break
		}
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = fmt.Sprintf("对端返回 HTTP %d", resp.StatusCode)
		}
		// A loopback card whose target hub differs from ours dialed this
		// very machine (possibly an old Collie card). Skip that candidate
		// and try the remaining addrs; same-machine multi-instance pairing
		// still works because a sibling instance answers with its own ID.
		isSelfAdd := parsed.Code == peerErrCodeSelfAdd || msg == errPeerSelfAdd.msg
		if isSelfAdd && inv.HubID != selfHubID && classifyPeerAddr(addr) == peerAddrLoopback {
			loopbackSelfHit = true
			lastDialErr = nil
			continue
		}
		retryable, gwAuth, detail := classifyPeerAcceptFailure(resp.StatusCode, resp.Header, raw, inv.HubID)
		if retryable {
			if gwAuth {
				gatewayHit = true
			}
			lastDialErr = errors.New(detail)
			continue
		}
		// Logical errors (invalid code, expired, blocked, reverse-probe failed) from
		// the genuine target Hub must not retry other addrs.
		// Never forward a remote peer's 401 verbatim to the local owner UI, which treats 401 as local session expiry.
		status := resp.StatusCode
		if status < 400 || status >= 600 || status == http.StatusUnauthorized {
			status = http.StatusBadGateway
		}
		if (status == http.StatusUnprocessableEntity || (status == http.StatusBadRequest && len(advertisedSelfAddrs) == 0)) && !strings.Contains(msg, "升级") {
			msg += "（如当前设备无法被对方直连，请确保对方已升级至最新版 Collie）"
		}
		return nil, status, fmt.Errorf("%s", msg)
	}
	if chosenAAddr == "" {
		if loopbackSelfHit && !hasNonLoopbackAddr(inv.Addrs) {
			return nil, http.StatusBadRequest, errPeerLoopbackCard
		}
		if gatewayHit {
			return nil, http.StatusBadGateway, newGatewayAuthFallbackError(inv.Addrs, lastDialErr)
		}
		return nil, http.StatusBadGateway, fmt.Errorf("无法连接到对端 Hub（已探测 %s）：%v", strings.Join(inv.Addrs, ", "), lastDialErr)
	}
	if acceptResp.HubID != "" && acceptResp.HubID != inv.HubID {
		return nil, http.StatusBadGateway, fmt.Errorf("对端 Hub 标识与名片不匹配")
	}

	isPending := strings.EqualFold(strings.TrimSpace(acceptResp.Status), "pending")
	localLinkMode := peerLinkDirect
	if normalizePeerLinkMode(acceptResp.LinkMode) == peerLinkPullServer {
		localLinkMode = peerLinkPullClient
	}
	if (localLinkMode == peerLinkPullClient || !isPending) && !isValidPeerTokenFormat(acceptResp.OutboundTokenForB) {
		return nil, http.StatusBadGateway, fmt.Errorf("对端返回的令牌格式异常")
	}

	isRepairExisting := existing != nil && existing.Status != "pending_outgoing"
	displayName := strings.TrimSpace(nameOverride)
	if displayName == "" && isRepairExisting && existing.Name != "" {
		displayName = existing.Name
	}
	if displayName == "" {
		displayName = strings.TrimSpace(acceptResp.HubName)
	}
	if displayName == "" {
		displayName = strings.TrimSpace(inv.HubName)
	}
	if displayName == "" {
		displayName = "好友的 Collie"
	}
	if r := []rune(displayName); len(r) > 40 {
		displayName = string(r[:40])
	}

	mergedAddrs := moveAddrFirst(selectPeerAddrs(append(inv.Addrs, acceptResp.Addrs...), 6), chosenAAddr)
	nowUnix := pm.now().Unix()
	peerID := pm.uniquePeerID(displayName, inv.HubID)
	createdAt := nowUnix
	finalMode := m
	autoApproveSend := false
	if existing != nil {
		peerID = existing.ID
		createdAt = existing.CreatedAt
		autoApproveSend = existing.AutoApproveSend
		if !modeExplicit && existing.Mode != "" {
			finalMode = existing.Mode
		}
	}

	peerStatus := "active"
	if isPending {
		peerStatus = "pending_outgoing"
	}

	remoteProtoVer := acceptResp.ProtocolVer
	if remoteProtoVer <= 0 {
		remoteProtoVer = 1
	}

	// Preserve existing local note on in-place re-pair; otherwise seed from
	// Side A's live card bio or invite payload bio.
	seedNote := ""
	if existing != nil {
		seedNote = existing.Note
	}
	if !isRepairExisting || seedNote == "" {
		if b := normalizePeerBio(acceptResp.Bio); b != "" {
			seedNote = b
		} else if b := normalizePeerBio(inv.Bio); b != "" {
			seedNote = b
		}
	}
	seedNote = normalizePeerNote(seedNote)
	// Side A's avatar arrives in the accept response (live card); older
	// accept responses omit it -> keep any avatar already on a re-paired row.
	seedAvatar := SanitizePeerAvatar(acceptResp.Avatar)
	if seedAvatar == "" && existing != nil {
		seedAvatar = existing.Avatar
	}

	inboundHash := ""
	if localLinkMode == peerLinkDirect && tokBIn != "" {
		inboundHash = hashToken(tokBIn)
	}

	p := &Peer{
		ID:              peerID,
		HubID:           inv.HubID,
		Name:            displayName,
		Note:            seedNote,
		Avatar:          seedAvatar,
		Addrs:           mergedAddrs,
		Mode:            finalMode,
		Status:          peerStatus,
		LinkMode:        localLinkMode,
		AutoApproveSend: autoApproveSend,
		InboundHash:     inboundHash,
		ProtocolVer:     remoteProtoVer,
		LastOKAt:        nowUnix,
		LastActiveAt:    nowUnix,
		LastError:       "",
		LastErrorAt:     0,
		RevokedReason:   "",
		CreatedAt:       createdAt,
		UpdatedAt:       nowUnix,
	}
	if err := pm.savePeer(p); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("保存好友记录失败：%w", err)
	}
	pm.clearAuthFailState(peerID)
	if pm.secrets != nil {
		if localLinkMode == peerLinkPullClient || !isPending {
			if err := pm.secrets.Update("peer:"+peerID, map[string]string{"outbound_token": acceptResp.OutboundTokenForB}); err != nil {
				return nil, http.StatusInternalServerError, fmt.Errorf("保存出站令牌失败：%w", err)
			}
		} else {
			// Direct approval-first flow: do not retain any outbound token until Side A explicitly approves.
			_ = pm.secrets.Delete("peer:" + peerID)
		}
	}
	if localLinkMode == peerLinkPullClient {
		pm.restartPoller(peerID)
	} else if existing != nil && normalizePeerLinkMode(existing.LinkMode) == peerLinkPullClient {
		pm.reconcilePollers()
	}
	pm.notifyChanged()
	v := peerToView(p, 0)
	pm.enrichPeerView(&v, p, 0)
	return &v, http.StatusOK, nil
}
