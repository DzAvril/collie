package collie

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type localPaneWorkState int

const (
	// localPaneWorkQuiet means the local process tree was probed cleanly and
	// confirmed idle, or the pane is remote (where hub-local PID inspection
	// does not apply).
	localPaneWorkQuiet localPaneWorkState = iota
	// localPaneWorkActive means an active descendant job was detected.
	localPaneWorkActive
	// localPaneWorkUncertain means the pane is hub-local, but process
	// inspection failed (RPC error, invalid ShellPID, process-table error, or
	// timeout/cancellation) so shutdown paths must fail closed and not assume
	// quietness.
	localPaneWorkUncertain
)

// probeLocalPaneWork inspects the hub-local PTY shell process tree and returns
// a tri-state result so shutdown paths can refuse to close when local process
// inspection fails or times out, while remote panes retain their existing
// non-applicable semantics.
func (s *Server) probeLocalPaneWork(ctx context.Context, paneID, kind string) localPaneWorkState {
	if !isHubLocalPane(paneID) {
		return localPaneWorkQuiet
	}
	if s == nil || s.herdr == nil {
		return localPaneWorkUncertain
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	info, err := s.herdr.ProcessInfo(probeCtx, paneID)
	if err != nil || info.ShellPID <= 1 || probeCtx.Err() != nil {
		return localPaneWorkUncertain
	}
	descendants, err := listDescendantProcsErr(probeCtx, info.ShellPID)
	if err != nil || probeCtx.Err() != nil {
		return localPaneWorkUncertain
	}
	if len(descendants) == 0 {
		return localPaneWorkQuiet
	}
	args, err := paneProcessArgsErr(probeCtx, descendants)
	if err != nil || probeCtx.Err() != nil {
		return localPaneWorkUncertain
	}
	if s.paneHasWorkDescendantWithMode(info, kind, descendants, args, true) {
		return localPaneWorkActive
	}
	return localPaneWorkQuiet
}

// paneHasLocalWork checks the process tree rooted at the pane's own PTY
// shell. It is a best-effort probe for settlement and watchdog checks.
// Shutdown paths must use probeLocalPaneWork so probe failures are never
// treated as confirmed quietness.
func (s *Server) paneHasLocalWork(ctx context.Context, paneID, kind string) bool {
	return s.probeLocalPaneWork(ctx, paneID, kind) == localPaneWorkActive
}

func paneProcessArgs(ctx context.Context, descendants []procTreeEntry) map[int][]string {
	args, _ := paneProcessArgsErr(ctx, descendants)
	return args
}

// procCmdlineReader reads /proc/<pid>/cmdline on Linux. It is a seam so tests
// can simulate non-ENOENT read failures without spawning special processes.
var procCmdlineReader = func(pid int) ([]byte, error) {
	return os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
}

func paneProcessArgsErr(ctx context.Context, descendants []procTreeEntry) (map[int][]string, error) {
	args := make(map[int][]string, len(descendants))
	if runtime.GOOS == "linux" {
		for _, proc := range descendants {
			if ctx != nil && ctx.Err() != nil {
				return args, ctx.Err()
			}
			raw, err := procCmdlineReader(proc.PID)
			if err != nil {
				// ENOENT means the process exited between the process-table
				// scan and the cmdline read. Any other failure (EACCES/EPERM,
				// hidepid, ...) must surface so probeLocalPaneWork fails
				// closed as uncertain instead of treating a missing argv as
				// an idle tree.
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				return args, err
			}
			if len(raw) > 0 {
				args[proc.PID] = strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
			}
		}
		return args, nil
	}
	pids := make([]string, 0, len(descendants))
	for _, proc := range descendants {
		pids = append(pids, strconv.Itoa(proc.PID))
	}
	out, err := exec.CommandContext(ctx, "ps", "-ww", "-p", strings.Join(pids, ","), "-o", "pid=,command=").Output()
	if err != nil {
		return args, err
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if pid, err := strconv.Atoi(fields[0]); err == nil {
				args[pid] = fields[1:]
			}
		}
	}
	return args, nil
}

func (s *Server) paneHasWorkDescendant(info PaneProcessInfo, kind string, descendants []procTreeEntry, args map[int][]string) bool {
	return s.paneHasWorkDescendantWithMode(info, kind, descendants, args, false)
}

