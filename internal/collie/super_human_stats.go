package collie

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Read-only anonymous daily human-input counts (`GET /api/stats/human-inputs`).
// Strictly reuses the existing entries table and its entries_at index without
// schema changes, write locks, message bodies, titles, or user identifiers.

const (
	humanInputStatsSchemaVersion = 1
	humanInputStatsDefaultDays   = 7
	humanInputStatsMaxDays       = 90
	// Card picks mutate the target Collie card in place while keeping entries.at
	// at card creation time, so the SQLite scan pads backward by 30 days to catch
	// older cards picked during the requested window.
	humanInputPickLookbackPad = 30 * 24 * time.Hour
)

type humanInputCategory uint8

const (
	humanInputNone humanInputCategory = iota
	humanInputLocalText
	humanInputCardPick
	humanInputExternal
)

type humanInputDayCount struct {
	Date      string `json:"date"`
	LocalText int    `json:"local_text"`
	CardPick  int    `json:"card_pick"`
	External  int    `json:"external"`
	Total     int    `json:"total"`
}

type humanInputTotals struct {
	LocalText int `json:"local_text"`
	CardPick  int `json:"card_pick"`
	External  int `json:"external"`
	Total     int `json:"total"`
}

type humanInputStatsView struct {
	SchemaVersion int                  `json:"schema_version"`
	Days          int                  `json:"days"`
	Timezone      string               `json:"timezone"`
	From          string               `json:"from"`
	To            string               `json:"to"`
	Daily         []humanInputDayCount `json:"daily"`
	Totals        humanInputTotals     `json:"totals"`
}

type humanInputRowMeta struct {
	id                 string
	role               string
	thread             string
	at                 time.Time
	channel            string
	sourceLabel        string
	sourceURL          string
	externalStructQuot bool
	pickState          string
	pickAt             time.Time
}

func (s *Server) superHumanInputStats(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.sup == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "super unavailable"})
		return
	}
	days, err := parseHumanInputStatsDays(r.URL.Query().Get("days"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	now := s.sup.now()
	defaultLoc := now.Location()
	if defaultLoc == nil {
		defaultLoc = time.Local
	}
	loc, err := parseHumanInputStatsLocation(r.URL.Query().Get("tz"), defaultLoc)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	view, err := s.sup.buildHumanInputStats(r.Context(), now, days, loc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to query human input stats"})
		return
	}
	writeJSONETag(w, r, view)
}

func parseHumanInputStatsDays(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return humanInputStatsDefaultDays, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("days must be a positive integer")
	}
	if n > humanInputStatsMaxDays {
		return humanInputStatsMaxDays, nil
	}
	return n, nil
}

func parseHumanInputStatsLocation(raw string, defaultLoc *time.Location) (*time.Location, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "local") {
		if defaultLoc == nil {
			return time.Local, nil
		}
		return defaultLoc, nil
	}
	if len(raw) > 64 {
		return nil, fmt.Errorf("invalid tz")
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return nil, fmt.Errorf("invalid tz")
		}
	}
	if strings.EqualFold(raw, "utc") || strings.EqualFold(raw, "z") {
		return time.UTC, nil
	}
	if loc, ok := parseFixedUTCOffset(raw); ok {
		return loc, nil
	}
	if strings.Contains(raw, "..") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) {
		return nil, fmt.Errorf("invalid tz")
	}
	loc, err := time.LoadLocation(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid tz")
	}
	return loc, nil
}

