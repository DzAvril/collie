package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	if !today.Stats.WrappedUp || today.Stats.DoneCount != 2 || today.Stats.ArtifactCount != 3 {
		t.Fatalf("unexpected stats: %+v", today.Stats)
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
