package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiquidGlassComposerPluginPointerEvents(t *testing.T) {
	t.Parallel()

	glassBytes, err := os.ReadFile(filepath.Join("css", "09-liquid-glass.css"))
	if err != nil {
		t.Fatalf("read css/09-liquid-glass.css: %v", err)
	}
	glass := string(glassBytes)

	// Container must remain click-through in Liquid Glass mode.
	wantContainer := "#v-collie #super-composer {\n    background: transparent;\n    pointer-events: none;\n  }"
	if !strings.Contains(glass, wantContainer) {
		t.Fatalf("expected Liquid Glass #super-composer click-through rule:\n%s", wantContainer)
	}

	// Visible direct children (including plugin-mounted bars) must opt back in at zero
	// specificity so built-in hidden/closed rules and plugin overrides still win.
	wantChildSel := ":where(#v-collie #super-composer) > :not(:where(.sel-quote-bar:not(.is-open), .chat-undo-bar:not(.is-open), .cite-suggest-wrap, .file-picker-input, [hidden]))"
	if !strings.Contains(glass, wantChildSel) {
		t.Fatalf("missing zero-specificity direct-child pointer-events rule: %s", wantChildSel)
	}

	wantCiteSel := "#v-collie #super-composer .cite-suggest:not([hidden]) {\n    pointer-events: auto;\n  }"
	if !strings.Contains(glass, wantCiteSel) {
		t.Fatalf("missing .cite-suggest:not([hidden]) pointer-events: auto rule")
	}

	// Ensure old closed allowlist is gone.
	if strings.Contains(glass, "#v-collie #super-composer > :is(.cbox, .pending-wrap, .super-jump)") {
		t.Fatalf("old closed allowlist for #super-composer direct children should be replaced")
	}

	// Confirm the excluded built-in elements still declare pointer-events: none when closed/hidden.
	for _, tc := range []struct {
		file string
		want string
	}{
		{"00-tokens-layout.css", ".file-picker-input"},
		{"01b-selection-bubbles-sys.css", ".sel-quote-bar"},
		{"01c3-undo-grounding-plugins.css", ".chat-undo-bar"},
	} {
		raw, err := os.ReadFile(filepath.Join("css", tc.file))
		if err != nil {
			t.Fatalf("read css/%s: %v", tc.file, err)
		}
		foundNone := false
		for _, d := range parseCSSDecls(tc.file, string(raw)) {
			for _, part := range strings.Split(d.selector, ",") {
				if normalizeCSSWhitespace(part) == tc.want && d.prop == "pointer-events" && d.val == "none" {
					foundNone = true
				}
			}
		}
		if !foundNone {
			t.Errorf("css/%s: expected %s { pointer-events: none; }", tc.file, tc.want)
		}
	}

	// Confirm reduced-transparency and forced-colors fallbacks still restore pointer-events: auto.
	if strings.Count(glass, "pointer-events: auto;") < 3 {
		t.Fatalf("expected pointer-events: auto in Liquid Glass child rule plus reduced-transparency and forced-colors fallbacks")
	}
}
