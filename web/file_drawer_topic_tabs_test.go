package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFileDrawerTopicTabsContractsAndBehavior(t *testing.T) {
	t.Parallel()

	// ── 1) Static HTML / CSS / i18n / Demo sync contracts ────────────────────
	indexHTMLBytes, err := rawFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read web/index.html: %v", err)
	}
	indexHTML := string(indexHTMLBytes)
	headClose := strings.Index(indexHTML, `<header class="fv-head sd-head">`)
	if headClose < 0 {
		t.Fatalf("web/index.html missing <header class=\"fv-head sd-head\">")
	}
	fvBodyIdx := strings.Index(indexHTML[headClose:], `<div class="fv-body"`)
	if fvBodyIdx < 0 {
		t.Fatalf("web/index.html missing <div class=\"fv-body\"> after .fv-head")
	}
	fvTopSlice := indexHTML[headClose : headClose+fvBodyIdx]
	if !strings.Contains(fvTopSlice, `</header>`) || !strings.Contains(fvTopSlice, `<div class="fv-tabs" id="fv-tabs" role="tablist"`) || !strings.Contains(fvTopSlice, ` hidden></div>`) {
		t.Fatalf("web/index.html must mount hidden #fv-tabs[role=tablist] directly below .fv-head inside #file-view > .sd-top")
	}

	cssBytes, err := rawFS.ReadFile("css/02-drawers-files-lightbox.css")
	if err != nil {
		t.Fatalf("read css/02-drawers-files-lightbox.css: %v", err)
	}
	cssSrc := string(cssBytes)
	tabsStart := strings.Index(cssSrc, ".fv-tabs {")
	tabsEnd := strings.Index(cssSrc, ".fv-mode-seg {")
	if tabsStart < 0 || tabsEnd <= tabsStart {
		t.Fatalf("css/02-drawers-files-lightbox.css missing .fv-tabs style block before .fv-mode-seg")
	}
	tabsCSS := cssSrc[tabsStart:tabsEnd]
	for _, want := range []string{".fv-tabs {", ".fv-tab-item", ".fv-tab {", ".fv-tab-name", ".fv-tab-x", "scrollbar-width: none", "var(--fg)", "var(--line)", "var(--st-tint"} {
		if !strings.Contains(tabsCSS, want) {
			t.Fatalf(".fv-tabs CSS missing expected rule/token %q", want)
		}
	}
	// Strip mask linear-gradient(#000, #000) alpha mask literals before checking for hardcoded theme colors.
	maskStripped := regexp.MustCompile(`linear-gradient\([^)]*\)`).ReplaceAllString(tabsCSS, "")
	if badColor := regexp.MustCompile(`(?i)(?:#[0-9a-f]{3,8}\b|rgba?\(|hsla?\()`).FindString(maskStripped); badColor != "" {
		t.Fatalf(".fv-tabs CSS must use global theme tokens with zero hardcoded colors, found %q", badColor)
	}

	demoHTML, err := os.ReadFile(filepath.Join("..", "docs", "demo", "index.html"))
	if err != nil {
		t.Fatalf("read docs/demo/index.html: %v", err)
	}
	demoAppJS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app.js: %v", err)
	}
	demoViewerJS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app-viewer.js"))
	if err != nil {
		t.Fatalf("read docs/demo/app-viewer.js: %v", err)
	}
	demoCSS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	if !strings.Contains(string(demoHTML), `id="fv-tabs"`) ||
		!strings.Contains(string(demoAppJS), "FileDrawerTabs") ||
		!strings.Contains(string(demoViewerJS), "FileDrawerTabs") ||
		!strings.Contains(string(demoCSS), ".fv-tabs") {
		t.Fatalf("docs/demo artifacts must be synced with #fv-tabs and FileDrawerTabs")
	}

	// ── 2) Runtime Node VM tests against REAL AppJS() + AppViewerJS() ────────
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available in PATH")
	}

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	viewerJSPath := filepath.Join(tmpDir, "app-viewer.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	if err := os.WriteFile(viewerJSPath, AppViewerJS(), 0o600); err != nil {
		t.Fatalf("write app-viewer.js: %v", err)
	}

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const viewerSrc = fs.readFileSync(process.argv[2], "utf8");
const i18nSrc = fs.readFileSync(process.argv[3], "utf8");
const cacheSrc = fs.readFileSync(process.argv[4], "utf8");

const idxEnd = appSrc.lastIndexOf("})();");
assert.ok(idxEnd > 0, "missing IIFE closing");
const bootNeedle = "  boot();\n";
const bootPos = appSrc.lastIndexOf(bootNeedle, idxEnd);
assert.ok(bootPos > 0, "missing boot() call");

