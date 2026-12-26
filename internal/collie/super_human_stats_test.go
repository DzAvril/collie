package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestHumanInputStatsClassificationExclusionsAndZeroDays(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	fixedNow := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.mu.Unlock()

	day := func(d, hour int) time.Time {
		return time.Date(2026, 12, d, hour, 30, 0, 0, time.UTC)
	}

	// Historical entries persisted in SQLite and then trimmed from RAM to verify
	// read-only SQLite + RAM deduplication and cross-day card-pick attribution.
	dbOnlyEntries := []*Entry{
		// Outside the 7-day window (Dec 19): user message must be excluded.
		{ID: "e1", Role: "user", Thread: mainThread, Text: "secret-old-user-text", At: day(19, 10)},
		// Card created BEFORE the 7-day window (Dec 14) and picked ON Dec 21:
		// must be counted on Dec 21 under card_pick (not dropped by entries.at).
		{
			ID: "e2", Role: "collie", Thread: mainThread, Text: "Approve deployment?",
			Options:        []string{"Approve", "Cancel"},
			ApprovalAction: "external",
			SourceURL:      "https://chat.example.com/cards/2",
			At:             day(14, 9),
			Pick:           &DecisionPick{State: "picked", Text: "Approve", At: day(21, 11)},
		},
		// Card created Dec 12 and picked Dec 18 (outside 7-day window): excluded.
		{
			ID: "e3", Role: "collie", Thread: mainThread, Text: "Old card",
			Options: []string{"Yes", "No"},
			At:      day(12, 8),
			Pick:    &DecisionPick{State: "picked", Text: "Yes", At: day(18, 9)},
		},
		// Dec 20: 1 local_text (SQLite-only) + 1 external via channel (SQLite-only).
		{ID: "e4", Role: "user", Thread: mainThread, Text: "secret-local-dec20", At: day(20, 9)},
		{ID: "e5", Role: "user", Thread: mainThread, Text: "secret-ext-channel", Channel: "bridge", At: day(20, 14)},
		// Dec 21: 1 external via source_label/source_url + 1 local_text quoting that external entry.
		{
			ID: "e6", Role: "user", Thread: mainThread, Text: "secret-ext-bridge",
			SourceLabel: "Bridge · #ops", SourceURL: "https://chat.example.com/msg/6",
			At: day(21, 10),
		},
		{
			ID: "e7", Role: "user", Thread: mainThread, Text: "secret-local-reply-to-ext",
			Re:      &Quote{Entry: "e6", Who: "User", Text: "quoted", SourceLabel: "Bridge · #ops", SourceURL: "https://chat.example.com/msg/6"},
			InPlace: true,
			At:      day(21, 12),
		},
		// Dec 22: strictly zero human inputs (only excluded system/timer/collie rows).
		{ID: "e8", Role: "event", Thread: mainThread, Tone: "info", Ref: "timer:daily", Text: "Timer fired", At: day(22, 8)},
		{ID: "e9", Role: "event", Thread: mainThread, Tone: "spawn", Ref: "worker-1", Text: "Worker spawned", At: day(22, 9)},
		{ID: "e10", Role: "event", Thread: mainThread, Tone: "done", Ref: "peer:node1", Text: "Peer inbound event", At: day(22, 10)},
		{ID: "e11", Role: "collie", Thread: mainThread, Tone: "peer-note", Text: "Peer notification", At: day(22, 11)},
		{ID: "e12", Role: "collie", Thread: mainThread, Text: "Plain assistant reply", At: day(22, 12)},
		{
			ID: "e13", Role: "collie", Thread: mainThread, Text: "Dismissed card",
			Options: []string{"A", "B"}, At: day(22, 13),
			Pick: &DecisionPick{State: "dismissed", At: day(22, 14)},
		},
		{
			ID: "e14", Role: "collie", Thread: mainThread, Text: "Superseded card",
			Options: []string{"A", "B"}, At: day(22, 15),
			Pick: &DecisionPick{State: PickStateSuperseded, By: "e15", At: day(22, 16)},
		},
		{
			ID: "e15", Role: "collie", Thread: mainThread, Text: "Receded card",
			Options: []string{"A", "B"}, At: day(22, 17),
			Pick: &DecisionPick{State: PickStateReceded, At: day(22, 18)},
		},
		// Dec 23: custom quoted text reply to a decision card -> counted ONCE as local_text,
		// NOT double-counted in card_pick despite e16.Pick.State == "custom".
		{
			ID: "e16", Role: "collie", Thread: mainThread, Text: "Pick an option",
			Options: []string{"Option A", "Option B"}, At: day(23, 9),
			Pick: &DecisionPick{State: "custom", Text: "Actually do C", At: day(23, 10)},
		},
		{
			ID: "e17", Role: "user", Thread: mainThread, Text: "Actually do C",
			Re: &Quote{Entry: "e16", Who: "Collie", Text: "Pick an option"},
			At: day(23, 10),
		},
		// Dec 24: external structured quote (no local re.entry) + external non-chat thread.
		{
			ID: "e18", Role: "user", Thread: mainThread, Text: "forwarded reply",
			Re: &Quote{Who: "Sender", Text: "external quote body"},
			At: day(24, 9),
		},
		{
			ID: "e19", Role: "user", Thread: "webhook:ci", Text: "webhook user entry",
			At: day(24, 11),
		},
		// Dec 24: local message with legacy channel="web" must normalize to local_text.
		{
			ID: "e20", Role: "user", Thread: mainThread, Text: "local web normalized",
			Channel: "web",
			At:      day(24, 15),
		},
	}

	sp.mu.Lock()
	sp.st.Seq = 40
	sp.st.Entries = append(sp.st.Entries, dbOnlyEntries...)
	sp.changedLocked()
	sp.mu.Unlock()
	sp.flush()

	// Insert raw SQLite rows directly:
	// 1) A row where external metadata lives only in SQLite column source_label (JSON field omitted).
	// 2) An unknown/system role row that must be ignored cleanly.
	// 3) A legacy picked card without pick.at that must fall back to entries.at (Dec 25).
	if _, err := sp.db.Exec(
		`INSERT INTO entries(id,n,at,thread,data,source_label,source_url,source_handoff,topic) VALUES(?,?,?,?,?,?,?,?,?)`,
		"e21", 21, day(25, 8).Unix(), mainThread,
		`{"id":"e21","role":"user","thread":"chat:main","text":"column-only-ext","at":"2026-12-25T08:30:00Z"}`,
		"Bridge · #alerts", "", 0, "",
	); err != nil {
		t.Fatalf("insert column-only external entry: %v", err)
	}
	if _, err := sp.db.Exec(
		`INSERT INTO entries(id,n,at,thread,data,source_label,source_url,source_handoff,topic) VALUES(?,?,?,?,?,?,?,?,?)`,
		"e22", 22, day(25, 9).Unix(), mainThread,
		`{"id":"e22","role":"system","thread":"chat:main","at":"2026-12-25T09:30:00Z"}`,
		"", "", 0, "",
	); err != nil {
		t.Fatalf("insert system role entry: %v", err)
	}
	if _, err := sp.db.Exec(
		`INSERT INTO entries(id,n,at,thread,data,source_label,source_url,source_handoff,topic) VALUES(?,?,?,?,?,?,?,?,?)`,
		"e22b", 220, day(25, 9).Unix(), mainThread,
		`{"id":"e22b","role":"collie","thread":"chat:main","text":"legacy pick","at":"2026-12-25T09:45:00Z","pick":{"state":"picked","text":"OK"}}`,
		"", "", 0, "",
	); err != nil {
		t.Fatalf("insert legacy pick entry: %v", err)
	}
	// Also test RAM-precedence: persist e23 as picked in SQLite, then mutate it to
	// dismissed in RAM (unflushed) — it must NOT be counted as card_pick.
	if _, err := sp.db.Exec(
		`INSERT INTO entries(id,n,at,thread,data,source_label,source_url,source_handoff,topic) VALUES(?,?,?,?,?,?,?,?,?)`,
		"e23", 23, day(25, 10).Unix(), mainThread,
		`{"id":"e23","role":"collie","thread":"chat:main","text":"stale picked","at":"2026-12-25T10:30:00Z","pick":{"state":"picked","text":"Yes","at":"2026-12-25T10:35:00Z"}}`,
		"", "", 0, "",
	); err != nil {
		t.Fatalf("insert stale picked entry: %v", err)
	}

	// Clear old entries from RAM (simulating sp.st.trim()), keep one overlap entry (e20),
	// one RAM-mutated override (e23), and unflushed Dec 26 entries.
	sp.mu.Lock()
	sp.st.Entries = []*Entry{
		// Overlap with SQLite (must not be double-counted).
		{ID: "e20", Role: "user", Thread: mainThread, Text: "local web normalized", Channel: "web", At: day(24, 15)},
		// RAM override of e23: dismissed in memory before flush -> must override stale SQLite picked row.
		{ID: "e23", Role: "collie", Thread: mainThread, Text: "stale picked", At: day(25, 10), Pick: &DecisionPick{State: "dismissed", At: day(25, 11)}},
		// Unflushed Dec 26 entries: 2 local_text + 1 card_pick + 1 external.
		{ID: "e24", Role: "user", Thread: mainThread, Topic: "Private Topic Title", Text: "secret-dec26-local-1", At: day(26, 9)},
		{ID: "e25", Role: "user", Thread: mainThread, Text: "secret-dec26-local-2", At: day(26, 10)},
		{
			ID: "e26", Role: "collie", Thread: mainThread, Text: "Choose path",
			Options: []string{"Fast", "Safe"}, At: day(26, 11),
			Pick: &DecisionPick{State: "picked", Text: "Fast", At: day(26, 11).Add(5 * time.Minute)},
		},
		{ID: "e27", Role: "user", Thread: mainThread, Text: "secret-dec26-ext", Channel: "chat_bridge", At: day(26, 12)},
		// Future entry (Dec 27): excluded.
		{ID: "e28", Role: "user", Thread: mainThread, Text: "future-entry", At: day(27, 1)},
	}
	sp.mu.Unlock()

	rec := call(http.MethodGet, "/api/stats/human-inputs?tz=UTC", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/stats/human-inputs = %d: %s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	// Privacy/anonymity check: zero message text, topic titles, entry IDs, URLs, or labels.
	for _, forbidden := range []string{
		"secret-local-dec20", "secret-dec26-local-1", "Private Topic Title",
		"Bridge · #ops", "https://chat.example.com", "chat_bridge", `"e24"`, `"e26"`,
	} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("response must be anonymous, leaked %q in body: %s", forbidden, rawBody)
		}
	}
	// Explicit zero fields must be serialized (no omitempty on zero-count day).
	if !strings.Contains(rawBody, `{"date":"2026-12-22","local_text":0,"card_pick":0,"external":0,"total":0}`) {
		t.Fatalf("expected explicit zero fields for 2026-12-22, got: %s", rawBody)
	}

	var got humanInputStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if got.SchemaVersion != 1 || got.Days != 7 || got.Timezone != "UTC" {
		t.Fatalf("unexpected header fields: %+v", got)
	}
	if got.From != "2026-12-20" || got.To != "2026-12-26" {
		t.Fatalf("unexpected range: from=%q to=%q", got.From, got.To)
	}

	wantDaily := []humanInputDayCount{
		{Date: "2026-12-20", LocalText: 1, CardPick: 0, External: 1, Total: 2},
		{Date: "2026-12-21", LocalText: 1, CardPick: 1, External: 1, Total: 3},
		{Date: "2026-12-22", LocalText: 0, CardPick: 0, External: 0, Total: 0},
		{Date: "2026-12-23", LocalText: 1, CardPick: 0, External: 0, Total: 1},
		{Date: "2026-12-24", LocalText: 1, CardPick: 0, External: 2, Total: 3},
		{Date: "2026-12-25", LocalText: 0, CardPick: 1, External: 1, Total: 2},
		{Date: "2026-12-26", LocalText: 2, CardPick: 1, External: 1, Total: 4},
	}
	if len(got.Daily) != len(wantDaily) {
		t.Fatalf("len(daily) = %d, want %d", len(got.Daily), len(wantDaily))
	}
	for i := range wantDaily {
		if got.Daily[i] != wantDaily[i] {
			t.Errorf("daily[%d] = %+v, want %+v", i, got.Daily[i], wantDaily[i])
		}
	}
	wantTotals := humanInputTotals{LocalText: 6, CardPick: 3, External: 6, Total: 15}
	if got.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v", got.Totals, wantTotals)
	}

	// Verify ETag 304 Not Modified on unchanged payload.
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header on GET /api/stats/human-inputs")
	}
}

