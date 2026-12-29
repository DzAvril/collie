package web

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileDrawerAutoRefreshContractsAndBehavior(t *testing.T) {
	t.Parallel()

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
const path = require("node:path");
const vm = require("node:vm");

const appSrc = fs.readFileSync(process.argv[1], "utf8");
const viewerSrc = fs.readFileSync(process.argv[2], "utf8");
const demoAppSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app.js"), "utf8");
const demoViewerSrc = fs.readFileSync(path.join(process.cwd(), "..", "docs", "demo", "app-viewer.js"), "utf8");

// ── 1) Source & Demo sync contracts ─────────────────────────────────────────
assert.ok(appSrc.includes("res.status !== 304"), "authFetch in app.js must not treat 304 as gateway redirect");
assert.ok(appSrc.includes("stopLoadedFileRefresh"), "app.js must expose stopLoadedFileRefresh on closeFilePane");
assert.ok(demoAppSrc.includes("stopLoadedFileRefresh") && demoAppSrc.includes("res.status !== 304"), "docs/demo/app.js must be synced");
assert.ok(demoViewerSrc.includes("pollCurFileRefresh") && demoViewerSrc.includes("stopFileAutoRefresh"), "docs/demo/app-viewer.js must be synced");

// ── 2) Virtual DOM + Virtual Clock Harness for real app.js + app-viewer.js ──
let nowMs = 10000;
let timerId = 1;
const timers = new Map();

function fakeSetTimeout(fn, ms = 0) {
  const id = timerId++;
  timers.set(id, { id, fn, due: nowMs + Math.max(0, Number(ms) || 0) });
  return id;
}
function fakeClearTimeout(id) {
  timers.delete(id);
}
async function flushMicrotasks(rounds = 12) {
  for (let i = 0; i < rounds; i++) await Promise.resolve();
}
async function advanceToNextTimer() {
  const due = Math.min(...[...timers.values()].map((t) => t.due));
  assert.ok(Number.isFinite(due), "expected a scheduled timer");
  const delta = Math.max(0, due - nowMs);
  await advanceTime(delta);
}
async function advanceTime(ms) {
  const target = nowMs + ms;
  while (true) {
    let next = null;
    for (const t of timers.values()) {
      if (t.due <= target && (!next || t.due < next.due || (t.due === next.due && t.id < next.id))) {
        next = t;
      }
    }
    if (!next) break;
    timers.delete(next.id);
    nowMs = next.due;
    next.fn();
    await flushMicrotasks();
  }
  nowMs = target;
  await flushMicrotasks();
}

function makeClassList() {
  const set = new Set();
  return {
    add: (...cs) => cs.forEach((c) => c && set.add(c)),
    remove: (...cs) => cs.forEach((c) => set.delete(c)),
    toggle: (c, f) => { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); return on; },
    contains: (c) => set.has(c),
  };
}
function makeEl(id = "", tagName = "DIV") {
  const listeners = new Map(), attrs = new Map(), styles = new Map();
  let _innerHTML = "";
  let _innerHTMLWrites = 0;
  const el = {
    id, tagName, nodeType: 1, value: "", textContent: "",
    get innerHTML() { return _innerHTML; },
    set innerHTML(v) { _innerHTML = String(v); _innerHTMLWrites++; },
    get _innerHTMLWrites() { return _innerHTMLWrites; },
    hidden: false, disabled: false, checked: false, open: false, inert: false, tabIndex: 0,
    className: "", title: "", href: "",
    style: {
      transform: "", opacity: "", transition: "", width: "",
      setProperty(k, v) { styles.set(k, String(v)); },
      getPropertyValue(k) { return styles.get(k) || ""; },
      removeProperty(k) { styles.delete(k); },
    },
    dataset: {}, classList: makeClassList(), children: [], selectedOptions: [], options: [],
    scrollTop: 0, scrollLeft: 0, scrollHeight: 2400, clientHeight: 600, scrollWidth: 500, clientWidth: 500,
    offsetWidth: 500, offsetHeight: 800, offsetLeft: 0, offsetParent: {}, isConnected: true,
    _qs: {}, _qsa: {},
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
      if (el._qs[sel]) return el._qs[sel];
      if (sel === "#fv-code-src") {
        if (_innerHTML.includes('id="fv-code-src"')) {
          const codeEl = makeEl("fv-code-src", "DIV");
          if (_innerHTML.includes("fv-md")) codeEl.classList.add("fv-md");
          return codeEl;
        }
        return null;
      }
      if (sel === ".csv-wrap") {
        if (!el._csvWrap && _innerHTML.includes("csv-wrap")) el._csvWrap = makeEl("csv-wrap", "DIV");
        return _innerHTML.includes("csv-wrap") ? el._csvWrap : null;
      }
      if (sel === "p.fv-note.muted") return null;
      return null;
    },
    querySelectorAll(sel) { return el._qsa[sel] || []; },
    setAttribute(k, v) { attrs.set(k, String(v)); if (k === "href") el.href = String(v); if (k === "title") el.title = String(v); },
    getAttribute(k) { return attrs.get(k) ?? ""; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; },
    contains(node) { return node === el || el.children.includes(node); },
    append() {}, appendChild(c) { c.parentNode = el; el.children.push(c); return c; },
    remove() {}, after() {}, focus() {}, blur() {}, click() { el.dispatch("click"); },
    scrollIntoView() {}, showModal() { el.open = true; }, close() { el.open = false; },
    getBoundingClientRect() { return { top: 0, bottom: 600, left: 0, right: 500, width: 500, height: 600 }; },
  };
  return el;
}

