package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMobileTodayHomeAdaptiveLandingAndDrawer(t *testing.T) {
	t.Parallel()

	// 1) Static HTML & CSS contracts across both web/ and docs/demo/.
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
		for _, want := range []string{
			`id="mob-drawer-btn"`,
			`id="mob-dog-ring-wrap"`,
			`id="mob-dog-ring-fill"`,
			`id="mob-collie-ico"`,
			`id="mob-drawer-dot"`,
			`id="mob-drawer-cnt"`,
			`id="mob-sheet-handle"`,
			`id="mob-sheet-head-btn"`,
			`id="mob-sheet-back"`,
			`id="mob-sheet-subtitle"`,
			`id="mob-sheet-stage"`,
			`id="mob-sheet-pane-root"`,
			`id="mob-sheet-root-scroll"`,
			`aria-controls="mob-sheet-ctrl"`,
			`id="mob-sheet-ctrl"`,
			`id="mob-sheet-ctrl-clip"`,
			`id="mob-sheet-ctrl-inner"`,
			`id="mob-sheet-sub2"`,
			`id="mob-sheet-sub2-scroll"`,
			`id="mob-sheet-av"`,
			`id="mob-sheet-name"`,
			`id="mob-sheet-dot"`,
			`id="mob-sheet-state"`,
			`id="mob-sheet-model"`,
			`id="mob-sheet-ctx"`,
			`id="mob-drawer-close"`,
			`id="mob-home-seg"`,
			`id="mob-seg-today"`,
			`id="mob-seg-chat"`,
			`id="td-sec-needs"`,
			`id="td-cnt-needs"`,
			`id="td-list-needs"`,
			`focusgroup="tablist nomemory"`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("%s missing required Mobile Today Home markup %q", label, want)
			}
		}
		for _, unwanted := range []string{`id="mob-head-left"`, `id="mob-collie-btn"`, `M4.5 7.5h15M4.5 12h11M4.5 16.5h15`, `id="mob-sheet-head-btn" popovertarget="collie-head-pop"`} {
			if strings.Contains(html, unwanted) {
				t.Fatalf("%s must not keep redundant hamburger/duplicate mobile trigger %q", label, unwanted)
			}
		}
		if strings.Index(html, `id="td-sec-needs"`) > strings.Index(html, `id="td-sec-recent"`) {
			t.Fatalf("%s: #td-sec-needs must sit above #td-sec-recent inside #td-body", label)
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
			"#v-collie.is-mob-home-bar .d-head",
			"#v-collie.is-mob-home-bar .d-head > .mob-drawer-btn",
			".mob-dog-ring-wrap",
			".mob-dog-ring-fill",
			".mob-drawer-btn.is-ctx-warn .mob-dog-ring { opacity: 1; }",
			".mob-drawer-cnt",
			"#v-collie.is-mob-home-bar.is-today-view #open-notes-btn { display: none; }",
			"#v-collie.is-mob-home-bar.is-today-view #super-search-btn { display: inline-grid; }",
			".mob-seg-tabs",
			".td-zone-needs",
			".today-pane { padding: 16px 16px 10px; }",
			"body.show-main .app.mob-drawer-open > .side",
			"border-radius: 20px 20px 0 0;",
			"--mob-sheet-h: min(84dvh, calc(var(--vh, 100dvh) - max(56px, env(safe-area-inset-top, 0px) + 16px)));",
			"height: var(--mob-sheet-h);",
			"transform: translate3d(0, 100%, 0);",
			".mob-sheet-handle-pill",
			"pointer-events: none;",
			".mob-sheet-master",
			".mob-sheet-back",
			".mob-sheet-subtitle",
			".mob-sheet-stage",
			".mob-sheet-pane.is-active",
			".mob-sheet-pane.is-under",
			".mob-sheet-pane.is-off-right",
			".mob-sheet-root-scroll",
			".mob-sheet-ctrl",
			".mob-sheet-sub2-scroll",
			".chp-pop.is-sheet-inline",
			".chp-eng-sheet-row",
			".chp-maint-sheet-row",
			".toasts.is-mob-sheet-top",
			"overscroll-behavior-y: none;",
			"@supports (interpolate-size: allow-keywords)",
			"body.show-main .app:is(.mob-drawer-open, .mob-drawer-closing) > .side :is(#nav-collie, #mob-today-entry, #mob-pending, #mob-topics, #mob-home-quiet, #nav-quota)",
			"@supports (-webkit-touch-callout: none)",
		} {
			if !strings.Contains(css, want) {
				t.Fatalf("%s missing required Mobile Today Home CSS %q", label, want)
			}
		}
		if strings.Contains(css, "transition: grid-template-rows 240ms") {
			t.Fatalf("%s must not animate .mob-sheet-ctrl via grid-template-rows (causes WebKit collapse/scroll clip & sheet slam)", label)
		}
		if strings.Contains(css, ".mob-sheet-ctrl.is-open:not([hidden]):has(#chp-engine-menu)") || strings.Contains(css, ".chp-pop.is-sheet-inline:has(#chp-engine-menu)") {
			t.Fatalf("%s must not keep legacy inline #chp-engine-menu dropdown hacks on mobile bottom sheet", label)
		}
		if strings.Contains(css, ".mob-drawer-btn.has-ctx") {
			t.Fatalf("%s must hide outer context ring below 70%% (must not keep .mob-drawer-btn.has-ctx)", label)
		}
		if strings.Contains(css, "#v-collie.is-today-view .super-search-trig { display: none; }") {
			t.Fatalf("%s must keep search button visible in mobile Today view", label)
		}
		if strings.Contains(css, "calc(var(--composer-h, 110px) + 32px)") {
			t.Fatalf("%s must not double-count composer height on mobile .today-pane", label)
		}
		if strings.Contains(css, "height: var(--vh, 100svh);") {
			t.Fatalf("%s must not fall back to 100svh on mobile drawer (use var(--vh, 100dvh))", label)
		}
		if !strings.Contains(css, "var(--vh, 100dvh)") {
			t.Fatalf("%s missing var(--vh, 100dvh) on mobile bottom sheet", label)
		}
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

function makeEl(id, tagName = "DIV") {
  const listeners = new Map();
  const attrs = new Map();
  const cl = makeClassList();
  let _className = "";
  let _innerHTML = "";
  let _scrollTop = 0;
  const styleProps = new Map();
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
    scrollHeight: 800, clientHeight: 400, clientWidth: 390,
    offsetWidth: 390, offsetHeight: 40, offsetParent: {}, isConnected: true,
    style: {
      setProperty(k, v) { styleProps.set(String(k), String(v)); },
      getPropertyValue(k) { return styleProps.get(String(k)) || ""; },
      removeProperty(k) { styleProps.delete(String(k)); },
    },
    get className() { return _className || cl.toString(); },
    set className(v) {
      _className = String(v || "");
      for (const c of cl.toString().split(/\s+/)) if (c) cl.remove(c);
      for (const c of _className.split(/\s+/)) if (c) cl.add(c);
    },
    addEventListener(type, fn) { if (!listeners.has(type)) listeners.set(type, []); listeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = listeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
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
    getBoundingClientRect() { return { top: 0, bottom: 32, left: 0, right: 360, width: 360, height: 32 }; },
  };
  return el;
}

