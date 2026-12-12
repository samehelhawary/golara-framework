package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTB records the failures an assertion reports.
type fakeTB struct {
	*testing.T
	mu   sync.Mutex
	msgs []string
}

func (f *fakeTB) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, fmt.Sprintf(format, args...))
}

func (f *fakeTB) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs
	f.msgs = nil
	return m
}

// passes checks fn reports nothing; fails checks it reports want.
func (f *fakeTB) passes(fn func()) {
	f.Helper()
	fn()
	if got := f.take(); len(got) > 0 {
		f.T.Errorf("unexpected failures: %q", got)
	}
}

func (f *fakeTB) fails(want string, fn func()) {
	f.Helper()
	fn()
	got := f.take()
	for _, m := range got {
		if strings.Contains(m, want) {
			return
		}
	}
	f.T.Errorf("expected a failure containing %q, got %q", want, got)
}

type fakeJobA struct {
	Name string `json:"name"`
}

func (fakeJobA) Handle(context.Context) error { return nil }

type fakeJobB struct {
	N int `json:"n"`
}

func (fakeJobB) Handle(context.Context) error { return nil }

type delayedFakeJob struct{}

func (delayedFakeJob) Handle(context.Context) error { return nil }
func (delayedFakeJob) Options() Options             { return Options{Delay: 5 * time.Second} }

// unserializableJob cannot be encoded as JSON.
type unserializableJob struct {
	Fn func() `json:"fn"`
}

func (unserializableJob) Handle(context.Context) error { return nil }

func init() {
	Register[fakeJobA]("Tests.FakeJobA")
	Register[fakeJobB]("Tests.FakeJobB")
	Register[delayedFakeJob]("Tests.DelayedFakeJob")
	Register[unserializableJob]("Tests.UnserializableJob")
}

func fakeSetup(t *testing.T, opts ...FakeOption) (*Manager, *QueueFake, *fakeTB) {
	t.Helper()
	m, _ := newTestManager(t)
	return m, Fake(t, m, opts...), &fakeTB{T: t}
}

