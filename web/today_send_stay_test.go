package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTodaySendStayOnTodayAndHint(t *testing.T) {
	t.Parallel()

	appJS := string(AppJS())
	appCSS := string(AppCSS())
	i18nBytes, err := os.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}
	i18nSrc := string(i18nBytes)

	// 1. i18n keys exist in both zh & en
	for _, want := range []string{
		`"today.sentStay": "已发送"`,
		`"today.sentView": "查看"`,
		`"today.sentStay": "Sent"`,
		`"today.sentView": "View"`,
	} {
		if !strings.Contains(i18nSrc, want) {
			t.Fatalf("web/i18n.js missing %s", want)
		}
	}

	// 2. CSS uses design tokens only (no hardcoded hex/rgb/hsl colors in .today-sent-hint rules)
	cssIdx := strings.Index(appCSS, ".today-sent-hint {")
	if cssIdx < 0 {
		t.Fatalf("AppCSS missing .today-sent-hint rule")
	}
	cssSlice := appCSS[cssIdx:]
	if endIdx := strings.Index(cssSlice, "#super-composer:has("); endIdx > 0 {
		cssSlice = cssSlice[:endIdx]
	} else if endIdx := strings.Index(cssSlice, "@media (prefers-reduced-motion: reduce)"); endIdx > 0 {
		cssSlice = cssSlice[:endIdx+80]
	}
	for _, forbidden := range []string{"#", "rgb(", "rgba(", "hsl("} {
		if strings.Contains(cssSlice, forbidden) {
			t.Fatalf(".today-sent-hint CSS must use theme tokens only, found %q in:\n%s", forbidden, cssSlice)
		}
	}
	wantYield := "#super-composer:has(.cite-suggest:not([hidden]), .pending-wrap.open, .sel-quote-bar.is-open, .chat-undo-bar.is-open) > .today-sent-hint"
	if !strings.Contains(appCSS, wantYield) {
		t.Fatalf("AppCSS missing overlay yield rule %q", wantYield)
	}

	// 3. Static JS contract: sendSuper must NOT exitTodayView on send; must show hint & refresh Today
	sendIdx := strings.Index(appJS, "async function sendSuper(")
	if sendIdx < 0 {
		t.Fatalf("AppJS missing sendSuper")
	}
	sendEnd := strings.Index(appJS[sendIdx:], "\n  function resolveVisibleScrollerBounds(")
	if sendEnd < 0 {
		t.Fatalf("AppJS missing end anchor after sendSuper")
	}
	sendBody := appJS[sendIdx : sendIdx+sendEnd]
	if strings.Contains(sendBody, "exitTodayView(") {
		t.Fatalf("sendSuper must NOT call exitTodayView when sending from Today view")
	}
	for _, want := range []string{"stayInToday", "showTodaySentHint(", "scheduleTodayRefresh("} {
		if !strings.Contains(sendBody, want) {
			t.Fatalf("sendSuper missing %q", want)
		}
	}

	// 4. Runtime behavior via node vm
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	tmpDir := t.TempDir()
	scriptPath := filepath.Join(tmpDir, "test_today_send_stay.js")
	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[2], "utf8");
const i18nSrc = fs.readFileSync(process.argv[3], "utf8");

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

