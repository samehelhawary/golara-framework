package log

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/http/client"
)

var fixedTime = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

// handle sends one record with a fixed time through the channel.
func handle(t *testing.T, l *slog.Logger, level slog.Level, msg string, attrs ...slog.Attr) error {
	t.Helper()
	r := slog.NewRecord(fixedTime, level, msg, 0)
	r.AddAttrs(attrs...)
	if !l.Handler().Enabled(bg, level) {
		return nil
	}
	return l.Handler().Handle(bg, r)
}

func slackManager(t *testing.T, ch map[string]any, rules ...any) (*Manager, *client.Factory) {
	t.Helper()
	f := client.NewFactory().Fake(rules...)
	ch["driver"] = "slack"
	if _, ok := ch["url"]; !ok {
		ch["url"] = "https://hooks.slack.test/services/T/B/X"
	}
	m, _, _ := newTestManager(t, channels("stderr", map[string]any{"stderr": map[string]any{"driver": "stderr"}, "slack": ch}), WithHTTPClient(f))
	return m, f
}

func sentBodies(f *client.Factory) []string {
	var out []string
	for _, p := range f.Recorded(nil) {
		out = append(out, p.Request.Body())
	}
	return out
}

// Source: Log/LogManager::createSlackDriver with Monolog SlackRecord's
// attachment payload (username, emoji, context fields).
func TestSlackAttachmentPayload(t *testing.T) {
	m, f := slackManager(t, map[string]any{"username": "Golara Log", "emoji": ":boom:", "level": "critical"})
	l, err := m.Channel("slack")
	if err != nil {
		t.Fatal(err)
	}
	if err := handle(t, l, LevelError, "below the level"); err != nil {
		t.Fatal(err)
	}
	if err := handle(t, l, LevelCritical, "Something broke", slog.Int("user", 5),
		slog.Group("req", slog.String("path", "/x"))); err != nil {
		t.Fatal(err)
	}
	f.AssertSentCount(t, 1)
	want := `{"username":"Golara Log","attachments":[{"fallback":"Something broke","text":"Something broke",` +
		`"color":"danger","fields":[{"title":"Level","value":"CRITICAL","short":false},` +
		`{"title":"User","value":5,"short":false},` +
		`{"title":"Req","value":"` + "```" + `{\n    \"path\": \"/x\"\n}` + "```" + `","short":false}],` +
		`"mrkdwn_in":["fields"],"ts":1704164645,"footer":"Golara Log","footer_icon":"boom","title":"Message"}],` +
		`"icon_emoji":":boom:"}`
	if got := sentBodies(f)[0]; got != want {
		t.Fatalf("payload\n got %s\nwant %s", got, want)
	}
	f.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
		return r.Method() == "POST" && r.URL() == "https://hooks.slack.test/services/T/B/X" &&
			strings.HasPrefix(r.Headers().Get("Content-Type"), "application/json")
	})
}

// Short attachments carry the level as the title and the context as one
// field; channel and icon URL options; colors per level.
func TestSlackShortAttachmentAndOptions(t *testing.T) {
	m, f := slackManager(t, map[string]any{
		"short": true, "channel": "#alerts", "emoji": "https://example.test/icon.png",
		"exclude_fields": []any{"context.secret", "context.req.token", "extra.x", "context.missing.deep"},
	})
	l, _ := m.Channel("slack")
	if err := handle(t, l, LevelWarning, "careful", slog.String("secret", "s"),
		slog.Group("req", slog.String("token", "t"), slog.String("path", "/p"))); err != nil {
		t.Fatal(err)
	}
	want := `{"username":"Golara","channel":"#alerts","attachments":[{"fallback":"careful","text":"careful",` +
		`"color":"warning","fields":[{"title":"Context","value":"` + "```" + `{\n    \"req\": {\n        \"path\": \"/p\"\n    }\n}` + "```" + `","short":false}],` +
		`"mrkdwn_in":["fields"],"ts":1704164645,"footer":"Golara","footer_icon":"https://example.test/icon.png","title":"WARNING"}],` +
		`"icon_url":"https://example.test/icon.png"}`
	if got := sentBodies(f)[0]; got != want {
		t.Fatalf("payload\n got %s\nwant %s", got, want)
	}

	for level, color := range map[slog.Level]string{LevelDebug: "#e3e4e6", LevelNotice: "good", LevelEmergency: "danger"} {
		if got := slackColor(level); got != color {
			t.Errorf("slackColor(%v) = %s, want %s", level, got, color)
		}
	}
}

