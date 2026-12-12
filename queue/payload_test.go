package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/queue/phpserial"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func phpFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/php_payload.json")
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(b)
}

// A payload pushed by the PHP source framework (generated with its
// Queueable, InteractsWithQueue and SerializesModels traits and the
// createObjectPayload shape) decodes, keeps its extra fields in order and
// encodes back to the same bytes.
func TestDecodePHPPayload(t *testing.T) {
	raw := phpFixture(t)
	p, err := DecodePayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.UUID != "9b2f6f53-2a54-4b8c-9a3e-1b2c3d4e5f60" || p.DisplayName != `App\Jobs\SendWelcomeEmail` ||
		p.Job != PHPHandler || *p.MaxTries != 3 || p.MaxExceptions != nil || *p.Timeout != 30 ||
		p.RetryUntil != nil || p.CreatedAt != 1796791957 || *p.Delay != 60 || p.ID != "R2xLm0YbJ0" || *p.Attempts != 0 {
		t.Fatalf("payload %+v", p)
	}
	if got := p.BackoffDurations(); len(got) != 2 || got[0] != 10*time.Second || got[1] != 20*time.Second {
		t.Errorf("backoff %v", got)
	}
	if !p.IsPHP() || p.Data.CommandName != `App\Jobs\SendWelcomeEmail` || p.Data.BatchID != nil {
		t.Errorf("data %+v", p.Data)
	}
	if v, ok := p.Get("illuminate:log:context"); !ok || !strings.Contains(string(v), "request_id") {
		t.Errorf("context field %s %v", v, ok)
	}
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, raw) {
		t.Errorf("re-encoded payload differs:\n got %s\nwant %s", out, raw)
	}
}

type welcomeJob struct {
	UserID  int64
	ModelID int64
	Subject string
	Queue   string
}

var welcomed = make(chan welcomeJob, 1)

func (j welcomeJob) Handle(context.Context) error { welcomed <- j; return nil }

// RegisterPHP maps a PHP-serialized command to a Go job, which a Go
// worker runs.
func TestRunPHPPayload(t *testing.T) {
	RegisterPHP(`App\Jobs\SendWelcomeEmail`, func(o *phpserial.Object) (Handler, error) {
		user, _ := o.Get("user")
		uid, _ := o.Get("userId")
		subject, _ := o.Get("subject")
		queue, _ := o.Get("queue")
		return welcomeJob{
			UserID: uid.(int64), Subject: subject.(string), Queue: queue.(string),
			ModelID: user.(*phpserial.Object).Props["id"].(int64),
		}, nil
	})
	t.Cleanup(func() { Unregister(`App\Jobs\SendWelcomeEmail`) })
	m, _ := newTestManager(t)
	c, _ := m.Connection("memory")
	if _, err := c.PushRaw(context.Background(), phpFixture(t), "", 0); err != nil {
		t.Fatal(err)
	}
	w := NewWorker(m, WorkerOptions{Connection: "memory", StopWhenEmpty: true, MaxTries: 3})
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case j := <-welcomed:
		if j.UserID != 42 || j.ModelID != 7 || j.Subject != "Welcome \U0001F44B \"friend\"" || j.Queue != "emails" {
			t.Errorf("job %+v", j)
		}
	default:
		t.Fatal("the PHP job did not run")
	}
}

func TestDecodeErrors(t *testing.T) {
	if _, err := DecodePayload([]byte("{")); err == nil {
		t.Error("bad JSON decoded")
	}
	var p Payload
	if err := p.UnmarshalJSON([]byte(`[]`)); err == nil {
		t.Error("array decoded")
	}
	for _, c := range []struct{ name, data, want string }{
		{"Tests.Missing", `{}`, "not registered"},
		{"Tests.RecordJob", `"x"`, "PHP"},
		{"Tests.RecordJob", `{"value":1}`, "decoding"},
	} {
		_, err := decodeHandler(&Payload{Data: JobData{CommandName: c.name, Command: json.RawMessage(c.data)}})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s: %v", c.name, c.data, err)
		}
	}
	RegisterPHP("Tests.PHPOnly", func(*phpserial.Object) (Handler, error) { return recordJob{}, nil })
	t.Cleanup(func() { Unregister("Tests.PHPOnly") })
	for _, c := range []struct{ data, want string }{
		{`{"a":1}`, "only a PHP decoder"},
		{`"i:1;"`, "not an object"},
		{`"x"`, "invalid serialized"},
		{`"\u0000`, "invalid PHP command"},
	} {
		_, err := decodeHandler(&Payload{Data: JobData{CommandName: "Tests.PHPOnly", Command: json.RawMessage(c.data)}})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.data, err)
		}
	}
}

