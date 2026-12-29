package collie

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestWebDragVideoDirectUploadAndEntryRetry(t *testing.T) {
	t.Parallel()
	requireNode(t)
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	appPath := filepath.Join(repoRoot, "web", "app.js")

	script := `
const path = require("path");
const vm = require("vm");
const assert = require("assert");

const webBundleRoot = path.resolve(path.dirname(process.argv[1]), "..");
const webBundle = require(path.resolve(webBundleRoot, "scripts/web-bundle.cjs"));
const appSrc = webBundle.readWebAsset(process.argv[1]);

function makeClassList() {
  const s = new Set();
  return {
    add: (...xs) => xs.forEach((x) => s.add(x)),
    remove: (...xs) => xs.forEach((x) => s.delete(x)),
    toggle: (x, f) => (f === undefined ? (s.has(x) ? (s.delete(x), false) : (s.add(x), true)) : (f ? s.add(x) : s.delete(x), !!f)),
    contains: (x) => s.has(x),
  };
}

function makeEl(id = "") {
  const listeners = new Map();
  const attrs = new Map();
  const children = [];
  const el = {
    id,
    tagName: id.toUpperCase(),
    value: "",
    textContent: "",
    innerHTML: "",
    hidden: false,
    disabled: false,
    style: { setProperty() {}, removeProperty() {} },
    dataset: {},
    className: "",
    classList: makeClassList(),
    options: [],
    selectedOptions: [],
    parentElement: null,
    children,
    _qs: {},
    _popoverOpen: false,
    get firstElementChild() { return children[0] || null; },
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener(type, fn) {
      listeners.set(type, (listeners.get(type) || []).filter((x) => x !== fn));
    },
    dispatch(type, ev = {}) {
      const event = {
        type,
        defaultPrevented: false,
        preventDefault() { this.defaultPrevented = true; },
        stopPropagation() {},
        composedPath() { return [el]; },
        target: el,
        ...ev,
      };
      for (const fn of listeners.get(type) || []) fn(event);
      return event;
    },
    querySelector(sel) {
      if (el._qs[sel]) return el._qs[sel];
      const child = makeEl(id + ":" + sel);
      el._qs[sel] = child;
      return child;
    },
    querySelectorAll(sel) { return el._qsa?.[sel] || []; },
    setAttribute(k, v) { attrs.set(k, String(v)); },
    getAttribute(k) { return attrs.get(k) ?? ""; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; },
    contains(n) { return children.includes(n); },
    matches() { return false; },
    append(...nodes) {
      for (const n of nodes) {
        if (!n || typeof n !== "object") continue;
        n.parentElement = el;
        children.push(n);
      }
    },
    remove() {
      if (el.parentElement) {
        const idx = el.parentElement.children.indexOf(el);
        if (idx >= 0) el.parentElement.children.splice(idx, 1);
        el.parentElement = null;
      }
    },
    after() {},
    focus() {},
    click() {},
    scrollIntoView() {},
    getBoundingClientRect() { return { top: 0, bottom: 40, left: 0, right: 300, width: 300, height: 40 }; },
  };
  for (const _k of ["parentNode", "parentElement"]) {
    Object.defineProperty(el, _k, Object.prototype.hasOwnProperty.call(el, _k) ? { enumerable: false } : { value: null, writable: true, enumerable: false, configurable: true });
  }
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

for (const [formSel, inputSel] of [["#super-composer", "#super-input"], ["#composer", "#input"], ["#x-composer", "#x-input"], ["#td-composer", "#td-input"]]) {
  const f = getEl(formSel);
  const inp = getEl(inputSel);
  f._qs["textarea"] = inp;
  f._qs[".send"] = formSel === "#td-composer" ? getEl("#td-send") : makeEl(formSel + " .send");
  f._qs[".files"] = makeEl(formSel + " .files");
  f._qs[".attach"] = makeEl(formSel + " .attach");
  f._qs['input[type="file"]'] = makeEl(formSel + " input[type=file]");
}

const toastLog = [];
const warnLog = [];
const toastHost = getEl("#toasts");
const origAppend = toastHost.append.bind(toastHost);
toastHost.append = (...nodes) => {
  origAppend(...nodes);
  for (const n of nodes) toastLog.push({ msg: n.dataset?.msg || n.textContent, cls: n.className });
};

const fetchCalls = [];
let nextUploadHandler = null;
const createdUrls = [];
let urlSeq = 0;

class FakeURL extends URL {
  static createObjectURL(blob) {
    const u = "blob:mem/" + (++urlSeq);
    createdUrls.push({ u, blob });
    return u;
  }
  static revokeObjectURL() {}
}

const docListeners = new Map();
const inlineStrip = makeEl("ri-files");
const inlineBox = makeEl("reply-inline");
inlineBox.dataset = { inlineBox: "e-inline-1" };
inlineBox._qs[".ri-files"] = inlineStrip;

const doc = {
  documentElement: makeEl("html"),
  body: makeEl("body"),
  hidden: false,
  activeElement: null,
  createElement: (tag) => makeEl(tag),
  getElementById: (id) => getEl("#" + id),
  querySelector: (sel) => (sel === "dialog[open]" ? null : getEl(sel)),
  querySelectorAll: (sel) => (sel.includes('data-inline-box="e-inline-1"') ? [inlineBox] : []),
  addEventListener(type, fn) {
    if (!docListeners.has(type)) docListeners.set(type, []);
    docListeners.get(type).push(fn);
  },
  dispatch(type, ev = {}) {
    const event = {
      type,
      defaultPrevented: false,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() {},
      target: doc.body,
      ...ev,
    };
    for (const fn of docListeners.get(type) || []) fn(event);
    return event;
  },
  hasFocus: () => false,
};

let timerSeq = 0;
const pendingTimers = new Map();
let manualTimers = false;
const ctx = {
  console: {
    log() {},
    info() {},
    warn(...args) { warnLog.push(args.join(" ")); },
    error() {},
  },
  document: doc,
  window: null,
  location: { hash: "#/collie", search: "", pathname: "/", origin: "http://127.0.0.1", hostname: "127.0.0.1" },
  history: { state: {}, replaceState() {}, back() {} },
  navigator: { userAgent: "NodeTest", onLine: true },
  localStorage: { getItem: () => null, setItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {} }),
  MutationObserver: class { observe() {} },
  EventSource: class { addEventListener() {} close() {} },
  CSS: { escape: (s) => String(s) },
  URL: FakeURL,
  URLSearchParams,
  Blob,
  Uint8Array,
  TextEncoder,
  atob,
  AbortController,
  crypto: { randomUUID: () => "uuid-drag-1" },
  performance: { now: () => 0 },
  requestAnimationFrame: () => 0,
  cancelAnimationFrame() {},
  setTimeout(fn, ms) {
    const id = ++timerSeq;
    if (manualTimers) {
      pendingTimers.set(id, { fn, ms, cleared: false });
      return id;
    }
    const imm = setImmediate(() => {
      pendingTimers.delete(id);
      fn();
    });
    pendingTimers.set(id, { imm, ms, cleared: false });
    return id;
  },
  clearTimeout(id) {
    const rec = pendingTimers.get(id);
    if (rec) {
      rec.cleared = true;
      if (rec.imm) clearImmediate(rec.imm);
      pendingTimers.delete(id);
    }
  },
  setInterval: () => 0,
  clearInterval() {},
  addEventListener() {},
  removeEventListener() {},
  dispatchEvent() {},
  Event,
  HTMLDialogElement: { prototype: {} },
  getComputedStyle: () => ({ getPropertyValue: () => "" }),
  innerWidth: 1440,
  innerHeight: 900,
};

const okJSON = (data) => ({ ok: true, status: 200, headers: { get: () => "" }, json: async () => data });
ctx.fetch = async (url, init = {}) => {
  const u = String(url);
  fetchCalls.push({ url: u, method: init.method || "GET", body: init.body });
  if (u.startsWith("/api/uploads")) {
    if (nextUploadHandler) return await nextUploadHandler(u, init);
    return okJSON({ path: "/tmp/uploads/drag-video.mp4", name: "demo.mp4", size: init.body?.size || 1024 });
  }
  return okJSON({ ok: true });
};
ctx.window = ctx;
ctx.globalThis = ctx;

const marker = "  boot();\n})();";
assert.ok(appSrc.includes(marker));
const instrumented = appSrc.replace(
  marker,
  "  globalThis.__test = { collectTransferFiles, buildTransferEntries, startReadCandidate, addInlineFileEntries, getInlineFiles, renderInlineFilesHtml };\n})();",
);
vm.runInNewContext(instrumented, ctx, { filename: "web/app.js" });

const flush = () => new Promise((r) => setImmediate(r));
const settle = async (n = 25) => { for (let i = 0; i < n; i++) await flush(); };

const PNG_B64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
const PNG_BYTES = Uint8Array.from(Buffer.from(PNG_B64, "base64"));

function makeFakeFile({ name, type, bytes, failRead = false, errName = "NotReadableError", size, lastModified = 1700000000000 }) {
  let reads = 0;
  return {
    name,
    type,
    size: size !== undefined ? size : (bytes ? bytes.byteLength : 0),
    lastModified,
    get readCount() { return reads; },
    async arrayBuffer() {
      reads++;
      if (failRead) {
        const err = new Error(errName + ": temp file not ready");
        err.name = errName;
        throw err;
      }
      return bytes ? bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) : new ArrayBuffer(0);
    },
  };
}

(async () => {
  const form = getEl("#super-composer");
  const filesBox = form._qs[".files"];

  // 1) Directory entry MUST be completely skipped; dragged video skips arrayBuffer() and streams File directly
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const videoFile = makeFakeFile({ name: "clip.mp4", type: "video/mp4", size: 8 * 1024 * 1024, failRead: true });
  const dirPlaceholder = makeFakeFile({ name: "folder", type: "", size: 0 });
  const dirPlaceholderClone = makeFakeFile({ name: "folder", type: "", size: 0 });
  const dropEv1 = form.dispatch("drop", {
    dataTransfer: {
      items: [
        {
          kind: "file",
          type: "",
          webkitGetAsEntry: () => ({ isFile: false, isDirectory: true }),
          getAsFile: () => dirPlaceholder,
        },
        {
          kind: "file",
          type: "video/mp4",
          webkitGetAsEntry: () => ({ isFile: true, file(ok) { ok(videoFile); } }),
          getAsFile: () => videoFile,
        },
      ],
      files: [dirPlaceholderClone, videoFile],
      getData: () => "",
    },
  });
  assert.equal(dropEv1.defaultPrevented, true);
  await settle();
  const uploads1 = fetchCalls.filter((c) => c.url.startsWith("/api/uploads"));
  assert.equal(uploads1.length, 1, "only video uploaded; directory MUST be skipped completely: " + JSON.stringify(uploads1.map((u) => u.url)));
  assert.ok(decodeURIComponent(uploads1[0].url).includes("clip.mp4"));
  assert.ok(!uploads1.some((u) => decodeURIComponent(u.url).includes("folder")), "directory placeholder must never upload");
  assert.equal(uploads1[0].body, videoFile, "POST /api/uploads must receive original File handle for streaming");
  assert.equal(videoFile.readCount, 0, "dragged video must NOT call arrayBuffer()");
  assert.equal(form._files.length, 1);
  assert.equal(form._files[0].entry.isFile, true);
  assert.equal(toastLog.length, 0);
  form._clearFiles();

  // 2) dt.items / dt.files separate wrapper objects with empty file.type deduplicate, keeping distinct files
  const itemDoc = makeFakeFile({ name: "notes.pdf", type: "", size: 4096, lastModified: 1700000001234 });
  const filesDocWrapper = makeFakeFile({ name: "notes.pdf", type: "", size: 4096, lastModified: 1700000001234 });
  const secondVid = makeFakeFile({ name: "extra.mov", type: "video/quicktime", size: 2048, lastModified: 1700000005678 });
  const collected = ctx.__test.collectTransferFiles({
    items: [{ kind: "file", type: "application/pdf", getAsFile: () => itemDoc }],
    files: [filesDocWrapper, secondVid],
  });
  assert.equal(collected.length, 2, "separate wrapper with empty file.type must dedup while keeping extra.mov");
  assert.equal(collected[0], itemDoc);
  assert.equal(collected[0]._itemType, "application/pdf");
  assert.equal(collected[1], secondVid);

  // 3a) Initial 0-byte dragged video -> backoff retries via entry.file() -> succeeds
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const zeroVideo = makeFakeFile({ name: "chat-video.mp4", type: "video/mp4", size: 0 });
  const readyVideo = makeFakeFile({ name: "chat-video.mp4", type: "video/mp4", size: 2 * 1024 * 1024 });
  let entryCalls3a = 0;
  const entry3a = {
    isFile: true,
    file(ok, fail) {
      entryCalls3a++;
      if (entryCalls3a === 1) {
        const err = new Error("NotReadableError: still downloading");
        err.name = "NotReadableError";
        fail(err);
        return;
      }
      ok(readyVideo);
    },
  };
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "video/mp4", webkitGetAsEntry: () => entry3a, getAsFile: () => zeroVideo }],
      files: [zeroVideo],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(entryCalls3a, 2);
  assert.equal(readyVideo.readCount, 0);
  const uploads3a = fetchCalls.filter((c) => c.url.startsWith("/api/uploads"));
  assert.equal(uploads3a.length, 1);
  assert.equal(uploads3a[0].body, readyVideo);
  assert.equal(toastLog.length, 0);
  assert.ok(warnLog.some((w) => w.includes("NotReadableError")));
  form._clearFiles();

  // 3b) Persistent 0-byte video (no error thrown by entry.file()) MUST fail as unreadable (retryable), never upload empty
  toastLog.length = 0;
  fetchCalls.length = 0;
  const stillZeroVideo = makeFakeFile({ name: "empty.mp4", type: "video/mp4", size: 0 });
  let entryCalls3b = 0;
  const entry3b = { isFile: true, file(ok) { entryCalls3b++; ok(stillZeroVideo); } };
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "video/mp4", webkitGetAsEntry: () => entry3b, getAsFile: () => stillZeroVideo }],
      files: [stillZeroVideo],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(entryCalls3b, 2, "retried entry.file() twice");
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0, "persistent 0-byte video must NOT upload");
  assert.equal(form._files[0].retryable, true, "persistent 0-byte video must be retryable");
  assert.ok(filesBox.innerHTML.includes('data-retry="0"'));
  form._clearFiles();

  // 3c) entry.file() refresh exceeding 25MB is rejected as too-large (non-retryable, never uploaded)
  toastLog.length = 0;
  fetchCalls.length = 0;
  const startZero = makeFakeFile({ name: "huge.mp4", type: "video/mp4", size: 0 });
  const tooLargeFile = makeFakeFile({ name: "huge.mp4", type: "video/mp4", size: 30 * 1024 * 1024 });
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "video/mp4", webkitGetAsEntry: () => ({ isFile: true, file(ok) { ok(tooLargeFile); } }), getAsFile: () => startZero }],
      files: [startZero],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0);
  assert.equal(form._files[0].err, "文件太大了（最多 25 MB）");
  assert.equal(form._files[0].retryable, false);
  assert.ok(!filesBox.innerHTML.includes("data-retry"));
  form._clearFiles();

  // 4a) Dragged image read throws NotReadableError -> entry.file() succeeds
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const staleDragImg = makeFakeFile({ name: "photo.png", type: "image/png", size: PNG_BYTES.byteLength, failRead: true });
  const freshDragImg = makeFakeFile({ name: "photo.png", type: "image/png", bytes: PNG_BYTES });
  let entryCalls4a = 0;
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "image/png", webkitGetAsEntry: () => ({ isFile: true, file(ok) { entryCalls4a++; ok(freshDragImg); } }), getAsFile: () => staleDragImg }],
      files: [staleDragImg],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(entryCalls4a, 1);
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 1);
  assert.equal(toastLog.length, 0);
  form._clearFiles();

  // 4b) Dragged image fails initial read AND all entry.file() retries -> MUST NOT upload unreadable File!
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const deadDragImg = makeFakeFile({ name: "broken.jpg", type: "image/jpeg", size: 65432, failRead: true });
  let entryCalls4b = 0;
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "image/jpeg", webkitGetAsEntry: () => ({ isFile: true, file(ok) { entryCalls4b++; ok(deadDragImg); } }), getAsFile: () => deadDragImg }],
      files: [deadDragImg],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(entryCalls4b, 2);
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0, "unreadable dragged image must NEVER upload raw File");
  assert.ok(form._files[0].err.includes("无法读取这张图片"));
  assert.equal(form._files[0].retryable, true);
  assert.ok(filesBox.innerHTML.includes('data-retry="0"'));
  form._clearFiles();

  // 5) Retry button: double-click guard + refreshes stale File handle on upload error
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const oldVid = makeFakeFile({ name: "late.mov", type: "video/quicktime", size: 1024 });
  const refreshedVid = makeFakeFile({ name: "late.mov", type: "video/quicktime", size: 2048 });
  let entryCalls5 = 0;
  const entry5 = { isFile: true, file(ok) { entryCalls5++; ok(refreshedVid); } };
  nextUploadHandler = async () => { throw new TypeError("NetworkError"); };
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "video/quicktime", webkitGetAsEntry: () => entry5, getAsFile: () => oldVid }],
      files: [oldVid],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(form._files[0].retryable, true);
  assert.ok(warnLog.some((w) => w.includes("[upload] upload")), "uploadEntry catch must log warning");
  assert.equal(entryCalls5, 0);

  nextUploadHandler = null;
  fetchCalls.length = 0;
  const retryEl = { dataset: { retry: "0" }, closest: (s) => (s === "[data-retry]" ? retryEl : null) };
  filesBox.dispatch("click", { target: retryEl });
  filesBox.dispatch("click", { target: retryEl }); // rapid double click must be ignored
  await settle();
  assert.equal(entryCalls5, 1, "raw File upload retry must refresh handle via entry.file() exactly once");
  const uploads5 = fetchCalls.filter((c) => c.url.startsWith("/api/uploads"));
  assert.equal(uploads5.length, 1, "double-click retry must not upload twice");
  assert.equal(uploads5[0].body, refreshedVid, "retry must upload refreshed File handle");
  assert.equal(form._files[0].err, "");
  form._clearFiles();

  // 6) Removing an attachment during backoff cancels pending timers, entry.file(), uploads, and warnings
  manualTimers = true;
  pendingTimers.clear();
  warnLog.length = 0;
  fetchCalls.length = 0;
  let entryCalls6 = 0;
  const cancelVid = makeFakeFile({ name: "cancel.mp4", type: "video/mp4", size: 0 });
  form.dispatch("drop", {
    dataTransfer: {
      items: [{ kind: "file", type: "video/mp4", webkitGetAsEntry: () => ({ isFile: true, file(ok) { entryCalls6++; ok(cancelVid); } }), getAsFile: () => cancelVid }],
      files: [cancelVid],
      getData: () => "",
    },
  });
  assert.equal(pendingTimers.size, 1, "backoff timer scheduled");
  const rmEl = { dataset: { rm: "0" }, closest: (s) => (s === "[data-rm]" ? rmEl : null) };
  filesBox.dispatch("click", { target: rmEl });
  assert.equal(pendingTimers.size, 0, "removing file must cancel pending backoff timer");
  manualTimers = false;
  await settle();
  assert.equal(entryCalls6, 0, "entry.file() must never run after remove");
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0);
  assert.equal(warnLog.length, 0);

  // 7) Inline reply attachment failure renders data-inline-file-retry and clicking it refreshes via entry.file() and succeeds
  toastLog.length = 0;
  warnLog.length = 0;
  fetchCalls.length = 0;
  const inlineZero = makeFakeFile({ name: "inline.mp4", type: "video/mp4", size: 0 });
  const inlineReady = makeFakeFile({ name: "inline.mp4", type: "video/mp4", size: 4096 });
  let inlineAllowOk = false;
  let inlineEntryCalls = 0;
  const inlineEntry = {
    isFile: true,
    file(ok, fail) {
      inlineEntryCalls++;
      if (!inlineAllowOk) {
        const err = new Error("NotReadableError: locked");
        err.name = "NotReadableError";
        fail(err);
        return;
      }
      ok(inlineReady);
    },
  };
  const inlineCands = ctx.__test.buildTransferEntries(
    ctx.__test.collectTransferFiles({
      items: [{ kind: "file", type: "video/mp4", webkitGetAsEntry: () => inlineEntry, getAsFile: () => inlineZero }],
      files: [inlineZero],
    }),
    [],
    "drop",
  );
  ctx.__test.addInlineFileEntries("e-inline-1", inlineCands, "drop");
  await settle();
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0);
  const inlineFiles = ctx.__test.getInlineFiles("e-inline-1");
  assert.equal(inlineFiles.length, 1);
  assert.equal(inlineFiles[0].retryable, true);
  assert.ok(inlineStrip.innerHTML.includes('data-inline-file-retry="0"'), "inline chip renders retry button: " + inlineStrip.innerHTML);

  inlineAllowOk = true;
  const inlineRetryBtn = {
    dataset: { inlineFileRetry: "0", inlineFileEntry: "e-inline-1" },
    closest: (s) => (s === "[data-inline-file-retry]" ? inlineRetryBtn : null),
  };
  getEl("#super-thread").dispatch("click", { target: inlineRetryBtn });
  await settle();
  assert.ok(inlineEntryCalls > 2, "inline retry re-invokes entry.file()");
  assert.equal(inlineFiles[0].err, "");
  assert.equal(inlineFiles[0].path, "/tmp/uploads/drag-video.mp4");
  const inlineUps = fetchCalls.filter((c) => c.url.startsWith("/api/uploads"));
  assert.equal(inlineUps.length, 1);
  assert.equal(inlineUps[0].body, inlineReady);
  assert.ok(!inlineStrip.innerHTML.includes("data-inline-file-retry"));

  // 8) Paste path NEVER enters entry.file() backoff and keeps unreadable image non-retryable
  toastLog.length = 0;
  fetchCalls.length = 0;
  let pasteEntryCalls = 0;
  const input = getEl("#super-input");
  const deadPasteImg = makeFakeFile({ name: "clip.jpg", type: "image/jpeg", size: 12345, failRead: true });
  input.dispatch("paste", {
    clipboardData: {
      items: [{ kind: "file", type: "image/jpeg", webkitGetAsEntry: () => ({ isFile: true, file() { pasteEntryCalls++; } }), getAsFile: () => deadPasteImg }],
      files: [deadPasteImg],
      getData: () => "",
    },
  });
  await settle();
  assert.equal(pasteEntryCalls, 0, "paste path must NEVER call entry.file()");
  assert.equal(fetchCalls.filter((c) => c.url.startsWith("/api/uploads")).length, 0);
  assert.equal(form._files[0].retryable, false);
  assert.ok(!filesBox.innerHTML.includes("data-retry"));
  form._clearFiles();

  console.log("ALL_DRAG_VIDEO_UPLOAD_TESTS_OK");
})().catch((e) => { console.error(e); process.exit(1); });
`

	out, err := runNodeScript(t, script, appPath)
	if err != nil {
		t.Fatalf("node drag video upload test failed: %v\n%s", err, out)
	}
}
