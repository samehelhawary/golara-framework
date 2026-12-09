package maintenance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

func ptr[T any](v T) *T { return &v }

func TestPayloadJSONShape(t *testing.T) {
	// Source: DownCommand::getDownFilePayload: every key is written, absent
	// values are null, except is a list and status defaults to 503.
	tests := []struct {
		name string
		p    Payload
		want string
	}{
		{"empty", Payload{},
			`{"except":[],"redirect":null,"retry":null,"refresh":null,"secret":null,"status":503,"template":null}`},
		{"full", Payload{
			Except: []string{"/health"}, Redirect: ptr("/"), Retry: RetryAfter(60), Refresh: ptr(15),
			Secret: ptr("abc"), Status: 418, Template: ptr("<p>down</p>"),
		}, `{"except":["/health"],"redirect":"/","retry":60,"refresh":15,"secret":"abc","status":418,"template":"\u003cp\u003edown\u003c/p\u003e"}`},
		{"retry date", Payload{Retry: RetryAt(time.Date(2026, 12, 31, 15, 30, 0, 0, time.FixedZone("CET", 3600)))},
			`{"except":[],"redirect":null,"retry":"Thu, 31 Dec 2026 14:30:00 GMT","refresh":null,"secret":null,"status":503,"template":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.p)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			var back Payload
			if err := json.Unmarshal(got, &back); err != nil {
				t.Fatal(err)
			}
			again, _ := json.Marshal(back)
			if string(again) != tt.want {
				t.Errorf("round trip changed the payload: %s", again)
			}
		})
	}
}

func TestPayloadReadsSourceFiles(t *testing.T) {
	// Source: MaintenanceModeTest::testDispatchEventWhenMaintenanceModeIsDisabled
	// writes a partial file; the source's DownCommand writes refresh as a string.
	var p Payload
	if err := json.Unmarshal([]byte(`{"retry":60,"refresh":"15","secret":"s"}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Retry == nil || p.Retry.Seconds != 60 || p.Refresh == nil || *p.Refresh != 15 || *p.Secret != "s" {
		t.Errorf("unexpected payload: %+v", p)
	}
	if p.StatusCode() != 503 || p.Except != nil {
		t.Errorf("missing keys should keep defaults: %+v", p)
	}

	for _, in := range []string{`{"refresh":""}`, `{"refresh":null}`, `{}`} {
		var q Payload
		if err := json.Unmarshal([]byte(in), &q); err != nil || q.Refresh != nil {
			t.Errorf("%s: refresh=%v err=%v", in, q.Refresh, err)
		}
	}
	for _, in := range []string{`{"refresh":"soon"}`, `{"refresh":true}`, `{"retry":"later"}`, `{"retry":true}`, `{"retry":"\x"}`, `{"refresh":"\x"}`, `[`} {
		var q Payload
		if err := json.Unmarshal([]byte(in), &q); err == nil {
			t.Errorf("%s: expected an error", in)
		}
	}
}

func TestRetry(t *testing.T) {
	at := time.Date(2026, 12, 31, 13, 30, 0, 0, time.UTC)
	tests := []struct {
		in     string
		want   Retry
		header string
	}{
		{`60`, Retry{Seconds: 60}, "60"},
		{`"90"`, Retry{Seconds: 90}, "90"},
		{`"Thu, 31 Dec 2026 13:30:00 GMT"`, Retry{At: at}, "Thu, 31 Dec 2026 13:30:00 GMT"},
		{`null`, Retry{}, ""},
	}
	for _, tt := range tests {
		var r Retry
		if err := json.Unmarshal([]byte(tt.in), &r); err != nil {
			t.Fatalf("%s: %v", tt.in, err)
		}
		if r.Seconds != tt.want.Seconds || !r.At.Equal(tt.want.At) || r.HeaderValue() != tt.header {
			t.Errorf("%s: got %+v (%q)", tt.in, r, r.HeaderValue())
		}
	}
	if b, _ := json.Marshal(Retry{}); string(b) != "null" {
		t.Errorf("zero Retry = %s, want null", b)
	}
}

func TestParseRetry(t *testing.T) {
	// Source: MaintenanceModeTest::testMaintenanceModeRetryCanAcceptDatetime,
	// testMaintenanceModeRetryDatetimeIsConvertedToGmt.
	berlin := time.FixedZone("CET", 3600)
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Date(2023, 1, 1, 0, 0, 0, 0, berlin)))
	tests := []struct {
		in      string
		header  string
		wantNil bool
		wantErr bool
	}{
		{in: "60", header: "60"},
		{in: "12.7", header: "12"},
		{in: "0", wantNil: true},
		{in: "-5", wantNil: true},
		{in: "", wantNil: true},
		{in: "2026-12-31 15:30:00", header: "Thu, 31 Dec 2026 14:30:00 GMT"},
		{in: "2026-12-31T15:30:00+02:00", header: "Thu, 31 Dec 2026 13:30:00 GMT"},
		{in: "2023-01-08 00:00:00", header: "Sat, 07 Jan 2023 23:00:00 GMT"},
		{in: "tomorrow", header: "Sun, 01 Jan 2023 23:00:00 GMT"},
		{in: "next tuesday-ish", wantErr: true},
		{in: "Inf", wantErr: true},
	}
	for _, tt := range tests {
		r, err := ParseRetry(ctx, tt.in)
		switch {
		case tt.wantErr:
			if !errors.Is(err, ErrInvalidRetry) {
				t.Errorf("%q: err = %v, want ErrInvalidRetry", tt.in, err)
			}
		case tt.wantNil:
			if r != nil || err != nil {
				t.Errorf("%q: got %+v, %v; want nil", tt.in, r, err)
			}
		default:
			if err != nil || r == nil || r.HeaderValue() != tt.header {
				t.Errorf("%q: got %+v, %v; want %q", tt.in, r, err, tt.header)
			}
		}
	}
}

