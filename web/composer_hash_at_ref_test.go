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
assert.equal(demoJsSrc.includes("reconcileFloatingRefSuggest"), true, "docs/demo/app.js must include reconcileFloatingRefSuggest");
assert.equal(demoI18nSrc === i18nSrc, true, "docs/demo/i18n.js must match web/i18n.js");
for (const k of ["collie.citeSecTopics", "collie.citeSecMessages", "collie.citeSecCircles", "collie.citeSecPals", "collie.atSuggestAria", "collie.refHashTip", "collie.refAtTip"]) {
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
  let mockPeersResponse = { enabled: true, peers: [], summary: { total: 0, active: 0, paused: 0, enabled: true } };
  let deferPeersFetch = false;
  let pendingPeersResolvers = [];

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
        if (cur && cur.children.length === 0) cur._textOnly = (cur._textOnly || "") + decodeAttr(m[2]);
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
    const inner = node.children.length ? node.children.map(serializeNode).join("") : escAttr(node._textOnly || "");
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
      _computedStyle: null,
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
      get innerHTML() { return el.children.length ? el.children.map(serializeNode).join("") : escAttr(el._textOnly || ""); },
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
      querySelector(sel) {
        if (String(sel || "").trim().startsWith(":scope >")) {
          const rest = String(sel).trim().replace(/^:scope\s*>\s*/, "");
          return el.children.find((c) => matchesSimple(c, rest)) || null;
        }
        return walk(el, (n) => matchesSimple(n, sel));
      },
      querySelectorAll(sel) {
        if (String(sel || "").trim().startsWith(":scope >")) {
          const rest = String(sel).trim().replace(/^:scope\s*>\s*/, "");
          return el.children.filter((c) => matchesSimple(c, rest));
        }
        return collect(el, (n) => matchesSimple(n, sel));
      },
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
  const sidebarScroller = makeEl("sidebar-scroller", "DIV");
  body.appendChild(sidebarScroller);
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
    getComputedStyle: (el) => ({
      boxSizing: "border-box", fontFamily: "sans-serif", fontSize: "14px", fontWeight: "400", fontStyle: "normal",
      letterSpacing: "normal", paddingTop: "12px", paddingRight: "16px", paddingBottom: "4px", paddingLeft: "16px",
      borderTopWidth: "0px", borderRightWidth: "0px", borderBottomWidth: "0px", borderLeftWidth: "0px", borderStyle: "none",
      lineHeight: "21px", textIndent: "0px", wordBreak: "normal", overflowWrap: "break-word", whiteSpace: "pre-wrap",
      minHeight: "44px", visibility: "visible", display: "block", opacity: "1",
      ...(el?._computedStyle || {}),
      getPropertyValue: () => "",
    }),
    requestAnimationFrame(fn) { const id = rafSeq++; rafQueue.push({ id, fn }); return id; },
    cancelAnimationFrame(id) { rafQueue = rafQueue.filter((r) => r.id !== id); },
    setTimeout(fn, ms = 0) { const id = timerSeq++; timers.set(id, { fn, at: fakeNow + Math.max(0, Number(ms) || 0) }); return id; },
    clearTimeout(id) { timers.delete(id); },
    setInterval() { return timerSeq++; },
    clearInterval() {},
    fetch: async (url, init = {}) => {
      const u = String(url);
      apiCalls.push({ url: u, method: init.method || (init.body ? "POST" : "GET"), body: init.body });
      if (u.startsWith("/api/super/peers")) {
        const makeResp = (data) => ({
          ok: true, status: 200,
          headers: { get: () => "application/json" },
          json: async () => data, text: async () => JSON.stringify(data),
        });
        if (deferPeersFetch) {
          return await new Promise((resolve) => {
            pendingPeersResolvers.push(() => resolve(makeResp(mockPeersResponse)));
          });
        }
        return makeResp(mockPeersResponse);
      }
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
    "    renderSuper: (o) => renderSuper(o),",
    "    showLogin: () => showLogin(),",
    "    seedAllPeerCaches: (pr) => { superPeersCache = pr; peersPayload = pr; autoCache.integrations = { intData: null, peersData: pr }; syncComposerRefButtons(); },",
    "    getPeerCaches: () => ({ superPeersCache, peersPayload, autoPeers: autoCache.integrations?.peersData || null }),",
    "    setProgrammaticScrollUntil: (ts) => { programmaticScrollUntil = ts; },",
    "    openInlineComment: (id) => { openInlineDecisionId = id; renderSuper({ force: true }); },",
    "    clearInlineComment: () => { openInlineDecisionId = null; renderSuper({ force: true }); },",
    "    toggleInlineComment: (id) => toggleInlineComment(id),",
    "    getOpenInlineId: () => openInlineDecisionId,",
    "    md: (s, o) => md(s, o),",
    "    parseUserParts: (s) => parseUserParts(s),",
    "    extractHashCiteTrigger: (v, s, e) => extractHashCiteTrigger(v, s, e),",
    "    extractAtPalTrigger: (v, s, e) => extractAtPalTrigger(v, s, e),",
    "    insertAtPalTokenIntoValue: (v, s, e, n) => insertAtPalTokenIntoValue(v, s, e, n),",
    "    rankTopicCiteCandidates: (q, o) => rankTopicCiteCandidates(q, o),",
    "    rankPalCandidates: (p, q, o) => rankPalCandidates(p, q, o),",
    "    hasPairedPals: () => hasPairedPals(),",
    "    isSuperCiteSuggestOpen: () => isSuperCiteSuggestOpen(),",
    "    getState: () => ({",
    "      open: citeSuggestState.open, mode: citeSuggestState.mode, floating: citeSuggestState.floating,",
    "      topicCount: citeSuggestState.topicCount, circleCount: citeSuggestState.circleCount, activeIdx: citeSuggestState.activeIdx,",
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
  async function flushMicrotasks() {
    for (let i = 0; i < 12; i++) await Promise.resolve();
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
      const stepEv = { ...ev, bubbles: false };
      cur.dispatchEvent(stepEv);
      if (stepEv.defaultPrevented) ev.defaultPrevented = true;
      if (stepEv.propagationStopped) ev.propagationStopped = true;
      if (stepEv.immediateStopped) ev.immediateStopped = true;
      if (ev.propagationStopped) break;
      cur = cur.parentElement;
    }
    if (!ev.propagationStopped) {
      for (const fn of (docListeners.get("click") || []).slice()) fn(ev);
    }
    return ev;
  }
  function mousedownOn(target) {
    const ev = {
      type: "mousedown", target, button: 0, bubbles: true,
      defaultPrevented: false, propagationStopped: false, immediateStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      stopImmediatePropagation() { this.immediateStopped = true; this.propagationStopped = true; },
    };
    target.dispatchEvent(ev);
    return ev;
  }
  function pointermoveOn(target, extra = {}) {
    const ev = {
      type: "pointermove", target, pointerType: "mouse", bubbles: true,
      defaultPrevented: false, propagationStopped: false, immediateStopped: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
      stopImmediatePropagation() { this.immediateStopped = true; this.propagationStopped = true; },
      ...extra,
    };
    let cur = target;
    while (cur && !ev.propagationStopped) {
      const stepEv = { ...ev, bubbles: false };
      cur.dispatchEvent(stepEv);
      if (stepEv.propagationStopped) ev.propagationStopped = true;
      cur = cur.parentElement;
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
  function fireVV(type) {
    for (const fn of (vvListeners.get(type) || []).slice()) fn({ type });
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
    T: ctx.__T, ctx, document, body, vCollie, scroller, sidebarScroller, superThread, superComposer, superInput,
    citeSuggest, citeSuggestWrap, refHashBtn, refAtBtn, superJump, visualViewport,
    apiCalls, flushRAF, flushMicrotasks, clickOn, mousedownOn, pointermoveOn, fireDoc, fireVV, typeInto, keydownOn, makeEl,
    setMockPeers: (data) => { mockPeersResponse = data; },
    setDeferPeersFetch: (v) => { deferPeersFetch = !!v; },
    resolveDeferredPeers: async () => {
      const list = pendingPeersResolvers.splice(0);
      for (const fn of list) fn();
      await flushMicrotasks();
    },
    getSubmitCount: () => submitCount,
    getInlineSubmitCount: () => inlineSubmitCount,
    advanceNow: (ms) => { fakeNow += ms; },
    getNow: () => fakeNow,
  };
}

(async () => {
// ─── 2. Pure @ / # trigger anti-false-trigger, JSDoc, caret mid-word & leading-@ strip ───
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

  // Emails, JSDoc, code annotations & caret mid-word MUST NOT trigger
  assert.equal(T.extractAtPalTrigger("a@b.com", 7), null, "email a@b.com must not trigger");
  assert.equal(T.extractAtPalTrigger("a@b", 3), null, "mid-word a@b must not trigger");
  assert.equal(T.extractAtPalTrigger("foo.bar@example.com", 19), null, "dotted email must not trigger");
  assert.equal(T.extractAtPalTrigger("user.@example", 13), null, "dot immediately before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("user-@host", 10), null, "hyphen before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("npm/@scope", 10), null, "slash before @ must not trigger");
  assert.equal(T.extractAtPalTrigger("{@link Foo}", 6), null, "JSDoc {@link} must not trigger");
  assert.equal(T.extractAtPalTrigger("看下 {@see", 8), null, "JSDoc {@see must not trigger");
  assert.equal(T.extractAtPalTrigger("@@sam", 5), null, "double @@ must not trigger");
  assert.equal(T.extractAtPalTrigger("@ ", 2), null, "space after @ must dismiss");
  assert.equal(T.extractAtPalTrigger("@\n", 2), null, "newline after @ must dismiss");
  assert.equal(T.extractAtPalTrigger("\x60@Override", 10), null, "inline backtick code annotation must not trigger");
  assert.equal(T.extractAtPalTrigger("看下 \x60@", 5), null, "bare @ inside inline backtick must not trigger");
  assert.equal(T.extractAtPalTrigger("\x60\x60\x60java\n@Override", 17), null, "fenced code block annotation must not trigger");
  assert.equal(T.extractAtPalTrigger("@click()", 8), null, "code call syntax must not trigger");
  assert.equal(T.extractAtPalTrigger("@sam", 1, 3), null, "non-collapsed selection must not trigger");

  // P2-2: Caret moved back immediately before existing word chars suppresses popup
  assert.equal(T.extractAtPalTrigger("问下 @Sam", 4), null, "caret at @|Sam must suppress");
  assert.equal(T.extractAtPalTrigger("问下 @Sam", 5), null, "caret at @S|am must suppress");
  assert.equal(T.extractHashCiteTrigger("看下 #发版", 4), null, "caret at #|发版 must suppress");
  assert.equal(T.extractHashCiteTrigger("看下 #发版", 5), null, "caret at #发|版 must suppress");
  // End of token followed by punctuation or space still triggers cleanly
  assert.deepEqual({ ...T.extractAtPalTrigger("问下 @Sam，看下", 7) }, { start: 3, end: 7, query: "Sam" });
  assert.deepEqual({ ...T.extractHashCiteTrigger("看下 #发版，再看", 6) }, { start: 3, end: 6, query: "发版" });

  // P2-2: Strip leading @ when inserting pal name to avoid @@
  assert.equal(T.insertAtPalTokenIntoValue("找 @a", 2, 4, "@Alice").value, "找 @Alice ", "strips single leading @");
  assert.equal(T.insertAtPalTokenIntoValue("找 @b", 2, 4, "@@Bob").value, "找 @Bob ", "strips repeated leading @");
}

// ─── 3. End-to-end: # topics + threads priority, XSS/fallback, toggle button, inline comment floating, REST peers_summary sync ───
{
  const E = createEnv({ lang: "zh" });
  const { T } = E;

  const entries = [
    { id: "e301", role: "user", at: "2026-12-25T08:00:00.000Z", topic: "订单分页测试", text: "订单接口分页测试偶发失败" },
    { id: "e302", role: "collie", at: "2026-12-25T08:05:00.000Z", topic: "订单分页测试", text: "已定位是同秒 created_at 排序不稳定，补了 id DESC 第二排序键。" },
    { id: "e303", role: "user", at: "2026-12-25T08:15:00.000Z", topic: "首页首屏性能", text: "手机端首屏加载偏慢" },
    { id: "e304", role: "collie", at: "2026-12-25T08:20:00.000Z", topic: "首页首屏性能", text: "已开启图片懒加载，首屏体积减少 30%。" },
    { id: "e305", role: "collie", at: "2026-12-25T08:30:00.000Z", topic: "v1.4 发布说明", text: "发布说明草稿好了，需要你确认 2 项升级提示。", options: ["直接发", "先看一眼"] },
    { id: "e306", role: "collie", at: "2026-12-25T08:40:00.000Z", topic: "PR [37] (iOS) <img src=x onerror=alert(1)>", text: "复合游标单测已补齐。" },
    { id: "e307", role: "collie", at: "2026-12-25T08:50:00.000Z", topic: "暗色主题验收", text: "暗色模式边框对比度已通过验收。" },
    { id: "e308", role: "collie", at: "2026-12-25T08:55:00.000Z", topic: "已归档旧话题", text: "旧任务已经关单归档。" },
  ];
  const topics = [
    { root_id: "e301", latest_id: "e302", latest_at: "2026-12-25T08:05:00.000Z", topic: "订单分页测试", title: "订单分页测试", preview: "补了 id DESC 第二排序键", active_workers: ["fix-flaky"], total_count: 2 },
    { root_id: "e303", latest_id: "e304", latest_at: "2026-12-25T08:20:00.000Z", topic: "首页首屏性能", title: "首页首屏性能", preview: "首屏体积减少 30%", total_count: 2 },
    { root_id: "e305", latest_id: "e305", latest_at: "2026-12-25T08:30:00.000Z", topic: "v1.4 发布说明", title: "v1.4 发布说明", preview: "需要确认 2 项升级提示", pending_kind: "opt", pending_ids: ["e305"], total_count: 1 },
    // Empty latest_id fallback to root_id + special brackets & XSS payload in title
    { root_id: "e306", latest_id: "", latest_at: "2026-12-25T08:40:00.000Z", topic: "PR [37] (iOS) <img src=x onerror=alert(1)>", title: "PR [37] (iOS) <img src=x onerror=alert(1)>", preview: "复合游标单测已补齐", total_count: 1 },
    { root_id: "e308", latest_id: "e308", latest_at: "2026-12-25T08:55:00.000Z", topic: "已归档旧话题", title: "已归档旧话题", closed: true, total_count: 1 },
  ];
  // 14-day cold thread with a newer timestamp must still rank below active sup.topics on bare #
  const coldThreads = [
    { root_id: "e307", latest_id: "e307", latest_at: "2026-12-25T09:59:00.000Z", topic: "历史冷话题", title: "历史冷话题", preview: "14天前冷对话", total_count: 2 },
  ];

  T.setView("collie");
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    threads: coldThreads,
    peers_summary: { total: 1, active: 0, paused: 0, pending_incoming: 1, enabled: true },
  }, { force: true });
  E.flushRAF();

  // 3a. With 0 paired pals (only pending_incoming): @ icon stays hidden & typing @ never opens popup
  assert.equal(T.hasPairedPals(), false, "pending_incoming alone is not a paired pal");
  assert.equal(E.refAtBtn.hidden, true, "@ button must stay hidden when 0 paired pals");
  assert.equal(E.refHashBtn.hidden, false, "# button stays visible");
  const callsBeforeAt = E.apiCalls.length;
  E.typeInto(E.superInput, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "@ must NOT open popup when 0 paired pals");
  assert.equal(E.apiCalls.length, callsBeforeAt, "0-pal @ must fire zero network requests");

  // 3b. P1-1 & P2-3: Clicking # button opens menu; active worker topic ranks #1 above newer cold thread;
  // second click on # button (including with non-empty filter!) toggles closed without inserting extra ' #'
  E.superInput.value = "请结合前文";
  E.superInput.setSelectionRange(5, 5);
  E.superInput.focus();
  E.clickOn(E.refHashBtn);
  assert.equal(E.superInput.value, "请结合前文 #");
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const stHash = T.getState();
  assert.equal(stHash.topicCount, 4, "bare # caps active topics at 4");
  assert.equal(stHash.items[0].id, "e302", "live active_workers topic ranks #1 on bare #");
  assert.equal(stHash.items.slice(0, stHash.topicCount).some((x) => x.label === "历史冷话题"), false, "4 active sup.topics beat newer cold sup.threads on bare #");
  assert.equal(stHash.items.slice(0, stHash.topicCount).some((x) => x.label.includes("已归档")), false, "closed topic excluded");

  // P2-1: mousedown on section header or whitespace prevents blur
  const secEl = E.citeSuggest.querySelector(".cite-suggest-sec");
  assert.equal(Boolean(secEl), true);
  assert.equal(E.mousedownOn(secEl).defaultPrevented, true, "mousedown on section header calls preventDefault");
  assert.equal(E.mousedownOn(E.citeSuggest).defaultPrevented, true, "mousedown on popup padding calls preventDefault");

  // P1-1: Second click on # while open with NON-EMPTY filter toggles closed without inserting ' #'
  E.typeInto(E.superInput, "请结合前文 #分页", 9);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  E.clickOn(E.refHashBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "second click on # toggles menu closed");
  assert.equal(E.superInput.value, "请结合前文 #分页", "toggling closed must NOT append extra ' #'");
  // Third click reopens cleanly at existing '#分页' without appending ' #'
  E.clickOn(E.refHashBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "clicking # on closed existing #分页 reopens cleanly");
  assert.equal(E.superInput.value, "请结合前文 #分页");

  // P2-4: Topic with ], (, XSS <img ...> and empty latest_id falls back to root_id e306 and escapes cleanly
  E.typeInto(E.superInput, "看下 #PR37", 8);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const xssItem = T.getState().items[0];
  assert.equal(xssItem.kind, "topic");
  assert.equal(xssItem.id, "e306", "empty latest_id falls back to root_id e306");
  assert.equal(E.citeSuggest.innerHTML.includes("<img"), false, "rendered option escapes raw HTML/XSS tags");
  // Real mouse click selection (mousedown + click)
  const firstBtn = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-idx="0"]');
  assert.equal(E.mousedownOn(firstBtn).defaultPrevented, true);
  E.clickOn(firstBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "mouse click selects option and closes menu");
  assert.equal(E.superInput.value.includes("](#e306) "), true, "mouse click inserts fallback root_id anchor: " + E.superInput.value);
  assert.equal(/[\[\]]/.test(E.superInput.value.slice(E.superInput.value.indexOf("[") + 1, E.superInput.value.indexOf("](#e306)"))), false, "sanitized label contains no raw brackets");
  assert.equal(T.md(E.superInput.value).includes('a class="cite-pill"'), true, "inserted sanitized topic renders as .cite-pill");
  assert.equal(T.md(E.superInput.value).includes("<img"), false, "md() output contains zero raw XSS <img>");

  // 3c. Inline comment box: # floating reuse, P1-3 scroll/viewport/unmount/today-view & P1-4 super-jump/short-screen
  T.openInlineComment("e304");
  E.flushRAF();
  const inlineForm = E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e304"]');
  assert.equal(Boolean(inlineForm), true);
  assert.equal(inlineForm.querySelector(".composer-ref-btn"), null, "inline comment form adds no ref buttons");
  const inlineInp = inlineForm.querySelector('[data-inline-input="e304"]');

  // P1-4: #super-jump hidden under .is-inline-focus (no .has-lock-new) MUST NOT shrink safeBottom
  E.vCollie.classList.add("is-inline-focus");
  E.superJump.hidden = false;
  E.superJump.classList.remove("has-lock-new");
  E.superJump._rect = { top: 430, bottom: 464, left: 600, right: 640, width: 40, height: 34 };
  inlineForm._rect = { top: 200, bottom: 240, left: 300, right: 860, width: 560, height: 40 };
  inlineInp.focus();
  E.typeInto(inlineInp, "补充下 #", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(E.citeSuggest.dataset.placement, "bottom", "invisible #super-jump under inline-focus must NOT block downward expansion");
  const maxHWithoutJump = parseInt(E.citeSuggest.style.maxHeight, 10);
  assert.equal(maxHWithoutJump >= 250, true, "full downward space available when #super-jump is hidden (" + maxHWithoutJump + ")");

  // When #super-jump IS visibly shown (.has-lock-new), safeBottom respects #super-jump and flips/clamps cleanly
  E.superJump.classList.add("has-lock-new");
  E.superJump._computedStyle = { visibility: "visible", opacity: "1", display: "grid" };
  E.typeInto(inlineInp, "补充下 #首屏", 7);
  const popBottomWithJump = parseInt(E.citeSuggest.style.top, 10) + parseInt(E.citeSuggest.style.maxHeight, 10);
  if (E.citeSuggest.dataset.placement === "bottom") {
    assert.equal(popBottomWithJump <= 430, true, "visible .has-lock-new #super-jump shrinks safeBottom (" + popBottomWithJump + " <= 430)");
  }
  E.superJump.hidden = true;
  E.superJump.classList.remove("has-lock-new");

  // P1-4: Short screen / soft keyboard: availH >= 44 and NEVER overlaps inline textarea
  E.visualViewport.height = 220;
  inlineForm._rect = { top: 120, bottom: 156, left: 16, right: 374, width: 358, height: 36 };
  E.typeInto(inlineInp, "补充下 #", 5);
  const shortAvailH = parseInt(E.citeSuggest.style.maxHeight, 10);
  const shortTop = parseInt(E.citeSuggest.style.top, 10);
  assert.equal(shortAvailH >= 44 && shortAvailH <= 62, true, "short-screen availH clamped to real clearance (" + shortAvailH + ")");
  if (E.citeSuggest.dataset.placement === "top") {
    assert.equal(shortTop + shortAvailH <= 114, true, "upward floating popup never overlaps inline textarea");
  } else {
    assert.equal(shortTop >= 162, true, "downward floating popup never overlaps inline textarea");
  }
  // P1-3: visualViewport scroll repositions floating menu cleanly
  E.visualViewport.offsetTop = 20;
  E.fireVV("scroll");
  assert.equal(T.isSuperCiteSuggestOpen(), true, "visualViewport scroll keeps floating menu open and repositions");
  E.visualViewport.offsetTop = 0;
  E.visualViewport.height = 900;

  // P1-3: Inline textarea self-scroll & unrelated sibling scroll MUST NOT close floating menu
  inlineForm._rect = { top: 200, bottom: 240, left: 300, right: 860, width: 560, height: 40 };
  E.typeInto(inlineInp, "补充下 #", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  E.fireDoc("scroll", inlineInp);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "inline textarea internal scroll must NOT close floating menu");
  E.fireDoc("scroll", E.sidebarScroller);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "unrelated sibling scroll must NOT close floating menu");
  // Programmatic scroll on ancestor scroller repositions instead of closing
  T.setProgrammaticScrollUntil(E.getNow() + 240);
  inlineForm._rect = { top: 260, bottom: 300, left: 300, right: 860, width: 560, height: 40 };
  E.fireDoc("scroll", E.scroller);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "programmatic scroll keeps floating menu open");
  assert.equal(parseInt(E.citeSuggest.style.top, 10) >= 300 || E.citeSuggest.dataset.placement === "top", true, "programmatic scroll repositions to updated anchor rect");
  // User scroll on ancestor scroller cleanly closes floating menu
  T.setProgrammaticScrollUntil(0);
  E.fireDoc("scroll", E.scroller);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "user scroll on ancestor scroller closes floating menu");

  // P1-3: Unmounting inline box via renderSuper auto-closes floating menu
  E.typeInto(inlineInp, "补充下 #分页", 7);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  T.clearInlineComment();
  E.flushRAF();
  assert.equal(inlineForm.isConnected, false, "inline anchor was actually unmounted from DOM");
  assert.equal(T.isSuperCiteSuggestOpen(), false, "unmounting inline anchor during renderSuper auto-closes floating menu");
  assert.equal(E.citeSuggest.parentElement, E.citeSuggestWrap);

  // P1-3: Switching host to .is-today-view auto-closes floating menu (forward-compat for Today view)
  T.openInlineComment("e304");
  E.flushRAF();
  const inlineInp2 = E.superThread.querySelector('[data-inline-input="e304"]');
  E.typeInto(inlineInp2, "#分页", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  E.vCollie.classList.add("is-today-view");
  T.renderSuper({ force: true });
  assert.equal(T.isSuperCiteSuggestOpen(), false, "#v-collie.is-today-view auto-closes floating menu cleanly");
  E.typeInto(inlineInp2, "#首屏", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "refuses to open floating menu while host is in .is-today-view");
  E.vCollie.classList.remove("is-today-view");

  // P1-3: toggleInlineComment closes floating menu cleanly
  E.typeInto(inlineInp2, "#首屏", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  T.toggleInlineComment("e304");
  assert.equal(T.isSuperCiteSuggestOpen(), false, "toggleInlineComment closes floating menu");

  // 3d. P1-2 & P2-2: Real REST applyLiveSuper peers_summary pairing/unpairing chain (NO cache bypass!)
  // Seed stale cache entries across all 3 stores first to verify peers_summary change purges all 3
  T.seedAllPeerCaches({ enabled: true, peers: [{ id: "stale", name: "旧缓存狗友", status: "active" }] });
  assert.equal(T.hasPairedPals(), false, "peers_summary active+paused===0 immediately forces hasPairedPals()=false even with stale cache");
  assert.equal(E.refAtBtn.hidden, true);

  // Pair 3 pals (including 2 duplicate-name pals with empty notes & 1 pal whose name starts with @)
  E.setMockPeers({
    enabled: true,
    summary: { total: 4, active: 3, paused: 0, pending_incoming: 1, enabled: true },
    peers: [
      { id: "sam", name: "@Sam 的 Collie", note: "擅长把复杂系统讲清楚", status: "active", last_active_at: "2026-12-25T09:50:00.000Z" },
      { id: "pal-east", name: "小牧", note: "", status: "active", last_active_at: "2026-12-25T09:40:00.000Z" },
      { id: "pal-west", name: "小牧", note: "", status: "active", last_active_at: "2026-12-25T09:30:00.000Z" },
      { id: "zhou", name: "周远的 Collie", note: "待审批", status: "pending_incoming", last_active_at: "2026-12-25T09:55:00.000Z" },
    ],
  });
  const peerFetchBefore = E.apiCalls.filter((c) => c.url.startsWith("/api/super/peers")).length;
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 4, active: 3, paused: 0, pending_incoming: 1, enabled: true },
  }, { force: true });
  await E.flushMicrotasks();
  const peerFetchAfter = E.apiCalls.filter((c) => c.url.startsWith("/api/super/peers")).length;
  assert.equal(peerFetchAfter > peerFetchBefore, true, "peers_summary change in receiveSuperSnapshot triggers force /api/super/peers refetch");
  assert.equal(T.hasPairedPals(), true);
  assert.equal(E.refAtBtn.hidden, false, "@ button becomes visible via real peers_summary + fetch chain");

  // Click @ button -> opens paired pals, verifies dup-name id disambiguation & leading-@ strip on click
  E.superInput.value = "请同步给";
  E.superInput.setSelectionRange(4, 4);
  E.superInput.focus();
  E.clickOn(E.refAtBtn);
  assert.equal(E.superInput.value, "请同步给 @");
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const stAt = T.getState();
  assert.deepEqual([...stAt.items.map((x) => x.id)], ["sam", "pal-east", "pal-west"], "excludes pending_incoming and stale cache");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="pal-east"] .cs-sum')?.textContent, "pal-east", "duplicate-name pal without note displays id to disambiguate");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="pal-west"] .cs-sum')?.textContent, "pal-west");

  // P1-1: Second click on @ with non-empty query toggles closed without appending ' @'
  E.typeInto(E.superInput, "请同步给 @sam", 9);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  E.clickOn(E.refAtBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "second click on @ toggles menu closed");
  assert.equal(E.superInput.value, "请同步给 @sam", "toggling @ closed does not append extra ' @'");

  // Reopen & click Sam -> strips leading @ from "@Sam 的 Collie" -> "@Sam 的 Collie " (no @@!)
  E.clickOn(E.refAtBtn);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const samBtn = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="sam"]');
  E.mousedownOn(samBtn);
  E.clickOn(samBtn);
  assert.equal(E.superInput.value, "请同步给 @Sam 的 Collie ", "clicking pal with leading-@ name avoids @@");
  assert.equal(T.isSuperCiteSuggestOpen(), false);

  // P1-2: Dynamic unpairing via peers_summary -> active:0, paused:0 immediately clears all 3 caches & hides @ BEFORE refetch resolves!
  E.setDeferPeersFetch(true);
  E.setMockPeers({ enabled: true, peers: [], summary: { total: 0, active: 0, paused: 0, enabled: true } });
  // Ensure all 3 caches are populated right before unpair
  T.seedAllPeerCaches({ enabled: true, peers: [{ id: "sam", name: "Sam 的 Collie", status: "active" }] });
  E.typeInto(E.superInput, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 0, active: 0, paused: 0, enabled: true },
  }, { force: true });
  // Immediately (while fetch is still deferred/in-flight): all 3 caches cleared, @ hidden, open @ menu closed!
  const cachesAfterUnpair = T.getPeerCaches();
  assert.equal(cachesAfterUnpair.superPeersCache, null, "superPeersCache cleared on peers_summary change");
  assert.equal(cachesAfterUnpair.peersPayload, null, "peersPayload cleared on peers_summary change");
  assert.equal(cachesAfterUnpair.autoPeers, null, "autoCache.integrations.peersData cleared on peers_summary change");
  assert.equal(T.hasPairedPals(), false, "hasPairedPals() immediately returns false when active+paused===0");
  assert.equal(E.refAtBtn.hidden, true, "@ button hides immediately on unpair");
  assert.equal(T.isSuperCiteSuggestOpen(), false, "open @ menu closes immediately on unpair");
  await E.resolveDeferredPeers();
  E.setDeferPeersFetch(false);

  // P1-2: showLogin() also clears all 3 peer caches cleanly
  T.seedAllPeerCaches({ enabled: true, peers: [{ id: "sam", name: "Sam 的 Collie", status: "active" }] });
  T.showLogin();
  const cachesAfterLogin = T.getPeerCaches();
  assert.equal(cachesAfterLogin.superPeersCache, null, "showLogin clears superPeersCache");
  assert.equal(cachesAfterLogin.peersPayload, null, "showLogin clears peersPayload");
  assert.equal(cachesAfterLogin.autoPeers, null, "showLogin clears autoCache.integrations.peersData");
  assert.equal(E.refAtBtn.hidden, true, "showLogin hides @ button");
}

