package collie

import (
	"context"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// choicesText lists a dialog's choices for the router, numbered as `collie
// answer` takes them.
func (sp *Super) choicesText(ctx context.Context, pane string) string {
	rr, err := sp.s.herdr.Read(ctx, pane, "detection", "text", 0)
	if err != nil || !screenAsks(rr.Text) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nChoices:")
	for i, c := range parseApproval(rr.Text).Choices {
		fmt.Fprintf(&b, "\n  %d. %s", i+1, c.Label)
	}
	return b.String()
}

// trustOwnDir answers the "do you trust this folder?" dialog for the router's
// own working directory. Collie created that directory and wrote every file in
// it, so asking the human adds friction without adding safety. Any other
// dialog (and any other directory) is left for the human.
func (sp *Super) trustOwnDir(ctx context.Context, pane string) {
	if sp.answerTrust(ctx, pane, sp.routerDir()) {
		log.Printf("router: trusted its own directory %s", sp.routerDir())
	}
}

func isTrustChoice(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	return (strings.HasPrefix(l, "yes") && strings.Contains(l, "trust")) || strings.HasPrefix(l, "trust and continue")
}

func isContinueWithoutTrustingChoice(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	return strings.Contains(l, "continue without trusting")
}

// isBypassCommandApprovalDialog reports whether screen is a live interactive
// tool/command permission dialog (such as agy's "Run this command?" or Claude
// Code's "Do you want to proceed?") that should be auto-approved under bypass
// mode (AskPermissions == false). It intentionally excludes general human
// design questions and never selects choices that persist to settings.json.
func isBypassCommandApprovalDialog(screen string) (Choice, bool) {
	if !screenAsks(screen) {
		return Choice{}, false
	}
	a := parseApproval(screen)
	if len(a.Choices) < 2 {
		return Choice{}, false
	}
	lowQ := strings.ToLower(a.Question + "\n" + a.Screen)
	hasPromptCue := strings.Contains(lowQ, "run this command") ||
		strings.Contains(lowQ, "requesting permission for") ||
		strings.Contains(lowQ, "do you want to proceed") ||
		strings.Contains(lowQ, "do you want to run") ||
		strings.Contains(lowQ, "would you like to run") ||
		strings.Contains(lowQ, "allow this command") ||
		strings.Contains(lowQ, "execute this command") ||
		strings.Contains(lowQ, "approve this command") ||
		strings.Contains(lowQ, "permission to run") ||
		strings.Contains(lowQ, "permission to read") ||
		strings.Contains(lowQ, "permission to write") ||
		strings.Contains(lowQ, "permission to edit") ||
		strings.Contains(lowQ, "allow access to this file") ||
		strings.Contains(lowQ, "allow access to this url") ||
		strings.Contains(lowQ, "allow calling this tool") ||
		strings.Contains(lowQ, "reason: outside workspace")

	var sessionChoice *Choice
	var onceChoice *Choice
	hasApproveChoiceCue := false
	for i := range a.Choices {
		c := a.Choices[i]
		l := strings.ToLower(strings.TrimSpace(c.Label))
		if strings.Contains(l, "persist") || strings.Contains(l, "settings.json") {
			continue
		}
		if strings.HasPrefix(l, "yes, and always allow in this conversation") ||
			strings.HasPrefix(l, "yes, and always allow non-workspace access") ||
			strings.HasPrefix(l, "yes, and don't ask again") ||
			strings.HasPrefix(l, "yes, allow for this task") ||
			(strings.HasPrefix(l, "yes, allow") && (strings.Contains(l, "this session") || strings.Contains(l, "this conversation"))) ||
			strings.HasPrefix(l, "always allow in this conversation") ||
			strings.HasPrefix(l, "allow for this session") {
			hasApproveChoiceCue = true
			if sessionChoice == nil {
				cp := c
				sessionChoice = &cp
			}
			continue
		}
		if l == "yes, run command" ||
			strings.HasPrefix(l, "yes, run ") ||
			l == "yes, allow" ||
			l == "yes, allow access" ||
			l == "yes, allow creation" ||
			l == "yes, allow once" ||
			l == "allow once" ||
			l == "allow" ||
			l == "run command" ||
			l == "approve" {
			hasApproveChoiceCue = true
			if onceChoice == nil {
				cp := c
				onceChoice = &cp
			}
			continue
		}
		if l == "yes" || strings.HasPrefix(l, "yes, proceed") {
			if onceChoice == nil {
				cp := c
				onceChoice = &cp
			}
		}
	}
	if !hasPromptCue && !hasApproveChoiceCue {
		return Choice{}, false
	}
	if sessionChoice != nil {
		return *sessionChoice, true
	}
	if onceChoice != nil {
		return *onceChoice, true
	}
	return Choice{}, false
}

// workerBlockedHooksTrustHint returns an on-demand guidance sentence for
// trust/hooks approval dialogs so Codex hooks micro-operations stay out of the
// static ROUTER.md prompt (zero footprint during normal operation).
func workerBlockedHooksTrustHint(askNow bool, screenText, summary string) string {
	combined := screenText
	if summary != "" {
		if combined != "" {
			combined += "\n"
		}
		combined += summary
	}
	low := strings.ToLower(combined)
	isHooks := isCodexHooksReviewDialog(screenText) || isCodexHooksReviewDialog(summary) ||
		strings.Contains(low, "hooks need review") || strings.Contains(low, "review hooks")
	isTrust := strings.Contains(low, "trust this folder") || strings.Contains(low, "trust hooks") ||
		strings.Contains(low, "continue without trusting")
	if !isHooks && !isTrust {
		return ""
	}
	if askNow {
		return ` For trust/hooks dialogs under ask-before-tool, leave the choice to the human and never select "Review hooks".`
	}
	if isHooks {
		return ` For Codex hooks review in bypass mode, pick "Continue without trusting" or send esc; never select "Review hooks".`
	}
	return ` For trust dialogs in bypass mode, answer safely via choice or esc; never select "Review hooks".`
}

func formatWorkerBlockedTriggerText(workerName, note, bin, summary, choices string, askNow bool, screenText string) string {
	hint := workerBlockedHooksTrustHint(askNow, screenText, summary)
	return fmt.Sprintf("worker %s is BLOCKED on a dialog (%s). Answer routine prompts via `%s answer %s <choice>`; else leave for human.%s\nScreen:\n%s%s",
		workerName, note, bin, workerName, hint, summary, choices)
}

// isCodexHooksReviewDialog matches Codex's startup "Hooks need review" prompt
// only when the active approval menu itself lists hook-review choices, avoiding
// false positives on unrelated tool prompts that happen to mention hooks above.
func isCodexHooksReviewDialog(screen string) bool {
	if !strings.Contains(strings.ToLower(screen), "hooks need review") || !screenAsks(screen) {
		return false
	}
	for _, c := range parseApproval(screen).Choices {
		l := strings.ToLower(strings.TrimSpace(c.Label))
		if strings.Contains(l, "continue without trusting") || strings.Contains(l, "review hooks") {
			return true
		}
	}
	return false
}

func (sp *Super) noteAnsweredLocked(w *Worker) {
	if sp.lastAnswer == nil {
		sp.lastAnswer = map[string]time.Time{}
	}
	if w == nil || w.Ended || w.Stopped {
		return
	}
	if w.PaneID != "" {
		sp.lastAnswer[w.PaneID] = time.Now()
	}
	if sp.transitionWorkerPromptLocked(w, workerTransitionDialogAnswered, sp.now()) {
		sp.changedLocked()
	}
}

// isClaudeSecurityNotesScreen narrowly anchors Claude Code's first-run
// "Security notes:" disclaimer screen, which only accepts Enter and has no
// selection cursor or idle prompt below it.
func isClaudeSecurityNotesScreen(screen string) bool {
	low := strings.ToLower(screen)
	if !strings.Contains(low, "security notes:") ||
		!strings.Contains(low, "claude can make mistakes.") ||
		!strings.Contains(low, "prompt injection") ||
		!strings.Contains(low, "press enter to continue") {
		return false
	}
	a := parseApproval(screen)
	return !a.idleBelow && a.after <= maxBelowMenu && isSingleEnterContinueChoice(a)
}

func (sp *Super) isRouterOwnDir(dir string) bool {
	if sp == nil || strings.TrimSpace(dir) == "" || strings.TrimSpace(sp.dir) == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	if cleanDir == filepath.Clean(sp.routerDir()) {
		return true
	}
	if rr := sp.resolvedRouterDir(); rr != "" {
		home := ""
		if sp.s != nil {
			home = sp.s.home
		}
		if !shouldSkipMacOSBackgroundPath(home, cleanDir) {
			if resolved, err := filepath.EvalSymlinks(cleanDir); err == nil && filepath.Clean(resolved) == rr {
				return true
			}
		}
	}
	return false
}

// answerTrust picks "Yes, I trust this folder" / "Trust and continue" when
// pane shows a folder-trust dialog for dir, the folder Collie started that
// agent in. Under bypass mode, it also safely dismisses Codex's "Hooks need
// review" startup prompt by picking "Continue without trusting" (or Esc skip),
// never trusting unreviewed hooks and never entering the "Review hooks" submenu.
// When AskPermissions is enabled, non-router directories are strictly refused
// so Collie never sends keys on behalf of the human.
func (sp *Super) answerTrust(ctx context.Context, pane, dir string) bool {
	return sp.answerTrustGuarded(ctx, pane, dir, nil)
}

func (sp *Super) answerWorkerTrust(ctx context.Context, obs workerObservation) bool {
	sp.mu.Lock()
	w := sp.observedWorkerLocked(obs)
	if w == nil || sp.st.Settings.AskPermissions {
		sp.mu.Unlock()
		return false
	}
	dir := w.Cwd
	sp.mu.Unlock()

	if !sp.answerTrustGuarded(ctx, obs.paneID, dir, func() bool {
		sp.mu.Lock()
		defer sp.mu.Unlock()
		return !sp.st.Settings.AskPermissions && sp.observedWorkerLocked(obs) != nil
	}) {
		return false
	}
	sp.mu.Lock()
	if w := sp.observedWorkerLocked(obs); w != nil {
		sp.noteAnsweredLocked(w)
	}
	sp.mu.Unlock()
	log.Printf("worker %s: trusted its folder %s", obs.name, dir)
	return true
}

func (sp *Super) answerTrustGuarded(ctx context.Context, pane, dir string, current func() bool) bool {
	if sp == nil || sp.s == nil || sp.s.herdr == nil || pane == "" {
		return false
	}
	isRouterDir := sp.isRouterOwnDir(dir)
	sp.mu.Lock()
	ask := sp.st != nil && sp.st.Settings.AskPermissions
	if ask && !isRouterDir {
		sp.mu.Unlock()
		return false
	}
	if sp.lastTrust == nil {
		sp.lastTrust = map[string]time.Time{}
	}
	if time.Since(sp.lastTrust[pane]) < 5*time.Second {
		sp.mu.Unlock()
		return false
	}
	sp.lastTrust[pane] = time.Now()
	sp.mu.Unlock()

	rr, err := sp.s.herdr.Read(ctx, pane, "detection", "text", 0)
	if err != nil || (current != nil && !current()) {
		return false
	}
	if (!ask || isRouterDir) && isClaudeSecurityNotesScreen(rr.Text) {
		return sp.s.herdr.Call(ctx, "pane.send_keys", map[string]any{"pane_id": pane, "keys": []string{"enter"}}, nil) == nil
	}
	if (!ask || isRouterDir) && screenAsks(rr.Text) && trustDialogFor(rr.Text, dir, sp.s.tilde(dir)) {
		for _, c := range parseApproval(rr.Text).Choices {
			if isTrustChoice(c.Label) {
				return sp.choose(ctx, pane, c) == nil
			}
		}
		return false
	}
	if !ask && isCodexHooksReviewDialog(rr.Text) {
		for _, c := range parseApproval(rr.Text).Choices {
			if isContinueWithoutTrustingChoice(c.Label) {
				return sp.choose(ctx, pane, c) == nil
			}
		}
		return sp.s.herdr.Call(ctx, "pane.send_keys", map[string]any{"pane_id": pane, "keys": []string{"esc"}}, nil) == nil
	}
	if !ask {
		if choice, ok := isBypassCommandApprovalDialog(rr.Text); ok {
			if err := sp.choose(ctx, pane, choice); err == nil {
				sp.mu.Lock()
				delete(sp.bypassVerified, pane)
				delete(sp.bypassVerifiedPID, pane)
				delete(sp.bypassCheckedAt, pane)
				sp.mu.Unlock()
				log.Printf("bypass: auto-approved tool dialog on %s (%s)", pane, clip(choice.Label, 80))
				return true
			}
		}
	}
	return false
}

// choose answers a dialog in pane with one of its choices: cursor movement and
// Enter when the menu has a cursor, else its digit for a cursorless numbered menu.
func (sp *Super) choose(ctx context.Context, pane string, c Choice) error {
	if len(c.Keys) > 0 {
		return sp.s.herdr.Call(ctx, "pane.send_keys", map[string]any{"pane_id": pane, "keys": c.Keys}, nil)
	}
	if c.Text != "" {
		return sp.s.herdr.Call(ctx, "pane.send_text", map[string]any{"pane_id": pane, "text": c.Text}, nil)
	}
	return sp.s.herdr.Call(ctx, "pane.send_keys", map[string]any{"pane_id": pane, "keys": []string{"enter"}}, nil)
}

// pickChoice finds the choice the router named: its number as shown ("3"),
// its position, or words of its label.
func pickChoice(a Approval, want string) (Choice, bool) {
	want = strings.TrimSpace(want)
	for _, c := range a.Choices {
		if c.Text != "" && c.Text == want {
			return c, true
		}
	}
	if n, err := strconv.Atoi(want); err == nil && n >= 1 && n <= len(a.Choices) {
		return a.Choices[n-1], true
	}
	var hit []Choice
	for _, c := range a.Choices {
		if want != "" && strings.Contains(strings.ToLower(c.Label), strings.ToLower(want)) {
			hit = append(hit, c)
		}
	}
	if len(hit) == 1 {
		return hit[0], true
	}
	return Choice{}, false
}

func isPathContByte(b byte, allowUpperBoundary bool) bool {
	if !allowUpperBoundary && b >= 'A' && b <= 'Z' {
		return true
	}
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == '.' || b == '/'
}

func containsTrustPath(text, cand string, allowUpperBoundary bool) bool {
	cand = strings.TrimRight(strings.TrimSpace(cand), "/")
	if cand == "" || cand == "~" {
		return false
	}
	off := 0
	for {
		idx := strings.Index(text[off:], cand)
		if idx < 0 {
			return false
		}
		pos := off + idx
		end := pos + len(cand)
		prevOK := pos == 0 || !isPathContByte(text[pos-1], false)
		nextOK := end == len(text) || !isPathContByte(text[end], allowUpperBoundary)
		if !nextOK && text[end] == '/' {
			nextOK = end+1 == len(text) || !isPathContByte(text[end+1], allowUpperBoundary)
		}
		if prevOK && nextOK {
			return true
		}
		off = pos + 1
	}
}

// trustDialogFor: the screen asks whether to trust a folder, and names dir
// (as given, symlink-resolved, with ~, line-wrapped across a narrow terminal,
// or by its last segment when a symlink prefix differs).
func trustDialogFor(screen, dir, tilde string) bool {
	if !strings.Contains(strings.ToLower(screen), "trust") || strings.TrimSpace(dir) == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	var exactCands []string
	var bases []string
	addCand := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || p == "~" || p == "/" {
			return
		}
		if !slices.Contains(exactCands, p) {
			exactCands = append(exactCands, p)
		}
		if b := path.Base(filepath.ToSlash(p)); b != "" && b != "." && b != "/" && b != "~" && !slices.Contains(bases, b) {
			bases = append(bases, b)
		}
	}
	addCand(cleanDir)
	if tilde != "" && tilde != "~" {
		addCand(tilde)
	}
	if !shouldSkipMacOSBackgroundPath("", cleanDir) {
		if resolved, err := filepath.EvalSymlinks(cleanDir); err == nil && resolved != "" {
			addCand(filepath.Clean(resolved))
		}
	}
	for _, cand := range exactCands {
		if containsTrustPath(screen, cand, false) {
			return true
		}
	}

	rawLines := strings.Split(strings.ReplaceAll(screen, "\r\n", "\n"), "\n")
	norm := make([]string, len(rawLines))
	for i, l := range rawLines {
		norm[i] = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│┃|"))
	}

	// Join contiguous non-frame paragraphs without newlines so narrow-terminal
	// hard-wrapped paths (including paths with spaces) still match exact candidates.
	var para strings.Builder
	checkPara := func() bool {
		if para.Len() == 0 {
			return false
		}
		s := para.String()
		para.Reset()
		for _, cand := range exactCands {
			if containsTrustPath(s, cand, true) {
				return true
			}
		}
		return false
	}
	for _, l := range norm {
		if l == "" || frameRe.MatchString(l) || ruleRe.MatchString(l) {
			if checkPara() {
				return true
			}
			continue
		}
		para.WriteString(l)
	}
	if checkPara() {
		return true
	}

	// Progressive path-line joiner handles wrapped symlinked paths where the
	// prefix differs (e.g. remote host or mock path) and only /<base> matches.
	for i, l := range norm {
		if !strings.HasPrefix(l, "/") && !strings.HasPrefix(l, "~/") {
			continue
		}
		joined := l
		for step := 0; step < 4; step++ {
			trimmed := strings.TrimRight(joined, "/")
			for _, cand := range exactCands {
				if trimmed == strings.TrimRight(cand, "/") {
					return true
				}
			}
			for _, base := range bases {
				if strings.HasSuffix(trimmed, "/"+base) {
					return true
				}
			}
			if i+step+1 >= len(norm) {
				break
			}
			next := norm[i+step+1]
			if next == "" || frameRe.MatchString(next) || ruleRe.MatchString(next) ||
				cursorRe.MatchString(next) || numberedRe.MatchString(next) ||
				hintRe.MatchString(next) || strings.ContainsAny(next, " \t") {
				break
			}
			joined += next
		}
	}

	for i, l := range rawLines {
		if strings.IndexByte(l, '/') < 0 {
			continue
		}
		if m := trustTrailingBaseRe.FindStringSubmatch(l); len(m) == 2 && slices.Contains(bases, m[1]) {
			return true
		}
		if norm[i] != l {
			if m := trustTrailingBaseRe.FindStringSubmatch(norm[i]); len(m) == 2 && slices.Contains(bases, m[1]) {
				return true
			}
		}
	}
	return false
}
