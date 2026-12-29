package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMobileThinkingPendingClearance verifies that when mobile #pending-wrap
// floats above #super-composer (position: absolute; bottom: calc(100% + 4px)),
// .viewer.chatbg consumes --mob-pend-clearance in both --super-tail-clearance
// (including reduced-transparency and forced-colors fallbacks) and
// scroll-padding-bottom so the thinking row (#super-working) and last message
// stay fully visible above the pending bar and floating composer.
func TestMobileThinkingPendingClearance(t *testing.T) {
	t.Parallel()

	rawCSS, err := rawFS.ReadFile("css/01d-mobile-nav.css")
	if err != nil {
		t.Fatalf("read web/css/01d-mobile-nav.css: %v", err)
	}
	css := string(rawCSS)

	const wantDef = "#v-collie.is-mob-home-bar.has-mob-pending > .viewer.chatbg { --mob-pend-clearance: 44px; }"
	if !strings.Contains(css, wantDef) {
		t.Fatalf("01d-mobile-nav.css missing %q", wantDef)
	}
	const wantTail = "--super-tail-clearance: calc(var(--super-comp-h, 102px) + var(--mob-pend-clearance, 0px) + 20px);"
	if !strings.Contains(css, wantTail) {
		t.Fatalf("01d-mobile-nav.css --super-tail-clearance must include var(--mob-pend-clearance, 0px)")
	}
	const wantScrollPad = "scroll-padding-bottom: calc(var(--super-comp-h, 102px) + var(--mob-pend-clearance, 0px) + 30px);"
	if !strings.Contains(css, wantScrollPad) {
		t.Fatalf("01d-mobile-nav.css .viewer.chatbg scroll-padding-bottom must include var(--mob-pend-clearance, 0px)")
	}
	if n := strings.Count(css, "--super-tail-clearance: calc(var(--mob-pend-clearance, 0px) + 10px);"); n < 2 {
		t.Fatalf("01d-mobile-nav.css must keep --mob-pend-clearance in both reduced-transparency and forced-colors fallbacks (got %d)", n)
	}

	rawPQ, err := rawFS.ReadFile("js/06a-pending-queue.js")
	if err != nil {
		t.Fatalf("read web/js/06a-pending-queue.js: %v", err)
	}
	pq := string(rawPQ)
	for _, needle := range []string{
		`const hadMobPending = !!colEl?.classList?.contains?.("has-mob-pending");`,
		`ScrollController.canFollowContentBottom()`,
		`ScrollController.restoreGeometry(sc, { atBottom: true });`,
	} {
		if !strings.Contains(pq, needle) {
			t.Fatalf("06a-pending-queue.js missing %q", needle)
		}
	}

	demoCSS, err := os.ReadFile(filepath.Join("..", "docs", "demo", "app.css"))
	if err != nil {
		t.Fatalf("read docs/demo/app.css: %v", err)
	}
	if !strings.Contains(string(demoCSS), wantTail) || !strings.Contains(string(demoCSS), wantScrollPad) {
		t.Fatalf("docs/demo/app.css is out of sync; run sh scripts/demo.sh")
	}
}
