package web

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComposerHashAtRefAndInlineCommentReuse(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	appCSSPath := filepath.Join(tmpDir, "app.css")
	if err := os.WriteFile(appCSSPath, AppCSS(), 0o600); err != nil {
		t.Fatalf("write app.css: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const cssSrc = fs.readFileSync(process.argv[2], "utf8");
const htmlSrc = fs.readFileSync(path.join(process.cwd(), "index.html"), "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const cacheSrc = fs.readFileSync(path.join(process.cwd(), "cache.js"), "utf8");
const demoCssSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.css"), "utf8");
const demoJsSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const demoHtmlSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "index.html"), "utf8");
const demoI18nSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "i18n.js"), "utf8");

// ─── 1. Static HTML / CSS / i18n / docs/demo parity ───
for (const [name, src] of [["web/index.html", htmlSrc], ["docs/demo/index.html", demoHtmlSrc]]) {
  assert.equal(src.includes('id="super-ref-hash"'), true, name + ": must include #super-ref-hash button");
  assert.equal(src.includes('id="super-ref-at"'), true, name + ": must include #super-ref-at button");
  const atLine = src.split("\n").find((l) => l.includes('id="super-ref-at"')) || "";
  assert.equal(atLine.includes(" hidden>"), true, name + ": #super-ref-at must start hidden by default");
  assert.equal(atLine.includes('viewBox="0 0 16 16"'), true, name + ": #super-ref-at uses crisp 16x16 SVG");
  const hashLine = src.split("\n").find((l) => l.includes('id="super-ref-hash"')) || "";
  assert.equal(hashLine.includes(" hidden>"), false, name + ": #super-ref-hash stays visible by default");
  assert.equal(hashLine.includes('viewBox="0 0 16 16"'), true, name + ": #super-ref-hash uses crisp 16x16 SVG");
}
for (const [name, src] of [["web/app.css", cssSrc], ["docs/demo/app.css", demoCssSrc]]) {
  assert.equal(src.includes(".cite-suggest.is-floating"), true, name + ": must style floating .cite-suggest");
  assert.equal(src.includes(".cite-suggest-sec"), true, name + ": must style .cite-suggest-sec headers");
  assert.equal(src.includes(".cbar > .composer-ref-btn"), true, name + ": must style .cbar > .composer-ref-btn");
  assert.equal(src.includes(".app.is-kb-open #super-composer .cbox > .cbar > .composer-ref-btn"), true, name + ": must order .composer-ref-btn in kb-open capsule");
}
assert.equal(demoJsSrc.includes("rankTopicCiteCandidates"), true, "docs/demo/app.js must include rankTopicCiteCandidates");
assert.equal(demoJsSrc.includes("extractAtPalTrigger"), true, "docs/demo/app.js must include extractAtPalTrigger");
assert.equal(demoI18nSrc === i18nSrc, true, "docs/demo/i18n.js must match web/i18n.js");
for (const k of ["collie.citeSecTopics", "collie.citeSecMessages", "collie.citeSecPals", "collie.atSuggestAria", "collie.refHashTip", "collie.refAtTip"]) {
  const hits = i18nSrc.split('"' + k + '"').length - 1;
  assert.equal(hits >= 2, true, "i18n.js must declare both zh and en for " + k);
}

