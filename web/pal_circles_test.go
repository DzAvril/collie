package web

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPalCirclesFrontendRegression(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	panelsJSPath := filepath.Join(tmpDir, "app-panels.js")
	appCSSPath := filepath.Join(tmpDir, "app.css")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(panelsJSPath, AppPanelsJS(), 0o600); err != nil {
		t.Fatalf("write app-panels.js: %v", err)
	}
	if err := os.WriteFile(appCSSPath, AppCSS(), 0o600); err != nil {
		t.Fatalf("write app.css: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const panelsSrc = fs.readFileSync(process.argv[2], "utf8");
const cssSrc = fs.readFileSync(process.argv[3], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const demoPanelsSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app-panels.js"), "utf8");
const demoJsSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const demoCssSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.css"), "utf8");

// 1. Static parity, CSS tokens, i18n dual-locale keys, and zero cut-feature leakage.
const reqKeys = [
  "collie.evPeerBcExpand",
  "collie.evPeerBcCollapse",
  "collie.evPeerBcRetryBtn",
  "collie.evPeerBcRetrying",
  "collie.evPeerBcRetriedToast",
  "collie.evPeerBcRetriedPartialToast",
  "collie.evPeerBcAudience",
  "collie.evPeerBcYou",
  "collie.evPeerBcStatusDelivered",
  "collie.evPeerBcStatusQueued",
  "collie.evPeerBcStatusFailed",
  "collie.atCircleMeta",
  "collie.citeSecCircles",
  "peer.circleSection",
  "peer.circleSectionCount",
  "peer.circleNewBtn",
  "peer.circleSendBtn",
  "peer.circleEditBtn",
  "peer.circleEditTitle",
  "peer.circleDeleteBtn",
  "peer.circleDeleteTitle",
  "peer.circleDeleteConfirmBtn",
  "peer.circleEditingTag",
  "peer.circleTopicOptional",
  "peer.circleMembersPicked",
  "peer.circleMembersMinHint",
  "peer.circleFilterPlaceholder",
  "peer.circleFilterEmpty",
  "peer.circleMemberCount",
  "peer.circleSaveBtn",
  "peer.circleNameRequired",
  "peer.circleMembersRequired",
  "peer.circleComposePrefill",
  "peer.friendsSectionCount",
];
for (const k of reqKeys) {
  const hits = i18nSrc.split('"' + k + '"').length - 1;
  assert.equal(hits >= 2, true, "i18n.js must declare both zh and en for " + k);
}
for (const banned of ["广播圈", "新建圈子", "圈子名称", "保存圈子", "Pal circles", "New circle", "Save circle", "Circle name"]) {
  assert.equal(i18nSrc.includes(banned), false, "i18n.js must not retain legacy or banned copy: " + banned);
}
for (const [name, src] of [["web/app.css", cssSrc], ["docs/demo/app.css", demoCssSrc]]) {
  for (const sel of [".pm-circles-sec", ".pm-circle-form", ".pm-circle-pick.is-picked", ".pm-circle-pick-ico", ".pm-circle-filter-wrap", ".pm-circle-mcount", ".ev-peer-bc-foot", ".ev-peer-bc-rec", ".pm-circle-mems-compact"]) {
    assert.equal(src.includes(sel), true, name + " missing selector " + sel);
  }
  assert.equal(src.includes("background: var(--pm-pick-picked-bg);"), true, name + " must use soft token surface for picked chips");
  assert.equal(src.includes("grid-template-columns: minmax(0, 1.85fr) minmax(0, 1fr);"), true, name + " must use ~65/35 desktop field split");
  assert.equal(src.includes("justify-content: flex-end;"), true, name + " must right-align form actions");
}
assert.equal(demoPanelsSrc.includes("renderPeerCirclesSection"), true, "docs/demo/app-panels.js must include renderPeerCirclesSection");
assert.equal(demoPanelsSrc.includes("pruneSelectableMemberIds"), true, "docs/demo/app-panels.js must include pruneSelectableMemberIds");
assert.equal(demoJsSrc.includes("retryPeerBroadcast"), true, "docs/demo/app.js must include retryPeerBroadcast");
assert.equal(appSrc.includes("cache.broadcast.retryable ? 1 : 0"), true, "bcSig must include retryable flag");
assert.equal(appSrc.includes('tx("collie.evPeerBcYou"'), true, "audience rendering must localize is_self via collie.evPeerBcYou");
assert.equal(panelsSrc.includes("hit.member_ids.filter((mid) => selectableIds.has(mid))"), true, "circle edit must filter out missing/revoked member IDs");
assert.equal(panelsSrc.includes('ed.errField = "topic";'), false, "circle submit catch must not hardcode errField=topic");
for (const cut of ["audience_mode", "count_only", "unpaired_members", "recv_policy"]) {
  assert.equal(panelsSrc.includes(cut), false, "app-panels.js must not reintroduce cut field " + cut);
  assert.equal(appSrc.includes(cut), false, "app.js must not reintroduce cut field " + cut);
}

// 2. Verify pure helper functions from app.js (parsePeerRef, isPeerRef, peerEventExpandedLabel, collectPairedPalCandidates, rankPalCandidates).
function extractFn(src, name) {
  const sig = "function " + name + "(";
  let idx = src.indexOf(sig);
  assert.notEqual(idx, -1, "missing function " + name);
  if (idx >= 6 && src.slice(idx - 6, idx) === "async ") idx -= 6;
  let depth = 0, started = false, end = -1;
  for (let i = idx; i < src.length; i++) {
    const ch = src[i];
    if (ch === "{") { depth++; started = true; }
    else if (ch === "}") { depth--; if (started && depth === 0) { end = i + 1; break; } }
  }
  assert.notEqual(end, -1, "unterminated function " + name);
  return src.slice(idx, end);
}

const i18nCtx = {
  window: null,
  globalThis: null,
  localStorage: { getItem: () => null, setItem() {} },
  navigator: { language: "zh-CN", languages: ["zh-CN"] },
};
i18nCtx.window = i18nCtx;
i18nCtx.globalThis = i18nCtx;
vm.createContext(i18nCtx);
vm.runInContext(i18nSrc, i18nCtx);
const tx = (k, zh, vars) => i18nCtx.CollieI18n.t(k, vars, zh);

const helperCode = [
  "const PEER_EV_HEAD_ZH_RE = " + appSrc.match(/const PEER_EV_HEAD_ZH_RE = (\/.*?\/;)/)[1],
  "const PEER_EV_HEAD_EN_RE = " + appSrc.match(/const PEER_EV_HEAD_EN_RE = (\/.*?\/[a-z]*;)/)[1],
  "const AT_PAL_MAX_ITEMS = 8;",
  extractFn(appSrc, "isPeerRef"),
  extractFn(appSrc, "parsePeerRef"),
  extractFn(appSrc, "peerEventExpandedLabel"),
  extractFn(appSrc, "collectPairedPalCandidates"),
  extractFn(appSrc, "rankPalCandidates"),
  "({ isPeerRef, parsePeerRef, peerEventExpandedLabel, collectPairedPalCandidates, rankPalCandidates })",
].join("\n");

const sandbox = {
  tx,
  toValidTs: (v) => (v ? Date.parse(v) || 0 : 0),
  superPeersCache: {
    peers: [
      { id: "alice", name: "Alice", note: "Backend", status: "active", updated_at: "2026-12-25T10:00:00Z" },
      { id: "bob", name: "Bob", note: "QA", status: "active", updated_at: "2026-12-25T09:00:00Z" },
    ],
    circles: [
      { id: "pipeline-core", name: "Pipeline Core", topic: "pipeline-v2", member_ids: ["alice", "bob"], member_count: 2, updated_at: "2026-12-25T11:00:00Z" },
    ],
  },
  peersPayload: null,
  autoCache: null,
  sup: null,
};
vm.createContext(sandbox);
const H = vm.runInContext(helperCode, sandbox);

// 2a. peer-bc: ref parsing & expanded header trimming
assert.equal(H.isPeerRef("peer-bc:bc_0123456789abcdef"), true);
assert.equal(JSON.stringify(H.parsePeerRef("peer-bc:bc_0123456789abcdef")), JSON.stringify({ broadcastId: "bc_0123456789abcdef" }));
assert.equal(JSON.stringify(H.parsePeerRef("peer:alice:pipeline-v2")), JSON.stringify({ peerId: "alice", topicId: "pipeline-v2" }));
assert.equal(
  H.peerEventExpandedLabel("已向狗友圈「Pipeline Core」广播知会（送达 2 · 暂存 1）：Schema v2 冻结"),
  "已向狗友圈「Pipeline Core」广播知会（送达 2 · 暂存 1）"
);
assert.equal(
  H.peerEventExpandedLabel("狗友圈「Pipeline Core」· Alice 发来知会：Schema v2 冻结"),
  "狗友圈「Pipeline Core」· Alice 发来知会"
);

// 2b. @ pal & circle candidate collection + ranking (ZH & EN)
const zhCands = H.collectPairedPalCandidates();
const zhCircle = zhCands.find((c) => c.kind === "circle");
assert.ok(zhCircle, "expected circle in @ candidates");
assert.equal(zhCircle.id, "pipeline-core");
assert.equal(zhCircle.note, "2 位 · Alice/Bob");
assert.deepEqual([...zhCircle.memberNames], ["Alice", "Bob"]);
const ranked = H.rankPalCandidates(zhCands, "pipe", { limit: 8 });
assert.equal(ranked.length, 1);
assert.equal(ranked[0].kind, "circle");
assert.equal(ranked[0].id, "pipeline-core");
const rankedByMember = H.rankPalCandidates(zhCands, "bob", { limit: 8 });
assert.equal(rankedByMember.some((x) => x.kind === "circle" && x.id === "pipeline-core"), true, "member name query must match containing squad");
assert.equal(rankedByMember.some((x) => x.kind === "peer" && x.id === "bob"), true, "member name query must also match pal");
const rankedByTopic = H.rankPalCandidates(zhCands, "pipeline-v2", { limit: 8 });
assert.equal(rankedByTopic.some((x) => x.kind === "circle" && x.id === "pipeline-core"), true, "topic query must match squad");

i18nCtx.CollieI18n.setLang("en", { persist: false });
const enCands = H.collectPairedPalCandidates();
const enCircle = enCands.find((c) => c.kind === "circle");
assert.equal(enCircle.note, "2 pals · Alice/Bob");
i18nCtx.CollieI18n.setLang("zh", { persist: false });

// 3. Verify renderPeerCirclesSection & peerDataSig inside 08-peers.js (panels bundle).
const panelsHelperCode = [
  "const esc = (s) => String(s ?? '').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/\"/g,'&quot;');",
  extractFn(panelsSrc, "peerDataSig"),
  extractFn(panelsSrc, "renderPeerCirclesSection"),
  "({ peerDataSig, renderPeerCirclesSection })",
].join("\n");
const pSandbox = { tx, curLang: () => i18nCtx.CollieI18n.getLang() };
vm.createContext(pSandbox);
const PH = vm.runInContext(panelsHelperCode, pSandbox);

// 3a. peerDataSig changes when circles change
const basePr = { hub_id: "h1", hub_name: "Me", peers: [{ id: "alice" }], circles: [] };
const withCirclePr = { ...basePr, circles: [{ id: "c1", name: "Core", member_ids: ["alice"] }] };
assert.notEqual(PH.peerDataSig(basePr), PH.peerDataSig(withCirclePr), "peerDataSig must include circles");

// 3b. Hidden when 0 circles and <2 selectable peers
assert.equal(
  PH.renderPeerCirclesSection({ circles: [] }, [{ id: "alice", name: "Alice", status: "active" }], { circleEditor: null }),
  ""
);

assert.equal(panelsSrc.includes("const friendsEyebrowHTML = !circleFormOpen && circles.length > 0 && rowsHTML"), true, "friends eyebrow must hide when squad form is open and only render when at least 1 squad exists");
assert.equal(cssSrc.includes(".pm-circles-sec.is-empty"), true, "CSS must style empty squad guide strip");
assert.equal(demoCssSrc.includes(".pm-circles-sec.is-empty"), true, "demo CSS must stay in sync with empty squad guide strip");
const emptyStripHTML = PH.renderPeerCirclesSection(
  { circles: [] },
  [
    { id: "alice", name: "Alice", status: "active" },
    { id: "bob", name: "Bob", status: "active" },
  ],
  { circleEditor: null, confirmDeleteCircleId: "", busyCircleId: "" }
);
assert.equal(emptyStripHTML.includes('class="pm-circles-sec is-empty"'), true, "empty squad state must render compact guide strip");
assert.equal(emptyStripHTML.includes('class="pm-circles-title"'), true);
assert.equal(emptyStripHTML.includes("一次同步多位狗友"), true);
assert.equal(emptyStripHTML.includes("+ 新建小队"), true);

// 3c. Renders frameless list with circles, topic badge, member status dots, and actions
const listHTML = PH.renderPeerCirclesSection(
  {
    circles: [{
      id: "pipeline-core",
      name: "Pipeline Core",
      topic: "pipeline-v2",
      member_ids: ["alice", "bob", "carol"],
      members: [
        { id: "alice", name: "Alice", status: "active", link_mode: "direct" },
        { id: "bob", name: "Bob", status: "active", link_mode: "pull_server", pull_online: false },
        { id: "carol", name: "Carol", status: "paused", link_mode: "direct" },
      ],
    }],
  },
  [
    { id: "alice", name: "Alice", status: "active" },
    { id: "bob", name: "Bob", status: "active" },
    { id: "carol", name: "Carol", status: "paused" },
  ],
  { circleEditor: null, confirmDeleteCircleId: "", busyCircleId: "" }
);
assert.equal(listHTML.includes("pm-circles-sec"), true);
assert.equal(listHTML.includes("pm-circles-sec is-empty"), false, "non-empty squads section must not carry is-empty class");
assert.equal(listHTML.includes("汪汪队 · 1"), true);
assert.equal(listHTML.includes("+ 新建小队"), true);
assert.equal(listHTML.includes("3 位"), true);
assert.equal(listHTML.includes("Pipeline Core"), true);
assert.equal(listHTML.includes("#pipeline-v2"), true);
assert.equal(listHTML.includes("Bob(暂存)"), true);
assert.equal(listHTML.includes("Carol(暂停)"), true);
assert.equal(listHTML.includes('data-circle-compose="pipeline-core"'), true);
assert.equal(listHTML.includes('data-circle-edit="pipeline-core"'), true);
assert.equal(listHTML.includes('data-circle-ask-del="pipeline-core"'), true);

// 3d. Renders accessible inline form with <label>, <fieldset>/<legend>, .visually-hidden checkboxes, live picked count, soft picked cue, disabled submit when invalid, and no duplicate heading
const formHTML = PH.renderPeerCirclesSection(
  { circles: [] },
  [
    { id: "alice", name: "Alice", status: "active" },
    { id: "bob", name: "Bob", status: "active" },
  ],
  {
    circleEditor: {
      mode: "create",
      id: "",
      name: "",
      topic: "release-sync",
      memberIds: ["alice"],
      filterQuery: "",
      err: "请填写小队名称",
      errField: "name",
      busy: false,
    },
  }
);
assert.equal(formHTML.includes('<form class="pm-circle-form"'), true);
assert.equal(formHTML.includes("pm-circle-form-title"), false, "must remove duplicate bold secondary form heading");
assert.equal(formHTML.includes("data-circle-new"), false, "must hide + 新建小队 while form is open");
assert.equal(formHTML.includes("data-circle-collapse"), false, "must not render redundant collapse button in squad header while form is open");
assert.equal(formHTML.includes("收起"), false, "must not render redundant 收起 label while form is open");
assert.equal(formHTML.includes('<label for="pm-circle-name">'), true);
assert.equal(formHTML.includes("小队名称"), true);
assert.equal(formHTML.includes("默认话题"), true);
assert.equal(formHTML.includes("（选填）"), true);
assert.equal(formHTML.includes('<fieldset class="pm-circle-members-fs"'), true);
assert.equal(formHTML.includes('<legend>'), true);
assert.equal(formHTML.includes("选择成员"), true);
assert.equal(formHTML.includes("已选 1"), true);
assert.equal(formHTML.includes("pm-circle-pick-ico"), true);
assert.equal(formHTML.includes('class="visually-hidden" name="members"'), true);
assert.equal(formHTML.includes('aria-invalid="true"'), true);
assert.equal(formHTML.includes('role="alert"'), true);
assert.equal(formHTML.includes('type="submit" class="btn primary sm" data-circle-submit disabled'), true, "submit must be disabled when squad name is empty");
assert.equal(formHTML.includes('type="button" class="pm-text-act" data-circle-cancel'), true);
assert.equal(formHTML.indexOf("data-circle-cancel") < formHTML.indexOf("data-circle-submit"), true, "cancel must precede primary save button");
assert.equal(formHTML.includes('id="pm-circle-filter"'), false, "inline member filter must stay hidden for <= 12 selectable peers");

// 3e. Save button disables when 0 members selected, enables when name + >=1 member present; filter appears only when > 12 selectable peers and preserves selection
const twelvePeers = Array.from({ length: 12 }, (_, i) => ({ id: "p" + (i + 1), name: "Pal " + (i + 1), note: "Note " + (i + 1), status: "active" }));
const form12 = PH.renderPeerCirclesSection(
  { circles: [] },
  twelvePeers,
  { circleEditor: { mode: "create", id: "", name: "核心发布小队", topic: "", memberIds: [], filterQuery: "", err: "", errField: "", busy: false } }
);
assert.equal(form12.includes('id="pm-circle-filter"'), false, "12 selectable peers must not show inline filter");
assert.equal(form12.includes('data-circle-submit disabled'), true, "submit must be disabled when 0 members selected");

const eighteenPeers = Array.from({ length: 18 }, (_, i) => ({
  id: "p" + (i + 1),
  name: i === 14 ? "小林的 Collie" : "Pal " + (i + 1),
  note: i === 14 ? "后端发布值班" : "Team " + (i + 1),
  status: "active",
}));
const form18 = PH.renderPeerCirclesSection(
  { circles: [] },
  eighteenPeers,
  { circleEditor: { mode: "create", id: "", name: "核心发布小队", topic: "版本同步", memberIds: ["p1", "p2", "p3", "p4"], filterQuery: "发布值班", err: "", errField: "", busy: false } }
);
assert.equal(form18.includes('id="pm-circle-filter"'), true, ">12 selectable peers must render inline filter");
assert.equal(form18.includes("已选 4"), true, "filtering must preserve live picked count");
assert.equal(form18.includes('data-circle-submit '), true);
assert.equal(form18.includes('data-circle-submit disabled'), false, "submit must enable when name and >=1 member are set");
assert.equal(form18.includes('value="p1" checked'), true, "hidden picked members must keep checked state");
assert.equal(form18.includes('data-pick-search="小林的 collie 后端发布值班 p15" title="后端发布值班">'), true, "matching note peer must stay visible");
assert.equal(form18.includes('pm-circle-pick-box'), true, "picker rows must reserve fixed checkbox slot");
assert.equal(form18.includes('</span> <span class="pm-circle-pick-note">后端发布值班</span>'), true, "picker rows must separate name and note spans with a space for screen readers");
assert.equal(cssSrc.includes(".pm-circle-pick:not(.is-picked) .pm-circle-pick-ico { display: none; }"), false, "picker icon must not toggle display:none and cause layout shift");
assert.equal(cssSrc.includes('.pm-circle-pick > input[type="checkbox"]'), true, "picker checkbox must stay visually hidden even on focus-within");
assert.equal(cssSrc.includes(".pm-circle-picks[hidden] { display: none; }"), true, "hidden picker list must collapse cleanly on zero filter hits");
assert.equal(cssSrc.includes(".pm-circle-pick-name:only-child { max-width: 100%; }"), true, "nameless-note rows must allow name to span full width");
assert.equal(cssSrc.includes(".pm-circle-picks.is-scroll"), false, "redundant .pm-circle-picks.is-scroll padding-bottom rule must be removed");
assert.equal(panelsSrc.includes("picksEl.hidden = visible === 0;"), true, "applyMemberFilter must hide .pm-circle-picks when visible === 0");
const form18Zero = PH.renderPeerCirclesSection(
  { circles: [] },
  eighteenPeers,
  { circleEditor: { mode: "create", id: "", name: "核心发布小队", topic: "", memberIds: [], filterQuery: "no-such-peer-xyz", err: "", errField: "", busy: false } }
);
assert.equal(form18Zero.includes('<div class="pm-circle-picks" hidden>'), true, "zero matching peers must render .pm-circle-picks with hidden");

// 3f. English locale uses Squads / Squad consistently without cartoon trademark
i18nCtx.CollieI18n.setLang("en", { persist: false });
const enFormHTML = PH.renderPeerCirclesSection(
  { circles: [{ id: "release-crew", name: "Release crew", topic: "release-sync", member_ids: ["alice", "bob"], members: [{ id: "alice", name: "Alice", status: "active" }, { id: "bob", name: "Bob", status: "active" }] }] },
  [{ id: "alice", name: "Alice", status: "active" }, { id: "bob", name: "Bob", status: "active" }],
  { circleEditor: { mode: "edit", id: "release-crew", name: "Release crew", topic: "release-sync", memberIds: ["alice", "bob"], filterQuery: "", err: "", errField: "", busy: false } }
);
assert.equal(enFormHTML.includes("Squads · 1"), true);
assert.equal(enFormHTML.includes("Squad name"), true);
assert.equal(enFormHTML.includes("Default topic"), true);
assert.equal(enFormHTML.includes("(optional)"), true);
assert.equal(enFormHTML.includes("2 selected"), true);
assert.equal(enFormHTML.includes("Save squad"), true);
assert.equal(enFormHTML.includes("2 pals"), true);
assert.equal(enFormHTML.includes("is-editing"), true);
i18nCtx.CollieI18n.setLang("zh", { persist: false });

// 3g. Regression: removing/revoking picked peers while form is open prunes ed.memberIds consistently across render, live input sync, and submit payload
const prunedEdZero = { mode: "create", id: "", name: "", topic: "", memberIds: ["alice", "revoked-p"], filterQuery: "", err: "", errField: "", busy: false };
const htmlAfterRemoveAll = PH.renderPeerCirclesSection(
  { circles: [] },
  [{ id: "bob", name: "Bob", status: "active" }, { id: "revoked-p", name: "Revoked", status: "revoked_by_peer" }],
  { circleEditor: prunedEdZero }
);
assert.deepEqual(Array.from(prunedEdZero.memberIds), [], "render must prune removed and revoked_by_peer IDs from ed.memberIds");
assert.equal(htmlAfterRemoveAll.includes("已选 0"), true);
assert.equal(htmlAfterRemoveAll.includes("data-circle-submit disabled"), true);

const prunedEdPartial = { mode: "create", id: "", name: "核心发布小队", topic: "", memberIds: ["alice", "bob", "revoked-p"], filterQuery: "", err: "", errField: "", busy: false };
const htmlAfterRemoveOne = PH.renderPeerCirclesSection(
  { circles: [] },
  [{ id: "bob", name: "Bob", status: "active" }, { id: "revoked-p", name: "Revoked", status: "revoked_by_peer" }],
  { circleEditor: prunedEdPartial }
);
assert.deepEqual(Array.from(prunedEdPartial.memberIds), ["bob"], "render must keep only still-selectable IDs");
assert.equal(htmlAfterRemoveOne.includes("已选 1"), true);
assert.equal(htmlAfterRemoveOne.includes("data-circle-submit disabled"), false);

// Full bindPeerListEvents runtime check for syncCircleFormState + submit payload pruning
function makeMockNode(init = {}) {
  const listeners = new Map();
  const classes = new Set();
  return {
    value: "",
    textContent: "",
    disabled: false,
    hidden: false,
    checked: false,
    dataset: {},
    classList: {
      toggle(c, on) { const f = on === undefined ? !classes.has(c) : !!on; if (f) classes.add(c); else classes.delete(c); return f; },
      contains(c) { return classes.has(c); },
    },
    addEventListener(type, fn) { if (!listeners.has(type)) listeners.set(type, []); listeners.get(type).push(fn); },
    async dispatch(type, extra = {}) {
      const ev = { type, target: this, preventDefault() {}, stopPropagation() {}, ...extra };
      for (const fn of listeners.get(type) || []) await fn(ev);
    },
    querySelector() { return null; },
    querySelectorAll() { return []; },
    removeAttribute() {},
    closest() { return null; },
    focus() {},
    ...init,
  };
}
const bindCode = [
  extractFn(panelsSrc, "peerDataSig"),
  extractFn(panelsSrc, "bindPeerListEvents"),
  "bindPeerListEvents;",
].join("\n");
const submitCalls = [];
let patchCalls = 0;
const bindDraft = {
  data: { peers: [{ id: "bob", name: "Bob", status: "active" }, { id: "revoked-p", name: "Revoked", status: "revoked_by_peer" }], circles: [] },
  circleEditor: { mode: "create", id: "", name: "", topic: "", memberIds: ["alice", "revoked-p"], filterQuery: "", err: "", errField: "", busy: false },
};
const bindSandbox = {
  tx,
  __S: { intModalKind: "peers", intModalDraft: bindDraft, peersPayload: null, view: "collie" },
  trackIME: () => ({}),
  isIMEComposing: () => false,
  isPostCompositionSafariEnter: () => false,
  patchPeerHeaderAndList: () => { patchCalls++; },
  fetchSuperPeers: async () => bindDraft.data,
  toast: () => {},
  api: async (url, opts) => { submitCalls.push({ url, opts }); return { ok: true, circle: { name: opts?.body?.name || "" } }; },
};
vm.createContext(bindSandbox);
const bindPeerListEventsFn = vm.runInContext(bindCode, bindSandbox);

const nameInp = makeMockNode({ value: "" });
const topicInp = makeMockNode({ value: "" });
const countEl = makeMockNode({ textContent: "已选 0" });
const submitBtn = makeMockNode({ disabled: true });
const formEl = makeMockNode({
  querySelector(sel) {
    if (sel === "#pm-circle-name") return nameInp;
    if (sel === "#pm-circle-topic") return topicInp;
    if (sel === "[data-circle-picked-count]") return countEl;
    if (sel === "[data-circle-submit]") return submitBtn;
    return null;
  },
});
const slotEl = makeMockNode({
  querySelector(sel) { return sel === "[data-peer-circle-form]" ? formEl : null; },
});
bindPeerListEventsFn(slotEl);

// Case 3g-1: Only previously picked peers were removed/revoked -> typing squad name must stay "已选 0" & disabled, and submit must not POST stale IDs
nameInp.value = "核心发布小队";
const testPrunePromise = (async () => {
  await nameInp.dispatch("input");
  assert.deepEqual(Array.from(bindDraft.circleEditor.memberIds), [], "syncCircleFormState must prune removed/revoked IDs");
  assert.equal(countEl.textContent, "已选 0", "typing squad name must not jump count back to stale memberIds length");
  assert.equal(countEl.classList.contains("is-zero"), true);
  assert.equal(submitBtn.disabled, true, "Save button must remain disabled when all picked peers were removed");

  await formEl.dispatch("submit");
  assert.equal(submitCalls.length, 0, "submit must block and never POST stale removed/revoked peer IDs");
  assert.equal(bindDraft.circleEditor.errField, "members");
  assert.deepEqual(Array.from(bindDraft.circleEditor.memberIds), []);

  // Case 3g-2: Mixed stale + still-selectable peers -> sync counts only selectable & submit payload strips stale IDs
  bindDraft.circleEditor.busy = false;
  bindDraft.circleEditor.err = "";
  bindDraft.circleEditor.errField = "";
  bindDraft.circleEditor.memberIds = ["alice", "bob", "revoked-p"];
  await nameInp.dispatch("input");
  assert.deepEqual(Array.from(bindDraft.circleEditor.memberIds), ["bob"]);
  assert.equal(countEl.textContent, "已选 1");
  assert.equal(submitBtn.disabled, false);

  // Inject another stale ID right before submit (race without re-render) and verify submit payload prunes it too
  bindDraft.circleEditor.memberIds = ["alice", "bob", "revoked-p"];
  await formEl.dispatch("submit");
  assert.equal(submitCalls.length, 1);
  assert.equal(submitCalls[0].url, "/api/super/peers/circles");
  assert.deepEqual(Array.from(submitCalls[0].opts.body.member_ids), ["bob"], "submit payload must contain only selectable peer IDs");
})();

// 3h. patchPeerHeaderAndList hides friend list & eyebrow while squad form is open and restores immediately when closed (empty and non-empty circles)
const listSlot = { innerHTML: "" };
const patchDraft = {
  data: {
    hub_id: "h1",
    hub_name: "Me",
    enabled: true,
    addrs: [],
    peers: [
      { id: "alice", name: "Alice", status: "active", mode: "advise" },
      { id: "bob", name: "Bob", status: "active", mode: "advise" },
    ],
    circles: [],
    blocklist: [{ hub_id: "blk1", name: "Blocked" }],
  },
  circleEditor: { mode: "create", id: "", name: "", topic: "", memberIds: [], filterQuery: "", err: "", errField: "", busy: false },
  approveModes: {},
  pingState: {},
  showAddrIds: {},
  addrEditingId: "",
  addrDraft: "",
  addrBusyId: "",
  confirmRevokeId: "",
  confirmDeleteCircleId: "",
  busyPeerId: "",
  busyCircleId: "",
};
const patchSandbox = {
  tx,
  curLang: () => i18nCtx.CollieI18n.getLang(),
  __S: { intModalKind: "peers", intModalDraft: patchDraft },
  intModal: {},
  $: (sel) => (sel === "#peer-list-slot" ? listSlot : null),
  syncPeerTabBadges: () => {},
  bindPeerListEvents: () => {},
  reanchorOpenPeerPopovers: () => {},
  peerNameCellHTML: (p) => '<span class="pm-peer-name">' + p.name + "</span>",
  peerNoteCellHTML: () => "",
  pendingNameCellHTML: (p) => p.name,
  pendingNoteCellHTML: () => "",
  peerModeInfo: (m) => ({ label: m, short: m }),
  peerReasonLabel: () => "",
  peerErrorTriggerAddr: () => "",
  peerShortAddrHost: (a) => a,
  findSameNameActivePeerForRevoked: () => null,
  ago: () => "1m",
  esc: (s) => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"),
};
vm.createContext(patchSandbox);
const patchFn = vm.runInContext(
  extractFn(panelsSrc, "renderPeerCirclesSection") + "\n" + extractFn(panelsSrc, "patchPeerHeaderAndList") + "\npatchPeerHeaderAndList;",
  patchSandbox
);
// Empty circles + form open -> friend list and blocklist hidden, no collapse button
patchFn();
assert.equal(listSlot.innerHTML.includes("pm-circle-form"), true, "form must render when circleEditor is open");
assert.equal(listSlot.innerHTML.includes("pm-friend-list"), false, "friend list must hide while squad form is open (0 squads)");
assert.equal(listSlot.innerHTML.includes("pm-fold"), false, "blocklist must hide while squad form is open");
assert.equal(listSlot.innerHTML.includes("data-circle-collapse"), false, "redundant collapse button must stay absent");
assert.equal(listSlot.innerHTML.includes("data-circle-cancel"), true, "form footer cancel button must remain");
// Empty circles + form closed -> friend list & blocklist immediately restored
patchDraft.circleEditor = null;
patchFn();
assert.equal(listSlot.innerHTML.includes("pm-friend-list"), true, "friend list must restore after cancel/save (0 squads)");
assert.equal(listSlot.innerHTML.includes("pm-fold"), true, "blocklist must restore after cancel/save");
assert.equal(listSlot.innerHTML.includes("pm-friends-eyebrow"), false, "empty squads state omits friends eyebrow");
// Existing circles + form open -> friend list & eyebrow hidden
patchDraft.data.circles = [{ id: "c1", name: "Core", member_ids: ["alice", "bob"], members: [{ id: "alice", name: "Alice", status: "active" }, { id: "bob", name: "Bob", status: "active" }] }];
patchDraft.circleEditor = { mode: "edit", id: "c1", name: "Core", topic: "", memberIds: ["alice", "bob"], filterQuery: "", err: "", errField: "", busy: false };
patchFn();
assert.equal(listSlot.innerHTML.includes("pm-friend-list"), false, "friend list must hide while squad edit form is open");
assert.equal(listSlot.innerHTML.includes("pm-friends-eyebrow"), false, "friends eyebrow must hide while squad edit form is open");
assert.equal(listSlot.innerHTML.includes("data-circle-collapse"), false, "redundant collapse button must stay absent in edit mode");
// Existing circles + form closed -> friend list & eyebrow restored
patchDraft.circleEditor = null;
patchFn();
assert.equal(listSlot.innerHTML.includes("pm-friend-list"), true, "friend list must restore after cancel/save (with squads)");
assert.equal(listSlot.innerHTML.includes("pm-friends-eyebrow"), true, "friends eyebrow must restore after cancel/save (with squads)");

// 4. Verify retryPeerBroadcast flow & API contract
const apiCalls = [];
const toasts = [];
let renders = 0;
let bcState = {
  broadcast_id: "bc_demo_1",
  delivered_count: 1,
  queued_count: 0,
  failed_count: 1,
  retryable: true,
  recipients: [
    { peer_id: "alice", peer_name: "Alice", status: "delivered" },
    { peer_id: "bob", peer_name: "Bob", status: "failed", error: "timeout" },
  ],
};
const retrySandbox = {
  tx,
  peerEventExpandedIds: new Set(["e10"]),
  peerEventBodyCache: new Map([["e10", { state: "ready", msg: null, broadcast: bcState, retrying: false, err: "", seq: 1 }]]),
  peerEventBodySeq: 1,
  peerEventBodyRev: 0,
  renderSuper: () => { renders++; },
  toast: (msg, tone) => { toasts.push({ msg, tone }); },
  api: async (url, opts) => {
    apiCalls.push({ url, method: opts?.method || "GET" });
    if (url === "/api/super/peer-broadcasts/bc_demo_1/retry" && opts?.method === "POST") {
      bcState = {
        ...bcState,
        delivered_count: 2,
        failed_count: 0,
        retryable: false,
        recipients: [
          { peer_id: "alice", peer_name: "Alice", status: "delivered" },
          { peer_id: "bob", peer_name: "Bob", status: "delivered" },
        ],
      };
      return { ok: true, delivered_count: 2, queued_count: 0, failed_count: 0, retried_count: 1 };
    }
    if (url === "/api/super/peer-broadcasts/bc_demo_1") {
      return { ok: true, broadcast: bcState };
    }
    throw new Error("unexpected api call: " + url);
  },
};
vm.createContext(retrySandbox);
const retryFn = vm.runInContext(extractFn(appSrc, "retryPeerBroadcast") + "\nretryPeerBroadcast;", retrySandbox);
Promise.all([
  testPrunePromise,
  retryFn("bc_demo_1", "e10").then((ok) => {
    assert.equal(ok, true);
    assert.deepEqual(apiCalls, [
      { url: "/api/super/peer-broadcasts/bc_demo_1/retry", method: "POST" },
      { url: "/api/super/peer-broadcasts/bc_demo_1", method: "GET" },
    ]);
    const updated = retrySandbox.peerEventBodyCache.get("e10");
    assert.equal(updated.broadcast.failed_count, 0);
    assert.equal(updated.broadcast.delivered_count, 2);
    assert.equal(updated.broadcast.retryable, false);
    assert.equal(renders >= 2, true);
    assert.equal(toasts.length, 1);
    assert.equal(toasts[0].msg.includes("送达 2"), true);
  }),
]).catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	if out, err := runNodeScript(t, "", script, appJSPath, panelsJSPath, appCSSPath); err != nil {
		t.Fatalf("pal circles frontend regression failed: %v\n%s", err, string(out))
	}
}
