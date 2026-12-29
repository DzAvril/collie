package collie

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

func TestShortUnnamedTopicFilterInSuperTopics(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 30, 0, 15, 0, 0, time.UTC)

	t.Run("settled 1-2 msg unnamed Q&A filtered out of Topics while preserving Threads, timeline, drawer, and search", func(t *testing.T) {
		t.Parallel()
		env := newTopicPinTestEnv(t)
		sp := env.sp
		sp.nowFn = func() time.Time { return now }

		sp.mu.Lock()
		add := func(role, topic, text, parent string, opts []string, age time.Duration) *Entry {
			e := &Entry{
				ID:      sp.st.nextID("e"),
				Role:    role,
				Thread:  mainThread,
				Topic:   topic,
				Text:    text,
				Options: opts,
				At:      now.Add(-age),
			}
			if parent != "" {
				e.Re = &Quote{Entry: parent}
			}
			sp.st.Entries = append(sp.st.Entries, e)
			return e
		}

		// Baseline read watermark earlier than all test conversations so even
		// unread finished short unnamed exchanges are verified as filtered.
		base := add("user", "", "earlier baseline", "", nil, 60*time.Minute)
		sp.st.LastReadEntryID = base.ID
		sp.st.TopicReadFloor = base.ID

		// 1) Finished 2-msg (1 Q + 1 A) unnamed exchange -> MUST be filtered from Topics, kept in Threads/Entries/Search/Drawer.
		qaQ := add("user", "", "quick question zebra-short-qa-question", "", nil, 25*time.Minute)
		qaA := add("collie", "", "quick answer zebra-short-qa-answer", qaQ.ID, nil, 24*time.Minute)

		// 2) Finished 2-msg unnamed exchange with an ENDED worker -> MUST be filtered from Topics, kept in Threads.
		endedWkQ := add("user", "", "check one-off status", "", nil, 22*time.Minute)
		endedWkA := add("collie", "", "one-off check finished", endedWkQ.ID, nil, 21*time.Minute)
		sp.st.Workers["wk-ended-short"] = &Worker{
			Name:        "wk-ended-short",
			Thread:      mainThread,
			OriginEntry: endedWkQ.ID,
			Status:      workerStatusDone,
			Ended:       true,
			CreatedAt:   now.Add(-22 * time.Minute),
			EndedAt:     now.Add(-21 * time.Minute),
		}

		// 3) Standalone 1-msg unnamed Collie reply -> MUST be filtered from Topics.
		soloCollie := add("collie", "", "standalone brief acknowledgement", "", nil, 20*time.Minute)

		// 4) Named 2-msg topic -> MUST stay in Topics.
		named2Q := add("user", "Release Check", "verify tag v0.5.3", "", nil, 18*time.Minute)
		named2A := add("collie", "Release Check", "tag looks clean", named2Q.ID, nil, 17*time.Minute)

		// 5) Named 1-msg topic -> MUST stay in Topics.
		named1 := add("collie", "Build Digest", "nightly build passed", "", nil, 16*time.Minute)

		// 6) Multi-turn unnamed thread (>= 3 messages) -> MUST stay in Topics.
		multi1 := add("user", "", "discuss cache eviction plan", "", nil, 15*time.Minute)
		multi2 := add("collie", "", "we can cap entries by age", multi1.ID, nil, 14*time.Minute)
		multi3 := add("user", "", "sounds good, let's check memory impact", multi2.ID, nil, 13*time.Minute)

		// 7) 2-msg unnamed thread with a LIVE working worker -> MUST stay in Topics.
		liveWkQ := add("user", "", "investigate flaky test", "", nil, 12*time.Minute)
		_ = add("collie", "", "dispatched wk-live-short", liveWkQ.ID, nil, 11*time.Minute)
		sp.st.Workers["wk-live-short"] = &Worker{
			Name:        "wk-live-short",
			Thread:      mainThread,
			OriginEntry: liveWkQ.ID,
			Status:      workerStatusWorking,
			CreatedAt:   now.Add(-11 * time.Minute),
		}

		// 8) 2-msg unnamed thread with an in-flight starting worker -> MUST stay in Topics.
		startWkQ := add("user", "", "prepare release notes", "", nil, 10*time.Minute)
		_ = add("collie", "", "starting wk-start-short", startWkQ.ID, nil, 9*time.Minute)
		sp.st.Workers["wk-start-short"] = &Worker{
			Name:        "wk-start-short",
			Thread:      mainThread,
			OriginEntry: startWkQ.ID,
			Status:      workerStatusStarting,
			CreatedAt:   now.Add(-9 * time.Minute),
		}

		// 9) 2-msg unnamed thread with an open --opt decision card -> MUST stay in Topics.
		optQ := add("user", "", "should we switch default port", "", nil, 8*time.Minute)
		_ = add("collie", "", "pick an option for port", optQ.ID, []string{"Keep", "Change"}, 7*time.Minute)

		// 10) 2-msg unnamed thread pinned by root ID -> MUST stay in Topics.
		pinQ := add("user", "", "keep this short note pinned", "", nil, 6*time.Minute)
		_ = add("collie", "", "noted for reference", pinQ.ID, nil, 5*time.Minute)
		sp.st.PinnedTopics = []string{pinQ.ID}

		sp.changedLocked()
		sp.mu.Unlock()
		if err := sp.flushErr(); err != nil {
			t.Fatal(err)
		}

		rec := env.call(http.MethodGet, "/api/super", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/super status=%d body=%s", rec.Code, rec.Body.String())
		}
		var snap superView
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatalf("decode /api/super: %v", err)
		}

		topicByRoot := make(map[string]SuperTopicView, len(snap.Topics))
		for _, tp := range snap.Topics {
			topicByRoot[tp.RootID] = tp
		}
		threadByRoot := make(map[string]SuperTopicView, len(snap.Threads))
		for _, th := range snap.Threads {
			threadByRoot[th.RootID] = th
		}

		// Filtered out of Notebook Topics:
		for _, filteredRoot := range []string{qaQ.ID, endedWkQ.ID, soloCollie.ID} {
			if tp, found := topicByRoot[filteredRoot]; found {
				t.Fatalf("settled short unnamed %s must be excluded from snap.Topics, got %+v", filteredRoot, tp)
			}
		}

		// 2-msg reply chains preserved in snap.Threads (reply chain intact):
		for _, pair := range []struct{ root, latest string }{
			{qaQ.ID, qaA.ID},
			{endedWkQ.ID, endedWkA.ID},
		} {
			th, ok := threadByRoot[pair.root]
			if !ok {
				t.Fatalf("filtered 2-msg exchange %s->%s must stay in snap.Threads", pair.root, pair.latest)
			}
			if th.LatestID != pair.latest || th.TotalCount != 2 || th.ParentIDs[pair.latest] != pair.root {
				t.Fatalf("snap.Threads entry for %s corrupted: %+v", pair.root, th)
			}
		}

		// Main timeline Entries remain 100% lossless:
		entryIDs := make(map[string]bool, len(snap.Entries))
		for _, e := range snap.Entries {
			entryIDs[e.ID] = true
		}
		for _, id := range []string{qaQ.ID, qaA.ID, soloCollie.ID} {
			if !entryIDs[id] {
				t.Fatalf("main-chat timeline missing entry %s", id)
			}
		}

		// Kept in Notebook Topics (zero false-positive filtering):
		for _, wantRoot := range []string{named2Q.ID, named1.ID, multi1.ID, liveWkQ.ID, startWkQ.ID, optQ.ID, pinQ.ID} {
			if _, ok := topicByRoot[wantRoot]; !ok {
				t.Fatalf("expected %s to remain in snap.Topics, got roots=%v", wantRoot, topicRoots(snap.Topics))
			}
		}
		if tp := topicByRoot[named2Q.ID]; tp.Topic != "Release Check" || tp.LatestID != named2A.ID || tp.TotalCount != 2 {
			t.Fatalf("named 2-msg topic mismatch: %+v", tp)
		}
		if tp := topicByRoot[multi1.ID]; tp.Topic != "" || tp.TotalCount != 3 || tp.LatestID != multi3.ID {
			t.Fatalf("3-msg unnamed thread mismatch: %+v", tp)
		}

		// Topic drawer endpoint still loads the filtered 2-msg Q&A cleanly:
		viewRec := env.call(http.MethodGet, "/api/super/topics/view?entry="+qaQ.ID, nil)
		if viewRec.Code != http.StatusOK {
			t.Fatalf("GET /api/super/topics/view?entry=%s status=%d body=%s", qaQ.ID, viewRec.Code, viewRec.Body.String())
		}
		var page topicPagingResponse
		if err := json.Unmarshal(viewRec.Body.Bytes(), &page); err != nil {
			t.Fatalf("decode topics/view: %v", err)
		}
		if !slices.Equal(page.Topic.EntryIDs, []string{qaQ.ID, qaA.ID}) || page.Topic.TotalCount != 2 {
			t.Fatalf("topics/view for filtered 2-msg Q&A = %+v, want [%s %s]", page.Topic, qaQ.ID, qaA.ID)
		}

		// Full-text search still returns both question and answer of the filtered 2-msg Q&A:
		for _, tc := range []struct {
			query  string
			wantID string
		}{
			{"zebra-short-qa-question", qaQ.ID},
			{"zebra-short-qa-answer", qaA.ID},
		} {
			sRec := env.call(http.MethodGet, "/api/super/search?scope=chat&q="+url.QueryEscape(tc.query), nil)
			if sRec.Code != http.StatusOK {
				t.Fatalf("search %q status=%d body=%s", tc.query, sRec.Code, sRec.Body.String())
			}
			var sRes SearchResult
			if err := json.Unmarshal(sRec.Body.Bytes(), &sRes); err != nil {
				t.Fatalf("decode search %q: %v", tc.query, err)
			}
			if !slices.ContainsFunc(sRes.Results, func(h SearchHit) bool { return h.ID == tc.wantID }) {
				t.Fatalf("search %q did not return %s: %+v", tc.query, tc.wantID, sRes.Results)
			}
		}
	})

	t.Run("2-msg unnamed thread retained for waiting timer or router busy, filtered once settled", func(t *testing.T) {
		t.Parallel()
		st := &State{
			Entries: []*Entry{
				{ID: "e1", Role: "user", Thread: mainThread, Text: "quick question", At: now.Add(-5 * time.Minute)},
				{ID: "e2", Role: "collie", Thread: mainThread, Text: "quick answer", Re: &Quote{Entry: "e1"}, At: now.Add(-4 * time.Minute)},
			},
			LastReadEntryID: "e0",
			TopicReadFloor:  "e0",
		}
		baseGroups := buildTopicGroups(st.Entries, nil)
		if len(baseGroups) != 1 || baseGroups[0].TotalCount != 2 || baseGroups[0].Topic != "" {
			t.Fatalf("unexpected base groups: %+v", baseGroups)
		}

		// Settled (no timer, no router busy) -> excluded from Topics, kept in Threads.
		topicsSettled, threadsSettled := projectTopicsWithBusy(baseGroups, now, st, nil, topicBusyMap{}, nil, nil)
		if len(topicsSettled) != 0 || len(threadsSettled) != 1 || threadsSettled[0].RootID != "e1" {
			t.Fatalf("settled projection = (topics=%+v, threads=%+v), want 0 topics and 1 thread e1", topicsSettled, threadsSettled)
		}

		// RouterBusy on the 2-msg unnamed thread -> retained in Topics.
		busy := topicBusyMap{byEntry: map[string]time.Time{"e2": now.Add(-10 * time.Second)}}
		topicsBusy, threadsBusy := projectTopicsWithBusy(baseGroups, now, st, nil, busy, nil, nil)
		if len(topicsBusy) != 1 || !topicsBusy[0].RouterBusy || len(threadsBusy) != 0 {
			t.Fatalf("router-busy projection = (topics=%+v, threads=%+v), want 1 busy topic", topicsBusy, threadsBusy)
		}

		// Active waiting timer on the 2-msg unnamed thread -> retained in Topics.
		timerGroups := slices.Clone(baseGroups)
		nextRun := now.Add(30 * time.Minute)
		timerGroups[0].HasWaitingTimer = true
		timerGroups[0].WaitingTimerNextRun = &nextRun
		topicsTimer, threadsTimer := projectTopicsWithBusy(timerGroups, now, st, nil, topicBusyMap{}, nil, nil)
		if len(topicsTimer) != 1 || !topicsTimer[0].HasWaitingTimer || len(threadsTimer) != 0 {
			t.Fatalf("waiting-timer projection = (topics=%+v, threads=%+v), want 1 timer topic", topicsTimer, threadsTimer)
		}

		// Open --check pending item on the 2-msg unnamed thread -> retained in Topics.
		checkPending := []PendingItem{{ID: "e2", Kind: "check", At: now.Add(-4 * time.Minute), Summary: "follow up"}}
		topicsCheck, _ := projectTopicsWithBusy(baseGroups, now, st, checkPending, topicBusyMap{}, nil, nil)
		if len(topicsCheck) != 1 || topicsCheck[0].PendingKind != "check" {
			t.Fatalf("pending-check projection = %+v, want 1 topic with pending check", topicsCheck)
		}

		// Closed + unpinned 2-msg unnamed thread -> excluded from Topics.
		stClosed := *st
		stClosed.ClosedTopics = map[string]string{"e1": "e2"}
		topicsClosed, _ := projectTopicsWithBusy(baseGroups, now, &stClosed, checkPending, topicBusyMap{}, nil, nil)
		if len(topicsClosed) != 0 {
			t.Fatalf("closed unpinned 2-msg unnamed thread should be excluded from Topics, got %+v", topicsClosed)
		}
	})
}

func topicRoots(list []SuperTopicView) []string {
	out := make([]string, 0, len(list))
	for _, g := range list {
		out = append(out, g.RootID)
	}
	return out
}
