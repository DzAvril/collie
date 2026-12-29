package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCollapsedSidebarMinimalAndTopbarTasksExpand(t *testing.T) {
	t.Parallel()

	rawHTML, err := rawFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	htmlStr := string(rawHTML)
	for _, want := range []string{
		`<div class="sr-sep" id="rail-live-sep" aria-hidden="true" hidden></div>`,
		`<div class="sr-agents" id="rail-live" hidden></div>`,
		`id="live-list" tabindex="-1"`,
		`class="chp-state-hit" id="collie-head-state-hit"`,
	} {
		if !strings.Contains(htmlStr, want) {
			t.Fatalf("web/index.html missing %q", want)
		}
	}
	for _, forbidden := range []string{
		`id="rail-workers-btn"`,
		`id="rail-workers-dot"`,
		`sr-workers-btn`,
	} {
		if strings.Contains(htmlStr, forbidden) {
			t.Fatalf("web/index.html must not contain removed rail worker button/dot %q", forbidden)
		}
	}

	// Visual restraint redline: topbar tasks status hit target must remain pure frameless text (no border, background, or pill box).
	cssStr := string(AppCSS())
	if strings.Contains(cssStr, "sr-workers-btn") {
		t.Fatal("AppCSS() must not contain removed .sr-workers-btn styling")
	}
	if strings.Contains(cssStr, "is-side-trig") {
		t.Fatal("AppCSS() must not contain removed .is-side-trig styling")
	}
	for _, reStr := range []string{
		`\.chp-state-hit\s*\{([^}]*)\}`,
	} {
		m := regexp.MustCompile(reStr).FindStringSubmatch(cssStr)
		if len(m) < 2 {
			t.Fatalf("AppCSS() missing rule matching %s", reStr)
		}
		body := m[1]
		for _, bannedProp := range []string{"border", "background", "box-shadow", "padding"} {
			if strings.Contains(body, bannedProp) {
				t.Fatalf("visual restraint violation: %s must stay frameless without %q, got %q", reStr, bannedProp, body)
			}
		}
	}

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

const storage = new Map();
const bySel = new Map();
let lastFocusedId = "";

function makeEl(id, tagName = "DIV") {
  const listeners = new Map();
  const attrs = new Map();
  const el = {
    id, tagName, value: "", textContent: "", innerHTML: "",
    hidden: false, disabled: false, checked: false, open: true, inert: false,
    className: "", title: "",
    style: { setProperty() {}, removeProperty() {}, getPropertyValue() { return ""; }, transform: "", opacity: "" },
    dataset: {}, classList: makeClassList(), children: [],
    scrollTop: 0, scrollHeight: 400, clientHeight: 200, clientWidth: 300,
    offsetWidth: 300, offsetHeight: 40, offsetParent: {}, isConnected: true,
    _qs: {}, _qsa: {}, _popoverOpen: false,
    addEventListener(type, fn) { if (!listeners.has(type)) listeners.set(type, []); listeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = listeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatch(type, ev = {}) {
      let immediateStopped = false;
      const e = {
        type, target: el, currentTarget: el, defaultPrevented: false, propagationStopped: false,
        preventDefault() { this.defaultPrevented = true; },
        stopPropagation() { this.propagationStopped = true; },
        stopImmediatePropagation() { this.propagationStopped = true; immediateStopped = true; },
        composedPath() { return [el]; },
        ...ev,
      };
      for (const fn of (listeners.get(type) || []).slice()) {
        fn(e);
        if (immediateStopped) break;
      }
      return e;
    },
    querySelector(sel) {
      if (Object.prototype.hasOwnProperty.call(el._qs, sel)) return el._qs[sel];
      const c = makeEl(id + ":" + sel);
      el._qs[sel] = c;
      return c;
    },
    querySelectorAll(sel) { return el._qsa[sel] || []; },
    setAttribute(k, v) { attrs.set(k, String(v)); if (k === "title") el.title = String(v); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : ""; },
    removeAttribute(k) { attrs.delete(k); if (k === "title") el.title = ""; },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; },
    contains(n) { return n === el; },
    append() {}, remove() {}, after() {}, click() {}, scrollIntoView() {},
    showPopover() { el._popoverOpen = true; }, hidePopover() { el._popoverOpen = false; },
    matches(sel) { return sel === ":popover-open" ? el._popoverOpen : false; },
    focus() { lastFocusedId = id; },
    getBoundingClientRect() { return { top: 0, bottom: 40, left: 0, right: 300, width: 300, height: 40 }; },
  };
  for (const k of ["parentNode", "parentElement"]) {
    Object.defineProperty(el, k, { value: null, writable: true, enumerable: false, configurable: true });
  }
  return el;
}

function getEl(sel) {
  if (!bySel.has(sel)) {
    const el = makeEl(sel);
    el.parentElement = makeEl(sel + ":parent");
    bySel.set(sel, el);
  }
  return bySel.get(sel);
}

const railLive = getEl("#rail-live");
const railSep = getEl("#rail-live-sep");
railLive.hidden = true;
railSep.hidden = true;

const doc = {
  documentElement: makeEl("html"),
  body: makeEl("body"),
  hidden: false,
  title: "Collie",
  hasFocus() { return true; },
  createElement(tag) { return makeEl(tag, tag.toUpperCase()); },
  getElementById(id) { return getEl("#" + id); },
  querySelector(sel) { return sel === "dialog[open]" ? null : getEl(sel); },
  querySelectorAll() { return []; },
  addEventListener() {},
  removeEventListener() {},
};

const ctx = {
  console: { log() {}, info() {}, warn() {}, error(...a) { console.error(...a); } },
  document: doc, window: null, globalThis: null,
  location: { hash: "#/collie", search: "", pathname: "/", origin: "http://127.0.0.1:7788", href: "http://127.0.0.1:7788/#/collie" },
  history: { state: {}, replaceState() {}, pushState() {}, back() {} },
  navigator: { userAgent: "NodeTest", platform: "Linux", language: "zh-CN", languages: ["zh-CN", "zh"] },
  localStorage: {
    getItem(k) { return storage.has(k) ? storage.get(k) : null; },
    setItem(k, v) { storage.set(k, String(v)); },
    removeItem(k) { storage.delete(k); },
  },
  matchMedia(q) {
    return {
      get matches() {
        return q.includes("prefers-reduced-motion")
          || (q.includes("max-width: 760px") && ctx.innerWidth <= 760)
          || (q.includes("max-width: 1000px") && ctx.innerWidth <= 1000);
      },
      addEventListener() {}, addListener() {}, removeEventListener() {},
    };
  },
  MutationObserver: class { observe() {} disconnect() {} },
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} disconnect() {} },
  EventSource: class { addEventListener() {} close() {} },
  Notification: class { static permission = "default"; static async requestPermission() { return "default"; } },
  isSecureContext: true, innerWidth: 1440, innerHeight: 900,
  CSS: { escape(s) { return String(s); }, supports() { return true; } },
  URL, URLSearchParams, Blob, Uint8Array, TextEncoder, atob, AbortController,
  crypto: { randomUUID() { return "test-uuid"; } },
  performance: { now() { return 1000; } },
  requestAnimationFrame(fn) { try { fn(1000); } catch {} return 0; },
  cancelAnimationFrame() {},
  setTimeout() { return 0; }, clearTimeout() {},
  setInterval() { return 0; }, clearInterval() {},
  queueMicrotask,
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  Event, CustomEvent,
  HTMLDialogElement: { prototype: {} },
  HTMLElement: { prototype: { popover: "", showPopover() {}, hidePopover() {} } },
  getComputedStyle() { return { getPropertyValue() { return ""; } }; },
  getSelection() { return { isCollapsed: true, toString() { return ""; } }; },
  fetch: async () => ({ ok: true, status: 200, headers: { get: () => "" }, json: async () => ({}) }),
};
ctx.window = ctx;
ctx.globalThis = ctx;
for (const [formSel, inputSel] of [
  ["#super-composer", "#super-input"],
  ["#composer", "#input"],
  ["#x-composer", "#x-input"],
  ["#td-composer", "#td-input"],
  ["#wd-composer", "#wd-input"],
]) {
  const f = getEl(formSel);
  f._qs["textarea"] = getEl(inputSel);
  f._qs[".send"] = makeEl(formSel + " .send");
  f._qs[".files"] = makeEl(formSel + " .files");
  f._qs[".attach"] = makeEl(formSel + " .attach");
  f._qs['input[type="file"]'] = makeEl(formSel + " input[type=file]");
}
getEl("#re-draft")._qs[".re-t"] = makeEl("#re-draft .re-t");
getEl("#re-draft")._qs["button"] = makeEl("#re-draft button");

