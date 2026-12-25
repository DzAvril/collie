package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuotaAndBypassDialogUXCopyAndStyling(t *testing.T) {
	t.Parallel()

	appJS := string(AppJS())
	appWorkerJS := string(AppWorkerJS())
	appCSS := string(AppCSS())
	i18nBytes, err := os.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}
	i18nSrc := string(i18nBytes)

	demoJSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app.js: %v", err)
	}
	demoWorkerBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app-worker.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app-worker.js: %v", err)
	}
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	demoI18nBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "i18n.js"))
	if err != nil {
		t.Fatalf("read docs/demo/i18n.js: %v", err)
	}
	if string(demoI18nBytes) != i18nSrc {
		t.Fatal("docs/demo/i18n.js out of sync with web/i18n.js (run sh scripts/demo.sh)")
	}

	// 1. Bilingual i18n parity check (once in D.zh and once in D.en).
	for _, key := range []string{
		"side.errQuotaSub",
		"collie.head.quotaLimited",
		"collie.pendingRouterTag",
		"collie.pendingQuotaTag",
		"collie.pendingRouterSub",
		"collie.pendingQuotaSub",
		"collie.askRouterHandling",
		"collie.askQuotaLimited",
		"worker.quotaLimit",
		"worker.routerHandling",
		"worker.peekRouterBlocked",
		"worker.peekQuota",
		"worker.peekQuotaEnded",
		"worker.errBannerQuota",
		"worker.errBannerQuotaHint",
		"notify.agentQuota",
		"notify.agentRouterHandling",
	} {
		if n := strings.Count(i18nSrc, `"`+key+`":`); n != 2 {
			t.Errorf("i18n key %s must appear once in D.zh and once in D.en, got %d", key, n)
		}
	}

	// 2. CSS soft distinction rules present in both web/app.css and docs/demo/app.css.
	for _, pair := range []struct {
		name string
		src  string
	}{
		{"web/app.css", appCSS},
		{"docs/demo/app.css", string(demoCSSBytes)},
	} {
		for _, tok := range []string{
			".dot.blocked.is-router-handled",
			".dot.blocked.is-quota-limit",
			".status.blocked.is-router-handled",
			".status.blocked.is-quota-limit",
			".pending-dot.is-router",
			".pending-dot.is-quota",
			".pending-kind.is-router",
			".pending-kind.is-quota",
			".side.is-plan-a .sub-muted",
			".dl-dot.is-muted",
			".mh-dot.is-danger",
			".mh-dot.is-muted",
			".mh-cue.is-danger",
			".mh-cue.is-muted",
		} {
			if !strings.Contains(pair.src, tok) {
				t.Errorf("%s missing CSS selector %q", pair.name, tok)
			}
		}
	}

	// 3. Runtime Node VM verification against BOTH web/ and docs/demo/.
	tmpDir := t.TempDir()
	webAppPath := filepath.Join(tmpDir, "web-app.js")
	webWorkerPath := filepath.Join(tmpDir, "web-worker.js")
	demoAppPath := filepath.Join(tmpDir, "demo-app.js")
	demoWorkerPath := filepath.Join(tmpDir, "demo-worker.js")
	for _, f := range []struct {
		p string
		b []byte
	}{
		{webAppPath, []byte(appJS)},
		{webWorkerPath, []byte(appWorkerJS)},
		{demoAppPath, demoJSBytes},
		{demoWorkerPath, demoWorkerBytes},
	} {
		if err := os.WriteFile(f.p, f.b, 0o600); err != nil {
			t.Fatalf("write %s: %v", f.p, err)
		}
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const webAppSrc = fs.readFileSync(process.argv[1], "utf8");
const demoAppSrc = fs.readFileSync(process.argv[2], "utf8");
const webWorkerSrc = fs.readFileSync(process.argv[3], "utf8");
const demoWorkerSrc = fs.readFileSync(process.argv[4], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const demoCacheSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "cache.js"), "utf8");

// A. cache.js preserves blocked_kind and error_kind on both workers and agents
for (const [label, cSrc] of [["web/cache.js", cacheSrc], ["docs/demo/cache.js", demoCacheSrc]]) {
  const sb = { window: {}, console };
  sb.globalThis = sb;
  vm.runInNewContext(cSrc, sb);
  const compact = sb.window.__collieCache.compactPayload(
    {
      router: { alive: true, status: "idle", kind: "agy" },
      entries: [],
      workers: [
        { name: "wk-r", pane_id: "w1:p1", kind: "codex", status: "blocked", blocked_kind: "router" },
        { name: "wk-q", pane_id: "w2:p1", kind: "agy", status: "error", error_kind: "quota", last_error: "Quota limit reached" },
      ],
    },
    {
      ok: true,
      agents: [
        { pane_id: "w1:p1", name: "wk-r", kind: "codex", status: "blocked", blocked_kind: "router", is_agent: true },
        { pane_id: "w2:p1", name: "wk-q", kind: "agy", status: "error", error_kind: "quota", is_agent: true },
      ],
      shells: [],
      machines: [],
    }
  );
  assert.equal(compact.sup.workers[0].blocked_kind, "router", label + ": preserve worker.blocked_kind");
  assert.equal(compact.sup.workers[1].error_kind, "quota", label + ": preserve worker.error_kind");
  assert.equal(compact.state.agents[0].blocked_kind, "router", label + ": preserve agent.blocked_kind");
  assert.equal(compact.state.agents[1].error_kind, "quota", label + ": preserve agent.error_kind");
}

