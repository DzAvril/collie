package web

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPrefsDesktopBackButtonAndTopicReturn verifies that:
//  1. Desktop CSS keeps #v-prefs .back hidden (only #detail .back and #v-ext .back show on desktop,
//     while @media (max-width: 760px) still shows .back on narrow mobile screens) and keeps #v-prefs .d-head clean;
//  2. Navigating Topic -> #/prefs -> changing theme/coat/tab -> goBack returns via history to the exact topic;
//  3. Direct #/prefs entry with no history stack (or single-entry history) gracefully falls back to #/collie.
//
// Tested on both web/ and docs/demo/.
func TestPrefsDesktopBackButtonAndTopicReturn(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	appCSSPath := filepath.Join(tmpDir, "app.css")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(appCSSPath, AppCSS(), 0o600); err != nil {
		t.Fatalf("write app.css: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const webJS = fs.readFileSync(process.argv[1], "utf8");
const webCSS = fs.readFileSync(process.argv[2], "utf8");
const webHTML = fs.readFileSync(path.join(process.cwd(), "index.html"), "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const demoJS = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const demoCSS = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.css"), "utf8");
const demoHTML = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "index.html"), "utf8");

// 1. Static CSS & HTML contracts on both web/ and docs/demo/
for (const [label, css, html] of [
  ["web", webCSS, webHTML],
  ["docs/demo", demoCSS, demoHTML],
]) {
  assert.ok(
    /\.back\s*\{\s*display:\s*none;\s*margin-left:\s*-6px;\s*\}/.test(css),
    label + ": desktop CSS must hide .back by default"
  );
  assert.ok(
    /#detail\s+\.back\s*,\s*#v-ext\s+\.back\s*\{\s*display:\s*inline-grid;\s*\}/.test(css),
    label + ": desktop CSS must display only #detail .back and #v-ext .back"
  );
  assert.ok(
    !/#v-prefs\s+\.back\b/.test(css),
    label + ": desktop CSS must NOT display #v-prefs .back"
  );
  assert.ok(
    /#v-prefs\s+\.d-head\s*\{\s*min-height:\s*52px;\s*flex:\s*none;\s*\}/.test(css),
    label + ": #v-prefs .d-head must stay minimal (min-height: 52px; flex: none)"
  );
  const mobileMediaIdx = css.indexOf("@media (max-width: 760px)");
  assert.ok(mobileMediaIdx >= 0, label + ": CSS must include narrow mobile media query");
  assert.ok(
    /\.back\s*\{\s*display:\s*inline-grid;\s*\}/.test(css.slice(mobileMediaIdx)),
    label + ": mobile narrow CSS must keep .back visible for #v-prefs"
  );
  const iconBtnRule = (css.match(/\.icon-btn\s*\{([^}]*)\}/) || [])[1] || "";
  assert.ok(
    iconBtnRule.includes("border: 0") && iconBtnRule.includes("background: transparent"),
    label + ": .icon-btn must stay frameless with zero raw border box"
  );
  const prefsHead = (html.match(/<section class="view" id="v-prefs"[\s\S]*?<\/header>/) || [])[0] || "";
  assert.ok(
    prefsHead.includes('class="icon-btn back"') && prefsHead.includes('aria-label="返回"'),
    label + ": #v-prefs header must retain accessible .icon-btn.back button for narrow mobile screens"
  );
}