function makeEl(id = "", tag = "DIV") {
  const listeners = new Map();
  const children = [];
  const el = {
    id, tagName: tag, className: "", hidden: false, value: "", textContent: "",
    _innerHTML: "", dataset: {}, style: { setProperty() {}, removeProperty() {} },
    get innerHTML() { return this._innerHTML; },
    set innerHTML(v) {
      this._innerHTML = String(v || "");
      const re = /\bid="([^"]+)"/g;
      let m;
      while ((m = re.exec(this._innerHTML)) !== null) {
        const sub = makeEl(m[1], "DIV");
        sub.parentNode = this;
        sub.parentElement = this;
        children.push(sub);
      }
    },
    classList: makeClassList(),
    scrollTop: 0, scrollHeight: 800, clientHeight: 400, clientWidth: 390,
    parentNode: null, parentElement: null,
    children,
    setAttribute(k, v) { this[k] = String(v); },
    getAttribute(k) { return this[k] ?? null; },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    dispatchEvent(evt) {
      for (const fn of (listeners.get(evt.type) || [])) fn(evt);
    },
    append(...nodes) {
      for (const n of nodes) {
        if (!n) continue;
        n.parentNode = this;
        n.parentElement = this;
        children.push(n);
      }
    },
    remove() {
      if (!this.parentNode) return;
      const arr = this.parentNode.children;
      const i = arr.indexOf(this);
      if (i >= 0) arr.splice(i, 1);
      this.parentNode = null;
      this.parentElement = null;
    },
    querySelector(sel) {
      for (const c of children) {
        if (sel.startsWith(".") && (c.className || "").split(/\s+/).includes(sel.slice(1))) return c;
        if (sel.startsWith("#") && c.id === sel.slice(1)) return c;
        const found = c.querySelector?.(sel);
        if (found) return found;
      }
      return null;
    },
    querySelectorAll() { return []; },
    contains(other) {
      if (other === this) return true;
      return children.some((c) => c.contains?.(other));
    },
    getBoundingClientRect() { return { top: 0, left: 0, right: 390, bottom: 400, width: 390, height: 400 }; },
    focus() {}, blur() {}, scrollTo(o) { if (o && typeof o.top === "number") this.scrollTop = o.top; },
    closest() { return null; },
  };
  return el;
}

const byId = new Map();
const getEl = (id, tag = "DIV") => {
  if (!byId.has(id)) byId.set(id, makeEl(id, tag));
  return byId.get(id);
};

const superComposer = getEl("super-composer", "FORM");
const superInput = getEl("super-input", "TEXTAREA");
const superThread = getEl("super-thread", "DIV");
const vCollie = getEl("v-collie", "SECTION");
const viewer = makeEl("collie-viewer", "DIV");
superThread.parentElement = viewer;
superThread.parentNode = viewer;
const todayPane = getEl("today-pane", "DIV");
const toasts = getEl("toasts", "DIV");
getEl("super-working", "DIV");
getEl("dir-pop", "DIV").append(getEl("dp-sheet-input", "INPUT"));

const apiCalls = [];
const timers = [];
let nextTimerId = 1;

let sayDeferred = null;
const sandbox = {
  console, Math, Date, JSON, Object, Array, String, Number, Boolean, RegExp, Map, Set, Promise, Error,
  URL, URLSearchParams, encodeURIComponent, decodeURIComponent,
  setTimeout(fn, ms) {
    const id = nextTimerId++;
    timers.push({ id, fn, ms, cleared: false });
    return id;
  },
  clearTimeout(id) {
    const t = timers.find((x) => x.id === id);
    if (t) t.cleared = true;
  },
  setInterval: () => 0,
  clearInterval: () => {},
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() {},
  requestAnimationFrame: (fn) => { fn(0); return 1; },
  cancelAnimationFrame: () => {},
  CSS: { escape: (s) => String(s) },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  Event: class { constructor(t) { this.type = t; } },
  CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
  EventSource: class { constructor() { this.readyState = 1; } addEventListener() {} close() {} },
  performance: { now: () => Date.now() },
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  navigator: { userAgent: "test", language: "zh-CN" },
  location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "", hash: "" },
  history: { replaceState() {}, pushState() {} },
  localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  visualViewport: { width: 390, height: 844, offsetTop: 0, scale: 1, addEventListener() {}, removeEventListener() {} },
  innerWidth: 390, innerHeight: 844,
  fetch: async (url, init) => {
    const u = String(url);
    apiCalls.push({ url: u, method: init?.method || "GET", body: init?.body ? JSON.parse(init.body) : null });
    if (u.includes("/api/super/say")) {
      if (sayDeferred) {
        const res = await sayDeferred.promise;
        sayDeferred = null;
        return res;
      }
      return { ok: true, status: 200, json: async () => ({ entry: "e99", queued: false }), text: async () => '{"entry":"e99"}' };
    }
    if (u.includes("/api/super/read")) {
      return { ok: true, status: 200, json: async () => ({ ok: true }), text: async () => '{"ok":true}' };
    }
    return { ok: true, status: 200, json: async () => ({ ok: true }), text: async () => '{"ok":true}' };
  },
};
sandbox.window = sandbox;
sandbox.self = sandbox;
sandbox.globalThis = sandbox;
sandbox.document = {
  documentElement: makeEl("html", "HTML"),
  body: makeEl("body", "BODY"),
  head: makeEl("head", "HEAD"),
  hidden: false,
  visibilityState: "visible",
  activeElement: null,
  getElementById: (id) => getEl(id),
  querySelector: (sel) => {
    if (typeof sel !== "string") return null;
    if (sel.startsWith("#")) return getEl(sel.slice(1).split(/[\s.:>]/)[0]);
    return null;
  },
  querySelectorAll: () => [],
  createElement: (tag) => makeEl("", tag.toUpperCase()),
  createDocumentFragment: () => makeEl("", "FRAG"),
  createTextNode: (t) => ({ nodeType: 3, textContent: String(t) }),
  addEventListener() {},
  removeEventListener() {},
};