func (s *Server) paneHasWorkDescendantWithMode(info PaneProcessInfo, kind string, descendants []procTreeEntry, args map[int][]string, liveFS bool) bool {
	parents := make(map[int]int, len(descendants))
	hasChild := make(map[int]bool, len(descendants))
	for _, proc := range descendants {
		parents[proc.PID] = proc.PPID
		hasChild[proc.PPID] = true
	}
	launchers := map[int]bool{}
	verifiedSelf := map[int]bool{}
	addLauncher := func(pid int) {
		for parents[pid] != 0 && !launchers[pid] {
			launchers[pid] = true
			pid = parents[pid]
		}
	}
	addVerifiedLauncher := func(pid int) {
		if parents[pid] != 0 {
			verifiedSelf[pid] = true
		}
		addLauncher(pid)
	}
	addLauncher(info.ForegroundGroupID)

	// A TUI profile can use its own name or the native CLI named by detect_as.
	detectKind := s.resolveTranscriptKind(kind)
	agentNames := agentTitleTokens(kind)
	if detectKind != kind {
		agentNames = append(agentNames, agentTitleTokens(detectKind)...)
	}
	isAgent := func(proc PaneProcess) bool {
		proc.Argv = processArgv(proc)
		return matchesNativeAgentProcess(detectKind, proc) ||
			slices.Contains(agentNames, paneCommandName(proc.Name)) ||
			(len(proc.Argv) > 0 && slices.Contains(agentNames, paneCommandName(proc.Argv[0])))
	}
	agents := map[int]bool{}
	bridgeProviders := map[int]string{}
	for _, proc := range info.ForegroundProcesses {
		if provider, ok := collieBridgeProvider(processArgv(proc)); ok {
			bridgeProviders[proc.PID] = provider
			addVerifiedLauncher(proc.PID)
		}
		if isAgent(proc) {
			agents[proc.PID] = true
			addVerifiedLauncher(proc.PID)
		}
	}
	for _, proc := range descendants {
		if provider, ok := collieBridgeProvider(args[proc.PID]); ok {
			bridgeProviders[proc.PID] = provider
			addVerifiedLauncher(proc.PID)
		}
	}

	// listDescendantProcs visits parents before their children. The launcher
	// chain and idle shells can contain jobs, so keep examining their children.
	acpWrappers := map[int]string{}
	acpServers := map[int]string{}
	classifyBridgeChild := func(pid, ppid int, argv []string) bool {
		if provider, ok := bridgeProviders[ppid]; ok {
			// Direct child hosted by `collie _bridge <provider>`. Keep shell
			// wrappers and unconfirmed launchers in acpWrappers so only
			// confirmed ACP/RPC server processes enter acpServers; confirmed
			// servers never re-enter acpWrappers, preventing ordinary child
			// tools carrying "acp" as data from being promoted to launchers.
			launchers[pid] = true
			verifiedSelf[pid] = true
			norm := normalizePaneArgv(argv)
			if len(norm) > 0 && !shellNamesSet[paneCommandName(norm[0])] && paneACPServerChild(argv, provider, args[ppid]) {
				acpServers[pid] = provider
			} else {
				acpWrappers[pid] = provider
			}
			return true
		}
		if provider, ok := acpWrappers[ppid]; ok && paneACPServerChild(argv, provider, args[ppid]) {
			launchers[pid] = true
			verifiedSelf[pid] = true
			acpServers[pid] = provider
			return true
		}
		return false
	}
	codexHelpers := map[int]bool{}
	allowedShells := map[int]bool{}
	ignored := map[int]bool{}
	for _, proc := range descendants {
		argv := args[proc.PID]
		if launchers[proc.PID] {
			if classifyBridgeChild(proc.PID, proc.PPID, argv) {
				continue
			}
			if !verifiedSelf[proc.PID] && paneVersionedMCPName(argv) {
				// ForegroundGroupID or descendant ancestry alone must not
				// exempt a versioned MCP candidate from agent-chain and
				// persistent-argv checks, nor let it act as a launcher for
				// its children.
				delete(launchers, proc.PID)
			} else {
				continue
			}
		}
		if len(argv) == 0 {
			continue
		}
		if classifyBridgeChild(proc.PID, proc.PPID, argv) {
			continue
		}
		if launchers[proc.PPID] && !paneVersionedMCPName(argv) && paneAgentServiceHost(argv) {
			// Persistent auxiliary host (e.g. file_utils_host / --type=service)
			// stays alive across idle turns, while any tool child beneath it is
			// still inspected as real work. Versioned MCP candidates bypass
			// this generic flag check so one-shot commands carrying
			// --type=service still go through the strict MCP classifier below.
			launchers[proc.PID] = true
			continue
		}
		if isAgyRelayCmd(argv) {
			if detectKind == "agy" && isAgyRelayArg(argv) && paneAgyRelayUnderAgent(proc.PID, proc.PPID, info.ShellPID, parents, launchers, agents, args) {
				// The agy TUI spawns its built-in bare `agy-relay` protocol sidecar
				// directly beneath itself. Exempt only the relay process itself on
				// that agent-owned chain (stopping at any user shell) and never mark
				// its subtree ignored so child jobs remain visible.
				continue
			}
			// Rejected agy-relay form (extra flags, non-agy kind, user shell,
			// or unrecognized/ignored parent): never fall through to generic
			// helper or ignored-parent exemption.
			return true
		}
		if paneAgentMemorySidecarArgvWithMode(argv, liveFS) {
			if proc.PPID == info.ShellPID || launchers[proc.PPID] || codexHelpers[proc.PPID] || allowedShells[proc.PPID] || ignored[proc.PPID] {
				// Agent-owned persistent MCP bundle (agentmemory/dist/standalone.*).
				// Skip ONLY the sidecar process itself — never add it to ignored
				// even when its parent is ignored — so real background jobs spawned
				// beneath it always remain detected as active work.
				continue
			}
			return true
		}
		if paneVersionedMCPName(argv) {
			// A version-suffixed MCP-named executable is only exempted in its
			// persistent server form and only beneath a recognized agent chain.
			// Every other form (a one-shot CLI subcommand, --version/--help, a
			// non-agent parent, ...) fails closed here so the generic helper
			// heuristics below cannot ignore it merely because a trailing flag
			// such as --stdio is present.
			if paneVersionedMCPServerArgv(argv) &&
				paneVersionedMCPServerUnderAgent(proc.PPID, info.ShellPID, detectKind, parents, agents, acpServers, args) {
				// Skip only the server process; do not mark it ignored so jobs
				// beneath it stay visible.
				continue
			}
			return true
		}
		if ignored[proc.PPID] || panePersistentHelperWithMode(argv, liveFS) {
			ignored[proc.PID] = true
			continue
		}
		// The foreground group leader can be a shell or an npm wrapper.
		if detectKind == "codex" &&
			((launchers[proc.PPID] && (agents[proc.PPID] || isAgent(PaneProcess{Argv: args[proc.PPID]}))) || codexHelpers[proc.PPID]) &&
			paneCodexHelper(argv) {
			codexHelpers[proc.PID] = true
			continue
		}
		if shellNamesSet[paneCommandName(argv[0])] && (hasChild[proc.PID] || !paneShellRunsCommand(argv[1:])) {
			allowedShells[proc.PID] = true
			continue
		}
		return true
	}
	return false
}

// collieBridgeProvider reports whether argv invokes `collie _bridge <provider>`
// and returns the normalized provider name.
func collieBridgeProvider(argv []string) (string, bool) {
	norm := normalizePaneArgv(argv)
	if len(norm) < 3 {
		return "", false
	}
	cmd := strings.TrimSuffix(paneCommandName(norm[0]), ".exe")
	if cmd != "collie" || norm[1] != "_bridge" {
		return "", false
	}
	provider := strings.ToLower(strings.TrimSpace(norm[2]))
	if provider == "" || strings.HasPrefix(provider, "-") {
		return "", false
	}
	return provider, true
}

func isACPBooleanFlag(arg string) bool {
	switch strings.ToLower(arg) {
	case "--force", "--approve-mcps", "--allow-home",
		"-y", "--yes", "--approve", "--yolo", "--trust", "--no-color",
		"--quiet", "-q", "--verbose", "-v", "--debug":
		return true
	}
	return false
}

