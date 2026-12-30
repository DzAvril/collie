package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMobileWorkerQuickSwitchLite(t *testing.T) {
	t.Parallel()

	// 1. Modular health & zero hardcoded hex color / zero scrub-lens checks.
	for _, rel := range []string{
		"js/18b-mobile-worker-switcher.js",
		"css/01f-mobile-worker-switch.css",
	} {
		b, err := rawFS.ReadFile(rel)
		if err != nil {
			t.Fatalf("read web/%s: %v", rel, err)
		}
		src := string(b)
		if n := strings.Count(src, "\n"); n >= 800 {
			t.Fatalf("web/%s has %d lines, must stay <800 lines", rel, n)
		}
		if strings.Contains(src, "wd-scrub-lens") || strings.Contains(src, "is-scrubbing") {
			t.Fatalf("web/%s must not include header horizontal scrub gesture (lite scope)", rel)
		}
		if strings.Contains(src, "mob-wk-foot-hint") || strings.Contains(src, "switchMainFootHint") {
			t.Fatalf("web/%s must not retain removed footer hint markup/style", rel)
		}
	}
	swCSSBytes, err := rawFS.ReadFile("css/01f-mobile-worker-switch.css")
	if err != nil {
		t.Fatalf("read css/01f-mobile-worker-switch.css: %v", err)
	}
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).FindString(string(swCSSBytes)); m != "" {
		t.Fatalf("css/01f-mobile-worker-switch.css must use global CSS tokens only, found hardcoded hex %q", m)
	}

	// 2. HTML / CSS / demo parity contracts.
	rawHTML, err := rawFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read web/index.html: %v", err)
	}
	demoHTML, err := os.ReadFile(filepath.Join("..", "docs", "demo", "index.html"))
	if err != nil {
		t.Fatalf("read docs/demo/index.html: %v", err)
	}
	for _, pair := range [][2]string{{"web/index.html", string(rawHTML)}, {"docs/demo/index.html", string(demoHTML)}} {
		label, html := pair[0], pair[1]
		for _, want := range []string{
			`id="mob-left-island"`,
			`id="mob-drawer-btn"`,
			`id="mob-left-sep"`,
			`id="mob-live-btn"`,
			`id="mob-live-dot"`,
			`id="mob-drawer-cnt"`,
			`id="mob-topic-sep"`,
			`id="mob-topic-wk-btn"`,
			`id="mob-topic-wk-dot"`,
			`id="mob-topic-wk-cnt"`,
			`id="wd-title-wrap"`,
			`id="wd-switch-pill"`,
			`id="wd-switch-idx"`,
			`id="wd-switch-dot"`,
			`id="mob-wk-switch-pop"`,
			`popover="auto"`,
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("%s missing required markup %q", label, want)
			}
		}
		if strings.Contains(html, "wd-scrub-lens") {
			t.Fatalf("%s must not include header horizontal scrub lens", label)
		}
	}

	webCSS := string(AppCSS())
	demoCSS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	for _, pair := range [][2]string{{"web/app.css", webCSS}, {"docs/demo/app.css", string(demoCSS)}} {
		label, css := pair[0], pair[1]
		for _, want := range []string{
			".mob-left-island.has-live",
			".mob-live-btn",
			".mob-live-dot.is-warn",
			".wd-switch-pill",
			".wd-switch-pill.has-sibling-warn",
			".mob-wk-pop[popover]",
			"@supports (position-area: block-end)",
			"@supports not (position-area: block-end)",
			"position-anchor: --mob-wk-main-anchor;",
			"position-anchor: --mob-wk-topic-anchor;",
			"position-anchor: --mob-wk-drawer-anchor;",
			".topic-crumb.has-topic-wk:not(.is-renaming)",
		} {
			if !strings.Contains(css, want) {
				t.Fatalf("%s missing required CSS %q", label, want)
			}
		}
	}

	// 3. Runtime VM behavioral verification across web/ and docs/demo/ bundles.
	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	workerJSPath := filepath.Join(tmpDir, "app-worker.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(workerJSPath, AppWorkerJS(), 0o600); err != nil {
		t.Fatalf("write app-worker.js: %v", err)
	}
	demoAppPath := filepath.Join("..", "docs", "demo", "app.js")
	demoWorkerPath := filepath.Join("..", "docs", "demo", "app-worker.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const marker = "  boot();\n})();";

