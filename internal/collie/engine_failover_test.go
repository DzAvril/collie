package collie

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestEngineFailureClassificationAllFiveClasses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		msg            string
		wantClass      string
		wantRouterCode string
		wantRetryable  bool
		wantRateLimit  bool
		wantBlocked    bool
		wantTodayKind  string
	}{
		{
			name:           "429 rate limit",
			msg:            "API Error: 429 Too Many Requests (RateLimitExceeded)",
			wantClass:      engineFailRateLimit,
			wantRouterCode: "rate",
			wantRetryable:  true,
			wantRateLimit:  true,
			wantTodayKind:  "rate_limit",
		},
		{
			name:           "529 overloaded",
			msg:            "API Error: 529 Overloaded (overloaded_error)",
			wantClass:      engineFailOverloaded,
			wantRouterCode: "overloaded",
			wantRetryable:  true,
			wantTodayKind:  "overloaded",
		},
		{
			name:           "402 hard quota exhausted",
			msg:            `API Error: 402 {"type":"error","error":{"type":"budget_error","message":"Budget exhausted"}}`,
			wantClass:      engineFailQuota,
			wantRouterCode: "quota",
			wantRetryable:  false,
			wantTodayKind:  "quota",
		},
		{
			name:           "model safety refusal",
			msg:            "Response stopped by safety classifier (stop_reason: refusal)",
			wantClass:      engineFailRefusal,
			wantRouterCode: "refusal",
			wantRetryable:  false,
			wantBlocked:    true,
			wantTodayKind:  "refusal",
		},
		{
			name:           "stream cut mid-response",
			msg:            "API Error: Server error mid-response. The response above may be incomplete.",
			wantClass:      engineFailStreamCut,
			wantRouterCode: "stream_cut",
			wantRetryable:  true,
			wantTodayKind:  "stream_cut",
		},
		{
			name:           "stream cut explicit EOF",
			msg:            "upstream stream error: unexpected EOF while reading response stream",
			wantClass:      engineFailStreamCut,
			wantRouterCode: "stream_cut",
			wantRetryable:  true,
			wantTodayKind:  "stream_cut",
		},
		{
			name:           "streamCut token",
			msg:            "Error: streamCut interrupted response before completion",
			wantClass:      engineFailStreamCut,
			wantRouterCode: "stream_cut",
			wantRetryable:  true,
			wantTodayKind:  "stream_cut",
		},
		{
			name:           "plain non-provider exit status",
			msg:            "exit status 1",
			wantClass:      "",
			wantRouterCode: "unknown",
			wantRetryable:  false,
			wantTodayKind:  "unknown",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := classifyEngineFailureKind(tc.msg); got != tc.wantClass {
				t.Fatalf("classifyEngineFailureKind(%q) = %q, want %q", tc.msg, got, tc.wantClass)
			}
			wa := classifyWorkerAPIError(tc.msg)
			if wa.Kind != tc.wantClass || wa.Retryable != tc.wantRetryable || wa.RateLimit != tc.wantRateLimit || wa.ContentBlocked != tc.wantBlocked {
				t.Fatalf("classifyWorkerAPIError(%q) = %+v, want kind=%q retryable=%v rateLimit=%v blocked=%v",
					tc.msg, wa, tc.wantClass, tc.wantRetryable, tc.wantRateLimit, tc.wantBlocked)
			}
			rv := classifyRouterError("claude", tc.msg, 1)
			if rv.Code != tc.wantRouterCode || rv.FailureClass != tc.wantClass {
				t.Fatalf("classifyRouterError(%q) = code:%q class:%q, want code:%q class:%q",
					tc.msg, rv.Code, rv.FailureClass, tc.wantRouterCode, tc.wantClass)
			}
			if got := workerDisplayErrorKind(workerStatusError, tc.msg); got != tc.wantClass {
				t.Fatalf("workerDisplayErrorKind(error, %q) = %q, want %q", tc.msg, got, tc.wantClass)
			}
			if got := workerDisplayErrorKind(workerStatusRetrying, tc.msg); got != tc.wantClass {
				t.Fatalf("workerDisplayErrorKind(retrying, %q) = %q, want %q", tc.msg, got, tc.wantClass)
			}
			if got := workerDisplayErrorKind(workerStatusIdle, tc.msg); got != "" {
				t.Fatalf("workerDisplayErrorKind(idle, %q) = %q, want empty", tc.msg, got)
			}
			tk, _ := todayFriendlyError(tc.msg)
			if tk != tc.wantTodayKind {
				t.Fatalf("todayFriendlyError(%q) kind = %q, want %q", tc.msg, tk, tc.wantTodayKind)
			}
		})
	}
}