func isACPValueFlag(arg string) bool {
	if arg == "-C" {
		return true
	}
	switch strings.ToLower(arg) {
	case "--model", "--approval-mode", "--permission-mode",
		"--thinking", "--effort", "--provider", "--session":
		return true
	}
	return false
}

// paneACPServerChild reports whether argv launched beneath a bridge's direct
// wrapper process is itself the wrapped ACP/RPC server binary (e.g. a shell or
// node wrapper exec/spawning `cursor-agent ... acp`, `doubao acp serve`,
// `omp ... acp`, `pi --mode rpc`, or a custom `--acp` plugin server).
// For JS runtimes it locates the script by index before splitting on "--" so
// both `node -- script.js acp` and repeated `--require` values resolve cleanly.
// Application arguments are parsed strictly left-to-right against the known
// bridge boolean/value flags and stop at "--"; unknown flags or non-ACP
// positional subcommands (such as "cli" or "search") fail closed immediately
// even when followed or preceded by "--acp" or "--mode rpc".
func paneACPServerChild(argv []string, provider string, parentArgv []string) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	cmd := paneCommandName(norm[0])
	if isNonServerUtility(cmd) {
		return false
	}
	appRaw := norm[1:]
	if isJSRuntimeCmd(cmd) {
		scriptIdx := nodeScriptArgIndex(appRaw)
		if scriptIdx < 0 {
			return false
		}
		appRaw = appRaw[scriptIdx+1:]
	}
	appArgs := argsBeforeDoubleDash(appRaw)
	if paneVersionedMCPName(norm) && slices.ContainsFunc(appArgs, isVersionedMCPTerminatingArg) {
		return false
	}
	var sawACPSubcommand, sawServeSubcommand, sawACPFlag, sawRPCMode, sawNonRPCMode bool
	for i := 0; i < len(appArgs); i++ {
		arg := appArgs[i]
		lower := strings.ToLower(arg)
		switch {
		case lower == "--acp":
			sawACPFlag = true
		case lower == "--mode":
			if i+1 >= len(appArgs) || appArgs[i+1] == "" || strings.HasPrefix(appArgs[i+1], "-") {
				return false
			}
			if strings.EqualFold(appArgs[i+1], "rpc") {
				sawRPCMode = true
			} else {
				sawNonRPCMode = true
			}
			i++
		case strings.HasPrefix(lower, "--mode="):
			val := arg[len("--mode="):]
			if val == "" {
				return false
			}
			if strings.EqualFold(val, "rpc") {
				sawRPCMode = true
			} else {
				sawNonRPCMode = true
			}
		case isACPBooleanFlag(arg):
			continue
		case isACPValueFlag(arg):
			if i+1 >= len(appArgs) || appArgs[i+1] == "" || strings.HasPrefix(appArgs[i+1], "-") {
				return false
			}
			i++
		case strings.HasPrefix(arg, "--") && strings.Contains(arg, "="):
			flagName, val, _ := strings.Cut(arg, "=")
			if !isACPValueFlag(flagName) || val == "" {
				return false
			}
		case strings.HasPrefix(arg, "-"):
			return false
		case lower == "acp" && !sawACPSubcommand:
			sawACPSubcommand = true
		case lower == "serve" && sawACPSubcommand && !sawServeSubcommand:
			sawServeSubcommand = true
		default:
			return false
		}
	}
	if sawACPSubcommand || sawACPFlag || sawRPCMode {
		return true
	}
	if sawNonRPCMode {
		return false
	}
	if provider != "" {
		parentNorm := normalizePaneArgv(parentArgv)
		parentCmd := ""
		if len(parentNorm) > 0 {
			parentCmd = paneCommandName(parentNorm[0])
		}
		if shellNamesSet[parentCmd] || isScriptRuntime(parentCmd) {
			want := normalizedToolToken(provider)
			got := normalizedToolToken(norm[0])
			if got == want || got == want+"-agent" || got == want+"-cli" {
				return true
			}
		}
	}
	return false
}

// Codex keeps its stdio Code Mode Host and app-server daemon alive between
// turns. Their children can still run jobs, so skip only the helper processes.
func paneCodexHelper(argv []string) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	if paneCommandName(norm[0]) == "codex-code-mode-host" {
		var endpoint string
		switch {
		case len(norm) == 1:
			return true
		case len(norm) == 2 && strings.HasPrefix(norm[1], "--listen="):
			endpoint = strings.TrimPrefix(norm[1], "--listen=")
		case len(norm) == 3 && norm[1] == "--listen":
			endpoint = norm[2]
		default:
			return false
		}
		return endpoint == "grpc+stdio://" || endpoint == "stdio://" || endpoint == "stdio"
	}
	if len(norm) >= 2 && matchesNativeAgentProcess("codex", PaneProcess{Argv: norm}) {
		subIdx := 1
		if first := paneCommandName(norm[0]); first == "node" || first == "nodejs" || first == "bun" || isVersionedCommand(first, "node") {
			script := nodeScriptArg(norm[1:])
			for i := 1; i < len(norm); i++ {
				if norm[i] == script {
					subIdx = i + 1
					break
				}
			}
		}
		if subIdx < len(norm) && strings.EqualFold(norm[subIdx], "app-server") {
			return true
		}
	}
	return false
}

func paneCommandName(arg string) string {
	return strings.ToLower(strings.TrimLeft(filepath.Base(arg), "-"))
}

