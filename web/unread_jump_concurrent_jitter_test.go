package web

import (
	"os"
	"path/filepath"
	"testing"
)

// TestUnreadJumpConcurrentMessageJitterContracts locks down the root-cause fixes
// for main-chat scroll jitter when clicking "return to unread" (#super-jump)
// while a new message arrives concurrently:
//  1. ScrollController.prepareForJump() clears stale readingPosition,
//     pendingResumeAnchor, and active row FLIP marks.
//  2. unparkSuperRowBatch() never snaps back to bottom or shifts scrollTop while
//     ScrollController.smoothScrolling is active or sticky-bottom is released.
//  3. ScrollController.smoothScrolling stays true across smartScrollCollie's
//     teleport-glide rAF gap and skippedUnreadReturn/stage1 jumps.
//  4. scheduleLiveUpdates() and busyTimer renderSuper ticks defer LIVE_SUPER
//     until smooth scroll finishes, and normSup()/receiveSuperSnapshot() keep
//     spilled top rows so #unread-sep does not drift mid-jump.
//  5. #super-jump hides cleanly during unread jumps without toggling
//     #super-working.is-jump-clear mid-scroll, and user interruption flushes
//     deferred updates without deadlock.
func TestUnreadJumpConcurrentMessageJitterContracts(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	script := `
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const demoAppSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");

// ── 1. Static parity contracts across web/ and docs/demo/ ──
for (const [label, js] of [["web/app.js", appSrc], ["docs/demo/app.js", demoAppSrc]]) {
  assert.ok(js.includes("function flushDeferredSmoothScrollUpdates()"), label + ": defines flushDeferredSmoothScrollUpdates");
  assert.ok(js.includes("const deferSmooth = typeof collieScroll === \"function\" && collieScroll().smoothScrolling;"), label + ": scheduleLiveUpdates defers LIVE_SUPER during smoothScrolling");
  assert.ok(js.includes("|| !!skippedUnreadReturn || !!jumpReturnOrigin?.returning || !!collieScroll().smoothScrolling"), label + ": normSup preserves spilled top entries during unread return & smooth scroll");
  assert.ok(js.includes("this.readingPosition = null;\n      pendingResumeAnchor = false;"), label + ": prepareForJump clears stale readingPosition and pendingResumeAnchor");
  assert.ok(js.includes("&& !ScrollController.smoothScrolling;"), label + ": unparkSuperRowBatch skips scroll adjustment during smoothScrolling");
  assert.ok(js.includes("if (ScrollController.smoothScrolling) return;"), label + ": syncSuperJumpWorkingClearance skips layout clearance toggle during smoothScrolling");
  assert.ok(js.includes("if (opts?.busyTimer && !opts?.force && !opts?.scrollBottom && !opts?.restore && view === \"collie\" && ScrollController.smoothScrolling)"), label + ": renderSuper defers busyTimer ticks during smoothScrolling");
}

// ── 2. Runtime Node VM concurrent race harness ──
function makeClassList(el, onMutate) {
  const set = new Set();
  const sync = () => { el._className = [...set].join(" "); };
  return {
    add(...xs) { for (const x of xs) if (x) { const had = set.has(x); set.add(x); if (!had) onMutate?.(el, "add", x); } sync(); },
    remove(...xs) { for (const x of xs) if (x) { const had = set.has(x); set.delete(x); if (had) onMutate?.(el, "remove", x); } sync(); },
    toggle(x, force) {
      const had = set.has(x);
      const on = force === undefined ? !had : !!force;
      if (on) set.add(x); else set.delete(x);
      if (had !== on) onMutate?.(el, on ? "add" : "remove", x);
      sync();
      return on;
    },
    contains(x) { return set.has(x); },
    _setFromString(s) {
      set.clear();
      for (const tok of String(s || "").trim().split(/\s+/)) if (tok) set.add(tok);
      sync();
    },
    toString() { return [...set].join(" "); },
  };
}

const classEvents = [];
const byId = new Map();
function makeEl(id = "", tag = "DIV") {
  const attrs = new Map();
  const listeners = new Map();
  const styleProps = new Map();
  const qsCache = new Map();
  const el = {
    id, tagName: tag, nodeType: 1, hidden: false, isConnected: true,
    dataset: {}, children: [], parentElement: null, parentNode: null,
    clientWidth: 1140, clientHeight: 780, offsetWidth: 1140, offsetHeight: 140,
    _scrollTop: 0, _text: "", _className: "", _html: "",
    get scrollTop() { return this._scrollTop; },
    set scrollTop(v) {
      const next = Math.max(0, Number(v) || 0);
      this._scrollTop = next;
      if (this._onScrollTopWrite) this._onScrollTopWrite(next);
    },
    get textContent() { return this._text; },
    set textContent(v) { this._text = String(v ?? ""); },
    get innerHTML() { return this._html; },
    set innerHTML(v) { this._html = String(v ?? ""); if (v === "") this.children = []; },
    get className() { return this._className; },
    set className(v) { this.classList._setFromString(v); },
    get firstChild() { return this.children[0] || null; },
    get firstElementChild() { return this.children[0] || null; },
    get lastElementChild() { return this.children[this.children.length - 1] || null; },
    style: {
      containIntrinsicBlockSize: "",
      transform: "", opacity: "", width: "", height: "", paddingBottom: "",
      setProperty(k, v) { styleProps.set(k, String(v)); },
      getPropertyValue(k) { return styleProps.get(k) || ""; },
      removeProperty(k) { styleProps.delete(k); },
    },
    setAttribute(k, v) {
      attrs.set(k, String(v));
      if (k === "id") { el.id = String(v); byId.set(el.id, el); }
      if (k === "class") el.classList._setFromString(v);
      if (k.startsWith("data-")) {
        const dk = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        el.dataset[dk] = String(v);
      }
    },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    appendChild(ch) {
      if (!ch) return ch;
      if (ch.nodeType === 11) {
        const kids = ch.children.slice();
        ch.children = [];
        for (const k of kids) this.appendChild(k);
        return ch;
      }
      if (ch.parentNode && ch.parentNode.removeChild) ch.parentNode.removeChild(ch);
      ch.parentElement = this; ch.parentNode = this; ch.isConnected = true;
      this.children.push(ch);
      return ch;
    },
    append(...xs) { for (const x of xs) if (x && typeof x === "object") this.appendChild(x); },
    prepend(...xs) { for (let i = xs.length - 1; i >= 0; i--) if (xs[i] && typeof xs[i] === "object") this.insertBefore(xs[i], this.children[0] || null); },
    remove() { if (this.parentNode && this.parentNode.removeChild) this.parentNode.removeChild(this); },
    removeChild(ch) {
      const idx = this.children.indexOf(ch);
      if (idx >= 0) { this.children.splice(idx, 1); ch.parentElement = null; ch.parentNode = null; ch.isConnected = false; }
      return ch;
    },
    insertBefore(ch, ref) {
      if (!ref) return this.appendChild(ch);
      if (ch.nodeType === 11) {
        const kids = ch.children.slice();
        ch.children = [];
        for (const k of kids) this.insertBefore(k, ref);
        return ch;
      }
      const idx = this.children.indexOf(ref);
      if (idx < 0) return this.appendChild(ch);
      if (ch.parentNode && ch.parentNode.removeChild) ch.parentNode.removeChild(ch);
      ch.parentElement = this; ch.parentNode = this; ch.isConnected = true;
      this.children.splice(idx, 0, ch);
      return ch;
    },
    replaceChild(nw, old) {
      const idx = this.children.indexOf(old);
      if (idx < 0) return old;
      nw.parentElement = this; nw.parentNode = this; nw.isConnected = true;
      old.parentElement = null; old.parentNode = null; old.isConnected = false;
      this.children[idx] = nw;
      return old;
    },
    addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
    removeEventListener(t, fn) {
      const arr = listeners.get(t);
      if (!arr) return;
      const idx = arr.indexOf(fn);
      if (idx >= 0) arr.splice(idx, 1);
    },
    dispatchEvent(ev) {
      const e = { target: this, currentTarget: this, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, ...ev };
      for (const fn of [...(listeners.get(e.type) || [])]) fn(e);
      return e;
    },
    querySelector(s) {
      if (!s) return null;
      if (s === "#unread-sep") return findInTree(this, (n) => n.id === "unread-sep");
      const mId = s.match(/data-id="([^"]+)"/);
      if (mId) return findInTree(this, (n) => n.dataset?.id === mId[1] || n.getAttribute?.("data-id") === mId[1]);
      if (s.startsWith("#") && !s.includes(" ")) return getEl(s.slice(1));
      if (s === ".wk-t") { if (!qsCache.has(s)) qsCache.set(s, makeEl("", "SPAN")); return qsCache.get(s); }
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
    replaceWith() {},
    replaceChildren(...ns) { this.children = []; for (const n of ns) if (n && typeof n === "object") this.appendChild(n); },
    animate() { return { onfinish: null, oncancel: null, cancel() {}, effect: { getComputedTiming: () => ({ progress: 0.5 }) } }; },
    scrollTo(arg) { if (arg && typeof arg.top === "number") this.scrollTop = arg.top; },
    scrollIntoView() {},
    contains(o) {
      if (!o) return false;
      for (let p = o; p; p = p.parentNode) if (p === this) return true;
      return false;
    },
    getBoundingClientRect() { return { top: 0, bottom: this.clientHeight, left: 0, right: this.clientWidth, width: this.clientWidth, height: this.clientHeight }; },
    focus() {}, blur() {},
  };
  el.classList = makeClassList(el, (node, op, cls) => {
    if (node.id === "super-working" && cls === "is-jump-clear") classEvents.push({ t: mockNow, id: node.id, op, cls });
  });
  return el;
}

function findInTree(root, pred) {
  if (!root || !root.children) return null;
  for (const ch of root.children) {
    if (pred(ch)) return ch;
    const found = findInTree(ch, pred);
    if (found) return found;
  }
  return null;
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
superWorking.classList.add("working-row", "say");
superWorking.hidden = false;
const superJump = getEl("super-jump", "BUTTON");
superJump.classList.add("super-jump");
superJump.hidden = false;
const superJumpCount = makeEl("", "SPAN");
const superJumpText = makeEl("", "SPAN");
superJump.querySelector = (s) => {
  if (s === ".jump-count" || s === ".sj-n") return superJumpCount;
  if (s === ".jump-text" || s === ".sj-t") return superJumpText;
  return null;
};
scroller.appendChild(superThread);
scroller.appendChild(superWorking);
colEl.appendChild(scroller);
colEl.appendChild(superJump);
appEl.appendChild(colEl);

const TOP_PAD = 32;
const ROW_GAP = 24;
const SCROLLER_TOP = 60;
const UNPARKED_H = 148;
const PARKED_EST_H = 220;
const SEP_H = 34;

function rowHeight(el) {
  if (!el) return 0;
  if (el.id === "unread-sep") return SEP_H;
  if (el.classList?.contains("is-layout-parked")) return parseFloat(el.style.containIntrinsicBlockSize) || PARKED_EST_H;
  return el._naturalH || UNPARKED_H;
}
function computeScrollHeight() {
  let h = TOP_PAD;
  for (let i = 0; i < superThread.children.length; i++) {
    h += rowHeight(superThread.children[i]);
    if (i < superThread.children.length - 1) h += ROW_GAP;
  }
  if (!superWorking.hidden) h += 64 + (superWorking.classList.contains("is-jump-clear") ? 54 : 0);
  return h + 30;
}
function rowRect(el) {
  let y = TOP_PAD;
  for (let i = 0; i < superThread.children.length; i++) {
    const ch = superThread.children[i];
    const h = rowHeight(ch);
    if (ch === el) {
      const top = SCROLLER_TOP + y - scroller.scrollTop;
      return { top, bottom: top + h, left: 40, right: 820, width: 780, height: h };
    }
    y += h + ROW_GAP;
  }
  return { top: SCROLLER_TOP, bottom: SCROLLER_TOP + 40, left: 40, right: 820, width: 780, height: 40 };
}

Object.defineProperty(scroller, "scrollHeight", { get: computeScrollHeight });
scroller.getBoundingClientRect = () => ({ top: SCROLLER_TOP, bottom: SCROLLER_TOP + scroller.clientHeight, left: 0, right: 1140, width: 1140, height: scroller.clientHeight });

// Multi-frame smooth scroll simulator matching Safari / macOS Chrome behavior
// (returns undefined, interpolates scrollTop over 160ms across 10 frames, fires scroll + scrollend).
let activeSmoothTimer = 0;
let scrollTrace = [];
scroller._onScrollTopWrite = (val) => {
  scrollTrace.push({ t: mockNow, top: Math.round(val), sh: Math.round(computeScrollHeight()), smooth: !!(ctx.__T && ctx.__T.ScrollController.smoothScrolling) });
};
scroller.scrollTo = ({ top, behavior }) => {
  if (activeSmoothTimer) { ctx.clearTimeout(activeSmoothTimer); activeSmoothTimer = 0; }
  const maxTop = Math.max(0, computeScrollHeight() - scroller.clientHeight);
  const target = Math.max(0, Math.min(maxTop, Number(top) || 0));
  if (behavior !== "smooth") {
    scroller.scrollTop = target;
    scroller.dispatchEvent({ type: "scroll" });
    return;
  }
  const start = scroller.scrollTop;
  const startT = mockNow;
  const dur = 160;
  const tick = () => {
    const p = Math.min(1, (mockNow - startT) / dur);
    const eased = 1 - Math.pow(1 - p, 3);
    const curMax = Math.max(0, computeScrollHeight() - scroller.clientHeight);
    scroller.scrollTop = Math.max(0, Math.min(curMax, start + (target - start) * eased));
    scroller.dispatchEvent({ type: "scroll" });
    if (p < 1) {
      activeSmoothTimer = ctx.setTimeout(tick, 16);
    } else {
      activeSmoothTimer = 0;
      scroller.dispatchEvent({ type: "scrollend" });
    }
  };
  activeSmoothTimer = ctx.setTimeout(tick, 16);
};

let mockNow = 1000;
let nextTimerId = 1;
const timers = new Map();
let nextIdleId = 1;
const idleQueue = new Map();
async function stepTimers(ms = 600, onTick = null) {
  const end = mockNow + ms;
  while (mockNow < end) {
    mockNow += 16;
    if (onTick) onTick(mockNow);
    for (const [id, t] of [...timers.entries()]) {
      if (t.at <= mockNow) { timers.delete(id); t.fn(); }
    }
    for (const [id, fn] of [...idleQueue.entries()]) {
      idleQueue.delete(id);
      fn({ didTimeout: true, timeRemaining: () => 50 });
    }
    await Promise.resolve();
    await Promise.resolve();
  }
}

const doc = {
  documentElement: makeEl("html", "HTML"), body: makeEl("body", "BODY"), head: makeEl("head", "HEAD"),
  hidden: false, visibilityState: "visible", activeElement: null,
  getElementById: (id) => getEl(id),
  querySelector: (sel) => {
    if (sel === "#v-collie .viewer" || sel === "#v-collie .viewer.chatbg" || sel === "#v-collie > .viewer") return scroller;
    if (sel === "#unread-sep") return findInTree(superThread, (n) => n.id === "unread-sep");
    if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
    return getEl(sel);
  },
  querySelectorAll: () => [],
  createElement: (tag) => {
    const el = makeEl("", String(tag).toUpperCase());
    el.getBoundingClientRect = () => rowRect(el);
    return el;
  },
  createTextNode: (t) => ({ nodeType: 3, textContent: String(t) }),
  createDocumentFragment: () => { const f = makeEl("", "FRAG"); f.nodeType = 11; return f; },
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
  "  globalThis.__T = {",
  "    setView: (v) => { view = v; },",
  "    setReadCursor: (id) => { readCursorId = id; sessionUnreadMarkerId = 'e19'; unreadAnchorApplied = true; },",
  "    setSkippedUnreadReturn: (v) => { skippedUnreadReturn = v; },",
  "    getSkippedUnreadReturn: () => skippedUnreadReturn,",
  "    getSuperJumpHiding: () => superJumpHiding,",
  "    getDeferredMask: () => deferredScrollMask,",
  "    getSupEntries: () => sup.entries,",
  "    getOlderEntries: () => older,",
  "    getParkedCount: () => _parkedSuperRows.length,",
  "    hasUnparkTimer: () => !!_parkedSuperTimer,",
  "    receiveSuperSnapshot: (raw, opts) => receiveSuperSnapshot(raw, opts),",
  "    renderSuper: (opts) => renderSuper(opts),",
  "    parkOffscreenSuperRows: (sc, o) => parkOffscreenSuperRows(sc, o),",
  "    flushParkedSuperRows: (o) => flushParkedSuperRows(o),",
  "    syncSuperJumpWorkingClearance: () => syncSuperJumpWorkingClearance(),",
  "    abortJumpOnUserScroll: () => abortJumpOnUserScroll(),",
  "    updateSuperJump: (o) => updateSuperJump(o),",
  "    ScrollController,",
  "  };",
  "})();",
].join("\n");
vm.runInContext(appSrc.replace(marker, expose), ctx, { filename: "web/app.js" });

const T = ctx.__T;
T.setView("collie");

function makeEntries(startNum, endNum) {
  const arr = [];
  for (let i = startNum; i <= endNum; i++) {
    arr.push({
      id: "e" + i,
      role: i % 3 === 0 ? "user" : "collie",
      text: "Message " + i + " with body text",
      at: new Date(1700000000000 + i * 1000).toISOString(),
    });
  }
  return arr;
}
function makeSnap(startNum, endNum, busy = true) {
  return {
    entries: makeEntries(startNum, endNum),
    earlier: startNum > 1,
    last_read_entry_id: "e18",
    total: endNum,
    router: { busy, status: busy ? "working" : "idle" },
    workers: [],
    pending: [],
    pinned: [],
    topics: [],
    threads: [],
  };
}
function populateRows(startNum, endNum, unreadAt) {
  superThread.children = [];
  for (let i = startNum; i <= endNum; i++) {
    if (i === unreadAt) {
      const sep = makeEl("unread-sep", "DIV");
      sep.classList.add("unread-sep");
      sep.dataset.firstUnread = "e" + unreadAt;
      sep.getBoundingClientRect = () => rowRect(sep);
      superThread.appendChild(sep);
    }
    const row = makeEl("row-" + i, "DIV");
    row.classList.add(i % 3 === 0 ? "mine" : "say");
    row._naturalH = UNPARKED_H;
    const msg = makeEl("msg-" + i, "DIV");
    msg.classList.add("msg");
    msg.dataset.id = "e" + i;
    row.appendChild(msg);
    const rf = () => rowRect(row);
    row.getBoundingClientRect = rf;
    msg.getBoundingClientRect = rf;
    row.querySelector = (s) => (s.includes(".msg") ? msg : null);
    msg.closest = () => row;
    superThread.appendChild(row);
  }
}
function countUpwardReversals(trace) {
  // For an upward jump (descending scrollTop), any increase > 2px is a reversal/bounce back toward bottom.
  let reversals = 0;
  for (let i = 1; i < trace.length; i++) {
    if (trace[i].top - trace[i - 1].top > 2) reversals++;
  }
  return reversals;
}
function countDownwardReversals(trace) {
  // For a downward jump (ascending scrollTop), any decrease > 2px is a reversal/bounce back upward.
  let reversals = 0;
  for (let i = 1; i < trace.length; i++) {
    if (trace[i - 1].top - trace[i].top > 2) reversals++;
  }
  return reversals;
}
function parkedInViewport() {
  const sr = scroller.getBoundingClientRect();
  return superThread.children.filter((el) => {
    if (!el.classList?.contains("is-layout-parked")) return false;
    const r = el.getBoundingClientRect();
    return r.bottom > sr.top && r.top < sr.bottom;
  });
}

(async () => {
  // ── Case A: Parked rows + stale readingPosition.atBottom + teleport-glide unread return + concurrent 60-entry SSE spill + busyTimer ──
  T.setReadCursor("e18");
  T.receiveSuperSnapshot(makeSnap(1, 60, true), { skipRender: true });
  populateRows(1, 60, 19);
  const startBottom = computeScrollHeight() - scroller.clientHeight;
  scroller.scrollTop = startBottom;
  T.ScrollController.setBottomStick(true);
  T.ScrollController.readingPosition = { atBottom: true, scrollTop: startBottom };
  assert.equal(T.parkOffscreenSuperRows(scroller, { keepDuringScroll: true }), true, "parks above-viewport rows like post-Today-exit");
  assert.ok(T.getParkedCount() >= 30, "many rows parked above viewport");

  superWorking.hidden = false;
  superJump.hidden = false;
  superWorking.classList.add("is-jump-clear");
  T.setSkippedUnreadReturn({ anchorId: "e19", createdAt: mockNow });

  scrollTrace = [];
  classEvents.length = 0;
  let sawSmoothDuringRafGap = false;
  let deferredObservedMidScroll = 0;
  let injectedFirst = false;
  let injectedSecond = false;
  let jumpHiddenDuringTransit = true;

  // Click #super-jump to trigger skippedUnreadReturn teleport-glide
  superJump.dispatchEvent({ type: "click" });

  // Verify immediately after click (before teleport-glide rAF fires)
  assert.equal(T.ScrollController.smoothScrolling, true,
    "smoothScrolling is true right after click (ret=" + JSON.stringify(T.getSkippedUnreadReturn())
    + ", hiding=" + T.getSuperJumpHiding() + ", entries=" + T.getSupEntries().length
    + ", trace=" + JSON.stringify(scrollTrace) + ")");
  assert.equal(T.ScrollController.readingPosition, null, "prepareForJump cleared stale atBottom readingPosition");

  // Step through teleport-glide + smooth scroll while injecting concurrent new messages & busyTimer ticks
  const clickStart = mockNow;
  await stepTimers(320, (now) => {
    const dt = now - clickStart;
    if (dt === 16 && !injectedFirst) {
      injectedFirst = true;
      sawSmoothDuringRafGap = T.ScrollController.smoothScrolling;
      if (!superJump.hidden) jumpHiddenDuringTransit = false;
      // Inject concurrent SSE new message #61 (sliding 60-entry window drops e1!) + busyTimer tick
      T.receiveSuperSnapshot(makeSnap(2, 61, false));
      T.renderSuper({ busyTimer: true });
      T.syncSuperJumpWorkingClearance();
      deferredObservedMidScroll = T.getDeferredMask();
    }
    if (dt === 80 && !injectedSecond) {
      injectedSecond = true;
      if (!superJump.hidden) jumpHiddenDuringTransit = false;
      // Inject second concurrent SSE new message #62
      T.receiveSuperSnapshot(makeSnap(3, 62, false));
      T.syncSuperJumpWorkingClearance();
    }
  });
  await stepTimers(48);

  assert.equal(sawSmoothDuringRafGap, true, "smoothScrolling stayed true during rAF gap");
  assert.ok((deferredObservedMidScroll & 4) !== 0, "LIVE_SUPER was deferred mid-scroll instead of mutating DOM");
  assert.equal(jumpHiddenDuringTransit, true, "#super-jump stayed hidden throughout transit (no hide->show flap)");
  assert.equal(classEvents.filter((e) => e.t < clickStart + 190).length, 0, "#super-working.is-jump-clear did not toggle mid-scroll");
  const transitTrace = scrollTrace.filter((p) => p.smooth);
  assert.ok(transitTrace.length >= 5, "captured multi-frame smooth scroll transit (" + transitTrace.length + ")");
  assert.equal(countUpwardReversals(transitTrace), 0, "scrollTop descended monotonically during transit with 0 reversals (trace: " + JSON.stringify(transitTrace) + ")");
  assert.equal(T.getSkippedUnreadReturn(), null, "skippedUnreadReturn cleared cleanly after landing");
  assert.equal(T.getSuperJumpHiding(), false, "superJumpHiding cleared cleanly after landing");
  assert.equal(T.ScrollController.smoothScrolling, false, "smoothScrolling released after landing");
  assert.equal(T.getDeferredMask(), 0, "deferred LIVE_SUPER flushed automatically after landing");
  assert.equal(parkedInViewport().length, 0, "viewport rows around #unread-sep are unparked");

  // Verify spilled entries e1 & e2 were NOT dropped by normSup during unread return
  const allIds = [...T.getOlderEntries(), ...T.getSupEntries()].map((e) => e.id);
  assert.ok(allIds.includes("e1") && allIds.includes("e2"), "spilled top rows e1/e2 preserved during concurrent SSE arrival");
  assert.ok(allIds.includes("e61") && allIds.includes("e62"), "concurrently arrived e61/e62 retained");

  // Verify #unread-sep landed accurately (not shifted offscreen)
  const sepEl = doc.querySelector("#unread-sep");
  assert.ok(sepEl, "#unread-sep exists after landing");
  const sepOffset = sepEl.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
  assert.ok(sepOffset >= 0 && sepOffset <= 120, "#unread-sep landed cleanly inside top viewport band, got " + sepOffset);

  // Advance idle timers to drain all remaining parked rows and ensure #unread-sep stays visually pixel-locked
  await stepTimers(1200);
  assert.equal(T.getParkedCount(), 0, "all remaining offscreen parked rows drained cleanly");
  assert.ok(scroller.scrollTop < startBottom - 1000, "draining parked rows never snapped back to bottom (at " + scroller.scrollTop + " vs bottom " + startBottom + ")");
  const sepAfterDrain = doc.querySelector("#unread-sep");
  assert.ok(sepAfterDrain, "#unread-sep still present after draining parked rows");
  const sepOffsetAfterDrain = sepAfterDrain.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
  assert.ok(Math.abs(sepOffsetAfterDrain - sepOffset) <= 1,
    "#unread-sep visual screen Y stayed pixel-locked across idle unpark drain (before=" + sepOffset + ", after=" + sepOffsetAfterDrain + ")");

  // ── Case B: Stage-1 unread jump (reading history ABOVE #unread-sep, scrolling DOWN to unread start) + concurrent SSE arrival ──
  T.setReadCursor("e18");
  T.setSkippedUnreadReturn(null);
  const sepTarget = doc.querySelector("#unread-sep");
  assert.ok(sepTarget, "#unread-sep present for stage-1 test");
  const sepTopNow = scroller.scrollTop + sepTarget.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
  // Position user ~900px above #unread-sep (within pure smooth scroll range, triggering isStage1)
  scroller.scrollTop = Math.max(0, sepTopNow - 900);
  T.ScrollController.releaseBottomStick();
  superJump.hidden = false;
  scrollTrace = [];
  let stage1DeferredMid = 0;
  let stage1HiddenTransit = true;
  superJump.dispatchEvent({ type: "click" });
  assert.equal(T.ScrollController.smoothScrolling, true, "stage-1 unread jump sets smoothScrolling");
  const s1Start = mockNow;
  await stepTimers(260, (now) => {
    if (now - s1Start === 48) {
      if (!superJump.hidden) stage1HiddenTransit = false;
      T.receiveSuperSnapshot(makeSnap(4, 63, false));
      stage1DeferredMid = T.getDeferredMask();
    }
  });
  await stepTimers(48);
  assert.ok((stage1DeferredMid & 4) !== 0, "stage-1 defers LIVE_SUPER mid-scroll");
  assert.equal(stage1HiddenTransit, true, "stage-1 keeps #super-jump hidden during transit");
  const s1Transit = scrollTrace.filter((p) => p.smooth);
  assert.ok(s1Transit.length >= 5, "stage-1 captured multi-frame smooth scroll (" + s1Transit.length + ")");
  assert.equal(countDownwardReversals(s1Transit), 0, "stage-1 smooth scroll descended monotonically toward #unread-sep with 0 reversals");
  assert.equal(T.ScrollController.smoothScrolling, false, "stage-1 releases smoothScrolling on landing");
  assert.equal(T.getDeferredMask(), 0, "stage-1 flushes deferred LIVE_SUPER on landing");
  const s1Sep = doc.querySelector("#unread-sep");
  const s1SepOffset = s1Sep.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
  assert.ok(s1SepOffset >= 0 && s1SepOffset <= 120, "stage-1 landed on #unread-sep cleanly, got " + s1SepOffset);

  // ── Case C: User scroll interruption mid-unread-jump releases smoothScrolling & flushes deferred updates ──
  T.setReadCursor("e18");
  T.setSkippedUnreadReturn({ anchorId: "e19", createdAt: mockNow });
  scroller.scrollTop = computeScrollHeight() - scroller.clientHeight;
  superJump.dispatchEvent({ type: "click" });
  assert.equal(T.ScrollController.smoothScrolling, true, "smoothScrolling active after click");
  T.receiveSuperSnapshot(makeSnap(5, 64, false));
  assert.ok((T.getDeferredMask() & 4) !== 0, "LIVE_SUPER deferred while jump is active");
  T.abortJumpOnUserScroll();
  await stepTimers(64);
  assert.equal(T.getSuperJumpHiding(), false, "abortJumpOnUserScroll clears superJumpHiding");
  assert.equal(T.ScrollController.smoothScrolling, false, "abortJumpOnUserScroll releases smoothScrolling");
  assert.equal(T.getDeferredMask(), 0, "abortJumpOnUserScroll flushes deferred LIVE_SUPER without deadlock");

  console.log("UNREAD_JUMP_CONCURRENT_JITTER_OK");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScript(t, "", script, appJSPath)
	if err != nil {
		t.Fatalf("unread jump concurrent jitter contract failed: %v\n%s", err, string(out))
	}
}
