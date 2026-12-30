package collie

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// ---------------------------------------------------------------- tool & shell classification

type routerToolFlags struct {
	hasLive     bool
	hasMemory   bool
	hasDispatch bool
	hasAdmin    bool
}

var (
	groundingIgnoredTools = map[string]bool{
		"todowrite": true, "todo_write": true, "todoread": true, "todo_read": true,
		"update_steps": true, "updatesteps": true, "update_plan": true, "updateplan": true,
		"ask_question": true, "askuserquestion": true, "enterplanmode": true, "exitplanmode": true,
		"define_subagent": true, "manage_subagents": true, "manage_task": true,
		"schedule": true, "sleep": true, "send_message": true,
	}
	groundingShellTools = map[string]bool{
		"bash": true, "run_command": true, "local_shell_call": true, "exec_command": true,
		"shell": true, "shell_command": true, "terminal.exec": true, "execute": true,
		"command_status": true, "send_command_input": true,
	}
	groundingFileToolKind = map[string]string{
		"read": "read", "read_file": "read", "view_file": "read", "view_file_outline": "read",
		"view_code_item": "read", "list_dir": "read", "fs.read": "read",
		"edit": "edit", "edit_file": "edit", "multiedit": "edit", "multi_edit": "edit",
		"write": "edit", "write_file": "edit", "write_to_file": "edit",
		"replace_file_content": "edit", "multi_replace_file_content": "edit",
		"apply_patch": "edit", "notebookedit": "edit", "fs.patch": "edit", "fs.write": "edit",
		"grep": "search", "grep_search": "search", "glob": "search", "find_by_name": "search",
		"workspace.search": "search", "ripgrep": "search", "rg": "search", "search": "search",
	}
	groundingMemoryOnlyTools = map[string]bool{
		"memory_read": true, "read_memory": true, "memory_write": true, "write_memory": true,
		"save_memory": true, "memory_search": true, "search_memory": true, "list_memory": true,
	}
	shellNoopBuiltins = map[string]bool{
		"cd": true, "pushd": true, "popd": true, "export": true, "unset": true,
		"set": true, "shopt": true, "true": true, "false": true, ":": true,
		"sleep": true, "wait": true, "hash": true, "alias": true, "unalias": true,
	}
	shellFileInspectBins = map[string]bool{
		"cat": true, "head": true, "tail": true, "less": true, "more": true,
		"nl": true, "wc": true, "sed": true, "awk": true, "grep": true,
		"egrep": true, "fgrep": true, "rg": true, "ag": true, "ls": true,
		"ll": true, "find": true, "fd": true, "stat": true, "file": true,
		"tee": true, "touch": true, "mkdir": true, "rm": true, "cp": true,
		"mv": true, "bat": true, "tree": true,
	}
	purePipeFilterBins = map[string]bool{
		"head": true, "tail": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
		"sed": true, "awk": true, "cut": true, "tr": true, "sort": true, "uniq": true,
		"wc": true, "jq": true, "yq": true, "cat": true, "nl": true, "fmt": true,
		"column": true, "fold": true, "rev": true, "less": true, "more": true,
	}
	shellHeredocStartRe = regexp.MustCompile(`<<-?\s*(?:'([^']+)'|"([^"]+)"|\\?([A-Za-z0-9_.-]+))`)
	collieEntryRefRe    = regexp.MustCompile(`^#?[te]\d+$`)
)

func normalizeGroundingToolName(name string) string {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, pfx := range []string{"default_api:", "functions.", "tools.", "tool:"} {
		low = strings.TrimPrefix(low, pfx)
	}
	return low
}

func classifyRouterToolCall(m *Message, routerDir string) routerToolFlags {
	if m == nil || m.Kind != "tool" {
		return routerToolFlags{}
	}
	low := normalizeGroundingToolName(m.Name)
	if groundingIgnoredTools[low] || isPlanToolName(low) {
		return routerToolFlags{}
	}
	if groundingMemoryOnlyTools[low] || strings.HasPrefix(low, "memory/") {
		return routerToolFlags{hasMemory: true}
	}
	if groundingShellTools[low] || m.Category == "command" {
		return classifyShellCommand(extractShellCommandText(m), routerDir)
	}
	if kind, ok := groundingFileToolKind[low]; ok || m.Category == "read" || m.Category == "edit" || m.Category == "search" {
		if kind == "" {
			kind = m.Category
		}
		paths := extractToolFilePaths(m, kind)
		if len(paths) > 0 && allMemoryOrInstructionPaths(paths, routerDir) {
			return routerToolFlags{hasMemory: true}
		}
		return routerToolFlags{hasLive: true}
	}
	return routerToolFlags{hasLive: true}
}

