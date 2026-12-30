package collie

import (
	"encoding/json"
	"path"
	"path/filepath"
	"strings"
)

func extractShellCommandPaths(bin string, args, redirs []string) []string {
	paths := append([]string(nil), redirs...)
	switch bin {
	case "grep", "egrep", "fgrep", "rg", "ag":
		hasExplicitPattern := false
		valFlags := map[string]bool{
			"-e": true, "-f": true, "-m": true, "-A": true, "-B": true, "-C": true,
			"-g": true, "-t": true, "-T": true, "--glob": true, "--type": true,
			"--max-count": true, "--regexp": true, "--file": true,
		}
		var pos []string
		afterDD := false
		for i := 0; i < len(args); i++ {
			a := args[i]
			if !afterDD && a == "--" {
				afterDD = true
				continue
			}
			if !afterDD && valFlags[a] {
				if a == "-e" || a == "--regexp" || a == "-f" || a == "--file" {
					hasExplicitPattern = true
				}
				i++
				continue
			}
			if !afterDD && strings.HasPrefix(a, "-") {
				continue
			}
			pos = append(pos, a)
		}
		if hasExplicitPattern {
			paths = append(paths, pos...)
		} else if len(pos) > 1 {
			paths = append(paths, pos[1:]...)
		}
	case "sed", "awk":
		hasScriptFlag := false
		var pos []string
		afterDD := false
		for i := 0; i < len(args); i++ {
			a := args[i]
			if !afterDD && a == "--" {
				afterDD = true
				continue
			}
			if !afterDD && (a == "-e" || a == "-f" || a == "-F" || a == "-v" || a == "-i") {
				if a == "-e" || a == "-f" {
					hasScriptFlag = true
				}
				if a != "-i" {
					i++
				}
				continue
			}
			if !afterDD && strings.HasPrefix(a, "-") {
				continue
			}
			pos = append(pos, a)
		}
		if hasScriptFlag {
			paths = append(paths, pos...)
		} else if len(pos) > 1 {
			paths = append(paths, pos[1:]...)
		}
	case "find":
		for _, a := range args {
			if strings.HasPrefix(a, "-") || a == "(" || a == "!" {
				break
			}
			paths = append(paths, a)
		}
	case "head", "tail", "cut", "sort":
		paths = append(paths, extractSimpleFileArgs(bin, args)...)
	default:
		paths = append(paths, nonFlagArgs(args)...)
	}
	return paths
}

// isMemoryOrInstructionPath identifies Router memory files (memory/...) and
// agent instruction files (ROUTER.md, CLAUDE.md, AGENTS.md, GEMINI.md) inside
// routerDir (or relative to it), while keeping sibling-repo memory/ paths as
// real live checks.
func isMemoryOrInstructionPath(raw, routerDir string) bool {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, "\"'`(),:")
	if p == "" {
		return false
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if idx := strings.IndexByte(p, '#'); idx > 0 {
		p = p[:idx]
	}
	if idx := strings.LastIndexByte(p, ':'); idx > 1 {
		if suffix := p[idx+1:]; suffix != "" && allDigitsOrDash(suffix) {
			p = p[:idx]
		}
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return false
	}
	cleanOS := filepath.Clean(filepath.FromSlash(p))
	if filepath.IsAbs(cleanOS) && strings.TrimSpace(routerDir) != "" {
		rel, err := filepath.Rel(filepath.Clean(routerDir), cleanOS)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false
		}
		p = filepath.ToSlash(rel)
	} else {
		p = path.Clean(p)
		if p == ".." || strings.HasPrefix(p, "../") {
			return false
		}
	}
	base := strings.ToLower(path.Base(p))
	switch base {
	case "router.md", "claude.md", "agents.md", "gemini.md":
		return true
	}
	low := strings.ToLower(p)
	return low == "memory" || strings.HasPrefix(low, "memory/")
}

func allDigitsOrDash(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || c == '-' || c == ',') {
			return false
		}
	}
	return true
}

func allMemoryOrInstructionPaths(paths []string, routerDir string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		if !isMemoryOrInstructionPath(p, routerDir) {
			return false
		}
	}
	return true
}

func extractToolFilePaths(m *Message, kind string) []string {
	if m == nil {
		return nil
	}
	var paths []string
	addPath := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" {
			paths = append(paths, p)
		}
	}
	if kind == "search" {
		if d := strings.TrimSpace(m.Detail); d != "" {
			if strings.HasPrefix(d, "{") {
				var obj map[string]any
				if json.Unmarshal([]byte(d), &obj) == nil {
					if p := argString(obj, "path", "dir", "SearchPath", "SearchDirectory", "TargetDir", "directory", "cwd"); p != "" {
						addPath(p)
					}
				}
			} else {
				for _, line := range strings.Split(d, "\n") {
					low := strings.ToLower(strings.TrimSpace(line))
					for _, pfx := range []string{"in ", "path:", "dir:"} {
						if strings.HasPrefix(low, pfx) {
							addPath(strings.TrimSpace(line[len(pfx):]))
						}
					}
				}
			}
		}
		if len(paths) == 0 {
			if inp := strings.TrimSpace(m.Input); inp != "" && (strings.Contains(inp, "/") || strings.Contains(inp, "\\") || strings.HasSuffix(strings.ToLower(inp), ".md")) {
				addPath(inp)
			}
		}
		return paths
	}
	inp := strings.TrimSpace(firstNonEmpty(m.Input, m.Summary))
	if inp != "" {
		if strings.Contains(inp, ", ") {
			for _, part := range strings.Split(inp, ", ") {
				addPath(part)
			}
		} else {
			addPath(inp)
		}
	}
	if len(paths) == 0 && strings.TrimSpace(m.Detail) != "" && strings.HasPrefix(strings.TrimSpace(m.Detail), "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(m.Detail), &obj) == nil {
			if p := argString(obj, "file_path", "path", "Path", "AbsolutePath", "TargetFile"); p != "" {
				addPath(p)
			}
		}
	}
	return paths
}
