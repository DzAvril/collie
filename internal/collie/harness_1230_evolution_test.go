package collie

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type roundTripFunc1230 func(*http.Request) (*http.Response, error)

func (f roundTripFunc1230) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type lockedBufWriteCloser1230 struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w *lockedBufWriteCloser1230) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *lockedBufWriteCloser1230) Close() error { return nil }

type errWriteCloser1230 struct {
	err error
}

func (w *errWriteCloser1230) Write([]byte) (int, error) { return 0, w.err }
func (w *errWriteCloser1230) Close() error              { return nil }

// ---------------------------------------------------------------------------
// Item 1: ACP session/cancel closure + stopWorker error ACP & plugin Codex
// ---------------------------------------------------------------------------

func TestHarness1230ACPBridgeSessionCancelClosure(t *testing.T) {
	t.Parallel()

	t.Run("transport_error_in_executePrompt_sends_session_cancel_without_blocking", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		wirePath := filepath.Join(dir, "wire.log")
		mockBin := filepath.Join(dir, "mock-acp-err-cancel")
		const script = `#!/usr/bin/env python3
import json, sys

wire_path = sys.argv[1]
def log(line):
    with open(wire_path, "a") as f:
        f.write(line + "\n")

def send(obj):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", **obj}) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    mid = msg.get("id")
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        log("initialize")
        send({"id": mid, "result": {"protocolVersion": 1, "agentCapabilities": {"sessionCapabilities": {"close": {}}}}})
    elif method == "session/new":
        log("session/new")
        send({"id": mid, "result": {"sessionId": "sid-err-1"}})
    elif method == "session/prompt":
        text = params["prompt"][0]["text"]
        log("prompt:" + text)
        if text == "fail-once":
            send({"id": mid, "error": {"code": -32603, "message": "upstream stream cut"}})
        else:
            send({"method": "session/update", "params": {"sessionId": "sid-err-1", "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "recovered"}}}})
            send({"id": mid, "result": {"stopReason": "end_turn"}})
    elif method == "session/cancel":
        assert "id" not in msg, f"session/cancel must be a notification without id: {msg}"
        log("cancel:" + params.get("sessionId", ""))
    elif method == "session/close":
        log("close:" + params.get("sessionId", ""))
        send({"id": mid, "result": {}})
`
		if err := os.WriteFile(mockBin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		pr, pw := io.Pipe()
		var out bytes.Buffer
		b := &acpBridge{
			provider: &pluginProvider{spec: &AgentPluginSpec{
				ID: "mock-acp-err", Label: "Mock ACP Err", Protocol: "acp",
				Command: mockBin, Args: []string{wirePath},
			}},
			cfg:                 acpBridgeConfig{Cwd: dir, CollieHome: dir, Bin: mockBin, Bypass: true},
			transcriptDir:       filepath.Join(dir, "tx"),
			stdin:               pr,
			stdout:              &out,
			stderr:              &out,
			cancelNotifyTimeout: 300 * time.Millisecond,
		}
		readOut := func() string { b.outMu.Lock(); defer b.outMu.Unlock(); return out.String() }
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- b.run(ctx) }()

		waitFor := func(pred func() bool, desc string) {
			t.Helper()
			deadline := time.Now().Add(4 * time.Second)
			for time.Now().Before(deadline) {
				if pred() {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("timed out waiting for %s\noutput:\n%s", desc, readOut())
		}

		waitFor(func() bool { return strings.Contains(readOut(), "❯ ") }, "initial banner")
		_, _ = io.WriteString(pw, "fail-once\r")
		waitFor(func() bool { return strings.Contains(readOut(), "upstream stream cut") }, "transport error")
		waitFor(func() bool {
			raw, _ := os.ReadFile(wirePath)
			return strings.Contains(string(raw), "cancel:sid-err-1")
		}, "async session/cancel after executePrompt transport error")

		// Next turn completes with normal stopReason; shutdown must NOT emit a duplicate session/cancel.
		_, _ = io.WriteString(pw, "succeed-next\r")
		waitFor(func() bool { return strings.Contains(readOut(), "recovered") && strings.HasSuffix(readOut(), "❯ ") }, "recovered turn")
		_ = pw.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("bridge exited with error: %v\n%s", err, readOut())
			}
		case <-time.After(4 * time.Second):
			t.Fatal("bridge did not exit cleanly after EOF")
		}
		rawWire, err := os.ReadFile(wirePath)
		if err != nil {
			t.Fatal(err)
		}
		wire := string(rawWire)
		if got := strings.Count(wire, "cancel:sid-err-1"); got != 1 {
			t.Fatalf("expected exactly 1 session/cancel after transport error (and 0 after normal end_turn), got %d\nwire:\n%s", got, wire)
		}
		if !strings.Contains(wire, "close:sid-err-1") {
			t.Fatalf("expected session/close on clean shutdown\nwire:\n%s", wire)
		}
	})

	t.Run("cleanup_sends_session_cancel_before_close_on_in_flight_prompt_shutdown", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		wirePath := filepath.Join(dir, "wire.log")
		mockBin := filepath.Join(dir, "mock-acp-inflight")
		const script = `#!/usr/bin/env python3
import json, sys

wire_path = sys.argv[1]
def log(line):
    with open(wire_path, "a") as f:
        f.write(line + "\n")

def send(obj):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", **obj}) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    mid = msg.get("id")
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        log("initialize")
        send({"id": mid, "result": {"protocolVersion": 1, "agentCapabilities": {"sessionCapabilities": {"close": {}}}}})
    elif method == "session/new":
        log("session/new")
        send({"id": mid, "result": {"sessionId": "sid-inflight-1"}})
    elif method == "session/prompt":
        log("prompt")
        # Stream partial chunk and keep the prompt open without returning stopReason.
        send({"method": "session/update", "params": {"sessionId": "sid-inflight-1", "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "streaming..."}}}})
    elif method == "session/cancel":
        assert "id" not in msg, f"session/cancel must be a notification: {msg}"
        log("cancel:" + params.get("sessionId", ""))
    elif method == "session/close":
        log("close:" + params.get("sessionId", ""))
        send({"id": mid, "result": {}})
`
		if err := os.WriteFile(mockBin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		pr, pw := io.Pipe()
		var out bytes.Buffer
		b := &acpBridge{
			provider: &pluginProvider{spec: &AgentPluginSpec{
				ID: "mock-acp-inflight", Label: "Mock ACP Inflight", Protocol: "acp",
				Command: mockBin, Args: []string{wirePath},
			}},
			cfg:                 acpBridgeConfig{Cwd: dir, CollieHome: dir, Bin: mockBin, Bypass: true},
			transcriptDir:       filepath.Join(dir, "tx"),
			stdin:               pr,
			stdout:              &out,
			stderr:              &out,
			cancelNotifyTimeout: 300 * time.Millisecond,
		}
		readOut := func() string { b.outMu.Lock(); defer b.outMu.Unlock(); return out.String() }
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- b.run(ctx) }()

		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) && !strings.Contains(readOut(), "❯ ") {
			time.Sleep(15 * time.Millisecond)
		}
		_, _ = io.WriteString(pw, "stay open\r")
		for time.Now().Before(deadline) && !strings.Contains(readOut(), "streaming...") {
			time.Sleep(15 * time.Millisecond)
		}
		// Simulate external bridge shutdown (SIGTERM/SIGHUP/workspace.close) while prompt is in flight.
		cancel()
		_ = pw.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("expected clean exit on ctx cancel, got err=%v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("bridge hung during cleanup of in-flight prompt")
		}
		rawWire, err := os.ReadFile(wirePath)
		if err != nil {
			t.Fatal(err)
		}
		wire := string(rawWire)
		cancelIdx := strings.Index(wire, "cancel:sid-inflight-1")
		closeIdx := strings.Index(wire, "close:sid-inflight-1")
		if cancelIdx < 0 {
			t.Fatalf("cleanup() did not emit session/cancel before teardown\nwire:\n%s", wire)
		}
		if closeIdx < 0 || cancelIdx >= closeIdx {
			t.Fatalf("expected session/cancel strictly before session/close\nwire:\n%s", wire)
		}
	})

	t.Run("cleanup_bounded_cancel_unblocks_on_wedged_pipe", func(t *testing.T) {
		t.Parallel()
		// io.Pipe without a reader blocks Write forever until Close is called.
		pr, pw := io.Pipe()
		defer pr.Close()
		b := &acpBridge{
			acpIn:               pw,
			unsettledSessionID:  "sid-wedged",
			unsettledTurnSeq:    1,
			cancelNotifyTimeout: 80 * time.Millisecond,
		}
		start := time.Now()
		pipeClosed := b.cancelUnsettledForCleanup(false)
		elapsed := time.Since(start)
		if !pipeClosed {
			t.Fatal("expected pipeClosed=true when cancel write timed out on wedged pipe")
		}
		if elapsed < 60*time.Millisecond || elapsed > 1500*time.Millisecond {
			t.Fatalf("bounded cleanup cancel elapsed=%v, want shortly after 80ms", elapsed)
		}
		// Subsequent write must fail because acpIn was closed to release the blocked writer.
		if _, err := pw.Write([]byte("x")); err == nil {
			t.Fatal("expected acpIn to be closed after timeout")
		}
	})

	t.Run("abnormal_stopReason_error_retains_unsettled_session_for_cleanup_and_esc", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		wirePath := filepath.Join(dir, "wire.log")
		mockBin := filepath.Join(dir, "mock-acp-stop-err")
		const script = `#!/usr/bin/env python3
import json, sys

wire_path = sys.argv[1]
def log(line):
    with open(wire_path, "a") as f:
        f.write(line + "\n")

def send(obj):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", **obj}) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    mid = msg.get("id")
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        send({"id": mid, "result": {"protocolVersion": 1, "agentCapabilities": {}}})
    elif method == "session/new":
        send({"id": mid, "result": {"sessionId": "sid-stoperr-1"}})
    elif method == "session/prompt":
        log("prompt")
        send({"id": mid, "result": {"stopReason": "error"}})
    elif method == "session/cancel":
        log("cancel:" + params.get("sessionId", ""))
`
		if err := os.WriteFile(mockBin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		pr, pw := io.Pipe()
		var out bytes.Buffer
		b := &acpBridge{
			provider: &pluginProvider{spec: &AgentPluginSpec{
				ID: "mock-acp-stoperr", Label: "Mock ACP StopErr", Protocol: "acp",
				Command: mockBin, Args: []string{wirePath},
			}},
			cfg:                 acpBridgeConfig{Cwd: dir, CollieHome: dir, Bin: mockBin, Bypass: true},
			transcriptDir:       filepath.Join(dir, "tx"),
			stdin:               pr,
			stdout:              &out,
			stderr:              &out,
			cancelNotifyTimeout: 300 * time.Millisecond,
		}
		readOut := func() string { b.outMu.Lock(); defer b.outMu.Unlock(); return out.String() }
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- b.run(ctx) }()

		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) && !strings.Contains(readOut(), "❯ ") {
			time.Sleep(15 * time.Millisecond)
		}
		_, _ = io.WriteString(pw, "err-stop\r")
		for time.Now().Before(deadline) {
			raw, _ := os.ReadFile(wirePath)
			if strings.Contains(string(raw), "prompt") && strings.Count(readOut(), "❯ ") >= 2 {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		// Ctrl-C while idle after abnormal stopReason exits cleanly and cleanup() sends session/cancel.
		_, _ = pw.Write([]byte{0x03})
		_ = pw.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("unexpected error on Ctrl-C exit: %v", err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("bridge did not exit on Ctrl-C after error stopReason")
		}
		rawWire, err := os.ReadFile(wirePath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(rawWire), "cancel:sid-stoperr-1") {
			t.Fatalf("expected cleanup session/cancel after abnormal stopReason=error, wire:\n%s", string(rawWire))
		}
	})

	t.Run("idle_esc_followed_by_turn2_preserves_wire_order_and_deduplicates_double_esc", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		wirePath := filepath.Join(dir, "wire.log")
		mockBin := filepath.Join(dir, "mock-acp-idle-esc-order")
		const script = `#!/usr/bin/env python3
import json, sys

wire_path = sys.argv[1]
def log(line):
    with open(wire_path, "a") as f:
        f.write(line + "\n")

def send(obj):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", **obj}) + "\n")
    sys.stdout.flush()

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    mid = msg.get("id")
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        send({"id": mid, "result": {"protocolVersion": 1, "agentCapabilities": {}}})
    elif method == "session/new":
        send({"id": mid, "result": {"sessionId": "sid-order-1"}})
    elif method == "session/prompt":
        text = params["prompt"][0]["text"]
        log("prompt:" + text)
        if text == "turn1":
            send({"id": mid, "result": {"stopReason": "error"}})
        else:
            send({"method": "session/update", "params": {"sessionId": "sid-order-1", "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "turn2-ok"}}}})
            send({"id": mid, "result": {"stopReason": "end_turn"}})
    elif method == "session/cancel":
        log("cancel:" + params.get("sessionId", ""))
`
		if err := os.WriteFile(mockBin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		pr, pw := io.Pipe()
		var out bytes.Buffer
		b := &acpBridge{
			provider: &pluginProvider{spec: &AgentPluginSpec{
				ID: "mock-acp-order", Label: "Mock ACP Order", Protocol: "acp",
				Command: mockBin, Args: []string{wirePath},
			}},
			cfg:                 acpBridgeConfig{Cwd: dir, CollieHome: dir, Bin: mockBin, Bypass: true},
			transcriptDir:       filepath.Join(dir, "tx"),
			stdin:               pr,
			stdout:              &out,
			stderr:              &out,
			cancelNotifyTimeout: 300 * time.Millisecond,
		}
		readOut := func() string { b.outMu.Lock(); defer b.outMu.Unlock(); return out.String() }
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- b.run(ctx) }()

		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) && !strings.Contains(readOut(), "❯ ") {
			time.Sleep(15 * time.Millisecond)
		}
		_, _ = io.WriteString(pw, "turn1\r")
		for time.Now().Before(deadline) && strings.Count(readOut(), "❯ ") < 2 {
			time.Sleep(15 * time.Millisecond)
		}
		// Send double idle Esc followed immediately by Turn 2 prompt.
		// Because idle Esc waits synchronously for sendCancelBounded, cancel
		// must be emitted once and strictly before prompt:turn2.
		_, _ = pw.Write([]byte{0x1b})
		time.Sleep(55 * time.Millisecond) // allow parseBridgeInput 40ms standalone-Esc timer
		_, _ = pw.Write([]byte{0x1b})
		time.Sleep(55 * time.Millisecond)
		_, _ = io.WriteString(pw, "turn2\r")
		for time.Now().Before(deadline) && !strings.Contains(readOut(), "turn2-ok") {
			time.Sleep(15 * time.Millisecond)
		}
		_ = pw.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("bridge exited with error: %v\n%s", err, readOut())
			}
		case <-time.After(4 * time.Second):
			t.Fatal("bridge did not exit cleanly")
		}
		rawWire, err := os.ReadFile(wirePath)
		if err != nil {
			t.Fatal(err)
		}
		wire := string(rawWire)
		if got := strings.Count(wire, "cancel:sid-order-1"); got != 1 {
			t.Fatalf("expected exactly 1 session/cancel across double idle Esc, got %d\nwire:\n%s", got, wire)
		}
		cancelIdx := strings.Index(wire, "cancel:sid-order-1")
		turn2Idx := strings.Index(wire, "prompt:turn2")
		if cancelIdx < 0 || turn2Idx < 0 || cancelIdx >= turn2Idx {
			t.Fatalf("expected cancel strictly before prompt:turn2\nwire:\n%s", wire)
		}
	})

	t.Run("timed_out_sendCancelBounded_never_writes_ghost_cancel_into_turn2", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		var bufMu sync.Mutex
		writer := &lockedBufWriteCloser1230{mu: &bufMu, buf: &buf}
		b := &acpBridge{
			acpIn:               writer,
			sessionID:           "sid-ghost",
			turnSeq:             1,
			unsettledSessionID:  "sid-ghost",
			unsettledTurnSeq:    1,
			cancelNotifyTimeout: 40 * time.Millisecond,
		}
		// Hold writeMu so Turn 1's sendCancelBounded times out before acquiring writeMu.
		b.writeMu.Lock()
		timedOut := b.sendCancelBounded("sid-ghost", 1, false)
		if !timedOut {
			b.writeMu.Unlock()
			t.Fatal("expected sendCancelBounded to time out while writeMu is held")
		}
		// Advance to Turn 2 before releasing writeMu (simulating promptLoop starting Turn 2).
		b.stateMu.Lock()
		b.turnSeq = 2
		b.unsettledTurnSeq = 2
		b.working = true
		b.stateMu.Unlock()
		b.writeMu.Unlock()

		// Write Turn 2 prompt and drain the abandoned Turn 1 cancel goroutine.
		if err := b.sendJSON(map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "session/prompt",
			"params":  map[string]any{"sessionId": "sid-ghost", "prompt": []map[string]any{{"type": "text", "text": "turn2"}}},
		}); err != nil {
			t.Fatalf("sendJSON turn2: %v", err)
		}
		b.requestWG.Wait()

		bufMu.Lock()
		gotWire := buf.String()
		bufMu.Unlock()
		if strings.Contains(gotWire, `"session/cancel"`) {
			t.Fatalf("abandoned timed-out Turn 1 cancel must never write ghost session/cancel into Turn 2:\n%s", gotWire)
		}
		if !strings.Contains(gotWire, `"session/prompt"`) {
			t.Fatalf("expected Turn 2 session/prompt on wire:\n%s", gotWire)
		}

		// Also verify sendCancelAsync drops stale Turn 1 working-Esc once Turn 2 starts.
		b.writeMu.Lock()
		b.sendCancelAsync("sid-ghost", 1)
		b.writeMu.Unlock()
		b.requestWG.Wait()
		bufMu.Lock()
		gotWireAfter := buf.String()
		bufMu.Unlock()
		if strings.Contains(gotWireAfter, `"session/cancel"`) {
			t.Fatalf("stale sendCancelAsync for Turn 1 must never cancel Turn 2:\n%s", gotWireAfter)
		}
	})

	t.Run("cleanup_skips_session_close_when_cancel_write_returns_error", func(t *testing.T) {
		t.Parallel()
		errWriter := &errWriteCloser1230{err: os.ErrDeadlineExceeded}
		b := &acpBridge{
			acpIn:               errWriter,
			unsettledSessionID:  "sid-deadline",
			unsettledTurnSeq:    1,
			cancelNotifyTimeout: 300 * time.Millisecond,
		}
		start := time.Now()
		skipClose := b.cancelUnsettledForCleanup(false)
		elapsed := time.Since(start)
		if !skipClose {
			t.Fatal("expected cancelUnsettledForCleanup to return skipClose=true when Write returns os.ErrDeadlineExceeded")
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("write-error cancel should return immediately without waiting for timer, took %v", elapsed)
		}
		b.requestWG.Wait()
	})
}