vm.runInNewContext(i18nSrc, ctx, { filename: "i18n.js" });
const patchedSrc = appSrc.replace(
  "  boot();\n})();",
  [
    "  window.__T = {",
    "    setState(s) { state = s; },",
    "    setSup(s) { sup = normSup(s); },",
    "    setExt(e) { ext = e; },",
    "    setHist(h) { hist = h; },",
    "    renderSessions() { renderSessions(); },",
    "    renderCollieHead() { renderCollieHead(); },",
    "    setSideCollapsed(v, opts) { setSideCollapsed(v, opts); },",
    "    setVH() { setVH(); },",
    "  };",
    "})();",
  ].join("\n")
);
vm.runInNewContext(patchedSrc, ctx, { filename: "app.js" });
const T = ctx.__T;
const oneMachine = [{ id: "", name: "local", local: true, online: true }];
const stateHit = getEl("#collie-head-state-hit");
const headBtn = getEl("#collie-head-btn");
const headHuman = getEl("#collie-head-human");
const headDot = getEl("#collie-head-dot");

// 1) Collapsed + idle (0 tasks): #rail-live stays completely empty & hidden, topbar state is NOT a sidebar trigger
T.setSideCollapsed(true, { immediate: true });
T.setState({ ok: true, agents: [], shells: [], machines: oneMachine });
T.setSup({ router: { status: "idle", alive: true }, entries: [], workers: [] });
T.setExt([]);
T.setHist([]);
T.renderSessions();
T.renderCollieHead();
assert.equal(railLive.innerHTML, "", "0 workers: #rail-live stays empty");
assert.equal(railLive.hidden, true, "0 workers: #rail-live stays hidden");
assert.equal(railSep.hidden, true, "0 workers: #rail-live-sep stays hidden");
assert.equal(stateHit.classList.contains("is-side-trig"), false, "idle online: topbar status is not clickable sidebar trigger");
assert.equal(stateHit.hasAttribute("role"), false);
assert.equal(stateHit.hasAttribute("aria-label"), false);

