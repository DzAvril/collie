package collie

import (
	"fmt"
	"strings"
)

const (
	defaultDeliverSpillRunes      = 2000
	timerDeliverSpillRunes        = 4000
	routerInlineDeliverSpillRunes = 8000
	workerBriefDeliverSpillRunes  = 12000
	// workerBriefFooterHeading is the plain heading that starts the local
	// collaboration notes appended after the task body of every Worker's
	// first brief. It is the stable anchor for the oversized-brief spill
	// logic and for the web drawer's prompt cleaner / agy transcript pairing.
	workerBriefFooterHeading = "Local collaboration notes"
	// workerBriefFooterMarker is the blank-line anchor immediately before
	// the footer heading.
	workerBriefFooterMarker = "\n\n" + workerBriefFooterHeading
)

// deliverSpillLimit returns the per-trigger inline rune budget before spilling
// behind `collie show <id>`:
//   - Worker initial briefs: 12000 runes.
//   - High-locality router events (human chat, substantive worker reports/turns,
//     non-candidate peer:* messages, and worker BLOCKED dialogs — never
//     candidate webhooks): 8000 runes so detailed requirements, plans, peer
//     exchanges, and worker summaries arrive inline in one shot without forcing
//     an extra `collie show` round-trip.
//   - Scheduled timer events (non-candidate): 4000 runes so routine check
//     digests arrive complete without premature truncation.
//   - Low-locality / noisy events (candidate webhooks, external webhooks,
//     routine system pings, worker follow-ups): 2000 runes to keep router
//     context compact while avoiding premature truncation of normal alerts.
func deliverSpillLimit(target string, t *Trigger) int {
	if t == nil {
		return defaultDeliverSpillRunes
	}
	if target != routerName && t.Source == "system" {
		return workerBriefDeliverSpillRunes
	}
	if target == routerName && t.Action != "candidate" {
		switch {
		case t.Source == "chat", t.Source == "worker", strings.HasPrefix(t.Source, "peer:"):
			return routerInlineDeliverSpillRunes
		case t.Source == "timer":
			return timerDeliverSpillRunes
		case t.Source == "system":
			if t.Meta[triggerMetaKind] == workerTriggerBlocked || (len(t.Meta) == 0 && strings.Contains(t.Text, "is BLOCKED")) {
				return routerInlineDeliverSpillRunes
			}
		}
	}
	return defaultDeliverSpillRunes
}

// workerBriefFooterIndex locates the trailing collaboration notes footer
// appended by workerBrief. Matching from the end and validating the footer's
// structure prevents an embedded mention inside the task body from shadowing
// the real footer and bypassing the 6000-rune spill cap.
func workerBriefFooterIndex(text string) int {
	idx := strings.LastIndex(text, workerBriefFooterMarker)
	if idx <= 0 {
		return -1
	}
	foot := text[idx:]
	if !strings.HasPrefix(foot, workerBriefFooterMarker+" for worker ") {
		return -1
	}
	if strings.Contains(foot[2:], "\n\n") || !strings.Contains(foot, "\n- ") || strings.Count(strings.TrimRight(foot[2:], "\n"), "\n") > 4 {
		return -1
	}
	return idx
}

type batchQuoteKind uint8

const (
	batchQuoteKindContext batchQuoteKind = iota
	batchQuoteKindExternal
	batchQuoteKindReply
	batchQuoteKindFeishu
)

type triggerQuoteScope struct {
	source      string
	channel     string
	from        string
	sourceLabel string
	thread      string
	channelTag  string
	circleID    string
}

type batchQuoteKey struct {
	scope triggerQuoteScope
	kind  batchQuoteKind
	exact string
}

// batchQuoteDeduper folds byte-for-byte identical quotes within a single
// merged delivery batch when triggers come from the same source + conversation.
// It is instantiated per batch call with zero cross-turn state and never
// mutates stored Trigger records.
type batchQuoteDeduper struct {
	seen map[batchQuoteKey]string
}

func newBatchQuoteDeduper() *batchQuoteDeduper {
	return &batchQuoteDeduper{seen: map[batchQuoteKey]string{}}
}

func batchQuoteScope(t *Trigger) triggerQuoteScope {
	if t == nil {
		return triggerQuoteScope{}
	}
	return triggerQuoteScope{
		source:      strings.TrimSpace(t.Source),
		channel:     strings.TrimSpace(t.Channel),
		from:        strings.TrimSpace(t.From),
		sourceLabel: cleanSourceLabel(t.SourceLabel),
		thread:      strings.TrimSpace(t.Thread),
		channelTag:  strings.TrimSpace(t.Meta[triggerMetaChannelTag]),
		circleID:    strings.TrimSpace(t.Meta[triggerMetaCircleID]),
	}
}