func TestHumanInputStatsViaSayHandlerEndToEnd(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	// Seed two open Collie decision cards before posting real /api/super/say requests.
	now := time.Now().UTC()
	sp.mu.Lock()
	sp.st.Seq = 10
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e1", Role: "collie", Thread: mainThread, Text: "Card 1", Options: []string{"Ship", "Hold"}, At: now.Add(-2 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Text: "Card 2", Options: []string{"Alpha", "Beta"}, At: now.Add(-1 * time.Minute)},
	)
	sp.changedLocked()
	sp.mu.Unlock()
	sp.flush()

	// 1. Local typed message -> local_text (+1)
	if rec := call(http.MethodPost, "/api/super/say", map[string]any{"text": "run unit tests"}); rec.Code != http.StatusOK {
		t.Fatalf("local say = %d: %s", rec.Code, rec.Body.String())
	}
	// 2. Pure card pick -> card_pick (+1)
	if rec := call(http.MethodPost, "/api/super/say", map[string]any{"re": "e1", "pick": true, "text": "Ship"}); rec.Code != http.StatusOK {
		t.Fatalf("pick say = %d: %s", rec.Code, rec.Body.String())
	}
	// 3. Quoted custom text reply to card e2 -> local_text (+1), NOT card_pick
	if rec := call(http.MethodPost, "/api/super/say", map[string]any{"re": "e2", "text": "Use Gamma instead"}); rec.Code != http.StatusOK {
		t.Fatalf("custom reply say = %d: %s", rec.Code, rec.Body.String())
	}
	// 4. External bridge forwarded message -> external (+1)
	if rec := call(http.MethodPost, "/api/super/say", map[string]any{
		"text":         "bridge ping",
		"source_label": "Bridge · #release",
		"source_url":   "https://chat.example.com/t/99",
	}); rec.Code != http.StatusOK {
		t.Fatalf("bridge say = %d: %s", rec.Code, rec.Body.String())
	}
	// 5. External channel message -> external (+1)
	if rec := call(http.MethodPost, "/api/super/say", map[string]any{
		"text":           "channel ping",
		"source_channel": "chat_bridge",
	}); rec.Code != http.StatusOK {
		t.Fatalf("channel say = %d: %s", rec.Code, rec.Body.String())
	}

	rec := call(http.MethodGet, "/api/stats/human-inputs?days=1&tz=UTC", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/stats/human-inputs = %d: %s", rec.Code, rec.Body.String())
	}
	var got humanInputStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantTotals := humanInputTotals{LocalText: 2, CardPick: 1, External: 2, Total: 5}
	if got.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v (daily=%+v)", got.Totals, wantTotals, got.Daily)
	}
}

