package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMobileNavViewTransitions(t *testing.T) {
	t.Parallel()

	// 1) Static HTML & CSS contracts across web/ and docs/demo/.
	rawHTML, err := rawFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read web/index.html: %v", err)
	}
	demoHTMLBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "index.html"))
	if err != nil {
		t.Fatalf("read docs/demo/index.html: %v", err)
	}
	for _, pair := range [][2]string{{"web/index.html", string(rawHTML)}, {"docs/demo/index.html", string(demoHTMLBytes)}} {
		label, html := pair[0], pair[1]
		if !strings.Contains(html, `<span class="mob-seg-thumb" id="mob-seg-thumb" aria-hidden="true" hidden></span>`) {
			t.Fatalf("%s missing #mob-seg-thumb inside #mob-home-seg", label)
		}
	}

	webCSS := string(AppCSS())
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	for _, pair := range [][2]string{{"web/app.css", webCSS}, {"docs/demo/app.css", string(demoCSSBytes)}} {
		label, css := pair[0], pair[1]
		for _, want := range []string{
			".mob-seg-thumb {",
			"#v-collie.is-mob-home-bar .mob-seg-tabs.is-gliding .mob-seg-tab[aria-selected=\"true\"] {",
			"@keyframes mn-tab-fwd {",
			"@keyframes mn-tab-fwd-out {",
			"@keyframes mn-tab-back {",
			"@keyframes mn-tab-back-out {",
			"@keyframes mn-push {",
			"@keyframes mn-pop {",
			"@keyframes mn-day-prev {",
			"@keyframes mn-day-next {",
			"@media (prefers-reduced-motion: no-preference) {",
			":is(#v-collie > .viewer.chatbg, #super-thread, #today-pane).is-mn-tab-fwd { animation: mn-tab-fwd 210ms cubic-bezier(.22, 1, .36, 1) both; }",
			":is(#v-collie > .viewer.chatbg, #today-pane).is-mn-tab-fwd-out { animation: mn-tab-fwd-out 210ms cubic-bezier(.22, 1, .36, 1) both; }",
			":is(#v-collie > .viewer.chatbg, #super-thread, #today-pane).is-mn-tab-back { animation: mn-tab-back 210ms cubic-bezier(.22, 1, .36, 1) both; }",
			":is(#v-collie > .viewer.chatbg, #today-pane).is-mn-tab-back-out { animation: mn-tab-back-out 210ms cubic-bezier(.22, 1, .36, 1) both; }",
			"#super-thread.is-mn-push { animation: mn-push 210ms var(--ease-out-expo) backwards; }",
			":is(#super-thread, #today-pane).is-mn-pop { animation: mn-pop 200ms var(--ease-out-expo) backwards; }",
			"#td-body.is-mn-day-prev { animation: mn-day-prev 160ms var(--ease-out-expo) backwards; }",
			"#td-body.is-mn-day-next { animation: mn-day-next 160ms var(--ease-out-expo) backwards; }",
			".mob-seg-thumb { display: none; }",
		} {
			if !strings.Contains(css, want) {
				t.Fatalf("%s missing mobile nav animation CSS contract %q", label, want)
			}
		}
		// Blocker 1: gliding active-tab transparency must beat dark-theme rules in both specificity and source order,
		// and .mob-seg-tab must not transition background-color/box-shadow (which caused flash-back on glide end).
		darkTabIdx := strings.Index(css, `:root:not([data-theme="light"]) #v-collie.is-mob-home-bar :is(.mob-seg-thumb, .mob-seg-tab[aria-selected="true"])`)
		glidingIdx := strings.LastIndex(css, `#v-collie.is-mob-home-bar .mob-seg-tabs.is-gliding .mob-seg-tab[aria-selected="true"]`)
		if darkTabIdx < 0 || glidingIdx < 0 || glidingIdx <= darkTabIdx {
			t.Fatalf("%s: gliding override must appear AFTER dark-theme .mob-seg-tab[aria-selected=\"true\"] rules (dark=%d gliding=%d)", label, darkTabIdx, glidingIdx)
		}
		if strings.Contains(css, "transition: background-color 140ms ease, color 140ms ease, box-shadow 140ms ease;") {
			t.Fatalf("%s: .mob-seg-tab must not animate background-color/box-shadow (causes glide-end flash-back)", label)
		}
		if !strings.Contains(css, "transition: color 140ms ease;") {
			t.Fatalf("%s: .mob-seg-tab should keep smooth color transition", label)
		}
	}

	// Verify rebase invariant: exitTodayView settles Today list animations BEFORE capturing scrollTop.
	todayJSBytes, err := rawFS.ReadFile("js/17b-today-view.js")
	if err != nil {
		t.Fatalf("read web/js/17b-today-view.js: %v", err)
	}
	todayJS := string(todayJSBytes)
	exitIdx := strings.Index(todayJS, "function exitTodayView(opts = {})")
	if exitIdx < 0 {
		t.Fatalf("missing exitTodayView in web/js/17b-today-view.js")
	}
	exitBody := todayJS[exitIdx:]
	cancelIdx := strings.Index(exitBody, "cancelAllTodayListAnims(true);")
	captureIdx := strings.Index(exitBody, "_todaySavedScrollPos = {")
	if cancelIdx < 0 || captureIdx < 0 || cancelIdx >= captureIdx {
		t.Fatalf("exitTodayView must call cancelAllTodayListAnims(true) before capturing _todaySavedScrollPos (cancel=%d capture=%d)", cancelIdx, captureIdx)
	}

	// 2) Runtime VM behavioral tests across both web/app.js and docs/demo/app.js.
	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "app.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const marker = "  boot();\n})();";
const MN_ALL = ["is-mn-tab-fwd", "is-mn-tab-fwd-out", "is-mn-tab-back", "is-mn-tab-back-out", "is-mn-push", "is-mn-pop", "is-mn-day-prev", "is-mn-day-next"];