// 2. Runtime goBack routing & no-history fallback verification
function makeHarness(label, appSrc, opts = {}) {
  const byId = new Map();
  const docListeners = new Map();
  const winListeners = new Map();

  class MiniEl {
    constructor(tag, id = "") {
      this.tagName = String(tag || "DIV").toUpperCase();
      this.id = id;
      this._attrs = new Map();
      this._classes = new Set();
      this._listeners = new Map();
      this.children = [];
      this.parentNode = null;
      this.hidden = false;
      this.inert = false;
      this.scrollTop = 0;
      this.scrollHeight = 900;
      this.clientHeight = 700;
      this.offsetHeight = 52;
      this.innerHTML = "";
      this.textContent = "";
      this.dataset = {};
      this.style = {
        backgroundColor: "", colorScheme: "", transform: "", opacity: "",
        setProperty() {}, removeProperty() {}, getPropertyValue() { return ""; },
      };
      this.classList = {
        add: (...cs) => { for (const c of cs) if (c) this._classes.add(c); },
        remove: (...cs) => { for (const c of cs) this._classes.delete(c); },
        toggle: (c, f) => { const on = f === undefined ? !this._classes.has(c) : !!f; if (on) this._classes.add(c); else this._classes.delete(c); return on; },
        contains: (c) => this._classes.has(c),
      };
      if (id) byId.set(id, this);
    }
    get parentElement() { return this.parentNode; }
    setAttribute(k, v) { this._attrs.set(String(k), String(v)); }
    getAttribute(k) { return this._attrs.has(k) ? this._attrs.get(k) : null; }
    hasAttribute(k) { return this._attrs.has(k); }
    removeAttribute(k) { this._attrs.delete(k); }
    appendChild(c) { if (!c) return c; c.parentNode = this; this.children.push(c); return c; }
    append(...nodes) { for (const n of nodes) if (n && typeof n === "object") this.appendChild(n); }
    insertBefore(c) { return this.appendChild(c); }
    removeChild(c) { const i = this.children.indexOf(c); if (i >= 0) this.children.splice(i, 1); c.parentNode = null; return c; }
    remove() { this.parentNode?.removeChild?.(this); }
    contains(n) { let c = n; while (c) { if (c === this) return true; c = c.parentNode; } return false; }
    querySelector(sel) {
      if (!sel || sel === "dialog[open]" || String(sel).includes(":focus") || String(sel).includes(":popover-open")) return null;
      if (sel === ".viewer.chatbg") return byId.get("collie-scroller") || null;
      if (sel === ".collie-top") return byId.get("collie-top") || null;
      if (sel === ".back") return this === vPrefs ? prefsBackBtn : null;
      return getEl("stub:" + this.id + ":" + sel);
    }
    querySelectorAll() { return []; }
    closest(sel) {
      if (sel === ".back" && this._classes.has("back")) return this;
      return null;
    }
    addEventListener(t, fn) { if (!this._listeners.has(t)) this._listeners.set(t, []); this._listeners.get(t).push(fn); }
    removeEventListener() {}
    focus() {}
    blur() {}
    scrollIntoView() {}
    getBoundingClientRect() { return { top: 0, left: 0, right: 200, bottom: 52, width: 200, height: 52 }; }
  }

  const getEl = (id, tag = "DIV") => byId.get(id) || new MiniEl(tag, id);
  const vCollie = getEl("v-collie", "SECTION");
  const collieTop = getEl("collie-top", "HEADER");
  const collieScroller = getEl("collie-scroller", "DIV");
  const superThread = getEl("super-thread", "DIV");
  collieScroller.appendChild(superThread);
  vCollie.appendChild(collieTop);
  vCollie.appendChild(collieScroller);

  const vPrefs = getEl("v-prefs", "SECTION"); vPrefs.hidden = true;
  const prefsBackBtn = new MiniEl("BUTTON", "prefs-back-btn");
  prefsBackBtn.classList.add("icon-btn", "back");
  vPrefs.appendChild(prefsBackBtn);
  const prefsBody = getEl("prefs-body", "DIV");
  vPrefs.appendChild(prefsBody);

  for (const id of [
    "app", "v-auto", "v-devices", "v-ext", "detail", "v-file", "gone", "login",
    "notes-pane", "notes-scrim", "open-notes-btn", "collie-threads-list",
    "super-composer", "super-input", "super-jump", "super-search", "super-empty",
    "super-pending", "pending-wrap", "pending-bar", "pending-list",
    "topic-crumb", "tsb-mob-back", "tsb-title", "toasts", "side-list",
    "nav-collie", "rail-collie", "nav-auto", "rail-auto", "nav-devices", "rail-devices", "nav-prefs", "rail-prefs",
  ]) {
    getEl(id);
  }

  const doc = {
    documentElement: new MiniEl("HTML", "html"),
    head: new MiniEl("HEAD", "head"),
    body: new MiniEl("BODY", "body"),
    hidden: false, visibilityState: "visible", activeElement: null, title: "Collie",
    createElement: (t) => new MiniEl(t),
    createTextNode: (t) => ({ textContent: String(t || "") }),
    getElementById: (id) => getEl(id),
    querySelector: (sel) => {
      if (!sel || sel === "dialog[open]" || String(sel).includes(":focus")) return null;
      if (sel === "#v-prefs .back") return prefsBackBtn;
      if (sel === "#v-collie .viewer.chatbg") return collieScroller;
      if (sel === "#v-collie .collie-top") return collieTop;
      const m = /^#([a-zA-Z0-9_-]+)$/.exec(String(sel));
      if (m) return getEl(m[1]);
      return getEl("stub:" + sel);
    },
    querySelectorAll: () => [],
    addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
    removeEventListener() {},
  };

  const initialHash = opts.initialHash || "#/collie";
  const initialState = opts.initialState || null;
  const histStack = [{ state: initialState, hash: initialHash }];
  let histIdx = 0;
  let historyBackCalls = 0;
  const storage = new Map();

  const ctx = {
    console, Math, Date, JSON, Set, Map, WeakMap, WeakSet, RegExp, Error, TypeError, Promise, Number, String, Boolean, Array, Object, Symbol,
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite, queueMicrotask,
    setTimeout: () => 1, clearTimeout: () => {}, setInterval: () => 1, clearInterval: () => {},
    requestAnimationFrame: (fn) => { fn(Date.now()); return 1; }, cancelAnimationFrame: () => {},
    performance: { now: () => Date.now() },
    innerWidth: 1920, innerHeight: 1080, devicePixelRatio: 1,
    CSS: { escape: (s) => String(s), supports: () => true },
    document: doc,
    location: {
      _hash: initialHash,
      get hash() { return this._hash; },
      set hash(v) {
        const next = String(v || "").startsWith("#") ? String(v) : ("#" + v);
        if (next === this._hash) return;
        histStack.splice(histIdx + 1);
        histStack.push({ state: null, hash: next });
        histIdx = histStack.length - 1;
        this._hash = next;
        for (const fn of (winListeners.get("popstate") || []).slice()) fn({ type: "popstate", state: null });
        for (const fn of (winListeners.get("hashchange") || []).slice()) fn({ type: "hashchange" });
      },
      pathname: "/", search: "", origin: "http://127.0.0.1:18080",
      get href() { return "http://127.0.0.1:18080/" + this._hash; },
    },
    history: {
      get length() { return histStack.length; },
      get state() { return histStack[histIdx]?.state || null; },
      replaceState(st, _t, url) {
        const h = typeof url === "string" && url.includes("#") ? url.slice(url.indexOf("#")) : histStack[histIdx].hash;
        histStack[histIdx] = { state: st || null, hash: h };
        ctx.location._hash = h;
      },
      pushState(st, _t, url) {
        const h = typeof url === "string" && url.includes("#") ? url.slice(url.indexOf("#")) : ctx.location._hash;
        histStack.splice(histIdx + 1);
        histStack.push({ state: st || null, hash: h });
        histIdx = histStack.length - 1;
        ctx.location._hash = h;
      },
      back() {
        historyBackCalls++;
        if (histIdx <= 0) return;
        const prevHash = ctx.location._hash;
        histIdx--;
        const nextHash = histStack[histIdx].hash || "";
        ctx.location._hash = nextHash;
        for (const fn of (winListeners.get("popstate") || []).slice()) fn({ type: "popstate", state: histStack[histIdx].state });
        if (prevHash !== nextHash) {
          for (const fn of (winListeners.get("hashchange") || []).slice()) fn({ type: "hashchange" });
        }
      },
    },
    navigator: { userAgent: "Mozilla/5.0 (Macintosh)", language: "zh-CN", languages: ["zh-CN"] },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    matchMedia: (q) => {
      const s = String(q || "");
      const mMax = /\(max-width:\s*(\d+)px\)/.exec(s);
      const mMin = /\(min-width:\s*(\d+)px\)/.exec(s);
      return {
        matches: mMax ? 1920 <= Number(mMax[1]) : mMin ? 1920 >= Number(mMin[1]) : (s.includes("hover: hover") || s.includes("pointer: fine")),
        addEventListener() {}, addListener() {}, removeEventListener() {},
      };
    },
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    EventSource: class { addEventListener() {} close() {} },
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    addEventListener(t, fn) { if (!winListeners.has(t)) winListeners.set(t, []); winListeners.get(t).push(fn); },
    removeEventListener() {},
    dispatchEvent() {},
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    fetch: async () => ({ ok: true, status: 200, text: async () => JSON.stringify({ ok: true }) }),
  };
  ctx.window = ctx; ctx.self = ctx; ctx.globalThis = ctx;

  vm.createContext(ctx);
  vm.runInContext(i18nSrc, ctx);
  vm.runInContext(cacheSrc, ctx);

  const bootMarker = "  boot();\n})();";
  assert.ok(appSrc.includes(bootMarker), label + ": expected boot() tail");
  const hook = [
    "  globalThis.__P = {",
    "    init: () => {",
    "      cachePreAuth = false;",
    "      localState = { agents: [], shells: [], workspaces: [], panes: [], machines: [], dirs: [], ok: true };",
    "      state = mergedState();",
    "      sup = normSup({",
    "        router: { status: 'idle', alive: true },",
    "        entries: [",
    "          { id: 'e10', role: 'user', text: '分页压测', topic: '订单分页测试', at: '2026-12-30T04:00:00Z' },",
    "          { id: 'e11', role: 'collie', text: '压测已通过', topic: '订单分页测试', re: { entry: 'e10' }, at: '2026-12-30T04:02:00Z' },",
    "        ],",
    "        topics: [",
    "          { root_id: 'e10', latest_id: 'e11', latest_at: '2026-12-30T04:02:00Z', topic: '订单分页测试', title: '订单分页测试', total_count: 2, entry_ids: ['e10', 'e11'] },",
    "        ],",
    "        workers: [], pending: [], todos: [], pinned: [],",
    "      });",
    "      route();",
    "      booted = true;",
    "    },",
    "    getState: () => ({ view, activeThreadRoot, navCur, hash: location.hash, prefsHidden: $('#v-prefs').hidden, theme: prefs.theme(), coat: prefs.coat(), prefsTab }),",
    "    enterTopic: (rootId, anchorId) => enterTopicFilter(rootId, '', anchorId, { defaultBottom: true, immediate: true, _loaded: true }),",
    "    setThemeAndCoat: (t, c) => { store.set('theme', t); store.set('coat', c); applyLook(); },",
    "    setPrefsTab: (tab) => setPrefsTab(tab),",
    "  };",
    "})();",
  ].join("\n");
  vm.runInContext(appSrc.replace(bootMarker, hook), ctx, { filename: label });

  const clickPrefsBack = () => {
    const ev = { target: prefsBackBtn, defaultPrevented: false, button: 0, preventDefault() { this.defaultPrevented = true; } };
    for (const fn of (docListeners.get("click") || []).slice()) fn(ev);
    return ev;
  };

  return {
    P: ctx.__P,
    ctx,
    clickPrefsBack,
    getHistoryBackCalls: () => historyBackCalls,
    getHistStack: () => histStack,
  };
}

