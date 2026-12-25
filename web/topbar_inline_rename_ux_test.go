package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWebTopbarInlineRenameUX guards the full topbar inline-rename UX contract:
//   - Unified soft-capsule inline rename styling (no global 2.5px input shadow + bottom underline clash),
//   - Auto-sizing width via field-sizing: content with safe bounds and @supports fallback,
//   - In-place slot editing inside #tc-track for active, inactive (on Main or another topic), cold, and untitled pills without hijacking active view,
//   - Mouse/pointer/contextmenu/keyboard/IME isolation (incl. Safari post-composition Enter),
//   - Single-submit Enter/blur/Esc semantics with exact target-pill focus restoration,
//   - Zero-move SSE resilience (sibling status/pin updates never detach, blur, or reset the live rename input).
func TestWebTopbarInlineRenameUX(t *testing.T) {
	t.Parallel()

	appJS := string(AppJS())
	appCSS := string(AppCSS())
	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	demoJSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app.js: %v", err)
	}

	// 1. Static CSS guards across both web/app.css and docs/demo/app.css
	for _, pair := range [][2]string{{"web/app.css", appCSS}, {"docs/demo/app.css", string(demoCSSBytes)}} {
		label, src := pair[0], pair[1]
		for _, want := range []string{
			".tc-seg-item[hidden]",
			".tsb-rename-form {",
			"border-radius: 999px;",
			".tsb-rename-form:focus-within {",
			".tsb-rename-form.is-invalid",
			".tsb-rename-form .tsb-title-input {",
			"field-sizing: content;",
			"width: auto;",
			"min-inline-size: 4ch;",
			"max-inline-size: 224px;",
			"@supports not (field-sizing: content)",
			".tsb-rename-form .tsb-title-input:hover,",
			".tsb-rename-form .tsb-title-input:focus,",
			".tsb-rename-form .tsb-title-input:focus-visible {",
			"box-shadow: none;",
			"user-select: text;",
			".topic-crumb.is-renaming { display: inline-flex; }",
			".topic-crumb.is-renaming .tc-track { flex: 1 1 auto; width: 100%; }",
			".tsb-rename-form .tsb-title-input { font-size: 16px; line-height: 1.3; }",
			".tsb-rename-form:focus-within { border-color: Highlight; outline: 2px solid Highlight; outline-offset: -2px; }",
		} {
			if !strings.Contains(src, want) {
				t.Fatalf("%s missing topbar inline rename CSS contract %q", label, want)
			}
		}
		if coarseIdx := strings.Index(src, ".tsb-rename-form { height: 32px; padding-inline: 12px; }"); coarseIdx < 0 {
			t.Fatalf("%s missing coarse-pointer .tsb-rename-form block", label)
		} else {
			coarseBlock := src[coarseIdx : min(len(src), coarseIdx+300)]
			if !strings.Contains(coarseBlock, ".tsb-rename-form .tsb-title-input { font-size: 16px; line-height: 1.3; }") {
				t.Fatalf("%s @media (pointer: coarse) must enforce 16px on .tsb-rename-form .tsb-title-input to prevent tablet/iPad focus zoom", label)
			}
		}
		if fcIdx := strings.Index(src, ".tsb-rename-form { border-color: ButtonBorder; background: Field; }"); fcIdx < 0 {
			t.Fatalf("%s missing forced-colors .tsb-rename-form block", label)
		} else {
			fcBlock := src[fcIdx : min(len(src), fcIdx+250)]
			if strings.Contains(fcBlock, "outline-offset: 1px") || !strings.Contains(fcBlock, "outline-offset: -2px") {
				t.Fatalf("%s @media (forced-colors: active) must use inward outline-offset: -2px (not clipped outward 1px), got:\n%s", label, fcBlock)
			}
		}
		if idx := strings.Index(src, ".tsb-rename-form .tsb-title-input {"); idx >= 0 {
			end := strings.Index(src[idx:], "}")
			block := src[idx : idx+end]
			if strings.Contains(block, "border-bottom:") {
				t.Fatalf("%s .tsb-rename-form .tsb-title-input must not apply legacy bottom underline, got:\n%s", label, block)
			}
		}
		if strings.Contains(src, ".tsb-rename-form { display: flex; align-items: center; gap: 6px; flex: 0 1 220px;") {
			t.Fatalf("%s must not retain legacy fixed 220px .tsb-rename-form width", label)
		}
	}
	if !strings.Contains(string(demoJSBytes), "_mountStageRenameFormInSlot") {
		t.Fatalf("docs/demo/app.js must be synced with web/js/17a-notebook-threads.js (run sh scripts/demo.sh)")
	}

	// 2. Real event-chain DOM runtime VM test
	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, []byte(appJS), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");

function makeClassList(el) {
  const set = new Set();
  const sync = () => { el._className = [...set].join(" "); };
  return {
    _setFromString(s) { set.clear(); for (const c of String(s || "").trim().split(/\s+/)) if (c) set.add(c); sync(); },
    add: (...cs) => { for (const c of cs) if (c) set.add(c); sync(); },
    remove: (...cs) => { for (const c of cs) if (c) set.delete(c); sync(); },
    toggle: (c, f) => { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); sync(); return on; },
    contains: (c) => set.has(c),
    toString: () => [...set].join(" "),
  };
}