// 2) Multiple Chinese running workers while collapsed: #rail-live STILL empty & hidden (zero icons/dots), expanded #live-list intact, topbar • 4 个任务在跑 becomes frameless trigger
const zhNames = ["只读巡检·模块A", "只读巡检·模块B", "一次验收·接口", "补齐样本"];
const runningAgents = zhNames.map((lbl, i) => ({
  pane_id: "wk" + i + ":p1",
  name: "worker-" + i,
  label: lbl,
  kind: "codex",
  status: "working",
  is_agent: true,
  cwd: "/tmp/w" + i,
  created_at: new Date(1700000000000 + i * 1000).toISOString(),
}));
const runningWorkers = zhNames.map((lbl, i) => ({
  name: "worker-" + i,
  pane_id: "wk" + i + ":p1",
  kind: "codex",
  status: "working",
  ended: false,
  topic: lbl,
  created_at: new Date(1700000000000 + i * 1000).toISOString(),
}));
T.setState({ ok: true, agents: runningAgents, shells: [], machines: oneMachine });
T.setSup({ router: { status: "idle", alive: true }, entries: [], workers: runningWorkers });
T.renderSessions();
T.renderCollieHead();

assert.equal(railLive.innerHTML, "", "running workers: #rail-live remains completely empty (zero icon/dot redundancy)");
assert.equal(railLive.hidden, true, "running workers: #rail-live remains hidden");
assert.equal(railSep.hidden, true, "running workers: #rail-live-sep remains hidden");
for (const lbl of zhNames) {
  assert.ok(getEl("#live-list").innerHTML.includes(lbl), "expanded #live-list still renders full worker row for " + lbl);
}
assert.equal(headHuman.textContent, "4 个任务在跑");
assert.equal(stateHit.classList.contains("is-side-trig"), false, "collapsed + running tasks must NOT hijack topbar status into a sidebar trigger");
assert.equal(stateHit.hasAttribute("role"), false);
assert.equal(stateHit.hasAttribute("tabindex"), false);
assert.equal(stateHit.hasAttribute("aria-controls"), false);
assert.equal(stateHit.hasAttribute("aria-expanded"), false);
assert.equal(stateHit.title, "");
assert.equal(stateHit.hasAttribute("aria-label"), false);

// English locale parity
ctx.CollieI18n.setLang("en");
T.renderCollieHead();
assert.equal(headHuman.textContent, "4 tasks running");
assert.equal(stateHit.classList.contains("is-side-trig"), false);
assert.equal(stateHit.title, "");
assert.equal(stateHit.hasAttribute("aria-label"), false);
ctx.CollieI18n.setLang("zh");
T.renderCollieHead();

// 3) Non-tasks status while collapsed (e.g. Collie thinking "在想…"): also never hijacks topbar click
T.setSup({ router: { status: "working", alive: true }, entries: [], workers: runningWorkers });
T.renderCollieHead();
assert.equal(headHuman.textContent, "在想…");
assert.equal(stateHit.classList.contains("is-side-trig"), false, "thinking state must not hijack topbar click");
assert.equal(stateHit.hasAttribute("role"), false);
assert.equal(stateHit.title, "");
const thinkClick = headBtn.dispatch("click", { target: headHuman, button: 0, detail: 1 });
assert.equal(thinkClick.defaultPrevented, false, "clicking 在想… leaves #collie-head-btn native popover toggle intact");

