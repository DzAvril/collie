package web

import (
	"bytes"
	"compress/gzip"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPerfTop31226TopbarClampSelectionCacheTodayFastExitAndDrawerFocus covers
// all three 2026-12-26 top frontend visual/60fps fixes across web/ and docs/demo/:
//  1. Desktop .topic-crumb right-side Notebook shift applies symmetric left-edge
//     safety clamping on --tc-s and elastic max-width so #topic-crumb never
//     overlaps #collie-head-btn on 1920 / 1440 / 1280px viewports.
//  2. hasActiveFeedSelection uses a lightweight selectionchange cache (with
//     boundary validation & zero sel.toString() on idle/input/outside selections),
//     and exitTodayView skips synchronous full renderSuper() when main chat has
//     no incremental changes while falling back cleanly when state or width changed.
//  3. Mobile bottom-sheet close defers restoreFocus until settleClose completes
//     (plus one clean animation frame) and cancels stale focus on rapid reopen or
//     when focus already moved to another interactive control in .main.
func TestPerfTop31226TopbarClampSelectionCacheTodayFastExitAndDrawerFocus(t *testing.T) {
	t.Parallel()

	// 1. First-screen 5-file gzip budget <= 960.00 KiB (Best + Default/wire).
	gzLen := func(b []byte, level int) int {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, level)
		if err != nil {
			t.Fatalf("NewWriterLevel(%d): %v", level, err)
		}
		_, _ = zw.Write(b)
		_ = zw.Close()
		return buf.Len()
	}
	first5 := []string{"index.html", "app.css", "app.js", "icon.svg", "manifest.webmanifest"}
	var totalBest, totalDef int
	for _, name := range first5 {
		b, err := FS.ReadFile(name)
		if err != nil {
			t.Fatalf("FS.ReadFile(%s): %v", name, err)
		}
		totalBest += gzLen(b, gzip.BestCompression)
		totalDef += gzLen(b, gzip.DefaultCompression)
	}
	t.Logf("first-5 gzip: gzBest=%.2f KiB | gzDef=%.2f KiB (limit 960.00 KiB)",
		float64(totalBest)/1024, float64(totalDef)/1024)
	if totalBest > 960*1024 || totalDef > 960*1024 {
		t.Fatalf("first-5 gzip exceeded 960 KiB: gzBest=%.2f gzDef=%.2f", float64(totalBest)/1024, float64(totalDef)/1024)
	}

	// 2. CSS contract + mathematical left-edge clearance check across 1920/1440/1280 + narrow container.
	cssStr := string(AppCSS())
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	for _, pair := range []struct {
		label string
		src   string
	}{
		{"web/app.css", cssStr},
		{"docs/demo/app.css", string(demoCSSBytes)},
	} {
		for _, want := range []string{
			"#v-collie.has-notes:not(.notes-left) .topic-crumb {",
			"--tc-s: max(var(--notes-shift), min(0px, calc(var(--tc-l) + 80px - 50cqi)));",
			"max-width: min(100%, var(--col), max(160px, calc(100cqi + 2 * var(--tc-s) - 2 * var(--tc-l))));",
			".app #v-collie.has-notes.notes-left .topic-crumb {",
		} {
			if !strings.Contains(pair.src, want) {
				t.Fatalf("%s missing topbar safety rule %q", pair.label, want)
			}
		}
	}

	const tcL = 224.0
	const headBtnRightInTop = 178.0 // typical #collie-head-btn right edge inside .collie-top
	const wideTabContent = 614.0
	for _, tc := range []struct {
		name  string
		vw    float64
		sideW float64
		cqi   float64
	}{
		{"1920-expanded", 1920, 300, 1620},
		{"1440-expanded", 1440, 300, 1140},
		{"1440-collapsed", 1440, 54, 1386},
		{"1280-expanded", 1280, 300, 980},
		{"1280-collapsed", 1280, 54, 1226},
		{"narrow-container-700", 1280, 300, 700},
	} {
		col := math.Max(780, math.Min(880, 480+0.208333*tc.vw))
		notesFree := ((tc.vw - tc.sideW) - col) / 2
		notesShiftAbs := math.Min(140, math.Max(0, notesFree-20))
		notesShift := -math.Round(notesShiftAbs)
		tcS := math.Max(notesShift, math.Min(0, tcL+80-0.5*tc.cqi))
		maxW := math.Min(tc.cqi, math.Min(col, math.Max(160, tc.cqi+2*tcS-2*tcL)))
		actualW := math.Min(wideTabContent, maxW)
		leftEdge := 0.5*tc.cqi + tcS - 0.5*actualW
		if leftEdge < tcL-0.5 {
			t.Fatalf("%s: leftEdge=%.1f crossed --tc-l=%.1f (tcS=%.1f maxW=%.1f)", tc.name, leftEdge, tcL, tcS, maxW)
		}
		if leftEdge-headBtnRightInTop <= 0 {
			t.Fatalf("%s: overlapped #collie-head-btn (gap=%.1f)", tc.name, leftEdge-headBtnRightInTop)
		}
	}

	// 3. Runtime Node VM verification for Fixes 2 & 3 on both web/app.js and docs/demo/app.js.
	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write temp app.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "app.js")
	i18nPath := filepath.Join("..", "web", "i18n.js")
	cachePath := filepath.Join("..", "web", "cache.js")

	script := `
const fs = require("fs");
const vm = require("vm");
const assert = require("assert");

const i18nSrc = fs.readFileSync(process.argv[1], "utf8");
const cacheSrc = fs.readFileSync(process.argv[2], "utf8");
const webAppSrc = fs.readFileSync(process.argv[3], "utf8");
const demoAppSrc = fs.readFileSync(process.argv[4], "utf8");

function bootEnv(label, appSrc, opts = {}) {
  let vpW = opts.width || 1440;
  const vpH = opts.height || 900;
  let fakeNow = 10000;
  let timerSeq = 1;
  let rafSeq = 1;
  const timers = new Map();
  let rafQueue = [];
  const docListeners = new Map();
  const winListeners = new Map();
  const byId = new Map();

  function makeClassList(el) {
    const s = new Set();
    return {
      add(...cs) { for (const c of cs) if (c) s.add(c); },
      remove(...cs) { for (const c of cs) s.delete(c); },
      toggle(c, f) { if (f === undefined) { if (s.has(c)) { s.delete(c); return false; } s.add(c); return true; } if (f) s.add(c); else s.delete(c); return !!f; },
      contains(c) { return s.has(c); },
      _toString() { return [...s].join(" "); },
      _setFromString(v) { s.clear(); for (const c of String(v || "").split(/\s+/).filter(Boolean)) s.add(c); },
    };
  }

  function makeEl(id = "", tag = "DIV") {
    const attrs = new Map();
    const listeners = new Map();
    const el = {
      id,
      tagName: tag.toUpperCase(),
      nodeType: 1,
      hidden: false,
      inert: false,
      isConnected: true,
      dataset: {},
      style: {
        setProperty(k, v) { this[k] = String(v); },
        removeProperty(k) { delete this[k]; },
      },
      children: [],
      parentElement: null,
      parentNode: null,
      scrollTop: 0,
      scrollHeight: 2400,
      clientHeight: vpH,
      clientWidth: vpW,
      offsetWidth: 100,
      offsetHeight: 40,
      value: "",
      _html: "",
      _text: "",
      _focusCalls: [],
      get firstElementChild() { return this.children[0] || null; },
      get firstChild() { return this.children[0] || null; },
      get textContent() { return this._text; },
      set textContent(v) { this._text = String(v ?? ""); },
      get innerHTML() { return this._html; },
      set innerHTML(v) { this._html = String(v ?? ""); },
      setAttribute(k, v) { attrs.set(String(k), String(v)); },
      getAttribute(k) { return attrs.has(String(k)) ? attrs.get(String(k)) : null; },
      removeAttribute(k) { attrs.delete(String(k)); },
      hasAttribute(k) { return attrs.has(String(k)); },
      appendChild(c) {
        if (!c) return c;
        if (c.parentElement && c.parentElement !== this) {
          const i = c.parentElement.children.indexOf(c);
          if (i >= 0) c.parentElement.children.splice(i, 1);
        }
        c.parentElement = this;
        c.parentNode = this;
        if (!this.children.includes(c)) this.children.push(c);
        return c;
      },
      insertBefore(c, ref) {
        if (!c) return c;
        if (c.parentElement && c.parentElement !== this) {
          const oi = c.parentElement.children.indexOf(c);
          if (oi >= 0) c.parentElement.children.splice(oi, 1);
        }
        const cur = this.children.indexOf(c);
        if (cur >= 0) this.children.splice(cur, 1);
        c.parentElement = this;
        c.parentNode = this;
        const idx = ref ? this.children.indexOf(ref) : -1;
        if (idx >= 0) this.children.splice(idx, 0, c);
        else this.children.push(c);
        return c;
      },
      append(...cs) { for (const c of cs) if (c && typeof c === "object") this.appendChild(c); },
      prepend(...cs) { for (const c of cs.reverse()) if (c && typeof c === "object") this.insertBefore(c, this.children[0] || null); },
      replaceChildren(...cs) { this.children = []; this.append(...cs); },
      after() {},
      before() {},
      removeChild(c) { const i = this.children.indexOf(c); if (i >= 0) this.children.splice(i, 1); if (c) { c.parentElement = null; c.parentNode = null; } return c; },
      remove() { if (this.parentElement) this.parentElement.removeChild(this); },
      contains(n) {
        let cur = n;
        while (cur) {
          if (cur === this) return true;
          cur = cur.parentElement || cur.parentNode;
        }
        return false;
      },
      closest(sel) {
        let cur = this;
        while (cur) {
          if (sel.startsWith("#") && cur.id === sel.slice(1)) return cur;
          if (sel.startsWith(".") && cur.classList?.contains?.(sel.slice(1))) return cur;
          cur = cur.parentElement;
        }
        return null;
      },
      querySelector(sel) {
        if (/^#[a-zA-Z0-9_-]+$/.test(sel)) {
          if (sel === "#unread-sep" || sel === "#update-bar") return byId.get(sel.slice(1)) || null;
          return getOrCreate(sel);
        }
        for (const ch of this.children) {
          if (sel.startsWith(".") && ch.classList?.contains?.(sel.slice(1))) return ch;
          const hit = ch.querySelector?.(sel);
          if (hit) return hit;
        }
        if (this === superThread || sel.includes("reply-inline") || sel.includes("data-id=") || sel.includes("unread-sep")) return null;
        if (!this._qStubs) this._qStubs = new Map();
        if (!this._qStubs.has(sel)) {
          const stub = makeEl("", sel.includes("input") ? "INPUT" : "DIV");
          this._qStubs.set(sel, stub);
        }
        return this._qStubs.get(sel);
      },
      querySelectorAll() { return []; },
      getBoundingClientRect() { return { top: 0, bottom: this.clientHeight || 40, left: 0, right: this.clientWidth || 100, width: this.clientWidth || 100, height: this.clientHeight || 40 }; },
      addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
      removeEventListener(t, fn) { const a = listeners.get(t); if (!a) return; const i = a.indexOf(fn); if (i >= 0) a.splice(i, 1); },
      dispatchEvent(ev) {
        const e = { target: this, preventDefault() {}, stopPropagation() {}, ...ev };
        for (const fn of (listeners.get(e.type) || []).slice()) fn(e);
        return true;
      },
      focus(o) { this._focusCalls.push(o || {}); doc.activeElement = this; },
      blur() { if (doc.activeElement === this) doc.activeElement = body; },
    };
    el.classList = makeClassList(el);
    Object.defineProperty(el, "className", { get() { return this.classList._toString(); }, set(v) { this.classList._setFromString(v); } });
    if (id) byId.set(id, el);
    return el;
  }

  const root = makeEl("", "HTML");
  const body = makeEl("", "BODY");
  body.classList.add("show-main");
  const appEl = makeEl("app", "DIV"); appEl.className = "app";
  const sideEl = makeEl("", "ASIDE"); sideEl.className = "side";
  const sideFull = makeEl("side-full", "DIV"); sideFull.className = "side-full";
  const mobHandle = makeEl("mob-sheet-handle", "BUTTON"); mobHandle.hidden = true;
  const mobSheetHead = makeEl("mob-sheet-head-btn", "BUTTON"); mobSheetHead.hidden = true;
  const mobClose = makeEl("mob-drawer-close", "BUTTON"); mobClose.hidden = true;
  sideFull.append(mobHandle, mobSheetHead, mobClose);
  sideEl.append(sideFull);
  const scrimEl = makeEl("mob-drawer-scrim", "DIV");
  const mainEl = makeEl("", "MAIN"); mainEl.className = "main";
  const vCollie = makeEl("v-collie", "SECTION");
  const viewerEl = makeEl("", "DIV"); viewerEl.className = "viewer chatbg";
  viewerEl.clientWidth = vpW;
  viewerEl.clientHeight = vpH;
  const superThread = makeEl("super-thread", "DIV");
  const superWorking = makeEl("super-working", "DIV"); superWorking.hidden = true;
  const todayPane = makeEl("today-pane", "DIV"); todayPane.hidden = true;
  const superJump = makeEl("super-jump", "BUTTON"); superJump.hidden = true;
  const superInput = makeEl("super-input", "TEXTAREA");
  const mobDrawerBtn = makeEl("mob-drawer-btn", "BUTTON");
  const fileView = makeEl("file-view", "ASIDE"); fileView.hidden = true;
  const notesPane = makeEl("notes-pane", "ASIDE"); notesPane.className = "notepane is-hidden";
  viewerEl.append(superThread, superWorking, todayPane);
  vCollie.append(viewerEl, superJump, superInput, mobDrawerBtn);
  mainEl.append(vCollie);
  appEl.append(sideEl, scrimEl, mainEl, fileView, notesPane);
  body.append(appEl);

  const selStubs = new Map();
  const getOrCreate = (sel) => {
    if (sel === ".side") return sideEl;
    if (sel === ".main") return mainEl;
    if (sel === ".side .side-full") return sideFull;
    if (sel === "#v-collie .viewer" || sel === "#v-collie > .viewer") return viewerEl;
    if (/^#[a-zA-Z0-9_-]+$/.test(sel)) {
      const id = sel.slice(1);
      if (byId.has(id)) return byId.get(id);
      const tag = id.includes("input") ? "TEXTAREA" : id.includes("btn") ? "BUTTON" : "DIV";
      const el = makeEl(id, tag);
      body.appendChild(el);
      return el;
    }
    const found = appEl.querySelector(sel);
    if (found) return found;
    if (!selStubs.has(sel)) selStubs.set(sel, makeEl("", sel.includes("input") ? "INPUT" : "DIV"));
    return selStubs.get(sel);
  };

  const doc = {
    documentElement: root,
    body,
    head: makeEl("head", "HEAD"),
    activeElement: body,
    hidden: false,
    visibilityState: "visible",
    onselectionchange: null, // native selectionchange support signal (real browsers)
    hasFocus: () => true,
    getElementById: (id) => byId.get(id) || null,
    querySelector: (sel) => getOrCreate(sel),
    querySelectorAll: () => [],
    createElement: (tag) => makeEl("", tag),
    createTextNode: (t) => ({ nodeType: 3, textContent: String(t ?? ""), isConnected: true, parentElement: null, parentNode: null }),
    createDocumentFragment: () => makeEl("", "DIV"),
    addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
    removeEventListener(t, fn) { const a = docListeners.get(t); if (!a) return; const i = a.indexOf(fn); if (i >= 0) a.splice(i, 1); },
    dispatchEvent(ev) {
      const e = { target: body, preventDefault() {}, stopPropagation() {}, ...ev };
      for (const fn of (docListeners.get(e.type) || []).slice()) fn(e);
      return true;
    },
  };

  let getSelectionCalls = 0;
  let toStringCalls = 0;
  let currentSel = { isCollapsed: true, rangeCount: 0, anchorNode: null, focusNode: null, toString() { toStringCalls++; return ""; } };
  const setSel = (node, text) => {
    if (!node || !text) {
      currentSel = { isCollapsed: true, rangeCount: 0, anchorNode: null, focusNode: null, toString() { toStringCalls++; return ""; } };
    } else {
      currentSel = {
        isCollapsed: false,
        rangeCount: 1,
        anchorNode: node,
        focusNode: node,
        getRangeAt: () => ({ startContainer: node, endContainer: node, commonAncestorContainer: node }),
        toString() { toStringCalls++; return text; },
      };
    }
  };

  const ls = new Map([["collie.lang", JSON.stringify("zh")]]);
  const sandbox = {
    console, Math, Date, JSON, Map, Set, Array, Object, String, Number, Boolean, RegExp, Error, Promise, URL, URLSearchParams,
    parseInt, parseFloat, isNaN, isFinite, encodeURIComponent, decodeURIComponent,
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    AbortController: class { constructor() { this.signal = { aborted: false, addEventListener() {} }; } abort() {} },
    HTMLElement: class {},
    HTMLDialogElement: { prototype: {} },
    Element: class {},
    Node: { ELEMENT_NODE: 1, TEXT_NODE: 3 },
    document: doc,
    localStorage: { getItem: (k) => ls.has(k) ? ls.get(k) : null, setItem: (k, v) => ls.set(k, String(v)), removeItem: (k) => ls.delete(k) },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    navigator: { userAgent: "Mozilla/5.0 Chrome/131.0", maxTouchPoints: vpW <= 760 ? 5 : 0, clipboard: { writeText: async () => {} } },
    location: { hash: "#/collie", pathname: "/", search: "", origin: "http://localhost", href: "http://localhost/#/collie" },
    history: { state: { collieIdx: 0 }, replaceState() {}, pushState() {} },
    get innerWidth() { return vpW; },
    get innerHeight() { return vpH; },
    devicePixelRatio: 2,
    CSS: { escape: (s) => String(s), supports: () => false },
    getComputedStyle: () => ({ display: "block", getPropertyValue: () => "" }),
    matchMedia: (q) => ({
      matches: q.includes("max-width: 760px") ? vpW <= 760
        : q.includes("prefers-reduced-motion: reduce") ? false
        : q.includes("hover: hover") ? vpW > 760
        : false,
      addEventListener() {},
      removeEventListener() {},
    }),
    performance: { now: () => fakeNow },
    getSelection: () => { getSelectionCalls++; return currentSel; },
    requestAnimationFrame: (fn) => { const id = rafSeq++; rafQueue.push({ id, fn }); return id; },
    cancelAnimationFrame: (id) => { rafQueue = rafQueue.filter((x) => x.id !== id); },
    setTimeout: (fn, ms = 0) => { const id = timerSeq++; timers.set(id, { id, fn, at: fakeNow + Math.max(0, Number(ms) || 0) }); return id; },
    clearTimeout: (id) => { timers.delete(id); },
    setInterval: () => 1,
    clearInterval: () => {},
    ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} takeRecords() { return []; } },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    EventSource: class { constructor() { this.readyState = 1; } addEventListener() {} close() {} },
    addEventListener(t, fn) { if (!winListeners.has(t)) winListeners.set(t, []); winListeners.get(t).push(fn); },
    removeEventListener() {},
    dispatchEvent(ev) { for (const fn of (winListeners.get(ev.type) || []).slice()) fn(ev); },
    fetch: async () => ({ ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ ok: true, date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [] }), text: async () => "{}" }),
  };
  sandbox.window = sandbox;
  sandbox.globalThis = sandbox;
  sandbox.self = sandbox;

  const ctx = vm.createContext(sandbox);
  vm.runInContext(i18nSrc, ctx, { filename: "i18n.js" });
  vm.runInContext(cacheSrc, ctx, { filename: "cache.js" });
  const marker = "  boot();\n})();";
  const hook = [
    "  globalThis.__T = {",
    "    hasActiveFeedSelection, getCollieScrollLock, enterTodayView, exitTodayView, setMobileDrawerOpen, ScrollController,",
    "    setReadyMain: (entries) => {",
    "      view = 'collie'; booted = true; cachePreAuth = false; unreadAnchorApplied = true; unreadSepDirty = false;",
    "      sup.entries = entries; superBodyKey = 'ready-main-key'; lastSuperFastSig = 'fast-sig-1';",
    "      if (!superThread.firstElementChild) { const row = document.createElement('div'); row.className = 'msg say'; row.dataset.id = entries[0]?.id || 'e1'; superThread.appendChild(row); }",
    "    },",
    "    hookRenderSuper: (fn) => { const orig = renderSuper; renderSuper = (...a) => { fn(...a); return orig(...a); }; return () => { renderSuper = orig; }; },",
    "    mutateEntries: (entries) => { sup.entries = entries; },",
    "    getMobDrawerOpen: () => mobDrawerOpen,",
    "  };",
    "})();",
  ].join("\n");
  assert.ok(appSrc.includes(marker), label + ": missing boot() marker");
  const preHook = appSrc.replace(marker, "  const superThread = $('#super-thread');\n" + hook);
  vm.runInContext(preHook, ctx, { filename: "app.js" });

  const flushRAF = () => {
    const batch = rafQueue; rafQueue = [];
    for (const x of batch) x.fn(fakeNow);
    return batch.length;
  };
  const advanceTimers = (ms) => {
    fakeNow += ms;
    for (const [id, item] of [...timers.entries()]) {
      if (item.at <= fakeNow) { timers.delete(id); item.fn(); }
    }
  };

  return {
    T: ctx.__T,
    doc, body, appEl, sideEl, mainEl, vCollie, viewerEl, superThread, todayPane, superInput, mobDrawerBtn, mobClose,
    setSel,
    flushRAF,
    advanceTimers,
    resetSelCounters: () => { getSelectionCalls = 0; toStringCalls = 0; },
    selCounters: () => ({ getSelectionCalls, toStringCalls }),
    setViewportWidth: (w) => { vpW = w; viewerEl.clientWidth = w; },
  };
}

function runSuite(label, appSrc) {
  // ── Part A: selectionchange-cached hasActiveFeedSelection ──
  {
    const E = bootEnv(label, appSrc, { width: 1440, height: 900 });
    const msgEl = E.doc.createElement("div");
    msgEl.className = "msg say";
    const textNode = E.doc.createTextNode("Hello Collie feed selection");
    msgEl.appendChild(textNode);
    E.superThread.appendChild(msgEl);

    // 1. Idle calls hit cache with 0 getSelection() / 0 toString()
    E.resetSelCounters();
    for (let i = 0; i < 20; i++) {
      assert.equal(E.T.hasActiveFeedSelection(), false, label + ": idle hasActiveFeedSelection is false");
    }
    assert.deepEqual(E.selCounters(), { getSelectionCalls: 0, toStringCalls: 0 }, label + ": idle checks must never call getSelection/toString");

    // 2. Typing in textarea while idle skips selectionchange with 0 getSelection()
    E.superInput.focus();
    E.doc.dispatchEvent({ type: "selectionchange" });
    assert.deepEqual(E.selCounters(), { getSelectionCalls: 0, toStringCalls: 0 }, label + ": textarea selectionchange with no active feed selection skips getSelection");
    E.superInput.blur();

    // 3. Selection outside #super-thread (in #today-pane) skips toString() and keeps lock false
    const outsideNode = E.doc.createTextNode("Today text");
    E.todayPane.appendChild(outsideNode);
    E.setSel(outsideNode, "Today text");
    E.doc.dispatchEvent({ type: "selectionchange" });
    assert.equal(E.T.hasActiveFeedSelection(), false, label + ": selection outside #super-thread is ignored");
    assert.equal(E.selCounters().toStringCalls, 0, label + ": outside selection must never call sel.toString()");

    // 4. Selection inside #super-thread activates cache + scroll lock; subsequent checks do 0 extra toString()
    E.resetSelCounters();
    E.setSel(textNode, "Collie feed");
    E.doc.dispatchEvent({ type: "selectionchange" });
    assert.equal(E.selCounters().toStringCalls, 1, label + ": selectionchange inside #super-thread reads toString once");
    E.resetSelCounters();
    for (let i = 0; i < 10; i++) {
      assert.equal(E.T.hasActiveFeedSelection(), true, label + ": cached active feed selection returns true");
      assert.equal(E.T.getCollieScrollLock()?.reason, "selection", label + ": scroll lock reports selection");
    }
    assert.deepEqual(E.selCounters(), { getSelectionCalls: 0, toStringCalls: 0 }, label + ": repeated lock checks use cache without touching getSelection/toString");

    // 5. Detached selected node clears cache automatically without needing selectionchange
    textNode.isConnected = false;
    assert.equal(E.T.hasActiveFeedSelection(), false, label + ": detached node invalidates feed selection cache");

    // 6. Re-select, then collapse via selectionchange -> clears cleanly
    textNode.isConnected = true;
    E.setSel(textNode, "Collie feed");
    E.doc.dispatchEvent({ type: "selectionchange" });
    assert.equal(E.T.hasActiveFeedSelection(), true);
    E.setSel(null, "");
    E.doc.dispatchEvent({ type: "selectionchange" });
    assert.equal(E.T.hasActiveFeedSelection(), false, label + ": collapsed selectionchange clears cache");
  }

  // ── Part B: exitTodayView unchanged fast-path vs dirty fallback ──
  {
    const E = bootEnv(label, appSrc, { width: 1440, height: 900 });
    const baseEntries = [
      { id: "e1", role: "user", text: "Hi", at: "2026-12-26T10:00:00Z" },
      { id: "e2", role: "collie", text: "Hello", at: "2026-12-26T10:00:05Z" },
    ];
    E.T.setReadyMain(baseEntries);
    E.viewerEl.scrollTop = 920;

    const calls = [];
    const unhook = E.T.hookRenderSuper((o) => calls.push(o));

    // Unchanged Main -> Today -> Main skips synchronous renderSuper() & restores saved scrollTop
    E.T.enterTodayView("");
    assert.equal(E.vCollie.classList.contains("is-today-view"), true);
    assert.equal(E.viewerEl.scrollTop, 0, label + ": enterTodayView resets scrollTop to 0 for Today");
    E.T.exitTodayView();
    assert.equal(calls.length, 0, label + ": unchanged exitTodayView must skip synchronous renderSuper()");
    assert.equal(E.vCollie.classList.contains("is-today-view"), false);
    assert.equal(E.todayPane.hidden, true);
    assert.equal(E.viewerEl.scrollTop, 920, label + ": unchanged exitTodayView restores exact saved scrollTop");

    // Dirty Main (new entry arrived while in Today) falls back to non-force deferMenu renderSuper()
    E.T.enterTodayView("");
    E.T.mutateEntries([...baseEntries, { id: "e3", role: "collie", text: "New arrival", at: "2026-12-26T10:01:00Z" }]);
    E.T.exitTodayView();
    assert.equal(calls.length, 1, label + ": dirty exitTodayView must call renderSuper() once");
    assert.ok(!calls[0]?.force, label + ": dirty exitTodayView must not pass force: true");
    assert.equal(calls[0]?.deferMenu, true, label + ": interactive dirty exitTodayView passes deferMenu: true");

    // Width changed while in Today also falls back cleanly to renderSuper()
    calls.length = 0;
    E.T.enterTodayView("");
    E.setViewportWidth(1280);
    E.T.exitTodayView();
    assert.equal(calls.length, 1, label + ": width change during Today must trigger renderSuper() fallback");
    unhook();
  }

  // ── Part C: Mobile bottom-sheet deferred restoreFocus & rapid reopen race guard ──
  {
    const E = bootEnv(label, appSrc, { width: 390, height: 844 });
    E.T.setReadyMain([{ id: "e1", role: "collie", text: "Hi", at: "2026-12-26T10:00:00Z" }]);
    E.mobDrawerBtn.hidden = false;

    // 1. Open -> animated close: inert clears immediately, focus NOT called synchronously
    E.T.setMobileDrawerOpen(true);
    assert.equal(E.T.getMobDrawerOpen(), true);
    assert.equal(E.mainEl.inert, true);
    E.mobClose.focus();
    E.mobDrawerBtn._focusCalls.length = 0;

    E.T.setMobileDrawerOpen(false, { restoreFocus: true });
    assert.equal(E.T.getMobDrawerOpen(), false);
    assert.equal(E.mainEl.inert, false, label + ": .main inert clears immediately on close");
    assert.equal(E.mobDrawerBtn._focusCalls.length, 0, label + ": restoreFocus must NOT run synchronously in close frame");

    // transitionend settles close, then 1 clean rAF restores focus
    E.sideEl.dispatchEvent({ type: "transitionend", target: E.sideEl, propertyName: "transform" });
    assert.equal(E.mobDrawerBtn._focusCalls.length, 0, label + ": restoreFocus waits 1 clean rAF after settleClose");
    E.flushRAF();
    assert.equal(E.mobDrawerBtn._focusCalls.length, 1, label + ": restoreFocus runs cleanly after settleClose + rAF");
    assert.equal(E.mobDrawerBtn._focusCalls[0].preventScroll, true);

    // 2. Rapid open -> close -> reopen BEFORE settleClose cancels deferred focus completely
    E.mobDrawerBtn._focusCalls.length = 0;
    E.T.setMobileDrawerOpen(true);
    E.T.setMobileDrawerOpen(false, { restoreFocus: true });
    E.T.setMobileDrawerOpen(true); // rapid reopen mid-animation
    E.sideEl.dispatchEvent({ type: "transitionend", target: E.sideEl, propertyName: "transform" });
    E.advanceTimers(400);
    E.flushRAF();
    assert.equal(E.T.getMobDrawerOpen(), true, label + ": rapid reopen keeps drawer open");
    assert.equal(E.mainEl.inert, true);
    assert.equal(E.mobDrawerBtn._focusCalls.length, 0, label + ": rapid reopen cancels pending restoreFocus");

    // 3. Close -> user focuses #super-input during close animation -> settleClose does NOT steal focus
    E.T.setMobileDrawerOpen(false, { restoreFocus: true });
    E.superInput.focus();
    E.sideEl.dispatchEvent({ type: "transitionend", target: E.sideEl, propertyName: "transform" });
    E.flushRAF();
    assert.equal(E.doc.activeElement, E.superInput, label + ": settleClose respects focus moved to #super-input");
    assert.equal(E.mobDrawerBtn._focusCalls.length, 0, label + ": settleClose must not steal focus from #super-input");

    // 4. Immediate close still restores focus directly
    E.T.setMobileDrawerOpen(true);
    E.mobClose.focus();
    E.T.setMobileDrawerOpen(false, { immediate: true, restoreFocus: true });
    assert.equal(E.mobDrawerBtn._focusCalls.length, 1, label + ": immediate close restores focus synchronously");
  }
}

runSuite("web/app.js", webAppSrc);
runSuite("docs/demo/app.js", demoAppSrc);
console.log("ALL_PERF_TOP3_1226_TESTS_OK");
`

	out, err := runNodeScript(t, "", script, i18nPath, cachePath, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("perf top3 1226 runtime test failed: %v\noutput:\n%s", err, string(out))
	}
	t.Log(string(out))
}