function makeClassList() {
  const set = new Set();
  return {
    add(...cs) { for (const c of cs) if (c) set.add(c); },
    remove(...cs) { for (const c of cs) set.delete(c); },
    toggle(c, f) { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); return on; },
    contains(c) { return set.has(c); },
    toString() { return Array.from(set).join(" "); },
  };
}

function activeMnClasses(el) {
  return MN_ALL.filter((c) => el.classList.contains(c));
}

function makeEl(id, tagName = "DIV") {
  const listeners = new Map();
  const attrs = new Map();
  const cl = makeClassList();
  let _innerHTML = "";
  let _scrollTop = 0;
  const styleProps = new Map();
  const styleObj = {
    left: "", width: "", transform: "", transformOrigin: "", transition: "", animation: "", opacity: "",
    setProperty(k, v) { styleProps.set(String(k), String(v)); },
    getPropertyValue(k) { return styleProps.get(String(k)) || ""; },
    removeProperty(k) { styleProps.delete(String(k)); },
  };
  const el = {
    id, tagName, value: "", textContent: "",
    get innerHTML() { return _innerHTML; },
    set innerHTML(v) { _innerHTML = String(v); },
    hidden: false, open: true, disabled: false, title: "", tabIndex: 0, inert: false,
    dataset: {}, classList: cl, children: [],
    get scrollTop() { return _scrollTop; },
    set scrollTop(v) {
      const n = Number(v) || 0;
      const max = Math.max(0, (Number(el.scrollHeight) || 0) - (Number(el.clientHeight) || 0));
      _scrollTop = Math.max(0, Math.min(max, n));
    },
    scrollHeight: 1600, clientHeight: 400, clientWidth: 390,
    offsetLeft: 0, offsetWidth: 80, offsetHeight: 30, offsetParent: {}, isConnected: true,
    style: styleObj,
    get className() { return cl.toString(); },
    set className(v) {
      for (const c of cl.toString().split(/\s+/)) if (c) cl.remove(c);
      for (const c of String(v || "").split(/\s+/)) if (c) cl.add(c);
    },
    addEventListener(type, fn) { if (!listeners.has(type)) listeners.set(type, []); listeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = listeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    listenerCount(type) { return (listeners.get(type) || []).length; },
    dispatch(type, ev = {}) {
      const e = { type, target: el, currentTarget: el, defaultPrevented: false,
        preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, stopImmediatePropagation() {}, composedPath() { return [el]; }, ...ev };
      for (const fn of (listeners.get(type) || []).slice()) fn(e);
      return e;
    },
    _qs: {},
    querySelector(sel) {
      if (Object.prototype.hasOwnProperty.call(el._qs, sel)) return el._qs[sel];
      const c = makeEl(id + ":" + sel);
      el._qs[sel] = c;
      return c;
    },
    querySelectorAll() { return []; },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : ""; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; },
    contains() { return false; },
    matches() { return false; },
    append() {}, appendChild(c) { el.children.push(c); return c; }, insertBefore(c) { el.children.unshift(c); return c; },
    remove() {}, after() {}, focus() {}, blur() {}, click() {}, scrollIntoView() {},
    getBoundingClientRect() { return { top: 0, bottom: 32, left: el.offsetLeft, right: el.offsetLeft + el.offsetWidth, width: el.offsetWidth, height: el.offsetHeight }; },
  };
  return el;
}

