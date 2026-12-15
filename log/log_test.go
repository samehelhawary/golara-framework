package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// syncBuffer is a goroutine-safe bytes.Buffer.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newTestManager(t *testing.T, logging map[string]any, opts ...Option) (*Manager, *syncBuffer, *syncBuffer) {
	t.Helper()
	out, errOut := &syncBuffer{}, &syncBuffer{}
	opts = append([]Option{WithStreams(out, errOut)}, opts...)
	m, err := NewManager(config.New(map[string]any{"logging": logging}), opts...)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m, out, errOut
}

func channels(def string, chans map[string]any) map[string]any {
	return map[string]any{"default": def, "channels": chans}
}

var bg = context.Background()

func TestLevelNamesAndParsing(t *testing.T) {
	tests := []struct {
		in   string
		want slog.Level
		name string
	}{
		{"debug", LevelDebug, "DEBUG"},
		{"INFO", LevelInfo, "INFO"},
		{"notice", LevelNotice, "NOTICE"},
		{"warning", LevelWarning, "WARNING"},
		{"warn", LevelWarning, "WARNING"},
		{"error", LevelError, "ERROR"},
		{"critical", LevelCritical, "CRITICAL"},
		{"alert", LevelAlert, "ALERT"},
		{" emergency ", LevelEmergency, "EMERGENCY"},
	}
	for _, tt := range tests {
		got, err := ParseLevel(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("ParseLevel(%q) = %v, %v", tt.in, got, err)
		}
		if LevelName(got) != tt.name {
			t.Errorf("LevelName(%v) = %q, want %q", got, LevelName(got), tt.name)
		}
	}
	if _, err := ParseLevel("loud"); err == nil {
		t.Error("ParseLevel(loud) should fail")
	}
	if LevelName(LevelNotice+1) != "NOTICE+1" || LevelName(LevelDebug-2) != "DEBUG-2" {
		t.Errorf("offsets: %q %q", LevelName(LevelNotice+1), LevelName(LevelDebug-2))
	}
}

func TestDefaultWhenNoLoggingConfig(t *testing.T) {
	errOut := &syncBuffer{}
	for _, cfg := range []*config.Repository{nil, config.New(map[string]any{})} {
		m, err := NewManager(cfg, WithStreams(io.Discard, errOut))
		if err != nil {
			t.Fatal(err)
		}
		if m.DefaultChannel() != "default" {
			t.Errorf("default channel = %q", m.DefaultChannel())
		}
		m.Logger().Info("hello")
	}
	if !strings.Contains(errOut.String(), "level=INFO msg=hello") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestChannelsAreCached(t *testing.T) {
	// Source: LogManagerTest::testLogManagerCachesLoggerInstances, testLogManagerGetDefaultDriver
	m, _, _ := newTestManager(t, channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout"},
		"err": map[string]any{"driver": "stderr"},
	}))
	a, _ := m.Channel("out")
	b, _ := m.Channel("out")
	if a != b || m.Logger() != a {
		t.Error("channel not cached")
	}
	if m.DefaultChannel() != "out" {
		t.Errorf("DefaultChannel = %q", m.DefaultChannel())
	}
	_, _ = m.Channel("err")
	if got := m.Channels(); len(got) != 2 || got[0] != "err" {
		t.Errorf("Channels = %v", got)
	}
	// Source: LogManagerTest::testLogManagerPurgeResolvedChannels
	m.Forget("out")
	if c, _ := m.Channel("out"); c == a {
		t.Error("Forget did not rebuild")
	}
	m.SetDefaultChannel("err")
	if m.DefaultChannel() != "err" {
		t.Error("SetDefaultChannel")
	}
}

