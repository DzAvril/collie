package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkerDetailTimeDisplay(t *testing.T) {
	t.Parallel()

	// 1. Module size & CSS/i18n/demo parity contracts
	for _, rel := range []string{"js/13b-worker-time.js", "css/08b-worker-time.css"} {
		b, err := rawFS.ReadFile(rel)
		if err != nil {
			t.Fatalf("read web/%s: %v", rel, err)
		}
		lines := strings.Count(string(b), "\n")
		if lines >= 800 {
			t.Fatalf("web/%s must stay <800 lines, got %d", rel, lines)
		}
	}

	appCSS := string(AppCSS())
	demoCSS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	for _, pair := range [][2]string{{"web/app.css", appCSS}, {"docs/demo/app.css", string(demoCSS)}} {
		label, src := pair[0], pair[1]
		for _, want := range []string{
			".wd-head .wd-meta .wd-status-time",
			".wd-head .wd-meta .wd-time-extra",
			".wd-head .wd-meta .wd-time-stale",
			"@media (max-width: 760px)",
			".tl-step-ts",
			".turn > .msg.assistant.has-step-ts",
			".turn > .msg.assistant > .msg-step-ts",
		} {
			if !strings.Contains(src, want) {
				t.Fatalf("%s missing worker time CSS %q", label, want)
			}
		}
	}

	i18nBytes, err := rawFS.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}
	i18nSrc := string(i18nBytes)
	for _, want := range []string{
		`"worker.timeRan": "已跑 {dur}"`,
		`"worker.timeRan": "ran {dur}"`,
		`"worker.timeActiveAgo": "{ago} 前活跃"`,
		`"worker.timeActiveAgo": "active {ago} ago"`,
		`"worker.timeTook": "耗时 {dur}"`,
		`"worker.timeTook": "took {dur}"`,
		`"worker.timeTipRunning": "启动 {start}"`,
		`"worker.timeTipRunning": "Started {start}"`,
		`"worker.timeTipRunningActive": "启动 {start} · 最近活跃 {active}"`,
		`"worker.timeTipRunningActive": "Started {start} · Last active {active}"`,
		`"worker.timeTipEnded": "{start} – {end}（耗时 {dur}）"`,
		`"worker.timeTipEnded": "{start} – {end} (took {dur})"`,
		`"worker.timeTipEndedOnly": "结束于 {end}"`,
		`"worker.timeTipEndedOnly": "Ended {end}"`,
	} {
		if !strings.Contains(i18nSrc, want) {
			t.Fatalf("web/i18n.js missing %q", want)
		}
	}

	// 2. Runtime behavior across web/app.js + web/app-worker.js AND docs/demo/app.js + docs/demo/app-worker.js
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

