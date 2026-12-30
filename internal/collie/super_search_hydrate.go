package collie

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// findVisibleReplyForHiddenEntry resolves a hidden main-chat event (such as a
// raw worker report event) to the earliest visible reply quoting targetID.
// Uses the entries_reply_target partial index on json_extract(data,'$.re.entry').
func findVisibleReplyForHiddenEntry(db *sql.DB, thread, targetID string, mem map[string]*Entry) *Entry {
	if targetID == "" {
		return nil
	}
	targetN := idNum(targetID)
	var bestCollie, bestOther *Entry
	consider := func(c *Entry) {
		if c == nil || c.ID == "" || c.ID == targetID || !entryInThread(c, thread) || isHiddenMainEntry(c) {
			return
		}
		if c.Re == nil || c.Re.Entry != targetID {
			return
		}
		cN := idNum(c.ID)
		if c.Role == "collie" {
			if bestCollie == nil || (targetN > 0 && idNum(bestCollie.ID) < targetN && cN >= targetN) || cN < idNum(bestCollie.ID) {
				cp := *c
				bestCollie = &cp
			}
		} else if bestOther == nil || cN < idNum(bestOther.ID) {
			cp := *c
			bestOther = &cp
		}
	}
	for _, c := range mem {
		consider(c)
	}
	if bestCollie != nil {
		return bestCollie
	}
	if db != nil {
		const q = `SELECT ` + entryHistoryCols + ` FROM entries ` +
			`WHERE json_valid(data) AND json_extract(data,'$.re.entry') IS NOT NULL ` +
			`AND json_extract(data,'$.re.entry') != '' AND json_extract(data,'$.re.entry') = ? ` +
			`ORDER BY n ASC`
		_ = loadEntryRowsWithN(db, q, func(e *Entry) {
			consider(e)
		}, targetID)
	}
	if bestCollie != nil {
		return bestCollie
	}
	return bestOther
}

// searchResolveTarget mirrors resolveSearchTarget but can walk parents that
// only exist in SQLite (history trimmed from memory).
func (sp *Super) searchResolveTarget(e *Entry, thread string, mem map[string]*Entry) (*Entry, bool) {
	if e == nil || e.ID == "" {
		return nil, false
	}
	if thread != mainThread {
		return e, true
	}
	if !isHiddenMainEntry(e) {
		return e, true
	}
	if e.Role == "event" {
		if reply := findVisibleReplyForHiddenEntry(sp.readDB(), thread, e.ID, mem); reply != nil {
			return reply, true
		}
		return nil, false
	}
	if e.Role != "user" || !e.InPlace || e.Re == nil || e.Re.Entry == "" {
		return nil, false
	}
	seen := map[string]bool{e.ID: true}
	cur := e.Re.Entry
	for cur != "" && !seen[cur] {
		seen[cur] = true
		parent := sp.searchLoadEntry(cur, mem)
		if parent == nil || !entryInThread(parent, thread) {
			return nil, false
		}
		if !isHiddenMainEntry(parent) {
			return parent, true
		}
		if parent.Role == "user" && parent.InPlace && parent.Re != nil && parent.Re.Entry != "" {
			cur = parent.Re.Entry
			continue
		}
		return nil, false
	}
	return nil, false
}

func entrySearchSnippet(e *Entry, terms [][]rune) string {
	clean := cleanSearchText(e, false)
	if len(terms) > 0 {
		if snip, ok := matchTermsSnippet(clean, terms); ok {
			return snip
		}
		full := cleanSearchText(e, true)
		if full != clean {
			if snip, ok := matchTermsSnippet(full, terms); ok {
				return snip
			}
		}
	}
	return clip(oneLine(clean), searchSnippetRunes)
}

func entrySelfMatches(e *Entry, terms [][]rune) bool {
	candidates := []string{cleanSearchText(e, false), cleanSearchText(e, true), e.Topic}
	if e.Pick != nil {
		candidates = append(candidates, e.Pick.Text)
	}
	if len(e.Files) > 0 {
		candidates = append(candidates, strings.Join(e.Files, " "))
	}
	for _, s := range candidates {
		if s == "" {
			continue
		}
		if _, ok := matchTermsSnippet(s, terms); ok {
			return true
		}
		if termsBigramMatch(s, terms) {
			return true
		}
	}
	return false
}