func TestChannelErrors(t *testing.T) {
	m, _, errOut := newTestManager(t, channels("ok", map[string]any{
		"ok":         map[string]any{"driver": "null"},
		"bad":        map[string]any{"driver": "nope"},
		"nodriver":   map[string]any{},
		"notamap":    "x",
		"badlevel":   map[string]any{"driver": "stdout", "level": "loud"},
		"badformat":  map[string]any{"driver": "stdout", "format": "xml"},
		"nopath":     map[string]any{"driver": "single"},
		"loop":       map[string]any{"driver": "stack", "channels": []any{"loop2"}},
		"loop2":      map[string]any{"driver": "stack", "channels": "loop"},
		"stackmiss":  map[string]any{"driver": "stack", "channels": []string{"missing"}},
		"badfile":    map[string]any{"driver": "single", "path": filepath.Join(t.TempDir(), "f", "\x00bad")},
		"badrotated": map[string]any{"driver": "daily", "path": filepath.Join(t.TempDir(), "\x00bad.log")},
	}))
	tests := []struct {
		name string
		want error
	}{
		{"missing", ErrChannelNotDefined},
		{"bad", ErrDriverNotSupported},
		{"nodriver", ErrDriverNotSupported},
		{"notamap", nil},
		{"badlevel", nil},
		{"badformat", nil},
		{"nopath", nil},
		{"loop", nil},
		{"stackmiss", ErrChannelNotDefined},
		{"badfile", nil},
	}
	for _, tt := range tests {
		_, err := m.Channel(tt.name)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("Channel(%q) err = %v, want %v", tt.name, err, tt.want)
		}
	}
	// A rotating file that cannot be opened fails on write, not on build.
	l, err := m.Channel("badrotated")
	if err != nil {
		t.Fatal(err)
	}
	l.Info("x")

	// Logger falls back to the emergency logger when the default is broken.
	m.SetDefaultChannel("bad")
	m.Logger().Info("still logged")
	out := errOut.String()
	if !strings.Contains(out, "Unable to create configured logger") || !strings.Contains(out, "still logged") {
		t.Errorf("emergency output = %q", out)
	}

	if _, err := NewManager(config.New(map[string]any{"logging": channels("bad", map[string]any{"bad": map[string]any{"driver": "nope"}})})); err == nil {
		t.Error("NewManager should fail fast on a broken default channel")
	}
}

func TestFormatsAndLevels(t *testing.T) {
	// Source: LogManagerTest::testLogManagerCreatesMonologHandlerWithConfiguredFormatter
	m, out, errOut := newTestManager(t, channels("json", map[string]any{
		"json": map[string]any{"driver": "stdout", "format": "json", "level": "notice"},
		"text": map[string]any{"driver": "errorlog", "formatter": "text"},
	}))
	l := m.Logger()
	l.Info("dropped")
	l.Log(bg, LevelNotice, "kept", "n", 1)
	l.Log(bg, LevelCritical, "crit")
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["level"] != "NOTICE" || rec["msg"] != "kept" || rec["n"] != 1.0 {
		t.Errorf("record = %v", rec)
	}
	if !strings.Contains(lines[1], `"level":"CRITICAL"`) {
		t.Errorf("line 2 = %s", lines[1])
	}
	tl, _ := m.Channel("text")
	tl.Warn("w")
	if !strings.Contains(errOut.String(), "level=WARNING msg=w") {
		t.Errorf("text output = %q", errOut.String())
	}
}

func TestSingleDriver(t *testing.T) {
	// Source: LogManagerTest::testLogManagerCreateSingleDriverWithConfiguredFormatter
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "app.log")
	m, _, _ := newTestManager(t, channels("a", map[string]any{
		"a": map[string]any{"driver": "single", "path": path},
		"b": map[string]any{"driver": "single", "path": path, "permission": "0600"},
	}))
	la, _ := m.Channel("a")
	lb, err := m.Channel("b")
	if err != nil {
		t.Fatal(err)
	}
	la.Info("from a")
	lb.Info("from b")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "from a") || !strings.Contains(string(data), "from b") {
		t.Errorf("file = %q", data)
	}
	if len(m.Channels()) != 0 {
		t.Error("Close should forget channels")
	}
}