function bootEnv(label, appPath, workerPath) {
  const raw = fs.readFileSync(appPath, "utf8");
  const idx = raw.lastIndexOf(marker);
  assert.ok(idx >= 0, label + ": missing boot marker");
  const workerRaw = fs.readFileSync(workerPath, "utf8");

  const storage = new Map();
  function makeEl(id = "", tag = "DIV") {
    const attrs = new Map();
    const cls = new Set();
    const el = {
      id, tagName: tag, nodeType: 1, hidden: false, innerHTML: "", textContent: "", title: "", value: "",
      dataset: {}, children: [], style: { setProperty() {}, removeProperty() {}, getPropertyValue: () => "" },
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
      addEventListener() {}, removeEventListener() {},
      append(...xs) { this.children.push(...xs); },
      appendChild(x) { this.children.push(x); return x; },
      remove() {}, focus() {}, blur() {},
      querySelector(sel) {
        if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
        return makeEl(sel || "");
      }, querySelectorAll: () => [], closest: () => null, contains: () => false,
      getBoundingClientRect: () => ({ top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0 }),
    };
    return el;
  }
  const byId = new Map();
  const getEl = (id) => { if (!byId.has(id)) byId.set(id, makeEl(id)); return byId.get(id); };

  const injected = raw.slice(0, idx) + "\n" +
    "  globalThis.__T = {\n" +
    "    formatWorkerStatusTime, renderWorkerStepTimeHtml, resolveWorkerTimeBounds,\n" +
    "    fmtWorkerDurCompact, fmtWorkerClock, groupThreadMsgs, renderTurnBlock, ensureTlState,\n" +
    "    buildAppWorkerHost, setLang: (l) => { window.CollieI18n.setLang(l); },\n" +
    "  };\n})();";

  const ctx = {
    console, Math, Date, JSON, RegExp, Array, Object, String, Number, Boolean, Set, Map, WeakMap, Promise, Error,
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
    setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
    requestAnimationFrame: () => 1, cancelAnimationFrame() {},
    performance: { now: () => 1000 },
    innerWidth: 1440, innerHeight: 900, devicePixelRatio: 2,
    navigator: { userAgent: "Mozilla/5.0", language: "zh-CN" },
    location: { protocol: "http:", host: "127.0.0.1:7788", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hash: "#/collie" },
    history: { state: null, replaceState() {}, pushState() {}, back() {}, go() {} },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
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
      hidden: false, visibilityState: "visible", activeElement: null, hasFocus: () => true,
      head: getEl("head"), body: getEl("body"), documentElement: getEl("html"), title: "Collie",
      addEventListener() {}, removeEventListener() {},
      querySelector(sel) {
        if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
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

  // Verify worker bundle mounts with formatWorkerStatusTime bridged cleanly
  const host = ctx.__T.buildAppWorkerHost();
  assert.equal(typeof host.fn.formatWorkerStatusTime, "function", label + ": worker host exports formatWorkerStatusTime");
  const wApi = ctx.window.__collieRegisterWorker(host);
  assert.ok(wApi, label + ": __collieRegisterWorker succeeds");

  return ctx.__T;
}

const nowMs = Date.UTC(2026, 11, 29, 17, 15, 0); // 2026-12-29 17:15:00 UTC (TZ=UTC)

for (const [label, appPath, workerPath] of [
  ["web", process.argv[1], process.argv[2]],
  ["docs/demo", process.argv[3], process.argv[4]],
]) {
  const T = bootEnv(label, appPath, workerPath);
  T.setLang("zh");

  // A. Running (working) with recent activity (<= 2m): shows only 已跑 6m, no stale suffix
  {
    const res = T.formatWorkerStatusTime({
      status: "working",
      isLive: true,
      supW: {
        status: "working",
        created_at: new Date(nowMs - 6 * 60 * 1000).toISOString(),
        last_active_at: new Date(nowMs - 60 * 1000).toISOString(),
      },
    }, { nowMs });
    assert.ok(res, label + ": running worker returns time info");
    assert.equal(res.isRunning, true);
    assert.equal(res.isStale, false);
    assert.equal(res.text, "已跑 6m");
    assert.ok(res.html.includes("已跑 6m") && !res.html.includes("wd-time-stale"), label + ": fresh running worker omits stale suffix");
    assert.ok(res.tip.includes("17:09") && res.tip.includes("17:14"), label + ": running tip includes start & active times, got " + res.tip);
  }

  // B. Running (waiting) with stale activity (> 2m via last_active_at): shows 已跑 14m · 5m 前活跃
  {
    const res = T.formatWorkerStatusTime({
      status: "waiting",
      isLive: true,
      supW: {
        status: "waiting",
        created_at: new Date(nowMs - 14 * 60 * 1000).toISOString(),
        last_active_at: new Date(nowMs - 5 * 60 * 1000).toISOString(),
      },
    }, { nowMs });
    assert.equal(res.isRunning, true);
    assert.equal(res.isStale, true);
    assert.equal(res.text, "已跑 14m · 5m 前活跃");
    assert.ok(res.html.includes("wd-time-extra") && res.html.includes("wd-time-stale"), label + ": stale running wraps extra in .wd-time-extra for mobile simplification");
    assert.ok(res.tip.includes("17:01") && res.tip.includes("17:10"), label + ": stale tip includes full start & last active times");
  }

  // B2. Running without explicit last_active_at falls back to transcript latest started_at
  {
    const res = T.formatWorkerStatusTime({
      status: "working",
      isLive: true,
      supW: {
        status: "working",
        created_at: new Date(nowMs - 10 * 60 * 1000).toISOString(),
      },
    }, {
      nowMs,
      msgs: [{ kind: "thought", text: "planning", started_at: nowMs - 4 * 60 * 1000 }],
    });
    assert.equal(res.isStale, true);
    assert.equal(res.text, "已跑 10m · 4m 前活跃");
  }

  // C. Ended same day: shows 耗时 18m · 17:08 with .wd-time-extra around end clock
  {
    const endMs = Date.UTC(2026, 11, 29, 17, 8, 0);
    const startMs = endMs - 18 * 60 * 1000;
    const res = T.formatWorkerStatusTime({
      status: "done",
      isLive: false,
      supW: {
        status: "done",
        ended: true,
        created_at: new Date(startMs).toISOString(),
        ended_at: new Date(endMs).toISOString(),
      },
    }, { nowMs });
    assert.equal(res.isRunning, false);
    assert.equal(res.text, "耗时 18m · 17:08");
    assert.ok(res.html.includes("wd-time-main") && res.html.includes("wd-time-extra") && res.html.includes("<time class=\"wd-time-end\""), label + ": ended wraps end clock in .wd-time-extra");
    assert.ok(res.tip.includes("16:50") && res.tip.includes("17:08") && res.tip.includes("18m"), label + ": ended tip has start-end and duration, got " + res.tip);
  }

  // D. Hibernated / Error / Gone cross-day: includes MM-DD HH:MM
  {
    const endMs = Date.UTC(2026, 11, 28, 22, 40, 0);
    const startMs = endMs - 75 * 60 * 1000;
    for (const st of ["hibernated", "error", "gone"]) {
      const res = T.formatWorkerStatusTime({
        status: st,
        isLive: false,
        supW: {
          status: st,
          hibernating: st === "hibernated",
          ended: true,
          created_at: new Date(startMs).toISOString(),
          ended_at: new Date(endMs).toISOString(),
        },
      }, { nowMs });
      assert.equal(res.text, "耗时 1h 15m · 12-28 22:40", label + ": cross-day " + st + " format");
    }
  }

  // E. Missing timestamps: returns null cleanly (no fake time)
  {
    assert.equal(T.formatWorkerStatusTime({ status: "working", isLive: true, supW: { status: "working" } }, { nowMs }), null);
    assert.equal(T.formatWorkerStatusTime({ status: "gone", isLive: false, supW: { status: "gone", ended: true } }, { nowMs }), null);
    assert.equal(T.renderWorkerStepTimeHtml(0), "");
    assert.equal(T.renderWorkerStepTimeHtml(null), "");
    assert.equal(T.renderWorkerStepTimeHtml("invalid"), "");
  }

  // F. English i18n check
  {
    T.setLang("en");
    const runRes = T.formatWorkerStatusTime({
      status: "working",
      isLive: true,
      supW: {
        status: "working",
        created_at: new Date(nowMs - 9 * 60 * 1000).toISOString(),
        last_active_at: new Date(nowMs - 3 * 60 * 1000).toISOString(),
      },
    }, { nowMs });
    assert.equal(runRes.text, "ran 9m · active 3m ago");
    assert.ok(runRes.tip.includes("Started") && runRes.tip.includes("Last active"));

    const endMs = Date.UTC(2026, 11, 29, 17, 8, 0);
    const doneRes = T.formatWorkerStatusTime({
      status: "done",
      isLive: false,
      supW: {
        status: "done",
        ended: true,
        created_at: new Date(endMs - 18 * 60 * 1000).toISOString(),
        ended_at: new Date(endMs).toISOString(),
      },
    }, { nowMs });
    assert.equal(doneRes.text, "took 18m · 17:08");
    assert.ok(doneRes.tip.includes("took 18m"));
    T.setLang("zh");
  }

  // G. Transcript step & reply HH:MM timestamps (gracefully hidden when started_at missing)
  {
    const t1 = Date.UTC(2026, 11, 29, 16, 52, 10);
    const t2 = Date.UTC(2026, 11, 29, 16, 54, 30);
    const msgs = [
      { kind: "user", text: "Run verification", started_at: t1 },
      { kind: "thought", text: "Checking build logs first", started_at: t1, duration_ms: 4200 },
      { kind: "tool", name: "Bash", input: "go test ./...", status: "done", started_at: t1 + 5000, duration_ms: 12000 },
      { kind: "assistant", text: "All checks passed cleanly.", started_at: t2 },
    ];
    const turns = T.groupThreadMsgs(msgs, { isLiveWorking: false, isEnded: true });
    assert.equal(turns.length, 1);
    const tlEl = { id: "wd-thread" };
    const tlState = T.ensureTlState(tlEl);
    tlState.openTurnIds.add(turns[0].id);
    const html = T.renderTurnBlock(turns[0], msgs, tlEl, {
      fullTask: "",
      tlState,
      foldEnabled: true,
      liveCtx: { isLiveWorking: false, isWaiting: false, isRetrying: false, isEnded: true },
      isEnded: true,
    });
    assert.ok(html.includes('class="tl-ts"') && html.includes(">16:52</time>"), label + ": capsule renders HH:MM timestamp");
    assert.ok(html.includes('class="tl-step-ts"') && html.includes(">16:52</time>"), label + ": expanded thought/tool steps render HH:MM timestamp");
    assert.ok(html.includes('has-step-ts') && html.includes('class="msg-step-ts"') && html.includes(">16:54</time>"), label + ": assistant reply renders HH:MM timestamp");

    // Missing started_at must emit zero <time> tags
    const msgsNoTs = [
      { kind: "user", text: "No timestamps" },
      { kind: "thought", text: "Thinking without ts" },
      { kind: "assistant", text: "Reply without ts" },
    ];
    const turnsNoTs = T.groupThreadMsgs(msgsNoTs, { isLiveWorking: false, isEnded: true });
    const tlEl2 = { id: "wd-thread" };
    const tlState2 = T.ensureTlState(tlEl2);
    tlState2.openTurnIds.add(turnsNoTs[0].id);
    const htmlNoTs = T.renderTurnBlock(turnsNoTs[0], msgsNoTs, tlEl2, {
      fullTask: "",
      tlState: tlState2,
      foldEnabled: true,
      liveCtx: { isLiveWorking: false, isWaiting: false, isRetrying: false, isEnded: true },
      isEnded: true,
    });
    assert.ok(!htmlNoTs.includes("<time "), label + ": missing started_at must hide timestamps without fabricating");
  }
}

console.log("ALL_WORKER_DETAIL_TIME_OK");
`

	if out, err := runNodeScript(t, ".", script, appJSPath, workerJSPath, demoAppPath, demoWorkerPath); err != nil {
		t.Fatalf("worker detail time test failed: %v\n%s", err, string(out))
	}
}
