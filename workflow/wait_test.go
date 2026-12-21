package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/workflow"
)

type Decision struct {
	Approved bool   `json:"approved"`
	By       string `json:"by"`
}

// Approval asks for an approval, waits a week for it, and escalates.
type Approval struct {
	Doc string `json:"doc"`
}

var lastToken string

func (w Approval) Handle(run *workflow.Run) error {
	tok, err := run.NewToken("approval")
	if err != nil {
		return err
	}
	if err := run.Do("ask", func(context.Context) error {
		called("ask")
		lastToken = tok
		return nil
	}); err != nil {
		return err
	}
	d, err := workflow.WaitFor[Decision](run, "approval", workflow.Within(7*24*time.Hour))
	if errors.Is(err, workflow.ErrTimedOut) {
		if err := run.Do("escalate", func(context.Context) error { called("escalate"); return nil }); err != nil {
			return err
		}
		return run.SetOutput("escalated")
	}
	if err != nil {
		return err
	}
	return run.SetOutput(d)
}

// Later sleeps an hour, then waits for "go" without a timeout.
type Later struct{}

func (Later) Handle(run *workflow.Run) error {
	if err := run.Sleep(time.Hour); err != nil {
		return err
	}
	v, err := workflow.WaitFor[int](run, "go")
	if err != nil {
		return err
	}
	return run.SetOutput(v)
}

// Twice waits for "a" (an hour at most), then sleeps ten days.
type Twice struct{}

func (Twice) Handle(run *workflow.Run) error {
	if err := run.Wait("a", workflow.Within(time.Hour)); err != nil {
		return err
	}
	if err := run.Sleep(10 * 24 * time.Hour); err != nil {
		return err
	}
	return run.Do("end", func(context.Context) error { called("end"); return nil })
}

func init() {
	workflow.Register[Approval]("test.approval")
	workflow.Register[Later]("test.later")
	workflow.Register[Twice]("test.twice")
}

func TestWaitForAResume(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Approval{Doc: "d1"})
	e.run()
	if info := e.find(id); info.Status != workflow.StatusWaiting || !info.WakeAt.Equal(e.clock.Now().Add(7*24*time.Hour)) {
		t.Fatalf("not waiting: %+v", info.RunRecord)
	}
	if err := workflow.Resume(e.ctx, id, "approval", Decision{Approved: true, By: "ann"}); err != nil {
		t.Fatal(err)
	}
	e.run()
	info := e.find(id)
	var d Decision
	if info.Status != workflow.StatusCompleted || info.DecodeOutput(&d) != nil || !d.Approved || d.By != "ann" || count("ask") != 1 {
		t.Fatalf("after the resume: %+v %s", info.RunRecord, info.Output)
	}
	if err := workflow.Resume(e.ctx, id, "approval", Decision{}); !errors.Is(err, workflow.ErrRunFinished) {
		t.Errorf("a resume of a finished run: %v", err)
	}
	if err := workflow.Resume(e.ctx, "nope", "approval", nil); !errors.Is(err, workflow.ErrNotFound) {
		t.Errorf("a resume of no run: %v", err)
	}
	// The week's timer, now stale, changes nothing.
	e.travel(8 * 24 * time.Hour)
	if count("escalate") != 0 || e.find(id).Status != workflow.StatusCompleted {
		t.Error("the stale timer ran the run")
	}
}

func TestWaitTimesOut(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Approval{Doc: "d2"})
	e.run()
	e.travel(7*24*time.Hour - time.Minute)
	if e.find(id).Status != workflow.StatusWaiting {
		t.Fatal("timed out early")
	}
	e.travel(time.Minute)
	info := e.find(id)
	if info.Status != workflow.StatusCompleted || string(info.Output) != `"escalated"` || count("escalate") != 1 {
		t.Fatalf("after the timeout: %+v", info.RunRecord)
	}
	if s := info.Steps[2]; s.Kind != workflow.KindWait || s.Status != workflow.StepTimedOut {
		t.Errorf("wait record %+v", s)
	}
}

func TestAResumeBeforeTheWaitIsKept(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Later{})
	e.run()
	if err := workflow.Resume(e.ctx, id, "go", 7); err != nil {
		t.Fatal(err)
	}
	if err := workflow.Resume(e.ctx, id, "go", 8); err != nil {
		t.Fatal("a second resume:", err)
	}
	e.travel(time.Hour)
	if info := e.find(id); info.Status != workflow.StatusCompleted || string(info.Output) != "7" {
		t.Fatalf("%+v %s", info.RunRecord, info.Output)
	}
}

func TestTokens(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Approval{Doc: "d3"})
	e.run()
	tok := lastToken
	if !strings.HasPrefix(tok, id+".") || len(tok) < len(id)+30 {
		t.Fatalf("token %q", tok)
	}
	for _, bad := range []string{"", "x", id, id + ".nope", "nope." + strings.TrimPrefix(tok, id+".")} {
		if err := workflow.ResumeToken(e.ctx, bad, Decision{}); !errors.Is(err, workflow.ErrInvalidToken) {
			t.Errorf("token %q: %v", bad, err)
		}
	}
	if err := workflow.ResumeToken(e.ctx, tok, Decision{Approved: true, By: "bo"}); err != nil {
		t.Fatal(err)
	}
	e.run()
	if info := e.find(id); info.Status != workflow.StatusCompleted || !strings.Contains(string(info.Output), `"bo"`) {
		t.Fatalf("%+v %s", info.RunRecord, info.Output)
	}
}