// testModes runs the shared Mode contract against every driver.
func testModes(t *testing.T) map[string]Mode {
	return map[string]Mode{
		"file":  NewFile(filepath.Join(t.TempDir(), "framework", "down")),
		"array": NewMemory(),
	}
}

func TestModeContract(t *testing.T) {
	// Source: FoundationArrayMaintenanceModeTest (all four tests), applied
	// to both drivers.
	ctx := context.Background()
	for name, m := range testModes(t) {
		t.Run(name, func(t *testing.T) {
			if active, err := m.Active(ctx); err != nil || active {
				t.Fatalf("initially active=%v err=%v", active, err)
			}
			// Deactivating when not active is not an error.
			if err := m.Deactivate(ctx); err != nil {
				t.Fatal(err)
			}

			p := Payload{Secret: ptr("s3cret"), Retry: RetryAfter(30), Except: []string{"/up"}}
			if err := m.Activate(ctx, p); err != nil {
				t.Fatal(err)
			}
			if active, err := m.Active(ctx); err != nil || !active {
				t.Fatalf("after Activate active=%v err=%v", active, err)
			}
			got, err := m.Data(ctx)
			if err != nil || *got.Secret != "s3cret" || got.Retry.Seconds != 30 || got.Except[0] != "/up" {
				t.Fatalf("Data = %+v, %v", got, err)
			}

			// Activating again replaces the payload.
			if err := m.Activate(ctx, Payload{Status: 500}); err != nil {
				t.Fatal(err)
			}
			if got, _ := m.Data(ctx); got.StatusCode() != 500 || got.Secret != nil {
				t.Errorf("payload not replaced: %+v", got)
			}

			if err := m.Deactivate(ctx); err != nil {
				t.Fatal(err)
			}
			if active, _ := m.Active(ctx); active {
				t.Error("still active after Deactivate")
			}
		})
	}
}