// parseFixedUTCOffset accepts numeric offsets such as "+08:00", "-05:30",
// "+0800", "+08", "UTC+8", "UTC-05:00", or "GMT+08:00".
func parseFixedUTCOffset(raw string) (*time.Location, bool) {
	s := raw
	upper := strings.ToUpper(s)
	switch {
	case strings.HasPrefix(upper, "UTC"):
		s = s[3:]
	case strings.HasPrefix(upper, "GMT"):
		s = s[3:]
	}
	if s == "" {
		return nil, false
	}
	sign := 0
	switch s[0] {
	case '+':
		sign = 1
	case '-':
		sign = -1
	default:
		return nil, false
	}
	rest := s[1:]
	if rest == "" {
		return nil, false
	}
	var hourStr, minStr string
	if idx := strings.IndexByte(rest, ':'); idx >= 0 {
		hourStr, minStr = rest[:idx], rest[idx+1:]
		if len(hourStr) < 1 || len(hourStr) > 2 || len(minStr) != 2 {
			return nil, false
		}
	} else {
		switch len(rest) {
		case 1, 2:
			hourStr, minStr = rest, "00"
		case 4:
			hourStr, minStr = rest[:2], rest[2:]
		default:
			return nil, false
		}
	}
	for _, ch := range hourStr + minStr {
		if ch < '0' || ch > '9' {
			return nil, false
		}
	}
	hours, err1 := strconv.Atoi(hourStr)
	mins, err2 := strconv.Atoi(minStr)
	if err1 != nil || err2 != nil || mins < 0 || mins > 59 || hours < 0 || hours > 14 {
		return nil, false
	}
	if hours == 14 && mins > 0 {
		return nil, false
	}
	if sign < 0 && (hours > 12 || (hours == 12 && mins > 0)) {
		return nil, false
	}
	offsetSec := sign * (hours*3600 + mins*60)
	if offsetSec == 0 {
		return time.UTC, true
	}
	signChar := '+'
	if sign < 0 {
		signChar = '-'
	}
	name := fmt.Sprintf("UTC%c%02d:%02d", signChar, hours, mins)
	return time.FixedZone(name, offsetSec), true
}

func isExternalEntryThread(thread string) bool {
	thread = strings.TrimSpace(thread)
	if thread == "" || thread == mainThread {
		return false
	}
	return !strings.HasPrefix(thread, "chat:")
}

func isExternalHumanMeta(m humanInputRowMeta) bool {
	return cleanSourceChannel(m.channel) != "" ||
		cleanSourceLabel(m.sourceLabel) != "" ||
		cleanSourceURL(m.sourceURL) != "" ||
		m.externalStructQuot ||
		isExternalEntryThread(m.thread)
}

// classifyHumanInput maps one entry into a mutually exclusive human-input
// category and its effective event timestamp:
//   - local_text: role=="user" without external origin metadata
//   - external:   role=="user" carrying external channel/source/quote/thread metadata
//   - card_pick:  role=="collie" with pick.state=="picked" (counted at pick.at,
//                 falling back to entry.at when pick.at is zero)
//
// System/timer/worker/peer events (role=="event"), ordinary assistant replies,
// and non-pick card states (custom/dismissed/superseded/receded) return
// humanInputNone. Excluding pick.state=="custom" prevents double-counting
// quoted text replies that already produced a role=="user" entry.
func classifyHumanInput(m humanInputRowMeta) (humanInputCategory, time.Time) {
	switch strings.ToLower(strings.TrimSpace(m.role)) {
	case "user":
		if m.at.IsZero() {
			return humanInputNone, time.Time{}
		}
		if isExternalHumanMeta(m) {
			return humanInputExternal, m.at
		}
		return humanInputLocalText, m.at
	case "collie":
		if !strings.EqualFold(strings.TrimSpace(m.pickState), "picked") {
			return humanInputNone, time.Time{}
		}
		at := m.pickAt
		if at.IsZero() {
			at = m.at
		}
		if at.IsZero() {
			return humanInputNone, time.Time{}
		}
		return humanInputCardPick, at
	default:
		return humanInputNone, time.Time{}
	}
}

func humanInputMetaFromEntry(e *Entry) humanInputRowMeta {
	m := humanInputRowMeta{
		id:                 strings.TrimSpace(e.ID),
		role:               e.Role,
		thread:             e.Thread,
		at:                 e.At,
		channel:            e.Channel,
		sourceLabel:        e.SourceLabel,
		sourceURL:          e.SourceURL,
		externalStructQuot: isExternalStructuredQuote(e.Re),
	}
	if e.Pick != nil {
		m.pickState = e.Pick.State
		m.pickAt = e.Pick.At
	}
	return m
}

