package collie

import (
	"encoding/json"
	"strings"
)

const (
	// replyToQuoteClipRunes bounds the quoted earlier message text attached to a
	// reply-to prompt (in runes, not bytes) so multi-turn CJK/English discussions
	// retain enough context.
	replyToQuoteClipRunes = 800
	// silentPickTargetClipRunes bounds the referenced Collie card text (in runes)
	// in a silent option-pick trigger envelope.
	silentPickTargetClipRunes = 500
)

func clipQuoteRunes(s string, maxRunes int) string {
	return clipRunesPreserveLines(strings.TrimSpace(s), maxRunes)
}

const (
	silentPickTriggerPrefix     = `[The human picked option "`
	silentDelegateTriggerPrefix = `[The human delegated this decision ("`
)

// formatSilentPickTriggerTextLocked formats the Router trigger body for a
// silent option/delegate pick. Regular option picks preserve the historical
// "[The human picked option ...]" envelope; delegate-button clicks (default
// or custom label on a multi-option non-approval card) factually identify
// delegation without steering the Router toward any specific option.
func (sp *Super) formatSilentPickTriggerTextLocked(pickTarget *Entry, pickedLabel, tailText string) string {
	picked := clip(oneLine(pickedLabel), 300)
	tail := tailText
	if strings.TrimSpace(tail) == "" {
		tail = pickedLabel
	}
	quoted := ""
	if pickTarget != nil {
		quoted = clipQuoteRunes(pickTarget.Text, silentPickTargetClipRunes)
	}
	if pickTarget != nil && sp.isDelegateDecisionLabelLocked(pickedLabel) {
		opts := cleanOptions(pickTarget.Options)
		if len(opts) >= 2 && !sp.entryHasExternalApprovalLocked(pickTarget) {
			return silentDelegateTriggerPrefix + picked + `") in reply to your message "` + quoted + `"]` + "\n" + tail
		}
	}
	return silentPickTriggerPrefix + picked + `" in reply to your message "` + quoted + `"]` + "\n" + tail
}

func userEntryQuotePreview(e *Entry) string {
	if e == nil {
		return ""
	}
	if s := humanText(e.Text); s != "" {
		return s
	}
	if isExternalStructuredQuote(e.Re) {
		body := clip(oneLine(e.Re.Text), 120)
		if who := cleanExternalQuoteWho(e.Re.Who); who != "" && body != "" {
			return who + "：" + body
		}
		return body
	}
	return ""
}

// formatExternalQuoteBlock renders an external chat-bridge quote as a clearly
// bounded block for the Router so full author attribution and multi-line quote
// content arrive intact without colliding with SourceContext ("Quoted context:").
func formatExternalQuoteBlock(who, text string) string {
	qText := cleanExternalQuoteText(text)
	if qText == "" {
		return ""
	}
	qWho := cleanExternalQuoteWho(who)
	if qWho != "" {
		return "[Quoted message from " + qWho + "]\n" + qText + "\n[/Quoted message]"
	}
	return "[Quoted message]\n" + qText + "\n[/Quoted message]"
}

func setTriggerExternalQuote(t *Trigger, q *Quote) {
	if t == nil || !isExternalStructuredQuote(q) {
		return
	}
	qText := cleanExternalQuoteText(q.Text)
	if qText == "" {
		return
	}
	if t.Meta == nil {
		t.Meta = map[string]string{}
	}
	t.Meta[triggerMetaQuoteText] = qText
	if qWho := cleanExternalQuoteWho(q.Who); qWho != "" {
		t.Meta[triggerMetaQuoteWho] = qWho
	}
}

func copyTriggerExternalQuote(dst, src *Trigger) bool {
	if dst == nil || src == nil || len(src.Meta) == 0 {
		return false
	}
	qText := cleanExternalQuoteText(src.Meta[triggerMetaQuoteText])
	if qText == "" {
		return false
	}
	if dst.Meta == nil {
		dst.Meta = map[string]string{}
	}
	dst.Meta[triggerMetaQuoteText] = qText
	if qWho := cleanExternalQuoteWho(src.Meta[triggerMetaQuoteWho]); qWho != "" {
		dst.Meta[triggerMetaQuoteWho] = qWho
	}
	return true
}

