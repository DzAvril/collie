package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPluginAuxSplitPane(t *testing.T) {
	t.Parallel()

	indexBytes, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read web/index.html: %v", err)
	}
	drawerCSSBytes, err := os.ReadFile(filepath.Join("css", "02-drawers-files-lightbox.css"))
	if err != nil {
		t.Fatalf("read web/css/02-drawers-files-lightbox.css: %v", err)
	}
	sideCSSBytes, err := os.ReadFile(filepath.Join("css", "07-header-onboarding-sidebar.css"))
	if err != nil {
		t.Fatalf("read web/css/07-header-onboarding-sidebar.css: %v", err)
	}
	i18nBytes, err := os.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}
	demoHTMLBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "index.html"))
	if err != nil {
		t.Fatalf("read docs/demo/index.html: %v", err)
	}
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}

	indexHTML := string(indexBytes)
	drawerCSS := string(drawerCSSBytes)
	sideCSS := string(sideCSSBytes)
	i18nJS := string(i18nBytes)

	// 1. Static DOM structure, placement, CSS responsive/drag guards, i18n parity, and demo sync
	searchIdx := strings.Index(indexHTML, `id="super-search-btn"`)
	auxBtnIdx := strings.Index(indexHTML, `id="plugin-aux-btn"`)
	if searchIdx < 0 || auxBtnIdx < 0 || auxBtnIdx <= searchIdx {
		t.Fatalf("web/index.html must mount #plugin-aux-btn after #super-search-btn in #v-collie .d-head-acts (search=%d, aux=%d)", searchIdx, auxBtnIdx)
	}
	for _, want := range []string{
		`id="plugin-aux-pane" data-drawer-kind="plugin" hidden inert`,
		`id="pa-grip"`,
		`id="pa-switch-btn"`,
		`id="pa-switch-pop"`,
		`id="pa-reload"`,
		`id="pa-popout"`,
		`id="pa-close"`,
		`id="pa-frame"`,
		`id="wd-plugin-acts"`,
	} {
		if !strings.Contains(indexHTML, want) {
			t.Errorf("web/index.html missing plugin aux pane markup %q", want)
		}
		if !strings.Contains(string(demoHTMLBytes), want) {
			t.Errorf("docs/demo/index.html out of sync (missing %q)", want)
		}
	}

	for _, want := range []string{
		".app.has-plugin {",
		".app.has-plugin.is-drawer-opening {",
		"body.dragging .pa-frame { pointer-events: none; }",
		".aux-head-btn,",
		".pluginpane {",
		".wd-plugin-acts {",
		".wd-plugin-btn {",
	} {
		if !strings.Contains(drawerCSS, want) {
			t.Errorf("02-drawers-files-lightbox.css missing %q", want)
		}
		if !strings.Contains(string(demoCSSBytes), want) {
			t.Errorf("docs/demo/app.css out of sync (missing %q)", want)
		}
	}
	for _, want := range []string{
		".side.is-plan-a .nav-plugin-aux-btn {",
		".spp-aux-btn {",
	} {
		if !strings.Contains(sideCSS, want) {
			t.Errorf("07-header-onboarding-sidebar.css missing %q", want)
		}
		if !strings.Contains(string(demoCSSBytes), want) {
			t.Errorf("docs/demo/app.css out of sync (missing %q)", want)
		}
	}

	for _, k := range []string{
		"side.pluginAuxTip",
		"aux.aria",
		"aux.toggleAria",
		"aux.toggleTitle",
		"aux.toggleNamedTitle",
		"aux.switchTitle",
		"aux.switchAria",
		"aux.reload",
		"aux.openFull",
		"aux.closeAria",
		"aux.unavailable",
	} {
		if n := strings.Count(i18nJS, `"`+k+`":`); n != 2 {
			t.Errorf("i18n key %s must appear once in D.zh and once in D.en, got %d", k, n)
		}
	}

	// 2. Runtime Node VM behavioral contracts against assembled web/app.js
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
const marker = "  boot();\n})();";
assert.equal(appSrc.includes(marker), true, "app.js keeps boot marker");

function makeClassList() {
  const s = new Set();
  return {
    add: (...xs) => xs.forEach((x) => x && s.add(x)),
    remove: (...xs) => xs.forEach((x) => s.delete(x)),
    toggle: (x, f) => {
      const on = f === undefined ? !s.has(x) : !!f;
      if (on) s.add(x); else s.delete(x);
      return on;
    },
    contains: (x) => s.has(x),
  };
}