const bySel = new Map();
function getEl(sel) {
  if (!bySel.has(sel)) {
    const el = makeEl(sel);
    el.parentElement = makeEl(sel + ":parent");
    bySel.set(sel, el);
  }
  return bySel.get(sel);
}
for (const sel of ["#file-view", "#file-scrim", "#worker-drawer", "#worker-scrim", "#login"]) {
  getEl(sel).hidden = true;
}
const appEl = getEl("#app");
const fvDrawer = getEl("#file-view");
const fvBody = getEl("#fv-body");
const fvPath = getEl("#fv-path");
const fvModeSeg = getEl("#fv-mode-seg");
const fvRawBtn = makeEl("fv-raw-btn", "BUTTON");
fvRawBtn.dataset.fvMode = "raw";
const fvTblBtn = makeEl("fv-tbl-btn", "BUTTON");
fvTblBtn.dataset.fvMode = "table";
fvModeSeg._qsa["button"] = [fvTblBtn, fvRawBtn];
const fvSelectedNode = makeEl("sel-node", "P");
fvBody.appendChild(fvSelectedNode);

const docListeners = new Map();
const winListeners = new Map();
let activeSelection = { isCollapsed: true, anchorNode: null, focusNode: null, toString: () => "" };

const doc = {
  documentElement: makeEl("html"),
  body: makeEl("body"),
  activeElement: null,
  hidden: false,
  hasFocus: () => true,
  createElement: (tag) => makeEl(tag, tag.toUpperCase()),
  createDocumentFragment: () => makeEl("frag", "FRAGMENT"),
  getElementById: (id) => getEl("#" + id),
  querySelector: (sel) => (sel === "dialog[open]" ? null : getEl(sel)),
  querySelectorAll: () => [],
  addEventListener(type, fn) { if (!docListeners.has(type)) docListeners.set(type, []); docListeners.get(type).push(fn); },
  removeEventListener(type, fn) { const l = docListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
  dispatch(type, ev = {}) {
    for (const fn of [...(docListeners.get(type) || [])]) fn({ type, ...ev });
  },
};
doc.activeElement = doc.body;

class FakeAbortSignal {
  constructor() { this.aborted = false; this._ls = []; }
  addEventListener(t, fn) { if (t === "abort") this._ls.push(fn); }
  removeEventListener(t, fn) { if (t === "abort") this._ls = this._ls.filter((x) => x !== fn); }
  _fire() { if (this.aborted) return; this.aborted = true; for (const fn of this._ls) fn(); }
}
class FakeAbortController {
  constructor() { this.signal = new FakeAbortSignal(); }
  abort() { this.signal._fire(); }
}

// Virtual file store backing /api/file
const fileStore = new Map([
  ["~/docs/report.md", { text: "# Report V1\n\nInitial paragraph.\n", etag: '"e1"', status: 200 }],
  ["~/docs/other.md", { text: "# Other File\n\nSecond document.\n", etag: '"o1"', status: 200 }],
  ["~/data/metrics.csv", { text: "name,val\nalpha,1\nbeta,2\n", etag: '"c1"', status: 200 }],
]);
const apiFileCalls = [];
let customFetchOverride = null;

function makeResp({ status = 200, text = "", headers = {} }) {
  const hdrs = new Map(Object.entries(headers).map(([k, v]) => [k.toLowerCase(), String(v)]));
  return {
    ok: status >= 200 && status < 300,
    status,
    type: "basic",
    headers: { get: (k) => hdrs.get(String(k).toLowerCase()) ?? null },
    async blob() {
      const buf = Buffer.from(text, "utf8");
      return { size: buf.length, async text() { return text; } };
    },
    async text() { return text; },
    async json() { return text ? JSON.parse(text) : {}; },
  };
}

const FakeDate = class extends Date {
  constructor(...a) { super(...(a.length ? a : [nowMs])); }
  static now() { return nowMs; }
};

let hydrateCalls = 0;
let openFileCalls = 0;

// Build a clean host wiring real fetchFile / authFetch from app.js + real 14p-file-lightbox.js!
const ctx = {
  console, Math, JSON, Set, Map, RegExp, Error, Promise, URL, URLSearchParams, Object, Array, Number, String, Boolean, Buffer,
  Date: FakeDate,
  AbortController: FakeAbortController,
  setTimeout: fakeSetTimeout,
  clearTimeout: fakeClearTimeout,
  setInterval: () => 1,
  clearInterval() {},
  queueMicrotask,
  requestAnimationFrame: (fn) => { fn(nowMs); return 1; },
  cancelAnimationFrame() {},
  performance: { now: () => nowMs },
  document: doc,
  location: { hash: "#/collie", origin: "http://127.0.0.1:7788", href: "http://127.0.0.1:7788/#/collie", pathname: "/", search: "" },
  navigator: { language: "zh-CN", languages: ["zh-CN"], userAgent: "Mozilla/5.0" },
  localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {} }),
  getSelection: () => activeSelection,
  addEventListener(type, fn) { if (!winListeners.has(type)) winListeners.set(type, []); winListeners.get(type).push(fn); },
  removeEventListener(type, fn) { const l = winListeners.get(type); if (!l) return; const i = l.indexOf(fn); if (i >= 0) l.splice(i, 1); },
  dispatchWindow(type, ev = {}) { for (const fn of [...(winListeners.get(type) || [])]) fn({ type, ...ev }); },
  fetch: async (rawUrl, init = {}) => {
    const u = new URL(rawUrl, "http://127.0.0.1:7788");
    if (u.pathname === "/api/file") {
      const fp = u.searchParams.get("path") || "";
      const inm = init?.headers?.["If-None-Match"] || init?.headers?.["if-none-match"] || "";
      const call = { path: fp, ifNoneMatch: inm, signal: init?.signal || null, at: nowMs };
      apiFileCalls.push(call);
      if (customFetchOverride) {
        const res = await customFetchOverride(call, u, init);
        if (res) return res;
      }
      const entry = fileStore.get(fp);
      if (!entry || entry.status === 404) {
        return makeResp({ status: 404, text: JSON.stringify({ error: "not found" }) });
      }
      if (entry.status !== 200) {
        return makeResp({ status: entry.status, text: JSON.stringify({ error: "transient" }) });
      }
      if (inm && entry.etag && inm === entry.etag) {
        return makeResp({
          status: 304,
          text: "",
          headers: {
            "ETag": entry.etag,
            "Cache-Control": "no-store",
            "X-File-Size": String(Buffer.byteLength(entry.text, "utf8")),
            "X-File-Path": encodeURIComponent(fp),
          },
        });
      }
      return makeResp({
        status: 200,
        text: entry.text,
        headers: {
          "ETag": entry.etag || "",
          "Cache-Control": "no-store",
          "X-File-Kind": entry.kind || "text",
          "X-File-Size": String(Buffer.byteLength(entry.text, "utf8")),
          "X-File-Path": encodeURIComponent(fp),
        },
      });
    }
    return makeResp({ status: 200, text: "{}" });
  },
};
ctx.window = ctx;
ctx.globalThis = ctx;
vm.createContext(ctx);

