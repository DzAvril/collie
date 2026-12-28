package collie

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPaneWorkDescendants(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	info := PaneProcessInfo{
		ShellPID: 10, ForegroundGroupID: 20,
		ForegroundProcesses: []PaneProcess{{PID: 21, Argv: []string{"node", "claude"}}},
	}
	tree := []procTreeEntry{
		{PID: 20, PPID: 10, PGID: 20}, // agent launcher
		{PID: 21, PPID: 20, PGID: 20}, // CLI
		{PID: 30, PPID: 21, PGID: 20}, // idle shell
		{PID: 40, PPID: 21, PGID: 40}, // MCP launcher shell
		{PID: 41, PPID: 40, PGID: 40}, // MCP server
		{PID: 42, PPID: 41, PGID: 40}, // daemon child
	}
	args := map[int][]string{
		20: {"launcher"}, 21: {"node", "claude"}, 30: {"bash", "--rcfile", "test.sh", "-i"},
		40: {"sh", "-c", "npx -y @modelcontextprotocol/server-filesystem"},
		41: {"npm exec @modelcontextprotocol/server-filesystem"}, 42: {"daemon-helper"},
	}
	if srv.paneHasWorkDescendant(info, "claude", tree, args) {
		t.Fatal("pane with idle shell and MCP subtree has no outstanding work")
	}
	args[41] = []string{"python3", "-m", "mcp_server_example"}
	if srv.paneHasWorkDescendant(info, "claude", tree, args) {
		t.Fatal("pane with a Python MCP daemon has no outstanding work")
	}
	tree = append(tree, procTreeEntry{PID: 50, PPID: 30, PGID: 20})
	args[50] = []string{"tail", "-f", "job.log"}
	if !srv.paneHasWorkDescendant(info, "claude", tree, args) {
		t.Fatal("command below a shell must count even in the foreground process group")
	}
	args[50] = []string{"sh", "-c", "while :; do :; done"}
	if !srv.paneHasWorkDescendant(info, "claude", tree, args) {
		t.Fatal("shell executing builtins must count without an external child")
	}
}

func TestPaneWorkDescendantsMCPEntrypoints(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	info := PaneProcessInfo{ShellPID: 10, ForegroundGroupID: 20}
	tree := []procTreeEntry{
		{PID: 20, PPID: 10, PGID: 20},
		{PID: 30, PPID: 20, PGID: 30}, // MCP entry point
		{PID: 31, PPID: 30, PGID: 30}, // child server
		{PID: 32, PPID: 31, PGID: 32}, // daemon
	}
	for _, tc := range []struct {
		name string
		argv []string
		mcp  bool
	}{
		{"server", []string{"/usr/bin/node", "./mcp/server.mjs"}, true},
		{"launcher", []string{"nodejs", "./mcp/launch.mjs", "--stdio"}, true},
		{"absolute", []string{"node", "/opt/plugin/mcp/server.mjs", "--stdio"}, true},
		{"parent traversal", []string{"node", "scripts/../mcp/server.mjs"}, true},
		{"clean path", []string{"bun", "mcp/tmp/../launch.ts"}, true},
		{"another runtime", []string{"python3", "mcp/server.py"}, true},
		{"executable", []string{"/opt/plugin/mcp/launch.sh", "--stdio"}, true},
		{"plain server", []string{"node", "./server.mjs"}, false},
		{"plain launcher", []string{"node", "./launch.mjs"}, false},
		{"other script", []string{"node", "./mcp/build.mjs"}, false},
		{"other directory", []string{"node", "./notmcp/server.mjs"}, false},
		{"outside mcp", []string{"node", "./mcp/../server.mjs"}, false},
		{"non-runtime", []string{"cat", "./mcp/server.mjs"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := paneMCPServer(tc.argv); got != tc.mcp {
				t.Fatalf("paneMCPServer(%q) = %v, want %v", tc.argv, got, tc.mcp)
			}
			args := map[int][]string{
				20: {"claude"}, 30: slices.Clone(tc.argv), 31: {"node", "dist/server.mjs"}, 32: {"daemon"},
			}
			wantWork := !tc.mcp
			if got := srv.paneHasWorkDescendant(info, "claude", tree, args); got != wantWork {
				t.Fatalf("work below %q = %v, want %v", tc.argv, got, wantWork)
			}
		})
	}
}

func TestPaneWorkDescendantsCodexHelpers(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	info := PaneProcessInfo{ShellPID: 10, ForegroundGroupID: 20}
	tree := []procTreeEntry{
		{PID: 20, PPID: 10, PGID: 20},
		{PID: 30, PPID: 20, PGID: 30},
	}
	for _, tc := range []struct {
		name string
		opts []string
		work bool
	}{
		{"default", nil, false},
		{"grpc stdio URL", []string{"--listen", "grpc+stdio://"}, false},
		{"grpc stdio URL joined", []string{"--listen=grpc+stdio://"}, false},
		{"stdio URL", []string{"--listen", "stdio://"}, false},
		{"stdio URL joined", []string{"--listen=stdio://"}, false},
		{"stdio", []string{"--listen", "stdio"}, false},
		{"stdio joined", []string{"--listen=stdio"}, false},
		{"bare grpc stdio", []string{"--listen", "grpc+stdio"}, true},
		{"bare grpc stdio joined", []string{"--listen=grpc+stdio"}, true},
		{"other transport", []string{"--listen", "tcp"}, true},
		{"other endpoint", []string{"--listen=grpc+stdio://job"}, true},
		{"missing flag", []string{"stdio"}, true},
		{"missing value", []string{"--listen"}, true},
		{"extra argument", []string{"--listen", "grpc+stdio://", "--other"}, true},
		{"extra argument joined", []string{"--listen=stdio", "job"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[int][]string{
				20: {"/opt/bin/codex", "resume"},
				30: append([]string{"/opt/bin/codex-code-mode-host"}, tc.opts...),
			}
			if got := srv.paneHasWorkDescendant(info, "codex", tree, args); got != tc.work {
				t.Fatalf("work for %q = %v, want %v", args[30], got, tc.work)
			}
		})
	}
	args := map[int][]string{20: {"codex"}, 30: {"codex-code-mode-host", "--listen", "grpc+stdio://"}}
	if !srv.paneHasWorkDescendant(info, "claude", tree, args) {
		t.Fatal("the Code Mode Host exception is specific to Codex")
	}
	args[20] = []string{"bash"}
	if !srv.paneHasWorkDescendant(info, "codex", tree, args) {
		t.Fatal("helpers started by a launcher shell must still count as work")
	}
}

func TestPaneWorkDescendantsCodexLauncher(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	info := PaneProcessInfo{
		ShellPID: 10, ForegroundGroupID: 20,
		ForegroundProcesses: []PaneProcess{{PID: 21, Name: "codex"}},
	}
	tree := []procTreeEntry{
		{PID: 20, PPID: 10, PGID: 20},
		{PID: 21, PPID: 20, PGID: 20},
		{PID: 30, PPID: 21, PGID: 30},
		{PID: 31, PPID: 21, PGID: 31},
		{PID: 32, PPID: 21, PGID: 32},
	}
	args := map[int][]string{
		20: {"node", "/opt/bin/codex.js"}, 21: {"/opt/bin/codex", "resume"},
		30: {"codex-code-mode-host", "--listen", "grpc+stdio://"},
		31: {"node", "./mcp/server.mjs"}, 32: {"node", "./mcp/launch.mjs"},
	}
	if srv.paneHasWorkDescendant(info, "codex", tree, args) {
		t.Fatal("the npm wrapper, foreground CLI and persistent helpers should be idle")
	}
	for _, tc := range []struct {
		name string
		ppid int
	}{
		{"sibling job", 21},
		{"code mode job", 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withJob := append(slices.Clone(tree), procTreeEntry{PID: 40, PPID: tc.ppid, PGID: 40})
			withArgs := make(map[int][]string, len(args)+1)
			for pid, argv := range args {
				withArgs[pid] = slices.Clone(argv)
			}
			withArgs[40] = []string{"go", "test", "./..."}
			if !srv.paneHasWorkDescendant(info, "codex", withJob, withArgs) {
				t.Fatalf("missed background job under PID %d", tc.ppid)
			}
		})
	}
}

func TestPaneWorkDescendantsCodexProfile(t *testing.T) {
	t.Parallel()
	const profile = "custom-cli"
	srv := &Server{dataDir: t.TempDir()}
	writeTestBridgeTUIPlugin(t, srv.dataDir, profile, profile, "codex")
	for _, tc := range []struct {
		name string
		cli  PaneProcess
	}{
		{"native CLI", PaneProcess{PID: 21, Argv: []string{"node", "/opt/bin/codex"}}},
		{"profile binary", PaneProcess{PID: 21, Argv: []string{"/opt/bin/" + profile}}},
		{"profile title", PaneProcess{PID: 21, Name: profile, Argv: []string{"node", "wrapper.js"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := PaneProcessInfo{
				ShellPID: 10, ForegroundGroupID: 20,
				ForegroundProcesses: []PaneProcess{tc.cli},
			}
			tree := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 21, PPID: 20, PGID: 20},
				{PID: 30, PPID: 21, PGID: 30},
			}
			args := map[int][]string{20: {"sh"}, 21: slices.Clone(tc.cli.Argv), 30: {"codex-code-mode-host"}}
			if srv.paneHasWorkDescendant(info, profile, tree, args) {
				t.Fatal("a detect_as codex profile should settle with only its Code Mode Host")
			}
			tree = append(tree, procTreeEntry{PID: 40, PPID: 30, PGID: 40})
			args[40] = []string{"sleep", "30"}
			if !srv.paneHasWorkDescendant(info, profile, tree, args) {
				t.Fatal("missed a job launched by the profile's Code Mode Host")
			}
		})
	}
}

func TestWorkerGCLocalProcessAndExplicitStop(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires local Unix process inspection")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & child=$!; echo \"$child\"; read _; kill \"$child\"; wait \"$child\"")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || pid <= 1 {
		t.Fatalf("test command did not report a child PID: %q", line)
	}

	now := time.Now().UTC()
	old := now.Add(-3 * time.Hour)
	const pane = "w1:p1"
	node := &gcMockNode{
		panes: []gcMockPane{{
			name: "worker", paneID: pane, wsID: "w1", kind: "claude", status: "idle", sess: "session", screen: "❯ ",
		}},
		processInfo: map[string]PaneProcessInfo{pane: {ShellPID: cmd.Process.Pid}},
	}
	srv, sp := newWorkerGCTestEnv(t, node, nil)
	w := &Worker{
		Name: "worker", PaneID: pane, WorkspaceID: "w1", Kind: "claude", Status: workerStatusIdle,
		CreatedBy: routerName, CreatedAt: old, IdleSince: &old, Session: "session", Thread: mainThread,
	}
	sp.st.Workers[w.Name] = w
	live := map[string]liveAgent{w.Name: {Pane: pane, Status: "idle"}}
	answered := map[string]bool{"": true}

	if got := sp.runWorkerGCSweep(ctx, live, answered, now); got != 0 || w.Ended || len(node.closedWS) != 0 {
		t.Fatalf("GC closed a live child: closed=%v worker=%+v", node.closedWS, w)
	}
	if got := sp.runEmergencyWorkerGCSweep(ctx, live, answered, "", time.Minute, "memory", now); got != 0 || w.Ended {
		t.Fatalf("emergency hibernation closed a live child: closed=%v worker=%+v", node.closedWS, w)
	}

	sp.mu.Lock()
	w.Status = workerStatusWorking
	sp.initWorkerRetryMapsLocked()
	sp.workerBaseline[w.Name] = workerTurnBaseline{deliveredAt: now, resumed: true}
	sp.workerTurnAt[w.Name] = now
	sp.mu.Unlock()
	sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)
	if w.Status != workerStatusWaiting || len(sp.st.Triggers) != 0 {
		t.Fatalf("settled with a live child: status=%s triggers=%+v", w.Status, sp.st.Triggers)
	}
	probes := node.processCalls
	if status, result := srv.stopWorker(ctx, w.Name, false); status != 200 || !w.Stopped || len(node.closedWS) != 1 {
		t.Fatalf("explicit stop failed: status=%d result=%+v closed=%v", status, result, node.closedWS)
	}
	if node.processCalls != probes {
		t.Fatalf("explicit stop consulted background process check: calls=%d, want %d", node.processCalls, probes)
	}
}

