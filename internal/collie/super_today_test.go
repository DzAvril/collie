package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSuperTodayAggregationCrossDaySummaryArtifactsAndTimers(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	// Deterministic clock: 2026-12-25 14:30:00 local time.
	loc := time.Local
	fixedNow := time.Date(2026, 12, 25, 14, 30, 0, 0, loc)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.mu.Unlock()

	// Create two local deliverable files so artifact titles resolve cleanly.
	tmpDir := t.TempDir()
	reportPath := filepath.Join(tmpDir, "release-audit.md")
	if err := os.WriteFile(reportPath, []byte("# Release Audit Report\nAll checks green.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(tmpDir, "api-spec.json")
	if err := os.WriteFile(specPath, []byte(`{"version":"0.5.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	yesterday := time.Date(2026, 12, 24, 16, 20, 0, 0, loc)
	todayMorning := time.Date(2026, 12, 25, 9, 45, 0, 0, loc)
	todayMidday := time.Date(2026, 12, 25, 11, 15, 0, 0, loc)
	todayAfternoon := time.Date(2026, 12, 25, 14, 10, 0, 0, loc)

	sp.mu.Lock()
	sp.st.Seq = 20
	sp.st.Entries = append(sp.st.Entries,
		// Yesterday's closed/delivered topic (verifies cross-day review and summary isolation).
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Topic: "Legacy Migration", Text: "Finish DB migration dry-run", At: yesterday.Add(-15 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Topic: "Legacy Migration", Re: &Quote{Entry: "e1"}, Text: "**Migration dry-run passed** with zero schema drift. Next step is production cutover.", At: yesterday},

		// Today's active topic WITHOUT explicit summary: latest reply is a short receipt ("收到，马上看"),
		// so high-SNR fallback must pick the earlier substantive reply's cleaned first sentence.
		&Entry{ID: "e3", Role: "user", Thread: mainThread, Topic: "Query Planner", Text: "Check slow index scan", At: todayMorning.Add(-10 * time.Minute)},
		&Entry{ID: "e4", Role: "collie", Thread: mainThread, Topic: "Query Planner", Re: &Quote{Entry: "e3"}, Text: "### Root Cause\n- **Composite index** cut p99 latency from 180ms to 24ms in staging. Full trace attached below.\n```sql\nEXPLAIN SELECT 1;\n```", At: todayMorning},
		&Entry{ID: "e5", Role: "collie", Thread: mainThread, Topic: "Query Planner", Re: &Quote{Entry: "e3"}, Text: "收到，马上看。", At: todayAfternoon},

		// Today's deliverable topic (unclosed, has --file and doc link, no live worker/pending -> lands in done).
		&Entry{ID: "e6", Role: "user", Thread: mainThread, Topic: "Release Audit", Text: "Generate release audit package", At: todayMidday.Add(-20 * time.Minute)},
		&Entry{ID: "e7", Role: "collie", Thread: mainThread, Topic: "Release Audit", Re: &Quote{Entry: "e6"}, Text: "Compiled audit bundle and linked [Design Doc](https://docs.example.com/docs/v051-spec) for review.", Files: []string{reportPath, specPath}, At: todayMidday},

		// Today's closed topic WITH explicit summary set via TopicMeta.
		&Entry{ID: "e8", Role: "user", Thread: mainThread, Topic: "Bench Cleanup", Text: "Prune stale fixtures", At: todayMorning.Add(30 * time.Minute)},
		&Entry{ID: "e9", Role: "collie", Thread: mainThread, Topic: "Bench Cleanup", Re: &Quote{Entry: "e8"}, Text: "Removed 14 obsolete fixtures and updated CI.", At: todayMorning.Add(45 * time.Minute)},
	)
	sp.st.ClosedTopics = map[string]string{
		"bench cleanup": "e9",
	}
	sp.st.TopicMeta = map[string]TopicMeta{
		"bench cleanup": {
			Summary:   "Cleaned 14 stale bench fixtures and verified green CI",
			UpdatedAt: todayMorning.Add(50 * time.Minute).UTC(),
			ClosedAt:  todayMorning.Add(50 * time.Minute).UTC(),
		},
		// Explicit summary updated TODAY on yesterday's topic must NOT leak onto yesterday's view.
		"legacy migration": {
			Summary:   "Follow-up note written on Dec 25",
			UpdatedAt: todayAfternoon.UTC(),
		},
	}
	sp.st.LastReadEntryID = "e4"
	sp.st.TopicReadFloor = "e4"
	sp.st.Timers = []*Timer{
		// Past timer (already before 14:30) -> excluded.
		{ID: "tm1", Spec: "daily 09:00", Text: "Morning standup check", Enabled: true, NextRun: time.Date(2026, 12, 25, 9, 0, 0, 0, loc)},
		// Remaining today timers -> included, sorted ASC.
		{ID: "tm2", Spec: "at 2026-12-25 18:00", Text: "Cut **v0.5.1** release candidate", Topic: "Release Audit", Enabled: true, NextRun: time.Date(2026, 12, 25, 18, 0, 0, 0, loc)},
		{ID: "tm3", Spec: "at 2026-12-25 16:15", Text: "Sync benchmark metrics", Enabled: true, NextRun: time.Date(2026, 12, 25, 16, 15, 0, 0, loc)},
		// Tomorrow timer -> excluded.
		{ID: "tm4", Spec: "daily 09:00", Text: "Tomorrow check", Enabled: true, NextRun: time.Date(2026, 12, 26, 9, 0, 0, 0, loc)},
		// Disabled timer today -> excluded.
		{ID: "tm5", Spec: "at 2026-12-25 17:00", Text: "Disabled job", Enabled: false, NextRun: time.Date(2026, 12, 25, 17, 0, 0, 0, loc)},
		// Card-linked reminder timer today -> excluded.
		{ID: "tm6", Spec: "in 1h", Text: "Remind decision", For: "e7", Enabled: true, NextRun: time.Date(2026, 12, 25, 15, 30, 0, 0, loc)},
		// Non-main-thread timer today -> excluded.
		{ID: "tm7", Spec: "at 2026-12-25 16:45", Text: "Peer follow-up", Thread: "peer:alice", Enabled: true, NextRun: time.Date(2026, 12, 25, 16, 45, 0, 0, loc)},
	}
	sp.mu.Unlock()
	sp.flush()

	// 1. Today's view (default date = 2026-12-25)
	rec := call(http.MethodGet, "/api/super/today", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/super/today = %d: %s", rec.Code, rec.Body.String())
	}
	var today todayView
	if err := json.Unmarshal(rec.Body.Bytes(), &today); err != nil {
		t.Fatalf("unmarshal todayView: %v", err)
	}
	if today.Date != "2026-12-25" || !today.IsToday {
		t.Fatalf("unexpected date/is_today: %+v", today)
	}
	if today.PrevDate != "2026-12-24" {
		t.Fatalf("prev_date = %q, want 2026-12-24", today.PrevDate)
	}
	if today.NextDate != "" {
		t.Fatalf("next_date on today must be empty, got %q", today.NextDate)
	}

	// Recent: only "Query Planner", unread, fallback summary skips "收到，马上看。" and strips Markdown!
	if len(today.Recent) != 1 {
		t.Fatalf("len(today.Recent) = %d, want 1 (%+v)", len(today.Recent), today.Recent)
	}
	r0 := today.Recent[0]
	if r0.Topic != "Query Planner" || r0.LatestID != "e5" || r0.RootID != "e3" {
		t.Fatalf("unexpected recent item: %+v", r0)
	}
	if !r0.Unread || r0.Status != "unread" {
		t.Fatalf("expected unread status on Query Planner, got unread=%v status=%q", r0.Unread, r0.Status)
	}
	if r0.SummarySource != "fallback" {
		t.Fatalf("summary_source = %q, want fallback", r0.SummarySource)
	}
	if strings.Contains(r0.Summary, "收到") || strings.Contains(r0.Summary, "**") || strings.Contains(r0.Summary, "###") {
		t.Fatalf("fallback summary leaked receipt or markdown noise: %q", r0.Summary)
	}
	if !strings.Contains(r0.Summary, "Composite index") {
		t.Fatalf("fallback summary did not extract substantive sentence: %q", r0.Summary)
	}

	// Done: "Release Audit" (artifact) + "Bench Cleanup" (closed + explicit summary).
	if len(today.Done) != 2 {
		t.Fatalf("len(today.Done) = %d, want 2 (%+v)", len(today.Done), today.Done)
	}
	byTopic := map[string]todayTopicItem{}
	for _, it := range today.Done {
		byTopic[it.Topic] = it
	}
	bc, ok := byTopic["Bench Cleanup"]
	if !ok || !bc.Closed || bc.DoneReason != "closed" {
		t.Fatalf("Bench Cleanup missing or wrong done_reason: %+v", bc)
	}
	if bc.SummarySource != "explicit" || bc.Summary != "Cleaned 14 stale bench fixtures and verified green CI" {
		t.Fatalf("explicit summary not preferred on Bench Cleanup: %+v", bc)
	}
	ra, ok := byTopic["Release Audit"]
	if !ok || ra.DoneReason != "artifact" {
		t.Fatalf("Release Audit missing or wrong done_reason: %+v", ra)
	}
	if len(ra.Artifacts) != 3 {
		t.Fatalf("Release Audit artifacts = %d, want 3 (2 files + 1 doc link): %+v", len(ra.Artifacts), ra.Artifacts)
	}

	// Remaining timers: only tm3 (16:15) and tm2 (18:00), in ascending order.
	if len(today.RemainingTimers) != 2 {
		t.Fatalf("len(remaining_timers) = %d, want 2 (%+v)", len(today.RemainingTimers), today.RemainingTimers)
	}
	if today.RemainingTimers[0].ID != "tm3" || today.RemainingTimers[0].Time != "16:15" {
		t.Fatalf("first remaining timer = %+v, want tm3 at 16:15", today.RemainingTimers[0])
	}
	if today.RemainingTimers[1].ID != "tm2" || today.RemainingTimers[1].Time != "18:00" || strings.Contains(today.RemainingTimers[1].Title, "**") {
		t.Fatalf("second remaining timer = %+v, want tm2 at 18:00 with stripped title", today.RemainingTimers[1])
	}
	if today.Stats.WrappedUp || today.Stats.DoneCount != 2 || today.Stats.ArtifactCount != 3 || today.Stats.RemainingTimerCount != 2 {
		t.Fatalf("expected wrapped_up=false while remaining timers & unread exist; got stats: %+v", today.Stats)
	}

	// 1b. ETag 304 Not Modified on unchanged /api/super/today.
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("GET /api/super/today must emit ETag header")
	}
	req304 := httptest.NewRequest(http.MethodGet, "/api/super/today", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	sp.s.superToday(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("GET /api/super/today with matching ETag = %d, want 304", rec304.Code)
	}

	// 2. Yesterday's view (?date=2026-12-24): next_date present, no remaining timers, no future summary leak!
	recY := call(http.MethodGet, "/api/super/today?date=2026-12-24", nil)
	if recY.Code != http.StatusOK {
		t.Fatalf("GET yesterday = %d: %s", recY.Code, recY.Body.String())
	}
	var yday todayView
	if err := json.Unmarshal(recY.Body.Bytes(), &yday); err != nil {
		t.Fatalf("unmarshal yesterday: %v", err)
	}
	if yday.Date != "2026-12-24" || yday.IsToday || yday.PrevDate != "2026-12-23" || yday.NextDate != "2026-12-25" {
		t.Fatalf("unexpected yesterday nav metadata: %+v", yday)
	}
	if len(yday.RemainingTimers) != 0 {
		t.Fatalf("yesterday must have 0 remaining_timers, got %+v", yday.RemainingTimers)
	}
	if len(yday.Recent) != 1 || yday.Recent[0].Topic != "Legacy Migration" {
		t.Fatalf("unexpected yesterday recent: %+v", yday.Recent)
	}
	if yday.Recent[0].SummarySource != "fallback" || strings.Contains(yday.Recent[0].Summary, "Dec 25") {
		t.Fatalf("today's explicit summary must not leak into yesterday: %+v", yday.Recent[0])
	}
	if !strings.Contains(yday.Recent[0].Summary, "Migration dry-run passed") {
		t.Fatalf("unexpected yesterday fallback summary: %q", yday.Recent[0].Summary)
	}

	// 3. Empty day (?date=2026-12-20): all sections empty non-nil slices, wrapped_up=false.
	recE := call(http.MethodGet, "/api/super/today?date=2026-12-20", nil)
	if recE.Code != http.StatusOK {
		t.Fatalf("GET empty day = %d: %s", recE.Code, recE.Body.String())
	}
	var emptyDay todayView
	if err := json.Unmarshal(recE.Body.Bytes(), &emptyDay); err != nil {
		t.Fatalf("unmarshal empty day: %v", err)
	}
	if len(emptyDay.Recent) != 0 || len(emptyDay.Done) != 0 || len(emptyDay.RemainingTimers) != 0 || emptyDay.Stats.WrappedUp {
		t.Fatalf("expected empty day slices and wrapped_up=false, got %+v", emptyDay)
	}

	// 4. Invalid date format -> 400 Bad Request.
	recBad := call(http.MethodGet, "/api/super/today?date=2026/12/25", nil)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("invalid date status = %d, want 400", recBad.Code)
	}
}

func TestReplyAndTopicUpdateSummaryCLIAndPersistence(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	fixedNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.Local)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.mu.Unlock()

	// 1. CLI parseReply parses --summary cleanly.
	body, warn, err := parseReplyWithWarn([]string{"--topic", "Cache Layer", "--summary", "Hit rate rose to 94% in staging", "Full details in benchmark log."}, strings.NewReader(""), true)
	if err != nil {
		t.Fatalf("parseReplyWithWarn: %v", err)
	}
	if warn != "" {
		t.Fatalf("unexpected warn: %q", warn)
	}
	if body["summary"] != "Hit rate rose to 94% in staging" {
		t.Fatalf("parsed summary = %#v, want explicit string", body["summary"])
	}

	// 2. POST /api/super/reply with summary saves TopicMeta and surfaces in GET /api/super/today.
	rec := call(http.MethodPost, "/api/super/reply", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/super/reply = %d: %s", rec.Code, rec.Body.String())
	}
	var replyResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &replyResp); err != nil {
		t.Fatalf("unmarshal reply resp: %v", err)
	}
	if replyResp["summary"] != "Hit rate rose to 94% in staging" {
		t.Fatalf("reply response summary = %#v", replyResp["summary"])
	}

	recToday := call(http.MethodGet, "/api/super/today", nil)
	var tv todayView
	if err := json.Unmarshal(recToday.Body.Bytes(), &tv); err != nil {
		t.Fatalf("unmarshal today: %v", err)
	}
	if len(tv.Recent) != 1 || tv.Recent[0].Summary != "Hit rate rose to 94% in staging" || tv.Recent[0].SummarySource != "explicit" {
		t.Fatalf("reply --summary not reflected in today view: %+v", tv.Recent)
	}

	// 3. CLI `collie topic update` updates and clears summary via HTTP API.
	apiCaller := func(method, path string, payload any) ([]byte, error) {
		r := call(method, path, payload)
		if r.Code >= 400 {
			return nil, context.DeadlineExceeded
		}
		return r.Body.Bytes(), nil
	}
	var out, errOut bytes.Buffer
	if err := runTopicCLI([]string{"update", "Cache Layer", "--summary", "Promoted cache v2 to 100% traffic"}, apiCaller, &out, &errOut); err != nil {
		t.Fatalf("runTopicCLI update: %v (stderr=%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "Promoted cache v2 to 100% traffic") {
		t.Fatalf("unexpected update output: %q", out.String())
	}

	// 4. Close topic with --summary via CLI -> lands in done with updated summary.
	out.Reset()
	if err := runTopicCLI([]string{"close", "Cache Layer", "--summary", "Cache v2 shipped and verified"}, apiCaller, &out, &errOut); err != nil {
		t.Fatalf("runTopicCLI close --summary: %v", err)
	}
	recAfterClose := call(http.MethodGet, "/api/super/today", nil)
	var tvClosed todayView
	if err := json.Unmarshal(recAfterClose.Body.Bytes(), &tvClosed); err != nil {
		t.Fatalf("unmarshal today after close: %v", err)
	}
	if len(tvClosed.Recent) != 0 || len(tvClosed.Done) != 1 {
		t.Fatalf("closed topic should move from recent to done: recent=%+v done=%+v", tvClosed.Recent, tvClosed.Done)
	}
	if tvClosed.Done[0].Summary != "Cache v2 shipped and verified" || !tvClosed.Done[0].Closed {
		t.Fatalf("closed topic summary/state mismatch: %+v", tvClosed.Done[0])
	}

	// 5. Verify SQLite round-trip reload preserves kv.topic_meta cleanly.
	sp.flush()
	reloaded, err := loadState(sp.db, sp.dir)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	if got := reloaded.TopicMeta["cache layer"].Summary; got != "Cache v2 shipped and verified" {
		t.Fatalf("reloaded TopicMeta summary = %q, want persisted summary", got)
	}

	// 6. Clear summary via `collie topic update <topic> --summary ""`.
	out.Reset()
	if err := runTopicCLI([]string{"update", "Cache Layer", "--summary", ""}, apiCaller, &out, &errOut); err != nil {
		t.Fatalf("runTopicCLI clear summary: %v", err)
	}
	if !strings.Contains(out.String(), "Cleared summary") {
		t.Fatalf("unexpected clear output: %q", out.String())
	}
}

func TestTodayActiveWorkOverridesArtifactDoneAndWrappedUp(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	fixedNow := time.Date(2026, 12, 25, 13, 0, 0, 0, time.Local)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Topic: "Live Build", Text: "Run build", At: fixedNow.Add(-20 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Topic: "Live Build", Re: &Quote{Entry: "e1"}, Text: "Uploaded draft spec [Spec](https://docs.example.com/docs/live-spec).", At: fixedNow.Add(-5 * time.Minute)},
	)
	sp.st.Workers["wk-live"] = &Worker{
		Name: "wk-live", Kind: "claude", Status: "working", Topic: "Live Build", OriginEntry: "e1", CreatedAt: fixedNow.Add(-15 * time.Minute),
	}
	sp.mu.Unlock()

	rec := call(http.MethodGet, "/api/super/today", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/super/today = %d: %s", rec.Code, rec.Body.String())
	}
	var tv todayView
	if err := json.Unmarshal(rec.Body.Bytes(), &tv); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Active running worker keeps topic in recent (not duplicated into done) and wrapped_up=false.
	if len(tv.Recent) != 1 || tv.Recent[0].Status != "running" || len(tv.Done) != 0 {
		t.Fatalf("active worker topic must stay in recent only: recent=%+v done=%+v", tv.Recent, tv.Done)
	}
	if tv.Stats.WrappedUp || tv.Stats.ActiveWorkerCount != 1 {
		t.Fatalf("wrapped_up must be false while worker active: %+v", tv.Stats)
	}
}

func TestSuperTodayETag304WrappedUpAndUnreadAlignment(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)
	srv := sp.s

	loc := time.Local
	fixedNow := time.Date(2026, 12, 25, 17, 0, 0, 0, loc)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.st.Seq = 20
	sp.st.Entries = append(sp.st.Entries,
		// Topic A: collie replied e2, then user replied e3 -> latestRole == "user", so unread MUST be false.
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Topic: "User Replied", Text: "Start", At: fixedNow.Add(-90 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Topic: "User Replied", Re: &Quote{Entry: "e1"}, Text: "Ready for review.", At: fixedNow.Add(-80 * time.Minute)},
		&Entry{ID: "e3", Role: "user", Thread: mainThread, Topic: "User Replied", Re: &Quote{Entry: "e2"}, Text: "Thanks, checking now.", At: fixedNow.Add(-70 * time.Minute)},
		// Topic B: collie replied e5 -> unread only when hasReadState && idNum(e5) > cursor.
		&Entry{ID: "e4", Role: "user", Thread: mainThread, Topic: "Collie Replied", Text: "Check build", At: fixedNow.Add(-60 * time.Minute)},
		&Entry{ID: "e5", Role: "collie", Thread: mainThread, Topic: "Collie Replied", Re: &Quote{Entry: "e4"}, Text: "Build artifacts uploaded.", At: fixedNow.Add(-50 * time.Minute)},
		// Topic C: closed today -> lands in done.
		&Entry{ID: "e6", Role: "user", Thread: mainThread, Topic: "Done Item", Text: "Ship patch", At: fixedNow.Add(-40 * time.Minute)},
		&Entry{ID: "e7", Role: "collie", Thread: mainThread, Topic: "Done Item", Re: &Quote{Entry: "e6"}, Text: "Patch merged to main.", At: fixedNow.Add(-30 * time.Minute)},
	)
	sp.st.ClosedTopics = map[string]string{"done item": "e7"}
	sp.st.TopicMeta = map[string]TopicMeta{
		"done item": {Summary: "Patch merged", UpdatedAt: fixedNow.Add(-25 * time.Minute).UTC(), ClosedAt: fixedNow.Add(-25 * time.Minute).UTC()},
	}
	// Fresh DB with NO read state: both recent topics must have unread=false -> wrapped_up=true!
	sp.st.LastReadEntryID = ""
	sp.st.TopicReadFloor = ""
	sp.mu.Unlock()

	rec1 := call(http.MethodGet, "/api/super/today", nil)
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET /api/super/today = %d: %s", rec1.Code, rec1.Body.String())
	}
	var tv1 todayView
	if err := json.Unmarshal(rec1.Body.Bytes(), &tv1); err != nil {
		t.Fatal(err)
	}
	for _, r := range tv1.Recent {
		if r.Unread {
			t.Fatalf("without read state (hasReadState=false), topic %q must not be unread: %+v", r.Topic, r)
		}
	}
	if !tv1.Stats.WrappedUp {
		t.Fatalf("expected wrapped_up=true when done>0 and no unread/pending/workers/timers, got %+v", tv1.Stats)
	}

	// Verify real HTTP ETag 304 Not Modified via srv.superToday.
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("missing ETag header on /api/super/today")
	}
	req304 := httptest.NewRequest(http.MethodGet, "/api/super/today", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	srv.superToday(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match status = %d, want 304 Not Modified", rec304.Code)
	}

	// Establish read state at e1: Topic A latestRole=="user" stays unread=false; Topic B latestRole=="collie" becomes unread=true -> wrapped_up=false.
	sp.mu.Lock()
	sp.st.LastReadEntryID = "e1"
	sp.st.TopicReadFloor = "e1"
	sp.mu.Unlock()

	rec2 := call(http.MethodGet, "/api/super/today", nil)
	var tv2 todayView
	if err := json.Unmarshal(rec2.Body.Bytes(), &tv2); err != nil {
		t.Fatal(err)
	}
	recentByTopic := map[string]todayTopicItem{}
	for _, r := range tv2.Recent {
		recentByTopic[r.Topic] = r
	}
	if recentByTopic["User Replied"].Unread {
		t.Fatalf("topic whose latest chat entry is from user must NOT be unread: %+v", recentByTopic["User Replied"])
	}
	if !recentByTopic["Collie Replied"].Unread || recentByTopic["Collie Replied"].Status != "unread" {
		t.Fatalf("topic whose latest chat entry is from collie > readFloor must be unread: %+v", recentByTopic["Collie Replied"])
	}
	if tv2.Stats.WrappedUp {
		t.Fatalf("wrapped_up must be false while an unread topic exists: %+v", tv2.Stats)
	}
}

func TestSuperTodayColdSQLiteAndLegacyClosedDate(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	loc := time.Local
	fixedNow := time.Date(2026, 12, 25, 16, 0, 0, 0, loc)
	yday := time.Date(2026, 12, 24, 15, 0, 0, 0, loc)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.st.Seq = 10
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Topic: "Cold Legacy", Text: "Old task", At: yday.Add(-10 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Topic: "Cold Legacy", Re: &Quote{Entry: "e1"}, Text: "Finished cold task yesterday.", At: yday},
		&Entry{ID: "e3", Role: "user", Thread: mainThread, Topic: "Cold Today", Text: "Today cold task", At: fixedNow.Add(-20 * time.Minute)},
		&Entry{ID: "e4", Role: "collie", Thread: mainThread, Topic: "Cold Today", Re: &Quote{Entry: "e3"}, Text: "Completed today cold task.", At: fixedNow.Add(-10 * time.Minute)},
	)
	// Legacy closed topic WITHOUT ClosedAt in TopicMeta: closed watermark e2 belongs to Dec 24.
	sp.st.ClosedTopics = map[string]string{"cold legacy": "e2"}
	sp.changedLocked()
	sp.mu.Unlock()
	sp.flush()

	// Evict all entries from RAM to force cold SQLite read path.
	sp.mu.Lock()
	sp.st.Entries = nil
	sp.mu.Unlock()

	recToday := call(http.MethodGet, "/api/super/today", nil)
	if recToday.Code != http.StatusOK {
		t.Fatalf("GET cold today = %d: %s", recToday.Code, recToday.Body.String())
	}
	var tvToday todayView
	if err := json.Unmarshal(recToday.Body.Bytes(), &tvToday); err != nil {
		t.Fatal(err)
	}
	if len(tvToday.Recent) != 1 || tvToday.Recent[0].Topic != "Cold Today" {
		t.Fatalf("expected Cold Today from cold SQLite, got %+v", tvToday.Recent)
	}

	recY := call(http.MethodGet, "/api/super/today?date=2026-12-24", nil)
	var tvY todayView
	if err := json.Unmarshal(recY.Body.Bytes(), &tvY); err != nil {
		t.Fatal(err)
	}
	if len(tvY.Done) != 1 || tvY.Done[0].Topic != "Cold Legacy" || !tvY.Done[0].Closed {
		t.Fatalf("legacy closed topic without ClosedAt should land in done on closedID's day (Dec 24): done=%+v recent=%+v", tvY.Done, tvY.Recent)
	}
	if tvY.Stats.WrappedUp {
		t.Fatalf("historical day must never report wrapped_up=true: %+v", tvY.Stats)
	}

	// Add a Dec 25 non-chat done event on "Cold Legacy" (does not reopen closedID e2) —
	// legacy topic without ClosedAt must NOT be marked closed on Dec 25 since e2's timestamp is Dec 24.
	sp.mu.Lock()
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e5", Role: "event", Tone: "done", Thread: mainThread, Topic: "Cold Legacy", Text: "Cleanup hook ran", At: fixedNow.Add(-5 * time.Minute)},
	)
	sp.mu.Unlock()
	recToday2 := call(http.MethodGet, "/api/super/today", nil)
	var tvToday2 todayView
	if err := json.Unmarshal(recToday2.Body.Bytes(), &tvToday2); err != nil {
		t.Fatal(err)
	}
	for _, it := range tvToday2.Done {
		if it.Topic == "Cold Legacy" && it.Closed {
			t.Fatalf("legacy topic closed on Dec 24 must not appear closed on Dec 25: %+v", it)
		}
	}
}

func TestSuperTodayUntaggedMultiTurnSummaryAndReopen(t *testing.T) {
	t.Parallel()
	sp, _, call := newPendingTestEnv(t)

	fixedNow := time.Date(2026, 12, 25, 15, 0, 0, 0, time.Local)
	sp.mu.Lock()
	sp.nowFn = func() time.Time { return fixedNow }
	sp.st.Seq = 10
	sp.st.Entries = append(sp.st.Entries,
		&Entry{ID: "e1", Role: "user", Thread: mainThread, Text: "Investigate flaky test", At: fixedNow.Add(-40 * time.Minute)},
		&Entry{ID: "e2", Role: "collie", Thread: mainThread, Re: &Quote{Entry: "e1"}, Text: "Reproduced timeout on CI.", At: fixedNow.Add(-35 * time.Minute)},
		&Entry{ID: "e3", Role: "user", Thread: mainThread, Re: &Quote{Entry: "e2"}, Text: "Can we fix the race?", At: fixedNow.Add(-30 * time.Minute)},
	)
	sp.mu.Unlock()

	// Reply to e3 with --summary on untagged multi-turn thread -> must trace back to root e1!
	rec := call(http.MethodPost, "/api/super/reply", map[string]any{
		"re":      "e3",
		"text":    "Replaced wall-clock sleep with channel barrier.",
		"summary": "Eliminated flaky race via channel barrier",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/super/reply = %d: %s", rec.Code, rec.Body.String())
	}
	var rResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rResp); err != nil {
		t.Fatal(err)
	}
	e4ID, _ := rResp["entry"].(string)

	// Non-main-thread untagged reply with --summary must NOT pollute TopicMeta.
	recPeer := call(http.MethodPost, "/api/super/reply", map[string]any{
		"thread":  "sub:worker-aux",
		"text":    "Side-channel note",
		"summary": "Should not pollute main TopicMeta",
	})
	if recPeer.Code != http.StatusOK {
		t.Fatalf("POST side-thread reply = %d: %s", recPeer.Code, recPeer.Body.String())
	}

	sp.mu.Lock()
	if got := sp.st.TopicMeta["e1"].Summary; got != "Eliminated flaky race via channel barrier" {
		sp.mu.Unlock()
		t.Fatalf("TopicMeta[e1].Summary = %q, want traced root summary (meta=%+v)", got, sp.st.TopicMeta)
	}
	if _, wrong := sp.st.TopicMeta["e3"]; wrong {
		sp.mu.Unlock()
		t.Fatalf("TopicMeta must NOT be keyed by mid-chain e3: %+v", sp.st.TopicMeta)
	}
	for k, v := range sp.st.TopicMeta {
		if strings.Contains(v.Summary, "Should not pollute") {
			sp.mu.Unlock()
			t.Fatalf("non-main-thread untagged summary leaked into TopicMeta[%q]=%+v", k, v)
		}
	}
	sp.mu.Unlock()

	// Today view must pick up explicit summary on root e1.
	recT1 := call(http.MethodGet, "/api/super/today", nil)
	var tv1 todayView
	if err := json.Unmarshal(recT1.Body.Bytes(), &tv1); err != nil {
		t.Fatal(err)
	}
	if len(tv1.Recent) != 1 || tv1.Recent[0].RootID != "e1" || tv1.Recent[0].SummarySource != "explicit" || tv1.Recent[0].Summary != "Eliminated flaky race via channel barrier" {
		t.Fatalf("untagged multi-turn explicit summary mismatch: %+v", tv1.Recent)
	}

	// Close untagged thread by rootID e1 (watermark e4ID) -> moves to done.
	sp.mu.Lock()
	sp.st.ClosedTopics = map[string]string{"e1": e4ID}
	m := sp.st.TopicMeta["e1"]
	m.ClosedAt = fixedNow.Add(-15 * time.Minute).UTC()
	sp.st.TopicMeta["e1"] = m
	sp.mu.Unlock()

	recT2 := call(http.MethodGet, "/api/super/today", nil)
	var tv2 todayView
	if err := json.Unmarshal(recT2.Body.Bytes(), &tv2); err != nil {
		t.Fatal(err)
	}
	if len(tv2.Done) != 1 || !tv2.Done[0].Closed || len(tv2.Recent) != 0 {
		t.Fatalf("closed untagged thread must land in done: done=%+v recent=%+v", tv2.Done, tv2.Recent)
	}

	// Newer reply on the untagged thread (re: e4ID) must auto-reopen it (NOT stuck closed:true!).
	sp.mu.Lock()
	e5 := &Entry{ID: sp.st.nextID("e"), Role: "user", Thread: mainThread, Re: &Quote{Entry: e4ID}, Text: "Saw one more edge case", At: fixedNow.Add(-5 * time.Minute)}
	e6 := &Entry{ID: sp.st.nextID("e"), Role: "collie", Thread: mainThread, Re: &Quote{Entry: e5.ID}, Text: "Investigating the second edge case now.", At: fixedNow.Add(-2 * time.Minute)}
	sp.st.Entries = append(sp.st.Entries, e5, e6)
	sp.mu.Unlock()

	recT3 := call(http.MethodGet, "/api/super/today", nil)
	var tv3 todayView
	if err := json.Unmarshal(recT3.Body.Bytes(), &tv3); err != nil {
		t.Fatal(err)
	}
	if len(tv3.Recent) != 1 || tv3.Recent[0].Closed || len(tv3.Done) != 0 {
		t.Fatalf("reopened untagged thread must move back to recent with closed=false: recent=%+v done=%+v", tv3.Recent, tv3.Done)
	}
}

func TestSuperTodayConcurrentTopicMetaWrites(t *testing.T) {
	t.Parallel()
	sp, _, _ := newPendingTestEnv(t)

	const n = 12
	var wg sync.WaitGroup
	errs := make(chan error, n*2)
	for i := 0; i < n; i++ {
		i := i
		topic := "Topic-" + string(rune('A'+i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := sp.UpdateTopicSummary(context.Background(), topic, "Summary for "+topic); err != nil {
				errs <- err
			}
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			altTopic := "ReplyTopic-" + string(rune('A'+i))
			if _, _, _, _, err := sp.postReplyWithRemindAndSummary(mainThread, "Done "+altTopic, "", "", nil, false, nil, SourceMeta{}, false, false, altTopic, "Reply summary "+altTopic, nil, "", "", nil, approvalScope{}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent TopicMeta write failed: %v", err)
	}
	sp.flush()

	sp.mu.Lock()
	for i := 0; i < n; i++ {
		k1 := cleanTopicMetaKey("Topic-" + string(rune('A'+i)))
		k2 := cleanTopicMetaKey("ReplyTopic-" + string(rune('A'+i)))
		if sp.st.TopicMeta[k1].Summary == "" {
			sp.mu.Unlock()
			t.Fatalf("lost UpdateTopicSummary write for %q in RAM: %+v", k1, sp.st.TopicMeta)
		}
		if sp.st.TopicMeta[k2].Summary == "" {
			sp.mu.Unlock()
			t.Fatalf("lost postReply summary write for %q in RAM: %+v", k2, sp.st.TopicMeta)
		}
	}
	sp.mu.Unlock()

	reloaded, err := loadState(sp.db, sp.dir)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	for i := 0; i < n; i++ {
		k1 := cleanTopicMetaKey("Topic-" + string(rune('A'+i)))
		k2 := cleanTopicMetaKey("ReplyTopic-" + string(rune('A'+i)))
		if reloaded.TopicMeta[k1].Summary == "" || reloaded.TopicMeta[k2].Summary == "" {
			t.Fatalf("lost TopicMeta write after SQLite reload for %q/%q", k1, k2)
		}
	}
}

func TestTodayFallbackSummaryAndShortReceiptEdgeCases(t *testing.T) {
	t.Parallel()

	// 1. Angle-bracket math/comparisons must NOT be swallowed by HTML tag stripper.
	if got := extractFirstSentenceSummary("实测 p99 < 20ms，吞吐 > 1000 QPS。", 110); got != "实测 p99 < 20ms，吞吐 > 1000 QPS。" {
		t.Fatalf("comparison operators corrupted: %q", got)
	}
	if got := extractFirstSentenceSummary("<b>Ready</b> and <span class=\"ok\">verified</span>.", 110); got != "Ready and verified." {
		t.Fatalf("HTML tags not stripped cleanly: %q", got)
	}

	// 2. Short receipt filter must NOT swallow real concise outcomes.
	for _, substantive := range []string{"好的，已合并到 main。", "OK, PR merged", "收到，已修复并回归通过", "OK, v0.5.1 tagged"} {
		if isTodayShortReceipt(substantive) {
			t.Fatalf("isTodayShortReceipt falsely skipped substantive outcome %q", substantive)
		}
	}
	for _, receipt := range []string{"收到", "好的", "好的，马上看。", "收到，我来看看", "OK, on it", "Got it, checking"} {
		if !isTodayShortReceipt(receipt) {
			t.Fatalf("isTodayShortReceipt missed pure receipt %q", receipt)
		}
	}

	// 3. Paired italic stripping preserves globs (`*.go`) and multiplication (`2*3*4`, `a * b`).
	if got := extractFirstSentenceSummary("Updated *.go and 2*3*4 with *fast* path.", 110); got != "Updated *.go and 2*3*4 with fast path." {
		t.Fatalf("asterisk handling corrupted globs/math: %q", got)
	}
	if got := extractFirstSentenceSummary("Matched *.go,*.js with a * b.", 110); got != "Matched *.go,*.js with a * b." {
		t.Fatalf("adjacent globs corrupted: %q", got)
	}

	// 4. Relative paths and parenthesized URLs in Markdown links/images.
	if got := extractFirstSentenceSummary("See [Spec](docs/guide_(v2).md) and [Wiki](https://en.wikipedia.org/wiki/Foo_(bar)) now.", 110); got != "See Spec and Wiki now." {
		t.Fatalf("markdown link stripping failed on relative/paren URLs: %q", got)
	}
}

func TestStateBroadcasterDetectsTimerChanges(t *testing.T) {
	t.Parallel()
	sp, _, _ := newPendingTestEnv(t)
	srv := sp.s
	now := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)

	sp.mu.Lock()
	sp.st.Timers = []*Timer{
		{ID: "tm1", Spec: "at 16:00", Text: "First check", Enabled: true, NextRun: now.Add(2 * time.Hour)},
	}
	rev1 := srv.computeSuperUrgentDigestLocked(now)
	stateRev1 := srv.computeSuperStateRevLocked(superExternalSummaries{}, false, "", [16]byte{}, true, "idle", now)

	// Mutating NextRun on the same enabled timer must change both urgent digest & state rev.
	sp.st.Timers[0].NextRun = now.Add(3 * time.Hour)
	rev2 := srv.computeSuperUrgentDigestLocked(now)
	stateRev2 := srv.computeSuperStateRevLocked(superExternalSummaries{}, false, "", [16]byte{}, true, "idle", now)

	// Mutating Text on the same enabled timer must also change both.
	sp.st.Timers[0].Text = "Updated check"
	rev3 := srv.computeSuperUrgentDigestLocked(now)
	stateRev3 := srv.computeSuperStateRevLocked(superExternalSummaries{}, false, "", [16]byte{}, true, "idle", now)
	sp.mu.Unlock()

	if rev1.timersHash == rev2.timersHash || stateRev1.timersHash == stateRev2.timersHash {
		t.Fatalf("changing enabled timer NextRun must invalidate broadcaster/state timer hash")
	}
	if rev2.timersHash == rev3.timersHash || stateRev2.timersHash == stateRev3.timersHash {
		t.Fatalf("changing enabled timer Text must invalidate broadcaster/state timer hash")
	}
}
