package web

import "testing"

// TestTopicSwitchQuintFiveBugsRegression verifies all 5 real state-machine bugs
// (plus the companion cross-topic LRU entry leak) discovered by formal
// verification of web/js/17a-notebook-threads.js and web/js/14-files-lightbox.js:
//  1. P1-1: Orphaned tdPageBusy / tdLoadingRoot permanent lock when switching
//     away mid-page/retry bumps tdOpenSeq and the new switch errors or cancels.
//  2. P1-2: Contiguous delete of an unrelated message leaves
//     _threadTopicDetail.revision stale, collapsing a 60-entry topic to a 1-row
//     localOnly stub with no retry path.
//  3. P1-3: Non-delete chat_revision bump (e.g. another topic renamed) truncates
//     an active long topic to 2 near-window rows with neither auto-reload nor
//     a retry banner.
//  4. P1-4 (+ companion LRU leak): enterTopicFilter({ immediate: true }) omits
//     tdRootFetchTried / tdEntries cleanup, causing both a 2-row deadlock on
//     re-entry/switch and a 60-entry cross-topic leak into the next topic's LRU.
//  5. P2-5: Normal-click degraded fallback omits tdRootFetchTried.clear(),
//     leaking the previous topic's failed-retry triedKey across topics.
func TestTopicSwitchQuintFiveBugsRegression(t *testing.T) {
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
function extractOptFn(src, sig) {
  return src.includes(sig) ? extractFn(src, sig) : "";
}

const nbSrc = fs.readFileSync("js/17a-notebook-threads.js", "utf8");
const lbSrc = fs.readFileSync("js/14-files-lightbox.js", "utf8");
const thSrc = fs.readFileSync("js/04c-collie-chat-threads.js", "utf8");
const chSrc = fs.readFileSync("js/04-collie-chat.js", "utf8");
const pgSrc = fs.readFileSync("js/04d-collie-chat-paging.js", "utf8");

const code = [
  extractFn(thSrc, "function topicThread("),
  extractFn(thSrc, "function computeReplyThreads("),
  extractFn(chSrc, "function resolveThread("),
  extractFn(pgSrc, "function mergeTdEntries("),
  extractFn(pgSrc, "function allKnownEntries("),
  extractFn(nbSrc, "function clearTopicSliceLRU("),
  extractFn(nbSrc, "function tsLRUSave("),
  extractFn(nbSrc, "function tsLRUSaveActive("),
  extractFn(nbSrc, "function tsLRUGet("),
  extractFn(nbSrc, "function clearPendingTopicSwitch("),
  extractFn(nbSrc, "function armPendingTopicSwitch("),
  extractFn(nbSrc, "function activeThreadTopic("),
  extractFn(nbSrc, "function resetTopicPaging("),
  extractOptFn(nbSrc, "function releaseStaleTopicLoadLocks("),
  extractFn(nbSrc, "function resolveActiveTopicThread("),
  extractFn(nbSrc, "function resolveFilteredSuperEntries("),
  extractFn(nbSrc, "function mergeThreadPage("),
  extractFn(nbSrc, "function applyFetchedTopicResult("),
  extractFn(nbSrc, "async function fetchThreadTopic("),
  extractFn(nbSrc, "async function loadThreadPage("),
  extractFn(nbSrc, "function hasTopicSliceMissing("),
  extractFn(nbSrc, "function ensureTopicSliceLoaded("),
  extractFn(nbSrc, "function commitStagedTopic("),
  extractFn(nbSrc, "function enterTopicFilter("),
  extractFn(nbSrc, "async function openTopicByTitle("),
  extractFn(nbSrc, "function reconcileThreadDrawerAfterTopicRevision("),
  extractFn(lbSrc, "function reconcileChatDeletion("),
].filter(Boolean).join("\n\n");

function makeHarness() {
  const apiCalls = [];
  let apiHandler = () => Promise.resolve(null);

  const sup = {
    chat_revision: 1,
    earlier: true,
    entries: [
      { id: "e10", role: "user", text: "near A1", topic: "Topic A" },
      { id: "e11", role: "collie", text: "near A2", topic: "Topic A" },
      { id: "e20", role: "user", text: "near B1", topic: "Topic B" },
      { id: "e21", role: "collie", text: "near B2", topic: "Topic B" },
    ],
    topics: [
      { root_id: "e10", topic: "Topic A", latest_id: "e11", entry_ids: ["e10", "e11"], total_count: 60 },
      { root_id: "e20", topic: "Topic B", latest_id: "e21", entry_ids: ["e20", "e21"], total_count: 40 },
    ],
    threads: [],
    workers: [],
  };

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
    tdPageLastTriggerAt: 0,
    _tdLoadLock: { rootSeq: 0, rootTriedKey: "", pageSeq: 0 },
    tdTopicRevisionReload: null,
    tdTopicRevisionReloadGen: 0,
    _topicHiddenHead: 0,
    _tsbUiSig: "",
    _lastMarkedRoot: null,
    _topicInfoCache: null,
    _knownEntriesCache: null,
    _lastRenderedSuperEntries: null,
    _topicSliceLRU: new Map(),
    tdRootFetchTried: new Set(),
    pendingTopicSwitch: null,
    pendingOlderCommit: null,
    pendingTopicRenameAnchor: null,
    stickyRenderedQuotes: new Set(),
    pendingSays: [],
    older: [],
    olderMore: null,
    anchorWin: null,
    replyTo: null,
    committingChatDeleteIds: new Set(),
    superSearchOpen: false,
    TOPIC_SLICE_LRU_MAX: 8,
    TOPIC_PENDING_SOFT_MS: 150,
    TOPIC_INIT_TAIL: 20,
    TD_CACHE_MAX: 400,
    identityProfile: { rev: 1 },
    curLang: () => "en",
    tx: (k, d) => d || k,
    $: () => null,
    setTimeout: () => 1,
    clearTimeout: () => {},
    performance: { now: () => Date.now() },
    setNbLoading: () => {},
    setReply: () => {},
    hideSearchPanel: () => {},
    closeSuperSearchFn: null,
    closeThreadDrawer: () => { ctx.activeThreadRoot = null; },
    exitTopicFilter: () => { ctx.activeThreadRoot = null; },
    isWideNotesViewport: () => true,
    DrawerShell: { clearNotesOverlay: () => {} },
    searchQuery: "",
    searchHits: [],
    searchFlat: [],
    mkTopicEl: () => ({ appendChild() {}, style: { setProperty() {} }, remove() {} }),
    cleanTopicText: (s) => String(s || "").trim(),
    topicDisp: (s) => String(s || "").trim(),
    normalizeTopicKey: (s) => String(s || "").trim().toLowerCase(),
    normalizePinnedTopicKey: (s) => String(s || "").trim().toLowerCase(),
    entryKey: (e) => e?.id || e?._localId || "",
    entryIdNum: (id) => Number(String(id || "").replace(/^e/, "")) || 0,
    toValidTs: () => 0,
    threadWhoLabel: (m) => m?.role || "",
    threadEntryPlainText: (e) => e?.text || "",
    threadTitleFromText: (t) => t || "",
    topicsConflict: (a, b) => !!(a && b && a.toLowerCase() !== b.toLowerCase()),
    isPendingChatDelete: () => false,
    pendingChatDeleteSig: () => "",
    isHiddenSuperEntry: () => false,
    getWorkerLookup: () => ({ byName: new Map() }),
    liveChatEntries: () => sup.entries.slice(),
    invalidateEntryCaches: () => { ctx._knownEntriesCache = null; ctx._topicInfoCache = null; },
    exitAnchorWindowToTail: () => {},
    getSavedTopicScrollPos: () => null,
    _savedAnchor: () => "",
    syncThreadTopicTail: () => false,
    syncTopicStageUI: () => {},
    syncTopicFilterHash: () => {},
    syncNotebookActiveArtifactMarks: () => {},
    flushParkedSuperRows: () => {},
    ingestEntryFileMeta: () => {},
    viewScroller: () => null,
    isCollieNearBottom: () => true,
    captureColliePos: () => null,
    focusEntryInTopicStage: () => true,
    toast: () => {},
    renderSuper: () => {
      if (ctx.activeThreadRoot) {
        const k = ctx.allKnownEntries();
        ctx.resolveFilteredSuperEntries(k, ctx.computeReplyThreads(k));
      }
    },
    commitTopicFilter: (canonRoot, focusMsgId, effAnchor, opts) => {
      ctx.activeThreadRoot = canonRoot;
      ctx.activeThreadAnchor = effAnchor || canonRoot;
      ctx._topicFilterFallbackTopic = ctx.cleanTopicText(opts?.fallbackTopic || "");
      ctx.renderSuper();
    },
    api: (url) => { apiCalls.push(url); return apiHandler(url, apiCalls.length); },
    console, Promise, Set, Map, Array, String, Number, Object, Math, Date, encodeURIComponent,
  };
  vm.createContext(ctx);
  vm.runInContext(code, ctx);
  return {
    ctx,
    apiCalls,
    setApi: (fn) => { apiHandler = fn; },
    flush: async () => { for (let i = 0; i < 60; i++) await Promise.resolve(); },
  };
}

function makeDeferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function fullPayload(rootId, topic, count = 60, nearIds = ["e10", "e11"], hasOlder = true) {
  const entry_ids = [rootId];
  const entries = [{ id: rootId, role: "user", text: topic + " root", topic }];
  for (let i = 1; i <= count - nearIds.length - 1; i++) {
    const id = "e" + (rootId === "e1" ? 100 + i : 200 + i);
    entry_ids.push(id);
    entries.push({ id, role: i % 2 ? "collie" : "user", text: topic + " #" + i, topic });
  }
  for (const nid of nearIds) {
    entry_ids.push(nid);
    entries.push({ id: nid, role: "user", text: topic + " " + nid, topic });
  }
  return {
    topic: {
      root_id: rootId,
      topic,
      latest_id: nearIds.at(-1),
      entry_ids,
      total_count: hasOlder ? count + 10 : count,
      has_older: hasOlder,
      has_newer: false,
    },
    entries,
    has_older: hasOlder,
    has_newer: false,
  };
}

(async () => {
  // 1a) P1-1a: Orphaned tdPageBusy permanent lock when switching mid-page and new switch fails or cancels;
  //     and stale page settlement must NEVER clobber a newer page load's tdPageBusy.
  {
    const h = makeHarness();
    const dPage1 = makeDeferred(), dSw = makeDeferred(), dPage2 = makeDeferred();
    let call = 0;
    h.setApi(() => {
      call++;
      if (call === 1) return Promise.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], true));
      if (call === 2) return dPage1.promise;
      if (call === 3) return dSw.promise;
      return dPage2.promise;
    });
    h.ctx.enterTopicFilter("e20", "", "e21", { fallbackTopic: "Topic B" });
    await h.flush();
    assert.equal(h.ctx.activeThreadRoot, "e2");

    // Start paging earlier (seq=1, tdPageBusy="before"), then click Topic A (seq=2), then Topic A fails with network error.
    const p1 = h.ctx.loadThreadPage("before", { auto: false });
    assert.equal(h.ctx.tdPageBusy, "before");
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    dSw.reject(new Error("network timeout"));
    await h.flush();

    assert.equal(h.ctx.activeThreadRoot, "e2", "failed switch stays on Topic B");
    assert.equal(h.ctx.tdPageBusy, "", "switching away and failing must NOT orphan tdPageBusy='before'");

    // Start a brand-new page load (seq=2) BEFORE stale dPage1 resolves; stale dPage1 MUST NOT clear new tdPageBusy!
    const p2 = h.ctx.loadThreadPage("before", { auto: false });
    assert.equal(h.ctx.tdPageBusy, "before", "new page load must dispatch cleanly after failed switch");
    dPage1.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], false));
    await p1;
    await h.flush();
    assert.equal(h.ctx.tdPageBusy, "before", "stale seq=1 page finally must NOT clobber newer seq=2 tdPageBusy");

    dPage2.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], false));
    await p2;
    await h.flush();
    assert.equal(h.ctx.tdPageBusy, "", "newer page load clears tdPageBusy on completion");
  }

  // 1b) P1-1b: Orphaned tdLoadingRoot permanent lock on degraded retry -> switch -> cancel/error.
  {
    const h = makeHarness();
    const dRetry1 = makeDeferred(), dSw = makeDeferred();
    let call = 0;
    h.setApi(() => {
      call++;
      if (call === 1) return Promise.resolve(null); // Topic B degrades
      if (call === 2) return dRetry1.promise;       // Manual retry on B (seq=1)
      if (call === 3) return dSw.promise;           // Click Topic A (seq=2)
      return Promise.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], true));
    });
    h.ctx.enterTopicFilter("e20", "", "e21", { fallbackTopic: "Topic B" });
    await h.flush();
    assert.equal(h.ctx.tdPageError, "before");

    await h.ctx.loadThreadPage("before", { auto: false });
    assert.equal(h.ctx.tdLoadingRoot, true);
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    dSw.reject(new Error("network timeout"));
    dRetry1.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], true));
    await h.flush();

    assert.equal(h.ctx.activeThreadRoot, "e20", "failed switch stays on degraded Topic B");
    assert.equal(h.ctx.tdLoadingRoot, false, "tdLoadingRoot must NOT stay permanently locked true");
    assert.equal(h.ctx.tdPageError, "before", "degraded Topic B must restore retry banner after canceled retry");

    // Manual retry must dispatch a real fetch and fully recover all 40 entries.
    const retried = await h.ctx.loadThreadPage("before", { auto: false });
    await h.flush();
    assert.equal(retried, true, "manual retry must dispatch after orphaned-lock recovery");
    assert.equal(h.ctx.activeThreadRoot, "e2");
    assert.equal(h.ctx.tdEntries.length, 40);
    assert.equal(h.ctx.tdPageError, "");
  }

  // 2) P1-2: Contiguous delete of an unrelated message keeps active 60-entry topic intact (aligned revision, no 1-row localOnly collapse).
  {
    const h = makeHarness();
    h.setApi(() => Promise.resolve(fullPayload("e1", "Topic A", 60, ["e10", "e11"], true)));
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flush();
    assert.equal(h.ctx.activeThreadRoot, "e1");
    assert.equal(h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true }).entries.length, 60);

    // Contiguous delete of unrelated e999 (rev 1 -> 2)
    const snap2 = { ...h.ctx.sup, chat_revision: 2, deleted_entries: ["e999"] };
    h.ctx.reconcileChatDeletion(snap2);
    h.ctx.sup.chat_revision = 2;
    await h.flush();

    assert.ok(h.ctx.activeThreadTopic(), "activeThreadTopic() must stay valid after contiguous unrelated delete");
    assert.equal(h.ctx._threadTopicDetail.revision, 2, "_threadTopicDetail.revision must advance to s.chat_revision");
    const afterView = h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true });
    assert.equal(afterView.th.localOnly, false, "must NOT collapse into a 1-row localOnly stub");
    assert.equal(afterView.entries.length, 60, "all 60 entries must remain rendered");

    // Re-entering the same already-hydrated active topic after LRU was cleared by reconcileChatDeletion
    // must NOT call resetTopicPaging() and wipe _threadTopicDetail / tdEntries.
    h.ctx.enterTopicFilter("e1", "", "e11", { fallbackTopic: "Topic A" });
    await h.flush();
    assert.ok(h.ctx.activeThreadTopic(), "re-entering already-hydrated topic after LRU clear must preserve _threadTopicDetail");
    assert.equal(h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true }).entries.length, 60, "all 60 entries must remain intact on same-topic re-entry");

    // Deleting a non-root entry inside Topic A (e101, rev 2 -> 3) cleans it cleanly without collapsing.
    const snap3 = { ...h.ctx.sup, chat_revision: 3, deleted_entries: ["e101"] };
    h.ctx.reconcileChatDeletion(snap3);
    h.ctx.sup.chat_revision = 3;
    await h.flush();
    const afterDelInTopic = h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true });
    assert.equal(afterDelInTopic.th.localOnly, false);
    assert.equal(afterDelInTopic.entries.length, 59, "only the deleted entry e101 is removed");
    assert.equal(afterDelInTopic.entries.some((e) => e.id === "e101"), false);
  }

  // 3) P1-3: Non-delete chat_revision bump (e.g. another topic renamed) must NOT silently truncate active 60-entry topic to 2 rows.
  {
    const h = makeHarness();
    let allowReloadOk = true;
    h.setApi(() => allowReloadOk ? Promise.resolve(fullPayload("e1", "Topic A", 60, ["e10", "e11"], true)) : Promise.resolve(null));
    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flush();
    assert.equal(h.ctx.activeThreadRoot, "e1");
    assert.equal(h.apiCalls.length, 1);

    // 3a) Non-delete bump with working server -> automatically reloads full 60 entries & true root e1.
    const snap2 = { ...h.ctx.sup, chat_revision: 2, deleted_entries: [] };
    h.ctx.reconcileChatDeletion(snap2);
    h.ctx.sup.chat_revision = 2;
    await h.flush();
    assert.equal(h.apiCalls.length, 2, "truncated active topic must auto-reload after non-delete chat_revision bump");
    assert.equal(h.ctx.activeThreadRoot, "e1", "auto-reload must restore server true root");
    assert.equal(h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true }).entries.length, 60);
    assert.equal(h.ctx.tdPageError, "");

    // 3b) Non-delete bump when auto-reload fails -> exposes tdPageError="before" and manual retry recovers.
    allowReloadOk = false;
    const snap3 = { ...h.ctx.sup, chat_revision: 3, deleted_entries: [] };
    h.ctx.reconcileChatDeletion(snap3);
    h.ctx.sup.chat_revision = 3;
    await h.flush();
    assert.equal(h.apiCalls.length, 3, "second non-delete bump attempts auto-reload");
    assert.equal(h.ctx.tdPageError, "before", "failed auto-reload must expose retry banner");

    allowReloadOk = true;
    const retried = await h.ctx.loadThreadPage("before", { auto: false });
    await h.flush();
    assert.equal(retried, true, "manual retry must recover after failed revision reload");
    assert.equal(h.ctx.activeThreadRoot, "e1");
    assert.equal(h.ctx.tdEntries.length, 60);
    assert.equal(h.ctx.tdPageError, "");
  }

  // 4) P1-4 (+ companion LRU leak): enterTopicFilter({ immediate: true }) must NOT poison tdRootFetchTried or leak tdEntries across topics.
  {
    // 4a) Re-entry before first immediate fetch resolves must NOT deadlock at 2 rows with tdPageError="".
    const h = makeHarness();
    const d1 = makeDeferred(), d2 = makeDeferred();
    let call = 0;
    h.setApi(() => (++call === 1 ? d1.promise : d2.promise));
    h.ctx.enterTopicFilter("e10", "", "e11", { immediate: true, defaultBottom: true, fallbackTopic: "Topic A" });
    h.ctx.enterTopicFilter("e10", "", "e11", { immediate: true, defaultBottom: true, fallbackTopic: "Topic A" });
    assert.equal(h.apiCalls.length, 2, "re-entering immediate:true must issue a fresh fetch instead of being blocked by stale triedKey");
    d1.resolve(fullPayload("e1", "Topic A", 60, ["e10", "e11"], true));
    d2.resolve(fullPayload("e1", "Topic A", 60, ["e10", "e11"], true));
    await h.flush();
    assert.equal(h.ctx.activeThreadRoot, "e1");
    assert.equal(h.ctx.resolveFilteredSuperEntries(h.ctx.allKnownEntries(), null, { full: true }).entries.length, 60);

    // 4b) Switching A(60) -> B(immediate:true, 40) must NOT leak A's 60 entries into B's tdEntries or LRU.
    const h2 = makeHarness();
    h2.setApi((url) => url.includes("e11")
      ? Promise.resolve(fullPayload("e1", "Topic A", 60, ["e10", "e11"], true))
      : Promise.resolve(fullPayload("e2", "Topic B", 40, ["e20", "e21"], true)));
    h2.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h2.flush();
    assert.equal(h2.ctx.tdEntries.length, 60);
    h2.ctx.enterTopicFilter("e20", "", "e21", { immediate: true, defaultBottom: true, fallbackTopic: "Topic B" });
    await h2.flush();
    assert.equal(h2.ctx.activeThreadRoot, "e2");
    assert.equal(h2.ctx.tdEntries.length, 40, "tdEntries must contain only Topic B entries (no leftover Topic A entries)");
    const lruB = h2.ctx._topicSliceLRU.get("e2");
    assert.equal(lruB.entries.length, 40, "Topic B LRU must NOT contain leaked Topic A entries");
    assert.equal(lruB.entries.some((e) => e.id === "e1"), false, "Topic A root must NOT appear in Topic B LRU");
  }

  // 5) P2-5: Normal-click degraded fallback must clear tdRootFetchTried so previous topic's failed-retry key never leaks across topics.
  {
    const h = makeHarness();
    h.setApi(() => Promise.resolve(null));
    h.ctx.enterTopicFilter("e20", "", "e21", { fallbackTopic: "Topic B" });
    await h.flush();
    await h.ctx.loadThreadPage("before", { auto: false }); // failed retry adds "e20|e21"
    await h.flush();
    assert.ok(h.ctx.tdRootFetchTried.has("e20|e21"));

    h.ctx.enterTopicFilter("e10", "", "e11", { fallbackTopic: "Topic A" });
    await h.flush();
    assert.equal(h.ctx.activeThreadRoot, "e10");
    assert.equal(h.ctx.tdPageError, "before");
    assert.equal(h.ctx.tdRootFetchTried.size, 0, "cross-topic degraded fallback must clear stale previous-topic triedKey");
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScript(t, ".", script)
	if err != nil {
		t.Fatalf("topic switch Quint 5-bug regression failed: %v\n%s", err, string(out))
	}
}