function createEnv(opts = {}) {
  let fakeNow = Date.parse("2026-12-25T10:00:00.000Z");
  let timerSeq = 1;
  let rafSeq = 1;
  const timers = new Map();
  let rafQueue = [];
  const docListeners = new Map();
  const winListeners = new Map();
  const vvListeners = new Map();
  const apiCalls = [];
  let submitCount = 0;
  let inlineSubmitCount = 0;

  function escAttr(s) {
    return String(s || "").replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  }
  function decodeAttr(s) {
    return String(s || "").replace(/&quot;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");
  }
  function makeClassList(el) {
    const set = new Set();
    const sync = () => { el._className = [...set].join(" "); };
    return {
      _setFromString(s) { set.clear(); for (const c of String(s || "").trim().split(/\s+/)) if (c) set.add(c); sync(); },
      add: (...cs) => { for (const c of cs) if (c) set.add(c); sync(); },
      remove: (...cs) => { for (const c of cs) if (c) set.delete(c); sync(); },
      toggle: (c, f) => { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); sync(); return on; },
      contains: (c) => set.has(c),
      [Symbol.iterator]: () => set.values(),
      toString: () => [...set].join(" "),
    };
  }
  function parseHtmlInto(parent, html) {
    parent.children = [];
    parent._textOnly = "";
    const src = String(html || "");
    const tokRe = /(<\/?[a-zA-Z][a-zA-Z0-9-]*(?:[^>"']|"[^"]*"|'[^']*')*\/?>)|([^<]+)/g;
    const stack = [parent];
    let m;
    while ((m = tokRe.exec(src))) {
      if (m[2] !== undefined) {
        const cur = stack[stack.length - 1];
        if (cur && cur.children.length === 0) cur._textOnly = (cur._textOnly || "") + m[2];
        continue;
      }
      const full = m[1];
      const hm = full.match(/^<(\/?)([a-zA-Z][a-zA-Z0-9-]*)([\s\S]*?)(\/?)>$/);
      if (!hm) continue;
      const isClose = hm[1] === "/";
      const tag = hm[2].toUpperCase();
      const attrStr = hm[3] || "";
      const isSelfClose = hm[4] === "/" || tag === "IMG" || tag === "INPUT" || tag === "BR" || tag === "HR" || tag === "PATH" || tag === "CIRCLE" || tag === "RECT";
      if (isClose) {
        if (stack.length > 1) stack.pop();
        continue;
      }
      const node = makeEl("", tag);
      const attrRe = /([a-zA-Z0-9:-]+)(?:="([^"]*)")?/g;
      let am;
      while ((am = attrRe.exec(attrStr))) {
        const k = am[1];
        const v = am[2] !== undefined ? decodeAttr(am[2]) : "";
        node.setAttribute(k, v);
      }
      stack[stack.length - 1].appendChild(node);
      if (!isSelfClose) stack.push(node);
    }
  }
  function matchesSimple(node, sel) {
    if (!node || !sel) return false;
    for (const rawPart of sel.split(",")) {
      const part = rawPart.trim();
      if (!part || part.includes(":hover")) continue;
      if (part.includes(">")) {
        const parts = part.split(">").map((s) => s.trim()).filter(Boolean);
        if (parts.length === 2) {
          if (matchesSimple(node, parts[1]) && node.parentElement && matchesSimple(node.parentElement, parts[0])) return true;
          continue;
        }
      }
      if (part.includes(" ")) {
        const tokens = part.split(/\s+/).filter(Boolean);
        if (!matchesSimple(node, tokens[tokens.length - 1])) continue;
        let cur = node.parentElement, ti = tokens.length - 2;
        while (cur && ti >= 0) { if (matchesSimple(cur, tokens[ti])) ti--; cur = cur.parentElement; }
        if (ti < 0) return true;
        continue;
      }
      let ok = true, rest = part;
      const notHidden = rest.includes(":not([hidden])");
      if (notHidden) {
        if (node.hidden) ok = false;
        rest = rest.replace(/:not\(\[hidden\]\)/g, "");
      }
      const attrs = [];
      rest = rest.replace(/\[([^\]]+)\]/g, (_, inner) => { attrs.push(inner); return ""; });
      const idM = rest.match(/#([a-zA-Z0-9_-]+)/);
      if (idM) { if (node.id !== idM[1]) ok = false; rest = rest.replace(idM[0], ""); }
      const classes = [];
      rest = rest.replace(/\.([a-zA-Z0-9_-]+)/g, (_, c) => { classes.push(c); return ""; });
      const tag = rest.trim().toUpperCase();
      if (tag && tag !== "*" && node.tagName !== tag) ok = false;
      for (const c of classes) if (!node.classList.contains(c)) ok = false;
      for (const a of attrs) {
        const eq = a.indexOf("=");
        if (eq < 0) { if (!node.hasAttribute(a)) ok = false; }
        else {
          const k = a.slice(0, eq).trim();
          const want = a.slice(eq + 1).trim().replace(/^["']|["']$/g, "");
          if (node.getAttribute(k) !== want) ok = false;
        }
      }
      if (ok) return true;
    }
    return false;
  }
  function walk(node, fn) {
    if (!node) return null;
    for (const c of node.children) {
      if (fn(c)) return c;
      const hit = walk(c, fn);
      if (hit) return hit;
    }
    return null;
  }
  function collect(node, fn, out = []) {
    if (!node) return out;
    for (const c of node.children) {
      if (fn(c)) out.push(c);
      collect(c, fn, out);
    }
    return out;
  }
  function serializeNode(node) {
    if (!node) return "";
    const tag = (node.tagName || "div").toLowerCase();
    const attrs = [];
    if (node.id) attrs.push('id="' + escAttr(node.id) + '"');
    if (node._className) attrs.push('class="' + escAttr(node._className) + '"');
    for (const [k, v] of Object.entries(node._attrs)) {
      if (k === "id" || k === "class") continue;
      attrs.push(k + '="' + escAttr(v) + '"');
    }
    const inner = node.children.length ? node.children.map(serializeNode).join("") : (node._textOnly || "");
    return "<" + tag + (attrs.length ? " " + attrs.join(" ") : "") + ">" + inner + "</" + tag + ">";
  }

  function makeEl(id = "", tagName = "DIV") {
    const listeners = new Map();
    const el = {
      id, tagName, nodeType: 1,
      children: [],
      dataset: {},
      _attrs: {},
      _className: "",
      _textOnly: "",
      _rect: null,
      style: { height: "", top: "", bottom: "", left: "", right: "", width: "", maxHeight: "", setProperty() {}, removeProperty() {} },
      hidden: false,
      disabled: false,
      value: "",
      selectionStart: 0,
      selectionEnd: 0,
      scrollTop: 0,
      scrollLeft: 0,
      clientWidth: 960,
      clientHeight: 600,
      offsetHeight: 36,
      offsetWidth: 520,
      get scrollHeight() {
        if (el === citeSuggest) {
          const items = collect(el, (n) => n.classList?.contains("cite-suggest-item")).length;
          const secs = collect(el, (n) => n.classList?.contains("cite-suggest-sec")).length;
          return items * 34 + secs * 22 + 10;
        }
        return 40;
      },
      get isConnected() {
        let p = el;
        while (p) { if (p === htmlEl) return true; p = p.parentElement; }
        return false;
      },
      get childNodes() { return el.children; },
      get firstElementChild() { return el.children[0] || null; },
      get firstChild() { return el.children[0] || null; },
      get lastElementChild() { return el.children[el.children.length - 1] || null; },
      get className() { return el._className; },
      set className(v) { el.classList._setFromString(v); },
      get title() { return el._attrs.title || ""; },
      set title(v) { el.setAttribute("title", String(v || "")); },
      get innerHTML() { return el.children.length ? el.children.map(serializeNode).join("") : (el._textOnly || ""); },
      set innerHTML(v) { parseHtmlInto(el, v); },
      get textContent() {
        if (el.children.length) return el.children.map((c) => c.textContent).join("");
        return el._textOnly || "";
      },
      set textContent(v) { el.children = []; el._textOnly = String(v ?? ""); },
      setAttribute(k, v) {
        const key = String(k), val = String(v ?? "");
        el._attrs[key] = val;
        if (key === "id") el.id = val;
        else if (key === "class") el.classList._setFromString(val);
        else if (key === "hidden") el.hidden = true;
        else if (key.startsWith("data-")) {
          const camel = key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
          el.dataset[camel] = val;
        }
      },
      getAttribute(k) {
        const key = String(k);
        if (key === "id") return el.id || null;
        if (key === "class") return el._className || null;
        if (key === "hidden") return el.hidden ? "" : null;
        return Object.prototype.hasOwnProperty.call(el._attrs, key) ? el._attrs[key] : null;
      },
      hasAttribute(k) { return el.getAttribute(k) !== null; },
      removeAttribute(k) {
        const key = String(k);
        delete el._attrs[key];
        if (key === "hidden") el.hidden = false;
        if (key.startsWith("data-")) {
          const camel = key.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase());
          delete el.dataset[camel];
        }
      },
      appendChild(child) {
        if (!child) return child;
        if (child.tagName === "FRAGMENT") {
          for (const g of child.children.slice()) el.appendChild(g);
          child.children = [];
          return child;
        }
        if (child.parentElement) child.parentElement.removeChild(child);
        child.parentElement = el;
        child.parentNode = el;
        el.children.push(child);
        return child;
      },
      append(...nodes) {
        for (const n of nodes) {
          if (typeof n === "string") el._textOnly += n;
          else if (n && n.nodeType === 3) el._textOnly += n.textContent || "";
          else if (n) el.appendChild(n);
        }
      },
      insertBefore(child, ref) {
        if (!ref) return el.appendChild(child);
        if (child.parentElement) child.parentElement.removeChild(child);
        const i = el.children.indexOf(ref);
        if (i < 0) return el.appendChild(child);
        child.parentElement = el;
        child.parentNode = el;
        el.children.splice(i, 0, child);
        return child;
      },
      replaceChild(next, old) {
        const i = el.children.indexOf(old);
        if (i < 0) return old;
        if (next.parentElement) next.parentElement.removeChild(next);
        next.parentElement = el;
        next.parentNode = el;
        old.parentElement = null;
        old.parentNode = null;
        el.children.splice(i, 1, next);
        return old;
      },
      removeChild(child) {
        const i = el.children.indexOf(child);
        if (i >= 0) el.children.splice(i, 1);
        child.parentElement = null;
        child.parentNode = null;
        return child;
      },
      replaceChildren(...nodes) {
        for (const c of el.children.slice()) el.removeChild(c);
        for (const n of nodes) {
          if (typeof n === "string") el._textOnly += n;
          else if (n) el.appendChild(n);
        }
      },
      remove() { if (el.parentElement) el.parentElement.removeChild(el); },
      contains(other) {
        let cur = other;
        while (cur) { if (cur === el) return true; cur = cur.parentElement; }
        return false;
      },
      matches(sel) { return matchesSimple(el, sel); },
      closest(sel) {
        let cur = el;
        while (cur) { if (matchesSimple(cur, sel)) return cur; cur = cur.parentElement; }
        return null;
      },
      querySelector(sel) { return walk(el, (n) => matchesSimple(n, sel)); },
      querySelectorAll(sel) { return collect(el, (n) => matchesSimple(n, sel)); },
      addEventListener(type, fn) {
        if (!listeners.has(type)) listeners.set(type, []);
        listeners.get(type).push(fn);
      },
      removeEventListener(type, fn) {
        const arr = listeners.get(type);
        if (arr) listeners.set(type, arr.filter((x) => x !== fn));
      },
      dispatchEvent(ev) {
        if (!ev.target) ev.target = el;
        if (!ev.preventDefault) ev.preventDefault = () => { ev.defaultPrevented = true; };
        if (!ev.stopPropagation) ev.stopPropagation = () => { ev.propagationStopped = true; };
        if (!ev.stopImmediatePropagation) ev.stopImmediatePropagation = () => { ev.immediateStopped = true; ev.propagationStopped = true; };
        for (const fn of (listeners.get(ev.type) || []).slice()) {
          fn.call(el, ev);
          if (ev.immediateStopped) break;
        }
        if (ev.bubbles && !ev.propagationStopped && el.parentElement) {
          el.parentElement.dispatchEvent(ev);
        } else if (ev.bubbles && !ev.propagationStopped && el === htmlEl) {
          for (const fn of (docListeners.get(ev.type) || []).slice()) {
            fn(ev);
            if (ev.immediateStopped) break;
          }
        }
        return !ev.defaultPrevented;
      },
      setSelectionRange(s, e) { el.selectionStart = s; el.selectionEnd = e; },
      requestSubmit() {
        if (el === superComposer) submitCount++;
        else inlineSubmitCount++;
        el.dispatchEvent({ type: "submit", target: el, bubbles: true });
      },
      focus() { document.activeElement = el; },
      blur() {
        if (document.activeElement === el) document.activeElement = null;
        el.dispatchEvent({ type: "blur", target: el });
        for (const fn of (docListeners.get("focusout") || []).slice()) fn({ type: "focusout", target: el, relatedTarget: null });
      },
      getBoundingClientRect() {
        if (el._rect) return el._rect;
        if (el === superComposer) return { top: 810, bottom: 890, left: 260, right: 980, width: 720, height: 80 };
        if (el === superJump) return { top: 760, bottom: 794, left: 600, right: 640, width: 40, height: 34 };
        if (el === headEl) return { top: 0, bottom: 52, left: 0, right: 1440, width: 1440, height: 52 };
        return { top: 0, bottom: 60, left: 0, right: 600, width: 600, height: 60 };
      },
      getAnimations() { return []; },
      scrollIntoView() {}, showModal() { el.open = true; }, close() { el.open = false; },
    };
    el.classList = makeClassList(el);
    Object.defineProperties(el, {
      parentNode: { value: null, writable: true, enumerable: false, configurable: true },
      parentElement: { value: null, writable: true, enumerable: false, configurable: true },
    });
    return el;
  }

  const els = new Map();
  const getEl = (sel) => {
    if (!els.has(sel)) {
      const id = sel.startsWith("#") ? sel.slice(1) : sel;
      const tag = sel.includes("input") ? "TEXTAREA" : sel === "#super-composer" ? "FORM" : sel.includes("ref-") ? "BUTTON" : "DIV";
      els.set(sel, makeEl(id, tag));
    }
    return els.get(sel);
  };
  const body = makeEl("body", "BODY");
  const htmlEl = makeEl("html", "HTML");
  htmlEl.appendChild(body);
  const vCollie = getEl("#v-collie");
  const headEl = makeEl("", "HEADER");
  headEl.className = "d-head";
  vCollie.appendChild(headEl);
  const scroller = makeEl("super-scroller", "DIV");
  scroller.className = "viewer chatbg";
  const superThread = getEl("#super-thread");
  const superWorking = getEl("#super-working");
  superWorking.hidden = true;
  scroller.appendChild(superThread);
  scroller.appendChild(superWorking);
  vCollie.appendChild(scroller);

  const superComposer = getEl("#super-composer");
  const superJump = getEl("#super-jump");
  superJump.hidden = true;
  const superJumpBadge = getEl("#super-jump-badge");
  superJumpBadge.hidden = true;
  superJump.appendChild(superJumpBadge);
  const pendingWrap = getEl("#pending-wrap");
  const pendingList = getEl("#pending-list");
  const pendingBar = getEl("#pending-bar");
  pendingWrap.appendChild(pendingList);
  pendingWrap.appendChild(pendingBar);
  const citeSuggestWrap = getEl("#cite-suggest-wrap");
  const citeSuggest = getEl("#cite-suggest");
  citeSuggest.hidden = true;
  citeSuggestWrap.appendChild(citeSuggest);

  const cbox = makeEl("", "DIV"); cbox.className = "cbox";
  const reDraft = getEl("#re-draft"); reDraft.hidden = true;
  const reBtnClose = makeEl("", "BUTTON");
  reDraft.appendChild(reBtnClose);
  const superInput = getEl("#super-input");
  const cbar = makeEl("", "DIV"); cbar.className = "cbar";
  const attachBtn = makeEl("", "BUTTON"); attachBtn.className = "icon-btn attach";
  const refHashBtn = getEl("#super-ref-hash");
  refHashBtn.className = "icon-btn composer-ref-btn";
  refHashBtn.setAttribute("data-composer-ref", "#");
  const refAtBtn = getEl("#super-ref-at");
  refAtBtn.className = "icon-btn composer-ref-btn";
  refAtBtn.setAttribute("data-composer-ref", "@");
  refAtBtn.hidden = true;
  const sendBtn = makeEl("", "BUTTON"); sendBtn.className = "send";
  cbar.appendChild(attachBtn);
  cbar.appendChild(refHashBtn);
  cbar.appendChild(refAtBtn);
  cbar.appendChild(sendBtn);
  cbox.appendChild(reDraft);
  cbox.appendChild(superInput);
  cbox.appendChild(cbar);
  superComposer.appendChild(superJump);
  superComposer.appendChild(pendingWrap);
  superComposer.appendChild(citeSuggestWrap);
  superComposer.appendChild(cbox);
  vCollie.appendChild(superComposer);
  body.appendChild(vCollie);

  for (const s of ["#app", "#login", "#router-kind", "#router-status", "#router-queue", "#router-ctx", "#crew", "#file-view", "#thread-drawer"]) {
    const e = getEl(s);
    if (!e.parentElement) body.appendChild(e);
  }
  getEl("#file-view").hidden = true;
  getEl("#thread-drawer").hidden = true;
  getEl("#login").hidden = true;
  getEl("#app").hidden = false;

  const lang = opts.lang || "zh";
  const ls = new Map([["collie.lang", JSON.stringify(lang)]]);
  const storage = {
    getItem(k) { return ls.has(k) ? ls.get(k) : null; },
    setItem(k, v) { ls.set(k, String(v)); },
    removeItem(k) { ls.delete(k); },
  };
  const document = {
    head: makeEl("head", "HEAD"),
    hidden: false, visibilityState: "visible", documentElement: htmlEl, body,
    title: "Collie", activeElement: null,
    hasFocus: () => true,
    getElementById(id) { return getEl("#" + id); },
    querySelector(sel) {
      if (sel.startsWith("#") && !sel.includes(" ") && !sel.includes("[") && !sel.includes(",")) return getEl(sel);
      if (sel === "#re-draft button") return reBtnClose;
      return walk(htmlEl, (n) => matchesSimple(n, sel));
    },
    querySelectorAll(sel) { return collect(htmlEl, (n) => matchesSimple(n, sel)); },
    createElement(tag) {
      const node = makeEl("", tag.toUpperCase());
      if (node.tagName === "TEMPLATE") {
        node.content = makeEl("", "FRAGMENT");
        Object.defineProperty(node, "innerHTML", {
          get() { return node.content.innerHTML; },
          set(v) { parseHtmlInto(node.content, v); },
        });
      }
      return node;
    },
    createTextNode(txt) { return { nodeType: 3, textContent: String(txt ?? "") }; },
    createDocumentFragment() { return makeEl("", "FRAGMENT"); },
    addEventListener(type, fn) {
      if (!docListeners.has(type)) docListeners.set(type, []);
      docListeners.get(type).push(fn);
    },
    removeEventListener() {},
    dispatchEvent(ev) {
      for (const fn of (docListeners.get(ev.type) || []).slice()) fn(ev);
      return true;
    },
  };

  function FakeDate(...args) {
    if (!(this instanceof FakeDate)) return new Date(fakeNow).toString();
    if (args.length === 0) return new Date(fakeNow);
    return new Date(...args);
  }
  FakeDate.now = () => fakeNow;
  FakeDate.parse = Date.parse;
  FakeDate.UTC = Date.UTC;
  FakeDate.prototype = Date.prototype;

  const visualViewport = {
    width: 1440, height: 900, offsetLeft: 0, offsetTop: 0,
    addEventListener(type, fn) { if (!vvListeners.has(type)) vvListeners.set(type, []); vvListeners.get(type).push(fn); },
    removeEventListener() {},
  };

  const ctx = {
    window: null, self: null, globalThis: null, document, visualViewport,
    innerWidth: 1440, innerHeight: 900, devicePixelRatio: 1, scrollTo() {},
    navigator: { userAgent: "Mozilla/5.0", language: lang === "en" ? "en-US" : "zh-CN", languages: [lang === "en" ? "en-US" : "zh-CN"] },
    location: { hash: "#/collie", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hostname: "127.0.0.1", reload() {} },
    history: { replaceState() {}, pushState() {} },
    localStorage: storage, sessionStorage: storage,
    Date: FakeDate,
    performance: { now: () => fakeNow },
    CSS: { escape: (s) => String(s), supports: (prop) => prop === "field-sizing" ? false : true },
    URLSearchParams, URL, AbortController,
    Event: class { constructor(t, o) { this.type = t; this.bubbles = !!o?.bubbles; } },
    CustomEvent: function(t, o) { this.type = t; this.detail = o?.detail; },
    HTMLElement: { prototype: {} }, HTMLDialogElement: { prototype: {} },
    ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    EventSource: Object.assign(function() { this.readyState = 1; this.addEventListener = () => {}; this.close = () => {}; }, { OPEN: 1, CLOSED: 2 }),
    matchMedia: () => ({ matches: false, addEventListener() {} }),
    getComputedStyle: () => ({
      boxSizing: "border-box", fontFamily: "sans-serif", fontSize: "14px", fontWeight: "400", fontStyle: "normal",
      letterSpacing: "normal", paddingTop: "12px", paddingRight: "16px", paddingBottom: "4px", paddingLeft: "16px",
      borderTopWidth: "0px", borderRightWidth: "0px", borderBottomWidth: "0px", borderLeftWidth: "0px", borderStyle: "none",
      lineHeight: "21px", textIndent: "0px", wordBreak: "normal", overflowWrap: "break-word", whiteSpace: "pre-wrap",
      minHeight: "44px", getPropertyValue: () => "",
    }),
    requestAnimationFrame(fn) { const id = rafSeq++; rafQueue.push({ id, fn }); return id; },
    cancelAnimationFrame(id) { rafQueue = rafQueue.filter((r) => r.id !== id); },
    setTimeout(fn, ms = 0) { const id = timerSeq++; timers.set(id, { fn, at: fakeNow + Math.max(0, Number(ms) || 0) }); return id; },
    clearTimeout(id) { timers.delete(id); },
    setInterval() { return timerSeq++; },
    clearInterval() {},
    fetch: async (url, init = {}) => {
      apiCalls.push({ url: String(url), method: init.method || (init.body ? "POST" : "GET") });
      return {
        ok: true, status: 200,
        headers: { get: () => "application/json" },
        json: async () => ({ ok: true }), text: async () => '{"ok":true}',
      };
    },
    confirm: () => true,
    console,
  };
  ctx.window = ctx; ctx.self = ctx; ctx.globalThis = ctx;
  ctx.window.addEventListener = (type, fn) => { if (!winListeners.has(type)) winListeners.set(type, []); winListeners.get(type).push(fn); };
  ctx.window.removeEventListener = () => {};
  ctx.window.dispatchEvent = () => {};

  vm.createContext(ctx);
  vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });
  vm.runInContext(cacheSrc, ctx, { filename: "web/cache.js" });
  const marker = "  boot();\n})();";
  const expose = [
    "  globalThis.__T = {",
    "    setView: (v) => { view = v; },",
    "    applyLiveSuper: (s, o) => applyLiveSuper(s, o),",
    "    setPeersCache: (pr) => { superPeersCache = pr; syncComposerRefButtons(); },",
    "    openInlineComment: (id) => { openInlineDecisionId = id; renderSuper({ force: true }); },",
    "    getOpenInlineId: () => openInlineDecisionId,",
    "    md: (s, o) => md(s, o),",
    "    parseUserParts: (s) => parseUserParts(s),",
    "    extractAtPalTrigger: (v, s, e) => extractAtPalTrigger(v, s, e),",
    "    rankTopicCiteCandidates: (q, o) => rankTopicCiteCandidates(q, o),",
    "    rankPalCandidates: (p, q, o) => rankPalCandidates(p, q, o),",
    "    hasPairedPals: () => hasPairedPals(),",
    "    isSuperCiteSuggestOpen: () => isSuperCiteSuggestOpen(),",
    "    getState: () => ({",
    "      open: citeSuggestState.open, mode: citeSuggestState.mode, floating: citeSuggestState.floating,",
    "      topicCount: citeSuggestState.topicCount, activeIdx: citeSuggestState.activeIdx,",
    "      items: citeSuggestState.items.map((x) => ({ kind: x.kind || 'message', id: x.id, label: x.label || x.name, summary: x.summary || '' })),",
    "    }),",
    "    setLang: (l) => { if (typeof window.CollieI18n?.setLang === 'function') window.CollieI18n.setLang(l); },",
    "  };",
    "})();",
  ].join("\n");
  assert.equal(appSrc.includes(marker), true);
  vm.runInContext(appSrc.replace(marker, expose), ctx, { filename: "app.js" });

  function flushRAF() {
    for (let guard = 0; guard < 12 && rafQueue.length; guard++) {
      const q = rafQueue; rafQueue = [];
      for (const item of q) item.fn(fakeNow);
    }
  }
  function clickOn(target) {
    const ev = {
      type: "click", target, button: 0, detail: 1, bubbles: true,
      defaultPrevented: false, propagationStopped: false, immediateStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      stopImmediatePropagation() { this.immediateStopped = true; this.propagationStopped = true; },
    };
    let cur = target;
    while (cur && !ev.propagationStopped) {
      cur.dispatchEvent({ ...ev, bubbles: false });
      if (ev.propagationStopped) break;
      cur = cur.parentElement;
    }
    if (!ev.propagationStopped) {
      for (const fn of (docListeners.get("click") || []).slice()) fn(ev);
    }
    return ev;
  }
  function fireDoc(type, target, extra = {}) {
    const ev = {
      type, target,
      defaultPrevented: false, propagationStopped: false, immediateStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      stopImmediatePropagation() { this.immediateStopped = true; this.propagationStopped = true; },
      ...extra,
    };
    for (const fn of (docListeners.get(type) || []).slice()) {
      fn(ev);
      if (ev.immediateStopped) break;
    }
    return ev;
  }
  function typeInto(inp, val, caret = val.length, extra = {}) {
    inp.value = val;
    inp.selectionStart = caret;
    inp.selectionEnd = caret;
    inp.dispatchEvent({ type: "input", target: inp, bubbles: true, ...extra });
  }
  function keydownOn(inp, key, extra = {}) {
    const ev = {
      type: "keydown", key, target: inp, timeStamp: fakeNow, bubbles: true,
      shiftKey: false, metaKey: false, ctrlKey: false, altKey: false, isComposing: false, keyCode: 0,
      defaultPrevented: false, propagationStopped: false, immediateStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      stopImmediatePropagation() { this.immediateStopped = true; this.propagationStopped = true; },
      ...extra,
    };
    inp.dispatchEvent(ev);
    return ev;
  }

  return {
    T: ctx.__T, ctx, document, body, scroller, superThread, superComposer, superInput,
    citeSuggest, citeSuggestWrap, refHashBtn, refAtBtn, superJump, visualViewport,
    apiCalls, flushRAF, clickOn, fireDoc, typeInto, keydownOn, makeEl,
    getSubmitCount: () => submitCount,
    getInlineSubmitCount: () => inlineSubmitCount,
    advanceNow: (ms) => { fakeNow += ms; },
    getNow: () => fakeNow,
  };
}

// ─── 2. Pure @ trigger anti-false-trigger contract ───
{
  const E = createEnv();
  const { T } = E;
  assert.deepEqual({ ...T.extractAtPalTrigger("@", 1) }, { start: 0, end: 1, query: "" });
  assert.deepEqual({ ...T.extractAtPalTrigger("问下 @sam", 7) }, { start: 3, end: 7, query: "sam" });
  assert.deepEqual({ ...T.extractAtPalTrigger("好的，@Lin", 7) }, { start: 3, end: 7, query: "Lin" });
  assert.deepEqual({ ...T.extractAtPalTrigger("帮看：@sam", 7) }, { start: 3, end: 7, query: "sam" });
  assert.deepEqual({ ...T.extractAtPalTrigger("hello,@sam", 10) }, { start: 6, end: 10, query: "sam" });
  assert.deepEqual({ ...T.extractAtPalTrigger("（@sam", 5) }, { start: 1, end: 5, query: "sam" });
  assert.deepEqual({ ...T.extractAtPalTrigger("第一行\n@sam", 8) }, { start: 4, end: 8, query: "sam" });

  // Emails & code annotations MUST NOT trigger
  assert.equal(T.extractAtPalTrigger("a@b.com", 7), null, "email a@b.com must not trigger");
  assert.equal(T.extractAtPalTrigger("a@b", 3), null, "mid-word a@b must not trigger");
  assert.equal(T.extractAtPalTrigger("foo.bar@example.com", 19), null, "dotted email must not trigger");
  assert.equal(T.extractAtPalTrigger("user.@example", 13), null, "dot immediately before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("user-@host", 10), null, "hyphen before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("npm/@scope", 10), null, "slash before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("@@sam", 5), null, "double @@ must not trigger");
  assert.equal(T.extractAtPalTrigger("@ ", 2), null, "space after @ must dismiss");
  assert.equal(T.extractAtPalTrigger("@\n", 2), null, "newline after @ must dismiss");
  assert.equal(T.extractAtPalTrigger("\x60@Override", 10), null, "inline backtick code annotation must not trigger");
  assert.equal(T.extractAtPalTrigger("看下 \x60@", 5), null, "bare @ inside inline backtick must not trigger");
  assert.equal(T.extractAtPalTrigger("\x60\x60\x60java\n@Override", 17), null, "fenced code block annotation must not trigger");
  assert.equal(T.extractAtPalTrigger("@click()", 8), null, "code call syntax must not trigger");
  assert.equal(T.extractAtPalTrigger("@sam", 1, 3), null, "non-collapsed selection must not trigger");
}

// ─── 3. End-to-end: # topics + messages two-section suggest, inline comment # reuse, @ pals & icon buttons ───
{
  const E = createEnv({ lang: "zh" });
  const { T } = E;

  const entries = [
    { id: "e301", role: "user", at: "2026-12-25T08:00:00.000Z", topic: "订单分页测试", text: "订单接口分页测试偶发失败" },
    { id: "e302", role: "collie", at: "2026-12-25T08:05:00.000Z", topic: "订单分页测试", text: "已定位是同秒 created_at 排序不稳定，补了 id DESC 第二排序键。" },
    { id: "e303", role: "user", at: "2026-12-25T08:15:00.000Z", topic: "首页首屏性能", text: "手机端首屏加载偏慢" },
    { id: "e304", role: "collie", at: "2026-12-25T08:20:00.000Z", topic: "首页首屏性能", text: "已开启图片懒加载，首屏体积减少 30%。" },
    { id: "e305", role: "collie", at: "2026-12-25T08:30:00.000Z", topic: "v1.4 发布说明", text: "发布说明草稿好了，需要你确认 2 项升级提示。", options: ["直接发", "先看一眼"] },
    { id: "e306", role: "collie", at: "2026-12-25T08:40:00.000Z", topic: "游标排序评审", text: "复合游标单测已补齐。" },
    { id: "e307", role: "collie", at: "2026-12-25T08:50:00.000Z", topic: "暗色主题验收", text: "暗色模式边框对比度已通过验收。" },
    { id: "e308", role: "collie", at: "2026-12-25T08:55:00.000Z", topic: "已归档旧话题", text: "旧任务已经关单归档。" },
  ];
  const topics = [
    { root_id: "e301", latest_id: "e302", latest_at: "2026-12-25T08:05:00.000Z", topic: "订单分页测试", title: "订单分页测试", preview: "补了 id DESC 第二排序键", total_count: 2 },
    { root_id: "e303", latest_id: "e304", latest_at: "2026-12-25T08:20:00.000Z", topic: "首页首屏性能", title: "首页首屏性能", preview: "首屏体积减少 30%", total_count: 2 },
    { root_id: "e305", latest_id: "e305", latest_at: "2026-12-25T08:30:00.000Z", topic: "v1.4 发布说明", title: "v1.4 发布说明", preview: "需要确认 2 项升级提示", pending_kind: "opt", pending_ids: ["e305"], total_count: 1 },
    { root_id: "e306", latest_id: "e306", latest_at: "2026-12-25T08:40:00.000Z", topic: "游标排序评审", title: "游标排序评审", preview: "复合游标单测已补齐", total_count: 1 },
    { root_id: "e307", latest_id: "e307", latest_at: "2026-12-25T08:50:00.000Z", topic: "暗色主题验收", title: "暗色主题验收", preview: "对比度通过验收", total_count: 1 },
    { root_id: "e308", latest_id: "e308", latest_at: "2026-12-25T08:55:00.000Z", topic: "已归档旧话题", title: "已归档旧话题", closed: true, total_count: 1 },
  ];

  T.setView("collie");
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 1, active: 0, pending_incoming: 1, enabled: true },
  }, { force: true });
  E.flushRAF();

  // 3a. With 0 paired pals (only pending_incoming): @ icon stays hidden & typing @ never opens popup
  assert.equal(T.hasPairedPals(), false, "pending_incoming alone is not a paired pal");
  assert.equal(E.refAtBtn.hidden, true, "@ button must stay hidden when 0 paired pals");
  assert.equal(E.refHashBtn.hidden, false, "# button stays visible");
  const callsBeforeAt = E.apiCalls.length;
  E.typeInto(E.superInput, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "@ must NOT open popup when 0 paired pals");
  assert.equal(E.citeSuggest.hidden, true);
  assert.equal(E.apiCalls.length, callsBeforeAt, "0-pal @ must fire zero network requests");
  // Clicking hidden @ button programmatically also stays silent
  E.clickOn(E.refAtBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "clicking @ when 0 paired pals does nothing");

  // 3b. Clicking # button on non-whitespace text inserts leading space + # and opens 2-section menu
  E.superInput.value = "请结合前文";
  E.superInput.setSelectionRange(5, 5);
  E.superInput.focus();
  E.clickOn(E.refHashBtn);
  assert.equal(E.superInput.value, "请结合前文 #", "clicking # after non-whitespace inserts gentle leading space");
  assert.equal(E.superInput.selectionStart, 7);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "clicking # immediately opens suggest menu");
  const stHash = T.getState();
  assert.equal(stHash.mode, "hash");
  assert.equal(stHash.topicCount, 4, "bare # caps active topics at 4 (closed topic excluded)");
  assert.equal(stHash.items.slice(0, stHash.topicCount).every((x) => x.kind === "topic"), true, "first topicCount items are topics");
  assert.equal(stHash.items.slice(0, stHash.topicCount).some((x) => x.label.includes("已归档")), false, "closed topic must be excluded from topics section");
  const secHeaders = E.citeSuggest.querySelectorAll(".cite-suggest-sec").map((n) => n.textContent);
  assert.deepEqual(secHeaders, ["话题", "消息"], "two-section headers rendered in order: 话题 -> 消息");
  assert.equal(Boolean(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-kind="topic"] .cs-ico-topic')), true, "topic items use distinct monochrome topic wireframe icon");

  // Clicking # again while already at bare # does NOT insert ##
  E.clickOn(E.refHashBtn);
  assert.equal(E.superInput.value, "请结合前文 #", "clicking # at existing bare # must not double-insert ##");
  assert.equal(T.isSuperCiteSuggestOpen(), true);

  // Filter by topic title and insert [话题名](#e<latest_id>)
  E.typeInto(E.superInput, "请结合前文 #分页", 9);
  const stTopicHit = T.getState();
  assert.equal(stTopicHit.topicCount >= 1, true, "#分页 matches 订单分页测试 topic");
  assert.equal(stTopicHit.items[0].kind, "topic");
  assert.equal(stTopicHit.items[0].id, "e302", "topic item targets latest_id e302");
  assert.equal(stTopicHit.items[0].label, "订单分页测试");
  E.keydownOn(E.superInput, "Enter");
  assert.equal(E.superInput.value, "请结合前文 [订单分页测试](#e302) ", "selecting topic inserts standard [话题名](#e<latest_id>) token");
  assert.equal(T.md(E.superInput.value).includes('a class="cite-pill"'), true, "inserted topic token renders via existing .cite-pill");
  assert.equal(T.parseUserParts(E.superInput.value).textHtml.includes('data-goto="e302"'), true, "inserted topic token reuses existing data-goto");
  assert.equal(T.isSuperCiteSuggestOpen(), false);

  // 3c. Inline comment box reuses # unified controller with floating anti-clipping placement & full keyboard/IME
  T.openInlineComment("e304");
  E.flushRAF();
  const inlineForm = E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e304"]');
  assert.equal(Boolean(inlineForm), true, "inline comment form rendered");
  assert.equal(inlineForm.querySelector(".composer-ref-btn"), null, "inline comment form must NOT add extra ref icon buttons");
  const inlineInp = inlineForm.querySelector('[data-inline-input="e304"]');
  assert.equal(Boolean(inlineInp), true, "inline comment textarea exists");

  // Place inline form near bottom (right above #super-composer) -> should open UPWARD (placement="top")
  inlineForm._rect = { top: 750, bottom: 790, left: 300, right: 860, width: 560, height: 40 };
  inlineInp.focus();
  E.typeInto(inlineInp, "补充下 #", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "typing # in inline comment box opens unified menu");
  assert.equal(T.getState().floating, true, "inline comment menu uses floating fixed mode");
  assert.equal(E.citeSuggest.parentElement, E.body, "floating menu portals to document.body to avoid scroll container clipping");
  assert.equal(E.citeSuggest.classList.contains("is-floating"), true);
  assert.equal(E.citeSuggest.dataset.placement, "top", "near bottom of viewport flips upward above inline box");
  const topPx = parseInt(E.citeSuggest.style.top, 10);
  assert.equal(topPx < 750, true, "floating upward menu top sits above inline box top (" + topPx + " < 750)");

  // Place inline form near top (below header) -> should open DOWNWARD (placement="bottom")
  inlineForm._rect = { top: 120, bottom: 160, left: 300, right: 860, width: 560, height: 40 };
  E.typeInto(inlineInp, "补充下 #首屏", 7);
  assert.equal(E.citeSuggest.dataset.placement, "bottom", "near top of viewport opens downward");
  assert.equal(parseInt(E.citeSuggest.style.top, 10) >= 164, true, "downward menu starts below inline box bottom");

  // Mobile soft keyboard shrink (visualViewport height 460) flips upward when bottom space shrinks
  E.visualViewport.height = 460;
  inlineForm._rect = { top: 370, bottom: 410, left: 16, right: 374, width: 358, height: 40 };
  E.typeInto(inlineInp, "补充下 #", 5);
  assert.equal(E.citeSuggest.dataset.placement, "top", "soft keyboard shrink flips floating menu upward");
  E.visualViewport.height = 900;

  // Keyboard ArrowDown / Enter in inline comment box picks item without submitting inline form
  const inlineSubmitsBefore = E.getInlineSubmitCount();
  const prevInlineIdx = T.getState().activeIdx;
  const totalInlineItems = T.getState().items.length;
  E.keydownOn(inlineInp, "ArrowDown");
  assert.equal(T.getState().activeIdx, (prevInlineIdx + 1) % totalInlineItems, "ArrowDown moves selection inside inline comment menu");
  const evInlineEnter = E.keydownOn(inlineInp, "Enter");
  assert.equal(evInlineEnter.defaultPrevented, true);
  assert.equal(E.getInlineSubmitCount(), inlineSubmitsBefore, "Enter picking # item must NOT submit inline comment form");
  assert.equal(inlineInp.value.includes("](#e"), true, "inline comment received standard [label](#eID) token: " + inlineInp.value);
  assert.equal(T.isSuperCiteSuggestOpen(), false);
  assert.equal(E.citeSuggest.parentElement, E.citeSuggestWrap, "closing floating menu restores #cite-suggest to #cite-suggest-wrap");
  assert.equal(E.citeSuggest.classList.contains("is-floating"), false);

  // Escape in inline comment box closes # menu WITHOUT closing inline comment box!
  E.typeInto(inlineInp, "#v1.4", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const evInlineEsc = E.keydownOn(inlineInp, "Escape");
  assert.equal(evInlineEsc.defaultPrevented, true);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "Escape closes # suggest");
  assert.equal(T.getOpenInlineId(), "e304", "Escape closing # suggest must NOT close open inline comment box");
  // Continuing the same dismissed # stays quiet
  E.typeInto(inlineInp, "#v1.4发布", 7);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "continuing dismissed # token in inline box stays quiet");

  // IME compositionend in inline comment box at a new # position opens filtered # suggest
  inlineInp.dispatchEvent({ type: "compositionstart", target: inlineInp, bubbles: true });
  inlineInp.value = "看下 #分页";
  inlineInp.setSelectionRange(6, 6);
  inlineInp.dispatchEvent({ type: "compositionend", target: inlineInp, bubbles: true });
  assert.equal(T.isSuperCiteSuggestOpen(), true, "compositionend in inline comment box triggers # suggest");
  assert.equal(T.getState().items[0].id, "e302");

  // Scrolling inside #cite-suggest keeps it open; scrolling stream closes it cleanly
  E.fireDoc("scroll", E.citeSuggest);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "scrolling inside #cite-suggest keeps it open");
  E.fireDoc("scroll", E.scroller);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "scrolling message stream closes floating # suggest cleanly");

  // Focusout / blur on inline comment box closes floating # suggest cleanly
  E.typeInto(inlineInp, "#暗色", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  inlineInp.blur();
  assert.equal(T.isSuperCiteSuggestOpen(), false, "blur on inline comment box closes floating # suggest cleanly");

  // 3d. Paired pals + circles enable @ button and @ autocomplete
  T.setPeersCache({
    enabled: true,
    peers: [
      { id: "sam", name: "Sam 的 Collie", note: "擅长把复杂系统讲清楚，偏好结论先行", status: "active", last_active_at: "2026-12-25T09:50:00.000Z" },
      { id: "lin", name: "Lin 的 Collie", note: "前端与交互体验专家", status: "active", last_active_at: "2026-12-25T09:30:00.000Z" },
      { id: "zhou", name: "周远的 Collie", note: "待审批申请", status: "pending_incoming", last_active_at: "2026-12-25T09:55:00.000Z" },
      { id: "old", name: "已失效狗友", note: "已撤销", status: "revoked_by_peer", last_active_at: "2026-12-25T09:59:00.000Z" },
    ],
    circles: [
      { id: "release-crew", name: "发布圈", note: "版本发版同步小组", updated_at: "2026-12-25T09:20:00.000Z" },
    ],
  });
  assert.equal(T.hasPairedPals(), true);
  assert.equal(E.refAtBtn.hidden, false, "@ button appears once >=1 paired pal exists");

  // Inline comment box stays #-only (typing @ there does not trigger @ pal menu)
  E.typeInto(inlineInp, "@sam", 4);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline comment box does not trigger @ pal menu");

  // Main composer: clicking @ button inserts @ (with leading space if needed) and opens paired pals menu
  E.superInput.value = "帮我问下";
  E.superInput.setSelectionRange(4, 4);
  E.superInput.focus();
  E.clickOn(E.refAtBtn);
  assert.equal(E.superInput.value, "帮我问下 @", "clicking @ button inserts smooth leading space + @");
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const stAt = T.getState();
  assert.equal(stAt.mode, "at");
  assert.deepEqual([...stAt.items.map((x) => x.id)], ["sam", "lin", "release-crew"], "lists only paired pals & circles (excludes pending_incoming & revoked)");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="sam"] .cs-lbl')?.textContent, "Sam 的 Collie");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="sam"] .cs-sum')?.textContent, "擅长把复杂系统讲清楚，偏好结论先行");

  // Fuzzy match by note (备注)
  E.typeInto(E.superInput, "帮我问下 @复杂系统", 10);
  assert.equal(T.getState().items.length, 1);
  assert.equal(T.getState().items[0].id, "sam", "fuzzy match by pal note works");

  // Fuzzy match by peer id
  E.typeInto(E.superInput, "好的，@lin", 7);
  assert.equal(T.getState().items[0].id, "lin", "fuzzy match by peer id after CJK comma works");

  // Email typing in main composer NEVER triggers even with paired pals!
  E.typeInto(E.superInput, "发给 a@sam.com", 12);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "email a@sam.com must never trigger @ menu");

  // Keyboard Tab picks pal and inserts @名称 + space without submitting form
  const mainSubmitsBefore = E.getSubmitCount();
  E.typeInto(E.superInput, "帮我同步 @sam", 9);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const evAtTab = E.keydownOn(E.superInput, "Tab");
  assert.equal(evAtTab.defaultPrevented, true);
  assert.equal(E.getSubmitCount(), mainSubmitsBefore);
  assert.equal(E.superInput.value, "帮我同步 @Sam 的 Collie ", "Tab inserts @名称 with trailing space");
  assert.equal(T.isSuperCiteSuggestOpen(), false);

  // Removing all paired pals immediately hides @ button again
  T.setPeersCache({ enabled: true, peers: [] });
  assert.equal(E.refAtBtn.hidden, true, "@ button hides again when paired pals drop to 0");
}

console.log("COMPOSER_HASH_AT_REF_TEST_OK");
`

	out, err := runNodeScript(t, "", script, appJSPath, appCSSPath)
	if err != nil {
		t.Fatalf("composer hash/at ref test failed: %v\n%s", err, string(out))
	}
}
