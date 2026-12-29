package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTodayJumpPreservesUnreadAnchor(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");

function makeEntries(opts = {}) {
  const start = opts.start || 100;
  const end = opts.end || 115;
  const out = [];
  for (let i = start; i <= end; i++) {
    const ent = {
      id: "e" + i,
      role: i % 2 === 0 ? "user" : "collie",
      text: "msg " + i,
      at: new Date(Date.parse("2026-12-20T01:00:00Z") + (i - start) * 60000).toISOString(),
    };
    if (opts.topicFn) {
      const tp = opts.topicFn(i);
      if (tp) ent.topic = tp;
    }
    if (i === end && opts.reLast) {
      ent.re = opts.reLast;
    }
    out.push(ent);
  }
  return out;
}

function createEnv(opts = {}) {
  let fakeNow = Date.parse("2026-12-20T02:00:00Z");
  let timerSeq = 1;
  let rafSeq = 1;
  const timers = new Map();
  let rafQueue = [];
  const docListeners = new Map();
  const apiCalls = [];
  const ls = new Map();
  const rowH = opts.rowH || 120;
  const viewH = opts.viewH || 400;

  class ClassList {
    constructor(el) { this.el = el; this._set = new Set(); }
    _sync(v) { this._set = new Set(String(v || "").split(/\s+/).filter(Boolean)); }
    add(...ns) { for (const n of ns) if (n) this._set.add(n); }
    remove(...ns) { for (const n of ns) this._set.delete(n); }
    contains(n) { return this._set.has(n); }
    toggle(n, f) {
      if (f === undefined) { if (this._set.has(n)) { this._set.delete(n); return false; } this._set.add(n); return true; }
      if (f) this._set.add(n); else this._set.delete(n);
      return !!f;
    }
    toString() { return [...this._set].join(" "); }
  }

  class El {
    constructor(tag, id = "") {
      this.tagName = String(tag || "div").toUpperCase();
      this.id = id;
      this.children = [];
      this.parentElement = null;
      this.dataset = {};
      this.attributes = {};
      this.listeners = new Map();
      this.classList = new ClassList(this);
      this.style = { setProperty() {}, removeProperty() {}, getPropertyValue() { return ""; } };
      this.hidden = false;
      this._text = "";
      this._html = "";
      this.scrollTop = 0;
      this.clientHeight = viewH;
      this.clientWidth = 390;
      this.offsetHeight = rowH;
      this.scrollHeight = 16 * rowH;
    }
    set className(v) { this.classList._sync(v); }
    get className() { return this.classList.toString(); }
    set textContent(v) { this._text = String(v ?? ""); this.children = []; }
    get textContent() { return this._text || this.children.map((c) => c.textContent || "").join(""); }
    set innerHTML(v) {
      this._html = String(v ?? "");
      this.children = [];
      if (this.id === "super-thread") {
        // Parse msg/event rows and #unread-sep in rendered order so bounding rects work deterministically.
        const re = /(<div[^>]*id="unread-sep"[^>]*>)|(<(?:div|article)[^>]*class="[^"]*\b(?:msg|event)\b[^"]*"[^>]*data-id="(e\d+)"[^>]*>)/g;
        let m;
        let idx = 0;
        while ((m = re.exec(this._html))) {
          if (m[1]) {
            const sep = new El("div", "unread-sep");
            const fuM = m[1].match(/data-first-unread="([^"]+)"/);
            if (fuM) sep.dataset.firstUnread = fuM[1];
            sep._y = idx * rowH;
            sep._h = 24;
            this.appendChild(sep);
          } else {
            const row = new El("div");
            row.className = "msg";
            row.dataset.id = m[3];
            row._y = idx * rowH;
            row._h = rowH;
            this.appendChild(row);
            idx++;
          }
        }
        if (this.parentElement) {
          this.parentElement.scrollHeight = Math.max(viewH, idx * rowH);
        }
      } else {
        const idRe = /\bid="([a-zA-Z0-9_-]+)"/g;
        let m;
        while ((m = idRe.exec(this._html))) {
          const ch = new El("div", m[1]);
          this.appendChild(ch);
        }
      }
    }
    get innerHTML() { return this._html; }
    appendChild(ch) { ch.parentElement = this; this.children.push(ch); return ch; }
    append(...nodes) { for (const n of nodes) if (n && typeof n === "object") this.appendChild(n); }
    removeChild(ch) { this.children = this.children.filter((x) => x !== ch); return ch; }
    replaceChildren(...nodes) { this.children = []; for (const n of nodes) this.appendChild(n); }
    remove() { if (this.parentElement) this.parentElement.removeChild(this); }
    setAttribute(k, v) { this.attributes[k] = String(v); if (k === "id") this.id = String(v); if (k === "class") this.className = v; }
    getAttribute(k) { return k === "class" ? this.className : (this.attributes[k] ?? null); }
    hasAttribute(k) { return k in this.attributes; }
    removeAttribute(k) { delete this.attributes[k]; }
    addEventListener(type, fn) { if (!this.listeners.has(type)) this.listeners.set(type, []); this.listeners.get(type).push(fn); }
    removeEventListener(type, fn) { const a = this.listeners.get(type); if (a) this.listeners.set(type, a.filter((x) => x !== fn)); }
    dispatchEvent(ev) { for (const fn of (this.listeners.get(ev.type) || []).slice()) fn.call(this, ev); }
    focus() {}
    blur() {}
    scrollTo(o) {
      if (typeof o === "number") this.scrollTop = o;
      else if (o && typeof o.top === "number") this.scrollTop = o.top;
    }
    getBoundingClientRect() {
      if (this === scroller) {
        return { top: 0, bottom: viewH, left: 0, right: 390, width: 390, height: viewH };
      }
      if (typeof this._y === "number") {
        const top = this._y - scroller.scrollTop;
        const h = this._h || rowH;
        return { top, bottom: top + h, left: 0, right: 390, width: 390, height: h };
      }
      return { top: 0, bottom: 32, left: 0, right: 120, width: 120, height: 32 };
    }
    closest(sel) {
      let cur = this;
      while (cur) {
        if (matchesSel(cur, sel)) return cur;
        cur = cur.parentElement;
      }
      return null;
    }
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
    querySelectorAll(sel) {
      const parts = String(sel).split(",").map((s) => s.trim()).filter(Boolean);
      const out = [];
      const walk = (node) => {
        for (const ch of node.children || []) {
          if (parts.some((p) => matchesSel(ch, p))) out.push(ch);
          walk(ch);
        }
      };
      walk(this);
      return out;
    }
  }

  function matchesSel(el, sel) {
    if (!el || !sel) return false;
    sel = String(sel).trim();
    if (sel.startsWith("#v-collie ")) sel = sel.slice(10).trim();
    if (sel.startsWith("#") && !sel.includes(" ") && !sel.includes(".") && !sel.includes("[")) return el.id === sel.slice(1);
    const idM = sel.match(/#([a-zA-Z0-9_-]+)/);
    if (idM && el.id !== idM[1]) return false;
    const dataM = sel.match(/\[data-id="([^"]+)"\]/);
    if (dataM && el.dataset?.id !== dataM[1]) return false;
    const cls = sel.match(/\.([a-zA-Z0-9_-]+)/g) || [];
    for (const c of cls) if (!el.classList.contains(c.slice(1))) return false;
    return Boolean(idM || dataM || cls.length);
  }

  const byId = new Map();
  const getEl = (id) => {
    const key = id.startsWith("#") ? id.slice(1) : id;
    if (!byId.has(key)) byId.set(key, new El("div", key));
    return byId.get(key);
  };
  const body = new El("body");
  const app = getEl("app");
  body.appendChild(app);
  const vCollie = getEl("v-collie");
  app.appendChild(vCollie);
  const scroller = new El("div", "super-scroll");
  scroller.clientHeight = viewH;
  const superThread = getEl("super-thread");
  scroller.appendChild(superThread);
  vCollie.appendChild(scroller);
  const superJump = getEl("super-jump");
  const superJumpBadge = getEl("super-jump-badge");
  superJump.appendChild(superJumpBadge);
  superJump.hidden = true;
  app.appendChild(superJump);
  app.appendChild(getEl("toasts"));
  app.appendChild(getEl("today-view"));

  const doc = {
    body,
    documentElement: new El("html"),
    hidden: false,
    visibilityState: "visible",
    activeElement: body,
    getElementById: (id) => getEl(id),
    querySelector: (sel) => {
      if (sel === "#re-draft button") return getEl("re-draft-btn");
      if (sel.startsWith("#") && !sel.includes(" ") && !sel.includes(".") && !sel.includes("[")) return getEl(sel.slice(1));
      return superThread.querySelector(sel) || app.querySelector(sel);
    },
    querySelectorAll: (sel) => superThread.querySelectorAll(sel),
    createElement: (tag) => new El(tag),
    createTextNode: (t) => { const n = new El("#text"); n._text = String(t); return n; },
    createDocumentFragment: () => new El("#frag"),
    addEventListener: (t, fn) => { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
    removeEventListener: () => {},
  };

  const mkResp = (bodyObj) => ({
    ok: true, status: 200,
    headers: { get: () => "application/json" },
    json: async () => bodyObj,
    text: async () => JSON.stringify(bodyObj),
  });

  const ctx = {
    document: doc,
    location: { hash: "#/collie", pathname: "/", search: "", href: "http://localhost/#/collie" },
    history: { replaceState() {}, pushState() {} },
    navigator: { userAgent: "node-test" },
    innerWidth: 390,
    innerHeight: 844,
    devicePixelRatio: 1,
    URL, URLSearchParams, Date, Math, JSON, Map, Set, RegExp, Error, Promise, Number, String, Boolean, Array, Object,
    Event: class { constructor(type) { this.type = type; } },
    CustomEvent: class { constructor(type, init = {}) { this.type = type; this.detail = init.detail; } },
    CSS: { escape: (s) => String(s) },
    localStorage: {
      getItem: (k) => ls.has(k) ? ls.get(k) : null,
      setItem: (k, v) => ls.set(k, String(v)),
      removeItem: (k) => ls.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    performance: { now: () => fakeNow },
    requestAnimationFrame: (fn) => {
      const id = rafSeq++;
      rafQueue.push({ id, fn });
      setImmediate(() => flushRAF());
      return id;
    },
    cancelAnimationFrame: (id) => { rafQueue = rafQueue.filter((x) => x.id !== id); },
    setTimeout: (fn, ms = 0) => { const id = timerSeq++; timers.set(id, { at: fakeNow + Math.max(0, ms), fn, interval: 0 }); return id; },
    clearTimeout: (id) => { timers.delete(id); },
    setInterval: (fn, ms = 1000) => { const id = timerSeq++; timers.set(id, { at: fakeNow + Math.max(1, ms), fn, interval: Math.max(1, ms) }); return id; },
    clearInterval: (id) => { timers.delete(id); },
    fetch: async (url, init = {}) => {
      const u = String(url);
      apiCalls.push({ url: u, method: init.method || "GET", body: init.body || "" });
      if (u.includes("/api/super/say")) {
        return mkResp({ ok: true, entry: "e116" });
      }
      if (u.includes("/api/super/dismiss")) {
        return mkResp({ ok: true });
      }
      if (u.includes("/api/chat/read")) {
        return mkResp({ ok: true });
      }
      return mkResp({ ok: true });
    },
    confirm: () => true,
    console,
  };
  ctx.window = ctx; ctx.self = ctx; ctx.globalThis = ctx;
  ctx.window.addEventListener = () => {};
  ctx.window.removeEventListener = () => {};
  ctx.window.dispatchEvent = () => {};

  vm.createContext(ctx);
  vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  vm.runInContext(cacheSrc, ctx, { filename: "web/cache.js" });

  const marker = "  boot();\n})();";
  const expose = [
    "  globalThis.__T = {",
    "    setView: (v) => { view = v; },",
    "    applyLiveSuper: (s, o) => applyLiveSuper(s, o),",
    "    renderSuper: (o) => renderSuper(o),",
    "    jumpToEntry: (id, o) => jumpToEntry(id, o),",
    "    maybeAdvanceReadByScroll: () => maybeAdvanceReadByScroll(viewScroller('collie')),",
    "    maybeScheduleReadAtBottom: (o) => maybeScheduleReadAtBottom(o),",
    "    sendSuper: (t, r, rr, cid, o) => sendSuper(t, r, rr, cid, o),",
    "    submitInlineDecision: (id, txt, o) => submitInlineDecision(id, txt, o),",
    "    handleQuickOptionClick: (ev, o) => handleQuickOptionClick(ev, o),",
    "    dismissPending: (id, o) => dismissPending(id, o),",
    "    markTopicReadByEntryId: (id, es, o) => markTopicReadByEntryId(id, es, o),",
    "    resolveSkippedUnreadTarget: () => resolveSkippedUnreadTarget(viewScroller('collie'), skippedUnreadReturn, computeUnreadInfo()),",
    "    updateSuperJump: (o) => updateSuperJump(o),",
    "    setReadCursor: (id) => { readCursorId = id; serverReadCursorId = id; },",
    "    getReadCursor: () => readCursorId,",
    "    getMarker: () => sessionUnreadMarkerId,",
    "    setMarker: (id) => { sessionUnreadMarkerId = id; },",
    "    getSkipped: () => skippedUnreadReturn ? { ...skippedUnreadReturn } : null,",
    "    setSkipped: (v) => { skippedUnreadReturn = v; },",
    "    setUnreadApplied: (v) => { unreadAnchorApplied = v; },",
    "    getUnreadApplied: () => unreadAnchorApplied,",
    "    noteActive: () => noteUserActive(),",
    "  };",
    "})();",
  ].join("\n");
  assert.equal(appSrc.includes(marker), true, "failed to locate final boot() marker");
  vm.runInContext(appSrc.replace(marker, expose), ctx, { filename: "app.js" });

  function flushRAF() {
    for (let g = 0; g < 12 && rafQueue.length; g++) {
      const q = rafQueue;
      rafQueue = [];
      for (const item of q) item.fn(fakeNow);
    }
  }
  async function flushMicrotasks(n = 10) {
    for (let i = 0; i < n; i++) await Promise.resolve();
  }
  function advance(ms) {
    fakeNow += ms;
    for (const [id, t] of [...timers.entries()]) {
      if (t.at <= fakeNow) {
        if (t.interval) t.at = fakeNow + t.interval;
        else timers.delete(id);
        t.fn();
      }
    }
    flushRAF();
  }
  return { T: ctx.__T, scroller, superThread, superJump, apiCalls, flushRAF, flushMicrotasks, advance };
}

(async () => {
  // Path 1: Today jump to newer card + slight scroll must not swallow older unread
  {
    const E = createEnv();
    E.T.setView("collie");
    E.T.setUnreadApplied(true);
    E.T.setReadCursor("e100");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();

    await E.T.jumpToEntry("e112");
    E.advance(500);
    assert.equal(E.T.getMarker(), "e101", "path1: sessionUnreadMarkerId must stay e101 after cross-unread jump");
    assert.ok(E.T.getSkipped(), "path1: skippedUnreadReturn must be armed after cross-unread jump");
    assert.equal(E.T.getSkipped().anchorId, "e101", "path1: anchorId must point to e101");
    assert.equal(E.superJump.dataset.stage, "unread-return", "path1: #super-jump must show unread-return stage");

    // Simulate slight scroll down after landing
    E.T.noteActive();
    E.scroller.scrollTop += 40;
    E.T.maybeAdvanceReadByScroll();
    assert.equal(E.T.getReadCursor(), "e100", "path1: slight scroll must NOT advance readCursorId across unread head");
    assert.equal(E.T.getMarker(), "e101", "path1: #unread-sep marker must remain e101");
    assert.ok(E.T.getSkipped(), "path1: skippedUnreadReturn must stay active while below unread head");

    // Active scroll back up to unread head releases protection
    E.scroller.scrollTop = 100; // e101 is at y=120 => visTop = +20 >= -48
    E.T.maybeAdvanceReadByScroll();
    assert.equal(E.T.getSkipped(), null, "path1: scrolling back up to unread head releases skippedUnreadReturn");
  }

  // Path 2: Jump near bottom + reply/option preserves unread anchor & return hint
  {
    const E = createEnv();
    E.T.setView("collie");
    E.T.setUnreadApplied(true);
    E.T.setReadCursor("e100");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();

    await E.T.jumpToEntry("e115");
    E.advance(500);
    assert.ok(E.T.getSkipped(), "path2: skippedUnreadReturn must be armed when jumping to bottom card e115");
    assert.equal(E.superJump.dataset.stage, "unread-return", "path2: #super-jump must display unread-return");

    // Attempt bottom read scheduling
    E.T.noteActive();
    E.scroller.scrollTop = Math.max(0, E.scroller.scrollHeight - E.scroller.clientHeight);
    E.T.maybeScheduleReadAtBottom({ fromUserAction: true });
    assert.equal(E.T.getReadCursor(), "e100", "path2: maybeScheduleReadAtBottom must not advance readCursorId");
    assert.equal(E.T.getMarker(), "e101", "path2: marker must remain e101");

    // Reply at bottom card via sendSuper
    await E.T.sendSuper("ok", { entry: "e115", who: "collie", text: "msg 115" }, false, "cid-test-1", { scrollBottom: true });
    await E.flushMicrotasks();
    assert.equal(E.T.getReadCursor(), "e100", "path2: sendSuper must NOT commit readCursorId to latestId while skippedUnreadReturn active");
    assert.equal(E.T.getMarker(), "e101", "path2: sendSuper must NOT clear sessionUnreadMarkerId");
    assert.ok(E.T.getSkipped(), "path2: skippedUnreadReturn must stay active after reply");
    const sayCalls = E.apiCalls.filter((c) => c.url.includes("/api/super/say"));
    assert.equal(sayCalls.length, 1, "path2: /api/super/say must be hit once (no vacuous mock route)");
    const readCommits = E.apiCalls.filter((c) => c.url.includes("/api/chat/read"));
    assert.equal(readCommits.length, 0, "path2: no /api/chat/read commit should be sent");
  }

  // Path 3: P0#1 - same-topic & mixed-topic inline pick / decision / dismiss while skippedUnreadReturn active
  {
    const sameTopicEntries = makeEntries({ topicFn: () => "alpha" });
    const E = createEnv();
    E.T.setView("collie");
    E.T.setUnreadApplied(true);
    E.T.setReadCursor("e100");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: sameTopicEntries, last_read_entry_id: "e100" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();

    await E.T.jumpToEntry("e115");
    E.advance(500);
    assert.ok(E.T.getSkipped(), "p0-1 same-topic: skippedUnreadReturn must be active");
    E.scroller.scrollTop = Math.max(0, E.scroller.scrollHeight - E.scroller.clientHeight);

    // 1) submitInlineDecision on near-bottom same-topic card
    await E.T.submitInlineDecision("e115", "proceed", {});
    await E.flushMicrotasks();
    assert.equal(E.T.getReadCursor(), "e100", "p0-1: submitInlineDecision must NOT advance global readCursorId");
    assert.equal(E.T.getMarker(), "e101", "p0-1: submitInlineDecision must NOT clear sessionUnreadMarkerId");
    assert.ok(E.T.getSkipped(), "p0-1: submitInlineDecision must NOT clear skippedUnreadReturn");

    // 2) dismissPending on near-bottom same-topic card
    await E.T.dismissPending("e115");
    await E.flushMicrotasks();
    assert.equal(E.T.getReadCursor(), "e100", "p0-1: dismissPending must NOT advance global readCursorId");
    assert.equal(E.T.getMarker(), "e101", "p0-1: dismissPending must NOT clear sessionUnreadMarkerId");
    assert.ok(E.T.getSkipped(), "p0-1: dismissPending must NOT clear skippedUnreadReturn");

    // 3) handleQuickOptionClick on near-bottom card (using real .reply-opt[data-opt] & .reply-opts[data-entry] contract)
    const sayBeforeQuick = E.apiCalls.filter((c) => c.url.includes("/api/super/say")).length;
    const fakeGrp = {
      dataset: { entry: "e115", busy: "" },
      classList: { add() {}, remove() {}, contains() { return false; } },
      querySelectorAll: () => [],
      getAttribute: () => null,
    };
    const fakeBtn = {
      dataset: { opt: "Yes", switchOptIdx: "" },
      disabled: false,
      classList: { add() {}, remove() {}, contains() { return false; } },
      closest: (s) => {
        if (s === ".reply-opt[data-opt]") return fakeBtn;
        if (s === ".reply-opts[data-entry]") return fakeGrp;
        return null;
      },
    };
    const quickHandled = await E.T.handleQuickOptionClick({ target: fakeBtn, preventDefault() {}, stopPropagation() {} }, { btn: fakeBtn, grp: fakeGrp });
    await E.flushMicrotasks();
    assert.equal(quickHandled, true, "p0-1: handleQuickOptionClick must actually handle the option click (no vacuous test)");
    assert.equal(E.apiCalls.filter((c) => c.url.includes("/api/super/say")).length, sayBeforeQuick + 1, "p0-1: handleQuickOptionClick must send /api/super/say");
    assert.equal(E.T.getReadCursor(), "e100", "p0-1: handleQuickOptionClick must NOT advance global readCursorId");
    assert.equal(E.T.getMarker(), "e101", "p0-1: handleQuickOptionClick must NOT clear sessionUnreadMarkerId");
    assert.ok(E.T.getSkipped(), "p0-1: handleQuickOptionClick must NOT clear skippedUnreadReturn");

    const globalReadCalls = E.apiCalls.filter((c) => c.url.includes("/api/chat/read")).filter((c) => {
      try {
        const b = JSON.parse(c.body || "{}");
        return b.advance_global === true || (!b.topic_keys && !!b.entry_id);
      } catch { return true; }
    });
    assert.equal(globalReadCalls.length, 0, "p0-1: no global /api/chat/read (advance_global) should be sent while protected");

    // Mixed-topic direct guard inside markTopicRead
    const mixedEntries = makeEntries({ topicFn: (i) => (i >= 110 ? "beta" : "alpha") });
    E.T.markTopicReadByEntryId("e115", mixedEntries, { skipRender: true, skipNetwork: true });
    assert.equal(E.T.getReadCursor(), "e100", "p0-1 mixed-topic: markTopicRead must NOT advance global readCursorId while skippedUnreadReturn active");
    assert.equal(E.T.getMarker(), "e101", "p0-1 mixed-topic: marker must remain e101");
  }

  // Path 4: P0#2 & R2 P0#1 - stale sessionUnreadMarkerId + stale DOM #unread-sep (read=e103, marker/sep=e101, firstUnread=e105)
  {
    const E = createEnv();
    E.T.setView("collie");
    E.T.setUnreadApplied(true);
    E.T.setReadCursor("e103");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e103" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();
    // Re-inject stale marker + stale DOM #unread-sep after initial render to simulate exact mid-read drift.
    E.T.setMarker("e101");
    const staleSep = E.superThread.querySelector("#unread-sep");
    if (staleSep) staleSep.dataset.firstUnread = "e101";

    await E.T.jumpToEntry("e105");
    E.advance(500);
    assert.equal(E.T.getSkipped(), null, "p0-2: jumping to real first unread e105 with stale marker e101 must NOT arm skippedUnreadReturn");

    // Re-inject stale marker + stale DOM sep right before jumping past e105.
    E.T.setMarker("e101");
    if (staleSep) staleSep.dataset.firstUnread = "e101";

    await E.T.jumpToEntry("e115");
    E.advance(500);
    assert.ok(E.T.getSkipped(), "p0-2: jumping to e115 past real first unread e105 must arm skippedUnreadReturn");
    assert.equal(E.T.getSkipped().anchorId, "e105", "p0-2: anchorId must be real first unread e105, not stale e101");
    assert.equal(E.T.getMarker(), "e105", "p0-2: stale marker must be refreshed to e105");

    // Even before re-render updates DOM #unread-sep, resolveSkippedUnreadTarget must ignore mismatched stale sep and target real e105 row.
    const retTarget = E.T.resolveSkippedUnreadTarget();
    assert.ok(retTarget && retTarget.el, "r2-p0: resolveSkippedUnreadTarget must find real unread row");
    assert.equal(retTarget.targetId, "e105", "r2-p0: resolveSkippedUnreadTarget must target e105");
    assert.equal(retTarget.el.dataset?.id, "e105", "r2-p0: must NOT snap back to stale #unread-sep at e101");
  }

  // Path 5: P0#3 & R2 P1#2 - short 1-screen chat, unread head visible, second jump to unread head, and clientHeight===0 guard
  {
    // 5a: Short 1-screen conversation (maxTop <= 0)
    const EShort = createEnv({ viewH: 844, rowH: 80 });
    EShort.T.setView("collie");
    EShort.T.setUnreadApplied(true);
    EShort.T.setReadCursor("e100");
    EShort.T.setMarker("e101");
    EShort.T.applyLiveSuper({ entries: makeEntries({ start: 100, end: 105 }), last_read_entry_id: "e100" }, { skipAnchor: true });
    EShort.T.renderSuper({ noEnterAnim: true });
    EShort.flushRAF();

    await EShort.T.jumpToEntry("e105");
    EShort.advance(500);
    assert.equal(EShort.T.getSkipped(), null, "p0-3a: short 1-screen chat (maxTop<=0) must NOT keep skippedUnreadReturn");
    assert.notEqual(EShort.superJump.dataset.stage, "unread-return", "p0-3a: must NOT show unread-return pill");

    // 5b: Taller viewport (844px) jumping to e103 while e101 is still visible at scrollTop=0
    const ETall = createEnv({ viewH: 844, rowH: 120 });
    ETall.T.setView("collie");
    ETall.T.setUnreadApplied(true);
    ETall.T.setReadCursor("e100");
    ETall.T.setMarker("e101");
    ETall.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    ETall.T.renderSuper({ noEnterAnim: true });
    ETall.flushRAF();

    await ETall.T.jumpToEntry("e103");
    ETall.advance(500);
    assert.equal(ETall.T.getSkipped(), null, "p0-3b: jumping to e103 with e101 visible in viewport must NOT keep skippedUnreadReturn");
    assert.notEqual(ETall.superJump.dataset.stage, "unread-return", "p0-3b: must NOT show unread-return pill");

    // 5c: Protected state second jump back to unread head e101 releases skippedUnreadReturn
    const ERet = createEnv();
    ERet.T.setView("collie");
    ERet.T.setUnreadApplied(true);
    ERet.T.setReadCursor("e100");
    ERet.T.setMarker("e101");
    ERet.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    ERet.T.renderSuper({ noEnterAnim: true });
    ERet.flushRAF();

    await ERet.T.jumpToEntry("e115");
    ERet.advance(500);
    assert.ok(ERet.T.getSkipped(), "r2-p1-2a: first jump to e115 arms skippedUnreadReturn");
    await ERet.T.jumpToEntry("e101");
    ERet.advance(500);
    assert.equal(ERet.T.getSkipped(), null, "r2-p1-2a: second jump back to unread head e101 must release skippedUnreadReturn");
    assert.notEqual(ERet.superJump.dataset.stage, "unread-return", "r2-p1-2a: unread-return pill must be cleared");

    // 5d: Unlaid-out container (clientHeight === 0) must NOT wrongly clear skippedUnreadReturn
    const EZero = createEnv();
    EZero.T.setView("collie");
    EZero.T.setUnreadApplied(true);
    EZero.T.setReadCursor("e100");
    EZero.T.setMarker("e101");
    EZero.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    EZero.T.renderSuper({ noEnterAnim: true });
    EZero.flushRAF();
    EZero.scroller.clientHeight = 0;

    await EZero.T.jumpToEntry("e115");
    EZero.advance(500);
    assert.ok(EZero.T.getSkipped(), "r2-p1-2b: clientHeight===0 must NOT wrongly clear skippedUnreadReturn");
  }

  // Path 6: P1#4 - cold-start jump sets unreadAnchorApplied=true so next renderSuper does not pull back to e101
  {
    const E = createEnv();
    E.T.setView("collie");
    E.T.setReadCursor("e100");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();
    // Explicitly simulate cold-start precondition right before jumping from Today view.
    E.T.setUnreadApplied(false);

    await E.T.jumpToEntry("e112");
    E.advance(500);
    assert.equal(E.T.getUnreadApplied(), true, "p1-4: jumpToEntry must set unreadAnchorApplied=true");
    assert.ok(E.T.getSkipped(), "p1-4: skippedUnreadReturn must remain armed");
    const landedTop = E.scroller.scrollTop;
    assert.ok(landedTop > 400, "p1-4: should have scrolled down to e112");

    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();
    assert.ok(Math.abs(E.scroller.scrollTop - landedTop) <= 80, "p1-4: subsequent renderSuper must NOT yank scrollTop back to e101");
  }

  // Path 7: Normal browsing / jump to first unread does not arm skippedUnreadReturn; inline pick keeps skipWatermarkAdvance
  {
    const E = createEnv();
    E.T.setView("collie");
    E.T.setUnreadApplied(true);
    E.T.setReadCursor("e100");
    E.T.setMarker("e101");
    E.T.applyLiveSuper({ entries: makeEntries(), last_read_entry_id: "e100" }, { skipAnchor: true });
    E.T.renderSuper({ noEnterAnim: true });
    E.flushRAF();

    await E.T.jumpToEntry("e101");
    E.advance(500);
    assert.equal(E.T.getSkipped(), null, "path3: jumping to first unread e101 must NOT arm skippedUnreadReturn");

    // Scrolling past e101 advances readCursorId normally
    E.T.noteActive();
    E.scroller.scrollTop = 600;
    E.T.maybeAdvanceReadByScroll();
    assert.notEqual(E.T.getReadCursor(), "e100", "path3: normal scroll without protection advances readCursorId");

    // Verify today inline pick retains skipWatermarkAdvance: true
    const todaySrc = fs.readFileSync(path.join(process.cwd(), "js", "17b-today-view.js"), "utf8");
    const pickIdx = todaySrc.indexOf("async function handleTodayNeedInlinePick");
    assert.ok(pickIdx >= 0, "path3: handleTodayNeedInlinePick must exist");
    const pickBody = todaySrc.slice(pickIdx, pickIdx + 1600);
    assert.ok(pickBody.includes("skipWatermarkAdvance: true"), "path3: handleTodayNeedInlinePick must keep skipWatermarkAdvance: true");
  }

  console.log("ALL_TODAY_UNREAD_ANCHOR_TESTS_OK");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScriptOutput(t, ".", script, appJSPath)
	if err != nil {
		t.Fatalf("node script failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ALL_TODAY_UNREAD_ANCHOR_TESTS_OK") {
		t.Fatalf("missing test completion sentinel in output:\n%s", out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