let renameFormDomMoves = 0;
function makeEl(id = "", tag = "DIV") {
  const listeners = new Map();
  const subBySel = new Map();
  const styleProps = new Map();
  let popOpen = false;
  const el = {
    id, tagName: tag, hidden: false, _className: "", _html: "", textContent: "", value: "", placeholder: "",
    disabled: false, tabIndex: 0, scrollTop: 0, scrollLeft: 0, scrollWidth: 320, clientWidth: 420,
    scrollHeight: 400, clientHeight: 400, offsetLeft: 0, offsetWidth: 80, offsetHeight: 28,
    parentNode: null, dataset: {}, attrs: {}, children: [], isConnected: true,
    style: {
      setProperty(k, v) { styleProps.set(k, String(v)); },
      removeProperty(k) { styleProps.delete(k); },
      getPropertyValue(k) { return styleProps.get(k) || ""; },
    },
    setAttribute(k, v) {
      this.attrs[k] = String(v);
      if (k === "class") this.classList._setFromString(v);
      if (k.startsWith("data-")) {
        const dk = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        this.dataset[dk] = String(v);
      }
    },
    getAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null; },
    removeAttribute(k) {
      delete this.attrs[k];
      if (k.startsWith("data-")) {
        const dk = k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        delete this.dataset[dk];
      }
    },
    hasAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k); },
    addEventListener(t, fn) { if (!listeners.has(t)) listeners.set(t, []); listeners.get(t).push(fn); },
    removeEventListener() {},
    dispatchEvent(ev) {
      const e = {
        defaultPrevented: false,
        propagationStopped: false,
        bubbles: ev?.bubbles !== false,
        preventDefault() { this.defaultPrevented = true; },
        stopPropagation() { this.propagationStopped = true; },
        target: ev?.target || this,
        currentTarget: this,
        ...ev,
      };
      let cur = this;
      while (cur) {
        e.currentTarget = cur;
        for (const fn of (cur._listeners.get(e.type) || [])) fn(e);
        if (!e.bubbles || e.propagationStopped) break;
        cur = cur.parentNode;
      }
      if (e.bubbles && !e.propagationStopped) {
        for (const fn of (docListeners.get(e.type) || [])) fn(e);
      }
      return e;
    },
    _listeners: listeners,
    append(...cs) { for (const c of cs) this.appendChild(c); },
    appendChild(c) {
      if (c && typeof c === "object") {
        if (c.id === "tsb-rename-form") renameFormDomMoves++;
        if (c.parentNode) c.parentNode.removeChild(c);
        c.parentNode = this;
        this.children.push(c);
      }
      return c;
    },
    removeChild(c) {
      const i = this.children.indexOf(c);
      if (i >= 0) this.children.splice(i, 1);
      if (c) c.parentNode = null;
      return c;
    },
    insertBefore(c, ref) {
      if (!c || typeof c !== "object") return c;
      if (c.id === "tsb-rename-form") renameFormDomMoves++;
      if (c.parentNode) c.parentNode.removeChild(c);
      c.parentNode = this;
      const idx = ref ? this.children.indexOf(ref) : -1;
      if (idx >= 0) this.children.splice(idx, 0, c);
      else this.children.push(c);
      return c;
    },
    remove() { this.parentNode?.removeChild?.(this); },
    replaceChildren(...cs) { this.children.length = 0; for (const c of cs) this.appendChild(c); },
    focus() { doc.activeElement = this; },
    blur() { if (doc.activeElement === this) doc.activeElement = doc.body; },
    select() { this._selected = true; },
    scrollIntoView() {},
    showPopover() { popOpen = true; },
    hidePopover() { popOpen = false; },
    matches(sel) {
      if (sel === ":popover-open") return popOpen;
      if (sel === ".tc-seg-item.is-selected") return this.classList.contains("tc-seg-item") && this.classList.contains("is-selected");
      if (sel === ".tc-pin-item") return this.classList.contains("tc-pin-item");
      if (sel === ".tc-main-item") return this.classList.contains("tc-main-item");
      if (sel === ".tsb-rename-form") return this.classList.contains("tsb-rename-form");
      if (sel === ".tsb-more-item:not([hidden]):not(:disabled)") return this.classList.contains("tsb-more-item") && !this.hidden && !this.disabled;
      if (sel === ".tsb-more-item[data-tsb-act]") return this.classList.contains("tsb-more-item") && !!this.dataset.tsbAct;
      return false;
    },
    closest(sel) {
      let cur = this;
      while (cur) {
        for (const p of String(sel || "").split(",").map((s) => s.trim())) {
          if (p.startsWith("#") && cur.id === p.slice(1)) return cur;
          if (p.startsWith(".") && cur.classList?.contains?.(p.slice(1).split("[")[0])) return cur;
        }
        cur = cur.parentNode;
      }
      return null;
    },
    contains(node) {
      let cur = node;
      while (cur) { if (cur === this) return true; cur = cur.parentNode; }
      return false;
    },
    querySelector(sel) {
      if (sel && sel.startsWith("#")) return getEl(sel.slice(1));
      const walk = (n) => {
        for (const c of (n.children || [])) {
          if (c.matches?.(sel) || (sel.startsWith(".") && c.classList?.contains?.(sel.slice(1).split(":")[0]))) return c;
          const r = walk(c);
          if (r) return r;
        }
        return null;
      };
      const hit = walk(this);
      if (hit) return hit;
      if (this.id === "topic-crumb" || this.id === "tc-track" || this.id === "tc-ctx-list" || this.id === "tsb-more-list" || this.classList.contains("tc-seg-item")) return null;
      if (!subBySel.has(sel)) subBySel.set(sel, makeEl("", sel === "input" ? "INPUT" : "DIV"));
      return subBySel.get(sel);
    },
    querySelectorAll(sel) {
      const out = [];
      const walk = (n) => {
        for (const c of (n.children || [])) {
          if (c.matches?.(sel) || (sel.startsWith(".") && c.classList?.contains?.(sel.slice(1).split(":")[0]))) out.push(c);
          walk(c);
        }
      };
      walk(this);
      return out;
    },
    getBoundingClientRect() { return { left: 400, right: 520, top: 16, bottom: 44, width: 120, height: 28 }; },
    get nextSibling() {
      if (!this.parentNode) return null;
      const i = this.parentNode.children.indexOf(this);
      return i >= 0 ? (this.parentNode.children[i + 1] || null) : null;
    },
    get className() { return this._className; },
    set className(v) { this.classList._setFromString(v); },
    get innerHTML() { return this._html; },
    set innerHTML(v) { this._html = String(v || ""); },
    get parentElement() { return this.parentNode; },
    get firstChild() { return this.children[0] || null; },
    get firstElementChild() { return this.children[0] || null; },
  };
  el.classList = makeClassList(el);
  return el;
}