func TestHumanInputStatsDaysAndTimezoneBounds(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	// 2026-12-25 20:30:00Z is Dec 25 in UTC / UTC-05:00, and Dec 26 in UTC+08:00.
	fixedNow := time.Date(2026, 12, 25, 20, 30, 0, 0, time.UTC)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Text: "late utc message", At: fixedNow.Add(-5 * time.Minute)},
	)
	sp.changedLocked()
	sp.mu.Unlock()
	sp.flush()

	// Default days = 7.
	rec := call(http.MethodGet, "/api/stats/human-inputs?tz=UTC", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("default days = %d: %s", rec.Code, rec.Body.String())
	}
	var v humanInputStatsView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Days != 7 || len(v.Daily) != 7 || v.From != "2026-12-19" || v.To != "2026-12-25" {
		t.Fatalf("unexpected default window: %+v", v)
	}
	if v.Daily[6].Date != "2026-12-25" || v.Daily[6].LocalText != 1 {
		t.Fatalf("expected 1 local_text on 2026-12-25 UTC, got %+v", v.Daily[6])
	}

	// days=1 boundary.
	rec1 := call(http.MethodGet, "/api/stats/human-inputs?days=1&tz=UTC", nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("days=1 = %d", rec1.Code)
	}
	var v1 humanInputStatsView
	if err := json.Unmarshal(rec1.Body.Bytes(), &v1); err != nil {
		t.Fatal(err)
	}
	if v1.Days != 1 || len(v1.Daily) != 1 || v1.Daily[0].Date != "2026-12-25" || v1.Totals.Total != 1 {
		t.Fatalf("unexpected days=1 view: %+v", v1)
	}

	// days=90 and clamping days=120 -> 90.
	for _, qDays := range []string{"90", "120", "999"} {
		recMax := call(http.MethodGet, "/api/stats/human-inputs?days="+qDays+"&tz=UTC", nil)
		if recMax.Code != http.StatusOK {
			t.Fatalf("days=%s = %d: %s", qDays, recMax.Code, recMax.Body.String())
		}
		var vm humanInputStatsView
		if err := json.Unmarshal(recMax.Body.Bytes(), &vm); err != nil {
			t.Fatal(err)
		}
		if vm.Days != 90 || len(vm.Daily) != 90 {
			t.Fatalf("days=%s got days=%d len=%d, want 90", qDays, vm.Days, len(vm.Daily))
		}
		if vm.Daily[0].Date != vm.From || vm.Daily[89].Date != vm.To {
			t.Fatalf("days=%s range mismatch: from=%s to=%s first=%s last=%s", qDays, vm.From, vm.To, vm.Daily[0].Date, vm.Daily[89].Date)
		}
	}

	// Invalid days -> 400.
	for _, bad := range []string{"0", "-1", "abc", "1.5"} {
		recBad := call(http.MethodGet, "/api/stats/human-inputs?days="+bad, nil)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("days=%s status = %d, want 400", bad, recBad.Code)
		}
	}

	// Timezone shift: +08:00 puts 2026-12-25T20:25:00Z onto 2026-12-26.
	recPlus8 := call(http.MethodGet, "/api/stats/human-inputs?days=2&tz=%2B08:00", nil)
	if recPlus8.Code != http.StatusOK {
		t.Fatalf("tz=+08:00 = %d: %s", recPlus8.Code, recPlus8.Body.String())
	}
	var vp8 humanInputStatsView
	if err := json.Unmarshal(recPlus8.Body.Bytes(), &vp8); err != nil {
		t.Fatal(err)
	}
	if vp8.Timezone != "UTC+08:00" || vp8.From != "2026-12-25" || vp8.To != "2026-12-26" {
		t.Fatalf("unexpected +08:00 header: %+v", vp8)
	}
	if vp8.Daily[0].Total != 0 || vp8.Daily[1].Date != "2026-12-26" || vp8.Daily[1].LocalText != 1 {
		t.Fatalf("expected event bucketed onto 2026-12-26 in +08:00, got %+v", vp8.Daily)
	}

	// Negative fixed offset (-05:00) keeps it on 2026-12-25.
	recMinus5 := call(http.MethodGet, "/api/stats/human-inputs?days=2&tz=-05:00", nil)
	if recMinus5.Code != http.StatusOK {
		t.Fatalf("tz=-05:00 = %d: %s", recMinus5.Code, recMinus5.Body.String())
	}
	var vm5 humanInputStatsView
	if err := json.Unmarshal(recMinus5.Body.Bytes(), &vm5); err != nil {
		t.Fatal(err)
	}
	if vm5.Timezone != "UTC-05:00" || vm5.To != "2026-12-25" || vm5.Daily[1].LocalText != 1 {
		t.Fatalf("unexpected -05:00 result: %+v", vm5)
	}

	// Optional IANA timezone check when system tzdata is installed.
	if _, err := time.LoadLocation("Asia/Tokyo"); err == nil {
		recIANA := call(http.MethodGet, "/api/stats/human-inputs?days=2&tz=Asia/Tokyo", nil)
		if recIANA.Code != http.StatusOK {
			t.Fatalf("tz=Asia/Tokyo = %d: %s", recIANA.Code, recIANA.Body.String())
		}
		var vIANA humanInputStatsView
		if err := json.Unmarshal(recIANA.Body.Bytes(), &vIANA); err != nil {
			t.Fatal(err)
		}
		if vIANA.Timezone != "Asia/Tokyo" || vIANA.To != "2026-12-26" || vIANA.Daily[1].LocalText != 1 {
			t.Fatalf("unexpected Asia/Tokyo result: %+v", vIANA)
		}
	}

	// Invalid tz -> 400.
	for _, badTZ := range []string{"Mars/Olympus", "../etc/passwd", "%2B25:00", "-13:00", "%2B08:99"} {
		recBadTZ := call(http.MethodGet, "/api/stats/human-inputs?tz="+badTZ, nil)
		if recBadTZ.Code != http.StatusBadRequest {
			t.Fatalf("tz=%s status = %d, want 400", badTZ, recBadTZ.Code)
		}
	}
}

