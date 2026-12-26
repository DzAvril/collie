package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPeerAuthFailedReasonsAndDupCleanupVM verifies:
//   - P1 UI distinction between auth_failed vs revoked_by_peer, localized
//     revoked_reason + triggering address in row and connection details drawer,
//     inline retry ("测试连通"), inline address edit ("改址"), and inline
//     remove ("移除" -> secondary confirmation) without burying in ⋯ menu;
//   - Duplicate stale revoked_by_peer detection (same name,
//     different hub_id vs active peer) with 1-click cleanup + conditional note
//     inheritance (PATCH note before DELETE; abort DELETE if PATCH fails);
//   - Overview card summary/rows in 07b-integrations.js distinguish auth_failed.
func TestPeerAuthFailedReasonsAndDupCleanupVM(t *testing.T) {
	t.Parallel()

	appJS := string(AppJS())
	panelsJS := string(AppPanelsJS())
	i18nBytes, err := rawFS.ReadFile("i18n.js")
	if err != nil {
		t.Fatalf("read web/i18n.js: %v", err)
	}

	// Quick parity check with docs/demo/app-panels.js.
	demoPanelsBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app-panels.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app-panels.js: %v", err)
	}
	for _, needle := range []string{
		"function findSameNameActivePeerForRevoked(",
		"function cleanupDuplicateRevokedPeer(",
		"function startPeerAddrEdit(",
		"function commitPeerAddrEdit(",
		"data-peer-ask-revoke",
		"data-peer-cleanup-dup",
		"data-peer-edit-addr",
	} {
		if !strings.Contains(panelsJS, needle) {
			t.Fatalf("web/app-panels.js missing %q", needle)
		}
		if !strings.Contains(string(demoPanelsBytes), needle) {
			t.Fatalf("docs/demo/app-panels.js out of sync; missing %q", needle)
		}
	}

	tmpDir := t.TempDir()
	i18nPath := filepath.Join(tmpDir, "i18n.js")
	appPath := filepath.Join(tmpDir, "app.js")
	panelsPath := filepath.Join(tmpDir, "app-panels.js")
	if err := os.WriteFile(i18nPath, i18nBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appPath, []byte(appJS), 0o600); err != nil {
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
const appSrc = fs.readFileSync(process.argv[2], "utf8");
const panelsSrc = fs.readFileSync(process.argv[3], "utf8");

function makeClassList() {
  const s = new Set();
  return {
    add: (...a) => a.forEach((x) => s.add(x)),
    remove: (...a) => a.forEach((x) => s.delete(x)),
    toggle: (k, f) => (f === undefined ? (s.has(k) ? (s.delete(k), false) : (s.add(k), true)) : (f ? (s.add(k), true) : (s.delete(k), false))),
    contains: (k) => s.has(k),
  };
}

function makeEl(id = "") {
  const attrs = new Map();
  const listeners = new Map();
  const el = {
    id,
    tagName: "DIV",
    _html: "",
    _qs: Object.create(null),
    textContent: "",
    value: "",
    hidden: false,
    disabled: false,
    open: true,
    dataset: {},
    style: { setProperty() {}, removeProperty() {} },
    classList: makeClassList(),
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    toggleAttribute(k, f) { const on = f === undefined ? !attrs.has(k) : !!f; if (on) attrs.set(k, ""); else attrs.delete(k); return on; },
    addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
    removeEventListener() {},
    click() { (listeners.get("click") || []).forEach((fn) => fn({ preventDefault() {}, stopPropagation() {}, target: el, detail: 1 })); },
    focus() {},
    select() {},
    showModal() { el.open = true; },
    close() { el.open = false; },
    showPopover() {},
    hidePopover() {},
    append() {},
    appendChild(c) { return c; },
    removeChild(c) { return c; },
    remove() {},
    after() {},
    replaceChildren() {},
    insertAdjacentHTML() {},
    scrollIntoView() {},
    matches: () => false,
    contains: () => false,
    closest: () => null,
    getBoundingClientRect: () => ({ top: 0, left: 0, width: 120, height: 32, right: 120, bottom: 32 }),
    querySelector(sel) {
      if (Object.prototype.hasOwnProperty.call(el._qs, sel)) return el._qs[sel];
      if (sel.startsWith("#")) return getEl(sel);
      if (sel.startsWith("[data-peer-addr-input=")) return null;
      const c = makeEl(id + ":" + sel);
      el._qs[sel] = c;
      return c;
    },
    querySelectorAll: () => [],
  };
  Object.defineProperty(el, "innerHTML", {
    get() { return el._html; },
    set(v) { el._html = String(v); },
  });
  return el;
}

const els = new Map();
function getEl(sel) {
  const key = sel.startsWith("#") ? sel.slice(1) : sel;
  if (!els.has(key)) {
    const el = makeEl(key);
    el.parentElement = makeEl(key + ":parent");
    els.set(key, el);
  }
  return els.get(key);
}

const storage = new Map();
const apiCalls = [];
let failPatchNote = false;
let currentPeers = [
  {
    id: "pal_auth",
    hub_id: "hub_auth01",
    name: "Nova 的 Collie",
    note: "算法协作",
    mode: "advise",
    status: "auth_failed",
    link_mode: "direct",
    addrs: ["http://198.51.100.10:7788"],
    primary_addr: "http://198.51.100.10:7788",
    revoked_reason: "poll_401",
    last_error: "HTTP 401 (poll_401: peer_unauthorized) @ http://198.51.100.10:7788",
    last_error_at: new Date(Date.now() - 120000).toISOString(),
  },
  {
    id: "pal_old",
    hub_id: "hub_sam_old",
    name: "Sam 的 Collie",
    note: "后端架构老备注",
    mode: "advise",
    status: "revoked_by_peer",
    link_mode: "direct",
    addrs: ["http://198.51.100.20:7788"],
    primary_addr: "http://198.51.100.20:7788",
    revoked_reason: "remote_revoke",
    last_error: "对方已解除连接 @ http://198.51.100.20:7788",
    last_error_at: new Date(Date.now() - 300000).toISOString(),
  },
  {
    id: "pal_new",
    hub_id: "hub_sam_new",
    name: "Sam 的 Collie",
    note: "",
    mode: "advise",
    status: "active",
    link_mode: "direct",
    addrs: ["http://198.51.100.21:7788"],
    primary_addr: "http://198.51.100.21:7788",
    today_count: 1,
  },
  {
    id: "pal_blk",
    hub_id: "hub_blk01",
    name: "Kai 的 Collie",
    note: "",
    mode: "notify",
    status: "revoked_by_peer",
    link_mode: "direct",
    addrs: ["http://198.51.100.30:7788"],
    primary_addr: "http://198.51.100.30:7788",
    revoked_reason: "remote_blocked",
    last_error: "对方已拉黑当前连接 @ http://198.51.100.30:7788",
    last_error_at: new Date(Date.now() - 600000).toISOString(),
  },
];

function makePeersPayload() {
  return {
    hub_id: "hub_me01",
    hub_name: "我的 Collie",
    enabled: true,
    addrs: ["http://198.51.100.99:7788"],
    peers: currentPeers.map((x) => ({ ...x })),
    circles: [],
    blocklist: [],
    summary: {
      total: currentPeers.length,
      active: currentPeers.filter((x) => x.status === "active").length,
      auth_failed: currentPeers.filter((x) => x.status === "auth_failed").length,
      revoked: currentPeers.filter((x) => x.status === "revoked_by_peer").length,
      enabled: true,
    },
  };
}

const doc = {
  documentElement: makeEl("html"),
  body: makeEl("body"),
  activeElement: null,
  hidden: false,
  hasFocus: () => true,
  createElement: (tag) => makeEl(tag),
  getElementById: (id) => getEl("#" + id),
  querySelector: (sel) => (sel === "dialog[open]" ? null : getEl(sel)),
  querySelectorAll: () => [],
  addEventListener() {},
  removeEventListener() {},
};

const ctx = {
  console, Math, Date, JSON, Set, Map, RegExp, Error, Promise, URL, URLSearchParams, Object, Array, Number, String, Boolean,
  setTimeout, clearTimeout, setInterval: () => 1, clearInterval() {}, queueMicrotask,
  requestAnimationFrame: (fn) => { fn(Date.now()); return 1; }, cancelAnimationFrame() {},
  document: doc,
  location: { hash: "#/auto", origin: "http://127.0.0.1:7788", href: "http://127.0.0.1:7788/#/auto", pathname: "/", search: "" },
  history: { state: null, pushState() {}, replaceState() {}, back() {} },
  navigator: { platform: "Linux", language: "zh-CN", languages: ["zh-CN", "zh"] },
  isSecureContext: true, innerWidth: 1280, innerHeight: 860,
  visualViewport: { height: 860, offsetTop: 0, addEventListener() {} },
  CSS: { escape: (s) => String(s), supports: () => true },
  HTMLDialogElement: { prototype: {} },
  HTMLElement: { prototype: {} },
  Blob, Uint8Array, TextEncoder, TextDecoder, atob, AbortController,
  crypto: { randomUUID: () => "test-uuid" },
  performance: { now: () => 1000 },
  Event: class Event { constructor(t) { this.type = t; } },
  CustomEvent: class CustomEvent { constructor(t, d) { this.type = t; this.detail = d?.detail; } },
  ResizeObserver: class { observe() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} disconnect() {} },
  EventSource: class { addEventListener() {} close() {} },
  Notification: { permission: "default", requestPermission: async () => "default" },
  localStorage: { getItem: (k) => (storage.has(k) ? storage.get(k) : null), setItem: (k, v) => storage.set(k, String(v)), removeItem: (k) => storage.delete(k) },
  matchMedia: () => ({ matches: false, addEventListener() {} }),
  getComputedStyle: () => ({ getPropertyValue: () => "" }),
  getSelection: () => ({ isCollapsed: true, toString: () => "" }),
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  fetch: async (url, init = {}) => {
    const u = String(url);
    const method = (init.method || "GET").toUpperCase();
    const body = init.body ? JSON.parse(init.body) : null;
    apiCalls.push({ method, url: u, body });
    const respJson = (status, obj) => ({
      ok: status >= 200 && status < 300,
      status,
      headers: { get: () => "application/json" },
      text: async () => JSON.stringify(obj),
      json: async () => obj,
    });
    if (u === "/api/super/peers" && method === "GET") {
      return respJson(200, makePeersPayload());
    }
    if (u.startsWith("/api/super/peers/") && method === "PATCH") {
      const id = decodeURIComponent(u.slice("/api/super/peers/".length));
      if (body && typeof body.note === "string" && failPatchNote) {
        return respJson(500, { error: "simulated note patch error" });
      }
      const hit = currentPeers.find((p) => p.id === id);
      if (hit) {
        if (typeof body?.note === "string") hit.note = body.note;
        if (Array.isArray(body?.addrs)) { hit.addrs = body.addrs; hit.primary_addr = body.addrs[0] || ""; }
      }
      return respJson(200, { ok: true, peer: hit });
    }
    if (u.startsWith("/api/super/peers/") && method === "DELETE") {
      const id = decodeURIComponent(u.slice("/api/super/peers/".length).split("?")[0]);
      currentPeers = currentPeers.filter((p) => p.id !== id);
      return respJson(200, { ok: true });
    }
    return respJson(200, { ok: true });
  },
};
ctx.window = ctx;
ctx.globalThis = ctx;
vm.runInNewContext(i18nSrc, ctx, { filename: "web/i18n.js" });

