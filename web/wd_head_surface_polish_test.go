package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestWorkerDrawerHeadSurfaceAndAlign verifies that desktop docked side drawers
// share a single unified var(--bg) surface (eliminating the double-stacked
// --glass-sheen-thick / --glass-bg-thick gray header band), use restrained
// sidebar-matched hairline separators, and align desktop .wd-head action buttons
// vertically with the first title line without regressing mobile drawer rules.
func TestWorkerDrawerHeadSurfaceAndAlign(t *testing.T) {
	t.Parallel()

	demoCSSBytes, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}

	reBadGlassDrawer := regexp.MustCompile(`\.side-drawer[^{]*\{[^}]*--glass-(?:sheen|bg)-thick`)

	targets := []struct {
		name string
		src  string
	}{
		{"AppCSS", string(AppCSS())},
		{"docs/demo/app.css", string(demoCSSBytes)},
	}

	for _, tc := range targets {
		src := tc.src
		if reBadGlassDrawer.MatchString(src) {
			t.Errorf("%s: .side-drawer must not apply --glass-sheen-thick or --glass-bg-thick", tc.name)
		}

		wantSurface := ".side-drawer,\n    .side-drawer > :is(.sd-inner, .fv-inner, .wd-inner) {\n      background: var(--bg);\n    }"
		if !strings.Contains(src, wantSurface) {
			t.Errorf("%s: missing unified var(--bg) desktop surface for .side-drawer and inner shells", tc.name)
		}

		wantEdge := ".side-drawer {\n      border-left-color: var(--glass-side-edge);\n      box-shadow: none;\n    }"
		if !strings.Contains(src, wantEdge) {
			t.Errorf("%s: desktop .side-drawer must use restrained --glass-side-edge without inset box-shadow", tc.name)
		}

		wantTopSep := ".side-drawer :is(.sd-top, .fv-top, .wd-top) {\n      background: inherit;\n      border-bottom-color: var(--glass-side-sep);\n    }"
		if !strings.Contains(src, wantTopSep) {
			t.Errorf("%s: desktop drawer top bar must inherit unified surface and use --glass-side-sep", tc.name)
		}

		wantFootSep := ".side-drawer :is(.wd-dock-wrap, .wd-live.is-working) {\n      background: inherit;\n      border-top-color: var(--glass-side-sep);\n    }"
		if !strings.Contains(src, wantFootSep) {
			t.Errorf("%s: desktop drawer footer must inherit unified surface and use --glass-side-sep", tc.name)
		}

		wantDesktopHead := "@media (min-width: 761px) {\n  .wd-head {\n    align-items: flex-start;"
		if !strings.Contains(src, wantDesktopHead) {
			t.Errorf("%s: desktop .wd-head must align items to flex-start", tc.name)
		}

		wantDesktopActs := ".wd-head .wd-head-acts {\n    height: 20px;\n    align-items: center;\n  }"
		if !strings.Contains(src, wantDesktopActs) {
			t.Errorf("%s: desktop .wd-head .wd-head-acts must center vertically on the 20px title row", tc.name)
		}

		// Accessibility fallbacks for docked drawer borders.
		if !strings.Contains(src, "--glass-side-sep: var(--line);") {
			t.Errorf("%s: prefers-contrast: more must reinforce --glass-side-sep", tc.name)
		}
		if !strings.Contains(src, ".side-drawer { border-left-color: var(--line); }") {
			t.Errorf("%s: prefers-reduced-transparency must restore var(--line) on .side-drawer", tc.name)
		}

		// Mobile switcher pill stays intact.
		if !strings.Contains(src, ".wd-switch-pill {") {
			t.Errorf("%s: mobile .wd-switch-pill styles missing", tc.name)
		}
	}
}