function makeClassList(el) {
  const set = new Set();
  return {
    add(...cs) { for (const c of cs) if (c) set.add(c); el._className = [...set].join(" "); },
    remove(...cs) { for (const c of cs) set.delete(c); el._className = [...set].join(" "); },
    toggle(c, f) {
      const on = f === undefined ? !set.has(c) : !!f;
      if (on) set.add(c); else set.delete(c);
      el._className = [...set].join(" ");
      return on;
    },
    contains(c) { return set.has(c); },
    toString() { return [...set].join(" "); },
  };
}

function makeEl(id = "", tag = "DIV", getElFn = null) {
  const attrs = new Map();
  const dataset = {};
  let _html = "";
  let _text = "";
  const el = {
    id, tagName: tag, hidden: false, style: {}, dataset, children: [],
    _className: "",
    get className() { return this._className; },
    set className(v) {
      this._className = String(v || "");
      this.classList = makeClassList(this);
      for (const tok of this._className.split(/\s+/).filter(Boolean)) this.classList.add(tok);
    },
    get innerHTML() { return _html; },
    set innerHTML(v) { _html = String(v ?? ""); _text = _html.replace(/<[^>]+>/g, ""); },
    get textContent() { return _text; },
    set textContent(v) { _text = String(v ?? ""); _html = _text; },
    title: "",
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    addEventListener() {}, removeEventListener() {},
    querySelector(sel) {
      if (!sel || sel === "dialog[open]") return null;
      if (getElFn && sel.startsWith("#")) return getElFn(sel);
      return null;
    },
    querySelectorAll() { return []; },
    closest() { return null; }, contains() { return false; },
    matches() { return false; },
    append(...xs) { this.children.push(...xs); },
    replaceChildren(...xs) { this.children = [...xs]; },
    focus() {}, blur() {},
    getBoundingClientRect: () => ({ top: 0, bottom: 40, left: 0, right: 400, width: 400, height: 40 }),
    scrollTo(o) { if (o && typeof o.top === "number") el.scrollTop = o.top; },
    scrollHeight: 0, clientHeight: 0, scrollTop: 0,
  };
  el.classList = makeClassList(el);
  return el;
}