const bySel = new Map();
const docListeners = new Map();
const winListeners = new Map();
let fakeInnerW = 1600;
let fakeInnerH = 900;
let fakeCoarse = false;
let openedWindows = [];

function makeEl(id = "", tagName = "DIV") {
  const attrs = new Map();
  const listeners = new Map();
  const styleVars = new Map();
  let popOpen = false;
  let hiddenVal = id === "#side-plugins" || id === "#rail-plugins" || id === "#plugin-aux-pane" || id === "#plugin-aux-btn" || id === "#file-view" || id === "#worker-drawer" || id === "#wd-plugin-acts";
  let innerHTMLVal = "";
  let textContentVal = "";
  let srcVal = "";
  let hrefVal = "";
  const el = {
    id: id.replace(/^#/, ""), tagName, value: "", disabled: false, checked: false, open: false, inert: hiddenVal,
    className: "", title: "", tabIndex: 0, isConnected: true, offsetParent: {},
    dataset: {}, children: [], classList: makeClassList(),
    scrollTop: 0, scrollHeight: 200, clientHeight: 200, clientWidth: 260, offsetWidth: 260, offsetHeight: 30,
    style: {
      top: "", bottom: "", left: "", right: "", width: "", maxHeight: "", opacity: "", transform: "",
      setProperty(k, v) { styleVars.set(k, String(v)); },
      removeProperty(k) { styleVars.delete(k); },
      getPropertyValue(k) { return styleVars.get(k) || ""; },
    },
    get hidden() { return hiddenVal; },
    set hidden(v) { hiddenVal = !!v; },
    get innerHTML() { return innerHTMLVal; },
    set innerHTML(v) { innerHTMLVal = String(v ?? ""); },
    get textContent() { return textContentVal; },
    set textContent(v) { textContentVal = String(v ?? ""); },
    get src() { return srcVal; },
    set src(v) { srcVal = String(v ?? ""); },
    get href() { return hrefVal; },
    set href(v) { hrefVal = String(v ?? ""); },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    setPointerCapture() {},
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const l = listeners.get(type); if (!l) return;
      const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1);
    },
    dispatch(type, ev = {}) {
      let prevented = false;
      const e = {
        type, target: el, currentTarget: el, button: 0, detail: 1, isPrimary: true, pointerType: "mouse",
        pointerId: 1, clientX: 0, clientY: 0,
        preventDefault() { prevented = true; },
        stopPropagation() {},
        ...ev,
      };
      for (const fn of (listeners.get(type) || []).slice()) fn(e);
      return { prevented };
    },
    matches(sel) { return sel === ":popover-open" ? popOpen : false; },
    showPopover() {
      popOpen = true;
      el.dispatch("toggle", { newState: "open", oldState: "closed" });
    },
    hidePopover() {
      popOpen = false;
      el.dispatch("toggle", { newState: "closed", oldState: "open" });
    },
    getBoundingClientRect() {
      if (el.hidden) return { left: 0, right: 0, top: 0, bottom: 0, width: 0, height: 0 };
      const l = Math.max(12, Math.min(900, fakeInnerW - 140));
      return { left: l, right: l + 120, top: 10, bottom: 40, width: 120, height: 30 };
    },
    focus() {},
    blur() {},
    closest(sel) {
      const parts = sel.split(",").map((x) => x.trim());
      for (const p of parts) {
        if (p.startsWith("#") && el.id === p.slice(1)) return el;
        if (p.startsWith(".") && el.classList.contains(p.slice(1))) return el;
        if (p === "[data-pa-pick]" && el.dataset && el.dataset.paPick) return el;
        if (p === "a.spp-item" && el.classList.contains("spp-item")) return el;
      }
      return null;
    },
    contains(t) { return t === el; },
    _qs: {}, _qsa: {},
    querySelector(s) {
      if (el._qs[s] !== undefined) return el._qs[s];
      el._qs[s] = makeEl(id + " " + s);
      return el._qs[s];
    },
    querySelectorAll(s) { return el._qsa[s] || []; },
    get childElementCount() { return el.children.length; },
    get lastElementChild() { return el.children.length ? el.children[el.children.length - 1] : null; },
    append() {},
    appendChild(c) {
      if (c && c._isFragment) {
        for (const ch of c.children.slice()) { ch.parentElement = el; el.children.push(ch); }
        c.children.length = 0;
        return c;
      }
      if (c) c.parentElement = el;
      el.children.push(c);
      return c;
    },
    replaceChildren(...nodes) {
      el.children.length = 0;
      for (const n of nodes) el.appendChild(n);
    },
    remove() {
      el.isConnected = false;
      if (el.parentElement && Array.isArray(el.parentElement.children)) {
        const idx = el.parentElement.children.indexOf(el);
        if (idx >= 0) el.parentElement.children.splice(idx, 1);
      }
    },
  };
  return el;
}