func isVersionedCommand(cmd, prefix string) bool {
	if !strings.HasPrefix(cmd, prefix) || len(cmd) <= len(prefix) {
		return false
	}
	for _, r := range cmd[len(prefix):] {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func unwrapEnvArgv(argv []string) []string {
	for len(argv) > 0 && paneCommandName(argv[0]) == "env" {
		args := argv[1:]
		var next []string
		didSplit := false
		for i := 0; i < len(args); i++ {
			arg := args[i]
			switch {
			case arg == "--":
				next = args[i+1:]
			case arg == "-u" || arg == "--unset" || arg == "-C" || arg == "--chdir":
				i++
				continue
			case (arg == "-S" || arg == "--split-string") && !didSplit:
				if i+1 >= len(args) {
					return nil
				}
				didSplit = true
				args = append(strings.Fields(args[i+1]), args[i+2:]...)
				i = -1
				continue
			case strings.HasPrefix(arg, "-") || strings.Contains(arg, "="):
				continue
			default:
				next = args[i:]
			}
			break
		}
		argv = next
	}
	return argv
}

func normalizePaneArgv(argv []string) []string {
	if len(argv) == 1 {
		// Package runners and CLIs can replace argv[0] with a single title string
		// such as "npm exec @modelcontextprotocol/server-filesystem".
		argv = strings.Fields(argv[0])
	}
	return unwrapEnvArgv(argv)
}

func paneShellRunsCommand(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--rcfile", "--init-file", "-o", "+o", "-O", "+O":
			i++
			continue
		case "--":
			return i+1 < len(args)
		case "--command":
			return true
		}
		if !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+") ||
			(strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "c")) {
			return true
		}
	}
	return false
}

func isNonServerUtility(cmd string) bool {
	switch cmd {
	case "cat", "grep", "egrep", "fgrep", "rg", "find", "ls", "rm", "cp", "mv", "echo", "git":
		return true
	}
	return shellNamesSet[cmd]
}

func isScriptRuntime(cmd string) bool {
	switch cmd {
	case "node", "nodejs", "bun", "bunx", "deno", "python", "python3",
		"uv", "uvx", "pipx", "npm", "npx", "pnpm", "pnpx", "yarn",
		"tsx", "ts-node", "docker", "podman":
		return true
	}
	return isVersionedCommand(cmd, "python") || isVersionedCommand(cmd, "node")
}

func normalizedToolToken(arg string) string {
	name := strings.ReplaceAll(paneCommandName(arg), "_", "-")
	name, _, _ = strings.Cut(name, "@")
	switch ext := filepath.Ext(name); ext {
	case ".js", ".mjs", ".cjs", ".py", ".ts", ".exe":
		name = strings.TrimSuffix(name, ext)
	}
	return name
}

func packageNameFromPath(cleanSlashPath string) string {
	for _, root := range []string{"/node_modules/", "/site-packages/"} {
		if idx := strings.LastIndex(cleanSlashPath, root); idx >= 0 {
			parts := strings.Split(cleanSlashPath[idx+len(root):], "/")
			if len(parts) >= 2 && strings.HasPrefix(parts[0], "@") {
				return parts[1]
			}
			if len(parts) >= 1 {
				return parts[0]
			}
		}
	}
	return ""
}

func isMCPName(name string) bool {
	return name == "mcp" || strings.HasPrefix(name, "mcp-") ||
		strings.HasSuffix(name, "-mcp-server") || strings.HasSuffix(name, "-mcp") ||
		strings.HasSuffix(name, "-mcp-helper")
}

// versionedMCPBaseName strips a trailing semantic-version core (optionally
// prefixed with "v") from an executable name and returns the MCP-shaped base,
// for example "codebase-memory-mcp-0.13.0" -> "codebase-memory-mcp" or
// "foo-mcp-v1.2.3" -> "foo-mcp". The base must still satisfy isMCPName, so
// ordinary versioned tools such as "python-3.12.0" or "go-1.26.0" never
// qualify. The version core must contain a dot (major.minor[...] ) so a
// plain numeric suffix such as "mcp-2" is not treated as a version.
func versionedMCPBaseName(name string) (string, bool) {
	idx := strings.LastIndex(name, "-")
	if idx <= 0 || idx == len(name)-1 {
		return "", false
	}
	base := name[:idx]
	version := name[idx+1:]
	if strings.HasPrefix(version, "v") {
		version = version[1:]
	}
	if !isNumericVersionCore(version) || !isMCPName(base) {
		return "", false
	}
	return base, true
}

// isNumericVersionCore reports whether s is a dotted numeric version core with
// at least major.minor components ("0.13", "1.2.3", "1.2.3.4").
func isNumericVersionCore(s string) bool {
	if s == "" {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

// paneVersionedMCPName reports whether argv[0] is an MCP-named executable
// whose filename carries a trailing semantic version (e.g.
// codebase-memory-mcp-0.13.0).
func paneVersionedMCPName(argv []string) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	_, ok := versionedMCPBaseName(normalizedToolToken(norm[0]))
	return ok
}

// paneVersionedMCPServerArgv reports whether argv launches a version-suffixed
// MCP server executable in an unambiguous persistent server form:
//   - bare executable (no arguments), or
//   - an optional dedicated server verb ("serve", "mcp", or "mcp serve")
//     followed only by recognized lowercase stdio/MCP protocol flags
//     ("--mcp", "--mcp-server", "--stdio", "--transport=stdio", or
//     "--transport stdio").
//
// Terminating flags/verbs (-h/--help/-V/-v/--version/-?/--usage/help/version)
// anywhere before "--", any "--" separator, any unknown positional argument or
// subcommand (such as cli, status, stop, check), and any unknown flag fail
// closed so one-shot invocations stay classified as active work. Both
// "--transport=stdio" and "--transport stdio" require lowercase "stdio",
// matching panePersistentHelperWithMode.
//
// This name-only heuristic is intentionally NOT wired into the generic
// panePersistentHelper subtree ignore: paneHasWorkDescendantWithMode applies
// the agent-parent gate and exempts only the server process itself.
func paneVersionedMCPServerArgv(argv []string) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	if _, ok := versionedMCPBaseName(normalizedToolToken(norm[0])); !ok {
		return false
	}
	if len(norm) == 1 {
		return true
	}
	args := norm[1:]
	beforeDash := argsBeforeDoubleDash(args)
	for _, arg := range beforeDash {
		if isVersionedMCPTerminatingArg(arg) {
			return false
		}
	}
	if len(beforeDash) == 0 || len(beforeDash) != len(args) {
		return false
	}

	idx := 0
	switch strings.ToLower(args[0]) {
	case "serve":
		idx = 1
	case "mcp":
		idx = 1
		if idx < len(args) && strings.ToLower(args[idx]) == "serve" {
			idx = 2
		}
	}
	for idx < len(args) {
		switch args[idx] {
		case "--mcp", "--mcp-server", "--stdio", "--transport=stdio":
			idx++
		case "--transport":
			if idx+1 >= len(args) || args[idx+1] != "stdio" {
				return false
			}
			idx += 2
		default:
			return false
		}
	}
	return true
}

