package audit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	clocktesting "k8s.io/utils/clock/testing"

	"github.com/DuncanDoyle/snellius/pkg/obs"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// drain runs the writer, emits via f, and returns the output after the flush.
func drain(t *testing.T, l *Logger, f func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	f()
	cancel()
	<-done
}

func levels(t *testing.T, s string) Levels {
	t.Helper()
	ls, err := ParseLevels(s)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

func TestRecordJSONSchema(t *testing.T) {
	var buf syncBuf
	l := New(&buf, levels(t, ""), nil)
	drain(t, l, func() {
		l.Emit(context.Background(), Record{
			Time: time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC), ID: "abc", Level: LevelSecurity,
			Action: "startup", Outcome: "success", Mode: "local", Listen: "127.0.0.1:8080",
		})
	})
	want := `{"log":"snellius.audit","schema":"1","id":"abc","time":"2026-11-14T10:00:00Z","level":"security","action":"startup","outcome":"success","mode":"local","listen":"127.0.0.1:8080"}` + "\n"
	if got := buf.String(); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestDisabledLevelEmitsNothing(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg)
	drain(t, l, func() { l.Emit(context.Background(), Record{Level: LevelRequests, Action: "x"}) })
	if buf.String() != "" {
		t.Fatalf("wrote %q", buf.String())
	}
	var m bytes.Buffer
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	m.Write(rec.Body.Bytes())
	if strings.Contains(m.String(), `level="requests"`) {
		t.Fatalf("counted a disabled level:\n%s", m.String())
	}
}

func TestDropCountsWhenFull(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg, WithBuffer(1))
	// No writer is running: the second and third records find the queue full.
	for range 3 {
		l.Emit(context.Background(), Record{Level: LevelSecurity, Action: "x"})
	}
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `snellius_audit_dropped_total{level="security"} 2`) {
		t.Fatalf("dropped not counted:\n%s", rec.Body.String())
	}
}

func TestRequestIDGenerated(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = RequestIDFrom(r.Context()) }))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-Id", "caller-chosen")
	h.ServeHTTP(rec, req)
	got := rec.Header().Get("X-Request-Id")
	if got == "" || got == "caller-chosen" || got != seen {
		t.Fatalf("header %q, context %q", got, seen)
	}
}

func TestRecordNeverCarriesSecrets(t *testing.T) {
	var buf syncBuf
	l := New(&buf, levels(t, ""), nil)
	req := httptest.NewRequest("GET", "/api/x?token=querysecret", nil)
	req.Header.Set("Cookie", "snellius_session=cookiesecret")
	req.Header.Set("Authorization", "Bearer authsecret")
	drain(t, l, func() {
		rec := FromRequest(req)
		rec.Level, rec.Action = LevelSecurity, "denial"
		l.Emit(req.Context(), rec)
	})
	out := buf.String()
	if out == "" {
		t.Fatal("nothing written")
	}
	for _, s := range []string{"cookiesecret", "authsecret", "querysecret", "Bearer", "snellius_session"} {
		if strings.Contains(out, s) {
			t.Fatalf("record carries %q: %s", s, out)
		}
	}
}

// The user agent keeps no control characters and at most maxUserAgent bytes.
func TestUserAgentSanitised(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/x", nil)
	req.Header.Set("User-Agent", "probe\r\n{\"log\":\"snellius.audit\"}\x00\x1b[31m"+strings.Repeat("u", 2*maxUserAgent))
	ua := FromRequest(req).UserAgent
	if strings.ContainsFunc(ua, func(r rune) bool { return r < 0x20 || r == 0x7f }) || len(ua) > maxUserAgent || !strings.HasPrefix(ua, "probe{") {
		t.Fatalf("user agent %q", ua)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("sink closed") }

// A record the sink refuses is counted as dropped, never as written.
func TestFailedWriteCountsDropped(t *testing.T) {
	reg := obs.NewRegistry()
	l := New(failWriter{}, levels(t, ""), reg)
	drain(t, l, func() { l.Emit(context.Background(), Record{Level: LevelSecurity, Action: "x"}) })
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `snellius_audit_dropped_total{level="security"} 1`) ||
		strings.Contains(rec.Body.String(), `snellius_audit_records_total{level="security"}`) {
		t.Fatalf("failed write not counted as dropped:\n%s", rec.Body.String())
	}
}

