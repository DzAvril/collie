package web

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTopicSwitchJitterContracts verifies the root-cause fixes preventing
// multi-frame scrollTop sawtooth reversals and Frame-1->Frame-2 visual content
// jumps when switching between Topic View and Main Conversation:
//  1. Line-folded code blocks (.md-code[data-foldable].is-collapsed .md-code-body)
//     clamp to max-height on Frame 0 via CSS so deferred syncCodeHeightFolds
//     never shrinks visible code blocks by 51px-902px on Frame 2.
//  2. scheduleVisibleRichLayoutInSuperThread restores bottom/anchor geometry in
//     the same pre-paint rAF whenever syncVisibleRichLayoutInSuperThread mutates
//     height (e.g. height-only wrapped blocks or justified galleries).
//  3. preParkSuperRowsForSwitch reuses cached per-row content-box heights with
//     0 layout reads, keeps restoreGeometry unparking tight until user scroll or
//     idle settlement, and clears the height cache on scroller width changes.
//  4. scheduleUnparkSuperRows backs off during user scroll/touch and drains
//     switch/unhydrated/atBottom rows incrementally (1-3 rows/idle, closest to
//     viewport first) while keeping snapToBottom/anchor pixel-locked so topic
//     switches never suffer synchronous 40-60 row unpark Long Tasks.
func TestTopicSwitchJitterContracts(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	appCSSPath := filepath.Join(tmpDir, "app.css")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(appCSSPath, AppCSS(), 0o600); err != nil {
		t.Fatalf("write app.css: %v", err)
	}

	script := `
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const cssSrc = fs.readFileSync(process.argv[2], "utf8");
const demoAppSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const demoCssSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.css"), "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");

// ── 1. Static parity contracts across web/ and docs/demo/ ──
for (const [label, css] of [["web/app.css", cssSrc], ["docs/demo/app.css", demoCssSrc]]) {
  assert.ok(
    css.includes(".md-code[data-foldable].is-collapsed .md-code-body,\n.md-code.is-height-fold.is-collapsed .md-code-body {"),
    label + ": clamps line-folded collapsed code blocks on Frame 0 via CSS",
  );
}
for (const [label, js] of [["web/app.js", appSrc], ["docs/demo/app.js", demoAppSrc]]) {
  assert.ok(js.includes("const hCache = sc._collieRowHCache instanceof Map ? sc._collieRowHCache : null;"), label + ": preParkSuperRowsForSwitch reads cached row heights without layout reads");
  assert.ok(js.includes("sc._colliePreParkPending = true;"), label + ": preParkSuperRowsForSwitch keeps tight viewport unpark until scroll or idle settlement");
  assert.ok(js.includes("if (isLayoutGliding() || ScrollController.smoothScrolling || collieScrolling || collieTouchActive)"), label + ": scheduleUnparkSuperRows backs off during active user scroll/touch");
  assert.ok(js.includes("commitParkedList(sc, kids, (k0 + k1) >> 1, true, true);"), label + ": preParkSuperRowsForSwitch marks switch rows for incremental drain");
  assert.ok(js.includes("if (_parkedScrollKeep || hasUnhydrated || atBottom) _parkedAboveSettled = true;"), label + ": scheduleUnparkSuperRows skips atomic above merge for switch/unhydrated/atBottom rows");
  assert.ok(js.includes("if (widthChanged && sc._collieRowHCache instanceof Map) sc._collieRowHCache.clear();"), label + ": invalidates row height cache when scroller width changes");
  assert.ok(js.includes("const changed = syncVisibleRichLayoutInSuperThread(box, scroller, preferTail, targetNodes);"), label + ": scheduleVisibleRichLayoutInSuperThread pins scroll when deferred rich layout changes height");
}

// ── 2. Runtime Node VM contracts ──
function makeClassList(el) {
  const set = new Set();
  const sync = () => { el._className = [...set].join(" "); };
  return {
    add(...xs) { for (const x of xs) if (x) set.add(x); sync(); },
    remove(...xs) { for (const x of xs) set.delete(x); sync(); },
    toggle(x, force) {
      const on = force === undefined ? !set.has(x) : !!force;
      if (on) set.add(x); else set.delete(x);
      sync();
      return on;
    },
    contains(x) { return set.has(x); },
    _setFromString(s) { set.clear(); for (const tok of String(s || "").trim().split(/\s+/)) if (tok) set.add(tok); sync(); },
    toString() { return [...set].join(" "); },
  };
}

const byId = new Map();
function makeEl(id = "", tag = "DIV") {
  const attrs = new Map();
  const listeners = new Map();
  const styleProps = new Map();
  const el = {
    id, tagName: tag, nodeType: 1, hidden: false, isConnected: true,
    dataset: {}, children: [], parentElement: null, parentNode: null,
    clientWidth: 1140, clientHeight: 780, offsetWidth: 1140, offsetHeight: 160,
    _scrollTop: 0, _text: "", _className: "", _html: "",
    get scrollTop() { return this._scrollTop; },
    set scrollTop(v) {
      let next = Math.max(0, Number(v) || 0);
      if (this._clampScrollTop) next = Math.min(Math.max(0, this.scrollHeight - this.clientHeight), next);
      if (this._onScrollTopWrite && Math.abs(next - this._scrollTop) > 0.5) this._onScrollTopWrite(this._scrollTop, next);
      this._scrollTop = next;
    },
    get textContent() { return this._text; },
    set textContent(v) { this._text = String(v ?? ""); },
    get innerHTML() { return this._html; },
    set innerHTML(v) { this._html = String(v ?? ""); if (v === "") this.children = []; },
    get className() { return this._className; },
    set className(v) { this.classList._setFromString(v); },
    get firstChild() { return this.children[0] || null; },
    get firstElementChild() { return this.children[0] || null; },
    style: {
      containIntrinsicBlockSize: "",
      setProperty(k, v) { styleProps.set(k, String(v)); },
      getPropertyValue(k) { return styleProps.get(k) || ""; },
      removeProperty(k) { styleProps.delete(k); },
    },
    setAttribute(k, v) { attrs.set(k, String(v)); if (k === "class") el.classList._setFromString(v); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    appendChild(ch) {
      if (!ch) return ch;
      if (ch.parentNode && ch.parentNode.removeChild) ch.parentNode.removeChild(ch);
      ch.parentElement = this; ch.parentNode = this; ch.isConnected = true;
      this.children.push(ch);
      return ch;
    },
    append(...xs) { for (const x of xs) if (x && typeof x === "object") this.appendChild(x); },
    remove() { if (this.parentNode && this.parentNode.removeChild) this.parentNode.removeChild(this); },
    removeChild(ch) {
      const idx = this.children.indexOf(ch);
      if (idx >= 0) { this.children.splice(idx, 1); ch.parentElement = null; ch.parentNode = null; ch.isConnected = false; }
      return ch;
    },
    addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
    removeEventListener(t, fn) { const a = listeners.get(t); if (a) { const i = a.indexOf(fn); if (i >= 0) a.splice(i, 1); } },
    dispatchEvent(ev) {
      const e = { target: this, currentTarget: this, defaultPrevented: false, preventDefault() {}, stopPropagation() {}, ...ev };
      for (const fn of [...(listeners.get(e.type) || [])]) fn(e);
      return e;
    },
    querySelector(s) {
      if (s && s.startsWith("#") && !s.includes(" ")) return getEl(s.slice(1));
      const mId = s && s.match(/data-id="([^"]+)"/);
      if (mId) {
        for (const ch of this.children) {
          if (ch.dataset?.id === mId[1]) return ch;
          for (const g of ch.children || []) if (g.dataset?.id === mId[1]) return g;
        }
      }
      return null;
    },
    querySelectorAll() { return []; },
    closest(sel) {
      let cur = this;
      while (cur) {
        if (sel.includes(".say") && cur.classList?.contains("say")) return cur;
        if (sel.includes(".mine") && cur.classList?.contains("mine")) return cur;
        cur = cur.parentElement;
      }
      return null;
    },
    matches() { return false; },
    scrollTo(arg) { if (arg && typeof arg.top === "number") this.scrollTop = arg.top; },
    contains(o) { for (let p = o; p; p = p.parentNode) if (p === this) return true; return false; },
    getBoundingClientRect() { return { top: 0, bottom: this.clientHeight, left: 0, right: this.clientWidth, width: this.clientWidth, height: this.clientHeight }; },
    focus() {}, blur() {},
  };
  el.classList = makeClassList(el);
  if (id) byId.set(id, el);
  return el;
}
function getEl(id, tag = "DIV") {
  if (!byId.has(id)) byId.set(id, makeEl(id, tag));
  return byId.get(id);
}

const appEl = getEl("app");
const colEl = getEl("v-collie", "SECTION");
const scroller = makeEl("super-scroller", "DIV");
scroller.classList.add("viewer", "chatbg");
scroller.clientHeight = 780;
scroller.clientWidth = 1140;
const superThread = getEl("super-thread", "DIV");
superThread.classList.add("thread");
const superWorking = getEl("super-working", "DIV");
superWorking.hidden = true;
scroller.appendChild(superThread);
scroller.appendChild(superWorking);
colEl.appendChild(scroller);
appEl.appendChild(colEl);

const TOP_PAD = 32, ROW_GAP = 24, SCROLLER_TOP = 60;
const naturalHeights = [];
for (let i = 0; i < 44; i++) {
  // Wildly heterogeneous row heights (88px .. 520px) so naive 280px guesses drift wildly.
  naturalHeights.push(i % 4 === 0 ? 520 : i % 4 === 1 ? 88 : i % 4 === 2 ? 390 : 124);
}
let rowLayoutReads = 0;
function rowH(el, idx) {
  if (el.classList.contains("is-layout-parked")) {
    const pad = el.classList.contains("mine") ? 20 : 0;
    return (parseFloat(el.style.containIntrinsicBlockSize) || 280) + pad;
  }
  return naturalHeights[idx] || 160;
}
function computeScrollHeight() {
  let h = TOP_PAD;
  for (let i = 0; i < superThread.children.length; i++) {
    h += rowH(superThread.children[i], i);
    if (i < superThread.children.length - 1) h += ROW_GAP;
  }
  return h + 30;
}
function rowRect(el) {
  let y = TOP_PAD;
  for (let i = 0; i < superThread.children.length; i++) {
    const ch = superThread.children[i];
    const h = rowH(ch, i);
    if (ch === el) {
      const top = SCROLLER_TOP + y - scroller.scrollTop;
      return { top, bottom: top + h, left: 40, right: 820, width: 780, height: h };
    }
    y += h + ROW_GAP;
  }
  return { top: SCROLLER_TOP, bottom: SCROLLER_TOP + 40, left: 40, right: 820, width: 780, height: 40 };
}
Object.defineProperty(scroller, "scrollHeight", { get: computeScrollHeight });
scroller._clampScrollTop = true;
scroller.getBoundingClientRect = () => ({ top: SCROLLER_TOP, bottom: SCROLLER_TOP + scroller.clientHeight, left: 0, right: 1140, width: 1140, height: scroller.clientHeight });

function buildRows() {
  superThread.children = [];
  for (let i = 0; i < naturalHeights.length; i++) {
    const id = "e" + (i + 1);
    const row = makeEl("row-" + id, "DIV");
    row.classList.add(i % 4 === 3 ? "mine" : "say");
    row._collieEntryId = id;
    row._collieKey = id;
    row._collieSig = "sig:" + id;
    row._collieRichHydrated = true;
    row._collieRichHydratedSig = "sig:" + id;
    Object.defineProperty(row, "offsetHeight", {
      get() { rowLayoutReads++; return rowH(row, i); },
    });
    const msg = makeEl("msg-" + id, "DIV");
    msg.classList.add("msg");
    msg.dataset.id = id;
    row.appendChild(msg);
    const rf = () => { rowLayoutReads++; return rowRect(row); };
    row.getBoundingClientRect = rf;
    msg.getBoundingClientRect = rf;
    row.querySelector = (s) => (s.includes(".msg") ? msg : null);
    msg.closest = () => row;
    superThread.appendChild(row);
  }
}

let mockNow = 1000;
let nextTimerId = 1;
const timers = new Map();
let nextIdleId = 1;
const idleQueue = new Map();
function stepTimers(ms = 600) {
  const end = mockNow + ms;
  while (mockNow < end) {
    mockNow += 16;
    for (const [id, t] of [...timers.entries()]) {
      if (t.at <= mockNow) { timers.delete(id); t.fn(); }
    }
    for (const [id, fn] of [...idleQueue.entries()]) {
      idleQueue.delete(id);
      fn({ didTimeout: true, timeRemaining: () => 50 });
    }
  }
}

const doc = {
  documentElement: makeEl("html", "HTML"), body: makeEl("body", "BODY"), head: makeEl("head", "HEAD"),
  hidden: false, visibilityState: "visible", activeElement: null,
  getElementById: (id) => getEl(id),
  querySelector: (sel) => {
    if (sel === "#v-collie .viewer" || sel === "#v-collie .viewer.chatbg" || sel === "#v-collie > .viewer") return scroller;
    if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
    return getEl(sel);
  },
  querySelectorAll: () => [],
  createElement: (tag) => makeEl("", String(tag).toUpperCase()),
  createTextNode: (t) => ({ nodeType: 3, textContent: String(t) }),
  createDocumentFragment: () => makeEl("", "FRAG"),
  addEventListener() {}, removeEventListener() {},
};

const store = new Map();
const ctx = {
  console,
  setTimeout: (fn, delay = 0) => { const id = nextTimerId++; timers.set(id, { at: mockNow + Math.max(0, Number(delay) || 0), fn }); return id; },
  clearTimeout: (id) => { timers.delete(id); },
  setInterval: () => 1, clearInterval() {},
  requestAnimationFrame: (fn) => ctx.setTimeout(() => fn(mockNow), 16),
  cancelAnimationFrame: (id) => ctx.clearTimeout(id),
  requestIdleCallback: (fn) => { const id = nextIdleId++; idleQueue.set(id, fn); return id; },
  cancelIdleCallback: (id) => { idleQueue.delete(id); },
  queueMicrotask, Promise, URL, URLSearchParams, Date, Math, JSON, Map, Set, RegExp, Error, Number, String, Array, Object,
  CSS: { escape: (s) => String(s), supports: (p) => p === "content-visibility" || p === "contain-intrinsic-block-size" },
  performance: { now: () => mockNow },
  innerWidth: 1440, innerHeight: 900, devicePixelRatio: 2, visualViewport: null,
  location: { href: "http://127.0.0.1/#/collie", origin: "http://127.0.0.1", pathname: "/", search: "", hash: "#/collie", protocol: "http:", host: "127.0.0.1" },
  navigator: { language: "zh-CN", languages: ["zh-CN"], userAgent: "Mozilla/5.0" },
  history: { replaceState() {}, pushState() {} },
  localStorage: { getItem: (k) => (store.has(k) ? store.get(k) : null), setItem: (k, v) => { store.set(k, String(v)); }, removeItem: (k) => { store.delete(k); } },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  getComputedStyle: () => ({ getPropertyValue: () => "" }),
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  fetch: async () => ({ ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ ok: true }), text: async () => '{"ok":true}' }),
  Event: class { constructor(t) { this.type = t; } },
  CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
  EventSource: class { close() {} addEventListener() {} },
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  HTMLDialogElement: { prototype: {} }, HTMLElement: class {}, Element: class {}, Node: { ELEMENT_NODE: 1 },
  document: doc,
};
ctx.window = ctx; ctx.self = ctx; ctx.globalThis = ctx;
vm.createContext(ctx);
vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });
vm.runInContext(cacheSrc, ctx, { filename: "web/cache.js" });

const marker = "  boot();\n})();";
assert.ok(appSrc.includes(marker), "boot marker found");
const expose = [
  "  let __unparkBatches = [];",
  "  const __origUnparkBatch = unparkSuperRowBatch;",
  "  unparkSuperRowBatch = function(sc, rows, skip) { __unparkBatches.push(rows ? rows.length : 0); return __origUnparkBatch(sc, rows, skip); };",
  "  globalThis.__T = {",
  "    setView: (v) => { view = v; },",
  "    setCollieScrolling: (v) => { collieScrolling = !!v; },",
  "    setCollieTouchActive: (v) => { collieTouchActive = !!v; },",
  "    preParkSuperRowsForSwitch: (b, s, c, h) => preParkSuperRowsForSwitch(b, s, c, h),",
  "    unparkNearViewportRows: (s) => unparkNearViewportRows(s),",
  "    flushParkedSuperRows: (skip) => flushParkedSuperRows(skip),",
  "    scheduleVisibleRichLayoutInSuperThread: (b, s, p, n) => scheduleVisibleRichLayoutInSuperThread(b, s, p, n),",
  "    hookSyncRich: (fn) => { const prev = syncVisibleRichLayoutInSuperThread; syncVisibleRichLayoutInSuperThread = fn; return prev; },",
  "    getParkedCount: () => _parkedSuperRows.length,",
  "    getUnparkBatches: () => __unparkBatches.slice(),",
  "    resetUnparkBatches: () => { __unparkBatches = []; },",
  "    ScrollController,",
  "  };",
  "})();",
].join("\n");
vm.runInContext(appSrc.replace(marker, expose), ctx, { filename: "web/app.js" });

const T = ctx.__T;
T.setView("collie");

let stWrites = [];
scroller._onScrollTopWrite = (from, to) => { stWrites.push({ t: mockNow, from: Math.round(from), to: Math.round(to) }); };
function countReversals(writes) {
  let rev = 0, dir = 0;
  for (const w of writes) {
    const d = w.to > w.from ? 1 : -1;
    if (dir && d !== dir) rev++;
    dir = d;
  }
  return rev;
}

// ── Case A: Bottom switch -> tight pre-park + incremental bottom-up unpark (1 row/idle, pinned to bottom) + cached revisit (0 scrollTop writes!) ──
buildRows();
rowLayoutReads = 0;
T.resetUnparkBatches();
T.ScrollController.armBottomStick({ forceMs: 4000 });
assert.equal(T.preParkSuperRowsForSwitch(superThread, scroller, { forceBottom: true, atBottom: true }, null), true, "pre-parks head rows on switch");
assert.equal(rowLayoutReads, 0, "preParkSuperRowsForSwitch performs 0 row layout reads");
assert.equal(scroller._colliePreParkPending, true, "arms tight pre-park flag");
const initialParked = T.getParkedCount();
assert.ok(initialParked >= 30, "many rows parked above viewport");

// Frame 0 & Frame 1 restoreGeometry calls must NOT prematurely peel offscreen rows before 450ms!
T.ScrollController.restoreGeometry(scroller, { atBottom: true });
T.ScrollController.restoreGeometry(scroller, { atBottom: true });
assert.equal(T.getParkedCount(), initialParked, "Frame 0/1 restoreGeometry keeps offscreen rows parked under tight buffer");

// Advance past 450ms idle delay: rows drain incrementally (1-3 rows/idle, never a 30+ row Long Task!) while staying pinned to bottom!
stWrites = [];
T.resetUnparkBatches();
stepTimers(1800);
assert.equal(T.getParkedCount(), 0, "all parked rows drained cleanly");
const coldBatches = T.getUnparkBatches();
assert.ok(coldBatches.length >= 10 && Math.max(...coldBatches) <= 3, "pre-parked unhydrated rows drain incrementally (<=3 rows/batch, got " + JSON.stringify(coldBatches) + ")");
assert.equal(Math.round(scroller.scrollTop), Math.round(computeScrollHeight() - scroller.clientHeight), "stays pinned exactly at bottom throughout incremental unpark");
assert.ok(scroller._collieRowHCache instanceof Map && scroller._collieRowHCache.size >= 30, "populated row height cache for subsequent switches");

// Re-switch back to same view at same width: cached heights give 0 layout reads AND 0 scrollTop writes across the entire incremental settle!
buildRows();
rowLayoutReads = 0;
assert.equal(T.preParkSuperRowsForSwitch(superThread, scroller, { forceBottom: true, atBottom: true }, null), true, "re-switch pre-parks with cached heights");
assert.equal(rowLayoutReads, 0, "re-switch preParkSuperRowsForSwitch still performs 0 layout reads");
T.ScrollController.restoreGeometry(scroller, { atBottom: true });
stWrites = [];
T.resetUnparkBatches();
stepTimers(1800);
assert.equal(T.getParkedCount(), 0, "re-switch parked rows drained");
const revisitBatches = T.getUnparkBatches();
assert.ok(revisitBatches.length >= 10 && Math.max(...revisitBatches) <= 3, "revisit drains incrementally without Long Task: " + JSON.stringify(revisitBatches));
assert.equal(stWrites.length, 0, "cached row heights produce 0 scrollTop writes on revisit settle (got " + JSON.stringify(stWrites) + ")");
assert.equal(countReversals(stWrites), 0, "0 reversals on revisit");

// ── Case B: Mid-scroll anchor restore -> incremental unpark around anchor with 0px anchor drift ──
scroller._collieRowHCache.clear();
buildRows();
const anchorRow = superThread.children[20]; // e21
T.ScrollController.releaseBottomStick();
assert.equal(T.preParkSuperRowsForSwitch(superThread, scroller, { forceBottom: false, atBottom: false, holdRestore: { atBottom: false, anchorId: "e21" } }, null), true);
T.ScrollController.restoreGeometry(scroller, { atBottom: false, anchorId: "e21", anchorOffset: 80 });
const anchorTopBefore = anchorRow.getBoundingClientRect().top;
stWrites = [];
T.resetUnparkBatches();
stepTimers(1800);
assert.equal(T.getParkedCount(), 0, "all above and below parked rows drained");
const batches = T.getUnparkBatches();
assert.ok(batches.length >= 10 && Math.max(...batches) <= 3, "mid-scroll switch rows drain incrementally (<=3 rows/batch): " + JSON.stringify(batches));
assert.ok(Math.abs(anchorRow.getBoundingClientRect().top - anchorTopBefore) <= 1, "anchor row stays pixel-locked across incremental unpark");

// ── Case C: User scroll/touch backoff prevents scheduleUnparkSuperRows from fighting active user scroll ──
buildRows();
T.ScrollController.armBottomStick({ forceMs: 4000 });
T.preParkSuperRowsForSwitch(superThread, scroller, { forceBottom: true, atBottom: true }, null);
T.setCollieScrolling(true);
stepTimers(700);
assert.ok(T.getParkedCount() > 0, "scheduleUnparkSuperRows backs off while collieScrolling is true");
T.setCollieScrolling(false);
stepTimers(1800);
assert.equal(T.getParkedCount(), 0, "scheduleUnparkSuperRows resumes and drains once user scroll ends");

// ── Case D: scheduleVisibleRichLayoutInSuperThread re-pins scroll in same rAF when height changes ──
buildRows();
T.ScrollController.armBottomStick({ forceMs: 4000 });
T.ScrollController.restoreGeometry(scroller, { atBottom: true });
const origRich = T.hookSyncRich(() => {
  naturalHeights[naturalHeights.length - 1] -= 180; // simulate height-only block folding in rAF
  return true;
});
T.scheduleVisibleRichLayoutInSuperThread(superThread, scroller, true, [superThread.children[naturalHeights.length - 1]]);
stepTimers(32);
T.hookSyncRich(origRich);
assert.equal(
  Math.round(scroller.scrollTop),
  Math.round(computeScrollHeight() - scroller.clientHeight),
  "scheduleVisibleRichLayoutInSuperThread immediately re-pins bottom in the same rAF when rich layout mutates height",
);

console.log("TOPIC_SWITCH_JITTER_CONTRACTS_OK");
`
	out, err := runNodeScript(t, "", script, appJSPath, appCSSPath)
	if err != nil {
		t.Fatalf("topic switch jitter contract failed: %v\n%s", err, string(out))
	}
}