const getEl = (sel) => {
  if (!bySel.has(sel)) bySel.set(sel, makeEl(sel));
  return bySel.get(sel);
};

const appEl = getEl("#app");
const sidePlugins = getEl("#side-plugins");
const railPlugins = getEl("#rail-plugins");
const auxBtn = getEl("#plugin-aux-btn");
const auxPane = getEl("#plugin-aux-pane");
const paGrip = getEl("#pa-grip");
const paTitle = getEl("#pa-title");
const paIco = getEl("#pa-ico");
const paSwitchBtn = getEl("#pa-switch-btn");
const paSwitchPop = getEl("#pa-switch-pop");
const paReload = getEl("#pa-reload");
const paPopout = getEl("#pa-popout");
const paClose = getEl("#pa-close");
const paFrame = getEl("#pa-frame");
const paEmpty = getEl("#pa-empty");
const fileView = getEl("#file-view");
const wdPluginActs = getEl("#wd-plugin-acts");
const bodyEl = makeEl("body", "BODY");
let customFetch = null;

const ls = new Map();
const localStorage = {
  getItem: (k) => (ls.has(k) ? ls.get(k) : null),
  setItem: (k, v) => ls.set(k, String(v)),
  removeItem: (k) => ls.delete(k),
};

const ctx = {
  console,
  setTimeout: () => 0,
  clearTimeout: () => {},
  setInterval: () => 0,
  clearInterval: () => {},
  URL, URLSearchParams, TextDecoder, Response,
  requestAnimationFrame: (fn) => { fn(Date.now()); return 1; },
  cancelAnimationFrame() {},
  performance: { now: () => Date.now() },
  localStorage,
  navigator: { language: "zh-CN", languages: ["zh-CN"], userAgent: "Mozilla/5.0" },
  location: { hash: "#/collie", origin: "http://127.0.0.1:7788", pathname: "/", search: "", protocol: "http:", host: "127.0.0.1:7788" },
  history: { pushState() {}, replaceState() {}, state: null },
  HTMLElement: function HTMLElement() {},
  get innerWidth() { return fakeInnerW; },
  get innerHeight() { return fakeInnerH; },
  matchMedia(q) {
    let matches = false;
    if (q.includes("min-width: 1281px")) matches = fakeInnerW >= 1281 && !fakeCoarse;
    else if (q.includes("min-width: 1280px")) matches = fakeInnerW >= 1280 && !fakeCoarse;
    else if (q.includes("max-width: 1000px")) matches = fakeInnerW <= 1000;
    else if (q.includes("max-width: 760px")) matches = fakeInnerW <= 760;
    else if (q.includes("prefers-reduced-motion: reduce")) matches = true;
    return { matches, media: q, addEventListener() {}, removeEventListener() {} };
  },
  open(url, target, feat) { openedWindows.push({ url, target, feat }); },
  addEventListener(type, fn) {
    if (!winListeners.has(type)) winListeners.set(type, []);
    winListeners.get(type).push(fn);
  },
  removeEventListener() {},
  dispatchEvent(ev) {
    for (const fn of (winListeners.get(ev.type) || []).slice()) fn(ev);
  },
  Event: function Event(type) { return { type }; },
  CustomEvent: function CustomEvent(type, init) { return { type, detail: init?.detail }; },
  MutationObserver: function MutationObserver() { return { observe() {}, disconnect() {} }; },
  ResizeObserver: function ResizeObserver() { return { observe() {}, unobserve() {}, disconnect() {} }; },
  IntersectionObserver: function IntersectionObserver() { return { observe() {}, unobserve() {}, disconnect() {} }; },
  CSS: { escape: (s) => String(s), supports: () => false },
  AbortController,
  document: {
    documentElement: { lang: "zh-CN", dataset: { lang: "zh", langPref: "zh" }, classList: makeClassList(), style: { setProperty() {} } },
    body: bodyEl,
    head: { appendChild() {} },
    title: "Collie",
    hidden: false,
    activeElement: null,
    hasFocus: () => true,
    querySelector: (s) => getEl(s),
    querySelectorAll: () => [],
    getElementById: (id) => getEl("#" + id),
    createElement: (tag) => {
      if (String(tag).toLowerCase() === "template") {
        const tpl = makeEl("", "TEMPLATE");
        tpl.content = { get firstElementChild() { const n = makeEl("", "SVG"); n.innerHTML = tpl.innerHTML; return n; } };
        return tpl;
      }
      return makeEl("", String(tag).toUpperCase());
    },
    createDocumentFragment: () => Object.assign(makeEl("", "#FRAGMENT"), { _isFragment: true }),
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
    removeEventListener() {},
  },
  fetch: async (url, init) => {
    if (customFetch) return customFetch(url, init);
    return { ok: true, status: 200, json: async () => ({}), text: async () => "" };
  },
  EventSource: function EventSource() { return { addEventListener() {}, close() {} }; },
};
ctx.HTMLElement.prototype = { showPopover() {} };
ctx.window = ctx;
ctx.globalThis = ctx;
vm.createContext(ctx);
vm.runInContext(i18nSrc, ctx);

