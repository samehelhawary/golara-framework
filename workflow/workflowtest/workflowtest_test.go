package workflowtest_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/workflow"
	"github.com/samehelhawary/golara-framework/workflow/workflowtest"
)

type Approval struct {
	By string `json:"by"`
}

// Onboard is the documentation's example.
type Onboard struct {
	UserID int64 `json:"user_id"`
}

var mailsSent int

func (w Onboard) Handle(run *workflow.Run) error {
	user, err := workflow.Step(run, "load user", func(context.Context) (string, error) {
		return fmt.Sprintf("user-%d", w.UserID), nil
	})
	if err != nil {
		return err
	}
	if err := run.Do("welcome mail", func(context.Context) error { mailsSent++; return nil }); err != nil {
		return err
	}
	if err := run.Sleep(3 * 24 * time.Hour); err != nil {
		return err
	}
	approval, err := workflow.WaitFor[Approval](run, "manager approval", workflow.Within(7*24*time.Hour))
	if errors.Is(err, workflow.ErrTimedOut) {
		return run.Do("escalate", func(context.Context) error { return nil })
	}
	if err != nil {
		return err
	}
	return run.SetOutput(map[string]any{"user": user, "approved_by": approval.By})
}

// Charge charges a card, retried with backoff.
type Charge struct{}

func (Charge) Handle(run *workflow.Run) error {
	id, err := workflow.Step(run, "charge", func(context.Context) (string, error) {
		return "", errors.New("the real gateway is not called in tests")
	}, workflow.Tries(3), workflow.Backoff(time.Minute))
	if err != nil {
		return err
	}
	return run.SetOutput(id)
}

// Signup starts an Onboard.
func signup(ctx context.Context, userID int64) error {
	_, err := workflow.StartOnce(ctx, fmt.Sprint("onboard:", userID), Onboard{UserID: userID})
	return err
}

func init() {
	workflow.Register[Onboard]("workflowtest.onboard")
	workflow.Register[Charge]("workflowtest.charge")
}

func TestTheDocumentedExample(t *testing.T) {
	mailsSent = 0
	r := workflowtest.Start(t, Onboard{UserID: 42}, workflowtest.MockStep("welcome mail", nil))
	r.AssertStepRan("load user").AssertStepRan("welcome mail").AssertSleeping()
	if mailsSent != 0 {
		t.Error("the mocked step ran")
	}
	r.AssertSleepingUntil(time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC))
	r.Travel(3 * 24 * time.Hour)
	r.AssertWaiting("manager approval")
	r.Resume("manager approval", Approval{By: "ana"})
	r.AssertCompleted().AssertOutput(map[string]any{"approved_by": "ana", "user": "user-42"})
	r.AssertStepNotRan("escalate")
}

func TestTimeouts(t *testing.T) {
	r := workflowtest.Start(t, Onboard{UserID: 1})
	r.Travel(10 * 24 * time.Hour)
	r.AssertCompleted().AssertStepRan("escalate")
	if got := r.Clock().Now(); !got.Equal(time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("clock %v", got)
	}
}

func TestMockedResultsAndRetries(t *testing.T) {
	r := workflowtest.Start(t, Charge{}, workflowtest.MockStep("charge", "ch_123"))
	r.AssertCompleted().AssertOutput("ch_123").AssertStepTries("charge", 1)

	r = workflowtest.Start(t, Charge{}, workflowtest.MockStep("charge", errors.New("declined")))
	r.AssertSleeping().AssertStepTries("charge", 1)
	r.Travel(time.Minute).AssertStepTries("charge", 2)
	r.Travel(time.Minute).AssertFailed(`step "charge" failed after 3 tries`, "declined")

	r = workflowtest.Start(t, Charge{}, workflowtest.MockStep("charge", workflow.Fatal(errors.New("stolen card"))))
	r.AssertFailed("stolen card").AssertStepTries("charge", 1)
}

func TestTokensCancelAndAttributes(t *testing.T) {
	r := workflowtest.Start(t, Onboard{UserID: 7}, workflowtest.StartOptions(workflow.Attribute("team", "eu")))
	r.AssertAttribute("team", "eu")
	r.Travel(3 * 24 * time.Hour).Cancel().AssertCancelled()
	if err := workflow.Resume(r.Context(), r.ID(), "manager approval", Approval{}); !errors.Is(err, workflow.ErrRunFinished) {
		t.Errorf("resume after cancel: %v", err)
	}
}

// recorder is a testing.TB that keeps failures instead of failing.
type recorder struct {
	testing.TB
	mu   sync.Mutex
	errs []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
	r.mu.Unlock()
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	runtime.Goexit()
}

func (r *recorder) Helper() {}

// failures runs fn with a recorder, in its own goroutine for Fatalf.
func failures(t *testing.T, fn func(tb testing.TB)) string {
	rec := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(rec)
	}()
	<-done
	return strings.Join(rec.errs, "\n")
}

func TestFailedAssertionsSayWhy(t *testing.T) {
	got := failures(t, func(tb testing.TB) {
		r := workflowtest.Start(tb, Onboard{UserID: 1})
		r.AssertCompleted().AssertWaiting("manager approval").AssertOutput("x").AssertStepRan("escalate")
	})
	for _, want := range []string{
		"is sleeping, want completed", `step "load user" completed`, `want waiting on "manager approval"`,
		`has no output, want "x"`, `step "escalate" never ran`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestNondeterminismFailsInTests(t *testing.T) {
	// Every advance replays Handle, as on the workers: one that asks
	// for other steps on the replay fails the run.
	r := workflowtest.Start(t, Reroll{})
	r.Travel(time.Minute).AssertFailed("nondeterministic")
}

// Reroll names its first step differently on every advance.
type Reroll struct{}

func (Reroll) Handle(run *workflow.Run) error {
	if err := run.Do(fmt.Sprintf("roll %d", rand.IntN(1_000_000)), func(context.Context) error { return nil }); err != nil {
		return err
	}
	return run.Sleep(time.Minute)
}

func init() { workflow.Register[Reroll]("workflowtest.reroll") }

func TestFake(t *testing.T) {
	f := workflowtest.Fake(t)
	ctx := context.Background()
	for _, id := range []int64{1, 2, 2} {
		if err := signup(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	workflowtest.AssertStarted(t, f, func(w Onboard) bool { return w.UserID == 2 })
	workflowtest.AssertStartedTimes[Onboard](t, f, 2)
	workflowtest.AssertNotStarted[Charge](t, f)
	if s := f.Starts(); len(s) != 2 || s[1].Key != "onboard:2" || s[1].Name != "workflowtest.onboard" {
		t.Errorf("starts %+v", s)
	}
	got := failures(t, func(tb testing.TB) {
		workflowtest.AssertStarted(tb, f, func(w Onboard) bool { return w.UserID == 9 })
		workflowtest.AssertNothingStarted(tb, f)
	})
	if !strings.Contains(got, "no matching workflowtest_test.Onboard was started") || !strings.Contains(got, "2 workflows were started") {
		t.Errorf("failures:\n%s", got)
	}
}