func TestHarness1230StopWorkerErrorACPAndPluginCodex(t *testing.T) {
	t.Parallel()

	t.Run("error_status_acp_bridge_and_acp_plugin_send_ctrl_c_while_native_skips", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name       string
			kind       string
			pluginSpec *AgentPluginSpec
			status     string
			wantKeys   [][]string
		}{
			{
				name:     "builtin_acp_error_sends_ctrl_c",
				kind:     "cursor",
				status:   workerStatusError,
				wantKeys: [][]string{{"ctrl+c"}},
			},
			{
				name: "standalone_acp_plugin_error_sends_ctrl_c",
				kind: "custom-acp-agent",
				pluginSpec: &AgentPluginSpec{
					ID: "custom-acp-agent", Label: "Custom ACP", Protocol: "acp", Command: "/bin/true",
				},
				status:   workerStatusError,
				wantKeys: [][]string{{"ctrl+c"}},
			},
			{
				name:     "builtin_acp_working_still_sends_esc",
				kind:     "cursor",
				status:   workerStatusWorking,
				wantKeys: [][]string{{"esc"}},
			},
			{
				name:     "native_claude_error_skips_keys",
				kind:     "claude",
				status:   workerStatusError,
				wantKeys: nil,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mock := &stopDrainMockHerdr{
					pane: gcMockPane{
						name: "wk-stop", paneID: "w1:p1", wsID: "w1", kind: tc.kind, status: "idle", cwd: "/tmp/work",
					},
				}
				srv, sp := newStopDrainTestEnv(t, mock)
				stopDrainTimingsMu.Lock()
				stopDrainTimingsOverride[sp] = stopDrainTimings{
					freshWindow: 90 * time.Second,
					maxWait:     10 * time.Millisecond,
					poll:        5 * time.Millisecond,
					idleSettle:  5 * time.Millisecond,
					escSettle:   0,
				}
				stopDrainTimingsMu.Unlock()
				t.Cleanup(func() {
					stopDrainTimingsMu.Lock()
					delete(stopDrainTimingsOverride, sp)
					stopDrainTimingsMu.Unlock()
				})
				if tc.pluginSpec != nil {
					agentsDir := filepath.Join(sp.dir, "agents")
					if err := os.MkdirAll(agentsDir, 0o700); err != nil {
						t.Fatal(err)
					}
					raw, err := json.Marshal(tc.pluginSpec)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(agentsDir, tc.pluginSpec.ID+".json"), raw, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				sp.mu.Lock()
				sp.st.Workers["wk-stop"] = &Worker{
					Name: "wk-stop", Kind: tc.kind, Cwd: "/tmp/work", Thread: mainThread,
					PaneID: "w1:p1", WorkspaceID: "w1", Status: tc.status,
					CreatedBy: routerName, CreatedAt: time.Now().Add(-time.Minute),
				}
				sp.mu.Unlock()

				code, body := srv.stopWorker(context.Background(), "wk-stop", false)
				if code != http.StatusOK {
					t.Fatalf("stopWorker code=%d body=%v", code, body)
				}
				mock.mu.Lock()
				gotKeys := append([][]string(nil), mock.sentKeys...)
				gotClosed := append([]string(nil), mock.closedWS...)
				mock.mu.Unlock()
				if len(gotKeys) != len(tc.wantKeys) {
					t.Fatalf("sentKeys = %v, want %v", gotKeys, tc.wantKeys)
				}
				for i := range tc.wantKeys {
					if !slices.Equal(gotKeys[i], tc.wantKeys[i]) {
						t.Fatalf("sentKeys[%d] = %v, want %v", i, gotKeys[i], tc.wantKeys[i])
					}
				}
				if len(gotClosed) != 1 || gotClosed[0] != "w1" {
					t.Fatalf("closedWS = %v, want [w1]", gotClosed)
				}
			})
		}
	})

	t.Run("detect_as_codex_tui_plugin_triggers_stopCodexTurn", func(t *testing.T) {
		t.Parallel()
		remoteNode := &gcMockNode{
			panes: []gcMockPane{
				{name: "wk-codex-plug", paneID: "w9:p1", wsID: "w9", kind: "custom-codex-tui", status: "working", cwd: "/tmp/work"},
			},
		}
		srv, sp := newWorkerGCTestEnv(t, &gcMockNode{}, map[string]*gcMockNode{"node-a": remoteNode})
		stopDrainTimingsMu.Lock()
		stopDrainTimingsOverride[sp] = stopDrainTimings{
			freshWindow: 90 * time.Second, maxWait: 10 * time.Millisecond,
			poll: 5 * time.Millisecond, idleSettle: 5 * time.Millisecond, escSettle: 0,
		}
		stopDrainTimingsMu.Unlock()
		t.Cleanup(func() {
			stopDrainTimingsMu.Lock()
			delete(stopDrainTimingsOverride, sp)
			stopDrainTimingsMu.Unlock()
		})

		agentsDir := filepath.Join(sp.dir, "agents")
		if err := os.MkdirAll(agentsDir, 0o700); err != nil {
			t.Fatal(err)
		}
		plugin := AgentPluginSpec{
			ID: "custom-codex-tui", Label: "Custom Codex TUI", Protocol: "tui",
			Command: "/bin/true", DetectAs: "codex",
		}
		raw, err := json.Marshal(plugin)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(agentsDir, plugin.ID+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := srv.resolveTranscriptKind("custom-codex-tui"); got != "codex" {
			t.Fatalf("resolveTranscriptKind(custom-codex-tui) = %q, want codex", got)
		}

		var interruptedThreads []string
		var intMu sync.Mutex
		srv.herdr.remote["node-a"].client = &http.Client{
			Transport: roundTripFunc1230(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/api/codex/interrupt" {
					var payload struct {
						Thread string `json:"thread"`
					}
					_ = json.NewDecoder(r.Body).Decode(&payload)
					intMu.Lock()
					interruptedThreads = append(interruptedThreads, payload.Thread)
					intMu.Unlock()
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
						Header:     make(http.Header),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(strings.NewReader("not found")),
					Header:     make(http.Header),
				}, nil
			}),
		}

		sp.mu.Lock()
		sp.st.Workers["wk-codex-plug"] = &Worker{
			Name: "wk-codex-plug", Kind: "custom-codex-tui", Cwd: "/tmp/work", Thread: mainThread,
			Machine: "node-a", PaneID: "w9:p1@node-a", WorkspaceID: "w9@node-a",
			Session: "codex-thread-plugin-42", Status: workerStatusWorking,
			CreatedBy: routerName, CreatedAt: time.Now().Add(-time.Minute),
		}
		sp.mu.Unlock()

		code, body := srv.stopWorker(context.Background(), "wk-codex-plug", true)
		if code != http.StatusOK {
			t.Fatalf("stopWorker(detect_as:codex plugin) code=%d body=%v", code, body)
		}
		intMu.Lock()
		got := append([]string(nil), interruptedThreads...)
		intMu.Unlock()
		if !slices.Equal(got, []string{"codex-thread-plugin-42"}) {
			t.Fatalf("stopCodexTurn interrupted threads = %v, want [codex-thread-plugin-42]", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Item 2: cliTarget() inside 3.5s hot-restart reconnect window + CLI symmetry
// ---------------------------------------------------------------------------

func TestHarness1230CLITargetReconnectWindow(t *testing.T) {
	// Not t.Parallel(): mutates COLLIE_HOME env var.

	t.Run("missing_token_returns_immediately", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("COLLIE_HOME", home)
		start := time.Now()
		resp, err := cliRequest(newHubHTTPClient(2*time.Second), http.MethodGet, "/api/version", nil)
		elapsed := time.Since(start)
		if resp != nil {
			resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "no token") {
			t.Fatalf("expected missing-token error, got err=%v", err)
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("missing token should fail immediately without backoff, took %v", elapsed)
		}
	})

	t.Run("token_exists_missing_addr_recovers_within_window", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("COLLIE_HOME", home)
		if err := os.WriteFile(filepath.Join(home, "token"), []byte("tok-hot\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var received atomic.Int32
		hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			received.Add(1)
			raw, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer tok-hot" || !strings.Contains(string(raw), `"ok"`) {
				http.Error(w, "bad req", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer hub.Close()

		go func() {
			time.Sleep(180 * time.Millisecond)
			_ = os.WriteFile(filepath.Join(home, "addr"), []byte(hub.URL+"\n"), 0o600)
		}()

		resp, err := cliRequest(newHubHTTPClient(2*time.Second), http.MethodPost, "/api/super/report", map[string]any{"text": "ok"})
		if err != nil {
			t.Fatalf("cliRequest failed across missing-addr hot restart gap: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || received.Load() != 1 {
			t.Fatalf("status=%d received=%d, want 200 and 1", resp.StatusCode, received.Load())
		}
	})

	t.Run("stale_port_ECONNREFUSED_rereads_addr_to_new_port", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("COLLIE_HOME", home)

		deadLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		staleAddr := "http://" + deadLn.Addr().String()
		_ = deadLn.Close()

		var received atomic.Int32
		newHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			received.Add(1)
			raw, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer tok-swap" || !strings.Contains(string(raw), `"reconnected"`) {
				http.Error(w, "bad req", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer newHub.Close()

		writeTestHubTarget(t, home, staleAddr, "tok-swap")

		refused := make(chan struct{})
		refusedOnce := sync.OnceFunc(func() { close(refused) })
		dialer := &net.Dialer{}
		tr := &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, derr := dialer.DialContext(ctx, network, addr)
				if errors.Is(derr, syscall.ECONNREFUSED) {
					refusedOnce()
				}
				return conn, derr
			},
		}
		t.Cleanup(tr.CloseIdleConnections)
		client := &http.Client{Timeout: 2 * time.Second, Transport: tr}

		go func() {
			<-refused
			_ = os.WriteFile(filepath.Join(home, "addr"), []byte(newHub.URL+"\n"), 0o600)
		}()

		resp, err := cliRequest(client, http.MethodPost, "/api/super/report", map[string]any{"text": "reconnected"})
		if err != nil {
			t.Fatalf("cliRequest failed to re-read addr after ECONNREFUSED: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || received.Load() != 1 {
			t.Fatalf("status=%d received=%d, want 200 and 1", resp.StatusCode, received.Load())
		}
	})

	t.Run("gotConn_non_idempotent_write_never_replays_while_read_refreshes_addr", func(t *testing.T) {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			t.Run(method, func(t *testing.T) {
				home := t.TempDir()
				t.Setenv("COLLIE_HOME", home)

				var newHubHits atomic.Int32
				newHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					newHubHits.Add(1)
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"ok":true}`))
				}))
				defer newHub.Close()

				var oldHubHits atomic.Int32
				oldHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					oldHubHits.Add(1)
					_, _ = io.Copy(io.Discard, r.Body)
					// Rewrite addr before dropping the connection mid-flight.
					_ = os.WriteFile(filepath.Join(home, "addr"), []byte(newHub.URL+"\n"), 0o600)
					conn, _, herr := http.NewResponseController(w).Hijack()
					if herr != nil {
						t.Error(herr)
						return
					}
					_ = conn.Close()
				}))
				defer oldHub.Close()

				writeTestHubTarget(t, home, oldHub.URL, "tok-mid")
				resp, err := cliRequest(newHubHTTPClient(2*time.Second), method, "/api/super/report", map[string]any{"text": "once"})
				if resp != nil {
					resp.Body.Close()
				}
				if method == http.MethodPost {
					if err == nil || oldHubHits.Load() != 1 || newHubHits.Load() != 0 {
						t.Fatalf("POST must not replay after gotConn: err=%v oldHits=%d newHits=%d", err, oldHubHits.Load(), newHubHits.Load())
					}
				} else {
					if err != nil || resp == nil || resp.StatusCode != http.StatusOK || oldHubHits.Load() != 1 || newHubHits.Load() != 1 {
						t.Fatalf("GET should recover via refreshed addr: err=%v oldHits=%d newHits=%d", err, oldHubHits.Load(), newHubHits.Load())
					}
				}
			})
		}
	})
}

func TestHarness1230CLISyntaxSymmetry(t *testing.T) {
	t.Parallel()

	t.Run("queue_ls_and_multi_id_cancel", func(t *testing.T) {
		t.Parallel()
		type callRec struct {
			method string
			path   string
			body   any
		}
		var calls []callRec
		fakeCall := func(method, path string, body any) ([]byte, error) {
			calls = append(calls, callRec{method: method, path: path, body: body})
			if method == "POST" && path == "/api/super/queue/cancel" {
				if m, ok := body.(map[string]string); ok && m["id"] == "t-bad" {
					return nil, errors.New("not queued")
				}
			}
			return []byte(`{"ok":true}`), nil
		}

		// queue ls mirrors queue list (with and without --before)
		var out, errOut bytes.Buffer
		if err := runQueueCLI([]string{"ls"}, fakeCall, &out, &errOut); err != nil {
			t.Fatalf("queue ls failed: %v", err)
		}
		if err := runQueueCLI([]string{"ls", "--before", "t99"}, fakeCall, &out, &errOut); err != nil {
			t.Fatalf("queue ls --before failed: %v", err)
		}
		if err := runQueueCLI([]string{"ls", "-h"}, fakeCall, &out, &errOut); err != nil {
			t.Fatalf("queue ls -h failed: %v", err)
		}
		if runQueueCLI([]string{"ls", "extra"}, fakeCall, &out, &errOut) == nil {
			t.Fatal("queue ls with unexpected positional arg should fail")
		}
		if len(calls) != 2 || calls[0].path != "/api/super/triggers?queued=1" || calls[1].path != "/api/super/triggers?queued=1&before=t99" {
			t.Fatalf("unexpected queue ls calls: %+v", calls)
		}

		// Multi-ID cancel deduplicates and cancels all IDs
		calls = nil
		out.Reset()
		if err := runQueueCLI([]string{"cancel", "t1", "t2", "t1", "t3"}, fakeCall, &out, &errOut); err != nil {
			t.Fatalf("multi-id queue cancel failed: %v", err)
		}
		if len(calls) != 3 {
			t.Fatalf("expected 3 deduplicated cancel calls, got %d: %+v", len(calls), calls)
		}
		var summary struct {
			OK        bool     `json:"ok"`
			Cancelled []string `json:"cancelled"`
			Failed    []string `json:"failed"`
		}
		if err := json.Unmarshal(out.Bytes(), &summary); err != nil {
			t.Fatalf("invalid multi-cancel JSON output %q: %v", out.String(), err)
		}
		if !summary.OK || !slices.Equal(summary.Cancelled, []string{"t1", "t2", "t3"}) || len(summary.Failed) != 0 {
			t.Fatalf("unexpected multi-cancel summary: %+v", summary)
		}

		// Partial failure attempts every ID and reports failure cleanly
		calls = nil
		out.Reset()
		err := runQueueCLI([]string{"cancel", "t1", "t-bad", "t3"}, fakeCall, &out, &errOut)
		if err == nil || !strings.Contains(err.Error(), "1 of 3") || !strings.Contains(err.Error(), "t-bad") {
			t.Fatalf("expected partial failure error, got %v", err)
		}
		if len(calls) != 3 {
			t.Fatalf("partial failure should still attempt all 3 IDs, got %d", len(calls))
		}
		summary = struct {
			OK        bool     `json:"ok"`
			Cancelled []string `json:"cancelled"`
			Failed    []string `json:"failed"`
		}{}
		if uerr := json.Unmarshal(out.Bytes(), &summary); uerr != nil {
			t.Fatalf("invalid partial-cancel JSON output %q: %v", out.String(), uerr)
		}
		if summary.OK || !slices.Equal(summary.Cancelled, []string{"t1", "t3"}) || !slices.Equal(summary.Failed, []string{"t-bad"}) {
			t.Fatalf("unexpected partial-cancel summary: %+v", summary)
		}

		// Trailing -h/--help after positional args must reorder and show help with 0 API calls.
		calls = nil
		out.Reset()
		for _, helpArgs := range [][]string{
			{"cancel", "t1", "-h"},
			{"cancel", "t1", "--help"},
			{"ls", "--before", "t1", "-h"},
			{"ls", "t1", "-h"},
		} {
			if err := runQueueCLI(helpArgs, fakeCall, &out, &errOut); err != nil {
				t.Fatalf("runQueueCLI(%v) failed: %v", helpArgs, err)
			}
		}
		if len(calls) != 0 {
			t.Fatalf("trailing -h/--help must never invoke API, got calls: %+v", calls)
		}
	})

	t.Run("show_source_scrollback_maps_to_recent_unwrapped", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"scrollback", "SCROLLBACK", " scrollback "} {
			if src, ok := normalizeShowScreenSource(raw); !ok || src != "recent_unwrapped" {
				t.Fatalf("normalizeShowScreenSource(%q) = (%q, %v), want (recent_unwrapped, true)", raw, src, ok)
			}
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"wk-1", "--source", "scrollback"}, "/api/super/show/wk-1?screen=1&source=recent_unwrapped"},
			{[]string{"--screen", "wk-1", "--source=SCROLLBACK", "--lines", "120"}, "/api/super/show/wk-1?lines=120&screen=1&source=recent_unwrapped"},
			{[]string{"--with-screen", "wk-1", "--source", "scrollback"}, "/api/super/show/wk-1?fold=1&source=recent_unwrapped&with_screen=1"},
		} {
			got, err := parseShow(tc.args)
			if err != nil || got != tc.want {
				t.Fatalf("parseShow(%v) = (%q, %v), want (%q, nil)", tc.args, got, err, tc.want)
			}
		}
	})

	t.Run("list_short_flag_n_maps_to_limit", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"-n", "5"}, "/api/super/list?limit=5"},
			{[]string{"-n=8"}, "/api/super/list?limit=8"},
			{[]string{"--active", "-n", "3"}, "/api/super/list?active=1&limit=3"},
			{[]string{"-n", "4", "--all"}, "/api/super/list?all=1&limit=4"},
		} {
			got, err := parseListPath(tc.args, io.Discard, io.Discard)
			if err != nil || got != tc.want {
				t.Fatalf("parseListPath(%v) = (%q, %v), want (%q, nil)", tc.args, got, err, tc.want)
			}
		}
		for _, bad := range [][]string{{"-n", "0"}, {"-n", "-3"}} {
			if _, err := parseListPath(bad, io.Discard, io.Discard); err == nil {
				t.Fatalf("parseListPath(%v) succeeded, want error", bad)
			}
		}
	})
}

// ---------------------------------------------------------------------------
// Item 3: Codex cross-restart --done dedup, write_stdin exempt, env -u regex
// ---------------------------------------------------------------------------

func TestHarness1230CollieReportCmdReEnvShortFlags(t *testing.T) {
	t.Parallel()

	positives := []string{
		`env -u HTTP_PROXY -u HTTPS_PROXY collie report --done "ok"`,
		`env -u http_proxy -u https_proxy -u ALL_PROXY /usr/local/bin/collie report --done "ok"`,
		`env -uHTTP_PROXY collie report "progress"`,
		`env -i PATH=/usr/bin:/bin collie report --done "ok"`,
		`env -0 -u HTTP_PROXY -C /tmp/work collie report --done "ok"`,
		`env -i -C "/tmp/my dir" -- collie report --done "ok"`,
		`env --unset=HTTP_PROXY --unset HTTPS_PROXY collie report --done "ok"`,
		`/usr/bin/env -u HTTP_PROXY collie report --done "ok"`,
		`FOO=1 env -u HTTP_PROXY BAR=2 collie report --done "ok"`,
		`bash -lc 'env -u HTTP_PROXY -u HTTPS_PROXY collie report --done "ok"'`,
		`go test ./... && env -u HTTP_PROXY collie report --done "ok"`,
		`env - PATH=/usr/bin collie report --done "ok"`,
	}
	for _, cmd := range positives {
		m := &Message{Kind: "tool", Name: "exec_command", Input: cmd}
		if !isCollieReportTool(m) {
			t.Errorf("isCollieReportTool(%q) = false, want true", cmd)
		}
	}

	negatives := []string{
		`env -u collie report`,
		`env -C /path/to/collie report`,
		`env -u HTTP_PROXY git grep "collie report"`,
		`echo "env -u HTTP_PROXY collie report"`,
		`git grep 'env -u HTTP_PROXY collie report'`,
		`env -u HTTP_PROXY collie report --help`,
	}
	for _, cmd := range negatives {
		m := &Message{Kind: "tool", Name: "exec_command", Input: cmd}
		if isCollieReportTool(m) {
			t.Errorf("isCollieReportTool(%q) = true, want false", cmd)
		}
	}
}

func TestHarness1230WriteStdinPostReportExempt(t *testing.T) {
	t.Parallel()

	if isPostReportExemptToolName("write_stdin") {
		t.Fatal("write_stdin must never be exempt by name alone")
	}
	if isPlanToolName("write_stdin") {
		t.Fatal("write_stdin must never be classified as a plan tool")
	}

	parseCodexTool := func(t *testing.T, argsJSON string) *Message {
		t.Helper()
		rawArgs, _ := json.Marshal(argsJSON)
		line := fmt.Sprintf(`{"type":"response_item","timestamp":"2026-12-30T10:00:05Z","payload":{"type":"function_call","name":"write_stdin","call_id":"call_1","arguments":%s}}`, string(rawArgs))
		tr := newTranscript("", "codex")
		if !tr.codexLine([]byte(line)) {
			t.Fatalf("codexLine failed to parse %s", line)
		}
		msgs := tr.view()
		if len(msgs) != 1 {
			t.Fatalf("expected 1 parsed message, got %d", len(msgs))
		}
		return msgs[0]
	}

	exemptArgs := []string{
		`{"session_id":101,"chars":"","yield_time_ms":1000}`,
		`{"session_id":101,"chars":"exit"}`,
		`{"session_id":101,"chars":"exit\n"}`,
		`{"session_id":101,"chars":"  exit \t\r\n","yield_time_ms":500}`,
		`{"session_id":101,"chars":"\texit\r"}`,
	}
	for _, args := range exemptArgs {
		m := parseCodexTool(t, args)
		if !isPostReportExemptTool(m) {
			t.Errorf("write_stdin(%s) should be exempt, got false (input=%q detail=%q)", args, m.Input, m.Detail)
		}
	}

	nonExemptArgs := []string{
		`{"session_id":101,"chars":"\n"}`,
		`{"session_id":101,"chars":"   "}`,
		`{"session_id":101,"chars":"\nexit\n"}`,
		`{"session_id":101,"chars":"\rexit\n"}`,
		`{"session_id":101,"chars":" \nexit\n"}`,
		`{"session_id":101,"chars":"exit\n\n"}`,
		`{"session_id":101,"chars":"exit\r\n\r\n"}`,
		`{"session_id":101,"chars":"git status\n"}`,
		`{"session_id":101,"chars":"exit 1\n"}`,
		`{"session_id":101,"chars":"exit && rm -rf /"}`,
		`{"session_id":101,"chars":"\"exit\""}`,
		`{"session_id":101,"chars":"\u0003"}`,
		`{"session_id":101,"yield_time_ms":1000}`,
		`{"session_id":101,"chars":null}`,
	}
	for _, args := range nonExemptArgs {
		m := parseCodexTool(t, args)
		if isPostReportExemptTool(m) {
			t.Errorf("write_stdin(%s) must NOT be exempt, got true", args)
		}
	}

	// Verify inside transcriptHasPostReportWork with env -u proxy-stripped collie report.
	t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	reportTool := buildToolMessage("exec_command", json.RawMessage(`"{\"cmd\":\"env -u HTTP_PROXY -u HTTPS_PROXY collie report --done \\\"finished\\\"\"}"`))
	reportTool.StartedAt = t0.UnixMilli()
	reportTool.DurationMs = 100

	pollTool := parseCodexTool(t, `{"session_id":101,"chars":"","yield_time_ms":1000}`)
	pollTool.StartedAt = t0.Add(3 * time.Second).UnixMilli()
	pollTool.DurationMs = 50
	exitTool := parseCodexTool(t, `{"session_id":101,"chars":"exit\n","yield_time_ms":500}`)
	exitTool.StartedAt = t0.Add(5 * time.Second).UnixMilli()
	exitTool.DurationMs = 50

	cleanMsgs := []*Message{
		{Kind: "user", Text: "implement changes", StartedAt: t0.Add(-15 * time.Second).UnixMilli()},
		reportTool,
		pollTool,
		exitTool,
	}
	if transcriptHasPostReportWork(cleanMsgs, t0, t0.Add(-15*time.Second)) {
		t.Fatal("exempt write_stdin poll/exit after env -u collie report must not count as post-report work")
	}

	cmdTool := parseCodexTool(t, `{"session_id":101,"chars":"ls -la\n"}`)
	cmdTool.StartedAt = t0.Add(6 * time.Second).UnixMilli()
	cmdTool.DurationMs = 50
	dirtyMsgs := append(append([]*Message(nil), cleanMsgs...), cmdTool)
	if !transcriptHasPostReportWork(dirtyMsgs, t0, t0.Add(-15*time.Second)) {
		t.Fatal("arbitrary command via write_stdin after collie report MUST count as post-report work")
	}
}

func TestHarness1230CodexCrossRestartDoneDedup(t *testing.T) {
	t.Parallel()

	t.Run("persisted_done_cross_restart_matrix", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 30, 11, 0, 0, 0, time.UTC)
		now := t0.Add(3 * time.Minute) // Well past 90s TTL.

		makeEnv := func() (*Super, *Worker) {
			wk := &Worker{
				Name: "wk-codex", Kind: "codex", PaneID: "w1:p1", Status: workerStatusWorking,
				ReportAt: t0, ReportDoneAt: t0, LastReport: "All checks passed.",
			}
			sp := &Super{st: &State{Workers: map[string]*Worker{"wk-codex": wk}}}
			return sp, wk
		}

		// 1) Clean persisted --done across cold restart suppresses past 90s TTL (even with closing summary / pre-report tools in turnAct).
		sp1, wk1 := makeEnv()
		if !sp1.shouldSuppressSettledByReportLocked(wk1, time.Time{}, t0, now, true, false, false, true, workerTurnActivity{hasActivity: true, tools: 2}) {
			t.Fatal("clean cross-restart Codex --done with local transcript must suppress duplicate wake past 90s TTL")
		}

		// 2) Substantive post-report tool wakes router.
		sp2, wk2 := makeEnv()
		if sp2.shouldSuppressSettledByReportLocked(wk2, time.Time{}, t0, now, true, true, false, true, workerTurnActivity{}) {
			t.Fatal("txPostReportWorked=true must wake router")
		}

		// 3) Non-done progress report (ReportDoneAt zero) past 90s wakes router.
		sp3, wk3 := makeEnv()
		wk3.ReportDoneAt = time.Time{}
		if sp3.shouldSuppressSettledByReportLocked(wk3, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{}) {
			t.Fatal("non-done progress report past 90s TTL must wake router")
		}

		// 4) BLOCKED report wakes router even if ReportDoneAt == ReportAt.
		sp4, wk4 := makeEnv()
		wk4.LastReport = "BLOCKED: need human confirmation"
		if sp4.shouldSuppressSettledByReportLocked(wk4, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{}) {
			t.Fatal("BLOCKED report must wake router")
		}

		// 5) Missing local transcript or remote pane past 90s wakes router.
		sp5, wk5 := makeEnv()
		if sp5.shouldSuppressSettledByReportLocked(wk5, time.Time{}, t0, now, false, false, false, false, workerTurnActivity{}) {
			t.Fatal("missing transcript past 90s TTL must wake router")
		}
		wk5.PaneID = "w1:p1@node-b"
		if sp5.shouldSuppressSettledByReportLocked(wk5, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{}) {
			t.Fatal("remote pane past 90s TTL must wake router")
		}

		// 6) New external send trigger after ReportAt wakes router.
		sp6, wk6 := makeEnv()
		sp6.st.Triggers = []*Trigger{{
			ID: "t-follow", Source: "router", Thread: mainThread,
			At: t0.Add(30 * time.Second), Targets: []string{"wk-codex"}, Status: "delivered",
		}}
		if sp6.shouldSuppressSettledByReportLocked(wk6, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{}) {
			t.Fatal("new external send after ReportAt must wake router")
		}

		// 7) New manual prompt after ReportAt wakes router.
		sp7, wk7 := makeEnv()
		sp7.workerPromptAt = map[string]time.Time{"wk-codex": t0.Add(15 * time.Second)}
		if sp7.shouldSuppressSettledByReportLocked(wk7, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{}) {
			t.Fatal("new prompt after ReportAt must wake router")
		}

		// 8) In-process active baseline + timestamp-less empty user turn (hasUserTurn only) must wake router,
		// whereas cold restart (no active baseline) still suppresses clean persisted --done.
		sp8, wk8 := makeEnv()
		if !sp8.shouldSuppressSettledByReportLocked(wk8, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{hasUserTurn: true}) {
			t.Fatal("cold restart with no baseline should still suppress clean persisted --done")
		}
		sp8.workerBaseline = map[string]workerTurnBaseline{"wk-codex": {msgCount: 4, userCount: 1}}
		if sp8.shouldSuppressSettledByReportLocked(wk8, time.Time{}, t0, now, true, false, false, false, workerTurnActivity{hasUserTurn: true}) {
			t.Fatal("in-process active baseline with empty post-baseline user turn (hasUserTurn=true) must wake router")
		}
	})

	t.Run("end_to_end_codex_workerSettled_across_cold_restart_with_env_u_and_write_stdin_cleanup", func(t *testing.T) {
		t.Parallel()
		t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		now := t0.Add(180 * time.Second)
		sessID := "019b7777-8888-7777-8888-123456789abc"

		srv, sp, _ := newWorkerErrTestEnv(t, []workerErrMockPane{
			{name: "wk-codex-e2e", paneID: "w1:p1", wsID: "w1", kind: "codex", status: "idle", session: sessID, cwd: "/tmp/work", screen: "❯ "},
		})
		t.Cleanup(sp.cancelAllWorkerOneShotRetires)
		sp.nowFn = func() time.Time { return now }
		sp.workerOneShotGrace = 2 * time.Minute

		// Write real Codex rollout JSONL containing env -u collie report --done + exempt write_stdin poll/exit + closing summary.
		codexDir := filepath.Join(srv.home, ".codex", "sessions", "2026", "12", "30")
		if err := os.MkdirAll(codexDir, 0o700); err != nil {
			t.Fatal(err)
		}
		txPath := filepath.Join(codexDir, "rollout-2026-12-30T12-00-00-"+sessID+".jsonl")
		lines := []string{
			fmt.Sprintf(`{"type":"session_meta","timestamp":"%s","payload":{"id":"%s","cwd":"/tmp/work"}}`, t0.Add(-time.Minute).Format(time.RFC3339), sessID),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"run tests and report"}]}}`, t0.Add(-30*time.Second).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call","name":"exec_command","call_id":"c1","arguments":"{\"cmd\":\"env -u HTTP_PROXY -u HTTPS_PROXY collie report --done \\\"all tests passed\\\"\"}"}}`, t0.Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call_output","call_id":"c1","output":"{\"ok\":true}"}}`, t0.Add(100*time.Millisecond).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call","name":"write_stdin","call_id":"c2","arguments":"{\"session_id\":9,\"chars\":\"\",\"yield_time_ms\":500}"}}`, t0.Add(2*time.Second).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call_output","call_id":"c2","output":""}}`, t0.Add(2500*time.Millisecond).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call","name":"write_stdin","call_id":"c3","arguments":"{\"session_id\":9,\"chars\":\"exit\\n\",\"yield_time_ms\":500}"}}`, t0.Add(3*time.Second).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"function_call_output","call_id":"c3","output":"Process exited with code 0"}}`, t0.Add(3500*time.Millisecond).Format(time.RFC3339)),
			fmt.Sprintf(`{"type":"response_item","timestamp":"%s","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Reported completion."}]}}`, t0.Add(4*time.Second).Format(time.RFC3339)),
		}
		if err := os.WriteFile(txPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		// Simulate cold Hub restart state: persisted ReportAt/ReportDoneAt on Worker, empty in-memory reportState/turnAt/baseline.
		sp.mu.Lock()
		wk := &Worker{
			Name: "wk-codex-e2e", Kind: "codex", Cwd: "/tmp/work", Task: "run tests",
			Thread: mainThread, PaneID: "w1:p1", WorkspaceID: "w1", Session: sessID,
			CreatedBy: routerName, CreatedAt: t0.Add(-time.Minute),
			Status: workerStatusWorking, ReportAt: t0, ReportDoneAt: t0, LastReport: "all tests passed",
		}
		sp.st.Workers["wk-codex-e2e"] = wk
		obs := sp.observeWorkerLocked(wk)
		sp.mu.Unlock()

		sp.workerSettled(context.Background(), tickFinishedWorker{worker: obs, settledStatus: workerStatusIdle})

		sp.mu.Lock()
		gotStatus := sp.st.Workers["wk-codex-e2e"].Status
		gotTriggers := len(sp.st.Triggers)
		sp.mu.Unlock()
		if gotStatus != workerStatusDone {
			t.Fatalf("worker status = %q, want %q", gotStatus, workerStatusDone)
		}
		if gotTriggers != 0 {
			t.Fatalf("expected 0 duplicate finished-a-turn triggers after cross-restart --done, got %d", gotTriggers)
		}
	})
}
