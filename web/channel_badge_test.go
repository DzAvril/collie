package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuiltinChannelBadgePresentation verifies presentation-layer derivation of
// built-in IM channel badges (feishu, wechat, telegram) from Entry.Channel:
//   - compact .src-badge.is-channel styling & forced-colors parity in web/ & docs/demo/
//   - web/cache.js retention of entry.channel without polluting re quotes
//   - real i18n.js ZH/EN switching, source_label priority, and CopyOpen isolation
//   - consecutive same-channel burst suppression & srcSig/msgSig invalidation in 06-super-render.js
//   - search/timeline & provider-name sharing across the lazy panels bridge
func TestBuiltinChannelBadgePresentation(t *testing.T) {
	t.Parallel()

	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"AppCSS", string(AppCSS())},
		{"docs/demo/app.css", string(demoCSSBytes)},
	} {
		for _, want := range []string{
			".src-badge.is-channel {",
			".src-badge.is-channel .src-badge-ico {",
			"#v-collie .mine > .src-badge.is-channel {",
			".src-badge, .src-badge.is-channel { border: 1px solid CanvasText; background: Canvas; color: CanvasText; }",
		} {
			if !strings.Contains(tc.src, want) {
				t.Errorf("%s: missing %q", tc.name, want)
			}
		}
	}

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	panelsJSPath := filepath.Join(tmpDir, "app-panels.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(panelsJSPath, AppPanelsJS(), 0o600); err != nil {
		t.Fatalf("write app-panels.js: %v", err)
	}
	demoAppJSPath := filepath.Join("..", "docs", "demo", "app.js")
	demoPanelsJSPath := filepath.Join("..", "docs", "demo", "app-panels.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const demoCacheSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "cache.js"), "utf8");
assert.equal(cacheSrc, demoCacheSrc, "docs/demo/cache.js must stay synced with web/cache.js");

function makeStubEl() {
  const attrs = new Map();
  const kids = new Map();
  const el = {
    tagName: "DIV",
    hidden: false,
    disabled: false,
    value: "",
    textContent: "",
    innerHTML: "",
    dataset: {},
    style: { setProperty() {}, removeProperty() {} },
    classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() { return true; },
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    scrollTo() {},
    requestIdleCallback: () => 0,
    cancelIdleCallback() {},
    querySelector: (sel) => {
      if (!kids.has(sel)) kids.set(sel, makeStubEl());
      return kids.get(sel);
    },
    querySelectorAll: () => [],
    closest: () => null,
    getAttribute: (k) => (attrs.has(k) ? attrs.get(k) : null),
    setAttribute: (k, v) => { attrs.set(k, String(v)); },
    removeAttribute: (k) => { attrs.delete(k); },
    getBoundingClientRect: () => ({ top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0 }),
    append() {},
    appendChild() {},
    replaceChildren() {},
    remove() {},
    focus() {},
    blur() {},
    scrollIntoView() {},
    showModal() {},
    close() {},
  };
  return el;
}

async function runSuite(label, appPath, panelsPath) {
  const appSrc = fs.readFileSync(appPath, "utf8");
  const panelsSrc = fs.readFileSync(panelsPath, "utf8");
  const lsMap = new Map();
  const fakeStorage = {
    getItem: (k) => (lsMap.has(k) ? lsMap.get(k) : null),
    setItem: (k, v) => { lsMap.set(k, String(v)); },
    removeItem: (k) => { lsMap.delete(k); },
  };
  const docEl = makeStubEl();
  const win = {
    console,
    Map, Set, WeakMap, WeakSet, Date, Math, RegExp, JSON, Array, Object, Number, String, Boolean, Promise, URL, URLSearchParams,
    setTimeout: () => 0,
    clearTimeout() {},
    setInterval: () => 0,
    clearInterval() {},
    requestAnimationFrame: () => 0,
    cancelAnimationFrame() {},
    localStorage: fakeStorage,
    sessionStorage: fakeStorage,
    location: { hash: "#/collie", href: "https://collie.local/#/collie", origin: "https://collie.local", pathname: "/", search: "" },
    history: { replaceState() {}, pushState() {} },
    navigator: { userAgent: "Mozilla/5.0", platform: "Linux", language: "zh-CN", clipboard: { writeText: async () => {} } },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    innerWidth: 1280,
    innerHeight: 800,
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() { return true; },
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    scrollTo() {},
    requestIdleCallback: () => 0,
    cancelIdleCallback() {},
    fetch: () => new Promise(() => {}),
    EventSource: class { constructor(u) { this.url = u; } addEventListener() {} close() {} },
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    CSS: { escape: (s) => String(s) },
    HTMLElement: { prototype: {} },
    HTMLDialogElement: { prototype: { closedBy: "any" } },
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    performance: { now: () => 0 },
    document: {
      documentElement: docEl,
      head: makeStubEl(),
      body: makeStubEl(),
      visibilityState: "visible",
      hidden: false,
      activeElement: null,
      hasFocus: () => true,
      getElementById: () => makeStubEl(),
      querySelector: () => makeStubEl(),
      querySelectorAll: () => [],
      createElement: () => makeStubEl(),
      addEventListener() {},
      removeEventListener() {},
    },
  };
  win.window = win;
  win.self = win;
  win.globalThis = win;

  const ctx = vm.createContext(win);
  vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  vm.runInContext(cacheSrc, ctx, { filename: "web/cache.js" });
  vm.runInContext(panelsSrc, ctx, { filename: panelsPath });

  const probe = "\nwindow.__CB = {\n" +
    "  renderSourceBadgeHtml, resolveEntrySourceBadge, builtinChannelDisplayLabel,\n" +
    "  resolveEntrySourceTarget, resolveCopyOpenTarget, buildSuperThreadItems, buildSuperUserItem,\n" +
    "  computeReplyThreads, entriesFingerprint, buildAppPanelsHost,\n" +
    "  setSup: (next) => { sup = next; },\n" +
    "  setUnreadMarker: (id) => { sessionUnreadMarkerId = id || \"\"; },\n" +
    "  getLang: () => curLang(),\n" +
    "};\n";
  const patchedApp = appSrc.replace(/\}\)\(\);\s*$/, probe + "})();\n");
  vm.runInContext(patchedApp, ctx, { filename: appPath });

  const CB = win.__CB;
  const panels = win.__collieRegisterPanels(CB.buildAppPanelsHost());

  // 1) Cache preserves trimmed channel, omits empty, and never copies re.channel.
  const cacheObj = win.__collieCache;
  assert.ok(cacheObj && typeof cacheObj.compactPayload === "function", label + ": __collieCache loaded");
  const compacted = cacheObj.compactPayload({
    entries: [
      { id: "e1", role: "user", at: "2026-12-27T10:00:00Z", text: "from wechat", channel: "  wechat  " },
      { id: "e2", role: "user", at: "2026-12-27T10:01:00Z", text: "from web", channel: "   ", re: { entry: "e1", who: "you", text: "q", channel: "wechat" } },
    ],
  });
  assert.equal(compacted.sup.entries[0].channel, "wechat", label + ": cache preserves trimmed channel");
  assert.equal("channel" in compacted.sup.entries[1], false, label + ": cache omits blank channel");
  assert.equal("channel" in (compacted.sup.entries[1].re || {}), false, label + ": cache does not attach channel to quote");

  // 2) Real i18n.js ZH <-> EN switching for all 3 built-in IM channels + explicit override + CopyOpen guard.
  win.CollieI18n.setLang("zh");
  assert.equal(CB.builtinChannelDisplayLabel("feishu"), "飞书", label + ": feishu ZH");
  assert.equal(CB.builtinChannelDisplayLabel("wechat"), "微信", label + ": wechat ZH");
  assert.equal(CB.builtinChannelDisplayLabel("telegram"), "Telegram", label + ": telegram ZH");
  assert.equal(CB.builtinChannelDisplayLabel("web"), "", label + ": web ignored");

  win.CollieI18n.setLang("en");
  assert.equal(CB.builtinChannelDisplayLabel("feishu"), "Feishu", label + ": feishu EN");
  assert.equal(CB.builtinChannelDisplayLabel("wechat"), "WeChat", label + ": wechat EN");
  assert.equal(CB.builtinChannelDisplayLabel("telegram"), "Telegram", label + ": telegram EN");

  const wxEnHtml = CB.renderSourceBadgeHtml({ role: "user", channel: "wechat" });
  assert.ok(wxEnHtml.includes('class="src-badge is-channel"') && wxEnHtml.includes('data-channel="wechat"') && wxEnHtml.includes(">WeChat<"), label + ": EN wechat badge");

  const bridgeHtml = CB.renderSourceBadgeHtml({ role: "user", channel: "wechat", source_label: "Bridge · #ops", source_url: "https://chat.example.com/1" });
  assert.ok(bridgeHtml.startsWith('<a class="src-badge is-link"') && bridgeHtml.includes("Bridge · #ops") && !bridgeHtml.includes("is-channel"), label + ": source_label overrides channel");

  // Non-user entries with channel must NOT derive a built-in channel badge, while explicit source_label still works.
  assert.equal(CB.resolveEntrySourceBadge({ role: "collie", channel: "feishu" }), null, label + ": collie role does not derive built-in channel badge");
  assert.equal(CB.renderSourceBadgeHtml({ role: "collie", channel: "feishu" }), "", label + ": collie role renders no built-in channel badge");
  assert.equal(CB.resolveEntrySourceBadge({ role: "event", channel: "wechat" }), null, label + ": event role does not derive built-in channel badge");
  const collieExplicit = CB.resolveEntrySourceBadge({ role: "collie", channel: "feishu", source_label: "Bridge · #ops" });
  assert.ok(collieExplicit && collieExplicit.label === "Bridge · #ops" && collieExplicit.kind === "explicit", label + ": collie role keeps explicit source_label");

  assert.equal(CB.resolveEntrySourceTarget({ id: "e1", role: "user", channel: "feishu" }), null, label + ": channel alone has no source target");
  assert.equal(CB.resolveCopyOpenTarget({ id: "e2", role: "collie", copy_open: true, channel: "feishu", re: { entry: "e1" } }, new Map([["e1", { id: "e1", role: "user", channel: "feishu" }]])), null, label + ": channel alone never activates CopyOpen");

  // 3) Consecutive same-channel burst suppression & reset boundaries + srcSig/msgSig invalidation.
  win.CollieI18n.setLang("zh");
  const localISO = (d, h, m, s) => new Date(2026, 11, d, h, m, s).toISOString();
  const entries = [
    { id: "e1", role: "user", at: localISO(27, 10, 0, 0), channel: "wechat", text: "burst 1" },
    { id: "e2", role: "user", at: localISO(27, 10, 0, 20), channel: "wechat", text: "burst 2 (same channel, suppressed)" },
    { id: "e3", role: "user", at: localISO(27, 10, 0, 40), channel: "telegram", text: "switch to telegram (shown)" },
    { id: "e4", role: "collie", at: localISO(27, 10, 1, 0), text: "collie reply" },
    { id: "e5", role: "user", at: localISO(27, 10, 1, 15), channel: "telegram", text: "after reply (shown again)" },
    { id: "e6", role: "user", at: localISO(27, 10, 20, 0), channel: "telegram", text: "after >10m time sep (shown again)" },
    { id: "e7", role: "user", at: localISO(27, 10, 20, 10), channel: "feishu", source_label: "Bridge · #ops", text: "explicit label (never suppressed)" },
    { id: "e8", role: "user", at: localISO(27, 10, 20, 20), channel: "feishu", text: "plain feishu after explicit label (shown)" },
    { id: "e9", role: "user", at: localISO(27, 10, 20, 30), channel: "", text: "web ui (no badge)" },
    { id: "e10", role: "user", at: localISO(27, 10, 20, 40), channel: "feishu", text: "feishu before visible event (shown)" },
    { id: "e11", role: "event", at: localISO(27, 10, 20, 50), text: "worker completed task" },
    { id: "e12", role: "user", at: localISO(27, 10, 21, 0), channel: "feishu", text: "feishu after visible event (shown again)" },
    { id: "e13", role: "user", at: localISO(27, 10, 21, 10), channel: "feishu", text: "feishu after unread-sep (shown again)" },
    { id: "e14", role: "user", at: localISO(27, 23, 59, 30), channel: "telegram", text: "telegram before midnight (shown)" },
    { id: "e15", role: "user", at: localISO(28, 0, 0, 30), channel: "telegram", text: "telegram after day-sep (shown again)" },
  ];
  const buildItems = (list) => {
    const th = CB.computeReplyThreads(list);
    return CB.buildSuperThreadItems({
      r: {},
      allEntries: list,
      knownEntries: list,
      onbActiveNow: false,
      isEmptyChat: false,
      curThreadInfo: th,
      knownThreadInfo: th,
      pendList: [],
      actionPendIds: new Set(),
      pinList: [],
      curDayStamp: "2026-12-28",
      msgCtx: { sig: "0", pendingById: new Map(), missedById: new Map(), ackById: new Map(), reactionById: new Map() },
      routerAuthErr: null,
      routerRegionErr: null,
    });
  };
  CB.setSup({ entries, threads: [], topics: [], pending: [], workers: [], router: {} });
  CB.setUnreadMarker("e13");
  const itemsZh = buildItems(entries);
  const byId = (arr, id) => arr.find((it) => it && it.entryId === id);

  const h1 = byId(itemsZh, "e1").render();
  const h2 = byId(itemsZh, "e2").render();
  const h3 = byId(itemsZh, "e3").render();
  const h5 = byId(itemsZh, "e5").render();
  const h6 = byId(itemsZh, "e6").render();
  const h7 = byId(itemsZh, "e7").render();
  const h8 = byId(itemsZh, "e8").render();
  const h9 = byId(itemsZh, "e9").render();
  const h10 = byId(itemsZh, "e10").render();
  const h12 = byId(itemsZh, "e12").render();
  const h13 = byId(itemsZh, "e13").render();
  const h14 = byId(itemsZh, "e14").render();
  const h15 = byId(itemsZh, "e15").render();

  assert.ok(h1.includes('class="src-badge is-channel"') && h1.includes(">微信<"), label + ": e1 shows WeChat ZH badge");
  assert.ok(!h2.includes("src-badge"), label + ": e2 consecutive same-channel burst suppresses duplicate badge");
  assert.ok(h3.includes('data-channel="telegram"') && h3.includes(">Telegram<"), label + ": e3 channel switch shows Telegram badge");
  assert.ok(h5.includes('data-channel="telegram"'), label + ": e5 after Collie reply restores badge");
  assert.ok(h6.includes('data-channel="telegram"'), label + ": e6 after >10m time-sep restores badge");
  assert.ok(h7.includes('class="src-badge"') && !h7.includes("is-channel") && h7.includes("Bridge · #ops"), label + ": e7 explicit source_label shown");
  assert.ok(h8.includes('data-channel="feishu"') && h8.includes(">飞书<"), label + ": e8 plain feishu after explicit label shows Feishu badge");
  assert.ok(!h9.includes("src-badge"), label + ": e9 Web UI bubble has no badge");
  assert.ok(h10.includes('data-channel="feishu"'), label + ": e10 feishu before visible event shows badge");
  assert.ok(itemsZh.some((it) => it && it.key === "e11" && it.role === "event"), label + ": e11 visible event rendered");
  assert.ok(h12.includes('data-channel="feishu"'), label + ": e12 after visible event restores badge");
  assert.ok(itemsZh.some((it) => it && it.key === "__unread__"), label + ": unread-sep rendered before e13");
  assert.ok(h13.includes('data-channel="feishu"'), label + ": e13 after unread-sep restores badge");
  assert.ok(h14.includes('data-channel="telegram"'), label + ": e14 telegram before midnight shows badge");
  const idx15 = itemsZh.findIndex((it) => it && it.entryId === "e15");
  assert.ok(idx15 > 0 && String((itemsZh[idx15 - 1] && itemsZh[idx15 - 1].key) || "").startsWith("__day:"), label + ": day-sep rendered immediately before e15");
  assert.ok(h15.includes('data-channel="telegram"'), label + ": e15 after day-sep restores badge");
  CB.setUnreadMarker("");

  // Switching locale must invalidate msgSig and re-render localized label.
  const sigE1Zh = byId(itemsZh, "e1").msgSig;
  win.CollieI18n.setLang("en");
  const itemsEn = buildItems(entries);
  assert.notEqual(byId(itemsEn, "e1").msgSig, sigE1Zh, label + ": locale switch invalidates msgSig");
  assert.ok(byId(itemsEn, "e1").render().includes(">WeChat<"), label + ": e1 EN badge after locale switch");
  assert.ok(byId(itemsEn, "e8").render().includes(">Feishu<"), label + ": e8 EN badge after locale switch");

  // Changing entry.channel must invalidate both entriesFingerprint (cache->live hydration) and msgSig.
  const altEntries = entries.map((x) => (x.id === "e1" ? { ...x, channel: "feishu" } : x));
  const noChEntries = entries.map((x) => (x.id === "e1" ? { ...x, channel: "" } : x));
  assert.notEqual(CB.entriesFingerprint(noChEntries), CB.entriesFingerprint(entries), label + ": hydrating channel invalidates entriesFingerprint");
  const itemsAlt = buildItems(altEntries);
  assert.notEqual(byId(itemsAlt, "e1").msgSig, byId(itemsEn, "e1").msgSig, label + ": channel mutation invalidates msgSig");

  // 4) Lazy panels bridge: collectLocalUserTimelineSeed preserves channel & buildSearchListParts derives localized .ss-src.
  win.CollieI18n.setLang("zh");
  const tlSeed = panels.collectLocalUserTimelineSeed();
  const tlE1 = tlSeed.find((x) => x.id === "e1");
  assert.equal(tlE1 && tlE1.channel, "wechat", label + ": timeline seed preserves channel");
  const srZh = panels.buildSearchListParts({
    q: "burst",
    isTopicMode: false, isMineMode: false, isEmptyQuery: false, isOverview: false,
    timelineHits: [], timelineHasMore: false, mineOverviewHasMore: false, moreLoading: false,
    shownTopics: [], totalTopics: 0, topicHasMore: false, topicsExpanded: false,
    activeHits: [
      { id: "e1", role: "user", at: "2026-12-27T10:00:00Z", snippet: "burst 1", channel: "wechat" },
      { id: "e3", role: "user", at: "2026-12-27T10:00:40Z", snippet: "switch", channel: "telegram" },
      { id: "e8", role: "user", at: "2026-12-27T10:20:20Z", snippet: "feishu msg", channel: "feishu" },
      { id: "e7", role: "user", at: "2026-12-27T10:20:10Z", snippet: "bridge msg", channel: "feishu", source_label: "Bridge · #ops" },
      { id: "e4", role: "collie", at: "2026-12-27T10:01:00Z", snippet: "collie reply", channel: "feishu" },
    ],
    hitsHasMore: false, hitsNextCursor: "",
    shownTasks: [], totalTasks: 0, workerHasMore: false, tasksExpanded: false,
    memResults: [], searchPending: false,
  });
  assert.ok(srZh.html.includes('<span class="ss-src" title="微信">微信</span>'), label + ": search hit wechat ZH");
  assert.ok(srZh.html.includes('<span class="ss-src" title="Telegram">Telegram</span>'), label + ": search hit telegram ZH");
  assert.ok(srZh.html.includes('<span class="ss-src" title="飞书">飞书</span>'), label + ": search hit feishu ZH");
  assert.ok(srZh.html.includes('<span class="ss-src" title="Bridge · #ops">Bridge · #ops</span>'), label + ": search hit explicit source_label wins");
  assert.equal((srZh.html.match(/<span class="ss-src" title="飞书">飞书<\/span>/g) || []).length, 1, label + ": search hit skips built-in channel badge on non-user role");

  win.CollieI18n.setLang("en");
  const srEn = panels.buildSearchListParts({
    q: "burst",
    isTopicMode: false, isMineMode: false, isEmptyQuery: false, isOverview: false,
    timelineHits: [], timelineHasMore: false, mineOverviewHasMore: false, moreLoading: false,
    shownTopics: [], totalTopics: 0, topicHasMore: false, topicsExpanded: false,
    activeHits: [
      { id: "e1", role: "user", at: "2026-12-27T10:00:00Z", snippet: "burst 1", channel: "wechat" },
      { id: "e8", role: "user", at: "2026-12-27T10:20:20Z", snippet: "feishu msg", channel: "feishu" },
    ],
    hitsHasMore: false, hitsNextCursor: "",
    shownTasks: [], totalTasks: 0, workerHasMore: false, tasksExpanded: false,
    memResults: [], searchPending: false,
  });
  assert.ok(srEn.html.includes('<span class="ss-src" title="WeChat">WeChat</span>'), label + ": search hit wechat EN");
  assert.ok(srEn.html.includes('<span class="ss-src" title="Feishu">Feishu</span>'), label + ": search hit feishu EN");
}

(async () => {
  await runSuite("web", process.argv[1], process.argv[2]);
  await runSuite("docs/demo", process.argv[3], process.argv[4]);
  console.log("OK: builtin channel badge presentation suite passed (web + docs/demo)");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	if out, err := runNodeScript(t, "", script, appJSPath, panelsJSPath, demoAppJSPath, demoPanelsJSPath); err != nil {
		t.Fatalf("channel badge presentation VM test failed: %v\n%s", err, string(out))
	}
}