// Source: QueueSyncQueueTest::testCreatesPayloadObject
func TestCreatePayload(t *testing.T) {
	m, _ := newTestManager(t, WithClock(chrono.NewFake(time.Unix(1700000000, 0))))
	m.CreatePayloadUsing(func(_ context.Context, conn, queue string, p *Payload) ([]Field, error) {
		return []Field{{"custom", json.RawMessage(`"` + conn + ":" + queue + ":" + p.DisplayName + `"`)}}, nil
	})
	c, _ := m.Connection("memory")
	job := optionsJob{O: jsonOptions{Tries: 3, Backoff: []int{10, 20}, Timeout: 30, FailOnTime: true, RetryUntil: 1700000100}}
	raw, err := c.CreatePayload(context.Background(), job, "q", 90*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"uuid":"UUID","displayName":"Tests.OptionsJob","job":"golara","maxTries":3,"maxExceptions":null,` +
		`"failOnTimeout":true,"countCrashesAsExceptions":false,"backoff":"10,20","timeout":30,"retryUntil":1700000100,` +
		`"deleteWhenMissingModels":false,"data":{"commandName":"Tests.OptionsJob","command":` +
		`{"o":{"tries":3,"backoff":[10,20],"timeout":30,"fail_on_timeout":true,"retry_until":1700000100,"Queue":"","Connection":"","DelaySec":0}},` +
		`"batchId":null},"createdAt":1700000000,"custom":"memory:q:Tests.OptionsJob","delay":90}`
	p, _ := DecodePayload(raw)
	got := strings.Replace(string(raw), p.UUID, "UUID", 1)
	if got != want {
		t.Errorf("payload\n got %s\nwant %s", got, want)
	}
	// Unlimited tries are the source's 0.
	raw, _ = c.CreatePayload(context.Background(), optionsJob{O: jsonOptions{Tries: Unlimited}}, "", 0)
	if p, _ := DecodePayload(raw); p.MaxTries == nil || *p.MaxTries != 0 || p.Delay != nil {
		t.Errorf("unlimited: %s", raw)
	}
	m.CreatePayloadUsing(func(context.Context, string, string, *Payload) ([]Field, error) {
		return nil, errors.New("hook failed")
	})
	if _, err := c.CreatePayload(context.Background(), recordJob{}, "", 0); err == nil {
		t.Error("hook error ignored")
	}
	if _, err := c.CreatePayload(context.Background(), unregisteredJob{}, "", 0); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
}

type badJSONJob struct{ C chan int }

func (badJSONJob) Handle(context.Context) error { return nil }

func TestPayloadFields(t *testing.T) {
	Register[badJSONJob]("Tests.BadJSON")
	t.Cleanup(func() { Unregister("Tests.BadJSON") })
	m, _ := newTestManager(t)
	c, _ := m.Connection("memory")
	if _, err := c.Push(context.Background(), badJSONJob{}, ""); err == nil || !strings.Contains(err.Error(), "serialize") {
		t.Errorf("unserializable job: %v", err)
	}
	var p Payload
	p.Set("a", json.RawMessage("1"))
	p.Set("a", json.RawMessage("2"))
	if v, _ := p.Get("a"); string(v) != "2" || len(p.Extra) != 1 {
		t.Errorf("Set: %+v", p.Extra)
	}
	if _, ok := p.Get("b"); ok {
		t.Error("missing field found")
	}
	if p.IsPHP() || p.BackoffDurations() != nil {
		t.Error("empty payload")
	}
	b := "1, x ,2.5"
	p.Backoff = &b
	if got := p.BackoffDurations(); len(got) != 3 || got[1] != 0 || got[2] != 2500*time.Millisecond {
		t.Errorf("backoff %v", got)
	}
	out, err := json.Marshal(&Payload{Extra: []Field{{"uuid", json.RawMessage(`"dup"`)}, {"x", nil}}})
	if err != nil || strings.Count(string(out), `"uuid"`) != 1 || !strings.Contains(string(out), `"x":null`) || !strings.Contains(string(out), `"command":null`) {
		t.Errorf("marshal %s %v", out, err)
	}
	if secondsInt(1500*time.Millisecond) != 2 || secondsInt(2*time.Second) != 2 {
		t.Error("secondsInt")
	}
	if formatBackoff(nil) != nil || *formatBackoff([]time.Duration{1500 * time.Millisecond}) != "2" {
		t.Error("formatBackoff")
	}
}

func BenchmarkPayloadEncode(b *testing.B) {
	m := NewManager(Config{Default: "memory", Connections: map[string]map[string]any{"memory": {"driver": "memory"}}})
	c, _ := m.Connection()
	ctx := context.Background()
	t, _ := typeOf(KeyFor[recordJob](), recordJob{})
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := c.payload(ctx, recordJob{Value: "x"}, t, "", 0, false); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPayloadDecode(b *testing.B) {
	raw, _ := os.ReadFile("testdata/php_payload.json")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodePayload(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func TestExtraFieldScanner(t *testing.T) {
	raw := []byte(" {\n\"uuid\" : \"u\", \"a\\\"b\": {\"x\":[1,{\"y\":\"}\"}]}, \"backoff\": 5, \"id\": 12, \"arr\":[1,2],\"s\":\"v\",\"n\":3 }")
	p, err := DecodePayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.UUID != "u" || *p.Backoff != "5" || p.ID != "12" {
		t.Errorf("fields %+v", p)
	}
	var keys []string
	for _, f := range p.Extra {
		keys = append(keys, f.Key+"="+string(f.Value))
	}
	if got := strings.Join(keys, " "); got != `a"b={"x":[1,{"y":"}"}]} arr=[1,2] s="v" n=3` {
		t.Errorf("extras %s", got)
	}
	for _, in := range []string{``, `[]`, `{`, `{"a"`, `{"a" 1}`, `{"a":1 "b":2}`, `{1:2}`} {
		_ = extraFields([]byte(in))
	}
	if f := extraFields([]byte(`{"é":1}`)); len(f) != 1 || f[0].Key != "é" {
		t.Errorf("escaped key %v", f)
	}
	if f := extraFields([]byte(`{"a\x":1}`)); len(f) != 0 {
		t.Errorf("bad escape %v", f)
	}
	if skipString([]byte(`"abc`), 0) != 4 || skipValue([]byte(`[1,2`), 0) != 4 {
		t.Error("unterminated values")
	}
	if got := string(appendString(nil, "a\"\\\n\r\t\x01é")); got != `"a\"\\\n\r\t\u0001é"` {
		t.Errorf("appendString %s", got)
	}
	if _, err := (&Payload{Data: JobData{Command: json.RawMessage("{bad")}}).MarshalJSON(); err == nil {
		t.Error("invalid command encoded")
	}
	if _, err := (&Payload{Extra: []Field{{"x", json.RawMessage("{bad")}}}).MarshalJSON(); err == nil {
		t.Error("invalid extra encoded")
	}
	b, s := "3", "batch"
	out, _ := (&Payload{Backoff: &b, Data: JobData{BatchID: &s}}).MarshalJSON()
	if !strings.Contains(string(out), `"backoff":"3"`) || !strings.Contains(string(out), `"batchId":"batch"`) {
		t.Errorf("marshal %s", out)
	}
	for _, in := range []string{`{"maxTries":"x"}`, `{"retryUntil":"x"}`, `{"data":1}`} {
		if _, err := DecodePayload([]byte(in)); err == nil {
			t.Errorf("%s decoded", in)
		}
	}
}
