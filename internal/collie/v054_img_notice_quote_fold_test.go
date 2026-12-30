package collie

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makePaddedPNGBytes(t *testing.T, totalBytes int) []byte {
	t.Helper()
	base := makeTinyPNGBytes(t)
	if totalBytes <= len(base) {
		return base
	}
	out := make([]byte, totalBytes)
	copy(out, base)
	return out
}

func TestBuildPromptImageBlocksSkippedNotice(t *testing.T) {
	t.Parallel()

	// Guard rail: existing limits must remain unchanged.
	if acpMaxPromptImages != 8 || acpMaxPromptImageBytes != 4*1024*1024 || acpMaxPromptImageTotalBytes != 10*1024*1024 {
		t.Fatalf("prompt image limits changed unexpectedly: count=%d single=%d total=%d",
			acpMaxPromptImages, acpMaxPromptImageBytes, acpMaxPromptImageTotalBytes)
	}

	t.Run("count_limit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		collieHome := filepath.Join(dir, ".collie")
		tinyPNG := makeTinyPNGBytes(t)

		var refs []string
		paths := make([]string, 10)
		for i := range paths {
			p := filepath.Join(dir, fmt.Sprintf("img-%02d.png", i+1))
			if err := os.WriteFile(p, tinyPNG, 0o600); err != nil {
				t.Fatal(err)
			}
			paths[i] = p
			refs = append(refs, fmt.Sprintf("[image:%s]", p))
		}
		// Duplicate of 9th image and a plain-text file masquerading as PNG must not clutter the skipped notice.
		fakeImg := filepath.Join(dir, "fake-extra.png")
		if err := os.WriteFile(fakeImg, []byte("plain text not an image"), 0o600); err != nil {
			t.Fatal(err)
		}
		promptText := "Inspect these screenshots: " + strings.Join(refs, " ") +
			fmt.Sprintf(" [image:%s]\n\n附件：\n%s\n", paths[8], fakeImg)

		// supportsImage=false returns original text only without skipped-image notice.
		textOnly := buildACPPromptBlocks(promptText, dir, dir, collieHome, false)
		if len(textOnly) != 1 || textOnly[0]["text"] != promptText {
			t.Fatalf("supportsImage=false altered text block: %+v", textOnly)
		}

		blocks := buildACPPromptBlocks(promptText, dir, dir, collieHome, true)
		if len(blocks) != 1+acpMaxPromptImages {
			t.Fatalf("blocks len = %d, want %d (1 text + 8 inlined images)", len(blocks), 1+acpMaxPromptImages)
		}
		gotText, _ := blocks[0]["text"].(string)
		if !strings.Contains(gotText, "not inlined due to prompt limits") {
			t.Fatalf("missing skipped-image notice in text block:\n%s", gotText)
		}
		for _, skippedPath := range paths[8:] {
			wantLine := fmt.Sprintf("- %s (%s)", skippedPath, promptImageSkipCount)
			if strings.Count(gotText, wantLine) != 1 {
				t.Fatalf("expected skipped line %q once in text block:\n%s", wantLine, gotText)
			}
		}
		for _, inlinedPath := range paths[:8] {
			if strings.Contains(gotText, "- "+inlinedPath) {
				t.Fatalf("inlined image %q must not appear in skipped list:\n%s", inlinedPath, gotText)
			}
		}
		if strings.Contains(gotText, "- "+fakeImg) {
			t.Fatalf("non-image file %q must not appear in skipped list:\n%s", fakeImg, gotText)
		}

		// Pi RPC bridge uses the exact same payload notice and image cap.
		pb := &piRPCBridge{cfg: acpBridgeConfig{Cwd: dir, CollieHome: collieHome}}
		piText, piImgs := pb.buildPromptPayload(promptText)
		if len(piImgs) != acpMaxPromptImages {
			t.Fatalf("piRPCBridge inlined images = %d, want %d", len(piImgs), acpMaxPromptImages)
		}
		if piText != gotText {
			t.Fatalf("piRPCBridge prompt text diverged from ACP text:\npi:\n%s\nacp:\n%s", piText, gotText)
		}
	})

	t.Run("single_image_size_limit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		collieHome := filepath.Join(dir, ".collie")

		oversizedPNG := filepath.Join(dir, "huge.png")
		if err := os.WriteFile(oversizedPNG, makePaddedPNGBytes(t, acpMaxPromptImageBytes+1024), 0o600); err != nil {
			t.Fatal(err)
		}
		smallPNG := filepath.Join(dir, "small.png")
		if err := os.WriteFile(smallPNG, makeTinyPNGBytes(t), 0o600); err != nil {
			t.Fatal(err)
		}
		oversizedFake := filepath.Join(dir, "huge.pdf")
		if err := os.WriteFile(oversizedFake, bytes.Repeat([]byte("A"), acpMaxPromptImageBytes+1024), 0o600); err != nil {
			t.Fatal(err)
		}

		promptText := fmt.Sprintf("Check [image:%s] and [image:%s]\n\n附件：\n%s\n", oversizedPNG, smallPNG, oversizedFake)
		blocks := buildACPPromptBlocks(promptText, dir, dir, collieHome, true)
		if len(blocks) != 2 {
			t.Fatalf("blocks len = %d, want 2 (1 text + 1 small image)", len(blocks))
		}
		gotText, _ := blocks[0]["text"].(string)
		wantLine := fmt.Sprintf("- %s (%s)", oversizedPNG, promptImageSkipSingleSize)
		if !strings.Contains(gotText, wantLine) {
			t.Fatalf("expected %q in text block:\n%s", wantLine, gotText)
		}
		if strings.Contains(gotText, "- "+smallPNG) || strings.Contains(gotText, "- "+oversizedFake) {
			t.Fatalf("unexpected entry in skipped notice:\n%s", gotText)
		}

		// When all referenced images exceed single-image limit, still emit text notice with 0 image blocks.
		onlyHugePrompt := fmt.Sprintf("Look at [image:%s]", oversizedPNG)
		onlyHugeBlocks := buildACPPromptBlocks(onlyHugePrompt, dir, dir, collieHome, true)
		if len(onlyHugeBlocks) != 1 {
			t.Fatalf("all-skipped blocks len = %d, want 1 text block", len(onlyHugeBlocks))
		}
		if txt, _ := onlyHugeBlocks[0]["text"].(string); !strings.Contains(txt, wantLine) {
			t.Fatalf("all-skipped text missing %q:\n%s", wantLine, txt)
		}
	})

	t.Run("total_size_limit", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		collieHome := filepath.Join(dir, ".collie")

		// Three 3.5 MiB PNGs total 10.5 MiB (> 10 MiB); first two + trailing tiny PNG fit, third is skipped.
		const chunkSize = 3*1024*1024 + 512*1024
		bigBytes := makePaddedPNGBytes(t, chunkSize)
		p1 := filepath.Join(dir, "part1.png")
		p2 := filepath.Join(dir, "part2.png")
		p3 := filepath.Join(dir, "part3.png")
		p4 := filepath.Join(dir, "part4-small.png")
		for _, p := range []string{p1, p2, p3} {
			if err := os.WriteFile(p, bigBytes, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(p4, makeTinyPNGBytes(t), 0o600); err != nil {
			t.Fatal(err)
		}

		promptText := fmt.Sprintf("[image:%s] [image:%s] [image:%s] [image:%s]", p1, p2, p3, p4)
		blocks := buildACPPromptBlocks(promptText, dir, dir, collieHome, true)
		if len(blocks) != 4 {
			t.Fatalf("blocks len = %d, want 4 (1 text + p1 + p2 + p4)", len(blocks))
		}
		gotText, _ := blocks[0]["text"].(string)
		wantLine := fmt.Sprintf("- %s (%s)", p3, promptImageSkipTotalSize)
		if !strings.Contains(gotText, wantLine) {
			t.Fatalf("expected total-size skip line %q in text block:\n%s", wantLine, gotText)
		}
		for _, kept := range []string{p1, p2, p4} {
			if strings.Contains(gotText, "- "+kept) {
				t.Fatalf("inlined image %q must not appear in skipped list:\n%s", kept, gotText)
			}
		}
	})
}