func TestDailyRotationAndRetention(t *testing.T) {
	// Source: LogManagerTest::testRotatingFileDriversLogToADateStampedFileAndPruneOldOnes
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	// Old files that retention should prune, plus unrelated files to keep.
	for _, n := range []string{"app-2026-12-01.log", "app-2026-12-02.log", "app-2026-12-03.log", "app-notadate.log", "other.log"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	clock := chrono.NewFake(time.Date(2026, 12, 9, 23, 59, 0, 0, time.UTC))
	m, _, _ := newTestManager(t, channels("daily", map[string]any{
		"daily":   map[string]any{"driver": "daily", "path": path, "days": 2},
		"monthly": map[string]any{"driver": "monthly", "path": filepath.Join(dir, "m.log")},
	}), WithClock(clock))
	l := m.Logger()
	l.Info("day one")
	clock.Travel(2 * time.Minute)
	l.Info("day two")
	ml, _ := m.Channel("monthly")
	ml.Info("month")
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}

	read := func(n string) string { b, _ := os.ReadFile(filepath.Join(dir, n)); return string(b) }
	if !strings.Contains(read("app-2026-12-09.log"), "day one") || !strings.Contains(read("app-2026-12-10.log"), "day two") {
		t.Error("rotation did not switch files")
	}
	if !strings.Contains(read("m-2026-12.log"), "month") {
		t.Error("monthly file missing")
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	got := strings.Join(names, ",")
	want := "app-2026-12-09.log,app-2026-12-10.log,app-notadate.log,m-2026-12.log,other.log"
	if got != want {
		t.Errorf("files = %s\nwant    %s", got, want)
	}
	// Writes after Close fail.
	w := newRotatingWriter(path, "2006-01-02", 0, 0o644, clock)
	_ = w.Close()
	if _, err := w.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Errorf("write after close = %v", err)
	}
}

func TestStackFanOut(t *testing.T) {
	// Source: LogManagerTest::testStackChannel, testParsingStackChannels
	m, out, errOut := newTestManager(t, channels("stack", map[string]any{
		"stack":  map[string]any{"driver": "stack", "channels": "out, err"},
		"out":    map[string]any{"driver": "stdout", "level": "debug"},
		"err":    map[string]any{"driver": "stderr", "level": "error"},
		"silent": map[string]any{"driver": "stdout", "level": "emergency"},
		"only":   map[string]any{"driver": "stack", "channels": []any{"silent"}},
	}))
	l := m.Logger().With("svc", "api")
	l.Info("info msg")
	l.Error("error msg")
	if o := out.String(); !strings.Contains(o, "info msg") || !strings.Contains(o, "error msg") || !strings.Contains(o, "svc=api") {
		t.Errorf("stdout = %q", o)
	}
	if e := errOut.String(); strings.Contains(e, "info msg") || !strings.Contains(e, "error msg") {
		t.Errorf("stderr = %q", e)
	}
	// A stack is enabled only when some child is.
	only, _ := m.Channel("only")
	if only.Enabled(bg, LevelError) {
		t.Error("stack of an emergency-only channel should not enable error")
	}
	// The children were resolved and cached as channels.
	if got := strings.Join(m.Channels(), ","); got != "err,only,out,silent,stack" {
		t.Errorf("Channels = %s", got)
	}
	g := m.Logger().WithGroup("req")
	g.Info("grouped", "id", 1)
	if !strings.Contains(out.String(), "req.id=1") {
		t.Errorf("group missing: %q", out.String())
	}
}

type failHandler struct{ slog.Handler }

func (failHandler) Handle(context.Context, slog.Record) error { return errors.New("handler failed") }
func (failHandler) Enabled(context.Context, slog.Level) bool  { return true }