const expose = [
  "  globalThis.__T = {",
  "    FileDrawerTabs,",
  "    getTopicTabsMap: () => _topicFileTabs,",
  "    openFile, closeFilePane, showFilePane,",
  "    commitTopicFilter, exitTopicFilter, computeReplyThreads, allKnownEntries,",
  "    setView: (v) => { view = v; },",
  "    setBooted: (v) => { booted = !!v; cachePreAuth = false; },",
  "    setSup: (s) => { sup = { ...sup, ...s }; _topicInfoCache = _topicRenderKeyCache = null; },",
  "    setState: (s) => { state = { ...state, ...s }; },",
  "    getActiveThreadRoot: () => activeThreadRoot,",
  "    setActiveThreadRoot: (r) => { activeThreadRoot = r; },",
  "    getFvCur: () => fvCur,",
  "    getDrawerReturnStack: () => drawerReturnStack,",
  "    setDrawerReturnStack: (arr) => { drawerReturnStack = arr; },",
  "    getNotesOpen: () => notesOpen,",
  "    refreshViewportSnap,",
  "    refreshAllForLang,",
  "  };",
].join("\n");

const injectedApp = appSrc.slice(0, bootPos) + expose + "\n" + appSrc.slice(idxEnd);

function makeClassList(initial = []) {
  const set = new Set(initial);
  return {
    add: (...cs) => cs.forEach((c) => c && set.add(c)),
    remove: (...cs) => cs.forEach((c) => set.delete(c)),
    toggle: (c, f) => { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); return on; },
    contains: (c) => set.has(c),
    toArray: () => [...set],
  };
}

function unescHtml(s) {
  return String(s || "")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&");
}

function parseTabBarDOM(html) {
  const items = [];
  const itemRe = /<div class="fv-tab-item([^"]*)" data-fv-tab-item="([^"]*)"><button type="button" class="fv-tab" role="tab" aria-selected="(true|false)" tabindex="(-?\d+)" data-fv-tab="([^"]*)" title="([^"]*)"><span class="fv-tab-name">([^<]*)<\/span>(?:<span class="fv-tab-dir">([^<]*)<\/span>)?<\/button><button type="button" class="fv-tab-x" tabindex="-1" data-fv-tab-close="([^"]*)" aria-label="([^"]*)" title="([^"]*)">/g;
  let m;
  while ((m = itemRe.exec(html)) !== null) {
    const key = unescHtml(m[2]);
    const item = {
      key,
      isActive: m[1].includes("is-active"),
      ariaSelected: m[3],
      tabIndex: Number(m[4]),
      title: unescHtml(m[6]),
      name: unescHtml(m[7]),
      dir: unescHtml(m[8] || ""),
      closeKey: unescHtml(m[9]),
      closeAria: unescHtml(m[10]),
      focused: false,
      scrolled: false,
    };
    const itemEl = {
      dataset: { fvTabItem: key },
      closest(sel) { return sel === "[data-fv-tab-item]" ? itemEl : null; },
    };
    const tabBtn = {
      dataset: { fvTab: key },
      get tabIndex() { return item.tabIndex; },
      set tabIndex(v) { item.tabIndex = v; },
      focus() { item.focused = true; },
      scrollIntoView() { item.scrolled = true; },
      closest(sel) {
        if (sel === "[data-fv-tab]") return tabBtn;
        if (sel === "[data-fv-tab-item]") return itemEl;
        return null;
      },
    };
    const closeBtn = {
      dataset: { fvTabClose: item.closeKey },
      closest(sel) {
        if (sel === "[data-fv-tab-close]") return closeBtn;
        if (sel === "[data-fv-tab-item]") return itemEl;
        return null;
      },
    };
    item.itemEl = itemEl;
    item.tabBtn = tabBtn;
    item.closeBtn = closeBtn;
    items.push(item);
  }
  return items;
}

