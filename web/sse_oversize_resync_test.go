package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSSEOversizeResyncFrontendNoLoop verifies that both modular web/app.js and
// docs/demo/app.js handle backend `event: resync` (frame_too_large) signals
// smoothly without closing/reconnecting EventSource or entering a tight fetch
// loop across Leader + Follower tabs, hidden tabs, duplicate ETags, transient
// REST failures, and oversized BroadcastChannel fan-out.
func TestSSEOversizeResyncFrontendNoLoop(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	appJSPath := filepath.Join(tmpDir, "app.js")
	if err := os.WriteFile(appJSPath, AppJS(), 0o600); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	demoJSPath := filepath.Join("..", "docs", "demo", "app.js")

	script := `
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const webAppSrc = fs.readFileSync(process.argv[1], "utf8");
const demoAppSrc = fs.readFileSync(process.argv[2], "utf8");
const i18nSrc = fs.readFileSync(path.join(process.cwd(), "i18n.js"), "utf8");
const marker = "  boot();\n})();";

function makeResponse(body, opts = {}) {
  const status = opts.status ?? 200;
  const ok = opts.ok ?? (status >= 200 && status < 300);
  const etag = opts.etag ?? "";
  const raw = body == null ? "" : (typeof body === "string" ? body : JSON.stringify(body));
  return {
    status,
    ok,
    statusText: opts.statusText || "",
    headers: {
      get(k) {
        const low = String(k || "").toLowerCase();
        if (low === "etag") return etag || null;
        if (low === "content-type") return "application/json";
        return null;
      },
    },
    async text() { return raw; },
    async json() { return raw ? JSON.parse(raw) : {}; },
  };
}

function makeClassList() {
  const set = new Set();
  return {
    add(...cs) { for (const c of cs) if (c) set.add(c); },
    remove(...cs) { for (const c of cs) set.delete(c); },
    toggle(c, f) { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); return on; },
    contains(c) { return set.has(c); },
    toString() { return Array.from(set).join(" "); },
  };
}

function makeEl(id = "", tagName = "DIV") {
  const attrs = new Map(), styles = new Map();
  const cl = makeClassList();
  let html = "";
  const el = {
    id, tagName, localName: tagName.toLowerCase(), nodeType: 1,
    hidden: false, disabled: false, checked: false, open: false, inert: false, tabIndex: 0,
    value: "", textContent: "", title: "", href: "",
    get innerHTML() { return html; },
    set innerHTML(v) { html = String(v); },
    get className() { return cl.toString(); },
    set className(v) {
      for (const c of cl.toString().split(/\s+/).filter(Boolean)) cl.remove(c);
      for (const c of String(v || "").split(/\s+/).filter(Boolean)) cl.add(c);
    },
    style: {
      setProperty(k, v) { styles.set(k, String(v)); },
      getPropertyValue(k) { return styles.get(k) || ""; },
      removeProperty(k) { styles.delete(k); },
    },
    dataset: {}, classList: cl, children: [], selectedOptions: [], options: [],
    scrollTop: 0, scrollHeight: 400, clientHeight: 400, scrollWidth: 400, clientWidth: 400,
    offsetWidth: 320, offsetHeight: 42, offsetParent: {}, isConnected: true,
    _qs: {}, _qsa: {},
    addEventListener() {}, removeEventListener() {},
    querySelector(sel) { if (el._qs[sel]) return el._qs[sel]; const c = makeEl(id + ":" + sel); el._qs[sel] = c; return c; },
    querySelectorAll(sel) { return el._qsa[sel] || []; },
    setAttribute(k, v) { attrs.set(k, String(v)); if (k === "title") el.title = String(v); },
    getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
    removeAttribute(k) { attrs.delete(k); },
    hasAttribute(k) { return attrs.has(k); },
    closest() { return null; }, contains(n) { return n === el; }, matches() { return false; },
    append(...ns) { for (const n of ns) if (n && typeof n === "object") { n.parentNode = el; el.children.push(n); } },
    prepend(...ns) { for (const n of ns.reverse()) if (n && typeof n === "object") { n.parentNode = el; el.children.unshift(n); } },
    appendChild(c) { if (c && typeof c === "object") { c.parentNode = el; el.children.push(c); } return c; },
    removeChild(c) { const i = el.children.indexOf(c); if (i >= 0) el.children.splice(i, 1); return c; },
    replaceChildren(...ns) { el.children.length = 0; el.append(...ns); },
    get firstChild() { return el.children[0] || null; },
    get firstElementChild() { return el.children[0] || null; },
    remove() {}, after() {}, focus() {}, blur() {}, click() {}, scrollIntoView() {},
    getBoundingClientRect() { return { top: 0, bottom: 40, left: 0, right: 300, width: 300, height: 40 }; },
  };
  for (const k of ["parentNode", "parentElement"]) {
    Object.defineProperty(el, k, { value: null, writable: true, enumerable: false, configurable: true });
  }
  return el;
}

function createCluster() {
  let fakeNow = Date.parse("2026-12-30T10:00:00Z");
  const RealDate = Date;
  class FakeDate extends RealDate {
    constructor(...args) { super(...(args.length ? args : [fakeNow])); }
    static now() { return fakeNow; }
  }
  let timerSeq = 1;
  const timers = new Map();
  const sharedStorage = new Map();
  const bcByName = new Map();
  const esAll = [];
  const locksByName = new Map();

  const getLockState = (name) => {
    let st = locksByName.get(name);
    if (!st) { st = { holder: null, queue: [] }; locksByName.set(name, st); }
    return st;
  };
  const pumpLock = (name) => {
    const st = getLockState(name);
    if (st.holder || !st.queue.length) return;
    const next = st.queue.shift();
    st.holder = next;
    Promise.resolve().then(() => {
      if (st.holder !== next) return;
      Promise.resolve(next.cb({ name, mode: "exclusive" })).then(
        (val) => { if (st.holder === next) { st.holder = null; pumpLock(name); } next.resolve(val); },
        (err) => { if (st.holder === next) { st.holder = null; pumpLock(name); } next.reject(err); }
      );
    });
  };

  function makeBC(tab) {
    return class FakeBroadcastChannel {
      constructor(name) {
        this.name = String(name);
        this.onmessage = null;
        this.closed = false;
        this._tab = tab;
        if (!bcByName.has(this.name)) bcByName.set(this.name, new Set());
        bcByName.get(this.name).add(this);
      }
      postMessage(data) {
        if (this.closed) return;
        const cloned = JSON.parse(JSON.stringify(data));
        for (const peer of [...(bcByName.get(this.name) || [])]) {
          if (peer === this || peer.closed) continue;
          Promise.resolve().then(() => {
            if (!peer.closed) try { peer.onmessage?.({ data: JSON.parse(JSON.stringify(cloned)) }); } catch {}
          });
        }
      }
      close() {
        this.closed = true;
        this.onmessage = null;
        bcByName.get(this.name)?.delete(this);
      }
    };
  }

  function makeES(tab) {
    class FakeEventSource {
      static CONNECTING = 0;
      static OPEN = 1;
      static CLOSED = 2;
      constructor(url) {
        this.url = String(url);
        this.readyState = FakeEventSource.CONNECTING;
        this.closed = false;
        this.tab = tab;
        this._listeners = new Map();
        esAll.push(this);
        Promise.resolve().then(() => {
          if (this.closed) return;
          this.readyState = FakeEventSource.OPEN;
          try { this.onopen?.({ type: "open" }); } catch {}
        });
      }
      addEventListener(type, fn) {
        if (!this._listeners.has(type)) this._listeners.set(type, new Set());
        this._listeners.get(type).add(fn);
      }
      removeEventListener(type, fn) { this._listeners.get(type)?.delete(fn); }
      emit(type, data, lastEventId = "") {
        if (this.closed) return;
        const set = this._listeners.get(type);
        if (!set) return;
        for (const fn of [...set]) fn({ type, data: String(data), lastEventId: String(lastEventId) });
      }
      close() { this.closed = true; this.readyState = FakeEventSource.CLOSED; }
    }
    return FakeEventSource;
  }

  async function flushMicro(rounds = 8) {
    for (let i = 0; i < rounds; i++) await Promise.resolve();
  }
  async function advance(ms) {
    const target = fakeNow + ms;
    for (;;) {
      let next = null;
      for (const t of timers.values()) {
        if (!t.cleared && t.at <= target && (!next || t.at < next.at || (t.at === next.at && t.id < next.id))) {
          next = t;
        }
      }
      if (!next) break;
      fakeNow = next.at;
      if (next.repeat) next.at = fakeNow + next.delay;
      else timers.delete(next.id);
      try { next.fn(); } catch {}
      await flushMicro(4);
    }
    fakeNow = target;
    await flushMicro(4);
  }

  function spawnTab(appSrc, name, fetchImpl, opts = {}) {
    const tab = { name, hidden: !!opts.hidden, docListeners: new Map(), winListeners: new Map() };
    const els = new Map();
    const getEl = (id) => {
      if (!els.has(id)) els.set(id, makeEl(id));
      return els.get(id);
    };
    const doc = {
      get hidden() { return tab.hidden; },
      get visibilityState() { return tab.hidden ? "hidden" : "visible"; },
      documentElement: makeEl("html", "HTML"),
      body: makeEl("body", "BODY"),
      head: makeEl("head", "HEAD"),
      title: "Collie",
      activeElement: null,
      getElementById: (id) => getEl(id),
      querySelector: (sel) => (sel.startsWith("#") ? getEl(sel.slice(1)) : makeEl(sel)),
      querySelectorAll: () => [],
      createElement: (tag) => makeEl("", String(tag).toUpperCase()),
      createTextNode: (t) => ({ nodeType: 3, textContent: String(t) }),
      createDocumentFragment: () => makeEl("frag", "FRAG"),
      addEventListener(type, fn) {
        if (!tab.docListeners.has(type)) tab.docListeners.set(type, new Set());
        tab.docListeners.get(type).add(fn);
      },
      removeEventListener(type, fn) { tab.docListeners.get(type)?.delete(fn); },
    };
    const storage = {
      getItem: (k) => (sharedStorage.has(String(k)) ? sharedStorage.get(String(k)) : null),
      setItem: (k, v) => sharedStorage.set(String(k), String(v)),
      removeItem: (k) => sharedStorage.delete(String(k)),
    };
    const ctx = {
      console, Math, JSON, Set, Map, WeakMap, WeakSet, RegExp, Object, Array, String, Number, Boolean, Error, Promise, Symbol,
      URL, URLSearchParams, AbortController,
      Date: FakeDate,
      Intl,
      encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
      setTimeout(fn, delay = 0) {
        const id = timerSeq++;
        timers.set(id, { id, fn, at: fakeNow + Math.max(0, Number(delay) || 0), delay: Math.max(0, Number(delay) || 0), repeat: false, cleared: false });
        return id;
      },
      clearTimeout(id) { const t = timers.get(id); if (t) { t.cleared = true; timers.delete(id); } },
      setInterval(fn, delay = 100) {
        const id = timerSeq++;
        const d = Math.max(1, Number(delay) || 1);
        timers.set(id, { id, fn, at: fakeNow + d, delay: d, repeat: true, cleared: false });
        return id;
      },
      clearInterval(id) { const t = timers.get(id); if (t) { t.cleared = true; timers.delete(id); } },
      queueMicrotask: (fn) => Promise.resolve().then(fn),
      requestAnimationFrame: (fn) => { const id = timerSeq++; timers.set(id, { id, fn: () => fn(fakeNow), at: fakeNow + 16, delay: 16, repeat: false, cleared: false }); return id; },
      cancelAnimationFrame: (id) => timers.delete(id),
      document: doc,
      localStorage: storage,
      sessionStorage: storage,
      location: { protocol: "https:", host: "collie.local", origin: "https://collie.local", pathname: "/", search: "", hash: "" },
      history: { replaceState() {}, pushState() {} },
      navigator: {
        language: "zh-CN",
        languages: ["zh-CN"],
        userAgent: "Mozilla/5.0",
        locks: {
          request(lockName, lockOpts, cb) {
            if (typeof lockOpts === "function") { cb = lockOpts; lockOpts = {}; }
            return new Promise((resolve, reject) => {
              const st = getLockState(lockName);
              const entry = { tab, cb, resolve, reject };
              st.queue.push(entry);
              pumpLock(lockName);
            });
          },
        },
      },
      isSecureContext: true,
      innerWidth: 1280,
      innerHeight: 800,
      devicePixelRatio: 1,
      performance: { now: () => fakeNow },
      CSS: { escape: (s) => String(s) },
      ResizeObserver: class { observe() {} unobserve() {} disconnect() {} },
      IntersectionObserver: class { observe() {} unobserve() {} disconnect() {} },
      MutationObserver: class { observe() {} disconnect() {} },
      Event: class Event { constructor(t) { this.type = t; } },
      CustomEvent: class CustomEvent { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
      HTMLDialogElement: { prototype: {} },
      HTMLElement: function() {},
      Node: { ELEMENT_NODE: 1, TEXT_NODE: 3 },
      TextEncoder,
      getSelection: () => ({ isCollapsed: true, toString: () => "" }),
      matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
      getComputedStyle: () => ({ getPropertyValue: () => "" }),
      BroadcastChannel: makeBC(tab),
      EventSource: makeES(tab),
      fetch: fetchImpl,
      addEventListener(type, fn) {
        if (!tab.winListeners.has(type)) tab.winListeners.set(type, new Set());
        tab.winListeners.get(type).add(fn);
      },
      removeEventListener(type, fn) { tab.winListeners.get(type)?.delete(fn); },
      dispatchEvent() {},
    };
    ctx.window = ctx;
    ctx.self = ctx;
    ctx.globalThis = ctx;
    vm.runInNewContext(i18nSrc, ctx, { filename: "i18n.js" });

    const hook = [
      "  window.__testHooks = {",
      "    connect,",
      "    getSup: () => sup,",
      "    getLiveEv: () => liveEv,",
      "    getApiEtags: () => apiEtags,",
      "    getPendingSseResync: () => pendingSseResync,",
      "    setBooted: (v) => { booted = v; cachePreAuth = false; },",
      "    createSharedEventSource,",
      "  };",
      "  return;",
      "})();",
    ].join("\n");
    assert.ok(appSrc.includes(marker), "appSrc missing boot marker");
    vm.runInNewContext(appSrc.replace(marker, hook), ctx, { filename: name + ".js" });
    tab.ctx = ctx;
    tab.hooks = ctx.__testHooks;
    return tab;
  }

  return { esAll, flushMicro, advance, spawnTab };
}

async function runSuite(label, appSrc) {
  const c = createCluster();
  let superFetchCount = 0;
  let stateFetchCount = 0;
  let failSuperRest = false;
  let currentSuperPayload = {
    chat_revision: 1,
    router: { status: "idle", alive: true, kind: "claude" },
    entries: [{ id: "e1", role: "collie", text: "initial", thread: "chat:main", at: "2026-12-30T10:00:00Z" }],
    workers: [],
    pinned: [],
    topics: [],
    threads: [],
    queued: 0,
  };
  let currentSuperEtag = '"etag-big-1"';

  const fetchImpl = async (url) => {
    const u = String(url);
    if (u.includes("/api/super")) {
      superFetchCount++;
      if (failSuperRest) throw new Error("temporary network blip");
      return makeResponse(currentSuperPayload, { etag: currentSuperEtag });
    }
    if (u.includes("/api/state")) {
      stateFetchCount++;
      return makeResponse({ ok: true, agents: [], shells: [] }, { etag: '"state-big-1"' });
    }
    if (u.includes("/api/session")) return makeResponse({ ok: true });
    return makeResponse({ ok: true });
  };

  const t1 = c.spawnTab(appSrc, label + "-leader", fetchImpl);
  const t2 = c.spawnTab(appSrc, label + "-follower", fetchImpl);
  const t3 = c.spawnTab(appSrc, label + "-hidden", fetchImpl, { hidden: true });
  for (const tab of [t1, t2, t3]) {
    tab.hooks.setBooted(true);
    tab.hooks.connect();
  }
  await c.flushMicro(16);
  await c.advance(50);

  assert.equal(c.esAll.length, 1, label + ": 3 tabs must share strictly 1 native EventSource");
  const leaderES = c.esAll[0];
  assert.equal(leaderES.closed, false, label + ": leader EventSource must be open");

  // 1) Backend emits event:resync (frame_too_large) for super snapshot.
  currentSuperPayload.entries.push({ id: "e2", role: "collie", text: "recovered-via-rest", thread: "chat:main", at: "2026-12-30T10:00:05Z" });
  leaderES.emit("resync", JSON.stringify({
    event: "super",
    reason: "frame_too_large",
    bytes: 900000,
    limit: 524288,
    etag: '"etag-big-1"',
  }), '"etag-big-1"');
  await c.flushMicro(16);
  await c.advance(20);

  assert.equal(c.esAll.length, 1, label + ": resync must NEVER reconnect or open a new EventSource");
  assert.equal(leaderES.closed, false, label + ": leader EventSource must remain open on resync");
  assert.equal(superFetchCount, 2, label + ": visible Leader + visible Follower fetch snapshot (hidden tab deferred)");
  assert.equal(t1.hooks.getSup().entries.at(-1).text, "recovered-via-rest", label + ": Leader recovered full snapshot");
  assert.equal(t2.hooks.getSup().entries.at(-1).text, "recovered-via-rest", label + ": Follower recovered full snapshot");
  assert.equal(t3.hooks.getPendingSseResync(), true, label + ": hidden tab marks pendingSseResync without fetching");

  // 2) Duplicate resync with the already-applied ETag must short-circuit (zero extra fetches, zero reconnects).
  leaderES.emit("resync", JSON.stringify({
    event: "super",
    reason: "frame_too_large",
    bytes: 900000,
    limit: 524288,
    etag: '"etag-big-1"',
  }), '"etag-big-1"');
  await c.flushMicro(16);
  await c.advance(1500);
  assert.equal(superFetchCount, 2, label + ": duplicate resync for synced ETag must not refetch");
  assert.equal(c.esAll.length, 1, label + ": still strictly 1 EventSource");

  // 3) Repeated resyncs during transient REST failure must back off cleanly and never loop or reconnect.
  failSuperRest = true;
  const beforeFailFetches = superFetchCount;
  for (let i = 0; i < 6; i++) {
    leaderES.emit("resync", JSON.stringify({
      event: "super",
      reason: "frame_too_large",
      bytes: 920000,
      limit: 524288,
      etag: '"etag-fail-' + i + '"',
    }), '"etag-fail-' + i + '"');
    await c.advance(50);
  }
  assert.ok(superFetchCount - beforeFailFetches <= 4, label + ": rapid resync burst during failure must coalesce/backoff (got " + (superFetchCount - beforeFailFetches) + ")");
  assert.equal(c.esAll.length, 1, label + ": REST error during resync must never trigger EventSource reconnect loop");

  // 4) State resync fetches /api/state smoothly.
  failSuperRest = false;
  leaderES.emit("resync", JSON.stringify({
    event: "state",
    reason: "frame_too_large",
    bytes: 700000,
    limit: 524288,
    etag: '"state-big-1"',
  }), '"state-big-1"');
  await c.flushMicro(16);
  await c.advance(2000);
  assert.ok(stateFetchCount >= 2, label + ": state resync must fetch /api/state on visible tabs");
  assert.equal(c.esAll.length, 1, label + ": state resync must never reconnect EventSource");

  // 5) Shared SSE BroadcastChannel oversize guard downgrades huge Leader frames to resync for Followers.
  const bcEvents = [];
  const sharedL = t1.hooks.createSharedEventSource({
    channelKey: "bc-guard",
    eventTypes: ["ping", "super"],
    maxBroadcastBytes: 64,
    buildUrl: () => "/api/events",
  });
  const sharedF = t2.hooks.createSharedEventSource({
    channelKey: "bc-guard",
    eventTypes: ["ping", "super"],
    maxBroadcastBytes: 64,
    buildUrl: () => "/api/events",
  });
  sharedF.addEventListener("resync", (ev) => bcEvents.push({ type: "resync", data: JSON.parse(ev.data) }));
  sharedF.addEventListener("super", () => bcEvents.push({ type: "super" }));
  await c.flushMicro(16);
  await c.advance(40);
  const guardES = c.esAll[c.esAll.length - 1];
  guardES.emit("super", JSON.stringify({ big: "x".repeat(200) }), '"etag-bc-big"');
  await c.flushMicro(16);
  assert.equal(bcEvents.length, 1, label + ": Follower must receive 1 downgraded BC resync event");
  assert.equal(bcEvents[0].type, "resync", label + ": oversized BC fan-out must downgrade to resync");
  assert.equal(bcEvents[0].data.event, "super");
  assert.equal(bcEvents[0].data.reason, "frame_too_large");
  assert.equal(bcEvents[0].data.etag, '"etag-bc-big"');
  sharedL.close();
  sharedF.close();
}

(async () => {
  await runSuite("web", webAppSrc);
  await runSuite("demo", demoAppSrc);
  process.stdout.write("SSE_OVERSIZE_RESYNC_OK\n");
})().catch((err) => {
  console.error(err);
  process.exit(1);
});
`

	out, err := runNodeScript(t, "", script, appJSPath, demoJSPath)
	if err != nil {
		t.Fatalf("SSE oversize resync frontend test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "SSE_OVERSIZE_RESYNC_OK") {
		t.Fatalf("unexpected output: %s", string(out))
	}
}