const injected = appSrc.replace(marker, [
  "  globalThis.__test = {",
  "    setPluginsPayload: (v) => { pluginsPayload = v; },",
  "    setView: (v) => { view = v; },",
  "    renderSidePluginPages,",
  "    sidebarWebPlugins,",
  "    auxWebPlugins,",
  "    openPluginAuxPane,",
  "    closePluginAuxPane,",
  "    togglePluginAuxPane,",
  "    parkPluginAuxForRoute,",
  "    syncPluginAuxForRoute,",
  "    syncPluginAuxForViewport,",
  "    showFilePane,",
  "    drawerShell,",
  "    messageActions,",
  "    store,",
  "    getAuxState: () => ({ open: _pluginAuxOpen, id: _pluginAuxId, w: _pluginAuxW, parked: _pluginAuxParked, vpHidden: _pluginAuxViewportHidden }),",
  "  };",
  "})();",
].join("\n"));
vm.runInContext(injected, ctx);

const T = ctx.__test;
T.setView("collie");

// 1) Zero plugins -> topbar toggle stays hidden and aux pane stays closed
T.setPluginsPayload({ plugins: [] });
T.renderSidePluginPages();
assert.equal(auxBtn.hidden, true, "0 plugins: #plugin-aux-btn stays hidden");
assert.equal(auxPane.hidden, true, "0 plugins: #plugin-aux-pane stays hidden");
assert.equal(appEl.classList.contains("has-plugin"), false);

// 2) 2 plugins -> sidebar inline links keep target=_blank + add split button; clicking split opens right aux pane
T.setPluginsPayload({
  plugins: [
    {
      id: "demo-board",
      name: "Demo Board",
      kind: "service",
      icon: "activity",
      state: "connected",
      enabled: true,
      capabilities: { start: true },
      web_url: "http://127.0.0.1:19001/",
      web_proxy_url: "/plugins/demo-board/",
      sidebar: { enabled: true, title: "Demo Board", url: "/plugins/demo-board/", icon: "activity" },
    },
    {
      id: "demo-metrics",
      name: "Demo Metrics",
      kind: "service",
      icon: "activity",
      state: "connected",
      enabled: true,
      capabilities: { start: true },
      web_url: "http://127.0.0.1:19002/",
      web_proxy_url: "/plugins/demo-metrics/",
      sidebar: { enabled: true, title: "Demo Metrics", url: "/plugins/demo-metrics/", icon: "activity" },
    },
  ],
});
T.renderSidePluginPages();
assert.equal(auxBtn.hidden, false, "eligible plugins show #plugin-aux-btn");
assert.ok(sidePlugins.innerHTML.includes('class="nav-item nav-plugin-link"') && sidePlugins.innerHTML.includes('target="_blank"'), "sidebar link keeps original new-tab behavior");
assert.ok(sidePlugins.innerHTML.includes('class="nav-plugin-aux-btn"') && sidePlugins.innerHTML.includes('data-aux-plugin-id="demo-board"'), "sidebar item renders split-pane icon button");