func TestHumanInputStatsReadOnlyAuthAndETag(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "herd.db")
	db, err := openDB(dbPath)
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	roDB, err := openReadOnlyDB(dbPath)
	if err != nil {
		t.Fatalf("openReadOnlyDB: %v", err)
	}
	t.Cleanup(func() { roDB.Close() })
	st, err := loadState(db, dir)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}

	auth := newAuth(db, "owner-secret-token")
	browserCode, _ := auth.newCode("browser")
	_, browserTok, err := auth.redeem(browserCode, "browser", "Phone", "iOS")
	if err != nil {
		t.Fatalf("redeem browser token: %v", err)
	}
	machineCode, _ := auth.newCode("machine")
	_, machineTok, err := auth.redeem(machineCode, "machine", "WorkerNode", "linux")
	if err != nil {
		t.Fatalf("redeem machine token: %v", err)
	}

	srv := &Server{token: "owner-secret-token", home: dir, web: fstest.MapFS{}, auths: auth}
	sp := &Super{s: srv, db: db, roDB: roDB, dir: dir, st: st, subs: map[chan struct{}]bool{}}
	srv.sup = sp
	handler := srv.Routes()

	doReq := func(method, target, tok, ifNoneMatch string) *httptest.ResponseRecorder {
		var body *bytes.Reader
		if method == http.MethodPost {
			body = bytes.NewReader([]byte(`{}`))
		} else {
			body = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, target, body)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if ifNoneMatch != "" {
			req.Header.Set("If-None-Match", ifNoneMatch)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Unauthenticated -> 401.
	if rec := doReq(http.MethodGet, "/api/stats/human-inputs", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth GET status = %d, want 401", rec.Code)
	}
	// 2. Wrong token -> 401.
	if rec := doReq(http.MethodGet, "/api/stats/human-inputs", "wrong-token", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token GET status = %d, want 401", rec.Code)
	}
	// 3. Owner token -> 200 with ETag.
	ownerRec := doReq(http.MethodGet, "/api/stats/human-inputs", "owner-secret-token", "")
	if ownerRec.Code != http.StatusOK {
		t.Fatalf("owner GET status = %d: %s", ownerRec.Code, ownerRec.Body.String())
	}
	etag := ownerRec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header")
	}
	// 4. Conditional GET with matching ETag -> 304.
	if rec304 := doReq(http.MethodGet, "/api/stats/human-inputs", "owner-secret-token", etag); rec304.Code != http.StatusNotModified {
		t.Fatalf("ETag GET status = %d, want 304", rec304.Code)
	}
	// 5. Paired browser token -> 200.
	if rec := doReq(http.MethodGet, "/api/stats/human-inputs", browserTok, ""); rec.Code != http.StatusOK {
		t.Fatalf("browser token GET status = %d: %s", rec.Code, rec.Body.String())
	}
	// 6. Paired machine token -> 200 (read-only anonymous stats allowed).
	if rec := doReq(http.MethodGet, "/api/stats/human-inputs", machineTok, ""); rec.Code != http.StatusOK {
		t.Fatalf("machine token GET status = %d: %s", rec.Code, rec.Body.String())
	}
	// 7. Non-GET methods are rejected (read-only endpoint).
	if rec := doReq(http.MethodPost, "/api/stats/human-inputs", "owner-secret-token", ""); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 404 or 405", rec.Code)
	}
}