// Extract real authFetch + fetchFile helpers from app.js so we test the real 304 path end-to-end!
function extractFn(src, name) {
  const re = new RegExp("\\n( {2,4})(?:async )?function " + name + "\\(");
  const m = re.exec(src);
  assert.ok(m, "function not found: " + name);
  const indent = m[1];
  const start = m.index + 1;
  const endMarker = "\n" + indent + "}";
  const end = src.indexOf(endMarker, start);
  assert.ok(end > start, "unclosed function: " + name);
  return src.slice(start, end + endMarker.length);
}

vm.runInContext(
  'const IMG_EXT = /\\.(png|jpe?g|gif|webp|bmp|svg|avif)$/i;\n' +
  'const MD_EXT = /\\.(md|markdown|mdx)$/i;\n' +
  'const HTML_EXT = /\\.html?$/i;\n' +
  'const VIDEO_EXT = /\\.(mp4|mov|webm|m4v)$/i;\n' +
  'const FILE_DL_MAX = 100 << 20;\n' +
  'const HL_MAX_BYTES = 200000, HL_MAX_LINES = 4000, CSV_PAGE_SIZE = 200, CSV_MAX_PARSE_ROWS = 5000;\n' +
  'const HTML_SANDBOX_ATTR = "allow-scripts";\n' +
  'const routeReq = (q) => ({ url: q, hub: null });\n' +
  'const isLocalAuth401 = (r) => r && r.status === 401;\n' +
  'const isLocalAuth403 = (r) => r && r.status === 403;\n' +
  'const clearSnapCache = () => {};\n' +
  'const dismissHubOfflineToast = () => {};\n' +
  'const restoreSessionState = async () => "no";\n' +
  'const makeGatewayAuthError = (r) => Object.assign(new Error("gateway_redirect_" + (r && r.status)), { gatewayAuth: true });\n' +
  'const showLogin = () => { globalThis.__loginShown = (globalThis.__loginShown || 0) + 1; };\n' +
  'const isLoginVisible = () => !document.querySelector("#login").hidden;\n' +
  'const ambiguousSubdirError = () => null;\n' +
  'const parseJSONBody = (_r, raw) => { try { return { ok: true, data: JSON.parse(raw) }; } catch { return { ok: false, data: {} }; } };\n' +
  'const isHubUnreachableResponse = () => false;\n' +
  'const filePathHeader = (res, h = "X-Collie-Resolved-Path") => { const v = res.headers.get(h); return v ? decodeURIComponent(v) : ""; };\n' +
  'const tx = (_k, fb, vars) => String(fb || _k).replace(/\\{(\\w+)\\}/g, (_, k) => (vars && vars[k] !== undefined ? String(vars[k]) : ""));\n' +
  extractFn(appSrc, "authFetch") + "\n" +
  extractFn(appSrc, "fetchFile") + "\n" +
  'globalThis.__authFetch = authFetch;\n' +
  'globalThis.__fetchFile = fetchFile;\n',
  ctx
);

