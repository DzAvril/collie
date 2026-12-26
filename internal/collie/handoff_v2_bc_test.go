package collie

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestLayer3VerbatimFloorNoSkipOutOfOrderAndAnchors verifies Increment B Layer 3:
//   - Recent 3-5 turns preserve up to 2400 runes / 48 lines verbatim.
//   - On Zone A budget overflow, boundary entry is truncated and packing breaks
//     immediately (never skipping a newer long reply to let older turns jump ahead).
//   - Every Layer 3 bullet includes [#eID]; truncation tail note appears ONLY
//     when actual truncation occurs (not on intact messages ending with '…').
//   - Layer 3 stays strictly <= 12 KiB, filters ClosedTopics, and redacts apv_*.
func TestLayer3VerbatimFloorNoSkipOutOfOrderAndAnchors(t *testing.T) {
	t.Parallel()

	t.Run("long 42-line stack trace stays verbatim and intact entries omit truncation hint", func(t *testing.T) {
		t.Parallel()
		sp, _, _ := newPendingTestEnv(t)
		sp.ensureMemory()
		now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
		sp.nowFn = func() time.Time { return now }

		var stackLines []string
		for i := 1; i <= 42; i++ {
			stackLines = append(stackLines, fmt.Sprintf("frame_%02d: internal/collie/wk_%02d.go:%d E_RESET", i, i, 100+i))
		}
		stackText := strings.Join(stackLines, "\n")

		sp.mu.Lock()
		uOld := sp.addEntryLocked("user", mainThread, "check older topic alpha", "", "")
		uOld.At = now.Add(-30 * time.Minute)
		uOld.Topic = "alpha-topic"
		cOld := sp.addEntryLocked("collie", mainThread, "alpha-topic summary ok", "", "")
		cOld.At = now.Add(-29 * time.Minute)
		cOld.Topic = "alpha-topic"

		uClosed := sp.addEntryLocked("user", mainThread, "closed secret discussion", "", "")
		uClosed.At = now.Add(-25 * time.Minute)
		uClosed.Topic = "closed-topic"
		sp.st.ClosedTopics = map[string]string{cleanClosedTopicKey("closed-topic"): uClosed.ID}

		u1 := sp.addEntryLocked("user", mainThread, "paste full panic stack here…", "", "")
		u1.At = now.Add(-4 * time.Minute)
		u1.Topic = "debug-stack"
		c1 := sp.addEntryLocked("collie", mainThread, stackText+"\ntoken=apv_secretToken_1234", "", "")
		c1.At = now.Add(-3 * time.Minute)
		c1.Topic = "debug-stack"

		u2 := sp.addEntryLocked("user", mainThread, "keep frame_42 fix and pivot to port 9091", "", "")
		u2.At = now.Add(-2 * time.Minute)
		u2.Topic = "debug-stack"
		c2 := sp.addEntryLocked("collie", mainThread, "Confirmed port 9091 with frame_42 fix.", "", "")
		c2.At = now.Add(-1 * time.Minute)
		c2.Topic = "debug-stack"

		win, ids := sp.buildSessionStartSlidingWindowLocked(now, nil, sessionStartSlidingMaxBytes)
		sp.mu.Unlock()

		if len(win) > sessionStartSlidingMaxBytes {
			t.Fatalf("Layer 3 len=%d exceeds hard cap %d", len(win), sessionStartSlidingMaxBytes)
		}
		// 42-line stack (<48 lines, <2400 runes) must survive intact down to frame_42!
		if !strings.Contains(win, "frame_42: internal/collie/wk_42.go:142 E_RESET") {
			t.Fatalf("42-line stack trace was truncated below 48-line floor:\n%s", win)
		}
		// [#eID] anchors present; intact messages (even u1 ending naturally with '…') must NOT get (full: collie show ...)
		for _, id := range []string{u1.ID, c1.ID, u2.ID, c2.ID} {
			if !strings.Contains(win, "[#"+id+"]") {
				t.Fatalf("Layer 3 missing [#%s] anchor:\n%s", id, win)
			}
			if !ids[id] {
				t.Fatalf("includedIDs missing %s", id)
			}
		}
		if strings.Contains(win, "full: collie show "+u1.ID) {
			t.Fatalf("intact entry ending in natural ellipsis must not emit truncation hint:\n%s", win)
		}
		if strings.Contains(win, "full: collie show "+c1.ID) {
			t.Fatalf("intact 42-line entry must not emit truncation hint:\n%s", win)
		}
		// ClosedTopics and apv_* must never leak.
		if strings.Contains(win, "closed secret discussion") || strings.Contains(win, "apv_secretToken_1234") {
			t.Fatalf("closed topic or approval token leaked:\n%s", win)
		}
		// Other open topic alpha-topic still recalled in remaining budget.
		if !strings.Contains(win, "alpha-topic summary ok") {
			t.Fatalf("other open topic missing from Zone B:\n%s", win)
		}
	})

	t.Run("overflow breaks contiguously without skipping newer long reply", func(t *testing.T) {
		t.Parallel()
		sp, _, _ := newPendingTestEnv(t)
		sp.ensureMemory()
		now := time.Date(2026, 12, 26, 10, 30, 0, 0, time.UTC)
		sp.nowFn = func() time.Time { return now }

		// Build 3 huge Chinese replies (~2200 runes = ~6.6 KiB each) on the recent topic,
		// plus an older turn on the same topic and a separate open topic.
		huge := func(tag string) string {
			return tag + "：" + strings.Repeat("详细排查日志路径配置参数验证结论", 130) // ~2080 runes (~6.2 KiB)
		}

		sp.mu.Lock()
		uOther := sp.addEntryLocked("user", mainThread, "other open topic query", "", "")
		uOther.At = now.Add(-40 * time.Minute)
		uOther.Topic = "other-open"
		cOther := sp.addEntryLocked("collie", mainThread, "other open topic answer", "", "")
		cOther.At = now.Add(-39 * time.Minute)
		cOther.Topic = "other-open"

		// Older short turn on same hot topic that MUST NOT jump ahead of newer truncated turn!
		uSkipCandidate := sp.addEntryLocked("user", mainThread, "OLD_SAME_TOPIC_MUST_NOT_JUMP_AHEAD", "", "")
		uSkipCandidate.At = now.Add(-20 * time.Minute)
		uSkipCandidate.Topic = "hot-topic"
		cSkipCandidate := sp.addEntryLocked("collie", mainThread, "OLD_SAME_TOPIC_REPLY_NO_JUMP", "", "")
		cSkipCandidate.At = now.Add(-19 * time.Minute)
		cSkipCandidate.Topic = "hot-topic"

		// Turn N-1 (newer long reply that hits Zone A ~8 KiB boundary)
		uMid := sp.addEntryLocked("user", mainThread, "review step N-1", "", "")
		uMid.At = now.Add(-6 * time.Minute)
		uMid.Topic = "hot-topic"
		cMid := sp.addEntryLocked("collie", mainThread, huge("BOUNDARY_TURN_N_MINUS_1"), "", "")
		cMid.At = now.Add(-5 * time.Minute)
		cMid.Topic = "hot-topic"

		// Turn N (newest long reply ~6.2 KiB)
		uNew := sp.addEntryLocked("user", mainThread, "review step N", "", "")
		uNew.At = now.Add(-2 * time.Minute)
		uNew.Topic = "hot-topic"
		cNew := sp.addEntryLocked("collie", mainThread, huge("NEWEST_TURN_N"), "", "")
		cNew.At = now.Add(-1 * time.Minute)
		cNew.Topic = "hot-topic"

		win, _ := sp.buildSessionStartSlidingWindowLocked(now, nil, sessionStartSlidingMaxBytes)
		sp.mu.Unlock()

		if len(win) > sessionStartSlidingMaxBytes {
			t.Fatalf("Layer 3 len=%d exceeds hard cap %d", len(win), sessionStartSlidingMaxBytes)
		}
		if !strings.Contains(win, "NEWEST_TURN_N") {
			t.Fatalf("newest turn N missing:\n%s", win)
		}
		// Boundary turn N-1 must be truncated (NOT skipped!) with exact show --context 2 hint.
		if !strings.Contains(win, "BOUNDARY_TURN_N_MINUS_1") {
			t.Fatalf("boundary turn N-1 was skipped instead of truncated:\n%s", win)
		}
		wantHint := fmt.Sprintf("… (full: collie show %s --context 2)", cMid.ID)
		if !strings.Contains(win, wantHint) {
			t.Fatalf("truncated boundary turn missing %q:\n%s", wantHint, win)
		}
		// Older turn on the same hot topic MUST NOT jump ahead via continue or Zone B!
		if strings.Contains(win, "OLD_SAME_TOPIC_MUST_NOT_JUMP_AHEAD") || strings.Contains(win, "OLD_SAME_TOPIC_REPLY_NO_JUMP") {
			t.Fatalf("older same-topic turn jumped ahead of truncated boundary:\n%s", win)
		}
		// Separate open topic still gets Zone B reserved budget!
		if !strings.Contains(win, "other open topic answer") {
			t.Fatalf("separate open topic starved out of Zone B:\n%s", win)
		}
	})
}