async function runSuite(label, appSrc, workerSrc) {
  const els = new Map();
  const getEl = (sel) => {
    const k = String(sel || "");
    if (!els.has(k)) els.set(k, makeEl(k.replace(/^#/, ""), "DIV", getEl));
    return els.get(k);
  };
  for (const [formSel, inputSel] of [["#super-composer", "#super-input"], ["#composer", "#input"], ["#x-composer", "#x-input"], ["#td-composer", "#td-input"]]) {
    const f = getEl(formSel);
    const origQs = f.querySelector;
    f.querySelector = (s) => {
      if (s === "textarea") return getEl(inputSel);
      if (s === ".send" || s === ".files" || s === ".attach" || s === 'input[type="file"]') return getEl(formSel + " " + s);
      return origQs.call(f, s);
    };
  }
  getEl("#login").hidden = true;
  getEl("#app").hidden = false;
  getEl("#worker-drawer").hidden = false;
  const storage = new Map([["collie.lang", "zh"]]);
  const localStorage = {
    getItem: (k) => storage.has(k) ? storage.get(k) : null,
    setItem: (k, v) => storage.set(k, String(v)),
    removeItem: (k) => storage.delete(k),
  };
  let curWidth = 1440;
  let fetchResponder = async () => ({ ok: true, status: 200, headers: { get: () => "application/json" }, text: async () => "{}", json: async () => ({}) });

  const sandbox = {
    console, setTimeout, clearTimeout, setInterval: () => 0, clearInterval() {},
    queueMicrotask, URL, URLSearchParams,
    requestAnimationFrame: (fn) => { fn(0); return 1; }, cancelAnimationFrame() {},
    Event: typeof Event !== "undefined" ? Event : class { constructor(t) { this.type = t; } },
    CustomEvent: typeof CustomEvent !== "undefined" ? CustomEvent : class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    HTMLDialogElement: { prototype: {} },
    performance: { now: () => 1000 },
    CSS: { escape: (s) => String(s || ""), supports: () => true },
    location: { hash: "#/collie", origin: "http://127.0.0.1:7788", href: "http://127.0.0.1:7788/#/collie", pathname: "/", search: "", protocol: "http:", host: "127.0.0.1:7788" },
    history: { state: { collieIdx: 0 }, replaceState() {}, pushState() {} },
    navigator: {
      language: "zh-CN",
      userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)",
      clipboard: { writeText: async () => {} },
      setAppBadge: () => Promise.resolve(),
      clearAppBadge: () => Promise.resolve(),
    },
    localStorage,
    sessionStorage: localStorage,
    matchMedia: (q) => {
      const m = /\(max-width:\s*(\d+)px\)/.exec(String(q || ""));
      return { get matches() { return m ? curWidth <= Number(m[1]) : false; }, addEventListener() {}, addListener() {} };
    },
    fetch: (...args) => fetchResponder(...args),
    __setWidth: (w) => { curWidth = w; },
    __setFetch: (fn) => { fetchResponder = fn; },
    EventSource: function () { return { addEventListener() {}, close() {} }; },
    document: {
      documentElement: makeEl("html", "HTML"),
      body: makeEl("body", "BODY"),
      hidden: false, title: "Collie", activeElement: null, head: makeEl("head", "HEAD"),
      hasFocus: () => true,
      querySelector: (sel) => (sel === "dialog[open]" ? null : getEl(sel)),
      querySelectorAll: () => [],
      getElementById: (id) => getEl("#" + id),
      createElement: (tag) => makeEl("", tag, getEl),
      createDocumentFragment: () => makeEl("frag", "FRAGMENT", getEl),
      addEventListener() {}, removeEventListener() {},
    },
    addEventListener() {}, removeEventListener() {}, dispatchEvent() { return true; },
    get innerWidth() { return curWidth; },
    set innerWidth(v) { curWidth = v; },
    innerHeight: 900,
    visualViewport: { height: 900, width: 1440, offsetTop: 0, scale: 1, addEventListener() {} },
  };
  sandbox.window = sandbox;
  sandbox.self = sandbox;
  sandbox.globalThis = sandbox;

  const ctx = vm.createContext(sandbox);
  vm.runInContext(i18nSrc, ctx);

  const marker = "boot();";
  const idx = appSrc.lastIndexOf(marker);
  assert.ok(idx > 0, label + ": boot() marker found");
  const patched = appSrc.slice(0, idx) +
    "const __schedMasks = []; const __origSched = scheduleLiveUpdates;\n" +
    "scheduleLiveUpdates = function(mask) { __schedMasks.push(mask); return __origSched(mask); };\n" +
    "window.__T = {" +
    "  setSup: (s) => { sup = normSup(s); }," +
    "  setState: (s) => { state = s; localState = s; }," +
    "  setView: (v, cur) => { view = v; current = cur || null; }," +
    "  setPendingOpen: (v) => { pendingOpen = !!v; }," +
    "  setActiveWorker: (key, name, paneId) => { activeWorkerKey = key; wdWorkerName = name; wdPaneId = paneId; wdWasLive = !!paneId; }," +
    "  setWidth: (w) => window.__setWidth(w)," +
    "  setFetch: (fn) => window.__setFetch(fn)," +
    "  takeSchedMasks: () => __schedMasks.splice(0, __schedMasks.length)," +
    "  LIVE_SIDE, LIVE_HEAD, LIVE_SUPER," +
    "  blockedWorkerLabel, resolveBlockedDialogKind, isQuotaWorkerState, isQuotaDialogObj, isQuotaErrorText," +
    "  blockedAskPendingItems, pendingItemMeta, renderPendingBar, syncSuperAskFromLive, loadSuperAsk, pqAsksMap," +
    "  itemSpec, renderSide, routerErrorHeadState, resolveSuperSpawnDispatchInfo, renderHead," +
    "  askHTML, superAskHTML, workerStateFingerprint, mountAppWorkerIfRegistered," +
    "  syncWorkerDrawerMeta," +
    "};\n" +
    appSrc.slice(idx + marker.length);
  vm.runInContext(patched, ctx);
  vm.runInContext(
    workerSrc.replace("  return __workerExport;\n};", "  Object.assign(window.__T, { renderWdPeekNote, drawWdLive });\n  return __workerExport;\n};"),
    ctx
  );
  sandbox.__T.mountAppWorkerIfRegistered();
  const T = sandbox.__T;

  const wdStatusEl = getEl("#wd-status");
  const wdErrBanner = getEl("#wd-err-banner");
  const wdPeekNoteEl = getEl("#wd-peek-note");
  const wdLiveEl = getEl("#wd-live");
  const pendingBarEl = getEl("#pending-bar");
  const pendingListEl = getEl("#pending-list");
  const dStatusEl = getEl("#d-status");

  const permApproval = {
    question: "Run this command?\n  git status",
    choices: [{ text: "1", label: "Yes, run command", current: true }, { text: "2", label: "No" }],
  };
  const routineApproval = {
    question: "Select output format:",
    choices: [{ text: "1", label: "Compact", current: true }, { text: "2", label: "Detailed" }],
  };
  const quotaApproval = {
    kind: "quota",
    question: "Quota limit reached\nYou have reached your Google AI Ultra quota limit.",
    choices: [
      { text: "1", label: "Add AI credits", current: true },
      { text: "2", label: "Switch model" },
      { text: "3", label: "Not now" },
    ],
  };

  const wHuman = { name: "wk-human", label: "权限审批任务", pane_id: "w1:p1", kind: "claude", status: "blocked", cwd: "/tmp/repo", created_at: "2026-12-26T01:00:00Z" };
  const aHuman = { pane_id: "w1:p1", name: "wk-human", label: "权限审批任务", kind: "claude", status: "blocked", is_agent: true, cwd: "/tmp/repo", created_at: "2026-12-26T01:00:00Z" };

  const wRouter = { name: "wk-router", label: "自动接管任务", pane_id: "w2:p1", kind: "codex", status: "blocked", blocked_kind: "router", cwd: "/tmp/repo", created_at: "2026-12-26T01:05:00Z" };
  const aRouter = { pane_id: "w2:p1", name: "wk-router", label: "自动接管任务", kind: "codex", status: "blocked", blocked_kind: "router", is_agent: true, cwd: "/tmp/repo", created_at: "2026-12-26T01:05:00Z" };

  const wQuotaErr = { name: "wk-quota", label: "配额耗尽任务", pane_id: "w3:p1", kind: "agy", status: "error", error_kind: "quota", last_error: "Quota limit reached (resets in 3h 42m)", cwd: "/tmp/repo", created_at: "2026-12-26T01:06:00Z" };
  const aQuotaErr = { pane_id: "w3:p1", name: "wk-quota", label: "配额耗尽任务", kind: "agy", status: "error", error_kind: "quota", last_error: "Quota limit reached (resets in 3h 42m)", is_agent: true, cwd: "/tmp/repo", created_at: "2026-12-26T01:06:00Z" };

  const aQuotaDlg = { pane_id: "w4:p1", name: "ext-agy", label: "外部配额窗", kind: "agy", status: "blocked", blocked_kind: "quota", is_agent: true, cwd: "/tmp/repo", created_at: "2026-12-26T01:04:00Z" };

  // ── 1) Bypass router-handled dialog: calm "待主路由处理", zero orange "等你确认 / 终端审批" ──
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [wRouter], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [aRouter], shells: [], machines: [] });
  T.setView("collie", null);
  T.syncSuperAskFromLive("w2:p1", "wk-router", { status: "blocked", asking: true, blocked_kind: "router", approval: routineApproval });
  T.setPendingOpen(false);
  T.renderPendingBar();

  assert.equal(T.resolveBlockedDialogKind(aRouter, wRouter), "router", label + ": router blocked_kind detected");
  assert.equal(T.blockedWorkerLabel(aRouter, "等你确认", wRouter), "待主路由处理", label + ": blockedWorkerLabel returns 待主路由处理");
  assert.ok(pendingBarEl.innerHTML.includes("待主路由处理"), label + ": bottom pending bar shows 待主路由处理");
  assert.ok(pendingBarEl.innerHTML.includes("pending-dot is-router"), label + ": bottom pending bar uses soft router dot");
  assert.ok(pendingBarEl.innerHTML.includes("pending-kind is-router"), label + ": bottom pending bar uses soft router tag");
  assert.equal(pendingBarEl.innerHTML.includes("终端审批"), false, label + ": bottom pending bar must NOT say 终端审批 for bypass router-handled dialog");

  const sideRouter = T.itemSpec(aRouter);
  assert.ok(sideRouter.html.includes("待主路由处理"), label + ": sidebar shows 待主路由处理");
  assert.ok(sideRouter.html.includes("is-blocked-router"), label + ": sidebar uses calm is-blocked-router row class");
  assert.ok(sideRouter.html.includes("sub-muted"), label + ": sidebar uses calm sub-muted class");
  assert.equal(sideRouter.html.includes("等你确认"), false, label + ": sidebar must NOT say 等你确认 for router-handled dialog");

  const dispRouter = T.resolveSuperSpawnDispatchInfo({ id: "e1", ref: "wk-router", at: "2026-12-26T01:05:00Z" }, "2026-12-26T01:05:00Z", new Map([["wk-router", wRouter]]));
  assert.equal(dispRouter.dlStateText, "待主路由处理", label + ": dispatch capsule shows 待主路由处理");
  assert.ok(dispRouter.dlIndHtml.includes("is-muted"), label + ": dispatch capsule uses calm muted dot");
  assert.equal(dispRouter.dlStateCls, "", label + ": dispatch capsule drops orange is-attn");

  T.setActiveWorker("w:wk-router", "wk-router", "w2:p1");
  T.drawWdLive({ status: "blocked", asking: true, blocked_kind: "router", approval: routineApproval });
  T.syncWorkerDrawerMeta();
  assert.equal(wdStatusEl.className, "status blocked is-router-handled", label + ": drawer status uses calm is-router-handled");
  assert.ok(wdStatusEl.innerHTML.includes("待主路由处理"), label + ": drawer status shows 待主路由处理");
  assert.equal(wdPeekNoteEl.textContent, "待主路由处理 · 也可在上方直接操作", label + ": drawer peek note distinguishes router-handled dialog");
  assert.ok(wdLiveEl.innerHTML.includes("待主路由处理"), label + ": drawer ask card shows 待主路由处理");
  assert.equal(wdLiveEl.innerHTML.includes("需要你确认"), false, label + ": drawer ask card must NOT say 需要你确认");

  T.setView("pane", "w2:p1");
  T.renderHead();
  assert.equal(dStatusEl.className, "status blocked is-router-handled", label + ": pane header uses calm is-router-handled");
  assert.ok(dStatusEl.innerHTML.includes("待主路由处理"), label + ": pane header shows 待主路由处理");

  // ── 2) Quota-exhausted error worker AND transient quota dialog: clear "额度已满 / 配额受限" ──
  T.setSup({ router: { alive: true, status: "idle", error: { code: "quota" } }, entries: [], workers: [wQuotaErr], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [aQuotaErr, aQuotaDlg], shells: [], machines: [] });
  T.setView("collie", null);
  assert.equal(T.routerErrorHeadState({ error: { code: "quota" } }).human, "配额受限", label + ": router quota error head state");

  T.setActiveWorker("w:wk-quota", "wk-quota", "w3:p1");
  T.drawWdLive({ status: "error", error_kind: "quota" });
  T.syncWorkerDrawerMeta();
  assert.equal(wdStatusEl.className, "status error", label + ": quota error drawer keeps error status");
  assert.ok(wdStatusEl.innerHTML.includes("额度已满"), label + ": quota error drawer header shows 额度已满");
  assert.ok(wdErrBanner.innerHTML.includes("额度已满") && wdErrBanner.innerHTML.includes("配额受限"), label + ": quota error banner shows 额度已满 + 配额受限 hint");
  assert.equal(wdPeekNoteEl.textContent, "配额受限 · 等待主路由切换或稍后重试", label + ": quota error drawer peek note");

  const sideQuota = T.itemSpec(aQuotaErr);
  assert.ok(sideQuota.html.includes("额度已满") && sideQuota.html.includes("配额受限"), label + ": sidebar shows 额度已满 / 配额受限");

  const dispQuota = T.resolveSuperSpawnDispatchInfo({ id: "e2", ref: "wk-quota", at: "2026-12-26T01:06:00Z" }, "2026-12-26T01:06:00Z", new Map([["wk-quota", wQuotaErr]]));
  assert.equal(dispQuota.dlStateText, "额度已满", label + ": dispatch capsule shows 额度已满");

  // Transient quota dialog in bottom pending bar & ask card
  T.syncSuperAskFromLive("w4:p1", "ext-agy", { status: "blocked", asking: true, blocked_kind: "quota", approval: quotaApproval });
  T.renderPendingBar();
  assert.ok(pendingBarEl.innerHTML.includes("配额受限"), label + ": bottom pending bar tags quota dialog as 配额受限");
  assert.ok(pendingBarEl.innerHTML.includes("pending-dot is-quota"), label + ": bottom pending bar uses quota dot");
  assert.equal(pendingBarEl.innerHTML.includes("终端审批"), false, label + ": bottom pending bar must NOT tag quota dialog as 终端审批");
  assert.ok(T.askHTML(quotaApproval, "外部配额窗", { blockedKind: "quota" }).includes("配额受限"), label + ": askHTML shows 配额受限 for quota dialog");

  // ── 3) Human ask-before-tool confirmation keeps orange "等你确认 / 终端审批" & sorts first ──
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [wHuman, wRouter], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [aRouter, aHuman], shells: [], machines: [] });
  T.setView("collie", null);
  T.syncSuperAskFromLive("w1:p1", "wk-human", { status: "blocked", asking: true, approval: permApproval });
  T.syncSuperAskFromLive("w2:p1", "wk-router", { status: "blocked", asking: true, blocked_kind: "router", approval: routineApproval });
  T.setPendingOpen(true);
  T.renderPendingBar();

  const items = T.blockedAskPendingItems();
  assert.equal(items.length, 2, label + ": both human and router asks listed");
  assert.equal(items[0].paneId, "w1:p1", label + ": human approval sorts ahead of router-handled dialog even when older");
  assert.ok(pendingBarEl.innerHTML.includes("终端审批"), label + ": collapsed bar surfaces human 终端审批 first");
  assert.ok(pendingListEl.innerHTML.includes("终端审批") && pendingListEl.innerHTML.includes("待主路由处理"), label + ": expanded pending list distinguishes 终端审批 vs 待主路由处理");

  T.setActiveWorker("w:wk-human", "wk-human", "w1:p1");
  T.drawWdLive({ status: "blocked", asking: true, approval: permApproval });
  T.syncWorkerDrawerMeta();
  assert.equal(wdStatusEl.className, "status blocked", label + ": human approval keeps orange status blocked");
  assert.ok(wdStatusEl.innerHTML.includes("等你确认"), label + ": human approval drawer header keeps 等你确认");
  assert.equal(wdPeekNoteEl.textContent, "等待你确认 · 请在上方审批", label + ": human approval peek note preserved");
  assert.ok(wdLiveEl.innerHTML.includes("需要你确认"), label + ": human approval ask card keeps 需要你确认");

  // ── 4) workerStateFingerprint invalidates when blocked_kind or error_kind changes ──
  const fp1 = T.workerStateFingerprint();
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [{ ...wRouter, blocked_kind: "" }], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [{ ...aRouter, blocked_kind: "" }], shells: [], machines: [] });
  assert.notEqual(T.workerStateFingerprint(), fp1, label + ": workerStateFingerprint must invalidate on blocked_kind change");

  // ── 5) English i18n alignment ──
  sandbox.CollieI18n.setLang("en", { notify: false });
  assert.equal(T.blockedWorkerLabel(aRouter, "Needs input", wRouter), "Router handling", label + ": EN router label");
  assert.equal(T.blockedWorkerLabel(aQuotaDlg, "Needs input", null), "Quota limit", label + ": EN quota label");
  assert.equal(T.blockedWorkerLabel(aHuman, "Needs input", wHuman), "Needs input", label + ": EN human label");
  assert.equal(T.pendingItemMeta({ kind: "ask", blockedKind: "router", who: "wk" }).actionLabel, "Router handling", label + ": EN pending router tag");
  assert.equal(T.pendingItemMeta({ kind: "ask", blockedKind: "quota", who: "wk" }).actionLabel, "Quota limited", label + ": EN pending quota tag");
  assert.equal(T.pendingItemMeta({ kind: "ask", blockedKind: "human", who: "wk" }).actionLabel, "Approval", label + ": EN pending human tag");

  // ── 6) P1-3: Frontend isQuotaDialogObj & isQuotaErrorText positive/negative matrix ──
  assert.equal(T.isQuotaDialogObj({
    question: "Quota limit reached\nYou have reached your Google AI Ultra quota limit for Gemini 3.1 Pro.",
    choices: [{ label: "Add AI credits" }, { label: "Switch model" }, { label: "Not now" }],
  }), true, label + ": real Antigravity quota dialog matches");
  assert.equal(T.isQuotaDialogObj({
    question: "You've hit your 5-hour limit",
    choices: [{ label: "Switch to Haiku 4.5" }, { label: "Add extra usage" }],
  }), true, label + ": real model-anchored switch matches");
  for (const [negName, negAsk] of [
    ["negation_en", { question: "No usage limit reached", choices: [{ label: "Switch model" }, { label: "Not now" }] }],
    ["negation_contraction", { question: "Quota limit isn't reached yet", choices: [{ label: "Switch model" }, { label: "Not now" }] }],
    ["negation_zh", { question: "配额未满，无需处理", choices: [{ label: "切换模型" }, { label: "暂不处理" }] }],
    ["status_remaining", { question: "Daily limit is at 80% remaining", choices: [{ label: "Switch model" }, { label: "Not now" }] }],
    ["multiline_business_prod_q", { question: "Customer hit daily limit.\nShould we switch to prod?", choices: [{ label: "Switch to prod" }, { label: "Cancel" }] }],
    ["declarative_switch_to_prod", { question: "Daily limit reached on staging.", choices: [{ label: "Switch to prod" }, { label: "Cancel" }] }],
    ["fallback_to_cache", { question: "Daily limit exceeded on upstream.", choices: [{ label: "Fall back to cache" }, { label: "Cancel" }] }],
    ["multiline_question_even_with_model", { question: "Daily limit exceeded.\nWhich model should benchmark use?", choices: [{ label: "Switch to Gemini Flash" }, { label: "Cancel" }] }],
    ["multiselect_tab_bar", { question: "☐ Scope  ☐ Quota\nDaily limit reached", choices: [{ label: "Switch to Gemini Flash" }, { label: "Cancel" }] }],
    ["meta_prose", { question: "Design choice for Quota limit reached menu", choices: [{ label: "Switch model" }, { label: "Not now" }] }],
    ["tool_permission", { question: "Run this command?\nrg 'Quota limit reached'", choices: [{ label: "Yes, run command" }, { label: "Switch model" }] }],
  ]) {
    assert.equal(T.isQuotaDialogObj(negAsk), false, label + ": isQuotaDialogObj must reject " + negName);
    assert.equal(T.resolveBlockedDialogKind(aHuman, wHuman, negAsk), "human", label + ": resolveBlockedDialogKind must NOT override rejected " + negName + " to quota");
  }

  // ── 7) P2-2: Hard-quota failed worker reaches worker.peekQuotaEnded in Worker Drawer ──
  sandbox.CollieI18n.setLang("zh", { notify: false });
  const wQuotaFail = { name: "wk-q-fail", label: "配额失败任务", pane_id: "", kind: "agy", status: "failed", ended: true, error_kind: "quota", last_error: "Quota limit reached (resets in 2h)", created_at: "2026-12-26T01:08:00Z" };
  const wPlainFail = { name: "wk-plain-fail", label: "普通失败任务", pane_id: "", kind: "agy", status: "failed", ended: true, last_error: "exit status 1", created_at: "2026-12-26T01:09:00Z" };
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [wQuotaFail, wPlainFail], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [], shells: [], machines: [] });
  T.setActiveWorker("w:wk-q-fail", "wk-q-fail", "");
  T.syncWorkerDrawerMeta();
  assert.equal(wdPeekNoteEl.textContent, "额度已满 · 任务已暂停，可切换模型继续", label + ": failed quota worker reaches worker.peekQuotaEnded");
  assert.ok(wdStatusEl.innerHTML.includes("额度已满"), label + ": failed quota worker header shows 额度已满");
  assert.equal(wdErrBanner.hidden, false, label + ": failed quota worker shows error banner");
  assert.ok(wdErrBanner.innerHTML.includes("额度已满"), label + ": failed quota worker banner mentions 额度已满");

  T.setActiveWorker("w:wk-plain-fail", "wk-plain-fail", "");
  T.syncWorkerDrawerMeta();
  assert.equal(wdPeekNoteEl.textContent, "任务已结束 · 只读记录", label + ": non-quota failed worker keeps generic peekEnded");
  assert.equal(wdErrBanner.hidden, true, label + ": non-quota failed worker keeps error banner hidden");

  // ── 8) P2-3: External pane loadSuperAsk upgrading blockedKind to quota triggers LIVE_SIDE | LIVE_HEAD ──
  const extPane = { pane_id: "w9:p1", name: "ext-agy-up", label: "外部配额升级", kind: "agy", status: "blocked", is_agent: true, cwd: "/tmp/repo", created_at: "2026-12-26T01:10:00Z" };
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [], pending: [], pinned: [] });
  T.setState({ ok: true, agents: [extPane], shells: [], machines: [] });
  T.pqAsksMap().set("w9:p1", { at: 0, a: routineApproval, asking: true, blockedKind: "", loading: false, sending: false });
  T.takeSchedMasks();
  T.setFetch(async () => ({
    ok: true, status: 200,
    headers: { get: () => "application/json" },
    text: async () => JSON.stringify({ asking: true, blocked_kind: "quota", approval: quotaApproval }),
    json: async () => ({ asking: true, blocked_kind: "quota", approval: quotaApproval }),
  }));
  await T.loadSuperAsk("w9:p1", true);
  const masks = T.takeSchedMasks();
  const wantMask = T.LIVE_SIDE | T.LIVE_HEAD;
  assert.ok(masks.some((m) => (m & wantMask) === wantMask), label + ": loadSuperAsk quota upgrade must trigger LIVE_SIDE|LIVE_HEAD, got masks=" + JSON.stringify(masks));
  assert.equal(T.pqAsksMap().get("w9:p1")?.blockedKind, "quota", label + ": loadSuperAsk stored upgraded blockedKind=quota");

  // ── 9) P1-1: Mobile Home v0.5.1 3-state alignment, _mobHomeSig, and #mob-live-err ──
  T.setWidth(390);
  const mobPendingList = getEl("#mob-pending-list");
  const mobLiveErr = getEl("#mob-live-err");
  const mobTopicsList = getEl("#mob-topics-list");

  // 9a) Only router-handled blocked worker -> NOT orange warn in #mob-pending-list, and #mob-live-err stays hidden (0)!
  T.setSup({
    router: { alive: true, status: "idle" },
    entries: [],
    workers: [wRouter],
    topics: [{ root_id: "e50", latest_id: "e51", latest_at: new Date().toISOString(), topic: "自动接管话题", title: "自动接管话题", total_count: 3, stuck: true, active_workers: ["wk-router"] }],
    pending: [],
    todos: [],
    pinned: [],
  });
  T.setState({ ok: true, agents: [aRouter], shells: [], machines: [{ id: "", name: "dev", local: true, online: true }] });
  T.syncSuperAskFromLive("w2:p1", "wk-router", { status: "blocked", asking: true, blocked_kind: "router", approval: routineApproval });
  T.setView(null, null);
  T.renderSide();
  assert.equal(mobLiveErr.hidden, true, label + ": mobile #mob-live-err excludes blocked_kind=router");
  assert.ok(mobPendingList.innerHTML.includes("待主路由处理") && mobPendingList.innerHTML.includes("mh-dot is-muted"), label + ": mobile pending shows calm 待主路由处理 for router");
  assert.equal(mobPendingList.innerHTML.includes("mh-dot is-warn"), false, label + ": mobile pending must NOT show orange warn dot for router");
  assert.ok(mobTopicsList.innerHTML.includes("待主路由处理") && mobTopicsList.innerHTML.includes("mh-dot is-muted"), label + ": mobile topic shows calm router state instead of orange stuck");

  // 9b) Mutating same pane's blocked_kind router -> quota invalidates _mobHomeSig and switches to danger quota UI + #mob-live-err=1!
  const aRouterNowQuota = { ...aRouter, blocked_kind: "quota" };
  const wRouterNowQuota = { ...wRouter, blocked_kind: "quota" };
  T.setSup({
    router: { alive: true, status: "idle" },
    entries: [],
    workers: [wRouterNowQuota],
    topics: [{ root_id: "e50", latest_id: "e51", latest_at: new Date().toISOString(), topic: "自动接管话题", title: "自动接管话题", total_count: 3, stuck: true, active_workers: ["wk-router"] }],
    pending: [],
    todos: [],
    pinned: [],
  });
  T.setState({ ok: true, agents: [aRouterNowQuota], shells: [], machines: [{ id: "", name: "dev", local: true, online: true }] });
  T.syncSuperAskFromLive("w2:p1", "wk-router", { status: "blocked", asking: true, blocked_kind: "quota", approval: quotaApproval });
  T.renderSide();
  assert.equal(mobLiveErr.hidden, false, label + ": mobile #mob-live-err counts quota blocked worker");
  assert.equal(mobLiveErr.textContent, "1 异常", label + ": mobile #mob-live-err shows 1 for quota worker");
  assert.ok(mobPendingList.innerHTML.includes("配额受限") && mobPendingList.innerHTML.includes("mh-dot is-danger"), label + ": _mobHomeSig invalidated and rendered danger 配额受限 row");
  assert.ok(mobTopicsList.innerHTML.includes("额度已满") && mobTopicsList.innerHTML.includes("mh-dot is-danger"), label + ": mobile topic switches to danger 额度已满");

  // 9c) All 3 states side-by-side on mobile home: human (warn), quota (danger), router (muted); #mob-live-err = 2 (human + quota, excluding router).
  T.setSup({ router: { alive: true, status: "idle" }, entries: [], workers: [wHuman, wRouter], topics: [], pending: [], todos: [], pinned: [] });
  T.setState({ ok: true, agents: [aRouter, aQuotaDlg, aHuman], shells: [], machines: [{ id: "", name: "dev", local: true, online: true }] });
  T.syncSuperAskFromLive("w1:p1", "wk-human", { status: "blocked", asking: true, approval: permApproval });
  T.syncSuperAskFromLive("w2:p1", "wk-router", { status: "blocked", asking: true, blocked_kind: "router", approval: routineApproval });
  T.syncSuperAskFromLive("w4:p1", "ext-agy", { status: "blocked", asking: true, blocked_kind: "quota", approval: quotaApproval });
  T.renderSide();
  assert.equal(mobLiveErr.textContent, "2 异常", label + ": mobile #mob-live-err counts human + quota (2) and excludes router");
  assert.ok(mobPendingList.innerHTML.includes("mh-dot is-warn"), label + ": mobile 3-state includes warn dot for human");
  assert.ok(mobPendingList.innerHTML.includes("mh-dot is-danger") && mobPendingList.innerHTML.includes("配额受限"), label + ": mobile 3-state includes danger 配额受限 for quota");
  assert.ok(mobPendingList.innerHTML.includes("mh-dot is-muted") && mobPendingList.innerHTML.includes("待主路由处理"), label + ": mobile 3-state includes muted 待主路由处理 for router");

  // English mobile check
  sandbox.CollieI18n.setLang("en", { notify: false });
  T.renderSide();
  assert.ok(mobPendingList.innerHTML.includes("Quota limited") && mobPendingList.innerHTML.includes("Router handling"), label + ": mobile EN quota + router tags");
  T.setWidth(1440);
}

(async () => {
  await runSuite("web", webAppSrc, webWorkerSrc);
  await runSuite("docs/demo", demoAppSrc, demoWorkerSrc);
  console.log("ALL QUOTA & BYPASS DIALOG UX TESTS PASSED");
})().catch((err) => { console.error(err); process.exit(1); });
`

	out, err := runNodeScript(t, "", script, webAppPath, demoAppPath, webWorkerPath, demoWorkerPath)
	if err != nil {
		t.Fatalf("node UX test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "ALL QUOTA & BYPASS DIALOG UX TESTS PASSED") {
		t.Fatalf("missing pass marker:\n%s", string(out))
	}
}
