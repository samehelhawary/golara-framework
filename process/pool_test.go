package process

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Source: ProcessTest::testProcessPool, testInvokedProcessPoolCount
func TestProcessPool(t *testing.T) {
	f := NewFactory()
	pool := f.Pool(func(p *Pool) {
		p.Command(os.Args[0], "out:first").Env(helperEnv)
		p.Command(os.Args[0], "out:second").Env(helperEnv)
	})
	rp, err := pool.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rp.Len() != 2 {
		t.Fatalf("len = %d", rp.Len())
	}
	res, err := rp.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if !res.At(0).Successful() || !res.At(1).Successful() || !res.Successful() || res.Failed() {
		t.Error("pool failed")
	}
	if res.At(0).Output() != "first\n" || res.Get("1").Output() != "second\n" || res.Len() != 2 {
		t.Errorf("outputs %q %q", res.At(0).Output(), res.At(1).Output())
	}
}

// Source: ProcessTest::testProcessPoolFailed
func TestProcessPoolFailed(t *testing.T) {
	f := NewFactory().Fake(FakeMap{"cat *": FakeResult{ExitCode: 1}})
	res, err := f.Concurrently(ctx, func(p *Pool) {
		p.Command(os.Args[0], "out:ok").Env(helperEnv)
		p.Shell("cat test")
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.At(0).Successful() || !res.At(1).Failed() || !res.Failed() {
		t.Error("expected the second process to fail")
	}
}

// Source: ProcessTest::testProcessPoolCanReceiveOutputForEachProcessViaStartMethod
func TestProcessPoolOutputCallback(t *testing.T) {
	f := NewFactory()
	var mu sync.Mutex
	out := map[string][]string{}
	rp, err := f.Pool(func(p *Pool) {
		p.Command(os.Args[0], "out:a").Env(helperEnv)
		p.Command(os.Args[0], "out:b").Env(helperEnv)
	}).Start(ctx, func(typ OutputType, buf, key string) {
		mu.Lock()
		out[key+string(typ)] = append(out[key+string(typ)], buf)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	res, _ := rp.Wait()
	if len(out["0out"]) == 0 || len(out["1out"]) == 0 || res.At(1).Output() != "b\n" {
		t.Errorf("output %v", out)
	}
}

// Source: ProcessTest::testInvokedProcessPoolCanBeIterated,
// testProcessPoolResultsCanBeIterated, testProcessPoolResultsCanBeEvaluatedByName
func TestProcessPoolNamed(t *testing.T) {
	f := NewFactory()
	build := func(p *Pool) {
		p.As("first").Command(os.Args[0], "out:one").Env(helperEnv)
		p.As("second").Command(os.Args[0], "out:two").Env(helperEnv)
	}
	rp, err := f.Pool(build).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k, p := range rp.All() {
		keys = append(keys, k)
		if p == nil {
			t.Error("nil process")
		}
	}
	if fmt.Sprint(keys) != "[first second]" || rp.Get("second") == nil || rp.Get("third") != nil {
		t.Errorf("keys %v", keys)
	}
	for range rp.All() {
		break
	}
	res, _ := rp.Wait()
	got := map[string]bool{}
	for k, r := range res.All() {
		got[k] = r.Successful()
	}
	for range res.All() {
		break
	}
	if !got["first"] || !got["second"] || len(got) != 2 {
		t.Errorf("results %v", got)
	}
	if res.Get("first").Output() != "one\n" || res.Get("second").Output() != "two\n" || res.Get("x") != nil {
		t.Error("by name")
	}
	if len(res.Collect()) != 2 {
		t.Error("Collect")
	}
}

// Source: ProcessTest::testQuietProcessesInPoolsCanThrow
func TestProcessPoolQuietThrow(t *testing.T) {
	res, err := NewFactory().Concurrently(ctx, func(p *Pool) {
		p.Quietly().Command(os.Args[0], "out:x", "exit:1").Env(helperEnv)
	})
	if err != nil {
		t.Fatal(err)
	}
	var fe *FailedError
	if !res.Failed() || !errors.As(res.At(0).Throw(), &fe) || res.At(0).Output() != "" {
		t.Errorf("result %+v", res.At(0))
	}
}

// Source: ProcessTest::testFakeInvokedProcessPoolCanBeStopped
func TestFakePoolStop(t *testing.T) {
	f := NewFactory().Fake(func(Spec) any { return Describe().RunsFor(10) })
	rp, err := f.Pool(func(p *Pool) {
		p.Shell("sleep 100")
		p.Shell("sleep 100")
	}).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(rp.Running()); n != 2 {
		t.Fatalf("running = %d", n)
	}
	rp.Signal(nil)
	rp.Stop(time.Second)
	if n := len(rp.Running()); n != 0 {
		t.Errorf("running after stop = %d", n)
	}
}

// Limit runs at most n processes at a time.
func TestPoolLimit(t *testing.T) {
	var mu sync.Mutex
	active, peak := 0, 0
	f := NewFactory().Fake(func(Spec) any {
		mu.Lock()
		active++
		peak = max(peak, active)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		active--
		mu.Unlock()
		return "x"
	})
	var outMu sync.Mutex
	var keys []string
	res, err := f.Pool(func(p *Pool) {
		for i := 0; i < 6; i++ {
			p.Shell(fmt.Sprintf("job %d", i))
		}
	}).Limit(2).Run(ctx, func(_ OutputType, _, key string) {
		outMu.Lock()
		keys = append(keys, key)
		outMu.Unlock()
	})
	if err != nil || res.Len() != 6 || !res.Successful() {
		t.Fatalf("%v %v", res, err)
	}
	if peak > 2 {
		t.Errorf("peak concurrency = %d", peak)
	}
	slices.Sort(keys)
	if len(keys) != 6 {
		t.Errorf("keys %v", keys)
	}
	// A start error is returned with the other results.
	boom := errors.New("boom")
	f = NewFactory().Fake(FakeMap{"bad": boom, "*": "ok"})
	res, err = f.Pool(func(p *Pool) { p.Shell("good"); p.Shell("bad") }).Limit(1).Run(ctx)
	if !errors.Is(err, boom) || res.At(0).Output() != "ok\n" {
		t.Errorf("%v %v", res, err)
	}
	if _, err := f.Pool(func(p *Pool) { p.Shell("good"); p.Shell("bad") }).Start(ctx); !errors.Is(err, boom) {
		t.Errorf("Start err = %v", err)
	}
	if _, err := f.Pool(func(p *Pool) { p.Shell("bad") }).Run(ctx); !errors.Is(err, boom) {
		t.Errorf("Run err = %v", err)
	}
}

// Pool builder helpers create joined processes.
func TestPoolBuilders(t *testing.T) {
	f := NewFactory().Fake()
	res, err := f.Pool(func(p *Pool) {
		p.Dir(".").Shell("a")
		p.Env(map[string]string{"A": "1"}).Shell("b")
		p.Timeout(time.Second).Shell("c")
		p.Input("x").Shell("d")
	}).Run(ctx)
	if err != nil || res.Len() != 4 {
		t.Fatalf("%v %v", res, err)
	}
	f.AssertRanInOrder(t, "a", "b", "c", "d")
	prev := SetDefault(f)
	defer SetDefault(prev)
	if res, err := Concurrently(ctx, func(p *Pool) { p.Shell("e") }); err != nil || res.Len() != 1 {
		t.Errorf("%v %v", res, err)
	}
	if res, err := NewPool(func(p *Pool) { p.Shell("f") }).Run(ctx); err != nil || res.Len() != 1 {
		t.Errorf("%v %v", res, err)
	}
	empty := &PoolResults{results: []*Result{nil}, keys: []string{"0"}}
	if empty.Successful() {
		t.Error("nil result successful")
	}
}

// Source: ProcessTest::testProcessPipe, testProcessSimplePipe (the second
// step is faked too, so the test runs on every platform)
func TestProcessPipe(t *testing.T) {
	f := NewFactory().Fake(FakeMap{
		"cat *":  "Hello, world\nfoo\nbar",
		"grep *": func(s Spec) any { return grep(s.Input, "foo") },
	})
	r, err := f.Pipe(func(p *Pipe) {
		p.Shell("cat test")
		p.Shell(`grep -i "foo"`)
	}).Run(ctx)
	if err != nil || r.Output() != "foo\n" {
		t.Errorf("%q %v", r.Output(), err)
	}
	prev := SetDefault(f)
	defer SetDefault(prev)
	r, err = PipeShell(ctx, "cat test", `grep -i "foo"`)
	if err != nil || r.Output() != "foo\n" {
		t.Errorf("simple pipe: %q %v", r.Output(), err)
	}
}

func grep(in, word string) string {
	var out []string
	for _, l := range strings.Split(in, "\n") {
		if strings.Contains(l, word) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// Source: ProcessTest::testProcessPipe with a real grep, as in the source
func TestProcessPipeRealGrep(t *testing.T) {
	unixOnly(t)
	f := NewFactory().Fake(FakeMap{"cat *": "Hello, world\nfoo\nbar"})
	r, err := f.PipeShell(ctx, "cat test", `grep -i "foo"`)
	if err != nil || r.Output() != "foo\n" {
		t.Errorf("%q %v", r.Output(), err)
	}
}

// Source: ProcessTest::testProcessPipeFailed, testProcessSimplePipeFailed
func TestProcessPipeFailed(t *testing.T) {
	f := NewFactory().Fake(FakeMap{"cat *": FakeResult{ExitCode: 1}, "grep *": "never"})
	r, err := f.PipeShell(ctx, "cat test", `grep -i "foo"`)
	if err != nil || !r.Failed() {
		t.Errorf("%v %v", r, err)
	}
	f.AssertNotRan(t, `grep -i "foo"`)
}

// Pipe output callbacks receive each step's key; a start error stops the
// pipe.
func TestPipeOutputAndErrors(t *testing.T) {
	boom := errors.New("boom")
	f := NewFactory().Fake(FakeMap{"one": "1", "two": "2", "bad": boom})
	var got []string
	r, err := f.Pipe(func(p *Pipe) {
		p.As("first").Shell("one")
		p.Shell("two")
	}).Run(ctx, func(_ OutputType, buf, key string) { got = append(got, key+"="+buf) })
	if err != nil || r.Output() != "2\n" || fmt.Sprint(got) != "[first=1\n 1=2\n]" {
		t.Errorf("%q %v %q", r.Output(), err, got)
	}
	if _, err := f.Pipe(func(p *Pipe) { p.Shell("bad"); p.Shell("one") }).Run(ctx); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	if _, err := f.Pipe(func(*Pipe) {}).Run(ctx); err == nil {
		t.Error("empty pipe ran")
	}
	prev := SetDefault(f)
	defer SetDefault(prev)
	r, err = NewPipe(func(p *Pipe) { p.Dir(".").Shell("one"); p.Command("two") }).Run(ctx)
	if err != nil || r.Output() != "2\n" {
		t.Errorf("%v %v", r, err)
	}
}
