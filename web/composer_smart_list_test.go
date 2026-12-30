package web

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestComposerSmartListEditing(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..")
	script := `
const vm = require("vm");
const assert = require("node:assert/strict");
const path = require("path");
const { readWebAppJS, readWebAppCSS } = require(path.resolve("scripts/web-bundle.cjs"));
const appSrc = readWebAppJS(process.cwd());
const appCss = readWebAppCSS(process.cwd());

function makeClassList() {
  const set = new Set();
  return {
    add: (...cs) => cs.forEach((c) => c && set.add(c)),
    remove: (...cs) => cs.forEach((c) => set.delete(c)),
    toggle: (c, f) => {
      const on = f === undefined ? !set.has(c) : !!f;
      if (on) set.add(c);
      else set.delete(c);
      return on;
    },
    contains: (c) => set.has(c),
    toString: () => [...set].join(" "),
  };
}

let activeEl = null;
const byId = new Map();
const slashNodes = [];

function makeEl(id = "", tagName = "DIV") {
  const listeners = new Map();
  const attrs = new Map();
  const styles = new Map();
  const el = {
    id,
    tagName,
    value: "",
    selectionStart: 0,
    selectionEnd: 0,
    textContent: "",
    innerHTML: "",
    hidden: false,
    disabled: false,
    checked: false,
    open: false,
    className: "",
    title: "",
    _files: [],
    style: {
      setProperty(k, v) { styles.set(k, String(v)); },
      removeProperty(k) { styles.delete(k); },
      getPropertyValue(k) { return styles.get(k) || ""; },
    },
    dataset: {},
    classList: makeClassList(),
    children: [],
    _qs: {},
    _qsa: {},
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      const arr = listeners.get(type);
      if (!arr) return;
      const idx = arr.indexOf(fn);
      if (idx >= 0) arr.splice(idx, 1);
    },
    dispatch(type, extra = {}) {
      const ev = Object.assign({
        type,
        target: el,
        currentTarget: el,
        defaultPrevented: false,
        preventDefault() { this.defaultPrevented = true; },
        stopPropagation() {},
      }, extra);
      const arr = listeners.get(type) || [];
      for (const fn of [...arr]) fn(ev);
      return ev;
    },
    dispatchEvent(ev) {
      return !el.dispatch(ev.type, ev).defaultPrevented;
    },
    requestSubmit() {
      el.dispatch("submit");
    },
    setSelectionRange(start, end) {
      el.selectionStart = start;
      el.selectionEnd = end;
    },
    setRangeText(rep, start, end) {
      const v = String(el.value || "");
      el.value = v.slice(0, start) + String(rep) + v.slice(end);
      el.selectionStart = start + String(rep).length;
      el.selectionEnd = el.selectionStart;
    },
    querySelector(sel) {
      if (el._qs[sel]) return el._qs[sel];
      if (sel.startsWith("#")) return byId.get(sel.slice(1)) || makeEl(sel.slice(1), "DIV");
      return makeEl("", "DIV");
    },
    querySelectorAll(sel) {
      return el._qsa[sel] || [];
    },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.get(k) ?? ""; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; },
    contains() { return false; },
    append(...nodes) {
      for (const n of nodes) {
        if (n && typeof n === "object") { n.parentElement = el; el.children.push(n); }
      }
    },
    appendChild(node) {
      if (node && typeof node === "object") { node.parentElement = el; el.children.push(node); }
      return node;
    },
    replaceChildren() {},
    remove() {},
    after() {},
    focus() { activeEl = el; },
    blur() { if (activeEl === el) activeEl = null; },
    getBoundingClientRect() { return { top: 0, bottom: 80, left: 0, right: 400, width: 400, height: 80 }; },
  };
  if (id) byId.set(id, el);
  return el;
}

const storageMap = new Map();
const execLog = [];
let allowExecCommand = true;

const doc = {
  get activeElement() { return activeEl; },
  set activeElement(v) { activeEl = v; },
  hidden: false,
  visibilityState: "visible",
  documentElement: makeEl("html", "HTML"),
  body: makeEl("body", "BODY"),
  head: makeEl("head", "HEAD"),
  getElementById: (id) => byId.get(id) || makeEl(id, "DIV"),
  querySelector: (sel) => {
    if (sel.startsWith("#")) {
      const id = sel.slice(1);
      return byId.get(id) || makeEl(id, "DIV");
    }
    return null;
  },
  querySelectorAll: (sel) => {
    if (sel.includes("slash")) return slashNodes.filter((n) => !n.hidden);
    return [];
  },
  createElement: (tag) => makeEl("", String(tag || "DIV").toUpperCase()),
  createDocumentFragment: () => ({ append() {}, children: [] }),
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() { return true; },
  execCommand(cmd, showUI, arg) {
    execLog.push({ cmd, arg });
    if (!allowExecCommand || cmd !== "insertText" || !activeEl) return false;
    const s = activeEl.selectionStart;
    const e = activeEl.selectionEnd;
    const v = String(activeEl.value || "");
    activeEl.value = v.slice(0, s) + String(arg) + v.slice(e);
    activeEl.selectionStart = s + String(arg).length;
    activeEl.selectionEnd = activeEl.selectionStart;
    activeEl.dispatch("input");
    return true;
  },
};

const win = {
  document: doc,
  location: { href: "http://localhost/", origin: "http://localhost", pathname: "/", search: "", hash: "" },
  history: { replaceState() {}, pushState() {} },
  navigator: { userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)", platform: "MacIntel", clipboard: { writeText: async () => {} } },
  localStorage: {
    getItem: (k) => (storageMap.has(k) ? storageMap.get(k) : null),
    setItem: (k, v) => storageMap.set(k, String(v)),
    removeItem: (k) => storageMap.delete(k),
  },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  requestAnimationFrame: (fn) => { fn(0); return 1; },
  cancelAnimationFrame() {},
  setTimeout: () => 1,
  clearTimeout() {},
  setInterval: () => 1,
  clearInterval() {},
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() { return true; },
  getComputedStyle: () => ({ getPropertyValue: () => "" }),
  innerWidth: 1280,
  innerHeight: 800,
  devicePixelRatio: 2,
  URL: { createObjectURL: () => "blob:mock", revokeObjectURL() {} },
  Event: class Event { constructor(t, o = {}) { this.type = t; this.cancelable = !!o.cancelable; } },
  CustomEvent: class CustomEvent { constructor(t, o = {}) { this.type = t; this.detail = o.detail; } },
  EventSource: class EventSource { close() {} addEventListener() {} },
  ResizeObserver: class ResizeObserver { observe() {} disconnect() {} },
  IntersectionObserver: class IntersectionObserver { observe() {} disconnect() {} },
  MutationObserver: class MutationObserver { observe() {} disconnect() {} },
  fetch: async () => ({ ok: true, status: 200, headers: new Map(), json: async () => ({}), text: async () => "{}" }),
  queueMicrotask: (fn) => Promise.resolve().then(fn),
  console,
  CSS: { escape: (s) => String(s) },
  performance: { now: () => Date.now() },
};
win.window = win;
win.self = win;
win.globalThis = win;

const superForm = makeEl("super-composer", "FORM");
const superInput = makeEl("super-input", "TEXTAREA");
const superSend = makeEl("super-send", "BUTTON");
superForm._qs[".send"] = superSend;
makeEl("cite-suggest", "DIV").hidden = true;

const marker = "})();\n";
const idx = appSrc.lastIndexOf(marker);
assert.ok(idx > 0, "found IIFE footer");
const instrumented = appSrc.slice(0, idx)
  + "\nwindow.__SMART_LIST_TEST__ = { bindComposer, prefs, store, md, citeSuggestState, notifyComposerMenuState, handleComposerSmartListKeydown, parseMdListLine };\n"
  + appSrc.slice(idx);

vm.createContext(win);
vm.runInContext(instrumented, win, { filename: "app.js" });

const T = win.__SMART_LIST_TEST__;
assert.ok(T && typeof T.bindComposer === "function" && typeof T.md === "function", "exported test hooks");

function createTestComposer(idPrefix) {
  const form = makeEl(idPrefix + "-form", "FORM");
  const input = makeEl(idPrefix + "-input", "TEXTAREA");
  form.append(input);
  const btn = makeEl(idPrefix + "-send", "BUTTON");
  form._qs[".send"] = btn;
  const sent = [];
  let syncCalls = 0;
  let draftVal = "";
  T.bindComposer(form, input, async (text) => {
    sent.push(text);
  }, null, {
    onDraftChange(v) { draftVal = v; syncCalls++; },
  });
  return {
    form,
    input,
    btn,
    sent,
    getSyncCalls: () => syncCalls,
    getDraft: () => draftVal,
    set(text, caretStart = text.length, caretEnd = caretStart) {
      input.focus();
      input.value = text;
      input.setSelectionRange(caretStart, caretEnd);
    },
    key(key, opts = {}) {
      input.focus();
      return input.dispatch("keydown", Object.assign({
        key,
        shiftKey: false,
        metaKey: false,
        ctrlKey: false,
        altKey: false,
        isComposing: false,
        keyCode: 0,
        repeat: false,
      }, opts));
    },
  };
}

// 1. Enter-send mode: Shift+Enter continues list, plain Enter still submits!
T.store.set("sendKey", "enter");
const c1 = createTestComposer("c1");
c1.set("- item 1");
const ev1 = c1.key("Enter", { shiftKey: true });
assert.equal(ev1.defaultPrevented, true, "Shift+Enter prevented in enter-send mode");
assert.equal(c1.input.value, "- item 1\n- ");
assert.equal(c1.input.selectionStart, "- item 1\n- ".length);
assert.equal(c1.sent.length, 0);

// Empty list item + Shift+Enter clears prefix to exit list
const ev1Exit = c1.key("Enter", { shiftKey: true });
assert.equal(ev1Exit.defaultPrevented, true);
assert.equal(c1.input.value, "- item 1\n");
assert.equal(c1.input.selectionStart, "- item 1\n".length);

// Plain Enter in enter-send mode still submits!
c1.set("- send me");
const ev1Send = c1.key("Enter", { shiftKey: false });
assert.equal(ev1Send.defaultPrevented, true);
assert.equal(c1.sent.length, 1);
assert.equal(c1.sent[0], "- send me");

// 2. Mod-send mode (Cmd/Ctrl+Enter sends): plain Enter continues list!
T.store.set("sendKey", "mod");
const c2 = createTestComposer("c2");
c2.set("1. first");
c2.key("Enter");
assert.equal(c2.input.value, "1. first\n2. ");
assert.equal(c2.input.selectionStart, "1. first\n2. ".length);

// Splitting an ordered list in the middle renumbers subsequent siblings
c2.set("1. one\n2. two\n3. three", "1. one".length);
c2.key("Enter");
assert.equal(c2.input.value, "1. one\n2. \n3. two\n4. three");
assert.equal(c2.input.selectionStart, "1. one\n2. ".length);

// Task list continuation resets [x] -> [ ]
c2.set("- [x] done");
c2.key("Enter");
assert.equal(c2.input.value, "- [x] done\n- [ ] ");

// 3. Tab / Shift+Tab: no-op focus trap guard (MUST NOT preventDefault on no-op!)
c2.set("- top");
const noOpTabFirst = c2.key("Tab");
assert.equal(noOpTabFirst.defaultPrevented, false, "no-op Tab on first line must NOT preventDefault (no focus trap)");
assert.equal(c2.input.value, "- top");

const noOpShiftTabTop = c2.key("Tab", { shiftKey: true });
assert.equal(noOpShiftTabTop.defaultPrevented, false, "no-op Shift+Tab at indent 0 must NOT preventDefault (no focus trap)");
assert.equal(c2.input.value, "- top");

c2.set("- a\n    - b", "- a\n    - b".length);
const noOpDeepTab = c2.key("Tab");
assert.equal(noOpDeepTab.defaultPrevented, false, "no-op Tab exceeding maxAllowedIndent must NOT preventDefault");
assert.equal(c2.input.value, "- a\n    - b");

// 4. Standard CommonMark 1. nesting + symmetric subtree cascading on BOTH Tab and Shift+Tab
c2.set("1. first\n2. second\n3. third", "1. first\n2. second".length);
const okTab = c2.key("Tab");
assert.equal(okTab.defaultPrevented, true, "valid Tab prevents default");
assert.equal(c2.input.value, "1. first\n    1. second\n2. third", "Tab indents 4 spaces with standard CommonMark 1. and renumbers old level");

// Indenting a parent with children cascades the entire subtree symmetrically
c2.set("1. root\n2. branch\n    - leaf a\n        1. subleaf\n3. tail", "1. root\n2. branch".length);
c2.key("Tab");
assert.equal(
  c2.input.value,
  "1. root\n    1. branch\n        - leaf a\n            1. subleaf\n2. tail",
  "Tab cascades children symmetrically instead of flattening them into siblings"
);

// Shift+Tab cascades subtree back out and renumbers
c2.key("Tab", { shiftKey: true });
assert.equal(
  c2.input.value,
  "1. root\n2. branch\n    - leaf a\n        1. subleaf\n3. tail",
  "Shift+Tab cascades children back out and restores numbering"
);

// 5. Mixed ul/ol renumbering on both Tab and Shift+Tab
c2.set("1. first\n- bullet\n1. third", "1. first\n- bullet".length);
c2.key("Tab");
assert.equal(
  c2.input.value,
  "1. first\n    - bullet\n2. third",
  "Tab on - bullet between ordered runs reconnects & renumbers top-level ordered list"
);

c2.set("1. first\n    - bullet\n2. second", "1. first\n    - bullet".length);
c2.key("Tab", { shiftKey: true });
assert.equal(
  c2.input.value,
  "1. first\n- bullet\n1. second",
  "Shift+Tab on indented - bullet splits top-level ordered list and resets following item to 1."
);

// Mixed ul/ol subtree outdent: lifted ul followed by lifted ol connects & renumbers trailing ol sibling
c2.set("1. top\n    1. a\n        - bullet\n        1. sub1\n    3. b", "1. top\n    1. a".length);
c2.key("Tab", { shiftKey: true });
assert.equal(
  c2.input.value,
  "1. top\n2. a\n    - bullet\n    1. sub1\n    2. b",
  "Shift+Tab with mixed ul->ol subtree renumbers trailing ol sibling continuously after lifted ol"
);

// Mixed ol->ul subtree outdent: lifted ul breaks ordered run and resets trailing ol sibling to 1.
c2.set("1. top\n    1. a\n        1. sub1\n        - bullet\n    3. b", "1. top\n    1. a".length);
c2.key("Tab", { shiftKey: true });
assert.equal(
  c2.input.value,
  "1. top\n2. a\n    1. sub1\n    - bullet\n    1. b",
  "Shift+Tab with mixed ol->ul subtree resets trailing ol sibling to 1. after lifted ul"
);

// 6. Smart Backspace at exact marker end
c2.set("- l1\n    - sub", "- l1\n    - ".length);
c2.key("Backspace");
assert.equal(c2.input.value, "- l1\n- sub", "Backspace at nested prefix end outdents 4 spaces");
c2.key("Backspace");
assert.equal(c2.input.value, "- l1\nsub", "Backspace at top-level prefix end removes marker");

// Smart Backspace removing top-level ol marker resets following ol run to 1.
c2.set("1. first\n2. second", "1. ".length);
c2.key("Backspace");
assert.equal(c2.input.value, "first\n1. second", "Backspace removing ol marker resets following ordered sibling to 1.");

// 7. IME, autocomplete, and native undo stack protection
execLog.length = 0;
c2.set("- hello");
c2.key("Enter");
assert.ok(execLog.some((x) => x.cmd === "insertText"), "uses document.execCommand('insertText') for native undo stack");

// Fallback to setRangeText when execCommand returns false
allowExecCommand = false;
c2.set("- fallback");
c2.key("Enter");
assert.equal(c2.input.value, "- fallback\n- ", "falls back cleanly when execCommand returns false");
allowExecCommand = true;

// IME composing must NOT trigger smart list
c2.set("- ime");
const imeEv = c2.key("Enter", { isComposing: true });
assert.equal(imeEv.defaultPrevented, false);
assert.equal(c2.input.value, "- ime");

// Competing slash menu open must NOT trigger smart list
T.notifyComposerMenuState(c2.input, true);
c2.set("- /cmd");
const slashEv = c2.key("Enter");
assert.equal(slashEv.defaultPrevented, false);
T.notifyComposerMenuState(c2.input, false);

// 8. P0 regression: md() must NOT misparse indented English continuation lines as <ol>
for (const sample of [
  "- item\n  etc. for config",
  "- item\n  vs. HTTP/3",
  "- item\n  ok. done",
  "- item\n  fig. 2",
  "1. parent\n    a. not a dialect ol\n        i. also not a dialect ol",
]) {
  const html = T.md(sample);
  assert.ok(!/<ol start=/.test(html), "md() must NOT misparse indented prose/alpha as <ol start=...>: " + sample + " => " + html);
}

// Standard CommonMark nested 1. ordered lists parse cleanly into nested <ol>
const nestedOlHtml = T.md("1. top\n    1. sub\n        1. deep");
assert.ok(
  nestedOlHtml.includes("<ol><li>top<ol><li>sub<ol><li>deep</li></ol></li></ol></li></ol>"),
  "md() renders standard CommonMark 4-space nested <ol>: " + nestedOlHtml
);

// 4-space and 2-space nested task lists both work cleanly
const task4Html = T.md("- [ ] top\n    - [x] sub\n        - [ ] deep");
assert.ok(
  task4Html.includes('<li class="md-task-item">') && task4Html.includes('data-depth="1"') && task4Html.includes('data-depth="2"'),
  "md() renders 4-space nested task lists: " + task4Html
);
const task2Html = T.md("- [ ] top\n  - [x] sub\n    - [ ] deep");
assert.ok(
  task2Html.includes('<li class="md-task-item">') && task2Html.includes('data-depth="1"') && task2Html.includes('data-depth="2"'),
  "md() preserves 2-space nested task lists: " + task2Html
);

// 9. Clean 3-level CSS markers, no double bullets on .mem-body/.fv-md/.rv-md, and no DOM overlay CSS
assert.ok(appCss.includes("content: counter(cm-ol, lower-alpha)"), "assistant CSS sets lower-alpha counter");
assert.ok(appCss.includes("content: counter(cm-ol, lower-roman)"), "assistant CSS sets lower-roman counter");
assert.ok(appCss.includes("list-style-type: lower-alpha;"), "native list CSS sets lower-alpha");
assert.ok(appCss.includes("list-style-type: lower-roman;"), "native list CSS sets lower-roman");
assert.ok(appCss.includes("list-style-type: disc;"), "native ul CSS sets disc");
assert.ok(appCss.includes("list-style-type: circle;"), "native ul CSS sets circle");
assert.ok(appCss.includes("list-style-type: square;"), "native ul CSS sets square");
assert.ok(
  appCss.includes(":is(.msg.user.is-md, .tl-note-text) :is(ul, ol):not([class]) ul:not([class])"),
  "native ul CSS targets .msg.user.is-md and .tl-note-text"
);
assert.ok(
  !/\.mem-body[^\{]*\{[^}]*list-style-type\s*:/.test(appCss)
    && !/\.fv-md[^\{]*\{[^}]*list-style-type\s*:/.test(appCss)
    && !/\.rv-md[^\{]*\{[^}]*list-style-type\s*:/.test(appCss),
  "native list-style-type must NOT target .mem-body/.fv-md/.rv-md (they carry .msg.assistant and draw custom ::before markers)"
);
assert.ok(!appCss.includes(".composer-ul-mirror") && !appCss.includes("textarea.has-ul-mirror"), "no composer mirror overlay CSS");

console.log("ALL_COMPOSER_SMART_LIST_TESTS_OK");
`
	out, err := runNodeScript(t, root, script)
	if err != nil {
		t.Fatalf("composer smart list test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "ALL_COMPOSER_SMART_LIST_TESTS_OK") {
		t.Fatalf("unexpected node output:\n%s", string(out))
	}
}
