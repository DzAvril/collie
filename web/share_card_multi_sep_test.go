package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareCardMultiMessageSeparator(t *testing.T) {
	t.Parallel()

	cssBytes, err := rawFS.ReadFile("share-card.css")
	if err != nil {
		t.Fatalf("read web/share-card.css: %v", err)
	}
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "share-card.css"))
	if err != nil {
		t.Fatalf("read docs/demo/share-card.css: %v", err)
	}
	for _, pair := range [][2]string{{"web/share-card.css", string(cssBytes)}, {"docs/demo/share-card.css", string(demoCSSBytes)}} {
		label, src := pair[0], pair[1]
		for _, want := range []string{
			".sc-msg-sep {",
			".sc-msg-sep-line {",
			"background: var(--sc-glass-divider);",
			".sc-msg-sep-time {",
			"color: var(--sc-fg-3);",
		} {
			if !strings.Contains(src, want) {
				t.Fatalf("%s missing multi-message separator rule %q", label, want)
			}
		}
	}

	jsPath := filepath.Join(t.TempDir(), "share-card.js")
	if err := os.WriteFile(jsPath, ShareCardJS(), 0o600); err != nil {
		t.Fatalf("write assembled share-card.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "share-card.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

for (const [label, p] of [["web/share-card.js", process.argv[1]], ["docs/demo/share-card.js", process.argv[2]]]) {
  const src = fs.readFileSync(p, "utf8");
  const idx = src.lastIndexOf("})();");
  assert.ok(idx > 0, label + ": missing IIFE tail");
  const patched = src.slice(0, idx) + "\n  globalThis.__SC_TEST = { buildDomCardHtml, layoutCardCanvas };\n})();";

  const ctx = {
    console, Math, Date, JSON, RegExp, Array, Object, String, Number, Boolean, Set, Map, WeakMap, Promise, Error,
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
    setTimeout: () => 1, clearTimeout() {},
    navigator: { userAgent: "Mozilla/5.0" },
    location: { protocol: "http:", host: "127.0.0.1:7788", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hash: "#/collie" },
    matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
    document: {
      documentElement: { dataset: {}, classList: { contains: () => false } },
      body: { classList: { contains: () => false } },
      querySelector: () => null, querySelectorAll: () => [],
      createElement: () => ({ getContext: () => null, style: {} }),
    },
  };
  ctx.window = ctx; ctx.globalThis = ctx; ctx.self = ctx;
  vm.createContext(ctx);
  vm.runInContext(patched, ctx, { filename: label });

  const { buildDomCardHtml, layoutCardCanvas } = ctx.__SC_TEST;
  const fakeMeasureCtx = {
    font: "",
    measureText: (s) => ({ width: String(s || "").length * 7.5 }),
  };
  const fakePal = {
    isDark: false,
    bodyFont: "sans-serif",
    monoFont: "monospace",
    fg: "#181715", fg2: "#555", fg3: "#888", line: "#ddd",
    glass: { dividerColor: "rgba(0,0,0,0.08)" },
  };
  const makeModel = (messages) => ({
    assistantName: "Collie",
    topic: "Release Check",
    shortMode: false,
    isSelectionExcerpt: false,
    showStamp: false,
    sanitize: false,
    redactedIds: new Set(),
    widthMode: "standard",
    messages,
  });

  // 1. Single Collie message: zero .sc-msg-sep / msg-sep ops (zero regression)
  {
    const m1 = makeModel([
      { id: "e1", role: "collie", at: "2026-12-29T17:20:00Z", time: "17:20", blocks: [{ type: "p", text: "Single message paragraph one.", rid: "b1" }] },
    ]);
    const html = buildDomCardHtml(m1);
    assert.ok(!html.includes("sc-msg-sep"), label + ": single message must not render .sc-msg-sep");
    const ops = layoutCardCanvas(fakeMeasureCtx, m1, fakePal).ops;
    assert.ok(!ops.some((o) => o.kind === "msg-sep"), label + ": single message must not emit Canvas msg-sep");
  }

  // 2. Two consecutive Collie messages with timestamps: renders .sc-msg-sep.has-time with second message's HH:MM
  {
    const m2 = makeModel([
      { id: "e1", role: "collie", at: "2026-12-29T17:20:00Z", time: "17:20", blocks: [{ type: "p", text: "First Collie update.", rid: "b1" }] },
      { id: "e2", role: "collie", at: "2026-12-29T17:24:00Z", time: "17:24", blocks: [{ type: "p", text: "Second independent Collie update.", rid: "b2" }] },
    ]);
    const html = buildDomCardHtml(m2);
    assert.ok(html.includes('class="sc-msg-sep has-time"'), label + ": consecutive Collie messages render .sc-msg-sep.has-time");
    assert.ok(html.includes('>17:24</time>'), label + ": separator displays second message time 17:24");
    assert.equal((html.match(/sc-ai-head/g) || []).length, 1, label + ": consecutive Collie messages still show single avatar header");
    const ops = layoutCardCanvas(fakeMeasureCtx, m2, fakePal).ops;
    const sepOps = ops.filter((o) => o.kind === "msg-sep");
    assert.equal(sepOps.length, 1, label + ": Canvas emits 1 msg-sep between 2 consecutive Collie messages");
    assert.equal(sepOps[0].time, "17:24", label + ": Canvas msg-sep carries 17:24");
  }

  // 3. Consecutive Collie messages WITHOUT timestamp: renders clean hairline without <time>
  {
    const mNoTime = makeModel([
      { id: "e1", role: "collie", at: "", time: "", blocks: [{ type: "p", text: "First update.", rid: "b1" }] },
      { id: "e2", role: "collie", at: "", time: "", blocks: [{ type: "p", text: "Second update.", rid: "b2" }] },
    ]);
    const html = buildDomCardHtml(mNoTime);
    assert.ok(html.includes('class="sc-msg-sep"') && !html.includes("sc-msg-sep-time"), label + ": no-time separator renders hairline without fake time");
    const ops = layoutCardCanvas(fakeMeasureCtx, mNoTime, fakePal).ops;
    const sepOps = ops.filter((o) => o.kind === "msg-sep");
    assert.equal(sepOps.length, 1);
    assert.equal(sepOps[0].time, "");
  }

  // 3b. hideTime=true privacy toggle omits separator time while keeping hairline
  {
    const mHide = {
      ...makeModel([
        { id: "e1", role: "collie", at: "2026-12-29T17:20:00Z", time: "17:20", blocks: [{ type: "p", text: "First update.", rid: "b1" }] },
        { id: "e2", role: "collie", at: "2026-12-29T17:24:00Z", time: "17:24", blocks: [{ type: "p", text: "Second update.", rid: "b2" }] },
      ]),
      hideTime: true,
    };
    const html = buildDomCardHtml(mHide);
    assert.ok(html.includes('class="sc-msg-sep"') && !html.includes("17:24"), label + ": hideTime=true must hide separator timestamp");
    const ops = layoutCardCanvas(fakeMeasureCtx, mHide, fakePal).ops;
    const sepOps = ops.filter((o) => o.kind === "msg-sep");
    assert.equal(sepOps.length, 1);
    assert.equal(sepOps[0].time, "", label + ": hideTime=true Canvas msg-sep omits time");
  }

  // 4. Role alternation (user -> collie -> user): uses .sc-turn-sep, NOT .sc-msg-sep
  {
    const mAlt = makeModel([
      { id: "e1", role: "user", at: "2026-12-29T17:20:00Z", time: "17:20", blocks: [{ type: "p", text: "Question 1", rid: "b1" }] },
      { id: "e2", role: "collie", at: "2026-12-29T17:21:00Z", time: "17:21", blocks: [{ type: "p", text: "Answer 1", rid: "b2" }] },
      { id: "e3", role: "user", at: "2026-12-29T17:22:00Z", time: "17:22", blocks: [{ type: "p", text: "Question 2", rid: "b3" }] },
    ]);
    const html = buildDomCardHtml(mAlt);
    assert.ok(html.includes('class="sc-turn-sep"'), label + ": collie->user keeps .sc-turn-sep");
    assert.ok(!html.includes("sc-msg-sep"), label + ": role alternation does not emit .sc-msg-sep");
  }
}

console.log("ALL_SHARE_CARD_MULTI_SEP_OK");
`

	if out, err := runNodeScript(t, ".", script, jsPath, demoJSPath); err != nil {
		t.Fatalf("share card multi-message separator test failed: %v\n%s", err, string(out))
	}
}
