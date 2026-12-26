package collie

import (
	"path/filepath"
	"testing"
)

func TestEngineBrandSVGGlyphsAndUnifiedHelper(t *testing.T) {
	t.Parallel()
	requireNode(t)
	root := filepath.Join("..", "..")
	script := `
const fs = require("fs");
const path = require("path");
const root = path.resolve(".");
const vm = require("vm");
const assert = require("assert");
const { readWebAppJS, readWebAppCSS } = require(path.resolve("scripts/web-bundle.cjs"));

const appSrc = readWebAppJS(path.resolve("."));
const demoAppSrc = fs.readFileSync(path.resolve("docs/demo/app.js"), "utf8");
const cssSrc = readWebAppCSS(path.resolve("."));
const demoCssSrc = fs.readFileSync(path.resolve("docs/demo/app.css"), "utf8");
const htmlSrc = fs.readFileSync(path.resolve("web/index.html"), "utf8");
const demoHtmlSrc = fs.readFileSync(path.resolve("docs/demo/index.html"), "utf8");
const i18nSrc = fs.readFileSync(path.resolve("web/i18n.js"), "utf8");
const demoI18nSrc = fs.readFileSync(path.resolve("docs/demo/i18n.js"), "utf8");

// 1) CSS contracts for balanced engine SVGs, restrained sidebar glyph weight, and icon containers across web & demo
for (const [name, css] of [["web/app.css", cssSrc], ["docs/demo/app.css", demoCssSrc]]) {
  for (const tok of [
    "svg.eng-fill { fill: currentColor; stroke: none; }",
    ".item .glyph { width: 26px; height: 22px; display: grid; place-items: center; color: var(--fg-3); transition: color .14s ease, opacity .14s ease; }",
    ".item .glyph svg { width: 15px; height: 15px; display: block; opacity: .88; transition: opacity .14s ease; }",
    ".item:hover .glyph, .item.active .glyph { color: var(--fg-2); }",
    ".item:hover .glyph svg, .item.active .glyph svg { opacity: 1; }",
    ".side.is-plan-a #recent-list .glyph svg { width: 14px; height: 14px; }",
    ".kind-card .kind-ico { display: grid; place-items: center; width: 26px; height: 26px; margin-bottom: 3px; }",
    ".kind-card .kind-ico svg { margin-bottom: 0; }",
    ".pick .pi svg, .pick-pop .pi svg { width: 15px; height: 15px; display: block; }",
    ".chp-eng-ico { display: inline-flex; align-items: center; justify-content: center; flex: none; width: 13px; height: 13px; color: currentColor; }",
    ".engine-ico { display: inline-flex; align-items: center; justify-content: center; flex: none; width: 15px; height: 15px; color: var(--fg-2); }",
  ]) {
    assert.ok(css.includes(tok), name + " missing " + tok);
  }
}

// 2) HTML launch kind cards use .kind-ico[data-glyph] instead of duplicated hardcoded SVGs
for (const [name, html] of [["web/index.html", htmlSrc], ["docs/demo/index.html", demoHtmlSrc]]) {
  const kindsIdx = html.indexOf('id="kinds"');
  assert.ok(kindsIdx > 0, name + " must have #kinds");
  const kindsSlice = html.slice(kindsIdx, html.indexOf("</p>", kindsIdx));
  assert.ok(!kindsSlice.includes("<svg"), name + " #kinds must hydrate icons from engineGlyph rather than inline SVGs");
  for (const g of ["claude", "codex", "agy", "doubao", "cursor", "pi", "omp"]) {
    assert.ok(kindsSlice.includes('class="kind-ico" data-glyph="' + g + '"'), name + " #kinds missing data-glyph=" + g);
  }
}

// 3) Bilingual i18n keys for worker.todoStepRatio synced between web & demo
for (const [name, src] of [["web/i18n.js", i18nSrc], ["docs/demo/i18n.js", demoI18nSrc]]) {
  assert.ok(src.includes('"worker.todoStepRatio": "第{step}/{total}步"'), name + " missing ZH worker.todoStepRatio");
  assert.ok(src.includes('"worker.todoStepRatio": "Step {step}/{total}"'), name + " missing EN worker.todoStepRatio");
}

// 4) JS wiring across web/app.js and docs/demo/app.js
for (const [name, src] of [["web/app.js", appSrc], ["docs/demo/app.js", demoAppSrc]]) {
  for (const tok of [
    "function engineGlyph(kind)",
    "function hydrateLaunchKindIcons()",
    "iconOf: engineGlyph,",
    '<span class="engine-ico" aria-hidden="true">${engineGlyph(kind)}</span>',
    "glyphHtml: engineGlyph(kind),",
    "glyphHtml: engineGlyph(e.kind),",
    "glyphHtml: engineGlyph(h.kind),",
    ">${engineGlyph(e.kind)}</span>",
    ">${engineGlyph(h.kind)}</span>",
    'const optIcon = (o) => o.dataset.glyph ?',
    '<span class="pi" aria-hidden="true">${engineGlyph(o.dataset.glyph)}</span>',
  ]) {
    assert.ok(src.includes(tok), name + " missing " + tok);
  }
}

// 5) Runtime VM verification of engineGlyph, aliases, plugin fallback, and chpEngineDropdownHtml
const glyphStart = appSrc.indexOf("const svgF = ");
const glyphEnd = appSrc.indexOf("function standalonePluginsFor(");
assert.ok(glyphStart > 0 && glyphEnd > glyphStart, "GLYPHS + engineGlyph slice found");
const ddStart = appSrc.indexOf("// @@ENGINE_DROPDOWN_START@@");
const ddEnd = appSrc.indexOf("// @@ENGINE_DROPDOWN_END@@");
assert.ok(ddStart > 0 && ddEnd > ddStart, "chpEngineDropdownHtml slice found");

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const env = vm.runInNewContext(
  "(function(esc, COLLIE_ICON_SRC){\n" +
    appSrc.slice(glyphStart, glyphEnd) + "\n" +
    appSrc.slice(ddStart, ddEnd) + "\n" +
    "return { GLYPHS, KIND_GLYPH_ALIAS, engineGlyph, pluginById, chpEngineDropdownHtml };\n" +
  "})"
)(esc, "/icon.svg");

// Airy open-line filled brand glyphs (radial starburst / hollow interlocking knot)
for (const k of ["claude", "codex"]) {
  const svg = env.engineGlyph(k);
  assert.ok(svg.startsWith('<svg class="eng-fill" viewBox="-1.5 -1.5 27 27" fill-rule="evenodd" aria-hidden="true" focusable="false">'), k + " must use eng-fill brand SVG wrapper");
  assert.ok(svg.includes("<path ") && svg.endsWith("</svg>"), k + " must contain valid path markup");
}
// Fine-stroke hollow glyphs (including Antigravity arch, Doubao folded ribbon, and Cursor isometric cube)
for (const k of ["agy", "doubao", "cursor", "pi", "omp", "agent", "plugin", "code", "spark", "shell"]) {
  const svg = env.engineGlyph(k);
  assert.ok(svg.startsWith('<svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">'), k + " must use 24x24 fine-stroke SVG wrapper");
  assert.ok(!svg.includes("eng-fill"), k + " must stay light hollow stroke rather than heavy solid fill");
  assert.ok(svg.includes("<path ") || svg.includes("<rect ") || svg.includes("<circle "), k + " must contain valid vector markup");
}
// Aliases & case/whitespace normalization
assert.equal(env.engineGlyph("antigravity"), env.engineGlyph("agy"), "antigravity alias");
assert.equal(env.engineGlyph("  Antigravity "), env.engineGlyph("agy"), "trimmed/case-insensitive alias");
assert.equal(env.engineGlyph("cursor-agent"), env.engineGlyph("cursor"), "cursor-agent alias");
assert.equal(env.engineGlyph("oh-my-pi"), env.engineGlyph("omp"), "oh-my-pi alias");
assert.equal(env.engineGlyph("openai"), env.engineGlyph("codex"), "openai alias");
assert.equal(env.engineGlyph("unknown-engine"), env.GLYPHS.agent, "unknown falls back to agent glyph");

// Custom plugin lookup via pluginById
env.pluginById.set("my-cli", { id: "my-cli", icon: "spark" });
assert.equal(env.engineGlyph("my-cli"), env.GLYPHS.spark, "registered plugin resolves custom icon");
env.pluginById.set("plain-cli", { id: "plain-cli", icon: "" });
assert.equal(env.engineGlyph("plain-cli"), env.GLYPHS.plugin, "plugin without icon resolves plugin glyph");
env.pluginById.set("plain-term", { id: "plain-term", icon: "terminal" });
assert.equal(env.engineGlyph("plain-term"), env.GLYPHS.shell, "generic plugin with terminal icon keeps shell glyph");

// Explicit brand icon on plugin overrides generic fallback
env.pluginById.set("custom-wrapper-a", { id: "custom-wrapper-a", icon: "claude" });
assert.equal(env.engineGlyph("custom-wrapper-a"), env.GLYPHS.claude, "explicit claude icon on plugin");
env.pluginById.set("custom-wrapper-b", { id: "custom-wrapper-b", icon: "codex" });
assert.equal(env.engineGlyph("custom-wrapper-b"), env.GLYPHS.codex, "explicit codex icon on plugin");
env.pluginById.set("custom-wrapper-c", { id: "custom-wrapper-c", icon: "antigravity" });
assert.equal(env.engineGlyph("custom-wrapper-c"), env.GLYPHS.agy, "explicit antigravity alias icon on plugin");

// Explicit non-generic custom icon still takes precedence over ID inference
env.pluginById.set("claude-spark", { id: "claude-spark", icon: "spark" });
assert.equal(env.engineGlyph("claude-spark"), env.GLYPHS.spark, "explicit spark icon wins over name inference");
env.pluginById.set("claude-chat", { id: "claude-chat", icon: "chat" });
assert.equal(env.engineGlyph("claude-chat"), env.GLYPHS.plugin, "explicit UI icon (chat) is not overridden by brand name inference");

// Generic icon (terminal/cpu/empty) falls back to detect_as then word-boundary ID inference
env.pluginById.set("alt-runner", { id: "alt-runner", icon: "terminal", detect_as: "codex" });
assert.equal(env.engineGlyph("alt-runner"), env.GLYPHS.codex, "detect_as resolves brand icon over generic terminal icon");
env.pluginById.set("claude-custom", { id: "claude-custom", icon: "terminal" });
assert.equal(env.engineGlyph("claude-custom"), env.GLYPHS.claude, "claude-custom with terminal icon infers claude glyph");
env.pluginById.set("codex-custom", { id: "codex-custom", icon: "cpu" });
assert.equal(env.engineGlyph("codex-custom"), env.GLYPHS.codex, "codex-custom with cpu icon infers codex glyph");

// Cold-start (before pluginById loads) word-boundary inference
assert.equal(env.engineGlyph("custom-claude"), env.GLYPHS.claude, "custom-claude cold-start infers claude");
assert.equal(env.engineGlyph("custom-codex"), env.GLYPHS.codex, "custom-codex cold-start infers codex");
assert.equal(env.engineGlyph("windows-codex-custom"), env.GLYPHS["windows-codex"], "windows-codex-custom infers windows-codex");
assert.equal(env.engineGlyph("my_gemini_cli"), env.GLYPHS.gemini, "my_gemini_cli infers gemini");

// Non-boundary / false-positive names must NOT match brand icons
for (const neg of ["myclaudex", "codexample", "my-api-cli", "pipeline-bot"]) {
  assert.equal(env.engineGlyph(neg), env.GLYPHS.agent, neg + " must not false-match a brand icon");
}

// pluginIconSVG handles brand icons, spark/code/agent/bot/shell, detect_as inference, and preserves explicit UI icons
const pIconStart = appSrc.indexOf("function pluginIconSVG(");
const pIconEnd = appSrc.indexOf("function pluginIsEnabledForPage(", pIconStart);
assert.ok(pIconStart > 0 && pIconEnd > pIconStart, "pluginIconSVG slice found");
const pEnv = vm.runInNewContext(
  "(function(esc, COLLIE_ICON_SRC, INT_ICONS){\n" +
    appSrc.slice(glyphStart, glyphEnd) + "\n" +
    appSrc.slice(pIconStart, pIconEnd) + "\n" +
    "return { GLYPHS, engineGlyph, pluginIconSVG, inferBrandGlyphKey, resolvePluginGlyphKey };\n" +
  "})"
)(esc, "/icon.svg", { gitforge: "<git/>", plug: "<plug/>", cpu: "<cpu/>", terminal: "<term/>", chat: "<chat/>" });
assert.equal(pEnv.pluginIconSVG({ id: "claude-spark", kind: "bridge", icon: "spark" }), pEnv.GLYPHS.spark, "pluginIconSVG renders spark glyph instead of cpu");
assert.equal(pEnv.pluginIconSVG({ id: "my-code", kind: "bridge", icon: "code" }), pEnv.GLYPHS.code, "pluginIconSVG renders code glyph");
assert.equal(pEnv.pluginIconSVG({ id: "my-bot", kind: "bridge", icon: "bot" }), pEnv.GLYPHS.agent, "pluginIconSVG renders agent glyph for bot");
assert.equal(pEnv.pluginIconSVG({ id: "claude-custom", kind: "bridge", icon: "terminal" }), pEnv.GLYPHS.claude, "pluginIconSVG infers claude for bridge with terminal icon");
assert.equal(pEnv.pluginIconSVG({ id: "alt-runner", kind: "bridge", icon: "cpu", detect_as: "codex" }), pEnv.GLYPHS.codex, "pluginIconSVG infers codex from detect_as");
assert.equal(pEnv.pluginIconSVG({ id: "claude-chat", kind: "bridge", icon: "chat" }), "<chat/>", "pluginIconSVG preserves explicit UI icon chat");
assert.equal(pEnv.pluginIconSVG({ id: "claude-custom", kind: "bridge", icon: "terminal" }, "terminal"), "<term/>", "explicit iconOverride wins over inference");

// Sidebar entry passes empty iconOverride when sidebar.icon is omitted so inference runs
assert.ok(appSrc.includes('const icon = String(sb?.icon || "").trim();'), "pluginSidebarEntry must not mask inference with p.icon");

// app-panels bridge exports inferBrandGlyphKey & resolvePluginGlyphKey, and removes hardcoded plugin glyph fallback
assert.ok(appSrc.includes("inferBrandGlyphKey, resolvePluginGlyphKey,"), "boot exports inferBrandGlyphKey and resolvePluginGlyphKey to panels bridge");
const panelsBridgeSrc = fs.readFileSync(path.join(root, "web/js/07p-panels-bridge.js"), "utf8");
assert.ok(panelsBridgeSrc.includes("inferBrandGlyphKey, resolvePluginGlyphKey,"), "07p-panels-bridge destructures inferBrandGlyphKey and resolvePluginGlyphKey");
const settingsSrc = fs.readFileSync(path.join(root, "web/js/10-inbox-timers-settings.js"), "utf8");
assert.ok(!settingsSrc.includes('data-glyph="plugin"'), "settingsWorkerKindOptsHTML must not hardcode data-glyph=plugin");

// Cold-start header race fixes
assert.ok(appSrc.includes("|| inferBrandGlyphKey(raw)) return k;"), "chpHeadEngineKind uses inferBrandGlyphKey");
assert.ok(appSrc.includes("renderSide();\n        renderTarget();\n        renderCollieHead();"), "loadAgentPlugins settle re-renders topbar header");

// CSS eng-fill cascade overrides fill:none/stroke:currentColor inside plugin cards and sidebar links
const intCss = fs.readFileSync(path.join(root, "web/css/04-integrations-peers.css"), "utf8");
assert.ok(intCss.includes(".int-logo svg.eng-fill { fill: currentColor; stroke: none; }"), "04-integrations-peers.css protects .int-logo svg.eng-fill");
const hdrCss = fs.readFileSync(path.join(root, "web/css/07-header-onboarding-sidebar.css"), "utf8");
assert.ok(hdrCss.includes(".nav-ico-lite svg.eng-fill"), "07-header-onboarding-sidebar.css protects .nav-ico-lite svg.eng-fill");
assert.ok(hdrCss.includes(".spp-ico svg.eng-fill"), "07-header-onboarding-sidebar.css protects .spp-ico svg.eng-fill");
const tokCss = fs.readFileSync(path.join(root, "web/css/00-tokens-layout.css"), "utf8");
assert.ok(tokCss.includes(".sr-btn svg.eng-fill { fill: currentColor; stroke: none; }"), "00-tokens-layout.css protects .sr-btn svg.eng-fill");

// Header engine dropdown & single-engine static pill embed icons cleanly
const ddHtml = env.chpEngineDropdownHtml({
  engines: [
    { kind: "claude", label: "Claude" },
    { kind: "antigravity", label: "Antigravity" },
  ],
  cur: "claude",
  open: true,
  triggerName: "Claude",
  iconOf: env.engineGlyph,
});
assert.ok(ddHtml.includes('<span class="chp-eng-ico" aria-hidden="true">' + env.engineGlyph("claude") + '</span>'), "trigger & current option include claude brand SVG");
assert.ok(ddHtml.includes('<span class="chp-eng-ico" aria-hidden="true">' + env.engineGlyph("agy") + '</span>'), "antigravity option resolves agy brand SVG");

const staticHtml = env.chpEngineDropdownHtml({
  engines: [{ kind: "codex", label: "Codex" }],
  cur: "codex",
  staticText: "引擎 · Codex",
  iconOf: env.engineGlyph,
});
assert.ok(staticHtml.includes('class="pop-id-engine chp-engine-static"'), "single-engine static pill class");
assert.ok(staticHtml.includes('<span class="chp-eng-ico" aria-hidden="true">' + env.engineGlyph("codex") + '</span>引擎 · Codex'), "single-engine static pill embeds codex SVG");
`
	if out, err := runNodeTest(t, root, script); err != nil {
		t.Fatalf("engine brand SVG & unified helper test failed: %v\n%s", err, string(out))
	}
}