const byId = new Map();
const getEl = (id, tag = "DIV") => { if (!byId.has(id)) byId.set(id, makeEl(id, tag)); return byId.get(id); };

const vCollie = getEl("v-collie", "SECTION");
const collieTop = makeEl("", "DIV"); collieTop.className = "collie-top";
const topicCrumb = getEl("topic-crumb", "DIV"); topicCrumb.className = "topic-crumb"; topicCrumb.hidden = true;
const tcTrack = getEl("tc-track", "DIV"); tcTrack.className = "tc-track";
const tcThumb = getEl("tc-thumb", "SPAN"); tcThumb.className = "tc-thumb"; tcThumb.hidden = true;
const tcMainBtn = getEl("tc-main-btn", "BUTTON"); tcMainBtn.className = "tc-seg-item tc-main-item is-selected"; tcMainBtn.dataset.tcMain = "1";
const tcMainLbl = makeEl("", "SPAN"); tcMainLbl.className = "tc-pin-lbl";
const tcMainTxt = makeEl("", "SPAN"); tcMainTxt.className = "tc-pin-txt"; tcMainTxt.textContent = "主对话";
tcMainLbl.appendChild(tcMainTxt); tcMainBtn.appendChild(tcMainLbl);
const tcMainSep = getEl("tc-main-sep", "SPAN"); tcMainSep.className = "tc-sep";
tcTrack.append(tcThumb, tcMainBtn, tcMainSep);
const tsbMobBack = getEl("tsb-mob-back", "BUTTON"); tsbMobBack.hidden = true;
const tsbRenameForm = getEl("tsb-rename-form", "FORM"); tsbRenameForm.className = "tsb-rename-form"; tsbRenameForm.hidden = true;
const tsbDot = makeEl("", "SPAN"); tsbDot.className = "tsb-dot";
const tsbTitleInput = getEl("tsb-title-input", "INPUT"); tsbTitleInput.className = "tsb-title-input";
tsbRenameForm.append(tsbDot, tsbTitleInput);
const tsbRenameErr = getEl("tsb-rename-err", "DIV"); tsbRenameErr.className = "tsb-rename-err"; tsbRenameErr.hidden = true;
const tcHeadActs = getEl("tc-head-acts", "SPAN"); tcHeadActs.hidden = true;
const tsbMoreBtn = getEl("tsb-more-btn", "BUTTON"); tsbMoreBtn.hidden = true;
const tsbMoreMenu = getEl("tsb-more-menu", "DIV");
const tsbMoreList = getEl("tsb-more-list", "DIV");
const tsbActPin = getEl("tsb-act-pin", "BUTTON"); tsbActPin.className = "tsb-more-item"; tsbActPin.dataset.tsbAct = "pin";
const tsbActRename = getEl("tsb-act-rename", "BUTTON"); tsbActRename.className = "tsb-more-item"; tsbActRename.dataset.tsbAct = "rename";
const tsbActSep = getEl("tsb-act-sep", "HR");
const tsbActClose = getEl("tsb-act-close", "BUTTON"); tsbActClose.className = "tsb-more-item"; tsbActClose.dataset.tsbAct = "close";
tsbMoreList.append(tsbActPin, tsbActRename, tsbActSep, tsbActClose);
tsbMoreMenu.appendChild(tsbMoreList);
const tcCtxMenu = getEl("tc-ctx-menu", "DIV");
const tcCtxList = getEl("tc-ctx-list", "DIV");
const tcCtxPin = getEl("tc-ctx-pin", "BUTTON"); tcCtxPin.className = "tsb-more-item"; tcCtxPin.dataset.tcCtxAct = "pin";
const tcCtxRename = getEl("tc-ctx-rename", "BUTTON"); tcCtxRename.className = "tsb-more-item"; tcCtxRename.dataset.tcCtxAct = "rename";
const tcCtxSep = getEl("tc-ctx-sep", "HR");
const tcCtxClose = getEl("tc-ctx-close", "BUTTON"); tcCtxClose.className = "tsb-more-item"; tcCtxClose.dataset.tcCtxAct = "close";
tcCtxList.append(tcCtxPin, tcCtxRename, tcCtxSep, tcCtxClose);
tcCtxMenu.appendChild(tcCtxList);
topicCrumb.append(tcTrack, tsbRenameForm);
collieTop.append(tsbMobBack, topicCrumb, tcHeadActs, tsbRenameErr);
vCollie.appendChild(collieTop);
const superBody = makeEl("super-body", "DIV");
superBody.appendChild(getEl("super-thread", "DIV"));
vCollie.appendChild(superBody);

const pendingTimers = [];
const docListeners = new Map();
const store = new Map();
const doc = {
  documentElement: makeEl("html", "HTML"),
  body: makeEl("body", "BODY"),
  activeElement: null,
  hidden: false, visibilityState: "visible", title: "Collie",
  hasFocus: () => true,
  getElementById: (id) => getEl(id),
  querySelector: (sel) => {
    if (!sel || sel === "dialog[open]") return null;
    if (sel === "#v-collie .collie-top") return collieTop;
    if (sel.startsWith("#")) return getEl(sel.slice(1));
    return null;
  },
  querySelectorAll: () => [],
  addEventListener(t, fn) { if (!docListeners.has(t)) docListeners.set(t, []); docListeners.get(t).push(fn); },
  removeEventListener() {},
  dispatchEvent(ev) {
    const e = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; }, stopPropagation() {}, ...ev };
    for (const fn of (docListeners.get(e.type) || [])) fn(e);
    return e;
  },
  createElement: (tag) => makeEl("", String(tag || "DIV").toUpperCase()),
  createDocumentFragment: () => makeEl("", "#FRAG"),
};