func isVersionedMCPTerminatingArg(arg string) bool {
	lower := strings.ToLower(arg)
	switch lower {
	case "-h", "--help", "-v", "--version", "-?", "--usage", "help", "version":
		return true
	}
	return strings.HasPrefix(lower, "--help=") ||
		strings.HasPrefix(lower, "--version=") ||
		strings.HasPrefix(lower, "--usage=")
}

// paneVersionedMCPServerUnderAgent reports whether a version-suffixed MCP
// server process sits on a recognized agent or confirmed ACP/RPC server chain.
// The walk starts at the direct parent and stops at the pane shell; any user
// shell, unconfirmed versioned MCP ancestor, or unverified intermediate
// process breaks the chain so wrappers remain active work even when promoted
// into launchers by ForegroundGroupID or descendant ancestry. Confirmed ACP/RPC
// servers remain valid anchors even when their binary name is versioned-MCP
// shaped, and only independently recognized persistent service hosts (excluding
// versioned MCP names) may forward parent-chain trust.
func paneVersionedMCPServerUnderAgent(ppid, shellPID int, detectKind string, parents map[int]int, agents map[int]bool, acpServers map[int]string, args map[int][]string) bool {
	pid := ppid
	seen := map[int]bool{}
	for depth := 0; pid > 0 && pid != shellPID && depth < 12; depth++ {
		if seen[pid] {
			break
		}
		seen[pid] = true
		pnorm := normalizePaneArgv(args[pid])
		if len(pnorm) == 0 {
			return false
		}
		if shellNamesSet[paneCommandName(pnorm[0])] {
			return false
		}
		if agents[pid] || acpServers[pid] != "" || matchesNativeAgentProcess(detectKind, PaneProcess{Argv: pnorm}) {
			return true
		}
		if paneVersionedMCPName(pnorm) || !paneAgentServiceHost(pnorm) {
			return false
		}
		next, ok := parents[pid]
		if !ok {
			break
		}
		pid = next
	}
	return false
}

func matchesServerSubcommand(args []string, verb string, follow ...string) bool {
	if len(args) == 0 || strings.ToLower(args[0]) != verb {
		return false
	}
	return len(args) == 1 || strings.HasPrefix(args[1], "-") || slices.Contains(follow, strings.ToLower(args[1]))
}

func paneMCPServer(argv []string) bool {
	return paneMCPServerArgv(normalizePaneArgv(argv))
}

func paneMCPServerArgv(argv []string) bool {
	return paneMCPServerArgvWithMode(argv, false)
}

func argsBeforeDoubleDash(args []string) []string {
	if idx := slices.Index(args, "--"); idx >= 0 {
		return args[:idx]
	}
	return args
}

func paneMCPServerArgvWithMode(argv []string, liveFS bool) bool {
	if len(argv) == 0 {
		return false
	}
	cmd := paneCommandName(argv[0])
	if cmd == "codex-code-mode-host" || cmd == "agy-relay" {
		return false
	}
	server := func(arg string) bool {
		// Plugin entry points can launch a persistent server of their own.
		clean := filepath.Clean(arg)
		dir, file := filepath.Split(clean)
		if filepath.Base(dir) == "mcp" {
			stem, ext, _ := strings.Cut(file, ".")
			if (stem == "server" || stem == "launch") && ext != "" {
				return true
			}
		}
		slash := filepath.ToSlash(clean)
		if strings.HasPrefix(arg, "@modelcontextprotocol/") || strings.Contains(slash, "/@modelcontextprotocol/") {
			return true
		}
		if pkg := packageNameFromPath(slash); pkg != "" && isMCPName(normalizedToolToken(pkg)) {
			return true
		}
		return isMCPName(normalizedToolToken(arg))
	}
	if isJSRuntimeCmd(cmd) {
		// Non-script JS execution modes (stdin `-`, `-e`/`--eval`, `-p`/`--print`,
		// `-c`/`--check`, `--test`, `--run`, `--build-snapshot`, REPL, unrecognized
		// flags, etc.) never qualify as a persistent MCP server regardless of any
		// trailing data arguments.
		script := nodeScriptArg(argv[1:])
		if script == "" {
			return false
		}
		lexClean := filepath.Clean(script)
		// The agentmemory standalone bundle is the only helper exempted on a
		// parent-sensitive basis: it requires an absolute entrypoint plus
		// lexical/resolved path agreement. A lexically bundle-shaped argument,
		// including a relative one, must never fall through to generic name or
		// protocol-flag matching, which would ignore the bundle's subtree.
		if isAgentMemoryStandalonePath(lexClean) {
			return isAgentMemoryStandaloneArgWithMode(script, liveFS)
		}
		if cmd == "bun" && (script == "x" || script == "run") {
			// `bun x @modelcontextprotocol/server-*` and package-name runs do not
			// resolve a local entrypoint; the MCP-shaped package token is enough.
			return slices.ContainsFunc(argv[1:], server)
		}
		resolved, ok := resolveJSEntrypointPath(script, liveFS)
		if !ok {
			return false
		}
		// Accept either the lexical shim name (npm/Homebrew/nvm/fnm bin shims
		// keep the launcher path in /proc/<pid>/cmdline while EvalSymlinks
		// resolves to a generic cli.js/index.js target) or the resolved package
		// entrypoint. In live mode an absolute path has already been verified
		// to be a regular file with consistent ".." resolution.
		if server(lexClean) || server(resolved) {
			return true
		}
		// Fall through to the explicit flag/subcommand checks below. Protocol
		// flags such as --mcp identify common Node/Bun MCP servers even for
		// generic entrypoint names (node /path/cli.js --mcp). Relative
		// entrypoints are not FS-verified in live mode because /proc/<pid>/cwd
		// may reflect a post-launch chdir, so lexical naming and explicit
		// protocol flags remain the available evidence.
	} else {
		if paneAgentMemorySidecarArgvWithMode(argv, liveFS) {
			return true
		}
		if server(argv[0]) || (isScriptRuntime(cmd) && slices.ContainsFunc(argv[1:], server)) {
			return true
		}
	}
	if isNonServerUtility(cmd) || len(argv) < 2 {
		return false
	}
	flagArgs := argsBeforeDoubleDash(argv[1:])
	if len(flagArgs) == 0 {
		return false
	}
	switch strings.ToLower(flagArgs[0]) {
	case "mcp-server", "mcp_server", "serve-mcp", "start-mcp-server", "run-mcp-server":
		return true
	}
	if matchesServerSubcommand(flagArgs, "mcp", "serve", "start", "run", "stdio", "server", "gateway") {
		return true
	}
	return slices.Contains(flagArgs, "--mcp") || slices.Contains(flagArgs, "--mcp-server")
}