// TestShowContextCLIApiDBRamMergeRedactionAndGrounding verifies Increment B
// `collie show --context N` / `-C N` / `--same-topic` end to end.
func TestShowContextCLIApiDBRamMergeRedactionAndGrounding(t *testing.T) {
	t.Parallel()

	// 1) CLI parsing & validation.
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--context", "3", "e42"}, "/api/super/show/e42?context=3"},
		{[]string{"e42", "-C", "2"}, "/api/super/show/e42?context=2"},
		{[]string{"--same-topic", "-C", "4", "t99"}, "/api/super/show/t99?context=4&same_topic=1"},
		{[]string{"e42"}, "/api/super/show/e42?fold=1"},
	} {
		reqs, err := parseShowTargetsWithOutputs(tc.args, io.Discard, io.Discard)
		if err != nil {
			t.Fatalf("parseShowTargetsWithOutputs(%v) err=%v", tc.args, err)
		}
		if len(reqs) != 1 || reqs[0].Path != tc.want {
			t.Fatalf("parseShowTargetsWithOutputs(%v) = %+v, want %q", tc.args, reqs, tc.want)
		}
	}
	for _, bad := range [][]string{
		{"--context", "-1", "e1"},
		{"--context", "11", "e1"},
		{"--same-topic", "e1"},
		{"--context", "2", "--screen", "e1"},
		{"--context", "2", "--with-screen", "e1"},
	} {
		if _, err := parseShowTargetsWithOutputs(bad, io.Discard, io.Discard); err == nil {
			t.Fatalf("expected error for invalid show args %v", bad)
		}
	}

	// 2) super_grounding classifyCollieShow valueFlags sync.
	gDir := t.TempDir()
	gUser := &Message{Kind: "user", Text: "#t2 Current request"}
	gOlder := &Message{Kind: "user", Text: "#t1 Previous request"}
	for _, cmd := range []string{
		"collie show --context 3 e4812",
		"collie show -context 2 e4812",
		"collie show -C 3 e4812",
		"collie show --same-topic -C 2 t123",
		"collie show e4812 --context 2",
	} {
		msgs := []*Message{gOlder, gUser, {
			Kind: "tool", Name: "Bash", Category: "command", Input: cmd, Status: "done",
		}}
		if mode := transcriptGrounding(msgs, 2, 1, []string{"t2"}, gDir); mode != GroundingModeMemory {
			t.Fatalf("transcriptGrounding(%q) = %q, want %q", cmd, mode, GroundingModeMemory)
		}
	}
	if mode := transcriptGrounding([]*Message{gOlder, gUser, {
		Kind: "tool", Name: "Bash", Category: "command", Input: "collie show --source visible --screen wk-1", Status: "done",
	}}, 2, 1, []string{"t2"}, gDir); mode != GroundingModeChecked {
		t.Fatalf("transcriptGrounding(show --source visible --screen wk-1) = %q, want %q", mode, GroundingModeChecked)
	}

	// 3) Real SQLite + unflushed RAM tail merge + trigger jump + same-topic + 24 KiB cap + redaction + 400 errors.
	dir := t.TempDir()
	srv := &Server{home: dir, dataDir: dir, token: "owner-tok-123"}
	sp, err := newSuper(srv, dir)
	if err != nil {
		t.Fatalf("newSuper: %v", err)
	}
	t.Cleanup(func() {
		sp.waitMemorySnapshots(context.Background())
		if sp.db != nil {
			_ = sp.db.Close()
		}
	})
	srv.sup = sp

	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	sp.mu.Lock()
	// Flush entries 1..6 into SQLite, then keep entries 7..8 ONLY in RAM (unflushed tail).
	var entries []*Entry
	addConv := func(role, topic, text string, mins int) *Entry {
		e := sp.addEntryLocked(role, mainThread, text, "", "")
		e.At = now.Add(time.Duration(mins) * time.Minute)
		e.Topic = topic
		entries = append(entries, e)
		return e
	}
	e1 := addConv("user", "topic-a", "turn1 user alpha", 1)
	e2 := addConv("collie", "topic-a", "turn1 collie alpha", 2)
	e3 := addConv("user", "topic-b", "interleaved topic-b user", 3)
	e4 := addConv("collie", "topic-b", "interleaved topic-b collie", 4)
	e5 := addConv("user", "topic-a", "anchor turn user alpha apv_secretInEntry_777", 5)
	e6 := addConv("collie", "topic-a", "anchor turn collie alpha", 6)
	eEv := sp.addSilentEntryLocked("event", mainThread, "system notice noise", "", "info")
	eEv.At = now.Add(7 * time.Minute)

	// Link trigger t1 -> e5 with an ApprovalToken.
	tAnchor := sp.ingestLocked("chat", mainThread, "you", "trigger text", "", "", e5.ID)
	tAnchor.ApprovalToken = "apv_triggerOwnerSecret_999"
	// Non-entry trigger (e.g. timer/watchdog) for 400 test.
	tNoEntry := sp.ingestLocked("system", mainThread, "watchdog", "worker stalled", "", "", "")

	// Worker & timer for 400 tests.
	sp.st.Workers["wk-ctx"] = &Worker{Name: "wk-ctx", Kind: "claude", Status: workerStatusWorking, CreatedAt: now}
	sp.st.Timers = append(sp.st.Timers, &Timer{ID: "m1", Spec: "1h", Enabled: true, Text: "ping"})
	sp.mu.Unlock()

	// Flush e1..e6 to SQLite, then prune e1..e4 from RAM so DB read path is genuinely exercised!
	sp.flush()
	sp.mu.Lock()
	sp.st.Entries = []*Entry{e5, e6, eEv}
	// Add unflushed RAM-only tail entries e7, e8 (never flushed to SQLite!).
	e7 := addConv("user", "topic-a", "unflushed RAM tail user turn", 8)
	e8 := addConv("collie", "topic-a", "unflushed RAM tail collie turn", 9)
	sp.mu.Unlock()

	// Build HTTP handler via mux mirroring Server.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/super/show/{id}", srv.superShow)
	doReq := func(path string, isOwner bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if isOwner {
			req.Header.Set("Authorization", "Bearer "+srv.token)
		}
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		return rr
	}

	// A) DB + RAM merge via e5 with context=2 (owner=true).
	rr := doReq("/api/super/show/"+e5.ID+"?context=2", true)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET show context=2 status=%d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{
		">>> [" + e5.ID + "]",
		"turn1 collie alpha",             // from SQLite (pruned from RAM!)
		"interleaved topic-b collie",     // from SQLite
		"anchor turn collie alpha",       // paired anchor reply
		"unflushed RAM tail collie turn", // from unflushed RAM tail!
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("show context=2 missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "system notice noise") {
		t.Fatalf("system event noise leaked into show --context:\n%s", body)
	}
	// Strict chronological order check: [e1] < [e5] < [e8].
	if !(strings.Index(body, "["+e1.ID+"]") < strings.Index(body, "["+e5.ID+"]") && strings.Index(body, "["+e5.ID+"]") < strings.Index(body, "["+e8.ID+"]")) {
		t.Fatalf("show --context entries not sorted chronologically:\n%s", body)
	}

	// B) --same-topic filters out interleaved topic-b entries while keeping topic-a across DB & RAM.
	rrTopic := doReq("/api/super/show/"+e5.ID+"?context=2&same_topic=1", true)
	if rrTopic.Code != http.StatusOK {
		t.Fatalf("GET show same_topic=1 status=%d body=%s", rrTopic.Code, rrTopic.Body.String())
	}
	topicBody := rrTopic.Body.String()
	if strings.Contains(topicBody, "interleaved topic-b") {
		t.Fatalf("same_topic=1 leaked other topic:\n%s", topicBody)
	}
	for _, want := range []string{"turn1 user alpha", ">>> [" + e5.ID + "]", "unflushed RAM tail collie turn"} {
		if !strings.Contains(topicBody, want) {
			t.Fatalf("same_topic=1 missing %q:\n%s", want, topicBody)
		}
	}
	_ = e2
	_ = e3
	_ = e4
	_ = e7

	// C) Trigger t<id> jumps via t.Entry and respects owner vs !owner approval_token redaction!
	rrTrigOwner := doReq("/api/super/show/"+tAnchor.ID+"?context=1", true)
	if rrTrigOwner.Code != http.StatusOK || !strings.Contains(rrTrigOwner.Body.String(), "apv_triggerOwnerSecret_999") || !strings.Contains(rrTrigOwner.Body.String(), ">>> ["+e5.ID+"]") {
		t.Fatalf("owner trigger context show unexpected: %d\n%s", rrTrigOwner.Code, rrTrigOwner.Body.String())
	}
	// Non-owner (!owner) MUST NOT see t.ApprovalToken OR apv_* inside entry text!
	outNonOwner, badReq, ok := sp.showEntryWithContext(tAnchor.ID, 1, false, false)
	if !ok || badReq != "" {
		t.Fatalf("non-owner showEntryWithContext failed: ok=%v badReq=%q", ok, badReq)
	}
	if strings.Contains(outNonOwner, "apv_triggerOwnerSecret_999") || strings.Contains(outNonOwner, "apv_secretInEntry_777") {
		t.Fatalf("non-owner show --context leaked approval_token:\n%s", outNonOwner)
	}
	if !strings.Contains(outNonOwner, "[redacted-approval-token]") {
		t.Fatalf("expected redacted placeholder in non-owner output:\n%s", outNonOwner)
	}

	// D) Non-conversation objects & invalid params explicitly return HTTP 400; unknown returns 404.
	for _, badPath := range []string{
		"/api/super/show/wk-ctx?context=2",
		"/api/super/show/m1?context=2",
		"/api/super/show/" + mainThread + "?context=2",
		"/api/super/show/" + tNoEntry.ID + "?context=2",
		"/api/super/show/" + eEv.ID + "?context=2",
		"/api/super/show/" + e5.ID + "?context=11",
		"/api/super/show/" + e5.ID + "?context=-1",
		"/api/super/show/" + e5.ID + "?same_topic=1",
		"/api/super/show/" + e5.ID + "?context=2&with_screen=1",
	} {
		rBad := doReq(badPath, true)
		if rBad.Code != http.StatusBadRequest {
			t.Fatalf("GET %s status=%d, want 400 (body=%s)", badPath, rBad.Code, rBad.Body.String())
		}
	}
	if r404 := doReq("/api/super/show/e999999?context=2", true); r404.Code != http.StatusNotFound {
		t.Fatalf("unknown entry with context=2 status=%d, want 404", r404.Code)
	}

	// E) 24 KiB hard budget cap with massive neighbors prioritizes anchor + nearest neighbors.
	sp.mu.Lock()
	var bigEntries []*Entry
	for i := 0; i < 12; i++ {
		role := "user"
		if i%2 == 1 {
			role = "collie"
		}
		e := sp.addEntryLocked(role, "chat:big", fmt.Sprintf("BIG_%02d %s", i, strings.Repeat("payload-segment-0123456789 ", 200)), "", "")
		e.At = now.Add(time.Duration(20+i) * time.Minute)
		bigEntries = append(bigEntries, e)
	}
	sp.mu.Unlock()
	bigOut, bigBad, bigOK := sp.showEntryWithContext(bigEntries[6].ID, 5, false, true)
	if !bigOK || bigBad != "" {
		t.Fatalf("big context show failed: ok=%v bad=%q", bigOK, bigBad)
	}
	if len(bigOut) > showContextMaxBytes {
		t.Fatalf("show --context exceeded 24 KiB cap: len=%d > %d", len(bigOut), showContextMaxBytes)
	}
	if !strings.Contains(bigOut, ">>> ["+bigEntries[6].ID+"]") {
		t.Fatalf("big context show missing anchor marker:\n%s", bigOut[:min(len(bigOut), 400)])
	}
	if !strings.Contains(bigOut, "truncated to 24 KiB budget") {
		t.Fatalf("expected 24 KiB truncation footer on oversized context:\n%s", bigOut[max(0, len(bigOut)-300):])
	}
}

