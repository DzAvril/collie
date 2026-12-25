package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHarness1225ClaudeAutoMemoryDisabledByDefault(t *testing.T) {
	t.Run("custom command injects default for claude family only", func(t *testing.T) {
		t.Setenv(claudeDisableAutoMemoryEnv, "")
		os.Unsetenv(claudeDisableAutoMemoryEnv)

		claudeLine := buildCustomCommandLine(EngineLaunchOverride{Command: "claude"}, "claude", []string{"-p"}, "/home/u")
		if !strings.Contains(claudeLine, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
			t.Fatalf("expected default disable auto-memory env for claude, got: %s", claudeLine)
		}

		pluginLine := buildCustomCommandLine(EngineLaunchOverride{Command: "my-claude", DetectAs: "claude"}, "claude-custom", nil, "/home/u")
		if !strings.Contains(pluginLine, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
			t.Fatalf("expected default disable auto-memory env for detect_as=claude plugin, got: %s", pluginLine)
		}

		codexLine := buildCustomCommandLine(EngineLaunchOverride{Command: "codex"}, "codex", nil, "/home/u")
		if strings.Contains(codexLine, claudeDisableAutoMemoryEnv) {
			t.Fatalf("must not inject claude auto-memory env for codex, got: %s", codexLine)
		}

		noneLine := buildCustomCommandLine(EngineLaunchOverride{Command: "my-cli", DetectAs: "none"}, "claude", nil, "/home/u")
		if strings.Contains(noneLine, claudeDisableAutoMemoryEnv) {
			t.Fatalf("must not inject claude auto-memory env when detect_as=none, got: %s", noneLine)
		}
	})

	t.Run("explicit override env is preserved", func(t *testing.T) {
		t.Setenv(claudeDisableAutoMemoryEnv, "")
		os.Unsetenv(claudeDisableAutoMemoryEnv)

		line := buildCustomCommandLine(EngineLaunchOverride{
			Command: "claude",
			Env:     map[string]string{claudeDisableAutoMemoryEnv: "0"},
		}, "claude", nil, "/home/u")
		if !strings.Contains(line, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=0") {
			t.Fatalf("expected explicit env=0 to be preserved, got: %s", line)
		}
		if strings.Contains(line, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1") {
			t.Fatalf("must not overwrite explicit env=0 with 1, got: %s", line)
		}
	})

	t.Run("explicit host process env prevents injection", func(t *testing.T) {
		t.Setenv(claudeDisableAutoMemoryEnv, "0")

		line := buildCustomCommandLine(EngineLaunchOverride{Command: "claude"}, "claude", nil, "/home/u")
		if strings.Contains(line, claudeDisableAutoMemoryEnv) {
			t.Fatalf("must not inject when host env already defines %s, got: %s", claudeDisableAutoMemoryEnv, line)
		}
	})

	t.Run("native claude launch exports default unless host env set", func(t *testing.T) {
		runNative := func(setEnv bool) []string {
			t.Helper()
			if setEnv {
				t.Setenv(claudeDisableAutoMemoryEnv, "0")
			} else {
				t.Setenv(claudeDisableAutoMemoryEnv, "")
				os.Unsetenv(claudeDisableAutoMemoryEnv)
			}
			tmp := t.TempDir()
			sock := filepath.Join(tmp, "herdr.sock")
			ln, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatalf("listen unix: %v", err)
			}
			defer ln.Close()

			var mu sync.Mutex
			var sent []string
			go func() {
				for {
					conn, err := ln.Accept()
					if err != nil {
						return
					}
					go func(c net.Conn) {
						defer c.Close()
						dec := json.NewDecoder(c)
						enc := json.NewEncoder(c)
						for {
							var req struct {
								ID     string          `json:"id"`
								Method string          `json:"method"`
								Params json.RawMessage `json:"params"`
							}
							if err := dec.Decode(&req); err != nil {
								return
							}
							switch req.Method {
							case "pane.send_input":
								var p struct {
									Text string `json:"text"`
								}
								_ = json.Unmarshal(req.Params, &p)
								mu.Lock()
								sent = append(sent, p.Text)
								mu.Unlock()
								_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{}})
							case "workspace.create":
								_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{"workspace_id": "ws-1", "pane_id": "p-1"}})
							case "agent.start":
								_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{"ok": true}})
							default:
								_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{}})
							}
						}
					}(conn)
				}
			}()

			srv := &Server{
				home:  tmp,
				herdr: newHerdr(sock, "testbox", tmp),
			}
			_, _, _, err = srv.startAgentWithAnchor(context.Background(), "", "claude", "wk-cl", tmp, "wk-cl", nil, "", startAgentAnchor{})
			if err != nil {
				t.Fatalf("startAgentWithAnchor: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), sent...)
		}

		gotDefault := runNative(false)
		wantExport := `export CLAUDE_CODE_DISABLE_AUTO_MEMORY="${CLAUDE_CODE_DISABLE_AUTO_MEMORY:-1}"`
		found := false
		for _, s := range gotDefault {
			if s == wantExport {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected native claude launch to send %q, got %v", wantExport, gotDefault)
		}

		gotExplicit := runNative(true)
		for _, s := range gotExplicit {
			if strings.Contains(s, claudeDisableAutoMemoryEnv) {
				t.Fatalf("native claude launch must skip export when host env is set, got %v", gotExplicit)
			}
		}
	})
}