func TestPaneWorkDescendantsPersistentHelpersAndFalsePositives(t *testing.T) {
	t.Parallel()
	srv := &Server{}

	t.Run("CLI MCP subcommands, versioned runtimes, package paths, LSPs, stdio servers, and gitstatusd stay idle", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			kind string
			argv []string
		}{
			{"cli mcp subcommand", "claude", []string{"agent-browser", "mcp"}},
			{"cli mcp single title", "claude", []string{"agent-browser mcp"}},
			{"cli mcp with flag", "claude", []string{"agent-browser", "mcp", "--headless"}},
			{"cli mcp serve", "codex", []string{"/usr/local/bin/tool-cli", "mcp", "serve"}},
			{"docker mcp gateway", "claude", []string{"docker", "mcp", "gateway", "run"}},
			{"cli start-mcp-server", "claude", []string{"serena", "start-mcp-server"}},
			{"cli --mcp flag", "claude", []string{"/opt/bin/custom-cli", "--mcp"}},
			{"env wrapped cli mcp", "claude", []string{"env", "FOO=1", "agent-browser", "mcp"}},
			{"env -S wrapped cli mcp", "claude", []string{"env", "-S", "FOO=1 agent-browser mcp"}},
			{"python3.11 mcp module", "claude", []string{"python3.11", "-m", "mcp_server_example"}},
			{"node scoped playwright mcp cli", "claude", []string{"node", "/home/u/.npm/_npx/123/node_modules/@playwright/mcp/cli.js"}},
			{"node scoped context7 mcp dist", "claude", []string{"node", "/home/u/.npm/_npx/123/node_modules/@upstash/context7-mcp/dist/index.js"}},
			{"python site-packages mcp server", "codex", []string{"python3.12", "/opt/venv/lib/python3.12/site-packages/mcp_server_git/server.py"}},
			{"gopls lsp binary", "claude", []string{"gopls"}},
			{"gopls serve", "claude", []string{"/usr/local/bin/gopls", "serve"}},
			{"rust-analyzer lsp", "claude", []string{"rust-analyzer"}},
			{"clangd lsp", "claude", []string{"clangd"}},
			{"node typescript language server", "claude", []string{"node", "/opt/bin/typescript-language-server", "--stdio"}},
			{"python pyright langserver", "claude", []string{"python3.11", "/opt/bin/pyright-langserver", "--stdio"}},
			{"deno lsp subcommand", "claude", []string{"deno", "lsp"}},
			{"ruff server subcommand", "claude", []string{"ruff", "server"}},
			{"custom stdio server flag", "claude", []string{"node", "/opt/custom-plugin/index.js", "--stdio"}},
			{"custom transport stdio flag", "codex", []string{"/usr/local/bin/custom-bridge", "--transport", "stdio"}},
			{"zsh gitstatusd helper", "claude", []string{"/home/u/.cache/gitstatus/gitstatusd-linux-x86_64", "-G", "v1.5.4"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				info := PaneProcessInfo{
					ShellPID: 10, ForegroundGroupID: 20,
					ForegroundProcesses: []PaneProcess{{PID: 20, Name: tc.kind, Argv: []string{tc.kind}}},
				}
				tree := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 30, PPID: 20, PGID: 20},
					{PID: 31, PPID: 30, PGID: 30}, // helper child daemon
				}
				args := map[int][]string{
					20: {tc.kind},
					30: tc.argv,
					31: {"helper-worker"},
				}
				if srv.paneHasWorkDescendant(info, tc.kind, tree, args) {
					t.Fatalf("persistent helper %q falsely counted as active work", tc.argv)
				}
			})
		}
	})

	t.Run("real jobs mentioning mcp/lsp in env or args still count as active work", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			argv []string
		}{
			{"env var with mcp prefix running sleep", []string{"env", "MCP_DEBUG=1", "sleep", "30"}},
			{"grep searching for mcp", []string{"grep", "mcp", "app.log"}},
			{"go test mcp package", []string{"go", "test", "./mcp/..."}},
			{"cat mcp script", []string{"cat", "./mcp/server.mjs"}},
			{"git log mentioning mcp", []string{"git", "log", "--grep", "mcp"}},
			{"background sleep job", []string{"sleep", "60"}},
			{"plain server without stdio", []string{"node", "./server.mjs"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				info := PaneProcessInfo{
					ShellPID: 10, ForegroundGroupID: 20,
					ForegroundProcesses: []PaneProcess{{PID: 20, Name: "claude", Argv: []string{"claude"}}},
				}
				tree := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 30, PPID: 20, PGID: 30},
				}
				args := map[int][]string{20: {"claude"}, 30: tc.argv}
				if !srv.paneHasWorkDescendant(info, "claude", tree, args) {
					t.Fatalf("real background job %q was missed", tc.argv)
				}
			})
		}
	})

	t.Run("flag and env wrapped native agent launchers settle cleanly", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			kind string
			argv []string
		}{
			{"node flags before claude", "claude", []string{"node", "--no-warnings", "--max-old-space-size=4096", "/usr/local/bin/claude", "--resume", "abc"}},
			{"env and node flags before claude", "claude", []string{"env", "FOO=1", "node", "--no-warnings", "/usr/local/bin/claude"}},
			{"claude.exe symlink target", "claude", []string{"/opt/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe"}},
			{"claude-code cli.js", "claude", []string{"node", "/opt/lib/node_modules/@anthropic-ai/claude-code/cli.js"}},
			{"node codex.js wrapper", "codex", []string{"node", "--no-warnings", "/opt/bin/codex.js", "resume"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				info := PaneProcessInfo{
					ShellPID: 10, ForegroundGroupID: 20,
					ForegroundProcesses: []PaneProcess{{PID: 21, Name: "node", Argv: tc.argv}},
				}
				tree := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20}, // wrapper shell
					{PID: 21, PPID: 20, PGID: 20}, // wrapped native agent
					{PID: 30, PPID: 21, PGID: 20}, // persistent MCP server
				}
				args := map[int][]string{
					20: {"sh", "/opt/bin/launch.sh"},
					21: tc.argv,
					30: {"agent-browser", "mcp"},
				}
				if srv.paneHasWorkDescendant(info, tc.kind, tree, args) {
					t.Fatalf("wrapped native agent %q falsely counted as work", tc.argv)
				}
			})
		}
		if matchesNativeAgentProcess("claude", PaneProcess{Name: "node", Argv: []string{"node", "-e", "console.log('claude')"}}) {
			t.Fatal("node -e inline script must not match native claude process")
		}
	})

	t.Run("real background shell alongside MCP and LSP still counts as active work", func(t *testing.T) {
		t.Parallel()
		info := PaneProcessInfo{
			ShellPID: 10, ForegroundGroupID: 20,
			ForegroundProcesses: []PaneProcess{{PID: 20, Name: "claude", Argv: []string{"claude"}}},
		}
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20}, // claude
			{PID: 30, PPID: 20, PGID: 20}, // agent-browser mcp
			{PID: 31, PPID: 20, PGID: 20}, // gopls
			{PID: 40, PPID: 20, PGID: 40}, // background zsh -c
			{PID: 41, PPID: 40, PGID: 40}, // sleep 5
		}
		args := map[int][]string{
			20: {"claude"},
			30: {"agent-browser", "mcp"},
			31: {"gopls"},
			40: {"/usr/bin/zsh", "-c", "sleep 5"},
			41: {"sleep", "5"},
		}
		if !srv.paneHasWorkDescendant(info, "claude", tree, args) {
			t.Fatal("active background shell alongside MCP/LSP must still count as work")
		}
	})
}

func TestPaneHelperProcess(t *testing.T) {
	if os.Getenv("COLLIE_TEST_PANE_HELPER") != "1" {
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

func TestWorkerSettleWithRealPersistentHelperAndQuietLegitWaiting(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires local Unix process inspection")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	goplsLink := filepath.Join(t.TempDir(), "gopls")
	if err := os.Symlink(testBin, goplsLink); err != nil {
		t.Fatal(err)
	}

	// Start a pane shell holding a real persistent `gopls` child (no work jobs).
	shellCmd := exec.CommandContext(ctx, "sh", "-c",
		`COLLIE_TEST_PANE_HELPER=1 "$1" -test.run=^TestPaneHelperProcess$ <&0 & child=$!; echo "$child"; read _; kill "$child" 2>/dev/null; wait "$child" 2>/dev/null`,
		"sh", goplsLink,
	)
	stdin, err := shellCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := shellCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := shellCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = shellCmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if pid, perr := strconv.Atoi(strings.TrimSpace(line)); perr != nil || pid <= 1 {
		t.Fatalf("helper child PID = %q, err=%v", line, perr)
	}

	t0 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var clkMu sync.Mutex
	curNow := t0
	setNow := func(ts time.Time) { clkMu.Lock(); curNow = ts; clkMu.Unlock() }

	const pane = "w1:p1"
	node := &gcMockNode{
		panes: []gcMockPane{{
			name: "wk-lsp", paneID: pane, wsID: "w1", kind: "claude", status: "done",
			screen: "Audit complete; ready for review.\n❯\u00a0Try \"ask a follow-up\"\n  ⏵⏵ bypass permissions on (shift+tab to cycle)\n",
		}},
		processInfo: map[string]PaneProcessInfo{pane: {ShellPID: shellCmd.Process.Pid}},
	}
	_, sp := newWorkerGCTestEnv(t, node, nil)
	sp.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
	sp.workerBgRecheckInterval = 5 * time.Second
	sp.st.Workers["wk-lsp"] = &Worker{
		Name: "wk-lsp", Kind: "claude", Cwd: "/tmp", Task: "audit code",
		Thread: mainThread, PaneID: pane, WorkspaceID: "w1",
		CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
	}

	// 1. Worker with only persistent gopls settles immediately to done and notifies Router.
	sp.tick(ctx)
	sp.mu.Lock()
	if got := sp.st.Workers["wk-lsp"].Status; got != workerStatusDone {
		sp.mu.Unlock()
		t.Fatalf("worker with only persistent gopls settled to %q, want done", got)
	}
	if len(sp.st.Triggers) != 1 || !strings.Contains(sp.st.Triggers[0].Text, "finished a turn") {
		sp.mu.Unlock()
		t.Fatalf("expected immediate finished-a-turn trigger, got %+v", sp.st.Triggers)
	}
	sp.mu.Unlock()

	// 2. Worker with a legitimate background footer stays quietly in waiting well past 30s
	//    (no premature waiting reminder), then notifies once background finishes.
	_, spBg, mockBg := newWorkerErrTestEnv(t, []workerErrMockPane{
		{name: "wk-bg", paneID: "w2:p1", wsID: "w2", kind: "codex", status: "working", cwd: "/tmp", screen: "Launching tests..."},
	})
	spBg.nowFn = func() time.Time { clkMu.Lock(); defer clkMu.Unlock(); return curNow }
	spBg.workerBgRecheckInterval = 5 * time.Second
	spBg.st.Workers["wk-bg"] = &Worker{
		Name: "wk-bg", Kind: "codex", Cwd: "/tmp", Task: "run long suite",
		Thread: mainThread, PaneID: "w2:p1", WorkspaceID: "w2",
		CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
	}
	mockBg.setPane("wk-bg", "done", "Suite running in background.\n› \n  1 background terminal running · /ps to view\n  gpt-5 · 90% left · ~/repo\n")
	spBg.tick(ctx)
	for _, dt := range []time.Duration{35 * time.Second, 90 * time.Second, 5 * time.Minute} {
		setNow(t0.Add(dt))
		spBg.tick(ctx)
		spBg.mu.Lock()
		if spBg.st.Workers["wk-bg"].Status != workerStatusWaiting || len(spBg.st.Triggers) != 0 {
			spBg.mu.Unlock()
			t.Fatalf("legitimate background wait after %s must stay quiet in waiting: status=%q triggers=%+v",
				dt, spBg.st.Workers["wk-bg"].Status, spBg.st.Triggers)
		}
		spBg.mu.Unlock()
	}
	setNow(t0.Add(6 * time.Minute))
	mockBg.setPane("wk-bg", "done", "Suite passed.\n› \n  gpt-5 · 90% left · ~/repo\n")
	spBg.tick(ctx)
	// Beat 1 holds silently; Beat 2 (+4s) confirms settle and wakes Router.
	setNow(t0.Add(6*time.Minute + 4*time.Second))
	spBg.tick(ctx)
	spBg.mu.Lock()
	defer spBg.mu.Unlock()
	if spBg.st.Workers["wk-bg"].Status != workerStatusDone {
		t.Fatalf("status after background cleared = %q, want done", spBg.st.Workers["wk-bg"].Status)
	}
	if len(spBg.st.Triggers) != 1 || !strings.Contains(spBg.st.Triggers[0].Text, "Suite passed.") {
		t.Fatalf("expected 1 finished-a-turn trigger once background cleared, got %+v", spBg.st.Triggers)
	}
}

func TestPaneWorkDescendantsCodexAppServer(t *testing.T) {
	t.Parallel()
	srv := &Server{}
	info := PaneProcessInfo{
		ShellPID: 10, ForegroundGroupID: 20,
		ForegroundProcesses: []PaneProcess{{PID: 20, Name: "codex", Argv: []string{"/opt/bin/codex"}}},
	}

	t.Run("daemon and managed app-server chain stays idle", func(t *testing.T) {
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
			{PID: 31, PPID: 30, PGID: 31},
		}
		args := map[int][]string{
			20: {"/opt/bin/codex"},
			30: {"/opt/bin/codex", "app-server", "daemon", "pid-update-loop"},
			31: {"/opt/bin/codex", "app-server", "--listen", "unix://", "--analytics-default-enabled", "--managed-daemon"},
		}
		if srv.paneHasWorkDescendant(info, "codex", tree, args) {
			t.Fatal("codex app-server daemon chain should be treated as idle")
		}
	})

	t.Run("node wrapped codex app-server stays idle", func(t *testing.T) {
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
		}
		args := map[int][]string{
			20: {"/opt/bin/codex"},
			30: {"node", "/opt/bin/codex.js", "app-server", "--listen", "stdio://"},
		}
		if srv.paneHasWorkDescendant(info, "codex", tree, args) {
			t.Fatal("node-wrapped codex app-server should be treated as idle")
		}
	})

	t.Run("real job below app-server still counts as work", func(t *testing.T) {
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
			{PID: 40, PPID: 30, PGID: 40},
		}
		args := map[int][]string{
			20: {"/opt/bin/codex"},
			30: {"/opt/bin/codex", "app-server", "--listen", "unix://"},
			40: {"go", "test", "./..."},
		}
		if !srv.paneHasWorkDescendant(info, "codex", tree, args) {
			t.Fatal("background job under codex app-server must still count as work")
		}
	})

	t.Run("codex exec still counts as work", func(t *testing.T) {
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
		}
		args := map[int][]string{
			20: {"/opt/bin/codex"},
			30: {"/opt/bin/codex", "exec", "run tests"},
		}
		if !srv.paneHasWorkDescendant(info, "codex", tree, args) {
			t.Fatal("codex exec subcommand must still count as active work")
		}
	})

	t.Run("app-server under shell or non-codex agent still counts as work", func(t *testing.T) {
		tree := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
		}
		shellArgs := map[int][]string{
			20: {"bash"},
			30: {"/opt/bin/codex", "app-server", "--listen", "stdio://"},
		}
		shellInfo := PaneProcessInfo{ShellPID: 10, ForegroundGroupID: 20}
		if !srv.paneHasWorkDescendant(shellInfo, "codex", tree, shellArgs) {
			t.Fatal("app-server launched by a shell must still count as work")
		}
		codexArgs := map[int][]string{
			20: {"/opt/bin/codex"},
			30: {"/opt/bin/codex", "app-server", "--listen", "stdio://"},
		}
		if !srv.paneHasWorkDescendant(info, "claude", tree, codexArgs) {
			t.Fatal("app-server exception must be specific to codex workers")
		}
	})
}