func extractShellCommandText(m *Message) string {
	if m == nil {
		return ""
	}
	if d := strings.TrimSpace(m.Detail); d != "" {
		if strings.HasPrefix(d, "{") {
			var obj map[string]any
			if json.Unmarshal([]byte(d), &obj) == nil {
				if cmd := argString(obj, "command", "cmd", "CommandLine"); cmd != "" {
					return cmd
				}
			}
		} else {
			return d
		}
	}
	return strings.TrimSpace(firstNonEmpty(m.Input, m.Summary))
}

func classifyShellCommand(raw, routerDir string) routerToolFlags {
	if strings.TrimSpace(raw) == "" {
		return routerToolFlags{}
	}
	var agg routerToolFlags
	for _, stmt := range splitShellStatements(stripShellHeredocs(raw)) {
		res := classifyShellPipeline(splitShellPipeline(stmt), routerDir)
		agg.hasLive = agg.hasLive || res.hasLive
		agg.hasMemory = agg.hasMemory || res.hasMemory
		agg.hasDispatch = agg.hasDispatch || res.hasDispatch
		agg.hasAdmin = agg.hasAdmin || res.hasAdmin
	}
	return agg
}

func stripShellHeredocs(cmd string) string {
	norm := strings.ReplaceAll(cmd, "\r\n", "\n")
	if !strings.Contains(norm, "<<") {
		return norm
	}
	lines := strings.Split(norm, "\n")
	out := make([]string, 0, len(lines))
	var pendingDelims []string
	for _, line := range lines {
		if len(pendingDelims) > 0 {
			if strings.TrimLeft(line, "\t ") == pendingDelims[0] {
				pendingDelims = pendingDelims[1:]
			}
			continue
		}
		out = append(out, line)
		for _, m := range shellHeredocStartRe.FindAllStringSubmatch(line, -1) {
			if delim := firstNonEmpty(m[1], m[2], m[3]); delim != "" {
				pendingDelims = append(pendingDelims, delim)
			}
		}
	}
	return strings.Join(out, "\n")
}

