package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPerfP1ReflowElimination1228 verifies the 12-28 P1 forced-reflow fixes across
// both web/app.js and docs/demo/app.js:
//  1. ScrollController.restoreGeometry avoids read-after-write & triple unpark, and
//     deferMenu topic switches batch restoreGeometry into pre-paint rAF (0 sync click reflow);
//  2. syncMobileHomeTopbar + enterTodayView + exitTodayView pre-read tab geometry & scrollTop
//     before DOM writes, batch collectTodayNeedsItems once per transition, and never force
//     offsetWidth/offsetHeight layout flushes;
//  3. setMobileDrawerOpen skips syncToastTopOffset geometry reads when #toasts is empty
//     and avoids redundant rs.scrollTop=0 writes after mutating .mob-drawer-open;
//  4. applyLook switches themes with 0 synchronous root.offsetHeight forced reflows.
func TestPerfP1ReflowElimination1228(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "app.js")

	prefsJS, err := rawFS.ReadFile("js/11b-prefs-ui.js")
	if err != nil {
		t.Fatalf("read js/11b-prefs-ui.js: %v", err)
	}
	if strings.Contains(string(prefsJS), "void root.offsetHeight") {
		t.Fatalf("web/js/11b-prefs-ui.js must not contain forced reflow 'void root.offsetHeight'")
	}
	todayJS, err := rawFS.ReadFile("js/17b-today-view.js")
	if err != nil {
		t.Fatalf("read js/17b-today-view.js: %v", err)
	}
	if strings.Contains(string(todayJS), "void todayPaneEl.offsetWidth") {
		t.Fatalf("web/js/17b-today-view.js must not contain forced reflow 'void todayPaneEl.offsetWidth'")
	}
	bootJS, err := rawFS.ReadFile("js/20-input-menus-boot.js")
	if err != nil {
		t.Fatalf("read js/20-input-menus-boot.js: %v", err)
	}
	if !strings.Contains(string(bootJS), `if (typeof canTransitionDisplay === "function") canTransitionDisplay();`) {
		t.Fatalf("web/js/20-input-menus-boot.js must pre-warm canTransitionDisplay() in _runBoot()")
	}
	tokensCSS, err := rawFS.ReadFile("css/00-tokens-layout.css")
	if err != nil {
		t.Fatalf("read css/00-tokens-layout.css: %v", err)
	}
	if strings.Contains(string(tokensCSS), "#v-collie.is-parked *") {
		t.Fatalf("web/css/00-tokens-layout.css must not add #v-collie.is-parked * universal descendant rule (P0-2)")
	}
	superRenderJS, err := rawFS.ReadFile("js/06-super-render.js")
	if err != nil {
		t.Fatalf("read js/06-super-render.js: %v", err)
	}
	if strings.Contains(string(superRenderJS), "scheduleDeferredComposerSuggest") {
		t.Fatalf("web/js/06-super-render.js must not introduce async rAF frame-splitting (scheduleDeferredComposerSuggest)")
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const marker = "  boot();\n})();";

function bootEnv(label, srcPath, opts = {}) {
  const raw = fs.readFileSync(srcPath, "utf8");
  const idx = raw.lastIndexOf(marker);
  assert.ok(idx >= 0, label + ": missing boot marker");

  let domDirty = false;
  const forcedReads = [];
  let trackReflow = false;
  let fakeNow = 10000;
  let rafSeq = 0;
  const rafQueue = new Map();
  let width = opts.width || 390;
  let height = opts.height || 844;

  const markDirty = (why) => { if (trackReflow) domDirty = true; };
  const recordRead = (what) => {
    if (trackReflow && domDirty) forcedReads.push(what);
  };

  function makeClassList(el) {
    const set = new Set();
    return {
      add(...cs) {
        let changed = false;
        for (const c of cs) { if (c && !set.has(c)) { set.add(c); changed = true; } }
        if (changed) markDirty("cls.add:" + el.id);
      },
      remove(...cs) {
        let changed = false;
        for (const c of cs) { if (c && set.delete(c)) changed = true; }
        if (changed) markDirty("cls.rm:" + el.id);
      },
      toggle(c, f) {
        const want = f === undefined ? !set.has(c) : !!f;
        const had = set.has(c);
        if (want) set.add(c); else set.delete(c);
        if (want !== had) markDirty("cls.tog:" + el.id + "." + c);
        return want;
      },
      contains(c) { return set.has(c); },
      toString() { return [...set].join(" "); },
    };
  }

  const byId = new Map();
  function makeEl(id = "", tag = "DIV") {
    const attrs = new Map();
    const listeners = new Map();
    let _hidden = false;
    let _innerHTML = "";
    let _text = "";
    let _st = 0;
    let _sh = 2400;
    let _ch = height - 120;
    let _cw = width;
    let _offL = 0;
    let _offW = 72;
    let _offH = 34;
    const styleProps = new Map();
    const el = {
      id, tagName: String(tag).toUpperCase(), nodeType: 1,
      dataset: {}, disabled: false, open: false, inert: false, title: "", tabIndex: 0, value: "",
      children: [], parentElement: null, parentNode: null, isConnected: true, offsetParent: {},
      style: {
        left: "", width: "", transform: "", transformOrigin: "", opacity: "", backgroundColor: "", colorScheme: "",
        setProperty(k, v) { styleProps.set(String(k), String(v)); markDirty("style:" + id); },
        getPropertyValue(k) { return styleProps.get(String(k)) || ""; },
        removeProperty(k) { styleProps.delete(String(k)); },
      },
      get hidden() { return _hidden; },
      set hidden(v) { const b = !!v; if (b !== _hidden) { _hidden = b; markDirty("hidden:" + id); } },
      get innerHTML() { return _innerHTML; },
      set innerHTML(v) { const s = String(v); if (s !== _innerHTML) { _innerHTML = s; markDirty("html:" + id); } },
      get textContent() { return _text; },
      set textContent(v) { const s = String(v); if (s !== _text) { _text = s; markDirty("text:" + id); } },
      get scrollTop() { recordRead("scrollTop:" + id); return _st; },
      set scrollTop(v) {
        recordRead("setScrollTop:" + id);
        const max = Math.max(0, _sh - _ch);
        _st = Math.max(0, Math.min(max, Number(v) || 0));
      },
      get scrollHeight() { recordRead("scrollHeight:" + id); return _sh; },
      set scrollHeight(v) { _sh = Number(v) || 0; },
      get clientHeight() { recordRead("clientHeight:" + id); return _ch; },
      set clientHeight(v) { _ch = Number(v) || 0; },
      get clientWidth() { recordRead("clientWidth:" + id); return _cw; },
      set clientWidth(v) { _cw = Number(v) || 0; },
      get offsetLeft() { recordRead("offsetLeft:" + id); return _offL; },
      set offsetLeft(v) { _offL = Number(v) || 0; },
      get offsetWidth() { recordRead("offsetWidth:" + id); return _offW; },
      set offsetWidth(v) { _offW = Number(v) || 0; },
      get offsetHeight() { recordRead("offsetHeight:" + id); return _offH; },
      set offsetHeight(v) { _offH = Number(v) || 0; },
      _setRawScrollTop(v) { _st = Number(v) || 0; },
      _getRawScrollTop() { return _st; },
      get firstElementChild() { return this.children[0] || null; },
      getBoundingClientRect() {
        recordRead("rect:" + id);
        return { top: 60, bottom: 60 + _offH, left: _offL, right: _offL + _offW, width: _offW, height: _offH };
      },
      animate(kfs, opt) { return { cancel() {}, finish() {}, keyframes: kfs, options: opt }; },
      getAnimations() { return []; },
      setAttribute(k, v) { const s = String(v); if (attrs.get(k) !== s) { attrs.set(k, s); markDirty("attr:" + id); } },
      getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
      hasAttribute(k) { return attrs.has(k); },
      removeAttribute(k) { if (attrs.delete(k)) markDirty("rmAttr:" + id); },
      addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
      removeEventListener() {},
      dispatchEvent() {},
      querySelector(sel) {
        if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
        if (sel === ".mob-seg-lbl") return makeEl(id + "-lbl", "SPAN");
        if (sel === ".collie-top") return getEl("collie-top");
        return null;
      },
      querySelectorAll() { return []; },
      closest() { return null; },
      contains() { return false; },
      append(...xs) { this.children.push(...xs); },
      appendChild(x) { this.children.push(x); return x; },
      remove() {},
      focus() {}, blur() {},
    };
    el.classList = makeClassList(el);
    if (id) byId.set(id, el);
    return el;
  }

  const getEl = (id) => byId.get(id) || makeEl(id);
  const rootEl = makeEl("html", "HTML");
  const bodyEl = makeEl("body", "BODY");
  bodyEl.classList.add("show-main");
  const appEl = getEl("app");
  const sideEl = makeEl("side", "ASIDE");
  const mainEl = makeEl("main", "MAIN");
  const vCollie = getEl("v-collie");
  const scroller = makeEl("super-scroller", "DIV");
  const superThread = getEl("super-thread");
  superThread.parentElement = scroller;
  const todayPane = getEl("today-pane");
  todayPane.hidden = true;
  const segEl = getEl("mob-home-seg");
  const tabToday = getEl("mob-seg-today");
  tabToday.offsetLeft = 4; tabToday.offsetWidth = 56;
  const tabChat = getEl("mob-seg-chat");
  tabChat.offsetLeft = 60; tabChat.offsetWidth = 72;
  const toastsEl = getEl("toasts");
  const mobRootScroll = getEl("mob-sheet-root-scroll");
  const storage = new Map();

  const injected = raw.slice(0, idx) + "\n" +
    "  let __unparkCount = 0;\n" +
    "  const __origUnpark = unparkNearViewportRows;\n" +
    "  unparkNearViewportRows = (sc) => { __unparkCount++; return __origUnpark(sc); };\n" +
    "  let __needsCalls = 0, __needsCompute = 0;\n" +
    "  const __origNeeds = collectTodayNeedsItems;\n" +
    "  const __origBlockedAsks = blockedAskPendingItems;\n" +
    "  blockedAskPendingItems = function(...args) { __needsCompute++; return __origBlockedAsks.apply(this, args); };\n" +
    "  collectTodayNeedsItems = function(...args) { __needsCalls++; return __origNeeds.apply(this, args); };\n" +
    "  globalThis.__T = {\n" +
    "    ScrollController, renderSuper, applyLook, prefs, store, setCollieParked, captureViewScroll,\n" +
    "    enterTodayView, exitTodayView, renderTodayView, syncMobileHomeTopbar, setMobileDrawerOpen,\n" +
    "    setBooted: (v) => { booted = !!v; },\n" +
    "    setView: (v) => { view = v; },\n" +
    "    setSup: (s) => { sup = normSup(s); },\n" +
    "    setTodayCache: (k, d) => { _todayCache.set(k, d); },\n" +
    "    getUnparkCount: () => __unparkCount, resetUnparkCount: () => { __unparkCount = 0; },\n" +
    "    getNeedsCalls: () => __needsCalls, getNeedsCompute: () => __needsCompute, resetNeedsCalls: () => { __needsCalls = 0; __needsCompute = 0; },\n" +
    "    setTodayActive: (v) => { todayViewActive = !!v; },\n" +
    "    setTodaySavedScrollPos: (v) => { _todaySavedScrollPos = v; },\n" +
    "    setTodayRenderedSig: (v) => { _todayRenderedSig = v; },\n" +
    "  };\n})();";

  const ctx = {
    console, Math, Date, JSON, RegExp, Array, Object, String, Number, Boolean, Set, Map, WeakMap, Promise, Error,
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
    setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
    requestAnimationFrame(fn) { const id = ++rafSeq; rafQueue.set(id, fn); return id; },
    cancelAnimationFrame(id) { rafQueue.delete(id); },
    queueMicrotask: (fn) => Promise.resolve().then(fn),
    performance: { now: () => fakeNow },
    get innerWidth() { return width; },
    get innerHeight() { return height; },
    devicePixelRatio: 2,
    navigator: { clipboard: { writeText: async () => {} }, userAgent: "Mozilla/5.0" },
    location: { protocol: "http:", host: "127.0.0.1:7788", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hash: "#/collie" },
    history: { state: null, replaceState() {}, pushState() {}, back() {}, go() {} },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    matchMedia: (q) => ({
      matches: q.includes("max-width: 760px") ? width <= 760 : false,
      addEventListener() {}, removeEventListener() {},
    }),
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
    CSS: { escape: (s) => s, supports: () => true },
    HTMLDialogElement: { prototype: { closedBy: "any" } },
    HTMLElement: class {}, Element: class {}, Node: class {},
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    EventSource: class { addEventListener() {} close() {} },
    fetch: async () => ({ ok: true, status: 200, headers: { get: () => "application/json" }, text: async () => "{}", json: async () => ({}) }),
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    document: {
      hidden: false, visibilityState: "visible", activeElement: null, hasFocus: () => true,
      head: getEl("head"), body: bodyEl, documentElement: rootEl, title: "Collie",
      addEventListener() {}, removeEventListener() {},
      querySelector(sel) {
        if (sel === ".side") return sideEl;
        if (sel === ".main") return mainEl;
        if (sel === "#v-collie .collie-top") return getEl("collie-top");
        if (sel === "dialog[open]") return null;
        if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
        return makeEl(sel);
      },
      querySelectorAll: () => [],
      getElementById: (id) => getEl(id),
      createElement: (tag) => makeEl("", tag),
      createTextNode: (s) => ({ textContent: s }),
      createDocumentFragment: () => makeEl(),
    },
  };
  ctx.window = ctx; ctx.globalThis = ctx; ctx.self = ctx;
  vm.createContext(ctx);
  vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  vm.runInContext(cacheSrc, ctx, { filename: "web/cache.js" });
  vm.runInContext(injected, ctx, { filename: label });

  const flushRAF = () => {
    const entries = [...rafQueue.entries()];
    rafQueue.clear();
    domDirty = false;
    for (const [, fn] of entries) fn(fakeNow);
  };
  const startTrack = () => { domDirty = false; forcedReads.length = 0; trackReflow = true; };
  const stopTrack = () => { trackReflow = false; return forcedReads.slice(); };

  return { T: ctx.__T, getEl, rootEl, vCollie, scroller, superThread, todayPane, toastsEl, mobRootScroll, flushRAF, startTrack, stopTrack };
}

for (const [label, srcPath] of [["web/app.js", process.argv[1]], ["docs/demo/app.js", process.argv[2]]]) {
  // 1) applyLook 5x rapid theme switching: 0 forced offsetHeight reflows.
  {
    const env = bootEnv(label, srcPath, { width: 1440, height: 900 });
    const { T, rootEl, flushRAF, startTrack, stopTrack } = env;
    T.applyLook(); // cold boot
    startTrack();
    for (const theme of ["dark", "light", "dark", "light", "dark"]) {
      T.store.set("theme", theme);
      T.applyLook();
    }
    const reads = stopTrack();
    assert.equal(reads.filter((r) => r.startsWith("offsetHeight:")).length, 0, label + ": applyLook 5x must trigger 0 offsetHeight forced reflows, got " + JSON.stringify(reads));
    assert.equal(rootEl.classList.contains("is-theme-switching"), true, label + ": is-theme-switching active before paint");
    flushRAF();
    assert.equal(rootEl.classList.contains("is-theme-switching"), true, label + ": is-theme-switching active across 1st rAF");
    flushRAF();
    assert.equal(rootEl.classList.contains("is-theme-switching"), false, label + ": is-theme-switching cleared after 2nd rAF");

    // setCollieParked(true) must NOT set #v-collie.inert = true (P0-2 full-tree IsInert ban),
    // and instead marks only the leaf #super-input inert and restores it on unpark.
    const superInput = env.getEl("super-input");
    T.setCollieParked(true);
    assert.equal(env.vCollie.inert, false, label + ": setCollieParked(true) must NOT set #v-collie.inert = true (P0-2)");
    assert.equal(superInput.inert, true, label + ": setCollieParked(true) marks leaf #super-input inert");
    T.setCollieParked(false);
    assert.equal(env.vCollie.inert, false, label + ": setCollieParked(false) keeps #v-collie.inert false");
    assert.equal(superInput.inert, false, label + ": setCollieParked(false) clears leaf #super-input.inert");

    // captureViewScroll with preSnap performs 0 forced layout reads.
    startTrack();
    env.vCollie.classList.add("tmp-dirty-check");
    const snap = T.captureViewScroll("collie", null, 0, { atBottom: true, scrollTop: 320 });
    const capReads = stopTrack();
    assert.equal(snap.atBottom, true);
    assert.equal(snap.scrollTop, 320);
    assert.equal(capReads.length, 0, label + ": captureViewScroll(preSnap) must perform 0 layout reads, got " + JSON.stringify(capReads));
  }

  // 2) ScrollController.restoreGeometry: single unpark & deferMenu topic switches batch geometry to pre-paint rAF.
  {
    const env = bootEnv(label, srcPath, { width: 1440, height: 900 });
    const { T, scroller, flushRAF, startTrack, stopTrack } = env;
    T.setBooted(true);
    T.setView("collie");
    T.setSup({
      chat_revision: 1,
      entries: [
        { id: "e1", role: "user", text: "Topic 1", topic: "T1", at: "2026-12-28T10:00:00Z" },
        { id: "e2", role: "collie", text: "Reply 1", topic: "T1", re: { entry: "e1" }, at: "2026-12-28T10:01:00Z" },
      ],
    });
    // Direct restoreGeometry({ atBottom: true }) must call unparkNearViewportRows ONCE (not 3x).
    T.resetUnparkCount();
    scroller._setRawScrollTop(0);
    T.ScrollController.restoreGeometry(scroller, { atBottom: true });
    assert.equal(T.getUnparkCount(), 1, label + ": restoreGeometry(atBottom) must call unparkNearViewportRows once");
    assert.equal(scroller._getRawScrollTop(), scroller.scrollHeight - scroller.clientHeight, label + ": restoreGeometry snaps to exact bottom");

    // Interactive topic switch (force + deferMenu + scrollBottom) lands synchronously at bottom on frame 0 (no rAF flash) with 0 rect forced reads!
    scroller._setRawScrollTop(0);
    startTrack();
    T.renderSuper({ force: true, noEnterAnim: true, deferMenu: true, scrollBottom: true });
    const syncReads = stopTrack();
    assert.equal(
      syncReads.filter((r) => r.startsWith("rect:")).length,
      0,
      label + ": deferMenu topic switch must not force sync rect reflow, got " + JSON.stringify(syncReads)
    );
    assert.equal(scroller._getRawScrollTop(), scroller.scrollHeight - scroller.clientHeight, label + ": synchronous frame-0 switch lands on exact bottom scrollTop (no first-frame flash)");
  }

  // 3) Mobile Today <-> Chat switch & mobile drawer open/close: 0 write-then-read forced reflows.
  {
    const env = bootEnv(label, srcPath, { width: 390, height: 844 });
    const { T, todayPane, flushRAF, startTrack, stopTrack } = env;
    T.setBooted(true);
    T.setView("collie");
    T.setSup({ chat_revision: 2, entries: [{ id: "e1", role: "collie", text: "hi", at: "2026-12-28T10:00:00Z" }], pending: [] });
    const todayData = { date: "2026-12-28", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} };
    T.setTodayCache("__today__", todayData);
    T.syncMobileHomeTopbar({ immediate: true });

    // Prime main chat & Today once so real fast-restore runs cleanly
    env.getEl("pending-wrap").hidden = true;
    env.getEl("super-thread").appendChild(env.getEl("m-e1"));
    T.renderSuper({ force: true, noEnterAnim: true });
    flushRAF();
    T.enterTodayView("", { immediate: true });
    T.exitTodayView({ immediate: true });
    flushRAF();

    T.resetNeedsCalls();
    startTrack();
    T.enterTodayView("");
    const enterReads = stopTrack();
    assert.equal(
      enterReads.filter((r) => r.startsWith("offset") || r.startsWith("rect:")).length,
      0,
      label + ": enterTodayView must not trigger write-then-read offset/rect reflow, got " + JSON.stringify(enterReads)
    );
    assert.ok(T.getNeedsCalls() >= 2 && T.getNeedsCompute() === 1, label + ": enterTodayView batches collectTodayNeedsItems to 1 compute (calls=" + T.getNeedsCalls() + " computes=" + T.getNeedsCompute() + ")");

    startTrack();
    T.exitTodayView({});
    const exitReads = stopTrack();
    assert.equal(
      exitReads.filter((r) => r.startsWith("offset") || r.startsWith("rect:") || r === "scrollTop:super-scroller").length,
      0,
      label + ": exitTodayView fast-restore must not force reflow reading topbar/scroller after DOM mutation, got " + JSON.stringify(exitReads)
    );

    // Mobile drawer open & close (with empty #toasts): 0 forced reflows & 0 sync rs.scrollTop reads on animated open.
    startTrack();
    T.setMobileDrawerOpen(true);
    T.setMobileDrawerOpen(false);
    const drawerReads = stopTrack();
    assert.equal(
      drawerReads.filter((r) => r.startsWith("rect:") || r.startsWith("setScrollTop:") || r === "scrollTop:mob-sheet-root-scroll").length,
      0,
      label + ": setMobileDrawerOpen open/close must trigger 0 rect/scrollTop forced reflows, got " + JSON.stringify(drawerReads)
    );
    flushRAF();

    // 4) Blocker 4 regression: returning from a topic to Today when previous Today scroller DOM was
    //    shorter (clamping pre-render scrollTop=600 -> 0) must still restore scrollTop=600 after DOM rebuild!
    {
      const tdSc = env.todayPane;
      const tdListRecent = env.getEl("td-list-recent");
      // Simulate short/empty pre-render scroller that clamps scrollTop to 0 until renderTodayView populates rows.
      tdSc.scrollHeight = tdSc.clientHeight;
      tdSc._setRawScrollTop(0);
      const origDesc = Object.getOwnPropertyDescriptor(tdListRecent, "innerHTML");
      Object.defineProperty(tdListRecent, "innerHTML", {
        configurable: true,
        get() { return origDesc.get.call(this); },
        set(v) {
          origDesc.set.call(this, v);
          if (String(v).length > 0) tdSc.scrollHeight = 2400;
        },
      });
      const richToday = {
        date: "2026-12-28",
        is_today: true,
        recent: [{ root_id: "e1", latest_id: "e2", topic: "Topic A", title: "Topic A", summary: "Summary", at: "2026-12-28T10:00:00Z" }],
        done: [],
        remaining_timers: [],
        quiet: [],
        stats: {},
      };
      T.setTodayCache("__today__", richToday);
      T.setTodayRenderedSig("");
      T.setTodaySavedScrollPos({ date: "", scrollTop: 600 });
      T.enterTodayView("", { fromTopicReturn: true, immediate: true });
      assert.equal(
        tdSc._getRawScrollTop(),
        600,
        label + ": fromTopicReturn must restore scrollTop=600 after Today DOM rebuild even when pre-render DOM clamped it to 0"
      );
    }

    // 5) Polish 1 regression: dotChanging in syncMobileHomeTopbar defers offsetLeft/offsetWidth read to pre-paint rAF (0 sync reflow).
    {
      T.exitTodayView({ immediate: true });
      const todayDot = env.getEl("mob-seg-today-dot");
      const thumbEl = env.getEl("mob-seg-thumb");
      todayDot.hidden = true;
      T.setSup({ chat_revision: 3, entries: [{ id: "e1", role: "collie", text: "hi", at: "2026-12-28T10:00:00Z" }], pending: [{ id: "p1", summary: "Approve?", options: ["Yes", "No"], at: "2026-12-28T10:00:00Z" }] });
      startTrack();
      T.enterTodayView("");
      const dotReads = stopTrack();
      assert.equal(
        dotReads.filter((r) => r.startsWith("offset")).length,
        0,
        label + ": dotChanging switch must defer thumb measurement to pre-paint rAF with 0 sync offset reads, got " + JSON.stringify(dotReads)
      );
      flushRAF();
      assert.equal(thumbEl.style.left, "4px", label + ": deferred dotChanging thumb lands on exact tabToday.offsetLeft after pre-paint rAF");
    }
  }
}

console.log("ALL_PERF_P1_REFLOW_1228_OK");
`

	if out, err := runNodeScript(t, ".", script, appJSPath, demoJSPath); err != nil {
		t.Fatalf("P1 reflow elimination test failed: %v\n%s", err, string(out))
	}
}
