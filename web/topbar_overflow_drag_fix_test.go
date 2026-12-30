package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTopbarOverflowWheelAndDragFixContracts(t *testing.T) {
	t.Parallel()

	css := string(AppCSS())
	js := string(AppJS())

	// 1. Conventional desktop flex shrink & opaque drag pill + absolute drop marker.
	for _, want := range []string{
		".tc-pin-item { flex: 0 1 auto; min-width: 88px; max-width: 144px; }",
		"min-width: 88px;",
		".tc-pin-item.is-dragging,\n#v-collie .d-head > .topic-crumb .tc-seg-item.tc-pin-item.is-dragging {",
		"background: var(--bg-2); opacity: 1; pointer-events: none; transition: none;",
		"content: \"\"; position: absolute; pointer-events: none; z-index: var(--z-header-pop);",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("AppCSS missing expected contract: %q", want)
		}
	}
	if strings.Contains(css, ".topic-crumb[data-drop]::after {\n  content: \"\"; position: fixed;") {
		t.Fatal("AppCSS must not use position: fixed for .topic-crumb[data-drop] pseudo-elements")
	}
	for _, banned := range []string{
		"position: fixed; pointer-events: none; z-index: var(--z-header-pop);",
		".tc-pin-item.is-dragging {\n  position: relative; z-index: 5; opacity: .88; pointer-events: none;\n}",
	} {
		if strings.Contains(css, banned) {
			t.Fatalf("AppCSS retained buggy drag rule: %q", banned)
		}
	}

	// 2. Runtime behavior check for wheel mapping, relative drop indicator coordinates, dx clamp, and SSE drag protection.
	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const js = fs.readFileSync(process.argv[1], "utf8");

// Wheel listener contract: extract exact listener block and execute against mock track.
const wheelMatch = js.match(/tcTrackEl\?\.addEventListener\?\.\("wheel",\s*(\(e\)\s*=>\s*\{[\s\S]*?\}),\s*(\{\s*passive:\s*false\s*\})\)/);
assert.ok(wheelMatch, "missing { passive: false } wheel listener on tcTrackEl");
const wheelFnBody = wheelMatch[1];
const makeTrack = (scrollWidth, clientWidth, scrollLeft = 0) => ({ scrollWidth, clientWidth, scrollLeft });
const runWheel = (track, ev) => {
  const fn = new Function("tcTrackEl", "return (" + wheelFnBody + ");")(track);
  fn(ev);
};

// Case A: overflowing vertical wheel maps to scrollLeft and prevents default.
{
  const tr = makeTrack(600, 400, 10);
  let prevented = false;
  runWheel(tr, { deltaY: 45, deltaX: 0, preventDefault() { prevented = true; } });
  assert.equal(tr.scrollLeft, 55);
  assert.equal(prevented, true);
}
// Case B: non-overflowing track lets vertical wheel pass through untouched.
{
  const tr = makeTrack(400, 400, 0);
  let prevented = false;
  runWheel(tr, { deltaY: 60, deltaX: 0, preventDefault() { prevented = true; } });
  assert.equal(tr.scrollLeft, 0);
  assert.equal(prevented, false);
}
// Case C: horizontal wheel is not hijacked.
{
  const tr = makeTrack(600, 400, 20);
  let prevented = false;
  runWheel(tr, { deltaY: 5, deltaX: 30, preventDefault() { prevented = true; } });
  assert.equal(tr.scrollLeft, 20);
  assert.equal(prevented, false);
}

// Relative drop indicator coordinates & clamp checks.
assert.ok(js.includes("const minDx = Math.min(0, trackR.left - itemR.left);"), "pointermove must clamp minDx to track left edge");
assert.ok(js.includes("const maxDx = Math.max(0, trackR.right - itemR.right);"), "pointermove must clamp maxDx to track right edge");
assert.ok(js.includes("const ox = tsbR ? tsbR.left + (tsbEl.clientLeft || 0) : 0;"), "drop-x must subtract tsbEl left + clientLeft");
assert.ok(js.includes("const oy = tsbR ? tsbR.top + (tsbEl.clientTop || 0) : 0;"), "drop-y must subtract tsbEl top + clientTop");
assert.ok(js.includes('tsbEl?.style?.setProperty?.("--drop-x", \x60${Math.round(gx - ox)}px\x60);'), "--drop-x must be relative to tsbEl padding box");
assert.ok(js.includes('tsbEl?.style?.setProperty?.("--drop-y", \x60${Math.round(refR.top + 3 - oy)}px\x60);'), "--drop-y must be relative to tsbEl padding box");

// SSE refresh drag protection checks.
assert.ok(js.includes('_tcDrag?.started && _tcDrag.item === btn ? " is-dragging" : ""'), "syncTopbarPinnedDom must preserve .is-dragging during SSE refresh");
assert.ok(js.includes("const draggingActive = !!_tcDrag?.started;"), "syncTopbarPinnedDom must guard DOM reorder/removal while dragging");
assert.ok(js.includes("if (!draggingActive) {\n      for (const ch of [...(tcTrackEl.children || [])]) {"), "syncTopbarPinnedDom must skip removing pins mid-drag");
assert.ok(js.includes("if (!draggingActive && (curPins.length !== nodes.length || curPins.some((c, i) => c !== nodes[i]))) {"), "syncTopbarPinnedDom must skip reordering pins mid-drag");
`
	jsPath := filepath.Join(t.TempDir(), "app.js")
	if err := os.WriteFile(jsPath, []byte(js), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	out, err := runNodeScript(t, "", script, jsPath)
	if err != nil {
		t.Fatalf("node runtime checks failed: %v\n%s", err, string(out))
	}
}