func splitShellStatements(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	parenDepth := 0
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if quote != 0 {
			cur.WriteByte(c)
			if c == '\\' && quote == '"' && i+1 < len(cmd) {
				i++
				cur.WriteByte(cmd[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' && i+1 < len(cmd) {
			cur.WriteByte(c)
			i++
			cur.WriteByte(cmd[i])
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == '(' {
			parenDepth++
			cur.WriteByte(c)
			continue
		}
		if c == ')' && parenDepth > 0 {
			parenDepth--
			cur.WriteByte(c)
			continue
		}
		if parenDepth == 0 {
			if c == ';' || c == '\n' {
				flush()
				continue
			}
			if (c == '&' && i+1 < len(cmd) && cmd[i+1] == '&') ||
				(c == '|' && i+1 < len(cmd) && cmd[i+1] == '|') {
				flush()
				i++
				continue
			}
		}
		cur.WriteByte(c)
	}
	flush()
	return out
}

func splitShellPipeline(stmt string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	parenDepth := 0
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	for i := 0; i < len(stmt); i++ {
		c := stmt[i]
		if quote != 0 {
			cur.WriteByte(c)
			if c == '\\' && quote == '"' && i+1 < len(stmt) {
				i++
				cur.WriteByte(stmt[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' && i+1 < len(stmt) {
			cur.WriteByte(c)
			i++
			cur.WriteByte(stmt[i])
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == '(' {
			parenDepth++
			cur.WriteByte(c)
			continue
		}
		if c == ')' && parenDepth > 0 {
			parenDepth--
			cur.WriteByte(c)
			continue
		}
		if parenDepth == 0 && c == '|' {
			flush()
			continue
		}
		cur.WriteByte(c)
	}
	flush()
	return out
}

func classifyShellPipeline(stages []string, routerDir string) routerToolFlags {
	if len(stages) == 0 {
		return routerToolFlags{}
	}
	if len(stages) >= 2 {
		lastBin, lastArgs, _ := parseShellStageFull(stages[len(stages)-1])
		if lastBin == "collie" && len(lastArgs) > 0 {
			sub := strings.ToLower(lastArgs[0])
			if sub == "reply" || sub == "react" || sub == "send" || sub == "spawn" {
				allPlumbing := true
				for _, st := range stages[:len(stages)-1] {
					b, a, redirs := parseShellStageFull(st)
					if len(redirs) > 0 || (b != "echo" && b != "printf" && !(b == "cat" && len(nonFlagArgs(a)) == 0)) {
						allPlumbing = false
						break
					}
				}
				if allPlumbing {
					if sub == "send" || sub == "spawn" {
						return routerToolFlags{hasDispatch: true}
					}
					return routerToolFlags{}
				}
			}
		}
	}

	agg := classifyShellStage(stages[0], routerDir)
	for _, st := range stages[1:] {
		bin, args, redirs := parseShellStageFull(st)
		if !agg.hasLive && purePipeFilterBins[bin] && len(redirs) == 0 && !filterHasNonMemoryFileArg(bin, args, routerDir) {
			continue
		}
		next := classifyShellStage(st, routerDir)
		agg.hasLive = agg.hasLive || next.hasLive
		agg.hasMemory = agg.hasMemory || next.hasMemory
		agg.hasDispatch = agg.hasDispatch || next.hasDispatch
		agg.hasAdmin = agg.hasAdmin || next.hasAdmin
	}
	return agg
}

func filterHasNonMemoryFileArg(bin string, args []string, routerDir string) bool {
	switch bin {
	case "cat", "head", "tail", "wc", "sort", "uniq", "nl", "cut", "tr":
		files := extractSimpleFileArgs(bin, args)
		return len(files) > 0 && !allMemoryOrInstructionPaths(files, routerDir)
	}
	return false
}

func classifyShellStage(stage, routerDir string) routerToolFlags {
	bin, args, redirs := parseShellStageFull(stage)
	if bin == "" || shellNoopBuiltins[bin] {
		return routerToolFlags{}
	}
	if bin == "echo" || bin == "printf" {
		if len(redirs) == 0 {
			return routerToolFlags{}
		}
		if allMemoryOrInstructionPaths(redirs, routerDir) {
			return routerToolFlags{hasMemory: true}
		}
		return routerToolFlags{hasLive: true}
	}
	if bin == "collie" {
		return classifyCollieSubcommand(args)
	}
	if (bin == "sh" || bin == "bash" || bin == "zsh") && len(args) >= 2 && (args[0] == "-c" || args[0] == "-lc") {
		return classifyShellCommand(args[1], routerDir)
	}
	if shellFileInspectBins[bin] {
		paths := extractShellCommandPaths(bin, args, redirs)
		if len(paths) > 0 && allMemoryOrInstructionPaths(paths, routerDir) {
			return routerToolFlags{hasMemory: true}
		}
		if len(paths) == 0 && (bin == "cat" || bin == "head" || bin == "tail" || bin == "wc" || bin == "tee") {
			return routerToolFlags{}
		}
		return routerToolFlags{hasLive: true}
	}
	return routerToolFlags{hasLive: true}
}

func classifyCollieSubcommand(args []string) routerToolFlags {
	sub := ""
	subIdx := -1
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			sub = strings.ToLower(a)
			subIdx = i
			break
		}
	}
	if sub == "" {
		return routerToolFlags{}
	}
	rest := args[subIdx+1:]
	switch sub {
	case "reply", "react", "list", "ls", "version", "help", "whoami":
		return routerToolFlags{}
	case "memory", "search":
		return routerToolFlags{hasMemory: true}
	case "spawn", "send":
		return routerToolFlags{hasDispatch: true}
	case "timer", "stop", "subscribe", "unsubscribe", "answer", "pause", "resume", "pin", "unpin", "cancel", "delete":
		return routerToolFlags{hasAdmin: true}
	case "show":
		return classifyCollieShow(rest)
	default:
		return routerToolFlags{hasLive: true}
	}
}

func classifyCollieShow(args []string) routerToolFlags {
	hasScreen := false
	target := ""
	valueFlags := map[string]bool{
		"-n": true, "--lines": true, "-lines": true, "--tail": true, "-tail": true,
		"--limit": true, "-limit": true, "--format": true, "-format": true,
		"--since": true, "--until": true,
		"--context": true, "-context": true, "-c": true,
		"--source": true, "-source": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		low := strings.ToLower(a)
		if low == "--screen" || low == "-screen" {
			hasScreen = true
			continue
		}
		if strings.HasPrefix(low, "--screen=") || strings.HasPrefix(low, "-screen=") {
			hasScreen = true
			continue
		}
		if valueFlags[low] {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if target == "" {
			target = a
		}
	}
	if hasScreen {
		return routerToolFlags{hasLive: true}
	}
	if target == "" {
		return routerToolFlags{}
	}
	if collieEntryRefRe.MatchString(strings.ToLower(target)) {
		return routerToolFlags{hasMemory: true}
	}
	return routerToolFlags{hasLive: true}
}

func parseShellStageFull(stage string) (bin string, args []string, redirs []string) {
	toks := splitShellTokens(stage)
	if len(toks) == 0 {
		return "", nil, nil
	}
	cleaned := make([]string, 0, len(toks))
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if isRedirOp(t) {
			if i+1 < len(toks) {
				target := toks[i+1]
				if !strings.HasPrefix(target, "&") && target != "/dev/null" {
					redirs = append(redirs, target)
				}
				i++
			}
			continue
		}
		if _, target, ok := splitAttachedRedir(t); ok {
			if target != "" && !strings.HasPrefix(target, "&") && target != "/dev/null" {
				redirs = append(redirs, target)
			}
			continue
		}
		cleaned = append(cleaned, t)
	}
	for i := 0; i < len(cleaned); {
		t := cleaned[i]
		if isEnvAssignToken(t) {
			i++
			continue
		}
		b := strings.ToLower(path.Base(strings.ReplaceAll(t, "\\", "/")))
		if b == "env" {
			i++
			for i < len(cleaned) {
				nt := cleaned[i]
				if nt == "-u" || nt == "-C" || nt == "--unset" {
					i += 2
					continue
				}
				if strings.HasPrefix(nt, "-") || isEnvAssignToken(nt) {
					i++
					continue
				}
				break
			}
			continue
		}
		if b == "command" || b == "exec" || b == "nohup" || b == "time" {
			i++
			for i < len(cleaned) && strings.HasPrefix(cleaned[i], "-") {
				i++
			}
			continue
		}
		if b == "timeout" {
			i++
			for i < len(cleaned) && strings.HasPrefix(cleaned[i], "-") {
				if cleaned[i] == "-s" || cleaned[i] == "-k" || cleaned[i] == "--signal" || cleaned[i] == "--kill-after" {
					i += 2
				} else {
					i++
				}
			}
			if i < len(cleaned) {
				i++
			}
			continue
		}
		return b, cleaned[i+1:], redirs
	}
	return "", nil, redirs
}

func splitShellTokens(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	inTok := false
	flush := func() {
		if inTok {
			out = append(out, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i++
			cur.WriteByte(s[i])
			inTok = true
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			inTok = true
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			flush()
			continue
		}
		cur.WriteByte(c)
		inTok = true
	}
	flush()
	return out
}

func isEnvAssignToken(t string) bool {
	eq := strings.IndexByte(t, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := t[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func isRedirOp(t string) bool {
	switch t {
	case ">", ">>", "<", "1>", "1>>", "2>", "2>>", "&>", "&>>", ">|", "<<<":
		return true
	}
	return false
}

func splitAttachedRedir(t string) (op, target string, ok bool) {
	for _, pfx := range []string{"2>>", "1>>", "&>>", ">>", "2>", "1>", "&>", ">|", ">", "<"} {
		if strings.HasPrefix(t, pfx) && len(t) > len(pfx) {
			return pfx, t[len(pfx):], true
		}
	}
	return "", "", false
}

func nonFlagArgs(args []string) []string {
	var out []string
	afterDD := false
	for _, a := range args {
		if !afterDD && a == "--" {
			afterDD = true
			continue
		}
		if !afterDD && strings.HasPrefix(a, "-") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func extractSimpleFileArgs(bin string, args []string) []string {
	valueFlags := map[string]bool{"-n": true, "-c": true, "-d": true, "-f": true, "-k": true, "-t": true, "-o": true}
	if bin == "head" || bin == "tail" {
		valueFlags["--lines"] = true
		valueFlags["--bytes"] = true
	}
	var out []string
	afterDD := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !afterDD && a == "--" {
			afterDD = true
			continue
		}
		if !afterDD && valueFlags[a] {
			i++
			continue
		}
		if !afterDD && strings.HasPrefix(a, "-") {
			continue
		}
		out = append(out, a)
	}
	return out
}
