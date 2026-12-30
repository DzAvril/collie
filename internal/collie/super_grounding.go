package collie

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func cloneEntryGrounding(g *EntryGrounding) *EntryGrounding {
	if g == nil {
		return nil
	}
	cp := *g
	cp.Evidence = slices.Clone(g.Evidence)
	return &cp
}

type routerTurnScan struct {
	HasTranscript     bool
	HasLiveCheck      bool
	HasMemory         bool
	HasDispatch       bool
	HasAdmin          bool
	HasUserAttachment bool
}

type routerReplyGrounding struct {
	askedAt       time.Time
	pane, session string
	scan          routerTurnScan
}

// scanRouterTurnGrounding uses its own in-flight slot prefix so a slow
// grounding scan cannot starve or blank the next router delivery baseline.
// A missing or late transcript leaves the reply unlabelled.
func (sp *Super) scanRouterTurnGrounding(ctx context.Context) *routerReplyGrounding {
	sp.mu.Lock()
	res := routerReplyGrounding{askedAt: sp.routerAskedAt, pane: sp.routerTurnPane, session: sp.routerTurnSession}
	srv := sp.s
	if srv == nil || res.askedAt.IsZero() || (res.pane == "" && res.session == "") {
		sp.mu.Unlock()
		return nil
	}
	kind, dir := sp.effectiveRouterSettingsLocked().RouterKind, sp.routerDir()
	before, triggers := sp.routerTurnPreUserCnt, slices.Clone(sp.routerTurnTriggers)
	sp.mu.Unlock()

	key := "grounding:router:" + firstNonEmpty(res.pane, res.session)
	if ctx.Err() != nil || !sp.tryStartBaselineRead(key) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	result := make(chan routerTurnScan, 1)
	go func() {
		finished := false
		defer func() {
			if !finished {
				sp.finishBaselineRead(key)
			}
		}()
		msgs, count, ok := sp.loadRouterTranscript(srv, kind, res.session, res.pane, dir)
		var scan routerTurnScan
		if ok {
			scan = scanTranscriptGrounding(msgs, count, before, triggers, dir)
		}
		finished = true
		sp.finishBaselineRead(key)
		result <- scan
	}()
	select {
	case res.scan = <-result:
		if res.scan.HasTranscript {
			return &res
		}
	case <-ctx.Done():
	}
	return nil
}

// resolveReplyGroundingLocked combines Hub-native worker report attribution
// with the lock-free Router transcript scan, suppressing false-positive
// "no_check" warnings on casual chat, system replies, attachments, dispatch
// receipts, and relayed worker reports.
func (sp *Super) resolveReplyGroundingLocked(e *Entry, thread, effReID, explicitWorker, resolvedWorker, topic string, scan *routerReplyGrounding) *EntryGrounding {
	if sp == nil || e == nil || isSystemGroundingExempt(e) {
		return nil
	}
	if workers := sp.resolveWorkerGroundingSourcesLocked(e, thread, effReID, explicitWorker, resolvedWorker, topic); len(workers) > 0 {
		primary := workers[0]
		return &EntryGrounding{
			Mode:   GroundingModeFromTask,
			Label:  sp.readableWorkerLabelLocked(primary),
			Worker: primary,
		}
	}
	if scan == nil || scan.askedAt != sp.routerAskedAt || scan.pane != sp.routerTurnPane || scan.session != sp.routerTurnSession {
		return nil
	}
	if !scan.scan.HasTranscript {
		return nil
	}
	if scan.scan.HasLiveCheck {
		return &EntryGrounding{Mode: GroundingModeChecked}
	}
	if sp.turnHasAttachmentTriggerLocked(e, e.Thread, effReID, firstNonEmpty(topic, e.Topic), sp.routerTurnTriggers, &scan.scan) {
		return nil
	}
	shortAck := len(e.Options) == 0 && len(e.Files) == 0 && utf8.RuneCountInString(strings.TrimSpace(e.Text)) <= 120
	if scan.scan.HasDispatch || sp.hasRecentSpawnSinceLocked(sp.routerAskedAt) {
		if !scan.scan.HasMemory || shortAck {
			return nil
		}
	}
	if scan.scan.HasAdmin {
		if !scan.scan.HasMemory || shortAck {
			return nil
		}
	}
	if !replyHasFactualOrStateClaim(e.Text, e.Files) {
		return nil
	}
	if scan.scan.HasMemory {
		return &EntryGrounding{Mode: GroundingModeMemory}
	}
	return &EntryGrounding{Mode: GroundingModeNoCheck}
}