// Open via sidebar split button
const fakeAuxBtn = makeEl("", "BUTTON");
fakeAuxBtn.classList.add("nav-plugin-aux-btn");
fakeAuxBtn.dataset.auxPluginId = "demo-board";
sidePlugins.dispatch("click", { target: fakeAuxBtn });
assert.equal(appEl.classList.contains("has-plugin"), true, "opening aux pane adds has-plugin");
assert.equal(appEl.classList.contains("has-drawer"), true, "opening aux pane adds unified has-drawer");
assert.equal(T.drawerShell().activeRightKind(), "plugin", "DrawerShell reports activeRightKind=plugin");
assert.equal(auxPane.hidden, false, "aux pane is visible");
assert.equal(auxPane.inert, false, "aux pane is interactive");
assert.equal(paTitle.textContent, "Demo Board");
assert.equal(paFrame.src, "/plugins/demo-board/");
assert.equal(paPopout.href, "/plugins/demo-board/");
assert.equal(paSwitchBtn.disabled, false, "switcher enabled when >=2 aux plugins");
assert.equal(auxBtn.getAttribute("aria-pressed"), "true");
assert.equal(JSON.stringify(T.store.get("pluginAux")), JSON.stringify({ open: true, id: "demo-board" }), "persists open state and plugin id");

// 3) Switch plugin via header switcher popover
paSwitchBtn.dispatch("click");
assert.ok(paSwitchPop.innerHTML.includes('data-pa-pick="demo-metrics"'), "switcher lists second plugin");
const pickMetrics = makeEl("", "BUTTON");
pickMetrics.dataset.paPick = "demo-metrics";
paSwitchPop.dispatch("click", { target: pickMetrics });
assert.equal(paTitle.textContent, "Demo Metrics");
assert.equal(paFrame.src, "/plugins/demo-metrics/");
assert.equal(JSON.stringify(T.store.get("pluginAux")), JSON.stringify({ open: true, id: "demo-metrics" }), "persists switched plugin id");

// 4) Drag-resize grip updates --drawer-w and persists pluginAuxW; dblclick resets
paGrip.dispatch("pointerdown", { clientX: 900, pointerId: 1 });
paGrip.dispatch("pointermove", { clientX: 820, pointerId: 1 });
paGrip.dispatch("pointerup", { clientX: 820, pointerId: 1 });
const resizedW = T.store.get("pluginAuxW");
assert.equal(resizedW, 780, "drag-resize persists width (1600 - 820 = 780)");
assert.equal(appEl.style.getPropertyValue("--drawer-w"), "780px");
paGrip.dispatch("dblclick");
assert.equal(T.store.get("pluginAuxW", null), null, "dblclick clears custom width");

// 5) Opening file drawer cleanly switches away from plugin aux pane
T.showFilePane({ immediate: true });
assert.equal(appEl.classList.contains("has-file"), true);
assert.equal(appEl.classList.contains("has-plugin"), false, "opening file drawer closes plugin aux pane cleanly");
assert.equal(auxPane.hidden, true);
assert.equal(T.drawerShell().activeRightKind(), "file");

// Re-open plugin aux pane via topbar toggle -> closes file drawer and restores last plugin
auxBtn.dispatch("click");
assert.equal(appEl.classList.contains("has-plugin"), true);
assert.equal(appEl.classList.contains("has-file"), false);
assert.equal(paFrame.src, "/plugins/demo-metrics/");

// 6) Narrow viewport auto-hides aux pane without losing persisted open preference, widening restores
fakeInnerW = 1024;
T.syncPluginAuxForViewport();
assert.equal(appEl.classList.contains("has-plugin"), false, "narrow screen hides plugin aux pane");
assert.equal(appEl.classList.contains("has-drawer"), false, "narrow screen clears has-drawer so chat is not crushed");
assert.equal(auxPane.hidden, true);
assert.equal(T.store.get("pluginAux").open, true, "narrow auto-hide preserves user open preference");

fakeInnerW = 1600;
T.syncPluginAuxForViewport();
assert.equal(appEl.classList.contains("has-plugin"), true, "widening back to desktop restores aux pane");
assert.equal(auxPane.hidden, false);

// 7) Leaving #/collie parks aux pane, returning restores it
T.setView("prefs");
T.parkPluginAuxForRoute();
assert.equal(appEl.classList.contains("has-plugin"), false, "leaving #/collie hides aux pane");
assert.equal(auxPane.hidden, true);
T.setView("collie");
T.syncPluginAuxForRoute();
assert.equal(appEl.classList.contains("has-plugin"), true, "returning to #/collie restores aux pane");
assert.equal(auxPane.hidden, false);