func TestStackIgnoreExceptions(t *testing.T) {
	failing := WithDriver("failing", func(*Manager, map[string]any) (slog.Handler, error) {
		return failHandler{slog.DiscardHandler}, nil
	})
	for _, ignore := range []bool{false, true} {
		m, _, _ := newTestManager(t, channels("stack", map[string]any{
			"stack": map[string]any{"driver": "stack", "channels": []any{"fail"}, "ignore_exceptions": ignore},
			"fail":  map[string]any{"driver": "failing"},
		}), failing)
		l, err := m.Channel("stack")
		if err != nil {
			t.Fatal(err)
		}
		err = l.Handler().Handle(bg, slog.NewRecord(time.Now(), LevelError, "x", 0))
		if (err != nil) == ignore {
			t.Errorf("ignore_exceptions=%v: err = %v", ignore, err)
		}
	}
}

func TestContextAttributes(t *testing.T) {
	// Source: ContextTest::test_it_adds_context_to_logging, test_does_not_add_hidden_context_to_logging
	// and LogManagerTest::testItSharesContextWithAlreadyResolvedChannels,
	// testItSharesContextWithFreshlyResolvedChannels, testItMergesSharedContextRatherThanReplacing,
	// testFlushSharedContext.
	m, out, _ := newTestManager(t, channels("out", map[string]any{
		"out":  map[string]any{"driver": "stdout", "format": "json"},
		"out2": map[string]any{"driver": "stdout", "format": "json"},
	}))
	resolved := m.Logger()
	m.ShareContext(slog.String("app", "golara"), slog.Int("v", 1))
	m.ShareContext(slog.Int("v", 2), slog.String("region", "eu"))

	ctx := ctxdata.Add(bg, "request_id", "r-1")
	ctx = ctxdata.AddHidden(ctx, "secret", "s")
	resolved.InfoContext(ctx, "first")
	fresh, _ := m.Channel("out2")
	fresh.InfoContext(ctx, "second")

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	for _, line := range lines {
		var rec map[string]any
		_ = json.Unmarshal([]byte(line), &rec)
		if rec["app"] != "golara" || rec["v"] != 2.0 || rec["region"] != "eu" || rec["request_id"] != "r-1" {
			t.Errorf("record = %v", rec)
		}
		if _, ok := rec["secret"]; ok {
			t.Error("hidden context was logged")
		}
	}
	if got := m.SharedContext(); len(got) != 3 {
		t.Errorf("SharedContext = %v", got)
	}
	m.FlushSharedContext()
	resolved.Info("after flush")
	if strings.Contains(lastLine(out.String()), "golara") {
		t.Error("shared context not flushed")
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func TestBuildAndStackOnDemand(t *testing.T) {
	// Source: LogManagerTest::testLogManagerCanBuildOnDemandChannel,
	// testLogManagerCanUseOnDemandChannelInOnDemandStack
	path := filepath.Join(t.TempDir(), "ondemand.log")
	m, out, errOut := newTestManager(t, channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout"},
		"err": map[string]any{"driver": "stderr"},
	}))
	l, err := m.Build(map[string]any{"driver": "single", "path": path})
	if err != nil {
		t.Fatal(err)
	}
	l.Info("on demand")
	s, err := m.Stack("out", "err")
	if err != nil {
		t.Fatal(err)
	}
	s.Info("both")
	if _, err := m.Build(map[string]any{"driver": "nope"}); err == nil {
		t.Error("Build with a bad driver should fail")
	}
	_ = m.Close()
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "on demand") || !strings.Contains(out.String(), "both") || !strings.Contains(errOut.String(), "both") {
		t.Error("on-demand output missing")
	}
}

func TestCustomDriver(t *testing.T) {
	// Source: LogManagerTest::testDriverUsersPsrLoggerManagerReturnsLogger
	var gotCfg map[string]any
	buf := &syncBuffer{}
	m, _, _ := newTestManager(t, channels("null", map[string]any{
		"null":   map[string]any{"driver": "null"},
		"custom": map[string]any{"driver": "mine", "opt": "x"},
	}))
	m.Extend("mine", func(mm *Manager, cfg map[string]any) (slog.Handler, error) {
		gotCfg = cfg
		mm.OnClose(io.NopCloser(nil))
		return slog.NewTextHandler(buf, nil), nil
	})
	l, err := m.Channel("custom")
	if err != nil {
		t.Fatal(err)
	}
	l.InfoContext(ctxdata.Add(bg, "k", "v"), "custom")
	if gotCfg["opt"] != "x" || !strings.Contains(buf.String(), "k=v") {
		t.Errorf("cfg=%v out=%q", gotCfg, buf.String())
	}
	// Source: LogManagerTest::testItUtilisesTheNullDriverDuringTestsWhenNullDriverUsed
	nl, _ := m.Channel("null")
	if nl.Enabled(bg, LevelEmergency) {
		t.Error("null channel should be disabled")
	}
}