// transcriptGrounding returns the raw grounding mode for a single Router turn.
func transcriptGrounding(msgs []*Message, count, before int, triggers []string, routerDir string) string {
	s := scanTranscriptGrounding(msgs, count, before, triggers, routerDir)
	if !s.HasTranscript {
		return ""
	}
	if s.HasLiveCheck {
		return GroundingModeChecked
	}
	if s.HasMemory {
		return GroundingModeMemory
	}
	return GroundingModeNoCheck
}

// The delivery's trigger IDs anchor the turn even when the transcript's
// pre-delivery user count is unavailable or a prompt arrived mid-turn.
func scanTranscriptGrounding(msgs []*Message, count, before int, triggers []string, routerDir string) routerTurnScan {
	start := -1
	for i := len(msgs) - 1; i >= 0 && count > before; i-- {
		if m := msgs[i]; m != nil && m.Kind == "user" {
			if !userMsgMatchesAnyTrigger(m.Text, triggers) {
				break
			}
			start = i
			count--
		}
	}
	if start == -1 {
		return routerTurnScan{}
	}

	var out routerTurnScan
	if u := msgs[start]; u != nil && textHasAttachmentOrImage(u.Text) {
		out.HasUserAttachment = true
	}
	for _, m := range msgs[start+1:] {
		if m == nil || m.background {
			continue
		}
		if m.Kind == "user" {
			if textHasAttachmentOrImage(m.Text) {
				out.HasUserAttachment = true
			}
			continue
		}
		out.HasTranscript = true
		if m.Kind != "tool" {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(m.Status))
		if status != "done" || m.Error {
			continue
		}
		c := classifyRouterToolCall(m, routerDir)
		if c.hasLive {
			out.HasLiveCheck = true
		}
		if c.hasMemory {
			out.HasMemory = true
		}
		if c.hasDispatch {
			out.HasDispatch = true
		}
		if c.hasAdmin {
			out.HasAdmin = true
		}
	}
	return out
}

// ---------------------------------------------------------------- worker report exemption