// Register real app-viewer.js!
vm.runInContext(viewerSrc, ctx);
assert.equal(typeof ctx.window.__collieRegisterViewer, "function");

const sharedState = {
  drawerHistoryGen: 0,
  drawerReturnStack: [],
  fileNavStack: [],
  fileSeq: 0,
  fileUrl: "",
  fvCur: null,
  fvLastMachine: "",
  fvLastReqPath: "",
  lbTempUrl: "",
  navCur: 0,
  rvCur: null,
  state: { machines: [] },
  view: "collie",
  wideFileUrl: "",
  wideSeq: 0,
};

let viewerApi = null;
const showFilePane = () => {
  fvDrawer.hidden = false;
  appEl.classList.add("has-file");
};
const closeFilePane = () => {
  viewerApi.stopFileRefresh();
  sharedState.fvCur = null;
  sharedState.fileSeq++;
  appEl.classList.remove("has-file");
  fvDrawer.hidden = true;
};
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

viewerApi = ctx.window.__collieRegisterViewer({
  s: sharedState,
  fn: {
    $: (sel) => doc.querySelector(sel),
    CSV_MAX_PARSE_ROWS: 5000,
    CSV_PAGE_SIZE: 200,
    FILE_DL_MAX: 100 << 20,
    HL_MAX_BYTES: 200000,
    HL_MAX_LINES: 4000,
    HTML_EXT: /\.html?$/i,
    HTML_SANDBOX_ATTR: "allow-scripts",
    IMG_EXT: /\.(png|jpe?g|gif|webp|bmp|svg|avif)$/i,
    MD_EXT: /\.(md|markdown|mdx)$/i,
    VIDEO_EXT: /\.(mp4|mov|webm|m4v)$/i,
    applyThumbSrc() {},
    authFetch: ctx.__authFetch,
    baseFileName: (p) => String(p || "").split("/").pop() || "",
    bindVideoSource() {},
    buildFileOpenCandidates: (p) => [p],
    buildSandboxedCardSrcdoc: (h) => h,
    cleanAttachName: (p) => String(p || "").split("/").pop() || "",
    clearFileGalleryImgFailed() {},
    clearThumbRetry() {},
    closeFilePane,
    collectNotebookImageGallery: () => ({ items: [], index: 0 }),
    currentDrawerHistoryDepth: () => 0,
    currentVisualTheme: () => "light",
    detectCodeLang: (p) => (/\.(csv|tsv|js|go)$/i.test(p) ? { id: "txt", label: "TXT" } : null),
    esc,
    evictThumbsLRU() {},
    fetchFile: ctx.__fetchFile,
    fetchHtmlFile: async () => null,
    fileContextMachine: () => "",
    fileTries: () => [""],
    findFile: async (p, tries, relQS) => ctx.__fetchFile(p, tries[0] || "", relQS),
    fmtSize: (n) => n + " B",
    goBack() {},
    highlightCode: (s) => esc(s),
    htmlFileURL: (p) => "/api/file?as=html&path=" + encodeURIComponent(p),
    hubOf: () => null,
    hydrateRichContent: () => { hydrateCalls++; },
    imgMime: () => "image/png",
    isDrawerHistorySyncEnabled: () => false,
    isLoginVisible: () => !getEl("#login").hidden,
    isStandaloneMode: () => false,
    lbTabProtected: new Set(),
    lightbox: null,
    machineName: (m) => m || "local",
    markProgrammaticScroll() {},
    md: (src) => {
      const hasMermaid = src.includes("mermaid");
      return '<div class="md-rendered">' + esc(src) + (hasMermaid ? '<div class="rv-card rv-mermaid" data-rv-kind="mermaid"></div>' : "") + "</div>";
    },
    narrow: () => false,
    openSandboxedHtmlWindow: () => true,
    parseDelimitedTable: (raw, delim) => {
      const lines = raw.trim().split(/\r?\n/).filter(Boolean);
      const headers = (lines[0] || "").split(delim);
      const rows = lines.slice(1).map((l) => l.split(delim));
      return { headers, rows, colCount: headers.length, capped: false };
    },
    probeVideoFile: async () => null,
    pushDrawerHistoryDepth() {},
    restoreSimpleScroll() {},
    routeReq: (q) => ({ url: q, hub: null }),
    scroller: makeEl("scroller"),
    seen: new Set(),
    serializeSvgForExport: () => "",
    showFilePane,
    showLogin: () => {},
    stopPreviewMedia() {},
    supportsTopLayerExit: () => false,
    syncActiveFileMarks() {},
    syncElVH() {},
    thumbDims: new Map(),
    thumbMeta: new Map(),
    thumbs: new Map(),
    toast() {},
    totalDrawerReturnDepth: () => 0,
    triggerBlobDownload() {},
    tx: (_k, fb, vars) => String(fb || _k).replace(/\{(\w+)\}/g, (_, k) => (vars && vars[k] !== undefined ? String(vars[k]) : "")),
    videoDims: new Map(),
    viewScroller: () => makeEl("vs"),
    wideFileHash: (p) => "#/file?path=" + encodeURIComponent(p),
  },
});