func TestParseLevelsRejectsUnknown(t *testing.T) {
	if _, err := ParseLevels("security,bogus"); err == nil {
		t.Fatal("want error")
	}
}

// Once the writer has stopped, Emit returns at once and counts the record as dropped.
func TestEmitAfterStopCountsDropped(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg)
	drain(t, l, func() {})
	done := make(chan struct{})
	go func() {
		for range 3 {
			l.Emit(context.Background(), Record{Level: LevelSecurity, Action: "late"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Emit blocked after the writer stopped")
	}
	if n := len(l.queue); n != 0 || buf.String() != "" {
		t.Fatalf("%d records queued, output %q; want none", n, buf.String())
	}
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `snellius_audit_dropped_total{level="security"} 3`) {
		t.Fatalf("late records not counted as dropped:\n%s", rec.Body.String())
	}
}

// A caller's X-Request-Id and X-Forwarded-For count only from a peer in a trusted CIDR.
func TestRequestIDTrusting(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	cases := []struct {
		name, peer, id, xff string
		cidrs               []netip.Prefix
		wantID, wantSource  string
	}{
		{name: "trusted peer keeps a valid ID", peer: "10.1.2.3:5000", id: "abc-123_x.y", cidrs: trusted, wantID: "abc-123_x.y", wantSource: "10.1.2.3"},
		{name: "trusted IPv6 peer", peer: "[fd00::1]:5000", id: "v6", cidrs: trusted, wantID: "v6", wantSource: "fd00::1"},
		{name: "untrusted peer", peer: "192.0.2.7:5000", id: "abc", xff: "198.51.100.1", cidrs: trusted, wantSource: "192.0.2.7"},
		{name: "no CIDRs", peer: "10.1.2.3:5000", id: "abc", xff: "198.51.100.1", wantSource: "10.1.2.3"},
		{name: "invalid characters", peer: "10.1.2.3:5000", id: "a b", cidrs: trusted, wantSource: "10.1.2.3"},
		{name: "too long", peer: "10.1.2.3:5000", id: strings.Repeat("a", 65), cidrs: trusted, wantSource: "10.1.2.3"},
		{name: "longest kept", peer: "10.1.2.3:5000", id: strings.Repeat("a", 64), cidrs: trusted, wantID: strings.Repeat("a", 64), wantSource: "10.1.2.3"},
		// The source is the right-most address that is not a trusted proxy; a client cannot prepend its way in.
		{name: "forwarded source", peer: "10.1.2.3:5000", xff: "203.0.113.9, 198.51.100.1, 10.9.9.9", cidrs: trusted, wantSource: "198.51.100.1"},
		{name: "forwarded garbage", peer: "10.1.2.3:5000", xff: "not-an-ip", cidrs: trusted, wantSource: "10.1.2.3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var seenID, seenSource string
			h := RequestIDTrusting(c.cidrs, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seenID, seenSource = RequestIDFrom(r.Context()), FromRequest(r).Source
			}))
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = c.peer
			if c.id != "" {
				req.Header.Set("X-Request-Id", c.id)
			}
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			got := rec.Header().Get("X-Request-Id")
			if got != seenID || got == "" {
				t.Fatalf("header %q, context %q", got, seenID)
			}
			if c.wantID != "" && got != c.wantID {
				t.Errorf("ID = %q, want %q", got, c.wantID)
			}
			if c.wantID == "" && got == c.id {
				t.Errorf("untrusted ID %q kept", got)
			}
			if seenSource != c.wantSource {
				t.Errorf("source = %q, want %q", seenSource, c.wantSource)
			}
		})
	}
}

func TestParseCIDRs(t *testing.T) {
	got, err := ParseCIDRs(" 10.0.0.0/8, ,fd00::1/8")
	if err != nil || len(got) != 2 || got[1].String() != "fd00::/8" {
		t.Fatalf("ParseCIDRs = %v, %v", got, err)
	}
	if none, err := ParseCIDRs(""); err != nil || none != nil {
		t.Fatalf("empty = %v, %v", none, err)
	}
	if _, err := ParseCIDRs("10.0.0.1"); err == nil {
		t.Fatal("a bare address was accepted")
	}
}

