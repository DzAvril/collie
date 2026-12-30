package collie

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

func cleanPeerMessageTitle(raw string) string {
	s := oneLine(raw)
	if s == "" {
		return ""
	}
	s = peerLegacySlugParenRe.ReplaceAllString(s, "")
	s = peerRawInternalRefRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(oneLine(s))
	s = strings.Trim(s, "· ")
	return strings.TrimSpace(s)
}

// legacyPeerGuard splits the archived prompt around its correspondence envelope.
func legacyPeerGuard(text string) (header, body string) {
	if _, body, ok := strings.Cut(text, "--- 来信开始"); ok {
		header, body, _ = strings.Cut(body, "\n")
		body, _, _ = strings.Cut(body, "--- 来信结束 ---")
		return header, strings.TrimSpace(body)
	}
	rest := strings.TrimSpace(text)
	if strings.HasPrefix(rest, peerGuardTagPrefix) {
		_, rest, _ = strings.Cut(rest, "\n")
		for rest != "" {
			line, tail, _ := strings.Cut(rest, "\n")
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "硬约束") && !strings.HasPrefix(line, "动作：") {
				break
			}
			rest = tail
		}
	}
	return "", strings.TrimSpace(rest)
}

func legacyPeerTriggerBody(t *Trigger) string {
	if len(t.Meta) > 0 {
		// The new receiver writes the raw body in peer_messages with the trigger.
		return ""
	}
	_, body := legacyPeerGuard(t.Text)
	return body
}