async function runTests() {
  // ── Test 1: Initial open + 304 Not Modified causes ZERO DOM redraw ──
  await viewerApi.openFile("~/docs/report.md");
  await flushMicrotasks();
  assert.equal(fvDrawer.hidden, false, "drawer should open");
  assert.ok(fvBody.innerHTML.includes("Report V1"), "initial V1 rendered");
  assert.equal(sharedState.fvCur.etag, '"e1"', "initial ETag recorded");
  const writesAfterOpen = fvBody._innerHTMLWrites;
  const hydratesAfterOpen = hydrateCalls;

  await advanceTime(2600);
  assert.equal(apiFileCalls.length, 2, "one conditional poll after 2.5s");
  assert.equal(apiFileCalls[1].ifNoneMatch, '"e1"', "poll sends If-None-Match");
  assert.equal(fvBody._innerHTMLWrites, writesAfterOpen, "304 Not Modified must cause 0 DOM redraws");
  assert.equal(hydrateCalls, hydratesAfterOpen, "304 must not re-hydrate");

  // ── Test 2: 200 OK with new ETag but identical text -> still ZERO DOM redraw ──
  fileStore.set("~/docs/report.md", { text: "# Report V1\n\nInitial paragraph.\n", etag: '"e1-touch"', status: 200 });
  await advanceTime(2600);
  assert.equal(sharedState.fvCur.etag, '"e1-touch"', "ETag updated on mtime-only touch");
  assert.equal(fvBody._innerHTMLWrites, writesAfterOpen, "identical text 200 must still cause 0 DOM redraws");

  // ── Test 3: Content update auto-refreshes, re-hydrates rich blocks, and preserves scrollTop/scrollLeft ──
  const fence = String.fromCharCode(96).repeat(3);
  fvBody.scrollTop = 420;
  fvBody.scrollLeft = 18;
  fileStore.set("~/docs/report.md", {
    text: "# Report V2\n\nUpdated body.\n\n" + fence + "mermaid\ngraph TD; A-->B;\n" + fence + "\n",
    etag: '"e2"',
    status: 200,
  });
  await advanceTime(2600);
  assert.ok(fvBody.innerHTML.includes("Report V2"), "updated V2 rendered automatically");
  assert.ok(fvBody.innerHTML.includes("rv-mermaid"), "updated Mermaid block rendered");
  assert.equal(hydrateCalls, hydratesAfterOpen + 1, "hydrateRichContent re-runs on updated Markdown");
  assert.equal(fvBody.scrollTop, 420, "reading scrollTop preserved across auto-refresh");
  assert.equal(fvBody.scrollLeft, 18, "reading scrollLeft preserved across auto-refresh");
  assert.ok(fvPath.textContent.includes(String(Buffer.byteLength(fileStore.get("~/docs/report.md").text, "utf8")) + " B"), "header size updated");

  // ── Test 3b: Visual heading anchor compensates scrollTop when content is inserted above ──
  {
    let anchorPhase = 1;
    const origQuerySel = fvBody.querySelector.bind(fvBody);
    fvBody.querySelector = (sel) => {
      if (sel === "#fv-code-src") {
        const root = makeEl("fv-code-src", "DIV");
        root.classList.add("fv-md");
        const makeBlock = (tag, text, docY) => {
          const b = makeEl(tag + ":" + text, tag);
          b.textContent = text;
          b.getBoundingClientRect = () => ({ top: docY - fvBody.scrollTop, bottom: docY + 40 - fvBody.scrollTop, height: 40, width: 460, left: 0, right: 460 });
          return b;
        };
        const blocks = anchorPhase === 1
          ? [makeBlock("H1", "Report V2", 0), makeBlock("H2", "Architecture", 440), makeBlock("P", "Details", 500)]
          : [makeBlock("H1", "Report V2", 0), makeBlock("P", "Inserted intro", 60), makeBlock("P", "Inserted intro 2", 120), makeBlock("H2", "Architecture", 580), makeBlock("P", "Details", 640)];
        root.querySelectorAll = (q) => {
          if (q === "h2") return blocks.filter((b) => b.tagName === "H2");
          return blocks;
        };
        return root;
      }
      return origQuerySel(sel);
    };
    fvBody.scrollTop = 420; // H2 "Architecture" is at docY=440 -> viewport offset +20px
    anchorPhase = 2;
    // Wait until applyRefreshedFileContent runs: capture sees phase 1, after innerHTML phase 2!
    let origSetter = Object.getOwnPropertyDescriptor(fvBody, "innerHTML").set;
    let origGetter = Object.getOwnPropertyDescriptor(fvBody, "innerHTML").get;
    anchorPhase = 1;
    Object.defineProperty(fvBody, "innerHTML", {
      configurable: true,
      get: origGetter,
      set(v) { anchorPhase = 2; origSetter.call(fvBody, v); },
    });
    fileStore.set("~/docs/report.md", {
      text: "# Report V2\n\nInserted intro\n\nInserted intro 2\n\n## Architecture\n\nDetails\n",
      etag: '"e2-anchor"',
      status: 200,
    });
    await advanceTime(2600);
    Object.defineProperty(fvBody, "innerHTML", { configurable: true, get: origGetter, set: origSetter });
    fvBody.querySelector = origQuerySel;
    // H2 "Architecture" shifted from docY=440 to docY=580 (+140px), so scrollTop should shift 420 -> 560!
    assert.equal(fvBody.scrollTop, 560, "visual block anchor should compensate +140px insertion above viewport");
    fvBody.scrollTop = 420;
  }

  // ── Test 4: Active text selection defers DOM replacement until selection collapses ──
  const writesBeforeSel = fvBody._innerHTMLWrites;
  activeSelection = { isCollapsed: false, anchorNode: fvSelectedNode, focusNode: fvSelectedNode, toString: () => "Updated body" };
  fileStore.set("~/docs/report.md", { text: "# Report V3\n\nNew section while selecting.\n", etag: '"e3"', status: 200 });
  await advanceTime(2600);
  assert.equal(fvBody._innerHTMLWrites, writesBeforeSel, "DOM must NOT be replaced while user has active selection in #fv-body");
  assert.ok(fvBody.innerHTML.includes("Report V2"), "V2 stays intact during active selection");
  assert.equal(sharedState.fvCur.etag, '"e3"', "ETag updated so next poll gets 304 instead of re-fetching");

  // Collapse selection -> deferred V3 flushes immediately without extra network request!
  const callsBeforeSelClear = apiFileCalls.length;
  activeSelection = { isCollapsed: true, anchorNode: null, focusNode: null, toString: () => "" };
  doc.dispatch("selectionchange");
  await flushMicrotasks();
  assert.equal(apiFileCalls.length, callsBeforeSelClear, "selection flush uses buffered snapshot without extra fetch");
  assert.ok(fvBody.innerHTML.includes("Report V3"), "deferred V3 renders immediately when selection clears");
  assert.equal(fvBody.scrollTop, 420, "scrollTop still preserved after deferred selection flush");

  // ── Test 5: Active user scrolling defers DOM update until scroll settles (~350ms) ──
  const writesBeforeScroll = fvBody._innerHTMLWrites;
  const nextPollDue = Math.min(...[...timers.values()].map((t) => t.due));
  assert.ok(Number.isFinite(nextPollDue) && nextPollDue > nowMs, "refresh timer is scheduled");
  await advanceTime(Math.max(0, nextPollDue - nowMs - 100));
  fvBody.scrollTop = 510;
  fvBody.dispatch("scroll");
  fileStore.set("~/docs/report.md", { text: "# Report V4\n\nUpdated during scroll.\n", etag: '"e4"', status: 200 });
  await advanceTime(150); // triggers the scheduled poll only 150ms after user scroll (< 350ms defer)
  assert.equal(fvBody._innerHTMLWrites, writesBeforeScroll, "DOM update deferred during active scrolling");
  await advanceTime(350); // > 350ms after last user scroll
  assert.ok(fvBody.innerHTML.includes("Report V4"), "deferred V4 flushes once scroll settles");
  assert.equal(fvBody.scrollTop, 510, "settled user scrollTop preserved");

  // ── Test 6: Mid-write 0-byte truncation & transient 404/503 degrade gracefully (no blank flash!) ──
  fileStore.set("~/docs/report.md", { text: "", etag: '"e4-trunc"', status: 200 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V4"), "first empty read must NOT flash blank during mid-write truncate");
  // Writer completes before 400ms confirm re-check:
  fileStore.set("~/docs/report.md", { text: "# Report V5\n\nAtomic-free write finished.\n", etag: '"e5"', status: 200 });
  await advanceTime(450);
  assert.ok(fvBody.innerHTML.includes("Report V5"), "quick 400ms confirm picks up finished write seamlessly");

  // Genuinely emptied file is accepted after the 400ms confirmation re-check:
  fileStore.set("~/docs/report.md", { text: "", etag: '"e5-empty"', status: 200 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V5"), "first empty read held pending 400ms confirmation");
  await advanceTime(450);
  assert.ok(!fvBody.innerHTML.includes("Report V5"), "confirmed genuine empty file updates cleanly");
  // Restore non-empty V5 for subsequent tests:
  fileStore.set("~/docs/report.md", { text: "# Report V5\n\nAtomic-free write finished.\n", etag: '"e5b"', status: 200 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V5"), "non-empty content restored");

  // Window focus triggers immediate refresh (when >= 800ms since last check):
  fileStore.set("~/docs/report.md", { text: "# Report V5 Focus\n\nRefreshed on focus.\n", etag: '"e5f"', status: 200 });
  await advanceTime(900);
  ctx.dispatchWindow("focus");
  await advanceTime(20);
  assert.ok(fvBody.innerHTML.includes("Report V5 Focus"), "window focus triggers immediate refresh");

  // Transient 404 & 503 never wipe displayed Markdown:
  fileStore.set("~/docs/report.md", { text: "", etag: "", status: 404 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V5 Focus"), "404 during refresh must preserve displayed content");
  fileStore.set("~/docs/report.md", { text: "", etag: "", status: 503 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V5 Focus"), "503 during refresh must preserve displayed content");

  // Restore file -> recovers cleanly
  fileStore.set("~/docs/report.md", { text: "# Report V6\n\nRecovered.\n", etag: '"e6"', status: 200 });
  await advanceToNextTimer();
  assert.ok(fvBody.innerHTML.includes("Report V6"), "auto-refresh recovers after transient 404/503");

  // ── Test 7: Tab hidden stops polling & aborts in-flight; visible resumes immediately ──
  let inFlightSignal = null;
  let resolveInFlight = null;
  customFetchOverride = (call) => new Promise((resolve) => {
    inFlightSignal = call.signal;
    resolveInFlight = resolve;
  });
  await advanceTime(2600);
  assert.ok(inFlightSignal && !inFlightSignal.aborted, "poll is in-flight");
  doc.hidden = true;
  doc.dispatch("visibilitychange");
  await flushMicrotasks();
  assert.equal(inFlightSignal.aborted, true, "hiding tab immediately aborts in-flight refresh");
  customFetchOverride = null;
  if (resolveInFlight) resolveInFlight(makeResp({ status: 304, headers: { ETag: '"e6"' } }));
  await flushMicrotasks();

  const callsWhileHidden = apiFileCalls.length;
  await advanceTime(30000);
  assert.equal(apiFileCalls.length, callsWhileHidden, "ZERO polling while tab is hidden");

  fileStore.set("~/docs/report.md", { text: "# Report V7\n\nUpdated while hidden.\n", etag: '"e7"', status: 200 });
  doc.hidden = false;
  doc.dispatch("visibilitychange");
  await advanceTime(50);
  assert.ok(fvBody.innerHTML.includes("Report V7"), "returning to visible tab immediately picks up update");

  // ── Test 8: Switching files aborts old poll and ignores stale responses (race guard) ──
  let staleResolve = null;
  let staleSignal = null;
  customFetchOverride = (call) => {
    if (call.path === "~/docs/report.md" && call.ifNoneMatch) {
      staleSignal = call.signal;
      return new Promise((resolve) => { staleResolve = resolve; });
    }
    return null;
  };
  await advanceTime(2600);
  assert.ok(staleResolve && staleSignal, "refresh poll for report.md started");
  await viewerApi.openFile("~/docs/other.md");
  await flushMicrotasks();
  assert.equal(staleSignal.aborted, true, "switching files aborts old refresh request");
  assert.ok(fvBody.innerHTML.includes("Other File"), "new file rendered");
  // Resolve stale A response after B opened:
  customFetchOverride = null;
  staleResolve(makeResp({
    status: 200,
    text: "# STALE REPORT OVERWRITE",
    headers: { ETag: '"stale"', "X-File-Kind": "text", "X-File-Size": "24", "X-File-Path": encodeURIComponent("~/docs/report.md") },
  }));
  await flushMicrotasks();
  assert.ok(fvBody.innerHTML.includes("Other File") && !fvBody.innerHTML.includes("STALE REPORT"), "stale response MUST NOT overwrite newly opened file");
  assert.equal(sharedState.fvCur.reqPath, "~/docs/other.md");

  // ── Test 9: CSV/TSV preserves raw/table viewMode across updates ──
  await viewerApi.openFile("~/data/metrics.csv");
  await flushMicrotasks();
  assert.equal(sharedState.fvCur.viewMode, "table");
  // Switch to raw mode:
  fvModeSeg.dispatch("click", { target: { closest: (s) => (s === "button" ? fvRawBtn : null) } });
  assert.equal(sharedState.fvCur.viewMode, "raw");
  fileStore.set("~/data/metrics.csv", { text: "name,val\nalpha,1\nbeta,2\ngamma,3\n", etag: '"c2"', status: 200 });
  await advanceTime(2600);
  assert.equal(sharedState.fvCur.viewMode, "raw", "CSV refresh must preserve raw view mode");
  assert.ok(fvBody.innerHTML.includes("gamma,3"), "CSV raw view updated with new row");
  assert.ok(!fvBody.classList.contains("is-csv"), "CSV stayed in raw code view instead of resetting to table");

  // ── Test 10: Closing drawer immediately stops polling & ignores subsequent focus/visibility ──
  closeFilePane();
  await flushMicrotasks();
  const callsAfterClose = apiFileCalls.length;
  await advanceTime(30000);
  doc.dispatch("visibilitychange");
  ctx.dispatchWindow("focus");
  await advanceTime(10000);
  assert.equal(apiFileCalls.length, callsAfterClose, "ZERO requests after closing drawer");
  assert.equal(timers.size, 0, "no leaked timers remain after closing drawer");

  console.log("ALL_FILE_DRAWER_AUTOREFRESH_TESTS_OK");
}

runTests().catch((err) => {
  console.error(err);
  process.exit(1);
});
`

	if out, err := runNodeScript(t, ".", script, appJSPath, viewerJSPath); err != nil {
		t.Fatalf("file drawer auto-refresh test failed: %v\n%s", err, string(out))
	}
}