func TestDeliverBatchDuplicateQuoteFolding(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 12, 31, 1, 30, 0, 0, time.UTC)

	t.Run("same_source_same_session_source_context_folds_and_preserves_originals", func(t *testing.T) {
		t.Parallel()
		sharedCtx := "Alice: Canary error rate jumped to 2.1%.\nBob: Checking upstream timeouts now."
		t1 := &Trigger{
			ID:            "t101",
			Source:        "chat",
			Channel:       "feishu",
			From:          "feishu",
			Thread:        mainThread,
			At:            ts,
			SourceContext: sharedCtx,
			Text:          "先看网关日志",
			Meta:          map[string]string{triggerMetaChannelTag: "group"},
		}
		t2 := &Trigger{
			ID:            "t102",
			Source:        "chat",
			Channel:       "feishu",
			From:          "feishu",
			Thread:        mainThread,
			At:            ts.Add(time.Second),
			SourceContext: sharedCtx,
			Text:          "顺便把最近 10 分钟 502 统计出来",
			Meta:          map[string]string{triggerMetaChannelTag: "group"},
		}
		t3 := &Trigger{
			ID:            "t103",
			Source:        "chat",
			Channel:       "feishu",
			From:          "feishu",
			Thread:        mainThread,
			At:            ts.Add(2 * time.Second),
			SourceContext: sharedCtx,
			Text:          "再确认要不要回滚",
			Meta:          map[string]string{triggerMetaChannelTag: "group"},
		}

		prompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{t1, t2, t3})
		if got := strings.Count(prompt, "Canary error rate jumped to 2.1%."); got != 1 {
			t.Fatalf("expected shared SourceContext rendered once, got %d:\n%s", got, prompt)
		}
		if got := strings.Count(prompt, "Quoted context: [same as #t101 above]"); got != 2 {
			t.Fatalf("expected 2 folded context notices referencing #t101, got %d:\n%s", got, prompt)
		}
		for _, wantBody := range []string{"先看网关日志", "顺便把最近 10 分钟 502 统计出来", "再确认要不要回滚"} {
			if !strings.Contains(prompt, wantBody) {
				t.Fatalf("missing message body %q in prompt:\n%s", wantBody, prompt)
			}
		}
		// Hard constraint: original trigger records remain untouched.
		if t1.SourceContext != sharedCtx || t2.SourceContext != sharedCtx || t3.SourceContext != sharedCtx {
			t.Fatalf("original Trigger.SourceContext was mutated")
		}
		if t2.Text != "顺便把最近 10 分钟 502 统计出来" || t3.Text != "再确认要不要回滚" {
			t.Fatalf("original Trigger.Text was mutated")
		}
	})

	t.Run("same_source_same_session_external_quote_folds", func(t *testing.T) {
		t.Parallel()
		qText := "Release checklist:\n1. Run unit tests\n2. Verify canary metrics"
		t1 := &Trigger{
			ID:          "t201",
			Source:      "chat",
			Channel:     "bridge",
			From:        "you",
			SourceLabel: "Bridge · #ops",
			Thread:      mainThread,
			At:          ts,
			Text:        "第一步已完成",
			Meta:        map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		t2 := &Trigger{
			ID:          "t202",
			Source:      "chat",
			Channel:     "bridge",
			From:        "you",
			SourceLabel: "Bridge · #ops",
			Thread:      mainThread,
			At:          ts.Add(time.Second),
			Text:        "第二步正在跑压测",
			Meta:        map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		t3 := &Trigger{
			ID:          "t203",
			Source:      "chat",
			Channel:     "bridge",
			From:        "you",
			SourceLabel: "Bridge · #ops",
			Thread:      mainThread,
			At:          ts.Add(2 * time.Second),
			Text:        "", // quote-only trigger
			Meta:        map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}

		prompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{t1, t2, t3})
		if got := strings.Count(prompt, "1. Run unit tests"); got != 1 {
			t.Fatalf("expected external quote body rendered once, got %d:\n%s", got, prompt)
		}
		if got := strings.Count(prompt, "[Quoted message from Alice: same as #t201 above]"); got != 2 {
			t.Fatalf("expected 2 folded external quote notices, got %d:\n%s", got, prompt)
		}
		if !strings.Contains(prompt, "第一步已完成") || !strings.Contains(prompt, "第二步正在跑压测") {
			t.Fatalf("message bodies lost in prompt:\n%s", prompt)
		}
		if t2.Meta[triggerMetaQuoteText] != qText || t3.Meta[triggerMetaQuoteText] != qText {
			t.Fatalf("original Trigger.Meta external quote was mutated")
		}
	})

	t.Run("same_source_same_session_inline_reply_and_feishu_quote_fold", func(t *testing.T) {
		t.Parallel()
		// 1) In-app reply quote ([In reply to ...]) with Entry set.
		replyHdr := formatReplyQuoteContext(&Quote{Entry: "e1", Who: "Collie", Text: "Plan A: cut traffic first.\nPlan B: scale up."})
		w1 := &Trigger{
			ID:     "t301",
			Source: "chat",
			From:   "you",
			Thread: mainThread,
			At:     ts,
			Text:   replyHdr + "\n先按 Plan A 执行",
		}
		w2 := &Trigger{
			ID:     "t302",
			Source: "chat",
			From:   "you",
			Thread: mainThread,
			At:     ts.Add(time.Second),
			Text:   replyHdr + "\n同时把 Plan B 备好",
		}
		webPrompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{w1, w2})
		if got := strings.Count(webPrompt, "Plan A: cut traffic first."); got != 1 {
			t.Fatalf("expected inline reply quote once, got %d:\n%s", got, webPrompt)
		}
		if !strings.Contains(webPrompt, "[In reply to same message as #t301 above]") {
			t.Fatalf("missing folded inline reply quote:\n%s", webPrompt)
		}
		if !strings.Contains(webPrompt, "先按 Plan A 执行") || !strings.Contains(webPrompt, "同时把 Plan B 备好") {
			t.Fatalf("inline reply message bodies lost:\n%s", webPrompt)
		}
		if !strings.HasPrefix(w2.Text, replyHdr) {
			t.Fatalf("original inline trigger text mutated: %q", w2.Text)
		}

		// 2) Inline structured external quote block ([Quoted message from ...]) inside Trigger.Text.
		extHdr := formatReplyQuoteContext(&Quote{Who: "Alice", Text: "Step 1: drain.\nStep 2: deploy."})
		e1 := &Trigger{
			ID:     "t305",
			Source: "chat",
			From:   "you",
			Thread: mainThread,
			At:     ts,
			Text:   extHdr + "\n先执行 Step 1",
		}
		e2 := &Trigger{
			ID:     "t306",
			Source: "chat",
			From:   "you",
			Thread: mainThread,
			At:     ts.Add(time.Second),
			Text:   extHdr + "\n确认完继续 Step 2",
		}
		extPrompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{e1, e2})
		if got := strings.Count(extPrompt, "Step 1: drain."); got != 1 {
			t.Fatalf("expected inline external quote once, got %d:\n%s", got, extPrompt)
		}
		if !strings.Contains(extPrompt, "[Quoted message from Alice: same as #t305 above]") {
			t.Fatalf("missing folded inline external quote:\n%s", extPrompt)
		}
		if !strings.Contains(extPrompt, "先执行 Step 1") || !strings.Contains(extPrompt, "确认完继续 Step 2") {
			t.Fatalf("inline external quote message bodies lost:\n%s", extPrompt)
		}

		// 3) Feishu inbound quoted parent block ([引用消息]\n> ...).
		feishuQuote := "[引用消息]\n> 数据库主库 CPU 飙升至 95%\n> 慢查询集中在 orders 表"
		f1 := &Trigger{
			ID:      "t303",
			Source:  "chat",
			Channel: "feishu",
			From:    "feishu",
			Thread:  mainThread,
			At:      ts,
			Text:    feishuQuote + "\n\n看下是不是缺索引",
		}
		f2 := &Trigger{
			ID:      "t304",
			Source:  "chat",
			Channel: "feishu",
			From:    "feishu",
			Thread:  mainThread,
			At:      ts.Add(time.Second),
			Text:    feishuQuote + "\n\n顺便导出前 5 条慢 SQL",
		}
		fPrompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{f1, f2})
		if got := strings.Count(fPrompt, "数据库主库 CPU 飙升至 95%"); got != 1 {
			t.Fatalf("expected Feishu quoted parent rendered once, got %d:\n%s", got, fPrompt)
		}
		if !strings.Contains(fPrompt, "[引用消息：引文同前一条 #t303]") {
			t.Fatalf("missing folded Feishu quote marker:\n%s", fPrompt)
		}
		if !strings.Contains(fPrompt, "看下是不是缺索引") || !strings.Contains(fPrompt, "顺便导出前 5 条慢 SQL") {
			t.Fatalf("Feishu message bodies lost:\n%s", fPrompt)
		}
	})

	t.Run("different_source_or_session_never_folds", func(t *testing.T) {
		t.Parallel()
		qText := "Shared incident summary line"
		// 1) Web vs Feishu
		webT := &Trigger{
			ID: "t401", Source: "chat", Channel: "", From: "you", Thread: mainThread, At: ts,
			SourceContext: qText, Text: "from web",
			Meta: map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		feishuT := &Trigger{
			ID: "t402", Source: "chat", Channel: "feishu", From: "feishu", Thread: mainThread, At: ts.Add(time.Second),
			SourceContext: qText, Text: "from feishu",
			Meta: map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		// 2) Different external rooms (SourceLabel)
		opsT := &Trigger{
			ID: "t403", Source: "chat", Channel: "bridge", From: "you", SourceLabel: "Bridge · #ops", Thread: mainThread, At: ts.Add(2 * time.Second),
			SourceContext: qText, Text: "from ops",
			Meta: map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		devT := &Trigger{
			ID: "t404", Source: "chat", Channel: "bridge", From: "you", SourceLabel: "Bridge · #dev", Thread: mainThread, At: ts.Add(3 * time.Second),
			SourceContext: qText, Text: "from dev",
			Meta: map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		// 3) Different thread (session)
		otherThreadT := &Trigger{
			ID: "t405", Source: "chat", Channel: "", From: "you", Thread: "work:alpha", At: ts.Add(4 * time.Second),
			SourceContext: qText, Text: "from other thread",
			Meta: map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}
		// 4) Feishu p2p vs Feishu group
		feishuGroupT := &Trigger{
			ID: "t406", Source: "chat", Channel: "feishu", From: "feishu", Thread: mainThread, At: ts.Add(5 * time.Second),
			SourceContext: qText, Text: "from feishu group",
			Meta: map[string]string{triggerMetaChannelTag: "group", triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: qText},
		}

		prompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{webT, feishuT, opsT, devT, otherThreadT, feishuGroupT})
		if strings.Contains(prompt, "same as #") || strings.Contains(prompt, "same as previous") {
			t.Fatalf("different source/session triggers must never fold quotes:\n%s", prompt)
		}
		// 6 triggers * 2 occurrences (SourceContext + ExternalQuote) = 12 full copies.
		if got := strings.Count(prompt, qText); got != 12 {
			t.Fatalf("expected 12 full quote occurrences across 6 distinct scopes, got %d:\n%s", got, prompt)
		}
	})

	t.Run("different_quote_strict_exact_match_only", func(t *testing.T) {
		t.Parallel()
		t1 := &Trigger{
			ID: "t501", Source: "chat", From: "you", Thread: mainThread, At: ts,
			SourceContext: "line 1\nline 2",
			Text:          "msg 1",
			Meta:          map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: "deploy v1"},
		}
		// Near-identical (1-char diff in context and quote text) must NOT fold.
		t2 := &Trigger{
			ID: "t502", Source: "chat", From: "you", Thread: mainThread, At: ts.Add(time.Second),
			SourceContext: "line 1\nline 3",
			Text:          "msg 2",
			Meta:          map[string]string{triggerMetaQuoteWho: "Alice", triggerMetaQuoteText: "deploy v2"},
		}
		// Same quote text but different author must NOT fold.
		t3 := &Trigger{
			ID: "t503", Source: "chat", From: "you", Thread: mainThread, At: ts.Add(2 * time.Second),
			SourceContext: "line 1\nline 2 ", // trailing space differs before clean? cleanSourceContext trims; use distinct char below
			Text:          "msg 3",
			Meta:          map[string]string{triggerMetaQuoteWho: "Bob", triggerMetaQuoteText: "deploy v1"},
		}
		t3.SourceContext = "line 1\nline 2!"

		prompt := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{t1, t2, t3})
		if strings.Contains(prompt, "same as #") || strings.Contains(prompt, "same as previous") {
			t.Fatalf("non-identical quotes must not fold:\n%s", prompt)
		}
		for _, want := range []string{"deploy v1", "deploy v2", "[Quoted message from Alice]", "[Quoted message from Bob]", "line 2!", "line 3"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("missing %q in prompt:\n%s", want, prompt)
			}
		}
	})

	t.Run("interleaved_scopes_and_no_cross_turn_cache", func(t *testing.T) {
		t.Parallel()
		qText := "Interleaved quote body"
		t1 := &Trigger{ID: "t601", Source: "chat", Channel: "", From: "you", Thread: mainThread, At: ts, SourceContext: qText, Text: "web 1"}
		t2 := &Trigger{ID: "t602", Source: "chat", Channel: "feishu", From: "feishu", Thread: mainThread, At: ts.Add(time.Second), SourceContext: qText, Text: "fs 1"}
		t3 := &Trigger{ID: "t603", Source: "chat", Channel: "", From: "you", Thread: mainThread, At: ts.Add(2 * time.Second), SourceContext: qText, Text: "web 2"}
		t4 := &Trigger{ID: "t604", Source: "chat", Channel: "feishu", From: "feishu", Thread: mainThread, At: ts.Add(3 * time.Second), SourceContext: qText, Text: "fs 2"}

		batch1 := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{t1, t2, t3, t4})
		if got := strings.Count(batch1, qText); got != 2 {
			t.Fatalf("expected 2 full quotes (one per scope), got %d:\n%s", got, batch1)
		}
		if !strings.Contains(batch1, "Quoted context: [same as #t601 above]") ||
			!strings.Contains(batch1, "Quoted context: [same as #t602 above]") {
			t.Fatalf("interleaved folding referenced wrong trigger:\n%s", batch1)
		}

		// Separate next delivery turn with the same scope + quote must NOT fold (no cross-turn cache).
		t5 := &Trigger{ID: "t605", Source: "chat", Channel: "", From: "you", Thread: mainThread, At: ts.Add(10 * time.Second), SourceContext: qText, Text: "web next turn"}
		batch2 := formatDeliverPrompt(routerName, false, "", 200, "collie", []*Trigger{t5})
		if strings.Contains(batch2, "same as") || !strings.Contains(batch2, qText) {
			t.Fatalf("next turn must not inherit previous batch quote state:\n%s", batch2)
		}
	})

	t.Run("worker_batched_followups_fold_same_scope", func(t *testing.T) {
		t.Parallel()
		ctxText := "Shared review thread context"
		w1 := &Trigger{ID: "t701", Source: "router", From: routerName, Thread: "work:wk1", At: ts, SourceContext: ctxText, Text: "first follow-up"}
		w2 := &Trigger{ID: "t702", Source: "router", From: routerName, Thread: "work:wk1", At: ts.Add(time.Second), SourceContext: ctxText, Text: "second follow-up"}
		prompt := formatDeliverPrompt("wk1", false, "", 200, "collie", []*Trigger{w1, w2})
		if got := strings.Count(prompt, ctxText); got != 1 {
			t.Fatalf("expected worker batched follow-ups to render shared context once, got %d:\n%s", got, prompt)
		}
		if !strings.Contains(prompt, "Quoted context: [same as #t701 above]") {
			t.Fatalf("worker batched follow-ups missing folded notice:\n%s", prompt)
		}
		if !strings.Contains(prompt, "first follow-up") || !strings.Contains(prompt, "second follow-up") {
			t.Fatalf("worker batched follow-ups lost bodies:\n%s", prompt)
		}
	})
}