func isLSPName(arg string) bool {
	name := normalizedToolToken(arg)
	switch name {
	case "gopls", "rust-analyzer", "clangd", "jdtls", "zls", "vtsls", "solargraph",
		"intelephense", "pylsp", "omnisharp", "marksman", "tinymist", "csharp-ls",
		"terraform-ls", "haskell-language-server-wrapper":
		return true
	}
	return strings.HasSuffix(name, "-language-server") || strings.HasSuffix(name, "-languageserver") ||
		strings.HasSuffix(name, "-langserver") || strings.HasSuffix(name, "-lsp") || strings.HasPrefix(name, "lsp-")
}

func isFileUtilsHostArg(arg string) bool {
	return normalizedToolToken(arg) == "file-utils-host"
}

func isJSRuntimeCmd(cmd string) bool {
	return cmd == "node" || cmd == "nodejs" || cmd == "bun" || isVersionedCommand(cmd, "node")
}

// isAgentMemoryStandalonePath reports whether arg ends with the exact three
// path segments "agentmemory/dist/standalone.{mjs,js,cjs}". It preserves exact
// path bytes (no whitespace trimming) so trailing-space filenames never alias.
func isAgentMemoryStandalonePath(arg string) bool {
	if arg == "" || strings.HasSuffix(filepath.ToSlash(arg), "/") {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(arg))
	if clean == "" || clean == "." || clean == "/" {
		return false
	}
	parts := strings.Split(strings.TrimSuffix(clean, "/"), "/")
	if len(parts) < 3 {
		return false
	}
	n := len(parts)
	base := strings.ToLower(parts[n-1])
	if base != "standalone.mjs" && base != "standalone.js" && base != "standalone.cjs" {
		return false
	}
	return strings.EqualFold(parts[n-3], "agentmemory") && strings.EqualFold(parts[n-2], "dist")
}

func pathHasParentTraversal(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// resolveExistingRegularFile resolves absPath via EvalSymlinks and verifies
// that the resolved target currently exists and is a regular file (rejecting
// directories such as folder/index.js packages, deleted/dangling symlinks,
// symlink loops, and non-regular files).
func resolveExistingRegularFile(absPath string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", false
	}
	fi, err := os.Stat(resolved)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	return resolved, true
}

