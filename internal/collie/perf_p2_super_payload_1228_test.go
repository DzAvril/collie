package collie

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestP2SuperActiveWorkerSlimAndSSEUnchangedBlocks verifies:
//  1. Default /api/super and SSE clip overlong active worker task/last_report/last_error/note
//     while preserving short tasks unclipped and keeping /api/super?workers=all,
//     /api/super/worker/{name}, and /api/super/show/{name} 100% lossless;
//  2. marshalSuperViewWithSlim produces fullJSON byte-for-byte identical to json.Marshal(sv)
//     across nil, empty, and populated TopicReadCursors and UIPrefs;
//  3. SSE frames emit topic_read_cursors_unchanged:true and ui_prefs_unchanged:true when those
//     blocks have not changed, emit fresh values immediately upon mutation, and omit cleanly
//     when TopicReadCursors becomes empty.
func TestP2SuperActiveWorkerSlimAndSSEUnchangedBlocks(t *testing.T) {
	t.Parallel()

	// 1) Byte-for-byte fullJSON fidelity across TopicReadCursors and UIPrefs combinations.
	for _, tc := range []struct {
		name    string
		cursors map[string]string
		uiPrefs *UIPrefsView
	}{
		{"both_nil", nil, nil},
		{"empty_cursors_with_prefs", map[string]string{}, &UIPrefsView{Coat: "shiba", PhrasePack: "default", UpdatedAt: 100}},
		{"populated_cursors_only", map[string]string{"topic:alpha": "e10", "e1": "e12"}, nil},
		{
			"both_populated",
			map[string]string{"topic:alpha": "e10", "topic:beta": "e25"},
			&UIPrefsView{Coat: "husky", PhrasePack: "custom", PhraseCustom: "checking\nverifying", DelegateDecisionEnabled: true, UpdatedAt: 200},
		},
	} {
		sv := superView{
			Router:           routerView{Status: "idle"},
			Pending:          []PendingItem{},
			Pinned:           []PinnedItem{{ID: "e1", Summary: "pin 1", Role: "collie"}},
			Workers:          []*Worker{{Name: "wk-1", Status: workerStatusWorking}},
			Entries:          []*Entry{{ID: "e1", Role: "collie", Thread: mainThread, Text: "hello"}},
			TopicReadCursors: tc.cursors,
			UIPrefs:          tc.uiPrefs,
		}
		want, err := json.Marshal(sv)
		if err != nil {
			t.Fatalf("%s json.Marshal: %v", tc.name, err)
		}
		got, _, _, _, err := marshalSuperViewWithSlim(sv, nil, nil, "")
		if err != nil {
			t.Fatalf("%s marshalSuperViewWithSlim: %v", tc.name, err)
		}
		if !bytes.Equal(got.fullJSON, want) {
			t.Fatalf("%s fullJSON mismatch:\n got=%s\nwant=%s", tc.name, string(got.fullJSON), string(want))
		}
		if (len(tc.cursors) > 0) != (got.hashes.topicReadCursors != "") {
			t.Fatalf("%s unexpected topicReadCursors hash %q for len=%d", tc.name, got.hashes.topicReadCursors, len(tc.cursors))
		}
		if (tc.uiPrefs != nil) != (got.hashes.uiPrefs != "") {
			t.Fatalf("%s unexpected uiPrefs hash %q for nil=%v", tc.name, got.hashes.uiPrefs, tc.uiPrefs == nil)
		}
	}

	// 2) End-to-end HTTP + SSE + CLI show verification.
	home := t.TempDir()
	dataDir := filepath.Join(home, ".collie")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	srv := &Server{token: "tok", home: home, dataDir: dataDir}
	sp, err := newSuper(srv, dataDir)
	if err != nil {
		t.Fatalf("newSuper: %v", err)
	}
	t.Cleanup(func() {
		sp.closeReadDB()
		_ = sp.db.Close()
	})
	srv.sup = sp

	ts := httptest.NewServer(srv.Routes())
	defer ts.Close()

	now := time.Now().UTC().Truncate(time.Second)
	longTask := "### Goal: optimize super payload\n" + strings.Repeat("detailed active worker instructions and constraints. ", 120) + "LONG_TASK_SENTINEL"
	longReport := "Progress update: " + strings.Repeat("benchmark output line and verification status. ", 40) + "LONG_REPORT_SENTINEL"
	longError := "Transient failure: " + strings.Repeat("diagnostic stack detail ", 35) + "LONG_ERROR_SENTINEL"
	longNote := "Runtime note: " + strings.Repeat("step detail ", 40) + "LONG_NOTE_SENTINEL"

	sp.mu.Lock()
	sp.st.Settings.Coat = "shiba"
	sp.st.Settings.UIPrefsUpdatedAt = 1000
	sp.st.TopicReadCursors = make(map[string]string, 80)
	for i := 0; i < 80; i++ {
		sp.st.TopicReadCursors[fmt.Sprintf("topic:perf-topic-%02d", i)] = fmt.Sprintf("e%d", 1000+i)
	}
	e1 := sp.addEntryLocked("collie", mainThread, "Initial status entry", "", "")
	e1.Topic = "perf-topic-00"
	e1.At = now.Add(-5 * time.Minute)
	sp.st.Workers["wk-long"] = &Worker{
		Name:       "wk-long",
		Label:      "Long Task Worker",
		Kind:       "codex",
		PaneID:     "w1:p1",
		Status:     workerStatusWorking,
		Thread:     mainThread,
		Topic:      "perf-topic-00",
		Task:       longTask,
		LastReport: longReport,
		LastError:  longError,
		Note:       longNote,
		CreatedAt:  now.Add(-4 * time.Minute),
	}
	sp.st.Workers["wk-short"] = &Worker{
		Name:      "wk-short",
		Label:     "Short Task Worker",
		Kind:      "claude",
		PaneID:    "w1:p2",
		Status:    workerStatusIdle,
		Thread:    mainThread,
		Topic:     "perf-topic-01",
		Task:      "Check unit test output",
		CreatedAt: now.Add(-3 * time.Minute),
	}
	sp.changedLocked()
	sp.mu.Unlock()
	if err := sp.flushErr(); err != nil {
		t.Fatalf("flush: %v", err)
	}

	call := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, req)
		return rec
	}

	// Default /api/super clips wk-long, keeps wk-short unclipped, and emits full cursors/ui_prefs without *_unchanged.
	recSup := call("/api/super")
	if recSup.Code != http.StatusOK {
		t.Fatalf("GET /api/super status=%d", recSup.Code)
	}
	var supV superView
	if err := json.Unmarshal(recSup.Body.Bytes(), &supV); err != nil {
		t.Fatalf("decode /api/super: %v", err)
	}
	if supV.TopicReadCursorsUnchanged || supV.UIPrefsUnchanged {
		t.Fatalf("GET /api/super must not emit topic_read_cursors_unchanged or ui_prefs_unchanged")
	}
	if len(supV.TopicReadCursors) != 80 || supV.UIPrefs == nil || supV.UIPrefs.Coat != "shiba" {
		t.Fatalf("GET /api/super missing cursors (%d) or ui_prefs (%+v)", len(supV.TopicReadCursors), supV.UIPrefs)
	}
	byName := map[string]*Worker{}
	for _, w := range supV.Workers {
		byName[w.Name] = w
	}
	if w := byName["wk-long"]; w == nil || !w.TaskClipped || !w.LastReportClipped || !w.LastErrorClipped || !w.NoteClipped {
		t.Fatalf("wk-long expected clipped flags on /api/super, got %+v", w)
	} else if strings.Contains(w.Task, "LONG_TASK_SENTINEL") || utf8.RuneCountInString(w.Task) > activeWorkerTaskMaxRunes+1 {
		t.Fatalf("wk-long task not truncated properly: runes=%d", utf8.RuneCountInString(w.Task))
	} else if !strings.HasPrefix(w.Task, "### Goal: optimize super payload") {
		t.Fatalf("wk-long task preview lost goal header: %q", w.Task)
	}
	if w := byName["wk-short"]; w == nil || w.TaskClipped || w.Task != "Check unit test output" {
		t.Fatalf("wk-short should remain unclipped, got %+v", w)
	}

	// GET /api/super/worker/{name} and GET /api/super/show/{name} stay 100% lossless.
	recDet := call("/api/super/worker/wk-long")
	if recDet.Code != http.StatusOK {
		t.Fatalf("GET /api/super/worker/wk-long status=%d", recDet.Code)
	}
	var det struct {
		Worker *Worker `json:"worker"`
	}
	if err := json.Unmarshal(recDet.Body.Bytes(), &det); err != nil {
		t.Fatalf("decode worker detail: %v", err)
	}
	if det.Worker == nil || det.Worker.TaskClipped || det.Worker.LastReportClipped || det.Worker.LastErrorClipped || det.Worker.NoteClipped {
		t.Fatalf("/api/super/worker must clear clipped flags: %+v", det.Worker)
	}
	if !strings.Contains(det.Worker.Task, "LONG_TASK_SENTINEL") || !strings.Contains(det.Worker.LastReport, "LONG_REPORT_SENTINEL") ||
		!strings.Contains(det.Worker.LastError, "LONG_ERROR_SENTINEL") || !strings.Contains(det.Worker.Note, "LONG_NOTE_SENTINEL") {
		t.Fatalf("/api/super/worker must return lossless fields")
	}

	recShow := call("/api/super/show/wk-long")
	if recShow.Code != http.StatusOK {
		t.Fatalf("GET /api/super/show/wk-long status=%d", recShow.Code)
	}
	if !strings.Contains(recShow.Body.String(), "LONG_TASK_SENTINEL") || !strings.Contains(recShow.Body.String(), "LONG_REPORT_SENTINEL") {
		t.Fatalf("GET /api/super/show/wk-long (collie show) must remain 100%% lossless")
	}

	// SSE stream verification: Frame 1 full, Frame 2 unchanged cursors+ui_prefs, Frame 3 ui_prefs changed,
	// Frame 4 cursors changed, Frame 5 cursors cleared.
	bc := srv.broadcaster()
	bc.coalesceInterval = -1
	frames, cancel := startSSETestReader(t, ts.URL+"/api/super/events", "tok")
	defer cancel()

	f1 := waitSSEFrame(t, frames, 5*time.Second, func(f sseFrame) bool { return f.event == "super" }, "initial full frame")
	f1Raw := f1.data
	var v1 superView
	if err := json.Unmarshal([]byte(f1Raw), &v1); err != nil {
		t.Fatalf("decode f1: %v", err)
	}
	if v1.TopicReadCursorsUnchanged || v1.UIPrefsUnchanged || len(v1.TopicReadCursors) != 80 || v1.UIPrefs == nil {
		t.Fatalf("f1 expected full topic_read_cursors & ui_prefs, got unchanged=(%v,%v) len=%d",
			v1.TopicReadCursorsUnchanged, v1.UIPrefsUnchanged, len(v1.TopicReadCursors))
	}

	// Frame 2: toggle paused (unrelated scalar) -> BOTH topic_read_cursors and ui_prefs omitted via *_unchanged:true.
	sp.mu.Lock()
	sp.st.Settings.Paused = true
	sp.changedLocked()
	sp.mu.Unlock()

	f2 := waitSSEFrame(t, frames, 5*time.Second, func(f sseFrame) bool {
		return f.event == "super" && strings.Contains(f.data, `"paused":true`)
	}, "paused unchanged frame")
	f2Raw := f2.data
	var v2 superView
	if err := json.Unmarshal([]byte(f2Raw), &v2); err != nil {
		t.Fatalf("decode f2: %v", err)
	}
	if !v2.TopicReadCursorsUnchanged || len(v2.TopicReadCursors) != 0 {
		t.Fatalf("f2 expected topic_read_cursors_unchanged=true with omitted map, got unchanged=%v len=%d",
			v2.TopicReadCursorsUnchanged, len(v2.TopicReadCursors))
	}
	if !v2.UIPrefsUnchanged || v2.UIPrefs != nil {
		t.Fatalf("f2 expected ui_prefs_unchanged=true with omitted object, got unchanged=%v prefs=%+v",
			v2.UIPrefsUnchanged, v2.UIPrefs)
	}
	if strings.Contains(f2Raw, "perf-topic-00") || strings.Contains(f2Raw, `"coat":"shiba"`) {
		t.Fatalf("f2 raw JSON unexpectedly retained omitted cursors or ui_prefs: %s", f2Raw)
	}

	// Frame 3: update ui_prefs only -> emits fresh ui_prefs while keeping topic_read_cursors_unchanged=true.
	sp.mu.Lock()
	sp.st.Settings.Coat = "husky"
	sp.st.Settings.UIPrefsUpdatedAt = 2000
	sp.changedLocked()
	sp.mu.Unlock()

	f3 := waitSSEFrame(t, frames, 5*time.Second, func(f sseFrame) bool {
		return f.event == "super" && strings.Contains(f.data, `"coat":"husky"`)
	}, "ui_prefs updated frame")
	f3Raw := f3.data
	var v3 superView
	if err := json.Unmarshal([]byte(f3Raw), &v3); err != nil {
		t.Fatalf("decode f3: %v", err)
	}
	if !v3.TopicReadCursorsUnchanged || v3.UIPrefsUnchanged || v3.UIPrefs == nil || v3.UIPrefs.Coat != "husky" {
		t.Fatalf("f3 expected fresh ui_prefs(husky) + topic_read_cursors_unchanged=true, got %+v", v3)
	}

	// Frame 4: update topic_read_cursors only -> emits fresh cursors while keeping ui_prefs_unchanged=true.
	sp.mu.Lock()
	sp.st.TopicReadCursors["topic:perf-topic-00"] = "e9999"
	sp.changedLocked()
	sp.mu.Unlock()

	f4 := waitSSEFrame(t, frames, 5*time.Second, func(f sseFrame) bool {
		return f.event == "super" && strings.Contains(f.data, `"e9999"`)
	}, "topic_read_cursors updated frame")
	f4Raw := f4.data
	var v4 superView
	if err := json.Unmarshal([]byte(f4Raw), &v4); err != nil {
		t.Fatalf("decode f4: %v", err)
	}
	if v4.TopicReadCursorsUnchanged || !v4.UIPrefsUnchanged || v4.TopicReadCursors["topic:perf-topic-00"] != "e9999" {
		t.Fatalf("f4 expected fresh topic_read_cursors + ui_prefs_unchanged=true, got unchanged=(%v,%v)",
			v4.TopicReadCursorsUnchanged, v4.UIPrefsUnchanged)
	}

	// Frame 5: clear topic_read_cursors -> emits topic_read_cursors_unchanged=false and empty/nil map.
	sp.mu.Lock()
	sp.st.TopicReadCursors = nil
	sp.changedLocked()
	sp.mu.Unlock()

	f5 := waitSSEFrame(t, frames, 5*time.Second, func(f sseFrame) bool {
		return f.event == "super" && !strings.Contains(f.data, `"topic_read_cursors"`) && !strings.Contains(f.data, `"topic_read_cursors_unchanged"`)
	}, "topic_read_cursors cleared frame")
	f5Raw := f5.data
	var v5 superView
	if err := json.Unmarshal([]byte(f5Raw), &v5); err != nil {
		t.Fatalf("decode f5: %v", err)
	}
	if v5.TopicReadCursorsUnchanged || len(v5.TopicReadCursors) != 0 || !v5.UIPrefsUnchanged {
		t.Fatalf("f5 expected cleared cursors (unchanged=false, len=0) + ui_prefs_unchanged=true, got unchanged=(%v,%v) len=%d",
			v5.TopicReadCursorsUnchanged, v5.UIPrefsUnchanged, len(v5.TopicReadCursors))
	}

	t.Logf("P2 SSE steady delta: full=%dB -> unchanged=%dB (-%.1f%%)",
		len(f1Raw), len(f2Raw), float64(len(f1Raw)-len(f2Raw))*100/float64(len(f1Raw)))
}