const appMarker = "  boot();\n})();";
vm.runInNewContext(
  appSrc.replace(appMarker, "  globalThis.__T = { setPeers: (p) => { peersPayload = p; }, integrationsHTML, openPeerModal, getDraft: () => intModalDraft, mountAppPanelsIfRegistered };\n})();"),
  ctx,
  { filename: "web/app.js" }
);
const panelsMarker = "  return __panelsExport;\n};";
vm.runInNewContext(
  panelsSrc.replace(panelsMarker, "  Object.assign(globalThis.__T, { patchPeerHeaderAndList, populatePeerActionPopover, findSameNameActivePeerForRevoked, cleanupDuplicateRevokedPeer, startPeerAddrEdit, commitPeerAddrEdit });\n" + panelsMarker),
  ctx,
  { filename: "web/app-panels.js" }
);
ctx.__T.mountAppPanelsIfRegistered();
const T = ctx.__T;

(async () => {
  const payload = makePeersPayload();
  T.setPeers(payload);

  // 1. Overview card (07b-integrations.js) distinguishes auth_failed vs revoked_by_peer & shows reasons.
  const intHtml = T.integrationsHTML({ integrations: [], notify: {}, hook_key: "k" }, payload, { plugins: [] });
  assert.ok(intHtml.includes("鉴权异常 · 轮询鉴权失败"), "overview row shows auth_failed + poll_401 reason");
  assert.ok(intHtml.includes("已失效 · 需重配 · 对端已移除"), "overview row shows revoked + remote_revoke reason");
  assert.ok(intHtml.includes("已失效 · 需重配 · 对端已拉黑"), "overview row shows revoked + remote_blocked reason");
  assert.ok(intHtml.includes("1 位鉴权异常"), "overview summary includes auth_failed count");

  // 2. Open Pals modal and inspect friend list rendering.
  await T.openPeerModal("friends");
  await new Promise((r) => setTimeout(r, 20));
  const d = T.getDraft();
  const listSlot = getEl("#peer-list-slot");
  const html = listSlot.innerHTML;

  // auth_failed row: shows distinct status, reason, triggering addr, inline retry ("测试连通"), inline "改址", and inline "移除".
  assert.ok(html.includes("鉴权异常 · 轮询鉴权失败"), "modal row shows auth_failed + poll_401 reason");
  assert.ok(html.includes("198.51.100.10:7788"), "modal row shows triggering address host");
  assert.ok(html.includes('data-peer-ping="pal_auth"'), "auth_failed row exposes inline ping/retry button");
  assert.ok(html.includes('data-peer-edit-addr="pal_auth"'), "auth_failed row exposes inline edit-addr button");
  assert.ok(html.includes('data-peer-ask-revoke="pal_auth"'), "auth_failed row exposes inline remove button");

  // revoked_by_peer rows: distinct reasons + inline remove button (not buried in ⋯ menu).
  assert.ok(html.includes("已失效 · 需重配 · 对端已移除"), "revoked row shows remote_revoke reason");
  assert.ok(html.includes("已失效 · 需重配 · 对端已拉黑"), "blocked row shows remote_blocked reason");
  assert.ok(html.includes('data-peer-ask-revoke="pal_old"'), "revoked row exposes inline remove button");
  assert.ok(html.includes('data-peer-ask-revoke="pal_blk"'), "blocked row exposes inline remove button");

  // 3. Inline remove triggers secondary confirmation bar (prevents accidental deletion).
  d.confirmRevokeId = "pal_blk";
  T.patchPeerHeaderAndList();
  assert.ok(listSlot.innerHTML.includes('data-peer-do-revoke="pal_blk"'), "inline remove opens secondary confirmation bar");
  d.confirmRevokeId = "";

  // 4. Inline address editor for auth_failed shows connection error details + saves via PATCH addrs.
  T.startPeerAddrEdit("pal_auth");
  const addrHtml = listSlot.innerHTML;
  assert.ok(addrHtml.includes('data-peer-addr-input="pal_auth"'), "startPeerAddrEdit mounts inline address input");
  assert.ok(addrHtml.includes("HTTP 401 (poll_401: peer_unauthorized) @ http://198.51.100.10:7788"), "connection details drawer shows full last_error");
  d.addrDraft = "http://203.0.113.55:7788";
  apiCalls.length = 0;
  await T.commitPeerAddrEdit("pal_auth", true);
  assert.ok(apiCalls.some((c) => c.method === "PATCH" && c.url === "/api/super/peers/pal_auth" && c.body?.addrs?.[0] === "http://203.0.113.55:7788"), "commitPeerAddrEdit PATCHes addrs");

  // 5. Duplicate stale revoked_by_peer detection:
  //    pal_old (revoked_by_peer, note="后端架构老备注", hub_sam_old) matches pal_new (active, note="", hub_sam_new).
  //    pal_blk has NO same-name active peer -> must NOT show dup hint.
  T.patchPeerHeaderAndList();
  const dupHtml = listSlot.innerHTML;
  assert.ok(dupHtml.includes('data-peer-dup-row="pal_old"'), "same-name revoked peer shows inline cleanup hint");
  assert.ok(dupHtml.includes("清理旧记录并继承备注"), "cleanup CTA offers note inheritance when new peer has no note");
  assert.ok(dupHtml.includes("后端架构老备注"), "hint previews the note that will be carried over");
  assert.ok(!dupHtml.includes('data-peer-dup-row="pal_blk"'), "non-duplicate revoked peer must not show dup hint");

  // Safety check: if PATCH note fails, DELETE must NOT be called (never lose the user's note!).
  failPatchNote = true;
  apiCalls.length = 0;
  await T.cleanupDuplicateRevokedPeer("pal_old", "pal_new");
  assert.ok(apiCalls.some((c) => c.method === "PATCH" && c.url === "/api/super/peers/pal_new"), "cleanup attempted PATCH note first");
  assert.ok(!apiCalls.some((c) => c.method === "DELETE"), "cleanup aborted DELETE when PATCH note failed");
  assert.ok(currentPeers.some((p) => p.id === "pal_old"), "old peer still intact after PATCH failure");

  // Success check: PATCH note succeeds, then DELETE removes pal_old, and pal_new inherits old note!
  failPatchNote = false;
  apiCalls.length = 0;
  await T.cleanupDuplicateRevokedPeer("pal_old", "pal_new");
  const patchIdx = apiCalls.findIndex((c) => c.method === "PATCH" && c.url === "/api/super/peers/pal_new" && c.body?.note === "后端架构老备注");
  const delIdx = apiCalls.findIndex((c) => c.method === "DELETE" && c.url === "/api/super/peers/pal_old");
  assert.ok(patchIdx >= 0 && delIdx > patchIdx, "cleanup must PATCH note to new peer BEFORE DELETEing old peer");
  assert.ok(!currentPeers.some((p) => p.id === "pal_old"), "old stale peer removed");
  assert.equal(currentPeers.find((p) => p.id === "pal_new")?.note, "后端架构老备注", "new active peer inherited old note");

  // If new active peer ALREADY has a note, cleanup only deletes old peer without overwriting new note.
  currentPeers.push({
    id: "pal_old2",
    hub_id: "hub_sam_older",
    name: "Sam 的 Collie",
    note: "不应覆盖的旧备注",
    mode: "advise",
    status: "revoked_by_peer",
    link_mode: "direct",
  });
  d.data = makePeersPayload();
  const match2 = T.findSameNameActivePeerForRevoked(d.data.peers.find((p) => p.id === "pal_old2"), d.data.peers);
  assert.ok(match2 && match2.target.id === "pal_new" && match2.willInheritNote === false, "willInheritNote=false when target already has note");
  apiCalls.length = 0;
  await T.cleanupDuplicateRevokedPeer("pal_old2", "pal_new");
  assert.ok(!apiCalls.some((c) => c.method === "PATCH"), "must not overwrite existing note on new active peer");
  assert.ok(apiCalls.some((c) => c.method === "DELETE" && c.url === "/api/super/peers/pal_old2"), "deletes duplicate old peer");
  assert.equal(currentPeers.find((p) => p.id === "pal_new")?.note, "后端架构老备注", "target note preserved");

  // 6. Pending renewal card for an existing online peer (pending_repair=true):
  //    renders approve-repair + dismiss (NO block button) while keeping the live peer row visible.
  currentPeers.find((p) => p.id === "pal_new").pending_repair = true;
  currentPeers.find((p) => p.id === "pal_new").pending_repair_at = new Date().toISOString();
  d.data = makePeersPayload();
  T.patchPeerHeaderAndList();
  const repHtml = listSlot.innerHTML;
  assert.ok(repHtml.includes('data-peer-repair-card="pal_new"'), "pending_repair renders dedicated repair approval card");
  assert.ok(repHtml.includes("通过重配") && repHtml.includes("忽略"), "pending_repair card offers approve-repair & dismiss");
  assert.ok(!repHtml.includes('data-peer-reject-block="pal_new"'), "pending_repair card must not expose block button for existing peer");
  assert.ok(repHtml.includes('data-peer-row-history="pal_new"'), "existing active peer row stays intact while renewal is pending");

  console.log("OK: all P1 auth_failed & duplicate stale peer cleanup VM tests passed");
})().catch((e) => { console.error(e); process.exit(1); });
`
	out, err := runNodeScript(t, "", script, i18nPath, appPath, panelsPath)
	if err != nil {
		t.Fatalf("peer auth_failed & dup cleanup VM test failed: %v\n%s", err, string(out))
	}
}
