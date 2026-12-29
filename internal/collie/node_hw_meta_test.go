package collie

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListDevicesExposesNodeHwMeta(t *testing.T) {
	h := newTestPeerHub(t, "hwtest")
	sup := h.sup

	now := time.Now()
	sup.nowFn = func() time.Time { return now }

	// Hub local machine (""): 64 cores, 234 GiB avail, normal pressure, low load, 2 active workers.
	sup.memGuard.mu.Lock()
	hubSt := sup.memGuard.entryLocked("")
	hubSt.sample = HostMemorySample{
		EffectiveCPUs:  64,
		TotalBytes:     256 * herdrGiB,
		AvailableBytes: 234 * herdrGiB,
		Load1:          4.2,
		Load1Sampled:   true,
	}
	hubSt.valid = true
	hubSt.level = memLevelNormal
	hubSt.fetchedAt = now

	// Online node "m-warn": 18 cores, 3.5 GiB avail, warning pressure, overloaded (load >= 2 * cpus).
	warnSt := sup.memGuard.entryLocked("m-warn")
	warnSt.sample = HostMemorySample{
		EffectiveCPUs:  18,
		TotalBytes:     32 * herdrGiB,
		AvailableBytes: 3*herdrGiB + 512*herdrMiB,
		Load1:          40.0,
		Load1Sampled:   true,
	}
	warnSt.valid = true
	warnSt.level = memLevelWarning
	warnSt.fetchedAt = now

	// Online node "m-crit": 8 cores, 0 avail (e.g. cgroup exhausted), critical pressure.
	critSt := sup.memGuard.entryLocked("m-crit")
	critSt.sample = HostMemorySample{
		EffectiveCPUs:  8,
		TotalBytes:     16 * herdrGiB,
		AvailableBytes: 0,
		Load1:          1.0,
		Load1Sampled:   true,
	}
	critSt.valid = true
	critSt.level = memLevelCritical
	critSt.fetchedAt = now
	sup.memGuard.mu.Unlock()

	// Seed auth devices and online/offline remote states.
	h.srv.auths.mu.Lock()
	h.srv.auths.devices["m-warn"] = &Device{ID: "m-warn", Name: "mac-warn", Kind: "machine"}
	h.srv.auths.devices["m-crit"] = &Device{ID: "m-crit", Name: "linux-crit", Kind: "machine"}
	h.srv.auths.devices["m-legacy"] = &Device{ID: "m-legacy", Name: "legacy-node", Kind: "machine"}
	h.srv.auths.devices["m-offline"] = &Device{ID: "m-offline", Name: "offline-node", Kind: "machine"}
	h.srv.auths.mu.Unlock()
	h.srv.herdr.mu.Lock()
	h.srv.herdr.remote["m-warn"] = &Machine{ID: "m-warn", Name: "mac-warn", Online: true}
	h.srv.herdr.remote["m-crit"] = &Machine{ID: "m-crit", Name: "linux-crit", Online: true}
	h.srv.herdr.remote["m-legacy"] = &Machine{ID: "m-legacy", Name: "legacy-node", Online: true}
	h.srv.herdr.mu.Unlock()

	// Seed active workers: 2 on hub (""), 1 on m-warn, 1 stopped on m-crit (should not count).
	sup.mu.Lock()
	sup.st.Workers["w-hub-1"] = &Worker{Name: "w-hub-1", Kind: "codex", Status: workerStatusWorking}
	sup.st.Workers["w-hub-2"] = &Worker{Name: "w-hub-2", Kind: "claude", Status: workerStatusWaiting}
	sup.st.Workers["w-warn-1"] = &Worker{Name: "w-warn-1", Kind: "codex", Machine: "m-warn", Status: workerStatusWorking}
	sup.st.Workers["w-crit-stopped"] = &Worker{Name: "w-crit-stopped", Kind: "codex", Machine: "m-crit", Status: workerStatusIdle, Stopped: true}
	sup.mu.Unlock()

	resp, raw := h.doOwner(http.MethodGet, "/api/devices", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/devices = %d: %s", resp.StatusCode, raw)
	}
	var payload struct {
		Hub     map[string]any   `json:"hub"`
		Devices []map[string]any `json:"devices"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode /api/devices: %v", err)
	}

	// Verify hub hw meta.
	if got := payload.Hub["cpus"]; got != float64(64) {
		t.Fatalf("hub.cpus = %v, want 64", got)
	}
	if got := payload.Hub["mem_avail_bytes"]; got != float64(234*herdrGiB) {
		t.Fatalf("hub.mem_avail_bytes = %v, want %d", got, 234*herdrGiB)
	}
	if got := payload.Hub["active_agents"]; got != float64(2) {
		t.Fatalf("hub.active_agents = %v, want 2", got)
	}
	if _, ok := payload.Hub["mem_pressure"]; ok {
		t.Fatalf("hub.mem_pressure must be omitted when normal, got %v", payload.Hub["mem_pressure"])
	}
	if _, ok := payload.Hub["overloaded"]; ok {
		t.Fatalf("hub.overloaded must be omitted when not overloaded, got %v", payload.Hub["overloaded"])
	}
	if _, ok := payload.Hub["load1"]; ok {
		t.Fatalf("hub must not expose raw load1")
	}

	byID := map[string]map[string]any{}
	for _, d := range payload.Devices {
		id, _ := d["id"].(string)
		byID[id] = d
	}

	// m-warn: warning + overloaded + 1 active.
	mw := byID["m-warn"]
	if mw["cpus"] != float64(18) || mw["mem_pressure"] != "warning" || mw["overloaded"] != true || mw["active_agents"] != float64(1) {
		t.Fatalf("unexpected m-warn hw meta: %#v", mw)
	}
	if _, ok := mw["load1"]; ok {
		t.Fatalf("m-warn must not expose raw load1")
	}

	// m-crit: critical, not overloaded, active_agents omitted (stopped worker excluded).
	mc := byID["m-crit"]
	if mc["cpus"] != float64(8) || mc["mem_pressure"] != "critical" {
		t.Fatalf("unexpected m-crit hw meta: %#v", mc)
	}
	if _, ok := mc["overloaded"]; ok {
		t.Fatalf("m-crit.overloaded must be omitted, got %v", mc["overloaded"])
	}
	if _, ok := mc["active_agents"]; ok {
		t.Fatalf("m-crit.active_agents must be omitted when 0, got %v", mc["active_agents"])
	}

	// m-legacy & m-offline: all hw fields omitted.
	for _, id := range []string{"m-legacy", "m-offline"} {
		d := byID[id]
		for _, k := range []string{"cpus", "mem_avail_bytes", "mem_pressure", "overloaded", "active_agents", "load1"} {
			if _, ok := d[k]; ok {
				t.Fatalf("%s must omit %q, got %v", id, k, d[k])
			}
		}
	}
}

func TestNodeHwMetaUIContracts(t *testing.T) {
	cssPath := filepath.Join("..", "..", "web", "css", "03-responsive-views-pickers.css")
	cssBytes, err := os.ReadFile(cssPath)
	if err != nil {
		t.Fatalf("read css: %v", err)
	}
	css := string(cssBytes)
	for _, want := range []string{
		".dev-meta-hw {",
		".dev-meta-hw.is-warn {\n  color: var(--attn);",
		".dev-meta-hw.is-crit {\n  color: var(--danger);",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("CSS missing expected rule %q", want)
		}
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

const i18nSrc = fs.readFileSync(path.join("web", "i18n.js"), "utf8");
const panelSrc = fs.readFileSync(path.join("web", "js", "11p-devices-panel.js"), "utf8");

const i18nWin = { location: { search: "" }, localStorage: { getItem: () => "zh", setItem: () => {} }, navigator: { language: "zh-CN" } };
vm.runInNewContext(i18nSrc, { window: i18nWin, document: { documentElement: { lang: "zh-CN", dataset: {}, setAttribute: () => {} }, querySelectorAll: () => [] }, navigator: i18nWin.navigator, localStorage: i18nWin.localStorage, location: i18nWin.location });

function tx(k, fb, vars) { return i18nWin.CollieI18n.t(k, vars, fb); }
function esc(s) { return String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"); }

const start = panelSrc.indexOf("const DEV_GIB =");
const end = panelSrc.indexOf("function effectiveDeviceLatest", start);
assert.equal(start > 0 && end > start, true, "helper boundaries found");
const helperSrc = panelSrc.slice(start, end);
assert.equal(helperSrc.includes("function devHwMetaItems"), true, "helper snippet found");

const box = { tx, esc };
vm.runInNewContext(helperSrc + "\nthis.formatDevMemBytes = formatDevMemBytes; this.devHwMetaItems = devHwMetaItems;", box);

const GiB = 1024 * 1024 * 1024;
const MiB = 1024 * 1024;

// Zh normal with active agents
const zhFull = box.devHwMetaItems({ cpus: 64, mem_avail_bytes: 234 * GiB, active_agents: 8 }).join(" · ");
assert.equal(zhFull, '<span class="dev-meta-hw">64 核</span> · <span class="dev-meta-hw">可用 234 GB</span> · <span class="dev-meta-hw">8 个运行中</span>');

// Zh zero active hidden, 18 cores / 17 GB
const zhNoAct = box.devHwMetaItems({ cpus: 18, mem_avail_bytes: 17 * GiB, active_agents: 0 }).join(" · ");
assert.equal(zhNoAct, '<span class="dev-meta-hw">18 核</span> · <span class="dev-meta-hw">可用 17 GB</span>');

// Legacy / zero values omitted completely
assert.equal(box.devHwMetaItems({}).length, 0);
assert.equal(box.devHwMetaItems({ cpus: 0, mem_avail_bytes: 0, active_agents: 0 }).length, 0);
assert.equal(box.devHwMetaItems({ cpus: -1, mem_avail_bytes: 100, active_agents: 0 }).length, 0); // < 0.5 MB rounds to 0 MB -> omitted

// Overloaded keeps core count neutral and adds plain-language high load label in warning tone;
// low memory (< 4 GB) triggers is-warn; critical uses distinct severe-pressure tooltip.
const warnItems = box.devHwMetaItems({ cpus: 8, overloaded: true, mem_avail_bytes: 3.5 * GiB });
assert.equal(warnItems[0], '<span class="dev-meta-hw">8 核</span>');
assert.equal(warnItems[1], '<span class="dev-meta-hw is-warn">高负载</span>');
assert.equal(warnItems[2].includes('class="dev-meta-hw is-warn"'), true);
assert.equal(warnItems[2].includes('title="可用内存偏低"'), true);
assert.equal(warnItems[2].includes('可用 3.5 GB'), true);

// 1023.7 MiB must round up to 1 GB (never 1024 MB).
assert.equal(box.formatDevMemBytes(1023.7 * MiB), "1 GB");

// Critical with mem_avail_bytes === 0 (or omitted when mem_pressure=critical) still renders 0 MB in critical tone.
const critItems = box.devHwMetaItems({ cpus: 8, mem_avail_bytes: 512 * MiB, mem_pressure: "critical" });
assert.equal(critItems[0], '<span class="dev-meta-hw">8 核</span>');
assert.equal(critItems[1].includes('class="dev-meta-hw is-crit"'), true);
assert.equal(critItems[1].includes('title="内存压力严重"'), true);
assert.equal(critItems[1].includes('可用 512 MB'), true);

const critZeroItems = box.devHwMetaItems({ cpus: 4, mem_pressure: "critical" });
assert.equal(critZeroItems[1].includes('class="dev-meta-hw is-crit"'), true);
assert.equal(critZeroItems[1].includes('可用 0 MB'), true);

// English i18n: singular 1 core vs plural 64 cores + high load.
i18nWin.CollieI18n.setLang("en");
const enFull = box.devHwMetaItems({ cpus: 64, mem_avail_bytes: 234 * GiB, active_agents: 8 }).join(" · ");
assert.equal(enFull, '<span class="dev-meta-hw">64 cores</span> · <span class="dev-meta-hw">234 GB free</span> · <span class="dev-meta-hw">8 active</span>');
const enOne = box.devHwMetaItems({ cpus: 1, overloaded: true }).join(" · ");
assert.equal(enOne, '<span class="dev-meta-hw">1 core</span> · <span class="dev-meta-hw is-warn">high load</span>');

// syncHubVersionStatus relayouts enclosing .dev-comp-meta to prevent trailing dot on wrap.
const syncStart = panelSrc.indexOf("function syncHubVersionStatus()");
const syncEnd = panelSrc.indexOf("async function triggerDeviceVersionCheck", syncStart);
const syncSrc = panelSrc.slice(syncStart, syncEnd);
assert.equal((syncSrc.match(/layoutDevMetaRow\(metaRow\)/g) || []).length, 2, "syncHubVersionStatus relayouts both btn and wrap paths");

console.log("NODE_HW_META_UI_CONTRACTS_OK");
`
	out, err := runNodeTest(t, filepath.Join("..", ".."), script)
	if err != nil {
		t.Fatalf("node ui contract test failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "NODE_HW_META_UI_CONTRACTS_OK") {
		t.Fatalf("unexpected node output: %s", out)
	}
}