// cjkRuns returns the contiguous CJK runs of a term.
func cjkRuns(rs []rune) [][]rune {
	var out [][]rune
	for i := 0; i < len(rs); {
		if !isCJKRune(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && isCJKRune(rs[j]) {
			j++
		}
		out = append(out, rs[i:j])
		i = j
	}
	return out
}

// termsBigramMatch mirrors the FTS5 bigram fallback: every CJK-bearing term
// counts as matched when at least one of its adjacent bigrams appears in text.
// It keeps quote-only classification aligned with what the fallback recalled.
func termsBigramMatch(text string, terms [][]rune) bool {
	low := toLowerRunes(text)
	sawCJK := false
	for _, term := range terms {
		runs := cjkRuns(term)
		if len(runs) == 0 {
			continue
		}
		sawCJK = true
		matched := false
		for _, run := range runs {
			if len(run) == 1 {
				if runesIndexFold(low, run) >= 0 {
					matched = true
					break
				}
				continue
			}
			for i := 0; i+1 < len(run); i++ {
				if runesIndexFold(low, run[i:i+2]) >= 0 {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return false
		}
	}
	return sawCJK
}

func bodySearchSnippet(body string, terms [][]rune) string {
	clean := oneLine(body)
	if snip, ok := matchTermsSnippet(clean, terms); ok {
		return snip
	}
	return clip(clean, searchSnippetRunes)
}

func (sp *Super) hydrateEntrySearchHit(e *Entry, scope, thread string, terms [][]rune, routeJSON string, score float64, mem map[string]*Entry) (SearchHit, bool) {
	if e == nil || e.ID == "" {
		return SearchHit{}, false
	}
	resolveThread := thread
	if scope == searchScopeAll {
		resolveThread = e.Thread
		if resolveThread == "" {
			resolveThread = mainThread
		}
	}
	target, ok := sp.searchResolveTarget(e, resolveThread, mem)
	if !ok {
		return SearchHit{}, false
	}
	topic := strings.TrimSpace(e.Topic)
	if topic == "" && target != nil && target.ID != e.ID {
		topic = strings.TrimSpace(target.Topic)
	}
	sm := cleanSourceMeta(SourceMeta{Label: e.SourceLabel, URL: e.SourceURL, Handoff: e.SourceHandoff})
	hit := SearchHit{
		ID:            e.ID,
		Role:          e.Role,
		At:            e.At,
		Snippet:       entrySearchSnippet(e, terms),
		Topic:         topic,
		Channel:       cleanSourceChannel(e.Channel),
		SourceLabel:   sm.Label,
		SourceURL:     sm.URL,
		SourceHandoff: sm.Handoff,
		Kind:          searchKindEntry,
		Title:         topic,
		Thread:        e.Thread,
		Score:         score,
	}
	if target != nil && target.ID != e.ID {
		if e.InPlace {
			hit.InPlace = true
		}
		hit.TargetID = target.ID
	}
	if routeJSON != "" && json.Valid([]byte(routeJSON)) {
		hit.Route = json.RawMessage(routeJSON)
	}
	return hit, true
}

// hydrateSearchRows converts raw FTS rows into hits and reports, for each hit,
// the index of the row it came from. Callers use that to advance NextCursor by
// exactly the rows they consumed.
func (sp *Super) hydrateSearchRows(rows []searchRawRow, scope, thread, role string, terms [][]rune, mem map[string]*Entry) ([]SearchHit, []int) {
	out := make([]SearchHit, 0, len(rows))
	srcRows := make([]int, 0, len(rows))
	// Quote-only hits (matched only through re.text) are dropped when the
	// quoted message itself is in the same result set, so a reply never
	// duplicates its parent.
	quoteOnly := map[int]string{}
	entryIDs := map[string]bool{}
	for rowIdx, r := range rows {
		var route map[string]any
		_ = json.Unmarshal([]byte(r.routeJSON), &route)
		at := time.UnixMilli(r.ts)
		switch r.kind {
		case searchKindEntry:
			id := strings.TrimPrefix(r.docID, "entry:")
			e := sp.searchLoadEntry(id, mem)
			if e == nil {
				continue
			}
			if role != "" && e.Role != role {
				continue
			}
			if role == "user" && len(terms) > 0 && e.Re != nil && strings.TrimSpace(e.Re.Text) != "" && !entrySelfMatches(e, terms) {
				continue
			}
			hit, ok := sp.hydrateEntrySearchHit(e, scope, thread, terms, r.routeJSON, r.rank+r.boost, mem)
			if !ok {
				continue
			}
			if e.Re != nil && e.Re.Entry != "" && !entrySelfMatches(e, terms) {
				quoteOnly[len(out)] = e.Re.Entry
			} else {
				entryIDs[e.ID] = true
			}
			out = append(out, hit)
			srcRows = append(srcRows, rowIdx)
		case searchKindWorker, searchKindTopic, searchKindMemory, searchKindDream, searchKindFile:
			hit := SearchHit{
				ID:      r.docID,
				At:      at,
				Snippet: bodySearchSnippet(r.body, terms),
				Kind:    r.kind,
				Title:   r.title,
				Score:   r.rank + r.boost,
			}
			if route != nil {
				if v, ok := route["worker"].(string); ok {
					hit.ID = v
				}
				if v, ok := route["thread"].(string); ok {
					hit.Thread = v
				}
				if r.kind == searchKindTopic {
					if v, ok := route["topic"].(string); ok && v != "" {
						hit.ID = v
					} else if v, ok := route["thread"].(string); ok && v != "" {
						hit.ID = v
					}
				}
				if v, ok := route["path"].(string); ok && (r.kind == searchKindMemory || r.kind == searchKindDream || r.kind == searchKindFile) {
					// Memory uploads it as the navigable file path but keeps the
					// body-derived snippet; files have no body beyond the path.
					hit.ID = v
					if r.kind == searchKindFile {
						hit.Snippet = bodySearchSnippet(v, terms)
					}
				}
			}
			if r.routeJSON != "" && json.Valid([]byte(r.routeJSON)) {
				hit.Route = json.RawMessage(r.routeJSON)
			}
			out = append(out, hit)
			srcRows = append(srcRows, rowIdx)
		}
	}
	if len(quoteOnly) > 0 {
		kept := out[:0]
		keptRows := srcRows[:0]
		for i, hit := range out {
			if parent, ok := quoteOnly[i]; ok && entryIDs[parent] {
				continue
			}
			kept = append(kept, hit)
			keptRows = append(keptRows, srcRows[i])
		}
		out, srcRows = kept, keptRows
	}
	return out, srcRows
}
