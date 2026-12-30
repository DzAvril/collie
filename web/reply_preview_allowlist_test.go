package web

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplyPreviewAllowlistFrontend(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "06-super-render.js")
	raw, err := os.ReadFile(filepath.Join("js", "06-super-render.js"))
	if err != nil {
		t.Fatalf("read 06-super-render.js: %v", err)
	}
	if err := os.WriteFile(srcPath, raw, 0o600); err != nil {
		t.Fatalf("write temp 06-super-render.js: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

const src = fs.readFileSync(process.argv[1], "utf8");
const start = src.indexOf("  const TIMER_QUOTE_WHO_RE =");
const end = src.indexOf("\n  function buildSuperUserItem(");
if (start < 0 || end < 0 || end <= start) {
  throw new Error("could not locate quote render slice in 06-super-render.js");
}
const slice = src.slice(start, end);

const sandbox = {
  console,
  Math,
  Date,
  RegExp,
  String,
  Number,
  Boolean,
  Array,
  Object,
  Map,
  Set,
  ICON_RE_CHEV: "<svg/>",
  ROUTER: "collie",
  tx: (_k, def) => def || _k,
  esc: (s) => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"),
  plainLine: (s) => String(s ?? "").replace(/\s+/g, " ").trim(),
  entryKey: (e) => e?.id || "",
  normalizeTopicKey: (s) => String(s || "").trim().toLowerCase(),
  fnvHashStr: (h, s) => { for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619); return h >>> 0; },
  clipThreadTitle: (s) => String(s || "").slice(0, 22),
  isThreadPreviewRedundant: () => false,
  normalizeThreadCompareText: (s) => String(s || "").trim().toLowerCase(),
  quoteWhoLabel: (who) => String(who || "").trim(),
  identityDisplayName: () => "Collie",
  isPickQuoteWho: (who) => /^(?:你选择了|You picked)$/.test(String(who || "").trim()),
  isHiddenSuperEntry: (e) => e?.role === "event",
  isPeerEventRef: () => false,
  cleanSelectionQuoteText: (s) => String(s || "").trim(),
  formatExcerptQuotes: (s) => "「" + s + "」",
  formatQuoteSnippet: (t) => ({ plain: String(t || "").trim(), html: String(t || "").trim() }),
  renderExternalQuoteHtml: (q) => "<div class=\"ext-re\">" + q.text + "</div>",
};
sandbox.globalThis = sandbox;
vm.runInNewContext(slice, sandbox);

const { isInternalControlPlaneQuoteText, isDisplayableQuotePreview, renderSuperQuoteHtml } = sandbox;

// 1. Control-plane text detector & allowlist predicate
assert.equal(isInternalControlPlaneQuoteText("watchdog: worker wk-1 no progress for 15m ('working'). Check ` + "`collie show wk-1`" + `."), true);
assert.equal(isInternalControlPlaneQuoteText("worker wk-2 stuck in 'starting' for 120s."), true);
assert.equal(isInternalControlPlaneQuoteText("report from wk-3: internal trace"), true);
assert.equal(isInternalControlPlaneQuoteText("帮我修一下暗色模式按钮"), false);

assert.equal(isDisplayableQuotePreview({ who: "你", text: "帮我修一下暗色模式" }, { role: "user" }), true);
assert.equal(isDisplayableQuotePreview({ who: "你选择了", text: "「方案 A」" }, { role: "collie", pick: { state: "picked", text: "方案 A" } }), true);
assert.equal(isDisplayableQuotePreview({ who: "群反馈·林同学", text: "按钮对比度偏低" }, null), true);
assert.equal(isDisplayableQuotePreview({ who: "wk-stuck", worker: "wk-stuck", text: "watchdog: worker wk-stuck no progress for 15m ('working')." }, null), false);
assert.equal(isDisplayableQuotePreview({ who: "system", text: "internal alert queue_id=42" }, null), false);
assert.equal(isDisplayableQuotePreview({ who: "candidate", text: "candidate probe" }, null), false);
assert.equal(isDisplayableQuotePreview({ who: "wk-1", text: "raw debug output" }, { role: "event", ref: "wk-1", tone: "done" }), false);

// 2. renderSuperQuoteHtml end-to-end checks
const emptyMap = new Map();
const emptyInfo = { byId: emptyMap };

// 2a. Normal human reply quote -> preserved
const hHuman = renderSuperQuoteHtml(
  { q: { entry: "u1", who: "你", text: "帮我排查登录超时" }, targetId: "u1", isWorkerQuote: false, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "登录排查", totalCount: 0, hasExplicitTopic: true, workerLabel: "", fullTitle: "" },
  { id: "c1", role: "collie", topic: "登录排查" },
  new Map([["u1", { id: "u1", role: "user", text: "帮我排查登录超时" }]]),
  emptyInfo,
  emptyInfo
);
assert.ok(hHuman.includes("登录排查") && hHuman.includes("帮我排查登录超时"), "human quote preserved: " + hHuman);

// 2b. Historical persisted watchdog entry WITH topic -> clean topic-only bar, NO alert text, NO worker name
const visibleText = (html) => String(html || "").replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
const titleAttr = (html) => (String(html || "").match(/\btitle="([^"]*)"/) || [])[1] || "";
const hWdTopic = renderSuperQuoteHtml(
  { q: { worker: "wk-stuck", who: "wk-stuck", text: "watchdog: worker wk-stuck no progress for 15m ('working'). Check ` + "`collie show wk-stuck`" + `." }, targetId: "", isWorkerQuote: true, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "夜间任务", totalCount: 0, hasExplicitTopic: true, workerLabel: "wk-stuck", fullTitle: "" },
  { id: "c-wd-topic", role: "collie", topic: "夜间任务" },
  emptyMap, emptyInfo, emptyInfo
);
assert.equal(visibleText(hWdTopic), "夜间任务", "watchdog entry with topic shows only clean topic text: " + hWdTopic);
assert.equal(titleAttr(hWdTopic), "夜间任务", "watchdog entry with topic shows only clean topic title: " + hWdTopic);
assert.ok(!visibleText(hWdTopic).includes("watchdog") && !visibleText(hWdTopic).includes("wk-stuck") && !hWdTopic.includes("no progress") && !hWdTopic.includes("collie show"),
  "watchdog historical entry must NOT leak raw alert text or worker name: " + hWdTopic);

// 2c. Historical persisted watchdog entry WITHOUT topic -> renders nothing
const hWdBare = renderSuperQuoteHtml(
  { q: { worker: "wk-stuck", who: "wk-stuck", text: "watchdog: worker wk-stuck stuck in 'starting' for 120s." }, targetId: "", isWorkerQuote: true, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "", totalCount: 0, hasExplicitTopic: false, workerLabel: "wk-stuck", fullTitle: "" },
  { id: "c-wd-bare", role: "collie" },
  emptyMap, emptyInfo, emptyInfo
);
assert.equal(hWdBare, "", "watchdog historical entry without topic must render empty string");

// 2d. Timer entry with raw execution prompt -> clean topic tag only, no raw prompt
const hTimer = renderSuperQuoteHtml(
  { q: { who: "定时", text: "每隔 15 分钟检查 worker:wk-stuck 进展并执行 collie status" }, targetId: "", isWorkerQuote: false, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "每日检查", totalCount: 0, hasExplicitTopic: true, workerLabel: "", fullTitle: "" },
  { id: "c-timer", role: "collie", topic: "每日检查" },
  emptyMap, emptyInfo, emptyInfo
);
assert.ok(hTimer.includes("每日检查"), "timer entry keeps topic tag: " + hTimer);
assert.ok(!hTimer.includes("worker:wk-stuck") && !hTimer.includes("collie status"), "timer entry must NOT leak raw prompt: " + hTimer);

// 2e. Historical system/candidate entry -> clean topic tag only, no internal debug text
const hSys = renderSuperQuoteHtml(
  { q: { who: "system", text: "candidate queue_id=99 timeout" }, targetId: "", isWorkerQuote: false, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "后台维护", totalCount: 0, hasExplicitTopic: true, workerLabel: "", fullTitle: "" },
  { id: "c-sys", role: "collie", topic: "后台维护" },
  emptyMap, emptyInfo, emptyInfo
);
assert.ok(hSys.includes("后台维护"), "system entry keeps topic tag: " + hSys);
assert.ok(!hSys.includes("queue_id=99") && !hSys.includes("candidate"), "system entry must NOT leak control-plane text: " + hSys);

// 2f. Historical worker entry pointing to a hidden event row -> clean topic tag only, no raw event text
const hEvent = renderSuperQuoteHtml(
  { q: { entry: "ev-1", worker: "wk-1", who: "wk-1", text: "internal turn-end trace" }, targetId: "ev-1", isWorkerQuote: true, isExcerpt: false, isExternalQuote: false, synthesizedTopic: false, openRoot: "", topicTitle: "任务收尾", totalCount: 0, hasExplicitTopic: true, workerLabel: "wk-1", fullTitle: "" },
  { id: "c-ev", role: "collie", topic: "任务收尾" },
  new Map([["ev-1", { id: "ev-1", role: "event", ref: "wk-1", tone: "done", text: "wk-1 完成了一轮" }]]),
  emptyInfo, emptyInfo
);
assert.ok(hEvent.includes("任务收尾"), "hidden event quote keeps topic tag: " + hEvent);
assert.ok(!hEvent.includes("internal turn-end trace"), "hidden event quote must NOT leak raw trace text: " + hEvent);

console.log("REPLY_PREVIEW_ALLOWLIST_FRONTEND_OK");
`

	out, err := runNodeScript(t, "", script, srcPath)
	if err != nil {
		t.Fatalf("reply preview allowlist frontend test failed: %v\n%s", err, string(out))
	}
	t.Log(string(out))
}
