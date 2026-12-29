package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPeerMigrateUIStaticAndVM verifies the minimal Hub migration UI surface:
//   - Exactly 1 new standard .pm-adv-row inside #peer-adv-details (#peer-migrate-btn)
//     plus compact inline status receipt (#peer-migrate-receipt) — zero new modals/tabs/settings rows;
//   - Button switches between "同步新地址给好友" and "重试未送达 (N)" based on pending_rebind_count,
//     posts {} or { retry: true } to /api/super/peers/migrate, and expands the compact receipt in-place;
//   - Memory import toast appends the address-sync hint when announce_suggested / peers_imported > 0;
//   - Bilingual i18n keys exist in both zh-CN and en dictionaries.
func TestPeerMigrateUIStaticAndVM(t *testing.T) {
	t.Parallel()

	panelsJS := string(AppPanelsJS())
	i18nBytes, err := rawFS.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}
	i18nSrc := string(i18nBytes)

	// 1. Static source contracts on web/app-panels.js and web/i18n.js.
	for _, needle := range []string{
		`id="peer-migrate-btn"`,
		`id="peer-migrate-receipt"`,
		`role="status"`,
		`/api/super/peers/migrate`,
		`pending_rebind_count`,
		`function formatPeerMigrateReceipt(`,
		`mem.importAnnounceSuffix`,
		`data.announce_suggested`,
	} {
		if !strings.Contains(panelsJS, needle) {
			t.Fatalf("web/app-panels.js missing %q", needle)
		}
	}

	// Verify #peer-adv-details contains exactly 6 .pm-adv-row rows (5 original + 1 hub migration row).
	advStart := strings.Index(panelsJS, `id="peer-adv-details"`)
	if advStart < 0 {
		t.Fatalf("web/app-panels.js missing #peer-adv-details")
	}
	advEnd := strings.Index(panelsJS[advStart:], `</details>`)
	if advEnd < 0 {
		t.Fatalf("web/app-panels.js missing closing </details> for #peer-adv-details")
	}
	advBlock := panelsJS[advStart : advStart+advEnd]
	if cnt := strings.Count(advBlock, `class="pm-adv-row"`); cnt != 6 {
		t.Fatalf("#peer-adv-details .pm-adv-row count = %d, want 6 (5 existing + 1 migrate row)", cnt)
	}

	// Verify bilingual i18n keys exist in both zh-CN and en sections.
	for _, key := range []string{
		`"mem.importAnnounceSuffix"`,
		`"peer.advMigrate"`,
		`"peer.migrateBtn"`,
		`"peer.migrateRetryBtn"`,
		`"peer.migratingBtn"`,
		`"peer.migrateUpdated"`,
		`"peer.migrateQueued"`,
		`"peer.migrateManual"`,
		`"peer.migrateUnsupported"`,
		`"peer.migrateSkippedPull"`,
		`"peer.migrateFailed"`,
	} {
		if c := strings.Count(i18nSrc, key+":"); c != 2 {
			t.Fatalf("web/i18n.js key %s occurrence count = %d, want 2 (zh-CN + en)", key, c)
		}
	}

	// 2. Lightweight Node VM check of formatPeerMigrateReceipt and button/receipt behavior.
	tmpDir := t.TempDir()
	i18nPath := filepath.Join(tmpDir, "i18n.js")
	panelsPath := filepath.Join(tmpDir, "app-panels.js")
	if err := os.WriteFile(i18nPath, i18nBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(panelsPath, []byte(panelsJS), 0o600); err != nil {
		t.Fatal(err)
	}

	script := `
const fs = require("fs");
const vm = require("vm");
const assert = require("assert");

const i18nSrc = fs.readFileSync(process.argv[1], "utf8");
const panelsSrc = fs.readFileSync(process.argv[2], "utf8");

// Extract and verify i18n formatting + formatPeerMigrateReceipt in an isolated VM.
const ctx = vm.createContext({
  window: {},
  localStorage: { getItem: () => null, setItem() {} },
  navigator: { language: "zh-CN" },
  document: { documentElement: { lang: "zh-CN", dataset: {}, setAttribute() {} }, querySelectorAll: () => [] },
  dispatchEvent() {},
  CustomEvent: function(name, opts) { this.type = name; this.detail = opts?.detail; },
  console,
});
ctx.window = ctx;
ctx.globalThis = ctx;
vm.runInContext(i18nSrc, ctx);

const tx = (k, fb, vars) => ctx.CollieI18n.t(k, vars, fb);
assert.strictEqual(tx("peer.advMigrate", "换机同步"), "换机同步");
assert.strictEqual(tx("peer.migrateBtn", "同步新地址给狗友"), "同步新地址给狗友");
assert.strictEqual(tx("peer.migrateRetryBtn", "重试未送达 ({n})", { n: 3 }), "重试未送达 (3)");
assert.ok(tx("mem.importAnnounceSuffix", "").includes("连接与高级详情"));

// Pull formatPeerMigrateReceipt body from app-panels.js and verify receipt formatting.
const m = panelsSrc.match(/function formatPeerMigrateReceipt\(res\)\s*\{[\s\S]*?\n  \}/);
assert.ok(m, "formatPeerMigrateReceipt not found in app-panels.js");
const fn = vm.runInContext("((tx) => { " + m[0] + "; return formatPeerMigrateReceipt; })", ctx)(tx);

assert.strictEqual(fn({ summary: { total: 0 } }), "当前无可同步狗友");
assert.strictEqual(fn({ retry: true, summary: { total: 0 } }), "当前无待重试狗友");
const mixed = fn({
  summary: {
    total: 5,
    updated: 2,
    queued_retry: 1,
    manual_required: 1,
    skipped_pull_client: 1,
  },
});
assert.ok(mixed.includes("已同步 2 位"), mixed);
assert.ok(mixed.includes("待重试 1 位"), mixed);
assert.ok(mixed.includes("需手动通知 1 位"), mixed);
assert.ok(mixed.includes("跳过主动拉取 1 位"), mixed);

// Switch to English and confirm bilingual output works cleanly.
ctx.CollieI18n.setLang("en");
assert.strictEqual(tx("peer.migrateRetryBtn", "重试未送达 ({n})", { n: 2 }), "Retry pending (2)");
assert.ok(tx("mem.importAnnounceSuffix", "").includes("Connection & advanced details"));
`
	out, err := runNodeScript(t, "", script, i18nPath, panelsPath)
	if err != nil {
		t.Fatalf("node VM test failed: %v\n%s", err, string(out))
	}
}