// resolveAbsolutePathNoDangling resolves an absolute path and verifies it is
// an existing regular file. In live process inspection ordinary symlinks
// (macOS /tmp -> /private/tmp, Homebrew/nvm/fnm shims, a symlinked home
// directory) are normal and resolve through EvalSymlinks rather than rejecting
// the path; the resolved target must still be an existing regular file, and
// callers additionally compare raw vs cleaned ".." resolution and exact
// agentmemory path segments. Offline classifier tests may use nonexistent
// synthetic paths, so their deepest existing ancestor is resolved to prevent
// parent-symlink spoofing.
func resolveAbsolutePathNoDangling(absPath string, liveFS bool) (string, bool) {
	if liveFS {
		return resolveExistingRegularFile(absPath)
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err == nil {
		fi, serr := os.Stat(resolved)
		if serr != nil || !fi.Mode().IsRegular() {
			return "", false
		}
		return resolved, true
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	if _, lerr := os.Lstat(absPath); lerr == nil {
		// Dangling symlink at target itself.
		return "", false
	}
	if pathHasParentTraversal(absPath) {
		return "", false
	}
	cur := absPath
	var tail []string
	for {
		_, lerr := os.Lstat(cur)
		if lerr == nil {
			break
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return "", false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	resolvedPrefix, perr := filepath.EvalSymlinks(cur)
	if perr != nil {
		return "", false
	}
	slices.Reverse(tail)
	return filepath.Join(append([]string{resolvedPrefix}, tail...)...), true
}

// resolveJSEntrypointPath resolves a JS runtime entrypoint while preserving
// exact script argument bytes (never trimming whitespace). When liveFS is true
// (live process probe), absolute paths must resolve to a verified existing
// regular file with lexical/OS agreement on any ".." segments. Relative paths
// are returned lexically without FS verification: /proc/<pid>/cwd reflects the
// current cwd rather than launch-time cwd (a job can call process.chdir), so
// generic helper callers rely on lexical names and explicit protocol flags,
// while the parent-sensitive agentmemory standalone classifier rejects relative
// paths itself via isAgentMemoryStandaloneArgWithMode.
func resolveJSEntrypointPath(script string, liveFS bool) (string, bool) {
	if script == "" || strings.HasSuffix(filepath.ToSlash(script), "/") {
		return "", false
	}
	if filepath.IsAbs(script) {
		if pathHasParentTraversal(script) {
			evalRaw, okRaw := resolveAbsolutePathNoDangling(script, liveFS)
			evalClean, okClean := resolveAbsolutePathNoDangling(filepath.Clean(script), liveFS)
			if !okRaw || !okClean || evalRaw != evalClean {
				return "", false
			}
			return evalClean, true
		}
		return resolveAbsolutePathNoDangling(script, liveFS)
	}
	// Relative entrypoints are returned lexically without FS verification:
	// the live cwd may differ from launch cwd after process.chdir, and the
	// generic helper classifiers match the lexical name/protocol flags. The
	// standalone bundle classifier rejects relative paths before calling this.
	return filepath.Clean(script), true
}

// isAgentMemoryStandaloneArg reports whether arg is the agentmemory standalone
// MCP bundle ("<prefix>/agentmemory/dist/standalone.{mjs,js,cjs}").
func isAgentMemoryStandaloneArg(arg string) bool {
	return isAgentMemoryStandaloneArgWithMode(arg, false)
}

func isAgentMemoryStandaloneArgWithMode(arg string, liveFS bool) bool {
	if !filepath.IsAbs(arg) {
		return false
	}
	resolved, ok := resolveJSEntrypointPath(arg, liveFS)
	if !ok || !filepath.IsAbs(resolved) {
		return false
	}
	if liveFS && !isAgentMemoryStandalonePath(filepath.Clean(arg)) {
		// Post-launch EvalSymlinks alone cannot prove what a non-bundle alias
		// pointed to when the process loaded its script.
		return false
	}
	return isAgentMemoryStandalonePath(resolved)
}

// isAgyRelayCmd reports whether argv invokes the agy-relay binary (with or
// without arguments).
func isAgyRelayCmd(argv []string) bool {
	norm := normalizePaneArgv(argv)
	return len(norm) > 0 && paneCommandName(norm[0]) == "agy-relay"
}

// isAgyRelayArg reports the bare native agy sidecar relay binary (argv0 is
// "agy-relay" or a path ending in it, with no extra command flags/arguments).
// It is a persistent protocol helper spawned by the agy TUI across idle turns.
func isAgyRelayArg(argv []string) bool {
	norm := normalizePaneArgv(argv)
	return len(norm) == 1 && paneCommandName(norm[0]) == "agy-relay"
}

// paneAgyRelayUnderAgent reports whether the agy-relay process at relayPID is
// directly owned by a recognized agy/Antigravity agent on its launcher chain.
// Walking stops immediately at the pane shell, any user shell (e.g. bash -c),
// missing argv, or any non-launcher process so user-launched relay commands
// remain classified as active work. `agents` contains foreground processes
// recognized through the worker kind's agent titles (including custom
// detect_as: agy plugin names), aligning this check with the codex path.
func paneAgyRelayUnderAgent(relayPID, ppid, shellPID int, parents map[int]int, launchers, agents map[int]bool, args map[int][]string) bool {
	pid := ppid
	seen := map[int]bool{relayPID: true}
	for depth := 0; pid > 0 && pid != shellPID && depth < 12; depth++ {
		if seen[pid] {
			break
		}
		seen[pid] = true
		pnorm := normalizePaneArgv(args[pid])
		if len(pnorm) == 0 {
			return false
		}
		if shellNamesSet[paneCommandName(pnorm[0])] {
			return false
		}
		if matchesNativeAgentProcess("agy", PaneProcess{Argv: pnorm}) || agents[pid] {
			return true
		}
		if !launchers[pid] {
			return false
		}
		next, ok := parents[pid]
		if !ok {
			break
		}
		pid = next
	}
	return false
}

// paneAgentMemorySidecarArgv reports an agentmemory standalone stdio MCP bundle
// ("<prefix>/agentmemory/dist/standalone.{mjs,js,cjs}"), either as argv0 or as
// the resolved JS entry point of a Node/Bun runtime (skipping leading runtime
// flags via nodeScriptArg, and never matching data arguments to other scripts
// or syntax checks such as `node --check`).
func paneAgentMemorySidecarArgv(argv []string) bool {
	return paneAgentMemorySidecarArgvWithMode(argv, false)
}

func paneAgentMemorySidecarArgvWithMode(argv []string, liveFS bool) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	if isAgentMemoryStandaloneArgWithMode(norm[0], liveFS) {
		return true
	}
	if isJSRuntimeCmd(paneCommandName(norm[0])) {
		if script := nodeScriptArg(norm[1:]); script != "" {
			return isAgentMemoryStandaloneArgWithMode(script, liveFS)
		}
	}
	return false
}

func isPythonRuntimeCmd(cmd string) bool {
	return cmd == "python" || isVersionedCommand(cmd, "python")
}

// pythonScriptArg returns the executed script path or -m module name in args
// (the arguments after the python binary), or "" for inline/stdin/unrecognized
// option forms. Returning only the actual entrypoint prevents data arguments
// such as --input file_utils_host.js or flags after "--" from aliasing the
// executed program.
func pythonScriptArg(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "" || arg == "-" {
			return ""
		}
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if arg == "--check-hash-based-pycs" {
			if i+1 >= len(args) {
				return ""
			}
			i++
			continue
		}
		if strings.HasPrefix(arg, "--check-hash-based-pycs=") {
			continue
		}
		if strings.HasPrefix(arg, "--") {
			return ""
		}
		if strings.HasPrefix(arg, "-") {
			flags := arg[1:]
			for j := 0; j < len(flags); j++ {
				switch flags[j] {
				case 'b', 'B', 'd', 'E', 'i', 'I', 'O', 'P', 'q', 's', 'S', 'u', 'v':
					continue
				case 'm':
					if j+1 < len(flags) {
						return flags[j+1:]
					}
					if i+1 < len(args) {
						return args[i+1]
					}
					return ""
				case 'W', 'X':
					if j+1 < len(flags) {
						j = len(flags)
						break
					}
					if i+1 >= len(args) {
						return ""
					}
					i++
					j = len(flags)
				default:
					// Fail closed on -c, -h, -V, and unrecognized options.
					return ""
				}
			}
			continue
		}
		return arg
	}
	return ""
}

// bunRunLocalScriptArg returns the explicit local JS/TS script file targeted
// by `bun run`, or "" for flags, bare task/package names, or missing targets.
func bunRunLocalScriptArg(afterRun []string) string {
	for i := 0; i < len(afterRun); i++ {
		arg := afterRun[i]
		if arg == "--" {
			if i+1 < len(afterRun) && isExplicitLocalScriptPath(afterRun[i+1]) {
				return afterRun[i+1]
			}
			return ""
		}
		if strings.HasPrefix(arg, "-") {
			// Fail closed on flags after `bun run` so value flags such as
			// --input file_utils_host.js never alias the executed script.
			return ""
		}
		if isExplicitLocalScriptPath(arg) {
			return arg
		}
		return ""
	}
	return ""
}

// isExplicitLocalScriptPath reports whether arg names an explicit local JS/TS
// script file path (absolute or containing a path separator) recognized by
// isFileUtilsHostArg. Requiring a path separator prevents bare package.json
// task names such as "file_utils_host.js" from aliasing a local file under
// `bun run`.
func isExplicitLocalScriptPath(arg string) bool {
	if arg == "" || strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "@") || strings.HasSuffix(filepath.ToSlash(arg), "/") {
		return false
	}
	if !filepath.IsAbs(arg) && !strings.Contains(filepath.ToSlash(arg), "/") {
		return false
	}
	switch strings.ToLower(filepath.Ext(arg)) {
	case ".js", ".mjs", ".cjs", ".ts":
		return true
	}
	return false
}

// paneAgentServiceHost reports whether argv starts a persistent agent auxiliary
// host process (such as file_utils_host or an internal --type=service helper)
// that stays alive across idle turns. Callers add matched processes to the
// launcher chain rather than ignoring their subtree so real user commands
// spawned underneath are still detected as active work.
//
// Executables whose own basename matches file_utils_host qualify directly
// (excluding non-server utilities/shells). JS runtimes (including explicit
// `bun run <path>` when no "--" precedes "run", accepting only an absolute or
// slash-containing .js/.mjs/.cjs/.ts path immediately after `run` or `run --`)
// and Python runtimes must execute a file_utils_host entrypoint directly; other
// script runtimes in isScriptRuntime fail closed. For direct executables
// matched by service-type flags, only an explicit allowlist of options
// ("--type=service", "--type service", and "--no-sandbox") is accepted, with
// at least one service type flag; any positional argument, "--", or unknown
// short/long option (such as -mrun_job, -c..., or -e...) fails closed.
func paneAgentServiceHost(argv []string) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	cmd := paneCommandName(norm[0])
	if isNonServerUtility(cmd) {
		return false
	}
	if isFileUtilsHostArg(norm[0]) {
		return true
	}
	if isJSRuntimeCmd(cmd) {
		args := norm[1:]
		idx := nodeScriptArgIndex(args)
		if idx < 0 {
			return false
		}
		script := args[idx]
		if cmd == "bun" && script == "run" && !slices.Contains(args[:idx], "--") {
			script = bunRunLocalScriptArg(args[idx+1:])
			return script != "" && isFileUtilsHostArg(script)
		}
		return isFileUtilsHostArg(script)
	}
	if isPythonRuntimeCmd(cmd) {
		entry := pythonScriptArg(norm[1:])
		return entry != "" && isFileUtilsHostArg(entry)
	}
	if isScriptRuntime(cmd) {
		return false
	}
	sawServiceType := false
	args := norm[1:]
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--type=service":
			sawServiceType = true
		case "--type":
			if i+1 >= len(args) || args[i+1] != "service" {
				return false
			}
			sawServiceType = true
			i++
		case "--no-sandbox":
			continue
		default:
			return false
		}
	}
	return sawServiceType
}