func parseEntryTimestamp(rawRFC3339 string, fallbackUnix int64) time.Time {
	if s := strings.TrimSpace(rawRFC3339); s != "" {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil && !t.IsZero() {
			return t
		}
	}
	if fallbackUnix > 0 {
		return time.Unix(fallbackUnix, 0).UTC()
	}
	return time.Time{}
}

// localDayStart returns the earliest instant whose calendar date in loc is at
// least (year, month, day). On normal days this is 00:00:00 in loc; on
// midnight spring-forward transitions (e.g. America/Havana, America/Santiago)
// where 00:00 does not exist, Go's time.Date rolls back into the previous day,
// so this locates the exact first instant of the target date (e.g. 01:00:00).
func localDayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	target := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	isOnOrAfterTarget := func(t time.Time) bool {
		ty, tm, td := t.In(loc).Date()
		return !time.Date(ty, tm, td, 0, 0, 0, 0, time.UTC).Before(target)
	}

	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if isOnOrAfterTarget(t) && !isOnOrAfterTarget(t.Add(-time.Second)) {
		return t
	}

	lo := t
	for isOnOrAfterTarget(lo) {
		lo = lo.Add(-time.Hour)
	}
	hi := t
	for !isOnOrAfterTarget(hi) {
		hi = hi.Add(time.Hour)
	}
	loSec, hiSec := lo.Unix(), hi.Unix()
	for loSec+1 < hiSec {
		mid := loSec + (hiSec-loSec)/2
		if isOnOrAfterTarget(time.Unix(mid, 0).In(loc)) {
			hiSec = mid
		} else {
			loSec = mid
		}
	}
	return time.Unix(hiSec, 0).In(loc)
}

func (sp *Super) buildHumanInputStats(ctx context.Context, now time.Time, days int, loc *time.Location) (humanInputStatsView, error) {
	if loc == nil {
		loc = time.Local
	}
	y, m, d := now.In(loc).Date()
	todayCal := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	startCal := todayCal.AddDate(0, 0, -(days - 1))
	endCal := todayCal.AddDate(0, 0, 1)

	windowStart := localDayStart(startCal.Year(), startCal.Month(), startCal.Day(), loc)
	windowEnd := localDayStart(endCal.Year(), endCal.Month(), endCal.Day(), loc)

	daily := make([]humanInputDayCount, days)
	dayIndex := make(map[string]int, days)
	for i := 0; i < days; i++ {
		ds := startCal.AddDate(0, 0, i).Format("2006-01-02")
		daily[i] = humanInputDayCount{Date: ds}
		dayIndex[ds] = i
	}

	view := humanInputStatsView{
		SchemaVersion: humanInputStatsSchemaVersion,
		Days:          days,
		Timezone:      loc.String(),
		From:          daily[0].Date,
		To:            daily[days-1].Date,
		Daily:         daily,
	}

	// Snapshot only lightweight in-memory entry metadata under sp.mu so no I/O
	// happens while holding the lock and unflushed edits take precedence over DB.
	var memMeta []humanInputRowMeta
	var rdb *sql.DB
	sp.mu.Lock()
	if sp.st != nil {
		memMeta = make([]humanInputRowMeta, 0, len(sp.st.Entries))
		for _, e := range sp.st.Entries {
			if e == nil {
				continue
			}
			memMeta = append(memMeta, humanInputMetaFromEntry(e))
		}
	}
	rdb = sp.readDB()
	sp.mu.Unlock()

	seen := make(map[string]bool, len(memMeta))
	record := func(m humanInputRowMeta) {
		cat, at := classifyHumanInput(m)
		if cat == humanInputNone {
			return
		}
		atLoc := at.In(loc)
		if atLoc.Before(windowStart) || !atLoc.Before(windowEnd) {
			return
		}
		idx, ok := dayIndex[atLoc.Format("2006-01-02")]
		if !ok {
			return
		}
		switch cat {
		case humanInputLocalText:
			daily[idx].LocalText++
		case humanInputCardPick:
			daily[idx].CardPick++
		case humanInputExternal:
			daily[idx].External++
		}
	}

	for _, m := range memMeta {
		if m.id != "" {
			if seen[m.id] {
				continue
			}
			seen[m.id] = true
		}
		record(m)
	}

	if rdb != nil {
		if err := queryHumanInputEntryRows(ctx, rdb, windowStart, windowEnd, func(m humanInputRowMeta) {
			if m.id != "" {
				if seen[m.id] {
					return
				}
				seen[m.id] = true
			}
			record(m)
		}); err != nil {
			return humanInputStatsView{}, err
		}
	}

	var totals humanInputTotals
	for i := range daily {
		daily[i].Total = daily[i].LocalText + daily[i].CardPick + daily[i].External
		totals.LocalText += daily[i].LocalText
		totals.CardPick += daily[i].CardPick
		totals.External += daily[i].External
		totals.Total += daily[i].Total
	}
	view.Totals = totals
	return view, nil
}

