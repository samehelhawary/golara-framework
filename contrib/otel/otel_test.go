package otel_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/contrib/otel"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// sendWelcome is a queued job that queries the database.
type sendWelcome struct {
	Email string `json:"email"`
}

var jobContexts = make(chan trace.SpanContext, 4)

func (j sendWelcome) Handle(ctx context.Context) error {
	jobContexts <- trace.SpanContextFromContext(ctx)
	_, err := database.Conn().Scalar(ctx, "select count(*) from sqlite_master")
	if j.Email == "fail" {
		return errors.New("mail server down")
	}
	return err
}

func init() { queue.Register[sendWelcome]("Tests.SendWelcome") }

// newApp boots an application traced into an in-memory recorder.
func newApp(t *testing.T, p otel.Provider, routes func(r *routing.Router)) (*gtest.App, *tracetest.SpanRecorder, string) {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	p.TracerProvider = sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prev := client.SetDefault(client.NewFactory())
	t.Cleanup(func() { client.SetDefault(prev) })
	logFile := filepath.Join(t.TempDir(), "app.log")
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(func(string) (string, bool) { return "", false }).
			WithRouting(routes).
			WithProviders(p)
	}
	app := gtest.NewApp(t, build,
		gtest.Config("app.key", testKey),
		gtest.Config("database.default", "sqlite"),
		gtest.Config("database.connections.sqlite.database", ":memory:"),
		gtest.Config("queue.default", "sync"),
		gtest.Config("queue.connections", map[string]any{"sync": map[string]any{"driver": "sync"}, "memory": map[string]any{"driver": "memory"}}),
		gtest.Config("logging.default", "file"),
		gtest.Config("logging.channels.file", map[string]any{"driver": "single", "path": logFile, "format": "json"}),
	)
	return app, rec, logFile
}

func names(spans []sdktrace.ReadOnlySpan) []string {
	var out []string
	for _, s := range spans {
		out = append(out, s.Name())
	}
	return out
}

func find(t *testing.T, spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	for _, s := range spans {
		if s.Name() == name {
			return s
		}
	}
	t.Fatalf("no span %q in %v", name, names(spans))
	return nil
}

func attr(s sdktrace.ReadOnlySpan, key string) string {
	for _, a := range s.Attributes() {
		if string(a.Key) == key {
			return a.Value.String()
		}
	}
	return ""
}

