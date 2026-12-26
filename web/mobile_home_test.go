package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMobileHomeOverviewV051(t *testing.T) {
	t.Parallel()

	// 1) Static HTML, CSS, and docs/demo parity contracts.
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
		// Redline: #nav-auto remains in .side-nav right after #nav-collie (consistent with desktop).
		navBlock := regexp.MustCompile(`(?s)<nav class="side-nav"[^>]*>.*?</nav>`).FindString(html)
		if !strings.Contains(navBlock, `id="nav-collie"`) || !strings.Contains(navBlock, `id="nav-auto"`) {
			t.Fatalf("%s: .side-nav must keep both #nav-collie and #nav-auto in place", label)
		}
		if strings.Index(navBlock, `id="nav-collie"`) > strings.Index(navBlock, `id="nav-auto"`) {
			t.Fatalf("%s: #nav-auto must stay directly below #nav-collie inside .side-nav", label)
		}
		// Accessibility: never nest <h2> inside <summary> for #live-group / #shell-group.
		if regexp.MustCompile(`(?is)<summary\b[^>]*>[^<]*<h[1-6]\b`).MatchString(html) {
			t.Fatalf("%s: must not nest heading tags inside <summary>", label)
		}
		// Mobile home containers & top-right header Today entry exist and default hidden (no bottom Today dock).
		for _, want := range []string{
			`id="mob-pending"`,
			`id="mob-topics"`,
			`id="mob-live-err"`,
			`id="mob-home-quiet"`,
			`id="mob-today-entry"`,
			`id="mob-today-dot"`,
			`href="#/collie?view=today"`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("%s missing required markup %q", label, want)
			}
		}
		if strings.Contains(html, `id="mob-home-dock"`) {
			t.Fatalf("%s must not render bottom #mob-home-dock (Today entry lives in .side-head top-right)", label)
		}
		sideHeadBlock := regexp.MustCompile(`(?s)<header class="side-head">.*?</header>`).FindString(html)
		if !strings.Contains(sideHeadBlock, `id="mob-today-entry"`) || !strings.Contains(sideHeadBlock, `id="mob-today-dot"`) {
			t.Fatalf("%s: #mob-today-entry and #mob-today-dot must live inside .side-head", label)
		}
		// Attention order inside .side-scroll: #mob-pending -> #mob-topics -> #live-group -> #recent-group -> #shell-group.
		idxP := strings.Index(html, `id="mob-pending"`)
		idxT := strings.Index(html, `id="mob-topics"`)
		idxL := strings.Index(html, `id="live-group"`)
		idxR := strings.Index(html, `id="recent-group"`)
		idxS := strings.Index(html, `id="shell-group"`)
		if !(idxP > 0 && idxP < idxT && idxT < idxL && idxL < idxR && idxR < idxS) {
			t.Fatalf("%s: mobile home attention order mismatch (pending=%d topics=%d live=%d recent=%d shell=%d)", label, idxP, idxT, idxL, idxR, idxS)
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
			"@media (min-width: 760.02px)",
			".mob-home-only { display: none; }",
			"background: var(--st-tint-strong);",
			".mob-home-sec {",
			"background: transparent;",
			"box-shadow: none;",
			".mh-cue-spin {",
			"flex: 1 1 auto;",
			".side #shell-group > summary.shell-head .group-add-btn",
			"#shell-group > summary.shell-head .count::before { content: \"· \"; opacity: .7; }",
			"font: 500 12.5px/1.35 var(--sans);",
			"#v-collie:is(.is-gm-in, .is-parked) :is(.d-head > .back, #collie-head-btn, .topic-crumb)",
			"body.show-main.is-mob-home-notes .side",
			"body.show-main.is-mob-home-notes #v-collie > :not(.notes-scrim):not(.notepane)",
			"--sem-warn-dot",
			"--sem-info-dot",
			"--sem-ok-dot",
			"#live-group::details-content",
			".side-head-acts",
			".mob-today-btn",
			".mob-today-dot",
		} {
			if !strings.Contains(css, want) {
				t.Fatalf("%s missing required mobile home CSS contract %q", label, want)
			}
		}
		// Collie native light/flat guardrail: zero floating cards, zero row dividers,
		// no left-column hollow todo circles, no bottom Today dock, and no 4-col grid leaving a trailing gap.
		for _, forbid := range []string{
			".mob-home-card",
			".mob-home-dock",
			".mh-item + .mh-item::before",
			".mh-todo-ring",
			"--mh-card-shadow",
			"grid-template-columns: minmax(0, 1fr) auto auto auto;",
		} {
			if strings.Contains(css, forbid) {
				t.Fatalf("%s must preserve Collie native flat/light DNA (forbidden CSS %q)", label, forbid)
			}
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
  const el = {
    id, tagName, value: "", textContent: "",
    get innerHTML() { return _innerHTML; },
    set innerHTML(v) { _innerHTML = String(v); el._innerHTMLWrites++; },
    _innerHTMLWrites: 0,
    hidden: false, open: true, disabled: false, title: "",
    dataset: {}, classList: cl, children: [],
    get scrollTop() { return _scrollTop; },
    set scrollTop(v) {
      const n = Number(v) || 0;
      const max = Math.max(0, (Number(el.scrollHeight) || 0) - (Number(el.clientHeight) || 0));
      _scrollTop = Math.max(0, Math.min(max, n));
    },
    scrollHeight: 400, clientHeight: 400, clientWidth: 390,
    offsetWidth: 390, offsetHeight: 40, offsetParent: {}, isConnected: true,
    style: { setProperty() {}, getPropertyValue() { return ""; }, removeProperty() {} },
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
        preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, composedPath() { return [el]; }, ...ev };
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
    append() {}, remove() {}, after() {}, focus() {}, click() {}, scrollIntoView() {},
    getBoundingClientRect() { return { top: 0, bottom: 32, left: 0, right: 360, width: 360, height: 32 }; },
  };
  return el;
}