vm.runInNewContext(i18nSrc, sandbox);
// Hook internal state right before closing IIFE (skip auto boot())
const hookedSrc = appSrc.replace(/  boot\(\);\s*\}\)\(\);\s*$/, [
  "window.__TEST_TODAY_STAY = {",
  "  sendSuper,",
  "  showTodaySentHint,",
  "  dismissTodaySentHint,",
  "  setState(p) {",
  '    if ("view" in p) view = p.view;',
  "    if (\"todayViewActive\" in p) todayViewActive = p.todayViewActive;",
  "    if (\"todayViewDate\" in p) todayViewDate = p.todayViewDate;",
  "    if (\"readCursorId\" in p) readCursorId = p.readCursorId;",
  "    if (\"activeThreadRoot\" in p) activeThreadRoot = p.activeThreadRoot;",
  "    if (\"unreadAnchorApplied\" in p) unreadAnchorApplied = p.unreadAnchorApplied;",
  "    if (\"sessionUnreadMarkerId\" in p) sessionUnreadMarkerId = p.sessionUnreadMarkerId;",
  "    if (\"preservedUpdateUnreadMarkerId\" in p) preservedUpdateUnreadMarkerId = p.preservedUpdateUnreadMarkerId;",
  "    if (\"skippedUnreadReturn\" in p) skippedUnreadReturn = p.skippedUnreadReturn;",
  "    if (\"sup\" in p) sup = p.sup;",
  "  },",
  "  getState() {",
  "    return {",
  "      todayViewActive, readCursorId, pendingCount: pendingSays.length,",
  "      unreadAnchorApplied, sessionUnreadMarkerId, preservedUpdateUnreadMarkerId,",
  "      skippedUnreadReturn, stickBottom: ScrollController.stickBottom,",
  "    };",
  "  },",
  "  getHintTimer: () => _todaySentHintTimer,",
  "  hookExit(fn) { const orig = exitTodayView; exitTodayView = fn; return () => { exitTodayView = orig; }; },",
  "  hookRefresh(fn) { const orig = scheduleTodayRefresh; scheduleTodayRefresh = fn; return () => { scheduleTodayRefresh = orig; }; },",
  "  hookRenderSuper(fn) { const orig = renderSuper; renderSuper = fn; return () => { renderSuper = orig; }; },",
  "  hookCommitRead(fn) { const orig = commitChatRead; commitChatRead = fn; return () => { commitChatRead = orig; }; },",
  "};",
  "})();",
].join("\n"));
vm.runInNewContext(hookedSrc, sandbox);