func TestOneTimerAtATime(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Twice{})
	e.run()
	if err := workflow.Resume(e.ctx, id, "a", nil); err != nil {
		t.Fatal(err)
	}
	e.run()
	// The wait's timer (an hour) and the sleep's (ten days) are queued;
	// the wait's goes when it fires.
	e.travel(time.Hour)
	if len(e.queue) != 1 || e.queue[0].wake.IsZero() {
		t.Fatalf("queue after the wait's timer: %+v", e.queue)
	}
	// Extra advances do not queue more timers.
	for range 3 {
		if err := e.m.Advance(e.ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.queue) != 1 {
		t.Fatalf("queue after extra advances: %+v", e.queue)
	}
	e.travel(10 * 24 * time.Hour)
	if e.find(id).Status != workflow.StatusCompleted || count("end") != 1 {
		t.Fatal("not completed")
	}
}

// racyStore resumes the run when the advance releases it as waiting,
// after the wait found no resume: the resume finds the run running.
type racyStore struct {
	*workflow.Memory
	m      func() *workflow.Manager
	ctx    context.Context
	once   bool
	resume error
}

func (s *racyStore) Release(ctx context.Context, id, owner string, u workflow.RunUpdate) (bool, error) {
	if u.Status == workflow.StatusWaiting && !s.once {
		s.once = true
		s.resume = s.m().Resume(s.ctx, id, "approval", Decision{Approved: true})
	}
	return s.Memory.Release(ctx, id, owner, u)
}

func TestAResumeDuringTheAdvanceWakesTheRun(t *testing.T) {
	var e *env
	store := &racyStore{Memory: workflow.NewMemory(), m: func() *workflow.Manager { return e.m }, ctx: context.Background()}
	e = newEnvWith(t, store)
	id, _ := workflow.Start(e.ctx, Approval{Doc: "d4"})
	e.run()
	if store.resume != nil {
		t.Fatal(store.resume)
	}
	if info := e.find(id); info.Status != workflow.StatusCompleted {
		t.Fatalf("the resume was lost: %+v", info.RunRecord)
	}
}

// lateStore lets a resume read the run while it advances, and save its
// payload only after the advance suspended on the wait and looked for
// resumes: the resume's copy of the run says running, but the run waits.
type lateStore struct {
	*workflow.Memory
	m          func() *workflow.Manager
	start      sync.Once
	released   bool // by the advance, as waiting: only the advance's goroutine uses it
	saved      sync.Once
	read, save chan struct{}
	done       chan error
}

func (s *lateStore) Release(ctx context.Context, id, owner string, u workflow.RunUpdate) (bool, error) {
	if u.Status == workflow.StatusWaiting {
		s.start.Do(func() {
			go func() { s.done <- s.m().Resume(context.Background(), id, "approval", Decision{Approved: true}) }()
			<-s.read // the resume has read the run, running
		})
		s.released = true
	}
	return s.Memory.Release(ctx, id, owner, u)
}

func (s *lateStore) AddResume(ctx context.Context, id, name string, payload json.RawMessage, now time.Time) (bool, error) {
	close(s.read)
	<-s.save
	return s.Memory.AddResume(ctx, id, name, payload, now)
}

func (s *lateStore) Resume(ctx context.Context, id, name string) (json.RawMessage, bool, error) {
	p, ok, err := s.Memory.Resume(ctx, id, name)
	if s.released {
		s.saved.Do(func() { close(s.save) }) // the advance looked again, and found nothing yet
	}
	return p, ok, err
}

func TestAResumeSavedAfterTheRunSuspendedWakesIt(t *testing.T) {
	var e *env
	store := &lateStore{Memory: workflow.NewMemory(), m: func() *workflow.Manager { return e.m },
		read: make(chan struct{}), save: make(chan struct{}), done: make(chan error, 1)}
	e = newEnvWith(t, store)
	id, _ := workflow.Start(e.ctx, Approval{Doc: "d5"})
	e.run()
	if err := <-store.done; err != nil {
		t.Fatal(err)
	}
	e.run()
	if info := e.find(id); info.Status != workflow.StatusCompleted {
		t.Fatalf("the resume was lost: %+v", info.RunRecord)
	}
}

func TestResumeRoute(t *testing.T) {
	r := routing.New()
	workflow.Routes(r, "")
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, workflow.WithRouter(r))
	old := workflow.Default()
	workflow.SetDefault(e.m) // the route uses the default manager
	t.Cleanup(func() { workflow.SetDefault(old) })

	id, _ := workflow.Start(e.ctx, Approval{Doc: "d5"})
	e.run()
	u, err := workflow.ResumeURL(e.ctx, lastToken)
	if err != nil || u != "http://localhost/_workflow/resume/"+lastToken {
		t.Fatalf("ResumeURL = %q, %v", u, err)
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(stdhttp.MethodPost, path, strings.NewReader(body)))
		return w
	}
	path := strings.TrimPrefix(u, "http://localhost")
	if w := post(path, "{nope"); w.Code != 422 {
		t.Errorf("bad JSON: %d", w.Code)
	}
	if w := post("/_workflow/resume/"+id+".x", "{}"); w.Code != 404 {
		t.Errorf("unknown token: %d", w.Code)
	}
	if w := post(path, `{"approved":true,"by":"web"}`); w.Code != 202 {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
	e.run()
	var d Decision
	if info := e.find(id); info.DecodeOutput(&d) != nil || d.By != "web" {
		t.Fatalf("%+v %s", info.RunRecord, info.Output)
	}
	if w := post(path, `{}`); w.Code != 409 {
		t.Errorf("finished: %d", w.Code)
	}
	var body map[string]any
	_ = json.Unmarshal(post(path, `{}`).Body.Bytes(), &body)
	if body["message"] == nil {
		t.Errorf("body %v", body)
	}
}
