package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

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