func TestSyslogDriver(t *testing.T) {
	m, _, _ := newTestManager(t, channels("null", map[string]any{
		"null":   map[string]any{"driver": "null"},
		"syslog": map[string]any{"driver": "syslog"},
	}))
	_, err := m.Channel("syslog")
	if runtime.GOOS == "windows" {
		if !errors.Is(err, ErrDriverNotSupported) {
			t.Errorf("windows syslog err = %v", err)
		}
		return
	}
	// On Unix the result depends on whether a syslog daemon is running.
	t.Logf("syslog: %v", err)
}

func TestAsyncWriter(t *testing.T) {
	out := &syncBuffer{}
	m, _, _ := newTestManager(t, channels("async", map[string]any{
		"async": map[string]any{"driver": "stdout", "async": true, "buffer": 4},
	}), WithStreams(out, io.Discard))
	l := m.Logger()
	for i := range 100 {
		l.Info("msg", "i", i)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "msg=msg"); n != 100 {
		t.Errorf("flushed %d records, want 100", n)
	}
}

type blockingWriter struct {
	release chan struct{}
	mu      sync.Mutex
	n       int
}

func (b *blockingWriter) Write(p []byte) (int, error) {
	<-b.release
	b.mu.Lock()
	b.n++
	b.mu.Unlock()
	return len(p), nil
}

func (b *blockingWriter) Close() error { return errors.New("close err") }

func TestAsyncWriterDropAndClose(t *testing.T) {
	before := runtime.NumGoroutine()
	bw := &blockingWriter{release: make(chan struct{})}
	a := newAsyncWriter(bw, 2, true)
	for range 10 {
		if _, err := a.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if a.drops.Load() == 0 {
		t.Error("expected drops with a full buffer")
	}
	close(bw.release)
	if err := a.Close(); err == nil || err.Error() != "close err" {
		t.Errorf("Close = %v", err)
	}
	if err := a.Close(); err != nil {
		t.Errorf("second Close = %v", err)
	}
	if _, err := a.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Errorf("write after close = %v", err)
	}
	if bw.n+int(a.drops.Load()) != 10 {
		t.Errorf("written %d + dropped %d != 10", bw.n, a.drops.Load())
	}
	// The writer goroutine has exited.
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runtime.NumGoroutine() > before {
		t.Errorf("goroutine leak: %d > %d", runtime.NumGoroutine(), before)
	}
	// Default buffer size and write errors are counted.
	a2 := newAsyncWriter(errWriter{}, 0, false)
	_, _ = a2.Write([]byte("x"))
	_ = a2.Close()
	if a2.errs.Load() != 1 {
		t.Errorf("errs = %d", a2.errs.Load())
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestPackageHelpers(t *testing.T) {
	t.Cleanup(func() { SetDefault(nil) })
	SetDefault(nil)
	if Default() != nil || Logger() != slog.Default() {
		t.Error("no default manager should fall back to slog.Default")
	}
	if l, err := Channel("x"); err != nil || l != slog.Default() {
		t.Error("Channel fallback")
	}
	if l, err := Stack("x"); err != nil || l != slog.Default() {
		t.Error("Stack fallback")
	}

	m, out, _ := newTestManager(t, channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout"},
	}))
	SetDefault(m)
	if Default() != m {
		t.Error("Default")
	}
	ctx := ctxdata.Add(bg, "rid", "1")
	Debug(ctx, "d")
	Info(ctx, "i")
	Notice(ctx, "n")
	Warning(ctx, "w")
	Warn(ctx, "w2")
	Error(ctx, "e")
	Critical(ctx, "c")
	Alert(ctx, "a")
	Emergency(ctx, "em")
	for _, lvl := range []string{"DEBUG", "INFO", "NOTICE", "WARNING", "ERROR", "CRITICAL", "ALERT", "EMERGENCY"} {
		if !strings.Contains(out.String(), "level="+lvl+" ") {
			t.Errorf("missing level %s in %q", lvl, out.String())
		}
	}
	if strings.Count(out.String(), "rid=1") != 9 {
		t.Error("ctxdata attrs missing from package helpers")
	}
	if l, err := Channel("out"); err != nil || l != m.Logger() {
		t.Error("Channel via default")
	}
	if _, err := Stack("out"); err != nil {
		t.Error(err)
	}
}