// TestMinimalCThreeSectionPromptWholeLineTruncAndACPTurnEnd verifies Minimal C:
//   - handoverPrompt positively guides ## Decided -> ## Open -> ## Active and stays <= 512 B.
//   - Layer 5 marker includes the ## Open tentative caveat; cold-switch & Dream strippers
//     strip both legacy and updated markers cleanly.
//   - finalizeHandoffFile truncates strictly on whole-line / bullet boundaries (<= 3 KiB),
//     never cutting mid-sentence or mid-path and never leaving orphan headings.
//   - acpBridge.executePrompt emits turn_end (done/error), and adaptive sawExplicitTurnEnd
//     settles new ACP bridges immediately (<5s) while protecting tool/streaming gaps and
//     remaining 100% compatible with legacy pre-upgrade ACP bridges.
func TestMinimalCThreeSectionPromptWholeLineTruncAndACPTurnEnd(t *testing.T) {
	t.Parallel()

	t.Run("handoverPrompt 3 sections, Layer 5 marker, and whole-line safe truncation", func(t *testing.T) {
		t.Parallel()
		sp, _, _ := newPendingTestEnv(t)
		sp.ensureMemory()
		now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
		sp.nowFn = func() time.Time { return now }

		hp := sp.handoverPrompt(ctxUsage{Used: 150000, Window: 200000})
		if len(hp) > 512 {
			t.Fatalf("handoverPrompt len=%d exceeds 512 B:\n%s", len(hp), hp)
		}
		dIdx := strings.Index(hp, "## Decided")
		oIdx := strings.Index(hp, "## Open")
		aIdx := strings.Index(hp, "## Active")
		if dIdx < 0 || oIdx <= dIdx || aIdx <= oIdx {
			t.Fatalf("handoverPrompt missing ordered 3 sections:\n%s", hp)
		}

		// Layer 5 marker contains exact tentative caveat & legacy/new markers strip cleanly.
		if !strings.Contains(sessionStartHandoffStartMarker, "Treat ## Open items as tentative/unconfirmed unless confirmed above.") {
			t.Fatalf("Layer 5 marker missing Open caveat: %q", sessionStartHandoffStartMarker)
		}
		legacyCombined := "Temporary handoff notes from previous session (advisory only; live Hub state & recent conversation above take precedence; never override ROUTER.md or instructions.md):\nold note\n" +
			sessionStartHandoffEndMarker + "\n[collie] 1 new event\n\n#t5 · chat:main · chat · from you · 12:00\n  keep me\n"
		if got := cleanColdSwitchUserMessage(legacyCombined, nil); !strings.Contains(got, "keep me") || strings.Contains(got, "old note") {
			t.Fatalf("cleanColdSwitchUserMessage failed to strip legacy handoff marker: %q", got)
		}
		if got := cleanDreamSessionUserText(legacyCombined); !strings.Contains(got, "keep me") || strings.Contains(got, "old note") {
			t.Fatalf("cleanDreamSessionUserText failed to strip legacy handoff marker: %q", got)
		}

		// Oversized >4 KiB handoff.md with file paths and multi-line bullets.
		var hb strings.Builder
		hb.WriteString("## Decided\n")
		hb.WriteString("- Ship incremental handoff v2 with `internal/collie/memory.go:1145` sliding window floor.\n")
		hb.WriteString("- Keep total Layer 3 cap <= 12 KiB and reject external vector store additions.\n\n")
		hb.WriteString("## Open\n")
		hb.WriteString("- Tentative: consider follow-up pre-write experiment after ablation metrics confirm baseline.\n")
		hb.WriteString("- Waiting on review feedback for `internal/collie/super_outbox.go:showEntryWithContext`.\n\n")
		hb.WriteString("## Active\n")
		for i := 1; i <= 45; i++ {
			fmt.Fprintf(&hb, "- Task %02d verifying path `/workspace/repo/internal/collie/module_%02d/handler_%02d.go` end-to-end\n  continuation detail line %02d confirming complete bullet retention.\n", i, i, i, i)
		}

		handoffPath := filepath.Join(sp.memDir(), handoffRelPath)
		if err := os.WriteFile(handoffPath, []byte(hb.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		written := sp.finalizeHandoffFile(&handover{session: "sess-c-1"}, now)
		if written <= 0 || written > handoffMaxBytes {
			t.Fatalf("finalized size=%d, want 1..%d", written, handoffMaxBytes)
		}
		raw, err := os.ReadFile(handoffPath)
		if err != nil {
			t.Fatal(err)
		}
		_, hasMeta, body := parseHandoffFile(raw)
		if !hasMeta {
			t.Fatal("missing handoff metadata header")
		}
		if !strings.HasSuffix(body, "\n… (trimmed)") {
			t.Fatalf("expected whole-line trimmed suffix, got tail: %q", body[max(0, len(body)-100):])
		}
		// Every retained non-marker line must match an exact complete original line (zero mid-line/path cuts!).
		origSet := map[string]bool{}
		for _, ln := range strings.Split(strings.TrimSpace(hb.String()), "\n") {
			origSet[ln] = true
		}
		keptLines := strings.Split(strings.TrimSuffix(body, "\n… (trimmed)"), "\n")
		for _, ln := range keptLines {
			if !origSet[ln] {
				t.Fatalf("line was sliced mid-line or corrupted: %q", ln)
			}
		}
		// Multi-line bullet must not be split: last kept line must NOT be a bullet whose continuation was dropped!
		lastKept := keptLines[len(keptLines)-1]
		if strings.HasPrefix(lastKept, "- Task ") {
			t.Fatalf("multi-line bullet was split without its continuation line: %q", lastKept)
		}
		if !strings.Contains(body, "## Decided") || !strings.Contains(body, "## Open") {
			t.Fatalf("Decided/Open sections lost during top-down whole-line trim:\n%s", body)
		}
	})

	t.Run("acpBridge executePrompt emits turn_end on success and error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		bin := filepath.Join(dir, "mock-acp")
		script := `#!/usr/bin/env python3
import json, sys
calls = 0
for line in sys.stdin:
    m = json.loads(line)
    method = m.get("method")
    res = {"jsonrpc": "2.0", "id": m.get("id")}
    if method == "initialize":
        res["result"] = {"protocolVersion": 1, "agentCapabilities": {}}
    elif method == "session/new":
        res["result"] = {"sessionId": "sid-turnend-1"}
    elif method == "session/prompt":
        calls += 1
        if calls == 1:
            print(json.dumps({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": "sid-turnend-1", "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "ok"}}}}), flush=True)
            res["result"] = {"stopReason": "end_turn"}
        else:
            res["error"] = {"code": -32000, "message": "upstream failed"}
    else:
        continue
    print(json.dumps(res), flush=True)
`
		if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		txDir := filepath.Join(dir, "tx")
		if err := os.MkdirAll(txDir, 0o700); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		b := &acpBridge{
			provider:      cursorProvider{},
			cfg:           acpBridgeConfig{Bin: bin, Cwd: dir},
			transcriptDir: txDir,
			stdin:         strings.NewReader("first prompt\nsecond prompt\n"),
			stdout:        io.Discard,
			stderr:        io.Discard,
		}
		if err := b.run(ctx); err != nil {
			t.Fatalf("acpBridge.run: %v", err)
		}

		logPath := filepath.Join(txDir, "sid-turnend-1.jsonl")
		raw, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		var turnEnds []acpLogEntry
		for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var e acpLogEntry
			if err := json.Unmarshal([]byte(ln), &e); err == nil && e.Type == "turn_end" {
				turnEnds = append(turnEnds, e)
			}
		}
		if len(turnEnds) != 2 {
			t.Fatalf("expected 2 turn_end log entries, got %d:\n%s", len(turnEnds), string(raw))
		}
		if turnEnds[0].Status != "done" || turnEnds[0].Error {
			t.Fatalf("first turn_end = %+v, want status=done error=false", turnEnds[0])
		}
		if turnEnds[1].Status != "error" || !turnEnds[1].Error {
			t.Fatalf("second turn_end = %+v, want status=error error=true", turnEnds[1])
		}
	})

	t.Run("adaptive sawExplicitTurnEnd settles new ACP bridge immediately and guards streaming gap", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		now := time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC)
		var started atomic.Int32
		var closedMu sync.Mutex
		var closedWS []string

		sp, herdr := newFakeHerdrSuper(t, func(method string, params map[string]any) (any, *HerdrError, bool) {
			switch method {
			case "pane.get":
				return map[string]any{"pane": map[string]any{"pane_id": params["pane_id"], "workspace_id": "w-acp-new-bridge"}}, nil, false
			case "workspace.list":
				return map[string]any{"workspaces": []map[string]any{{"workspace_id": "w-acp-new-bridge", "label": routerLabel}}}, nil, false
			case "workspace.close":
				closedMu.Lock()
				closedWS = append(closedWS, params["workspace_id"].(string))
				closedMu.Unlock()
				return map[string]any{}, nil, false
			case "workspace.create":
				return map[string]any{"workspace": map[string]any{"workspace_id": "w-acp-fresh"}, "root_pane": map[string]any{"pane_id": "w-acp-fresh:p1"}}, nil, false
			case "agent.start":
				started.Add(1)
				return map[string]any{}, nil, false
			default:
				return map[string]any{}, nil, false
			}
		})
		t.Cleanup(func() { waitRouterLaunchDone(t, sp) })
		sp.dir = home
		sp.s.dataDir = home
		sp.s.home = home
		sp.st.Settings.RouterKind = "demo-acp"
		sp.nowFn = func() time.Time { return now }
		herdr.Remember("w-acp-new-bridge:p1", routerName)
		sp.ensureMemory()

		const sessID = "sess-acp-turnend-1"
		logPath := filepath.Join(sp.s.bridgeTranscriptDir("demo-acp"), sessID+".jsonl")
		lines := []string{
			fmt.Sprintf(`{"type":"user","text":"prior turn","ts":%d}`, now.Add(-time.Minute).UnixMilli()),
			fmt.Sprintf(`{"type":"assistant","id":"m0","text":"prior done","ts":%d}`, now.Add(-55*time.Second).UnixMilli()),
			fmt.Sprintf(`{"type":"turn_end","status":"done","ts":%d}`, now.Add(-54*time.Second).UnixMilli()),
			fmt.Sprintf(`{"type":"user","text":"[collie] Handover. Context is 80%% full.","ts":%d}`, now.Add(time.Second).UnixMilli()),
			fmt.Sprintf(`{"type":"assistant","id":"m1","text":"Writing handoff...","ts":%d}`, now.Add(2*time.Second).UnixMilli()),
		}
		writeClaudeRouterLogLines(t, logPath, lines)

		sp.mu.Lock()
		sp.handover = &handover{at: now, kind: "demo-acp", session: sessID, pane: "w-acp-new-bridge:p1", pct: 80, preUserCnt: 1}
		sp.mu.Unlock()
		liveIdle := map[string]liveAgent{
			routerName: {Name: routerName, Pane: "w-acp-new-bridge:p1", Kind: "demo-acp", Status: "idle", Session: sessID},
		}

		// 1) Prior turn had turn_end => sawExplicitTurnEnd=true => mid-turn streaming gap at wait=15s MUST NOT finish!
		sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(15*time.Second))
		sp.mu.Lock()
		if sp.handover == nil {
			sp.mu.Unlock()
			t.Fatal("new ACP bridge with sawExplicitTurnEnd=true prematurely settled before handover turn_end!")
		}
		sp.mu.Unlock()

		// 2) Handover turn writes turn_end{status:"done"} => settles IMMEDIATELY at wait=2s (eliminating 5s wait)!
		lines = append(lines, fmt.Sprintf(`{"type":"turn_end","status":"done","ts":%d}`, now.Add(2*time.Second).UnixMilli()))
		writeClaudeRouterLogLines(t, logPath, lines)
		sp.checkHandoverAt(context.Background(), liveIdle, false, now.Add(2*time.Second))
		waitRouterLaunchDone(t, sp)

		sp.mu.Lock()
		stillOpen := sp.handover != nil
		sp.mu.Unlock()
		if stillOpen || started.Load() != 1 {
			t.Fatalf("expected immediate ACP handover settle on turn_end at wait=2s, stillOpen=%v started=%d", stillOpen, started.Load())
		}
	})
}