func formatBatchQuoteRef(firstID string) string {
	if id := strings.TrimSpace(firstID); id != "" {
		return "#" + id + " above"
	}
	return "previous"
}

func formatFoldedExternalQuote(who, firstID string) string {
	ref := formatBatchQuoteRef(firstID)
	if w := cleanExternalQuoteWho(who); w != "" {
		return "[Quoted message from " + w + ": same as " + ref + "]"
	}
	return "[Quoted message: same as " + ref + "]"
}

func (d *batchQuoteDeduper) lookupOrRecord(t *Trigger, kind batchQuoteKind, exact string, allowRecord bool) (string, bool) {
	if d == nil || exact == "" {
		return "", false
	}
	key := batchQuoteKey{
		scope: batchQuoteScope(t),
		kind:  kind,
		exact: exact,
	}
	if prevID, ok := d.seen[key]; ok {
		return prevID, true
	}
	if allowRecord {
		id := ""
		if t != nil {
			id = strings.TrimSpace(t.ID)
		}
		d.seen[key] = id
	}
	return "", false
}

var replyQuotePrefixes = []struct {
	prefix    string
	isExcerpt bool
}{
	{prefix: `[In reply to what you said earlier: "`, isExcerpt: false},
	{prefix: `[In reply to what the human said earlier: "`, isExcerpt: false},
	{prefix: `[In reply to an excerpt from what you said earlier: "`, isExcerpt: true},
	{prefix: `[In reply to an excerpt from what the human said earlier: "`, isExcerpt: true},
}

func splitLeadingInlineQuote(text string) (kind batchQuoteKind, quoteBlock, rest, who string, isExcerpt, ok bool) {
	// 1) Structured external quote block: [Quoted message...]\n...\n[/Quoted message]
	if strings.HasPrefix(text, "[Quoted message]\n") || strings.HasPrefix(text, "[Quoted message from ") {
		if nl := strings.IndexByte(text, '\n'); nl > 0 {
			firstLine := text[:nl]
			validHeader := firstLine == "[Quoted message]" ||
				(strings.HasPrefix(firstLine, "[Quoted message from ") && strings.HasSuffix(firstLine, "]"))
			if validHeader {
				const closeMarker = "\n[/Quoted message]"
				if closeRel := strings.Index(text[nl:], closeMarker); closeRel >= 0 {
					qEnd := nl + closeRel + len(closeMarker)
					if qEnd == len(text) || text[qEnd] == '\n' {
						if strings.HasPrefix(firstLine, "[Quoted message from ") {
							who = strings.TrimSuffix(strings.TrimPrefix(firstLine, "[Quoted message from "), "]")
						}
						return batchQuoteKindExternal, text[:qEnd], text[qEnd:], who, false, true
					}
				}
			}
		}
	}

	// 2) Standard reply quote header: [In reply to ...: "..."]
	for _, rp := range replyQuotePrefixes {
		if !strings.HasPrefix(text, rp.prefix) {
			continue
		}
		tail := text[len(rp.prefix):]
		if idx := strings.Index(tail, "\"]\n"); idx >= 0 {
			qEnd := len(rp.prefix) + idx + 2
			return batchQuoteKindReply, text[:qEnd], text[qEnd:], "", rp.isExcerpt, true
		}
		if strings.HasSuffix(tail, "\"]") {
			return batchQuoteKindReply, text, "", "", rp.isExcerpt, true
		}
	}

	// 3) Feishu inbound quoted parent block: [引用消息...] followed by "> " lines.
	if strings.HasPrefix(text, "[引用消息]") || strings.HasPrefix(text, "[引用消息（") {
		if nl := strings.IndexByte(text, '\n'); nl > 0 {
			firstLine := text[:nl]
			validHeader := firstLine == "[引用消息]" ||
				(strings.HasPrefix(firstLine, "[引用消息（") && strings.HasSuffix(firstLine, "）]"))
			if validHeader {
				pos := nl + 1
				quotedLines := 0
				for pos < len(text) {
					lineEnd := strings.IndexByte(text[pos:], '\n')
					var line string
					nextPos := len(text)
					if lineEnd >= 0 {
						line = text[pos : pos+lineEnd]
						nextPos = pos + lineEnd + 1
					} else {
						line = text[pos:]
					}
					if !strings.HasPrefix(line, "> ") {
						break
					}
					quotedLines++
					if lineEnd < 0 {
						pos = len(text)
						break
					}
					pos = nextPos
				}
				if quotedLines > 0 {
					qEnd := pos
					if qEnd > 0 && qEnd <= len(text) && text[qEnd-1] == '\n' {
						qEnd--
					}
					return batchQuoteKindFeishu, text[:qEnd], text[qEnd:], "", false, true
				}
			}
		}
	}

	return 0, "", "", "", false, false
}