func TestWorkerFailureTriggerStructuredMetaAndDisplayKind(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name             string
		errMsg           string
		wantDisplayKind  string
		wantTriggerClass string
		wantTriggerKind  string
		wantNonRetryable string
	}{
		{
			name:             "429 rate limit",
			errMsg:           "exceeded retry limit, last status: 429 Too Many Requests",
			wantDisplayKind:  engineFailRateLimit,
			wantTriggerClass: engineFailRateLimit,
			wantTriggerKind:  engineFailRateLimit,
		},
		{
			name:             "529 overloaded",
			errMsg:           "API Error: 529 Overloaded",
			wantDisplayKind:  engineFailOverloaded,
			wantTriggerClass: engineFailOverloaded,
			wantTriggerKind:  engineFailOverloaded,
		},
		{
			name:             "402 quota exhausted",
			errMsg:           "API Error: 402 Payment Required (Budget exhausted)",
			wantDisplayKind:  engineFailQuota,
			wantTriggerClass: engineFailQuota,
			wantTriggerKind:  "quota_exhausted",
			wantNonRetryable: "true",
		},
		{
			name:             "refusal",
			errMsg:           "Output blocked by content filtering policy",
			wantDisplayKind:  engineFailRefusal,
			wantTriggerClass: engineFailRefusal,
			wantTriggerKind:  engineFailRefusal,
			wantNonRetryable: "true",
		},
		{
			name:             "stream_cut",
			errMsg:           "upstream stream error: unexpected EOF",
			wantDisplayKind:  engineFailStreamCut,
			wantTriggerClass: engineFailStreamCut,
			wantTriggerKind:  engineFailStreamCut,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, sp, _, _ := newQuotaFallbackTestEnv(t, "❯ ")
			w := &Worker{
				ID:        "w_1",
				Name:      "wk-fail",
				Kind:      "claude",
				Cwd:       "/tmp/repo",
				Task:      "run task",
				Thread:    mainThread,
				CreatedBy: routerName,
				CreatedAt: sp.now().Add(-time.Minute),
				Status:    workerStatusWorking,
				PaneID:    "w9:p9",
			}
			sp.mu.Lock()
			sp.st.Workers[w.Name] = w
			ok := sp.failWorkerAPIErrorLocked(w, tc.errMsg, "", 2)
			var trig *Trigger
			if len(sp.st.Triggers) > 0 {
				cp := *sp.st.Triggers[len(sp.st.Triggers)-1]
				trig = &cp
			}
			sp.mu.Unlock()
			if !ok {
				t.Fatalf("failWorkerAPIErrorLocked returned false")
			}
			if trig == nil {
				t.Fatalf("expected worker error trigger")
			}
			if trig.Meta["failure_class"] != tc.wantTriggerClass {
				t.Fatalf("trigger meta failure_class = %q, want %q (meta=%+v)", trig.Meta["failure_class"], tc.wantTriggerClass, trig.Meta)
			}
			if trig.Meta["error_kind"] != tc.wantTriggerKind {
				t.Fatalf("trigger meta error_kind = %q, want %q (meta=%+v)", trig.Meta["error_kind"], tc.wantTriggerKind, trig.Meta)
			}
			if trig.Meta["engine"] != "claude" {
				t.Fatalf("trigger meta engine = %q, want claude", trig.Meta["engine"])
			}
			if tc.wantNonRetryable != "" && trig.Meta["non_retryable"] != tc.wantNonRetryable {
				t.Fatalf("trigger meta non_retryable = %q, want %q", trig.Meta["non_retryable"], tc.wantNonRetryable)
			}
			sv := srv.superStateWithLive(nil)
			var found *Worker
			for _, item := range sv.Workers {
				if item != nil && item.Name == w.Name {
					found = item
					break
				}
			}
			if found == nil || found.Status != workerStatusError || found.ErrorKind != tc.wantDisplayKind {
				t.Fatalf("superState worker = %+v, want status=error error_kind=%q", found, tc.wantDisplayKind)
			}
		})
	}
}