function bootEnv(label, srcPath, { width = 390, reducedMotion = false } = {}) {
  const appSrc = fs.readFileSync(srcPath, "utf8");
  assert.ok(appSrc.includes(marker), label + ": missing boot tail marker");

  const storage = new Map();
  const bySel = new Map();
  const getEl = (sel) => {
    if (!bySel.has(sel)) {
      const el = makeEl(sel);
      el.parentElement = makeEl(sel + ":parent");
      bySel.set(sel, el);
    }
    return bySel.get(sel);
  };

  let curWidth = width;
  let curReduced = reducedMotion;
  const mqListeners = new Map();
  const winListeners = new Map();
  const docListeners = new Map();
  let rafSeq = 0;
  const rafQueue = new Map();
  let timerSeq = 0;
  const timers = new Map();

  const thumbAnims = [];
  const thumbEl = getEl("#mob-seg-thumb");
  thumbEl.hidden = true;
  thumbEl.animate = (keyframes, options) => {
    const rec = {
      keyframes, options, canceled: false, finished: false,
      onfinish: null, oncancel: null,
      cancel() { if (this.canceled || this.finished) return; this.canceled = true; this.oncancel?.(); },
      finish() { if (this.canceled || this.finished) return; this.finished = true; this.onfinish?.(); },
    };
    thumbAnims.push(rec);
    return rec;
  };

  const tabToday = getEl("#mob-seg-today");
  tabToday.offsetLeft = 3; tabToday.offsetWidth = 54; tabToday.dataset.mobSeg = "today";
  const tabChat = getEl("#mob-seg-chat");
  tabChat.offsetLeft = 59; tabChat.offsetWidth = 70; tabChat.dataset.mobSeg = "chat";
  const segEl = getEl("#mob-home-seg");
  segEl.hidden = true;

  const scroller = makeEl("collie-viewer");
  scroller.clientHeight = 400; scroller.scrollHeight = 1600; scroller.scrollTop = 0;
  getEl("#super-thread").parentElement = scroller;
  getEl("#today-pane").parentElement = getEl("#v-collie");
  getEl("#today-pane").hidden = true;
  getEl("#today-pane").clientHeight = 400;
  getEl("#today-pane").scrollHeight = 1600;

  const todayPayload = {
    date: "2026-12-26", is_today: true, prev_date: "2026-12-25", next_date: "",
    recent: [{ root_id: "e10", latest_id: "e11", topic: "Query Planner", title: "Query Planner", summary: "Benchmarked plan", time: "10:12", status: "active" }],
    done: [], remaining_timers: [], quiet: [], stats: { recent_count: 1 },
  };
  const ydayPayload = {
    date: "2026-12-25", is_today: false, prev_date: "2026-12-24", next_date: "2026-12-26",
    recent: [{ root_id: "e20", latest_id: "e20", topic: "Yesterday Topic", title: "Yesterday Topic", summary: "Wrapped up", time: "16:30", status: "active" }],
    done: [], remaining_timers: [], quiet: [], stats: { recent_count: 1 },
  };
  const dayBeforePayload = {
    date: "2026-12-24", is_today: false, prev_date: "2026-12-23", next_date: "2026-12-25",
    recent: [], done: [], remaining_timers: [], quiet: [], stats: {},
  };

  const doc = {
    hidden: false, activeElement: null, title: "Collie",
    hasFocus: () => !doc.hidden,
    documentElement: makeEl("html"),
    body: makeEl("body"),
    querySelector: (s) => getEl(s),
    querySelectorAll: () => [],
    getElementById: (id) => getEl("#" + id),
    createElement: (tag) => makeEl("new-" + tag, String(tag || "DIV").toUpperCase()),
    addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
    removeEventListener(t, fn) { const l = docListeners.get(t); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatch(t, ev = {}) {
      const e = { type: t, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...ev };
      for (const fn of (docListeners.get(t) || []).slice()) fn(e);
      return e;
    },
  };
  doc.body.classList.add("show-main");

  const matchMedia = (q) => {
    const query = String(q || "");
    return {
      media: query,
      get matches() {
        if (query.includes("max-width: 760px")) return curWidth <= 760;
        if (query.includes("prefers-reduced-motion: reduce")) return curReduced;
        return false;
      },
      addEventListener(t, fn) { if (t === "change") { if (!mqListeners.has(query)) mqListeners.set(query, []); mqListeners.get(query).push(fn); } },
      removeEventListener() {},
      addListener(fn) { if (!mqListeners.has(query)) mqListeners.set(query, []); mqListeners.get(query).push(fn); },
    };
  };

  const exposed = [
    "  window.__T = {",
    "    setBooted: (v) => { booted = !!v; },",
    "    setCachePreAuth: (v) => { cachePreAuth = !!v; },",
    "    setView: (v) => { view = v; },",
    "    setState: (s) => { state = s; },",
    "    setSup: (s) => { sup = normSup(s); },",
    "    getTodayActive: () => todayViewActive,",
    "    getTodayDate: () => todayViewDate,",
    "    getActiveThreadRoot: () => activeThreadRoot,",
    "    route: () => route(),",
    "    enterTodayView: (d, o) => enterTodayView(d, o),",
    "    exitTodayView: (o) => exitTodayView(o),",
    "    loadTodayView: (d, o) => loadTodayView(d, o),",
    "    renderTodayView: (d) => renderTodayView(d),",
    "    enterTopicFilter: (r, f, a, o) => enterTopicFilter(r, f, a, o),",
    "    exitTopicFilter: (o) => exitTopicFilter(o),",
    "    setCollieParked: (p) => setCollieParked(p),",
    "    syncMobileHomeTopbar: (o) => syncMobileHomeTopbar(o),",
    "    syncTopicStageUI: (k, n, o) => syncTopicStageUI(k, n, o),",
    "    isMobNavAnimating: (el) => isMobNavAnimating(el),",
    "    playMobNavAnim: (el, k) => playMobNavAnim(el, k),",
    "    cancelAllMobNavAnims: () => cancelAllMobNavAnims(),",
    "    getCollieScroller: () => viewScroller(\"collie\"),",
    "    invalidateViewport: () => refreshViewportSnap(),",
    "  };",
    "})();",
  ].join("\n");

  const instrumented = appSrc.replace(marker, exposed);
  const ctx = {
    console, URL, URLSearchParams, Map, Set, WeakMap, WeakSet, Promise, Error, Date, Math, JSON, Array, Object, Number, String, Boolean, RegExp, Intl,
    Blob, Uint8Array, TextEncoder, atob, AbortController, Event, CustomEvent, queueMicrotask,
    encodeURIComponent, decodeURIComponent,
    isSecureContext: true,
    CSS: { escape: (s) => String(s), supports: () => true },
    HTMLDialogElement: { prototype: {} },
    Notification: class { static permission = "default"; },
    crypto: { randomUUID: () => "mob-nav-uuid" },
    getSelection: () => ({ isCollapsed: true, toString: () => "" }),
    setTimeout(fn, ms) {
      const id = ++timerSeq;
      timers.set(id, { fn, ms: Number(ms) || 0 });
      return id;
    },
    clearTimeout(id) { timers.delete(id); },
    setInterval() { return 1; },
    clearInterval() {},
    requestAnimationFrame(fn) { const id = ++rafSeq; rafQueue.set(id, fn); return id; },
    cancelAnimationFrame(id) { rafQueue.delete(id); },
    performance: { now: () => Date.now() },
    get innerWidth() { return curWidth; },
    get innerHeight() { return 844; },
    navigator: { userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", language: "zh-CN", languages: ["zh-CN"] },
    location: { hash: "", pathname: "/", search: "", origin: "http://localhost:7788", href: "http://localhost:7788/" },
    history: {
      state: { collieIdx: 0 },
      replaceState(st, _, u) {
        this.state = st;
        const s = String(u || "");
        const idx = s.indexOf("#");
        ctx.location.hash = idx >= 0 ? s.slice(idx) : "";
      },
      pushState(st, _, u) {
        this.state = st;
        const s = String(u || "");
        const idx = s.indexOf("#");
        ctx.location.hash = idx >= 0 ? s.slice(idx) : "";
      },
      back() {},
    },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => { storage.set(k, String(v)); },
      removeItem: (k) => { storage.delete(k); },
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    document: doc,
    matchMedia,
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    fetch: async (url) => {
      const u = String(url || "");
      if (u.includes("/api/super/today?date=2026-12-25")) {
        return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ydayPayload, text: async () => JSON.stringify(ydayPayload) };
      }
      if (u.includes("/api/super/today?date=2026-12-24")) {
        return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => dayBeforePayload, text: async () => JSON.stringify(dayBeforePayload) };
      }
      if (u.includes("/api/super/today")) {
        return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => todayPayload, text: async () => JSON.stringify(todayPayload) };
      }
      return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ ok: true }), text: async () => "{}" };
    },
    addEventListener(t, fn) { if (!winListeners.has(t)) winListeners.set(t, []); winListeners.get(t).push(fn); },
    removeEventListener(t, fn) { const l = winListeners.get(t); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatchEvent(ev) { for (const fn of (winListeners.get(ev?.type) || []).slice()) fn(ev); return true; },
    dispatchWin(t, ev = {}) { for (const fn of (winListeners.get(t) || []).slice()) fn({ type: t, ...ev }); },
    MutationObserver: class { observe() {} disconnect() {} },
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    EventSource: class { addEventListener() {} close() {} },
  };
  ctx.window = ctx;
  ctx.self = ctx;
  ctx.globalThis = ctx;
  vm.createContext(ctx);
  vm.runInContext(i18nSrc, ctx);
  vm.runInContext(instrumented, ctx);

  const T = ctx.__T;
  const nowIso = new Date().toISOString();
  T.setState({ ok: true, agents: [], shells: [], machines: [{ id: "m1", name: "mac" }] });
  T.setSup({
    router: { status: "idle", alive: true },
    entries: [
      { id: "e10", role: "user", topic: "Query Planner", text: "Check planner", at: nowIso },
      { id: "e11", role: "collie", topic: "Query Planner", reply_to: "e10", text: "Benchmarked plan", at: nowIso },
      { id: "e20", role: "collie", topic: "Yesterday Topic", text: "Wrapped up", at: nowIso },
    ],
    topics: [
      { root_id: "e10", latest_id: "e11", latest_at: nowIso, topic: "Query Planner" },
      { root_id: "e20", latest_id: "e20", latest_at: nowIso, topic: "Yesterday Topic" },
    ],
    workers: [], pending: [], todos: [], pinned: [],
  });

  const setViewport = (w, red = curReduced) => {
    curWidth = w;
    curReduced = red;
    T.invalidateViewport();
    for (const fns of mqListeners.values()) for (const fn of fns) fn({ matches: curWidth <= 760 });
    ctx.dispatchWin("resize");
  };
  const flushOneRAF = () => {
    const batch = Array.from(rafQueue.entries());
    rafQueue.clear();
    for (const [, fn] of batch) fn(Date.now());
    return batch.length;
  };
  const flushTimersByMs = (maxMs) => {
    let ran = 0;
    for (const [id, rec] of Array.from(timers.entries())) {
      if (rec.ms <= maxMs) {
        timers.delete(id);
        rec.fn();
        ran++;
      }
    }
    return ran;
  };
  const tapSeg = (which) => {
    const btn = which === "today" ? tabToday : tabChat;
    segEl.dispatch("click", { target: { closest: (s) => (s === "[data-mob-seg]" ? btn : null) } });
  };

  return { T, ctx, doc, getEl, scroller, thumbEl, segEl, tabToday, tabChat, thumbAnims, todayPayload, ydayPayload, setViewport, flushOneRAF, flushTimersByMs, tapSeg, timers };
}