function bootEnv(label, srcPath, { width = 390, withTodayView = false } = {}) {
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
  for (const id of [
    "#mob-pending", "#mob-pending-cnt", "#mob-pending-list", "#mob-pending-more",
    "#mob-topics", "#mob-topics-cnt", "#mob-topics-list", "#mob-topics-more",
    "#mob-live-err", "#mob-home-quiet", "#mob-today-entry",
    "#mob-today-ico", "#mob-today-dot", "#nav-collie-sub", "#nav-collie-dot", "#nav-pending",
    "#live-group", "#live-list", "#live-count", "#recent-group", "#recent-list", "#shell-group", "#shells", "#shell-count", "#shell-add-btn",
  ]) {
    const el = getEl(id);
    if (id.startsWith("#mob-")) el.hidden = true;
  }

  let mqListeners = [];
  const doc = {
    documentElement: makeEl("html", "HTML"),
    body: makeEl("body", "BODY"),
    hidden: false, hasFocus() { return true; },
    createElement(tag) { return makeEl(tag, tag.toUpperCase()); },
    getElementById(id) { return getEl("#" + id); },
    querySelector(sel) {
      if (sel === "#today-pane") return withTodayView ? getEl("#today-pane") : null;
      if (sel === "dialog[open]") return null;
      return getEl(sel);
    },
    querySelectorAll() { return []; },
    addEventListener() {}, removeEventListener() {},
  };

  let curW = width;
  const histStack = [{ hash: "", idx: 0 }];
  let histPos = 0;
  let backCalls = 0;
  const ctx = {
    console, document: doc, window: null, globalThis: null,
    location: {
      _hash: "",
      get hash() { return this._hash; },
      set hash(v) {
        const nextH = String(v || "");
        if (nextH !== this._hash) {
          this._hash = nextH;
          histStack.splice(histPos + 1);
          histStack.push({ hash: nextH, idx: null });
          histPos = histStack.length - 1;
          ctx.history.state = null;
        }
      },
      search: "", pathname: "/", origin: "http://127.0.0.1:18080", href: "http://127.0.0.1:18080/",
    },
    history: {
      state: { collieIdx: 0 },
      replaceState(st, _t, url) {
        if (st) {
          this.state = st;
          if (histStack[histPos] && typeof st.collieIdx === "number") histStack[histPos].idx = st.collieIdx;
        }
        if (typeof url === "string") {
          ctx.location._hash = url.startsWith("#") ? url : "";
          if (histStack[histPos]) histStack[histPos].hash = ctx.location._hash;
        }
      },
      pushState(st, _t, url) {
        histStack.splice(histPos + 1);
        const h = typeof url === "string" && url.startsWith("#") ? url : ctx.location._hash;
        ctx.location._hash = h;
        const idx = typeof st?.collieIdx === "number" ? st.collieIdx : histStack.length;
        histStack.push({ hash: h, idx });
        histPos = histStack.length - 1;
        this.state = st || { collieIdx: idx };
      },
      back() {
        backCalls++;
        if (histPos > 0) {
          histPos--;
          ctx.location._hash = histStack[histPos].hash;
          this.state = histStack[histPos].idx != null ? { collieIdx: histStack[histPos].idx } : null;
          ctx.__mh?.route?.();
        }
      },
      forward() {
        if (histPos + 1 < histStack.length) {
          histPos++;
          ctx.location._hash = histStack[histPos].hash;
          this.state = histStack[histPos].idx != null ? { collieIdx: histStack[histPos].idx } : null;
          ctx.__mh?.route?.();
        }
      },
    },
    navigator: { userAgent: "NodeTest", platform: "Linux", language: "zh-CN", languages: ["zh-CN", "zh"] },
    localStorage: {
      getItem(k) { return storage.has(k) ? storage.get(k) : null; },
      setItem(k, v) { storage.set(k, String(v)); },
      removeItem(k) { storage.delete(k); },
    },
    matchMedia(q) {
      const m = /\(max-width:\s*(\d+)px\)/.exec(String(q || ""));
      return {
        get matches() { return m ? curW <= Number(m[1]) : false; },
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
    crypto: { randomUUID() { return "mob-home-uuid"; } },
    performance: { now() { return 1000; } },
    requestAnimationFrame(fn) { try { fn(1000); } catch {} return 0; },
    cancelAnimationFrame() {},
    setTimeout() { return 0; }, clearTimeout() {},
    setInterval() { return 0; }, clearInterval() {},
    queueMicrotask,
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
    Event, CustomEvent,
    HTMLDialogElement: { prototype: {} },
    getComputedStyle() { return { getPropertyValue() { return ""; } }; },
    getSelection() { return { isCollapsed: true, toString() { return ""; } }; },
    fetch: async () => ({ ok: true, status: 200, headers: { get() { return ""; } }, json: async () => ({ ok: true }) }),
  };
  ctx.window = ctx;
  ctx.globalThis = ctx;

  vm.runInNewContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  const todayCalls = [];
  const todayStub = withTodayView
    ? "  function enterTodayView(dateStr, opts) { globalThis.__todayCalls.push({ date: String(dateStr || ''), immediate: !!opts?.immediate, showMainAtEnter: document.body.classList.contains('show-main'), parkedAtEnter: $('#v-collie').classList.contains('is-parked') }); todayViewActive = true; $('#v-collie').classList.add('is-today-view'); }\n  function exitTodayView(opts) { if (!todayViewActive) return; todayViewActive = false; $('#v-collie').classList.remove('is-today-view'); if (!opts?.enteringTopic) _collieSubEntryOrigin = ''; }\n"
    : "";
  ctx.__todayCalls = todayCalls;
  ctx.__superRenderCalls = 0;
  ctx.__superRenderLog = [];
  const expose = [
    todayStub,
    "  const _origRenderSuper = renderSuper;",
    "  renderSuper = function(...args) { globalThis.__superRenderCalls++; globalThis.__superRenderLog.push({ activeThreadRoot, todayViewActive: typeof todayViewActive !== 'undefined' ? todayViewActive : false, showMain: document.body.classList.contains('show-main'), parked: $('#v-collie').classList.contains('is-parked'), mobNotes: document.body.classList.contains('is-mob-home-notes') }); return _origRenderSuper.apply(this, args); };",
    "  globalThis.__mh = {",
    "    setState: (s) => { state = s; },",
    "    setSup: (s) => { sup = normSup(s); },",
    "    setExt: (e) => { ext = e || []; },",
    "    setHist: (h) => { hist = h || []; },",
    "    setView: (v) => { view = v; },",
    "    setBooted: (b) => { booted = !!b; },",
    "    getView: () => view,",
    "    getActiveThreadRoot: () => activeThreadRoot,",
    "    getTodayActive: () => typeof todayViewActive !== 'undefined' ? todayViewActive : false,",
    "    getSubOrigin: () => _collieSubEntryOrigin,",
    "    getStickBottom: () => ScrollController.stickBottom,",
    "    getActiveRestore: () => ScrollController.activeRestore(),",
    "    getCollieScroller: () => viewScroller('collie'),",
    "    getNotesOpen: () => notesOpen,",
    "    getPendingTopicSwitch: () => pendingTopicSwitch,",
    "    getPendingOpen: () => pendingOpen,",
    "    getPendingJump: () => pendingJumpEntry,",
    "    getPendingThread: () => pendingOpenThread,",
    "    setReadCursor: (id) => { readCursorId = id; },",
    "    collectNotebookTopicRows, enterTopicFilter, exitTopicFilter, openMobileHomeNotebook,",
    "    route, renderSide, syncResponsiveSidebarGroupOpen, openMobileTodayEntry,",
    "  };",
    "})();",
  ].join("\n");
  vm.runInNewContext(appSrc.replace(marker, expose), ctx, { filename: label });
  return {
    T: ctx.__mh,
    I: ctx.CollieI18n,
    ctx,
    getEl,
    storage,
    todayCalls,
    getBackCalls: () => backCalls,
    setWidth(w) {
      curW = w;
      for (const fn of mqListeners) fn();
    },
  };
}

for (const [label, srcPath] of [["web/app.js", process.argv[1]], ["docs/demo/app.js", process.argv[2]]]) {
  const now = Date.now();
  const ago = (m) => new Date(now - m * 60000).toISOString();
  const oneMachine = [{ id: "", name: "devbox", local: true, online: true }];

  // A) Desktop >760px: zero mobile overview, #live-group stays open, #nav-collie-sub keeps task count, #nav-pending stays visible.
  {
    const E = bootEnv(label, srcPath, { width: 1440, withTodayView: true });
    const agents = [
      { pane_id: "w1:1", name: "wk-1", label: "Build pipeline", kind: "codex", status: "working", is_agent: true, cwd: "/tmp/app", created_at: ago(5) },
    ];
    const workers = [{ name: "wk-1", label: "Build pipeline", pane_id: "w1:1", kind: "codex", status: "working", ended: false, created_at: ago(5) }];
    const entries = [{ id: "e10", role: "collie", text: "PR #48 ready for review", topic: "PR #48", at: ago(2), options: ["Merge", "Hold"] }];
    const pending = [{ id: "e10", at: ago(2), summary: "PR #48 ready for review", kind: "opt", options: ["Merge", "Hold"], topic: "PR #48" }];
    const topics = [{ root_id: "e10", latest_id: "e10", latest_at: ago(2), topic: "PR #48", title: "PR #48", total_count: 3, active_workers: ["wk-1"] }];
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers, topics, pending, todos: [], pinned: [] });
    E.T.setView("collie");
    E.T.renderSide();

    assert.equal(E.getEl("#live-group").open, true, label + ": desktop #live-group stays open by default");
    assert.equal(E.getEl("#mob-pending").hidden, true, label + ": desktop keeps #mob-pending hidden");
    assert.equal(E.getEl("#mob-topics").hidden, true, label + ": desktop keeps #mob-topics hidden");
    assert.equal(E.getEl("#mob-today-entry").hidden, true, label + ": desktop keeps #mob-today-entry hidden even when Today View exists");
    assert.ok(E.getEl("#nav-collie-sub").textContent.includes("1 个任务在跑"), label + ": desktop preserves running count in #nav-collie-sub");
    assert.equal(E.getEl("#nav-pending").hidden, false, label + ": desktop keeps #nav-pending visible");
    assert.equal(E.getEl("#nav-pending").textContent, "1", label + ": desktop #nav-pending shows 1");
  }

  // B) Mobile <=760px Empty State (0 pending, 0 topics, 0 workers, no Today View).
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: false });
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "asleep", alive: false }, entries: [], workers: [], topics: [], pending: [], todos: [], pinned: [] });
    E.T.setView(null);
    E.T.renderSide();

    assert.equal(E.getEl("#mob-pending").hidden, true, label + ": empty mobile hides #mob-pending");
    assert.equal(E.getEl("#mob-topics").hidden, true, label + ": empty mobile hides #mob-topics");
    assert.equal(E.getEl("#mob-home-quiet").hidden, false, label + ": empty mobile shows calm quiet hint");
    assert.equal(E.getEl("#live-group").classList.contains("is-mob-empty"), true, label + ": empty mobile marks #live-group empty");
    assert.equal(E.getEl("#recent-group").classList.contains("is-mob-empty"), true, label + ": empty mobile marks #recent-group empty");
    assert.equal(E.getEl("#shell-group").classList.contains("is-mob-empty"), false, label + ": 0-shell mobile keeps #shell-group visible (never hides create-terminal entry)");
    assert.equal(E.getEl("#shell-group").hidden, false, label + ": 0-shell mobile keeps #shell-group unhidden");
    assert.equal(E.getEl("#shell-add-btn").hidden, false, label + ": 0-shell mobile keeps #shell-add-btn visible");
    assert.equal(E.getEl("#mob-today-entry").hidden, true, label + ": mobile hides #mob-today-entry when Today View is absent");
    assert.equal(E.getEl("#nav-collie-sub").textContent, "随时可聊", label + ": empty mobile shows calm Ready subtitle");
    // Graceful fallback when Today entry is triggered without Today View present:
    E.T.openMobileTodayEntry({ preventDefault() {} });
    assert.equal(E.ctx.location.hash, "#/collie", label + ": absent Today View degrades safely to #/collie");
  }

  // C) Mobile <=760px Quiet/Few-Task State (0 pending, 2 topics, 1 running worker, separate storage persistence).
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: false });
    const agents = [{ pane_id: "w1:1", name: "wk-1", label: "Fix Safari layout", kind: "claude", status: "working", is_agent: true, cwd: "/tmp/app", created_at: ago(4) }];
    const workers = [{ name: "wk-1", label: "Fix Safari layout", pane_id: "w1:1", kind: "claude", status: "working", ended: false, created_at: ago(4), topic: "Fix Safari layout" }];
    const topics = [
      { root_id: "e1", latest_id: "e3", latest_at: ago(3), topic: "Fix Safari layout", title: "Fix Safari layout", total_count: 3, active_workers: ["wk-1"] },
      { root_id: "e4", latest_id: "e6", latest_at: ago(15), topic: "Docs quickstart", title: "Docs quickstart", total_count: 3 },
    ];
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries: [], workers, topics, pending: [], todos: [], pinned: [] });
    E.T.setView(null);
    E.T.renderSide();

    assert.equal(E.getEl("#mob-pending").hidden, true, label + ": quiet mobile hides #mob-pending");
    assert.equal(E.getEl("#mob-topics").hidden, false, label + ": quiet mobile shows #mob-topics");
    assert.equal(E.getEl("#mob-topics-cnt").textContent, "2", label + ": quiet mobile topic count is 2");
    assert.equal(E.getEl("#mob-topics-more").hidden, true, label + ": 2 topics has no overflow button");
    assert.equal(E.getEl("#mob-home-quiet").hidden, true, label + ": non-empty mobile hides quiet whisper");
    assert.equal(E.getEl("#live-group").open, false, label + ": mobile #live-group defaults collapsed");
    assert.equal(E.getEl("#live-group").classList.contains("is-mob-empty"), false, label + ": mobile #live-group visible with 1 worker");

    // Expanding on mobile writes mobLiveGroupOpen and leaves desktop liveGroupOpen untouched.
    E.getEl("#live-group").open = true;
    E.getEl("#live-group").dispatch("toggle");
    assert.equal(E.storage.get("collie.mobLiveGroupOpen"), "true", label + ": mobile toggle persists mobLiveGroupOpen");
    assert.equal(E.storage.has("collie.liveGroupOpen"), false, label + ": mobile toggle does not overwrite desktop liveGroupOpen");
  }

  // D) Mobile <=760px Full Loaded Dual Overflow (5 pending -> 3 + overflow, 7 topics -> tightened to 4 + overflow, 9 workers w/ 1 blocked, preview sub, hidden duplicate #nav-pending, SSE cache stability, Today View present).
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: true });
    const agents = Array.from({ length: 9 }, (_, i) => ({
      pane_id: "w" + (i + 1) + ":1",
      name: "wk-" + (i + 1),
      label: "Task " + (i + 1),
      kind: i % 2 ? "codex" : "claude",
      status: i === 0 ? "blocked" : "working",
      is_agent: true,
      cwd: "/tmp/app",
      created_at: ago(i + 2),
      asking: i === 0 ? true : undefined,
    }));
    const workers = agents.map((a) => ({ ...a, ended: false }));
    const entries = [
      { id: "e100", role: "collie", text: "PR #48 构建已绿，等你确认是否保留 Node 18", topic: "PR #48", at: ago(2), options: ["保留", "移除"] },
      { id: "e101", role: "collie", text: "Release v0.5.1：确认切主分支并打 tag", topic: "Release v0.5.1", at: ago(5), options: ["确认", "暂缓"] },
      { id: "e102", role: "collie", text: "确认缓存策略变更", topic: "Cache", at: ago(10), options: ["同意", "回退"] },
    ];
    const pending = [
      { id: "e100", at: ago(2), summary: "是否保留 Node 18 构建", kind: "opt", topic: "PR #48", options: ["保留", "移除"] },
      { id: "e101", at: ago(5), summary: "确认切主分支并打 tag", kind: "opt", topic: "Release v0.5.1", options: ["确认", "暂缓"] },
      { id: "e102", at: ago(10), summary: "确认缓存策略变更", kind: "opt", topic: "Cache", options: ["同意", "回退"] },
    ];
    const todos = [
      { id: "e103", at: ago(20), summary: "复核 Safari PWA 离线缓存回退用例" },
    ];
    // Total pending = 1 ask (blocked agent wk-1) + 3 opt + 1 todo = 5!
    const topics = Array.from({ length: 7 }, (_, i) => ({
      root_id: "e" + (200 + i * 2),
      latest_id: "e" + (201 + i * 2),
      latest_at: ago(i + 1),
      topic: "Topic " + (i + 1),
      title: "Topic " + (i + 1),
      total_count: 4,
      unread: i < 2,
      active_workers: i >= 2 && i < 5 ? ["wk-" + i] : [],
      closed: false,
    }));
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers, topics, pending, todos, pinned: [] });
    E.T.setView(null);
    E.T.renderSide();

    assert.equal(E.getEl("#mob-pending").hidden, false, label + ": full mobile shows #mob-pending");
    assert.equal(E.getEl("#mob-pending-cnt").textContent, "5", label + ": pending count includes ask + opt + todo = 5");
    assert.equal((E.getEl("#mob-pending-list").innerHTML.match(/<li class="mh-item">/g) || []).length, 3, label + ": pending caps at 3 visible rows");
    assert.equal(E.getEl("#mob-pending-more").hidden, false, label + ": >3 pending shows overflow button");
    assert.ok(E.getEl("#mob-pending-more").innerHTML.includes("查看全部 5 项"), label + ": pending overflow shows total 5");
    assert.equal(E.getEl("#nav-pending").hidden, true, label + ": #nav-pending hidden to avoid duplicate badge when #mob-pending visible");

    assert.equal(E.getEl("#mob-topics").hidden, false, label + ": full mobile shows #mob-topics");
    assert.equal(E.getEl("#mob-topics-cnt").textContent, "7", label + ": topics count is 7");
    assert.equal((E.getEl("#mob-topics-list").innerHTML.match(/<li class="mh-item">/g) || []).length, 4, label + ": dual overflow tightens topics from 5 to 4 rows");
    assert.equal(E.getEl("#mob-topics-more").hidden, false, label + ": >4 topics in dual overflow shows overflow button");
    assert.ok(E.getEl("#mob-topics-more").innerHTML.includes("查看全部 7 个话题"), label + ": topics overflow shows total 7");

    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), true, label + ": fresh Collie reply shows preview style");
    assert.ok(E.getEl("#nav-collie-sub").textContent.includes("确认缓存策略变更") || E.getEl("#nav-collie-sub").textContent.includes("PR #48"), label + ": #nav-collie-sub shows latest reply snippet");
    assert.ok(E.getEl("#mob-pending-list").innerHTML.includes("PR #48"), label + ": pending snippet preserves # inside PR #48");
    assert.equal(E.getEl("#live-group").open, false, label + ": full mobile keeps #live-group collapsed by default");
    assert.equal(E.getEl("#shell-group").classList.contains("is-mob-empty"), false, label + ": full mobile keeps #shell-group visible at 0 shells");
    assert.equal(E.getEl("#shell-group").hidden, false, label + ": full mobile keeps #shell-group unhidden at 0 shells");
    assert.equal(E.getEl("#shell-add-btn").hidden, false, label + ": full mobile keeps #shell-add-btn visible at 0 shells");
    assert.equal(E.getEl("#mob-live-err").hidden, false, label + ": blocked worker shows silent error badge in collapsed Working summary");
    assert.equal(E.getEl("#mob-live-err").textContent, "1 异常", label + ": error badge reports 1");

    // Top-right Today header entry automatically reveals with subtle green dot when Today View is present!
    assert.equal(E.getEl("#mob-today-entry").hidden, false, label + ": #mob-today-entry visible when Today View is present");
    assert.equal(E.getEl("#mob-today-dot").hidden, false, label + ": #mob-today-dot reveals when today has active topics");
    assert.ok(E.getEl("#mob-today-entry").title.includes("7 个话题有进展"), label + ": Today entry tooltip carries live daily topic progress");
    E.T.openMobileTodayEntry({ preventDefault() {} });
    assert.equal(E.ctx.location.hash, "#/collie?view=today", label + ": Today entry navigates to #/collie?view=today");

    // SSE signature stability: second identical renderSide() performs ZERO innerHTML rewrites.
    const pendWritesBefore = E.getEl("#mob-pending-list")._innerHTMLWrites;
    const topWritesBefore = E.getEl("#mob-topics-list")._innerHTMLWrites;
    E.T.renderSide();
    assert.equal(E.getEl("#mob-pending-list")._innerHTMLWrites, pendWritesBefore, label + ": unchanged SSE tick causes 0 pending DOM rewrites");
    assert.equal(E.getEl("#mob-topics-list")._innerHTMLWrites, topWritesBefore, label + ": unchanged SSE tick causes 0 topics DOM rewrites");

    // Switching language to English updates all mobile home labels & cues.
    E.I.setLang("en", { persist: false });
    E.T.renderSide();
    assert.ok(E.getEl("#mob-pending-more").innerHTML.includes("View all 5"), label + ": English pending overflow label");
    assert.ok(E.getEl("#mob-topics-more").innerHTML.includes("View all 7 topics"), label + ": English topics overflow label");
    assert.equal(E.getEl("#mob-live-err").textContent, "1 attention", label + ": English live error badge");
    assert.ok(E.getEl("#mob-today-entry").title.includes("7 active today"), label + ": English Today header tooltip");

    // Click delegation from mobile home (view=null, hash=""):
    // 1) pending item routes to #/collie and dispatches jumpToEntry;
    // 2) topic item routes to #/collie and opens topic thread;
    // 3) pending overflow opens pending queue in #/collie.
    E.T.setView(null);
    E.ctx.location.hash = "";
    E.getEl("#mob-pending").dispatch("click", {
      target: { closest(sel) { return sel === "[data-mob-pending-id]" ? { dataset: { mobPendingId: "e100" } } : null; } },
    });
    assert.equal(E.ctx.location.hash, "#/collie", label + ": clicking pending item routes to #/collie");
    assert.equal(E.T.getView(), "collie", label + ": clicking pending item switches view to collie");

    E.T.setView(null);
    E.ctx.location.hash = "";
    E.getEl("#mob-topics").dispatch("click", {
      target: {
        closest(sel) {
          return sel === "[data-mob-topic-name], [data-mob-topic-root]"
            ? { dataset: { mobTopicRoot: "e200", mobTopicFocus: "e201", mobTopicName: "Topic 1" } }
            : null;
        },
      },
    });
    assert.equal(E.ctx.location.hash, "#/collie?topic=e200", label + ": clicking topic item routes directly to #/collie?topic=e200");
    assert.equal(E.T.getView(), "collie", label + ": clicking topic item switches view to collie");

    E.T.setView(null);
    E.ctx.location.hash = "";
    E.getEl("#mob-pending").dispatch("click", {
      target: { closest(sel) { return sel === "[data-mob-pending-more]" ? { dataset: { mobPendingMore: "1" } } : null; } },
    });
    assert.equal(E.T.getPendingOpen(), true, label + ": clicking pending overflow expands pending queue");
    assert.equal(E.ctx.location.hash, "#/collie", label + ": clicking pending overflow navigates to #/collie");
    assert.equal(E.T.getView(), "collie", label + ": clicking pending overflow switches view to collie");
  }

  // E) P1 regression (#t97892): tapping [data-mob-pending-more] (qLen>=2) when #v-collie is
  // already parked hits route()'s canSkipSuperRender fast path and MUST still expand #pending-list on first tap.
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: false });
    const entries = [
      { id: "e300", role: "collie", text: "Confirm CI matrix", topic: "CI", at: ago(8), options: ["Keep", "Trim"] },
      { id: "e301", role: "collie", text: "Confirm release notes", topic: "Release", at: ago(6), options: ["Publish", "Hold"] },
      { id: "e302", role: "collie", text: "Confirm cache TTL", topic: "Cache", at: ago(4), options: ["60m", "15m"] },
    ];
    const pending = [
      { id: "e300", at: ago(8), summary: "Confirm CI matrix", kind: "opt", topic: "CI", options: ["Keep", "Trim"] },
      { id: "e301", at: ago(6), summary: "Confirm release notes", kind: "opt", topic: "Release", options: ["Publish", "Hold"] },
      { id: "e302", at: ago(4), summary: "Confirm cache TTL", kind: "opt", topic: "Cache", options: ["60m", "15m"] },
    ];
    const todos = [{ id: "e303", at: ago(2), summary: "Double-check changelog" }];
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers: [], topics: [], pending, todos, pinned: [] });
    E.T.setReadCursor("e302");

    // 1) Visit #/collie so #super-thread and lastSuperFastSig hydrate with pending bar collapsed.
    E.ctx.location.hash = "#/collie";
    E.T.route();
    assert.equal(E.T.getView(), "collie", label + ": initial visit enters collie");
    assert.equal(E.getEl("#pending-wrap").classList.contains("open"), false, label + ": pending bar starts collapsed");
    assert.equal(E.getEl("#pending-list").hidden, true, label + ": pending list starts hidden");

    // 2) Return to mobile home -> #v-collie becomes parked.
    E.ctx.location.hash = "";
    E.T.route();
    assert.equal(E.T.getView(), null, label + ": returning to mobile home sets view=null");
    assert.equal(E.getEl("#v-collie").classList.contains("is-parked"), true, label + ": #v-collie is parked while on mobile home");

    // 3) Tap [data-mob-pending-more] -> route() takes canSkipSuperRender (0 renderSuper calls),
    // yet #pending-wrap opens and #pending-list un-hides with rendered rows on the very first tap.
    const superCallsBefore = E.ctx.__superRenderCalls;
    E.getEl("#mob-pending").dispatch("click", {
      target: { closest(sel) { return sel === "[data-mob-pending-more]" ? { dataset: { mobPendingMore: "1" } } : null; } },
    });
    assert.equal(E.T.getView(), "collie", label + ": parked pending-more returns to collie");
    assert.equal(E.ctx.__superRenderCalls, superCallsBefore, label + ": parked #v-collie took canSkipSuperRender fast path");
    assert.equal(E.T.getPendingOpen(), true, label + ": parked pending-more keeps pendingOpen=true");
    assert.equal(E.getEl("#pending-wrap").classList.contains("open"), true, label + ": parked pending-more opens #pending-wrap on first tap");
    assert.equal(E.getEl("#pending-list").hidden, false, label + ": parked pending-more reveals #pending-list on first tap");
    assert.ok(E.getEl("#pending-list").innerHTML.includes("pending-item"), label + ": parked pending-more renders pending queue items");
  }

  // F) P2 regression (#t97892): advancing readCursorId inside #/collie and returning to mobile home
  // must refresh #nav-collie-sub even when syncSideActive() returns true.
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: false });
    const entries = [
      { id: "e400", role: "collie", text: "Older unread summary waiting for you", topic: "Summary", at: ago(120) },
    ];
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers: [], topics: [], pending: [], todos: [], pinned: [] });
    E.T.setReadCursor("e390");

    // 1) On mobile home (initial render): old (>30m) unread reply shows preview.
    E.ctx.location.hash = "";
    E.T.renderSide();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), true, label + ": unread old reply shows preview on mobile home");
    assert.ok(E.getEl("#nav-collie-sub").textContent.includes("Older unread summary"), label + ": preview shows reply snippet");

    // 2) Enter #/collie and mark read (advance readCursorId past e400) without an SSE tick.
    E.ctx.location.hash = "#/collie";
    E.T.route();
    E.T.setReadCursor("e400");

    // 3) Return to mobile home -> route() must re-render sidebar and clear stale preview.
    E.ctx.location.hash = "";
    E.T.route();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), false, label + ": returning to mobile home clears stale unread preview");
    assert.equal(E.getEl("#nav-collie-sub").textContent, "在线", label + ": returning to mobile home restores calm Online subtitle");
  }

  // G) Mobile #nav-collie-sub regression: working/waiting ignores messages and shows status + running count;
  // idle preview only picks role==="collie" and never leaks role==="event" worker reports.
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: false });
    const agents = [
      { pane_id: "w1:1", name: "wk-1", label: "Polish UI", kind: "codex", status: "working", is_agent: true, cwd: "/tmp/app", created_at: ago(3) },
    ];
    const workers = [{ name: "wk-1", label: "Polish UI", pane_id: "w1:1", kind: "codex", status: "working", ended: false, created_at: ago(3) }];
    const entriesWithEvent = [
      { id: "e500", role: "collie", text: "Formal reply ready for review", topic: "UI", at: ago(5) },
      { id: "e501", role: "event", tone: "done", text: "worker 回报: internal log payload", topic: "UI", at: ago(1) },
    ];

    // 1) working + active worker: never pull old message or internal event into subtitle.
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "working", alive: true }, entries: entriesWithEvent, workers, topics: [], pending: [], todos: [], pinned: [] });
    E.T.setView(null);
    E.T.renderSide();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), false, label + ": working state disables preview mode");
    assert.equal(E.getEl("#nav-collie-sub").textContent, "在想… · 1 个任务在跑", label + ": working state shows status + running worker count");

    // 2) waiting + 0 running workers: shows clean waiting/status text without preview leak.
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "waiting", alive: true }, entries: entriesWithEvent, workers: [], topics: [], pending: [], todos: [], pinned: [] });
    E.T.renderSide();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), false, label + ": waiting state disables preview mode");
    assert.ok(!E.getEl("#nav-collie-sub").textContent.includes("worker 回报"), label + ": waiting state never leaks worker report");
    assert.ok(!E.getEl("#nav-collie-sub").textContent.includes("Formal reply"), label + ": waiting state never pulls old reply");

    // 3) idle with newer role=event (tone=done) after role=collie: skips event and previews formal Collie reply.
    E.T.setSup({ router: { status: "idle", alive: true }, entries: entriesWithEvent, workers: [], topics: [], pending: [], todos: [], pinned: [] });
    E.T.renderSide();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), true, label + ": idle shows preview for fresh formal Collie reply");
    assert.equal(E.getEl("#nav-collie-sub").textContent, "Formal reply ready for review", label + ": idle skips role=event worker report");

    // 4) idle with only role=event (tone=done): falls back cleanly to Online.
    E.T.setSup({ router: { status: "idle", alive: true }, entries: [entriesWithEvent[1]], workers: [], topics: [], pending: [], todos: [], pinned: [] });
    E.T.renderSide();
    assert.equal(E.getEl("#nav-collie-sub").classList.contains("is-preview"), false, label + ": event-only stream does not trigger preview");
    assert.equal(E.getEl("#nav-collie-sub").textContent, "在线", label + ": event-only stream falls back to Online");
  }

  // H) Mobile Home UX 6-item polish & zero-flash direct routing:
  // 1) Direct Topic (hot & cold) / Today from Mobile Home commits before show-main/unpark with 0 main-chat flash.
  // 2) #tsb-mob-back routes straight back to Mobile Home when entered from home, or to main chat when entered from main chat.
  // 3) openMobileHomeNotebook hides main chat behind scrim and returns straight to Mobile Home on close (x / scrim).
  // 5) Untagged single-turn main-chat unread stub is excluded from Mobile Home Active Topics while kept in Notebook.
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: true });
    E.T.setBooted(true);
    const entries = [
      { id: "e600", role: "user", text: "Start hot topic", topic: "Hot Topic", at: ago(15) },
      { id: "e601", role: "collie", text: "Hot reply 1", topic: "Hot Topic", re: { entry: "e600" }, at: ago(14) },
      { id: "e602", role: "collie", text: "Hot reply 2", topic: "Hot Topic", re: { entry: "e601" }, at: ago(10) },
      { id: "e610", role: "collie", text: "Latest cold msg", topic: "Cold Topic", at: ago(5) },
      { id: "e620", role: "collie", text: "Single untagged unread main reply", topic: "", at: ago(2) },
    ];
    const topics = [
      { root_id: "e600", latest_id: "e602", latest_at: ago(10), topic: "Hot Topic", title: "Hot Topic", total_count: 3, entry_ids: ["e600", "e601", "e602"] },
      { root_id: "e590", latest_id: "e610", latest_at: ago(5), topic: "Cold Topic", title: "Cold Topic", total_count: 8, missing_root: true, entry_ids: ["e610"] },
      { root_id: "e620", latest_id: "e620", latest_at: ago(2), latest_role: "collie", topic: "", title: "Single untagged unread main reply", total_count: 1, unread: true, entry_ids: ["e620"] },
    ];
    E.T.setState({ ok: true, agents: [], shells: [{ id: "sh1", name: "zsh" }], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers: [], topics, pending: [], todos: [], pinned: [] });
    E.T.setReadCursor("e610");
    E.T.setView(null);
    E.T.renderSide();

    // Item 5: untagged single-turn unread stub excluded from Mobile Home Active Topics, kept in Notebook.
    const nbRows = E.T.collectNotebookTopicRows();
    assert.ok(nbRows.activeRows.some((r) => r.th?.rootId === "e620"), label + ": Notebook still includes unread untagged stub e620");
    assert.equal(E.getEl("#mob-topics-cnt").textContent, "2", label + ": Mobile Home Active Topics excludes untagged stub e620 (count=2)");
    assert.ok(!E.getEl("#mob-topics-list").innerHTML.includes("e620"), label + ": Mobile Home Active Topics list omits untagged stub e620");

    // Prime parked #v-collie with main chat first, then go back to Mobile Home.
    E.ctx.location.hash = "#/collie";
    E.T.route();
    assert.equal(E.T.getView(), "collie", label + ": primed main chat");
    E.ctx.history.back();
    assert.equal(E.T.getView(), null, label + ": back to mobile home");
    assert.equal(E.getEl("#v-collie").classList.contains("is-parked"), true, label + ": #v-collie parked on home");

    // Item 1 (Hot topic from Mobile Home): 0 main-chat renderSuper, commits before show-main/unpark, no is-tf-enter.
    E.ctx.__superRenderLog.length = 0;
    E.getEl("#mob-topics").dispatch("click", {
      target: {
        closest(sel) {
          return sel === "[data-mob-topic-name], [data-mob-topic-root]"
            ? { dataset: { mobTopicRoot: "e600", mobTopicFocus: "e602", mobTopicName: "Hot Topic" } }
            : null;
        },
      },
    });
    assert.equal(E.T.getView(), "collie", label + ": direct hot topic enters collie");
    assert.equal(E.T.getActiveThreadRoot(), "e600", label + ": direct hot topic commits root e600");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": direct hot topic records mobile-home origin");
    assert.ok(E.ctx.__superRenderLog.length >= 1, label + ": direct hot topic renders topic");
    assert.ok(E.ctx.__superRenderLog.every((x) => x.activeThreadRoot === "e600"), label + ": direct hot topic has 0 main-chat renderSuper calls");
    assert.equal(E.ctx.__superRenderLog[0].showMain, false, label + ": direct hot topic commits DOM before body.show-main");
    assert.equal(E.ctx.__superRenderLog[0].parked, true, label + ": direct hot topic commits DOM before unparking #v-collie");
    assert.equal(E.getEl("#super-thread").classList.contains("is-tf-enter"), false, label + ": direct hot topic skips is-tf-enter");

    // Item 2: clicking #tsb-mob-back from home-entered topic goes straight back to Mobile Home.
    const backBefore1 = E.getBackCalls();
    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.getBackCalls(), backBefore1 + 1, label + ": #tsb-mob-back calls goBack() for home-entered topic");
    assert.equal(E.T.getView(), null, label + ": #tsb-mob-back returns straight to Mobile Home");

    // Item 1 (Cold topic from Mobile Home): commits immediately without pendingTopicSwitch/skeleton, 0 main-chat renders.
    E.ctx.__superRenderLog.length = 0;
    E.getEl("#mob-topics").dispatch("click", {
      target: {
        closest(sel) {
          return sel === "[data-mob-topic-name], [data-mob-topic-root]"
            ? { dataset: { mobTopicRoot: "e590", mobTopicFocus: "e610", mobTopicName: "Cold Topic" } }
            : null;
        },
      },
    });
    assert.equal(E.T.getActiveThreadRoot(), "e590", label + ": direct cold topic commits immediately");
    assert.equal(E.T.getPendingTopicSwitch(), null, label + ": direct cold topic skips pendingTopicSwitch skeleton path");
    assert.ok(E.ctx.__superRenderLog.every((x) => x.activeThreadRoot === "e590"), label + ": direct cold topic has 0 main-chat renders");
    assert.equal(E.ctx.__superRenderLog[0].showMain, false, label + ": direct cold topic commits before show-main");
    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": #tsb-mob-back returns straight to home from cold topic");

    // Item 1 + 2 (Today from Mobile Home): commits before show-main/unpark, 0 main-chat renders, #tsb-mob-back returns home.
    E.ctx.__superRenderLog.length = 0;
    E.todayCalls.length = 0;
    E.T.openMobileTodayEntry({ preventDefault() {} });
    assert.equal(E.T.getView(), "collie", label + ": direct Today enters collie");
    assert.equal(E.T.getTodayActive(), true, label + ": direct Today activates todayViewActive");
    assert.equal(E.ctx.__superRenderLog.length, 0, label + ": direct Today performs 0 main-chat renderSuper calls");
    assert.equal(E.todayCalls.length, 1, label + ": direct Today calls enterTodayView once");
    assert.equal(E.todayCalls[0].immediate, true, label + ": direct Today passes immediate:true");
    assert.equal(E.todayCalls[0].showMainAtEnter, false, label + ": direct Today commits before show-main");
    assert.equal(E.todayCalls[0].parkedAtEnter, true, label + ": direct Today commits before unparking #v-collie");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": direct Today records mobile-home origin");
    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": #tsb-mob-back returns straight to home from Today");

    // Item 2 (Regression: main chat -> topic / Today -> #tsb-mob-back exits to main chat, NOT home).
    E.ctx.location.hash = "#/collie";
    E.T.route();
    assert.equal(E.T.getView(), "collie", label + ": tapping Chat with Collie enters main chat");
    assert.equal(E.T.getActiveThreadRoot(), null, label + ": tapping Chat with Collie clears stale topic filter");
    assert.equal(E.T.getTodayActive(), false, label + ": tapping Chat with Collie clears Today view");
    assert.equal(E.T.getSubOrigin(), "", label + ": main chat clears sub-entry origin");
    E.T.enterTopicFilter("e600", "", "e602", { defaultBottom: true });
    assert.equal(E.T.getActiveThreadRoot(), "e600", label + ": main -> topic enters e600");
    const backBeforeMain = E.getBackCalls();
    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.getBackCalls(), backBeforeMain, label + ": main -> topic #tsb-mob-back does NOT call goBack()");
    assert.equal(E.T.getView(), "collie", label + ": main -> topic #tsb-mob-back stays in collie main chat");
    assert.equal(E.T.getActiveThreadRoot(), null, label + ": main -> topic #tsb-mob-back exits topic filter");
    E.ctx.history.back();
    assert.equal(E.T.getView(), null, label + ": back to mobile home before notebook test");

    // Item 3 (openMobileHomeNotebook: 0 main-chat render, hides main chat behind scrim, close x / scrim returns home).
    E.ctx.__superRenderLog.length = 0;
    E.T.openMobileHomeNotebook("threads");
    assert.equal(E.T.getView(), "collie", label + ": mobile home notebook opens collie shell");
    assert.equal(E.T.getNotesOpen(), true, label + ": mobile home notebook opens notes sheet immediately");
    assert.equal(E.ctx.document.body.classList.contains("is-mob-home-notes"), true, label + ": mobile home notebook marks body.is-mob-home-notes");
    assert.equal(E.ctx.__superRenderLog.length, 0, label + ": mobile home notebook performs 0 main-chat renderSuper calls");
    E.getEl("#np-close").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": closing mobile home notebook via x returns straight to Mobile Home");
    assert.equal(E.ctx.document.body.classList.contains("is-mob-home-notes"), false, label + ": returning to home clears body.is-mob-home-notes");

    E.T.openMobileHomeNotebook("threads");
    assert.equal(E.T.getNotesOpen(), true, label + ": second mobile home notebook open succeeds");
    E.getEl("#notes-scrim").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": closing mobile home notebook via scrim returns straight to Mobile Home");
  }

  // I) Blind-review regressions:
  // 1) savedThread.fromMobileHome must recover across history back/forward even when collieHashTopic is non-empty
  //    (both Home -> Topic -> File/Pane -> Back -> < to Home, and Main -> Topic -> Back to Home -> Forward -> < to Main).
  // 2) Returning to a topic via savedThread or re-entering a topic with saved _topicScrollPos must preserve the saved
  //    mid-thread reading position (never clobbering scrollTop to bottom), while a brand-new topic still scrolls to bottom.
  {
    const E = bootEnv(label, srcPath, { width: 390, withTodayView: true });
    E.T.setBooted(true);
    const entries = [
      { id: "e700", role: "user", text: "Topic Alpha root", topic: "Topic Alpha", at: ago(20) },
      { id: "e701", role: "collie", text: "Topic Alpha mid", topic: "Topic Alpha", re: { entry: "e700" }, at: ago(18) },
      { id: "e702", role: "collie", text: "Topic Alpha latest", topic: "Topic Alpha", re: { entry: "e701" }, at: ago(15) },
      { id: "e710", role: "user", text: "Topic Beta root", topic: "Topic Beta", at: ago(10) },
      { id: "e711", role: "collie", text: "Topic Beta mid", topic: "Topic Beta", re: { entry: "e710" }, at: ago(8) },
      { id: "e712", role: "collie", text: "Topic Beta latest", topic: "Topic Beta", re: { entry: "e711" }, at: ago(6) },
    ];
    const topics = [
      { root_id: "e700", latest_id: "e702", latest_at: ago(15), topic: "Topic Alpha", title: "Topic Alpha", total_count: 3, entry_ids: ["e700", "e701", "e702"] },
      { root_id: "e710", latest_id: "e712", latest_at: ago(6), topic: "Topic Beta", title: "Topic Beta", total_count: 3, entry_ids: ["e710", "e711", "e712"] },
    ];
    E.T.setState({ ok: true, agents: [{ pane_id: "w1:1", name: "wk-1", status: "working", is_agent: true, cwd: "/tmp/app" }], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true }, entries, workers: [], topics, pending: [], todos: [], pinned: [] });
    E.T.setReadCursor("e712");
    E.T.setView(null);
    E.T.renderSide();

    // Give the collie scroller real scrollable geometry (maxScroll = 1600 - 400 = 1200).
    const sc = E.T.getCollieScroller();
    sc.clientHeight = 400;
    sc.scrollHeight = 1600;

    // Case I-1: Home -> Topic Alpha -> scroll mid-thread (240) -> jump to Pane (#/p/w1:1) -> history.back() ->
    // must restore fromMobileHome="mobile-home" AND preserve scrollTop=240 (not 1200!), and < returns to Home.
    E.ctx.location.hash = "#/collie?topic=e700";
    E.T.route();
    assert.equal(E.T.getView(), "collie", label + ": I-1 enters collie topic e700");
    assert.equal(E.T.getActiveThreadRoot(), "e700", label + ": I-1 active root e700");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": I-1 records mobile-home origin");
    assert.equal(sc.scrollTop, 1200, label + ": I-1 first open scrolls cleanly to bottom");
    assert.equal(E.T.getStickBottom(), true, label + ": I-1 first open sticks bottom");

    // Simulate user scrolling up to mid-thread reading position (240) before jumping to a pane.
    sc.scrollTop = 240;
    E.ctx.location.hash = "#/p/w1:1";
    E.T.route();
    assert.equal(E.T.getView(), "pane", label + ": I-1 navigated from topic to pane");

    // Browser Back from pane -> #/collie?topic=e700 (prevView="pane" !== null, collieHashTopic="e700" non-empty!).
    E.ctx.history.back();
    assert.equal(E.T.getView(), "collie", label + ": I-1 back from pane returns to collie");
    assert.equal(E.T.getActiveThreadRoot(), "e700", label + ": I-1 back restores topic e700");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": I-1 back restores savedThread.fromMobileHome despite non-empty collieHashTopic & prevView=pane");
    assert.equal(sc.scrollTop, 240, label + ": I-1 back preserves saved reading scrollTop=240 without clobbering to bottom");
    assert.equal(E.T.getStickBottom(), false, label + ": I-1 back does not force stickBottom over saved reading position");

    // Clicking #tsb-mob-back (<) must return straight to Mobile Home, not Main Chat.
    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": I-1 #tsb-mob-back after returning from pane goes straight back to Mobile Home");

    // Case I-2: Main Chat -> enter Topic Alpha -> scroll mid-thread (310) -> Back to Mobile Home ->
    // Browser Forward (prevView=null, collieHashTopic="e700") -> must keep fromMobileHome="" (NOT mobile-home!),
    // preserve scrollTop=310, and < returns to Main Chat.
    E.ctx.location.hash = "#/collie";
    E.T.route();
    assert.equal(E.T.getView(), "collie", label + ": I-2 enters main chat");
    assert.equal(E.T.getSubOrigin(), "", label + ": I-2 main chat origin is empty");
    E.T.enterTopicFilter("e700", "", "e702", { defaultBottom: true, ignoreSavedPos: true });
    assert.equal(E.T.getActiveThreadRoot(), "e700", label + ": I-2 enters topic e700 from main chat");
    assert.equal(E.ctx.location.hash, "#/collie?topic=e700", label + ": I-2 syncs ?topic=e700 into hash");
    sc.scrollTop = 310;
    E.ctx.history.back();
    assert.equal(E.T.getView(), null, label + ": I-2 back returns to Mobile Home");

    E.ctx.history.forward();
    assert.equal(E.T.getView(), "collie", label + ": I-2 forward returns to topic e700");
    assert.equal(E.T.getActiveThreadRoot(), "e700", label + ": I-2 forward activates e700");
    assert.equal(E.T.getSubOrigin(), "", label + ": I-2 forward preserves fromMobileHome=false even when prevView===null");
    assert.equal(sc.scrollTop, 310, label + ": I-2 forward preserves saved reading scrollTop=310");
    assert.equal(E.T.getStickBottom(), false, label + ": I-2 forward does not force stickBottom");

    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.T.getView(), "collie", label + ": I-2 #tsb-mob-back exits to Main Chat (not Mobile Home)");
    assert.equal(E.T.getActiveThreadRoot(), null, label + ": I-2 #tsb-mob-back clears topic filter");

    // Return to Mobile Home cleanly before I-3.
    E.ctx.history.back();
    assert.equal(E.T.getView(), null, label + ": I-3 starts on Mobile Home");

    // Case I-3: Fresh direct open to Topic Alpha (saved in _topicScrollPos at scrollTop=310, wasExistingIdx=false)
    // must honor _topicScrollPos (310, not clobbered to bottom 1200); brand-new Topic Beta (no saved pos) scrolls to bottom (1200).
    E.ctx.location.hash = "#/collie?topic=e700";
    E.T.route();
    assert.equal(E.T.getActiveThreadRoot(), "e700", label + ": I-3 fresh open activates e700");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": I-3 fresh open from home sets mobile-home origin");
    assert.equal(sc.scrollTop, 310, label + ": I-3 fresh open honors saved _topicScrollPos=310 without clobbering to bottom");
    assert.equal(E.T.getStickBottom(), false, label + ": I-3 fresh open with saved pos does not force stickBottom");

    E.getEl("#tsb-mob-back").dispatch("click");
    assert.equal(E.T.getView(), null, label + ": I-3 back to Mobile Home");

    // Fresh open of brand-new Topic Beta (never scrolled up, no _topicScrollPos entry) must scroll to bottom (1200).
    sc.scrollTop = 0;
    E.ctx.location.hash = "#/collie?topic=e710";
    E.T.route();
    assert.equal(E.T.getActiveThreadRoot(), "e710", label + ": I-3 brand-new topic e710 active");
    assert.equal(E.T.getSubOrigin(), "mobile-home", label + ": I-3 brand-new topic from home sets mobile-home origin");
    assert.equal(sc.scrollTop, 1200, label + ": I-3 brand-new topic with no saved reading pos scrolls cleanly to bottom");
    assert.equal(E.T.getStickBottom(), true, label + ": I-3 brand-new topic sticks to bottom");
  }
}

console.log("OK: Mobile Home v0.5.1 tests passed");
`

	out, err := runNodeScript(t, "", script, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("mobile home v0.5.1 test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OK: Mobile Home v0.5.1 tests passed") {
		t.Fatalf("unexpected output:\n%s", string(out))
	}
}