func TestRouterAuditableFailureFallbackPolicyAndAntiLoop(t *testing.T) {
	t.Parallel()

	t.Run("default policy surfaces structured 529 error without unexpected auto-switch", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, strings.Join([]string{
			"[collie] 1 new event:",
			"#t1 · chat",
			"  status check",
			"⚠ API Error: 529 Overloaded (overloaded_error)",
			"❯ ",
		}, "\n"))
		sp.mu.Lock()
		sp.st.Settings.RouterKind = "claude"
		sp.st.Settings.RouterModel = "opus"
		sp.st.Settings.RouterFallbackKind = "codex"
		sp.st.Settings.RouterFallbackModel = "gpt-5.4"
		// RouterFallbackOn intentionally empty (defaults to quota + refusal only).
		sp.routerRetryWaits = []time.Duration{time.Millisecond}
		sp.routerRetries = 1 // already exhausted bounded retries
		tr := sp.ingestLocked("chat", mainThread, "you", "status check", "", "e1", "")
		sp.routerAskedAt = time.Now().Add(-10 * time.Second)
		sp.routerAskedChat = true
		sp.routerTurnTriggers = []string{tr.ID}
		sp.mu.Unlock()

		sp.routerSettled(context.Background(), mock.panes[0].paneID)

		sp.mu.Lock()
		rErr := sp.routerErr
		fb := sp.routerFallbackLocked().clone()
		sp.mu.Unlock()

		if fb != nil && fb.Active {
			t.Fatalf("default policy must not auto-switch on 529 overloaded: %+v", fb)
		}
		if rErr == nil || rErr.Code != "overloaded" || rErr.FailureClass != engineFailOverloaded {
			t.Fatalf("routerErr = %+v, want code=overloaded failure_class=overloaded", rErr)
		}
		_ = srv
	})

	t.Run("explicit fallback_on triggers auditable cold-switch and prevents loop", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name      string
			screenErr string
			wantClass string
		}{
			{"529 overloaded", "⚠ API Error: 529 Overloaded", engineFailOverloaded},
			{"429 rate_limit", "⚠ API Error: 429 Too Many Requests", engineFailRateLimit},
			{"stream_cut EOF", "⚠ upstream stream error: unexpected EOF", engineFailStreamCut},
		} {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				srv, sp, mock, _ := newQuotaFallbackTestEnv(t, strings.Join([]string{
					"[collie] 1 new event:",
					"#t1 · chat",
					"  hello",
					tc.screenErr,
					"❯ ",
				}, "\n"))
				sp.mu.Lock()
				sp.st.Settings.RouterKind = "claude"
				sp.st.Settings.RouterModel = "opus"
				sp.st.Settings.RouterFallbackKind = "codex"
				sp.st.Settings.RouterFallbackModel = "gpt-5.4"
				sp.st.Settings.RouterFallbackOn = []string{"overloaded", "rate_limit", "stream_cut"}
				sp.routerRetryWaits = []time.Duration{time.Millisecond}
				sp.routerRetries = 1 // bounded retries exhausted
				tr := sp.ingestLocked("chat", mainThread, "you", "hello", "", "e1", "")
				tr.Status = "delivered"
				sp.routerAskedAt = time.Now().Add(-10 * time.Second)
				sp.routerAskedChat = true
				sp.routerTurnTriggers = []string{tr.ID}
				sp.mu.Unlock()

				sp.routerSettled(context.Background(), mock.panes[0].paneID)

				sp.mu.Lock()
				fb := sp.routerFallbackLocked().clone()
				trigStatus := sp.st.trigger(tr.ID).Status
				prevUnflushed := sp.routerPrevUnflushed
				var auditEntry *Entry
				if fb != nil && fb.AuditEventID != "" {
					auditEntry = sp.findEntryLocked(fb.AuditEventID)
				}
				sp.mu.Unlock()

				if fb == nil || !fb.Active || !fb.AutoSwitchUsed {
					t.Fatalf("expected active auditable fallback after %s, got %+v", tc.name, fb)
				}
				if fb.ToKind != "codex" || fb.ToModel != "gpt-5.4" {
					t.Fatalf("fallback target = %s/%s, want codex/gpt-5.4", fb.ToKind, fb.ToModel)
				}
				if fb.TriggerClass != tc.wantClass {
					t.Fatalf("fallback trigger_class = %q, want %q", fb.TriggerClass, tc.wantClass)
				}
				if fb.FromBoundary != engineBoundaryBuiltin || fb.ToBoundary != engineBoundaryBuiltin {
					t.Fatalf("fallback boundaries = %q -> %q, want builtin -> builtin", fb.FromBoundary, fb.ToBoundary)
				}
				if auditEntry == nil || auditEntry.Role != "event" {
					t.Fatalf("expected auditable event entry for AuditEventID=%q, got %+v", fb.AuditEventID, auditEntry)
				}
				if trigStatus != "queued" {
					t.Fatalf("blocked trigger status = %q, want queued", trigStatus)
				}
				if prevUnflushed == nil || prevUnflushed.Reason != routerUnflushedReasonFailureSwitch || !prevUnflushed.usesTranscriptTail() {
					t.Fatalf("prevUnflushed = %+v, want reason=%s with usesTranscriptTail=true", prevUnflushed, routerUnflushedReasonFailureSwitch)
				}

				sv := srv.superStateWithLive(nil)
				if !sv.Router.FallbackActive || sv.Router.FallbackReason != tc.wantClass {
					t.Fatalf("superView.Router fallback = active:%v reason:%q, want true/%q",
						sv.Router.FallbackActive, sv.Router.FallbackReason, tc.wantClass)
				}

				// Anti-loop: a second failure while fallback is already active must NOT
				// trigger another auto-switch or enter an infinite retry loop.
				sp.mu.Lock()
				sp.routerLaunching = false
				sp.routerRetries = 1
				sp.routerAskedAt = time.Now().Add(-10 * time.Second)
				sp.routerAskedChat = true
				sp.mu.Unlock()

				if switchedAgain := sp.tryAutoFailureFallback(context.Background(), mock.panes[0].paneID, tc.wantClass, tc.screenErr, nil, 1); switchedAgain {
					t.Fatalf("second auto-switch must be rejected to prevent loop")
				}
			})
		}
	})
}

