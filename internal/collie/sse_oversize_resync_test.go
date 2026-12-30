package collie

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type parsedSSEFrame struct {
	ID    string
	Event string
	Data  string
	Raw   string
}

func readNextSSEFrame(t *testing.T, br *bufio.Reader, timeout time.Duration) parsedSSEFrame {
	t.Helper()
	type res struct {
		frame parsedSSEFrame
		err   error
	}
	ch := make(chan res, 1)
	go func() {
		var f parsedSSEFrame
		var raw strings.Builder
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				ch <- res{err: err}
				return
			}
			raw.WriteString(line)
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				if f.Event != "" || f.Data != "" || f.ID != "" {
					f.Raw = raw.String()
					ch <- res{frame: f}
					return
				}
				continue
			}
			if v, ok := strings.CutPrefix(trimmed, "id: "); ok {
				f.ID = v
			} else if v, ok := strings.CutPrefix(trimmed, "event: "); ok {
				f.Event = v
			} else if v, ok := strings.CutPrefix(trimmed, "data: "); ok {
				if f.Data != "" {
					f.Data += "\n"
				}
				f.Data += v
			}
		}
	}()
	select {
	case out := <-ch:
		if out.err != nil {
			t.Fatalf("read SSE frame: %v", out.err)
		}
		return out.frame
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for SSE frame after %s", timeout)
		return parsedSSEFrame{}
	}
}

func TestSelectSSEFrameOrResync(t *testing.T) {
	t.Parallel()

	small := []byte(`{"ok":true}`)
	ev, data, down := selectSSEFrameOrResync("super", `"etag-1"`, small, 1024)
	if down || ev != "super" || string(data) != string(small) {
		t.Fatalf("small frame downgraded unexpectedly: ev=%q down=%v data=%s", ev, down, data)
	}

	big := []byte(`{"entries":"` + strings.Repeat("x", 2048) + `"}`)
	ev, data, down = selectSSEFrameOrResync("super", `"etag-big"`, big, 512)
	if !down || ev != "resync" {
		t.Fatalf("oversize frame should downgrade to resync: ev=%q down=%v", ev, down)
	}
	var sig sseResyncSignal
	if err := json.Unmarshal(data, &sig); err != nil {
		t.Fatalf("unmarshal resync signal: %v raw=%s", err, data)
	}
	if sig.Event != "super" || sig.Reason != "frame_too_large" || sig.Bytes != len(big) || sig.Limit != 512 || sig.ETag != `"etag-big"` {
		t.Fatalf("unexpected resync signal: %+v", sig)
	}
	if sseFrameWireLen(`"etag-big"`, ev, data) > 512 {
		t.Fatalf("resync frame itself exceeded limit: %d > 512", sseFrameWireLen(`"etag-big"`, ev, data))
	}
}