// 8) Explicit close resets iframe to about:blank and persists open=false
paClose.dispatch("click");
assert.equal(appEl.classList.contains("has-plugin"), false);
assert.equal(appEl.classList.contains("has-drawer"), false);
assert.equal(auxPane.hidden, true);
assert.equal(paFrame.src, "about:blank", "explicit close unloads iframe");
assert.equal(JSON.stringify(T.store.get("pluginAux")), JSON.stringify({ open: false, id: "demo-metrics" }));

// 9) Schema placement & default_view behavior
T.setPluginsPayload({
  plugins: [
    {
      id: "only-aux",
      name: "Aux Only",
      kind: "service",
      state: "connected",
      enabled: true,
      capabilities: { start: true },
      web_proxy_url: "/plugins/only-aux/",
      sidebar: { enabled: true, title: "Aux Only", url: "/plugins/only-aux/", placement: "aux", default_view: "aux" },
    },
    {
      id: "only-side",
      name: "Side Only",
      kind: "service",
      state: "connected",
      enabled: true,
      capabilities: { start: true },
      web_proxy_url: "/plugins/only-side/",
      sidebar: { enabled: true, title: "Side Only", url: "/plugins/only-side/", placement: "sidebar" },
    },
  ],
});
T.renderSidePluginPages();
assert.equal(JSON.stringify(T.sidebarWebPlugins().map((x) => x.id)), JSON.stringify(["only-side"]), "placement=aux omitted from sidebar");
assert.equal(JSON.stringify(T.auxWebPlugins().map((x) => x.id)), JSON.stringify(["only-aux"]), "placement=sidebar omitted from aux switcher");
assert.ok(!sidePlugins.innerHTML.includes("nav-plugin-aux-btn"), "placement=sidebar does not render aux button in sidebar");
assert.equal(auxBtn.hidden, false, "placement=aux still surfaces topbar aux toggle");

// 10) Topic message_actions with aux_path directly open & switch right aux pane on desktop (with instant postMessage once ready)
fakeInnerW = 1600;
fakeCoarse = false;
const postedMsgs = [];
paFrame.contentWindow = {
  postMessage(data, origin) { postedMsgs.push({ data, origin }); },
};
T.setPluginsPayload({
  plugins: [
    {
      id: "demo-board",
      name: "Demo Board",
      kind: "service",
      icon: "activity",
      state: "connected",
      enabled: true,
      capabilities: { start: true },
      web_url: "http://127.0.0.1:19001/",
      web_proxy_url: "/plugins/demo-board/",
      sidebar: { enabled: true, title: "Demo Board", url: "/plugins/demo-board/", icon: "activity" },
      message_actions: [
        { id: "board_status", title: "Board Status", title_zh: "看板状态", icon: "activity", scope: "topic", path: "/topic-board", aux_path: "/", summary: true },
      ],
    },
  ],
});
T.renderSidePluginPages();
const openedTopic1 = T.openPluginAuxPane("demo-board", {
  fromUser: true,
  url: "/plugins/demo-board/?lang=zh&topic_id=e101&topic=TopicAlpha",
  auxContext: { topic_id: "e101", topic: "TopicAlpha", lang: "zh" },
});
assert.equal(openedTopic1, true, "topic aux action opens right aux pane directly");
assert.equal(appEl.classList.contains("has-plugin"), true);
assert.equal(paFrame.src, "/plugins/demo-board/?lang=zh&topic_id=e101&topic=TopicAlpha");
assert.equal(paPopout.href, "/plugins/demo-board/?lang=zh&topic_id=e101&topic=TopicAlpha");

// Plugin signals collie-aux-ready -> next topic click switches via same-origin postMessage without reloading iframe
ctx.dispatchEvent({ type: "message", source: paFrame.contentWindow, origin: "http://127.0.0.1:7788", data: { type: "collie-aux-ready" } });
const srcBeforePost = paFrame.src;
T.openPluginAuxPane("demo-board", {
  fromUser: true,
  url: "/plugins/demo-board/?lang=zh&topic_id=e202&topic=TopicBeta",
  auxContext: { topic_id: "e202", topic: "TopicBeta", lang: "zh" },
});
assert.equal(paFrame.src, srcBeforePost, "ready aux iframe switches topic via postMessage without full reload");
assert.equal(postedMsgs.length, 1, "postMessage sent once");
assert.equal(postedMsgs[0].data.type, "collie-aux-context");
assert.equal(postedMsgs[0].data.topic_id, "e202");
assert.equal(postedMsgs[0].data.topic, "TopicBeta");
assert.equal(postedMsgs[0].origin, "http://127.0.0.1:7788");
assert.equal(paPopout.href, "/plugins/demo-board/?lang=zh&topic_id=e202&topic=TopicBeta");