func extractPeerNoteEntryBody(mdText string) string {
	s := strings.ReplaceAll(mdText, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// If the notify-mode note folded a long message inside <details>, prefer
	// the complete text inside <details> rather than the truncated preview.
	lower := strings.ToLower(s)
	if sumEnd := strings.Index(lower, "</summary>"); sumEnd >= 0 {
		inner := s[sumEnd+len("</summary>"):]
		if detEnd := strings.Index(strings.ToLower(inner), "</details>"); detEnd >= 0 {
			inner = inner[:detEnd]
		}
		s = strings.TrimSpace(inner)
	}
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if i == 0 && peerNoteHeaderLineRe.MatchString(t) {
			continue
		}
		if strings.HasPrefix(line, "> ") {
			line = line[2:]
		} else if strings.HasPrefix(line, ">") {
			line = line[1:]
		}
		line = peerNoteUnescapeRe.ReplaceAllString(line, "$1")
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func cleanPeerMessageBody(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\t' {
			b.WriteRune(r)
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			continue
		}
		b.WriteRune(r)
	}
	s = b.String()
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		line = peerLegacySlugParenRe.ReplaceAllString(line, "")
		line = peerRawInternalRefRe.ReplaceAllString(line, "")
		lines[i] = strings.TrimRight(line, " \t")
	}
	s = strings.Join(lines, "\n")
	s = peerNoteBlankLinesRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func scanPeerMessageRows(rows *sql.Rows) ([]PeerMessage, error) {
	out := []PeerMessage{}
	for rows.Next() {
		var m PeerMessage
		var ts int64
		if err := rows.Scan(&m.MsgID, &m.PeerID, &m.TopicID, &m.Thread, &m.Direction, &m.Kind, &m.Subject, &m.Body,
			&m.InReplyTo, &m.TriggerID, &m.EntryID, &m.Status, &m.Hop, &m.BroadcastID, &m.MetaJSON, &ts); err != nil {
			return nil, err
		}
		m.CreatedAt = time.Unix(ts, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (pm *PeerManager) hydratePeerMessageBodies(peerID string, msgs []PeerMessage) {
	if len(msgs) == 0 {
		return
	}
	needTrig := map[string]struct{}{}
	needOutbox := map[string]struct{}{}
	needEntry := map[string]struct{}{}
	for i := range msgs {
		if strings.TrimSpace(msgs[i].Body) != "" {
			continue
		}
		if msgs[i].TriggerID != "" {
			needTrig[msgs[i].TriggerID] = struct{}{}
		}
		if msgs[i].Direction == "out" && msgs[i].MsgID != "" {
			needOutbox[msgs[i].MsgID] = struct{}{}
		}
		if msgs[i].EntryID != "" {
			needEntry[msgs[i].EntryID] = struct{}{}
		}
	}

	trigBodies := map[string]string{}
	if len(needTrig) > 0 {
		// Check live in-memory triggers first (covers messages before async DB flush).
		if pm.sp != nil {
			pm.sp.mu.Lock()
			for _, t := range pm.sp.st.Triggers {
				if t != nil {
					if _, ok := needTrig[t.ID]; ok {
						trigBodies[t.ID] = legacyPeerTriggerBody(t)
					}
				}
			}
			pm.sp.mu.Unlock()
		}
		var miss []any
		var qs []string
		for id := range needTrig {
			if _, ok := trigBodies[id]; !ok {
				miss = append(miss, id)
				qs = append(qs, "?")
			}
		}
		if len(miss) > 0 && pm.db != nil {
			if rows, err := pm.db.Query(`SELECT id, data FROM triggers WHERE id IN (`+strings.Join(qs, ",")+`)`, miss...); err == nil {
				for rows.Next() {
					var id, data string
					if rows.Scan(&id, &data) == nil {
						var t Trigger
						if json.Unmarshal([]byte(data), &t) == nil {
							trigBodies[id] = legacyPeerTriggerBody(&t)
						}
					}
				}
				rows.Close()
			}
		}
	}

	outboxBodies := map[string]string{}
	if len(needOutbox) > 0 && pm.db != nil {
		args := make([]any, 0, len(needOutbox)+1)
		args = append(args, peerID)
		qs := make([]string, 0, len(needOutbox))
		for id := range needOutbox {
			args = append(args, id)
			qs = append(qs, "?")
		}
		if rows, err := pm.db.Query(`SELECT msg_id, payload FROM peer_outbox WHERE peer_id = ? AND msg_id IN (`+strings.Join(qs, ",")+`)`, args...); err == nil {
			for rows.Next() {
				var mid, payload string
				if rows.Scan(&mid, &payload) == nil {
					var env PeerInboxPayload
					if json.Unmarshal([]byte(payload), &env) == nil && strings.TrimSpace(env.Body) != "" {
						outboxBodies[mid] = env.Body
					}
				}
			}
			rows.Close()
		}
	}

	entryBodies := map[string]string{}
	if len(needEntry) > 0 {
		if pm.sp != nil {
			pm.sp.mu.Lock()
			for _, e := range pm.sp.st.Entries {
				if e != nil && e.Tone == "peer-note" {
					if _, ok := needEntry[e.ID]; ok {
						entryBodies[e.ID] = extractPeerNoteEntryBody(e.Text)
					}
				}
			}
			pm.sp.mu.Unlock()
		}
		var miss []any
		var qs []string
		for id := range needEntry {
			if _, ok := entryBodies[id]; !ok {
				miss = append(miss, id)
				qs = append(qs, "?")
			}
		}
		if len(miss) > 0 && pm.db != nil {
			if rows, err := pm.db.Query(`SELECT id, data FROM entries WHERE id IN (`+strings.Join(qs, ",")+`)`, miss...); err == nil {
				for rows.Next() {
					var id, data string
					if rows.Scan(&id, &data) == nil {
						var e Entry
						if json.Unmarshal([]byte(data), &e) == nil && e.Tone == "peer-note" {
							entryBodies[id] = extractPeerNoteEntryBody(e.Text)
						}
					}
				}
				rows.Close()
			}
		}
	}

	for i := range msgs {
		m := &msgs[i]
		m.Title = cleanPeerMessageTitle(m.Subject)
		body := strings.TrimSpace(m.Body)
		if body == "" && m.TriggerID != "" {
			body = strings.TrimSpace(trigBodies[m.TriggerID])
		}
		if body == "" && m.Direction == "out" && m.MsgID != "" {
			body = strings.TrimSpace(outboxBodies[m.MsgID])
		}
		if body == "" && m.EntryID != "" {
			body = strings.TrimSpace(entryBodies[m.EntryID])
		}
		m.Body = cleanPeerMessageBody(body)
		if m.Body == "" && m.Title != "" {
			m.Body = m.Title
		}
		if m.BroadcastID != "" || m.MetaJSON != "" {
			m.Broadcast = pm.hydratePeerMessageBroadcastView(m)
		}
	}
}

func (pm *PeerManager) ListPeerMessagesPage(peerID string, opts PeerMessagesQuery) (PeerMessagesPage, error) {
	page := PeerMessagesPage{Messages: []PeerMessage{}}
	peerID = strings.TrimSpace(peerID)
	if pm == nil || pm.db == nil || peerID == "" {
		return page, nil
	}
	limit := opts.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if pv, err := pm.GetPeerView(peerID); err == nil && pv != nil {
		page.Peer = pv
	}
	_ = pm.db.QueryRow(`SELECT COUNT(*) FROM peer_messages WHERE peer_id = ?`, peerID).Scan(&page.Total)

	const cols = `msg_id, peer_id, topic_id, thread, direction, kind, subject, body, in_reply_to, trigger_id, entry_id, status, hop, broadcast_id, meta_json, created_at`
	before := strings.TrimSpace(opts.Before)
	entryID := strings.TrimSpace(opts.EntryID)
	topicID := strings.TrimSpace(opts.TopicID)

	var (
		anchorMsgID string
		anchorTs    int64
		anchorRowID int64
	)
	if entryID != "" {
		_ = pm.db.QueryRow(`
			SELECT msg_id, created_at, rowid FROM peer_messages
			WHERE peer_id = ? AND entry_id = ?
			ORDER BY created_at DESC, rowid DESC LIMIT 1`, peerID, entryID).Scan(&anchorMsgID, &anchorTs, &anchorRowID)
	}
	if anchorMsgID == "" && topicID != "" {
		_ = pm.db.QueryRow(`
			SELECT msg_id, created_at, rowid FROM peer_messages
			WHERE peer_id = ? AND topic_id = ?
			ORDER BY created_at DESC, rowid DESC LIMIT 1`, peerID, topicID).Scan(&anchorMsgID, &anchorTs, &anchorRowID)
	}
	page.AnchorMsgID = anchorMsgID

	var (
		msgs       []PeerMessage
		fetchLimit = limit
	)

	if before != "" {
		var curTs, curRowID int64
		err := pm.db.QueryRow(`SELECT created_at, rowid FROM peer_messages WHERE peer_id = ? AND msg_id = ?`, peerID, before).Scan(&curTs, &curRowID)
		if err == nil {
			rows, qErr := pm.db.Query(`
				SELECT `+cols+` FROM peer_messages
				WHERE peer_id = ? AND (created_at < ? OR (created_at = ? AND rowid < ?))
				ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, curTs, curTs, curRowID, fetchLimit+1)
			if qErr != nil {
				return page, qErr
			}
			msgs, qErr = scanPeerMessageRows(rows)
			rows.Close()
			if qErr != nil {
				return page, qErr
			}
		} else if tsCursor, pErr := strconv.ParseInt(before, 10, 64); pErr == nil && tsCursor > 0 {
			rows, qErr := pm.db.Query(`
				SELECT `+cols+` FROM peer_messages
				WHERE peer_id = ? AND created_at < ?
				ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, tsCursor, fetchLimit+1)
			if qErr != nil {
				return page, qErr
			}
			msgs, qErr = scanPeerMessageRows(rows)
			rows.Close()
			if qErr != nil {
				return page, qErr
			}
		} else {
			return page, nil
		}
	} else if anchorMsgID != "" {
		var newerCount int
		_ = pm.db.QueryRow(`
			SELECT COUNT(*) FROM peer_messages
			WHERE peer_id = ? AND (created_at > ? OR (created_at = ? AND rowid > ?))`,
			peerID, anchorTs, anchorTs, anchorRowID).Scan(&newerCount)
		if newerCount < limit {
			rows, qErr := pm.db.Query(`
				SELECT `+cols+` FROM peer_messages
				WHERE peer_id = ?
				ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, fetchLimit+1)
			if qErr != nil {
				return page, qErr
			}
			msgs, qErr = scanPeerMessageRows(rows)
			rows.Close()
			if qErr != nil {
				return page, qErr
			}
		} else if newerCount+10 <= 200 {
			fetchLimit = newerCount + 10
			rows, qErr := pm.db.Query(`
				SELECT `+cols+` FROM peer_messages
				WHERE peer_id = ?
				ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, fetchLimit+1)
			if qErr != nil {
				return page, qErr
			}
			msgs, qErr = scanPeerMessageRows(rows)
			rows.Close()
			if qErr != nil {
				return page, qErr
			}
		} else {
			// Very old target (>190 newer rows): load a balanced window centered on the anchor.
			newerTake := limit / 2
			olderTake := limit - newerTake
			if olderTake < 1 {
				olderTake = 1
			}
			var newerMsgs []PeerMessage
			if newerTake > 0 {
				rows, qErr := pm.db.Query(`
					SELECT `+cols+` FROM peer_messages
					WHERE peer_id = ? AND (created_at > ? OR (created_at = ? AND rowid > ?))
					ORDER BY created_at ASC, rowid ASC LIMIT ?`, peerID, anchorTs, anchorTs, anchorRowID, newerTake)
				if qErr != nil {
					return page, qErr
				}
				newerMsgs, qErr = scanPeerMessageRows(rows)
				rows.Close()
				if qErr != nil {
					return page, qErr
				}
				slices.Reverse(newerMsgs)
			}
			rows, qErr := pm.db.Query(`
				SELECT `+cols+` FROM peer_messages
				WHERE peer_id = ? AND (created_at < ? OR (created_at = ? AND rowid <= ?))
				ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, anchorTs, anchorTs, anchorRowID, olderTake+1)
			if qErr != nil {
				return page, qErr
			}
			olderMsgs, qErr := scanPeerMessageRows(rows)
			rows.Close()
			if qErr != nil {
				return page, qErr
			}
			if len(olderMsgs) > olderTake {
				page.HasMore = true
				olderMsgs = olderMsgs[:olderTake]
			}
			msgs = append(newerMsgs, olderMsgs...)
			if page.HasMore && len(msgs) > 0 {
				page.NextBefore = msgs[len(msgs)-1].MsgID
			}
			pm.hydratePeerMessageBodies(peerID, msgs)
			page.Messages = msgs
			return page, nil
		}
	} else {
		rows, qErr := pm.db.Query(`
			SELECT `+cols+` FROM peer_messages
			WHERE peer_id = ?
			ORDER BY created_at DESC, rowid DESC LIMIT ?`, peerID, fetchLimit+1)
		if qErr != nil {
			return page, qErr
		}
		msgs, qErr = scanPeerMessageRows(rows)
		rows.Close()
		if qErr != nil {
			return page, qErr
		}
	}

	if len(msgs) > fetchLimit {
		page.HasMore = true
		msgs = msgs[:fetchLimit]
	}
	if page.HasMore && len(msgs) > 0 {
		page.NextBefore = msgs[len(msgs)-1].MsgID
	}
	pm.hydratePeerMessageBodies(peerID, msgs)
	page.Messages = msgs
	return page, nil
}

func (pm *PeerManager) ListPeerMessages(peerID string, limit int) ([]PeerMessage, error) {
	page, err := pm.ListPeerMessagesPage(peerID, PeerMessagesQuery{Limit: limit})
	if err != nil {
		return nil, err
	}
	return page.Messages, nil
}
