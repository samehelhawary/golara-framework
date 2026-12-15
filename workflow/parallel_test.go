package workflow_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/workflow"
	"github.com/samehelhawary/golara-framework/workflow/workflowtest"
)

// Quotes asks three suppliers at once; "slow" fails its first tries.
type Quotes struct{}

var (
	slowFails atomic.Int32
	// arrived counts the first tries; each waits until all three have
	// started, which only happens when they run at once.
	arrived  atomic.Int32
	together atomic.Bool
)

func quote(name string, price int) func(context.Context) (int, error) {
	return func(context.Context) (int, error) {
		called(name)
		if arrived.Add(1) <= 3 {
			deadline := time.Now().Add(5 * time.Second)
			for arrived.Load() < 3 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if arrived.Load() >= 3 {
				together.Store(true)
			}
		}
		if name == "slow" && slowFails.Add(-1) >= 0 {
			return 0, errors.New("busy")
		}
		return price, nil
	}
}

func (Quotes) Handle(run *workflow.Run) error {
	a := workflow.Go(run, "fast", quote("fast", 10))
	b := workflow.Go(run, "slow", quote("slow", 7), workflow.Backoff(time.Minute))
	c := workflow.Go(run, "mid", quote("mid", 12))
	best := 0
	for _, f := range []*workflow.Future[int]{a, b, c} {
		p, err := f.Wait()
		if err != nil {
			return err
		}
		if best == 0 || p < best {
			best = p
		}
	}
	if err := run.Sleep(time.Hour); err != nil {
		return err
	}
	return run.SetOutput(best)
}

// Forgets sleeps (or returns) with a future it did not wait for.
type Forgets struct {
	Return bool `json:"return"`
}

func (w Forgets) Handle(run *workflow.Run) error {
	workflow.Go(run, "lost", func(context.Context) (int, error) { called("lost"); return 1, nil })
	if w.Return {
		return nil
	}
	return run.Sleep(time.Minute)
}

func init() {
	workflow.Register[Quotes]("test.quotes")
	workflow.Register[Forgets]("test.forgets")
}

func TestStepsRunInParallel(t *testing.T) {
	reset()
	slowFails.Store(2)
	arrived.Store(0)
	together.Store(false)
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Quotes{})
	e.run()
	if !together.Load() {
		t.Error("the three steps did not run at once")
	}
	info := e.find(id)
	if info.Status != workflow.StatusSleeping || !info.WakeAt.Equal(e.clock.Now().Add(time.Minute)) {
		t.Fatalf("after the first advance: %+v %+v", info.RunRecord, info.Steps)
	}
	// Each future is a step of its own, in the order Handle called Go.
	for i, want := range []string{"fast", "slow", "mid"} {
		if s := info.Steps[i]; s.Name != want {
			t.Errorf("step %d is %q, want %q", i+1, s.Name, want)
		}
	}
	e.travel(time.Minute)
	e.travel(time.Minute)
	e.travel(time.Hour)
	info = e.find(id)
	if info.Status != workflow.StatusCompleted || string(info.Output) != "7" {
		t.Fatalf("%+v", info.RunRecord)
	}
	if count("fast") != 1 || count("mid") != 1 || count("slow") != 3 {
		t.Errorf("calls %v", calls)
	}
}

func TestUnwaitedFutures(t *testing.T) {
	for _, ret := range []bool{false, true} {
		reset()
		r := workflowtest.Start(t, Forgets{Return: ret})
		r.AssertFailed("not waited for")
		if count("lost") != 1 {
			t.Errorf("the future did not finish in its advance: %v", calls)
		}
	}
}

// Versioned changed between deploys: version is the deployed code.
type Versioned struct{}

var version atomic.Int32

func (Versioned) Handle(run *workflow.Run) error {
	do := func(name string) error {
		return run.Do(name, func(context.Context) error { called(fmt.Sprint(run.ID(), " ", name)); return nil })
	}
	if err := do("a"); err != nil {
		return err
	}
	if err := run.Sleep(time.Hour); err != nil {
		return err
	}
	switch version.Load() {
	case 2:
		if run.Changed("b") {
			if err := do("b"); err != nil {
				return err
			}
		}
	case 3: // every old run is gone: b always, and Changed removed
		if err := do("b"); err != nil {
			return err
		}
	}
	if err := do("c"); err != nil {
		return err
	}
	if err := run.Sleep(time.Hour); err != nil {
		return err
	}
	return do("d")
}

func init() { workflow.Register[Versioned]("test.versioned") }

func TestChanged(t *testing.T) {
	reset()
	version.Store(1)
	e := newEnv(t)
	past, _ := workflow.Start(e.ctx, Versioned{}) // will pass the point before the deploy
	e.run()
	e.travel(time.Hour)
	before, _ := workflow.Start(e.ctx, Versioned{}) // sleeping before the point at the deploy
	e.run()

	version.Store(2) // deploy
	after, _ := workflow.Start(e.ctx, Versioned{})
	e.run()
	e.travel(time.Hour)
	e.travel(time.Hour)
	for id, wantB := range map[string]bool{past: false, before: true, after: true} {
		info := e.find(id)
		if info.Status != workflow.StatusCompleted {
			t.Fatalf("%s: %+v %+v", id, info.RunRecord, info.Steps)
		}
		if got := count(id+" b") == 1; got != wantB {
			t.Errorf("run that b ran in: %v, want %v", got, wantB)
		}
	}

	// Version 3 drops the Changed call; runs recorded with its marker
	// still replay.
	reset()
	version.Store(2)
	mid, _ := workflow.Start(e.ctx, Versioned{})
	e.run()
	e.travel(time.Hour) // a, sleep, marker, b, c, sleep
	version.Store(3)
	e.travel(time.Hour)
	if info := e.find(mid); info.Status != workflow.StatusCompleted || count(mid+" b") != 1 || count(mid+" d") != 1 {
		t.Fatalf("after dropping Changed: %+v %+v %v", info.RunRecord, info.Steps, calls)
	}
}

// TwiceChanged asks for one change twice.
type TwiceChanged struct{}

func (TwiceChanged) Handle(run *workflow.Run) error {
	run.Changed("x")
	run.Changed("x")
	return nil
}

func init() { workflow.Register[TwiceChanged]("test.twicechanged") }

func TestChangedNamesAreUnique(t *testing.T) {
	workflowtest.Start(t, TwiceChanged{}).AssertFailed(`changed "x"`)
}

func TestParallelStepsOnTheDatabaseStore(t *testing.T) {
	reset()
	slowFails.Store(1)
	arrived.Store(0)
	store, _ := sqliteStore(t)
	e := newEnvWith(t, store)
	id, _ := workflow.Start(e.ctx, Quotes{})
	e.run()
	e.travel(time.Minute)
	e.travel(time.Hour)
	if info := e.find(id); info.Status != workflow.StatusCompleted || string(info.Output) != "7" || len(info.Steps) != 4 {
		t.Fatalf("%+v %+v", info.RunRecord, info.Steps)
	}
	if count("fast") != 1 || count("slow") != 2 {
		t.Errorf("calls %v", calls)
	}
}