// panePersistentHelper reports whether argv starts a persistent agent or shell
// infrastructure subtree (MCP server, LSP server, stdio protocol server, or
// shell prompt daemon) that stays alive across idle turns.
func panePersistentHelper(argv []string) bool {
	return panePersistentHelperWithMode(argv, false)
}

func panePersistentHelperWithMode(argv []string, liveFS bool) bool {
	norm := normalizePaneArgv(argv)
	if len(norm) == 0 {
		return false
	}
	cmd := paneCommandName(norm[0])
	if cmd == "codex-code-mode-host" || cmd == "agy-relay" {
		return false
	}
	if isJSRuntimeCmd(cmd) {
		script := nodeScriptArg(norm[1:])
		if script == "" {
			return false
		}
		lexClean := filepath.Clean(script)
		// Bundle-shaped entries stay under the strict standalone classifier,
		// including relative paths; they must not be accepted by the generic
		// LSP/stdio heuristics below.
		if isAgentMemoryStandalonePath(lexClean) {
			return isAgentMemoryStandaloneArgWithMode(script, liveFS)
		}
		if !(cmd == "bun" && (script == "x" || script == "run")) {
			resolved, ok := resolveJSEntrypointPath(script, liveFS)
			if !ok {
				return false
			}
			if paneMCPServerArgvWithMode(norm, liveFS) {
				return true
			}
			// The lexical name covers bin-file shims (typescript-language-server)
			// while the resolved name covers package entrypoints whose basename
			// is generic (cli.mjs/index.js).
			if isLSPName(lexClean) || isLSPName(resolved) {
				return true
			}
			// Explicit stdio protocol flags identify persistent helper servers
			// even when the entrypoint name is generic (node /path/cli.js
			// --stdio). Relative scripts cannot be FS-verified in live mode
			// because /proc/<pid>/cwd may have changed after launch; lexical
			// naming and these explicit flags are the available evidence.
			flagArgs := argsBeforeDoubleDash(norm[1:])
			for i := 0; i < len(flagArgs); i++ {
				if flagArgs[i] == "--stdio" || flagArgs[i] == "--transport=stdio" ||
					(flagArgs[i] == "--transport" && i+1 < len(flagArgs) && flagArgs[i+1] == "stdio") {
					return true
				}
			}
			return false
		}
	}
	if cmd == "gitstatusd" || strings.HasPrefix(cmd, "gitstatusd-") || paneMCPServerArgvWithMode(norm, liveFS) {
		return true
	}
	// Note: the bare `agy-relay` sidecar is deliberately NOT matched here by
	// argv alone; paneHasWorkDescendant exempts it only beneath an agy agent
	// parent (see paneAgyRelayUnderAgent), mirroring the parent-restricted codex
	// helper handling so a plain shell running `agy-relay` stays real work.
	if isLSPName(norm[0]) || ((isScriptRuntime(cmd) || cmd == "java") && slices.ContainsFunc(norm[1:], isLSPName)) {
		return true
	}
	if isNonServerUtility(cmd) || len(norm) < 2 {
		return false
	}
	flagArgs := argsBeforeDoubleDash(norm[1:])
	if len(flagArgs) == 0 {
		return false
	}
	sub := strings.ToLower(flagArgs[0])
	if sub == "lsp-proxy" || ((cmd == "ruff" || cmd == "ty") && sub == "server") ||
		matchesServerSubcommand(flagArgs, "lsp", "stdio", "serve", "start", "run") {
		return true
	}
	for i := 0; i < len(flagArgs); i++ {
		if flagArgs[i] == "--stdio" || flagArgs[i] == "--transport=stdio" ||
			(flagArgs[i] == "--transport" && i+1 < len(flagArgs) && flagArgs[i+1] == "stdio") {
			return true
		}
	}
	return false
}