// Cross-plugin URL override is rejected safely (falls back to plugin base href)
T.openPluginAuxPane("demo-board", { fromUser: true, url: "/plugins/other-plugin/evil" });
assert.equal(paPopout.href, "/plugins/demo-board/", "cross-plugin URL override falls back safely to own href");

// 11) Narrow user trigger falls back to opening new tab instead of crushing chat
paClose.dispatch("click");
fakeInnerW = 390;
fakeCoarse = true;
openedWindows = [];
const openedOnMobile = T.openPluginAuxPane("demo-board", { fromUser: true });
assert.equal(openedOnMobile, false, "mobile never opens split drawer");
assert.equal(appEl.classList.contains("has-plugin"), false);
assert.equal(openedWindows.length, 1);
assert.equal(openedWindows[0].url, "/plugins/demo-board/");

// 12) Worker-scope message_actions probe on worker drawer, stay zero-noise on miss, open aux pane on desktop, postMessage on switch, fallback dialog on narrow
(async () => {
  fakeInnerW = 1600;
  fakeCoarse = false;
  postedMsgs.length = 0;
  const workerReqs = [];
  customFetch = async (url, init) => {
    workerReqs.push({ url, headers: init?.headers || {} });
    const parsed = new URL(url, "http://127.0.0.1:7788");
    const w = parsed.searchParams.get("worker");
    const v = parsed.searchParams.get("view");
    if (v === "probe") {
      if (w === "worker-alpha") {
        return Response.json({
          available: true,
          label: "Team Board",
          summary: "4 Agents",
          exact: "Team Board · 4 Agents",
          swarm_id: "11111111-1111-4111-8111-111111111111",
          aux_query: { source: "native" },
        });
      }
      if (w === "worker-beta") {
        return Response.json({
          available: true,
          label: "Team Board",
          summary: "2 Agents",
          swarm_id: "22222222-2222-4222-8222-222222222222",
          aux_query: { source: "native" },
        });
      }
      return Response.json({ available: false });
    }
    if (v === "detail") {
      return Response.json({
        title: "Team Board Details",
        metrics: [{ label: "Agents", value: "2" }],
      });
    }
    return Response.json({});
  };

  const hexIconSvg = '<svg viewBox="0 0 24 24" aria-hidden="true"><polygon points="12,2 20,7 20,17 12,22 4,17 4,7"></polygon></svg>';
  T.setPluginsPayload({
    plugins: [
      {
        id: "demo-board",
        name: "Demo Board",
        kind: "service",
        icon: "activity",
        icon_svg: hexIconSvg,
        state: "connected",
        enabled: true,
        capabilities: { start: true },
        web_url: "http://127.0.0.1:19001/",
        web_proxy_url: "/plugins/demo-board/",
        sidebar: { enabled: true, title: "Demo Board", url: "/plugins/demo-board/", icon: "activity" },
        message_actions: [
          { id: "board_status", title: "Board Status", title_zh: "看板状态", icon: "plugin", scope: "topic", path: "/topic-board", aux_path: "/", summary: true },
          { id: "worker_board", title: "Team Board", title_zh: "团队看板", icon: "plugin", scope: "worker", path: "/worker-board", aux_path: "/" },
        ],
      },
    ],
  });
  T.renderSidePluginPages();
  assert.ok(sidePlugins.innerHTML.includes('<polygon points="12,2 20,7 20,17 12,22 4,17 4,7"></polygon>'), "sidebar renders plugin custom icon_svg");

  // Normal agent without plugin match -> zero noise (#wd-plugin-acts hidden, 0 buttons)
  await T.messageActions.syncWorker({ worker: "plain-agent", session: "s-none", kind: "claude" });
  assert.equal(workerReqs.length, 1);
  assert.equal(workerReqs[0].headers["X-Collie-Message-Action"], "worker_board");
  assert.ok(workerReqs[0].url.includes("view=probe") && workerReqs[0].url.includes("worker=plain-agent") && workerReqs[0].url.includes("session=s-none"));
  assert.equal(wdPluginActs.hidden, true, "unavailable probe leaves #wd-plugin-acts hidden");
  assert.equal(wdPluginActs.children.length, 0);

  // Agent with positive probe -> renders monochrome pill button reusing plugin icon_svg
  await T.messageActions.syncWorker({
    worker: "worker-alpha",
    session: "11111111-1111-4111-8111-111111111111",
    kind: "antigravity",
    topic: "TopicAlpha",
  });
  assert.equal(wdPluginActs.hidden, false, "available probe reveals #wd-plugin-acts");
  assert.equal(wdPluginActs.children.length, 1);
  const btn1 = wdPluginActs.children[0];
  assert.equal(btn1.className, "wd-plugin-btn");
  assert.ok(btn1.children[0].innerHTML.includes('<polygon points="12,2 20,7 20,17 12,22 4,17 4,7"></polygon>'), "worker action button reuses plugin custom icon_svg");
  assert.equal(btn1.children[1].textContent, "Team Board");
  assert.equal(btn1.children[2].textContent, "4 Agents");

  // Desktop click opens right aux pane directly and shows plugin custom icon_svg in header
  btn1.onclick({ stopPropagation() {} });
  assert.equal(appEl.classList.contains("has-plugin"), true, "desktop click opens #plugin-aux-pane");
  assert.ok(paIco.innerHTML.includes('<polygon points="12,2 20,7 20,17 12,22 4,17 4,7"></polygon>'), "aux pane header renders plugin custom icon_svg");
  assert.equal(
    paFrame.src,
    "/plugins/demo-board/?lang=zh&worker=worker-alpha&session=11111111-1111-4111-8111-111111111111&swarm=11111111-1111-4111-8111-111111111111&topic=TopicAlpha&source=native"
  );

  // Plugin reports collie-aux-ready, then user opens worker drawer for another agent (keepFrame preserves ready state!)
  ctx.dispatchEvent({ type: "message", source: paFrame.contentWindow, origin: "http://127.0.0.1:7788", data: { type: "collie-aux-ready" } });
  T.drawerShell().closePluginAuxForSwitch();
  assert.equal(appEl.classList.contains("has-plugin"), false);
  const srcKept = paFrame.src;
  assert.notEqual(srcKept, "about:blank", "switching to worker drawer keeps aux iframe warm");

  await T.messageActions.syncWorker({
    worker: "worker-beta",
    session: "22222222-2222-4222-8222-222222222222",
    kind: "antigravity",
  });
  const btn2 = wdPluginActs.children[0];
  btn2.onclick({ stopPropagation() {} });
  assert.equal(appEl.classList.contains("has-plugin"), true);
  assert.equal(paFrame.src, srcKept, "ready aux iframe switches to second worker via postMessage without reload");
  assert.equal(postedMsgs.length, 1);
  assert.equal(postedMsgs[0].data.type, "collie-aux-context");
  assert.equal(postedMsgs[0].data.scope, "worker");
  assert.equal(postedMsgs[0].data.action_id, "worker_board");
  assert.equal(postedMsgs[0].data.worker, "worker-beta");
  assert.equal(postedMsgs[0].data.session, "22222222-2222-4222-8222-222222222222");
  assert.equal(postedMsgs[0].data.swarm, "22222222-2222-4222-8222-222222222222");
  assert.equal(JSON.stringify(postedMsgs[0].data.aux_query), JSON.stringify({ source: "native" }));

  // Narrow viewport falls back to floating .ma-panel JSON dialog via view=detail
  paClose.dispatch("click");
  fakeInnerW = 390;
  fakeCoarse = true;
  btn2.onclick({ stopPropagation() {} });
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal(appEl.classList.contains("has-plugin"), false, "narrow viewport does not open split pane");
  assert.ok(workerReqs.some((r) => r.url.includes("view=detail") && r.url.includes("worker=worker-beta")), "narrow fallback fetches view=detail");
  assert.ok(bodyEl.children.some((c) => c.className === "ma-panel"), "narrow fallback mounts .ma-panel dialog");

  // clearWorkerPluginActions hides #wd-plugin-acts and closes worker fallback panel
  T.drawerShell().clearWorkerPluginActions();
  assert.equal(wdPluginActs.hidden, true);
  assert.equal(wdPluginActs.children.length, 0);
  assert.equal(bodyEl.children.some((c) => c.className === "ma-panel"), false, "clearing worker actions closes worker detail dialog");
})().catch((err) => { console.error(err); process.exitCode = 1; });
`

	if out, err := runNodeScript(t, ".", script, appJSPath); err != nil {
		t.Fatalf("node plugin aux pane contract failed: %v\n%s", err, string(out))
	}
}
