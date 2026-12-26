package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCollieHeadPopoverLoadJitterRegression(t *testing.T) {
	t.Parallel()

	// ─── 1. CSS layout-stability contracts (source + served + docs/demo) ───
	demoCSS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	servedCSS, err := FS.ReadFile("app.css")
	if err != nil {
		t.Fatalf("FS.ReadFile(app.css): %v", err)
	}
	rePopIn := regexp.MustCompile(`@keyframes chp-pop-in\s*\{([^}]*\{[^}]*\})*\s*\}`)
	for _, tc := range []struct {
		label string
		css   string
	}{
		{"web", string(AppCSS())},
		{"demo", string(demoCSS)},
	} {
		for _, want := range []string{
			`contain: layout style;`,
			`.chp-pop:not(.is-maint-open):has(.model-list-state[aria-busy="true"]) {`,
			`height: min(540px, calc(var(--vh, 100dvh) - var(--head-h, 54px) - env(safe-area-inset-top, 0px) - 16px));`,
			`height: min(520px, calc(var(--vh, 100dvh) - var(--head-h, 54px) - env(safe-area-inset-top, 0px) - 16px));`,
			`min-height: 20px;`,
			`height: 20px;`,
			`align-content: start;`,
		} {
			if !strings.Contains(tc.css, want) {
				t.Fatalf("%s CSS missing layout-stability contract %q", tc.label, want)
			}
		}
		m := rePopIn.FindString(tc.css)
		if m == "" {
			t.Fatalf("%s CSS missing @keyframes chp-pop-in", tc.label)
		}
		if strings.Contains(m, "transform") || strings.Contains(m, "scale") || strings.Contains(m, "translate") {
			t.Fatalf("%s @keyframes chp-pop-in must be opacity-only (no transform shift), got:\n%s", tc.label, m)
		}
	}
	if !strings.Contains(string(servedCSS), "contain:layout style") && !strings.Contains(string(servedCSS), "contain: layout style") {
		t.Fatalf("served app.css missing contain: layout style")
	}

	// ─── 2. JS VM runtime contracts (raw + served + docs/demo) ───
	tmpDir := t.TempDir()
	rawPath := filepath.Join(tmpDir, "app.raw.js")
	if err := os.WriteFile(rawPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.raw.js: %v", err)
	}
	servedBytes, err := FS.ReadFile("app.js")
	if err != nil {
		t.Fatalf("FS.ReadFile(app.js): %v", err)
	}
	servedPath := filepath.Join(tmpDir, "app.served.js")
	if err := os.WriteFile(servedPath, servedBytes, 0o600); err != nil {
		t.Fatalf("write app.served.js: %v", err)
	}
	demoPath := filepath.Join("..", "docs", "demo", "app.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");

function makeDeferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

function okJSON(data) {
  return { ok: true, status: 200, headers: { get: () => "" }, json: async () => data };
}

async function flushMicrotasks(n = 10) {
  for (let i = 0; i < n; i++) await new Promise((r) => setImmediate(r));
}

function bootVM(label, bundlePath, opts = {}) {
  const appSrc = fs.readFileSync(bundlePath, "utf8");
  const storage = opts.storage || new Map();
  const bySel = new Map();
  const winListeners = new Map();
  const rafQueue = [];
  let innerHTMLWrites = 0;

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
    const bubble = new Map(), capture = new Map(), attrs = new Map(), styles = new Map();
    let _html = "";
    const el = {
      id, tagName, value: "", textContent: "",
      get innerHTML() { return _html; },
      set innerHTML(v) {
        _html = String(v);
        if (id === "#collie-head-pop") innerHTMLWrites++;
      },
      hidden: false, disabled: false, checked: false, open: false, inert: false,
      className: "", title: "",
      style: {
        width: "", left: "", top: "", right: "", bottom: "", maxHeight: "", position: "", transformOrigin: "",
        setProperty(k, v) { styles.set(k, String(v)); const ck = k.replace(/-([a-z])/g, (_, c) => c.toUpperCase()); this[ck] = String(v); },
        removeProperty(k) { styles.delete(k); const ck = k.replace(/-([a-z])/g, (_, c) => c.toUpperCase()); this[ck] = ""; },
        getPropertyValue(k) { return styles.get(k) || ""; },
      },
      dataset: {}, classList: makeClassList(), children: [],
      scrollTop: 0, scrollHeight: 520, clientHeight: 220, clientWidth: 366,
      offsetWidth: 0, offsetHeight: 0, offsetParent: {}, isConnected: true,
      _qs: {}, _qsa: {}, _popoverOpen: false, _rect: { top: 4, bottom: 44, left: 24, right: 200, width: 176, height: 40 },
      addEventListener(type, fn, o) {
        const cap = o === true || !!(o && o.capture);
        const m = cap ? capture : bubble;
        if (!m.has(type)) m.set(type, []);
        m.get(type).push(fn);
      },
      removeEventListener() {},
      dispatch(type, ev = {}, cap = false) {
        const m = cap ? capture : bubble;
        const e = {
          type, target: ev.target || el, currentTarget: el, defaultPrevented: false,
          preventDefault() { this.defaultPrevented = true; },
          stopPropagation() {}, stopImmediatePropagation() {},
          composedPath() { return [ev.target || el, el]; },
          ...ev,
        };
        for (const fn of (m.get(type) || []).slice()) fn(e);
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
      contains(n) { return n === el || Object.values(el._qs).includes(n); },
      append() {}, remove() {}, after() {}, click() {}, focus() {}, scrollIntoView() {},
      showPopover() { el._popoverOpen = true; }, hidePopover() { el._popoverOpen = false; },
      matches(sel) { return sel === ":popover-open" ? el._popoverOpen : false; },
      getBoundingClientRect() { return el._rect; },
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

  const doc = {
    documentElement: makeEl("html"),
    body: makeEl("body"),
    hidden: false, title: "Collie", activeElement: null,
    hasFocus() { return true; },
    createElement(tag) { return makeEl(tag, tag.toUpperCase()); },
    getElementById(id) { return getEl("#" + id); },
    querySelector(sel) { return sel === "dialog[open]" ? null : getEl(sel); },
    querySelectorAll() { return []; },
    addEventListener() {}, removeEventListener() {},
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
    matchMedia() { return { matches: false, addEventListener() {}, addListener() {}, removeEventListener() {} }; },
    MutationObserver: class { observe() {} disconnect() {} },
    ResizeObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} disconnect() {} },
    EventSource: class { addEventListener() {} close() {} },
    Notification: class { static permission = "default"; static async requestPermission() { return "default"; } },
    isSecureContext: true, innerWidth: opts.innerWidth || 390, innerHeight: opts.innerHeight || 844,
    CSS: { escape(s) { return String(s); }, supports() { return true; } },
    URL, URLSearchParams, Blob, Uint8Array, TextEncoder, atob, AbortController,
    crypto: { randomUUID() { return "jitter-uuid"; } },
    performance: { now() { return 1000; } },
    requestAnimationFrame(fn) { rafQueue.push(fn); return rafQueue.length; },
    cancelAnimationFrame() {},
    setTimeout() { return 0; }, clearTimeout() {},
    setInterval() { return 0; }, clearInterval() {},
    queueMicrotask,
    addEventListener(type, fn, o) {
      const key = (o === true || o?.capture) ? type + ":cap" : type;
      if (!winListeners.has(key)) winListeners.set(key, []);
      winListeners.get(key).push(fn);
    },
    removeEventListener() {}, dispatchEvent() {},
    Event, CustomEvent,
    HTMLDialogElement: { prototype: {} },
    HTMLElement: { prototype: { popover: "", showPopover() {}, hidePopover() {} } },
    getComputedStyle() { return { getPropertyValue() { return ""; } }; },
    getSelection() { return { isCollapsed: true, toString() { return ""; } }; },
    fetch: opts.fetch,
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
  const tailIdx = appSrc.lastIndexOf("boot();");
  assert.ok(tailIdx > 0, label + ": expected boot() call");
  const patched = appSrc.slice(0, tailIdx) + [
    "window.__T = {",
    "  setSup(s) { sup = normSup(s); },",
    "  renderCollieHead() { renderCollieHead(); },",
    "  renderCollieHeadPop() { renderCollieHeadPop(); },",
    "  chpPickModel(id) { return chpPickModel(id); },",
    "  open() { const p = $('#collie-head-pop'); p.showPopover(); p.dispatch('beforetoggle', { newState: 'open' }); p.dispatch('toggle', { newState: 'open' }); },",
    "  close() { closeCollieHeadPop(); },",
    "};",
    "initCollieHeadPop();",
    "})();",
  ].join("\n");
  vm.runInNewContext(patched, ctx, { filename: bundlePath });

  return {
    ctx, T: ctx.__T, getEl, makeEl, storage, rafQueue, winListeners,
    getWrites: () => innerHTMLWrites,
    resetWrites: () => { innerHTMLWrites = 0; },
    flushRAF: () => { for (const fn of rafQueue.splice(0)) fn(1016); },
  };
}

const MODELS_DATA = {
  kind: "claude",
  default: "claude-sonnet-4-6",
  efforts: ["low", "medium", "high", "xhigh"],
  models: [
    { id: "claude-opus-4-6", label: "Claude Opus 4.6", efforts: ["low", "medium", "high", "xhigh"] },
    { id: "gpt-5", label: "GPT-5", efforts: ["low", "medium", "high", "xhigh"] },
    { id: "claude-sonnet-4-6", label: "Claude Sonnet 4.6", efforts: ["low", "medium", "high", "xhigh"] },
  ],
};
const ENGINES_DATA = {
  engines: [
    { kind: "claude", label: "Claude Code", installed: true },
    { kind: "codex", label: "Codex", installed: true },
  ],
};
const SETTINGS_DATA = {
  settings: { router_kind: "claude", router_model: "", router_effort: "high", rotate_pct: 60 },
};

async function runSuite(label, bundlePath) {
  const sharedStorage = new Map();

  // ── A. Cold first open (390x844, slow /api/models + /api/super/engines + /api/super/settings) ──
  const dModels = makeDeferred(), dEngines = makeDeferred(), dSettings = makeDeferred();
  const cold = bootVM(label + ":cold", bundlePath, {
    storage: sharedStorage,
    innerWidth: 390, innerHeight: 844,
    fetch: async (url) => {
      const u = String(url);
      if (u.startsWith("/api/models")) return dModels.promise;
      if (u === "/api/super/engines") return dEngines.promise;
      if (u === "/api/super/settings") return dSettings.promise;
      return okJSON({ ok: true });
    },
  });
  const coldPop = cold.getEl("#collie-head-pop");
  const coldBtn = cold.getEl("#collie-head-btn");
  coldBtn._rect = { top: 4, bottom: 36, left: 24, right: 200, width: 176, height: 32 };
  coldPop._rect = { top: 44, bottom: 564, left: 12, right: 378, width: 366, height: 520 };
  cold.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 24, context_used: 259000, context_window: 1000000, rotate_at: 60 },
  });

  cold.resetWrites();
  cold.T.open();
  // Frame 0 BEFORE rAF: single write, loading marker + effort section seeded, mobile left=12px synchronously!
  assert.equal(cold.getWrites(), 1, label + ": cold open must paint Frame 0 in a single innerHTML write");
  assert.ok(coldPop.innerHTML.includes('aria-busy="true"'), label + ": cold Frame 0 renders aria-busy loading state");
  assert.ok(coldPop.innerHTML.includes('class="pop-sec pop-sec-effort"'), label + ": cold Frame 0 pre-renders effort section to avoid height jump");
  assert.equal(coldPop.classList.contains("is-js-pos"), true, label + ": phone <=430px applies .is-js-pos synchronously before first paint");
  assert.equal(coldPop.style.left, "12px", label + ": phone <=430px locks left=12px before first paint (zero Frame 0->1 horizontal snap)");

  // Unrelated inner container scroll (#super-feed) must NOT queue reposition or strip .is-js-pos
  cold.flushRAF();
  cold.rafQueue.length = 0;
  const feedEl = cold.makeEl("#super-feed");
  for (const fn of (cold.winListeners.get("scroll:cap") || [])) fn({ target: feedEl });
  assert.equal(cold.rafQueue.length, 0, label + ": unrelated #super-feed scroll must not schedule popover reposition");
  assert.equal(coldPop.classList.contains("is-js-pos"), true, label + ": .is-js-pos remains untouched on background scroll");

  // Resolve network calls to persist cache
  dEngines.resolve(okJSON(ENGINES_DATA));
  dSettings.resolve(okJSON(SETTINGS_DATA));
  dModels.resolve(okJSON(MODELS_DATA));
  await flushMicrotasks();
  assert.ok(coldPop.innerHTML.includes("Claude Opus 4.6"), label + ": cold open renders loaded models");
  assert.ok(!coldPop.innerHTML.includes('aria-busy="true"'), label + ": loading state clears after resolve");
  assert.ok(sharedStorage.has("collie.chp.models.claude"), label + ": persists models catalog snapshot");
  assert.ok(sharedStorage.has("collie.chp.engines"), label + ": persists engines list snapshot");
  assert.ok(sharedStorage.has("collie.chp.settings"), label + ": persists settings snapshot");

  // ── B. Warm reload open (fresh VM sharing localStorage, silent background refresh) ──
  const wModels = makeDeferred(), wEngines = makeDeferred(), wSettings = makeDeferred();
  const warm = bootVM(label + ":warm", bundlePath, {
    storage: sharedStorage,
    innerWidth: 1440, innerHeight: 900,
    fetch: async (url) => {
      const u = String(url);
      if (u.startsWith("/api/models")) return wModels.promise;
      if (u === "/api/super/engines") return wEngines.promise;
      if (u === "/api/super/settings") return wSettings.promise;
      return okJSON({ ok: true });
    },
  });
  const warmPop = warm.getEl("#collie-head-pop");
  warm.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 24, context_used: 259000, context_window: 1000000, rotate_at: 60 },
  });
  warm.resetWrites();
  warm.T.open();
  assert.equal(warm.getWrites(), 1, label + ": warm reload open paints once on Frame 0");
  assert.ok(warmPop.innerHTML.includes("Claude Opus 4.6"), label + ": warm reload hydrates cached models on Frame 0");
  assert.ok(warmPop.innerHTML.includes("chp-eng-trigger"), label + ": warm reload hydrates engine dropdown on Frame 0");
  assert.ok(!warmPop.innerHTML.includes('aria-busy="true"'), label + ": warm reload never flashes loading bar over cached models");

  // Resolve background revalidation with identical data -> ZERO DOM rewrites!
  wEngines.resolve(okJSON(ENGINES_DATA));
  wSettings.resolve(okJSON(SETTINGS_DATA));
  wModels.resolve(okJSON(MODELS_DATA));
  await flushMicrotasks();
  assert.equal(warm.getWrites(), 1, label + ": unchanged background refresh must perform 0 DOM rewrites");

  // ── C. SSE live ticks while open (no-op compact token tick + live in-place patch + scrollTop preservation) ──
  // Attach real-like child nodes so chpPatchPopLive sees parentNode !== null.
  const mlNode = warm.makeEl("ml"); mlNode.scrollTop = 40;
  const headNode = warm.makeEl("head"); headNode.parentNode = warmPop;
  const badgeNode = warm.makeEl("badge"); badgeNode.parentNode = headNode;
  const badgeDot = warm.makeEl("bdot"); badgeDot.parentNode = badgeNode; badgeDot.className = "dot sm working";
  const badgeTxt = warm.makeEl("btxt"); badgeTxt.parentNode = badgeNode; badgeTxt.textContent = "在想…";
  badgeNode._qs[".dot.sm"] = badgeDot;
  badgeNode._qs[".pop-state-badge-txt"] = badgeTxt;
  const pctNode = warm.makeEl("pct"); pctNode.parentNode = warmPop; pctNode.textContent = "24%";
  const tokNode = warm.makeEl("tok"); tokNode.parentNode = warmPop; tokNode.textContent = "259k / 1M tokens";
  const fillNode = warm.makeEl("fill"); fillNode.parentNode = warmPop; fillNode.style.width = "24%";
  const descNode = warm.makeEl("desc"); descNode.parentNode = warmPop;
  const hoNode = warm.makeEl("ho"); hoNode.parentNode = warmPop;
  warmPop._qs[".model-list"] = mlNode;
  warmPop._qs[".pop-head"] = headNode;
  warmPop._qs[".pop-state-badge"] = badgeNode;
  warmPop._qs[".ctx-pct-big"] = pctNode;
  warmPop._qs[".ctx-tokens"] = tokNode;
  warmPop._qs[".ctx-bar-fill"] = fillNode;
  warmPop._qs[".ctx-desc"] = descNode;
  warmPop._qs["[data-handover-btn]"] = hoNode;

  // C1) Sub-1k token tick where compact display ("259k") does not change -> 0 innerHTML writes, scrollTop kept
  warm.resetWrites();
  warm.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 24, context_used: 259240, context_window: 1000000, rotate_at: 60 },
  });
  warm.T.renderCollieHead();
  assert.equal(warm.getWrites(), 0, label + ": sub-1k context_used tick must not rewrite pop.innerHTML");
  assert.equal(mlNode.scrollTop, 40, label + ": .model-list.scrollTop stays 40 on sub-1k tick");

  // C2) Visible pct + tokens change (24% -> 25%, 259k -> 262k) -> patched in place with 0 innerHTML writes!
  warm.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 25, context_used: 262000, context_window: 1000000, rotate_at: 60 },
  });
  warm.T.renderCollieHead();
  assert.equal(warm.getWrites(), 0, label + ": live context pct/tokens SSE update must patch in place without rewriting pop.innerHTML");
  assert.equal(pctNode.textContent, "25%", label + ": in-place patch updates .ctx-pct-big");
  assert.equal(tokNode.textContent, "262k / 1M tokens", label + ": in-place patch updates .ctx-tokens");
  assert.equal(fillNode.style.width, "25%", label + ": in-place patch updates .ctx-bar-fill width");
  assert.equal(mlNode.scrollTop, 40, label + ": .model-list.scrollTop stays 40 across live in-place patch");

  // C3) SSE flips r.handover=true while pending_switch is still present -> structSig changes so .chp-eng-queued is hidden
  const queuedSwitch = { kind: "codex", label: "Codex", model: "gpt-5", effort: "high" };
  warm.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 25, context_used: 262000, context_window: 1000000, rotate_at: 60, handover: false, pending_switch: queuedSwitch },
  });
  warm.T.renderCollieHead();
  assert.ok(warmPop.innerHTML.includes('class="chp-eng-queued"'), label + ": queued switch banner renders before handover");
  warm.resetWrites();
  warm.T.setSup({
    paused: false,
    router: { alive: true, status: "working", kind: "claude", model: "claude-sonnet-4-6", effort: "high", context: 25, context_used: 262000, context_window: 1000000, rotate_at: 60, handover: true, pending_switch: queuedSwitch },
  });
  warm.T.renderCollieHead();
  assert.equal(warm.getWrites(), 1, label + ": SSE handover=true with pending_switch must invalidate structSig and rebuild");
  assert.equal(warmPop.innerHTML.includes('class="chp-eng-queued"'), false, label + ": handover=true hides .chp-eng-queued banner");
  assert.equal(mlNode.scrollTop, 40, label + ": structural rebuild preserves .model-list.scrollTop");
}

(async () => {
  await runSuite("raw", process.argv[1]);
  await runSuite("served", process.argv[2]);
  await runSuite("demo", process.argv[3]);
  console.log("OK: collie-head-pop load jitter regressions verified");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScriptOutput(t, "", script, rawPath, servedPath, demoPath)
	if err != nil {
		t.Fatalf("popover load jitter regression failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "OK: collie-head-pop load jitter regressions verified") {
		t.Fatalf("unexpected output:\n%s", string(out))
	}
}