func TestHarness1225ShowFoldAndListFilters(t *testing.T) {
	t.Run("show CLI parses --full and defaults to fold=1", func(t *testing.T) {
		cases := []struct {
			args []string
			want string
		}{
			{[]string{"wk-1"}, "/api/super/show/wk-1?fold=1"},
			{[]string{"--full", "wk-1"}, "/api/super/show/wk-1"},
			{[]string{"wk-1", "--full"}, "/api/super/show/wk-1"},
			{[]string{"--with-screen", "wk-1"}, "/api/super/show/wk-1?fold=1&with_screen=1"},
			{[]string{"--with-screen", "--full", "wk-1"}, "/api/super/show/wk-1?with_screen=1"},
			{[]string{"--screen", "wk-1"}, "/api/super/show/wk-1?screen=1"},
		}
		for _, tc := range cases {
			got, err := parseShowTargetsWithOutputs(tc.args, io.Discard, io.Discard)
			if err != nil {
				t.Fatalf("parseShowTargetsWithOutputs(%v) err=%v", tc.args, err)
			}
			if len(got) != 1 || got[0].Path != tc.want {
				t.Fatalf("parseShowTargetsWithOutputs(%v) = %+v, want %q", tc.args, got, tc.want)
			}
		}
	})

	t.Run("list CLI parses --active and --all", func(t *testing.T) {
		if p, err := parseListPath(nil, io.Discard, io.Discard); err != nil || p != "/api/super/list" {
			t.Fatalf("default list path = %q err=%v", p, err)
		}
		if p, err := parseListPath([]string{"--active"}, io.Discard, io.Discard); err != nil || p != "/api/super/list?active=1" {
			t.Fatalf("--active list path = %q err=%v", p, err)
		}
		if p, err := parseListPath([]string{"--all"}, io.Discard, io.Discard); err != nil || p != "/api/super/list?all=1" {
			t.Fatalf("--all list path = %q err=%v", p, err)
		}
		if _, err := parseListPath([]string{"--active", "--all"}, io.Discard, io.Discard); err == nil {
			t.Fatalf("expected error for mutually exclusive --active and --all")
		}
		var out bytes.Buffer
		if err := runListCLI([]string{"--active"}, func(method, path string, body any) ([]byte, error) {
			return []byte(method + " " + path), nil
		}, &out, io.Discard); err != nil {
			t.Fatalf("runListCLI: %v", err)
		}
		if out.String() != "GET /api/super/list?active=1" {
			t.Fatalf("runListCLI output = %q", out.String())
		}
	})

	t.Run("HTTP show fold/full and list filters", func(t *testing.T) {
		now := time.Now()
		longTask := "line 1 summary\nline 2 context\nline 3 details\nline 4 tail\n" + strings.Repeat("extra ", 60)
		shortTask := "short task line"
		sp := &Super{
			st: &State{
				Workers: map[string]*Worker{
					"wk-active": {Name: "wk-active", Kind: "codex", Status: "working", Thread: mainThread, Task: longTask, CreatedAt: now},
					"wk-short":  {Name: "wk-short", Kind: "claude", Status: "idle", Thread: mainThread, Task: shortTask, CreatedAt: now},
					"wk-stop":   {Name: "wk-stop", Kind: "codex", Status: "stopped", Stopped: true, Thread: mainThread, Task: "stopped", CreatedAt: now},
					"wk-hib":    {Name: "wk-hib", Kind: "codex", Status: "hibernating", Hibernating: true, Thread: mainThread, Task: "hibernating", CreatedAt: now},
					"wk-old":    {Name: "wk-old", Kind: "codex", Status: "ended", Ended: true, Thread: mainThread, Task: "old ended", CreatedAt: now.Add(-48 * time.Hour)},
				},
				Threads: map[string]*Thread{},
			},
			nowFn: func() time.Time { return now },
		}
		srv := &Server{sup: sp}

		doGET := func(handler http.HandlerFunc, target, id string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			if id != "" {
				req.SetPathValue("id", id)
			}
			rec := httptest.NewRecorder()
			handler(rec, req)
			return rec
		}

		// Plain HTTP show stays 100% lossless
		plain := doGET(srv.superShow, "/api/super/show/wk-active", "wk-active")
		if plain.Code != http.StatusOK || !strings.Contains(plain.Body.String(), longTask) {
			t.Fatalf("plain /api/super/show must stay lossless, got code=%d len=%d", plain.Code, plain.Body.Len())
		}
		// ?fold=1 folds verbose task with --full hint
		folded := doGET(srv.superShow, "/api/super/show/wk-active?fold=1", "wk-active")
		if folded.Code != http.StatusOK {
			t.Fatalf("folded show status=%d", folded.Code)
		}
		if strings.Contains(folded.Body.String(), "line 4 tail") {
			t.Fatalf("folded show should hide tail lines, got:\n%s", folded.Body.String())
		}
		if !strings.Contains(folded.Body.String(), "show --full wk-active") {
			t.Fatalf("folded show should include --full hint, got:\n%s", folded.Body.String())
		}
		// ?fold=1&full=1 overrides fold
		full := doGET(srv.superShow, "/api/super/show/wk-active?fold=1&full=1", "wk-active")
		if !strings.Contains(full.Body.String(), longTask) {
			t.Fatalf("full=1 show must restore full task, got:\n%s", full.Body.String())
		}
		// Short task is untouched even when fold=1
		shortFolded := doGET(srv.superShow, "/api/super/show/wk-short?fold=1", "wk-short")
		if !strings.Contains(shortFolded.Body.String(), shortTask) || strings.Contains(shortFolded.Body.String(), "task folded:") {
			t.Fatalf("short task must stay intact with fold=1, got:\n%s", shortFolded.Body.String())
		}

		// List default: hides ended >24h
		defList := doGET(srv.superList, "/api/super/list", "")
		if defList.Code != http.StatusOK {
			t.Fatalf("default list status=%d", defList.Code)
		}
		if !strings.Contains(defList.Body.String(), "wk-active") || !strings.Contains(defList.Body.String(), "wk-stop") || strings.Contains(defList.Body.String(), "wk-old") {
			t.Fatalf("default list mismatch:\n%s", defList.Body.String())
		}
		// List --active: hides ended/stopped/hibernating
		actList := doGET(srv.superList, "/api/super/list?active=1", "")
		if !strings.Contains(actList.Body.String(), "wk-active") || !strings.Contains(actList.Body.String(), "wk-short") {
			t.Fatalf("--active list missing active workers:\n%s", actList.Body.String())
		}
		for _, hidden := range []string{"wk-stop", "wk-hib", "wk-old"} {
			if strings.Contains(actList.Body.String(), hidden) {
				t.Fatalf("--active list must hide %s:\n%s", hidden, actList.Body.String())
			}
		}
		// List --all: includes ended >24h
		allList := doGET(srv.superList, "/api/super/list?all=1", "")
		for _, want := range []string{"wk-active", "wk-short", "wk-stop", "wk-hib", "wk-old"} {
			if !strings.Contains(allList.Body.String(), want) {
				t.Fatalf("--all list missing %s:\n%s", want, allList.Body.String())
			}
		}
		// Mutually exclusive returns 400
		badList := doGET(srv.superList, "/api/super/list?active=1&all=1", "")
		if badList.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for active=1&all=1, got %d", badList.Code)
		}
	})
}