// With attachment: false the text is the line format; context: false
// leaves the context out of attachments.
func TestSlackTextAndNoContext(t *testing.T) {
	m, f := slackManager(t, map[string]any{"attachment": false, "emoji": "", "name": "testing"})
	l, _ := m.Channel("slack")
	if err := handle(t, l, LevelInfo, "hello", slog.String("a", "<b>")); err != nil {
		t.Fatal(err)
	}
	want := `{"username":"Golara","text":"[2024-01-02 03:04:05] testing.INFO: hello {\"a\":\"<b>\"}"}`
	if got := sentBodies(f)[0]; got != want {
		t.Fatalf("payload\n got %s\nwant %s", got, want)
	}

	m2, f2 := slackManager(t, map[string]any{"context": "false"})
	l2, _ := m2.Channel("slack")
	if err := handle(t, l2, LevelDebug, "quiet", slog.String("a", "b")); err != nil {
		t.Fatal(err)
	}
	if body := sentBodies(f2)[0]; strings.Contains(body, `"title":"A"`) || !strings.Contains(body, `"#e3e4e6"`) {
		t.Fatalf("context: false payload = %s", body)
	}
}

func TestSlackErrors(t *testing.T) {
	m, _ := slackManager(t, map[string]any{}, client.ResponseOf(nil, 500))
	l, _ := m.Channel("slack")
	if err := handle(t, l, LevelError, "x"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want the status", err)
	}
	f := client.NewFactory().Fake(func(*client.Request) (*client.FakeResponse, error) {
		return nil, errors.New("connection refused")
	})
	m2, _, _ := newTestManager(t, channels("s", map[string]any{"s": map[string]any{"driver": "slack", "url": "http://h.test"}}), WithHTTPClient(f))
	if err := handle(t, m2.Logger(), LevelError, "x"); err == nil {
		t.Fatal("want a connection error")
	}

	for _, cfg := range []map[string]any{
		{"driver": "slack"},
		{"driver": "slack", "url": "http://h.test", "level": "loud"},
	} {
		if _, err := NewManager(config.New(map[string]any{"logging": channels("s", map[string]any{"s": cfg})})); err == nil {
			t.Errorf("config %v: want an error", cfg)
		}
	}
}

// Without WithHTTPClient the default factory is used, so client.Fake works.
func TestSlackUsesDefaultClient(t *testing.T) {
	f := client.Fake(t)
	m, _, _ := newTestManager(t, channels("s", map[string]any{"s": map[string]any{"driver": "slack", "url": "http://h.test"}}))
	if err := handle(t, m.Logger(), LevelError, "x"); err != nil {
		t.Fatal(err)
	}
	f.AssertSentCount(t, 1)
}

// The channel name in lines is the name option, else app.env, else
// "production", as the source's parseChannel.
func TestRemoteChannelName(t *testing.T) {
	m := &Manager{cfg: config.New(map[string]any{"app": map[string]any{"env": "staging"}})}
	if n := m.channelName(map[string]any{}); n != "staging" {
		t.Fatalf("name = %s", n)
	}
	if n := m.channelName(map[string]any{"name": "x"}); n != "x" {
		t.Fatalf("name = %s", n)
	}
	if n := (&Manager{}).channelName(nil); n != "production" {
		t.Fatalf("name = %s", n)
	}
}

// Attributes added with With and WithGroup nest like slog's handlers.
func TestRemoteHandlerGroups(t *testing.T) {
	var got remoteRecord
	h := &remoteHandler{level: LevelDebug, channel: "c", send: func(_ context.Context, r remoteRecord) error {
		got = r
		return nil
	}}
	l := slog.New(h).With("a", 1).WithGroup("g").With("b", 2).WithGroup("").With()
	l.Info("m", "c", 3, slog.Group("", "inline", true), slog.Group("empty"), slog.Attr{})
	js, _ := marshalJSON(got.context, "")
	if string(js) != `{"a":1,"g":{"b":2,"c":3,"inline":true}}` {
		t.Fatalf("context = %s", js)
	}
	l.WithGroup("h").Info("m")
	if js, _ := marshalJSON(got.context, ""); string(js) != `{"a":1,"g":{"b":2}}` {
		t.Fatalf("context = %s", js)
	}
}