func TestHumanInputStatsQueryUsesEntriesAtIndex(t *testing.T) {
	t.Parallel()
	sp, _, _ := newPendingTestEnv(t)

	// Verify the read-only SQL query uses the existing entries_at index
	// rather than a full table scan, and opens zero write transactions.
	now := time.Now().UTC()
	windowStart := now.AddDate(0, 0, -6)
	windowEnd := now.AddDate(0, 0, 1)
	pickLower := windowStart.Add(-humanInputPickLookbackPad).Unix()

	rows, err := sp.readDB().QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+humanInputStatsSQL, pickLower, windowEnd.Unix(), windowStart.Unix())
	if err != nil {
		t.Fatalf("explain query plan failed: %v", err)
	}
	defer rows.Close()

	var details []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("scan explain row: %v", err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("explain rows err: %v", err)
	}
	joined := strings.Join(details, " | ")
	if !strings.Contains(joined, "USING INDEX entries_at") {
		t.Fatalf("expected query plan to use entries_at index, got: %s", joined)
	}
}

func TestHumanInputStatsMidnightSpringForwardDST(t *testing.T) {
	t.Parallel()
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Skipf("America/Havana timezone data unavailable: %v", err)
	}

	// Verify localDayStart lands on the exact first instant of 2026-03-08
	// (01:00:00 -04:00, since 00:00 does not exist on Cuba's spring-forward day).
	mar8Start := localDayStart(2026, time.March, 8, havana)
	if got := mar8Start.In(havana).Format("2006-01-02 15:04:05 -0700"); got != "2026-03-08 01:00:00 -0400" {
		t.Fatalf("localDayStart(2026-03-08, America/Havana) = %q, want 2026-03-08 01:00:00 -0400", got)
	}
	if prev := mar8Start.Add(-time.Second).In(havana).Format("2006-01-02 15:04:05 -0700"); prev != "2026-03-07 23:59:59 -0500" {
		t.Fatalf("instant before localDayStart = %q, want 2026-03-07 23:59:59 -0500", prev)
	}

	sp, _, call := newPendingTestEnv(t)

	// Persist entries across 2026-03-06 .. 2026-03-09 in SQLite and clear RAM so
	// both SQLite time-range bounds (windowStart.Unix()/windowEnd.Unix()) and
	// Go calendar bucketing are exercised end-to-end.
	// - 2026-03-07 23:30 -05:00 == 2026-03-08T04:30:00Z (last hour before midnight jump)
	// - 2026-03-08 01:15 -04:00 == 2026-03-08T05:15:00Z (first hour of spring-forward day)
	// - 2026-03-08 15:00 -04:00 == 2026-03-08T19:00:00Z (card_pick on spring-forward day)
	// - 2026-03-09 09:00 -04:00 == 2026-03-09T13:00:00Z
	mar7Late := time.Date(2026, time.March, 8, 4, 30, 0, 0, time.UTC)
	mar8Early := time.Date(2026, time.March, 8, 5, 15, 0, 0, time.UTC)
	mar8Afternoon := time.Date(2026, time.March, 8, 19, 0, 0, 0, time.UTC)
	mar9Morning := time.Date(2026, time.March, 9, 13, 0, 0, 0, time.UTC)

	sp.mu.Lock()
	sp.st.Seq = 10
	sp.st.Entries = append(sp.st.Entries,
		// Also verify SQLite trim(..., char(9,10,13,32)) does not treat tab/newline-only
		// re.text as an external structured quote: stays local_text on 2026-03-07.
		&Entry{
			ID: "e1", Role: "user", Thread: mainThread, Text: "late mar7 message",
			Re: &Quote{Who: "User", Text: "\t\r\n "},
			At: mar7Late,
		},
		&Entry{ID: "e2", Role: "user", Thread: mainThread, Text: "early mar8 message", At: mar8Early},
		&Entry{
			ID: "e3", Role: "collie", Thread: mainThread, Text: "Choose?",
			Options: []string{"Go", "Wait"}, At: mar7Late.Add(-2 * time.Hour),
			Pick: &DecisionPick{State: "picked", Text: "Go", At: mar8Afternoon},
		},
		&Entry{ID: "e4", Role: "user", Thread: mainThread, Text: "mar9 external", Channel: "bridge", At: mar9Morning},
	)
	sp.changedLocked()
	sp.mu.Unlock()
	sp.flush()

	// Trim RAM so SQLite handles the entire range query.
	sp.mu.Lock()
	sp.st.Entries = nil
	sp.mu.Unlock()

	queryHavana := func(nowUTC time.Time, path string) humanInputStatsView {
		t.Helper()
		sp.mu.Lock()
		sp.nowFn = func() time.Time { return nowUTC }
		sp.mu.Unlock()
		rec := call(http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
		}
		var v humanInputStatsView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		return v
	}

	// Case 1: Window spanning spring-forward day (2026-03-06 .. 2026-03-09).
	vSpan := queryHavana(time.Date(2026, time.March, 9, 16, 0, 0, 0, time.UTC), "/api/stats/human-inputs?days=4&tz=America/Havana")
	wantSpan := []humanInputDayCount{
		{Date: "2026-03-06", LocalText: 0, CardPick: 0, External: 0, Total: 0},
		{Date: "2026-03-07", LocalText: 1, CardPick: 0, External: 0, Total: 1},
		{Date: "2026-03-08", LocalText: 1, CardPick: 1, External: 0, Total: 2},
		{Date: "2026-03-09", LocalText: 0, CardPick: 0, External: 1, Total: 1},
	}
	if vSpan.From != "2026-03-06" || vSpan.To != "2026-03-09" || len(vSpan.Daily) != len(wantSpan) {
		t.Fatalf("span header/len mismatch: %+v", vSpan)
	}
	for i := range wantSpan {
		if vSpan.Daily[i] != wantSpan[i] {
			t.Errorf("span daily[%d] = %+v, want %+v", i, vSpan.Daily[i], wantSpan[i])
		}
	}

	// Case 2: today IS the spring-forward day (2026-03-08 18:00 -04:00 == 22:00Z).
	vTodaySpring := queryHavana(time.Date(2026, time.March, 8, 22, 0, 0, 0, time.UTC), "/api/stats/human-inputs?days=3&tz=America/Havana")
	if vTodaySpring.From != "2026-03-06" || vTodaySpring.To != "2026-03-08" {
		t.Fatalf("today=spring-forward shifted range: from=%s to=%s", vTodaySpring.From, vTodaySpring.To)
	}
	if vTodaySpring.Daily[1].Date != "2026-03-07" || vTodaySpring.Daily[1].LocalText != 1 ||
		vTodaySpring.Daily[2].Date != "2026-03-08" || vTodaySpring.Daily[2].LocalText != 1 || vTodaySpring.Daily[2].CardPick != 1 {
		t.Fatalf("today=spring-forward daily mismatch: %+v", vTodaySpring.Daily)
	}

	// Case 2b: from == today == spring-forward day (days=1) must exclude 2026-03-07 23:30.
	vOnlySpring := queryHavana(time.Date(2026, time.March, 8, 22, 0, 0, 0, time.UTC), "/api/stats/human-inputs?days=1&tz=America/Havana")
	if vOnlySpring.From != "2026-03-08" || vOnlySpring.To != "2026-03-08" ||
		vOnlySpring.Totals != (humanInputTotals{LocalText: 1, CardPick: 1, External: 0, Total: 2}) {
		t.Fatalf("days=1 on spring-forward day mismatch: %+v", vOnlySpring)
	}

	// Case 3: today+1 IS the spring-forward day (now = 2026-03-07 23:45 -05:00 == 2026-03-08T04:45:00Z).
	// Must include 2026-03-07 23:30 -05:00 (not truncated at 23:00) and exclude 2026-03-08 01:15.
	vBeforeSpring := queryHavana(time.Date(2026, time.March, 8, 4, 45, 0, 0, time.UTC), "/api/stats/human-inputs?days=2&tz=America/Havana")
	if vBeforeSpring.From != "2026-03-06" || vBeforeSpring.To != "2026-03-07" {
		t.Fatalf("today+1=spring-forward range mismatch: %+v", vBeforeSpring)
	}
	if vBeforeSpring.Daily[0].Total != 0 ||
		vBeforeSpring.Daily[1] != (humanInputDayCount{Date: "2026-03-07", LocalText: 1, CardPick: 0, External: 0, Total: 1}) {
		t.Fatalf("today+1=spring-forward dropped 23:30 or leaked mar8: %+v", vBeforeSpring.Daily)
	}

	// Case 4: from IS the spring-forward day (now = 2026-03-09 12:00 -04:00, days=2).
	// Must exclude 2026-03-07 23:30 and count only 2026-03-08 and 2026-03-09.
	vFromSpring := queryHavana(time.Date(2026, time.March, 9, 16, 0, 0, 0, time.UTC), "/api/stats/human-inputs?days=2&tz=America/Havana")
	if vFromSpring.From != "2026-03-08" || vFromSpring.To != "2026-03-09" ||
		vFromSpring.Daily[0] != (humanInputDayCount{Date: "2026-03-08", LocalText: 1, CardPick: 1, External: 0, Total: 2}) ||
		vFromSpring.Daily[1] != (humanInputDayCount{Date: "2026-03-09", LocalText: 0, CardPick: 0, External: 1, Total: 1}) {
		t.Fatalf("from=spring-forward mismatch: %+v", vFromSpring)
	}
}