// ─── 4. Inline comment @ mention parity: silence, filter, disambig, keys, Esc, anti-false-trigger, # <-> @ switch, submit ───
{
  const E = createEnv({ lang: "zh" });
  const { T } = E;
  const entries = [
    { id: "e401", role: "user", text: "检查下首屏加载性能", at: "2026-12-25T10:00:00.000Z" },
    { id: "e402", role: "collie", text: "首屏加载已优化完成", at: "2026-12-25T10:01:00.000Z" },
    { id: "e403", role: "user", text: "还有分页延迟问题", at: "2026-12-25T10:02:00.000Z" },
  ];
  const topics = [
    { root_id: "e401", latest_id: "e402", topic: "首屏性能", preview: "首屏加载已优化完成", latest_at: "2026-12-25T10:01:00.000Z" },
  ];

  // 4a. 0 paired pals -> inline @ stays completely silent & fires 0 network requests
  T.setView("collie");
  E.setMockPeers({ enabled: true, peers: [], summary: { total: 0, active: 0, paused: 0, enabled: true } });
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 0, active: 0, paused: 0, enabled: true },
  }, { force: true });
  E.flushRAF();
  T.openInlineComment("e402");
  E.flushRAF();
  const inlineForm0 = E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e402"]');
  assert.equal(Boolean(inlineForm0), true, "inline comment form opened");
  assert.equal(inlineForm0.querySelector(".composer-ref-btn"), null, "inline comment form keeps minimal toolbar with no ref buttons");
  const inlineInp0 = inlineForm0.querySelector('[data-inline-input="e402"]');
  inlineForm0._rect = { top: 220, bottom: 260, left: 300, right: 860, width: 560, height: 40 };
  inlineInp0.focus();
  const zeroCallsBefore = E.apiCalls.length;
  E.typeInto(inlineInp0, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline @ must stay silent when 0 paired pals");
  assert.equal(E.apiCalls.length, zeroCallsBefore, "inline @ with 0 paired pals fires 0 network requests");

  // 4b. Pair pals (dup names + leading-@ name + pending_incoming excluded)
  E.setMockPeers({
    enabled: true,
    summary: { total: 4, active: 3, paused: 0, pending_incoming: 1, enabled: true },
    peers: [
      { id: "sam", name: "@Sam 的 Collie", note: "系统排障", status: "active", last_active_at: "2026-12-25T10:10:00.000Z" },
      { id: "pal-north", name: "小牧", note: "", status: "active", last_active_at: "2026-12-25T10:09:00.000Z" },
      { id: "pal-south", name: "小牧", note: "", status: "active", last_active_at: "2026-12-25T10:08:00.000Z" },
      { id: "wait-pal", name: "待同意狗友", note: "", status: "pending_incoming", last_active_at: "2026-12-25T10:11:00.000Z" },
    ],
  });
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 4, active: 3, paused: 0, pending_incoming: 1, enabled: true },
  }, { force: true });
  await E.flushMicrotasks();
  T.openInlineComment("e402");
  E.flushRAF();
  const inlineForm = E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e402"]');
  assert.equal(Boolean(inlineForm), true);
  assert.equal(inlineForm.querySelector(".composer-ref-btn"), null, "inline comment form still has no ref buttons");
  const inlineInp = inlineForm.querySelector('[data-inline-input="e402"]');
  inlineForm._rect = { top: 220, bottom: 260, left: 300, right: 860, width: 560, height: 40 };
  inlineInp.focus();

  // Trigger @ in inline comment -> floating popover in 'at' mode + dup-name disambiguation
  E.typeInto(inlineInp, "麻烦 @", 4);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "inline @ opens floating suggest when paired pals exist");
  assert.equal(E.citeSuggest.parentElement, E.body, "inline @ mounts floating popup on body");
  assert.equal(E.citeSuggest.classList.contains("is-floating"), true);
  assert.equal(E.citeSuggest.dataset.suggestMode, "at");
  assert.equal(inlineInp.getAttribute("aria-expanded"), "true", "inline textarea aria-expanded is true while @ popup is open");
  assert.equal(T.getState().floating, true);
  assert.equal(T.getState().topicCount, 0);
  assert.deepEqual([...T.getState().items.map((x) => x.id)], ["sam", "pal-north", "pal-south"], "excludes pending_incoming");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="pal-north"] .cs-sum')?.textContent, "pal-north");
  assert.equal(E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="pal-south"] .cs-sum')?.textContent, "pal-south");

  // 4c. Filtering + ArrowDown/ArrowUp + Enter insertion + focus retention
  E.typeInto(inlineInp, "麻烦 @小牧", 6);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.deepEqual([...T.getState().items.map((x) => x.id)], ["pal-north", "pal-south"], "filters by query");
  const downEv = E.keydownOn(inlineInp, "ArrowDown");
  assert.equal(downEv.defaultPrevented, true);
  assert.equal(T.getState().activeIdx, 1);
  const upEv = E.keydownOn(inlineInp, "ArrowUp");
  assert.equal(upEv.defaultPrevented, true);
  assert.equal(T.getState().activeIdx, 0);
  E.keydownOn(inlineInp, "ArrowDown");
  assert.equal(T.getState().activeIdx, 1);
  const inlineSubBefore = E.getInlineSubmitCount();
  const enterEv = E.keydownOn(inlineInp, "Enter");
  assert.equal(enterEv.defaultPrevented, true);
  assert.equal(E.getInlineSubmitCount(), inlineSubBefore, "Enter on @ popup must NOT submit inline comment");
  assert.equal(inlineInp.value, "麻烦 @小牧 ", "Enter inserts selected pal");
  assert.equal(T.isSuperCiteSuggestOpen(), false);
  assert.equal(E.document.activeElement, inlineInp, "keeps focus on inline textarea after Enter insert");

  // 4d. Tab insertion + leading-@ strip
  E.typeInto(inlineInp, "抄送 @sam", 7);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.deepEqual([...T.getState().items.map((x) => x.id)], ["sam"]);
  const tabEv = E.keydownOn(inlineInp, "Tab");
  assert.equal(tabEv.defaultPrevented, true);
  assert.equal(inlineInp.value, "抄送 @Sam 的 Collie ", "Tab strips leading @ to avoid @@");
  assert.equal(T.isSuperCiteSuggestOpen(), false);
  assert.equal(E.document.activeElement, inlineInp, "keeps focus on inline textarea after Tab insert");

  // 4e. Click insertion
  E.typeInto(inlineInp, "看下 @sam", 7);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const samOpt = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="sam"]');
  E.mousedownOn(samOpt);
  E.clickOn(samOpt);
  assert.equal(inlineInp.value, "看下 @Sam 的 Collie ", "click inserts pal without @@");
  assert.equal(T.isSuperCiteSuggestOpen(), false);
  assert.equal(E.document.activeElement, inlineInp, "keeps focus on inline textarea after click insert");

  // 4f. Esc ONLY closes @ popup and does NOT close inline comment box
  E.typeInto(inlineInp, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  const escEv = E.keydownOn(inlineInp, "Escape");
  assert.equal(escEv.defaultPrevented, true);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "Esc closes @ popup");
  assert.equal(inlineForm.isConnected, true, "Esc must NOT close inline comment box");
  assert.equal(E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e402"]'), inlineForm, "inline comment form remains open");

  // 4g. Dismissing @ at pos 0 does NOT suppress # at pos 0
  E.typeInto(inlineInp, "#", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "# at same position opens even after Esc dismissed @");
  assert.equal(E.citeSuggest.dataset.suggestMode, "hash");

  // 4h. Switching # <-> @ inside the same inline comment box leaves no stale state
  assert.equal(T.getState().topicCount > 0, true, "hash mode populates topicCount");
  E.typeInto(inlineInp, "#首屏 @", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().mode, "at");
  assert.equal(T.getState().topicCount, 0, "switching # -> @ resets topicCount to 0");
  assert.equal(E.citeSuggest.dataset.suggestMode, "at");
  assert.equal(T.getState().activeIdx, 0, "switching # -> @ resets activeIdx");
  E.typeInto(inlineInp, "@sam #", 6);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().mode, "hash");
  assert.equal(T.getState().topicCount > 0, true, "switching @ -> # restores topics");
  assert.equal(E.citeSuggest.dataset.suggestMode, "hash");
  assert.equal(T.getState().activeIdx, 0, "switching @ -> # resets activeIdx");

  // 4i. Emails & code annotations do NOT trigger inline @ popup
  E.typeInto(inlineInp, "a@b", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline a@b must not trigger");
  E.typeInto(inlineInp, "foo@example.com", 15);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline email must not trigger");
  E.typeInto(inlineInp, "\x60@Override", 10);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline backtick code annotation must not trigger");
  E.typeInto(inlineInp, "\x60\x60\x60java\n@Override", 17);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "fenced code block annotation must not trigger");

  // 4j. IME composition safety in inline comment
  E.typeInto(inlineInp, "@", 1, { isComposing: true });
  assert.equal(T.isSuperCiteSuggestOpen(), false, "isComposing input must not prematurely open inline @ popup");

  // 4k. Scroll & unmount cleanup for floating inline @ popup
  E.typeInto(inlineInp, "@sam", 4);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  E.fireDoc("scroll", inlineInp);
  assert.equal(T.isSuperCiteSuggestOpen(), true, "inline textarea self-scroll does not close @ popup");
  T.setProgrammaticScrollUntil(0);
  E.fireDoc("scroll", E.scroller);
  assert.equal(T.isSuperCiteSuggestOpen(), false, "ancestor user scroll closes inline @ popup");

  // 4l. Submit inline comment containing @ text does not corrupt text
  E.typeInto(inlineInp, "请 @Sam 的 Collie 帮忙看下", 20);
  const submitCallBefore = E.apiCalls.length;
  inlineForm.requestSubmit();
  await E.flushMicrotasks();
  const postCalls = E.apiCalls.slice(submitCallBefore).filter((c) => c.method === "POST");
  assert.equal(postCalls.length >= 1, true, "inline submit sends POST request");
  const bodyStr = String(postCalls[0].body || "");
  assert.equal(bodyStr.includes("@Sam 的 Collie"), true, "submitted inline comment preserves @ text intact");
  assert.equal(T.isSuperCiteSuggestOpen(), false, "inline @ popup closed on submit");
}