func TestHarness1225QuotaZhAndSendStaleGuard(t *testing.T) {
	t.Run("workerHardQuotaZh rejects non-quota limit prose", func(t *testing.T) {
		falsePositives := []string{
			"超过 128 核上限",
			"任务并发已超过 64 上限",
			"超出上限已略去",
			"已达展开深度上限",
			"超过摘录截断窗口上限",
			"已达重试上限",
		}
		for _, line := range falsePositives {
			if hardQuotaLineMatches(line) || workerQuotaRe.MatchString(line) {
				t.Fatalf("false positive hard quota match on %q", line)
			}
		}

		truePositives := []string{
			"API Error: 429 已达到 模型套餐 用量上限",
			"用量已达上限",
			"用量上限已达到",
			"已超出用量上限",
			"已达到每日Token上限",
			"超出套餐调用上限",
		}
		for _, line := range truePositives {
			if !hardQuotaLineMatches(line) {
				t.Fatalf("expected hard quota match on %q", line)
			}
		}
	})

	t.Run("queued collie send suppresses stale screen re-report", func(t *testing.T) {
		now := time.Now()
		w := &Worker{Name: "wk-send", Kind: "codex", Status: workerStatusIdle, PaneID: "p-1", Thread: mainThread, ReportAt: now.Add(-5 * time.Second)}
		sp := &Super{
			st: &State{
				Workers: map[string]*Worker{"wk-send": w},
				Triggers: []*Trigger{
					{ID: "t1", Targets: []string{"wk-send"}, Status: "queued", Source: "router", Text: "follow-up"},
				},
			},
			nowFn: func() time.Time { return now },
		}
		sp.workerReportState = map[string]workerReportTrack{
			"wk-send": {reportAt: now.Add(-5 * time.Second)},
		}
		sp.workerPromptAt = map[string]time.Time{
			"wk-send": now.Add(-5 * time.Second),
		}

		var plan tickPlan
		sp.reconcileWorkerStatusChangeLocked(w, liveAgent{Pane: "p-1", Status: workerStatusDone}, workerStatusIdle, now, &plan)
		if len(plan.fin) != 0 {
			t.Fatalf("expected queued send to suppress stale status-change settle/errorOnly, got %+v", plan.fin)
		}

		sp.reconcileWorkerSteadyStateLocked(w, liveAgent{Pane: "p-1", Status: workerStatusDone}, now, &plan)
		if len(plan.fin) != 0 {
			t.Fatalf("expected queued send to suppress stale steady-state settle/errorOnly, got %+v", plan.fin)
		}

		// Once trigger is delivered (not queued), normal errorOnly still runs.
		sp.st.Triggers[0].Status = "delivered"
		w.Status = workerStatusIdle
		sp.reconcileWorkerStatusChangeLocked(w, liveAgent{Pane: "p-1", Status: workerStatusDone}, workerStatusIdle, now, &plan)
		if len(plan.fin) != 1 {
			t.Fatalf("expected normal settle once queued send is delivered, got %+v", plan.fin)
		}
	})
}
