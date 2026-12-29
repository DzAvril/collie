package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSidebarAndRailSearchEntryContractsAndRuntime(t *testing.T) {
	t.Parallel()

	htmlBytes, err := rawFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read web/index.html: %v", err)
	}
	html := string(htmlBytes)
	css := string(AppCSS())
	js := string(AppJS())

	// 1. Static HTML structure: #side-search-btn below .side-head & above #nav-collie;
	//    #rail-search-btn below #side-expand-btn & above #rail-collie.
	sideHeadIdx := strings.Index(html, `class="side-head"`)
	sideSearchIdx := strings.Index(html, `id="side-search-btn"`)
	navCollieIdx := strings.Index(html, `id="nav-collie"`)
	if sideHeadIdx < 0 || sideSearchIdx <= sideHeadIdx || navCollieIdx <= sideSearchIdx {
		t.Fatalf("web/index.html: #side-search-btn must sit below .side-head and above #nav-collie (head=%d search=%d nav=%d)", sideHeadIdx, sideSearchIdx, navCollieIdx)
	}
	railExpandIdx := strings.Index(html, `id="side-expand-btn"`)
	railSearchIdx := strings.Index(html, `id="rail-search-btn"`)
	railCollieIdx := strings.Index(html, `id="rail-collie"`)
	if railExpandIdx < 0 || railSearchIdx <= railExpandIdx || railCollieIdx <= railSearchIdx {
		t.Fatalf("web/index.html: #rail-search-btn must sit below #side-expand-btn and above #rail-collie (expand=%d search=%d collie=%d)", railExpandIdx, railSearchIdx, railCollieIdx)
	}

	// 2. CSS contracts: sidebar/rail search styling, desktop/iPad topbar trigger hidden, mobile intact.
	for _, want := range []string{
		".side-search-wrap {",
		".side-search-trig {",
		"@media (max-width: 760px) { .side-search-wrap { display: none; } }",
		".sr-btn.on {",
		"@media (min-width: 761px) {",
		"#v-collie .d-head-acts .icon-btn.super-search-trig { display: none; }",
		"#v-collie .topic-crumb { --tc-r: 104px; }",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("web/app.css missing required sidebar search rule %q", want)
		}
	}

	// 3. Static JS contracts: header popover dismisses on all three search triggers; no modal prototype hack.
	if !strings.Contains(js, `e.target.closest("#super-search-btn, #side-search-btn, #rail-search-btn")`) {
		t.Fatal("web/app.js: collie header popover click guard must cover #side-search-btn and #rail-search-btn")
	}
	if strings.Contains(js, "__collieSyncAnimPower") {
		t.Fatal("web/app.js must not reference removed __collieSyncAnimPower modal hack")
	}

	// 4. Runtime VM test for sidebar/rail search triggers, focus return, and Cmd+K auth guard.
	tmpDir := t.TempDir()
	appPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appPath, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `
const fs = require("node:fs");
const vm = require("node:vm");
const assert = require("node:assert/strict");

const appSrc = fs.readFileSync(process.argv[1], "utf8");

function makeClassList(initial = []) {
  const s = new Set(initial);
  return {
    add: (...xs) => xs.forEach((x) => x && s.add(x)),
    remove: (...xs) => xs.forEach((x) => s.delete(x)),
    toggle: (x, f) => {
      const next = f === undefined ? !s.has(x) : !!f;
      if (next) s.add(x); else s.delete(x);
      return next;
    },
    contains: (x) => s.has(x),
  };
}
const els = new Map();
let activeEl = null;
function makeEl(id, tag = "DIV") {
  const listeners = new Map();
  const attrs = new Map();
  const el = {
    id, tagName: tag, nodeType: 1, hidden: false, disabled: false, inert: false,
    value: "", title: "", textContent: "", innerHTML: "",
    style: { setProperty() {}, removeProperty() {} },
    dataset: {},
    classList: makeClassList(),
    parentElement: null,
    children: [],
    addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
    removeEventListener() {},
    dispatch(t, ev = {}) {
      const e = { type: t, target: el, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, ...ev };
      for (const fn of (listeners.get(t) || [])) fn(e);
      return e;
    },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    hasAttribute(k) { return attrs.has(k); },
    removeAttribute(k) { attrs.delete(k); },
    focus() { activeEl = el; },
    blur() { if (activeEl === el) activeEl = null; },
    select() {},
    contains(t) { return t === el; },
    closest(sel) {
      if (sel.includes("#" + id)) return el;
      return null;
    },
    querySelector(sel) {
      if (sel && sel.startsWith("#")) return doc.querySelector(sel);
      return makeEl("sub-" + Math.random());
    },
    querySelectorAll: () => [],
    appendChild(c) { if (c && typeof c === "object") c.parentElement = el; el.children.push(c); return c; },
    append(...xs) { xs.forEach((c) => el.appendChild(c)); },
    prepend(...xs) { xs.forEach((c) => el.appendChild(c)); },
    remove() {},
    scrollIntoView() {},
    getBoundingClientRect: () => ({ top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0 }),
  };
  els.set("#" + id, el);
  return el;
}

const appEl = makeEl("app");
const sideFull = makeEl("side-full");
const superSearchBtn = makeEl("super-search-btn", "BUTTON");
const superSearchKbd = makeEl("super-search-kbd", "KBD");
const sideSearchBtn = makeEl("side-search-btn", "BUTTON");
sideSearchBtn.parentElement = sideFull;
const sideSearchKbd = makeEl("side-search-kbd", "KBD");
const railSearchBtn = makeEl("rail-search-btn", "BUTTON");
const superSearch = makeEl("super-search");
superSearch.hidden = true;
const superSearchCard = makeEl("super-search-card");
const superSearchInput = makeEl("super-search-input", "INPUT");
const superSearchClear = makeEl("super-search-clear", "BUTTON");
const superSearchClose = makeEl("super-search-close", "BUTTON");
const superSearchMeta = makeEl("super-search-meta");
const superSearchPanel = makeEl("super-search-panel");
superSearchPanel.hidden = true;
const superSearchHead = makeEl("super-search-head");
const superSearchList = makeEl("super-search-list");
const superSearchHint = makeEl("super-search-hint");
const superSearchScopes = makeEl("super-search-scopes");
const superInput = makeEl("super-input", "TEXTAREA");
const loginEl = makeEl("login");
loginEl.hidden = true;

const docListeners = new Map();
const doc = {
  hidden: false,
  visibilityState: "visible",
  get activeElement() { return activeEl; },
  documentElement: makeEl("html", "HTML"),
  body: makeEl("body", "BODY"),
  querySelector: (sel) => {
    if (sel === "dialog[open]") return null;
    if (els.has(sel)) return els.get(sel);
    const el = makeEl(sel.replace(/^#/, ""));
    els.set(sel, el);
    return el;
  },
  querySelectorAll: () => [],
  getElementById: (id) => els.get("#" + id) || null,
  createElement: (tag) => makeEl("dyn-" + Math.random(), tag.toUpperCase()),
  addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
  removeEventListener() {},
  dispatch(t, ev = {}) {
    const e = { type: t, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, ...ev };
    for (const fn of (docListeners.get(t) || [])) fn(e);
    return e;
  },
};

let fetchCount = 0, isCoarse = false;
const loc = { hash: "#/collie", pathname: "/", search: "", href: "http://127.0.0.1/#/collie", origin: "http://127.0.0.1" };
const ctx = vm.createContext({
  window: null, self: null, globalThis: null,
  document: doc,
  location: loc,
  navigator: { platform: "MacIntel", userAgent: "Mozilla/5.0 (Macintosh)", language: "zh-CN", languages: ["zh-CN"] },
  innerWidth: 1440, innerHeight: 900,
  matchMedia: (q) => ({ matches: q.includes("pointer: coarse") ? isCoarse : q.includes("pointer: fine") ? !isCoarse : false, addEventListener() {} }),
  getComputedStyle: (el) => {
    if (el === superSearchBtn && ctx.innerWidth > 760) return { display: "none", visibility: "visible" };
    if (el === sideFull && ctx.innerWidth >= 761 && ctx.innerWidth <= 1000 && !appEl.classList.contains("side-overlay-open")) {
      return { display: "flex", visibility: "hidden" };
    }
    return { display: "flex", visibility: "visible" };
  },
  localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  history: { state: null, pushState() {}, replaceState() {} },
  fetch: async () => { fetchCount++; return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ results: [], total: 0, has_more: false }) }; },
  AbortController, URL, URLSearchParams, Map, Set, Date, Math, JSON, Promise, RegExp, Number, String, Array, Object, Error,
  performance: { now: () => Date.now() },
  setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
  requestAnimationFrame: (cb) => { cb(Date.now()); return 1; }, cancelAnimationFrame() {},
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  Event: class { constructor(t) { this.type = t; } },
  Node: { ELEMENT_NODE: 1 },
  CSS: { supports: () => false },
  getSelection: () => null,
  requestIdleCallback: (cb) => { cb({ didTimeout: false, timeRemaining: () => 50 }); return 1; },
  cancelIdleCallback() {},
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
  console,
});
ctx.window = ctx; ctx.self = ctx; ctx.globalThis = ctx;

const marker = "  boot();\n})();";
const idx = appSrc.lastIndexOf(marker);
assert.ok(idx >= 0, "boot marker present");
const injected = appSrc.slice(0, idx) + "\n" +
  "  globalThis.__T = {\n" +
  "    setBooted: (v) => { booted = !!v; },\n" +
  "    setView: (v) => { view = v; },\n" +
  "    getSearchOpen: () => isSuperSearchOpen(),\n" +
  "    overrideRoute: (fn) => { route = fn; },\n" +
  "  };\n})();";
vm.runInContext(injected, ctx, { filename: "web/app.js" });

const T = ctx.__T;
T.setBooted(true);
T.setView("collie");
T.overrideRoute(() => { if (loc.hash === "#/collie") T.setView("collie"); });

// 1. Clicking #side-search-btn opens Search and syncs aria-expanded + .on across all triggers.
sideSearchBtn.dispatch("click");
assert.equal(T.getSearchOpen(), true, "#side-search-btn opens Search");
assert.equal(sideSearchBtn.classList.contains("on"), true, "#side-search-btn gets .on");
assert.equal(railSearchBtn.classList.contains("on"), true, "#rail-search-btn gets .on");
assert.equal(sideSearchBtn.getAttribute("aria-expanded"), "true");
assert.equal(railSearchBtn.getAttribute("aria-expanded"), "true");

// 2. Clicking #rail-search-btn toggles Search closed cleanly.
railSearchBtn.dispatch("click");
assert.equal(T.getSearchOpen(), false, "#rail-search-btn closes Search");
assert.equal(sideSearchBtn.classList.contains("on"), false);
assert.equal(railSearchBtn.classList.contains("on"), false);

// 3. iPad portrait (761-1000px) coarse pointer: closing Search refocuses visible #rail-search-btn when overlay is closed,
//    and #side-search-btn when overlay is open (never hidden #super-search-btn).
isCoarse = true;
ctx.innerWidth = 820;
appEl.classList.remove("side-overlay-open");
railSearchBtn.dispatch("click");
assert.equal(T.getSearchOpen(), true);
superSearchClose.dispatch("click");
assert.equal(doc.activeElement, railSearchBtn, "iPad closed overlay refocuses #rail-search-btn");

appEl.classList.add("side-overlay-open");
sideSearchBtn.dispatch("click");
superSearchClose.dispatch("click");
assert.equal(doc.activeElement, sideSearchBtn, "iPad open overlay refocuses #side-search-btn");
appEl.classList.remove("side-overlay-open");
ctx.innerWidth = 1440;
isCoarse = false;

// 4. Cmd+K auth guard: unbooted or login visible ignores Cmd+K with zero navigation/fetch.
const fetchesBeforeAuthGuard = fetchCount;
T.setBooted(false);
loc.hash = "#/prefs";
T.setView("prefs");
doc.dispatch("keydown", { key: "k", metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, target: doc.body });
assert.equal(T.getSearchOpen(), false, "unbooted Cmd+K must not open Search");
assert.equal(loc.hash, "#/prefs", "unbooted Cmd+K must not rewrite hash");
assert.equal(fetchCount, fetchesBeforeAuthGuard, "unbooted Cmd+K must not issue requests");

T.setBooted(true);
loginEl.hidden = false;
appEl.hidden = true;
doc.dispatch("keydown", { key: "k", metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, target: doc.body });
assert.equal(T.getSearchOpen(), false, "login-visible Cmd+K must not open Search");
loginEl.hidden = true;
appEl.hidden = false;

// 5. Cmd+K from non-collie view routes to #/collie and opens Search.
doc.dispatch("keydown", { key: "k", metaKey: true, ctrlKey: false, altKey: false, shiftKey: false, target: doc.body });
assert.equal(loc.hash, "#/collie", "Cmd+K from non-collie view navigates to #/collie");
assert.equal(T.getSearchOpen(), true, "Cmd+K from non-collie view opens Search");

console.log("SIDEBAR_SEARCH_MOVE_OK");
`
	if out, err := runNodeScript(t, "", script, appPath); err != nil {
		t.Fatalf("sidebar search move VM test failed: %v\n%s", err, string(out))
	}
}