function bootEnv(label, appPath, workerPath, { width = 390 } = {}) {
  const raw = fs.readFileSync(appPath, "utf8");
  const idx = raw.lastIndexOf(marker);
  assert.ok(idx >= 0, label + ": missing boot marker");
  const workerRaw = fs.readFileSync(workerPath, "utf8");

  const storage = new Map();
  const byId = new Map();
  const docListeners = new Map();
  const winListeners = new Map();
  let curNow = 1000;
  let activeEl = null;

  function makeEl(id = "", tag = "DIV") {
    const attrs = new Map();
    const cls = new Set();
    const listeners = new Map();
    let popoverOpen = false;
    const el = {
      id, tagName: tag, nodeType: 1, hidden: false, disabled: false, inert: false,
      innerHTML: "", textContent: "", title: "", value: "", tabIndex: 0, isConnected: true,
      scrollTop: 0, scrollHeight: 400, clientHeight: 400, offsetWidth: 80, offsetHeight: 40,
      dataset: {}, children: [], parentElement: null,
      style: {
        _map: new Map(),
        setProperty(k, v) { this._map.set(k, String(v)); this[k] = String(v); },
        removeProperty(k) { this._map.delete(k); delete this[k]; },
        getPropertyValue(k) { return this._map.get(k) || ""; },
      },
      className: "",
      classList: {
        add(...xs) { xs.forEach((x) => x && cls.add(x)); el.className = [...cls].join(" "); },
        remove(...xs) { xs.forEach((x) => cls.delete(x)); el.className = [...cls].join(" "); },
        toggle(x, f) { const on = f === undefined ? !cls.has(x) : !!f; if (on) cls.add(x); else cls.delete(x); el.className = [...cls].join(" "); return on; },
        contains: (x) => cls.has(x),
      },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
      hasAttribute(k) { return attrs.has(k); },
      removeAttribute(k) { attrs.delete(k); },
      addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
      removeEventListener(t, fn) { const a = listeners.get(t); if (a) listeners.set(t, a.filter((x) => x !== fn)); },
      dispatch(t, ev = {}) {
        const e = { type: t, target: el, currentTarget: el, detail: 1, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, stopImmediatePropagation() {}, ...ev };
        for (const fn of (listeners.get(t) || [])) fn(e);
        return e;
      },
      showPopover() {
        if (popoverOpen) return;
        popoverOpen = true;
        el.dispatch("toggle", { newState: "open", oldState: "closed" });
      },
      hidePopover() {
        if (!popoverOpen) return;
        popoverOpen = false;
        el.dispatch("toggle", { newState: "closed", oldState: "open" });
      },
      matches(sel) {
        if (sel === ":popover-open") return popoverOpen;
        if (id && sel === "#" + id) return true;
        return false;
      },
      append(...xs) { xs.forEach((c) => { if (c && typeof c === "object") c.parentElement = el; el.children.push(c); }); },
      appendChild(c) { if (c && typeof c === "object") c.parentElement = el; el.children.push(c); return c; },
      prepend(...xs) { el.append(...xs); },
      remove() {},
      focus() { activeEl = el; },
      blur() { if (activeEl === el) activeEl = null; },
      contains(t) { return t === el || el.children.some((c) => c === t || c?.contains?.(t)); },
      closest(sel) {
        if (!sel) return null;
        if (id && sel.includes("#" + id)) return el;
        return null;
      },
      querySelector(sel) {
        if (!sel) return null;
        if (sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
        if (sel === ".wd-head" || sel === "#worker-drawer .wd-head") return getEl("wd-head");
        return null;
      },
      querySelectorAll: () => [],
      getBoundingClientRect: () => ({ top: 8, bottom: 48, left: 12, right: 112, width: 100, height: 40 }),
    };
    if (id) byId.set(id, el);
    return el;
  }
  const getEl = (id) => {
    const clean = id.startsWith("#") ? id.slice(1) : id;
    if (!byId.has(clean)) makeEl(clean);
    return byId.get(clean);
  };

  // Pre-create key DOM nodes so relationships match real web/index.html.
  const bodyEl = getEl("body");
  bodyEl.classList.add("show-main");
  const appEl = getEl("app");
  const vCollie = getEl("v-collie");
  const wdDrawer = getEl("worker-drawer");
  wdDrawer.hidden = true;
  const wdHead = getEl("wd-head");
  const wdTitleWrap = getEl("wd-title-wrap");
  const wdSwitchPill = getEl("wd-switch-pill");
  wdSwitchPill.hidden = true;
  const wdSwitchIdx = getEl("wd-switch-idx");
  const wdSwitchDot = getEl("wd-switch-dot");
  wdSwitchDot.hidden = true;
  wdTitleWrap.append(getEl("wd-title"), wdSwitchPill);
  const leftIsland = getEl("mob-left-island");
  const mobDrawerBtn = getEl("mob-drawer-btn");
  const mobLeftSep = getEl("mob-left-sep");
  const mobLiveBtn = getEl("mob-live-btn");
  const mobLiveDot = getEl("mob-live-dot");
  const mobDrawerCnt = getEl("mob-drawer-cnt");
  leftIsland.append(mobDrawerBtn, mobLeftSep, mobLiveBtn);
  mobLiveBtn.append(mobLiveDot, mobDrawerCnt);
  const topicCrumb = getEl("topic-crumb");
  const mobTopicSep = getEl("mob-topic-sep");
  mobTopicSep.hidden = true;
  const mobTopicWkBtn = getEl("mob-topic-wk-btn");
  mobTopicWkBtn.hidden = true;
  const mobTopicWkDot = getEl("mob-topic-wk-dot");
  const mobTopicWkCnt = getEl("mob-topic-wk-cnt");
  mobTopicWkCnt.hidden = true;
  mobTopicWkBtn.append(mobTopicWkDot, mobTopicWkCnt);
  topicCrumb.append(getEl("tc-track"), mobTopicSep, mobTopicWkBtn);
  const switchPop = getEl("mob-wk-switch-pop");
  switchPop.setAttribute("popover", "auto");
  getEl("today-pane");
  getEl("mob-home-seg");
  getEl("mob-seg-today");
  getEl("mob-seg-chat");
  getEl("side-full");
  getEl("mob-sheet-root-scroll");
  getEl("notes-pane").classList.add("is-hidden");

  const injected = raw.slice(0, idx) + "\n" +
    "  globalThis.__T = {\n" +
    "    setState: (s) => { state = s; },\n" +
    "    setSup: (s) => { sup = s; },\n" +
    "    setExt: (x) => { ext = x; },\n" +
    "    setView: (v) => { view = v; },\n" +
    "    setBooted: (b) => { booted = b; },\n" +
    "    setActiveTopic: (rootId, fallbackTopic = \"\") => { activeThreadRoot = rootId || \"\"; _topicFilterFallbackTopic = fallbackTopic || \"\"; },\n" +
    "    getMobDrawerOpen: () => mobDrawerOpen,\n" +
    "    getActiveWorkerKey: () => activeWorkerKey,\n" +
    "    getDrawerReturnStack: () => drawerReturnStack.slice(),\n" +
    "    syncMobileHomeTopbar: (o) => syncMobileHomeTopbar(o),\n" +
    "    syncMobileTopicWorkerPill,\n" +
    "    collectLiveSwitchWorkers,\n" +
    "    collectTopicSwitchWorkers,\n" +
    "    handleMobileLiveTriggerClick,\n" +
    "    handleMobileTopicWorkerTriggerClick,\n" +
    "    toggleMobileWorkerSwitcher,\n" +
    "    openMobileWorkerSwitcher,\n" +
    "    closeMobileWorkerSwitcher,\n" +
    "    isMobileWorkerSwitcherOpen,\n" +
    "    syncWorkerDrawerSwitcher,\n" +
    "    openWorkerDrawer,\n" +
    "    closeWorkerDrawer,\n" +
    "    mountAppWorkerIfRegistered,\n" +
    "    buildAppWorkerHost,\n" +
    "    setLang: (l) => { window.CollieI18n.setLang(l); },\n" +
    "  };\n})();";

  const ctx = {
    console, Math, Date, JSON, RegExp, Array, Object, String, Number, Boolean, Set, Map, WeakMap, Promise, Error,
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
    setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
    requestAnimationFrame: (fn) => { try { fn(curNow); } catch {} return 1; }, cancelAnimationFrame() {},
    performance: { now: () => curNow },
    advanceTime: (ms) => { curNow += ms; },
    innerWidth: width, innerHeight: 844, devicePixelRatio: 2,
    navigator: { userAgent: "Mozilla/5.0 (iPhone)", language: "zh-CN" },
    location: { protocol: "http:", host: "127.0.0.1:7788", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hash: "#/collie" },
    history: { state: null, replaceState(s) { this.state = s; }, pushState(s) { this.state = s; }, back() {}, go() {} },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    matchMedia: (q) => ({ matches: q.includes("max-width: 760px") ? ctx.innerWidth <= 760 : false, addEventListener() {}, removeEventListener() {} }),
    addEventListener(t, fn) { if (!winListeners.has(t)) winListeners.set(t, []); winListeners.get(t).push(fn); },
    removeEventListener() {},
    dispatchWin(t, ev = {}) { for (const fn of (winListeners.get(t) || [])) fn({ type: t, ...ev }); },
    dispatchEvent() {},
    CSS: { escape: (s) => s, supports: () => true },
    HTMLElement: class {}, Element: class {}, Node: class {},
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    EventSource: class { addEventListener() {} close() {} },
    fetch: async () => ({ ok: true, status: 200, headers: { get: () => "application/json" }, text: async () => "{}", json: async () => ({}) }),
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    document: {
      hidden: false, visibilityState: "visible",
      get activeElement() { return activeEl; },
      hasFocus: () => true,
      head: getEl("head"), body: bodyEl, documentElement: getEl("html"), title: "Collie",
      addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
      removeEventListener() {},
      dispatchDoc(t, ev = {}) {
        const e = { type: t, target: bodyEl, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, stopImmediatePropagation() {}, ...ev };
        for (const fn of (docListeners.get(t) || [])) fn(e);
        return e;
      },
      querySelector(sel) {
        if (!sel || sel === "dialog[open]") return null;
        if (sel === ".side") return getEl("side");
        if (sel === ".main") return getEl("main");
        if (sel === "#worker-drawer .wd-head") return wdHead;
        if (sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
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
  vm.runInContext(injected, ctx, { filename: label + ":app.js" });
  vm.runInContext(workerRaw, ctx, { filename: label + ":app-worker.js" });

  // Mount lazy worker bundle right away so openWorkerDrawer runs synchronously.
  const wApi = ctx.__T.mountAppWorkerIfRegistered();
  assert.ok(wApi, label + ": app-worker registered & mounted");

  return { T: ctx.__T, ctx, getEl };
}

const ago = (m) => new Date(Date.now() - m * 60000).toISOString();
const oneMachine = [{ id: "", name: "local", local: true, online: true }];

for (const [label, appPath, workerPath] of [
  ["web", process.argv[1], process.argv[2]],
  ["docs/demo", process.argv[3], process.argv[4]],
]) {
  // ─── Case 1: 0 running tasks -> 40x40 pure circle, tapping dog opens workspace ───
  {
    const E = bootEnv(label, appPath, workerPath, { width: 390 });
    E.T.setLang("zh");
    E.T.setView("collie");
    E.T.setBooted(true);
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true, context: 20 }, entries: [], topics: [], workers: [], pending: [], todos: [], pinned: [] });
    E.T.syncMobileHomeTopbar({ immediate: true });

    assert.equal(E.getEl("#mob-left-island").hidden, false, label + ": left island visible");
    assert.equal(E.getEl("#mob-left-island").classList.contains("has-live"), false, label + ": 0 tasks keeps pure circle (no .has-live)");
    assert.equal(E.getEl("#mob-drawer-btn").classList.contains("has-cnt"), false, label + ": 0 tasks omits .has-cnt");
    assert.equal(E.getEl("#mob-left-sep").hidden, true, label + ": 0 tasks hides separator");
    assert.equal(E.getEl("#mob-live-btn").hidden, true, label + ": 0 tasks hides live trigger");
    assert.equal(E.getEl("#mob-drawer-cnt").hidden, true, label + ": 0 tasks hides count");

    E.getEl("#mob-drawer-btn").dispatch("click");
    assert.equal(E.T.getMobDrawerOpen(), true, label + ": left half opens workspace Dog Page");
  }

  // ─── Case 2: 1 running task -> split pill [Dog | ● 1], 1-tap direct jump into drawer, static title ───
  {
    const E = bootEnv(label, appPath, workerPath, { width: 390 });
    E.T.setLang("zh");
    E.T.setView("collie");
    E.T.setBooted(true);
    E.T.setState({
      ok: true,
      agents: [{ pane_id: "w1:p1", name: "fix-topbar", label: "重构顶栏动画", status: "working", is_agent: true, created_at: ago(3) }],
      shells: [], machines: oneMachine,
    });
    E.T.setSup({
      router: { status: "idle", alive: true, context: 20 },
      entries: [], topics: [], pending: [], todos: [], pinned: [],
      workers: [{ name: "fix-topbar", label: "重构顶栏动画", pane_id: "w1:p1", status: "working", created_at: ago(3) }],
    });
    E.T.syncMobileHomeTopbar({ immediate: true });

    assert.equal(E.getEl("#mob-left-island").classList.contains("has-live"), true, label + ": 1 task expands left island");
    assert.equal(E.getEl("#mob-left-sep").hidden, false, label + ": 1 task reveals separator");
    assert.equal(E.getEl("#mob-live-btn").hidden, false, label + ": 1 task reveals right live trigger");
    assert.equal(E.getEl("#mob-live-btn").classList.contains("has-warn"), false, label + ": healthy single task is not amber");
    assert.equal(E.getEl("#mob-drawer-cnt").textContent, "1", label + ": single task shows count 1");

    // Tapping right half jumps 1-step directly into #worker-drawer without opening popover.
    E.getEl("#mob-live-btn").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": 1 task does not open switcher popover");
    assert.equal(E.T.getActiveWorkerKey(), "fix-topbar", label + ": 1 task opens worker drawer directly");
    assert.equal(E.getEl("#worker-drawer").hidden, false, label + ": worker drawer visible");
    assert.equal(E.getEl("#wd-title-wrap").classList.contains("is-switchable"), false, label + ": single task keeps drawer title static");
    assert.equal(E.getEl("#wd-switch-pill").hidden, true, label + ": single task hides inline switch pill");
  }

  // ─── Case 3: 1 lone blocked task (0 busy, 1 blocked) -> amber split pill + 1-tap direct jump ───
  {
    const E = bootEnv(label, appPath, workerPath, { width: 390 });
    E.T.setLang("zh");
    E.T.setView("collie");
    E.T.setBooted(true);
    E.T.setState({
      ok: true,
      agents: [{ pane_id: "w8:p1", name: "review-auth", label: "修复登录态", status: "blocked", is_agent: true, created_at: ago(5) }],
      shells: [], machines: oneMachine,
    });
    E.T.setSup({
      router: { status: "idle", alive: true, context: 20 },
      entries: [], topics: [], pending: [], todos: [], pinned: [],
      workers: [{ name: "review-auth", label: "修复登录态", pane_id: "w8:p1", status: "blocked", created_at: ago(5) }],
    });
    E.T.syncMobileHomeTopbar({ immediate: true });

    assert.equal(E.getEl("#mob-left-island").classList.contains("has-live"), true, label + ": lone blocked task expands left island");
    assert.equal(E.getEl("#mob-drawer-cnt").textContent, "1", label + ": lone blocked task shows count 1");
    assert.equal(E.getEl("#mob-live-btn").classList.contains("has-warn"), true, label + ": blocked task turns live trigger amber");
    assert.ok(E.getEl("#mob-live-dot").className.includes("is-warn"), label + ": blocked task turns live dot amber");
    assert.ok(E.getEl("#mob-drawer-cnt").className.includes("is-warn"), label + ": blocked task turns count amber");

    E.getEl("#mob-live-btn").dispatch("click");
    assert.equal(E.T.getActiveWorkerKey(), "review-auth", label + ": tapping lone blocked pill jumps straight to blocked worker");
  }

  // ─── Case 4 & 5: Multi parallel (blocked + error + working + recentDone) + main popover + drawer in-place switch preserving drawerReturnStack ───
  {
    const E = bootEnv(label, appPath, workerPath, { width: 390 });
    E.T.setLang("zh");
    E.T.setView("collie");
    E.T.setBooted(true);
    const agents = [
      { pane_id: "w2:p1", name: "wk-run", label: "重构顶栏动画", status: "working", is_agent: true, created_at: ago(4) },
      { pane_id: "w1:p1", name: "wk-blk", label: "修复登录态过期", status: "blocked", is_agent: true, created_at: ago(6) },
      { pane_id: "w3:p1", name: "wk-err", label: "压测指标对账", status: "error", is_agent: true, seen: false, created_at: ago(2), last_error: "exit 1" },
      { pane_id: "w4:p1", name: "wk-done", label: "生成变更说明", status: "done", is_agent: true, seen: false, created_at: ago(8), updated: ago(1) },
    ];
    const workers = [
      { name: "wk-run", label: "重构顶栏动画", pane_id: "w2:p1", status: "working", created_at: ago(4) },
      { name: "wk-blk", label: "修复登录态过期", pane_id: "w1:p1", status: "blocked", created_at: ago(6) },
      { name: "wk-err", label: "压测指标对账", pane_id: "w3:p1", status: "error", created_at: ago(2), last_error: "exit 1" },
      { name: "wk-done", label: "生成变更说明", pane_id: "w4:p1", status: "done", created_at: ago(8), report_at: ago(1), last_report: "已输出变更说明" },
    ];
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true, context: 20 }, entries: [], topics: [], pending: [], todos: [], pinned: [], workers });
    E.T.syncMobileHomeTopbar({ immediate: true });

    assert.equal(E.getEl("#mob-drawer-cnt").textContent, "3", label + ": active count excludes recently-done worker (3)");
    assert.equal(E.getEl("#mob-live-btn").classList.contains("has-warn"), true, label + ": blocked/error turns right half amber");

    // Tap right half -> opens shared switcher popover in main mode.
    E.getEl("#mob-live-btn").dispatch("click");
    const pop = E.getEl("#mob-wk-switch-pop");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": 2+ tasks opens switcher popover");
    assert.equal(pop.dataset.mode, "main", label + ": popover mode is main");
    assert.equal(E.getEl("#mob-live-btn").getAttribute("aria-expanded"), "true", label + ": live trigger aria-expanded=true");
    assert.equal(E.getEl("#mob-left-island").classList.contains("is-pop-open"), true, label + ": left island gets .is-pop-open");

    const html = pop.innerHTML;
    const idxBlk = html.indexOf("修复登录态过期");
    const idxErr = html.indexOf("压测指标对账");
    const idxRun = html.indexOf("重构顶栏动画");
    const idxSep = html.indexOf("mob-wk-sep");
    const idxDone = html.indexOf("生成变更说明");
    assert.ok(idxBlk >= 0 && idxErr > idxBlk && idxRun > idxErr, label + ": popover sorts blocked -> error -> working");
    assert.ok(idxSep > idxRun && idxDone > idxSep, label + ": recently-done retained at bottom after divider");
    assert.ok(html.includes('data-mob-wk-all="1"') && html.includes("全部工作区"), label + ": main popover includes All workspaces footer");
    assert.ok(!html.includes("mob-wk-foot-hint") && !html.includes("点任一任务直达详情") && !html.includes("Tap a task to open details"), label + ": main popover omits redundant left footer hint");

    // Anti-bounce: pointerdown on trigger + click closes without re-opening.
    E.ctx.document.dispatchDoc("pointerdown", { target: E.getEl("#mob-live-btn") });
    pop.hidePopover();
    E.ctx.advanceTime(25);
    E.getEl("#mob-live-btn").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": clicking open trigger closes without bounce-reopen");

    // Reopen and click footer "全部工作区 →" -> opens Dog Page.
    E.ctx.advanceTime(500);
    E.getEl("#mob-live-btn").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": popover reopens cleanly");
    const fakeAllBtn = { dataset: { mobWkAll: "1" } };
    pop.dispatch("click", { target: { closest: (s) => (s === "[data-mob-wk-all]" ? fakeAllBtn : null) } });
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": footer click closes popover");
    assert.equal(E.T.getMobDrawerOpen(), true, label + ": footer All workspaces opens Dog Page");

    // Open worker #3 (wk-run) from Notebook with returnTo stack.
    E.T.openWorkerDrawer({ worker: "wk-run", paneId: "w2:p1", returnTo: { kind: "notes", tab: "topics" } });
    assert.equal(E.T.getActiveWorkerKey(), "wk-run", label + ": opened wk-run in drawer");
    assert.equal(E.T.getDrawerReturnStack().length, 1, label + ": drawerReturnStack has 1 entry (notes)");
    assert.equal(E.T.getDrawerReturnStack()[0].kind, "notes", label + ": return stack top is notes");
    assert.equal(E.getEl("#wd-title-wrap").classList.contains("is-switchable"), true, label + ": drawer title switchable when 2+ active");
    assert.equal(E.getEl("#wd-switch-pill").hidden, false, label + ": inline switch pill visible");
    assert.equal(E.getEl("#wd-switch-idx").textContent, "3/3", label + ": shows 3/3 for 3rd sorted active task");
    assert.equal(E.getEl("#wd-switch-pill").classList.contains("has-sibling-warn"), true, label + ": sibling blocked/error lights amber pill");
    assert.equal(E.getEl("#wd-switch-dot").hidden, false, label + ": sibling amber dot visible");

    // Tap drawer title area -> opens SAME popover in drawer mode.
    E.getEl("#wd-title-wrap").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": tapping drawer title opens shared switcher");
    assert.equal(pop.dataset.mode, "drawer", label + ": shared popover switches to drawer mode");
    assert.ok(pop.innerHTML.includes('aria-current="true"'), label + ": current worker marked with aria-current");
    assert.ok(!pop.innerHTML.includes('data-mob-wk-all="1"'), label + ": drawer popover omits main footer");

    // Escape closes ONLY switcher popover, keeping #worker-drawer open.
    E.ctx.document.dispatchDoc("keydown", { key: "Escape" });
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": Escape closes drawer switcher popover");
    assert.equal(E.getEl("#worker-drawer").hidden, false, label + ": Escape keeps worker drawer open");

    // Reopen drawer switcher and pick wk-blk -> switches IN PLACE and preserves drawerReturnStack!
    E.ctx.advanceTime(200);
    E.getEl("#wd-title-wrap").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": drawer switcher reopens");
    const fakeBlkRow = { dataset: { mobWkKey: "p:w1:p1" } };
    pop.dispatch("click", { target: { closest: (s) => (s === "[data-mob-wk-key]" ? fakeBlkRow : null) } });
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": picking sibling closes popover");
    assert.equal(E.T.getActiveWorkerKey(), "wk-blk", label + ": switched in-place to wk-blk");
    assert.equal(E.getEl("#worker-drawer").hidden, false, label + ": drawer remains open without exiting");
    assert.equal(E.T.getDrawerReturnStack().length, 1, label + ": drawerReturnStack length preserved after in-place switch");
    assert.equal(E.T.getDrawerReturnStack()[0].kind, "notes", label + ": drawerReturnStack still points back to notes");
    assert.equal(E.getEl("#wd-switch-idx").textContent, "1/3", label + ": pill index updated to 1/3");

    // Clear sibling error (mark seen) -> now only current worker wk-blk is blocked -> sibling warn dot turns OFF!
    agents[2].seen = true;
    E.T.syncWorkerDrawerSwitcher();
    assert.equal(E.getEl("#wd-switch-idx").textContent, "1/2", label + ": pill index updates to 1/2 after error retired");
    assert.equal(E.getEl("#wd-switch-pill").classList.contains("has-sibling-warn"), false, label + ": no other blocked/error sibling clears amber pill");
    assert.equal(E.getEl("#wd-switch-dot").hidden, true, label + ": sibling amber dot hidden when only current is blocked");

    // ─── Case 6: Desktop resize keeps shared drawer switcher active while hiding mobile-only main island ───
    E.ctx.advanceTime(200);
    E.getEl("#wd-title-wrap").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": drawer popover open before resize");
    E.getEl("#app").classList.add("side-collapsed");
    E.ctx.innerWidth = 1440;
    E.ctx.dispatchWin("resize");
    E.T.syncWorkerDrawerSwitcher();
    E.T.syncMobileHomeTopbar({ immediate: true });
    assert.equal(E.getEl("#mob-left-island").hidden, true, label + ": desktop viewport hides mobile left island");
    assert.equal(E.getEl("#wd-switch-pill").hidden, false, label + ": desktop drawer keeps inline switch pill visible");
    assert.equal(E.getEl("#wd-switch-idx").textContent, "1/2", label + ": desktop drawer pill shows 1/2");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": desktop resize keeps drawer popover open");
    assert.ok(pop.innerHTML.includes('data-mob-wk-all="side"'), label + ": desktop collapsed-sidebar drawer popover exposes expand-sidebar footer");

    // In-place desktop drawer switch works & preserves drawerReturnStack.
    const fakeRunRow = { dataset: { mobWkKey: "p:w2:p1" } };
    pop.dispatch("click", { target: { closest: (s) => (s === "[data-mob-wk-key]" ? fakeRunRow : null) } });
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": desktop pick closes popover");
    assert.equal(E.T.getActiveWorkerKey(), "wk-run", label + ": desktop drawer switches in-place to wk-run");
    assert.equal(E.getEl("#wd-switch-idx").textContent, "2/2", label + ": desktop pill updates to 2/2");
    assert.equal(E.getEl("#wd-switch-pill").classList.contains("has-sibling-warn"), true, label + ": desktop pill highlights blocked sibling");
    assert.equal(E.T.getDrawerReturnStack().length, 1, label + ": desktop in-place switch preserves drawerReturnStack");

    // Desktop single active worker still shows 1/1 pill when drawer is open.
    E.T.setState({
      ok: true,
      agents: [{ pane_id: "w2:p1", name: "wk-run", label: "重构顶栏动画", status: "working", is_agent: true, created_at: ago(4) }],
      shells: [], machines: oneMachine,
    });
    E.T.setSup({
      router: { status: "idle", alive: true, context: 20 },
      entries: [], topics: [], pending: [], todos: [], pinned: [],
      workers: [{ name: "wk-run", label: "重构顶栏动画", pane_id: "w2:p1", status: "working", created_at: ago(4) }],
    });
    E.T.syncWorkerDrawerSwitcher();
    assert.equal(E.getEl("#wd-switch-pill").hidden, false, label + ": desktop drawer shows pill even for 1 active worker");
    assert.equal(E.getEl("#wd-switch-idx").textContent, "1/1", label + ": desktop single active worker shows 1/1");

    // Mobile main-mode popover closes when resizing to desktop.
    E.ctx.innerWidth = 390;
    E.T.setState({ ok: true, agents, shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true, context: 20 }, entries: [], topics: [], pending: [], todos: [], pinned: [], workers });
    E.T.closeWorkerDrawer({ immediate: true, dismissAll: true });
    E.T.syncMobileHomeTopbar({ immediate: true });
    E.ctx.advanceTime(500);
    E.getEl("#mob-live-btn").dispatch("click");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": mobile main popover open");
    E.ctx.innerWidth = 1440;
    E.ctx.dispatchWin("resize");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": desktop resize closes mobile main popover");

    // Back to mobile with 0 active tasks -> left island shrinks to pure circle.
    E.ctx.innerWidth = 390;
    E.T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
    E.T.setSup({ router: { status: "idle", alive: true, context: 20 }, entries: [], topics: [], pending: [], todos: [], pinned: [], workers: [] });
    E.T.syncMobileHomeTopbar({ immediate: true });
    assert.equal(E.getEl("#mob-left-island").hidden, false, label + ": mobile left island restored");
    assert.equal(E.getEl("#mob-left-island").classList.contains("has-live"), false, label + ": 0 tasks restores pure circle");
    assert.equal(E.getEl("#mob-live-btn").hidden, true, label + ": 0 tasks hides live trigger");
  }

  // ─── Case 7: Mobile single-topic split left island [< Topic | ● N] + shared popover ───
  {
    const E = bootEnv(label, appPath, workerPath, { width: 390 });
    E.T.setLang("zh");
    E.T.setView("collie");
    E.T.setBooted(true);
    E.T.setActiveTopic("e100", "v0.5.3迭代跟进");

    // 7a. Quiet topic (only done/idle workers in this topic, plus a live worker in another topic) -> pure [< Topic], no split pill.
    E.T.setState({
      ok: true,
      agents: [
        { pane_id: "w10:p1", name: "t-done", label: "本话题已完工", status: "done", is_agent: true, seen: true, created_at: ago(20), updated: ago(15) },
        { pane_id: "w11:p1", name: "other-run", label: "其他话题在跑", status: "working", is_agent: true, created_at: ago(3) },
      ],
      shells: [], machines: oneMachine,
    });
    E.T.setSup({
      router: { status: "idle", alive: true, context: 20 },
      entries: [], pending: [], todos: [], pinned: [],
      topics: [
        { root_id: "e100", topic: "v0.5.3迭代跟进", active_workers: [], workers: ["t-done"] },
        { root_id: "e200", topic: "其他话题", active_workers: ["other-run"], workers: ["other-run"] },
      ],
      workers: [
        { name: "t-done", label: "本话题已完工", pane_id: "w10:p1", topic: "v0.5.3迭代跟进", status: "done", created_at: ago(20), report_at: ago(15) },
        { name: "other-run", label: "其他话题在跑", pane_id: "w11:p1", topic: "其他话题", status: "working", created_at: ago(3) },
      ],
    });
    E.T.syncMobileTopicWorkerPill();
    assert.equal(E.getEl("#topic-crumb").classList.contains("has-topic-wk"), false, label + ": quiet topic omits .has-topic-wk");
    assert.equal(E.getEl("#mob-topic-sep").hidden, true, label + ": quiet topic hides divider");
    assert.equal(E.getEl("#mob-topic-wk-btn").hidden, true, label + ": quiet topic hides right ● N button");

    // 7b. Active topic has 2 running workers (1 blocked + 1 working) + 1 recentDone, plus 1 other-topic running worker.
    E.T.setState({
      ok: true,
      agents: [
        { pane_id: "w20:p1", name: "t-run", label: "PR 终检复核", status: "working", is_agent: true, created_at: ago(4) },
        { pane_id: "w21:p1", name: "t-blk", label: "移动端顶栏自验", status: "blocked", is_agent: true, created_at: ago(6) },
        { pane_id: "w22:p1", name: "t-recent", label: "抽屉动画修复", status: "done", is_agent: true, seen: false, created_at: ago(9), updated: ago(2) },
        { pane_id: "w23:p1", name: "other-run", label: "其他话题在跑", status: "working", is_agent: true, created_at: ago(3) },
      ],
      shells: [], machines: oneMachine,
    });
    E.T.setSup({
      router: { status: "idle", alive: true, context: 20 },
      entries: [], pending: [], todos: [], pinned: [],
      topics: [
        { root_id: "e100", topic: "v0.5.3迭代跟进", active_workers: ["t-run", "t-blk"], workers: ["t-run", "t-blk", "t-recent"] },
        { root_id: "e200", topic: "其他话题", active_workers: ["other-run"], workers: ["other-run"] },
      ],
      workers: [
        { name: "t-run", label: "PR 终检复核", pane_id: "w20:p1", topic: "v0.5.3迭代跟进", status: "working", created_at: ago(4) },
        { name: "t-blk", label: "移动端顶栏自验", pane_id: "w21:p1", topic: "v0.5.3迭代跟进", status: "blocked", created_at: ago(6) },
        { name: "t-recent", label: "抽屉动画修复", pane_id: "w22:p1", topic: "v0.5.3迭代跟进", status: "done", created_at: ago(9), report_at: ago(2), last_report: "已合入" },
        { name: "other-run", label: "其他话题在跑", pane_id: "w23:p1", topic: "其他话题", status: "working", created_at: ago(3) },
      ],
    });
    E.T.syncMobileTopicWorkerPill();

    assert.equal(E.getEl("#topic-crumb").classList.contains("has-topic-wk"), true, label + ": active topic enables split pill");
    assert.equal(E.getEl("#mob-topic-sep").hidden, false, label + ": active topic shows divider");
    assert.equal(E.getEl("#mob-topic-wk-btn").hidden, false, label + ": active topic shows right ● N button");
    assert.equal(E.getEl("#mob-topic-wk-cnt").textContent, "2", label + ": count N=2 reflects current topic active workers only");
    assert.equal(E.getEl("#mob-topic-wk-btn").classList.contains("has-warn"), true, label + ": blocked topic worker turns right half amber");
    assert.ok(E.getEl("#mob-topic-wk-dot").className.includes("is-warn"), label + ": blocked topic worker turns dot amber");

    // Clicking ● N opens shared #mob-wk-switch-pop in topic mode with current topic workers first, then recent done, then other active.
    E.getEl("#mob-topic-wk-btn").dispatch("click");
    const pop = E.getEl("#mob-wk-switch-pop");
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), true, label + ": clicking topic ● N opens shared switcher popover");
    assert.equal(pop.dataset.mode, "topic", label + ": popover mode is topic");
    assert.equal(E.getEl("#mob-topic-wk-btn").getAttribute("aria-expanded"), "true", label + ": topic trigger aria-expanded=true");
    assert.equal(E.getEl("#topic-crumb").classList.contains("is-pop-open"), true, label + ": topic crumb gets .is-pop-open");
    const html = pop.innerHTML;
    const iBlk = html.indexOf("移动端顶栏自验");
    const iRun = html.indexOf("PR 终检复核");
    const iDone = html.indexOf("抽屉动画修复");
    const iOther = html.indexOf("其他话题在跑");
    assert.ok(iBlk >= 0 && iRun > iBlk && iDone > iRun && iOther > iDone, label + ": topic popover orders topic blocked -> topic running -> topic recentDone -> other active");
    assert.ok(html.includes('data-mob-wk-all="1"') && html.includes("全部工作区"), label + ": topic popover includes All workspaces footer");

    // Clicking a topic worker row opens its drawer and closes popover.
    const fakeTopicRow = { dataset: { mobWkKey: "p:w20:p1" } };
    pop.dispatch("click", { target: { closest: (s) => (s === "[data-mob-wk-key]" ? fakeTopicRow : null) } });
    assert.equal(E.T.isMobileWorkerSwitcherOpen(), false, label + ": picking topic worker closes popover");
    assert.equal(E.T.getActiveWorkerKey(), "t-run", label + ": picking topic worker opens worker drawer");

    // Desktop viewport hides topic split pill and leaves zero side effects.
    E.ctx.innerWidth = 1440;
    E.T.syncMobileTopicWorkerPill();
    assert.equal(E.getEl("#topic-crumb").classList.contains("has-topic-wk"), false, label + ": desktop viewport removes .has-topic-wk");
    assert.equal(E.getEl("#mob-topic-wk-btn").hidden, true, label + ": desktop viewport hides topic ● N button");

    // ─── Case 8: Desktop drawer switcher groups current-topic active tasks first in topic view ───
    E.T.openWorkerDrawer({ worker: "t-run", paneId: "w20:p1", title: "PR 终检复核" });
    E.T.syncWorkerDrawerSwitcher();
    assert.equal(E.getEl("#wd-switch-pill").hidden, false, label + ": drawer switch pill visible in topic view");
    E.T.openMobileWorkerSwitcher({ mode: "drawer", triggerEl: E.getEl("#wd-switch-pill") });
    const topicDrawerHtml = pop.innerHTML;
    const iThisGrp = topicDrawerHtml.indexOf("本话题 · 2");
    const iTopicBlk = topicDrawerHtml.indexOf("移动端顶栏自验");
    const iTopicRun = topicDrawerHtml.indexOf("PR 终检复核");
    const iOtherGrp = topicDrawerHtml.indexOf("其他话题 · 1");
    const iOtherTask = topicDrawerHtml.indexOf("其他话题在跑");
    assert.ok(iThisGrp >= 0 && iTopicBlk > iThisGrp && iTopicRun > iTopicBlk, label + ": drawer in topic view groups current-topic active tasks first");
    assert.ok(iOtherGrp > iTopicRun && iOtherTask > iOtherGrp, label + ": drawer in topic view groups other-topic active tasks below");
    E.T.closeMobileWorkerSwitcher({ immediate: true });

    // Topic view with 0 current-topic active workers: no empty "本话题" block, other tasks remain directly visible and switchable.
    E.T.setActiveTopic("e999", "空任务话题");
    E.T.syncWorkerDrawerSwitcher();
    E.T.openMobileWorkerSwitcher({ mode: "drawer", triggerEl: E.getEl("#wd-switch-pill") });
    const emptyTopicDrawerHtml = pop.innerHTML;
    assert.equal(emptyTopicDrawerHtml.includes("本话题 · 0"), false, label + ": no empty current-topic header when 0 tasks match");
    assert.ok(emptyTopicDrawerHtml.includes("其他话题 · 3"), label + ": all other active tasks stay grouped under 其他话题 · 3");
    E.T.closeMobileWorkerSwitcher({ immediate: true });

    // Main view (no activeThreadRoot): drawer switcher stays flat with zero topic section headers.
    E.T.setActiveTopic("", "");
    E.T.syncWorkerDrawerSwitcher();
    E.T.openMobileWorkerSwitcher({ mode: "drawer", triggerEl: E.getEl("#wd-switch-pill") });
    const mainDrawerHtml = pop.innerHTML;
    assert.equal(mainDrawerHtml.includes("本话题 ·"), false, label + ": main view omits topic section header");
    assert.equal(mainDrawerHtml.includes("其他话题 ·"), false, label + ": main view omits other-topics section header");
    assert.ok(mainDrawerHtml.includes("移动端顶栏自验") && mainDrawerHtml.includes("其他话题在跑"), label + ": main view keeps all active tasks");
    E.T.closeMobileWorkerSwitcher({ immediate: true });
  }
}

console.log("ALL_MOBILE_WORKER_SWITCH_LITE_TESTS_OK");
`

	out, err := runNodeScript(t, ".", script, appJSPath, workerJSPath, demoAppPath, demoWorkerPath)
	if err != nil {
		t.Fatalf("node script failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ALL_MOBILE_WORKER_SWITCH_LITE_TESTS_OK") {
		t.Fatalf("missing test completion sentinel:\n%s", out)
	}
}
