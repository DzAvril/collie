package web

import "testing"

// TestTopicHistoryTriedKeyRegression verifies all 4 state-machine fixes for
// topic history cold-fetch poisoning and near-window truncation:
//  1. Duplicate click on the same topic pill while a cold switch is in flight
//     reuses the pending request instead of self-canceling it.
//  2. Canceling an in-flight cold switch clears its triedKey so re-entering the
//     topic performs a fresh /api/super/topics/view fetch and renders full history.
//  3. Cross-topic switch clears triedKey even when the previous topic had a
//     near-window root distinct from the server true root, and
//     reconcileChatDeletion clears tdRootFetchTried alongside the LRU.
//  4. fetchThreadTopic returning null on an in-flight chat_revision bump does
//     not lock the topic with _loaded: true (retries once safely, and falls back
//     without _loaded: true if retry also returns null), and LRU hits resolve
//     using lruRec.rootId rather than downgrading to a truncated sup.topics row.
func TestTopicHistoryTriedKeyRegression(t *testing.T) {
	t.Parallel()

	const script = `
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

function extractFn(src, sig) {
  const start = src.indexOf(sig);
  if (start < 0) throw new Error("missing function: " + sig);
  const end = src.indexOf("\n  }", start);
  if (end < 0) throw new Error("unclosed function: " + sig);
  return src.slice(start, end + 4);
}

const nbSrc = fs.readFileSync("js/17a-notebook-threads.js", "utf8");
const lbSrc = fs.readFileSync("js/14-files-lightbox.js", "utf8");

const fns = [
  extractFn(nbSrc, "function clearPendingTopicSwitch("),
  extractFn(nbSrc, "function armPendingTopicSwitch("),
  extractFn(nbSrc, "function applyFetchedTopicResult("),
  extractFn(nbSrc, "async function fetchThreadTopic("),
  extractFn(nbSrc, "function commitStagedTopic("),
  extractFn(nbSrc, "function enterTopicFilter("),
  extractFn(nbSrc, "function hasTopicSliceMissing("),
  extractFn(lbSrc, "function reconcileChatDeletion("),
].join("\n\n");

function makeHarness() {
  const apiCalls = [];
  const commits = [];
  const savedLRU = new Map();
  let lruCleared = 0;

  const sup = {
    chat_revision: 1,
    earlier: true,
    entries: [
      { id: "e10", role: "user", text: "near A1", topic: "Topic A" },
      { id: "e11", role: "assistant", text: "near A2", topic: "Topic A" },
      { id: "e20", role: "user", text: "near B1", topic: "Topic B" },
      { id: "e21", role: "assistant", text: "near B2", topic: "Topic B" },
    ],
    topics: [
      { root_id: "e10", topic: "Topic A", latest_id: "e11", entry_ids: ["e10", "e11"], total_count: 60, has_older: false, has_newer: false },
      { root_id: "e20", topic: "Topic B", latest_id: "e21", entry_ids: ["e20", "e21"], total_count: 40, has_older: false, has_newer: false },
    ],
    threads: [],
  };

  let apiHandler = () => { throw new Error("unexpected api call"); };

  const ctx = {
    sup,
    view: "collie",
    activeThreadRoot: null,
    activeThreadAnchor: "",
    _topicFilterFallbackTopic: "",
    _threadTopicDetail: null,
    tdEntries: [],
    tdOpenSeq: 0,
    tdLoadingRoot: false,
    tdPageBusy: "",
    tdPageError: "",
    tdPageNoProgress: "",
    tdRootFetchTried: new Set(),
    pendingTopicSwitch: null,
    pendingOlderCommit: null,
    stickyRenderedQuotes: new Set(),
    _lastRenderedSuperEntries: null,
    older: [],
    olderMore: null,
    anchorWin: null,
    replyTo: null,
    setReply: () => {},
    invalidateEntryCaches: () => {},
    closeSuperSearchFn: null,
    hideSearchPanel: () => {},
    searchQuery: "",
    searchHits: [],
    searchFlat: [],
    closeThreadDrawer: () => {},
    promotedPendingKeys: new Map(),
    committingChatDeleteIds: new Set(),
    TOPIC_PENDING_SOFT_MS: 150,
    $: () => null,
    setTimeout: () => 1,
    clearTimeout: () => {},
    setNbLoading: () => {},
    renderSuper: () => {},
    toast: (msg) => { throw new Error("unexpected toast: " + msg); },
    tx: (k) => k,
    mkTopicEl: () => ({ appendChild() {}, style: { setProperty() {} }, remove() {} }),
    cleanTopicText: (s) => String(s || "").trim(),
    normalizeTopicKey: (s) => String(s || "").trim().toLowerCase(),
    entryIdNum: (id) => Number(String(id || "").replace(/^e/, "")) || 0,
    getSavedTopicScrollPos: () => null,
    _savedAnchor: () => "",
    allKnownEntries: () => sup.entries.slice(),
    computeReplyThreads: (entries) => {
      const byId = new Map((entries || []).map((e) => [e.id, e]));
      const allThreads = new Map();
      const allMsgToRoot = new Map();
      for (const t of sup.topics || []) {
        const list = (t.entry_ids || []).map((id) => byId.get(id)).filter(Boolean);
        const obj = {
          rootId: t.root_id,
          topic: t.topic,
          latest: { id: t.latest_id },
          entryIDs: t.entry_ids || [],
          totalCount: t.total_count || list.length,
          list,
          hasOlder: !!t.has_older,
          hasNewer: !!t.has_newer,
          paged: t.has_older != null && !!t.has_older,
        };
        allThreads.set(t.root_id, obj);
        for (const id of (t.entry_ids || [])) allMsgToRoot.set(id, t.root_id);
      }
      if (ctx._threadTopicDetail?.topic?.root_id) {
        const t = ctx._threadTopicDetail.topic;
        const tById = new Map(ctx.tdEntries.map((e) => [e.id, e]));
        const list = (t.entry_ids || []).map((id) => tById.get(id) || byId.get(id)).filter(Boolean);
        const obj = {
          rootId: t.root_id,
          topic: t.topic,
          latest: { id: t.latest_id },
          entryIDs: t.entry_ids || [],
          totalCount: t.total_count || list.length,
          list,
          hasOlder: !!t.has_older,
          hasNewer: !!t.has_newer,
          paged: !!t.has_older || !!t.has_newer,
        };
        allThreads.set(t.root_id, obj);
        for (const id of (t.entry_ids || [])) allMsgToRoot.set(id, t.root_id);
      }
      return { byId, allThreads, allMsgToRoot };
    },
    resolveThread: (info, rootId, anchorId = "") => {
      if (!info) return null;
      return info.allThreads.get(rootId)
        || (anchorId ? info.allThreads.get(info.allMsgToRoot.get(anchorId) || "") : null)
        || info.allThreads.get(info.allMsgToRoot.get(rootId) || "")
        || null;
    },
    activeThreadTopic: () => ctx._threadTopicDetail?.topic || null,
    mergeTdEntries: (entries) => {
      const m = new Map(ctx.tdEntries.map((e) => [e.id, e]));
      for (const e of (entries || [])) if (e?.id) m.set(e.id, e);
      ctx.tdEntries = [...m.values()].sort((a, b) => ctx.entryIdNum(a.id) - ctx.entryIdNum(b.id));
    },
    syncThreadTopicTail: () => false,
    tsLRUSaveActive: () => {},
    tsLRUSave: (detail, entries) => {
      if (detail?.topic?.root_id) {
        savedLRU.set(detail.topic.root_id, {
          rootId: detail.topic.root_id,
          revision: detail.revision,
          topic: { ...detail.topic },
          entries: entries.slice(),
        });
      }
    },
    tsLRUGet: (rootId, topic) => {
      if (savedLRU.has(rootId)) return savedLRU.get(rootId);
      const tk = ctx.normalizeTopicKey(topic);
      for (const rec of savedLRU.values()) {
        if (tk && ctx.normalizeTopicKey(rec.topic?.topic) === tk) return rec;
      }
      return null;
    },
    clearTopicSliceLRU: () => { savedLRU.clear(); lruCleared++; },
    resetTopicPaging: () => { ctx.tdLoadingRoot = false; ctx.tdPageBusy = ctx.tdPageError = ctx.tdPageNoProgress = ""; },
    commitTopicFilter: (canonRoot, focusMsgId, effAnchor, opts, info, prev) => {
      ctx.activeThreadRoot = canonRoot;
      ctx.activeThreadAnchor = effAnchor || "";
      const resolved = ctx.resolveThread(info, canonRoot, effAnchor);
      commits.push({ canonRoot, focusMsgId, effAnchor, _loaded: !!opts?._loaded, prev, resolved });
    },
    ensureTopicSliceLoaded: () => {},
    openTopicByTitle: () => {},
    ingestEntryFileMeta: () => {},
    mergeThreadPage: (prev, res) => res.topic,
    exitAnchorWindowToTail: () => {},
    api: (url) => {
      apiCalls.push(url);
      return apiHandler(url, apiCalls.length);
    },
    console,
    Promise,
    Set,
    Map,
    Array,
    String,
    Number,
    Object,
    encodeURIComponent,
    setTimeoutFn: setTimeout,
  };

  vm.createContext(ctx);
  vm.runInContext(fns, ctx);

  return {
    ctx,
    apiCalls,
    commits,
    savedLRU,
    getLruCleared: () => lruCleared,
    setApiHandler: (fn) => { apiHandler = fn; },
    flushMicrotasks: async () => {
      for (let i = 0; i < 20; i++) await Promise.resolve();
    },
  };
}

function makeDeferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function fullTopicPayload(rootId, topic, count = 60, hasOlder = true) {
  const entry_ids = [];
  const entries = [];
  for (let i = 1; i <= count; i++) {
    const id = "e" + (1000 + i);
    entry_ids.push(id);
    entries.push({ id, role: i % 2 ? "user" : "assistant", text: topic + " #" + i, topic });
  }
  entry_ids[0] = rootId;
  entries[0].id = rootId;
  return {
    topic: {
      root_id: rootId,
      topic,
      latest_id: entry_ids.at(-1),
      entry_ids,
      total_count: hasOlder ? count + 10 : count,
      has_older: hasOlder,
      has_newer: false,
    },
    entries,
  };
}

(async () => {
  // Scenario 1: In-flight cold fetch + duplicate click on same pill reuses pending request.
  {
    const h = makeHarness();
    const d1 = makeDeferred();
    h.setApiHandler(() => d1.promise);

    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    assert.equal(h.apiCalls.length, 1, "first click triggers cold fetch");
    assert.ok(h.ctx.pendingTopicSwitch, "pendingTopicSwitch must be armed");

    // Second click on same pill (same near-window rootId / fallbackTopic)
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "topic a" });
    assert.equal(h.apiCalls.length, 1, "duplicate click must reuse in-flight request");
    assert.equal(h.commits.length, 0, "duplicate click must not prematurely commit 2-entry slice");

    d1.resolve(fullTopicPayload("e1", "Topic A", 60, true));
    await h.flushMicrotasks();
    assert.equal(h.commits.length, 1, "resolved in-flight request commits once");
    assert.equal(h.commits[0].canonRoot, "e1", "commits server true root_id");
    assert.equal(h.commits[0].resolved.list.length, 60, "commits full 60 entries");
    assert.equal(h.commits[0].resolved.hasOlder, true, "preserves hasOlder=true");
  }

  // Scenario 2: Cold fetch canceled -> re-enter topic still cold-fetches full history (no triedKey poisoning).
  {
    const h = makeHarness();
    const d1 = makeDeferred();
    const d2 = makeDeferred();
    h.setApiHandler((_, n) => (n === 1 ? d1.promise : d2.promise));

    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    assert.equal(h.apiCalls.length, 1);
    assert.ok(h.ctx.tdRootFetchTried.size > 0);

    // Cancel pending switch (simulates switching away to another view/topic).
    h.ctx.clearPendingTopicSwitch({ cancel: true });
    assert.equal(h.ctx.tdRootFetchTried.size, 0, "clearPendingTopicSwitch must delete triedKey");

    // Re-enter Topic A -> must cold fetch again instead of falling through to 2-row slice.
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    assert.equal(h.apiCalls.length, 2, "re-enter after cancel must issue fresh cold fetch");

    // Resolving stale d1 must be ignored.
    d1.resolve(fullTopicPayload("e1", "Topic A", 2, false));
    await h.flushMicrotasks();
    assert.equal(h.commits.length, 0, "stale canceled fetch must not commit");

    d2.resolve(fullTopicPayload("e1", "Topic A", 60, true));
    await h.flushMicrotasks();
    assert.equal(h.commits.length, 1, "fresh fetch commits full slice");
    assert.equal(h.commits[0].resolved.list.length, 60, "renders full 60 entries");
  }

  // Scenario 3: Cross-topic switch with near-window root vs server true root + reconcileChatDeletion clears tdRootFetchTried.
  {
    const h = makeHarness();
    h.setApiHandler((url) => {
      if (url.includes("e11")) return Promise.resolve(fullTopicPayload("e1", "Topic A", 60, true));
      return Promise.resolve(fullTopicPayload("e2", "Topic B", 40, true));
    });

    // Inject a stale near-window triedKey for Topic A ("e10|e11") while active true root is "e1".
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flushMicrotasks();
    assert.equal(h.ctx.activeThreadRoot, "e1");
    h.ctx.tdRootFetchTried.add("e10|e11");

    // Switch directly to Topic B (without returning to main chat).
    h.ctx.enterTopicFilter("e20", "", "e21", { fallbackTopic: "Topic B" });
    await h.flushMicrotasks();
    assert.equal(h.ctx.activeThreadRoot, "e2");
    assert.equal(h.ctx.tdRootFetchTried.has("e10|e11"), false, "cross-topic switch must clear stale near-window triedKey");

    // reconcileChatDeletion must clear both LRU and tdRootFetchTried.
    h.ctx.tdRootFetchTried.add("e20|e21");
    h.ctx.reconcileChatDeletion({ chat_revision: 2, deleted_entries: ["e999"], entries: h.ctx.sup.entries });
    assert.equal(h.getLruCleared(), 1, "reconcileChatDeletion clears LRU");
    assert.equal(h.ctx.tdRootFetchTried.size, 0, "reconcileChatDeletion must clear tdRootFetchTried");
  }

  // Scenario 4a: fetchThreadTopic returns null on chat_revision race -> retries once safely, never locks _loaded:true on fallback.
  {
    const h = makeHarness();
    let call = 0;
    h.setApiHandler(() => {
      call++;
      if (call === 1) {
        // Simulate in-flight chat_revision bump so fetchThreadTopic returns null.
        h.ctx.sup.chat_revision = 2;
        return Promise.resolve(fullTopicPayload("e1", "Topic A", 60, true));
      }
      return Promise.resolve(fullTopicPayload("e1", "Topic A", 60, true));
    });

    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flushMicrotasks();
    assert.equal(h.apiCalls.length, 2, "chat_revision race must trigger one safe retry");
    assert.equal(h.commits.length, 1, "retry commits full topic");
    assert.equal(h.commits[0].canonRoot, "e1");
    assert.equal(h.commits[0].resolved.list.length, 60);

    // If both initial attempt and retry return null (persistent empty/race), fallback must NOT set _loaded:true.
    const h2 = makeHarness();
    h2.setApiHandler(() => Promise.resolve(null));
    h2.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h2.flushMicrotasks();
    assert.equal(h2.apiCalls.length, 2, "retries at most once to avoid infinite loop");
    assert.equal(h2.commits.length, 1, "falls back after retry");
    assert.equal(h2.commits[0]._loaded, false, "fallback after null must NOT lock topic with _loaded:true");
    assert.equal(h2.ctx.tdRootFetchTried.size, 0, "fallback after null must leave triedKey clear");
  }

  // Scenario 4b: LRU hit resolves using lruRec.rootId ("e1") instead of downgrading to sup.topics near-window ("e10").
  {
    const h = makeHarness();
    const cached = fullTopicPayload("e1", "Topic A", 60, true);
    h.savedLRU.set("e1", {
      rootId: "e1",
      revision: 1,
      topic: cached.topic,
      entries: cached.entries,
    });

    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flushMicrotasks();
    assert.equal(h.apiCalls.length, 0, "LRU hit must not fire cold fetch");
    assert.equal(h.commits.length, 1, "LRU hit commits immediately");
    assert.equal(h.commits[0].canonRoot, "e1", "LRU hit must keep server true rootId");
    assert.equal(h.commits[0].resolved.list.length, 60, "LRU hit must keep full 60 entries");
    assert.equal(h.commits[0].resolved.hasOlder, true, "LRU hit must preserve hasOlder=true (not downgrade to sup.topics near-window false)");
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScript(t, ".", script)
	if err != nil {
		t.Fatalf("topic history triedKey regression failed: %v\n%s", err, string(out))
	}
}