func hasTriggerExternalQuote(t *Trigger) bool {
	return t != nil && len(t.Meta) > 0 && cleanExternalQuoteText(t.Meta[triggerMetaQuoteText]) != ""
}

func formatTriggerExternalQuote(t *Trigger) string {
	if t == nil || len(t.Meta) == 0 {
		return ""
	}
	return formatExternalQuoteBlock(t.Meta[triggerMetaQuoteWho], t.Meta[triggerMetaQuoteText])
}

// formatReplyQuoteContext builds the bracketed reply context header prepended to
// a human chat trigger sent to the Router, distinguishing user-selected excerpts
// and structured external quotes from whole-message replies while preserving
// legacy formatting verbatim.
func formatReplyQuoteContext(re *Quote) string {
	if re == nil {
		return ""
	}
	if isExternalStructuredQuote(re) {
		return formatExternalQuoteBlock(re.Who, re.Text)
	}
	if re.Excerpt {
		excerpt := cleanQuoteExcerpt(re.Text)
		if excerpt != "" {
			if re.Who == "你" {
				return "[In reply to an excerpt from what the human said earlier: \"" + excerpt + "\"]"
			}
			return "[In reply to an excerpt from what you said earlier: \"" + excerpt + "\"]"
		}
	}
	if re.Who == "你" {
		return "[In reply to what the human said earlier: \"" + clipQuoteRunes(re.Text, replyToQuoteClipRunes) + "\"]"
	}
	return "[In reply to what you said earlier: \"" + clipQuoteRunes(re.Text, replyToQuoteClipRunes) + "\"]"
}

// collieQuoteLocked is a message of Collie's you answer, as a Quote.
func (sp *Super) collieQuoteLocked(id string) *Quote {
	if id == "" {
		return nil
	}
	for i := len(sp.st.Entries) - 1; i >= 0; i-- {
		if e := sp.st.Entries[i]; e.ID == id && e.Role == "collie" {
			sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
			return &Quote{
				Entry:         e.ID,
				Who:           "Collie",
				Text:          clipQuoteRunes(e.Text, replyToQuoteClipRunes),
				SourceLabel:   sm.Label,
				SourceURL:     sm.URL,
				SourceHandoff: sm.Handoff,
			}
		}
	}
	if rdb := sp.readDB(); rdb != nil {
		var raw, colSourceLabel, colSourceURL string
		var colSourceHandoff int
		var e Entry
		if rdb.QueryRow(`SELECT data, source_label, source_url, source_handoff FROM entries WHERE id = ?`, id).Scan(&raw, &colSourceLabel, &colSourceURL, &colSourceHandoff) == nil &&
			json.Unmarshal([]byte(raw), &e) == nil && e.Role == "collie" {
			if e.SourceLabel == "" {
				e.SourceLabel = colSourceLabel
			}
			if e.SourceURL == "" {
				e.SourceURL = colSourceURL
			}
			if !e.SourceHandoff && colSourceHandoff != 0 {
				e.SourceHandoff = true
			}
			sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
			return &Quote{
				Entry:         e.ID,
				Who:           "Collie",
				Text:          clipQuoteRunes(e.Text, replyToQuoteClipRunes),
				SourceLabel:   sm.Label,
				SourceURL:     sm.URL,
				SourceHandoff: sm.Handoff,
			}
		}
	}
	return nil
}

// sayQuoteLocked resolves a chat message the human is replying to (either
// Collie's message or an earlier message of their own, e.g. continuing a reply
// thread whose latest node is a user message).
func (sp *Super) sayQuoteLocked(id string) *Quote {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	e := sp.findEntryLocked(id)
	if e == nil {
		return nil
	}
	sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
	switch e.Role {
	case "collie":
		return &Quote{
			Entry:         e.ID,
			Who:           "Collie",
			Text:          clipQuoteRunes(e.Text, replyToQuoteClipRunes),
			SourceLabel:   sm.Label,
			SourceURL:     sm.URL,
			SourceHandoff: sm.Handoff,
		}
	case "user":
		return &Quote{
			Entry:         e.ID,
			Who:           "你",
			Text:          userEntryQuotePreview(e),
			SourceLabel:   sm.Label,
			SourceURL:     sm.URL,
			SourceHandoff: sm.Handoff,
		}
	default:
		return nil
	}
}