const apiCalls = [];
let nextOrganizeResp = null;
const win = {
  document: doc,
  location: { hash: "#/collie", href: "http://127.0.0.1/#/collie", origin: "http://127.0.0.1", pathname: "/", search: "" },
  history: { replaceState(_, __, u) { if (u) win.location.hash = String(u).replace(/^[^#]*/, ""); }, pushState() {} },
  navigator: { userAgent: "node", language: "zh-CN", languages: ["zh-CN"] },
  localStorage: { getItem: (k) => (store.has(k) ? store.get(k) : null), setItem: (k, v) => store.set(k, String(v)), removeItem: (k) => store.delete(k) },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  Event: class { constructor(t) { this.type = t; } },
  CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
  setTimeout: (fn, ms) => { const entry = { fn, ms: Number(ms) || 0, active: true }; pendingTimers.push(entry); return entry; },
  clearTimeout: (entry) => { if (entry && typeof entry === "object") entry.active = false; },
  setInterval: () => 1, clearInterval() {},
  queueMicrotask, requestAnimationFrame: () => 1, cancelAnimationFrame() {},
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  HTMLDialogElement: class {},
  EventSource: class { close() {} addEventListener() {} },
  CSS: { escape: (s) => String(s), supports: () => true },
  fetch: (url, init = {}) => {
    const body = init.body ? JSON.parse(init.body) : null;
    apiCalls.push({ url: String(url), method: init.method || "GET", body });
    if (String(url).includes("/api/super/topics/organize")) {
      const resp = typeof nextOrganizeResp === "function" ? nextOrganizeResp(body) : nextOrganizeResp;
      if (resp && typeof resp.then === "function") return resp;
      const status = resp?.status || 200;
      const payload = resp?.body ?? resp ?? { from: body?.from || "", to: body?.to || "", root_id: body?.thread_root || "" };
      return Promise.resolve({ ok: status >= 200 && status < 300, status, statusText: "OK", headers: { get: () => "" }, text: async () => JSON.stringify(payload) });
    }
    return new Promise(() => {});
  },
  Date, URL, URLSearchParams, Map, Set, WeakMap, WeakSet, Promise, Error, RegExp, JSON, Math, Number, String, Boolean, Array, Object, Symbol, Intl, console,
  innerWidth: 1280, innerHeight: 800, devicePixelRatio: 1, performance: { now: () => 0 },
};
win.window = win; win.self = win; win.globalThis = win;

const ctx = vm.createContext(win);
vm.runInContext(i18nSrc, ctx);
win.CollieI18n.setLang("zh", { persist: false, notify: false });
vm.runInContext(cacheSrc, ctx);

const injected = appSrc.replace(
  /\n\}\)\(\);\s*$/,
  "\n  globalThis.__UX = {\n" +
  "    setSup(next) {\n" +
  "      sup = { chat_revision: 1, entries: [], pending: [], pinned: [], pinned_topics: [], workers: [], topics: [], threads: [], msg_states: {}, router: {}, ...next };\n" +
  "      serverHasPinnedTopics = true; liveSuperSynced = true; hydratedFromCache = false; view = \"collie\";\n" +
  "      _topicInfoCache = _topicRenderKeyCache = null; _tsbUiSig = \"\";\n" +
  "      syncTopicStageUI();\n" +
  "    },\n" +
  "    enter: (root, topic) => enterTopicFilter(root, \"\", root, { immediate: true, _loaded: true, defaultBottom: true, fallbackTopic: topic || \"\" }),\n" +
  "    exit: () => exitTopicFilter(),\n" +
  "    sync: () => syncTopicStageUI(),\n" +
  "    reconcile: (nextSnap) => reconcileChatDeletion(nextSnap),\n" +
  "    startStage: (opts) => startStageTitleRename(opts),\n" +
  "    cancelStage: (opts) => cancelStageTitleRename(opts),\n" +
  "    submitStage: (ctx, raw, opts) => submitTopicRename(\"stage\", ctx, raw, opts),\n" +
  "    state: () => ({ activeRoot: activeThreadRoot, hash: location.hash, renaming: tsbRenameState, busy: topicRenameBusy, mergePending: !!topicMergePending, ctxOpen: isTcCtxOpen(), drag: !!_tcDrag }),\n" +
  "  };\n})();\n"
);
vm.runInContext(injected, ctx);
const U = win.__UX;
const pinBtns = () => tcTrack.children.filter((c) => c.classList?.contains?.("tc-pin-item"));
const visiblePins = () => pinBtns().filter((c) => !c.hidden).map((c) => c.querySelector(".tc-pin-txt")?.textContent || "");
const flushZeroTimers = async () => {
  const batch = pendingTimers.splice(0, pendingTimers.length);
  for (const t of batch) if (t.active && t.ms === 0) t.fn();
  await new Promise((r) => setImmediate(r));
};

const baseEntries = [
  { id: "e1", role: "user", thread: "chat:main", text: "无标题消息草稿", at: "2026-12-26T01:00:00Z" },
  { id: "e10", role: "user", thread: "chat:main", topic: "设计评审", text: "核对设计稿", at: "2026-12-26T02:00:00Z" },
  { id: "e20", role: "user", thread: "chat:main", topic: "API Notes", text: "Latency profile", at: "2026-12-26T03:00:00Z" },
  { id: "e30", role: "user", thread: "chat:main", topic: "周末书单", text: "三本书单", at: "2026-12-26T04:00:00Z" },
];
const baseTopics = [
  { root_id: "e1", latest_id: "e1", latest_role: "user", latest_at: "2026-12-26T01:00:00Z", topic: "", title: "无标题消息草稿", total_count: 1, entry_ids: ["e1"] },
  { root_id: "e10", latest_id: "e10", latest_role: "user", latest_at: "2026-12-26T02:00:00Z", topic: "设计评审", title: "设计评审", total_count: 1, entry_ids: ["e10"], pinned: true },
  { root_id: "e20", latest_id: "e20", latest_role: "user", latest_at: "2026-12-26T03:00:00Z", topic: "API Notes", title: "API Notes", total_count: 1, entry_ids: ["e20"], pinned: true },
  { root_id: "e30", latest_id: "e30", latest_role: "user", latest_at: "2026-12-26T04:00:00Z", topic: "周末书单", title: "周末书单", total_count: 1, entry_ids: ["e30"], pinned: true },
];

(async () => {
  U.setSup({ entries: baseEntries, topics: baseTopics, pinned_topics: ["设计评审", "API Notes", "周末书单"] });

  // ── 1. On Main, right-click INACTIVE pinned pill "API Notes" -> edits in-place WITHOUT switching away from Main ──
  const apiBtn = pinBtns().find((b) => b.dataset.tcTopic === "API Notes");
  assert.ok(apiBtn, "inactive pill must exist");
  apiBtn.dispatchEvent({ type: "contextmenu", clientX: 640, clientY: 30 });
  assert.equal(U.state().ctxOpen, true);
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(U.state().activeRoot, null, "renaming inactive pill on Main must NOT switch activeThreadRoot");
  assert.equal(U.state().hash, "#/collie", "renaming inactive pill on Main must NOT mutate hash");
  assert.equal(tcTrack.hidden, false, "#tc-track must stay visible during in-place rename");
  assert.equal(tsbRenameForm.hidden, false, "#tsb-rename-form must be visible");
  assert.equal(tsbRenameForm.parentNode, tcTrack, "#tsb-rename-form must mount directly inside #tc-track");
  assert.equal(tsbRenameForm.nextSibling, apiBtn, "#tsb-rename-form must occupy the exact slot before the hidden target pill");
  assert.equal(apiBtn.hidden, true, "target pill button must hide while its in-place rename form is shown");
  assert.deepEqual(visiblePins(), ["设计评审", "周末书单"], "sibling pinned pills must remain visible beside the inline editor");
  assert.equal(tcMainBtn.classList.contains("is-selected"), true, "Main pill must stay selected");
  assert.equal(doc.activeElement, tsbTitleInput);

  // ── 2. SSE live refreshes while editing inactive pill on Main (status change + sibling add/remove/reorder) -> ZERO DOM moves, ZERO blur, ZERO value loss ──
  tsbTitleInput.value = "正在编辑一半的标题";
  renameFormDomMoves = 0;
  U.setSup({
    chat_revision: 2,
    entries: [...baseEntries, { id: "e40", role: "user", thread: "chat:main", topic: "新置顶话题", text: "hello", at: "2026-12-26T05:00:00Z" }],
    topics: [
      ...baseTopics.map((t) => t.topic === "API Notes" ? { ...t, active_workers: ["wk-api"] } : t),
      { root_id: "e40", latest_id: "e40", latest_role: "user", latest_at: "2026-12-26T05:00:00Z", topic: "新置顶话题", title: "新置顶话题", total_count: 1, entry_ids: ["e40"], pinned: true },
    ],
    workers: [{ name: "wk-api", thread: "chat:main", topic: "API Notes", origin_entry: "e20", state: "running" }],
    pinned_topics: ["新置顶话题", "API Notes", "设计评审"],
  });
  assert.equal(renameFormDomMoves, 0, "SSE reorder/add/remove around live rename form must NEVER detach or re-insert #tsb-rename-form");
  assert.equal(tsbRenameForm.hidden, false, "SSE update on Main must NOT close or hide inactive-pill rename form");
  assert.equal(tsbTitleInput.value, "正在编辑一半的标题", "SSE update must NOT overwrite in-progress text");
  assert.equal(doc.activeElement, tsbTitleInput, "SSE update must preserve focus on #tsb-title-input");
  assert.equal(tsbRenameForm.dataset.tsbStatus, "running", "SSE worker status update must sync dot status live on the editing capsule");

  // ── 3. Mouse mousedown on capsule padding/dot, click/contextmenu/pointerdown inside input ──
  const mdDot = tsbDot.dispatchEvent({ type: "mousedown", button: 0 });
  assert.equal(mdDot.defaultPrevented, true, "mousedown on capsule padding/dot must preventDefault to avoid accidental input blur");
  assert.equal(doc.activeElement, tsbTitleInput);
  const mdInput = tsbTitleInput.dispatchEvent({ type: "mousedown", button: 0 });
  assert.equal(mdInput.defaultPrevented, false, "mousedown on #tsb-title-input itself must NOT preventDefault (preserves caret/selection)");
  tsbTitleInput.dispatchEvent({ type: "pointerdown", button: 0, pointerType: "mouse", pointerId: 7, clientX: 500, clientY: 28 });
  assert.equal(U.state().drag, false, "pointerdown inside rename input must NEVER start drag-to-reorder");
  tsbTitleInput.dispatchEvent({ type: "contextmenu", clientX: 500, clientY: 28 });
  assert.equal(U.state().ctxOpen, false, "right-clicking inside rename input must NOT open topic context menu");

  // ── 4. Keyboard editing keys + Chrome IME + Safari post-composition Enter + IME Escape isolation ──
  for (const key of ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End", " ", "Backspace", "ContextMenu"]) {
    const ev = tsbTitleInput.dispatchEvent({ type: "keydown", key });
    assert.equal(ev.propagationStopped, true, "key " + key + " must stopPropagation so parent topbar never hijacks it");
    assert.equal(ev.defaultPrevented, false, "key " + key + " must NOT preventDefault inside input");
    assert.equal(U.state().ctxOpen, false, "key " + key + " inside input must NOT open context menu");
  }
  apiCalls.length = 0;
  // Chrome IME active composing Enter & Escape
  tsbTitleInput.dispatchEvent({ type: "compositionstart" });
  const imeEnter = tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", isComposing: true, keyCode: 229 });
  assert.equal(imeEnter.propagationStopped, true);
  assert.equal(apiCalls.length, 0, "IME composing Enter must NOT submit");
  const imeEsc = tsbTitleInput.dispatchEvent({ type: "keydown", key: "Escape", isComposing: false });
  assert.equal(imeEsc.propagationStopped, true, "Escape during active composition must stopPropagation so document Esc does not cancel rename");
  assert.ok(U.state().renaming, "Escape during active IME composition must keep rename session open");
  // Safari WebKit bug 165004: compositionend immediately followed (<80ms) by Enter with isComposing:false, keyCode:13
  tsbTitleInput.dispatchEvent({ type: "compositionend", timeStamp: 1000 });
  const safariEnter = tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", isComposing: false, keyCode: 13, timeStamp: 1005 });
  assert.equal(safariEnter.defaultPrevented, true, "Safari post-composition Enter must be suppressed");
  assert.equal(apiCalls.length, 0, "Safari post-composition Enter must NOT submit");
  assert.ok(U.state().renaming, "rename must remain open after suppressed Safari post-composition Enter");

  // ── 5. Esc cancels cleanly & restores focus to the exact inactive pill that was being edited ──
  const escDone = tsbTitleInput.dispatchEvent({ type: "keydown", key: "Escape", timeStamp: 1500 });
  assert.equal(escDone.defaultPrevented, true);
  assert.equal(U.state().renaming, null);
  assert.equal(tsbRenameForm.hidden, true);
  assert.equal(tsbRenameForm.parentNode, topicCrumb, "rename form must park back under #topic-crumb on exit");
  assert.equal(apiBtn.hidden, false, "target pill must unhide on cancel");
  assert.equal(doc.activeElement, apiBtn, "Esc must return focus to the exact inactive pill that was edited");
  assert.equal(apiCalls.length, 0);

  // ── 6. Active topic A open, right-click INACTIVE topic B -> Enter commits once, keeps A active, restores focus to B ──
  U.setSup({ entries: baseEntries, topics: baseTopics, pinned_topics: ["设计评审", "API Notes", "周末书单"] });
  U.enter("e10", "设计评审");
  assert.equal(U.state().activeRoot, "e10");
  const bookBtn = pinBtns().find((b) => b.dataset.tcTopic === "周末书单");
  bookBtn.dispatchEvent({ type: "contextmenu", clientX: 760, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(U.state().activeRoot, "e10", "renaming inactive pill while viewing Topic A must keep Topic A active");
  assert.equal(tsbRenameForm.nextSibling, bookBtn, "rename form must mount at Topic B slot, not Topic A");
  tsbTitleInput.value = "技术书单";
  apiCalls.length = 0;
  nextOrganizeResp = { status: 200, body: { from: "周末书单", to: "技术书单", root_id: "e30" } };
  tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", timeStamp: 2000 });
  // Repeat Enter + trailing blur + submit must NOT double-submit
  tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", repeat: true, timeStamp: 2010 });
  tsbTitleInput.dispatchEvent({ type: "blur" });
  await flushZeroTimers();
  await new Promise((r) => setImmediate(r));
  const orgCalls = apiCalls.filter((c) => c.url.includes("/api/super/topics/organize"));
  assert.equal(orgCalls.length, 1, "Enter + trailing blur must issue exactly ONE organize POST (zero double-submit)");
  assert.deepEqual(orgCalls[0].body, { from: "周末书单", to: "技术书单", reject_merge: true });
  assert.equal(U.state().activeRoot, "e10", "Topic A must remain active after committing inactive Topic B rename");
  const renamedBookBtn = pinBtns().find((b) => b.dataset.tcTopic === "技术书单");
  assert.ok(renamedBookBtn && !renamedBookBtn.hidden, "renamed inactive pill must show updated title in place");
  assert.equal(doc.activeElement, renamedBookBtn, "Enter commit must restore focus to the renamed pill");

  // ── 7. Cold inactive pinned topic (empty rootId, only topic name) edits in place with zero /topics/view fetch ──
  U.setSup({
    entries: baseEntries,
    topics: [...baseTopics, { root_id: "", latest_id: "", topic: "历史冷话题", title: "历史冷话题", total_count: 5, pinned: true }],
    pinned_topics: ["设计评审", "历史冷话题"],
  });
  U.exit();
  const coldBtn = pinBtns().find((b) => b.dataset.tcTopic === "历史冷话题");
  assert.ok(coldBtn && !coldBtn.dataset.tcRoot, "cold pinned topic must exist without rootId");
  apiCalls.length = 0;
  coldBtn.dispatchEvent({ type: "contextmenu", clientX: 620, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(U.state().activeRoot, null, "renaming cold pin must stay on Main without switching");
  assert.equal(tsbRenameForm.nextSibling, coldBtn, "cold pin rename must mount in place at cold pin slot");
  assert.equal(apiCalls.filter((c) => c.url.includes("/api/super/topics/view")).length, 0, "cold pin rename must NOT trigger /topics/view fetch");
  tsbTitleInput.value = "归档冷话题";
  nextOrganizeResp = { status: 200, body: { from: "历史冷话题", to: "归档冷话题", root_id: "" } };
  tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", timeStamp: 3000 });
  await flushZeroTimers();
  await new Promise((r) => setImmediate(r));
  assert.equal(apiCalls.filter((c) => c.url.includes("/api/super/topics/organize")).length, 1);

  // ── 8. Untitled active topic naming mounts in-place at .is-temp slot & validation sets/clears aria-invalid ──
  U.setSup({ entries: baseEntries, topics: baseTopics, pinned_topics: ["设计评审", "API Notes"] });
  U.enter("e1", "");
  const untBtn = pinBtns().find((b) => b.dataset.tcRoot === "e1");
  assert.ok(untBtn && untBtn.classList.contains("is-temp"));
  untBtn.dispatchEvent({ type: "contextmenu", clientX: 720, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(tsbRenameForm.nextSibling, untBtn, "untitled active topic naming must mount in-place at .is-temp slot");
  assert.equal(tsbTitleInput.value, "", "untitled naming input must start empty");
  tsbTitleInput.value = "x".repeat(41);
  tsbTitleInput.dispatchEvent({ type: "input" });
  assert.equal(tsbTitleInput.getAttribute("aria-invalid"), "true", "invalid value must set aria-invalid=true");
  assert.equal(tsbRenameForm.classList.contains("is-invalid"), true);
  tsbTitleInput.value = "新命名话题";
  tsbTitleInput.dispatchEvent({ type: "input" });
  assert.equal(tsbTitleInput.getAttribute("aria-invalid"), null, "valid value must clear aria-invalid");
  assert.equal(tsbRenameForm.classList.contains("is-invalid"), false);
  apiCalls.length = 0;
  nextOrganizeResp = { status: 200, body: { from: "", to: "新命名话题", root_id: "e1" } };
  tsbTitleInput.dispatchEvent({ type: "keydown", key: "Enter", timeStamp: 4000 });
  await flushZeroTimers();
  await new Promise((r) => setImmediate(r));
  const nameCall = apiCalls.find((c) => c.url.includes("/api/super/topics/organize"));
  assert.ok(nameCall && nameCall.body.thread_root === "e1" && nameCall.body.to === "新命名话题");

  // ── 9. P1: Target pill removed by SSE during edit NEVER traps #tsb-rename-form inside hidden #tc-track ──
  // 9a) Target pill unpinned or bumped out by 5th pin while topic still exists -> form stays visible & stationary inside visible #tc-track
  U.exit();
  U.setSup({
    chat_revision: 10,
    entries: baseEntries,
    topics: baseTopics,
    pinned_topics: ["设计评审", "API Notes", "周末书单"],
  });
  const apiBtn9 = pinBtns().find((b) => b.dataset.tcTopic === "API Notes");
  apiBtn9.dispatchEvent({ type: "contextmenu", clientX: 640, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(tsbRenameForm.parentNode, tcTrack);
  tsbTitleInput.value = "API Notes Draft";
  renameFormDomMoves = 0;
  // Remote SSE unpins "API Notes" (topic still exists & open in sup.topics)
  U.setSup({
    chat_revision: 10,
    entries: baseEntries,
    topics: baseTopics.map((t) => t.topic === "API Notes" ? { ...t, pinned: false } : t),
    pinned_topics: ["设计评审", "周末书单"],
  });
  assert.equal(renameFormDomMoves, 0, "unpinning target while editing must NOT detach #tsb-rename-form");
  assert.equal(tcTrack.hidden, false, "#tc-track must stay visible when form remains mounted inside it");
  assert.equal(tsbRenameForm.hidden, false, "rename form must stay visible when target topic still exists");
  assert.equal(tsbTitleInput.value, "API Notes Draft");
  assert.equal(doc.activeElement, tsbTitleInput);

  // 9b) Target topic closed / remotely renamed away via SSE -> cleanly cancels & parks form, restoring non-blank topbar!
  U.setSup({
    chat_revision: 10,
    entries: baseEntries.filter((e) => e.topic !== "API Notes"),
    topics: baseTopics.map((t) => t.topic === "API Notes" ? { ...t, closed: true, pinned: false } : t),
    pinned_topics: ["设计评审", "周末书单"],
  });
  assert.equal(U.state().renaming, null, "remotely closed target disappearing from strip must cancel stale edit");
  assert.equal(tsbRenameForm.hidden, true, "canceled rename form must hide");
  assert.equal(tsbRenameForm.parentNode, topicCrumb, "canceled rename form must park back under #topic-crumb");
  assert.equal(tcTrack.hidden, false, "#tc-track must stay visible (zero blank topbar freeze)");
  assert.deepEqual(visiblePins(), ["设计评审", "周末书单"]);

  // 9c) Cold-topic rename SSE arriving before HTTP 200 -> cleanly cancels instead of trapping form in hidden #tc-track
  U.setSup({
    chat_revision: 11,
    entries: baseEntries,
    topics: [...baseTopics, { root_id: "", latest_id: "", topic: "冷门待改", title: "冷门待改", total_count: 2, pinned: true }],
    pinned_topics: ["设计评审", "冷门待改"],
  });
  const coldBtn9 = pinBtns().find((b) => b.dataset.tcTopic === "冷门待改");
  coldBtn9.dispatchEvent({ type: "contextmenu", clientX: 640, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(tsbRenameForm.parentNode, tcTrack);
  // Cold topic renamed remotely / SSE arrives ahead of HTTP 200 (chat_revision bumps without deletes)
  const coldRenamedSnap = {
    chat_revision: 12,
    entries: baseEntries,
    topics: [...baseTopics, { root_id: "", latest_id: "", topic: "冷门已改", title: "冷门已改", total_count: 2, pinned: true }],
    pinned_topics: ["设计评审", "冷门已改"],
  };
  U.reconcile(coldRenamedSnap);
  U.setSup(coldRenamedSnap);
  assert.equal(U.state().renaming, null, "cold topic renamed away in SSE must cancel stale edit cleanly");
  assert.equal(tsbRenameForm.parentNode, topicCrumb);
  assert.equal(tcTrack.hidden, false, "topbar must remain visible after cold topic SSE revision");
  assert.deepEqual(visiblePins(), ["设计评审", "冷门已改"]);

  // 9d) reconcileChatDeletion: non-contiguous delete (!contiguous) AND cold topic (rootId="") deletion must both cancel rename cleanly
  U.setSup({
    chat_revision: 20,
    entries: baseEntries,
    topics: baseTopics,
    pinned_topics: ["设计评审", "API Notes"],
  });
  pinBtns().find((b) => b.dataset.tcTopic === "API Notes").dispatchEvent({ type: "contextmenu", clientX: 640, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.ok(U.state().renaming);
  // Non-contiguous revision jump (+3) with deleted_entries
  U.reconcile({
    chat_revision: 23,
    deleted_entries: ["e999"],
    entries: baseEntries,
    topics: baseTopics,
    pinned_topics: ["设计评审", "API Notes"],
  });
  assert.equal(U.state().renaming, null, "non-contiguous delete SSE must cancel active stage rename cleanly");
  assert.equal(tsbRenameForm.parentNode, topicCrumb);
  assert.equal(tcTrack.hidden, false);

  // Cold topic (rootId="") deleted in contiguous delete SSE
  U.setSup({
    chat_revision: 30,
    entries: baseEntries,
    topics: [...baseTopics, { root_id: "", latest_id: "", topic: "冷删除话题", title: "冷删除话题", total_count: 1, pinned: true }],
    pinned_topics: ["设计评审", "冷删除话题"],
  });
  pinBtns().find((b) => b.dataset.tcTopic === "冷删除话题").dispatchEvent({ type: "contextmenu", clientX: 640, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(U.state().renaming?.rootId, "");
  U.reconcile({
    chat_revision: 31,
    deleted_entries: ["e500"],
    entries: baseEntries,
    topics: baseTopics,
    pinned_topics: ["设计评审"],
  });
  assert.equal(U.state().renaming, null, "cold topic disappearing on delete SSE must cancel stage rename");
  assert.equal(tsbRenameForm.parentNode, topicCrumb);
  assert.equal(tcTrack.hidden, false);

  // ── 10. P2: Concurrent A/B rename race guard (topicRenameBusy + session generation token) ──
  U.setSup({
    chat_revision: 40,
    entries: baseEntries,
    topics: baseTopics,
    pinned_topics: ["设计评审", "API Notes", "周末书单"],
  });
  const btnA = pinBtns().find((b) => b.dataset.tcTopic === "设计评审");
  const btnB = pinBtns().find((b) => b.dataset.tcTopic === "API Notes");
  btnA.dispatchEvent({ type: "contextmenu", clientX: 540, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  tsbTitleInput.value = "设计评审-并发";
  let resolveA = null;
  nextOrganizeResp = () => new Promise((r) => { resolveA = r; });
  // Simulate blur auto-save starting POST for Pill A while user right-clicks Pill B
  doc.activeElement = doc.body;
  tsbTitleInput.dispatchEvent({ type: "blur" });
  await flushZeroTimers();
  assert.equal(U.state().busy, true, "Pill A blur-submit must mark topicRenameBusy=true while in-flight");
  // Right-click Pill B while A is in-flight: rename menu item must be disabled & clicking it must NOT hijack session
  btnB.dispatchEvent({ type: "contextmenu", clientX: 660, clientY: 30 });
  assert.equal(tcCtxRename.disabled, true, "#tc-ctx-rename must disable while another rename POST is in-flight");
  tcCtxRename.dispatchEvent({ type: "click" });
  assert.equal(U.state().renaming?.fromTopic, "设计评审", "startStageTitleRename must be blocked by topicRenameBusy while A is in-flight");
  // Resolve A's HTTP 200 -> cleanly closes A and unlocks busy
  resolveA({
    ok: true, status: 200, statusText: "OK", headers: { get: () => "" },
    text: async () => JSON.stringify({ from: "设计评审", to: "设计评审-并发", root_id: "e10" }),
  });
  await new Promise((r) => setImmediate(r));
  await new Promise((r) => setImmediate(r));
  assert.equal(U.state().busy, false, "topicRenameBusy must clear after Pill A settles");
  assert.equal(U.state().renaming, null);

  // Layer-2 session generation token: even if A is canceled mid-flight and returns 409 merge_conflict or error, it must NEVER pollute a subsequent/canceled state
  const btnA2 = pinBtns().find((b) => b.dataset.tcTopic === "设计评审-并发");
  btnA2.dispatchEvent({ type: "contextmenu", clientX: 540, clientY: 30 });
  tcCtxRename.dispatchEvent({ type: "click" });
  tsbTitleInput.value = "API Notes";
  let resolveConflict = null;
  nextOrganizeResp = () => new Promise((r) => { resolveConflict = r; });
  const pConflict = U.submitStage(U.state().renaming, "API Notes");
  // Cancel A while its 409 POST is still in-flight
  U.cancelStage();
  assert.equal(U.state().renaming, null);
  resolveConflict({
    ok: false, status: 409, statusText: "Conflict", headers: { get: () => "" },
    text: async () => JSON.stringify({ error: "exists", code: "merge_conflict", merge_target: "API Notes" }),
  });
  await pConflict;
  assert.equal(U.state().mergePending, false, "stale 409 response after session gen changed must NOT mount orphan merge bar");
  assert.equal(tsbRenameErr.hidden, true, "stale error response must NOT stain #tsb-rename-err");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`
	out, err := runNodeScript(t, ".", script, appJSPath)
	if err != nil {
		t.Fatalf("topbar inline rename UX test failed: %v\n%s", err, string(out))
	}
}
