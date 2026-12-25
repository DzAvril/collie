package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestThinkingRowNoJitter verifies all root-cause guards that eliminate vertical
// bounce / reverse jitter and stale busy states on #super-working transitions:
//  1. Local-send -> SSE handoff continuity (1200ms grace across say-entry -> SSE gap,
//     SSE-before-POST TTL convergence in ackSuperLocalSend, 0ms clear on failed send,
//     and 0ms clear on first-turn empty-chat rapid reply when baseCollieId === "").
//  2. Queued/waking -> transient working/starting/waiting handoff anti-flicker hold.
//  3. Off-view expiry (1200ms handoff & 350ms hide timer while away from #/collie)
//     clears stale busy state and invalidates computeSuperFastSig so returning to
//     #/collie never freezes #super-working via canSkipSuperRender.
//  4. Near-bottom playWorkingEnterFlip full dy coverage (no frame-0 snap at dist<=AT_BOTTOM_PX)
//     and child-only #super-working translation for both positive and negative dy.
//  5. Runtime superScrollRAF !isSuperRowFlipActive() guard, pre-scroll syncComposerSuggest
//     ordering, and preserved reconcileFloatingRefSuggest() in renderSuper finally.
//  6. Single-line ellipsis CSS lock for active thinking phrases and mobile 0px padding
//     parity including silent-ack is-ack-collapsing specificity.
func TestThinkingRowNoJitter(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "app.js")

	// CSS structural invariants across both web/ and docs/demo/.
	webCSS := string(AppCSS())
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	demoCSS := string(demoCSSBytes)

	for _, cssPair := range []struct {
		label string
		src   string
	}{
		{"web/app.css", webCSS},
		{"docs/demo/app.css", demoCSS},
	} {
		for _, want := range []string{
			".working-row.say:is(.working, .starting, .is-ack-flash) .wk-wrap",
			"flex-wrap: nowrap",
			".working-row.say:is(.working, .starting, .is-ack-flash) .wk-t",
			"text-overflow: ellipsis",
			"white-space: nowrap",
			"#v-collie > .viewer.chatbg > #super-thread:has(+ .working-row:not([hidden]):not(.is-ack-collapsing))",
			"padding-bottom: 22px",
			"#v-collie > .viewer.chatbg > #super-thread:has(+ .working-row.is-ack-collapsing)",
			"padding-bottom: 52px",
		} {
			if !strings.Contains(cssPair.src, want) {
				t.Fatalf("%s missing expected anti-jitter CSS rule %q", cssPair.label, want)
			}
		}
		// Keep slow/stuck/blocked working rows wrappable so action buttons never clip.
		if strings.Contains(cssPair.src, ".is-health-stuck) .wk-t") || strings.Contains(cssPair.src, ".is-blocked-term) .wk-t") {
			t.Fatalf("%s must keep health/blocked working rows wrappable", cssPair.label)
		}
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const webAppSrc = fs.readFileSync(process.argv[1], "utf8");
const demoAppSrc = fs.readFileSync(process.argv[2], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");

async function runSuite(label, appSrc) {
  // Static ordering guards on rendered bundle.
  assert.ok(
    appSrc.includes("&& !isSuperRowFlipActive()"),
    label + ": applySuperBottomOrRevealScroll superScrollRAF must guard with !isSuperRowFlipActive()",
  );
  const renderSuperStart = appSrc.indexOf("function renderSuper(opts)");
  assert.ok(renderSuperStart > 0, label + ": expected function renderSuper(opts)");
  const renderSuperBody = appSrc.slice(renderSuperStart, renderSuperStart + 14000);
  const fastPathIdx = renderSuperBody.indexOf("const sgMut = syncComposerSuggest(sgCtx);");
  const reconcileIdx = renderSuperBody.indexOf("reconcileSuperScroll(scroller, box,");
  assert.ok(
    fastPathIdx > 0 && reconcileIdx > fastPathIdx,
    label + ": syncComposerSuggest(sgCtx) must run before reconcileSuperScroll inside renderSuper",
  );
  const finallyIdx = renderSuperBody.indexOf("playWorkingEnterFlip(box, scroller, wk, wkEnterSnap)");
  const finallyTail = finallyIdx > 0 ? renderSuperBody.slice(finallyIdx, finallyIdx + 1000) : "";
  assert.equal(
    finallyTail.includes("syncComposerSuggest(sgCtx)"),
    false,
    label + ": renderSuper finally block must not mutate composer suggest after FLIP",
  );
  assert.equal(
    finallyTail.includes("reconcileFloatingRefSuggest()"),
    true,
    label + ": renderSuper finally block must preserve reconcileFloatingRefSuggest()",
  );

  let fakeNow = Date.parse("2026-12-26T00:00:00Z");
  let nextTimerId = 1;
  const timers = new Map();
  const realSetTimeout = (fn, ms = 0) => {
    const id = nextTimerId++;
    timers.set(id, { id, fn, at: fakeNow + Math.max(0, Number(ms) || 0), delay: Math.max(0, Number(ms) || 0) });
    return id;
  };
  const realClearTimeout = (id) => { timers.delete(id); };
  const advanceMs = (ms) => {
    const target = fakeNow + ms;
    while (true) {
      let earliest = null;
      for (const item of timers.values()) {
        if (item.at <= target && (!earliest || item.at < earliest.at || (item.at === earliest.at && item.id < earliest.id))) {
          earliest = item;
        }
      }
      if (!earliest) break;
      timers.delete(earliest.id);
      fakeNow = earliest.at;
      earliest.fn();
    }
    fakeNow = target;
  };

  let deferRAF = false;
  let nextRafId = 1;
  const pendingRAFs = new Map();
  const flushRAFs = () => {
    const batch = [...pendingRAFs.entries()];
    pendingRAFs.clear();
    for (const [, fn] of batch) fn(fakeNow);
  };

  function makeClassList(el) {
    const set = new Set();
    const sync = () => { el._className = [...set].join(" "); };
    return {
      _setFromString(s) { set.clear(); for (const c of String(s || "").trim().split(/\s+/)) if (c) set.add(c); sync(); },
      add: (...cs) => { for (const c of cs) if (c) set.add(c); sync(); },
      remove: (...cs) => { for (const c of cs) if (c) set.delete(c); sync(); },
      toggle: (c, f) => { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); sync(); return on; },
      contains: (c) => set.has(c),
      toString: () => [...set].join(" "),
    };
  }
  function parseHtmlInto(parent, html) {
    parent.children = [];
    parent._textOnly = "";
    const src = String(html || "");
    const tokRe = /(<\/?[a-zA-Z][a-zA-Z0-9-]*(?:[^>"']|"[^"]*"|'[^']*')*\/?>)|([^<]+)/g;
    const stack = [parent];
    let m;
    while ((m = tokRe.exec(src))) {
      if (m[2] !== undefined) {
        const cur = stack[stack.length - 1];
        if (cur && cur.children.length === 0) cur._textOnly = (cur._textOnly || "") + m[2];
        continue;
      }
      const hm = m[1].match(/^<(\/?)([a-zA-Z][a-zA-Z0-9-]*)([\s\S]*?)(\/?)>$/);
      if (!hm) continue;
      const isClose = hm[1] === "/", tag = hm[2].toUpperCase(), attrStr = hm[3] || "";
      const isSelfClose = hm[4] === "/" || tag === "IMG" || tag === "INPUT" || tag === "BR" || tag === "HR" || tag === "PATH" || tag === "CIRCLE";
      if (isClose) { if (stack.length > 1) stack.pop(); continue; }
      const node = makeEl("", tag);
      const attrRe = /([a-zA-Z0-9:-]+)(?:="([^"]*)")?/g;
      let am;
      while ((am = attrRe.exec(attrStr))) node.setAttribute(am[1], am[2] !== undefined ? am[2] : "");
      stack[stack.length - 1].appendChild(node);
      if (!isSelfClose) stack.push(node);
    }
  }
  function matchesSimple(node, sel) {
    if (!node || !sel) return false;
    for (const raw of sel.split(",")) {
      const part = raw.trim().replace(/^:scope\s*>\s*/, "");
      if (!part) continue;
      const tokens = part.split(/\s+/).filter(Boolean);
      const leaf = tokens[tokens.length - 1];
      let ok = true, rest = leaf;
      rest = rest.replace(/\[[^\]]+\]/g, "");
      const idM = rest.match(/#([a-zA-Z0-9_-]+)/);
      if (idM) { if (node.id !== idM[1]) ok = false; rest = rest.replace(idM[0], ""); }
      const clss = rest.match(/\.[a-zA-Z0-9_-]+/g) || [];
      for (const cm of clss) { if (!node.classList?.contains(cm.slice(1))) ok = false; rest = rest.replace(cm, ""); }
      if (rest && rest !== "*" && node.tagName !== rest.toUpperCase()) ok = false;
      if (ok) return true;
    }
    return false;
  }
  function walk(root, pred) {
    for (const ch of root.children || []) {
      if (pred(ch)) return ch;
      const hit = walk(ch, pred);
      if (hit) return hit;
    }
    return null;
  }
  function setParent(ch, p) {
    Object.defineProperty(ch, "parentElement", { value: p, writable: true, configurable: true, enumerable: false });
    Object.defineProperty(ch, "parentNode", { value: p, writable: true, configurable: true, enumerable: false });
  }
  let rectProvider = null;
  function makeEl(id = "", tagName = "DIV") {
    const attrs = new Map(), styles = new Map();
    const el = {
      id, tagName, nodeType: 1, _className: "", _textOnly: "", _scrollHeightOverride: null,
      value: "", hidden: false, disabled: false, title: "", href: "",
      dataset: {}, children: [],
      scrollTop: 0, clientHeight: 720, scrollWidth: 640, clientWidth: 640, offsetWidth: 640, offsetHeight: 40,
      style: {
        transform: "", opacity: "", transition: "", overflow: "", overflowY: "", overflowAnchor: "", willChange: "",
        setProperty(k, v) { styles.set(k, String(v)); },
        getPropertyValue(k) { return styles.get(k) || ""; },
        removeProperty(k) { styles.delete(k); },
      },
      get childNodes() { return el.children; },
      get childElementCount() { return el.children.length; },
      get scrollHeight() {
        if (typeof el._scrollHeightOverride === "number") return el._scrollHeightOverride;
        return Math.max(el.clientHeight, (el.children.length || 1) * 120);
      },
      set scrollHeight(v) { el._scrollHeightOverride = v; },
      get isConnected() { return true; },
      get firstElementChild() { return el.children[0] || null; },
      get firstChild() { return el.children[0] || null; },
      get lastElementChild() { return el.children[el.children.length - 1] || null; },
      get previousElementSibling() {
        const kids = el.parentElement?.children;
        if (!kids) return null;
        const idx = kids.indexOf(el);
        return idx > 0 ? kids[idx - 1] : null;
      },
      get nextElementSibling() {
        const kids = el.parentElement?.children;
        if (!kids) return null;
        const idx = kids.indexOf(el);
        return idx >= 0 && idx + 1 < kids.length ? kids[idx + 1] : null;
      },
      get className() { return el._className; },
      set className(v) { el.classList._setFromString(v); },
      get textContent() { return el.children.length ? el.children.map((c) => c.textContent).join("") : (el._textOnly || ""); },
      set textContent(v) { el.children = []; el._textOnly = String(v ?? ""); },
      get innerHTML() { return el.children.length ? el.children.map((c) => c.outerHTML).join("") : (el._textOnly || ""); },
      set innerHTML(v) { parseHtmlInto(el, v); },
      get content() { return el.tagName === "TEMPLATE" ? { children: el.children, childNodes: el.children, get firstElementChild() { return el.children[0] || null; } } : (el._metaContent || ""); },
      set content(v) { el._metaContent = String(v ?? ""); },
      appendChild(child) {
        if (!child) return child;
        if (child.tagName === "FRAGMENT") { for (const sub of [...child.children]) el.appendChild(sub); return child; }
        if (child.parentElement) child.parentElement.removeChild(child);
        setParent(child, el);
        el.children.push(child);
        return child;
      },
      append(...nodes) { for (const n of nodes) if (n && typeof n === "object") el.appendChild(n); },
      insertBefore(child, ref) {
        if (!child) return child;
        if (child.parentElement) child.parentElement.removeChild(child);
        setParent(child, el);
        const idx = ref ? el.children.indexOf(ref) : -1;
        if (idx >= 0) el.children.splice(idx, 0, child); else el.children.push(child);
        return child;
      },
      removeChild(child) { const idx = el.children.indexOf(child); if (idx >= 0) { el.children.splice(idx, 1); setParent(child, null); } return child; },
      replaceChild(next, old) {
        const idx = el.children.indexOf(old);
        if (idx < 0) return old;
        if (next.parentElement) next.parentElement.removeChild(next);
        setParent(next, el); setParent(old, null);
        el.children[idx] = next;
        return old;
      },
      remove() { if (el.parentElement) el.parentElement.removeChild(el); },
      replaceChildren(...nodes) { for (const c of [...el.children]) setParent(c, null); el.children = []; el._textOnly = ""; for (const n of nodes) if (n && typeof n === "object") el.appendChild(n); },
      setAttribute(k, v) {
        const val = String(v ?? "");
        attrs.set(k, val);
        if (k === "id") el.id = val;
        else if (k === "class") el.classList._setFromString(val);
        else if (k === "hidden") el.hidden = true;
        else if (k.startsWith("data-")) el.dataset[k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = val;
      },
      getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
      hasAttribute(k) { return attrs.has(k); },
      removeAttribute(k) { attrs.delete(k); if (k === "hidden") el.hidden = false; },
      addEventListener() {}, removeEventListener() {},
      closest(sel) { let cur = el; while (cur) { if (matchesSimple(cur, sel)) return cur; cur = cur.parentElement; } return null; },
      matches(sel) { return matchesSimple(el, sel); },
      querySelector(sel) { return walk(el, (n) => matchesSimple(n, sel)); },
      querySelectorAll(sel) { const out = []; (function collect(r) { for (const c of r.children || []) { if (matchesSimple(c, sel)) out.push(c); collect(c); } })(el); return out; },
      focus() {}, blur() {}, scrollIntoView() {},
      scrollTo(opts) {
        if (typeof opts === "object" && opts && typeof opts.top === "number") el.scrollTop = opts.top;
      },
      getBoundingClientRect() {
        if (rectProvider) {
          const r = rectProvider(el);
          if (r) return r;
        }
        return { top: 0, bottom: 40, left: 0, right: 640, width: 640, height: 40 };
      },
    };
    el.classList = makeClassList(el);
    setParent(el, null);
    return el;
  }

  const els = new Map();
  const getEl = (sel) => {
    const k = String(sel || "");
    if (!els.has(k)) els.set(k, makeEl(k.startsWith("#") ? k.slice(1) : "", k === "#super-input" ? "TEXTAREA" : "DIV"));
    return els.get(k);
  };
  const body = makeEl("body", "BODY"), htmlEl = makeEl("html", "HTML");
  htmlEl.appendChild(body);
  const vCollie = getEl("#v-collie"), scroller = makeEl("super-scroller", "DIV");
  const superThread = getEl("#super-thread"), wkEl = getEl("#super-working");
  const routerStatusEl = getEl("#router-status");
  wkEl.hidden = true;
  getEl("#login").hidden = true;
  getEl("#app").hidden = false;
  getEl("#file-view").hidden = true;
  getEl("#super-jump").hidden = true;
  scroller.appendChild(superThread);
  scroller.appendChild(wkEl);
  vCollie.appendChild(scroller);
  body.appendChild(vCollie);

  let sayDeferred = null;
  let saySeq = 100;
  const ls = new Map([["collie.lang", JSON.stringify("zh")]]);
  const DateShim = class extends Date {
    constructor(...args) { super(...(args.length ? args : [fakeNow])); }
    static now() { return fakeNow; }
  };
  const sandbox = {
    console, Math, JSON, Array, Object, String, Number, Boolean, RegExp, Map, Set, WeakMap, WeakSet, Promise, Error, Symbol,
    Date: DateShim,
    parseInt, parseFloat, isNaN, isFinite, encodeURIComponent, decodeURIComponent, URL, URLSearchParams,
    setTimeout: realSetTimeout, clearTimeout: realClearTimeout, setInterval: () => 0, clearInterval() {},
    requestAnimationFrame: (fn) => {
      if (deferRAF) {
        const id = nextRafId++;
        pendingRAFs.set(id, fn);
        return id;
      }
      fn(fakeNow);
      return 0;
    },
    cancelAnimationFrame: (id) => { pendingRAFs.delete(id); },
    performance: { now: () => fakeNow },
    CSS: { escape: (s) => String(s), supports: () => false },
    localStorage: { getItem: (k) => (ls.has(k) ? ls.get(k) : null), setItem: (k, v) => ls.set(k, String(v)), removeItem: (k) => ls.delete(k) },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    navigator: { language: "zh-CN", languages: ["zh-CN"], clipboard: { writeText: async () => {} } },
    location: { hash: "#/collie", href: "http://127.0.0.1:18080/#/collie", origin: "http://127.0.0.1:18080", pathname: "/", search: "", protocol: "http:", host: "127.0.0.1:18080" },
    history: { replaceState(_, __, url) { const i = String(url || "").indexOf("#"); sandbox.location.hash = i >= 0 ? String(url).slice(i) : ""; }, pushState() {} },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    EventSource: class { close() {} addEventListener() {} },
    AbortController: globalThis.AbortController,
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    getComputedStyle: (el) => ({ transform: el?.style?.transform || "none", getPropertyValue: () => "" }),
    requestIdleCallback: (fn) => realSetTimeout(() => fn({ didTimeout: false, timeRemaining: () => 50 }), 0),
    cancelIdleCallback: realClearTimeout,
    Node: { ELEMENT_NODE: 1, TEXT_NODE: 3 },
    HTMLDialogElement: { prototype: {} },
    fetch: async (url) => {
      const u = String(url || "");
      if (u.startsWith("/api/super/say")) {
        if (sayDeferred) { const p = sayDeferred.promise; sayDeferred = null; return p; }
        const eid = "e" + (++saySeq);
        return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ entry: eid, trigger: "t" + saySeq }), text: async () => JSON.stringify({ entry: eid, trigger: "t" + saySeq }) };
      }
      return { ok: true, status: 200, headers: { get: () => "application/json" }, json: async () => ({ ok: true }), text: async () => '{"ok":true}' };
    },
    document: {
      documentElement: htmlEl, body, head: makeEl("head", "HEAD"),
      hidden: false, visibilityState: "visible", title: "Collie", activeElement: null,
      getElementById: (id) => getEl("#" + id),
      querySelector: (sel) => {
        if (sel === "#re-draft button") return getEl("#re-draft-btn");
        if (sel.startsWith("#") && !sel.includes(" ") && !sel.includes(",")) return getEl(sel);
        return walk(body, (n) => matchesSimple(n, sel));
      },
      querySelectorAll: (sel) => {
        const out = [];
        (function collect(r) { for (const c of r.children || []) { if (matchesSimple(c, sel)) out.push(c); collect(c); } })(body);
        return out;
      },
      createElement: (tag) => makeEl("", String(tag || "DIV").toUpperCase()),
      createTextNode: (t) => ({ nodeType: 3, textContent: String(t ?? "") }),
      createDocumentFragment: () => makeEl("frag", "FRAGMENT"),
      addEventListener() {}, removeEventListener() {},
    },
    addEventListener() {}, removeEventListener() {}, dispatchEvent() { return true; },
    innerWidth: 1280, innerHeight: 860,
  };
  sandbox.window = sandbox;
  sandbox.globalThis = sandbox;

  const hook = [
    "globalThis.__T = {",
    "  setSup: (s) => { sup = normSup(s); liveSuperSynced = true; hydratedFromCache = false; unreadAnchorApplied = true; renderSuper({ immediate: true }); },",
    "  resetFreshEmpty: () => { superLastCollieId = ''; superBusyShown = null; clearSuperLocalSend(); sup = normSup({ entries: [], router: { alive: true, kind: 'claude', status: 'idle' }, workers: [], pending: [], pinned: [] }); liveSuperSynced = true; hydratedFromCache = false; unreadAnchorApplied = true; renderSuper({ immediate: true }); },",
    "  applyLiveSuper, renderSuper, sendSuper,",
    "  playWorkingEnterFlip, appendWorkingFlipTargets, clearSuperFlipMarks, isSuperRowFlipActive,",
    "  applySuperBottomOrRevealScroll, computeSuperFastSig, setCollieParked,",
    "  setView: (v) => { view = v; },",
    "  getLastSuperFastSig: () => lastSuperFastSig,",
    "  getLocalSend: () => superLocalSend,",
    "  getSuperBusyShown: () => superBusyShown,",
    "};",
  ].join("\n");
  const idx = appSrc.lastIndexOf("})();");
  assert.ok(idx > 0, label + ": IIFE tail found");
  const ctx = vm.createContext(sandbox);
  vm.runInContext(i18nSrc, ctx);
  vm.runInContext(cacheSrc, ctx);
  vm.runInContext(appSrc.slice(0, idx) + hook + appSrc.slice(idx), ctx, { filename: label });
  const T = sandbox.__T;
  sandbox.CollieI18n.setLang("zh");
  T.setView("collie");

  const makeSnap = (router, extra = {}) => ({
    entries: extra.entries !== undefined ? extra.entries : [
      { id: "e1", role: "user", text: "Hello", at: "2026-12-26T00:00:00Z" },
      { id: "e2", role: "collie", text: "Hi there, ready to help.", at: "2026-12-26T00:00:01Z" },
    ],
    router: { alive: true, kind: "claude", status: "idle", ...router },
    workers: [], pending: [], pinned: [], paused: false,
    topics: extra.topics || [],
    threads: extra.threads || [],
    msg_states: extra.msg_states || {},
    ...extra,
  });

  // ── 1d. P1 #1: Brand-new empty chat (baseCollieId === "") rapid reply clears in 0ms! ──
  T.resetFreshEmpty();
  assert.equal(wkEl.hidden, true, label + "/1d: empty chat starts idle hidden");
  let resolveFirstTurn;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveFirstTurn = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e1" }),
        text: async () => '{"ok":true,"entry":"e1"}',
      });
    }),
  };
  const firstP = T.sendSuper("第一轮新会话秒回测试", null, false, "cid-first-turn");
  assert.equal(wkEl.hidden, false, label + "/1d: first-turn send mounts #super-working at 0ms");
  assert.equal(T.getLocalSend()?.baseCollieId, "", label + "/1d: empty chat has empty baseCollieId");
  resolveFirstTurn();
  await firstP;
  const firstTurnReplied = [
    { id: "e1", role: "user", text: "第一轮新会话秒回测试", client_msg_id: "cid-first-turn", at: "2026-12-26T00:00:01Z" },
    { id: "e2", role: "collie", text: "收到，已经处理完成。", re: { entry: "e1" }, at: "2026-12-26T00:00:02Z" },
  ];
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: true, queued_chat: false }, { entries: firstTurnReplied }));
  assert.equal(T.getLocalSend(), null, label + "/1d: first-turn rapid reply must clear superLocalSend immediately (no 1200ms linger)");
  assert.equal(wkEl.hidden, true, label + "/1d: first-turn rapid reply must hide #super-working at 0ms");

  // Also test empty chat rapid reply even when router snapshot still reports working + replied:false.
  T.resetFreshEmpty();
  let resolveFirstTurn2;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveFirstTurn2 = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e1" }),
        text: async () => '{"ok":true,"entry":"e1"}',
      });
    }),
  };
  const firstP2 = T.sendSuper("第一轮 working+replied:false 秒回", null, false, "cid-first-turn-2");
  assert.equal(wkEl.hidden, false, label + "/1d-ii: mounted optimistically");
  resolveFirstTurn2();
  await firstP2;
  T.applyLiveSuper(makeSnap({ status: "working", turn_kind: "", replied: false, queued_chat: false }, { entries: firstTurnReplied }));
  assert.equal(T.getLocalSend(), null, label + "/1d-ii: clears superLocalSend immediately");
  assert.equal(wkEl.hidden, true, label + "/1d-ii: first-turn Collie reply clears #super-working at 0ms even without replied:true");

  // ── 1a. S13a: User sends -> POST returns e3 -> SSE echoes e3 BEFORE queued_chat/working -> NO drop/remount bounce! ──
  const baseEntries = [
    { id: "e1", role: "user", text: "Hello", at: "2026-12-26T00:00:00Z" },
    { id: "e2", role: "collie", text: "Hi there, ready to help.", at: "2026-12-26T00:00:01Z" },
  ];
  T.setSup(makeSnap({ status: "idle", replied: true }, { entries: baseEntries }));
  assert.equal(wkEl.hidden, true, label + "/1a: idle starts hidden");
  let resolveSay1;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveSay1 = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e3" }),
        text: async () => '{"ok":true,"entry":"e3"}',
      });
    }),
  };
  const sendP1 = T.sendSuper("检查底部思考行衔接", null, false, "cid-s13a");
  assert.equal(wkEl.hidden, false, label + "/1a: #super-working mounts at 0ms on send");
  resolveSay1();
  await sendP1;
  const entriesWithE3 = [...baseEntries, { id: "e3", role: "user", text: "检查底部思考行衔接", client_msg_id: "cid-s13a", at: "2026-12-26T00:00:02Z" }];
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE3 }));
  assert.equal(wkEl.hidden, false, label + "/1a: #super-working stays mounted across say-entry -> SSE gap");
  assert.equal(T.getLocalSend()?.handoffArmed, true, label + "/1a: handoff grace timer armed");
  advanceMs(160);
  T.applyLiveSuper(makeSnap({ status: "working", turn_kind: "chat", replied: false, queued_chat: false }, { entries: entriesWithE3 }));
  assert.equal(wkEl.hidden, false, label + "/1a: #super-working stays mounted on working+chat arrival");
  advanceMs(200);
  assert.equal(T.getSuperBusyShown()?.phase, "working", label + "/1a: promoted to working phase");
  const entriesWithE4 = [...entriesWithE3, { id: "e4", role: "collie", text: "已完成排查。", re: { entry: "e3" }, at: "2026-12-26T00:00:04Z" }];
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: true, queued_chat: false }, { entries: entriesWithE4 }));
  assert.equal(wkEl.hidden, true, label + "/1a: Collie reply hides #super-working in 0ms");

  // ── 1b. Handoff grace auto-expires cleanly if router never enters working ──
  let resolveSay2;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveSay2 = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e5" }),
        text: async () => '{"ok":true,"entry":"e5"}',
      });
    }),
  };
  const sendP2 = T.sendSuper("验证超时兜底", null, false, "cid-s13-exp");
  assert.equal(wkEl.hidden, false, label + "/1b: mounted on send");
  resolveSay2();
  await sendP2;
  const entriesWithE5 = [...entriesWithE4, { id: "e5", role: "user", text: "验证超时兜底", client_msg_id: "cid-s13-exp", at: "2026-12-26T00:00:05Z" }];
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE5 }));
  assert.equal(wkEl.hidden, false, label + "/1b: held during handoff window");
  advanceMs(1250);
  assert.equal(wkEl.hidden, true, label + "/1b: handoff grace expires cleanly at 1200ms");

  // ── 1e. P2 #1: SSE arrives BEFORE POST /api/super/say returns -> ackSuperLocalSend converges 5000ms TTL to 1200ms ──
  let resolveSayEarly;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveSayEarly = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e6" }),
        text: async () => '{"ok":true,"entry":"e6"}',
      });
    }),
  };
  const sendPEarly = T.sendSuper("验证 SSE 早于 POST 返回收敛 TTL", null, false, "cid-sse-first");
  assert.equal(wkEl.hidden, false, label + "/1e: mounted on send");
  const entriesWithE6 = [...entriesWithE5, { id: "e6", role: "user", text: "验证 SSE 早于 POST 返回收敛 TTL", client_msg_id: "cid-sse-first", at: "2026-12-26T00:00:06Z" }];
  // SSE lands before POST resolves -> entryId still unknown, so handoff not armed yet.
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE6 }));
  assert.equal(Boolean(T.getLocalSend()?.handoffArmed), false, label + "/1e: handoff not armed before POST ack");
  // POST now resolves with e6 -> ackSuperLocalSend sees e6 already in sup.entries and tightens 5000ms -> 1200ms!
  resolveSayEarly();
  await sendPEarly;
  assert.equal(T.getLocalSend()?.handoffArmed, true, label + "/1e: ackSuperLocalSend immediately arms 1200ms handoff when entry already in sup.entries");
  advanceMs(1250);
  assert.equal(T.getLocalSend(), null, label + "/1e: converged 1200ms handoff expires cleanly (does not wait 5000ms)");
  assert.equal(wkEl.hidden, true, label + "/1e: #super-working hides at 1200ms");

  // ── 1c. Failed POST /api/super/say cancels local send and hides #super-working at 0ms ──
  let rejectSay3;
  sayDeferred = {
    promise: new Promise((_, rej) => { rejectSay3 = () => rej(new Error("network down")); }),
  };
  const sendP3 = T.sendSuper("验证失败即刻回退", null, false, "cid-s13-fail").catch(() => {});
  assert.equal(wkEl.hidden, false, label + "/1c: mounted optimistically on send");
  rejectSay3();
  await sendP3;
  assert.equal(wkEl.hidden, true, label + "/1c: failed send hides #super-working at 0ms without 350ms linger");

  // ── 2. S13b: queued_chat -> transient status="waiting" empty turn_kind -> working+chat holds cleanly ──
  T.setSup(makeSnap({ status: "idle", queued_chat: true }, { entries: entriesWithE6 }));
  assert.equal(wkEl.hidden, false, label + "/2: queued_chat shows #super-working");
  T.applyLiveSuper(makeSnap({ status: "waiting", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE6 }));
  assert.equal(wkEl.hidden, false, label + "/2: transient waiting gap holds #super-working via wasQueuedHandoff");
  advanceMs(100);
  T.applyLiveSuper(makeSnap({ status: "working", turn_kind: "chat", replied: false, queued_chat: false }, { entries: entriesWithE6 }));
  assert.equal(wkEl.hidden, false, label + "/2: working+chat continues seamlessly");
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: true, queued_chat: false }, { entries: entriesWithE6 }));
  assert.equal(wkEl.hidden, true, label + "/2: replied clears immediately");

  // ── 3a. P1 #2: Off-view expiry of 1200ms handoff timer while away from #/collie clears state & invalidates fast-sig ──
  let resolveSayOff;
  sayDeferred = {
    promise: new Promise((res) => {
      resolveSayOff = () => res({
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true, entry: "e7" }),
        text: async () => '{"ok":true,"entry":"e7"}',
      });
    }),
  };
  const sendPOff = T.sendSuper("离页期间 1200ms 宽限到期", null, false, "cid-off-handoff");
  resolveSayOff();
  await sendPOff;
  const entriesWithE7 = [...entriesWithE6, { id: "e7", role: "user", text: "离页期间 1200ms 宽限到期", client_msg_id: "cid-off-handoff", at: "2026-12-26T00:00:07Z" }];
  T.applyLiveSuper(makeSnap({ status: "idle", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE7 }));
  assert.equal(wkEl.hidden, false, label + "/3a: #super-working visible before leaving #/collie");
  const sigBeforeLeaveHandoff = T.getLastSuperFastSig();
  // User navigates away to #/auto and #v-collie is parked.
  T.setView("auto");
  T.setCollieParked(true);
  advanceMs(1250);
  assert.equal(T.getLocalSend(), null, label + "/3a: localSend cleared off-view on expiry");
  assert.equal(T.getSuperBusyShown(), null, label + "/3a: superBusyShown cleared off-view on expiry");
  assert.equal(wkEl.hidden, true, label + "/3a: #super-working hidden off-view on expiry");
  assert.equal(routerStatusEl.hidden, false, label + "/3a: #router-status restored off-view");
  assert.notEqual(
    T.computeSuperFastSig(entriesWithE7),
    sigBeforeLeaveHandoff,
    label + "/3a: computeSuperFastSig must invalidate parked canSkipSuperRender on return to #/collie",
  );
  // Return to #/collie -> renderSuper runs and keeps wk hidden.
  T.setView("collie");
  T.setCollieParked(false);
  T.renderSuper();
  assert.equal(wkEl.hidden, true, label + "/3a: returning to #/collie stays cleanly hidden");

  // ── 3b. P1 #2: Off-view expiry of 350ms superBusyHideTimer clears state & invalidates fast-sig ──
  T.setSup(makeSnap({ status: "idle", queued_chat: true }, { entries: entriesWithE7 }));
  assert.equal(wkEl.hidden, false, label + "/3b: queued_chat shows #super-working");
  T.applyLiveSuper(makeSnap({ status: "waiting", turn_kind: "", replied: false, queued_chat: false }, { entries: entriesWithE7 }));
  assert.equal(wkEl.hidden, false, label + "/3b: 350ms anti-flicker hold active before leaving");
  const sigBeforeLeaveHide = T.getLastSuperFastSig();
  T.setView("devices");
  T.setCollieParked(true);
  advanceMs(400);
  assert.equal(T.getSuperBusyShown(), null, label + "/3b: 350ms hide timer clears superBusyShown off-view");
  assert.equal(wkEl.hidden, true, label + "/3b: 350ms hide timer hides #super-working off-view");
  assert.notEqual(
    T.computeSuperFastSig(entriesWithE7),
    sigBeforeLeaveHide,
    label + "/3b: computeSuperFastSig must differ after off-view hide expiry",
  );
  T.setView("collie");
  T.setCollieParked(false);
  T.renderSuper();
  assert.equal(wkEl.hidden, true, label + "/3b: returning to #/collie keeps #super-working hidden");

  // ── 3c. Normal idle round-trip preserves computeSuperFastSig equality (zero wasted rerender) ──
  const idleSigBefore = T.getLastSuperFastSig();
  T.setView("auto");
  T.setCollieParked(true);
  advanceMs(500);
  assert.equal(
    T.computeSuperFastSig(entriesWithE7),
    idleSigBefore,
    label + "/3c: idle round-trip without busy timer changes must preserve fast-sig equality",
  );
  T.setView("collie");
  T.setCollieParked(false);

  // ── 4. Near-bottom playWorkingEnterFlip covers full dist+wkH without frame-0 clamp snap ──
  T.setSup(makeSnap({ status: "working", turn_kind: "chat", replied: false }, { entries: entriesWithE7 }));
  assert.equal(wkEl.hidden, false, label + "/4: wk visible for FLIP test");
  const rowEl = superThread.lastElementChild;
  assert.ok(rowEl, label + "/4: expected last row element");
  const recordedTransforms = [];
  const origTransformDesc = Object.getOwnPropertyDescriptor(rowEl.style, "transform");
  let curTr = rowEl.style.transform || "";
  Object.defineProperty(rowEl.style, "transform", {
    configurable: true,
    get() { return curTr; },
    set(v) { curTr = String(v); recordedTransforms.push(curTr); },
  });
  rectProvider = (node) => {
    if (node === scroller) return { top: 56, bottom: 776, left: 0, right: 900, width: 900, height: 720 };
    if (node === wkEl) return { top: 744, bottom: 776, left: 0, right: 900, width: 900, height: 32 };
    if (node === rowEl) return { top: 616.64, bottom: 686.64, left: 0, right: 900, width: 900, height: 70 };
    return null;
  };
  const flipped = T.playWorkingEnterFlip(superThread, scroller, wkEl, { rows: [{ el: rowEl, beforeTop: 686.64 }] });
  assert.ok(flipped >= 2, label + "/4: expected row + wk children to flip, got " + flipped);
  assert.ok(
    recordedTransforms.includes("translate3d(0, 70.00px, 0)")
      && recordedTransforms[recordedTransforms.length - 1] === "translate3d(0, 0, 0)",
    label + "/4: near-bottom rawDy=70px must invert full 70.00px (not clamp at 48px) and glide to 0; got " + JSON.stringify(recordedTransforms),
  );
  assert.equal(wkEl.style.transform, "", label + "/4: #super-working host keeps transform empty (preserves has-notes translateX)");
  assert.equal(wkEl.style.overflow, "clip", label + "/4: positive dy clips #super-working host");

  // ── 5. P2 #3: Runtime superScrollRAF must NOT bounce scrollTop while GPU FLIP is active ──
  assert.equal(T.isSuperRowFlipActive(), true, label + "/5: GPU FLIP is active before superScrollRAF");
  deferRAF = true;
  let clampedST = 800;
  const origSTDesc = Object.getOwnPropertyDescriptor(scroller, "scrollTop");
  Object.defineProperty(scroller, "scrollTop", {
    configurable: true,
    get() { return clampedST; },
    set(v) {
      const maxTop = Math.max(0, scroller.scrollHeight - scroller.clientHeight);
      clampedST = Math.max(0, Math.min(Number(v) || 0, maxTop));
    },
  });
  scroller.clientHeight = 720;
  scroller.scrollHeight = 1600;
  scroller.scrollTop = 800;
  T.applySuperBottomOrRevealScroll(scroller, entriesWithE7, true, null);
  assert.equal(scroller.scrollTop, 880, label + "/5: initial snap reached bottom (1600 - 720)");
  // Simulate transient scrollHeight inflation during active FLIP.
  scroller.scrollHeight = 1636;
  flushRAFs();
  assert.equal(
    scroller.scrollTop,
    880,
    label + "/5: superScrollRAF must NOT overwrite scrollTop while isSuperRowFlipActive() is true",
  );
  // Once FLIP finishes, superScrollRAF restores bottom normally.
  T.clearSuperFlipMarks(superThread);
  assert.equal(T.isSuperRowFlipActive(), false, label + "/5: FLIP cleared");
  scroller.scrollHeight = 1600;
  T.applySuperBottomOrRevealScroll(scroller, entriesWithE7, true, null);
  assert.equal(scroller.scrollTop, 880, label + "/5: post-FLIP initial snap");
  scroller.scrollHeight = 1636;
  flushRAFs();
  assert.equal(
    scroller.scrollTop,
    916,
    label + "/5: superScrollRAF restores bottom normally once FLIP is inactive",
  );
  deferRAF = false;
  if (origSTDesc) Object.defineProperty(scroller, "scrollTop", origSTDesc);
  scroller._scrollHeightOverride = null;
  if (origTransformDesc) Object.defineProperty(rowEl.style, "transform", origTransformDesc);
  rectProvider = null;

  // ── 6. appendWorkingFlipTargets with negative dy translates inner children only (preserves has-notes translateX) ──
  const negActive = [];
  T.appendWorkingFlipTargets(negActive, wkEl, -24);
  assert.equal(negActive.length, 2, label + "/6: negative dy targets .avatar and .wk-wrap");
  assert.ok(negActive.every((x) => x.el !== wkEl && x.dy === -24 && x.clipHost === null), label + "/6: negative dy translates children without clipping host or touching wkEl.style.transform");
  const posActive = [];
  T.appendWorkingFlipTargets(posActive, wkEl, 36);
  assert.equal(posActive.length, 2, label + "/6: positive dy targets .avatar and .wk-wrap");
  assert.ok(posActive.every((x) => x.el !== wkEl && x.dy === 36 && x.clipHost === wkEl), label + "/6: positive dy sets clipHost = wkEl");
}

(async () => {
  await runSuite("web/app.js", webAppSrc);
  await runSuite("docs/demo/app.js", demoAppSrc);
  console.log("ALL THINKING ROW NO-JITTER TESTS PASSED");
})().catch((err) => { console.error(err); process.exit(1); });
`

	out, err := runNodeScript(t, ".", script, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("thinking row no-jitter JS test failed: %v\n%s", err, string(out))
	}
	t.Logf("%s", string(out))
}