// TestP2FrontendSSEUnchangedAndActiveWorkerDetailHydrationJS verifies the browser runtime:
//  1. normSup & expandMainSSESnapshot preserve topic_read_cursors and ui_prefs on *_unchanged frames,
//     apply updates when changed, and clear cursors when omitted without *_unchanged;
//  2. Opening an active worker drawer with task_clipped=true hydrates full task via /api/super/worker/{name}
//     when in startup placeholder (no transcript messages yet) and caches it in resolveWorkerContextFor.
func TestP2FrontendSSEUnchangedAndActiveWorkerDetailHydrationJS(t *testing.T) {
	t.Parallel()
	requireNode(t)

	script := `
const fs = require("node:fs");
const vm = require("node:vm");
const assert = require("node:assert/strict");

const bundle = require("./scripts/web-bundle.cjs");
const appSrc = bundle.readWebAppJS();
const workerSrc = bundle.readWebAppWorkerJS();
const i18nSrc = fs.readFileSync("web/i18n.js", "utf8");

function makeClassList(el) {
  const set = new Set();
  return {
    add(...cs) { cs.forEach((c) => c && set.add(c)); el._cls = [...set].join(" "); },
    remove(...cs) { cs.forEach((c) => set.delete(c)); el._cls = [...set].join(" "); },
    toggle(c, f) { const on = f === undefined ? !set.has(c) : !!f; if (on) set.add(c); else set.delete(c); el._cls = [...set].join(" "); return on; },
    contains(c) { return set.has(c); },
  };
}
function makeEl(id = "", tag = "DIV") {
  const el = {
    id, tagName: tag, nodeType: 1, hidden: false, open: false, disabled: false, value: "",
    textContent: "", innerHTML: "", title: "", dataset: {}, style: { setProperty() {}, removeProperty() {} },
    children: [], parentElement: null, isConnected: true, clientHeight: 600, clientWidth: 480, scrollHeight: 600, scrollTop: 0,
    _attrs: new Map(),
    setAttribute(k, v) { this._attrs.set(k, String(v)); },
    getAttribute(k) { return this._attrs.has(k) ? this._attrs.get(k) : null; },
    removeAttribute(k) { this._attrs.delete(k); },
    hasAttribute(k) { return this._attrs.has(k); },
    addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
    querySelector(sel) { return sel === "dialog[open]" ? null : makeEl(sel); }, querySelectorAll() { return []; },
    closest() { return null; }, contains() { return false; },
    append(...xs) { this.children.push(...xs); }, appendChild(x) { this.children.push(x); return x; },
    replaceChildren(...xs) { this.children = xs; },
    focus() {}, blur() {}, getBoundingClientRect: () => ({ top: 0, bottom: 600, left: 0, right: 480, width: 480, height: 600 }),
  };
  el.classList = makeClassList(el);
  return el;
}

const byId = new Map();
const getEl = (id) => {
  if (!byId.has(id)) byId.set(id, makeEl(id));
  return byId.get(id);
};
getEl("super-thread").parentElement = makeEl("super-scroller");
const rootEl = makeEl("html", "HTML");
const bodyEl = makeEl("body", "BODY");
const storage = new Map();
const fetchCalls = [];
let uiPrefsApplyCalls = 0;

const ctx = {
  console, Math, Date, JSON, RegExp, Array, Object, String, Number, Boolean, Set, Map, WeakMap, Promise, Error,
  URL, URLSearchParams, encodeURIComponent, decodeURIComponent, parseInt, parseFloat, isNaN, isFinite,
  setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
  requestAnimationFrame: (cb) => { cb(0); return 1; }, cancelAnimationFrame() {},
  queueMicrotask: (fn) => Promise.resolve().then(fn),
  performance: { now: () => 1000 },
  innerWidth: 1440, innerHeight: 900, devicePixelRatio: 1,
  navigator: { clipboard: { writeText: async () => {} }, userAgent: "Mozilla/5.0" },
  location: { protocol: "http:", host: "127.0.0.1:7788", origin: "http://127.0.0.1:7788", pathname: "/", search: "", hash: "#/collie" },
  history: { replaceState() {}, pushState() {} },
  localStorage: {
    getItem: (k) => (storage.has(k) ? storage.get(k) : null),
    setItem: (k, v) => storage.set(k, String(v)),
    removeItem: (k) => storage.delete(k),
  },
  sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
  addEventListener() {}, removeEventListener() {}, dispatchEvent() {},
  CSS: { escape: (s) => s, supports: () => true },
  HTMLDialogElement: { prototype: { closedBy: "any" } },
  HTMLElement: class {}, Element: class {}, Node: class {},
  Event: class { constructor(t) { this.type = t; } },
  CustomEvent: class { constructor(t, o) { this.type = t; this.detail = o?.detail; } },
  EventSource: class { addEventListener() {} close() {} },
  ResizeObserver: class { observe() {} disconnect() {} },
  IntersectionObserver: class { observe() {} disconnect() {} },
  MutationObserver: class { observe() {} disconnect() {} },
  fetch: async (url) => {
    const u = String(url);
    fetchCalls.push(u);
    if (u === "/api/super/worker/wk-live-clipped") {
      return {
        ok: true, status: 200, headers: { get: () => "application/json" },
        text: async () => JSON.stringify({
          worker: {
            name: "wk-live-clipped",
            status: "working",
            pane_id: "w1:p9",
            task: "FULL_UNCLIPPED_ACTIVE_TASK_BODY",
            last_error: "FULL_UNCLIPPED_ERROR_DETAIL",
            task_clipped: false,
            last_error_clipped: false,
          },
        }),
      };
    }
    return { ok: true, status: 200, headers: { get: () => "application/json" }, text: async () => "{}" };
  },
  document: {
    hidden: false, visibilityState: "visible", activeElement: null, hasFocus: () => true,
    head: getEl("head"), body: bodyEl, documentElement: rootEl, title: "Collie",
    addEventListener() {}, removeEventListener() {},
    querySelector(sel) {
      if (sel && sel.startsWith("#") && !sel.includes(" ")) return getEl(sel.slice(1));
      return makeEl(sel);
    },
    querySelectorAll: () => [],
    getElementById: (id) => getEl(id),
    createElement: (tag) => makeEl("", tag),
    createTextNode: (s) => ({ textContent: s }),
    createDocumentFragment: () => makeEl(),
  },
};
ctx.window = ctx; ctx.globalThis = ctx; ctx.self = ctx;
vm.createContext(ctx);
vm.runInContext(i18nSrc, ctx, { filename: "web/i18n.js" });

  // Static check: 00b-shared-sse.js SLIM_SUPER_RE covers topic_read_cursors and ui_prefs unchanged flags.
  assert.match(appSrc, /ended_worker_index\|topic_read_cursors\|ui_prefs\)_unchanged/, "SLIM_SUPER_RE must include topic_read_cursors and ui_prefs");

  const marker = "  boot();\n})();";
  const idx = appSrc.lastIndexOf(marker);
  assert.ok(idx >= 0);
  const injected = appSrc.slice(0, idx) + "\n" +
    "  const __origApplyUIPrefs = applyUIPrefsFromHub;\n" +
    "  applyUIPrefsFromHub = (...args) => { globalThis.__uiPrefsApplyCount = (globalThis.__uiPrefsApplyCount || 0) + 1; return __origApplyUIPrefs(...args); };\n" +
    "  globalThis.__T = {\n" +
    "    normSup, expandMainSSESnapshot, createSharedEventSource, getDelegateDecisionPref,\n" +
    "    setSup: (s) => { sup = normSup(s); return sup; },\n" +
    "    getSup: () => sup,\n" +
    "    setState: (st) => { localState = st; state = mergedState(); },\n" +
    "    setLiveSynced: (v) => { liveSuperSynced = !!v; },\n" +
    "    mountWorker: () => mountAppWorkerIfRegistered(),\n" +
    "  };\n})();";
vm.runInContext(injected, ctx, { filename: "web/app.js" });
vm.runInContext(workerSrc.replace("  return __workerExport;\n};",
  "  __workerExport._test = { resolveWorkerContextFor, fetchWdWorkerDetail, wdDetailCacheKey, syncWorkerDrawerMeta };\n  return __workerExport;\n};"), ctx, { filename: "web/app-worker.js" });

(async () => {
  const T = ctx.__T;
  T.setLiveSynced(true);

  // 1) Initial full snapshot populates topic_read_cursors and ui_prefs.
  const s1 = T.setSup({
    chat_revision: 5,
    entries: [{ id: "e10", role: "collie", text: "ok" }],
    workers: [{ name: "wk-live-clipped", status: "working", pane_id: "w1:p9", task: "Short preview…", task_clipped: true, last_error: "Err…", last_error_clipped: true }],
    pinned: [],
    topic_read_cursors: { "topic:a": "e10", "topic:b": "e9" },
    ui_prefs: { coat: "shiba", phrase_pack: "default", delegate_decision_enabled: true, updated_at: 100 },
  });
  assert.deepEqual(s1.topic_read_cursors, { "topic:a": "e10", "topic:b": "e9" });
  assert.equal(s1.ui_prefs.coat, "shiba");
  const applyAfterS1 = ctx.__uiPrefsApplyCount || 0;
  assert.ok(applyAfterS1 >= 1, "initial ui_prefs must invoke applyUIPrefsFromHub");

  // 2) Delta frame with topic_read_cursors_unchanged + ui_prefs_unchanged preserves both without re-running applyUIPrefsFromHub.
  const expanded = T.expandMainSSESnapshot("super", JSON.stringify({
    chat_revision: 5,
    pinned_unchanged: true,
    workers_unchanged: true,
    entries_unchanged: true,
    topic_read_cursors_unchanged: true,
    ui_prefs_unchanged: true,
  }), "");
  const expObj = JSON.parse(expanded);
  assert.deepEqual(expObj.topic_read_cursors, { "topic:a": "e10", "topic:b": "e9" }, "expandMainSSESnapshot restores topic_read_cursors");
  assert.equal(expObj.ui_prefs.coat, "shiba", "expandMainSSESnapshot restores ui_prefs");
  assert.equal("topic_read_cursors_unchanged" in expObj, false);
  assert.equal("ui_prefs_unchanged" in expObj, false);

  const s2 = T.setSup({
    chat_revision: 5,
    pinned_unchanged: true,
    workers_unchanged: true,
    entries_unchanged: true,
    topic_read_cursors_unchanged: true,
    ui_prefs_unchanged: true,
    delegate_decision: { enabled: false, label: "Independent Update" },
  });
  assert.deepEqual(s2.topic_read_cursors, { "topic:a": "e10", "topic:b": "e9" }, "normSup preserves topic_read_cursors when unchanged");
  assert.equal(s2.ui_prefs.coat, "shiba", "normSup preserves ui_prefs when unchanged");
  assert.equal(ctx.__uiPrefsApplyCount, applyAfterS1, "unchanged ui_prefs must skip redundant applyUIPrefsFromHub");
  const delPref = T.getDelegateDecisionPref();
  assert.equal(delPref.enabled, false, "delegate_decision.enabled must still apply even when ui_prefs_unchanged is true");
  assert.equal(delPref.label, "Independent Update", "delegate_decision.label must still apply even when ui_prefs_unchanged is true");

  // 3) Frame omitting topic_read_cursors WITHOUT unchanged flag clears cursors cleanly; fresh ui_prefs applies immediately.
  const s3 = T.setSup({
    chat_revision: 5,
    pinned_unchanged: true,
    workers_unchanged: true,
    entries_unchanged: true,
    ui_prefs: { coat: "husky", phrase_pack: "default", delegate_decision_enabled: true, updated_at: 200 },
  });
  assert.equal(s3.topic_read_cursors, undefined, "omitted topic_read_cursors without unchanged flag must clear map");
  assert.equal(s3.ui_prefs.coat, "husky", "updated ui_prefs must replace cached value");
  assert.equal(ctx.__uiPrefsApplyCount, applyAfterS1 + 1, "changed ui_prefs must invoke applyUIPrefsFromHub");

  // 4) Active worker drawer detail hydration merges cached unclipped task/error over clipped sup.workers entry.
  const W = T.mountWorker()._test;
  const beforeCtx = W.resolveWorkerContextFor("wk-live-clipped", "w1:p9", "", false);
  assert.equal(beforeCtx.supW.task_clipped, true);
  assert.equal(beforeCtx.supW.task, "Short preview…");

  const det = await W.fetchWdWorkerDetail("wk-live-clipped", beforeCtx.supW);
  assert.ok(det && det.worker, "fetchWdWorkerDetail fetches active worker detail");
  assert.ok(fetchCalls.includes("/api/super/worker/wk-live-clipped"), "called /api/super/worker/wk-live-clipped");

  const afterCtx = W.resolveWorkerContextFor("wk-live-clipped", "w1:p9", "", false);
  assert.equal(afterCtx.supW.task_clipped, false, "resolveWorkerContextFor merges unclipped detail for active worker");
  assert.equal(afterCtx.supW.task, "FULL_UNCLIPPED_ACTIVE_TASK_BODY");
  assert.equal(afterCtx.supW.last_error, "FULL_UNCLIPPED_ERROR_DETAIL");

  // 4b) wdDetailCacheKey invalidates on retry_count or last_error changes.
  const kBase = W.wdDetailCacheKey("wk-live-clipped", { created_at: "t1", report_at: "r1", status: "working", retry_count: 0, last_error: "errA" });
  const kRetry = W.wdDetailCacheKey("wk-live-clipped", { created_at: "t1", report_at: "r1", status: "working", retry_count: 1, last_error: "errA" });
  const kErr = W.wdDetailCacheKey("wk-live-clipped", { created_at: "t1", report_at: "r1", status: "working", retry_count: 0, last_error: "errB" });
  assert.notEqual(kBase, kRetry, "wdDetailCacheKey must include retry_count");
  assert.notEqual(kBase, kErr, "wdDetailCacheKey must include last_error digest");

  // 5) Multi-tab shared SSE: frames carrying ONLY topic_read_cursors_unchanged or ui_prefs_unchanged
  //    must be classified as slim=true so late-joining Followers receive expanded full snapshots
  //    and behind Followers trigger requestSync(true) instead of applying partial frames.
  {
    const channels = new Map();
    const postedByChannel = [];
    class FakeBC {
      constructor(name) {
        this.name = name;
        this.onmessage = null;
        if (!channels.has(name)) channels.set(name, new Set());
        channels.get(name).add(this);
      }
      postMessage(msg) {
        postedByChannel.push({ from: this, msg });
        for (const peer of [...(channels.get(this.name) || [])]) {
          if (peer !== this && typeof peer.onmessage === "function") peer.onmessage({ data: msg });
        }
      }
      close() { channels.get(this.name)?.delete(this); }
    }
    let lastNativeES = null;
    class FakeES {
      constructor(url) { this.url = url; this.readyState = 1; this._ls = new Map(); lastNativeES = this; }
      addEventListener(t, fn) { if (!this._ls.has(t)) this._ls.set(t, []); this._ls.get(t).push(fn); }
      emit(t, ev) { for (const fn of (this._ls.get(t) || [])) fn(ev); }
      close() { this.readyState = 2; }
    }
    FakeES.CONNECTING = 0; FakeES.OPEN = 1; FakeES.CLOSED = 2;
    const origBC = ctx.BroadcastChannel, origES = ctx.EventSource, origST = ctx.setTimeout;
    const timerCbs = [];
    ctx.BroadcastChannel = FakeBC;
    ctx.EventSource = FakeES;
    ctx.setTimeout = (fn) => { timerCbs.push(fn); return timerCbs.length; };
    try {
      T.setSup({
        chat_revision: 9,
        entries: [{ id: "e10", role: "collie", text: "ok" }],
        workers: [],
        pinned: [],
        topic_read_cursors: { "topic:a": "e10" },
        ui_prefs: { coat: "shiba", updated_at: 100 },
      });
      let leaderEtag = "etag-1";
      const leaderES = T.createSharedEventSource({
        channelKey: "p2-slim-test",
        buildUrl: () => "/api/super/events",
        getEtags: () => ({ super: leaderEtag }),
        expandSnapshot: (ev, raw, lid) => T.expandMainSSESnapshot(ev, raw, lid),
      });
      // Flush start() microtask and fire claim timer so leaderES becomes leader and opens FakeES.
      await Promise.resolve();
      while (timerCbs.length) timerCbs.shift()();
      assert.ok(lastNativeES, "leader must open native EventSource");

      // Leader receives initial full frame (etag-1) then a frame with ONLY topic_read_cursors_unchanged:true (etag-2).
      const fullPayload = JSON.stringify({ chat_revision: 9, entries: [{ id: "e10", role: "collie", text: "ok" }], workers: [], pinned: [], topic_read_cursors: { "topic:a": "e10" }, ui_prefs: { coat: "shiba", updated_at: 100 } });
      lastNativeES.emit("super", { type: "super", data: fullPayload, lastEventId: "etag-1" });
      leaderEtag = "etag-2";
      const cursorsOnlySlim = JSON.stringify({ chat_revision: 9, entries: [{ id: "e10", role: "collie", text: "ok" }], workers: [], pinned: [], topic_read_cursors_unchanged: true, ui_prefs: { coat: "husky", updated_at: 101 } });
      lastNativeES.emit("super", { type: "super", data: cursorsOnlySlim, lastEventId: "etag-2" });

      const evMsg = [...postedByChannel].reverse().find((x) => x.msg?.t === "ev" && x.msg?.lid === "etag-2")?.msg;
      assert.ok(evMsg, "leader must broadcast super ev for etag-2");
      assert.equal(evMsg.slim, true, "frame with ONLY topic_read_cursors_unchanged:true must be marked slim=true");

      // Late-joining Follower requests sync -> Leader must expand topic_read_cursors_unchanged before sending sync-res!
      const lateBC = new FakeBC("collie:sse:v1:p2-slim-test");
      let syncRes = null;
      lateBC.onmessage = (e) => { if (e?.data?.t === "sync-res" && e.data.to === "late-follower") syncRes = e.data; };
      lateBC.postMessage({ t: "sync-req", from: "late-follower", etags: {}, force: true });
      assert.ok(syncRes && syncRes.snapshots && syncRes.snapshots.length === 1, "late follower must receive expanded super snapshot");
      const lateSnap = JSON.parse(syncRes.snapshots[0].data);
      assert.deepEqual(lateSnap.topic_read_cursors, { "topic:a": "e10" }, "late follower snapshot must retain topic_read_cursors");
      assert.equal("topic_read_cursors_unchanged" in lateSnap, false, "late follower snapshot must strip topic_read_cursors_unchanged");

      // Behind Follower receiving a frame with ONLY ui_prefs_unchanged:true must requestSync(true) and NOT emit partial frame locally.
      let followerEtag = "etag-0";
      const followerSuperEvents = [];
      const followerES = T.createSharedEventSource({
        channelKey: "p2-slim-test",
        buildUrl: () => "/api/super/events",
        getEtags: () => ({ super: followerEtag }),
      });
      followerES.addEventListener("super", (ev) => followerSuperEvents.push(ev));
      const beforePosts = postedByChannel.length;
      leaderEtag = "etag-3";
      const prefsOnlySlim = JSON.stringify({ chat_revision: 9, entries: [{ id: "e10", role: "collie", text: "ok" }], workers: [], pinned: [], topic_read_cursors: { "topic:a": "e10" }, ui_prefs_unchanged: true });
      lastNativeES.emit("super", { type: "super", data: prefsOnlySlim, lastEventId: "etag-3" });
      const newPosts = postedByChannel.slice(beforePosts).map((x) => x.msg);
      const ev3 = newPosts.find((m) => m?.t === "ev" && m?.lid === "etag-3");
      assert.equal(ev3?.slim, true, "frame with ONLY ui_prefs_unchanged:true must be marked slim=true");
      const resyncReq = newPosts.find((m) => m?.t === "sync-req" && m?.force === true);
      assert.ok(resyncReq, "behind follower must emit forced sync-req when receiving slim ui_prefs_unchanged frame");
      // FakeBC delivers Leader's sync-res synchronously: verify Follower received ONLY the expanded full snapshot (never the raw partial frame).
      assert.equal(followerSuperEvents.length, 1, "behind follower emits exactly one catch-up snapshot after sync-res");
      const caughtUp = JSON.parse(followerSuperEvents[0].data);
      assert.equal("ui_prefs_unchanged" in caughtUp, false, "behind follower must never receive raw ui_prefs_unchanged partial frame");
      assert.equal(caughtUp.ui_prefs?.coat, "shiba", "behind follower catches up with expanded ui_prefs from leader");

      followerES.close();
      lateBC.close();
      leaderES.close();
    } finally {
      ctx.BroadcastChannel = origBC;
      ctx.EventSource = origES;
      ctx.setTimeout = origST;
    }
  }

  console.log("P2_FRONTEND_SSE_AND_ACTIVE_HYDRATION_OK");
})().catch((err) => { console.error(err); process.exit(1); });
`
	out, err := runNodeTest(t, filepath.Join("..", ".."), script)
	if err != nil {
		t.Fatalf("P2 frontend JS test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "P2_FRONTEND_SSE_AND_ACTIVE_HYDRATION_OK") {
		t.Fatalf("unexpected P2 frontend JS output:\n%s", string(out))
	}
}