// Restore idle router with 4 running workers
T.setSup({ router: { status: "idle", alive: true }, entries: [], workers: runningWorkers });
T.renderCollieHead();
assert.equal(stateHit.classList.contains("is-side-trig"), false);

// Clicking Collie title (.plan-title) on #collie-head-btn still opens model popover undisturbed
const titleClick = headBtn.dispatch("click", { target: makeEl("plan-title", "SPAN"), button: 0, detail: 1 });
assert.equal(titleClick.defaultPrevented, false, "clicking Collie title/model area still triggers #collie-head-pop normally");

// 4) Collapsed rail + notebook + split drawer: clicking • 4 个任务在跑 (text or dot) leaves #collie-head-btn popover toggle intact and NEVER expands sidebar or closes notebook
getEl("#v-collie").classList.add("has-notes");
getEl("#pane").hidden = false;
getEl("#live-group").open = false;
getEl(".side-scroll").scrollTop = 180;
lastFocusedId = "";
const statusClick = headBtn.dispatch("click", { target: headHuman, button: 0, detail: 1 });
assert.equal(statusClick.defaultPrevented, false, "clicking • N 个任务在跑 while collapsed leaves #collie-head-pop toggle intact");
assert.equal(getEl("#app").classList.contains("side-collapsed"), true, "clicking • N 个任务在跑 must NOT expand collapsed sidebar");
assert.equal(getEl("#v-collie").classList.contains("has-notes"), true, "clicking • N 个任务在跑 must NOT close left notebook");
assert.equal(getEl("#live-group").open, false, "clicking • N 个任务在跑 must NOT toggle #live-group");
assert.equal(getEl(".side-scroll").scrollTop, 180, "clicking • N 个任务在跑 must NOT scroll .side-scroll");
assert.equal(lastFocusedId, "", "clicking • N 个任务在跑 must NOT steal focus to #live-list");

const dotClick = headBtn.dispatch("click", { target: headDot, button: 0, detail: 1 });
assert.equal(dotClick.defaultPrevented, false, "clicking status dot leaves #collie-head-pop toggle intact");
assert.equal(getEl("#app").classList.contains("side-collapsed"), true, "clicking status dot must NOT expand collapsed sidebar");
assert.equal(getEl("#v-collie").classList.contains("has-notes"), true, "clicking status dot must NOT close left notebook");

// 5) Keyboard Enter/Space on #collie-head-state-hit never expands sidebar or intercepts parent button
const enterEv = stateHit.dispatch("keydown", { target: stateHit, key: "Enter" });
assert.equal(enterEv.defaultPrevented, false, "Enter on #collie-head-state-hit is not intercepted");
assert.equal(getEl("#app").classList.contains("side-collapsed"), true);
const spaceDown = stateHit.dispatch("keydown", { target: stateHit, key: " " });
assert.equal(spaceDown.defaultPrevented, false, "Space keydown on #collie-head-state-hit is not intercepted");
const spaceUp = stateHit.dispatch("keyup", { target: stateHit, key: " " });
assert.equal(spaceUp.defaultPrevented, false, "Space keyup on #collie-head-state-hit is not intercepted");
assert.equal(getEl("#app").classList.contains("side-collapsed"), true);

// When already expanded, clicking • 4 个任务在跑 also leaves #collie-head-btn popover untouched
T.setSideCollapsed(false, { immediate: true });
const expandedClick = headBtn.dispatch("click", { target: headDot, button: 0, detail: 1 });
assert.equal(expandedClick.defaultPrevented, false, "when sidebar is already expanded, clicking status text leaves #collie-head-btn popover untouched");

// 6) Mobile phone viewport (<=760px) never intercepts #collie-head-btn
ctx.innerWidth = 390;
T.setVH();
T.setSideCollapsed(true, { immediate: true, skipPersist: true });
T.renderCollieHead();
assert.equal(stateHit.classList.contains("is-side-trig"), false, "mobile <=760px never hijacks topbar status");

console.log("COLLAPSED_SIDEBAR_MINIMAL_TOPBAR_OK");
`
	out, err := runNodeScript(t, "", script, appJSPath)
	if err != nil {
		t.Fatalf("collapsed sidebar minimal + topbar expand test failed: %v\n%s", err, string(out))
	}
}