func TestRouterColdSwitchBlocksCrossBoundaryAutoFallback(t *testing.T) {
	t.Parallel()

	t.Run("builtin engine refuses silent cold-switch to custom command override", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, strings.Join([]string{
			"[collie] 1 new event:",
			"#t1 · chat",
			"  hello",
			"⚠ API Error: 402 Payment Required (Budget exhausted)",
			"❯ ",
		}, "\n"))
		sp.mu.Lock()
		sp.st.Settings.RouterKind = "claude"
		sp.st.Settings.RouterModel = "opus"
		sp.st.Settings.RouterFallbackKind = "codex"
		sp.st.Settings.RouterFallbackModel = "gpt-5.4"
		// Override codex with a custom private gateway launcher -> crosses builtin -> custom boundary.
		sp.st.Settings.EngineOverrides = map[string]EngineLaunchOverride{
			"codex": {Command: "/opt/custom/codex-gateway"},
		}
		sp.routerAskedAt = time.Now().Add(-10 * time.Second)
		sp.routerAskedChat = true
		sp.mu.Unlock()

		ok, fromB, toB := srv.canAutoColdSwitchBoundary("claude", "codex", sp.st.Settings.EngineOverrides)
		if ok || fromB != engineBoundaryBuiltin || toB != engineBoundaryCustom {
			t.Fatalf("canAutoColdSwitchBoundary = (%v, %q, %q), want (false, builtin, custom)", ok, fromB, toB)
		}

		sp.routerSettled(context.Background(), mock.panes[0].paneID)

		sp.mu.Lock()
		fb := sp.routerFallbackLocked().clone()
		sp.mu.Unlock()
		if fb != nil && fb.Active {
			t.Fatalf("cross-boundary quota auto-switch must be blocked; got active fallback %+v", fb)
		}
	})

	t.Run("builtin engine refuses silent cold-switch to standalone local plugin on failure", func(t *testing.T) {
		t.Parallel()
		srv, sp, mock, _ := newQuotaFallbackTestEnv(t, "❯ ")
		sp.mu.Lock()
		sp.st.Settings.RouterKind = "claude"
		sp.st.Settings.RouterFallbackKind = "private-wrapper"
		sp.st.Settings.RouterFallbackOn = []string{"overloaded", "rate_limit", "stream_cut", "quota", "refusal"}
		sp.mu.Unlock()

		ok, fromB, toB := srv.canAutoColdSwitchBoundary("claude", "private-wrapper", nil)
		if ok || fromB != engineBoundaryBuiltin || toB != engineBoundaryCustom {
			t.Fatalf("canAutoColdSwitchBoundary(builtin -> plugin) = (%v, %q, %q), want (false, builtin, custom)", ok, fromB, toB)
		}
		if switched := sp.tryAutoFailureFallback(context.Background(), mock.panes[0].paneID, engineFailOverloaded, "API Error: 529 Overloaded", nil, 3); switched {
			t.Fatalf("tryAutoFailureFallback must refuse cross-boundary builtin -> custom plugin switch")
		}
	})

	t.Run("same boundary custom -> custom and builtin -> builtin permitted", func(t *testing.T) {
		t.Parallel()
		srv, _, _, _ := newQuotaFallbackTestEnv(t, "❯ ")
		overrides := map[string]EngineLaunchOverride{
			"claude": {Command: "/opt/custom/claude-gw"},
			"codex":  {Command: "/opt/custom/codex-gw"},
		}
		if ok, fb, tb := srv.canAutoColdSwitchBoundary("claude", "codex", overrides); !ok || fb != engineBoundaryCustom || tb != engineBoundaryCustom {
			t.Fatalf("custom -> custom = (%v, %q, %q), want (true, custom, custom)", ok, fb, tb)
		}
		if ok, fb, tb := srv.canAutoColdSwitchBoundary("claude", "codex", nil); !ok || fb != engineBoundaryBuiltin || tb != engineBoundaryBuiltin {
			t.Fatalf("builtin -> builtin = (%v, %q, %q), want (true, builtin, builtin)", ok, fb, tb)
		}
	})
}

func TestSettingsRouterFallbackOnNormalizationAndPersistence(t *testing.T) {
	t.Parallel()
	hub := newTestPeerHub(t, "fb-policy")
	hub.srv.engineLookup = func(bin string) string { return "/usr/local/bin/" + bin }

	r, raw := hub.doOwner("PATCH", "/api/super/settings", map[string]any{
		"router_fallback_kind":  "codex",
		"router_fallback_model": "gpt-5.4",
		"router_fallback_on":    []string{"429", "529", "EOF", "quota", "refusal", "rate_limit", "bogus_value"},
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("PATCH settings status=%d body=%s", r.StatusCode, raw)
	}
	var out struct {
		Settings Settings `json:"settings"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	want := []string{"rate_limit", "overloaded", "stream_cut", "quota", "refusal"}
	if len(out.Settings.RouterFallbackOn) != len(want) {
		t.Fatalf("router_fallback_on = %v, want %v", out.Settings.RouterFallbackOn, want)
	}
	for i := range want {
		if out.Settings.RouterFallbackOn[i] != want[i] {
			t.Fatalf("router_fallback_on[%d] = %q, want %q (all=%v)", i, out.Settings.RouterFallbackOn[i], want[i], out.Settings.RouterFallbackOn)
		}
	}
}
