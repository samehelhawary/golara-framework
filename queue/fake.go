package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/samehelhawary/golara-framework/support"
)

// TB is the part of testing.TB the fakes and assertions use.
type TB = support.TB

// Selector picks jobs for FakeOnly and FakeExcept.
type Selector func(job Handler) bool

// Type selects the jobs of type J.
func Type[J any]() Selector {
	return func(job Handler) bool { _, ok := job.(J); return ok }
}

// Where selects the jobs of type J for which fn holds.
func Where[J any](fn func(J) bool) Selector {
	return func(job Handler) bool { j, ok := job.(J); return ok && fn(j) }
}

// PushedJob is a push a QueueFake recorded.
type PushedJob struct {
	UUID       string
	Job        Handler
	Connection string
	// Queue is the queue the push named; "" for the connection's default.
	Queue string
	Delay time.Duration
	// Payload holds what the bus added to the push (the rest of a chain,
	// a batch id); its job fields are not filled in.
	Payload   *Payload
	CreatedAt time.Time
	// resolved is the queue the job went onto: Queue, or the
	// connection's default queue.
	resolved string
}

// RawPush is a payload a QueueFake recorded from PushRaw.
type RawPush struct {
	Connection string
	Payload    []byte
	Queue      string
	Delay      time.Duration
}

// QueueFake records the jobs pushed through a manager's connections
// instead of pushing them, the source framework's QueueFake.
type QueueFake struct { //nolint:revive // the source framework's name, beside events.EventFake
	m         *Manager
	only      []Selector
	except    []Selector
	serialize bool
	mu        sync.Mutex
	jobs      []PushedJob
	reserved  []PushedJob
	raw       []RawPush
	before    []func(job Handler, queue string)
	after     []func(job Handler, queue string)
}

// FakeOption configures a QueueFake.
type FakeOption func(f *QueueFake)

// FakeOnly fakes just the selected jobs; the others are pushed for real
// (the source framework's Queue::fake([...])).
func FakeOnly(sel ...Selector) FakeOption {
	return func(f *QueueFake) { f.only = append(f.only, sel...) }
}

// FakeExcept fakes every job but the selected ones (Queue::fake()->except).
func FakeExcept(sel ...Selector) FakeOption {
	return func(f *QueueFake) { f.except = append(f.except, sel...) }
}

// SerializeAndRestore records each job after a round trip through the
// payload codec, so a job that cannot be queued fails the push.
func SerializeAndRestore() FakeOption { return func(f *QueueFake) { f.serialize = true } }

// Fake makes every connection of m record its pushes instead of pushing
// them, until the test ends. The queue package has no default manager,
// so a nil m fails the test.
func Fake(t TB, m *Manager, opts ...FakeOption) *QueueFake {
	t.Helper()
	f := &QueueFake{m: m}
	for _, o := range opts {
		o(f)
	}
	if m == nil {
		t.Errorf("queue: no manager to fake (pass the application's queue manager)")
		return f
	}
	prev := m.fake.Swap(f)
	t.Cleanup(func() { m.fake.Store(prev) })
	return f
}

// Manager returns the faked manager.
func (f *QueueFake) Manager() *Manager { return f.m }

// Except adds jobs that are pushed for real.
func (f *QueueFake) Except(sel ...Selector) *QueueFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.except = append(f.except, sel...)
	return f
}

// BeforePushing registers fn to run before each push, faked or not.
func (f *QueueFake) BeforePushing(fn func(job Handler, queue string)) *QueueFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = append(f.before, fn)
	return f
}

// AfterPushing registers fn to run after each push, faked or not.
func (f *QueueFake) AfterPushing(fn func(job Handler, queue string)) *QueueFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.after = append(f.after, fn)
	return f
}

func matchAny(sel []Selector, job Handler) bool {
	for _, s := range sel {
		if s(job) {
			return true
		}
	}
	return false
}

// ShouldFake reports whether the fake intercepts job.
func (f *QueueFake) ShouldFake(job Handler) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if matchAny(f.except, job) {
		return false
	}
	return len(f.only) == 0 || matchAny(f.only, job)
}

func (f *QueueFake) callbacks(after bool) []func(Handler, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if after {
		return slices.Clone(f.after)
	}
	return slices.Clone(f.before)
}