// gateHandler blocks a record whose action is gateAction until release closes, after telling entered.
// Every other record passes straight through.
type gateHandler struct {
	slog.Handler
	gateAction string
	entered    chan struct{}
	release    chan struct{}
	calls      atomic.Int32
}

func newGate(l *Logger, action string) *gateHandler {
	g := &gateHandler{Handler: l.handler, gateAction: action, entered: make(chan struct{}, 4), release: make(chan struct{})}
	l.handler = g
	return g
}

func (g *gateHandler) Handle(ctx context.Context, r slog.Record) error {
	g.calls.Add(1)
	gated := false
	r.Attrs(func(a slog.Attr) bool {
		gated = a.Key == "action" && a.Value.String() == g.gateAction
		return !gated
	})
	if gated {
		g.entered <- struct{}{}
		<-g.release
	}
	return g.Handler.Handle(ctx, r)
}

// counter returns the value of the named audit counter for level, "0" when it has no series.
func counter(reg *obs.Registry, name, level string) string {
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	prefix := fmt.Sprintf("%s{level=%q} ", name, level)
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if v, ok := strings.CutPrefix(line, prefix); ok {
			return v
		}
	}
	return "0"
}

func written(reg *obs.Registry, level string) string {
	return counter(reg, "snellius_audit_records_total", level)
}

func dropped(reg *obs.Registry, level string) string {
	return counter(reg, "snellius_audit_dropped_total", level)
}

// startRun starts l.Run and returns a stop that cancels it and waits for it to return.
func startRun(l *Logger) (cancel context.CancelFunc, done <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	d := make(chan struct{})
	go func() { l.Run(ctx); close(d) }()
	return cancel, d
}

func stampedRecord() Record {
	return Record{
		Time: time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC), ID: "fixed", Level: LevelSecurity,
		Action: "x", Outcome: "success", Server: "srv", Request: Request{ID: "req-1", Method: "GET", Route: "/r"},
	}
}

func TestEmitSyncMatchesRun(t *testing.T) {
	var viaRun, viaSync syncBuf
	a := New(&viaRun, levels(t, ""), nil)
	drain(t, a, func() { a.Emit(context.Background(), stampedRecord()) })
	b := New(&viaSync, levels(t, ""), nil)
	if err := b.EmitSync(context.Background(), stampedRecord()); err != nil {
		t.Fatal(err)
	}
	if viaRun.String() == "" || viaRun.String() != viaSync.String() {
		t.Fatalf("EmitSync %q\nRun      %q", viaSync.String(), viaRun.String())
	}
}

func TestEmitSyncWithoutRun(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg)
	if err := l.EmitSync(context.Background(), stampedRecord()); err != nil {
		t.Fatal(err)
	}
	if got := lines(t, buf.String()); len(got) != 1 || got[0]["id"] != "fixed" {
		t.Fatalf("output %q", buf.String())
	}
	if w, d := written(reg, LevelSecurity), dropped(reg, LevelSecurity); w != "1" || d != "0" {
		t.Fatalf("written %s dropped %s; want 1 and 0", w, d)
	}
}