const humanInputStatsSQL = `SELECT id, at, thread,
	COALESCE(CAST(json_extract(data, '$.at') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.role') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.channel') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.source_label') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.source_url') AS TEXT), ''),
	COALESCE(source_label, ''),
	COALESCE(source_url, ''),
	COALESCE(CAST(json_extract(data, '$.re.entry') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.re.worker') AS TEXT), ''),
	CASE WHEN COALESCE(json_extract(data, '$.re.excerpt'), 0) != 0 THEN 1 ELSE 0 END,
	CASE WHEN trim(COALESCE(CAST(json_extract(data, '$.re.text') AS TEXT), ''), char(9,10,13,32)) != '' THEN 1 ELSE 0 END,
	COALESCE(CAST(json_extract(data, '$.pick.state') AS TEXT), ''),
	COALESCE(CAST(json_extract(data, '$.pick.at') AS TEXT), '')
FROM entries
WHERE at >= ? AND at < ?
  AND (
    (at >= ? AND data LIKE '%"user"%' AND json_valid(data) AND json_extract(data, '$.role') = 'user')
    OR (data LIKE '%"picked"%' AND json_valid(data) AND json_extract(data, '$.role') = 'collie' AND json_extract(data, '$.pick.state') = 'picked')
  )`

// queryHumanInputEntryRows scans only metadata columns from entries using the
// existing entries_at index. No message body, topic title, or sender identifier
// is returned.
func queryHumanInputEntryRows(ctx context.Context, db *sql.DB, windowStart, windowEnd time.Time, into func(humanInputRowMeta)) error {
	pickLower := windowStart.Add(-humanInputPickLookbackPad).Unix()
	userLower := windowStart.Unix()
	upper := windowEnd.Unix()

	rows, err := db.QueryContext(ctx, humanInputStatsSQL, pickLower, upper, userLower)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id, thread, rawAt, role       string
			ch, jsonSL, jsonSU            string
			colSL, colSU                  string
			reEntry, reWorker             string
			reExcerpt, reHasText          int
			pickState, rawPickAt          string
			rowAtUnix                     int64
		)
		if err := rows.Scan(
			&id, &rowAtUnix, &thread,
			&rawAt, &role, &ch,
			&jsonSL, &jsonSU,
			&colSL, &colSU,
			&reEntry, &reWorker,
			&reExcerpt, &reHasText,
			&pickState, &rawPickAt,
		); err != nil {
			return err
		}
		sl := jsonSL
		if strings.TrimSpace(sl) == "" {
			sl = colSL
		}
		su := jsonSU
		if strings.TrimSpace(su) == "" {
			su = colSU
		}
		extStructQuot := reEntry == "" && reWorker == "" && reExcerpt == 0 && reHasText != 0
		into(humanInputRowMeta{
			id:                 strings.TrimSpace(id),
			role:               role,
			thread:             thread,
			at:                 parseEntryTimestamp(rawAt, rowAtUnix),
			channel:            ch,
			sourceLabel:        sl,
			sourceURL:          su,
			externalStructQuot: extStructQuot,
			pickState:          pickState,
			pickAt:             parseEntryTimestamp(rawPickAt, 0),
		})
	}
	return rows.Err()
}