func TestCodexOneShotSettlesAndHibernatesWithAppServer(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires local Unix process inspection")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tmpDir := t.TempDir()
	stubSrc := filepath.Join(tmpDir, "stub.go")
	codexBin := filepath.Join(tmpDir, "codex")
	if err := os.WriteFile(stubSrc, []byte("package main\nimport (\"io\"; \"os\")\nfunc main() { _, _ = io.Copy(io.Discard, os.Stdin) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", codexBin, stubSrc).CombinedOutput(); err != nil {
		t.Fatalf("build codex stub: %v\n%s", err, out)
	}

	// Simulate a pane shell hosting a foreground `codex` process with a
	// persistent `codex app-server --listen unix:// --managed-daemon` child.
	shellCmd := exec.CommandContext(ctx, "sh", "-c",
		`"$1" app-server --listen unix:// --managed-daemon <&0 & child=$!; echo "$child"; read _; kill "$child" 2>/dev/null; wait "$child" 2>/dev/null`,
		"sh", codexBin,
	)
	stdin, err := shellCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := shellCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := shellCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = shellCmd.Wait()
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || childPID <= 1 {
		t.Fatalf("helper child PID = %q, err=%v", line, err)
	}

	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	const pane = "w-codex-os:p1"
	const ws = "w-codex-os"
	const sess = "019c0000-0000-7000-8000-000000000001"
	node := &gcMockNode{
		panes: []gcMockPane{{
			name: "wk-codex-os", paneID: pane, wsID: ws, kind: "codex", status: "working", sess: sess,
			screen: "› Working...\n",
		}},
		processInfo: map[string]PaneProcessInfo{pane: {
			ShellPID:          shellCmd.Process.Pid,
			ForegroundGroupID: shellCmd.Process.Pid,
			ForegroundProcesses: []PaneProcess{{
				PID:  shellCmd.Process.Pid,
				Name: "codex",
				Argv: []string{codexBin},
			}},
		}},
	}
	_, sp := newWorkerGCTestEnv(t, node, nil)
	sp.nowFn = func() time.Time { return t0 }
	sp.workerOneShotGrace = 40 * time.Millisecond
	stopDrainTimingsMu.Lock()
	stopDrainTimingsOverride[sp] = stopDrainTimings{
		freshWindow: 90 * time.Second,
		maxWait:     250 * time.Millisecond,
		poll:        10 * time.Millisecond,
		idleSettle:  15 * time.Millisecond,
		escSettle:   10 * time.Millisecond,
	}
	stopDrainTimingsMu.Unlock()
	t.Cleanup(func() {
		sp.cancelAllWorkerOneShotRetires()
		stopDrainTimingsMu.Lock()
		delete(stopDrainTimingsOverride, sp)
		stopDrainTimingsMu.Unlock()
	})

	w := &Worker{
		Name: "wk-codex-os", Kind: "codex", Cwd: sp.dir, Task: "fix codex waiting",
		Thread: mainThread, PaneID: pane, WorkspaceID: ws, Session: sess,
		CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute), Status: workerStatusWorking,
		OneShot: true,
	}
	sp.mu.Lock()
	sp.installWorkerGenerationLocked(w)
	sp.workerTurnAt[w.Name] = t0.Add(-30 * time.Second)
	sp.mu.Unlock()

	if err := sp.reportWorkerWithOpts(w.Name, pane, "all checks green", true); err != nil {
		t.Fatalf("reportWorkerWithOpts: %v", err)
	}

	node.mu.Lock()
	node.panes[0].status = "idle"
	node.panes[0].screen = "Done.\n› \n  gpt-5 · 90% left · ~/repo\n"
	node.mu.Unlock()

	sp.testSettleWorker(ctx, w, false, workerStatusIdle, false)

	sp.mu.Lock()
	settled := sp.st.Workers[w.Name].Status
	sp.mu.Unlock()
	if settled != workerStatusDone {
		t.Fatalf("settled status with persistent codex app-server = %q, want done", settled)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sp.mu.Lock()
		cur := sp.st.Workers[w.Name]
		done := cur != nil && cur.Ended && !cur.Hibernating && cur.WorkspaceID == "" && cur.Session == sess
		sp.mu.Unlock()
		if done {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	t.Fatalf("codex --oneshot worker did not auto-hibernate: %+v", sp.st.Workers[w.Name])
}

func TestVersionedMCPServerNameClassifier(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		argv []string
		want bool
	}{
		{"bare dotted version", []string{"codebase-memory-mcp-0.13.0"}, true},
		{"absolute path", []string{"/var/lib/codebase-memory-mcp-0.13.0"}, true},
		{"v-prefixed version", []string{"foo-mcp-v1.2.3"}, true},
		{"short mcp base", []string{"mcp-1.2.3"}, true},
		{"mcp-server base", []string{"foo-mcp-server-1.2.3"}, true},
		{"serve subcommand", []string{"codebase-memory-mcp-0.13.0", "serve"}, true},
		{"mcp subcommand", []string{"codebase-memory-mcp-0.13.0", "mcp"}, true},
		{"mcp serve subcommand", []string{"codebase-memory-mcp-0.13.0", "mcp", "serve"}, true},
		{"serve with stdio flag", []string{"codebase-memory-mcp-0.13.0", "serve", "--stdio"}, true},
		{"mcp serve with transport equals stdio", []string{"codebase-memory-mcp-0.13.0", "mcp", "serve", "--transport=stdio"}, true},
		{"stdio flag", []string{"codebase-memory-mcp-0.13.0", "--stdio"}, true},
		{"transport stdio", []string{"codebase-memory-mcp-0.13.0", "--transport", "stdio"}, true},
		{"transport equals stdio", []string{"codebase-memory-mcp-0.13.0", "--transport=stdio"}, true},
		{"mcp flag", []string{"codebase-memory-mcp-0.13.0", "--mcp"}, true},
		{"mcp-server flag", []string{"codebase-memory-mcp-0.13.0", "--mcp-server"}, true},
		{"transport uppercase separated rejected", []string{"codebase-memory-mcp-0.13.0", "--transport", "STDIO"}, false},
		{"transport uppercase equals rejected", []string{"codebase-memory-mcp-0.13.0", "--transport=STDIO"}, false},
		{"transport missing value rejected", []string{"codebase-memory-mcp-0.13.0", "--transport"}, false},
		{"python runtime version", []string{"python-3.12.0"}, false},
		{"go runtime version", []string{"go-1.26.0"}, false},
		{"serve help", []string{"codebase-memory-mcp-0.13.0", "serve", "--help"}, false},
		{"serve version", []string{"codebase-memory-mcp-0.13.0", "serve", "--version"}, false},
		{"help before transport STDIO", []string{"codebase-memory-mcp-0.13.0", "--help", "--transport", "STDIO"}, false},
		{"verbose cli transport STDIO", []string{"codebase-memory-mcp-0.13.0", "--verbose", "cli", "--transport", "STDIO"}, false},
		{"server status", []string{"codebase-memory-mcp-0.13.0", "server", "status"}, false},
		{"gateway stop", []string{"codebase-memory-mcp-0.13.0", "gateway", "stop"}, false},
		{"mcp help", []string{"codebase-memory-mcp-0.13.0", "mcp", "--help"}, false},
		{"mcp serve help", []string{"codebase-memory-mcp-0.13.0", "mcp", "serve", "--help"}, false},
		{"version before stdio", []string{"codebase-memory-mcp-0.13.0", "--version", "--stdio"}, false},
		{"stdio before help", []string{"codebase-memory-mcp-0.13.0", "--stdio", "--help"}, false},
		{"quiet cli stdio", []string{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--stdio"}, false},
		{"stdio cli check", []string{"codebase-memory-mcp-0.13.0", "--stdio", "cli", "check"}, false},
		{"config cli transport equals stdio", []string{"codebase-memory-mcp-0.13.0", "--config", "cfg", "cli", "--transport=stdio"}, false},
		{"one-shot cli subcommand", []string{"codebase-memory-mcp-0.13.0", "cli", "--check"}, false},
		{"cli subcommand with stdio flag", []string{"codebase-memory-mcp-0.13.0", "cli", "--stdio"}, false},
		{"mcp nested cli", []string{"codebase-memory-mcp-0.13.0", "mcp", "cli"}, false},
		{"version flag", []string{"codebase-memory-mcp-0.13.0", "--version"}, false},
		{"short version flag -V", []string{"codebase-memory-mcp-0.13.0", "-V"}, false},
		{"short version flag -v", []string{"codebase-memory-mcp-0.13.0", "-v"}, false},
		{"help flag", []string{"codebase-memory-mcp-0.13.0", "--help"}, false},
		{"short help flag", []string{"codebase-memory-mcp-0.13.0", "-h"}, false},
		{"help verb", []string{"codebase-memory-mcp-0.13.0", "help"}, false},
		{"version verb", []string{"codebase-memory-mcp-0.13.0", "version"}, false},
		{"serve help verb", []string{"codebase-memory-mcp-0.13.0", "serve", "help"}, false},
		{"double dash before stdio", []string{"codebase-memory-mcp-0.13.0", "--", "--stdio"}, false},
		{"serve double dash help", []string{"codebase-memory-mcp-0.13.0", "serve", "--", "--help"}, false},
		{"stdio trailing double dash", []string{"codebase-memory-mcp-0.13.0", "--stdio", "--"}, false},
		{"single numeric suffix", []string{"foo-mcp-1"}, false},
		{"versionless mcp name", []string{"codebase-memory-mcp"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := paneVersionedMCPServerArgv(tc.argv); got != tc.want {
				t.Fatalf("paneVersionedMCPServerArgv(%q) = %v, want %v", tc.argv, got, tc.want)
			}
		})
	}

	for _, name := range []string{
		"codebase-memory-mcp-0.13.0",
		"foo-mcp-v1.2.3",
		"foo-mcp-server-1.2.3",
	} {
		base, ok := versionedMCPBaseName(name)
		if !ok {
			t.Fatalf("versionedMCPBaseName(%q) matched=false, want true", name)
		}
		if !isMCPName(base) {
			t.Fatalf("normalized base %q from %q is not an MCP name", base, name)
		}
	}
	for _, name := range []string{"python-3.12.0", "go-1.26.0", "foo-mcp-1", "codebase-memory-mcp"} {
		if base, ok := versionedMCPBaseName(name); ok {
			t.Fatalf("versionedMCPBaseName(%q) = %q unexpectedly matched", name, base)
		}
	}
}

func TestPaneWorkDescendantsVersionedMCPServer(t *testing.T) {
	t.Parallel()
	srv := &Server{}

	// agentInfo places the recognized native agent at PID 20 beneath the pane
	// shell (PID 10).
	agentInfo := func(name string, argv []string) PaneProcessInfo {
		return PaneProcessInfo{
			ShellPID:          10,
			ForegroundGroupID: 20,
			ForegroundProcesses: []PaneProcess{{
				PID: 20, Name: name, Argv: slices.Clone(argv),
			}},
		}
	}
	agentNode := procTreeEntry{PID: 20, PPID: 10, PGID: 20}
	checkLive := func(info PaneProcessInfo, kind string, nodes []procTreeEntry, args map[int][]string) bool {
		return srv.paneHasWorkDescendantWithMode(info, kind, nodes, args, true)
	}

	t.Run("bare versioned server directly under claude is idle", func(t *testing.T) {
		info := agentInfo("claude", []string{"/usr/local/bin/claude"})
		nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		args := map[int][]string{
			20: {"/usr/local/bin/claude"},
			30: {"/var/lib/codebase-memory-mcp-0.13.0"},
		}
		if checkLive(info, "claude", nodes, args) {
			t.Fatal("versioned MCP server under claude must be exempted")
		}
	})

	t.Run("v-prefixed server directly under agy is idle", func(t *testing.T) {
		info := agentInfo("agy", []string{"/opt/agy/bin/agy", "--model", "demo"})
		nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		args := map[int][]string{
			20: {"/opt/agy/bin/agy", "--model", "demo"},
			30: {"/usr/bin/foo-mcp-v1.2.3"},
		}
		if checkLive(info, "agy", nodes, args) {
			t.Fatal("versioned MCP server under agy must be exempted")
		}
	})

	t.Run("node-wrapped claude parent is recognized", func(t *testing.T) {
		agentArgv := []string{"node", "--no-warnings", "/opt/bin/claude"}
		info := agentInfo("node", agentArgv)
		nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		args := map[int][]string{
			20: agentArgv,
			30: {"codebase-memory-mcp-0.13.0"},
		}
		if checkLive(info, "claude", nodes, args) {
			t.Fatal("versioned MCP server under node-wrapped claude must be exempted")
		}
	})

	t.Run("child job beneath exempted server still counts as active work", func(t *testing.T) {
		info := agentInfo("claude", []string{"/usr/local/bin/claude"})
		baseNodes := []procTreeEntry{
			agentNode,
			{PID: 30, PPID: 20, PGID: 30},
		}
		for _, tc := range []struct {
			name       string
			serverArgv []string
		}{
			{"bare server", []string{"/var/lib/codebase-memory-mcp-0.13.0"}},
			{"stdio server", []string{"/var/lib/codebase-memory-mcp-0.13.0", "--stdio"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				baseArgs := map[int][]string{
					20: {"/usr/local/bin/claude"},
					30: tc.serverArgv,
				}
				if checkLive(info, "claude", baseNodes, baseArgs) {
					t.Fatalf("baseline without child job for %q must be idle", tc.serverArgv)
				}
				nodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 30, PGID: 40})
				args := map[int][]string{
					20: {"/usr/local/bin/claude"},
					30: tc.serverArgv,
					40: {"go", "test", "./..."},
				}
				if !checkLive(info, "claude", nodes, args) {
					t.Fatalf("job spawned beneath %q must remain active work", tc.serverArgv)
				}
			})
		}
	})

	t.Run("server subcommand and stdio forms are idle under claude", func(t *testing.T) {
		for _, serverArgv := range [][]string{
			{"codebase-memory-mcp-0.13.0"},
			{"codebase-memory-mcp-0.13.0", "serve"},
			{"codebase-memory-mcp-0.13.0", "mcp"},
			{"codebase-memory-mcp-0.13.0", "mcp", "serve"},
			{"codebase-memory-mcp-0.13.0", "serve", "--stdio"},
			{"codebase-memory-mcp-0.13.0", "mcp", "serve", "--transport=stdio"},
			{"codebase-memory-mcp-0.13.0", "--stdio"},
			{"codebase-memory-mcp-0.13.0", "--mcp"},
			{"codebase-memory-mcp-0.13.0", "--mcp-server"},
			{"codebase-memory-mcp-0.13.0", "--transport", "stdio"},
			{"codebase-memory-mcp-0.13.0", "--transport=stdio"},
		} {
			t.Run(strings.Join(serverArgv, " "), func(t *testing.T) {
				info := agentInfo("claude", []string{"claude"})
				nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
				args := map[int][]string{20: {"claude"}, 30: serverArgv}
				if checkLive(info, "claude", nodes, args) {
					t.Fatalf("persistent server form %q falsely counted as active work", serverArgv)
				}
			})
		}
	})

	t.Run("one-shot and mixed argv forms stay active under claude", func(t *testing.T) {
		info := agentInfo("claude", []string{"claude"})
		baseNodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		if checkLive(info, "claude", baseNodes, map[int][]string{20: {"claude"}, 30: {"codebase-memory-mcp-0.13.0"}}) {
			t.Fatal("baseline bare server under claude must be idle")
		}
		for _, extra := range [][]string{
			{"serve", "--help"},
			{"serve", "--version"},
			{"--help", "--transport", "STDIO"},
			{"--verbose", "cli", "--transport", "STDIO"},
			{"server", "status"},
			{"gateway", "stop"},
			{"mcp", "--help"},
			{"mcp", "serve", "--help"},
			{"--version", "--stdio"},
			{"--stdio", "--help"},
			{"--quiet", "cli", "--stdio"},
			{"--stdio", "cli", "check"},
			{"--config", "cfg", "cli", "--transport=stdio"},
			{"cli", "check"},
			{"cli", "--stdio"},
			{"--version"},
			{"--help"},
			{"mcp", "cli"},
			{"--transport", "STDIO"},
			{"--transport=STDIO"},
			{"-h"},
			{"-V"},
			{"-v"},
			{"help"},
			{"version"},
			{"serve", "help"},
			{"mcp", "version"},
			{"--", "--stdio"},
			{"serve", "--", "--help"},
			{"--stdio", "--"},
			{"--debug", "--transport", "stdio"},
			{"server"},
			{"gateway"},
			{"mcp", "serve", "status"},
		} {
			serverArgv := append([]string{"codebase-memory-mcp-0.13.0"}, extra...)
			t.Run(strings.Join(extra, " "), func(t *testing.T) {
				args := map[int][]string{20: {"claude"}, 30: serverArgv}
				if !checkLive(info, "claude", baseNodes, args) {
					t.Fatalf("one-shot invocation %q must remain active work", serverArgv)
				}
			})
		}
	})

	t.Run("service flag does not bypass versioned MCP one-shot rejection", func(t *testing.T) {
		info := agentInfo("claude", []string{"claude"})
		nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		if checkLive(info, "claude", nodes, map[int][]string{20: {"claude"}, 30: {"codebase-memory-mcp-0.13.0"}}) {
			t.Fatal("baseline bare server under claude must be idle")
		}
		for _, tc := range []struct {
			name string
			argv []string
		}{
			{"cli with joined service flag", []string{"codebase-memory-mcp-0.13.0", "cli", "--type=service"}},
			{"cli with split service flag", []string{"codebase-memory-mcp-0.13.0", "cli", "--type", "service"}},
			{"bare with joined service flag", []string{"codebase-memory-mcp-0.13.0", "--type=service"}},
			{"bare with split service flag", []string{"codebase-memory-mcp-0.13.0", "--type", "service"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				args := map[int][]string{20: {"claude"}, 30: tc.argv}
				if !checkLive(info, "claude", nodes, args) {
					t.Fatalf("%q must remain active work and not be skipped as a service host", tc.argv)
				}
			})
		}
	})

	t.Run("manual shell foreground leader and background versioned MCP stay active", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			fg   int
			argv []string
		}{
			{"foreground leader bare", 20, []string{"codebase-memory-mcp-0.13.0"}},
			{"foreground leader cli check", 20, []string{"codebase-memory-mcp-0.13.0", "cli", "check"}},
			{"background pgid zero bare", 0, []string{"codebase-memory-mcp-0.13.0"}},
			{"background pgid shell bare", 10, []string{"codebase-memory-mcp-0.13.0"}},
			{"background pgid zero cli check", 0, []string{"codebase-memory-mcp-0.13.0", "cli", "check"}},
			{"background pgid shell cli check", 10, []string{"codebase-memory-mcp-0.13.0", "cli", "check"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var fgProcs []PaneProcess
				if tc.fg == 20 {
					fgProcs = []PaneProcess{{
						PID: 20, Name: "codebase-memory-mcp-0.13.0", Argv: slices.Clone(tc.argv),
					}}
				}
				info := PaneProcessInfo{
					ShellPID:            10,
					ForegroundGroupID:   tc.fg,
					ForegroundProcesses: fgProcs,
				}
				nodes := []procTreeEntry{{PID: 20, PPID: 10, PGID: 20}}
				args := map[int][]string{20: tc.argv}
				if !checkLive(info, "claude", nodes, args) {
					t.Fatalf("shell-launched %q (fg=%d) must remain active work", tc.argv, tc.fg)
				}
			})
		}
		// Control: removing the manual process leaves the shell idle.
		if checkLive(PaneProcessInfo{ShellPID: 10}, "claude", nil, nil) {
			t.Fatal("empty shell baseline must be idle")
		}
	})

	t.Run("foreground group id on MCP child under claude still enforces argv and blocks launcher promotion", func(t *testing.T) {
		info := PaneProcessInfo{
			ShellPID:          10,
			ForegroundGroupID: 30,
			ForegroundProcesses: []PaneProcess{{
				PID: 30, Name: "codebase-memory-mcp-0.13.0", Argv: []string{"codebase-memory-mcp-0.13.0"},
			}},
		}
		baseNodes := []procTreeEntry{
			agentNode,
			{PID: 30, PPID: 20, PGID: 30},
		}
		if checkLive(info, "claude", baseNodes, map[int][]string{20: {"claude"}, 30: {"codebase-memory-mcp-0.13.0"}}) {
			t.Fatal("bare versioned MCP under claude with fg=child must still be idle")
		}
		oneShotInfo := PaneProcessInfo{
			ShellPID:          10,
			ForegroundGroupID: 30,
			ForegroundProcesses: []PaneProcess{{
				PID: 30, Name: "codebase-memory-mcp-0.13.0", Argv: []string{"codebase-memory-mcp-0.13.0", "cli", "check"},
			}},
		}
		if !checkLive(oneShotInfo, "claude", baseNodes, map[int][]string{20: {"claude"}, 30: {"codebase-memory-mcp-0.13.0", "cli", "check"}}) {
			t.Fatal("one-shot versioned MCP under claude with fg=child must stay active")
		}
		withServiceChild := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 30, PGID: 40})
		if !checkLive(info, "claude", withServiceChild, map[int][]string{
			20: {"claude"},
			30: {"codebase-memory-mcp-0.13.0"},
			40: {"/opt/bin/helper", "--type=service"},
		}) {
			t.Fatal("versioned MCP promoted only by ForegroundGroupID must not act as launcher for child service host")
		}
	})

	t.Run("recognized agent or bridge child never marks versioned MCP ancestor as verified (P1-B)", func(t *testing.T) {
		fgFor := func(fg int, nodes []procTreeEntry, args map[int][]string) []PaneProcess {
			var out []PaneProcess
			for _, n := range nodes {
				if n.PGID != fg {
					continue
				}
				argv := args[n.PID]
				name := ""
				if len(argv) > 0 {
					name = paneCommandName(argv[0])
				}
				out = append(out, PaneProcess{PID: n.PID, Name: name, Argv: slices.Clone(argv)})
			}
			return out
		}
		for _, tc := range []struct {
			name      string
			kind      string
			childArgv []string
		}{
			{"claude child", "claude", []string{"/usr/local/bin/claude"}},
			{"codex child", "codex", []string{"/opt/bin/codex"}},
			{"antigravity child", "agy", []string{"/opt/agy/bin/antigravity"}},
			{"bridge child", "cursor", []string{"collie", "_bridge", "cursor"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mcpArgv := []string{"codebase-memory-mcp-0.13.0", "cli", "check"}
				nodes := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 30, PPID: 20, PGID: 20},
				}
				args := map[int][]string{20: mcpArgv, 30: tc.childArgv}
				info := PaneProcessInfo{
					ShellPID:            10,
					ForegroundGroupID:   20,
					ForegroundProcesses: fgFor(20, nodes, args),
				}
				if !checkLive(info, tc.kind, nodes, args) {
					t.Fatalf("one-shot versioned MCP ancestor with %s must stay active", tc.name)
				}
				withHelperNodes := append(slices.Clone(nodes), procTreeEntry{PID: 40, PPID: 20, PGID: 20})
				withHelperArgs := map[int][]string{
					20: mcpArgv,
					30: tc.childArgv,
					40: {"/opt/bin/helper", "--type=service"},
				}
				withHelperInfo := PaneProcessInfo{
					ShellPID:            10,
					ForegroundGroupID:   20,
					ForegroundProcesses: fgFor(20, withHelperNodes, withHelperArgs),
				}
				if !checkLive(withHelperInfo, tc.kind, withHelperNodes, withHelperArgs) {
					t.Fatalf("one-shot versioned MCP ancestor with %s and helper --type=service must stay active", tc.name)
				}
				withoutChildNodes := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 40, PPID: 20, PGID: 20},
				}
				withoutChildArgs := map[int][]string{
					20: mcpArgv,
					40: {"/opt/bin/helper", "--type=service"},
				}
				withoutChildInfo := PaneProcessInfo{
					ShellPID:            10,
					ForegroundGroupID:   20,
					ForegroundProcesses: fgFor(20, withoutChildNodes, withoutChildArgs),
				}
				if !checkLive(withoutChildInfo, tc.kind, withoutChildNodes, withoutChildArgs) {
					t.Fatalf("control without %s must also stay active", tc.name)
				}
			})
		}

		// Positive control: a custom profile whose own process matches isAgent
		// stays verified even if its executable name is versioned-MCP-shaped.
		const profile = "foo-mcp-1.2"
		profileSrv := &Server{dataDir: t.TempDir()}
		writeTestBridgeTUIPlugin(t, profileSrv.dataDir, profile, profile, "claude")
		nodes := []procTreeEntry{{PID: 20, PPID: 10, PGID: 20}}
		args := map[int][]string{20: {"/opt/bin/" + profile}}
		info := PaneProcessInfo{
			ShellPID:            10,
			ForegroundGroupID:   20,
			ForegroundProcesses: fgFor(20, nodes, args),
		}
		if profileSrv.paneHasWorkDescendantWithMode(info, profile, nodes, args, true) {
			t.Fatal("self-identified versioned-MCP-named custom agent must stay idle")
		}
	})

	t.Run("ACP bridge data arguments do not promote one-shot tools and confirmed ACP/RPC servers anchor stdio MCP (P1-A, P2-A)", func(t *testing.T) {
		fgFor := func(fg int, nodes []procTreeEntry, args map[int][]string) []PaneProcess {
			var out []PaneProcess
			for _, n := range nodes {
				if n.PGID != fg {
					continue
				}
				argv := args[n.PID]
				name := ""
				if len(argv) > 0 {
					name = paneCommandName(argv[0])
				}
				out = append(out, PaneProcess{PID: n.PID, Name: name, Argv: slices.Clone(argv)})
			}
			return out
		}
		mkInfo := func(fg int, nodes []procTreeEntry, args map[int][]string) PaneProcessInfo {
			return PaneProcessInfo{
				ShellPID:            10,
				ForegroundGroupID:   fg,
				ForegroundProcesses: fgFor(fg, nodes, args),
			}
		}

		for _, project := range []string{"demo", "acp"} {
			for _, fg := range []int{20, 30, 40} {
				name := "fg=" + strconv.Itoa(fg) + " project=" + project
				t.Run(name, func(t *testing.T) {
					bridgeArgv := []string{"collie", "_bridge", "cursor"}
					acpArgv := []string{"/opt/cursor/cursor-agent", "acp"}
					queryArgv := []string{"codebase-memory-mcp-0.13.0", "cli", "--quiet", "search_graph", "--project", project, "--name-pattern", "^main$"}
					nodes := []procTreeEntry{
						{PID: 20, PPID: 10, PGID: 20},
						{PID: 30, PPID: 20, PGID: 30},
						{PID: 40, PPID: 30, PGID: 40},
					}
					if fg == 20 {
						nodes[1].PGID = 20
						nodes[2].PGID = 20
					} else if fg == 30 {
						nodes[2].PGID = 30
					}
					args := map[int][]string{20: bridgeArgv, 30: acpArgv, 40: queryArgv}
					if !checkLive(mkInfo(fg, nodes, args), "cursor", nodes, args) {
						t.Fatalf("query child %q (fg=%d) must remain active work", queryArgv, fg)
					}
					// Removing the query node leaves the ACP bridge idle.
					baseNodes := nodes[:2]
					baseArgs := map[int][]string{20: bridgeArgv, 30: acpArgv}
					baseFG := fg
					if baseFG == 40 {
						// Verify removing PID 40 cleanly without reusing a deleted PID in ForegroundProcesses.
						baseFG = 30
					}
					if checkLive(mkInfo(baseFG, baseNodes, baseArgs), "cursor", baseNodes, baseArgs) {
						t.Fatalf("baseline ACP bridge without query node must be idle (fg=%d baseFG=%d)", fg, baseFG)
					}
				})
			}
		}

		t.Run("double-dash acp argument stays active under bridge", func(t *testing.T) {
			bridgeArgv := []string{"collie", "_bridge", "cursor"}
			acpArgv := []string{"/opt/cursor/cursor-agent", "acp"}
			queryArgv := []string{"codebase-memory-mcp-0.13.0", "cli", "search", "--", "acp"}
			nodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 30, PPID: 20, PGID: 20},
				{PID: 40, PPID: 30, PGID: 20},
			}
			args := map[int][]string{20: bridgeArgv, 30: acpArgv, 40: queryArgv}
			if !checkLive(mkInfo(20, nodes, args), "cursor", nodes, args) {
				t.Fatal("data token acp after -- must not promote command to ACP launcher")
			}
			baseNodes := nodes[:2]
			baseArgs := map[int][]string{20: bridgeArgv, 30: acpArgv}
			if checkLive(mkInfo(20, baseNodes, baseArgs), "cursor", baseNodes, baseArgs) {
				t.Fatal("baseline without query child must be idle")
			}
		})

		t.Run("versioned ACP server directly under bridge and behind shell wrapper", func(t *testing.T) {
			for _, wrapped := range []bool{false, true} {
				name := "direct"
				if wrapped {
					name = "shell-wrapped"
				}
				t.Run(name, func(t *testing.T) {
					bridgeArgv := []string{"collie", "_bridge", "foo"}
					acpArgv := []string{"foo-mcp-1.2", "acp"}
					var nodes []procTreeEntry
					args := map[int][]string{20: bridgeArgv}
					acpPID := 30
					if wrapped {
						nodes = []procTreeEntry{
							{PID: 20, PPID: 10, PGID: 20},
							{PID: 25, PPID: 20, PGID: 20},
							{PID: 30, PPID: 25, PGID: 20},
						}
						args[25] = []string{"/bin/sh", "/opt/foo/entry.sh"}
						args[30] = acpArgv
					} else {
						nodes = []procTreeEntry{
							{PID: 20, PPID: 10, PGID: 20},
							{PID: 30, PPID: 20, PGID: 20},
						}
						args[30] = acpArgv
					}
					if checkLive(mkInfo(20, nodes, args), "foo", nodes, args) {
						t.Fatalf("real %s foo-mcp-1.2 acp under bridge must be idle", name)
					}
					jobNodes := append(slices.Clone(nodes), procTreeEntry{PID: 40, PPID: acpPID, PGID: 20})
					jobArgs := map[int][]string{20: bridgeArgv, 30: acpArgv, 40: {"go", "test", "./..."}}
					if wrapped {
						jobArgs[25] = args[25]
					}
					if !checkLive(mkInfo(20, jobNodes, jobArgs), "foo", jobNodes, jobArgs) {
						t.Fatalf("ordinary job beneath %s foo-mcp-1.2 acp must stay active", name)
					}
					queryArgs := map[int][]string{20: bridgeArgv, 30: acpArgv, 40: {"codebase-memory-mcp-0.13.0", "cli", "--project", "acp"}}
					if wrapped {
						queryArgs[25] = args[25]
					}
					if !checkLive(mkInfo(20, jobNodes, queryArgs), "foo", jobNodes, queryArgs) {
						t.Fatalf("query with --project acp beneath %s foo-mcp-1.2 acp must stay active", name)
					}
				})
			}
		})

		t.Run("shell wrapper under bridge rejects one-shot and mixed ACP flag probes (P1-2)", func(t *testing.T) {
			bridgeArgv := []string{"collie", "_bridge", "cursor"}
			shArgv := []string{"/bin/sh", "/opt/cursor/entry.sh"}
			baseNodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 30, PPID: 20, PGID: 20},
			}
			baseArgs := map[int][]string{20: bridgeArgv, 30: shArgv}
			if checkLive(mkInfo(20, baseNodes, baseArgs), "cursor", baseNodes, baseArgs) {
				t.Fatal("baseline bridge with shell wrapper must be idle")
			}
			for _, badArgv := range [][]string{
				{"codebase-memory-mcp-0.13.0", "cli", "--quiet", "search_graph", "--project", "acp"},
				{"codebase-memory-mcp-0.13.0", "cli", "search", "--", "acp"},
				{"codebase-memory-mcp-0.13.0", "--project", "acp"},
				{"codebase-memory-mcp-0.13.0", "--project", "--acp"},
				{"codebase-memory-mcp-0.13.0", "search", "acp"},
				{"codebase-memory-mcp-0.13.0", "search", "--acp"},
				{"codebase-memory-mcp-0.13.0", "--", "--acp"},
				{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--acp"},
				{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--mode=rpc"},
				{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--mode", "rpc"},
				{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--mode", "text"},
				{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--", "--acp"},
				{"codebase-memory-mcp-0.13.0", "--mode", "text"},
				{"codebase-memory-mcp-0.13.0", "--model", "--acp"},
				{"codebase-memory-mcp-0.13.0", "--model="},
				{"codebase-memory-mcp-0.13.0", "--model"},
				{"codebase-memory-mcp-0.13.0", "--mode"},
				{"codebase-memory-mcp-0.13.0", "acp", "serve", "cli"},
				{"codebase-memory-mcp-0.13.0", "acp", "--help"},
				{"codebase-memory-mcp-0.13.0", "--help", "acp"},
			} {
				nodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 30, PGID: 20})
				args := map[int][]string{20: bridgeArgv, 30: shArgv, 40: badArgv}
				if !checkLive(mkInfo(20, nodes, args), "cursor", nodes, args) {
					t.Fatalf("wrapper child %q must stay active", badArgv)
				}
			}
		})

		t.Run("cursor real ACP args do not allow child cli --mode rpc bypass across foreground groups (P1-1, P1-2)", func(t *testing.T) {
			bridgeArgv := []string{"collie", "_bridge", "cursor"}
			acpArgv := append([]string{"/opt/cursor/cursor-agent"}, cursorACPArgs(acpBridgeConfig{Bypass: true, Model: "auto"})...)
			for _, fg := range []int{20, 30, 40} {
				t.Run("fg="+strconv.Itoa(fg), func(t *testing.T) {
					nodes := []procTreeEntry{
						{PID: 20, PPID: 10, PGID: 20},
						{PID: 30, PPID: 20, PGID: 30},
						{PID: 40, PPID: 30, PGID: 40},
					}
					if fg == 20 {
						nodes[1].PGID = 20
						nodes[2].PGID = 20
					} else if fg == 30 {
						nodes[2].PGID = 30
					}
					args := map[int][]string{
						20: bridgeArgv,
						30: acpArgv,
						40: {"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--mode", "rpc"},
					}
					if !checkLive(mkInfo(fg, nodes, args), "cursor", nodes, args) {
						t.Fatalf("child --quiet cli --mode rpc under real cursor ACP args (fg=%d) must stay active", fg)
					}
					baseNodes := nodes[:2]
					baseArgs := map[int][]string{20: bridgeArgv, 30: acpArgv}
					baseFG := fg
					if baseFG == 40 {
						baseFG = 30
					}
					if checkLive(mkInfo(baseFG, baseNodes, baseArgs), "cursor", baseNodes, baseArgs) {
						t.Fatalf("real cursor ACP bridge without child must be idle (fg=%d baseFG=%d)", fg, baseFG)
					}
				})
			}
		})

		t.Run("real cursor, omp, and pi arg builders under shell->node wrapper (P1-1, P2-A)", func(t *testing.T) {
			tmp := t.TempDir()
			script := filepath.Join(tmp, "entry.js")
			if err := os.WriteFile(script, []byte("export {};\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name       string
				kind       string
				serverArgs []string
			}{
				{"cursor default", "cursor", cursorACPArgs(acpBridgeConfig{})},
				{"cursor bypass", "cursor", cursorACPArgs(acpBridgeConfig{Bypass: true})},
				{"cursor model", "cursor", cursorACPArgs(acpBridgeConfig{Model: "auto"})},
				{"cursor bypass+model", "cursor", cursorACPArgs(acpBridgeConfig{Bypass: true, Model: "auto"})},
				{"omp default", "omp", ompACPArgs(acpBridgeConfig{})},
				{"omp bypass", "omp", ompACPArgs(acpBridgeConfig{Bypass: true})},
				{"omp model", "omp", ompACPArgs(acpBridgeConfig{Model: "auto"})},
				{"omp bypass+model", "omp", ompACPArgs(acpBridgeConfig{Bypass: true, Model: "auto", Effort: "high"})},
				{"pi default", "pi", piRPCArgs(acpBridgeConfig{})},
				{"pi bypass", "pi", piRPCArgs(acpBridgeConfig{Bypass: true})},
				{"pi model", "pi", piRPCArgs(acpBridgeConfig{Model: "auto"})},
				{"pi bypass+model", "pi", piRPCArgs(acpBridgeConfig{Bypass: true, Model: "auto", Effort: "high", Resume: "s1"})},
				{"acp serve with flags", "custom", []string{"acp", "serve", "-y", "--model", "Auto", "--effort", "high", "-C", tmp}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					bridgeArgv := []string{"collie", "_bridge", tc.kind}
					shArgv := []string{"/bin/sh", "/opt/bridge/entry.sh"}
					nodeArgv := append([]string{"node", script}, tc.serverArgs...)
					nodes := []procTreeEntry{
						{PID: 20, PPID: 10, PGID: 20},
						{PID: 25, PPID: 20, PGID: 30},
						{PID: 30, PPID: 25, PGID: 30},
					}
					args := map[int][]string{20: bridgeArgv, 25: shArgv, 30: nodeArgv}
					if checkLive(mkInfo(20, nodes, args), tc.kind, nodes, args) {
						t.Fatalf("idle %s (%q) must not be reported active", tc.name, nodeArgv)
					}
					mcpNodes := append(slices.Clone(nodes), procTreeEntry{PID: 40, PPID: 30, PGID: 30})
					mcpArgs := map[int][]string{
						20: bridgeArgv, 25: shArgv, 30: nodeArgv,
						40: {"codebase-memory-mcp-0.13.0", "--stdio"},
					}
					if checkLive(mkInfo(20, mcpNodes, mcpArgs), tc.kind, mcpNodes, mcpArgs) {
						t.Fatalf("persistent M --stdio beneath %s must be idle", tc.name)
					}
					for _, bad := range []struct {
						label string
						argv  []string
					}{
						{"query", []string{"codebase-memory-mcp-0.13.0", "--quiet", "cli", "--mode", "rpc"}},
						{"job", []string{"go", "test", "./..."}},
					} {
						badArgs := map[int][]string{20: bridgeArgv, 25: shArgv, 30: nodeArgv, 40: bad.argv}
						if !checkLive(mkInfo(20, mcpNodes, badArgs), tc.kind, mcpNodes, badArgs) {
							t.Fatalf("%s beneath %s must remain active", bad.label, tc.name)
						}
					}
				})
			}
		})

		t.Run("node script index handles -- and repeated --require values", func(t *testing.T) {
			tmp := t.TempDir()
			script := filepath.Join(tmp, "app.js")
			if err := os.WriteFile(script, []byte("export {};\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			bridgeArgv := []string{"collie", "_bridge", "cursor"}
			shArgv := []string{"/bin/sh", "/opt/cursor/entry.sh"}
			for _, tc := range []struct {
				name     string
				nodeArgv []string
				wantWork bool
			}{
				{"node -- script.js acp", []string{"node", "--", script, "acp"}, false},
				{"node --require X X acp", []string{"node", "--require", script, script, "acp"}, false},
				{"node -- script.js -- acp", []string{"node", "--", script, "--", "acp"}, true},
				{"node -- script.js --quiet cli --acp", []string{"node", "--", script, "--quiet", "cli", "--acp"}, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					nodes := []procTreeEntry{
						{PID: 20, PPID: 10, PGID: 20},
						{PID: 25, PPID: 20, PGID: 30},
						{PID: 30, PPID: 25, PGID: 30},
					}
					args := map[int][]string{20: bridgeArgv, 25: shArgv, 30: tc.nodeArgv}
					if got := checkLive(mkInfo(20, nodes, args), "cursor", nodes, args); got != tc.wantWork {
						t.Fatalf("work for %q = %v, want %v", tc.nodeArgv, got, tc.wantWork)
					}
				})
			}
		})

		t.Run("confirmed node RPC and ACP bridge servers anchor stdio MCP while rejecting queries and jobs (P2-A)", func(t *testing.T) {
			for _, tc := range []struct {
				name       string
				kind       string
				bridgeArgv []string
				wrapper    []string
				serverArgv []string
			}{
				{
					name:       "pi bridge node rpc",
					kind:       "pi",
					bridgeArgv: []string{"collie", "_bridge", "pi"},
					serverArgv: []string{"node", "/opt/bin/cli.js", "--mode", "rpc"},
				},
				{
					name:       "cursor bridge shell node acp",
					kind:       "cursor",
					bridgeArgv: []string{"collie", "_bridge", "cursor"},
					wrapper:    []string{"/bin/sh", "/opt/cursor/entry.sh"},
					serverArgv: []string{"node", "/opt/bin/index.js", "acp"},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					nodes := []procTreeEntry{{PID: 20, PPID: 10, PGID: 20}}
					args := map[int][]string{20: tc.bridgeArgv}
					parentPID := 20
					if len(tc.wrapper) > 0 {
						nodes = append(nodes, procTreeEntry{PID: 25, PPID: 20, PGID: 20})
						args[25] = tc.wrapper
						parentPID = 25
					}
					nodes = append(nodes, procTreeEntry{PID: 30, PPID: parentPID, PGID: 20})
					args[30] = tc.serverArgv
					mcpNodes := append(slices.Clone(nodes), procTreeEntry{PID: 40, PPID: 30, PGID: 20})
					mcpArgs := map[int][]string{}
					for k, v := range args {
						mcpArgs[k] = slices.Clone(v)
					}
					mcpArgs[40] = []string{"codebase-memory-mcp-0.13.0", "--stdio"}
					if checkLive(mkInfo(20, mcpNodes, mcpArgs), tc.kind, mcpNodes, mcpArgs) {
						t.Fatalf("persistent M --stdio beneath confirmed %s must be idle", tc.name)
					}
					for _, bad := range []struct {
						label string
						argv  []string
					}{
						{"query with project acp", []string{"codebase-memory-mcp-0.13.0", "cli", "--quiet", "search_graph", "--project", "acp"}},
						{"ordinary job", []string{"go", "test", "./..."}},
					} {
						badArgs := map[int][]string{}
						for k, v := range args {
							badArgs[k] = slices.Clone(v)
						}
						badArgs[40] = bad.argv
						if !checkLive(mkInfo(20, mcpNodes, badArgs), tc.kind, mcpNodes, badArgs) {
							t.Fatalf("%s beneath %s must stay active", bad.label, tc.name)
						}
					}
					// User shell under the confirmed ACP/RPC server still breaks the chain.
					shNodes := append(slices.Clone(nodes),
						procTreeEntry{PID: 35, PPID: 30, PGID: 20},
						procTreeEntry{PID: 40, PPID: 35, PGID: 20},
					)
					shArgs := map[int][]string{}
					for k, v := range args {
						shArgs[k] = slices.Clone(v)
					}
					shArgs[35] = []string{"bash", "-c", "codebase-memory-mcp-0.13.0 --stdio"}
					shArgs[40] = []string{"codebase-memory-mcp-0.13.0", "--stdio"}
					if !checkLive(mkInfo(20, shNodes, shArgs), tc.kind, shNodes, shArgs) {
						t.Fatalf("user shell under %s must break versioned MCP exemption", tc.name)
					}
					// Shell wrapper itself must NOT satisfy agent ancestry for M --stdio.
					if len(tc.wrapper) > 0 {
						directUnderWrapper := []procTreeEntry{
							{PID: 20, PPID: 10, PGID: 20},
							{PID: 25, PPID: 20, PGID: 20},
							{PID: 40, PPID: 25, PGID: 20},
						}
						directArgs := map[int][]string{
							20: tc.bridgeArgv,
							25: tc.wrapper,
							40: {"codebase-memory-mcp-0.13.0", "--stdio"},
						}
						if !checkLive(mkInfo(20, directUnderWrapper, directArgs), tc.kind, directUnderWrapper, directArgs) {
							t.Fatalf("M --stdio directly under shell wrapper in %s must stay active", tc.name)
						}
					}
				})
			}
		})
	})

	t.Run("versioned non-MCP commands stay active under claude", func(t *testing.T) {
		info := agentInfo("claude", []string{"claude"})
		nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
		if checkLive(info, "claude", nodes, map[int][]string{20: {"claude"}, 30: {"codebase-memory-mcp-0.13.0"}}) {
			t.Fatal("baseline bare MCP server under claude must be idle")
		}
		for _, cmd := range []string{"python-3.12.0", "go-1.26.0"} {
			t.Run(cmd, func(t *testing.T) {
				args := map[int][]string{20: {"claude"}, 30: {cmd}}
				if !checkLive(info, "claude", nodes, args) {
					t.Fatalf("versioned non-MCP command %q must remain active work", cmd)
				}
			})
		}
	})

	t.Run("server under plain bash parent stays active", func(t *testing.T) {
		info := PaneProcessInfo{ShellPID: 10, ForegroundGroupID: 20}
		nodes := []procTreeEntry{
			{PID: 20, PPID: 10, PGID: 20},
			{PID: 30, PPID: 20, PGID: 30},
		}
		args := map[int][]string{
			20: {"/bin/bash"},
			30: {"codebase-memory-mcp-0.13.0"},
		}
		if !checkLive(info, "claude", nodes, args) {
			t.Fatal("versioned MCP server launched by a plain shell must stay active")
		}
		if checkLive(info, "claude", nodes[:1], map[int][]string{20: {"/bin/bash"}}) {
			t.Fatal("baseline plain shell without MCP child must be idle")
		}
	})

	t.Run("server directly under pane shell without agent stays active", func(t *testing.T) {
		info := PaneProcessInfo{ShellPID: 10}
		nodes := []procTreeEntry{{PID: 30, PPID: 10, PGID: 30}}
		args := map[int][]string{30: {"codebase-memory-mcp-0.13.0"}}
		if !checkLive(info, "claude", nodes, args) {
			t.Fatal("versioned MCP server directly under the pane shell must stay active")
		}
		if checkLive(info, "claude", nil, nil) {
			t.Fatal("empty pane shell baseline must be idle")
		}
	})

	t.Run("server behind user bash wrapper stays active", func(t *testing.T) {
		info := agentInfo("claude", []string{"claude"})
		// Single-point contrast: direct claude -> M is idle; inserting a
		// user bash -c wrapper between them breaks the exemption.
		directNodes := []procTreeEntry{
			agentNode,
			{PID: 30, PPID: 20, PGID: 30},
		}
		directArgs := map[int][]string{
			20: {"claude"},
			30: {"codebase-memory-mcp-0.13.0"},
		}
		if checkLive(info, "claude", directNodes, directArgs) {
			t.Fatal("baseline direct claude -> versioned MCP must be idle")
		}
		wrappedNodes := []procTreeEntry{
			agentNode,
			{PID: 25, PPID: 20, PGID: 25},
			{PID: 30, PPID: 25, PGID: 30},
		}
		wrappedArgs := map[int][]string{
			20: {"claude"},
			25: {"bash", "-c", "codebase-memory-mcp-0.13.0; wait"},
			30: {"codebase-memory-mcp-0.13.0"},
		}
		if !checkLive(info, "claude", wrappedNodes, wrappedArgs) {
			t.Fatal("user shell wrapper must break the agent-parent exemption")
		}
	})

	t.Run("server under ignored wrapper parent stays active conservatively (P2-1)", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			wrapperArgv []string
			childArgv   []string
		}{
			{"npx foo-mcp -> foo-mcp-1.2", []string{"npx", "-y", "foo-mcp"}, []string{"foo-mcp-1.2"}},
			{"foo-mcp -> versioned mcp", []string{"foo-mcp"}, []string{"codebase-memory-mcp-0.13.0"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				info := agentInfo("claude", []string{"claude"})
				baseNodes := []procTreeEntry{agentNode, {PID: 25, PPID: 20, PGID: 25}}
				baseArgs := map[int][]string{20: {"claude"}, 25: tc.wrapperArgv}
				if checkLive(info, "claude", baseNodes, baseArgs) {
					t.Fatalf("baseline ignored wrapper %q without versioned child must be idle", tc.wrapperArgv)
				}
				nodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 30, PPID: 25, PGID: 30})
				args := map[int][]string{20: {"claude"}, 25: tc.wrapperArgv, 30: tc.childArgv}
				if !checkLive(info, "claude", nodes, args) {
					t.Fatalf("versioned node %q under ignored wrapper %q must stay active conservatively", tc.childArgv, tc.wrapperArgv)
				}
			})
		}
	})

	t.Run("server under antigravity service-host launcher chain is idle and child job stays active", func(t *testing.T) {
		info := agentInfo("antigravity", []string{"/opt/agy/bin/antigravity"})
		baseNodes := []procTreeEntry{
			agentNode,
			{PID: 25, PPID: 20, PGID: 25},
			{PID: 30, PPID: 25, PGID: 30},
		}
		baseArgs := map[int][]string{
			20: {"/opt/agy/bin/antigravity"},
			25: {"/opt/agy/bin/host", "--type=service"},
			30: {"/usr/bin/codebase-memory-mcp-0.13.0"},
		}
		if checkLive(info, "agy", baseNodes, baseArgs) {
			t.Fatal("versioned MCP server under an agy launcher chain must be exempted")
		}
		jobNodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 25, PGID: 40})
		jobArgs := map[int][]string{
			20: {"/opt/agy/bin/antigravity"},
			25: {"/opt/agy/bin/host", "--type=service"},
			30: {"/usr/bin/codebase-memory-mcp-0.13.0"},
			40: {"go", "test", "./..."},
		}
		if !checkLive(info, "agy", jobNodes, jobArgs) {
			t.Fatal("ordinary job under antigravity service host must remain active work")
		}
		oneShotArgs := map[int][]string{
			20: {"/opt/agy/bin/antigravity"},
			25: {"/opt/agy/bin/host", "--type=service"},
			30: {"/usr/bin/codebase-memory-mcp-0.13.0", "cli", "--type=service"},
		}
		if !checkLive(info, "agy", baseNodes, oneShotArgs) {
			t.Fatal("one-shot versioned MCP with --type=service under agy host must remain active work")
		}
	})

	t.Run("codex direct, node-wrapped, app-server, and code-mode-host boundaries", func(t *testing.T) {
		t.Run("direct codex", func(t *testing.T) {
			info := agentInfo("codex", []string{"/opt/bin/codex"})
			nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
			args := map[int][]string{20: {"/opt/bin/codex"}, 30: {"codebase-memory-mcp-0.13.0"}}
			if checkLive(info, "codex", nodes, args) {
				t.Fatal("bare versioned MCP under codex must be idle")
			}
		})

		t.Run("node-wrapped codex", func(t *testing.T) {
			agentArgv := []string{"node", "/opt/bin/codex.js"}
			info := agentInfo("node", agentArgv)
			nodes := []procTreeEntry{agentNode, {PID: 30, PPID: 20, PGID: 30}}
			args := map[int][]string{20: agentArgv, 30: {"codebase-memory-mcp-0.13.0"}}
			if checkLive(info, "codex", nodes, args) {
				t.Fatal("bare versioned MCP under node-wrapped codex must be idle")
			}
		})

		t.Run("node-wrapped codex launching native codex", func(t *testing.T) {
			wrapperArgv := []string{"node", "/opt/bin/codex.js"}
			info := PaneProcessInfo{
				ShellPID:          10,
				ForegroundGroupID: 20,
				ForegroundProcesses: []PaneProcess{{
					PID: 21, Name: "codex", Argv: []string{"/opt/bin/codex"},
				}},
			}
			nodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 21, PPID: 20, PGID: 20},
				{PID: 30, PPID: 21, PGID: 30},
			}
			args := map[int][]string{
				20: wrapperArgv,
				21: {"/opt/bin/codex"},
				30: {"codebase-memory-mcp-0.13.0"},
			}
			if checkLive(info, "codex", nodes, args) {
				t.Fatal("bare versioned MCP under node->native codex must be idle")
			}
		})

		t.Run("codex app-server chain", func(t *testing.T) {
			for _, tc := range []struct {
				name    string
				appArgv []string
			}{
				{"native app-server", []string{"/opt/bin/codex", "app-server", "--listen", "unix://"}},
				{"node app-server", []string{"node", "/opt/bin/codex.js", "app-server", "--listen", "stdio://"}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					info := agentInfo("codex", []string{"/opt/bin/codex"})
					baseNodes := []procTreeEntry{
						agentNode,
						{PID: 25, PPID: 20, PGID: 25},
						{PID: 30, PPID: 25, PGID: 30},
					}
					baseArgs := map[int][]string{
						20: {"/opt/bin/codex"},
						25: tc.appArgv,
						30: {"codebase-memory-mcp-0.13.0"},
					}
					if checkLive(info, "codex", baseNodes, baseArgs) {
						t.Fatalf("bare versioned MCP under %q must be idle", tc.appArgv)
					}
					jobNodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 30, PGID: 40})
					jobArgs := map[int][]string{
						20: {"/opt/bin/codex"},
						25: tc.appArgv,
						30: {"codebase-memory-mcp-0.13.0"},
						40: {"go", "test", "./..."},
					}
					if !checkLive(info, "codex", jobNodes, jobArgs) {
						t.Fatalf("child job under %q -> versioned MCP must remain active", tc.appArgv)
					}
				})
			}
		})

		t.Run("codex-code-mode-host boundary stays active conservatively", func(t *testing.T) {
			info := agentInfo("codex", []string{"/opt/bin/codex"})
			baseNodes := []procTreeEntry{agentNode, {PID: 25, PPID: 20, PGID: 25}}
			baseArgs := map[int][]string{
				20: {"/opt/bin/codex"},
				25: {"codex-code-mode-host", "--listen", "grpc+stdio://"},
			}
			if checkLive(info, "codex", baseNodes, baseArgs) {
				t.Fatal("baseline codex-code-mode-host without versioned MCP child must be idle")
			}
			nodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 30, PPID: 25, PGID: 30})
			args := map[int][]string{
				20: {"/opt/bin/codex"},
				25: {"codex-code-mode-host", "--listen", "grpc+stdio://"},
				30: {"codebase-memory-mcp-0.13.0"},
			}
			if !checkLive(info, "codex", nodes, args) {
				t.Fatal("versioned MCP under codex-code-mode-host must remain active conservatively")
			}
		})
	})

	t.Run("unverified foreground wrapper does not bypass versioned MCP parent check", func(t *testing.T) {
		fgInfo := func(fg int, nodes []procTreeEntry, args map[int][]string) PaneProcessInfo {
			var fgProcs []PaneProcess
			for _, n := range nodes {
				if n.PGID != fg {
					continue
				}
				argv := args[n.PID]
				name := ""
				if len(argv) > 0 {
					name = paneCommandName(argv[0])
				}
				fgProcs = append(fgProcs, PaneProcess{PID: n.PID, Name: name, Argv: slices.Clone(argv)})
			}
			return PaneProcessInfo{
				ShellPID:            10,
				ForegroundGroupID:   fg,
				ForegroundProcesses: fgProcs,
			}
		}

		// Positive control: direct claude -> foo-mcp-1.2 is idle.
		directNodes := []procTreeEntry{
			agentNode,
			{PID: 40, PPID: 20, PGID: 40},
		}
		directArgs := map[int][]string{
			20: {"claude"},
			40: {"foo-mcp-1.2"},
		}
		if checkLive(fgInfo(20, directNodes, directArgs), "claude", directNodes, directArgs) {
			t.Fatal("direct claude -> foo-mcp-1.2 (fg=20) must be idle")
		}

		// Child job beneath exempted versioned MCP remains active.
		childJobNodes := append(slices.Clone(directNodes), procTreeEntry{PID: 50, PPID: 40, PGID: 50})
		childJobArgs := map[int][]string{
			20: {"claude"},
			40: {"foo-mcp-1.2"},
			50: {"go", "test", "./..."},
		}
		if !checkLive(fgInfo(20, childJobNodes, childJobArgs), "claude", childJobNodes, childJobArgs) {
			t.Fatal("child job beneath foo-mcp-1.2 (fg=20) must remain active")
		}

		// Unverified python wrapper stays active regardless of foreground group.
		for _, fg := range []int{20, 30, 40} {
			t.Run("python wrapper fg="+strconv.Itoa(fg), func(t *testing.T) {
				nodes := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 30, PPID: 20, PGID: 30},
					{PID: 40, PPID: 30, PGID: 40},
				}
				args := map[int][]string{
					20: {"claude"},
					30: {"python3", "run-job.py"},
					40: {"foo-mcp-1.2"},
				}
				if !checkLive(fgInfo(fg, nodes, args), "claude", nodes, args) {
					t.Fatalf("unverified python wrapper (fg=%d) must keep versioned MCP active", fg)
				}
			})
		}

		// User shell wrapper with fg=30 stays active.
		t.Run("shell wrapper fg=30", func(t *testing.T) {
			nodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 30, PPID: 20, PGID: 30},
				{PID: 40, PPID: 30, PGID: 40},
			}
			args := map[int][]string{
				20: {"claude"},
				30: {"bash", "-c", "foo-mcp-1.2; wait"},
				40: {"foo-mcp-1.2"},
			}
			if !checkLive(fgInfo(30, nodes, args), "claude", nodes, args) {
				t.Fatal("user shell wrapper (fg=30) must keep versioned MCP active")
			}
		})

		// Confirmed service host forwards trust across foreground groups,
		// while a service host under a shell or unverified wrapper stays active.
		for _, fg := range []int{20, 25} {
			t.Run("service host fg="+strconv.Itoa(fg), func(t *testing.T) {
				nodes := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 25, PPID: 20, PGID: 25},
					{PID: 30, PPID: 25, PGID: 30},
				}
				args := map[int][]string{
					20: {"/opt/agy/bin/antigravity"},
					25: {"/opt/agy/bin/host", "--type=service"},
					30: {"foo-mcp-1.2"},
				}
				if checkLive(fgInfo(fg, nodes, args), "agy", nodes, args) {
					t.Fatalf("confirmed service host under antigravity (fg=%d) must allow versioned MCP", fg)
				}
			})
		}
		t.Run("service host under plain shell fg=25", func(t *testing.T) {
			nodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 25, PPID: 20, PGID: 25},
				{PID: 30, PPID: 25, PGID: 30},
			}
			args := map[int][]string{
				20: {"/bin/bash"},
				25: {"/opt/agy/bin/host", "--type=service"},
				30: {"foo-mcp-1.2"},
			}
			if !checkLive(fgInfo(25, nodes, args), "agy", nodes, args) {
				t.Fatal("service host under plain shell (fg=25) must keep versioned MCP active")
			}
		})
		for _, fg := range []int{25, 28} {
			t.Run("service host under unverified wrapper fg="+strconv.Itoa(fg), func(t *testing.T) {
				nodes := []procTreeEntry{
					{PID: 20, PPID: 10, PGID: 20},
					{PID: 25, PPID: 20, PGID: 25},
					{PID: 28, PPID: 25, PGID: 28},
					{PID: 30, PPID: 28, PGID: 30},
				}
				args := map[int][]string{
					20: {"/opt/agy/bin/antigravity"},
					25: {"python3", "run-job.py"},
					28: {"/opt/agy/bin/host", "--type=service"},
					30: {"foo-mcp-1.2"},
				}
				if !checkLive(fgInfo(fg, nodes, args), "agy", nodes, args) {
					t.Fatalf("service host under unverified wrapper (fg=%d) must keep versioned MCP active", fg)
				}
			})
		}

		// Direct bridge child keeps existing bridge launcher handling.
		t.Run("direct bridge child stays idle", func(t *testing.T) {
			nodes := []procTreeEntry{
				{PID: 20, PPID: 10, PGID: 20},
				{PID: 30, PPID: 20, PGID: 30},
			}
			args := map[int][]string{
				20: {"collie", "_bridge", "cursor"},
				30: {"foo-mcp-1.2", "cli", "check"},
			}
			if checkLive(fgInfo(20, nodes, args), "cursor", nodes, args) {
				t.Fatal("direct bridge child must keep existing launcher handling")
			}
		})

		// Service-host classification must respect "--" and script entrypoints
		// so wrapper scripts carrying host-like data tokens stay active.
		t.Run("data arguments and flags after double dash do not spoof service host", func(t *testing.T) {
			for _, tc := range []struct {
				name string
				argv []string
				want bool
			}{
				{"python double dash type=example control", []string{"python3", "run-job.py", "--", "--type=example"}, false},
				{"python double dash type=service", []string{"python3", "run-job.py", "--", "--type=service"}, false},
				{"python double dash split type service", []string{"python3", "run-job.py", "--", "--type", "service"}, false},
				{"python type=service script flag", []string{"python3", "run-job.py", "--type=service"}, false},
				{"python input other.js control", []string{"python3", "run-job.py", "--input", "/opt/demo/other.js"}, false},
				{"python input file_utils_host.js", []string{"python3", "run-job.py", "--input", "/opt/demo/file_utils_host.js"}, false},
				{"python -c mentioning file_utils_host", []string{"python3", "-c", "print('file_utils_host')"}, false},
				{"python -m run_job with host input", []string{"python3", "-m", "run_job", "--input", "/opt/demo/file_utils_host.js"}, false},
				{"node input file_utils_host.js", []string{"node", "/opt/demo/run-job.js", "--input", "/opt/demo/file_utils_host.js"}, false},
				{"node type=service script flag", []string{"node", "/opt/demo/run-job.js", "--type=service"}, false},
				{"node double dash type=service", []string{"node", "/opt/demo/run-job.js", "--", "--type=service"}, false},
				{"node require file_utils_host.js before other script", []string{"node", "--require", "/opt/demo/file_utils_host.js", "/opt/demo/run-job.js"}, false},
				{"binary double dash type=service", []string{"/opt/agy/bin/host", "--", "--type=service"}, false},
				{"binary double dash split type service", []string{"/opt/agy/bin/host", "--", "--type", "service"}, false},
				{"binary type=service with trailing positional script", []string{"/opt/agy/bin/host", "--type=service", "run-job.py"}, false},
				{"binary conflicting type flag", []string{"/opt/agy/bin/host", "--type=gpu", "--type=service"}, false},
				{"pypy3 script with type=example control", []string{"pypy3", "run-job.py", "--type=example"}, false},
				{"pypy3 script with type=service", []string{"pypy3", "run-job.py", "--type=service"}, false},
				{"pypy3 script with split type service", []string{"pypy3", "run-job.py", "--type", "service"}, false},
				{"pypy3 attached -mrun_job with type=service", []string{"pypy3", "-mrun_job", "--type=service"}, false},
				{"pypy3 attached -mrun_job with split type service", []string{"pypy3", "-mrun_job", "--type", "service"}, false},
				{"pypy3 split -m run_job with type=service", []string{"pypy3", "-m", "run_job", "--type=service"}, false},
				{"pypy3 attached -mrun_job with type=example control", []string{"pypy3", "-mrun_job", "--type=example"}, false},
				{"unknown runner short flag with type=service", []string{"custom-runner", "-ejob", "--type=service"}, false},
				{"unknown runner long flag with type=service", []string{"custom-runner", "--entry=job", "--type=service"}, false},
				{"unknown runner boolean flag with type=service", []string{"custom-runner", "--verbose", "--type=service"}, false},
				{"perl script with type=example control", []string{"perl", "run-job.pl", "--type=example"}, false},
				{"perl script with type=service", []string{"perl", "run-job.pl", "--type=service"}, false},
				{"unknown runner with positional job and type=service", []string{"custom-runner", "job.txt", "--type=service"}, false},
				{"bun run script with type=service", []string{"bun", "run", "./run-job.js", "--type=service"}, false},
				{"bun run script with host input", []string{"bun", "run", "./run-job.js", "--input", "./file_utils_host.js"}, false},
				{"bun run task name with double dash type=service", []string{"bun", "run", "dev", "--", "--type=service"}, false},
				{"bun run bare task named file_utils_host", []string{"bun", "run", "file_utils_host"}, false},
				{"bun run bare filename task file_utils_host.js", []string{"bun", "run", "file_utils_host.js"}, false},
				{"bun run flag input file_utils_host.js", []string{"bun", "run", "--input", "./file_utils_host.js"}, false},
				{"bun double dash run file_utils_host.js", []string{"bun", "--", "run", "./file_utils_host.js"}, false},
				{"real binary file_utils_host", []string{"/opt/demo/file_utils_host"}, true},
				{"real binary type=service", []string{"/opt/agy/bin/host", "--type=service"}, true},
				{"real binary flag and type=service", []string{"/opt/agy/bin/host", "--no-sandbox", "--type=service"}, true},
				{"real binary split type service", []string{"/opt/agy/bin/host", "--type", "service"}, true},
				{"real node file_utils_host.js with type service", []string{"node", "/opt/demo/file_utils_host.js", "--type", "service"}, true},
				{"real node double dash file_utils_host.js", []string{"node", "--", "/opt/demo/file_utils_host.js"}, true},
				{"real bun direct file_utils_host.js", []string{"bun", "./file_utils_host.js"}, true},
				{"real bun run local file_utils_host.js", []string{"bun", "run", "./file_utils_host.js"}, true},
				{"real bun run absolute file_utils_host.ts", []string{"bun", "run", "/opt/demo/file_utils_host.ts"}, true},
				{"real bun run double dash local file_utils_host.js", []string{"bun", "run", "--", "./file_utils_host.js"}, true},
				{"real python file_utils_host.py", []string{"python3", "/opt/demo/file_utils_host.py"}, true},
				{"real python -u -W ignore file_utils_host.py", []string{"python3", "-u", "-W", "ignore", "/opt/demo/file_utils_host.py"}, true},
				{"real python -m file_utils_host", []string{"python3", "-m", "file_utils_host"}, true},
			} {
				if got := paneAgentServiceHost(tc.argv); got != tc.want {
					t.Fatalf("paneAgentServiceHost(%q) = %v, want %v", tc.argv, got, tc.want)
				}
			}

			for _, tc := range []struct {
				name string
				argv []string
			}{
				{"python double dash type=example", []string{"python3", "run-job.py", "--", "--type=example"}},
				{"python double dash type=service", []string{"python3", "run-job.py", "--", "--type=service"}},
				{"python double dash split type service", []string{"python3", "run-job.py", "--", "--type", "service"}},
				{"python type=service", []string{"python3", "run-job.py", "--type=service"}},
				{"python input other.js", []string{"python3", "run-job.py", "--input", "/opt/demo/other.js"}},
				{"python input file_utils_host.js", []string{"python3", "run-job.py", "--input", "/opt/demo/file_utils_host.js"}},
				{"node input file_utils_host.js", []string{"node", "/opt/demo/run-job.js", "--input", "/opt/demo/file_utils_host.js"}},
				{"node type=service", []string{"node", "/opt/demo/run-job.js", "--type=service"}},
				{"binary double dash type=service", []string{"/opt/agy/bin/host", "--", "--type=service"}},
				{"binary type=service trailing positional", []string{"/opt/agy/bin/host", "--type=service", "run-job.py"}},
				{"pypy3 type=example", []string{"pypy3", "run-job.py", "--type=example"}},
				{"pypy3 type=service", []string{"pypy3", "run-job.py", "--type=service"}},
				{"pypy3 split type service", []string{"pypy3", "run-job.py", "--type", "service"}},
				{"pypy3 attached -mrun_job type=service", []string{"pypy3", "-mrun_job", "--type=service"}},
				{"pypy3 attached -mrun_job split type service", []string{"pypy3", "-mrun_job", "--type", "service"}},
				{"pypy3 split -m run_job type=service", []string{"pypy3", "-m", "run_job", "--type=service"}},
				{"pypy3 attached -mrun_job type=example", []string{"pypy3", "-mrun_job", "--type=example"}},
				{"custom runner short flag type=service", []string{"custom-runner", "-ejob", "--type=service"}},
				{"custom runner long flag type=service", []string{"custom-runner", "--entry=job", "--type=service"}},
				{"perl type=example", []string{"perl", "run-job.pl", "--type=example"}},
				{"perl type=service", []string{"perl", "run-job.pl", "--type=service"}},
				{"custom runner job type=service", []string{"custom-runner", "job.txt", "--type=service"}},
				{"bun run script type=service", []string{"bun", "run", "./run-job.js", "--type=service"}},
				{"bun run script input file_utils_host.js", []string{"bun", "run", "./run-job.js", "--input", "./file_utils_host.js"}},
				{"bun run dev double dash type=service", []string{"bun", "run", "dev", "--", "--type=service"}},
				{"bun run bare filename task file_utils_host.js", []string{"bun", "run", "file_utils_host.js"}},
			} {
				for _, fg := range []int{20, 30, 40} {
					t.Run(tc.name+" fg="+strconv.Itoa(fg), func(t *testing.T) {
						nodes := []procTreeEntry{
							{PID: 20, PPID: 10, PGID: 20},
							{PID: 30, PPID: 20, PGID: 30},
							{PID: 40, PPID: 30, PGID: 40},
						}
						args := map[int][]string{
							20: {"claude"},
							30: tc.argv,
							40: {"foo-mcp-1.2"},
						}
						if !checkLive(fgInfo(fg, nodes, args), "claude", nodes, args) {
							t.Fatalf("wrapper %q (fg=%d) must not spoof service host and must keep versioned MCP active", tc.argv, fg)
						}
					})
				}
			}

			for _, tc := range []struct {
				name string
				argv []string
			}{
				{"node file_utils_host.js", []string{"node", "/opt/demo/file_utils_host.js", "--type", "service"}},
				{"bun direct file_utils_host.js", []string{"bun", "./file_utils_host.js"}},
				{"bun run file_utils_host.js", []string{"bun", "run", "./file_utils_host.js"}},
				{"binary file_utils_host", []string{"/opt/demo/file_utils_host"}},
				{"binary type=service", []string{"/opt/agy/bin/host", "--type=service"}},
				{"python file_utils_host.py", []string{"python3", "/opt/demo/file_utils_host.py"}},
			} {
				t.Run("standalone real "+tc.name+" fg=20", func(t *testing.T) {
					nodes := []procTreeEntry{
						{PID: 20, PPID: 10, PGID: 20},
						{PID: 30, PPID: 20, PGID: 30},
					}
					args := map[int][]string{
						20: {"claude"},
						30: tc.argv,
					}
					if checkLive(fgInfo(20, nodes, args), "claude", nodes, args) {
						t.Fatalf("standalone real service host %q under claude must be idle", tc.argv)
					}
				})
				for _, fg := range []int{20, 30} {
					t.Run("real "+tc.name+" fg="+strconv.Itoa(fg), func(t *testing.T) {
						nodes := []procTreeEntry{
							{PID: 20, PPID: 10, PGID: 20},
							{PID: 30, PPID: 20, PGID: 30},
							{PID: 40, PPID: 30, PGID: 40},
						}
						args := map[int][]string{
							20: {"claude"},
							30: tc.argv,
							40: {"foo-mcp-1.2"},
						}
						if checkLive(fgInfo(fg, nodes, args), "claude", nodes, args) {
							t.Fatalf("real service host %q (fg=%d) under claude must allow versioned MCP", tc.argv, fg)
						}
					})
				}
			}
		})
	})

	t.Run("liveFS multi-sidecar tree verifies real files and rejects non-canonical symlink", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink semantics differ on Windows")
		}
		tmp := t.TempDir()
		realDir := filepath.Join(tmp, "real")
		bundleDir := filepath.Join(realDir, "agentmemory", "dist")
		if err := os.MkdirAll(bundleDir, 0o755); err != nil {
			t.Fatal(err)
		}
		realBundle := filepath.Join(bundleDir, "standalone.mjs")
		if err := os.WriteFile(realBundle, []byte("export {};\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		linkRoot := filepath.Join(tmp, "valid-link")
		if err := os.Symlink(realDir, linkRoot); err != nil {
			t.Skipf("symlink creation unsupported: %v", err)
		}
		validEntry := filepath.Join(linkRoot, "agentmemory", "dist", "standalone.mjs")

		badTarget := filepath.Join(tmp, "releases", "rev1", "dist", "standalone.mjs")
		if err := os.MkdirAll(filepath.Dir(badTarget), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(badTarget, []byte("export {};\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		badEntryDir := filepath.Join(tmp, "bad", "agentmemory", "dist")
		if err := os.MkdirAll(badEntryDir, 0o755); err != nil {
			t.Fatal(err)
		}
		badEntry := filepath.Join(badEntryDir, "standalone.mjs")
		if err := os.Symlink(badTarget, badEntry); err != nil {
			t.Fatal(err)
		}

		mcpBin := filepath.Join(tmp, "codebase-memory-mcp-0.13.0")
		if err := os.WriteFile(mcpBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		info := agentInfo("claude", []string{"/usr/local/bin/claude"})
		baseNodes := []procTreeEntry{
			agentNode,
			{PID: 30, PPID: 20, PGID: 30},
			{PID: 31, PPID: 20, PGID: 31},
		}
		baseArgs := map[int][]string{
			20: {"/usr/local/bin/claude"},
			30: {mcpBin},
			31: {"node", validEntry, "--stdio"},
		}
		if checkLive(info, "claude", baseNodes, baseArgs) {
			t.Fatal("claude with valid symlinked agentmemory and bare versioned MCP must be idle under liveFS=true")
		}

		badNodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 32, PPID: 20, PGID: 32})
		badArgs := map[int][]string{
			20: {"/usr/local/bin/claude"},
			30: {mcpBin},
			31: {"node", validEntry, "--stdio"},
			32: {"node", badEntry, "--stdio"},
		}
		if !checkLive(info, "claude", badNodes, badArgs) {
			t.Fatal("agentmemory symlink resolving to non-canonical path must stay active under liveFS=true")
		}

		jobUnderMCPNodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 40, PPID: 30, PGID: 40})
		jobUnderMCPArgs := map[int][]string{
			20: {"/usr/local/bin/claude"},
			30: {mcpBin},
			31: {"node", validEntry, "--stdio"},
			40: {"go", "test", "./..."},
		}
		if !checkLive(info, "claude", jobUnderMCPNodes, jobUnderMCPArgs) {
			t.Fatal("job beneath versioned MCP in multi-sidecar tree must remain active")
		}

		jobUnderMemNodes := append(slices.Clone(baseNodes), procTreeEntry{PID: 41, PPID: 31, PGID: 41})
		jobUnderMemArgs := map[int][]string{
			20: {"/usr/local/bin/claude"},
			30: {mcpBin},
			31: {"node", validEntry, "--stdio"},
			41: {"go", "test", "./..."},
		}
		if !checkLive(info, "claude", jobUnderMemNodes, jobUnderMemArgs) {
			t.Fatal("job beneath agentmemory in multi-sidecar tree must remain active")
		}
	})
}