func TestFileDriver(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	f := NewFile(filepath.Join(dir, "framework", "down"))
	if f.Path() != filepath.Join(dir, "framework", "down") {
		t.Errorf("Path = %q", f.Path())
	}
	if _, err := f.Data(ctx); !errors.Is(err, ErrNotActive) {
		t.Errorf("Data when inactive: err = %v, want ErrNotActive", err)
	}
	if err := f.Activate(ctx, Payload{Redirect: ptr("/maint")}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Path())
	if err != nil {
		t.Fatal(err)
	}
	// Pretty-printed with four spaces, as the source's JSON_PRETTY_PRINT.
	if !strings.Contains(string(raw), "\n    \"redirect\": \"/maint\"") {
		t.Errorf("unexpected file content:\n%s", raw)
	}
	// No temporary files are left behind.
	entries, _ := os.ReadDir(filepath.Dir(f.Path()))
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want 1", len(entries))
	}

	// A file written by the source framework is readable.
	src := `{"except":[],"redirect":null,"retry":null,"refresh":"5","secret":null,"status":503,"template":null}`
	if err := os.WriteFile(f.Path(), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err := f.Data(ctx); err != nil || *p.Refresh != 5 {
		t.Errorf("Data = %+v, %v", p, err)
	}

	// Corrupt files are reported.
	if err := os.WriteFile(f.Path(), []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Data(ctx); err == nil {
		t.Error("expected an error for a corrupt file")
	}
}

func TestFileDriverErrors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// A regular file where the directory should be makes every operation fail.
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := NewFile(filepath.Join(blocker, "framework", "down"))
	if err := f.Activate(ctx, Payload{}); err == nil {
		t.Error("Activate: expected an error")
	}
	// The down path itself is a non-empty directory: rename and remove fail.
	down := filepath.Join(dir, "down")
	if err := os.MkdirAll(filepath.Join(down, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	g := NewFile(down)
	if err := g.Activate(ctx, Payload{}); err == nil {
		t.Error("Activate over a directory: expected an error")
	}
	if err := g.Deactivate(ctx); err == nil {
		t.Error("Deactivate of a non-empty directory: expected an error")
	}
	if _, err := g.Data(ctx); err == nil {
		t.Error("Data of a directory: expected an error")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".down-") {
			t.Errorf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestMemoryConcurrent(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for range 100 {
				_ = m.Activate(ctx, Payload{Status: 500 + i})
				_, _ = m.Active(ctx)
				_, _ = m.Data(ctx)
				_ = m.Deactivate(ctx)
			}
		})
	}
	wg.Wait()
	if p, _ := m.Data(ctx); p.Status != 0 {
		t.Errorf("Data after Deactivate = %+v, want zero payload", p)
	}
}

func TestManager(t *testing.T) {
	ctx := context.Background()
	storage := t.TempDir()

	m := NewManager(storage, nil)
	if m.DefaultName() != "file" {
		t.Errorf("default = %q, want file", m.DefaultName())
	}
	mode, err := m.Driver()
	if err != nil {
		t.Fatal(err)
	}
	f, ok := mode.(*File)
	if !ok || f.Path() != filepath.Join(storage, "framework", "down") {
		t.Fatalf("default driver = %#v", mode)
	}
	if err := mode.Activate(ctx, Payload{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(storage, "framework", "down")); err != nil {
		t.Error("down file not written under storage/framework")
	}

	arr := NewManager(storage, func() string { return "array" })
	a1, _ := arr.Driver()
	a2, _ := arr.Driver("array")
	if _, ok := a1.(*Memory); !ok || a1 != a2 {
		t.Error("array driver should be one cached *Memory")
	}
	if NewManager(storage, func() string { return "" }).DefaultName() != "file" {
		t.Error("empty configured driver should fall back to file")
	}
	if _, err := arr.Driver("cache"); err == nil {
		t.Error("cache driver should not be supported yet")
	}
}

func TestBypassCookie(t *testing.T) {
	// Source: MaintenanceModeTest::testCanCreateBypassCookies
	clock := chrono.NewFake(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
	name, value, expires := BypassCookie("test-key", clock.Now(), 0)
	if name != "golara_maintenance" {
		t.Errorf("name = %q", name)
	}
	if !expires.Equal(clock.Now().Add(12 * time.Hour)) {
		t.Errorf("expires = %v", expires)
	}
	if !ValidBypassCookie(value, "test-key", clock.Now()) {
		t.Error("fresh cookie should be valid")
	}
	if ValidBypassCookie(value, "wrong-key", clock.Now()) {
		t.Error("cookie must not validate with another key")
	}
	clock.Travel(12 * time.Hour)
	if !ValidBypassCookie(value, "test-key", clock.Now()) {
		t.Error("cookie is valid up to and including its expiry second")
	}
	clock.Travel(6 * 30 * 24 * time.Hour)
	if ValidBypassCookie(value, "test-key", clock.Now()) {
		t.Error("expired cookie should be invalid")
	}

	_, short, exp := BypassCookie("k", clock.Now(), time.Minute)
	if !exp.Equal(clock.Now().Add(time.Minute)) || !ValidBypassCookie(short, "k", clock.Now()) {
		t.Error("custom ttl not applied")
	}
}

func TestBypassCookieFormat(t *testing.T) {
	// The value is base64 of {"expires_at":<unix>,"mac":<hex hmac>}, so a
	// cookie made by the PHP source with the same key validates.
	now := time.Unix(1700000000, 0)
	_, value, _ := BypassCookie("test-key", now, 0)
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"expires_at":1700043200,"mac":"`
	if !strings.HasPrefix(string(raw), want) || len(raw) != len(want)+64+2 {
		t.Errorf("payload = %s", raw)
	}
	// The same payload with expires_at as a numeric string also validates,
	// as PHP's is_numeric accepts it.
	asString := strings.Replace(string(raw), `1700043200`, `"1700043200"`, 1)
	if !ValidBypassCookie(base64.StdEncoding.EncodeToString([]byte(asString)), "test-key", now) {
		t.Error("numeric-string expires_at should validate")
	}
	// Unpadded base64 is accepted too.
	if !ValidBypassCookie(strings.TrimRight(value, "="), "test-key", now) {
		t.Error("unpadded value should validate")
	}
}

func TestBypassCookieMalformed(t *testing.T) {
	// Source: MaintenanceModeTest::testBypassCookieWithMalformedMacIsInvalid
	// and testMaintenanceModeCantBeBypassedWithInvalidCookie.
	now := time.Unix(1700000000, 0)
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for _, v := range []string{
		enc(`{"expires_at":9999999999,"mac":[]}`),
		enc(`{"expires_at":9999999999,"mac":["nested"]}`),
		enc(`{"expires_at":9999999999}`),
		enc(`{"mac":"abc"}`),
		enc(`{"expires_at":"soon","mac":"abc"}`),
		enc(`{"expires_at":99.5,"mac":"abc"}`),
		enc(`{"expires_at":"\x","mac":"abc"}`),
		enc(`{"expires_at":9999999999,"mac":"0000"}`),
		enc(`["expires_at"]`),
		enc(`not json`),
		"%%% not base64 %%%",
		"",
	} {
		if ValidBypassCookie(v, "test-key", now) {
			t.Errorf("%q should be invalid", v)
		}
	}
}

func TestGenerateSecret(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		s := GenerateSecret()
		if len(s) != SecretLength {
			t.Fatalf("len = %d", len(s))
		}
		for _, r := range s {
			if !strings.ContainsRune(secretAlphabet, r) {
				t.Fatalf("unexpected rune %q in %q", r, s)
			}
		}
		if seen[s] {
			t.Fatalf("duplicate secret %q", s)
		}
		seen[s] = true
	}
}

func BenchmarkFileActive(b *testing.B) {
	b.ReportAllocs()
	f := NewFile(filepath.Join(b.TempDir(), "down"))
	ctx := context.Background()
	for b.Loop() {
		_, _ = f.Active(ctx)
	}
}

func BenchmarkValidBypassCookie(b *testing.B) {
	b.ReportAllocs()
	now := time.Unix(1700000000, 0)
	_, v, _ := BypassCookie("key", now, 0)
	for b.Loop() {
		ValidBypassCookie(v, "key", now)
	}
}