// ─── 5. @ Pal Circles (汪汪队) sectioned picker: hide-when-empty, two sections, SVG/subtitle, fuzzy search, cross-section keyboard/hover & insertion ───
{
  const E = createEnv({ lang: "zh" });
  const { T } = E;
  const entries = [
    { id: "e501", role: "user", text: "准备今晚发版同步", at: "2026-12-25T10:00:00.000Z" },
    { id: "e502", role: "collie", text: "已就绪", at: "2026-12-25T10:01:00.000Z" },
  ];
  const topics = [
    { root_id: "e501", latest_id: "e502", topic: "发版同步", preview: "已就绪", latest_at: "2026-12-25T10:01:00.000Z" },
  ];
  const basePeers = [
    { id: "linmu", name: "林牧的 Collie", note: "前端", status: "active", last_active_at: "2026-12-25T10:20:00.000Z" },
    { id: "zhouy", name: "周远的 Collie", note: "全栈", status: "active", last_active_at: "2026-12-25T10:18:00.000Z" },
    { id: "suqing", name: "苏晴", note: "设计", status: "active", last_active_at: "2026-12-25T10:16:00.000Z" },
    { id: "solo", name: "陈孤狼", note: "独立研究", status: "active", last_active_at: "2026-12-25T10:14:00.000Z" },
    { id: "extra4", name: "陈四的 Collie", note: "测试", status: "active", last_active_at: "2026-12-25T10:12:00.000Z" },
  ];
  const secTexts = () => [...E.citeSuggest.querySelectorAll(".cite-suggest-sec")].map((el) => el.textContent);

  // 5a. Zero circles -> single 好狗友 section only, zero squad icons, zero bloat
  T.setView("collie");
  E.setMockPeers({
    enabled: true,
    summary: { total: 5, active: 5, paused: 0, enabled: true },
    peers: basePeers,
    circles: [],
  });
  T.applyLiveSuper({
    router: { kind: "claude", status: "idle", alive: true },
    entries,
    topics,
    peers_summary: { total: 5, active: 5, paused: 0, enabled: true },
  }, { force: true });
  await E.flushMicrotasks();
  E.superInput.focus();
  E.typeInto(E.superInput, "@", 1);
  await E.flushMicrotasks();
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().circleCount, 0, "circleCount must be 0 when no circles exist");
  assert.deepEqual(secTexts(), ["好狗友"], "empty circles must keep exact single 好狗友 section");
  assert.equal(E.citeSuggest.querySelectorAll(".cs-ico-circle").length, 0, "empty circles must render zero circle icons");

  // 5b. >=1 circles -> two sections (汪汪队 above 好狗友), monochrome inline SVG, concise count + short member names
  const twoCircles = [
    {
      id: "squad-fe",
      name: "前端小队",
      topic: "ui-release",
      member_ids: ["linmu", "zhouy", "suqing"],
      member_count: 3,
      members: [
        { id: "linmu", name: "林牧的 Collie", status: "active" },
        { id: "zhouy", name: "周远的 Collie", status: "active" },
        { id: "suqing", name: "苏晴", status: "active" },
      ],
      updated_at: "2026-12-25T10:30:00.000Z",
    },
    {
      id: "squad-all",
      name: "@发版全员",
      topic: "ship-v052",
      member_ids: ["linmu", "zhouy", "suqing", "extra4"],
      member_count: 4,
      updated_at: "2026-12-25T10:25:00.000Z",
    },
  ];
  T.seedAllPeerCaches({
    enabled: true,
    summary: { total: 5, active: 5, paused: 0, enabled: true },
    peers: basePeers,
    circles: twoCircles,
  });
  E.typeInto(E.superInput, "同步给 @", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().circleCount, 2, "circleCount matches rendered circles");
  assert.deepEqual(secTexts(), ["汪汪队", "好狗友"], "ZH renders 汪汪队 above 好狗友");
  const allItems = T.getState().items;
  assert.deepEqual([...allItems.slice(0, 2).map((x) => x.kind + ":" + x.id)], ["circle:squad-fe", "circle:squad-all"], "circles appear first in order");
  assert.equal(allItems.slice(2).every((x) => x.kind === "peer"), true, "pals appear in bottom section");
  const feOpt = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="squad-fe"]');
  assert.equal(Boolean(feOpt), true);
  assert.equal(feOpt.dataset.citeKind, "circle");
  assert.equal(Boolean(feOpt.querySelector("svg.cs-ico.cs-ico-circle")), true, "circle row uses monochrome inline SVG group icon");
  assert.equal(feOpt.querySelector(".cs-sum")?.textContent, "3 位 · 林牧/周远/苏晴", "3-member circle subtitle formats count + short names cleanly");
  const allOpt = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="squad-all"]');
  assert.equal(allOpt.querySelector(".cs-sum")?.textContent, "4 位 · 林牧/周远/苏晴…", "4-member circle resolves member_ids from peers and ellipsizes after 3 short names");

  // 5c. English locale uses Squads / Pals and "{n} pals · ..." consistently
  T.setLang("en");
  E.typeInto(E.superInput, "sync @", 6);
  assert.deepEqual(secTexts(), ["Squads", "Pals"], "EN renders Squads above Pals");
  assert.equal(
    E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="squad-fe"] .cs-sum')?.textContent,
    "3 pals · 林牧/周远/苏晴",
    "EN circle subtitle uses pals unit"
  );
  T.setLang("zh");

  // 5d. Fuzzy search: circle name, circle id, member name (including 4th ellipsized member), and peer-only query
  E.typeInto(E.superInput, "@前端", 3);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().circleCount, 1);
  assert.deepEqual([...T.getState().items.map((x) => x.kind + ":" + x.id)], ["circle:squad-fe", "peer:linmu"], "name + peer note match both sections");
  assert.deepEqual(secTexts(), ["汪汪队", "好狗友"]);

  E.typeInto(E.superInput, "@squad-fe", 9);
  assert.deepEqual([...T.getState().items.map((x) => x.kind + ":" + x.id)], ["circle:squad-fe"], "circle id search matches exact circle");
  assert.deepEqual(secTexts(), ["汪汪队"], "hides 好狗友 header when only circles match");

  E.typeInto(E.superInput, "@林牧", 3);
  assert.equal(T.getState().circleCount, 2, "member name matches both circles containing 林牧");
  assert.deepEqual([...T.getState().items.map((x) => x.kind + ":" + x.id)], ["circle:squad-fe", "circle:squad-all", "peer:linmu"], "member search shows squads above matching pal");
  assert.deepEqual(secTexts(), ["汪汪队", "好狗友"]);

  E.typeInto(E.superInput, "@陈四", 3);
  assert.equal(T.getState().circleCount, 1, "search matches 4th member beyond subtitle ellipsis");
  assert.deepEqual([...T.getState().items.map((x) => x.kind + ":" + x.id)], ["circle:squad-all", "peer:extra4"]);

  E.typeInto(E.superInput, "@陈孤狼", 4);
  assert.equal(T.getState().circleCount, 0, "pal not in any squad hides 汪汪队 section");
  assert.deepEqual([...T.getState().items.map((x) => x.kind + ":" + x.id)], ["peer:solo"]);
  assert.deepEqual(secTexts(), ["好狗友"]);

  // 5e. Cross-section keyboard navigation & mouse hover (skipping section headers) + Enter/Tab/Click insertion
  E.typeInto(E.superInput, "通知 @", 4);
  assert.equal(T.getState().activeIdx, 0, "initial active item is first circle");
  assert.equal(E.superInput.getAttribute("aria-activedescendant"), "cite-suggest-opt-0");
  // ArrowDown: 0 (squad-fe) -> 1 (squad-all) -> 2 (linmu, first pal in bottom section!)
  E.keydownOn(E.superInput, "ArrowDown");
  assert.equal(T.getState().activeIdx, 1);
  E.keydownOn(E.superInput, "ArrowDown");
  assert.equal(T.getState().activeIdx, 2, "ArrowDown smoothly crosses from 汪汪队 into 好狗友 skipping section header");
  assert.equal(T.getState().items[2].kind, "peer");
  assert.equal(E.superInput.getAttribute("aria-activedescendant"), "cite-suggest-opt-2");
  // ArrowUp crosses smoothly back from first pal (2) to last circle (1)
  E.keydownOn(E.superInput, "ArrowUp");
  assert.equal(T.getState().activeIdx, 1, "ArrowUp crosses back from 好狗友 into 汪汪队");
  assert.equal(T.getState().items[1].kind, "circle");
  // ArrowUp from 0 wraps cleanly to last pal
  E.keydownOn(E.superInput, "ArrowUp");
  assert.equal(T.getState().activeIdx, 0);
  E.keydownOn(E.superInput, "ArrowUp");
  assert.equal(T.getState().activeIdx, T.getState().items.length - 1, "ArrowUp at index 0 wraps to last pal");
  // Hover on section header does NOT break activeIdx; hover on circle item updates activeIdx
  const secHeaderEl = E.citeSuggest.querySelectorAll(".cite-suggest-sec")[1];
  E.pointermoveOn(secHeaderEl);
  assert.equal(T.getState().activeIdx, T.getState().items.length - 1, "hovering section header keeps activeIdx unchanged");
  const squadAllBtn = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="squad-all"]');
  E.pointermoveOn(squadAllBtn);
  assert.equal(T.getState().activeIdx, 1, "hovering circle item updates activeIdx");
  // Enter inserts circle mention and strips leading '@' from "@发版全员" (no @@!)
  E.keydownOn(E.superInput, "Enter");
  assert.equal(E.superInput.value, "通知 @发版全员 ", "Enter inserts circle name cleanly without @@");
  assert.equal(T.isSuperCiteSuggestOpen(), false);
  assert.equal(E.document.activeElement, E.superInput);

  // Tab inserts squad-fe cleanly
  E.typeInto(E.superInput, "请 @前端", 5);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().items[0].id, "squad-fe");
  E.keydownOn(E.superInput, "Tab");
  assert.equal(E.superInput.value, "请 @前端小队 ", "Tab inserts matched squad cleanly");
  assert.equal(T.isSuperCiteSuggestOpen(), false);

  // Switching @ -> # resets circleCount cleanly
  E.typeInto(E.superInput, "@", 1);
  assert.equal(T.getState().circleCount, 2);
  E.typeInto(E.superInput, "@前端 #", 5);
  assert.equal(T.getState().mode, "hash");
  assert.equal(T.getState().circleCount, 0, "switching @ -> # resets circleCount to 0");

  // Inline comment box also gets two-section @ picker & inserts circle cleanly
  T.openInlineComment("e502");
  E.flushRAF();
  const inlineForm5 = E.superThread.querySelector('form.reply-inline.is-comment[data-inline-box="e502"]');
  const inlineInp5 = inlineForm5.querySelector('[data-inline-input="e502"]');
  inlineForm5._rect = { top: 220, bottom: 260, left: 300, right: 860, width: 560, height: 40 };
  inlineInp5.focus();
  E.typeInto(inlineInp5, "抄送 @", 4);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().circleCount, 2, "inline comment @ picker shows circles section");
  assert.deepEqual(secTexts(), ["汪汪队", "好狗友"]);
  const inlineFeOpt = E.citeSuggest.querySelector('.cite-suggest-item[data-cite-id="squad-fe"]');
  E.mousedownOn(inlineFeOpt);
  E.clickOn(inlineFeOpt);
  assert.equal(inlineInp5.value, "抄送 @前端小队 ", "clicking circle in inline comment inserts @前端小队 ");
  assert.equal(T.isSuperCiteSuggestOpen(), false);

  // Removing all circles dynamically reverts @ popup back to single 好狗友 section
  T.seedAllPeerCaches({
    enabled: true,
    summary: { total: 5, active: 5, paused: 0, enabled: true },
    peers: basePeers,
    circles: [],
  });
  E.superInput.focus();
  E.typeInto(E.superInput, "@", 1);
  assert.equal(T.isSuperCiteSuggestOpen(), true);
  assert.equal(T.getState().circleCount, 0);
  assert.deepEqual(secTexts(), ["好狗友"], "clearing circles immediately hides 汪汪队 section");
}

console.log("COMPOSER_HASH_AT_REF_TEST_OK");
})().catch((err) => { console.error(err); process.exit(1); });
`

	out, err := runNodeScript(t, "", script, appJSPath, appCSSPath)
	if err != nil {
		t.Fatalf("composer hash/at ref test failed: %v\n%s", err, string(out))
	}
}