func TestStrList(t *testing.T) {
	if got := strList([]string{"a"}); len(got) != 1 {
		t.Error("[]string")
	}
	if got := strList([]any{"a", 1, "b"}); len(got) != 2 {
		t.Error("[]any")
	}
	if got := strList(" a, ,b "); len(got) != 2 || got[1] != "b" {
		t.Errorf("string = %v", got)
	}
	if strList(5) != nil {
		t.Error("other")
	}
	cfg := map[string]any{"i64": int64(3), "f": 2.0, "s": "4", "bad": "x", "b": "true", "p": 0o600}
	if num(cfg, "i64", 0) != 3 || num(cfg, "f", 0) != 2 || num(cfg, "s", 0) != 4 || num(cfg, "bad", 9) != 9 {
		t.Error("num")
	}
	if !boolean(cfg, "b") || boolean(cfg, "missing") {
		t.Error("boolean")
	}
	if perm(map[string]any{"permission": 0o600}) != 0o600 || perm(map[string]any{}) != 0o644 {
		t.Error("perm")
	}
}

func BenchmarkLogInfoDiscard(b *testing.B) {
	b.ReportAllocs()
	m, err := NewManager(config.New(map[string]any{"logging": channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout", "level": "error"},
	})}), WithStreams(io.Discard, io.Discard))
	if err != nil {
		b.Fatal(err)
	}
	l := m.Logger()
	for b.Loop() {
		l.Info("disabled")
	}
}

func BenchmarkLogInfoJSON(b *testing.B) {
	b.ReportAllocs()
	m, err := NewManager(config.New(map[string]any{"logging": channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout", "format": "json"},
	})}), WithStreams(io.Discard, io.Discard))
	if err != nil {
		b.Fatal(err)
	}
	l := m.Logger()
	ctx := ctxdata.Add(bg, "request_id", "r-1")
	for b.Loop() {
		l.InfoContext(ctx, "request handled", "status", 200, "path", "/users", "ok", true)
	}
}

type traceKey struct{}

// ShareContextFunc adds attributes from each record's context, on built
// and fresh channels, and nothing when the context has none.
func TestShareContextFunc(t *testing.T) {
	m, out, _ := newTestManager(t, channels("out", map[string]any{
		"out":  map[string]any{"driver": "stdout", "format": "json"},
		"out2": map[string]any{"driver": "stdout", "format": "json"},
	}))
	resolved := m.Logger()
	m.ShareContextFunc(func(ctx context.Context) []slog.Attr {
		if id, ok := ctx.Value(traceKey{}).(string); ok {
			return []slog.Attr{slog.String("trace_id", id)}
		}
		return nil
	})
	ctx := context.WithValue(bg, traceKey{}, "t-1")
	resolved.InfoContext(ctx, "first")
	fresh, _ := m.Channel("out2")
	fresh.InfoContext(ctx, "second")
	resolved.InfoContext(bg, "third")
	resolved.Info("fourth")

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, line := range lines {
		var rec map[string]any
		_ = json.Unmarshal([]byte(line), &rec)
		if want := i < 2; (rec["trace_id"] == "t-1") != want {
			t.Errorf("record %d = %v", i, rec)
		}
	}
}
