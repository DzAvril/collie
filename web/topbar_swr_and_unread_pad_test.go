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

func TestCompactPayloadPreservesPinnedClosedTopicsBeyondCap(t *testing.T) {
	t.Parallel()

	cacheJS, err := os.ReadFile("cache.js")
	if err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.js")
	if err := os.WriteFile(cachePath, cacheJS, 0o600); err != nil {
		t.Fatal(err)
	}
	script := `
const fs = require("node:fs");
const vm = require("node:vm");
const assert = require("node:assert/strict");

const cacheSrc = fs.readFileSync(process.argv[1], "utf8");
const win = {
  location: { pathname: "/", origin: "http://127.0.0.1:7788" },
  navigator: {},
  document: { querySelector: () => null, getElementById: () => null, createElement: () => ({}) },
  localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  setTimeout: () => 1, clearTimeout() {},
  Date, Map, Set, Array, Object, String, Number, Boolean, JSON, Math, RegExp, Promise, Error, Symbol, console,
};
win.window = win;
win.self = win;
win.globalThis = win;
const ctx = vm.createContext(win);
vm.runInContext(cacheSrc, ctx);

const topics = [];
for (let i = 1; i <= 32; i++) {
  topics.push({
    root_id: "e" + i,
    latest_id: "e" + i,
    total_count: 1,
    topic: "open-topic-" + i,
    title: "Open Topic " + i,
    pinned: i === 2,
    closed: false,
  });
}
topics.push({
  root_id: "e99",
  latest_id: "e105",
  total_count: 6,
  topic: "closed-pinned-tail",
  title: "Closed Pinned Tail",
  pinned: true,
  closed: true,
});
topics.push({
  root_id: "e99",
  latest_id: "e105",
  total_count: 6,
  topic: "closed-pinned-tail",
  title: "Closed Pinned Tail Dup",
  pinned: true,
  closed: true,
});

const compacted = win.__collieCache.compactPayload(
  {
    router: { alive: true, status: "idle" },
    entries: [],
    pending: [],
    pinned: [],
    workers: [],
    topics,
    pinned_topics: ["closed-pinned-tail", "open-topic-2"],
  },
  {},
  {}
);

const list = compacted?.sup?.topics || [];
assert.equal(list.length, 31, "first 30 topics + 1 deduplicated pinned closed tail topic");
const tail = list.find((item) => item.root_id === "e99");
assert.ok(tail, "pinned closed topic past index 30 must survive compactPayload");
assert.equal(tail.pinned, true, "pinned flag preserved");
assert.equal(tail.closed, true, "closed flag preserved so pinnedFallback cannot resurrect it");
const openTwo = list.filter((item) => item.root_id === "e2");
assert.equal(openTwo.length, 1, "pinned topic already within first 30 must not be duplicated");
assert.equal(openTwo[0].closed, false, "open topic keeps closed === false");
`
	if out, err := runNodeScript(t, "", script, cachePath); err != nil {
		t.Fatalf("compactPayload pinned/closed test failed: %v\n%s", err, string(out))
	}
}

func TestTopbarSWRReconcileSkipsFlipAnimation(t *testing.T) {
	t.Parallel()

	js := string(AppJS())
	for _, want := range []string{
		"if (typeof syncTopicStageUI === \"function\") syncTopicStageUI(knownThreadInfo, null, opts?.noEnterAnim ? { immediate: true, keepMobAnim: true } : null);",
		"const canFlip = !opts?.immediate && !renaming && trackVisible && opts?.wasVisible !== false",
		"const skipGlide = _justExitedStageRename || !!opts?.immediate;",
		"syncTopbarPinnedDom(segItems, !active && !todayActive, { wasVisible: !wasHidden && showCrumb, skipGlide, immediate: !!opts?.immediate, todaySelected: todayActive, preGeom: preTopbarGeom, skipLayoutReads: skipTopbarReads });",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("web/app.js missing %q", want)
		}
	}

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
const start = src.indexOf("  function _readTcTrackGeom(canFlip) {");
const end = src.indexOf("\n  function getActiveTopicStageMeta(", start);
assert.ok(start > 0 && end > start, "syncTopbarPinnedDom block must be extractable");
const fnSrc = src.slice(start, end);