// A request is one trace: its span is named after the route, and the
// query, the outgoing request, the sync job and the log line it causes
// belong to it.
func TestRequestTrace(t *testing.T) {
	remote := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		fmt.Fprint(w, r.Header.Get("Traceparent"))
	}))
	defer remote.Close()
	var sentTraceparent string
	app, rec, logFile := newApp(t, otel.Provider{}, func(r *routing.Router) {
		r.Get("/posts/{post}", func(c *http.Ctx) error {
			if _, err := database.Conn().Select(c, "select * from sqlite_master where name = ?", c.Param("post")); err != nil {
				return err
			}
			resp, err := client.Get(c, remote.URL)
			if err != nil {
				return err
			}
			sentTraceparent = resp.Body()
			if err := bus.Dispatch(c, sendWelcome{Email: "a@example.com"}); err != nil {
				return err
			}
			app := foundation.FromContext(c)
			app.Logger().InfoContext(c, "shown")
			return c.String(200, "ok")
		}).As("posts.show")
	})

	app.Get("/posts/42", map[string]string{"Traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}).AssertOk()

	spans := rec.Ended()
	req := find(t, spans, "GET /posts/{post}")
	if req.SpanKind() != trace.SpanKindServer || attr(req, "http.route") != "/posts/{post}" || attr(req, "http.response.status_code") != "200" {
		t.Errorf("request span: kind %v, attributes %v", req.SpanKind(), req.Attributes())
	}
	if got := req.Parent().TraceID().String(); got != "0af7651916cd43dd8448eb211c80319c" || !req.Parent().IsRemote() {
		t.Errorf("the request did not continue the caller's trace: parent %v", req.Parent())
	}
	tid := req.SpanContext().TraceID()

	q := find(t, spans, "SELECT sqlite_master")
	if q.Parent().SpanID() != req.SpanContext().SpanID() || attr(q, "db.system.name") != "sqlite" ||
		attr(q, "db.query.text") != "select * from sqlite_master where name = ?" || q.SpanKind() != trace.SpanKindClient {
		t.Errorf("query span: parent %v, attributes %v", q.Parent(), q.Attributes())
	}
	if !q.EndTime().After(q.StartTime()) && q.EndTime() != q.StartTime() {
		t.Error("the query span ends before it starts")
	}

	var out sdktrace.ReadOnlySpan
	for _, s := range spans {
		if s.SpanKind() == trace.SpanKindClient && s.Name() == "GET" {
			out = s
		}
	}
	if out == nil {
		t.Fatalf("no outgoing request span in %v", names(spans))
	}
	if out.Parent().SpanID() != req.SpanContext().SpanID() || !strings.Contains(sentTraceparent, tid.String()) {
		t.Errorf("outgoing request: parent %v, sent traceparent %q", out.Parent(), sentTraceparent)
	}

	job := find(t, spans, "Tests.SendWelcome")
	if job.Parent().TraceID() != tid || job.SpanKind() != trace.SpanKindConsumer || attr(job, "messaging.destination.name") != "default" {
		t.Errorf("job span: parent %v, kind %v, attributes %v", job.Parent(), job.SpanKind(), job.Attributes())
	}
	if sc := <-jobContexts; sc.SpanID() != job.SpanContext().SpanID() {
		t.Error("the job did not run in its span")
	}

	b, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal(b, &line); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if line["trace_id"] != tid.String() || line["span_id"] != req.SpanContext().SpanID().String() {
		t.Errorf("log record %v", line)
	}
}

// A job pushed to a queue carries the trace in its payload; the worker
// continues it, and records the job's error.
func TestJobContinuesTheTrace(t *testing.T) {
	app, rec, _ := newApp(t, otel.Provider{}, func(r *routing.Router) {
		r.Post("/signup", func(c *http.Ctx) error {
			return bus.Dispatch(c, sendWelcome{Email: "fail"}, bus.OnConnection("memory"))
		})
	})
	app.Post("/signup", nil).AssertOk()
	req := find(t, rec.Ended(), "POST /signup")

	w := queue.NewWorker(app.Queue(), queue.WorkerOptions{Connection: "memory", StopWhenEmpty: true, MaxTries: 1})
	if _, err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-jobContexts
	job := find(t, rec.Ended(), "Tests.SendWelcome")
	if job.Parent().TraceID() != req.SpanContext().TraceID() || job.Parent().SpanID() != req.SpanContext().SpanID() || !job.Parent().IsRemote() {
		t.Errorf("the job's parent is %v, want the request span", job.Parent())
	}
	if job.Status().Description != "mail server down" || len(job.Events()) == 0 {
		t.Errorf("the error was not recorded: %v %v", job.Status(), job.Events())
	}
	// The job's query belongs to its trace.
	q := find(t, rec.Ended(), "SELECT sqlite_master")
	if q.Parent().SpanID() != job.SpanContext().SpanID() {
		t.Errorf("the job's query has parent %v", q.Parent())
	}
}

// Errors of 500 are recorded on the request span; a 404 is not an error
// of the server. Queries outside any trace make no spans.
func TestErrorsAndUntracedQueries(t *testing.T) {
	app, rec, _ := newApp(t, otel.Provider{Filter: func(r *stdhttp.Request) bool { return r.URL.Path != "/up" }}, func(r *routing.Router) {
		r.Get("/boom", func(*http.Ctx) error { return errors.New("database exploded") })
		r.Get("/up", func(c *http.Ctx) error { return c.String(200, "up") })
	})
	app.Get("/boom").AssertStatus(500)
	app.Get("/nowhere").AssertNotFound()
	app.Get("/up").AssertOk()

	boom := find(t, rec.Ended(), "GET /boom")
	if attr(boom, "http.response.status_code") != "500" || boom.Status().Code.String() != "Error" ||
		!slices.ContainsFunc(boom.Events(), func(e sdktrace.Event) bool { return e.Name == "exception" }) {
		t.Errorf("500: status %v, events %v", boom.Status(), boom.Events())
	}
	missing := find(t, rec.Ended(), "GET")
	if attr(missing, "http.response.status_code") != "404" || len(missing.Events()) != 0 {
		t.Errorf("404: attributes %v, events %v", missing.Attributes(), missing.Events())
	}
	for _, s := range rec.Ended() {
		if s.Name() == "GET /up" {
			t.Error("a filtered request was traced")
		}
	}

	before := len(rec.Ended())
	conn, _ := app.DB().Connection()
	if _, err := conn.Scalar(context.Background(), "select 1"); err != nil {
		t.Fatal(err)
	}
	if len(rec.Ended()) != before {
		t.Errorf("a query outside a trace made a span: %v", names(rec.Ended()[before:]))
	}
}