func TestEmitSyncStamps(t *testing.T) {
	now := time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC)
	clk := clocktesting.NewFakeClock(now)
	var buf syncBuf
	l := New(&buf, levels(t, ""), nil, WithClock(clk), WithServer("srv"))
	ctx := context.WithValue(context.Background(), ctxKey{}, "ctx-req")

	if err := l.EmitSync(ctx, Record{Level: LevelSecurity, Action: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := l.EmitSync(ctx, Record{
		Time: now.Add(-time.Hour), ID: "mine", Level: LevelSecurity, Action: "x", Server: "other", Request: Request{ID: "own-req"},
	}); err != nil {
		t.Fatal(err)
	}
	got := lines(t, buf.String())
	if len(got) != 2 {
		t.Fatalf("output %q", buf.String())
	}
	stamped, kept := got[0], got[1]
	req := func(m map[string]any) any { return m["request"].(map[string]any)["id"] }
	if stamped["time"] != "2026-12-24T11:00:00Z" || stamped["server"] != "srv" || req(stamped) != "ctx-req" {
		t.Fatalf("unstamped record: %v", stamped)
	}
	if id, _ := stamped["id"].(string); len(id) != 16 {
		t.Fatalf("generated id %q", id)
	}
	if kept["time"] != "2026-12-24T10:00:00Z" || kept["id"] != "mine" || kept["server"] != "other" || req(kept) != "own-req" {
		t.Fatalf("caller's values not kept: %v", kept)
	}
}

func TestEmitSyncWhileDraining(t *testing.T) {
	clk := clocktesting.NewFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg, WithClock(clk))
	gate := newGate(l, "list")
	stop := running(t, l, clk)
	l.Summarize("k", summary("/a"))

	// Run closes the open summary on shutdown, and the gate holds it mid-write.
	stopped := make(chan struct{})
	go func() { stop(); close(stopped) }()
	<-gate.entered

	l.Emit(context.Background(), Record{Level: LevelSecurity, Action: "late"})
	if n := len(l.queue); n != 0 {
		t.Fatalf("%d records queued while draining", n)
	}
	if d := dropped(reg, LevelSecurity); d != "1" {
		t.Fatalf("Emit while draining: dropped %s, want 1", d)
	}
	if err := l.EmitSync(context.Background(), Record{Level: LevelSecurity, Action: "sync"}); err != nil {
		t.Fatal(err)
	}
	if w := written(reg, LevelSecurity); w != "1" {
		t.Fatalf("EmitSync while draining: written %s, want 1", w)
	}
	close(gate.release)
	<-stopped
	if got := lines(t, buf.String()); len(got) != 2 || written(reg, LevelSecurity) != "1" || written(reg, LevelSummaries) != "1" {
		t.Fatalf("output %q", buf.String())
	}
}

// sinkWriter is a sink with no lock of its own: overlapping Writes set overlap
// and race with the buffer, and a Write after Close is counted and fails.
type sinkWriter struct {
	b          bytes.Buffer
	inflight   atomic.Int32
	overlap    atomic.Bool
	closed     atomic.Bool
	afterClose atomic.Int32
}

var errSinkClosed = errors.New("sink closed")

func (s *sinkWriter) Write(p []byte) (int, error) {
	if s.closed.Load() {
		s.afterClose.Add(1)
		return 0, errSinkClosed
	}
	if s.inflight.Add(1) > 1 {
		s.overlap.Store(true)
	}
	defer s.inflight.Add(-1)
	runtime.Gosched()
	return s.b.Write(p)
}

func (s *sinkWriter) Close() { s.closed.Store(true) }

func TestEmitSyncConcurrentWithEmit(t *testing.T) {
	const workers, each = 8, 50
	var buf sinkWriter
	l := New(&buf, levels(t, ""), nil, WithBuffer(workers*each))
	cancel, done := startRun(l)
	var wg sync.WaitGroup
	errs := make(chan error, workers*each)
	for g := range workers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := range each {
				errs <- l.EmitSync(context.Background(), Record{ID: fmt.Sprintf("s-%d-%d", g, i), Level: LevelSecurity, Action: "x"})
			}
		}()
		go func() {
			defer wg.Done()
			for i := range each {
				l.Emit(context.Background(), Record{ID: fmt.Sprintf("a-%d-%d", g, i), Level: LevelSecurity, Action: "x"})
			}
		}()
	}
	wg.Wait()
	cancel()
	<-done
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if buf.overlap.Load() {
		t.Fatal("two writes reached the sink at once")
	}
	seen := map[string]int{}
	for _, m := range lines(t, buf.b.String()) {
		seen[m["id"].(string)]++
	}
	for g := range workers {
		for i := range each {
			for _, p := range []string{"s", "a"} {
				if id := fmt.Sprintf("%s-%d-%d", p, g, i); seen[id] != 1 {
					t.Fatalf("id %s appears %d times", id, seen[id])
				}
			}
		}
	}
}

func TestEmitSyncAfterStop(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg)
	drain(t, l, func() {})
	err := l.EmitSync(context.Background(), stampedRecord())
	if !errors.Is(err, ErrStopped) {
		t.Fatalf("err %v, want ErrStopped", err)
	}
	if buf.String() != "" {
		t.Fatalf("wrote %q", buf.String())
	}
	if w, d := written(reg, LevelSecurity), dropped(reg, LevelSecurity); w != "0" || d != "1" {
		t.Fatalf("written %s dropped %s; want 0 and 1", w, d)
	}
}