func fakePush(t *testing.T, m *Manager, conn string, job Handler, o PushOptions) {
	t.Helper()
	c, err := m.Connection(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PushJob(context.Background(), job, o); err != nil {
		t.Fatal(err)
	}
}

// Source: SupportTestingQueueFakeTest::testAssertPushed, testAssertPushedWithClosure,
// testItCanAssertAgainstDataWithPush.
func TestQueueFakeAssertPushed(t *testing.T) {
	m, f, rec := fakeSetup(t)
	rec.fails("[queue.fakeJobA] job was not pushed", func() { AssertPushed[fakeJobA](rec, f) })

	fakePush(t, m, "memory", fakeJobA{Name: "x"}, PushOptions{})
	rec.passes(func() {
		AssertPushed[fakeJobA](rec, f)
		AssertPushed(rec, f, func(j fakeJobA) bool { return j.Name == "x" })
		AssertPushedOnce[fakeJobA](rec, f)
		AssertNotPushed[fakeJobB](rec, f)
	})
	rec.fails("was not pushed", func() { AssertPushed(rec, f, func(j fakeJobA) bool { return j.Name == "y" }) })
	rec.fails("unexpected [queue.fakeJobA] job was pushed", func() { AssertNotPushed[fakeJobA](rec, f) })
	rec.passes(func() { AssertNotPushed(rec, f, func(j fakeJobA) bool { return j.Name == "y" }) })

	// Nothing reached the memory driver.
	c, _ := m.Connection("memory")
	if n, _ := c.Size(context.Background(), ""); n != 0 {
		t.Errorf("the job was pushed for real: size %d", n)
	}
	if !HasPushed[fakeJobA](f) || HasPushed[fakeJobB](f) || len(Pushed[fakeJobA](f)) != 1 {
		t.Errorf("HasPushed/Pushed")
	}
	if f.Manager() != m {
		t.Errorf("Manager")
	}
}

// Source: testAssertPushedOn, testAssertPushedOnWithClosure, testAssertPushedTimes,
// testAssertCount, testAssertNothingPushed, testQueueSize.
func TestQueueFakeCountsAndQueues(t *testing.T) {
	m, f, rec := fakeSetup(t)
	rec.passes(func() { f.AssertNothingPushed(rec); f.AssertCount(rec, 0) })

	fakePush(t, m, "memory", fakeJobA{Name: "1"}, PushOptions{Queue: "emails"})
	fakePush(t, m, "memory", fakeJobA{Name: "2"}, PushOptions{})
	fakePush(t, m, "sync", fakeJobB{N: 1}, PushOptions{})

	rec.passes(func() {
		AssertPushedOn[fakeJobA](rec, f, "emails")
		AssertPushedOn(rec, f, "emails", func(j fakeJobA) bool { return j.Name == "1" })
		AssertPushedTimes[fakeJobA](rec, f, 2)
		AssertPushedTimes[fakeJobB](rec, f, 1)
		f.AssertCount(rec, 3)
	})
	rec.fails("onto the [emails] queue", func() { AssertPushedOn(rec, f, "emails", func(j fakeJobA) bool { return j.Name == "2" }) })
	rec.fails("pushed 2 times instead of 1 times", func() { AssertPushedOnce[fakeJobA](rec, f) })
	rec.fails("expected 5 jobs to be pushed, but found 3", func() { f.AssertCount(rec, 5) })
	rec.fails("pushed unexpectedly", func() { f.AssertNothingPushed(rec) })

	if f.Size("emails") != 1 || f.Size("") != 2 || f.TotalSize() != 3 {
		t.Errorf("sizes: emails=%d default=%d total=%d", f.Size("emails"), f.Size(""), f.TotalSize())
	}
	if r := PushedRecords[fakeJobB](f); len(r) != 1 || r[0].Connection != "sync" || r[0].UUID == "" {
		t.Errorf("record = %+v", r)
	}
}

// Source: testAssertPushedUsingBulk, testBulkRespectsDelayAttribute,
// testBulkRespectsRuntimeDelay, testDelayedJobs, testDelayedSize,
// testDelayedJobsAreStillPushed, testPendingJobs, testCreationTimeOfOldestPendingJob.
func TestQueueFakeBulkAndDelays(t *testing.T) {
	m, f, rec := fakeSetup(t)
	c, _ := m.Connection("memory")
	ctx := context.Background()
	if err := c.Bulk(ctx, []Handler{fakeJobA{Name: "a"}, delayedFakeJob{}}, "bulk"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Later(ctx, time.Minute, fakeJobB{N: 2}, "bulk"); err != nil {
		t.Fatal(err)
	}
	rec.passes(func() {
		AssertPushedOn[fakeJobA](rec, f, "bulk")
		AssertPushedOn[delayedFakeJob](rec, f, "bulk")
	})
	if got := f.Delayed("bulk"); len(got) != 2 || got[0].Delay != 5*time.Second || got[1].Delay != time.Minute {
		t.Errorf("delayed = %+v", got)
	}
	// Delayed jobs are pending too (testDelayedJobsAreStillPushed).
	if got := f.Pending("bulk"); len(got) != 3 {
		t.Errorf("pending = %+v", got)
	}
	if f.Size("bulk") != 3 || f.DelayedSize("bulk") != 2 || f.TotalSize() != 3 {
		t.Errorf("size = %d total = %d", f.Size("bulk"), f.TotalSize())
	}
	if _, ok := f.CreationTimeOfOldestPendingJob("bulk"); !ok {
		t.Errorf("oldest pending job")
	}
	if _, ok := f.CreationTimeOfOldestPendingJob("nope"); ok {
		t.Errorf("oldest pending job of an empty queue")
	}
	// WithoutDelay (negative) overrides the job's own delay.
	fakePush(t, m, "memory", delayedFakeJob{}, PushOptions{Queue: "q2", Delay: -1})
	if len(f.Pending("q2")) != 1 {
		t.Errorf("negative delay should mean none")
	}
}

// Source: testItDoesntFakeJobsPassedViaExcept, testAssertPushedWithIgnore.
func TestQueueFakeOnlyAndExcept(t *testing.T) {
	m, f, rec := fakeSetup(t, FakeExcept(Type[fakeJobB]()))
	fakePush(t, m, "memory", fakeJobA{}, PushOptions{})
	fakePush(t, m, "memory", fakeJobB{N: 1}, PushOptions{})
	rec.passes(func() { AssertPushed[fakeJobA](rec, f); AssertNotPushed[fakeJobB](rec, f) })
	c, _ := m.Connection("memory")
	if n, _ := c.Size(context.Background(), ""); n != 1 {
		t.Errorf("the excepted job should reach the driver, size = %d", n)
	}

	m2, f2, rec2 := fakeSetup(t, FakeOnly(Where(func(j fakeJobA) bool { return j.Name == "fake" })))
	fakePush(t, m2, "memory", fakeJobA{Name: "fake"}, PushOptions{})
	fakePush(t, m2, "memory", fakeJobA{Name: "real"}, PushOptions{})
	rec2.passes(func() { AssertPushedTimes[fakeJobA](rec2, f2, 1) })
	f2.Except(Type[fakeJobA]())
	fakePush(t, m2, "memory", fakeJobA{Name: "fake"}, PushOptions{})
	rec2.passes(func() { AssertPushedTimes[fakeJobA](rec2, f2, 1) })
	c2, _ := m2.Connection("memory")
	if n, _ := c2.Size(context.Background(), ""); n != 2 {
		t.Errorf("real pushes = %d", n)
	}
}

// Source: testItCanSerializeAndRestoreJobs.
func TestQueueFakeSerializeAndRestore(t *testing.T) {
	m, f, rec := fakeSetup(t, SerializeAndRestore())
	fakePush(t, m, "memory", fakeJobA{Name: "kept"}, PushOptions{})
	rec.passes(func() { AssertPushed(rec, f, func(j fakeJobA) bool { return j.Name == "kept" }) })
	c, _ := m.Connection("memory")
	if _, err := c.PushJob(context.Background(), unserializableJob{Fn: func() {}}, PushOptions{}); err == nil {
		t.Errorf("an unserializable job should fail the push")
	}
	if _, err := c.PushJob(context.Background(), unregisteredJob{}, PushOptions{}); err == nil {
		t.Errorf("an unregistered job should fail the push")
	}
}

// Source: testItCanInvokeCallbacksBeforeAndAfterPushingFakedJobs,
// testItCanInvokeCallbacksBeforeAndAfterPushingDispatchedJobs.
func TestQueueFakeCallbacks(t *testing.T) {
	m, f, _ := fakeSetup(t, FakeExcept(Type[fakeJobB]()))
	var log []string
	f.BeforePushing(func(job Handler, q string) { log = append(log, fmt.Sprintf("before %T %s", job, q)) }).
		AfterPushing(func(job Handler, q string) { log = append(log, fmt.Sprintf("after %T %s", job, q)) })
	fakePush(t, m, "memory", fakeJobA{}, PushOptions{Queue: "x"})
	fakePush(t, m, "memory", fakeJobB{}, PushOptions{Queue: "y"})
	want := "before queue.fakeJobA x|after queue.fakeJobA x|before queue.fakeJobB y|after queue.fakeJobB y"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("callbacks = %s", got)
	}
}

// Source: testGetRawPushes, testPushedRaw.
func TestQueueFakeRawPushes(t *testing.T) {
	m, f, _ := fakeSetup(t)
	c, _ := m.Connection("memory")
	if _, err := c.PushRaw(context.Background(), []byte(`{"a":1}`), "raw", time.Second); err != nil {
		t.Fatal(err)
	}
	got := f.PushedRaw()
	if len(got) != 1 || string(got[0].Payload) != `{"a":1}` || got[0].Queue != "raw" || got[0].Delay != time.Second || got[0].Connection != "memory" {
		t.Errorf("raw pushes = %+v", got)
	}
	if n, _ := c.Size(context.Background(), "raw"); n != 0 {
		t.Errorf("raw payload reached the driver")
	}
}

// Source: testAssertPushedWithChainUsingClassesOrObjectsArray, testAssertPushedWithoutChain,
// testAssertPushedWithChainSameJobDifferentChains, testAssertPushedWithChainErrorHandling.
func TestQueueFakeChains(t *testing.T) {
	m, f, rec := fakeSetup(t)
	chained := func(jobs ...Handler) context.Context {
		refs := make([]chainRef, len(jobs))
		for i, j := range jobs {
			name, cmd, err := m.encodeCommand(j)
			if err != nil {
				t.Fatal(err)
			}
			refs[i] = chainRef{CommandName: name, Command: cmd}
		}
		b, _ := json.Marshal(refs)
		return withPayloadEdit(context.Background(), func(p *Payload) { p.Set("chained", b) })
	}
	c, _ := m.Connection("memory")
	if _, err := c.PushJob(chained(fakeJobB{N: 1}, fakeJobB{N: 2}), fakeJobA{Name: "first"}, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PushJob(chained(fakeJobB{N: 3}), fakeJobA{Name: "second"}, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	fakePush(t, m, "memory", fakeJobB{N: 9}, PushOptions{})

	rec.passes(func() {
		AssertPushedWithChain[fakeJobA](rec, f, []Handler{fakeJobB{N: 1}, fakeJobB{N: 2}})
		AssertPushedWithChain[fakeJobA](rec, f, []Handler{fakeJobB{N: 3}})
		AssertPushedWithChainOfTypes[fakeJobA](rec, f, []Handler{fakeJobB{}, fakeJobB{}})
		AssertPushedWithChain(rec, f, []Handler{fakeJobB{N: 3}}, func(j fakeJobA) bool { return j.Name == "second" })
		AssertPushedWithoutChain[fakeJobB](rec, f)
	})
	rec.fails("expected chain was not pushed", func() {
		AssertPushedWithChain(rec, f, []Handler{fakeJobB{N: 1}, fakeJobB{N: 2}}, func(j fakeJobA) bool { return j.Name == "second" })
	})
	rec.fails("expected chain was not pushed", func() { AssertPushedWithChain[fakeJobA](rec, f, []Handler{fakeJobA{}}) })
	rec.fails("expected chain was not pushed", func() { AssertPushedWithChainOfTypes[fakeJobA](rec, f, []Handler{fakeJobA{}}) })
	rec.fails("expected chain was not pushed", func() { AssertPushedWithoutChain[fakeJobA](rec, f) })
	rec.fails("can not be empty", func() { AssertPushedWithChain[fakeJobA](rec, f, nil) })
	rec.fails("can not be empty", func() { AssertPushedWithChainOfTypes[fakeJobA](rec, f, nil) })
	rec.fails("[queue.delayedFakeJob] job was not pushed", func() { AssertPushedWithoutChain[delayedFakeJob](rec, f) })

	// A chain that does not decode is reported.
	bad := withPayloadEdit(context.Background(), func(p *Payload) { p.Set("chained", json.RawMessage(`[{"commandName":"Nope","command":{}}]`)) })
	if _, err := c.PushJob(bad, delayedFakeJob{}, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	rec.fails("read the chain", func() { AssertPushedWithoutChain[delayedFakeJob](rec, f) })
	notJSON := withPayloadEdit(context.Background(), func(p *Payload) { p.Set("chained", json.RawMessage(`"x"`)) })
	if _, err := c.PushJob(notJSON, unregisteredJob{}, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := (PushedJob{}).Chain(m); err != nil {
		t.Errorf("a record without a payload has no chain")
	}
	if _, err := PushedRecords[unregisteredJob](f)[0].Chain(m); err == nil {
		t.Errorf("a malformed chain should fail to decode")
	}
	if sameJob(fakeJobA{}, fakeJobB{}) || !sameJob(fakeJobB{N: 1}, fakeJobB{N: 1}) || sameJobs([]Handler{fakeJobA{}}, nil) {
		t.Errorf("SameJob")
	}
}

// The fake stops at the end of the test that installed it.
func TestQueueFakeRestored(t *testing.T) {
	m, _ := newTestManager(t)
	t.Run("faked", func(t *testing.T) {
		Fake(t, m)
		fakePush(t, m, "memory", fakeJobA{}, PushOptions{})
	})
	fakePush(t, m, "memory", fakeJobA{}, PushOptions{})
	c, _ := m.Connection("memory")
	if n, _ := c.Size(context.Background(), ""); n != 1 {
		t.Errorf("after the test the push should be real, size = %d", n)
	}
}

// Source: testAllPendingJobs, testTotalPendingSize, testAllDelayedJobs,
// testTotalDelayedSize, testTotalSize.
func TestQueueFakeAllQueues(t *testing.T) {
	m, f, _ := fakeSetup(t)
	fakePush(t, m, "memory", fakeJobA{Name: "1"}, PushOptions{Queue: "foo"})
	fakePush(t, m, "memory", fakeJobB{N: 1}, PushOptions{Queue: "bar"})
	pending := f.AllPending()
	if len(pending) != 2 || pending[0].UUID == pending[1].UUID || f.TotalPendingSize() != 2 {
		t.Errorf("all pending = %+v", pending)
	}
	if f.TotalDelayedSize() != 0 || len(f.AllDelayed()) != 0 {
		t.Errorf("nothing was delayed")
	}
	fakePush(t, m, "memory", fakeJobA{Name: "2"}, PushOptions{Queue: "foo", Delay: 10 * time.Second})
	fakePush(t, m, "memory", fakeJobB{N: 2}, PushOptions{Queue: "bar", Delay: 10 * time.Second})
	delayed := f.AllDelayed()
	if len(delayed) != 2 || delayed[0].UUID == delayed[1].UUID || f.TotalDelayedSize() != 2 {
		t.Errorf("all delayed = %+v", delayed)
	}
	if _, ok := delayed[0].Job.(fakeJobA); !ok {
		t.Errorf("delayed[0] = %T", delayed[0].Job)
	}
	if f.TotalPendingSize() != 4 || f.PendingSize("foo") != 2 || f.DelayedSize("bar") != 1 || f.DelayedSize("baz") != 0 {
		t.Errorf("pending %d foo %d", f.TotalPendingSize(), f.PendingSize("foo"))
	}
	if err := f.Reserve(fakeJobB{N: 3}, "baz"); err != nil {
		t.Fatal(err)
	}
	if f.TotalSize() != 5 {
		t.Errorf("total = %d, want pushed + reserved", f.TotalSize())
	}
}

// Source: testReservedJobs, testAllReservedJobs, testTotalReservedSize,
// testReservedSize, testReservedJobsAreNotPushed, testClearReserved.
func TestQueueFakeReserved(t *testing.T) {
	_, f, rec := fakeSetup(t)
	if err := f.Reserve(fakeJobA{Name: "r"}, "foo"); err != nil {
		t.Fatal(err)
	}
	if err := f.Reserve(fakeJobB{N: 1}, "bar"); err != nil {
		t.Fatal(err)
	}
	got := f.Reserved("foo")
	if len(got) != 1 || got[0].UUID == "" || got[0].Queue != "foo" || got[0].Connection != "sync" {
		t.Fatalf("reserved = %+v", got)
	}
	if _, ok := got[0].Job.(fakeJobA); !ok {
		t.Errorf("reserved job = %T", got[0].Job)
	}
	if all := f.AllReserved(); len(all) != 2 || f.TotalReservedSize() != 2 {
		t.Errorf("all reserved = %+v", all)
	}
	if f.ReservedSize("foo") != 1 || f.ReservedSize("bar") != 1 || f.ReservedSize("baz") != 0 {
		t.Errorf("reserved sizes")
	}
	rec.passes(func() {
		AssertNotPushed[fakeJobA](rec, f)
		f.AssertNothingPushed(rec)
	})
	if f.Size("foo") != 0 || f.TotalPendingSize() != 0 {
		t.Errorf("reserved jobs are not pending")
	}
	f.ClearReserved()
	if f.ReservedSize("foo") != 0 || f.ReservedSize("bar") != 0 || f.TotalSize() != 0 {
		t.Errorf("ClearReserved kept jobs")
	}

	_, sf, _ := fakeSetup(t, SerializeAndRestore())
	if err := sf.Reserve(unserializableJob{Fn: func() {}}, ""); err == nil {
		t.Errorf("an unserializable reserved job should fail under SerializeAndRestore")
	}
	if err := sf.Reserve(fakeJobA{Name: "ok"}, ""); err != nil || sf.ReservedSize("") != 1 {
		t.Errorf("reserve on the default queue: %v, %d", err, sf.ReservedSize(""))
	}
}

// Size("") is the default connection's default queue: pushes naming it,
// and pushes naming none on a connection whose default it is.
func TestQueueFakeDefaultQueueName(t *testing.T) {
	m, f, _ := fakeSetup(t)
	c, _ := m.Connection()
	def := c.QueueName("")
	fakePush(t, m, "sync", fakeJobA{Name: "1"}, PushOptions{})
	fakePush(t, m, "memory", fakeJobA{Name: "2"}, PushOptions{Queue: def})
	fakePush(t, m, "other", fakeJobA{Name: "3"}, PushOptions{})
	if f.Size("") != 2 || f.Size(def) != 2 {
		t.Errorf("default queue %q: Size(\"\") = %d, Size(%q) = %d", def, f.Size(""), def, f.Size(def))
	}
	if f.Size("others") != 1 {
		t.Errorf("the other connection's default queue: %d", f.Size("others"))
	}
	if _, ok := f.CreationTimeOfOldestPendingJob(""); !ok {
		t.Errorf("oldest on the default queue")
	}
}

func TestFakeNilManager(t *testing.T) {
	tb := &fakeTB{T: t}
	if f := Fake(tb, nil); f == nil {
		t.Fatal("Fake returned nil")
	}
	if msgs := tb.take(); len(msgs) != 1 || !strings.Contains(msgs[0], "no manager to fake") {
		t.Errorf("failures = %q", msgs)
	}
}