function createHarness(viewportWidth = 1440) {
  let curWidth = viewportWidth;
  let nowMs = 20000;
  const bySel = new Map();
  const docListeners = new Map();
  const winListeners = new Map();
  const fetchedPaths = [];

  function makeEl(id = "", tagName = "DIV") {
    const listeners = new Map(), attrs = new Map(), styles = new Map(), sub = new Map();
    let _innerHTML = "";
    let _parsedTabs = [];
    const el = {
      id, tagName, nodeType: 1, value: "", textContent: "",
      get innerHTML() { return _innerHTML; },
      set innerHTML(v) {
        _innerHTML = String(v);
        if (id === "#fv-tabs") _parsedTabs = parseTabBarDOM(_innerHTML);
      },
      get _parsedTabs() { return _parsedTabs; },
      hidden: false, disabled: false, checked: false, open: false, inert: false, tabIndex: 0,
      className: "", title: "", href: "",
      style: {
        transform: "", opacity: "", transition: "", width: "",
        setProperty(k, v) { styles.set(k, String(v)); },
        getPropertyValue(k) { return styles.get(k) || ""; },
        removeProperty(k) { styles.delete(k); },
      },
      dataset: {}, classList: makeClassList(), children: [], selectedOptions: [], options: [],
      scrollTop: 0, scrollLeft: 0, scrollHeight: 3000, clientHeight: 700, scrollWidth: 500, clientWidth: 500,
      offsetWidth: 500, offsetHeight: 800, offsetLeft: 0, offsetParent: {}, isConnected: true,
      addEventListener(type, fn) { if (!listeners.has(type)) listeners.set(type, []); listeners.get(type).push(fn); },
      removeEventListener(type, fn) { const l = listeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
      dispatch(type, ev = {}) {
        const e = {
          type, target: el, currentTarget: el, button: 0, defaultPrevented: false,
          preventDefault() { this.defaultPrevented = true; },
          stopPropagation() {},
          composedPath: () => [el],
          ...ev,
        };
        for (const fn of [...(listeners.get(type) || [])]) fn(e);
        return e;
      },
      querySelector(sel) {
        if (id === "#fv-tabs" && sel === '.fv-tab[aria-selected="true"]') {
          const hit = _parsedTabs.find((x) => x.ariaSelected === "true");
          return hit ? hit.tabBtn : null;
        }
        if (sel === "#fv-code-src") {
          return _innerHTML.includes('id="fv-code-src"') ? makeEl("fv-code-src", "DIV") : null;
        }
        if (sel === "video" || sel === "iframe" || sel === ".csv-wrap") return null;
        if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel);
        if (!sub.has(sel)) sub.set(sel, makeEl(id + " " + sel));
        return sub.get(sel);
      },
      querySelectorAll(sel) {
        if (id === "#fv-tabs" && sel === "[data-fv-tab]") {
          return _parsedTabs.map((x) => x.tabBtn);
        }
        return [];
      },
      setAttribute(k, v) { attrs.set(k, String(v)); if (k === "href") el.href = String(v); if (k === "title") el.title = String(v); },
      getAttribute(k) { return attrs.get(k) ?? ""; },
      removeAttribute(k) { attrs.delete(k); },
      hasAttribute(k) { return attrs.has(k); },
      closest() { return null; },
      contains(node) { return node === el; },
      append(...cs) { cs.forEach((c) => c && typeof c === "object" && el.appendChild(c)); },
      appendChild(c) { c.parentNode = el; el.children.push(c); return c; },
      insertBefore(c) { c.parentNode = el; el.children.push(c); return c; },
      replaceChildren() { el.children = []; },
      remove() {}, after() {}, focus() {}, blur() {}, click() { el.dispatch("click"); },
      scrollIntoView() {}, showModal() { el.open = true; }, close() { el.open = false; },
      getBoundingClientRect() { return { top: 0, bottom: 700, left: 0, right: 500, width: 500, height: 700 }; },
    };
    return el;
  }

  function getEl(sel) {
    if (!bySel.has(sel)) {
      const el = makeEl(sel);
      el.parentElement = makeEl(sel + ":parent");
      bySel.set(sel, el);
    }
    return bySel.get(sel);
  }
  for (const sel of ["#file-view", "#file-scrim", "#fv-tabs", "#worker-drawer", "#worker-scrim", "#notes-pane", "#notes-scrim", "#login"]) {
    getEl(sel).hidden = true;
  }

  const files = new Map([
    ["~/docs/alpha.md", "# Alpha\n\nContent A\n"],
    ["~/docs/beta.md", "# Beta\n\nContent B\n"],
    ["~/docs/gamma.md", "# Gamma\n\nContent C\n"],
    ["~/docs/delta.md", "# Delta\n\nContent D\n"],
    ["~/repo-a/README.md", "# Repo A README\n"],
    ["~/repo-b/README.md", "# Repo B README\n"],
    ["~/data/metrics.csv", "col1,col2\n" + Array.from({ length: 250 }, (_, i) => "r" + i + "," + i).join("\n") + "\n"],
  ]);
  for (let i = 1; i <= 30; i++) {
    files.set("~/docs/f" + i + ".md", "# File " + i + "\n\nBody " + i + "\n");
  }

  const storage = new Map();
  const doc = {
    documentElement: makeEl("html"),
    body: makeEl("body"),
    head: makeEl("head"),
    activeElement: null,
    hidden: false,
    title: "Collie",
    hasFocus: () => true,
    createElement: (tag) => makeEl(tag, tag.toUpperCase()),
    createDocumentFragment: () => makeEl("frag", "FRAGMENT"),
    getElementById: (id) => getEl("#" + id),
    querySelector: (sel) => (sel === "dialog[open]" ? null : getEl(sel)),
    querySelectorAll: () => [],
    addEventListener(type, fn) { if (!docListeners.has(type)) docListeners.set(type, []); docListeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = docListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
  };
  doc.activeElement = doc.body;

  function matchMediaFn(q) {
    let matches = false;
    if (q === "(prefers-reduced-motion: reduce)") matches = true;
    else if (q === "(min-width: 1281px) and (hover: hover) and (pointer: fine)") matches = curWidth > 1280;
    else if (q === "(max-width: 760px)") matches = curWidth <= 760;
    else if (q === "(max-width: 1000px)") matches = curWidth <= 1000;
    else if (q === "(max-width: 1279px)") matches = curWidth < 1280;
    else if (q === "(hover: none)") matches = curWidth <= 760;
    else if (q === "(pointer: coarse)") matches = curWidth <= 760;
    return { matches, media: q, addEventListener() {}, removeEventListener() {} };
  }

  const ctx = {
    console, Math, JSON, Set, Map, WeakMap, WeakSet, RegExp, Error, Promise, URL, URLSearchParams, Object, Array, Number, String, Boolean, Buffer, Date,
    encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
    CSS: { escape: (s) => s, supports: () => false },
    Blob: class FakeBlob {
      constructor(parts = []) { this._text = parts.map((p) => String(p)).join(""); this.size = Buffer.byteLength(this._text, "utf8"); }
      async text() { return this._text; }
    },
    setTimeout: (fn) => { return 1; },
    clearTimeout() {},
    setInterval: () => 1,
    clearInterval() {},
    queueMicrotask,
    requestAnimationFrame: (fn) => { fn(nowMs); return 1; },
    cancelAnimationFrame() {},
    performance: { now: () => nowMs },
    document: doc,
    location: { hash: "#/collie", origin: "http://127.0.0.1:7788", href: "http://127.0.0.1:7788/#/collie", pathname: "/", search: "" },
    history: { state: null, pushState() {}, replaceState() {}, back() {}, go() {} },
    navigator: { language: "zh-CN", languages: ["zh-CN"], userAgent: "Mozilla/5.0" },
    localStorage: {
      getItem: (k) => (storage.has(k) ? storage.get(k) : null),
      setItem: (k, v) => storage.set(k, String(v)),
      removeItem: (k) => storage.delete(k),
    },
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    matchMedia: matchMediaFn,
    getSelection: () => ({ isCollapsed: true, toString: () => "" }),
    get innerWidth() { return curWidth; },
    get innerHeight() { return 900; },
    ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
    IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
    MutationObserver: class { observe() {} disconnect() {} },
    addEventListener(type, fn) { if (!winListeners.has(type)) winListeners.set(type, []); winListeners.get(type).push(fn); },
    removeEventListener(type, fn) { const l = winListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
    dispatchEvent() { return true; },
    Event: class { constructor(t) { this.type = t; } },
    CustomEvent: class { constructor(t, d) { this.type = t; this.detail = d?.detail; } },
    HTMLElement: class {},
    HTMLDialogElement: class {},
    AbortController: class { constructor() { this.signal = { aborted: false, addEventListener() {}, removeEventListener() {} }; } abort() { this.signal.aborted = true; } },
    fetch: async (rawUrl) => {
      const u = new URL(rawUrl, "http://127.0.0.1:7788");
      if (u.pathname === "/api/file") {
        const fp = u.searchParams.get("path") || "";
        const machine = u.searchParams.get("machine") || "";
        fetchedPaths.push({ path: fp, machine });
        const text = files.get(fp);
        if (text === undefined) {
          return {
            ok: false, status: 404, type: "basic",
            headers: { get: () => null },
            async json() { return { error: "not found" }; },
            async text() { return '{"error":"not found"}'; },
          };
        }
        const hdrs = new Map([
          ["x-file-kind", "text"],
          ["x-file-size", String(Buffer.byteLength(text, "utf8"))],
          ["x-file-path", encodeURIComponent(fp)],
          ["etag", '"et-' + fp + '"'],
        ]);
        return {
          ok: true, status: 200, type: "basic",
          headers: { get: (k) => hdrs.get(String(k).toLowerCase()) ?? null },
          async blob() { return { size: Buffer.byteLength(text, "utf8"), async text() { return text; } }; },
          async text() { return text; },
          async json() { return {}; },
        };
      }
      return { ok: true, status: 200, type: "basic", headers: { get: () => null }, async text() { return "{}"; }, async json() { return {}; } };
    },
  };
  ctx.window = ctx;
  ctx.globalThis = ctx;
  vm.createContext(ctx);

  vm.runInContext(i18nSrc, ctx);
  vm.runInContext(cacheSrc, ctx);
  vm.runInContext(injectedApp, ctx);
  vm.runInContext(viewerSrc, ctx);

  const T = ctx.__T;
  T.setView("collie");
  T.setBooted(true);
  T.setState({ machines: [{ id: "local", name: "local", local: true, online: true }, { id: "m2", name: "mac", local: false, online: true }] });
  T.setSup({
    entries: [
      { id: "e100", role: "user", text: "Topic A root", topic: "Topic A", at: "2026-12-30T10:00:00Z" },
      { id: "e101", role: "collie", text: "Reply A", reply_to: "e100", topic: "Topic A", at: "2026-12-30T10:01:00Z" },
      { id: "e200", role: "user", text: "Topic B root", topic: "Topic B", at: "2026-12-30T10:02:00Z" },
      { id: "e201", role: "collie", text: "Reply B", reply_to: "e200", topic: "Topic B", at: "2026-12-30T10:03:00Z" },
    ],
    topics: [
      { root_id: "e100", latest_id: "e101", topic: "Topic A" },
      { root_id: "e200", latest_id: "e201", topic: "Topic B" },
    ],
  });
  T.refreshViewportSnap();

  async function flush(rounds = 14) {
    for (let i = 0; i < rounds; i++) await Promise.resolve();
  }
  function setViewport(w) {
    curWidth = w;
    T.refreshViewportSnap();
  }

  return { ctx, T, getEl, fetchedPaths, flush, setViewport };
}

(async () => {
  // ── Case 1: Single file keeps #fv-tabs hidden; 2+ files show tabs, switch restores scrollTop/csv ──
  {
    const { T, getEl, fetchedPaths, flush } = createHarness(1440);
    const tabsBar = getEl("#fv-tabs");
    const fvBody = getEl("#fv-body");
    const fvPane = getEl("#file-view");
    const appEl = getEl("#app");

    assert.equal(T.FileDrawerTabs.currentScope(), "main");
    assert.equal(tabsBar.hidden, true, "0 files: #fv-tabs must stay hidden");

    await T.openFile("~/docs/alpha.md");
    await flush();
    assert.equal(fvPane.hidden, false, "drawer opens on first file");
    assert.equal(tabsBar.hidden, true, "1 file: #fv-tabs must stay strictly hidden (0 visual noise)");
    assert.equal(tabsBar.innerHTML, "", "1 file: #fv-tabs must have empty DOM");

    // Scroll alpha.md before opening 2nd file.
    fvBody.scrollTop = 260;
    fvBody.scrollLeft = 24;
    await T.openFile("~/docs/beta.md");
    await flush();
    assert.equal(tabsBar.hidden, false, "2 files: #fv-tabs must become visible");
    assert.equal(tabsBar._parsedTabs.length, 2, "2 tabs rendered");
    assert.equal(tabsBar._parsedTabs[0].name, "alpha.md");
    assert.equal(tabsBar._parsedTabs[0].ariaSelected, "false");
    assert.equal(tabsBar._parsedTabs[1].name, "beta.md");
    assert.equal(tabsBar._parsedTabs[1].ariaSelected, "true");
    assert.equal(fvBody.scrollTop, 0, "new file starts at top");

    // Deduplication: re-opening alpha.md on same machine must not create a 3rd tab.
    fvBody.scrollTop = 415;
    await T.openFile("~/docs/alpha.md");
    await flush();
    assert.equal(tabsBar._parsedTabs.length, 2, "dedupe by machine:path must not duplicate tab");
    assert.equal(tabsBar._parsedTabs[0].ariaSelected, "true");

    // Verify clicking beta.md tab restores beta's saved scrollTop (415).
    fvBody.scrollTop = 188;
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[1].tabBtn });
    await flush();
    assert.equal(T.getFvCur().path, "~/docs/beta.md");
    assert.equal(fvBody.scrollTop, 415, "tab switch must restore saved scrollTop");

    // Verify clicking alpha.md tab restores alpha's saved scrollTop (188).
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[0].tabBtn });
    await flush();
    assert.equal(T.getFvCur().path, "~/docs/alpha.md");
    assert.equal(fvBody.scrollTop, 188, "switching back must restore alpha's saved scrollTop");

    // Verify CSV viewMode + csvPage persistence across tab switch.
    await T.openFile("~/data/metrics.csv");
    await flush();
    assert.equal(tabsBar._parsedTabs.length, 3);
    T.getFvCur().viewMode = "raw";
    T.getFvCur().csvPage = 2;
    fvBody.scrollTop = 310;
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[0].tabBtn });
    await flush();
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[2].tabBtn });
    await flush();
    assert.equal(T.getFvCur().viewMode, "raw", "csvMode must be restored on tab switch");
    assert.equal(T.getFvCur().csvPage, 2, "csvPage must be restored on tab switch");
    assert.equal(fvBody.scrollTop, 310, "CSV scrollTop must be restored on tab switch");

    // Verify NO file content/blob is ever cached in _topicFileTabs!
    const mainSlot = T.getTopicTabsMap().get("main");
    for (const tab of mainSlot.tabs) {
      assert.equal("rawText" in tab, false, "must never cache file text");
      assert.equal("blob" in tab, false, "must never cache file blob");
      assert.equal("content" in tab, false, "must never cache file content");
    }

    // Verify duplicate basename disambiguation (repo-a/README.md + repo-b/README.md).
    await T.openFile("~/repo-a/README.md");
    await flush();
    await T.openFile("~/repo-b/README.md");
    await flush();
    const readmeTabs = tabsBar._parsedTabs.filter((x) => x.name === "README.md");
    assert.equal(readmeTabs.length, 2);
    assert.equal(readmeTabs[0].dir, "repo-a");
    assert.equal(readmeTabs[1].dir, "repo-b");

    // Verify closing background tab causes ZERO refetch and keeps active file untouched.
    const fetchBeforeBgClose = fetchedPaths.length;
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[0].closeBtn });
    await flush();
    assert.equal(fetchedPaths.length, fetchBeforeBgClose, "closing background tab must not refetch");
    assert.equal(T.getFvCur().path, "~/repo-b/README.md");

    // Verify keyboard navigation (ArrowLeft/Home/End/Delete) + middle-click auxclick.
    const activeTabBtn = tabsBar._parsedTabs.find((x) => x.ariaSelected === "true").tabBtn;
    tabsBar.dispatch("keydown", { key: "Home", target: activeTabBtn });
    assert.equal(tabsBar._parsedTabs[0].focused, true, "Home key moves focus to first tab");
    assert.equal(tabsBar._parsedTabs[0].tabIndex, 0, "roving tabindex updated");
    tabsBar.dispatch("auxclick", { button: 1, target: tabsBar._parsedTabs[0].itemEl });
    await flush();
    assert.equal(tabsBar._parsedTabs.length, 3, "middle click closes tab");

    // Close active tab -> neighbor activates.
    const curActiveIdx = tabsBar._parsedTabs.findIndex((x) => x.ariaSelected === "true");
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[curActiveIdx].closeBtn });
    await flush();
    assert.equal(tabsBar._parsedTabs.length, 2);

    // Close one more tab -> drops to 1 tab -> #fv-tabs hides immediately!
    tabsBar.dispatch("click", { target: tabsBar._parsedTabs[0].closeBtn });
    await flush();
    assert.equal(tabsBar.hidden, true, "dropping to 1 tab must hide #fv-tabs");
    assert.equal(appEl.classList.contains("has-file"), true, "drawer stays open with last remaining tab");

    // Closing the last remaining tab calls closeFilePane({ dismissAll: true })!
    const lastKey = mainSlot.tabs[0].key;
    T.FileDrawerTabs.closeTab("main", lastKey);
    await flush();
    assert.equal(appEl.classList.contains("has-file"), false, "closing last tab closes drawer");
    assert.equal(fvPane.hidden, true);
    assert.equal(mainSlot.tabs.length, 0);
  }

  // ── Case 2: Cross-topic switching (Main <-> Topic A <-> Topic B) & explicit close preservation ──
  {
    const { T, getEl, flush } = createHarness(1440);
    const tabsBar = getEl("#fv-tabs");
    const fvBody = getEl("#fv-body");
    const fvPane = getEl("#file-view");
    const appEl = getEl("#app");
    const info = T.computeReplyThreads(T.allKnownEntries());

    // Main opens alpha + beta, scrolls beta to 520.
    await T.openFile("~/docs/alpha.md");
    await flush();
    fvBody.scrollTop = 140;
    await T.openFile("~/docs/beta.md");
    await flush();
    fvBody.scrollTop = 520;
    assert.equal(tabsBar.hidden, false);
    assert.equal(tabsBar._parsedTabs.length, 2);

    // Switch Main -> Topic A (e100, has no tabs yet): drawer hides with preserveTabs, Main keeps open=true + scrollTop=520!
    T.commitTopicFilter("e100", "", "e101", { defaultBottom: true, immediate: true }, info, null);
    await flush();
    assert.equal(T.getActiveThreadRoot(), "e100");
    assert.equal(appEl.classList.contains("has-file"), false, "switching to topic with no tabs hides drawer");
    assert.equal(fvPane.hidden, true);
    assert.equal(tabsBar.hidden, true);
    const mainSlot = T.getTopicTabsMap().get("main");
    assert.equal(mainSlot.open, true, "preserveTabs must keep Main slot.open=true");
    assert.equal(mainSlot.tabs.length, 2, "Main tabs preserved");
    assert.equal(mainSlot.tabs[1].scrollTop, 520, "Main active tab scrollTop captured on topic exit");

    // In Topic A, open gamma + delta, scroll delta to 333.
    await T.openFile("~/docs/gamma.md");
    await flush();
    assert.equal(tabsBar.hidden, true, "Topic A has only 1 tab -> tab bar hidden");
    await T.openFile("~/docs/delta.md");
    await flush();
    fvBody.scrollTop = 333;
    assert.equal(tabsBar.hidden, false);
    assert.equal(tabsBar._parsedTabs.map((x) => x.name).join(","), "gamma.md,delta.md");

    // Switch Topic A -> Main via exitTopicFilter(): silently restores Main's beta.md @ scrollTop=520 + [alpha, beta]!
    T.exitTopicFilter({ immediate: true });
    await flush();
    assert.equal(T.getActiveThreadRoot(), null);
    assert.equal(appEl.classList.contains("has-file"), true, "returning to Main auto-reopens Main drawer");
    assert.equal(T.getFvCur().path, "~/docs/beta.md");
    assert.equal(fvBody.scrollTop, 520, "Main scrollTop restored on topic switch back");
    assert.equal(tabsBar._parsedTabs.map((x) => x.name).join(","), "alpha.md,beta.md");
    assert.equal(T.getTopicTabsMap().get("e100").tabs[1].scrollTop, 333, "Topic A scrollTop saved on exit");

    // Switch Main -> Topic A via commitTopicFilter(): silently switches to delta.md @ scrollTop=333!
    T.commitTopicFilter("e100", "", "e101", { defaultBottom: true, immediate: true }, info, null);
    await flush();
    assert.equal(T.getFvCur().path, "~/docs/delta.md");
    assert.equal(fvBody.scrollTop, 333, "Topic A scrollTop restored");
    assert.equal(tabsBar._parsedTabs.map((x) => x.name).join(","), "gamma.md,delta.md");

    // Explicitly close drawer in Topic A -> slot.open=false, tabs [gamma, delta] KEPT!
    T.closeFilePane({ dismissAll: true });
    await flush();
    assert.equal(appEl.classList.contains("has-file"), false);
    const slotA = T.getTopicTabsMap().get("e100");
    assert.equal(slotA.open, false, "explicit close sets slot.open=false");
    assert.equal(slotA.tabs.length, 2, "explicit close preserves topic tabs");

    // Switch Topic A -> Main (Main opens) -> back to Topic A (stays CLOSED because slotA.open=false!).
    T.exitTopicFilter({ immediate: true });
    await flush();
    assert.equal(appEl.classList.contains("has-file"), true);
    T.commitTopicFilter("e100", "", "e101", { defaultBottom: true, immediate: true }, info, null);
    await flush();
    assert.equal(appEl.classList.contains("has-file"), false, "explicitly closed topic must stay closed when returning");
    assert.equal(slotA.tabs.length, 2, "preserved tabs survive round-trip");

    // Reopening a file in Topic A restores the preserved tab list!
    await T.openFile("~/docs/gamma.md");
    await flush();
    assert.equal(appEl.classList.contains("has-file"), true);
    assert.equal(slotA.open, true);
    assert.equal(tabsBar.hidden, false);
    assert.equal(tabsBar._parsedTabs.map((x) => x.name).join(","), "gamma.md,delta.md");

    // Entering Today view (forToday: true) hides drawer without popping open Main's drawer!
    T.exitTopicFilter({ rerender: false, skipHash: true, immediate: true, forToday: true });
    await flush();
    assert.equal(appEl.classList.contains("has-file"), false, "forToday must hide drawer without opening Main drawer");
    assert.equal(T.getTopicTabsMap().get("e100").open, true, "forToday preserves Topic A open state");
  }

  // ── Case 3: LRU limits (24 topics / 8 tabs per topic) ────────────────────
  {
    const { T, flush } = createHarness(1440);
    const map = T.getTopicTabsMap();

    // 24-topic LRU: fill t1..t24, touch t1, then add t25 & t26 -> size=24, t1 kept, t2 & t3 evicted.
    for (let i = 1; i <= 24; i++) {
      T.FileDrawerTabs.recordOpen("t" + i, { path: "~/docs/f1.md", reqPath: "~/docs/f1.md", machine: "" });
    }
    assert.equal(map.size, 24);
    T.FileDrawerTabs.recordOpen("t1", { path: "~/docs/f2.md", reqPath: "~/docs/f2.md", machine: "" });
    T.FileDrawerTabs.recordOpen("t25", { path: "~/docs/f1.md", reqPath: "~/docs/f1.md", machine: "" });
    T.FileDrawerTabs.recordOpen("t26", { path: "~/docs/f1.md", reqPath: "~/docs/f1.md", machine: "" });
    assert.equal(map.size, 24, "topic LRU must cap at 24 scopes");
    assert.equal(map.has("t1"), true, "recently touched t1 must survive LRU eviction");
    assert.equal(map.has("t2"), false, "oldest untouched t2 must be evicted");
    assert.equal(map.has("t3"), false, "second-oldest untouched t3 must be evicted");
    assert.equal(map.has("t26"), true);

    // 8-tab per-topic LRU: open f1..f8 in t26, touch f1, then open f9 & f10 -> len=8, f1 kept, f2 & f3 evicted.
    for (let i = 2; i <= 8; i++) {
      T.FileDrawerTabs.recordOpen("t26", { path: "~/docs/f" + i + ".md", reqPath: "~/docs/f" + i + ".md", machine: "" });
    }
    const slot = map.get("t26");
    assert.equal(slot.tabs.length, 8);
    T.FileDrawerTabs.recordOpen("t26", { path: "~/docs/f1.md", reqPath: "~/docs/f1.md", machine: "" });
    T.FileDrawerTabs.recordOpen("t26", { path: "~/docs/f9.md", reqPath: "~/docs/f9.md", machine: "" });
    T.FileDrawerTabs.recordOpen("t26", { path: "~/docs/f10.md", reqPath: "~/docs/f10.md", machine: "" });
    await flush();
    assert.equal(slot.tabs.length, 8, "per-topic tabs must cap at 8");
    const paths = slot.tabs.map((t) => t.path);
    assert.equal(paths.includes("~/docs/f1.md"), true, "recently active f1 must survive 8-tab LRU");
    assert.equal(paths.includes("~/docs/f2.md"), false, "oldest untouched f2 must be evicted");
    assert.equal(paths.includes("~/docs/f3.md"), false, "second-oldest untouched f3 must be evicted");
    assert.equal(paths.includes("~/docs/f10.md"), true);
  }

  // ── Case 4: Mobile viewport keeps single-drawer return stack intact & no topic hijack ──
  {
    const { T, getEl, flush } = createHarness(390);
    const appEl = getEl("#app");
    const fvPane = getEl("#file-view");
    const info = T.computeReplyThreads(T.allKnownEntries());

    // Open file from Notes on mobile with returnTo stack entry.
    await T.openFile("~/docs/alpha.md", { returnTo: { kind: "notes", tab: "files", scrollTop: 90 } });
    await flush();
    assert.equal(T.getDrawerReturnStack().length, 1, "mobile return stack populated");

    // Open 2nd file & switch tabs -> mobile return stack MUST stay preserved!
    await T.openFile("~/docs/beta.md", { preserveReturnStack: true });
    await flush();
    T.FileDrawerTabs.activateTab("main", ":~/docs/alpha.md");
    await flush();
    assert.equal(T.getDrawerReturnStack().length, 1, "tab switch must preserve mobile drawerReturnStack");

    // Topic change on mobile must NOT auto-close or hijack mobile single-drawer stack!
    T.commitTopicFilter("e100", "", "e101", { defaultBottom: true, immediate: true }, info, null);
    await flush();
    assert.equal(appEl.classList.contains("has-file"), true, "mobile viewport must not auto-close drawer on topic change");
    assert.equal(fvPane.hidden, false);

    // Non-dismissAll closeFilePane on mobile pops return stack back to Notes!
    T.closeFilePane();
    await flush();
    assert.equal(T.getDrawerReturnStack().length, 0, "mobile closeFilePane pops return stack");
    assert.equal(T.getNotesOpen(), true, "mobile return stack restores Notes overlay");
  }
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`

	cmd := exec.Command(nodeBin, "-e", script, appJSPath, viewerJSPath, "i18n.js", "cache.js")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("file drawer topic tabs runtime test failed: %v\n%s", err, string(out))
	}
}