func (sp *Super) resolveWorkerGroundingSourcesLocked(e *Entry, thread, effReID, explicitWorker, resolvedWorker, topic string) []string {
	if sp == nil || sp.st == nil {
		return nil
	}
	var out []string
	addWorker := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == routerName || isPeerGroundingRef(name) || slices.Contains(out, name) {
			return
		}
		out = append(out, name)
	}
	if wn := strings.TrimSpace(resolvedWorker); wn != "" {
		addWorker(wn)
	}
	if wn := strings.TrimSpace(explicitWorker); wn != "" && sp.st.Workers[wn] != nil {
		addWorker(wn)
	}
	if e != nil && e.Re != nil && e.Re.Worker != "" &&
		sp.workerForEventLocked(e.Re.Worker, quotedWorkerEventAt(e.Re, e.At, sp.findEntryLocked)) != nil {
		addWorker(e.Re.Worker)
	}

	var (
		explicitTurnNonWorker bool
		historicalRe          bool
		reRefEntry            *Entry
		reTopic               string
		checkEntryID          string
	)
	addEventWorker := func(name string, at time.Time) {
		if sp.workerForEventLocked(name, at) == nil {
			explicitTurnNonWorker = true
			return
		}
		addWorker(name)
	}
	if tid := strings.TrimPrefix(strings.TrimSpace(effReID), "#"); tid != "" {
		if trig := sp.findTriggerLocked(tid); trig != nil {
			if trig.Source == "worker" {
				addEventWorker(firstNonEmpty(trig.Ref, trig.From), trig.At)
			} else if trig.Source == "system" && trig.From == "watchdog" {
				addEventWorker(trig.Ref, trig.At)
			} else if sp.isCurrentTurnTriggerLocked(trig.ID) {
				explicitTurnNonWorker = true
			} else {
				historicalRe = true
				var eid string
				if trig.Source == "chat" {
					eid = chatTriggerEntryID(trig)
					checkEntryID = eid
				} else {
					eid = strings.TrimSpace(trig.Entry)
				}
				if eid != "" {
					reRefEntry = sp.findEntryLocked(eid)
				}
				reTopic = firstNonEmpty(sp.effectiveEntryTopicDisplayLocked(reRefEntry), cleanTopic(trig.Topic))
			}
		} else if ref := sp.findEntryLocked(tid); ref != nil {
			if ref.Role == "event" && isWorkerEntryRef(ref.Ref) && ref.Tone != "spawn" {
				addEventWorker(ref.Ref, ref.At)
			} else if ref.Role == "user" || ref.Role == "collie" {
				historicalRe = true
				reRefEntry = ref
				checkEntryID = ref.ID
				reTopic = sp.effectiveEntryTopicDisplayLocked(ref)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	if explicitTurnNonWorker {
		return nil
	}

	if reRefEntry == nil && e != nil && e.Re != nil {
		if eid := strings.TrimSpace(e.Re.Entry); eid != "" {
			if ref := sp.findEntryLocked(eid); ref != nil && (ref.Role == "user" || ref.Role == "collie") {
				reRefEntry = ref
				if checkEntryID == "" {
					checkEntryID = ref.ID
				}
				if reTopic == "" {
					reTopic = sp.effectiveEntryTopicDisplayLocked(ref)
				}
				historicalRe = true
			}
		}
	}
	if checkEntryID == "" && reRefEntry != nil && (reRefEntry.Role == "user" || reRefEntry.Role == "collie") {
		checkEntryID = reRefEntry.ID
	}
	if checkEntryID != "" && sp.isCurrentTurnChatEntryLocked(checkEntryID) {
		return nil
	}

	if historicalRe {
		if topicsConflict(reTopic, topic) {
			return nil
		}
		effTopic := firstNonEmpty(cleanTopic(topic), reTopic)
		var candidates []string
		if wn := sp.singleTurnWorkerLocked(thread, effTopic); wn != "" {
			candidates = []string{wn}
		} else {
			candidates = sp.pureTurnWorkersLocked(thread, effTopic, false)
		}
		for _, wn := range candidates {
			if sp.workerMatchesHistoricalReLocked(wn, reRefEntry, effTopic) {
				addWorker(wn)
			}
		}
		return out
	}

	if wn := sp.singleTurnWorkerLocked(thread, topic); wn != "" {
		addWorker(wn)
		return out
	}
	for _, wn := range sp.pureTurnWorkersLocked(thread, topic, true) {
		addWorker(wn)
	}
	return out
}

func (sp *Super) isCurrentTurnTriggerLocked(trigID string) bool {
	if sp == nil {
		return false
	}
	trigID = strings.TrimSpace(trigID)
	return trigID != "" && (slices.Contains(sp.routerTurnTriggers, trigID) || sp.routerDelivering[trigID])
}

func (sp *Super) isCurrentTurnChatEntryLocked(entryID string) bool {
	if sp == nil || sp.st == nil {
		return false
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		return false
	}
	matches := func(tid string) bool {
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Source != "chat" || t.Status == "ignored" {
			return false
		}
		eid := chatTriggerEntryID(t)
		return eid != "" && sp.isLinkedToEntryLocked(eid, entryID)
	}
	for _, tid := range sp.routerTurnTriggers {
		if matches(tid) {
			return true
		}
	}
	for tid, delivering := range sp.routerDelivering {
		if delivering && matches(tid) {
			return true
		}
	}
	return false
}

func (sp *Super) workerMatchesHistoricalReLocked(workerName string, refEntry *Entry, targetTopic string) bool {
	if sp == nil || sp.st == nil {
		return false
	}
	workerName = strings.TrimSpace(workerName)
	if workerName == "" {
		return false
	}
	wTopic := sp.workerTopicLocked(workerName)
	targetTopic = cleanTopic(targetTopic)
	if topicsConflict(wTopic, targetTopic) {
		return false
	}
	if refEntry != nil && refEntry.ID != "" {
		if w := sp.st.Workers[workerName]; w != nil {
			orig := strings.TrimSpace(w.OriginEntry)
			if orig != "" && (sp.isLinkedToEntryLocked(orig, refEntry.ID) || sp.isLinkedToEntryLocked(refEntry.ID, orig)) {
				return true
			}
		}
		if refEntry.Re != nil && strings.TrimSpace(refEntry.Re.Worker) == workerName {
			return true
		}
	}
	return wTopic != "" && targetTopic != ""
}

func (sp *Super) pureTurnWorkersLocked(thread, replyTopic string, allowAllFallback bool) []string {
	if sp == nil || sp.st == nil || len(sp.routerTurnTriggers) == 0 {
		return nil
	}
	wantThread := normalizeThreadID(thread)
	tp := cleanTopic(replyTopic)
	var allWorkers, exactTopicWorkers, compatibleWorkers []string
	hasNonWorker := false
	nonWorkerMatchesTopic := false
	appendUnique := func(dst []string, name string) []string {
		if name == "" || slices.Contains(dst, name) {
			return dst
		}
		return append(dst, name)
	}
	recordNonWorker := func(t *Trigger) {
		hasNonWorker = true
		if tp == "" || normalizeThreadID(t.Thread) != wantThread {
			return
		}
		nt := cleanTopic(t.Topic)
		if nt == "" {
			if eid := chatTriggerEntryID(t); eid != "" {
				nt = sp.effectiveEntryTopicDisplayLocked(sp.findEntryLocked(eid))
			}
		}
		if nt != "" && !topicsConflict(nt, tp) {
			nonWorkerMatchesTopic = true
		}
	}
	for _, tid := range sp.routerTurnTriggers {
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Status == "ignored" || t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		if t.Source == "system" && !strings.HasPrefix(t.From, "routine:") && t.From != "watchdog" {
			continue
		}
		if normalizeThreadID(t.Thread) != wantThread {
			hasNonWorker = true
			continue
		}
		var wName string
		if t.Source == "worker" {
			wName = firstNonEmpty(strings.TrimSpace(t.Ref), strings.TrimSpace(t.From))
		} else if t.Source == "system" && t.From == "watchdog" {
			wName = strings.TrimSpace(t.Ref)
		} else {
			recordNonWorker(t)
			continue
		}
		if sp.workerForEventLocked(wName, t.At) == nil {
			hasNonWorker = true
			continue
		}
		allWorkers = appendUnique(allWorkers, wName)
		if tp == "" {
			compatibleWorkers = appendUnique(compatibleWorkers, wName)
			continue
		}
		wTopic := cleanTopic(t.Topic)
		if wTopic == "" {
			wTopic = sp.workerEventTopicLocked(t.Source, t.From, t.Ref)
		}
		if wTopic != "" && !topicsConflict(wTopic, tp) {
			exactTopicWorkers = appendUnique(exactTopicWorkers, wName)
			compatibleWorkers = appendUnique(compatibleWorkers, wName)
		} else if wTopic == "" {
			compatibleWorkers = appendUnique(compatibleWorkers, wName)
		}
	}
	if len(allWorkers) == 0 {
		return nil
	}
	for tid, delivering := range sp.routerDelivering {
		if !delivering || slices.Contains(sp.routerTurnTriggers, tid) {
			continue
		}
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Status == "ignored" || t.Source == "router" {
			continue
		}
		if len(t.Targets) > 0 && !contains(t.Targets, routerName) {
			continue
		}
		if t.Source == "system" && !strings.HasPrefix(t.From, "routine:") && t.From != "watchdog" {
			continue
		}
		if t.Source == "worker" || (t.Source == "system" && t.From == "watchdog") {
			continue
		}
		recordNonWorker(t)
	}
	if !hasNonWorker {
		if len(exactTopicWorkers) > 0 {
			return exactTopicWorkers
		}
		if len(compatibleWorkers) > 0 {
			return compatibleWorkers
		}
		if allowAllFallback {
			return allWorkers
		}
		return nil
	}
	if len(exactTopicWorkers) > 0 && !nonWorkerMatchesTopic {
		return exactTopicWorkers
	}
	return nil
}

func (sp *Super) hasRecentSpawnSinceLocked(since time.Time) bool {
	if sp == nil || sp.st == nil || since.IsZero() {
		return false
	}
	for i := len(sp.st.Entries) - 1; i >= 0; i-- {
		e := sp.st.Entries[i]
		if e == nil {
			continue
		}
		if e.At.Before(since) {
			break
		}
		if e.Role == "event" && e.Tone == "spawn" {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- exemptions & factual claim filter

func isPeerGroundingRef(ref string) bool {
	return strings.HasPrefix(ref, "peer:") || strings.HasPrefix(ref, "peer-req:")
}

func isSystemGroundingExempt(e *Entry) bool {
	if e == nil || e.Role != "collie" {
		return true
	}
	if strings.TrimSpace(e.Tone) != "" || len(e.SwitchOptions) > 0 || isPeerGroundingRef(e.Ref) {
		return true
	}
	return false
}

var (
	chitchatURLOrPathRe = regexp.MustCompile(`(?i)(?:https?://|[a-z]:\\|(?:^|[\s(「『【'"` + "`" + `])(?:~|\.{1,2})?/[^\s]+|[a-z0-9_.-]+/[a-z0-9_.-]+|\b[a-z0-9_-]+\.(?:go|js|jsx|ts|tsx|py|rb|rs|java|c|cc|cpp|h|hpp|sh|bash|zsh|md|json|ya?ml|toml|sql|css|scss|html?|xml|txt|log|csv|pdf|png|jpe?g|svg|zip|tar|gz|env|conf|ini)\b)`)
	chitchatTableRe     = regexp.MustCompile(`(?m)^\s*\|.*\|`)
	orderedListMarkerRe = regexp.MustCompile(`(?m)^\s*\d+(?:[.)]\s+|[、）]\s*)`)
	attachBlockInlineRe = regexp.MustCompile(`(?i)(?:^|\n)(?:附件[：:]|attachments?[：:])[ \t]*(?:\n|(?:~|\.{1,2})?/|/|[a-z]:\\)`)
	attachImageTokenRe  = regexp.MustCompile(`(?i)\[image(?::[^\]]*)?\]|!\[[^\]\n]*\]\([^)\n]+\)`)
	attachColliePathRe  = regexp.MustCompile(`(?i)(?:/\.collie/(?:uploads|images)/|/api/uploads/)`)
	factualClaimZHRe    = regexp.MustCompile(`(?:线上|现网|进程|端口|集群|节点|主机|数据库|报错|日志|监控|告警|延迟|吞吐|负载|内存|磁盘|配额|余额|额度|分支|提交|单测|热替|发版|上线|部署|合入|合并|定时任务|默认值|配置(?:为|是|里)|目前(?:已|正在|还是|处于|没有|正常|异常|在线|离线)|当前(?:已|正在|还是|处于|没有|正常|异常|在线|离线|配置|默认|状态)|已经(?:上线|发布|部署|合入|合并|修复|完成|解决|关闭|恢复|跑完|通过|开启|停掉|更新|同步|结束)|还没(?:上线|发布|部署|合入|合并|修复|完成|同步)|最新(?:版本|状态|数据|结果|进展|记录|日志|提交)|实测|查到|显示为|统计|总数|条数|行数|按(?:之前|上次|记忆|记录)|根据(?:记忆|之前|上次|记录)|记忆(?:里|中)|印象(?:里|中)|记得(?:是|之前|上次)|上次(?:跑|发版|检查|看|改|提)|服务.{0,8}(?:正常|异常|在线|离线|挂了|恢复|运行|启动|停止|重启)|测试.{0,8}(?:通过|失败|挂了))`)
	factualClaimENRe    = regexp.MustCompile(`(?i)\b(?:currently|already|latest)\s+(?:running|deployed|merged|fixed|online|offline|healthy|active|passing|failing|live|enabled|disabled|synced|updated|completed|closed|up|down)\b|\b(?:is|are|was|were)\s+(?:online|offline|running|healthy|deployed|merged|failing|passing|enabled|disabled|down|up)\b|\b(?:tests?\s+(?:pass|passed|fail|failed)|no\s+errors?|zero\s+errors?|default(?:s|\s+is|\s+to)|configured\s+(?:to|as)|from\s+memory|as\s+i\s+recall|if\s+i\s+remember|last\s+run|status\s+is|currently\s+on\s+branch|commit\s+[0-9a-f]{6,}|port\s+\d+|version\s+v?\d)\b`)
)

func textHasAttachmentOrImage(s string) bool {
	if s == "" {
		return false
	}
	if strings.Contains(s, "附件：\n") || strings.Contains(s, "附件:\n") || strings.Contains(s, "[引用前文附件：") {
		return true
	}
	return attachImageTokenRe.MatchString(s) || attachColliePathRe.MatchString(s) || attachBlockInlineRe.MatchString(s)
}

func (sp *Super) entryOrQuotedHasAttachmentLocked(e *Entry) bool {
	if e == nil {
		return false
	}
	if len(e.Files) > 0 || textHasAttachmentOrImage(e.Text) {
		return true
	}
	if e.Re != nil {
		if textHasAttachmentOrImage(e.Re.Text) {
			return true
		}
		if pid := strings.TrimSpace(e.Re.Entry); pid != "" && sp != nil && sp.st != nil {
			if parent := sp.findEntryLocked(pid); parent != nil {
				if len(parent.Files) > 0 || textHasAttachmentOrImage(parent.Text) {
					return true
				}
			}
		}
	}
	return false
}

func (sp *Super) turnHasAttachmentTriggerLocked(e *Entry, thread, effReID, replyTopic string, turnTriggers []string, scan *routerTurnScan) bool {
	if sp == nil || sp.st == nil {
		return scan != nil && scan.HasUserAttachment
	}
	if explicitRe := strings.TrimPrefix(strings.TrimSpace(effReID), "#"); explicitRe != "" {
		if trig := sp.findTriggerLocked(explicitRe); trig != nil {
			if textHasAttachmentOrImage(trig.Text) {
				return true
			}
			if eid := chatTriggerEntryID(trig); eid != "" {
				if sp.entryOrQuotedHasAttachmentLocked(sp.findEntryLocked(eid)) {
					return true
				}
			}
			return scan != nil && scan.HasUserAttachment && len(turnTriggers) <= 1
		}
		if ref := sp.findEntryLocked(explicitRe); ref != nil {
			if sp.entryOrQuotedHasAttachmentLocked(ref) {
				return true
			}
			return scan != nil && scan.HasUserAttachment && len(turnTriggers) <= 1
		}
	}
	if e != nil && e.Re != nil {
		if textHasAttachmentOrImage(e.Re.Text) {
			return true
		}
		if reID := strings.TrimSpace(e.Re.Entry); reID != "" {
			if ref := sp.findEntryLocked(reID); ref != nil {
				if sp.entryOrQuotedHasAttachmentLocked(ref) {
					return true
				}
				if len(turnTriggers) > 1 {
					return false
				}
			}
		}
	}
	if e != nil && strings.TrimSpace(e.TurnOrigin) != "" {
		if sp.entryOrQuotedHasAttachmentLocked(sp.findEntryLocked(strings.TrimSpace(e.TurnOrigin))) {
			return true
		}
	}
	wantThread := normalizeThreadID(thread)
	tp := cleanTopic(replyTopic)
	for _, tid := range turnTriggers {
		t := sp.findTriggerLocked(tid)
		if t == nil || t.Status == "ignored" || t.Source == "router" || t.Source == "worker" {
			continue
		}
		if normalizeThreadID(t.Thread) != wantThread {
			continue
		}
		if tp != "" && topicsConflict(t.Topic, tp) {
			continue
		}
		if textHasAttachmentOrImage(t.Text) {
			return true
		}
		if eid := chatTriggerEntryID(t); eid != "" {
			u := sp.findEntryLocked(eid)
			if u != nil && (tp == "" || !topicsConflict(sp.effectiveEntryTopicDisplayLocked(u), tp)) {
				if sp.entryOrQuotedHasAttachmentLocked(u) {
					return true
				}
			}
		}
	}
	return scan != nil && scan.HasUserAttachment
}

// replyHasFactualOrStateClaim reports whether a Collie reply asserts concrete
// live state, data, code/file references, or factual conclusions (as opposed to
// brief confirmations, greetings, or pure opinion/design discussions).
func replyHasFactualOrStateClaim(text string, files []string) bool {
	if len(files) > 0 {
		return true
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, "`") || strings.Contains(trimmed, "~~~") {
		return true
	}
	if chitchatURLOrPathRe.MatchString(trimmed) || chitchatTableRe.MatchString(trimmed) {
		return true
	}
	// Strip leading ordered-list markers ("1. ", "2) ", "1、", "1）") so pure opinion
	// lists do not count as numeric data while real metrics/ports/versions do.
	bodyNoListNums := orderedListMarkerRe.ReplaceAllString(trimmed, "")
	for _, r := range bodyNoListNums {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return factualClaimZHRe.MatchString(trimmed) || factualClaimENRe.MatchString(trimmed)
}