// push handles a push on connection c: it records a faked job, or pushes
// it for real through real.
func (f *QueueFake) push(ctx context.Context, c *Connection, job Handler, o PushOptions, pushReal func() (string, error)) (string, error) {
	for _, fn := range f.callbacks(false) {
		fn(job, o.Queue)
	}
	defer func() {
		for _, fn := range f.callbacks(true) {
			fn(job, o.Queue)
		}
	}()
	if !f.ShouldFake(job) {
		return pushReal()
	}
	switch {
	case o.Delay == 0:
		o.Delay = optionsOf(job).Delay
	case o.Delay < 0:
		o.Delay = 0
	}
	if f.serialize {
		restored, err := f.roundTrip(job)
		if err != nil {
			return "", err
		}
		job = restored
	}
	p := &Payload{}
	applyPayloadEdit(ctx, p)
	rec := PushedJob{
		UUID: uuid.NewString(), Job: job, Connection: c.name, Queue: o.Queue,
		Delay: o.Delay, Payload: p, CreatedAt: f.m.clock(), resolved: c.QueueName(o.Queue),
	}
	f.mu.Lock()
	f.jobs = append(f.jobs, rec)
	f.mu.Unlock()
	return rec.UUID, nil
}

func (f *QueueFake) roundTrip(job Handler) (Handler, error) {
	name, cmd, err := f.m.encodeCommand(job)
	if err != nil {
		return nil, err
	}
	return f.m.decodeCommand(name, cmd)
}

func (f *QueueFake) pushRaw(c *Connection, payload []byte, queue string, delay time.Duration) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw = append(f.raw, RawPush{Connection: c.name, Payload: slices.Clone(payload), Queue: queue, Delay: delay})
	return uuid.NewString(), nil
}

// All returns every recorded push, in order.
func (f *QueueFake) All() []PushedJob {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.jobs)
}

// PushedRaw returns the payloads pushed with PushRaw.
func (f *QueueFake) PushedRaw() []RawPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.raw)
}

// Reserve records job as reserved on queue of the default connection, as
// a worker that popped it would leave it (the source framework's
// reserve): it is not pushed, and counts only in the reserved listings.
// Under SerializeAndRestore it fails for a job that cannot be queued.
func (f *QueueFake) Reserve(job Handler, queue string) error {
	if f.serialize {
		restored, err := f.roundTrip(job)
		if err != nil {
			return err
		}
		job = restored
	}
	rec := PushedJob{UUID: uuid.NewString(), Job: job, Connection: f.m.DefaultConnection(),
		Queue: queue, CreatedAt: f.m.clock(), resolved: f.defaultQueue(queue)}
	f.mu.Lock()
	f.reserved = append(f.reserved, rec)
	f.mu.Unlock()
	return nil
}

// ClearReserved forgets the reserved jobs.
func (f *QueueFake) ClearReserved() {
	f.mu.Lock()
	f.reserved = nil
	f.mu.Unlock()
}

// defaultQueue resolves queue on the default connection: "" is its
// default queue.
func (f *QueueFake) defaultQueue(queue string) string {
	if queue != "" {
		return queue
	}
	if c, err := f.m.Connection(); err == nil {
		return c.QueueName("")
	}
	return ""
}

// onQueue reports whether r went onto queue, its own connection's
// default queue when it named none; "" is the default connection's
// default queue.
func (f *QueueFake) onQueue(queue string) func(PushedJob) bool {
	target := f.defaultQueue(queue)
	return func(r PushedJob) bool { return r.resolved == target }
}

// Size counts the jobs pushed onto queue, delayed ones included (the
// source framework's size and pendingSize); "" is the default
// connection's default queue.
func (f *QueueFake) Size(queue string) int { return len(f.Pending(queue)) }

// PendingSize is Size.
func (f *QueueFake) PendingSize(queue string) int { return f.Size(queue) }

// DelayedSize counts the jobs pushed onto queue with a delay.
func (f *QueueFake) DelayedSize(queue string) int { return len(f.Delayed(queue)) }

// ReservedSize counts the jobs reserved on queue.
func (f *QueueFake) ReservedSize(queue string) int { return len(f.Reserved(queue)) }

// Pending returns the jobs pushed onto queue, delayed ones included, as
// the source framework's pendingJobs.
func (f *QueueFake) Pending(queue string) []PushedJob {
	return keep(f.All(), f.onQueue(queue))
}

// Delayed returns the jobs pushed onto queue with a delay.
func (f *QueueFake) Delayed(queue string) []PushedJob {
	on := f.onQueue(queue)
	return keep(f.All(), func(r PushedJob) bool { return r.Delay > 0 && on(r) })
}