for (const [label, appSrc] of [["web/app.js", webJS], ["docs/demo/app.js", demoJS]]) {
  // Case 1: Desktop Topic -> #/prefs -> change theme/coat/tab -> click #v-prefs .back -> returns to exact topic
  {
    const H = makeHarness(label + " [topic->prefs->back]", appSrc, { initialHash: "#/collie" });
    H.P.init();
    H.P.enterTopic("e10", "e11");
    assert.equal(H.P.getState().activeThreadRoot, "e10", label + ": entered topic e10");
    assert.equal(H.P.getState().hash, "#/collie?topic=e10", label + ": topic hash synced");

    H.ctx.location.hash = "#/prefs";
    assert.equal(H.P.getState().view, "prefs", label + ": navigated to prefs");
    assert.equal(H.P.getState().prefsHidden, false, label + ": #v-prefs is visible");
    assert.equal(H.P.getState().navCur, 1, label + ": navCur incremented to 1");

    // Change preferences & switch tabs inside prefs
    H.P.setThemeAndCoat("dark", "shiba");
    H.P.setPrefsTab("appearance");
    H.P.setPrefsTab("notify");
    assert.equal(H.P.getState().navCur, 1, label + ": switching prefs tabs keeps navCur at 1");

    const ev = H.clickPrefsBack();
    assert.equal(ev.defaultPrevented, true, label + ": clicking #v-prefs .back prevents default");
    assert.equal(H.getHistoryBackCalls(), 1, label + ": uses history.back() to return along original route");
    const st = H.P.getState();
    assert.equal(st.view, "collie", label + ": returned to collie view");
    assert.equal(st.prefsHidden, true, label + ": #v-prefs hidden after return");
    assert.equal(st.hash, "#/collie?topic=e10", label + ": hash restored to exact topic");
    assert.equal(st.activeThreadRoot, "e10", label + ": activeThreadRoot restored to e10");
    assert.equal(st.theme, "dark", label + ": theme preference preserved after back");
    assert.equal(st.coat, "shiba", label + ": coat preference preserved after back");
  }

  // Case 2: Desktop Main Chat -> #/prefs -> click #v-prefs .back -> returns to #/collie main chat
  {
    const H = makeHarness(label + " [main->prefs->back]", appSrc, { initialHash: "#/collie" });
    H.P.init();
    H.ctx.location.hash = "#/prefs";
    assert.equal(H.P.getState().view, "prefs", label + ": navigated to prefs from main chat");
    H.clickPrefsBack();
    assert.equal(H.getHistoryBackCalls(), 1, label + ": returns via history.back()");
    assert.equal(H.P.getState().view, "collie", label + ": returned to main chat");
    assert.equal(H.P.getState().activeThreadRoot, null, label + ": stays in main chat with no topic filter");
  }

  // Case 3: Direct #/prefs load with no history stack -> click #v-prefs .back -> graceful fallback to #/collie
  {
    const H = makeHarness(label + " [direct-prefs->back]", appSrc, { initialHash: "#/prefs" });
    H.P.init();
    assert.equal(H.P.getState().view, "prefs", label + ": booted directly into prefs");
    assert.equal(H.P.getState().navCur, 0, label + ": direct prefs starts with navCur 0");
    H.clickPrefsBack();
    assert.equal(H.getHistoryBackCalls(), 0, label + ": direct prefs must NOT call no-op history.back()");
    const st = H.P.getState();
    assert.equal(st.hash, "#/collie", label + ": direct prefs falls back cleanly to #/collie");
    assert.equal(st.view, "collie", label + ": view switches to collie");
    assert.equal(st.prefsHidden, true, label + ": #v-prefs hides on fallback");
  }

  // Case 4: Single-entry history with stale collieIdx > 0 (e.g. duplicated tab) -> graceful fallback to #/collie
  {
    const H = makeHarness(label + " [stale-idx-single-history->back]", appSrc, {
      initialHash: "#/prefs",
      initialState: { collieIdx: 3 },
    });
    H.P.init();
    assert.equal(H.P.getState().view, "prefs", label + ": booted into prefs with stale state");
    H.clickPrefsBack();
    assert.equal(H.getHistoryBackCalls(), 0, label + ": history.length <= 1 skips dead history.back()");
    assert.equal(H.P.getState().hash, "#/collie", label + ": falls back cleanly to #/collie");
    assert.equal(H.P.getState().view, "collie", label + ": view switches to collie");
  }
}

console.log("ALL_PREFS_DESKTOP_BACK_TESTS_OK");
`

	out, err := runNodeScript(t, ".", script, appJSPath, appCSSPath)
	if err != nil {
		t.Fatalf("prefs desktop back test failed: %v\n%s", err, out)
	}
}