let animateCalls = 0;
function makeCls() {
  const set = new Set();
  return {
    add: (...xs) => xs.forEach((x) => set.add(x)),
    remove: (...xs) => xs.forEach((x) => set.delete(x)),
    toggle: (x, f) => (f === undefined ? (set.has(x) ? set.delete(x) : set.add(x)) : (f ? set.add(x) : set.delete(x))),
    contains: (x) => set.has(x),
  };
}
function makeEl(tag, cls = "") {
  const el = {
    tagName: tag.toUpperCase(),
    className: cls,
    classList: makeCls(),
    dataset: {},
    children: [],
    parentNode: null,
    hidden: false,
    isConnected: true,
    offsetLeft: 0,
    offsetWidth: 60,
    scrollWidth: 200,
    clientWidth: 400,
    attrs: {},
    setAttribute(k, v) { this.attrs[k] = String(v); },
    getAttribute(k) { return this.attrs[k]; },
    appendChild(c) { c.parentNode = this; this.children.push(c); return c; },
    insertBefore(c, ref) {
      c.parentNode = this;
      const idx = ref ? this.children.indexOf(ref) : -1;
      if (idx >= 0) this.children.splice(idx, 0, c);
      else this.children.push(c);
      return c;
    },
    remove() {
      if (!this.parentNode) return;
      const idx = this.parentNode.children.indexOf(this);
      if (idx >= 0) this.parentNode.children.splice(idx, 1);
      this.parentNode = null;
    },
    getBoundingClientRect() {
      return { left: this.offsetLeft, width: this.offsetWidth, height: 32 };
    },
    animate() {
      animateCalls++;
      return { finished: Promise.resolve(), cancel() {} };
    },
  };
  for (const c of cls.split(/\s+/).filter(Boolean)) el.classList.add(c);
  return el;
}

const track = makeEl("div", "tc-track");
const mainBtn = makeEl("button", "tc-seg-item is-selected");
mainBtn.offsetLeft = 0;
track.appendChild(mainBtn);
const tsb = makeEl("div", "topic-stage-bar");
tsb.hidden = false;

const ctx = vm.createContext({
  document: { createElement: (tag) => makeEl(tag) },
  tcTrackEl: track,
  tcMainBtn: mainBtn,
  tcTodayBtn: null,
  tcMainSep: null,
  tsbEl: tsb,
  tsbRenameState: null,
  tsbRenameForm: null,
  _tcDrag: null,
  _tcFlipToken: 0,
  _tcItemAnims: new Map(),
  gmLive: () => true,
  tx: (k) => k,
  nbSetCls: (el, c, v) => el.classList.toggle(c, !!v),
  nbSetAttr: (el, k, v) => el.setAttribute(k, v),
  nbSetProp: (el, k, v) => { el[k] = v; if (k === "className") { el.classList = makeCls(); for (const c of String(v).split(/\s+/).filter(Boolean)) el.classList.add(c); } },
  _setTcLabel: (el, txt) => { el.textContent = txt; },
  mkTopicEl: (tag, cls) => makeEl(tag, cls),
  _matchStageRenameBtn: () => false,
  _nextSib: (el) => { const p = el?.parentNode; if (!p) return null; const i = p.children.indexOf(el); return i >= 0 ? (p.children[i + 1] || null) : null; },
  _nbPlace: (parent, node, ref) => parent.insertBefore(node, ref),
  _stopTcThumbGlide: () => {},
  _stopTcItemAnims: () => {},
  _nbAnimDone: (a) => a.finished,
  _syncTcTrackFade: () => {},
  _tcGlideThumb: () => { animateCalls++; },
  Map, Set, Array, Object, String, Math, Promise,
});
const syncTopbarPinnedDom = vm.runInContext("(() => {\n" + fnSrc + "\n  return syncTopbarPinnedDom;\n})()", ctx);

const items = [
  { key: "t:alpha", rootId: "e1", topic: "alpha", title: "Alpha", status: "idle", isSelected: false, isTemp: false },
];

// Immediate (SWR -> live reconcile) must NOT start FLIP or enter animations.
syncTopbarPinnedDom(items, true, { wasVisible: true, skipGlide: true, immediate: true });
assert.equal(animateCalls, 0, "immediate: true must skip FLIP and enter animations");
assert.equal(track.classList.contains("is-flipping"), false, "immediate: true must not add is-flipping");

// Normal update (immediate false/omitted) triggers enter/FLIP animation.
const items2 = [
  ...items,
  { key: "t:beta", rootId: "e2", topic: "beta", title: "Beta", status: "idle", isSelected: false, isTemp: false },
];
syncTopbarPinnedDom(items2, true, { wasVisible: true });
assert.ok(animateCalls > 0, "normal update without immediate must animate entering pin");
assert.equal(track.classList.contains("is-flipping"), true, "normal update adds is-flipping when animating");
`
	if out, err := runNodeScript(t, "", script, appPath); err != nil {
		t.Fatalf("syncTopbarPinnedDom immediate FLIP test failed: %v\n%s", err, string(out))
	}
}