async function runAll() {
  for (const [label, srcPath] of [["web/app.js", process.argv[1]], ["docs/demo/app.js", process.argv[2]]]) {
    // ─── Case 1: Cold boot / refresh / SSE silent update / resize NEVER trigger nav anims ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      assert.equal(E.T.getTodayActive(), true, label + ": cold boot lands on Today");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": cold boot must NOT animate #today-pane");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": cold boot must NOT animate #super-thread");
      assert.equal(E.thumbAnims.length, 0, label + ": cold boot must NOT glide #mob-seg-thumb");

      E.T.setBooted(true);
      await E.T.loadTodayView("", { silent: true });
      E.T.renderTodayView(E.todayPayload);
      E.T.syncMobileHomeTopbar();
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": SSE silent update must NOT trigger nav anim");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": SSE silent update must NOT trigger date anim");
      assert.equal(E.thumbAnims.length, 0, label + ": SSE silent update must NOT glide thumb");

      E.setViewport(412);
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": mobile resize must NOT trigger nav anim");
      assert.equal(E.thumbAnims.length, 0, label + ": mobile resize must NOT glide thumb");
    }

    // ─── Case 1b (Blocker 2): SWR refresh #/collie?view=today & immediate Today enter/exit NEVER glide thumb ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      // Simulate post-auth SWR settle where applyLiveSuper painted Main Chat topbar first,
      // then boot() invokes enterTodayView("", { skipHash: true, immediate: true }).
      E.T.setBooted(true);
      E.T.setCachePreAuth(false);
      E.T.setView("collie");
      E.T.syncMobileHomeTopbar();
      assert.equal(E.T.getTodayActive(), false);
      assert.equal(E.thumbAnims.length, 0);

      E.T.enterTodayView("", { skipHash: true, immediate: true });
      assert.equal(E.T.getTodayActive(), true, label + ": SWR immediate enterTodayView activates Today");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": SWR immediate enterTodayView skips content anim");
      assert.equal(E.thumbAnims.length, 0, label + ": SWR immediate enterTodayView must NOT glide #mob-seg-thumb");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": SWR immediate enterTodayView keeps is-gliding off");

      // Simulate jumpToEntry / sendSuper immediate exit from Today -> Main Chat.
      E.T.exitTodayView({ skipRestoreMain: true, immediate: true, rerender: false });
      assert.equal(E.T.getTodayActive(), false, label + ": immediate exitTodayView exits Today");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": immediate exitTodayView skips content anim");
      assert.equal(E.thumbAnims.length, 0, label + ": immediate exitTodayView must NOT glide #mob-seg-thumb");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": immediate exitTodayView keeps is-gliding off");

      // Subsequent interactive user click still glides thumb normally!
      E.tapSeg("today");
      assert.equal(E.thumbAnims.length, 1, label + ": interactive tap after immediate transitions still glides thumb");
      E.thumbAnims[0].finish();
    }

    // ─── Case 2: Topbar [今日 | 主对话] switch direction, sliding thumb, animationend cleanup ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      E.T.setBooted(true);
      E.T.renderTodayView(E.todayPayload);

      // Today -> Main Chat (left -> right dual-layer cross-transition)
      E.scroller.scrollTop = 510;
      E.tapSeg("chat");
      assert.equal(E.T.getTodayActive(), false, label + ": tapping 主对话 exits Today");
      assert.equal(E.getEl("#v-collie").classList.contains("is-today-switching"), true, label + ": Today -> Main marks #v-collie.is-today-switching");
      assert.equal(E.getEl("#today-pane").hidden, false, label + ": Today -> Main keeps #today-pane mounted during exit");
      assert.equal(E.getEl("#today-pane").classList.contains("is-today-exiting"), true, label + ": Today -> Main marks #today-pane.is-today-exiting");
      assert.equal(E.getEl("#today-pane").inert, true, label + ": exiting #today-pane is immediately inert");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-fwd"], label + ": Today -> Main plays is-mn-tab-fwd on main viewer layer");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), ["is-mn-tab-fwd-out"], label + ": Today -> Main plays is-mn-tab-fwd-out on #today-pane");
      assert.equal(E.getEl("#super-thread").classList.contains("is-tf-exit"), false, label + ": mobile tab switch skips desktop is-tf-exit");
      assert.equal(E.thumbAnims.length, 1, label + ": Today -> Main glides #mob-seg-thumb once");
      assert.equal(E.segEl.classList.contains("is-gliding"), true, label + ": #mob-home-seg marks is-gliding during thumb glide");
      assert.equal(E.thumbEl.hidden, false, label + ": #mob-seg-thumb unhidden during glide");
      assert.ok(E.thumbAnims[0].keyframes[0].transform.startsWith("translate3d(-56.0px"), label + ": Today -> Main thumb starts at left tab (-56px)");
      assert.equal(E.thumbAnims[0].options.duration, 190);
      assert.equal(E.thumbAnims[0].options.easing, "cubic-bezier(0.22, 1, 0.36, 1)");

      // Clicking already-active 主对话 is a no-op
      E.tapSeg("chat");
      assert.equal(E.thumbAnims.length, 1, label + ": tapping active tab again does not re-glide thumb");

      // Bubbled child animationend must NOT clear scroller prematurely
      E.scroller.dispatch("animationend", { target: makeEl("child-row"), animationName: "cm-receipt-in" });
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-fwd"], label + ": child animationend must be ignored");

      // Matching self animationend + thumb finish clean up all classes & inline styles
      E.scroller.dispatch("animationend", { animationName: "mn-tab-fwd" });
      E.thumbAnims[0].finish();
      assert.deepEqual(activeMnClasses(E.scroller), [], label + ": self animationend removes is-mn-tab-fwd");
      assert.equal(E.getEl("#v-collie").classList.contains("is-today-switching"), false, label + ": self animationend clears is-today-switching");
      assert.equal(E.getEl("#today-pane").hidden, true, label + ": self animationend hides #today-pane");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": thumb finish clears is-gliding");
      assert.equal(E.thumbEl.hidden, true, label + ": thumb finish hides #mob-seg-thumb");
      assert.equal(E.thumbEl.style.left, "", label + ": thumb finish clears inline left");
      assert.equal(E.thumbEl.style.width, "", label + ": thumb finish clears inline width");
      assert.equal(E.thumbEl.style.transform, "", label + ": thumb finish clears inline transform");

      // Main Chat -> Today (right -> left dual-layer cross-transition; main scrollTop preserved untouched!)
      E.scroller.scrollTop = 510;
      E.tapSeg("today");
      assert.equal(E.T.getTodayActive(), true, label + ": tapping 今日 enters Today");
      assert.equal(E.scroller.scrollTop, 510, label + ": Main -> Today NEVER resets main chat scrollTop to 0");
      assert.equal(E.getEl("#v-collie").classList.contains("is-today-switching"), true, label + ": Main -> Today marks #v-collie.is-today-switching");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), ["is-mn-tab-back"], label + ": Main -> Today plays is-mn-tab-back");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-back-out"], label + ": Main -> Today plays is-mn-tab-back-out on main viewer layer");
      assert.equal(E.getEl("#today-pane").classList.contains("is-today-in"), false, label + ": mobile tab switch skips desktop is-today-in");
      assert.equal(E.thumbAnims.length, 2, label + ": Main -> Today glides #mob-seg-thumb");
      assert.ok(E.thumbAnims[1].keyframes[0].transform.startsWith("translate3d(56.0px"), label + ": Main -> Today thumb starts at right tab (+56px)");
      E.getEl("#today-pane").dispatch("animationend", { animationName: "mn-tab-back" });
      E.thumbAnims[1].finish();
      assert.equal(E.getEl("#v-collie").classList.contains("is-today-switching"), false, label + ": Main -> Today animationend clears is-today-switching");
    }

    // ─── Case 3: Today -> Topic push, Topic -> Today pop + exact scroll & date restoration ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      E.T.setBooted(true);
      await E.T.loadTodayView("");
      const tdPane = E.getEl("#today-pane");
      E.scroller.scrollTop = 640;
      tdPane.scrollTop = 420;

      // Tap a Today topic row -> paired push animation, NO spurious capsule thumb glide
      const thumbBefore = E.thumbAnims.length;
      const fakeRow = { dataset: { tdOpen: "1", tdRoot: "e10", tdLatest: "e11", tdTopic: "Query Planner" } };
      tdPane.dispatch("click", {
        target: { closest: (s) => (s === ".td-row[data-td-open]" ? fakeRow : null) },
      });
      assert.equal(E.T.getTodayActive(), false, label + ": tapping topic row exits Today");
      assert.equal(E.T.getActiveThreadRoot(), "e10", label + ": tapping topic row opens topic e10");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), ["is-mn-push"], label + ": entering topic plays is-mn-push");
      assert.equal(E.thumbAnims.length, thumbBefore, label + ": entering topic from Today must NOT falsely glide capsule thumb");
      assert.equal(E.getEl("#v-collie").classList.contains("is-mob-home-bar"), false, label + ": topic view hides mobile home bar");

      // Tap < (#tsb-mob-back) -> paired pop back to Today AND restore todayPane.scrollTop=420 without jumping to 0
      E.scroller.scrollTop = 90;
      E.getEl("#tsb-mob-back").dispatch("click");
      assert.equal(E.T.getTodayActive(), true, label + ": < returns to Today");
      assert.equal(E.T.getActiveThreadRoot(), null, label + ": < clears activeThreadRoot");
      assert.deepEqual(activeMnClasses(tdPane), ["is-mn-pop"], label + ": returning to Today plays is-mn-pop");
      assert.equal(tdPane.scrollTop, 420, label + ": returning to Today synchronously restores todayPane.scrollTop=420");
      assert.equal(E.thumbAnims.length, thumbBefore, label + ": returning from topic to Today must NOT spuriously glide thumb");
      await new Promise((r) => setImmediate(r));
      assert.equal(tdPane.scrollTop, 420, label + ": scrollTop remains 420 after async today refresh settles");

      // Yesterday -> Topic -> < back preserves Yesterday date AND Yesterday scrollTop=310
      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-25";
      E.getEl("#td-prev-btn").dispatch("click");
      await new Promise((r) => setImmediate(r));
      assert.equal(E.T.getTodayDate(), "2026-12-25");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), ["is-mn-day-prev"], label + ": prev-day button plays is-mn-day-prev");
      tdPane.scrollTop = 310;
      const ydayRow = { dataset: { tdOpen: "1", tdRoot: "e20", tdLatest: "e20", tdTopic: "Yesterday Topic" } };
      tdPane.dispatch("click", {
        target: { closest: (s) => (s === ".td-row[data-td-open]" ? ydayRow : null) },
      });
      assert.equal(E.T.getActiveThreadRoot(), "e20");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), ["is-mn-push"]);
      E.getEl("#tsb-mob-back").dispatch("click");
      assert.equal(E.T.getTodayActive(), true);
      assert.equal(E.T.getTodayDate(), "2026-12-25", label + ": returning from Yesterday topic restores 2026-12-25");
      assert.equal(tdPane.scrollTop, 310, label + ": returning from Yesterday topic restores todayPane.scrollTop=310");
      assert.deepEqual(activeMnClasses(tdPane), ["is-mn-pop"]);

      // Next-day button -> plays is-mn-day-next and resets scrollTop to 0
      E.getEl("#td-next-btn").dataset.tdDate = "2026-12-26";
      E.getEl("#td-next-btn").dispatch("click");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), ["is-mn-day-next"], label + ": next-day button plays is-mn-day-next");
      assert.equal(tdPane.scrollTop, 0, label + ": switching date resets todayPane.scrollTop to 0");

      // Browser Back (route() from topic back to #/collie?view=today) also pops and restores scrollTop
      await new Promise((r) => setImmediate(r));
      tdPane.scrollTop = 360;
      tdPane.dispatch("click", {
        target: { closest: (s) => (s === ".td-row[data-td-open]" ? fakeRow : null) },
      });
      assert.equal(E.T.getActiveThreadRoot(), "e10");
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      assert.equal(E.T.getTodayActive(), true, label + ": hash/popstate back returns to Today");
      assert.deepEqual(activeMnClasses(tdPane), ["is-mn-pop"], label + ": hash/popstate back plays is-mn-pop");
      assert.equal(tdPane.scrollTop, 360, label + ": hash/popstate back restores todayPane.scrollTop=360");

      // Main Chat -> Topic -> < back to Main Chat plays push then pop on #super-thread
      E.tapSeg("chat");
      E.T.enterTopicFilter("e10", "e11", "e11", { fallbackTopic: "Query Planner" });
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), ["is-mn-push"], label + ": Main -> Topic plays is-mn-push");
      E.getEl("#tsb-mob-back").dispatch("click");
      assert.equal(E.T.getActiveThreadRoot(), null, label + ": < exits topic back to Main Chat");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), ["is-mn-pop"], label + ": Topic -> Main plays is-mn-pop");
    }

    // ─── Case 4: Rapid tap interruption, double-rAF replay, fallback timer, & park cleanup ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      E.T.setBooted(true);
      await E.T.loadTodayView("");

      // Rapidly toggle 主对话 -> 今日 -> 主对话 mid-animation
      E.tapSeg("chat");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-fwd"]);
      const firstThumb = E.thumbAnims[0];
      assert.equal(firstThumb.canceled, false);

      E.tapSeg("today");
      assert.equal(firstThumb.canceled, true, label + ": rapid tap cancels previous thumb WAAPI animation");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-back-out"], label + ": rapid tap flips main scroller to back-out");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), ["is-mn-tab-back"], label + ": rapid tap starts new #today-pane anim");

      E.tapSeg("chat");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), ["is-mn-tab-fwd-out"], label + ": second rapid tap flips #today-pane to fwd-out");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-fwd"], label + ": second rapid tap restarts main viewer anim");

      // Fallback timer cleans up even without animationend
      E.flushTimersByMs(320);
      assert.deepEqual(activeMnClasses(E.scroller), [], label + ": fallback timer cleans up is-mn-tab-fwd");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": fallback timer cleans up is-gliding");
      assert.equal(E.thumbEl.hidden, true, label + ": fallback timer hides #mob-seg-thumb");
      assert.equal(E.scroller.listenerCount("animationend"), 0, label + ": animationend listener detached on cleanup");

      // Same-class rapid double-tap on ‹ 昨天 stages double-rAF replay without sticking
      E.tapSeg("today");
      E.flushTimersByMs(320);
      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-25";
      E.getEl("#td-prev-btn").dispatch("click");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), ["is-mn-day-prev"], label + ": first prev-day tap applies is-mn-day-prev immediately");
      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-24";
      E.getEl("#td-prev-btn").dispatch("click");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": rapid same-class tap removes class before double-rAF replay");
      assert.ok(E.flushOneRAF() > 0, label + ": Hop 1 rAF queued");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": Hop 1 keeps class unloaded across style recalc");
      assert.ok(E.flushOneRAF() > 0, label + ": Hop 2 rAF queued");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), ["is-mn-day-prev"], label + ": Hop 2 replays is-mn-day-prev");

      // Parking #v-collie mid-animation cancels cleanly
      E.T.setCollieParked(true);
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": setCollieParked(true) clears active mobile nav anim");
      assert.equal(E.T.isMobNavAnimating(E.getEl("#td-body")), false);

      // Resizing across >760px mid-animation cancels both content anim and thumb glide cleanly
      E.T.setCollieParked(false);
      E.tapSeg("chat");
      assert.deepEqual(activeMnClasses(E.scroller), ["is-mn-tab-fwd"]);
      assert.equal(E.segEl.classList.contains("is-gliding"), true);
      E.setViewport(1280);
      assert.deepEqual(activeMnClasses(E.scroller), [], label + ": desktop resize cancels active mobile nav anim");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": desktop resize stops thumb glide");
      assert.equal(E.thumbEl.hidden, true, label + ": desktop resize hides #mob-seg-thumb");

      // Blocker 3: visibilitychange to hidden immediately cancels pending double-rAF, active nav anims, and thumb glide
      E.setViewport(390);
      E.tapSeg("today");
      assert.equal(E.segEl.classList.contains("is-gliding"), true, label + ": pre-hide thumb glide active");
      const activeThumbBeforeHide = E.thumbAnims[E.thumbAnims.length - 1];
      // Stage a double-rAF same-class date replay so pending rAF is also in flight when backgrounded
      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-25";
      E.getEl("#td-prev-btn").dispatch("click");
      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-24";
      E.getEl("#td-prev-btn").dispatch("click");
      assert.equal(E.T.isMobNavAnimating(E.getEl("#td-body")), true, label + ": pending double-rAF tracked before hide");

      E.doc.hidden = true;
      E.doc.dispatch("visibilitychange");
      assert.equal(activeThumbBeforeHide.canceled, true, label + ": visibilitychange hidden cancels active thumb WAAPI animation");
      assert.equal(E.segEl.classList.contains("is-gliding"), false, label + ": visibilitychange hidden clears is-gliding");
      assert.equal(E.thumbEl.hidden, true, label + ": visibilitychange hidden hides #mob-seg-thumb");
      assert.equal(E.T.isMobNavAnimating(E.getEl("#td-body")), false, label + ": visibilitychange hidden cancels pending double-rAF nav anim");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": visibilitychange hidden leaves zero is-mn-* classes");

      // Returning to foreground & flushing any queued rAF must NOT replay the stale pre-hide animation
      E.doc.hidden = false;
      E.doc.dispatch("visibilitychange");
      E.flushOneRAF();
      E.flushOneRAF();
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": returning from background never replays stale double-rAF anim");
      assert.equal(E.T.isMobNavAnimating(E.getEl("#td-body")), false);
    }

    // ─── Case 5: prefers-reduced-motion: reduce skips all animations while keeping scroll restore ───
    {
      const E = bootEnv(label, srcPath, { width: 390, reducedMotion: true });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      E.T.setBooted(true);
      await E.T.loadTodayView("");

      E.tapSeg("chat");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": reduced-motion skips tab-fwd");
      assert.equal(E.thumbAnims.length, 0, label + ": reduced-motion skips thumb glide");

      E.tapSeg("today");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": reduced-motion skips tab-back");

      const tdPane5 = E.getEl("#today-pane");
      tdPane5.scrollTop = 275;
      const fakeRow = { dataset: { tdOpen: "1", tdRoot: "e10", tdLatest: "e11", tdTopic: "Query Planner" } };
      tdPane5.dispatch("click", {
        target: { closest: (s) => (s === ".td-row[data-td-open]" ? fakeRow : null) },
      });
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": reduced-motion skips push");

      E.getEl("#tsb-mob-back").dispatch("click");
      assert.deepEqual(activeMnClasses(tdPane5), [], label + ": reduced-motion skips pop");
      assert.equal(tdPane5.scrollTop, 275, label + ": reduced-motion still restores Today scrollTop=275");

      E.getEl("#td-prev-btn").dataset.tdDate = "2026-12-25";
      E.getEl("#td-prev-btn").dispatch("click");
      assert.deepEqual(activeMnClasses(E.getEl("#td-body")), [], label + ": reduced-motion skips date anim");
    }

    // ─── Case 6: Desktop (>760px) zero regression & zero mobile nav classes ───
    {
      const E = bootEnv(label, srcPath, { width: 1280 });
      E.T.setBooted(true);
      E.T.setView("collie");

      E.T.enterTodayView("");
      assert.equal(E.getEl("#today-pane").classList.contains("is-today-in"), true, label + ": desktop Today keeps .is-today-in");
      assert.deepEqual(activeMnClasses(E.getEl("#today-pane")), [], label + ": desktop Today adds zero is-mn-* classes");

      E.T.enterTopicFilter("e10", "e11", "e11", { fallbackTopic: "Query Planner" });
      assert.equal(E.getEl("#super-thread").classList.contains("is-tf-enter"), true, label + ": desktop topic keeps .is-tf-enter");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": desktop topic adds zero is-mn-* classes");

      E.T.exitTopicFilter();
      assert.equal(E.getEl("#super-thread").classList.contains("is-tf-exit"), true, label + ": desktop topic exit keeps .is-tf-exit");
      assert.deepEqual(activeMnClasses(E.getEl("#super-thread")), [], label + ": desktop topic exit adds zero is-mn-* classes");
      assert.equal(E.thumbAnims.length, 0, label + ": desktop never runs mobile thumb glide");
    }

    // ─── Case 7 (R1 P2-3): Left todayDot visibility toggle keeps 0px thumb alignment + rapid tap reads before DOM mutation ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      const todayDot = E.getEl("#mob-seg-today-dot");
      const chatDot = E.getEl("#mob-seg-chat-dot");
      todayDot.hidden = true;
      chatDot.hidden = true;
      // Dynamic geometry matching real flexbox tab row: showing #mob-seg-today-dot widens #mob-seg-today
      // and shifts #mob-seg-chat rightward by 10.5px; showing #mob-seg-chat-dot widens #mob-seg-chat by 10.5px.
      Object.defineProperty(E.tabToday, "offsetWidth", {
        configurable: true,
        get() { return todayDot.hidden ? 54 : 64.5; },
      });
      Object.defineProperty(E.tabChat, "offsetLeft", {
        configurable: true,
        get() { return todayDot.hidden ? 59 : 69.5; },
      });
      Object.defineProperty(E.tabChat, "offsetWidth", {
        configurable: true,
        get() { return chatDot.hidden ? 70 : 80.5; },
      });

      // Start on Today with an active pending item (todayDot=warn visible, chatDot hidden because router is idle),
      // and no today topics so once pending clears, ONLY todayDot hides on the Today -> Main switch.
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [],
        topics: [],
        workers: [],
        pending: [{ id: "e99", topic: "Deploy", summary: "Approve?", options: ["Yes", "No"], at: new Date().toISOString() }],
        todos: [],
        pinned: [],
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "#/collie?view=today";
      E.T.route();
      E.T.setBooted(true);
      assert.equal(todayDot.hidden, false, label + ": todayDot starts visible while pending exists");
      assert.equal(chatDot.hidden, true, label + ": chatDot stays hidden (isolates left-side todayDot shift)");
      assert.equal(E.tabChat.offsetLeft, 69.5, label + ": pre-write tabChat.offsetLeft includes 10.5px todayDot shift");
      assert.equal(E.tabChat.offsetWidth, 70, label + ": pre-write tabChat.offsetWidth is 70px");

      // Pending clears right as user taps 主对话 (ONLY todayDot hides -> tabChat shifts left 10.5px while chatDot stays hidden).
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [],
        topics: [],
        workers: [],
        pending: [],
        todos: [],
        pinned: [],
      });
      E.tapSeg("chat");
      assert.equal(todayDot.hidden, true, label + ": syncMobileHomeTopbar hides todayDot when no dot needed");
      assert.equal(chatDot.hidden, true, label + ": chatDot remains hidden");
      assert.equal(E.tabChat.offsetLeft, 59, label + ": post-write tabChat.offsetLeft shifts back to 59px");
      assert.equal(E.tabChat.offsetWidth, 70, label + ": post-write tabChat.offsetWidth stays 70px");
      // dotChanging defers post-mutation offset measurement to pre-paint rAF (0 click-frame forced reflow).
      if (E.thumbAnims.length === 0) E.flushOneRAF();
      assert.equal(E.thumbAnims.length, 1, label + ": thumb still glides smoothly when left todayDot toggles");
      assert.equal(E.thumbEl.style.left, "59px", label + ": thumb lands on exact post-mutation tabChat.offsetLeft (59px, 0px misalignment)");
      assert.equal(E.thumbEl.style.width, "70px", label + ": thumb lands on exact tabChat.offsetWidth (70px)");
      E.thumbAnims[0].finish();

      // Rapid Main -> Today -> Main: exitTodayView must read tab offsets BEFORE mutating switch classes on #v-collie / #today-pane.
      E.tapSeg("today");
      const vCollie = E.getEl("#v-collie");
      const tdPane = E.getEl("#today-pane");
      const events = [];
      const origColRemove = vCollie.classList.remove.bind(vCollie.classList);
      vCollie.classList.remove = (...cs) => {
        if (cs.includes("is-today-switching") || cs.includes("is-today-view")) events.push("mutate:" + cs.join(","));
        return origColRemove(...cs);
      };
      const origPaneRemove = tdPane.classList.remove.bind(tdPane.classList);
      tdPane.classList.remove = (...cs) => {
        if (cs.includes("is-mn-tab-back") || cs.includes("is-today-exiting")) events.push("mutate:" + cs.join(","));
        return origPaneRemove(...cs);
      };
      const origLeftDesc = Object.getOwnPropertyDescriptor(E.tabChat, "offsetLeft");
      Object.defineProperty(E.tabChat, "offsetLeft", {
        configurable: true,
        get() { events.push("read:tabChat.offsetLeft"); return origLeftDesc.get.call(this); },
      });
      E.tapSeg("chat");
      const firstRead = events.indexOf("read:tabChat.offsetLeft");
      const firstMutate = events.findIndex((e) => e.startsWith("mutate:"));
      assert.ok(firstRead >= 0, label + ": rapid tap reads tabChat.offsetLeft");
      assert.ok(firstMutate > firstRead, label + ": exitTodayView reads tab offsets BEFORE mutating switch classes (" + events.join(" -> ") + ")");
    }
  }
  console.log("OK: Mobile nav view transitions tests passed");
}

runAll().catch((err) => { console.error(err); process.exit(1); });
`

	out, err := runNodeScript(t, "", script, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("mobile nav anim test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OK: Mobile nav view transitions tests passed") {
		t.Fatalf("unexpected output:\n%s", string(out))
	}
}
