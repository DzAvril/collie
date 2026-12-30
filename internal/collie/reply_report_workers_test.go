package collie

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestReplyReportWorkersAttributionAndPersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "herd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	st, err := loadState(db, dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := &Server{token: "test-tok", home: dir, web: fstest.MapFS{}}
	sp := &Super{s: srv, db: db, dir: dir, st: st, subs: map[chan struct{}]bool{}}
	srv.sup = sp
	mux := http.NewServeMux()
	srv.superRoutes(mux)

	now := time.Now().UTC().Truncate(time.Second)
	sp.mu.Lock()
	uAsk := sp.addEntryLocked("user", mainThread, "排查订单接口延迟并核对发布说明", "", "")
	uAsk.At = now.Add(-10 * time.Minute)
	uAsk.Topic = "发布准备"

	sp.st.Workers["wk-perf"] = &Worker{
		ID: "w_perf_1", Name: "wk-perf", Label: "接口压测", Kind: "codex", Thread: mainThread,
		OriginEntry: uAsk.ID, Topic: "发布准备", CreatedAt: now.Add(-9 * time.Minute),
		Status: "done", Ended: true, LastReport: "## 压测原版\n\n| 指标 | 数值 |\n|---|---|\n| P99 | 28ms |",
	}
	sp.st.Workers["wk-notes"] = &Worker{
		ID: "w_notes_2", Name: "wk-notes", Label: "发布说明", Kind: "claude", Thread: mainThread,
		OriginEntry: uAsk.ID, Topic: "发布准备", CreatedAt: now.Add(-8 * time.Minute),
		Status: "done", Ended: true, LastReport: "完整发布说明已整理。",
	}
	sp.st.Workers["wk-raw"] = &Worker{
		ID: "w_raw_3", Name: "wk-raw", Kind: "codex", Thread: mainThread,
		Topic: "发布准备", CreatedAt: now.Add(-7 * time.Minute),
	}

	tPerf := sp.ingestWorkerEventLocked(sp.st.Workers["wk-perf"], workerTriggerReport,
		"report from wk-perf:\nP99 降至 28ms", "P99 降至 28ms", "wk-perf 回报：P99 降至 28ms", "done")
	tNotes := sp.ingestWorkerEventLocked(sp.st.Workers["wk-notes"], workerTriggerReport,
		"report from wk-notes:\n发布说明完成", "发布说明完成", "wk-notes 回报：发布说明完成", "done")
	sp.mu.Unlock()

	postReply := func(payload map[string]any) (*Entry, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/super/reply", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer test-tok")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /api/super/reply status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode resp: %v", err)
		}
		id, _ := resp["entry"].(string)
		sp.mu.Lock()
		ent := sp.findEntryLocked(id)
		sp.mu.Unlock()
		if ent == nil {
			t.Fatalf("created entry %q not found", id)
		}
		return ent, resp
	}

	// 1) --re <worker-trigger> automatically populates ReportWorkers with Name, WorkerID, Label.
	eRe, _ := postReply(map[string]any{"text": "压测完成，P99 降到 28ms。", "re": tPerf.ID, "topic": "发布准备"})
	if len(eRe.ReportWorkers) != 1 || eRe.ReportWorkers[0].Name != "wk-perf" || eRe.ReportWorkers[0].WorkerID != "w_perf_1" || eRe.ReportWorkers[0].Label != "接口压测" {
		t.Fatalf("--re worker trigger ReportWorkers = %+v, want [wk-perf/w_perf_1/接口压测]", eRe.ReportWorkers)
	}
	if eRe.Re == nil || eRe.Re.Entry != uAsk.ID || eRe.Re.Worker != "wk-perf" {
		t.Fatalf("--re worker trigger must preserve dereferenced human quote, got %+v", eRe.Re)
	}

	// 2) CLI parses repeatable --worker and comma-separated --worker cleanly while preserving backward-compatible `worker` key.
	bodySingle, warnSingle, err := parseReplyWithWarn([]string{"--worker", "wk-perf", "单路汇总"}, nil, true)
	if err != nil || warnSingle != "" || bodySingle["worker"] != "wk-perf" {
		t.Fatalf("single --worker parse = (%+v, %q, %v)", bodySingle, warnSingle, err)
	}
	if _, hasMany := bodySingle["workers"]; hasMany {
		t.Fatalf("single --worker should omit redundant workers slice: %+v", bodySingle)
	}

	bodyMulti, warnMulti, err := parseReplyWithWarn([]string{"--worker", "wk-perf", "--worker", "wk-notes,wk-perf", "--topic", "发布准备", "两路合并汇报"}, nil, true)
	if err != nil || warnMulti != "" {
		t.Fatalf("multi --worker parse err=%v warn=%q", err, warnMulti)
	}
	ws, _ := bodyMulti["workers"].([]string)
	if len(ws) != 2 || ws[0] != "wk-perf" || ws[1] != "wk-notes" {
		t.Fatalf("multi --worker deduplication/order wrong: %+v", bodyMulti)
	}
	if _, dupSingle := bodyMulti["worker"]; dupSingle {
		t.Fatalf("multi --worker must not duplicate single worker key: %+v", bodyMulti)
	}

	// 3) Multi-worker HTTP reply preserves both workers in order and leaves Re nil when --re omitted.
	eMulti, respMulti := postReply(bodyMulti)
	if respMulti["warning"] != nil {
		t.Fatalf("multi --worker unexpected warning: %v", respMulti["warning"])
	}
	if eMulti.Re != nil {
		t.Fatalf("multi --worker without --re should keep Re nil, got %+v", eMulti.Re)
	}
	if len(eMulti.ReportWorkers) != 2 || eMulti.ReportWorkers[0].Name != "wk-perf" || eMulti.ReportWorkers[1].Name != "wk-notes" || eMulti.ReportWorkers[1].Label != "发布说明" {
		t.Fatalf("multi --worker ReportWorkers = %+v", eMulti.ReportWorkers)
	}

	// 4) Combining --re <worker-trigger> with extra --worker deduplicates and preserves both.
	eCombo, _ := postReply(map[string]any{
		"text":    "汇总两路结果。",
		"re":      tNotes.ID,
		"workers": []string{"wk-perf", "wk-notes", "wk-raw"},
	})
	if len(eCombo.ReportWorkers) != 3 ||
		eCombo.ReportWorkers[0].Name != "wk-notes" ||
		eCombo.ReportWorkers[1].Name != "wk-perf" ||
		eCombo.ReportWorkers[2].Name != "wk-raw" ||
		eCombo.ReportWorkers[2].Label != "" {
		t.Fatalf("combo --re + --worker ReportWorkers = %+v", eCombo.ReportWorkers)
	}

	// 5) Unknown worker produces soft warning while still attaching valid workers.
	ePartial, respPartial := postReply(map[string]any{
		"text":    "部分有效。",
		"workers": []string{"wk-perf", "no-such-worker"},
	})
	if len(ePartial.ReportWorkers) != 1 || ePartial.ReportWorkers[0].Name != "wk-perf" {
		t.Fatalf("partial valid ReportWorkers = %+v", ePartial.ReportWorkers)
	}
	if w, _ := respPartial["warning"].(string); !strings.Contains(w, "no-such-worker") {
		t.Fatalf("expected unknown worker warning, got %q", w)
	}

	// 6) Plain non-worker reply omits ReportWorkers completely.
	ePlain, _ := postReply(map[string]any{"text": "普通主对话回复，不涉及 worker。"})
	if len(ePlain.ReportWorkers) != 0 {
		t.Fatalf("plain reply must have empty ReportWorkers, got %+v", ePlain.ReportWorkers)
	}
	rawPlain, _ := json.Marshal(ePlain)
	if strings.Contains(string(rawPlain), "report_workers") {
		t.Fatalf("plain reply JSON must omit report_workers: %s", string(rawPlain))
	}

	// 7) Single-worker active turn without --re auto-populates ReportWorkers.
	deliverRouterTurnForTest(sp, tPerf.ID)
	eAuto, _ := postReply(map[string]any{"text": "自动归属单 worker 汇报。", "topic": "发布准备"})
	if len(eAuto.ReportWorkers) != 1 || eAuto.ReportWorkers[0].Name != "wk-perf" {
		t.Fatalf("single-worker active turn ReportWorkers = %+v", eAuto.ReportWorkers)
	}

	// 8) SQLite persistence round-trip preserves ReportWorkers with zero schema migration.
	sp.flush()
	reloaded, err := loadState(db, dir)
	if err != nil {
		t.Fatalf("reload state: %v", err)
	}
	findReloaded := func(id string) *Entry {
		for _, e := range reloaded.Entries {
			if e != nil && e.ID == id {
				return e
			}
		}
		return nil
	}
	if got := findReloaded(eMulti.ID); got == nil || len(got.ReportWorkers) != 2 || got.ReportWorkers[0].Label != "接口压测" || got.ReportWorkers[1].Label != "发布说明" {
		t.Fatalf("reloaded multi ReportWorkers = %+v", got)
	}

	// 9) Legacy DB row with only re.worker (no report_workers in JSON) is normalized
	//    on read (hydrateEntryRow / loadState) and on API clone (/api/super) with zero migration.
	legacyJSON := `{"id":"e900","role":"collie","thread":"chat:main","text":"历史只带 re.worker 的旧记录","at":"2026-12-30T04:00:00Z","re":{"entry":"e1","worker":"wk-perf","worker_id":"w_perf_1","who":"你","text":"old"}}`
	if _, err := db.Exec(`INSERT INTO entries(id, n, at, thread, data, topic) VALUES('e900', 900, ?, 'chat:main', ?, '发布准备')`, now.Unix(), legacyJSON); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	reloadedLegacy, err := loadState(db, dir)
	if err != nil {
		t.Fatalf("reload legacy state: %v", err)
	}
	var gotLegacy *Entry
	for _, e := range reloadedLegacy.Entries {
		if e != nil && e.ID == "e900" {
			gotLegacy = e
			break
		}
	}
	if gotLegacy == nil || len(gotLegacy.ReportWorkers) != 1 || gotLegacy.ReportWorkers[0].Name != "wk-perf" || gotLegacy.ReportWorkers[0].WorkerID != "w_perf_1" {
		t.Fatalf("legacy row read normalization = %+v, want ReportWorkers=[wk-perf/w_perf_1]", gotLegacy)
	}
	sp.mu.Lock()
	sp.st.Entries = append(sp.st.Entries, &Entry{
		ID: "e901", Role: "collie", Thread: mainThread, Text: "内存态旧对象", At: now,
		Re: &Quote{Entry: uAsk.ID, Worker: "wk-notes", WorkerID: "w_notes_2", Who: "你", Text: "old"},
	})
	sp.mu.Unlock()

	// 10) GET /api/super returns canonical ReportWorkers on both new and normalized legacy entries.
	recSuper := httptest.NewRecorder()
	reqSuper := httptest.NewRequest(http.MethodGet, "/api/super", nil)
	reqSuper.Header.Set("Authorization", "Bearer test-tok")
	mux.ServeHTTP(recSuper, reqSuper)
	if recSuper.Code != http.StatusOK {
		t.Fatalf("GET /api/super status=%d", recSuper.Code)
	}
	var view superView
	if err := json.Unmarshal(recSuper.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode /api/super: %v", err)
	}
	var foundMulti, foundLegacyMem *Entry
	for _, e := range view.Entries {
		if e == nil {
			continue
		}
		if e.ID == eMulti.ID {
			foundMulti = e
		}
		if e.ID == "e901" {
			foundLegacyMem = e
		}
	}
	if foundMulti == nil || len(foundMulti.ReportWorkers) != 2 {
		t.Fatalf("/api/super missing ReportWorkers on %s: %+v", eMulti.ID, foundMulti)
	}
	if foundLegacyMem == nil || len(foundLegacyMem.ReportWorkers) != 1 || foundLegacyMem.ReportWorkers[0].Name != "wk-notes" || foundLegacyMem.ReportWorkers[0].WorkerID != "w_notes_2" {
		t.Fatalf("/api/super missing normalized ReportWorkers on legacy memory entry e901: %+v", foundLegacyMem)
	}
}