(async () => {
  const T = sandbox.__TEST_TODAY_STAY;
  assert.ok(T, "test hook exposed");

  // --- Case 1: Normal send on Today view stays on Today, preserves scroll & read cursor, shows zh hint ---
  sandbox.CollieI18n.setLang("zh");
  T.setState({
    view: "collie",
    todayViewActive: true,
    todayViewDate: "2026-12-27",
    readCursorId: "e10",
    activeThreadRoot: "",
    sup: {
      router: { status: "idle", alive: true },
      entries: [
        { id: "e10", role: "collie", text: "old", at: "2026-12-27T01:00:00Z" },
        { id: "e11", role: "collie", text: "unread", at: "2026-12-27T01:05:00Z" },
      ],
      workers: [], pending: [], pinned: [],
    },
  });
  viewer.scrollTop = 215;
  let exitCalls = 0;
  let refreshCalls = 0;
  let commitReadCalls = [];
  const unhookExit = T.hookExit(() => { exitCalls++; T.setState({ todayViewActive: false }); });
  const unhookRefresh = T.hookRefresh(() => { refreshCalls++; });
  const unhookCommitRead = T.hookCommitRead((id, opts) => { commitReadCalls.push({ id, opts }); });

  apiCalls.length = 0;
  await T.sendSuper("在今日页发一条新消息", null, false);
  assert.equal(T.getState().todayViewActive, true, "must stay on Today view after sending");
  assert.equal(exitCalls, 0, "must NOT call exitTodayView after sending on Today view");
  assert.equal(viewer.scrollTop, 215, "must NOT disturb Today scrollTop");
  assert.equal(T.getState().readCursorId, "e10", "must NOT advance main chat readCursorId");
  assert.equal(commitReadCalls.length, 0, "must NOT call commitChatRead from Today send");
  assert.equal(apiCalls.some((c) => c.url.includes("/api/super/say")), true, "must send /api/super/say");
  assert.ok(refreshCalls >= 1, "must trigger scheduleTodayRefresh after sending on Today view");

  const hintZh = superComposer.querySelector("#today-sent-hint");
  assert.ok(hintZh, "must render #today-sent-hint above #super-composer");
  assert.equal(hintZh.querySelector(".tsh-msg").textContent, "已发送", "zh hint msg");
  assert.equal(hintZh.querySelector(".tsh-act").textContent, "查看", "zh hint action");

  // Auto-dismiss timer clears hint if user does not click
  const hintTimer = timers.filter((t) => !t.cleared && t.ms === 4200).pop();
  assert.ok(hintTimer, "hint arms auto-dismiss timer");
  hintTimer.fn();
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "hint auto-dismisses cleanly");

  // --- Case 2: Quoted reply from Today view also stays & English i18n works & clicking View exits Today ---
  sandbox.CollieI18n.setLang("en");
  let renderCalls = [];
  const unhookRender = T.hookRenderSuper((opts) => { renderCalls.push(opts || {}); });
  await T.sendSuper("Reply to this", { entry: "e11", who: "Collie", text: "unread" }, false);
  assert.equal(T.getState().todayViewActive, true, "quoted reply from Today stays on Today");
  assert.equal(exitCalls, 0, "quoted reply from Today does NOT call exitTodayView");
  const hintEn = superComposer.querySelector("#today-sent-hint");
  assert.ok(hintEn, "en hint shown");
  assert.equal(hintEn.querySelector(".tsh-msg").textContent, "Sent", "en hint msg");
  assert.equal(hintEn.querySelector(".tsh-act").textContent, "View", "en hint action");

  hintEn.querySelector(".tsh-act").dispatchEvent({ type: "click" });
  assert.equal(exitCalls, 1, "clicking View calls exitTodayView");
  assert.equal(T.getState().todayViewActive, false, "clicking View exits Today view");
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "clicking View dismisses hint");
  assert.ok(renderCalls.some((o) => o.scrollBottom === true), "clicking View scrolls main chat to bottom");
  unhookRender();
  unhookExit();
  unhookRefresh();

  // --- Case 3: Normal send in Main chat (todayViewActive = false) unaffected, no hint shown ---
  T.setState({ todayViewActive: false, readCursorId: "e10" });
  viewer.scrollTop = viewer.scrollHeight - viewer.clientHeight;
  commitReadCalls = [];
  apiCalls.length = 0;
  await T.sendSuper("在主对话发消息", null, false);
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "Main chat send must NOT show Today sent hint");
  assert.equal(apiCalls.some((c) => c.url.includes("/api/super/say")), true, "Main chat send hits /api/super/say");
  assert.ok(commitReadCalls.length >= 1, "Main chat send still calls commitChatRead");
  unhookCommitRead();

  // --- Case 4 [P1-1]: Real exitTodayView + real renderSuper (no mocks!) when clicking View on cold-start Today ---
  T.setState({
    view: "collie",
    todayViewActive: true,
    todayViewDate: "2026-12-27",
    readCursorId: "e10",
    activeThreadRoot: "",
    unreadAnchorApplied: false,
    sessionUnreadMarkerId: "e11",
    preservedUpdateUnreadMarkerId: "e11",
    skippedUnreadReturn: { anchorId: "e11", anchorOffset: 16, unreadFirstId: "e11", fromAnchorWin: false, returning: false },
    sup: {
      router: { status: "idle", alive: true },
      entries: [
        { id: "e10", role: "collie", text: "old", at: "2026-12-27T01:00:00Z" },
        { id: "e11", role: "collie", text: "unread-1", at: "2026-12-27T01:05:00Z" },
        { id: "e12", role: "collie", text: "unread-2", at: "2026-12-27T01:06:00Z" },
      ],
      workers: [], pending: [], pinned: [],
    },
  });
  let realRenderCount = 0;
  let realRenderOpts = [];
  const realCommitCalls = [];
  const unhookRealRender = T.hookRenderSuper((opts) => {
    realRenderCount++;
    realRenderOpts.push(opts || {});
    // Forward to viewer bottom simulation when scrollBottom is requested
    if (opts?.scrollBottom) viewer.scrollTop = Math.max(0, viewer.scrollHeight - viewer.clientHeight);
  });
  const unhookRealCommit = T.hookCommitRead((id, opts) => { realCommitCalls.push({ id, opts }); });
  await T.sendSuper("冷启今日页发消息", null, false);
  const hintCold = superComposer.querySelector("#today-sent-hint");
  assert.ok(hintCold, "P1-1: hint rendered on cold-start Today");
  realRenderCount = 0;
  realRenderOpts = [];
  realCommitCalls.length = 0;
  hintCold.querySelector(".tsh-act").dispatchEvent({ type: "click" });
  const stAfterView = T.getState();
  assert.equal(stAfterView.todayViewActive, false, "P1-1: View exits Today via real exitTodayView");
  assert.equal(realRenderCount, 1, "P1-1: View must trigger renderSuper ONCE (rerender: false avoids double render)");
  assert.equal(realRenderOpts[0]?.scrollBottom, true, "P1-1: single renderSuper scrolls to bottom");
  assert.equal(stAfterView.unreadAnchorApplied, true, "P1-1: unreadAnchorApplied set true so SSE won't yank back");
  assert.equal(stAfterView.sessionUnreadMarkerId, "", "P1-1: sessionUnreadMarkerId cleared");
  assert.equal(stAfterView.preservedUpdateUnreadMarkerId, "", "P1-1: preservedUpdateUnreadMarkerId cleared");
  assert.equal(stAfterView.skippedUnreadReturn, null, "P1-1: skippedUnreadReturn cleared");
  assert.equal(stAfterView.stickBottom, true, "P1-1: stickBottom enabled");
  assert.ok(realCommitCalls.length >= 1 && realCommitCalls[0].opts?.immediate === true, "P1-1: commitChatRead called immediately on View click");
  assert.equal(realCommitCalls[0].id, "e99", "P1-1: commitChatRead targets sent entry when newer than latest persisted");
  unhookRealRender();
  unhookRealCommit();

  // --- Case 5 [P1-2]: In-flight send + manual view switch must NOT leak pill onto Main or Topic ---
  T.setState({ view: "collie", todayViewActive: true, activeThreadRoot: "" });
  let resolveSay;
  sayDeferred = { promise: new Promise((r) => { resolveSay = r; }) };
  let leakRefresh = 0;
  const unhookLeakRefresh = T.hookRefresh(() => { leakRefresh++; });
  const inFlightMain = T.sendSuper("在途切主对话", null, false);
  await new Promise((r) => setImmediate(r));
  T.setState({ todayViewActive: false });
  leakRefresh = 0;
  resolveSay({ ok: true, status: 200, json: async () => ({ entry: "e100", queued: false }), text: async () => '{"entry":"e100"}' });
  await inFlightMain;
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "P1-2: no hint leaked after switching to Main mid-send");
  assert.equal(leakRefresh, 0, "P1-2: no scheduleTodayRefresh after switching to Main mid-send");

  // Also switch into a single topic mid-send
  T.setState({ view: "collie", todayViewActive: true, activeThreadRoot: "" });
  sayDeferred = { promise: new Promise((r) => { resolveSay = r; }) };
  const inFlightTopic = T.sendSuper("在途切话题", null, false);
  await new Promise((r) => setImmediate(r));
  T.setState({ activeThreadRoot: "e10" });
  resolveSay({ ok: true, status: 200, json: async () => ({ entry: "e101", queued: false }), text: async () => '{"entry":"e101"}' });
  await inFlightTopic;
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "P1-2: no hint leaked after entering Topic mid-send");
  unhookLeakRefresh();

  // Direct guard check on showTodaySentHint
  T.setState({ view: "collie", todayViewActive: false, activeThreadRoot: "" });
  assert.equal(T.showTodaySentHint("e102"), null, "P1-2: showTodaySentHint guarded when !todayViewActive");
  T.setState({ view: "collie", todayViewActive: true, activeThreadRoot: "e10" });
  assert.equal(T.showTodaySentHint("e102"), null, "P1-2: showTodaySentHint guarded when inside topic");
  T.setState({ view: "auto", todayViewActive: true, activeThreadRoot: "" });
  assert.equal(T.showTodaySentHint("e102"), null, "P1-2: showTodaySentHint guarded when view !== collie");

  // --- Case 6 [P2]: Stale replaced hint node mouseleave/focusout must NOT clobber new hint timer ---
  T.setState({ view: "collie", todayViewActive: true, activeThreadRoot: "" });
  const h1 = T.showTodaySentHint("e201");
  const h2 = T.showTodaySentHint("e202");
  assert.ok(h1 && h2 && h1 !== h2, "P2: replaced hint creates distinct node");
  const h2TimerId = T.getHintTimer();
  assert.ok(h2TimerId > 0, "P2: h2 timer armed");
  h1.dispatchEvent({ type: "mouseenter" });
  assert.equal(T.getHintTimer(), h2TimerId, "P2: stale h1 mouseenter must NOT clear h2 timer");
  h1.dispatchEvent({ type: "focusin" });
  assert.equal(T.getHintTimer(), h2TimerId, "P2: stale h1 focusin must NOT clear h2 timer");
  h1.dispatchEvent({ type: "mouseleave" });
  assert.equal(T.getHintTimer(), h2TimerId, "P2: stale h1 mouseleave must NOT replace h2 timer");
  h1.dispatchEvent({ type: "focusout", relatedTarget: null });
  assert.equal(T.getHintTimer(), h2TimerId, "P2: stale h1 focusout must NOT replace h2 timer");
  const h2Timer = timers.find((t) => t.id === h2TimerId);
  assert.equal(h2Timer.cleared, false, "P2: h2 timer stays active");
  h2Timer.fn();
  assert.equal(superComposer.querySelector("#today-sent-hint"), null, "P2: h2 dismisses cleanly when its timer fires");

  console.log("OK today_send_stay");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
		t.Fatalf("write test script: %v", err)
	}
	cmd := exec.Command(nodePath, scriptPath, filepath.Join("..", "docs", "demo", "app.js"), "i18n.js")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OK today_send_stay") {
		t.Fatalf("unexpected node output:\n%s", string(out))
	}
}