func TestSilentAutoHibernationFrontendAndQuoteFilter(t *testing.T) {
	t.Parallel()

	// 1) Backend quote visibility filter matches frontend WORKER_SLEEP_CHATTER for legacy DB rows.
	legacySleepEntries := []*Entry{
		{ID: "e1", Role: "event", Ref: "mem-1", Tone: "info", Text: "已自动休眠 mem-1（为释放本机内存，记录已保留，随时可继续）"},
		{ID: "e2", Role: "event", Ref: "idle-1", Tone: "info", Text: "已自动休眠 idle-1（长时间闲置，记录已保留，随时可继续）"},
		{ID: "e3", Role: "event", Ref: "fault-1", Tone: "info", Text: "已自动休眠 fault-1（未能正常启动，已自动清理）"},
	}
	for _, e := range legacySleepEntries {
		if isVisibleTimelineEvent(e) {
			t.Fatalf("isVisibleTimelineEvent(%q) = true, want false for legacy auto-hibernation chatter", e.Text)
		}
	}
	// Raw worker report events are also hidden from main chat (aligned with frontend isHiddenSuperEntry).
	if isVisibleTimelineEvent(&Entry{ID: "e4r", Role: "event", Ref: "wk-1", Tone: "done", Text: "wk-1 回报：修复完成"}) {
		t.Fatalf("isVisibleTimelineEvent(worker report) = true, want false")
	}
	// Spawn bars and non-sleep router/system events must remain visible.
	visibleEntries := []*Entry{
		{ID: "e4", Role: "event", Ref: "wk-1", Tone: "spawn", Text: "派出 wk-1（codex）：修复完成"},
		{ID: "e5", Role: "event", Ref: "", Tone: "info", Text: "已自动休眠 测试系统消息"},
		{ID: "e6", Role: "event", Ref: routerName, Tone: "error", Text: "Collie 出错了：API Error"},
	}
	for _, e := range visibleEntries {
		if !isVisibleTimelineEvent(e) {
			t.Fatalf("isVisibleTimelineEvent(%q) = false, want true", e.Text)
		}
	}

	// 2) Frontend web/app.js & docs/demo/app.js hide legacy auto-hibernation chatter from chat:main and unread count.
	requireNode(t)
	root := filepath.Join("..", "..")
	script := `
const fs = require("fs");
const path = require("path");
const root = path.resolve(".");
const vm = require("vm");
const assert = require("assert");
const { readWebAppJS } = require(path.resolve("scripts/web-bundle.cjs"));

for (const [name, src] of [
  ["web/app.js", readWebAppJS(path.resolve("."))],
  ["docs/demo/app.js", fs.readFileSync(path.resolve("docs/demo/app.js"), "utf8")],
]) {
  const m = src.match(/const CHATTER =[\s\S]*?const isSubstantiveUnread = \(e\) => \{[\s\S]*?\n  \};/);
  assert.ok(m, name + " missing CHATTER/WORKER_SLEEP_CHATTER filter block");
  const filters = vm.runInNewContext("(function(){\nconst ROUTER = 'collie';\n" + m[0] + "\nreturn { workerChatter, isHiddenSuperEntry, isSubstantiveUnread };\n})()");

  for (const ev of [
    { id: "e1", role: "event", ref: "mem-1", tone: "info", text: "已自动休眠 mem-1（为释放本机内存，记录已保留，随时可继续）" },
    { id: "e2", role: "event", ref: "idle-1", tone: "info", text: "已自动休眠 idle-1（长时间闲置，记录已保留，随时可继续）" },
    { id: "e3", role: "event", ref: "fault-1", tone: "info", text: "已自动休眠 fault-1（未能正常启动，已自动清理）" },
  ]) {
    assert.equal(filters.workerChatter(ev), true, name + " workerChatter must match: " + ev.text);
    assert.equal(filters.isHiddenSuperEntry(ev), true, name + " isHiddenSuperEntry must hide: " + ev.text);
    assert.equal(filters.isSubstantiveUnread(ev), false, name + " isSubstantiveUnread must ignore: " + ev.text);
  }

  // Raw worker report events are also hidden from main chat by default, while dispatch bars, Collie replies, and errors remain visible.
  assert.equal(filters.isHiddenSuperEntry({ id: "e4", role: "event", ref: "wk-1", tone: "done", text: "wk-1 回报：已完成验收" }), true, name + " must hide raw worker report event");
  for (const ev of [
    { id: "e4s", role: "event", ref: "wk-1", tone: "spawn", text: "已派发任务 · 验收检查" },
    { id: "e5", role: "collie", ref: "collie", tone: "", text: "已自动休眠 mem-1 不是系统事件而是回复文本" },
    { id: "e6", role: "event", ref: "collie", tone: "error", text: "Collie 出错了：401" },
  ]) {
    assert.equal(filters.isHiddenSuperEntry(ev), false, name + " must keep visible: " + ev.text);
  }
}
`
	if out, err := runNodeTest(t, root, script); err != nil {
		t.Fatalf("frontend auto-hibernation filter test failed: %v\n%s", err, string(out))
	}
}