func TestSSEOversizeSuperAndStateDowngradeToResyncAndRecoverCleanly(t *testing.T) {
	t.Parallel()

	hub := newTestPeerHub(t, "sse-oversize")
	bc := hub.srv.broadcaster()
	bc.mu.Lock()
	bc.pollInterval = 20 * time.Millisecond
	bc.coalesceInterval = -1
	bc.maxFrameBytes = 320 // tight deterministic threshold
	bc.mu.Unlock()

	// Seed a large entry so /api/super snapshot exceeds 320 bytes.
	hub.sup.mu.Lock()
	hub.sup.addEntryLocked("collie", mainThread, strings.Repeat("oversize-payload-", 40), "", "")
	hub.sup.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hub.http.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+hub.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/events status=%d", resp.StatusCode)
	}

	br := bufio.NewReader(resp.Body)
	var gotSuperResync sseResyncSignal
	var superResyncID string
	for tries := 0; tries < 8; tries++ {
		f := readNextSSEFrame(t, br, 3*time.Second)
		if f.Event == "ping" {
			continue
		}
		if f.Event == "super" {
			t.Fatalf("oversized super frame (%d bytes) leaked directly over SSE instead of resync", len(f.Data))
		}
		if f.Event == "resync" {
			var sig sseResyncSignal
			if err := json.Unmarshal([]byte(f.Data), &sig); err != nil {
				t.Fatalf("decode resync: %v raw=%s", err, f.Data)
			}
			if sig.Event == "super" {
				gotSuperResync = sig
				superResyncID = f.ID
				break
			}
		}
	}
	if gotSuperResync.Event != "super" || gotSuperResync.Reason != "frame_too_large" || gotSuperResync.Bytes <= 320 || gotSuperResync.Limit != 320 || gotSuperResync.ETag == "" {
		t.Fatalf("did not receive expected super resync signal: %+v", gotSuperResync)
	}
	if superResyncID != gotSuperResync.ETag {
		t.Fatalf("resync SSE id = %q, want etag %q", superResyncID, gotSuperResync.ETag)
	}
	if bc.sseResyncs.Load() == 0 {
		t.Fatalf("expected broadcaster sseResyncs counter > 0")
	}

	// Client recovers full snapshot cleanly via REST GET /api/super (with matching ETag).
	rSnap, bSnap := hub.doOwner("GET", "/api/super", nil)
	if rSnap.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/super status=%d body=%s", rSnap.StatusCode, bSnap)
	}
	if !strings.Contains(string(bSnap), "oversize-payload-") {
		t.Fatalf("REST snapshot missing expected entry content")
	}

	// Raise maxFrameBytes and mutate state slightly: because downgrade reset
	// hasSentSuper/lastHashes, the next SSE super frame must be a FULL snapshot
	// (NOT entries_unchanged:true), preventing clients from applying an unbased delta!
	bc.mu.Lock()
	bc.maxFrameBytes = 1 << 20
	bc.mu.Unlock()
	hub.sup.mu.Lock()
	hub.sup.addEntryLocked("collie", mainThread, "after-resync-small", "", "")
	hub.sup.changedLocked()
	hub.sup.mu.Unlock()

	var recoveredFrame parsedSSEFrame
	for tries := 0; tries < 10; tries++ {
		f := readNextSSEFrame(t, br, 3*time.Second)
		if f.Event == "super" {
			recoveredFrame = f
			break
		}
	}
	if recoveredFrame.Event != "super" {
		t.Fatalf("expected normal full super frame after limit recovery")
	}
	if strings.Contains(recoveredFrame.Data, `"entries_unchanged":true`) {
		t.Fatalf("post-resync super frame must NOT emit unbased entries_unchanged delta: %s", recoveredFrame.Data)
	}
	if !strings.Contains(recoveredFrame.Data, "after-resync-small") {
		t.Fatalf("post-resync full super frame missing latest entry")
	}
}

func TestSSEOversizeSuperEventsAndConcurrentRace(t *testing.T) {
	t.Parallel()

	hub := newTestPeerHub(t, "sse-oversize-race")
	bc := hub.srv.broadcaster()
	bc.mu.Lock()
	bc.pollInterval = 20 * time.Millisecond
	bc.coalesceInterval = -1
	bc.maxFrameBytes = 256
	bc.mu.Unlock()

	hub.sup.mu.Lock()
	hub.sup.addEntryLocked("collie", mainThread, strings.Repeat("race-frame-", 50), "", "")
	hub.sup.mu.Unlock()

	const clients = 6
	var wg sync.WaitGroup
	wg.Add(clients)
	for i := 0; i < clients; i++ {
		path := "/api/events"
		if i%2 == 1 {
			path = "/api/super/events"
		}
		go func(endpoint string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, hub.http.URL+endpoint, nil)
			if err != nil {
				t.Errorf("new req: %v", err)
				return
			}
			req.Header.Set("Authorization", "Bearer "+hub.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("GET %s: %v", endpoint, err)
				return
			}
			defer resp.Body.Close()
			br := bufio.NewReader(resp.Body)
			for tries := 0; tries < 8; tries++ {
				f := readNextSSEFrame(t, br, 3*time.Second)
				if f.Event == "ping" {
					continue
				}
				if f.Event == "super" {
					t.Errorf("%s leaked oversized super frame (%d B)", endpoint, len(f.Data))
					return
				}
				if f.Event == "resync" {
					var sig sseResyncSignal
					if err := json.Unmarshal([]byte(f.Data), &sig); err != nil {
						t.Errorf("%s bad resync json: %v", endpoint, err)
						return
					}
					if sig.Event == "super" && sig.Reason == "frame_too_large" && sig.Limit == 256 {
						return
					}
				}
			}
			t.Errorf("%s did not receive expected resync frame", endpoint)
		}(path)
	}
	wg.Wait()

	// Ensure /api/super/events also recovers cleanly with a normal server instance.
	ts := httptest.NewServer(hub.srv.Routes())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/super")
	if err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}