// Reserved returns the jobs reserved on queue.
func (f *QueueFake) Reserved(queue string) []PushedJob {
	return keep(f.AllReserved(), f.onQueue(queue))
}

// AllPending returns the jobs pushed onto every queue, delayed ones
// included: All.
func (f *QueueFake) AllPending() []PushedJob { return f.All() }

// AllDelayed returns the jobs pushed with a delay onto every queue.
func (f *QueueFake) AllDelayed() []PushedJob {
	return keep(f.All(), func(r PushedJob) bool { return r.Delay > 0 })
}

// AllReserved returns the jobs reserved on every queue.
func (f *QueueFake) AllReserved() []PushedJob {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reserved)
}

// TotalSize counts the pushed and reserved jobs of every queue.
func (f *QueueFake) TotalSize() int { return f.TotalPendingSize() + f.TotalReservedSize() }

// TotalPendingSize counts the jobs pushed onto every queue.
func (f *QueueFake) TotalPendingSize() int { return len(f.AllPending()) }

// TotalDelayedSize counts the delayed jobs of every queue.
func (f *QueueFake) TotalDelayedSize() int { return len(f.AllDelayed()) }

// TotalReservedSize counts the reserved jobs of every queue.
func (f *QueueFake) TotalReservedSize() int { return len(f.AllReserved()) }

// CreationTimeOfOldestPendingJob returns when the oldest job pushed onto
// queue was pushed; false when there is none.
func (f *QueueFake) CreationTimeOfOldestPendingJob(queue string) (time.Time, bool) {
	var oldest time.Time
	found := false
	for _, r := range f.Pending(queue) {
		if !found || r.CreatedAt.Before(oldest) {
			oldest, found = r.CreatedAt, true
		}
	}
	return oldest, found
}

func keep(list []PushedJob, ok func(PushedJob) bool) []PushedJob {
	var out []PushedJob
	for _, r := range list {
		if ok(r) {
			out = append(out, r)
		}
	}
	return out
}

func jobLabel[J any]() string { return fmt.Sprintf("%T", (*J)(nil))[1:] }

// PushedRecords returns the recorded pushes of jobs of type J for which
// every pred holds.
func PushedRecords[J any](f *QueueFake, pred ...func(J) bool) []PushedJob {
	return keep(f.All(), func(r PushedJob) bool {
		j, ok := r.Job.(J)
		if !ok {
			return false
		}
		for _, p := range pred {
			if !p(j) {
				return false
			}
		}
		return true
	})
}

// Pushed returns the recorded jobs of type J for which every pred holds.
func Pushed[J any](f *QueueFake, pred ...func(J) bool) []J {
	recs := PushedRecords(f, pred...)
	out := make([]J, len(recs))
	for i, r := range recs {
		out[i] = r.Job.(J)
	}
	return out
}

// HasPushed reports whether a job of type J was pushed.
func HasPushed[J any](f *QueueFake) bool { return len(PushedRecords[J](f)) > 0 }

// AssertPushed checks that a job of type J (matching every pred) was
// pushed.
func AssertPushed[J any](t TB, f *QueueFake, pred ...func(J) bool) {
	t.Helper()
	if len(PushedRecords(f, pred...)) == 0 {
		t.Errorf("queue: the expected [%s] job was not pushed", jobLabel[J]())
	}
}

// AssertPushedTimes checks that jobs of type J (matching every pred) were
// pushed n times.
func AssertPushedTimes[J any](t TB, f *QueueFake, n int, pred ...func(J) bool) {
	t.Helper()
	if got := len(PushedRecords(f, pred...)); got != n {
		t.Errorf("queue: the expected [%s] job was pushed %d times instead of %d times", jobLabel[J](), got, n)
	}
}

// AssertPushedOnce checks that a job of type J was pushed exactly once.
func AssertPushedOnce[J any](t TB, f *QueueFake, pred ...func(J) bool) {
	t.Helper()
	AssertPushedTimes(t, f, 1, pred...)
}

// AssertPushedOn checks that a job of type J (matching every pred) was
// pushed onto queue.
func AssertPushedOn[J any](t TB, f *QueueFake, queue string, pred ...func(J) bool) {
	t.Helper()
	for _, r := range PushedRecords(f, pred...) {
		if r.Queue == queue {
			return
		}
	}
	t.Errorf("queue: the expected [%s] job was not pushed onto the [%s] queue", jobLabel[J](), queue)
}