type stringer struct{}

func (stringer) String() string { return "str" }

func TestRemoteScalars(t *testing.T) {
	fs := toFields([]slog.Attr{
		slog.Uint64("u", 7), slog.Float64("f", 1.5), slog.Bool("b", false),
		slog.Duration("d", time.Second), slog.Time("t", fixedTime),
		slog.Any("err", errors.New("bad")), slog.Any("s", stringer{}),
		slog.Any("ch", make(chan int)), slog.Any("m", map[string]int{"k": 1}),
	})
	js, err := marshalJSON(fs, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(js), `{"u":7,"f":1.5,"b":false,"d":"1s","t":"2024-01-02T03:04:05Z","err":"bad","s":"str","ch":"0x`) ||
		!strings.HasSuffix(string(js), `"m":{"k":1}}`) {
		t.Fatalf("json = %s", js)
	}
	if ucfirst("") != "" || ucfirst("élan") != "Élan" {
		t.Fatal("ucfirst")
	}
	long := attachmentField("x", fields{{key: "k", val: strings.Repeat("é", 2000)}})
	if v := long.Value.(string); len(v) > 1996 || !strings.HasSuffix(v, "```") {
		t.Fatalf("long field length %d", len(v))
	}
}

var syslogLine = regexp.MustCompile(`^<(\d+)>1 (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d[+-]\d\d:\d\d) (\S+) (\S+) (\d+) - - (.*)$`)

func checkSyslog(t *testing.T, got, prio, ident, rest string) {
	t.Helper()
	m := syslogLine.FindStringSubmatch(got)
	if m == nil {
		t.Fatalf("not an RFC 5424 line: %q", got)
	}
	host, _ := os.Hostname()
	if m[1] != prio || m[2] != "2024-01-02T03:04:05+00:00" || m[3] != host || m[4] != ident ||
		m[5] != strconv.Itoa(os.Getpid()) || m[6] != rest {
		t.Fatalf("line %q: prio=%s date=%s host=%s ident=%s pid=%s msg=%q", got, m[1], m[2], m[3], m[4], m[5], m[6])
	}
}

// Source: config/logging.php papertrail channel (SyslogUdpHandler, RFC
// 5424): one datagram per line, priority facility+severity.
func TestPapertrailUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	m, _, _ := newTestManager(t, channels("pt", map[string]any{"pt": map[string]any{
		"driver": "papertrail", "host": "127.0.0.1", "port": strconv.Itoa(port), "name": "testing", "level": "info",
	}}))
	l := m.Logger()
	if err := handle(t, l, LevelDebug, "skipped"); err != nil {
		t.Fatal(err)
	}
	if err := handle(t, l, LevelError, "first\nsecond", slog.Int("a", 1)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 70000)
	_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	for _, want := range []string{"[2024-01-02 03:04:05] testing.ERROR: first", `second {"a":1}`} {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			t.Fatal(err)
		}
		checkSyslog(t, string(buf[:n]), "11", "testing", want)
	}
	// A message longer than a datagram is cut.
	if err := handle(t, l, LevelEmergency, strings.Repeat("x", 70000)); err != nil {
		t.Fatal(err)
	}
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	// The datagram is the source's maximum, or the safe size where the
	// system refuses that (macOS).
	if (n != syslogMaxDatagram && n != syslogSafeDatagram) || !strings.HasPrefix(string(buf[:n]), "<8>1 ") {
		t.Fatalf("datagram of %d bytes: %q", n, buf[:10])
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}

func readLines(t *testing.T, ln net.Listener, n int) <-chan []string {
	t.Helper()
	out := make(chan []string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			out <- nil
			return
		}
		defer conn.Close()
		sc := bufio.NewScanner(conn)
		var lines []string
		for len(lines) < n && sc.Scan() {
			lines = append(lines, sc.Text())
		}
		out <- lines
	}()
	return out
}