func (d *batchQuoteDeduper) foldLeadingInlineQuote(t *Trigger, text string, spillLimit int) string {
	if d == nil || text == "" {
		return text
	}
	kind, quoteBlock, rest, who, isExcerpt, ok := splitLeadingInlineQuote(text)
	if !ok {
		return text
	}
	allowRecord := spillLimit <= 0 || len([]rune(quoteBlock)) <= spillLimit
	prevID, dup := d.lookupOrRecord(t, kind, quoteBlock, allowRecord)
	if !dup {
		return text
	}
	var folded string
	switch kind {
	case batchQuoteKindExternal:
		folded = formatFoldedExternalQuote(who, prevID)
	case batchQuoteKindReply:
		ref := formatBatchQuoteRef(prevID)
		if isExcerpt {
			folded = "[In reply to same excerpt as " + ref + "]"
		} else {
			folded = "[In reply to same message as " + ref + "]"
		}
	case batchQuoteKindFeishu:
		if prevID != "" {
			folded = "[引用消息：引文同前一条 #" + prevID + "]"
		} else {
			folded = "[引用消息：引文同前一条]"
		}
	default:
		return text
	}
	return folded + rest
}

func formatTriggerBody(target string, t *Trigger, bin string) string {
	return formatTriggerBodyWithDeduper(target, t, bin, nil)
}

func formatTriggerBodyWithDeduper(target string, t *Trigger, bin string, dedup *batchQuoteDeduper) string {
	bin = orStr(strings.TrimSpace(bin), "collie")
	text := strings.TrimSpace(strings.ToValidUTF8(t.Text, "\ufffd"))
	limit := deliverSpillLimit(target, t)
	if dedup != nil && text != "" {
		text = dedup.foldLeadingInlineQuote(t, text, limit)
	}
	isWorkerSystem := target != routerName && t.Source == "system"
	body := text
	runes := []rune(text)
	if len(runes) > limit {
		spillNote := fmt.Sprintf(" … [spilled; run `%s show %s`]", bin, t.ID)
		// For oversized worker initial briefs (>12000 runes), spill only the task body and
		// preserve the trailing collaboration footer so the worker never loses its
		// report/BLOCKED instructions.
		if isWorkerSystem {
			if idx := workerBriefFooterIndex(text); idx > 0 {
				head := []rune(text[:idx])
				foot := text[idx:]
				headLimit := limit - len([]rune(foot))
				if headLimit < 400 {
					headLimit = 400
				}
				if len(head) > headLimit {
					body = string(head[:headLimit]) + spillNote + foot
				} else if !strings.Contains(foot, "BLOCKED:") {
					body = string(runes[:limit]) + spillNote
				}
			} else {
				body = string(runes[:limit]) + spillNote
			}
		} else {
			body = string(runes[:limit]) + spillNote
		}
	}
	var prefix []string
	if sc := cleanSourceContext(t.SourceContext); sc != "" {
		if prevID, dup := dedup.lookupOrRecord(t, batchQuoteKindContext, sc, true); dup {
			prefix = append(prefix, "Quoted context: [same as "+formatBatchQuoteRef(prevID)+"]")
		} else {
			prefix = append(prefix, "Quoted context:\n"+sc)
		}
	}
	if qBlock := formatTriggerExternalQuote(t); qBlock != "" {
		if prevID, dup := dedup.lookupOrRecord(t, batchQuoteKindExternal, qBlock, true); dup {
			prefix = append(prefix, formatFoldedExternalQuote(t.Meta[triggerMetaQuoteWho], prevID))
		} else {
			prefix = append(prefix, qBlock)
		}
	}
	if len(prefix) > 0 {
		head := strings.Join(prefix, "\n\n")
		if body == "" {
			return head
		}
		return head + "\n\n" + body
	}
	return body
}
