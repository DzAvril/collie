package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTopbarSWRRefreshAndUnreadTopPad(t *testing.T) {
	t.Parallel()

	js := string(AppJS())

	// 1. Static contracts: SWR pre-auth / error recovery refreshes topbar,
	//    and collieUnreadTopPad guards #unread-sep against floating topbar overlap.
	for _, want := range []string{
		"function collieUnreadTopPad(sc)",
		"const topPad = collieUnreadTopPad(scroller);",
		"anchorOffset: placed.topPad,",
		"anchorOffset: collieUnreadTopPad(sc),",
		"collieUnreadTopPad(scBefore)",
		"if (typeof syncTopicStageUI === \"function\") syncTopicStageUI();",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("web/app.js missing %q", want)
		}
	}

	// Verify both boot SWR completion and non-401/403 catch branches call syncTopicStageUI.
	bootIdx := strings.Index(js, "cachePreAuth = false;\n    if (paintedFromCache)")
	if bootIdx < 0 {
		t.Fatal("web/app.js missing SWR cachePreAuth = false / paintedFromCache block")
	}
	swrBlock := js[bootIdx : bootIdx+400]
	if !strings.Contains(swrBlock, "syncTopicStageUI()") {
		t.Fatal("SWR pre-auth completion path must call syncTopicStageUI() when paintedFromCache && view === 'collie'")
	}
	catchIdx := strings.Index(js, "if (err?.gatewayAuth === true) showGatewayAuthToast(err);")
	if catchIdx < 0 {
		t.Fatal("web/app.js missing boot error gatewayAuth branch")
	}
	catchBlock := js[catchIdx : catchIdx+260]
	if !strings.Contains(catchBlock, "err?.status !== 401 && err?.status !== 403") || !strings.Contains(catchBlock, "syncTopicStageUI()") {
		t.Fatal("boot error branch must call syncTopicStageUI() for non-401/403 cached paints")
	}

	// 2. Runtime Node VM check of collieUnreadTopPad behavior.
	tmpDir := t.TempDir()
	appPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appPath, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `
const fs = require("node:fs");
const vm = require("node:vm");
const assert = require("node:assert/strict");

const src = fs.readFileSync(process.argv[1], "utf8");
const m = src.match(/const UNREAD_TOP_PAD = 14;[\s\S]*?function collieUnreadTopPad\(sc\)\s*\{[\s\S]*?\n  \}/);
assert.ok(m, "collieUnreadTopPad helper must exist in web/app.js");

let fakeScrollPadTop = "";
const ctx = vm.createContext({
  getComputedStyle: () => ({ scrollPaddingTop: fakeScrollPadTop }),
  Number, Math, parseFloat,
});
const collieUnreadTopPad = vm.runInContext("(() => { " + m[0] + "; return collieUnreadTopPad; })()", ctx);

assert.equal(collieUnreadTopPad(null), 14, "null scroller falls back to UNREAD_TOP_PAD (14)");
fakeScrollPadTop = "0px";
assert.equal(collieUnreadTopPad({}), 14, "0px scrollPaddingTop keeps floor 14");
fakeScrollPadTop = "10px";
assert.equal(collieUnreadTopPad({}), 14, "smaller scrollPaddingTop keeps floor 14");
fakeScrollPadTop = "72.4px";
assert.equal(collieUnreadTopPad({}), 72, "floating topbar scrollPaddingTop lifts unread top pad to 72px");
fakeScrollPadTop = "auto";
assert.equal(collieUnreadTopPad({}), 14, "non-numeric scrollPaddingTop falls back to 14");
`
	if out, err := runNodeScript(t, "", script, appPath); err != nil {
		t.Fatalf("collieUnreadTopPad VM test failed: %v\n%s", err, string(out))
	}
}