// The tcp transport frames each message with a newline.
func TestPapertrailTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lines := readLines(t, ln, 2)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	m, _, _ := newTestManager(t, channels("pt", map[string]any{"pt": map[string]any{
		"driver": "papertrail", "host": "127.0.0.1", "port": port, "transport": "TCP", "facility": "local7", "ident": "app",
	}}))
	_ = handle(t, m.Logger(), LevelWarning, "one")
	_ = handle(t, m.Logger(), LevelNotice, "two")
	got := <-lines
	if len(got) != 2 {
		t.Fatalf("lines = %q", got)
	}
	checkSyslog(t, got[0], strconv.Itoa(23<<3+4), "app", "[2024-01-02 03:04:05] production.WARNING: one")
	checkSyslog(t, got[1], strconv.Itoa(23<<3+5), "app", "[2024-01-02 03:04:05] production.NOTICE: two")
}

// The tls transport; a server that is gone is an error.
func TestPapertrailTLS(t *testing.T) {
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: srv.TLS.Certificates, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	lines := readLines(t, ln, 1)
	s := &syslogSender{network: "tls", addr: ln.Addr().String(), facility: 8, ident: "app", hostname: "h", pid: 1,
		timeout: 5 * time.Second, tls: srv.Client().Transport.(*stdhttp.Transport).TLSClientConfig}
	rec := remoteRecord{time: fixedTime, level: LevelInfo, message: "secure", channel: "c"}
	if err := s.send(bg, rec); err != nil {
		t.Fatal(err)
	}
	got := <-lines
	if len(got) != 1 || got[0] != "<14>1 2024-01-02T03:04:05+00:00 h app 1 - - [2024-01-02 03:04:05] c.INFO: secure" {
		t.Fatalf("lines = %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()

	// Nothing listens any more: dialing fails.
	gone := &syslogSender{network: "tcp", addr: ln.Addr().String(), timeout: time.Second}
	if err := gone.send(bg, rec); err == nil {
		t.Fatal("want a dial error")
	}
	// The default TLS config verifies against the system roots, which do
	// not trust the test certificate.
	ln2, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: srv.TLS.Certificates, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	go func() {
		if c, err := ln2.Accept(); err == nil {
			_ = c.(*tls.Conn).Handshake()
			_ = c.Close()
		}
	}()
	untrusted := &syslogSender{network: "tls", addr: ln2.Addr().String(), timeout: time.Second}
	if err := untrusted.send(bg, rec); err == nil {
		t.Fatal("want a certificate error")
	}
}

// A failed write on a stream connection redials once.
func TestPapertrailRedial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	lines := readLines(t, ln, 1)
	s := &syslogSender{network: "tcp", addr: ln.Addr().String(), facility: 8, ident: "a", hostname: "h", pid: 1, timeout: time.Second}
	client, server := net.Pipe()
	_ = server.Close()
	s.conn = client // a dead connection
	if err := s.send(bg, remoteRecord{time: fixedTime, level: LevelInfo, message: "again", channel: "c"}); err != nil {
		t.Fatal(err)
	}
	if got := <-lines; len(got) != 1 || !strings.HasSuffix(got[0], "c.INFO: again") {
		t.Fatalf("lines = %q", got)
	}
	_ = s.Close()
}

func TestPapertrailConfigErrors(t *testing.T) {
	for _, cfg := range []map[string]any{
		{"driver": "papertrail"},
		{"driver": "papertrail", "host": "h"},
		{"driver": "papertrail", "host": "h", "port": 1, "level": "loud"},
		{"driver": "papertrail", "host": "h", "port": 1, "transport": "sctp"},
		{"driver": "papertrail", "host": "h", "port": 1, "facility": "nope"},
	} {
		if _, err := NewManager(config.New(map[string]any{"logging": channels("p", map[string]any{"p": cfg})})); err == nil {
			t.Errorf("config %v: want an error", cfg)
		}
	}
	for l, sev := range map[slog.Level]int{LevelAlert: 1, LevelCritical: 2, LevelDebug: 7} {
		if got := syslogSeverity(l); got != sev {
			t.Errorf("severity(%v) = %d", l, got)
		}
	}
}