function bootEnv(label, srcPath, { width = 390, storageInit = null } = {}) {
  const appSrc = fs.readFileSync(srcPath, "utf8");
  assert.ok(appSrc.includes(marker), label + ": missing boot tail marker");

  const storage = new Map();
  if (storageInit) {
    for (const [k, v] of Object.entries(storageInit)) storage.set(k, JSON.stringify(v));
  }
  const bySel = new Map();
  const getEl = (sel) => {
    if (!bySel.has(sel)) {
      const el = makeEl(sel);
      el.parentElement = makeEl(sel + ":parent");
      bySel.set(sel, el);
    }
    return bySel.get(sel);
  };
  for (const id of [
    "#app", "#v-collie", "#today-pane", "#td-body", "#td-sec-needs", "#td-cnt-needs", "#td-list-needs",
    "#td-sec-recent", "#td-list-recent", "#td-sec-done", "#td-list-done", "#td-sec-timers", "#td-list-timers",
    "#td-empty", "#td-paw-foot", "#td-ask-summary-btn", "#td-ask-summary-lbl", "#td-date-sub", "#td-recent-attn-filter", "#td-quiet", "#td-quiet-btn", "#td-quiet-list",
    "#mob-drawer-btn", "#mob-dog-ring-wrap", "#mob-dog-ring-fill", "#mob-collie-ico",
    "#mob-drawer-dot", "#mob-drawer-cnt",
    "#mob-sheet-handle", "#mob-sheet-head-btn", "#mob-sheet-back", "#mob-sheet-subtitle",
    "#mob-sheet-stage", "#mob-sheet-pane-root", "#mob-sheet-root-scroll",
    "#mob-sheet-ctrl", "#mob-sheet-ctrl-clip", "#mob-sheet-ctrl-inner",
    "#mob-sheet-sub2", "#mob-sheet-sub2-scroll",
    "#mob-sheet-av", "#mob-sheet-name",
    "#mob-sheet-dot", "#mob-sheet-state", "#mob-sheet-eng", "#mob-sheet-model", "#mob-sheet-ctx",
    "#mob-drawer-close", "#mob-drawer-scrim", "#mob-home-seg",
    "#mob-seg-today", "#mob-seg-chat", "#mob-seg-today-dot", "#mob-seg-chat-dot",
    "#collie-head-btn", "#collie-head-dot", "#collie-head-human", "#collie-head-pop",
    "#open-notes-btn", "#open-today-btn", "#super-search-btn", "#super-input", "#super-thread",
    "#side-full", "#side-scrim", "#side-plugins", "#side-plugins-pop", "#toasts",
    ".side", ".side .side-head", ".side .side-scroll", ".main", "#notes-pane", "#pending-wrap", "#pending-bar", "#pending-list",
  ]) {
    const el = getEl(id);
    if (id.startsWith("#mob-") || id === "#td-sec-needs" || id === "#today-pane") el.hidden = true;
  }
  for (const visId of ["#mob-dog-ring-wrap", "#mob-dog-ring-fill", "#mob-collie-ico", "#mob-sheet-stage", "#mob-sheet-pane-root", "#mob-sheet-root-scroll", "#mob-sheet-ctrl-clip", "#mob-sheet-ctrl-inner", "#mob-sheet-sub2-scroll", "#mob-sheet-av", "#mob-sheet-name", "#mob-sheet-dot", "#mob-sheet-state", "#mob-sheet-model"]) {
    getEl(visId).hidden = false;
  }
  getEl("#notes-pane").classList.add("is-hidden");

  const docListeners = new Map();
  const winListeners = new Map();
  let mqListeners = [];
  let fakeNow = 1000;
  let deferRafMode = false;
  let rafSeq = 1;
  const rafQueue = [];
  const doc = {
    documentElement: makeEl("html", "HTML"),
    body: makeEl("body", "BODY"),
    hidden: false, activeElement: null,
    hasFocus() { return true; },
    createElement(tag) { return makeEl(tag, tag.toUpperCase()); },
    getElementById(id) { return getEl("#" + id); },
    querySelector(sel) {
      if (sel === "dialog[open]") return null;
      return getEl(sel);
    },
    querySelectorAll() { return []; },
    addEventListener(type, fn) { if (!docListeners.has(type)) docListeners.set(type, []); docListeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = docListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatch(type, ev = {}) {
      const e = { type, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, stopImmediatePropagation() {}, ...ev };
      for (const fn of (docListeners.get(type) || []).slice()) fn(e);
      return e;
    },
  };

  let curW = width;
  const fetchCalls = [];
  const ctx = {
    console, document: doc, window: null, globalThis: null,
    location: {
      _hash: "",
      get hash() { return this._hash; },
      set hash(v) { this._hash = String(v || ""); },
      search: "", pathname: "/", origin: "http://127.0.0.1:18080", href: "http://127.0.0.1:18080/",
    },
    history: {
      state: { collieIdx: 0 },
      replaceState(st, _t, url) {
        if (st) this.state = st;
        if (typeof url === "string") ctx.location._hash = url.startsWith("#") ? url : "";
      },
      pushState(st, _t, url) {
        if (st) this.state = st;
        if (typeof url === "string" && url.startsWith("#")) ctx.location._hash = url;
      },
      back() {}, forward() {},
    },
    navigator: { userAgent: "NodeTest", platform: "Linux", language: "zh-CN", languages: ["zh-CN", "zh"] },
    localStorage: {
      getItem(k) { return storage.has(k) ? storage.get(k) : null; },
      setItem(k, v) { storage.set(k, String(v)); },
      removeItem(k) { storage.delete(k); },
    },
    matchMedia(q) {
      const s = String(q || "");
      const mMax = /\(max-width:\s*(\d+)px\)/.exec(s);
      const mMin = /\(min-width:\s*(\d+)px\)/.exec(s);
      return {
        get matches() {
          if (mMax && !(curW <= Number(mMax[1]))) return false;
          if (mMin && !(curW >= Number(mMin[1]))) return false;
          if (s.includes("hover: hover")) return curW >= 1280;
          return !!(mMax || mMin);
        },
        addEventListener(_t, fn) { mqListeners.push(fn); },
        addListener(fn) { mqListeners.push(fn); },
        removeEventListener() {},
      };
    },
    MutationObserver: class { observe() {} disconnect() {} },
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    EventSource: class { addEventListener() {} close() {} },
    Notification: class { static permission = "default"; },
    isSecureContext: true,
    get innerWidth() { return curW; },
    set innerWidth(v) { curW = v; },
    innerHeight: 844,
    CSS: { escape(s) { return String(s); }, supports() { return true; } },
    URL, URLSearchParams, Blob, Uint8Array, TextEncoder, atob, AbortController,
    crypto: { randomUUID() { return "mob-today-uuid"; } },
    performance: { now() { return fakeNow; } },
    requestAnimationFrame(fn) {
      if (!deferRafMode) { try { fn(fakeNow); } catch {} return 0; }
      const id = rafSeq++;
      rafQueue.push({ id, fn, canceled: false });
      return id;
    },
    cancelAnimationFrame(id) {
      for (const item of rafQueue) if (item.id === id) item.canceled = true;
    },
    setTimeout() { return 0; }, clearTimeout() {},
    setInterval() { return 0; }, clearInterval() {},
    queueMicrotask,
    addEventListener(type, fn) { if (!winListeners.has(type)) winListeners.set(type, []); winListeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = winListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatchEvent() {},
    Event, CustomEvent,
    HTMLDialogElement: { prototype: {} },
    getComputedStyle() { return { getPropertyValue() { return ""; } }; },
    getSelection() { return { isCollapsed: true, toString() { return ""; } }; },
    fetch: async (url, init = {}) => {
      const body = init?.body ? JSON.parse(init.body) : null;
      fetchCalls.push({ url: String(url), body });
      if (ctx.__failNextSay && String(url).includes("/api/super/say")) {
        ctx.__failNextSay = false;
        return {
          ok: false, status: 500, statusText: "Internal Error",
          headers: { get() { return "application/json"; } },
          json: async () => ({ error: "network failed" }),
        };
      }
      if (String(url).includes("/api/super/today")) {
        return {
          ok: true, status: 200, headers: { get() { return ""; } },
          json: async () => ctx.__todayPayload || { date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} },
        };
      }
      return { ok: true, status: 200, headers: { get() { return ""; } }, json: async () => ({ ok: true, entry: "e999" }) };
    },
  };
  ctx.window = ctx;
  ctx.globalThis = ctx;

  vm.runInNewContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  const expose = [
    "  globalThis.__mt = {",
    "    setState: (s) => { state = s; },",
    "    setSup: (s) => { sup = normSup(s); },",
    "    setExt: (e) => { ext = e || []; },",
    "    setView: (v) => { view = v; },",
    "    setBooted: (b) => { booted = !!b; },",
    "    setCachePreAuth: (v) => { cachePreAuth = !!v; },",
    "    getView: () => view,",
    "    getCurrent: () => current,",
    "    getExtCur: () => extCur,",
    "    getTodayActive: () => todayViewActive,",
    "    getMobDrawerOpen: () => mobDrawerOpen,",
    "    setMobDrawerOpen: (o, opts) => setMobileDrawerOpen(o, opts),",
    "    getActiveThreadRoot: () => activeThreadRoot,",
    "    getMobLast: () => store.get('mobLast', ''),",
    "    setMobLast: (v) => store.set('mobLast', v),",
    "    route: () => route(),",
    "    renderSide: () => renderSide(),",
    "    renderTodayView: (d) => renderTodayView(d),",
    "    renderTodayNeeds: () => renderTodayNeeds(),",
    "    collectTodayNeeds: () => collectTodayNeedsItems(),",
    "    resolveMobileColdLandingHash: () => resolveMobileColdLandingHash(),",
    "    enterTodayView: (d, o) => enterTodayView(d, o),",
    "    exitTodayView: (o) => exitTodayView(o),",
    "    sendSuper: (...a) => sendSuper(...a),",
    "    syncMobileHomeTopbar: () => syncMobileHomeTopbar(),",
    "    syncNotebookVisibility: (o) => syncNotebookVisibility(o),",
    "    syncVHConsumers: (v) => syncVHConsumers(v),",
    "    renderCollieHead: (r) => renderCollieHead(r),",
    "    chpAnchorBtnEl: () => chpAnchorBtnEl(),",
    "    isMobSheetCtrlOpen: () => isMobSheetCtrlOpen(),",
    "    isCollieHeadPopOpen: () => isCollieHeadPopOpen(),",
    "    getMobSheetStack: () => getMobSheetStack(),",
    "    pushMobSheetPage: (p, o) => pushMobSheetPage(p, o),",
    "    popMobSheetPage: (o) => popMobSheetPage(o),",
    "    setChpEngines: (list) => { chpEngines = list; chpEnginesLoaded = true; },",
    "    setPluginsPayload: (p) => { pluginsPayload = p; renderSidePluginPages(); },",
    "    setDesktopChpMenuOpen: (v) => { chpOpen = true; chpEngineMenuOpen = !!v; },",
    "    getChpEngineMenuOpen: () => chpEngineMenuOpen,",
    "    getCollieScroller: () => viewScroller('collie'),",
    "    onViewportResize: () => { syncSideOverlayMode(); },",
    "  };",
    "})();",
  ].join("\n");
  vm.runInNewContext(appSrc.replace(marker, expose), ctx, { filename: label });

  return {
    ctx, doc, getEl, fetchCalls, T: ctx.__mt,
    setNow(ms) { fakeNow = ms; },
    setDeferRAF(on) { deferRafMode = !!on; },
    flushRAF() {
      const batch = rafQueue.splice(0, rafQueue.length);
      for (const item of batch) if (!item.canceled) item.fn(fakeNow);
    },
    dispatchWin(type, ev = {}) {
      const e = { type, ...ev };
      for (const fn of (winListeners.get(type) || []).slice()) fn(e);
      return e;
    },
    setWidth(w) { curW = w; ctx.__mt.onViewportResize(); for (const fn of mqListeners) fn(); ctx.__mt.onViewportResize(); },
  };
}

const oneMachine = [{ id: "", name: "local", local: true, online: true }];
const ago = (mins) => new Date(Date.now() - mins * 60 * 1000).toISOString();
const daysAgo = (d) => new Date(Date.now() - d * 24 * 3600 * 1000).toISOString();

async function runAll() {
  for (const [label, srcPath] of [["web/app.js", process.argv[1]], ["docs/demo/app.js", process.argv[2]]]) {
    // ─── Case 1: Cold start with Today content lands on Today, hides notebook icon, keeps search ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.ctx.__todayPayload = {
        date: "2026-12-26", is_today: true,
        recent: [{ root_id: "e10", latest_id: "e11", title: "Mobile refactor", summary: "Running tests", time: "14:20", status: "active" }],
        done: [{ root_id: "e01", latest_id: "e02", title: "Release audit", summary: "Checks green", time: "10:15" }],
        remaining_timers: [], quiet: [], stats: { recent_count: 1, done_count: 1 },
      };
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [{ id: "e11", role: "collie", text: "Today summary ready", at: ago(10) }],
        topics: [{ root_id: "e10", latest_id: "e11", latest_at: ago(10), topic: "Mobile refactor", total_count: 2 }],
        workers: [], pending: [], todos: [], pinned: [],
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);

      assert.equal(E.T.getView(), "collie", label + ": cold start with Today content enters collie");
      assert.equal(E.T.getTodayActive(), true, label + ": cold start with Today content lands in Today view");
      assert.equal(E.ctx.location.hash, "#/collie?view=today", label + ": hash set to #/collie?view=today");
      assert.equal(E.getEl("#v-collie").classList.contains("is-mob-home-bar"), true, label + ": mobile home topbar active");
      assert.equal(E.getEl("#mob-drawer-btn").hidden, false, label + ": single dog-head drawer trigger visible");
      E.T.renderCollieHead({ status: "working", alive: true, model: "claude-opus-4-6", context: 32 });
      assert.equal(E.getEl("#mob-drawer-btn").classList.contains("has-ctx"), false, label + ": <70% context hides outer dog-head ring");
      assert.equal(E.getEl("#mob-drawer-btn").classList.contains("is-ctx-warn"), false, label + ": 32% context keeps ring hidden");
      assert.ok(E.getEl("#mob-drawer-dot").className.includes("is-thinking"), label + ": dog-head dot shows thinking pulse");
      E.T.renderCollieHead({ status: "idle", alive: true, model: "claude-opus-4-6", context: 69 });
      assert.equal(E.getEl("#mob-drawer-btn").classList.contains("is-ctx-warn"), false, label + ": 69% context keeps outer ring hidden");
      E.T.renderCollieHead({ status: "idle", alive: true, model: "claude-opus-4-6", context: 70 });
      assert.equal(E.getEl("#mob-drawer-btn").classList.contains("is-ctx-warn"), true, label + ": 70% context activates amber outer ring");
      assert.ok(E.getEl("#mob-drawer-dot").className.includes("is-warn"), label + ": >=70% context turns dog-head dot warn");
      E.T.renderCollieHead({ status: "idle", alive: true, model: "claude-opus-4-6", context: 84 });
      assert.equal(E.getEl("#mob-drawer-btn").classList.contains("is-ctx-warn"), true, label + ": 84% context keeps amber outer ring");
      assert.equal(E.getEl("#mob-sheet-ctx").textContent, "· 84%", label + ": bottom sheet master head mirrors context pct");
      assert.equal(E.getEl("#mob-sheet-ctx").classList.contains("is-warn"), true, label + ": bottom sheet master head highlights high context");
      assert.equal(E.getEl("#mob-home-seg").hidden, false, label + ": segmented Today/Chat capsule visible");
      assert.equal(E.getEl("#mob-seg-today").getAttribute("aria-selected"), "true", label + ": Today tab selected");
      assert.equal(E.getEl("#mob-seg-chat").getAttribute("aria-selected"), "false", label + ": Chat tab unselected");
      assert.equal(E.getEl("#open-notes-btn").hidden, true, label + ": Today state hides notebook (#open-notes-btn)");
      assert.equal(E.getEl("#super-search-btn").hidden, false, label + ": Today state keeps search (#super-search-btn)");

      // Switching to Main Chat via segmented control reveals #open-notes-btn.
      const chatTab = E.getEl("#mob-seg-chat");
      chatTab.dataset.mobSeg = "chat";
      E.getEl("#mob-home-seg").dispatch("click", { target: { closest: (s) => (s === "[data-mob-seg]" ? chatTab : null) } });
      assert.equal(E.T.getTodayActive(), false, label + ": clicking 主对话 exits Today");
      assert.equal(E.getEl("#mob-seg-chat").getAttribute("aria-selected"), "true", label + ": Chat tab selected");
      assert.equal(E.getEl("#open-notes-btn").hidden, false, label + ": Main Chat restores notebook button");
    }

    // ─── Case 2: Cold start pure relay fallback (stray pane / ext / shell, no Today content) -> directory list ───
    for (const [subLabel, setupFn] of [
      ["stray pane", (E) => { E.T.setState({ ok: true, agents: [{ pane_id: "stray:1", name: "claude-main", status: "working", is_agent: true, cwd: "/tmp/proj" }], shells: [], machines: oneMachine }); }],
      ["external live session", (E) => { E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine }); E.T.setExt([{ id: "ext-1", live: true, status: "working", kind: "codex", label: "CLI task" }]); }],
      ["terminal shell", (E) => { E.T.setState({ ok: true, agents: [], shells: [{ pane_id: "sh:1", is_agent: false, cwd: "/tmp/sh" }], machines: oneMachine }); }],
    ]) {
      const E = bootEnv(label, srcPath, { width: 390 });
      setupFn(E);
      E.T.setSup({
        router: { status: "asleep", alive: false },
        entries: [{ id: "e1", role: "collie", text: "Old message from last week", at: daysAgo(5) }],
        topics: [{ root_id: "e1", latest_id: "e1", latest_at: daysAgo(5), topic: "Old topic", closed: true }],
        workers: [], pending: [], todos: [], pinned: [], timers_count: 0,
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);

      assert.equal(E.T.getView(), null, label + " (" + subLabel + "): pure relay falls back to directory list (view=null)");
      assert.equal(E.doc.body.classList.contains("show-main"), false, label + " (" + subLabel + "): stays on sidebar directory home");
      assert.equal(E.T.getTodayActive(), false, label + " (" + subLabel + "): does not force Today view");
    }

    // ─── Case 3: Hot resume restores last visited route without bouncing to Today ───
    {
      const E = bootEnv(label, srcPath, { width: 390, storageInit: { "collie.mobLast": "#/p/stray:7" } });
      E.T.setState({ ok: true, agents: [{ pane_id: "stray:7", name: "dev-shell", status: "working", is_agent: true, cwd: "/tmp/p" }], shells: [], machines: oneMachine });
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [{ id: "e20", role: "collie", text: "Today note", at: ago(5) }],
        topics: [{ root_id: "e20", latest_id: "e20", latest_at: ago(5), topic: "Today work" }],
        workers: [], pending: [], todos: [], pinned: [],
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);

      assert.equal(E.T.getView(), "pane", label + ": hot resume restores stray pane view");
      assert.equal(E.T.getCurrent(), "stray:7", label + ": hot resume restores exact pane id");
      assert.equal(E.T.getTodayActive(), false, label + ": hot resume does not force Today");

      // Hot resume to main chat (#/collie) stays in main chat, not Today.
      const E2 = bootEnv(label, srcPath, { width: 390, storageInit: { "collie.mobLast": "#/collie" } });
      E2.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E2.T.setSup({
        router: { status: "idle", alive: true },
        entries: [{ id: "e21", role: "collie", text: "Main chat", at: ago(3) }],
        topics: [{ root_id: "e21", latest_id: "e21", latest_at: ago(3), topic: "Chat" }],
        workers: [], pending: [], todos: [], pinned: [],
      });
      E2.T.setBooted(false);
      E2.T.setView(undefined);
      E2.ctx.location.hash = "";
      E2.T.route();
      E2.T.setBooted(true);
      assert.equal(E2.T.getView(), "collie", label + ": hot resume restores collie");
      assert.equal(E2.T.getTodayActive(), false, label + ": hot resume to #/collie stays in Main Chat");
    }

    // ─── Case 4 & 5: BLOCKED stray in Needs-You + Short Inline (<=2) vs Complex Jump (去拍板) ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      const longBody = "第一段说明背景与发布范围。\n第二段补充回滚策略与监控指标。\n第三段列出依赖服务清单。\n第四段详细描述验收标准与窗口限制。";
      E.T.setState({
        ok: true,
        agents: [
          { pane_id: "stray:blk", name: "codex-fix", status: "blocked", is_agent: true, cwd: "/tmp/repo", updated: ago(2) },
        ],
        shells: [],
        machines: oneMachine,
      });
      E.T.setExt([
        { id: "ext-blk", live: true, status: "blocked", kind: "claude", label: "Refactor helper", cwd: "/tmp/ext", updated: ago(1) },
      ]);
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [
          { id: "e30", role: "collie", topic: "发版审批", text: "测试已全绿，是否现在发布 v0.9？", options: ["批准发布", "先等一下"], at: ago(4) },
          { id: "e31", role: "collie", topic: "方案选择", text: "有三个可选方案，请确认。", options: ["方案 A", "方案 B", "方案 C"], at: ago(3) },
          { id: "e32", role: "collie", topic: "复杂说明", text: longBody, options: ["继续", "取消"], at: ago(2) },
          { id: "e33", role: "collie", topic: "切模型", text: "额度已满，是否切换？", options: ["切到备用"], switch_options: [{ kind: "codex" }], at: ago(1) },
        ],
        pending: [
          { id: "e30", topic: "发版审批", summary: "测试已全绿，是否现在发布 v0.9？", options: ["批准发布", "先等一下"], at: ago(4) },
          { id: "e31", topic: "方案选择", summary: "有三个可选方案，请确认。", options: ["方案 A", "方案 B", "方案 C"], at: ago(3) },
          { id: "e32", topic: "复杂说明", summary: "多段审批说明", options: ["继续", "取消"], at: ago(2) },
          { id: "e33", topic: "切模型", summary: "额度已满，是否切换？", options: ["切到备用"], at: ago(1) },
        ],
        topics: [], workers: [], todos: [], pinned: [],
      });
      E.T.setBooted(true);
      E.T.setView("collie");
      E.T.enterTodayView("", { immediate: true });
      E.T.renderTodayView({ date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} });

      assert.equal(E.getEl("#td-sec-needs").hidden, false, label + ": #td-sec-needs visible when blocked stray or pending exists");
      const items = E.T.collectTodayNeeds();
      assert.equal(items.some((x) => x.kind === "stray-pane" && x.paneId === "stray:blk"), true, label + ": BLOCKED standalone stray pane exposed in Needs-You");
      assert.equal(items.some((x) => x.kind === "stray-ext" && x.extId === "ext-blk"), true, label + ": BLOCKED live external stray exposed in Needs-You");
      assert.equal(items.find((x) => x.entryId === "e30")?.kind, "pending-inline", label + ": <=2 short options renders inline");
      assert.equal(items.find((x) => x.entryId === "e31")?.kind, "pending-jump", label + ": >=3 options falls back to 去拍板");
      assert.equal(items.find((x) => x.entryId === "e32")?.kind, "pending-jump", label + ": multi-paragraph long explanation falls back to 去拍板");
      assert.equal(items.find((x) => x.entryId === "e33")?.kind, "pending-jump", label + ": switch_options card falls back to 去拍板");

      const needsHtml = E.getEl("#td-list-needs").innerHTML;
      assert.ok(needsHtml.includes('data-td-need-stray-pane="stray:blk"'), label + ": stray pane jump button rendered");
      assert.ok(needsHtml.includes('data-td-need-stray-ext="ext-blk"'), label + ": stray ext jump button rendered");
      assert.ok(needsHtml.includes('data-td-need-pick-id="e30"'), label + ": short inline option rendered for e30");
      assert.ok(!needsHtml.includes('data-td-need-pick-id="e31"'), label + ": no inline pick buttons for 3-option e31");
      assert.ok(needsHtml.includes('data-td-need-jump="e31"'), label + ": 去拍板 jump rendered for e31");
      assert.ok(needsHtml.includes('data-td-need-jump="e32"'), label + ": 去拍板 jump rendered for long card e32");
      assert.ok(needsHtml.includes('data-td-need-jump="e33"'), label + ": 去拍板 jump rendered for switch card e33");

      // Inline click settles e30 via pick:true without leaving Today view.
      const fakePickBtn = { dataset: { tdNeedPickId: "e30", tdNeedPickText: "批准发布" } };
      E.getEl("#today-pane").dispatch("click", {
        target: { closest: (s) => (s === "[data-td-need-pick-id]" ? fakePickBtn : null) },
      });
      await new Promise((r) => setImmediate(r));
      assert.equal(E.T.getTodayActive(), true, label + ": inline short-option pick stays inside Today view");
      assert.ok(E.fetchCalls.some((c) => c.url.includes("/api/super/say") && c.body?.pick === true && c.body?.text === "批准发布"), label + ": inline pick posts pick=true to /api/super/say");
      assert.equal(E.T.collectTodayNeeds().some((x) => x.entryId === "e30"), false, label + ": settled inline card disappears immediately");

      // Clicking BLOCKED stray pane navigates directly to #/p/stray:blk.
      const fakeStrayBtn = { dataset: { tdNeedStrayPane: "stray:blk" } };
      E.getEl("#today-pane").dispatch("click", {
        target: { closest: (s) => (s === "[data-td-need-stray-pane]" ? fakeStrayBtn : null) },
      });
      assert.equal(E.ctx.location.hash, "#/p/stray%3Ablk", label + ": clicking BLOCKED stray entry routes directly to its session");
    }

    // ─── Case 6: Bottom sheet open / unified counts / in-place accordion / layered Escape / desktop zero regression ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setState({
        ok: true,
        agents: [
          { pane_id: "w1", name: "claude-1", status: "working", is_agent: true, cwd: "/tmp" },
          { pane_id: "w2", name: "agy-1", status: "waiting", is_agent: true, cwd: "/tmp" },
          { pane_id: "w3", name: "fix-flaky-test", status: "working", is_agent: true, cwd: "/tmp" },
          { pane_id: "w4", name: "codex-idle", status: "idle", is_agent: true, cwd: "/tmp" },
        ],
        shells: [],
        machines: oneMachine,
      });
      E.T.setSup({
        router: { status: "idle", alive: true, kind: "claude", model: "claude-sonnet-4-6", context: 23, rotate_at: 70 },
        entries: [{ id: "e50", role: "collie", text: "Hi", at: ago(1) }],
        topics: [],
        workers: [{ name: "fix-flaky-test", pane_id: "w3", status: "working" }],
        pending: [], todos: [], pinned: [],
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);
      E.T.renderCollieHead();

      assert.equal(E.getEl("#mob-drawer-dot").hidden, false, label + ": dog-head dot lights up when background workers are running");
      assert.equal(E.getEl("#mob-drawer-cnt").hidden, false, label + ": running count shows beside dog-head trigger");
      assert.equal(E.getEl("#mob-drawer-cnt").textContent, "3", label + ": topbar dog-head count equals unified live busy count (3)");
      assert.equal(E.getEl("#mob-sheet-state").textContent, "3 个任务在跑", label + ": sheet master head agrees with topbar count (3 个任务在跑, not 1)");
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": tapping dog-head button opens mobile bottom sheet");
      assert.equal(E.getEl("#app").classList.contains("mob-drawer-open"), true, label + ": #app gets .mob-drawer-open");
      assert.equal(E.getEl(".main").inert, true, label + ": .main becomes inert while sheet is open");
      assert.equal(E.getEl("#mob-sheet-handle").hidden, false, label + ": bottom sheet drag handle revealed");
      assert.equal(E.getEl("#mob-sheet-head-btn").hidden, false, label + ": bottom sheet master head trigger revealed");
      assert.equal(E.getEl("#mob-drawer-close").hidden, false, label + ": sheet close button revealed");
      assert.equal(E.getEl("#side-full").getAttribute("role"), "dialog", label + ": sheet exposes dialog role");

      // Tapping sheet master head pushes Page 1 Collie subpage (zero floating popover, zero bottom sandwich, zero duplicate .pop-head).
      E.T.setChpEngines([{ kind: "claude", label: "Claude Code" }, { kind: "codex", label: "Codex" }]);
      E.getEl("#mob-sheet-head-btn").dispatch("click", { detail: 1 });
      assert.equal(E.T.isMobSheetCtrlOpen(), true, label + ": clicking sheet master head pushes Page 1 Collie view");
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie", label + ": sheet stack is [root, collie]");
      assert.equal(E.T.isCollieHeadPopOpen(), false, label + ": desktop floating #collie-head-pop stays closed on mobile");
      assert.equal(E.getEl("#mob-sheet-ctrl").hidden, false, label + ": #mob-sheet-ctrl revealed");
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-active"), true, label + ": #mob-sheet-ctrl has .is-active");
      assert.equal(E.getEl("#mob-sheet-pane-root").classList.contains("is-under"), true, label + ": Page 0 shifts to .is-under");
      assert.equal(E.getEl("#mob-sheet-back").hidden, false, label + ": Page 1 reveals back button");
      assert.equal(E.getEl("#mob-sheet-subtitle").textContent, "Collie", label + ": Page 1 header shows Collie");
      assert.equal(E.getEl("#mob-sheet-head-btn").getAttribute("aria-expanded"), "true", label + ": master head aria-expanded flips to true");
      const ctrlHtml = E.getEl("#mob-sheet-ctrl-inner").innerHTML;
      assert.ok(ctrlHtml.includes("chp-eng-sheet-row") && ctrlHtml.includes('data-sheet-push="engine"'), label + ": Page 1 renders push-slide engine disclosure row");
      assert.ok(!ctrlHtml.includes("chp-engine-menu"), label + ": Page 1 omits floating #chp-engine-menu dropdown");
      assert.ok(ctrlHtml.includes("pop-sec-models"), label + ": Page 1 renders model switcher");
      assert.ok(ctrlHtml.includes("pop-sec-ctx"), label + ": Page 1 renders context section");
      assert.ok(ctrlHtml.includes('data-sheet-push="maint"'), label + ": Page 1 renders push-slide maintenance entry row");
      assert.ok(!ctrlHtml.includes("pop-head"), label + ": Page 1 omits duplicate .pop-head avatar/name card");

      // Push Page 2 Engine picker -> pop via Escape -> Page 1 -> pop via Escape -> Page 0 -> close via Escape.
      E.T.pushMobSheetPage("engine");
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie>engine", label + ": stack pushes to Page 2 engine");
      assert.equal(E.getEl("#mob-sheet-sub2").hidden, false, label + ": #mob-sheet-sub2 revealed");
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-under"), true, label + ": Page 1 shifts to .is-under under Page 2");
      assert.ok(E.getEl("#mob-sheet-sub2-scroll").innerHTML.includes('data-sheet-engine-opt="codex"'), label + ": Page 2 lists engines cleanly");

      // Layered Escape: 1st pops Page 2 -> Page 1; 2nd pops Page 1 -> Page 0; 3rd closes sheet.
      let dragCanceled = 0;
      const origCancel = E.getEl(".side")._cancelSheetDrag;
      E.getEl(".side")._cancelSheetDrag = () => { dragCanceled++; if (origCancel) origCancel(); };
      E.doc.dispatch("keydown", { key: "Escape" });
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie", label + ": 1st Escape pops Page 2 back to Page 1");
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": 1st Escape keeps bottom sheet open");
      E.doc.dispatch("keydown", { key: "Escape" });
      assert.equal(E.T.isMobSheetCtrlOpen(), false, label + ": 2nd Escape pops Page 1 back to Page 0");
      assert.equal(E.T.getMobSheetStack().join(">"), "root", label + ": stack returns to [root]");
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": 2nd Escape keeps bottom sheet open");
      assert.equal(E.getEl("#mob-sheet-head-btn").getAttribute("aria-expanded"), "false", label + ": master head aria-expanded resets to false");
      E.doc.dispatch("keydown", { key: "Escape" });
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": 3rd Escape closes mobile bottom sheet");
      assert.equal(dragCanceled, 1, label + ": non-drag Escape close cancels active sheet drag to prevent stale inline transform");
      assert.equal(E.getEl(".main").inert, false, label + ": .main inert cleared on close");
      assert.equal(E.T.getTodayActive(), true, label + ": Escape on open sheet does not exit Today");

      // Re-open sheet + Page 1 + Page 2 maint, then tapping drag handle closes and resets stack to Page 0.
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      E.getEl("#mob-sheet-head-btn").dispatch("click", { detail: 1 });
      E.T.pushMobSheetPage("maint");
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie>maint");
      assert.ok(E.getEl("#mob-sheet-sub2-scroll").innerHTML.includes('data-chp-maint="router-restart"'), label + ": Page 2 maint renders maintenance actions");
      E.getEl("#mob-sheet-handle").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": tapping drag handle closes bottom sheet");
      assert.equal(E.T.isMobSheetCtrlOpen(), false, label + ": closing bottom sheet resets Collie inline state");
      assert.equal(E.T.getMobSheetStack().join(">"), "root", label + ": closing bottom sheet resets stack back to Page 0");
      assert.equal(E.getEl(".main").inert, false, label + ": .main inert cleared on handle close");

      // Re-open sheet, push Plugin pages subpage -> pop via #mob-sheet-back -> closes cleanly on scrim tap.
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      E.T.setPluginsPayload({
        plugins: [
          { id: "p1", name: "Dash", kind: "service", state: "connected", enabled: true, capabilities: { start: true }, web_proxy_url: "/plugins/p1/" },
          { id: "p2", name: "Docs", kind: "service", state: "connected", enabled: true, capabilities: { start: true }, web_proxy_url: "/plugins/p2/" },
          { id: "p3", name: "Ops", kind: "service", state: "connected", enabled: true, capabilities: { start: true }, web_proxy_url: "/plugins/p3/" },
        ],
      });
      E.T.pushMobSheetPage("plugins");
      assert.equal(E.T.getMobSheetStack().join(">"), "root>plugins", label + ": Plugin pages pushes directly from root");
      assert.ok(E.getEl("#mob-sheet-sub2-scroll").innerHTML.includes("mob-spp-manage-link"), label + ": Plugin pages subpage renders manage link");
      E.getEl("#mob-sheet-back").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobSheetStack().join(">"), "root", label + ": clicking #mob-sheet-back pops back to Page 0");
      E.getEl("#mob-drawer-scrim").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": scrim tap closes mobile bottom sheet");

      // Re-open sheet then resize to desktop (>760px) -> auto-cleans sheet and restores desktop Today topbar.
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), true);
      E.setWidth(1280);
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": desktop resize closes mobile sheet");
      assert.equal(E.getEl("#mob-sheet-handle").hidden, true, label + ": desktop hides sheet handle");
      assert.equal(E.getEl("#mob-sheet-head-btn").hidden, true, label + ": desktop hides sheet master head");
      assert.equal(E.T.chpAnchorBtnEl(), E.getEl("#collie-head-btn"), label + ": desktop anchors popover to #collie-head-btn");
      assert.equal(E.getEl("#v-collie").classList.contains("is-mob-home-bar"), false, label + ": desktop removes .is-mob-home-bar");
      assert.equal(E.getEl("#open-notes-btn").hidden, false, label + ": desktop keeps #open-notes-btn visible");
    }

    // ─── Case 7: Sending message from Today exits into Main Chat & scrolls to bottom ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.setSup({ router: { status: "idle", alive: true }, entries: [{ id: "e60", role: "collie", text: "Morning", at: ago(5) }], topics: [], workers: [], pending: [], todos: [], pinned: [] });
      E.T.setBooted(true);
      E.T.setView("collie");
      E.T.enterTodayView("", { immediate: true });
      const sc = E.T.getCollieScroller();
      sc.clientHeight = 400;
      sc.scrollHeight = 1400;
      sc.scrollTop = 0;

      await E.T.sendSuper("帮我查一下今天构建状态", null, false, "cid-today-1");
      assert.equal(E.T.getTodayActive(), false, label + ": sending from Today exits Today into Main Chat");
      assert.equal(E.ctx.location.hash, "#/collie", label + ": sending from Today updates hash to #/collie");
      assert.equal(E.getEl("#v-collie").classList.contains("is-today-view"), false, label + ": .is-today-view removed");
      assert.equal(sc.scrollTop, 1000, label + ": main chat scroller lands at bottom after sending from Today");
    }

    // ─── Regression P1-1: Inline pick error rollback clears busyReplyOpts BEFORE re-rendering ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [{ id: "e80", role: "collie", topic: "发版确认", text: "测试全绿，是否现在发布？", options: ["批准发布", "先等一下"], at: ago(2) }],
        pending: [{ id: "e80", topic: "发版确认", summary: "测试全绿，是否现在发布？", options: ["批准发布", "先等一下"], at: ago(2) }],
        topics: [], workers: [], todos: [], pinned: [],
      });
      E.T.setBooted(true);
      E.T.setView("collie");
      E.T.enterTodayView("", { immediate: true });
      E.T.renderTodayView({ date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} });

      E.ctx.__failNextSay = true;
      const fakePickBtn = { dataset: { tdNeedPickId: "e80", tdNeedPickText: "批准发布" } };
      E.getEl("#today-pane").dispatch("click", {
        target: { closest: (s) => (s === "[data-td-need-pick-id]" ? fakePickBtn : null) },
      });
      await new Promise((r) => setImmediate(r));
      await new Promise((r) => setImmediate(r));

      const afterFail = E.T.collectTodayNeeds().find((x) => x.entryId === "e80");
      assert.ok(afterFail, label + ": P1-1 rollback restores card e80");
      assert.equal(afterFail.busy, false, label + ": P1-1 rollback clears busy state");
      const htmlAfterFail = E.getEl("#td-list-needs").innerHTML;
      assert.ok(htmlAfterFail.includes('data-td-need-pick-id="e80"'), label + ": P1-1 restored button rendered");
      assert.ok(!htmlAfterFail.includes(" disabled>"), label + ": P1-1 restored .td-need-opt button is NOT stuck disabled");

      // Second click after rollback succeeds cleanly.
      E.getEl("#today-pane").dispatch("click", {
        target: { closest: (s) => (s === "[data-td-need-pick-id]" ? fakePickBtn : null) },
      });
      await new Promise((r) => setImmediate(r));
      assert.equal(E.T.collectTodayNeeds().some((x) => x.entryId === "e80"), false, label + ": P1-1 retry click succeeds after rollback");
    }

    // ─── Regression P1-2: Unloaded/off-window pending (e == null) MUST NOT render inline buttons ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [], // e81 is outside the loaded chat window (e == null)
        pending: [{ id: "e81", topic: "历史切档审批", summary: "额度不足，请切换模型", options: ["切到备用", "取消"], at: ago(12) }],
        topics: [], workers: [], todos: [], pinned: [],
      });
      E.T.setBooted(true);
      E.T.setView("collie");
      E.T.enterTodayView("", { immediate: true });
      E.T.renderTodayView({ date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} });

      const item = E.T.collectTodayNeeds().find((x) => x.entryId === "e81");
      assert.ok(item, label + ": P1-2 unloaded pending still surfaces in Needs-You");
      assert.equal(item.kind, "pending-jump", label + ": P1-2 e == null forces pending-jump (去拍板) instead of inline");
      const html = E.getEl("#td-list-needs").innerHTML;
      assert.ok(!html.includes('data-td-need-pick-id="e81"'), label + ": P1-2 no inline pick button when entry body is unloaded");
      assert.ok(html.includes('data-td-need-jump="e81"'), label + ": P1-2 renders 去拍板 jump for unloaded entry");
    }

    // ─── Regression P1-3: Cached Today re-entry updates #td-empty, #td-paw-foot, and #td-date-sub when needsCount changes ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      const cachedEmptyPayload = { date: "2026-12-26", is_today: true, recent: [], done: [], remaining_timers: [], quiet: [], stats: {} };
      const cachedWrappedPayload = {
        date: "2026-12-26", is_today: true, recent: [],
        done: [{ root_id: "e90", latest_id: "e90", title: "Audit", summary: "Done", time: "10:00" }],
        remaining_timers: [], quiet: [], stats: { done_count: 1, wrapped_up: true },
      };
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.setSup({ router: { status: "idle", alive: true }, entries: [], pending: [], topics: [], workers: [], todos: [], pinned: [] });
      E.T.setBooted(true);
      E.T.setView("collie");
      E.T.enterTodayView("", { immediate: true });

      // 1) Empty Today -> #td-empty visible, #td-sec-needs hidden.
      E.T.renderTodayView(cachedEmptyPayload);
      assert.equal(E.getEl("#td-empty").hidden, false, label + ": P1-3 empty Today shows #td-empty");
      assert.equal(E.getEl("#td-sec-needs").hidden, true, label + ": P1-3 empty Today hides #td-sec-needs");

      // Exit Today, new BLOCKED stray arrives, re-enter Today and render the EXACT same cached payload!
      E.T.exitTodayView({ immediate: true });
      E.T.setState({ ok: true, agents: [{ pane_id: "stray:new", name: "patch-bot", status: "blocked", is_agent: true, cwd: "/tmp/p", updated: ago(1) }], shells: [], machines: oneMachine });
      E.T.enterTodayView("", { immediate: true });
      E.T.renderTodayView(cachedEmptyPayload);
      assert.equal(E.getEl("#td-sec-needs").hidden, false, label + ": P1-3 re-entry reveals #td-sec-needs");
      assert.equal(E.getEl("#td-empty").hidden, true, label + ": P1-3 re-entry hides stale #td-empty");
      assert.ok(E.getEl("#td-date-sub").innerHTML.includes("需要你"), label + ": P1-3 re-entry updates #td-date-sub with subNeeds");

      // 2) Wrapped-up Today -> 0 needs shows #td-paw-foot; then need arrives with same cached payload -> hides #td-paw-foot!
      E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      E.T.renderTodayView(cachedWrappedPayload);
      assert.equal(E.getEl("#td-paw-foot").hidden, false, label + ": P1-3 wrapped Today with 0 needs shows #td-paw-foot");
      E.T.exitTodayView({ immediate: true });
      E.T.setState({ ok: true, agents: [{ pane_id: "stray:new2", name: "patch-bot2", status: "blocked", is_agent: true, cwd: "/tmp/p", updated: ago(1) }], shells: [], machines: oneMachine });
      E.T.enterTodayView("", { immediate: true });
      E.T.renderTodayView(cachedWrappedPayload);
      assert.equal(E.getEl("#td-sec-needs").hidden, false, label + ": P1-3 wrapped re-entry reveals #td-sec-needs");
      assert.equal(E.getEl("#td-paw-foot").hidden, true, label + ": P1-3 wrapped re-entry hides stale #td-paw-foot");
      assert.ok(E.getEl("#td-date-sub").innerHTML.includes("需要你"), label + ": P1-3 wrapped re-entry updates #td-date-sub");
    }

    // ─── Regression P1-4 & P2-5: Slow /api/state #/p/ hot resume, malformed mobLast, SWR cachePreAuth pure relay, and .side --vh sync ───
    {
      // 4a) Slow /api/state (!state.ok, empty agents/shells) MUST preserve #/p/ hot resume and NOT overwrite mobLast.
      const E = bootEnv(label, srcPath, { width: 390, storageInit: { "collie.mobLast": "#/p/slow-pane%3A1" } });
      E.T.setState({ ok: false, agents: [], shells: [], machines: [] });
      E.T.setSup({
        router: { status: "idle", alive: true },
        entries: [{ id: "e91", role: "collie", text: "Today active", at: ago(2) }],
        topics: [{ root_id: "e91", latest_id: "e91", latest_at: ago(2), topic: "Active" }],
        workers: [], pending: [], todos: [], pinned: [],
      });
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);
      assert.equal(E.T.getView(), "pane", label + ": P1-4 slow /api/state preserves pane hot resume");
      assert.equal(E.T.getCurrent(), "slow-pane:1", label + ": P1-4 slow /api/state decodes exact pane id");
      assert.equal(E.T.getMobLast(), "#/p/slow-pane%3A1", label + ": P1-4 slow /api/state does NOT overwrite mobLast");

      // 4b) Malformed percent-encoded mobLast MUST NOT throw URIError.
      for (const badHash of ["#/p/%E0%A4%A", "#/x/%ZZ", "#/h/%"]) {
        const Ebad = bootEnv(label, srcPath, { width: 390, storageInit: { "collie.mobLast": badHash } });
        Ebad.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
        Ebad.T.setSup({ router: { status: "idle", alive: true }, entries: [{ id: "e92", role: "collie", text: "Hi", at: ago(1) }], topics: [], workers: [], pending: [], todos: [], pinned: [] });
        Ebad.T.setBooted(false);
        Ebad.T.setView(undefined);
        Ebad.ctx.location.hash = "";
        assert.doesNotThrow(() => Ebad.T.route(), label + ": P1-4 malformed mobLast " + badHash + " never throws URIError");
        assert.equal(Ebad.T.getView(), "collie", label + ": P1-4 malformed mobLast falls back cleanly");
      }

      // 4c) SWR cachePreAuth with empty Today and no cached ext MUST stay on directory list and NOT clobber mobLast.
      const Eswr = bootEnv(label, srcPath, { width: 390 });
      Eswr.T.setCachePreAuth(true);
      Eswr.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
      Eswr.T.setExt([]); // snapCache does not persist ext
      Eswr.T.setSup({
        router: { status: "asleep", alive: false },
        entries: [{ id: "e93", role: "collie", text: "Old msg", at: daysAgo(4) }],
        topics: [{ root_id: "e93", latest_id: "e93", latest_at: daysAgo(4), topic: "Old", closed: true }],
        workers: [], pending: [], todos: [], pinned: [], timers_count: 0,
      });
      Eswr.T.setBooted(false);
      Eswr.T.setView(undefined);
      Eswr.ctx.location.hash = "";
      Eswr.T.route();
      Eswr.T.setBooted(true);
      assert.equal(Eswr.T.getView(), null, label + ": P1-4 SWR pre-auth with empty Today stays on directory list (no premature Today bounce)");
      assert.equal(Eswr.T.getMobLast(), "", label + ": P1-4 SWR pre-auth does not write mobLast");
      // Once live external session loads and cachePreAuth clears, adaptive landing confirms relay fallback ("").
      Eswr.T.setCachePreAuth(false);
      Eswr.T.setExt([{ id: "ext-live-1", live: true, status: "working", kind: "codex", label: "CLI relay" }]);
      assert.equal(Eswr.T.resolveMobileColdLandingHash(), "", label + ": P1-4 post-auth with live external session stays on directory list");

      // P2-5) syncVHConsumers writes live --vh directly onto .side (which does not inherit @property --vh).
      Eswr.T.syncVHConsumers("812px");
      assert.equal(Eswr.getEl(".side").style.getPropertyValue("--vh"), "812px", label + ": P2-5 syncVHConsumers pushes --vh onto .side");
    }

    // ─── Regression: Mobile sheet dropdown touch tap slop, Text-node targets, rapid toggle, and live SSE preservation ───
    {
      const E = bootEnv(label, srcPath, { width: 390 });
      E.T.setState({
        ok: true,
        agents: [
          { pane_id: "p1", name: "w-1", status: "working", kind: "codex", is_agent: true, cwd: "/tmp/p", updated: ago(1) },
          { pane_id: "p2", name: "w-2", status: "working", kind: "codex", is_agent: true, cwd: "/tmp/p", updated: ago(1) },
        ],
        shells: [{ pane_id: "s1", name: "sh-1", cwd: "/tmp/p" }],
        machines: oneMachine,
      });
      const regSup = {
        router: {
          kind: "custom-eng", alive: true, status: "working", model: "model-alpha-high",
          effort: "high", context: 21, context_used: 210000, context_window: 1000000, rotate_at: 75,
        },
        entries: [{ id: "e101", role: "collie", text: "Running tasks", at: ago(1) }],
        topics: [{ root_id: "e101", latest_id: "e101", latest_at: ago(1), topic: "Build check" }],
        workers: [
          { name: "w-1", pane_id: "p1", status: "working", kind: "codex" },
          { name: "w-2", pane_id: "p2", status: "working", kind: "codex" },
        ],
        pending: [], todos: [], pinned: [], timers_count: 0,
      };
      E.T.setSup(regSup);
      E.T.setBooted(false);
      E.T.setView(undefined);
      E.ctx.location.hash = "";
      E.T.route();
      E.T.setBooted(true);
      E.T.renderCollieHead();

      // Open mobile bottom sheet.
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": sheet opened for touch-dropdown regression");
      assert.equal(E.getEl("#toasts").classList.contains("is-mob-sheet-top"), true, label + ": open sheet shifts #toasts into top safe scrim gap");

      // 1) Touch tap jitter (8px downward roll, <9px tapControl slop) on interactive <summary> inside #mob-sheet-root-scroll must NOT call preventDefault or start drag;
      //    at 9px (below iOS UIKit's ~10pt scroll recognition line), deliberate drag claims cleanly before UIScrollView takes over.
      const rootScroll = E.getEl("#mob-sheet-root-scroll");
      rootScroll.scrollTop = 0;
      const summaryNode = makeEl("live-summary", "SUMMARY");
      summaryNode.nodeType = 1;
      summaryNode.parentElement = rootScroll;
      summaryNode.closest = (sel) => (sel.includes("summary") ? summaryNode : null);
      const summaryText = { nodeType: 3, parentElement: summaryNode };
      rootScroll.dispatch("touchstart", { target: summaryText, touches: [{ clientX: 160, clientY: 260 }] });
      const mvTap8 = rootScroll.dispatch("touchmove", { target: summaryText, cancelable: true, touches: [{ clientX: 160, clientY: 268 }] });
      assert.equal(mvTap8.defaultPrevented, false, label + ": 8px downward thumb jitter on #live-group > summary must NOT preventDefault");
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), false, label + ": 8px thumb jitter on summary must NOT enter sheet drag");
      rootScroll.dispatch("touchend", { target: summaryText, touches: [] });

      // 1b) Uncancelable touchmove (native UIScrollView already took over) must yield immediately without double-moving.
      rootScroll.scrollTop = 0;
      rootScroll.dispatch("touchstart", { target: summaryText, touches: [{ clientX: 160, clientY: 260 }] });
      const mvUncancelable = rootScroll.dispatch("touchmove", { target: summaryText, cancelable: false, touches: [{ clientX: 160, clientY: 290 }] });
      assert.equal(mvUncancelable.defaultPrevented, false, label + ": uncancelable touchmove must yield to native scroll");
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), false, label + ": uncancelable touchmove must not enter .is-dragging");
      rootScroll.dispatch("touchend", { target: summaryText, touches: [] });

      // 1c) iOS negative rubber-band overscroll (scrollTop < -0.5) must not arm or enter sheet drag.
      const negScroller = makeEl("neg-scroller", "DIV");
      negScroller.nodeType = 1;
      negScroller.parentElement = rootScroll;
      Object.defineProperty(negScroller, "scrollTop", { value: -6, writable: true, configurable: true });
      rootScroll.dispatch("touchstart", { target: negScroller, touches: [{ clientX: 160, clientY: 260 }] });
      const mvNeg = rootScroll.dispatch("touchmove", { target: negScroller, cancelable: true, touches: [{ clientX: 160, clientY: 320 }] });
      assert.equal(mvNeg.defaultPrevented, false, label + ": negative iOS overscroll (scrollTop < -0.5) must not hijack touchmove");
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), false, label + ": negative iOS overscroll must not enter .is-dragging");
      rootScroll.dispatch("touchend", { target: negScroller, touches: [] });

      // 1d) Deliberate 9px pull on interactive control in Page 0 enters drag cleanly before UIKit ~10pt scroll line.
      rootScroll.scrollTop = 0;
      rootScroll.dispatch("touchstart", { target: summaryText, touches: [{ clientX: 160, clientY: 260 }] });
      const mvPull9 = rootScroll.dispatch("touchmove", { target: summaryText, cancelable: true, touches: [{ clientX: 160, clientY: 269 }] });
      assert.equal(mvPull9.defaultPrevented, true, label + ": 9px pull on summary claims drag before iOS ~10pt scroll threshold");
      rootScroll.dispatch("touchend", { target: summaryText, touches: [] });

      // 2) Small 5px downward drift on plain scroll content must NOT preventDefault before 8px drag activation.
      const plainRow = makeEl("plain-row", "DIV");
      plainRow.nodeType = 1;
      plainRow.parentElement = rootScroll;
      rootScroll.dispatch("touchstart", { target: plainRow, touches: [{ clientX: 160, clientY: 260 }] });
      const mvPlain5 = rootScroll.dispatch("touchmove", { target: plainRow, cancelable: true, touches: [{ clientX: 160, clientY: 265 }] });
      assert.equal(mvPlain5.defaultPrevented, false, label + ": 5px drift before 8px threshold must NOT preventDefault");
      rootScroll.dispatch("touchend", { target: plainRow, touches: [] });

      // 3) #mob-sheet-head-btn: light tap (<9px) does NOT preventDefault or start drag; deliberate pull (>=9px) drags and dismisses cleanly; child lostpointercapture never aborts drag.
      const sideHead = E.getEl(".side .side-head");
      const headBtn = E.getEl("#mob-sheet-head-btn");
      headBtn.id = "mob-sheet-head-btn";
      headBtn.nodeType = 1;
      headBtn.closest = (sel) => (sel.includes("button") ? headBtn : null);
      const headBtnText = { nodeType: 3, parentElement: headBtn };
      sideHead.dispatch("touchstart", { target: headBtnText, touches: [{ clientX: 120, clientY: 140 }] });
      const mvHeadTap6 = sideHead.dispatch("touchmove", { target: headBtnText, cancelable: true, touches: [{ clientX: 120, clientY: 146 }] });
      assert.equal(mvHeadTap6.defaultPrevented, false, label + ": 6px light tap jitter on #mob-sheet-head-btn does NOT preventDefault");
      const mvHeadPull12 = sideHead.dispatch("touchmove", { target: headBtnText, cancelable: true, touches: [{ clientX: 120, clientY: 152 }] });
      assert.equal(mvHeadPull12.defaultPrevented, true, label + ": >=9px downward pull on #mob-sheet-head-btn engages sheet drag");
      sideHead.dispatch("touchend", { target: headBtnText, touches: [] });

      // Child lostpointercapture bubbling to #mob-sheet-handle must NOT abort drag.
      const handleEl = E.getEl("#mob-sheet-handle");
      const fakePill = makeEl("pill", "SPAN");
      handleEl.dispatch("pointerdown", { target: handleEl, pointerId: 7, pointerType: "touch", clientX: 195, clientY: 140 });
      handleEl.dispatch("pointermove", { target: handleEl, pointerId: 7, pointerType: "touch", clientX: 195, clientY: 165 });
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), true, label + ": dragging grabber enters .is-dragging");
      handleEl.dispatch("lostpointercapture", { target: fakePill, pointerId: 7 });
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), true, label + ": bubbled child lostpointercapture never aborts grabber drag");
      handleEl.dispatch("pointermove", { target: handleEl, pointerId: 7, pointerType: "touch", clientX: 195, clientY: 320 });
      handleEl.dispatch("pointerup", { target: handleEl, pointerId: 7, pointerType: "touch", clientX: 195, clientY: 320 });
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": grabber pull dismisses sheet even after child lostpointercapture");

      // Re-open sheet for push/pop, SSE preservation, Page 1 pull non-dismiss, and click-through checks.
      E.getEl("#mob-drawer-btn").dispatch("click", { detail: 1 });
      assert.equal(E.T.getMobDrawerOpen(), true);

      // 4) Push -> Back -> rapid re-push must toggle synchronously with zero hidden/open mismatch.
      headBtn.dispatch("click", { detail: 1 });
      assert.equal(E.T.isMobSheetCtrlOpen(), true);
      assert.equal(E.getEl("#mob-sheet-ctrl").hidden, false);
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-active"), true);
      assert.equal(E.getEl(".side").classList.contains("is-ctrl-open"), true);

      E.getEl("#mob-sheet-back").dispatch("click", { detail: 1 });
      assert.equal(E.T.isMobSheetCtrlOpen(), false, label + ": clicking #mob-sheet-back pops Page 1");
      assert.equal(E.getEl("#mob-sheet-ctrl").hidden, true, label + ": pop hides #mob-sheet-ctrl cleanly");
      assert.equal(E.getEl(".side").classList.contains("is-ctrl-open"), false);

      headBtn.dispatch("click", { detail: 1 });
      assert.equal(E.T.isMobSheetCtrlOpen(), true, label + ": rapid re-push keeps Page 1 cleanly active");
      assert.equal(E.getEl("#mob-sheet-ctrl").hidden, false);

      // 5) Page 1 content pull-from-top must NEVER dismiss the bottom sheet.
      const ctrlClip = E.getEl("#mob-sheet-ctrl-clip");
      ctrlClip.scrollTop = 0;
      const modelRow = makeEl("model-row", "BUTTON");
      modelRow.nodeType = 1;
      modelRow.parentElement = ctrlClip;
      ctrlClip.dispatch("touchstart", { target: modelRow, touches: [{ clientX: 180, clientY: 260 }] });
      const mvSub = ctrlClip.dispatch("touchmove", { target: modelRow, cancelable: true, touches: [{ clientX: 180, clientY: 460 }] });
      assert.equal(mvSub.defaultPrevented, false, label + ": Page 1 content pull must not hijack sheet pull");
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), false, label + ": Page 1 content pull never enters .is-dragging");
      ctrlClip.dispatch("touchend", { target: modelRow, touches: [] });
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": Page 1 content pull keeps sheet open");

      // 6) Live SSE router/worker updates while Page 1 is open must preserve open state and update live pct without clearing.
      for (const pct of [22, 24, 27]) {
        regSup.router = { ...regSup.router, context: pct, context_used: pct * 10000 };
        E.T.setSup(regSup);
        E.T.renderCollieHead();
        assert.equal(E.T.isMobSheetCtrlOpen(), true, label + ": SSE tick " + pct + "% keeps Page 1 open");
        assert.equal(E.getEl("#mob-sheet-ctrl").hidden, false, label + ": SSE tick " + pct + "% keeps #mob-sheet-ctrl visible");
        assert.equal(E.getEl("#mob-sheet-head-btn").getAttribute("aria-expanded"), "true", label + ": SSE tick keeps aria-expanded=true");
        assert.ok(E.getEl("#mob-sheet-ctrl-inner").innerHTML.includes(pct + "%"), label + ": SSE tick updates Page 1 pct to " + pct + "%");
      }

      // 7) Left-edge swipe right on Page 1:
      //    7a) iOS Safari 0-20px system bezel MUST NOT arm or hijack edge swipe.
      const stageEl = E.getEl("#mob-sheet-stage");
      E.setNow(2000);
      stageEl.dispatch("touchstart", { target: stageEl, touches: [{ clientX: 12, clientY: 320 }] });
      const mvBezel = stageEl.dispatch("touchmove", { target: stageEl, cancelable: true, touches: [{ clientX: 180, clientY: 322 }] });
      assert.equal(mvBezel.defaultPrevented, false, label + ": P1-1 0-20px iOS system bezel yields without hijacking");
      stageEl.dispatch("touchend", { target: stageEl, touches: [] });
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie", label + ": P1-1 0-20px swipe leaves stack untouched");

      //    7b) P2 stale velocity: fast 60px swipe (< 28% width) followed by 200ms hold pause (>110ms) clears stale velocity and MUST NOT pop.
      E.setNow(2200);
      stageEl.dispatch("touchstart", { target: stageEl, touches: [{ clientX: 28, clientY: 320 }] });
      E.setNow(2220);
      stageEl.dispatch("touchmove", { target: stageEl, cancelable: true, touches: [{ clientX: 88, clientY: 322 }] });
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), true, label + ": safe 22-64px left strip enters edge drag");
      E.setNow(2450); // finger paused 230ms before release
      stageEl.dispatch("touchend", { target: stageEl, touches: [] });
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), false, label + ": pause release clears .is-edge-dragging");
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie", label + ": P2 stale velocity after pause does NOT falsely pop");

      //    7c) P1-1 cancelable===false yields & clears inline styles cleanly.
      E.setNow(2600);
      stageEl.dispatch("touchstart", { target: stageEl, touches: [{ clientX: 28, clientY: 320 }] });
      E.setNow(2616);
      stageEl.dispatch("touchmove", { target: stageEl, cancelable: true, touches: [{ clientX: 70, clientY: 322 }] });
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), true);
      stageEl.dispatch("touchmove", { target: stageEl, cancelable: false, touches: [{ clientX: 110, clientY: 322 }] });
      assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), false, label + ": P1-1 cancelable=false clears .is-edge-dragging");
      assert.equal(E.getEl("#mob-sheet-ctrl").style.transform, "", label + ": P1-1 cancelable=false clears inline transform");
      stageEl.dispatch("touchend", { target: stageEl, touches: [] });

      //    7d) P1-1 blur / visibilitychange / _cancelSheetDrag abort mid-drag edge swipe cleanly.
      for (const [abortName, triggerAbort] of [
        ["window blur", () => E.dispatchWin("blur")],
        ["visibilitychange hidden", () => { E.doc.hidden = true; E.doc.dispatch("visibilitychange"); E.doc.hidden = false; }],
        ["_cancelSheetDrag", () => E.getEl(".side")._cancelSheetDrag()],
      ]) {
        E.setNow(2800);
        stageEl.dispatch("touchstart", { target: stageEl, touches: [{ clientX: 30, clientY: 320 }] });
        E.setNow(2816);
        stageEl.dispatch("touchmove", { target: stageEl, cancelable: true, touches: [{ clientX: 86, clientY: 321 }] });
        assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), true, label + ": " + abortName + " pre-abort active");
        triggerAbort();
        assert.equal(E.getEl("#mob-sheet-ctrl").classList.contains("is-edge-dragging"), false, label + ": P1-1 " + abortName + " clears .is-edge-dragging");
        assert.equal(E.getEl("#mob-sheet-ctrl").style.transform, "", label + ": P1-1 " + abortName + " clears inline transform");
        assert.equal(E.getEl("#mob-sheet-pane-root").style.opacity, "", label + ": P1-1 " + abortName + " clears under-pane opacity");
        stageEl.dispatch("touchend", { target: stageEl, touches: [] });
      }

      //    7e) Valid swipe right from safe strip (28px -> 190px) pops Page 1 back to Page 0 cleanly.
      E.setNow(3000);
      stageEl.dispatch("touchstart", { target: stageEl, touches: [{ clientX: 28, clientY: 320 }] });
      E.setNow(3024);
      const mvEdge = stageEl.dispatch("touchmove", { target: stageEl, cancelable: true, touches: [{ clientX: 190, clientY: 324 }] });
      assert.equal(mvEdge.defaultPrevented, true, label + ": left-edge swipe right (28px) claims horizontal pop gesture");
      E.setNow(3040);
      stageEl.dispatch("touchend", { target: stageEl, touches: [] });
      assert.equal(E.T.getMobSheetStack().join(">"), "root", label + ": left-edge swipe right pops Page 1 back to Page 0");
      assert.equal(E.T.getMobDrawerOpen(), true, label + ": left-edge swipe back keeps bottom sheet open");

      //    7f) P1-2: setMobSheetPaneInert blurs active descendant BEFORE setting aria-hidden="true".
      const rootPane = E.getEl("#mob-sheet-pane-root");
      const rootChild = makeEl("root-focus-child", "BUTTON");
      let blurBeforeAriaHidden = false;
      rootChild.blur = () => {
        blurBeforeAriaHidden = rootPane.getAttribute("aria-hidden") !== "true";
        E.doc.activeElement = E.doc.body;
      };
      rootPane.contains = (n) => n === rootPane || n === rootChild;
      E.doc.activeElement = rootChild;
      E.T.pushMobSheetPage("collie");
      assert.equal(blurBeforeAriaHidden, true, label + ": P1-2 descendant blurred BEFORE pane receives aria-hidden=true");
      assert.equal(rootPane.getAttribute("aria-hidden"), "true", label + ": P1-2 root pane marked aria-hidden=true after blur");

      //    7g) P1-2: Keyboard selection of [data-sheet-engine-opt] (detail===0) pops to Page 1 and restores focus to live Page 1 control.
      E.T.setChpEngines([{ kind: "claude", label: "Claude Code" }, { kind: "codex", label: "Codex" }]);
      E.T.pushMobSheetPage("engine");
      const sub2El = E.getEl("#mob-sheet-sub2");
      const engOptBtn = makeEl("eng-codex", "BUTTON");
      engOptBtn.dataset.sheetEngineOpt = "codex";
      engOptBtn.closest = (sel) => (sel === "[data-sheet-engine-opt]" ? engOptBtn : null);
      sub2El.contains = (n) => n === sub2El || n === engOptBtn;
      const confirmBtn = makeEl("eng-confirm", "BUTTON");
      let confirmFocused = false;
      confirmBtn.focus = () => { confirmFocused = true; E.doc.activeElement = confirmBtn; };
      E.getEl("#mob-sheet-ctrl-inner")._qs['[data-engine-confirm], [data-sheet-push="engine"]'] = confirmBtn;
      E.doc.dispatch("click", { target: engOptBtn, detail: 0 });
      assert.equal(E.T.getMobSheetStack().join(">"), "root>collie", label + ": P1-2 keyboard engine pick pops back to Page 1");
      assert.equal(confirmFocused, true, label + ": P1-2 keyboard engine pick restores focus onto live Page 1 control");

      //    7h) P2: Async rAF focus target liveness — pushing with focusInside then popping before rAF fires MUST NOT focus stale Page 2 target.
      E.setDeferRAF(true);
      const staleSubBtn = makeEl("stale-sub-btn", "BUTTON");
      let staleFocused = false;
      staleSubBtn.focus = () => { staleFocused = true; };
      E.getEl("#mob-sheet-sub2-scroll")._qs["button:not(:disabled), a[href]"] = staleSubBtn;
      E.T.pushMobSheetPage("maint", { focusInside: true });
      E.T.popMobSheetPage(); // popped back to collie before rAF runs
      E.flushRAF();
      E.setDeferRAF(false);
      assert.equal(staleFocused, false, label + ": P2 canceled/stale async rAF focus never focuses popped Page 2 control");
      E.T.popMobSheetPage(); // back to root

      // 8) Back on Page 0, intentional downward pull on #mob-sheet-root-scroll dismisses sheet cleanly.
      rootScroll.scrollTop = 0;
      rootScroll.dispatch("touchstart", { target: plainRow, touches: [{ clientX: 160, clientY: 260 }] });
      const mvPull = rootScroll.dispatch("touchmove", { target: plainRow, cancelable: true, touches: [{ clientX: 160, clientY: 420 }] });
      assert.equal(mvPull.defaultPrevented, true, label + ": deliberate 160px downward pull on Page 0 claims sheet drag");
      assert.equal(E.getEl(".side").classList.contains("is-dragging"), true, label + ": deliberate downward pull activates .is-dragging");
      rootScroll.dispatch("touchend", { target: plainRow, touches: [] });
      assert.equal(E.T.getMobDrawerOpen(), false, label + ": deliberate downward pull dismisses mobile bottom sheet");

      // 8b) P2: Mobile -> Desktop resize while .mob-drawer-closing is mid-animation (mobDrawerOpen===false) cleans up closing state & chrome.
      E.getEl("#app").classList.add("mob-drawer-closing");
      E.getEl(".side").style.transform = "translate3d(0, 120px, 0)";
      E.getEl("#mob-sheet-handle").hidden = false;
      E.setWidth(1280);
      assert.equal(E.getEl("#app").classList.contains("mob-drawer-closing"), false, label + ": P2 desktop resize clears stranded .mob-drawer-closing");
      assert.equal(E.getEl(".side").style.transform, "", label + ": P2 desktop resize clears stranded inline transform");
      assert.equal(E.getEl("#mob-sheet-handle").hidden, true, label + ": P2 desktop resize hides stranded mobile sheet handle");
      E.setWidth(390);

      // 9) Desktop+Mobile click-through fix: closing chpEngineMenuOpen on click outside [data-engine-dd] MUST NOT fall through to chpPickModel.
      E.T.setDesktopChpMenuOpen(true);
      const desktopPop = E.getEl("#collie-head-pop");
      const fakeModelOpt = makeEl("m-opt", "BUTTON");
      fakeModelOpt.dataset.pickModel = "claude-opus-4-6";
      fakeModelOpt.closest = (sel) => (sel === "[data-pick-model]" ? fakeModelOpt : (sel === "#collie-head-pop" ? desktopPop : null));
      desktopPop.contains = (n) => n === desktopPop || n === fakeModelOpt;
      const callsBefore = E.fetchCalls.length;
      const clickEv = E.doc.dispatch("click", { target: fakeModelOpt });
      assert.equal(E.T.getChpEngineMenuOpen(), false, label + ": outside click closes chpEngineMenuOpen");
      assert.equal(clickEv.defaultPrevented, true, label + ": outside click inside popover prevents fall-through default");
      assert.equal(E.fetchCalls.length, callsBefore, label + ": closing engine menu MUST NOT fire model switch API call");
    }
  }
  console.log("OK: Mobile Today Home adaptive landing & drawer tests passed");
}

runAll().catch((err) => { console.error(err); process.exit(1); });
`

	out, err := runNodeScript(t, "", script, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("mobile today home test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OK: Mobile Today Home adaptive landing & drawer tests passed") {
		t.Fatalf("unexpected output:\n%s", string(out))
	}
}