func TestEmitSyncWriterError(t *testing.T) {
	reg := obs.NewRegistry()
	var sink sinkWriter
	sink.Close()
	l := New(&sink, levels(t, ""), reg)
	err := l.EmitSync(context.Background(), stampedRecord())
	if !errors.Is(err, errSinkClosed) {
		t.Fatalf("err %v, want the sink's error", err)
	}
	if w, d := written(reg, LevelSecurity), dropped(reg, LevelSecurity); w != "0" || d != "1" {
		t.Fatalf("written %s dropped %s; want 0 and 1", w, d)
	}
}

func TestEmitSyncLevelDisabled(t *testing.T) {
	var buf syncBuf
	reg := obs.NewRegistry()
	l := New(&buf, levels(t, ""), reg)
	rec := Record{Level: LevelRequests, Action: "x"}
	if err := l.EmitSync(context.Background(), rec); !errors.Is(err, ErrLevelDisabled) {
		t.Fatalf("err %v, want ErrLevelDisabled", err)
	}
	var nilLogger *Logger
	if err := nilLogger.EmitSync(context.Background(), rec); !errors.Is(err, ErrLevelDisabled) {
		t.Fatalf("nil logger: err %v, want ErrLevelDisabled", err)
	}
	if buf.String() != "" || written(reg, LevelRequests) != "0" || dropped(reg, LevelRequests) != "0" {
		t.Fatalf("a disabled record left a trace: output %q", buf.String())
	}
}

func TestEmitSyncHoldsSyncMu(t *testing.T) {
	var buf syncBuf
	l := New(&buf, levels(t, ""), nil)
	gate := newGate(l, "block")
	done := make(chan error, 1)
	go func() { done <- l.EmitSync(context.Background(), Record{Level: LevelSecurity, Action: "block"}) }()
	<-gate.entered
	if l.syncMu.TryLock() {
		l.syncMu.Unlock()
		t.Fatal("syncMu was free while EmitSync was writing")
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Emit stays non-blocking while a synchronous write is stuck in the sink.
func TestEmitWhileSyncBlocked(t *testing.T) {
	var buf syncBuf
	l := New(&buf, levels(t, ""), nil)
	gate := newGate(l, "block")
	syncDone := make(chan error, 1)
	go func() { syncDone <- l.EmitSync(context.Background(), Record{Level: LevelSecurity, Action: "block"}) }()
	<-gate.entered

	emitted := make(chan struct{})
	go func() { l.Emit(context.Background(), Record{Level: LevelSecurity, Action: "x"}); close(emitted) }()
	waitFor(t, "Emit did not return while a synchronous write was blocked", func() bool {
		select {
		case <-emitted:
			return true
		default:
			return false
		}
	})
	close(gate.release)
	if err := <-syncDone; err != nil {
		t.Fatal(err)
	}
}

func TestEmitSyncBlockedShutdown(t *testing.T) {
	var buf sinkWriter
	l := New(&buf, levels(t, ""), nil)
	gate := newGate(l, "block")
	cancel, runDone := startRun(l)
	syncDone := make(chan error, 1)
	go func() { syncDone <- l.EmitSync(context.Background(), Record{Level: LevelSecurity, Action: "block"}) }()
	<-gate.entered

	cancel()
	waitFor(t, "Run to set stopped", func() bool { l.mu.RLock(); defer l.mu.RUnlock(); return l.stopped })
	select {
	case <-runDone:
		t.Fatal("Run returned while a synchronous write was in progress")
	case <-time.After(100 * time.Millisecond):
	}

	close(gate.release)
	if err := <-syncDone; err != nil {
		t.Fatal(err)
	}
	<-runDone

	buf.Close()
	calls := gate.calls.Load()
	if err := l.EmitSync(context.Background(), Record{Level: LevelSecurity, Action: "late"}); !errors.Is(err, ErrStopped) {
		t.Fatalf("err %v, want ErrStopped", err)
	}
	if gate.calls.Load() != calls || buf.afterClose.Load() != 0 {
		t.Fatal("a stopped logger touched the closed sink")
	}
	if err := l.EmitSync(context.Background(), Record{Level: LevelRequests, Action: "late"}); !errors.Is(err, ErrLevelDisabled) {
		t.Fatalf("err %v, want ErrLevelDisabled", err)
	}
}