// AssertNotPushed checks that no job of type J (matching every pred) was
// pushed.
func AssertNotPushed[J any](t TB, f *QueueFake, pred ...func(J) bool) {
	t.Helper()
	if n := len(PushedRecords(f, pred...)); n > 0 {
		t.Errorf("queue: the unexpected [%s] job was pushed", jobLabel[J]())
	}
}

// AssertCount checks that n jobs were pushed in all.
func (f *QueueFake) AssertCount(t TB, n int) {
	t.Helper()
	if got := f.TotalSize(); got != n {
		t.Errorf("queue: expected %d jobs to be pushed, but found %d instead", n, got)
	}
}

// AssertNothingPushed checks that no job was pushed.
func (f *QueueFake) AssertNothingPushed(t TB) {
	t.Helper()
	if recs := f.All(); len(recs) > 0 {
		names := make([]string, len(recs))
		for i, r := range recs {
			names[i] = fmt.Sprintf("%T", r.Job)
		}
		t.Errorf("queue: the following jobs were pushed unexpectedly: %v", names)
	}
}

// chainRef is a job of a chain as the bus stores it in "chained".
type chainRef struct {
	CommandName string          `json:"commandName"`
	Command     json.RawMessage `json:"command"`
}

// Chain decodes the jobs chained after the recorded job, in order.
func (r PushedJob) Chain(m *Manager) ([]Handler, error) {
	if r.Payload == nil {
		return nil, nil
	}
	raw, ok := r.Payload.Get("chained")
	if !ok {
		return nil, nil
	}
	var refs []chainRef
	if err := json.Unmarshal(raw, &refs); err != nil {
		return nil, err
	}
	out := make([]Handler, len(refs))
	for i, ref := range refs {
		h, err := m.decodeCommand(ref.CommandName, ref.Command)
		if err != nil {
			return nil, err
		}
		out[i] = h
	}
	return out, nil
}

// sameJob reports whether a and b are jobs of the same type that encode
// to the same JSON: how chain assertions compare jobs.
func sameJob(a, b Handler) bool {
	if fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
		return false
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}

func sameTypes(a, b []Handler) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if fmt.Sprintf("%T", a[i]) != fmt.Sprintf("%T", b[i]) {
			return false
		}
	}
	return true
}

func sameJobs(a, b []Handler) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameJob(a[i], b[i]) {
			return false
		}
	}
	return true
}

func (f *QueueFake) assertChain(t TB, recs []PushedJob, name string, match func(got []Handler) bool) {
	t.Helper()
	if len(recs) == 0 {
		t.Errorf("queue: the expected [%s] job was not pushed", name)
		return
	}
	for _, r := range recs {
		got, err := r.Chain(f.m)
		if err != nil {
			t.Errorf("queue: read the chain of [%s]: %v", name, err)
			return
		}
		if match(got) {
			return
		}
	}
	t.Errorf("queue: the expected chain was not pushed")
}

// AssertPushedWithChain checks that a job of type J (matching every pred)
// was pushed with exactly the given chained jobs, compared by type and
// JSON (the source framework's chain of objects).
func AssertPushedWithChain[J any](t TB, f *QueueFake, chain []Handler, pred ...func(J) bool) {
	t.Helper()
	if len(chain) == 0 {
		t.Errorf("queue: the expected chain can not be empty")
		return
	}
	f.assertChain(t, PushedRecords(f, pred...), jobLabel[J](), func(got []Handler) bool { return sameJobs(got, chain) })
}

// AssertPushedWithChainOfTypes checks that a job of type J was pushed
// with chained jobs of the types of chain, in order, whatever their
// fields (the source framework's chain of class names).
func AssertPushedWithChainOfTypes[J any](t TB, f *QueueFake, chain []Handler, pred ...func(J) bool) {
	t.Helper()
	if len(chain) == 0 {
		t.Errorf("queue: the expected chain can not be empty")
		return
	}
	f.assertChain(t, PushedRecords(f, pred...), jobLabel[J](), func(got []Handler) bool { return sameTypes(got, chain) })
}

// AssertPushedWithoutChain checks that a job of type J (matching every
// pred) was pushed without chained jobs.
func AssertPushedWithoutChain[J any](t TB, f *QueueFake, pred ...func(J) bool) {
	t.Helper()
	f.assertChain(t, PushedRecords(f, pred...), jobLabel[J](), func(got []Handler) bool { return len(got) == 0 })
}
