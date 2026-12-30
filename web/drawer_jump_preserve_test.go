package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDismissOverlaysForJumpPreservesDesktopDockedWorker verifies that clicking
// an in-conversation quote/cite jump link on desktop (>1000px) keeps the docked
// right worker drawer and 3-column layout intact, while still dismissing the
// full-screen overlay worker drawer on narrow/mobile viewports (<=1000px).
func TestDismissOverlaysForJumpPreservesDesktopDockedWorker(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	demoAppPath := filepath.Join("..", "docs", "demo", "app.js")

	script := `
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

for (const [label, p] of [["web/app.js", process.argv[1]], ["docs/demo/app.js", process.argv[2]]]) {
  const src = fs.readFileSync(p, "utf8");
  const start = src.indexOf("    dismissOverlaysForJump() {");
  assert.ok(start >= 0, label + ": missing dismissOverlaysForJump");
  const end = src.indexOf("    closeRightDrawersForSwitch() {", start);
  assert.ok(end > start, label + ": missing closeRightDrawersForSwitch");
  const body = src.slice(start, end);

  assert.ok(
    body.includes("if (!isDesktopDrawerViewport()) {") && body.includes("closeWorkerDrawer({ immediate: true })"),
    label + ": dismissOverlaysForJump must guard closeWorkerDrawer with !isDesktopDrawerViewport()",
  );

  // Run extracted method in VM across desktop (1440px) and mobile (390px) viewports.
  function runCase(desktop, wideNotes) {
    let workerClosed = 0;
    let fileClosed = 0;
    let notesCleared = 0;
    const obj = vm.runInNewContext("({ " + body + " clearNotesOverlay(o) { if (!wideNotes) notesCleared++; } })", {
      isDesktopDrawerViewport: () => desktop,
      activeWorkerKey: "wk-1",
      closeWorkerDrawer: () => { workerClosed++; },
      closeFilePane: () => { fileClosed++; },
      notesOpen: true,
      wideNotes,
      $: (sel) => sel === "#app"
        ? { classList: { contains: (c) => c === "has-file" } }
        : sel === "#file-view" ? { hidden: false } : null,
    });
    // Track notesCleared through method override.
    obj.clearNotesOverlay = () => { if (!wideNotes) notesCleared++; };
    obj.dismissOverlaysForJump();
    return { workerClosed, fileClosed, notesCleared };
  }

  const desk = runCase(true, true);
  assert.equal(desk.workerClosed, 0, label + ": desktop jump keeps docked worker drawer open");
  assert.equal(desk.fileClosed, 0, label + ": desktop jump keeps docked file drawer open");
  assert.equal(desk.notesCleared, 0, label + ": wide desktop jump keeps floating notebook open");

  const mob = runCase(false, false);
  assert.equal(mob.workerClosed, 1, label + ": mobile jump closes overlay worker drawer");
  assert.equal(mob.fileClosed, 1, label + ": mobile jump closes overlay file drawer");
  assert.equal(mob.notesCleared, 1, label + ": mobile jump clears overlay notebook");
}

console.log("ALL_DRAWER_JUMP_PRESERVE_TESTS_OK");
`

	out, err := runNodeScript(t, ".", script, appJSPath, demoAppPath)
	if err != nil {
		t.Fatalf("node script failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ALL_DRAWER_JUMP_PRESERVE_TESTS_OK") {
		t.Fatalf("missing sentinel:\n%s", out)
	}
}
