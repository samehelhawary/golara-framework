package queue

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/queue/phpserial"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Jobs for unique, encrypted and MaxExceptions tests.

type uniqueJob struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

func (uniqueJob) ShouldBeUnique()    {}
func (j uniqueJob) UniqueID() string { return j.ID }
func (j uniqueJob) Handle(ctx context.Context) error {
	return funcJob{Key: j.Key}.Handle(ctx)
}
func (j uniqueJob) Options() Options { return Options{Tries: 2} }

type untilProcessingJob struct {
	uniqueJob
}

func (untilProcessingJob) ShouldBeUniqueUntilProcessing() {}

type viaJob struct {
	uniqueJob
}

var viaStore = cache.NewMemory()

func (viaJob) UniqueVia() cache.LockProvider { return viaStore }
func (viaJob) UniqueFor() time.Duration      { return time.Hour }

type secretJob struct {
	Secret string `json:"secret"`
}

var secretsSeen atomic.Pointer[string]

func (secretJob) ShouldBeEncrypted() {}
func (j secretJob) Handle(context.Context) error {
	s := j.Secret
	secretsSeen.Store(&s)
	return nil
}

type flakyJob struct {
	Max   int  `json:"max"`
	Crash bool `json:"crash"`
}

var flakyRuns atomic.Int32

func (flakyJob) Handle(context.Context) error {
	flakyRuns.Add(1)
	return errors.New("flaky")
}
func (j flakyJob) Options() Options {
	return Options{Tries: Unlimited, MaxExceptions: j.Max, CountCrashesAsExceptions: j.Crash}
}

type missingModelJob struct {
	ID string `json:"id"`
}

func (missingModelJob) ShouldBeUnique()              {}
func (j missingModelJob) UniqueID() string           { return j.ID }
func (missingModelJob) Handle(context.Context) error { return nil }
func (missingModelJob) Options() Options             { return Options{DeleteWhenMissingModels: true} }

func init() {
	Register[uniqueJob]("Tests.UniqueJob")
	Register[untilProcessingJob]("Tests.UntilProcessingJob")
	Register[viaJob]("Tests.ViaJob")
	Register[secretJob]("Tests.SecretJob")
	Register[secretRetryJob]("Tests.SecretRetryJob")
	Register[flakyJob]("Tests.FlakyJob")
	register(keyOf[missingModelJob](), &jobType{
		name:   "Tests.MissingModelJob",
		decode: func([]byte) (Handler, error) { return nil, ErrModelMissing },
		is:     func(h Handler) bool { _, ok := h.(missingModelJob); return ok },
	})
}

// cachedManager returns a test manager with a memory cache store.
func cachedManager(t *testing.T, opts ...Option) (*Manager, *cache.Memory) {
	t.Helper()
	store := cache.NewMemory()
	m, _ := newTestManager(t, append([]Option{WithCache(func() (cache.LockStore, error) { return store, nil })}, opts...)...)
	return m, store
}

// dispatchUnique is the bus's dispatch of a unique job onto connection.
func dispatchUnique(t *testing.T, m *Manager, conn string, job Handler) bool {
	t.Helper()
	ctx := context.Background()
	l, ok, err := m.acquireUniqueLock(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return false
	}
	c, err := m.Connection(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PushJob(withUniqueLock(ctx, l), job, PushOptions{}); err != nil {
		t.Fatal(err)
	}
	return true
}

func isLocked(t *testing.T, p cache.LockProvider, job Handler) bool {
	t.Helper()
	key, err := UniqueLockKey(job)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := p.Lock(key, 0).IsLocked(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return locked
}

func workOnce(t *testing.T, m *Manager, conn string) {
	t.Helper()
	w := NewWorker(m, WorkerOptions{Connection: conn, Sleep: time.Nanosecond, MaxTries: Unlimited})
	if err := w.RunNextJob(context.Background()); err != nil {
		t.Logf("job error: %v", err)
	}
}

func TestUniqueLockKey(t *testing.T) {
	// Source: UniqueJobTest (the lock key)
	k, err := UniqueLockKey(uniqueJob{ID: "7"})
	if err != nil || k != "laravel_unique_job:Tests.UniqueJob:7" {
		t.Fatalf("%q %v", k, err)
	}
	if _, err := UniqueLockKey(unregisteredJob{}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
}

func TestUniqueJobsAreNotDispatchedTwice(t *testing.T) {
	// Source: UniqueJobTest::testUniqueJobsAreNotDispatched
	m, store := cachedManager(t)
	d := m.events
	skipped := record[UniqueJobSkipped](d)
	ran := 0
	job := uniqueJob{ID: "1", Key: script(t, func(context.Context) error { ran++; return nil }).Key}
	if !dispatchUnique(t, m, "memory", job) {
		t.Fatal("first dispatch skipped")
	}
	if dispatchUnique(t, m, "memory", job) {
		t.Fatal("second dispatch was not skipped")
	}
	if len(skipped()) != 1 {
		t.Errorf("skipped events: %v", skipped())
	}
	// Another unique id is another lock.
	if !dispatchUnique(t, m, "memory", uniqueJob{ID: "2", Key: job.Key}) {
		t.Error("another id was skipped")
	}
	if !isLocked(t, store, job) {
		t.Fatal("not locked while queued")
	}
	workOnce(t, m, "memory")
	if ran != 1 || isLocked(t, store, job) {
		t.Fatalf("ran %d, still locked %v", ran, isLocked(t, store, job))
	}
	if !dispatchUnique(t, m, "memory", job) {
		t.Error("not dispatchable after it ran")
	}
}

func TestUniqueLockIsReleasedForFailedJobs(t *testing.T) {
	// Source: UniqueJobTest::testLockIsReleasedForFailedJobs,
	// testLockIsNotReleasedForJobRetries
	m, store := cachedManager(t)
	job := uniqueJob{ID: "f", Key: script(t, func(context.Context) error { return errors.New("boom") }).Key}
	dispatchUnique(t, m, "memory", job)
	workOnce(t, m, "memory") // attempt 1 of 2: released for a retry
	if !isLocked(t, store, job) {
		t.Fatal("lock released for a retry")
	}
	workOnce(t, m, "memory") // attempt 2: failed for good
	if isLocked(t, store, job) {
		t.Fatal("lock kept for a failed job")
	}
}

func TestUniqueLockIsReleasedForSyncJobs(t *testing.T) {
	// Source: UniqueJobTest::testLockIsReleasedForSuccessfulJobs (sync)
	m, store := cachedManager(t)
	var lockedWhileRunning bool
	job := uniqueJob{ID: "s"}
	job.Key = script(t, func(context.Context) error { lockedWhileRunning = isLocked(t, store, job); return nil }).Key
	dispatchUnique(t, m, "sync", job)
	if !lockedWhileRunning || isLocked(t, store, job) {
		t.Errorf("locked while running %v, after %v", lockedWhileRunning, isLocked(t, store, job))
	}
}

func TestUniqueUntilProcessing(t *testing.T) {
	// Source: UniqueJobTest::testLockCanBeReleasedBeforeProcessing,
	// testLockIsReleasedOnModelNotFoundException-style release before run
	m, store := cachedManager(t)
	var lockedWhileRunning bool
	job := untilProcessingJob{uniqueJob{ID: "u"}}
	job.Key = script(t, func(context.Context) error {
		lockedWhileRunning = isLocked(t, store, job)
		return errors.New("fails after the lock is gone")
	}).Key
	dispatchUnique(t, m, "memory", job)
	workOnce(t, m, "memory")
	if lockedWhileRunning || isLocked(t, store, job) {
		t.Errorf("locked while running %v, after %v", lockedWhileRunning, isLocked(t, store, job))
	}
	// A second dispatch is possible while the first is retried.
	if !dispatchUnique(t, m, "memory", job) {
		t.Error("not dispatchable once processing started")
	}
}

func TestUniqueUntilProcessingSkippedByMiddleware(t *testing.T) {
	// The lock is released even when middleware stops the job first.
	m, store := cachedManager(t)
	job := skippedUnique{untilProcessingJob{uniqueJob{ID: "m"}}}
	dispatchUnique(t, m, "memory", job)
	workOnce(t, m, "memory")
	if isLocked(t, store, job) {
		t.Error("lock kept")
	}
}

type skippedUnique struct{ untilProcessingJob }

func (skippedUnique) Middleware() []Middleware {
	return []Middleware{MiddlewareFunc(func(context.Context, *Job, func(context.Context) error) error { return nil })}
}

func init() { Register[skippedUnique]("Tests.SkippedUnique") }

func TestUniqueVia(t *testing.T) {
	// Source: UniqueJobTest::testUniqueJobWithViaUsesTheGivenCache
	m, store := cachedManager(t)
	job := viaJob{uniqueJob{ID: "v", Key: script(t, func(context.Context) error { return nil }).Key}}
	dispatchUnique(t, m, "memory", job)
	if !isLocked(t, viaStore, job) || isLocked(t, store, job) {
		t.Fatal("not locked in the UniqueVia store only")
	}
	workOnce(t, m, "memory")
	if isLocked(t, viaStore, job) {
		t.Error("lock kept")
	}
}

func TestUniqueWithoutOwnerIsForceReleased(t *testing.T) {
	// A unique job pushed without the bus (no lock in its payload) forces
	// the release of its key.
	m, store := cachedManager(t)
	job := uniqueJob{ID: "p", Key: script(t, func(context.Context) error { return nil }).Key}
	key, _ := UniqueLockKey(job)
	if ok, _ := store.Lock(key, 0).Get(context.Background()); !ok {
		t.Fatal("setup")
	}
	c, _ := m.Connection("memory")
	if _, err := c.Push(context.Background(), job, ""); err != nil {
		t.Fatal(err)
	}
	workOnce(t, m, "memory")
	if isLocked(t, store, job) {
		t.Error("lock kept")
	}
	// Not unique: nothing to acquire or release.
	if l, ok, err := m.acquireUniqueLock(context.Background(), recordJob{}); l != nil || !ok || err != nil {
		t.Errorf("%v %v %v", l, ok, err)
	}
	if err := m.releaseUniqueLock(context.Background(), recordJob{}, nil); err != nil {
		t.Error(err)
	}
}

func TestUniqueLockReleasedWhenModelsAreMissing(t *testing.T) {
	// Source: CallQueuedHandler::handleModelNotFound with the unique
	// context entries.
	m, store := cachedManager(t)
	job := missingModelJob{ID: "x"}
	dispatchUnique(t, m, "memory", job)
	if !isLocked(t, store, job) {
		t.Fatal("not locked")
	}
	workOnce(t, m, "memory")
	if isLocked(t, store, job) {
		t.Error("lock kept")
	}
}

func TestUniqueWithoutCache(t *testing.T) {
	m, _ := newTestManager(t)
	if _, _, err := m.acquireUniqueLock(context.Background(), uniqueJob{}); !errors.Is(err, ErrNoCache) {
		t.Errorf("acquire: %v", err)
	}
	if err := m.releaseUniqueLock(context.Background(), uniqueJob{}, nil); !errors.Is(err, ErrNoCache) {
		t.Errorf("release: %v", err)
	}
}

func testEncrypter(t *testing.T) *crypt.Encrypter {
	t.Helper()
	return crypt.MustNew(crypt.GenerateKey("aes-256-cbc"), "aes-256-cbc")
}

func TestEncryptedJobs(t *testing.T) {
	// Source: JobEncryptionTest::testEncryptedJobPayloadIsStoredEncrypted,
	// testEncryptedJobPayloadCanBeDecryptedAndHandled
	enc := testEncrypter(t)
	m, _ := newTestManager(t, WithEncrypter(func() (*crypt.Encrypter, error) { return enc, nil }))
	c, _ := m.Connection("memory")
	raw, err := c.CreatePayload(context.Background(), secretJob{Secret: "s3cr3t"}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cr3t") {
		t.Fatalf("payload in clear: %s", raw)
	}
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(p.Data.Command, &s); err != nil {
		t.Fatalf("command is not a string: %s", p.Data.Command)
	}
	// The source framework's decrypt() reads it: a serialized string.
	if plain, err := enc.DecryptPHPString(s); err != nil || plain != `{"secret":"s3cr3t"}` {
		t.Errorf("decrypted %q %v", plain, err)
	}
	if _, err := c.Push(context.Background(), secretJob{Secret: "s3cr3t"}, ""); err != nil {
		t.Fatal(err)
	}
	secretsSeen.Store(nil)
	workOnce(t, m, "memory")
	if got := secretsSeen.Load(); got == nil || *got != "s3cr3t" {
		t.Errorf("handled %v", got)
	}
}

// secretRetryJob is an encrypted job with a retryUntil.
type secretRetryJob struct{}

func (secretRetryJob) ShouldBeEncrypted()           {}
func (secretRetryJob) Handle(context.Context) error { return nil }
func (secretRetryJob) Options() Options {
	return Options{RetryUntil: time.Unix(1_900_000_000, 0)}
}

// queue:retry reads the options of an encrypted job through the manager.
func TestRetryPayloadEncrypted(t *testing.T) {
	enc := testEncrypter(t)
	m, _ := newTestManager(t, WithEncrypter(func() (*crypt.Encrypter, error) { return enc, nil }))
	c, _ := m.Connection("memory")
	raw, err := c.CreatePayload(context.Background(), secretRetryJob{}, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	p.RetryUntil = nil
	stale, _ := p.MarshalJSON()
	if out, _ := RetryPayload(stale); strings.Contains(string(out), "1900000000") {
		t.Errorf("package RetryPayload read the encrypted job: %s", out)
	}
	out, err := m.RetryPayload(stale)
	if err != nil || !strings.Contains(string(out), `"retryUntil":1900000000`) {
		t.Errorf("RetryPayload = %s, %v", out, err)
	}
}

func TestEncryptedJobsNeedAnEncrypter(t *testing.T) {
	// Source: JobEncryptionTest::testNonEncryptedJobPayloadIsStoredRaw (the
	// reverse: without an encrypter, encrypted jobs are refused).
	m, _ := newTestManager(t)
	c, _ := m.Connection("memory")
	if _, err := c.Push(context.Background(), secretJob{}, ""); !errors.Is(err, ErrNoEncrypter) {
		t.Errorf("push: %v", err)
	}
	failing := errors.New("no key")
	m2, _ := newTestManager(t, WithEncrypter(func() (*crypt.Encrypter, error) { return nil, failing }))
	c2, _ := m2.Connection("memory")
	if _, err := c2.Push(context.Background(), secretJob{}, ""); !errors.Is(err, failing) {
		t.Errorf("push: %v", err)
	}
	// Decoding an encrypted payload without one fails.
	enc := testEncrypter(t)
	s, _ := enc.EncryptPHPString(`{"secret":"x"}`)
	cmd, _ := json.Marshal(s)
	p := &Payload{Data: JobData{CommandName: "Tests.SecretJob", Command: cmd}}
	if _, err := decodeHandler(p); !errors.Is(err, ErrNoEncrypter) {
		t.Errorf("decode: %v", err)
	}
	if _, err := decodeWith(m2, p); !errors.Is(err, failing) {
		t.Errorf("decode with a failing encrypter: %v", err)
	}
	other := testEncrypter(t)
	m3, _ := newTestManager(t, WithEncrypter(func() (*crypt.Encrypter, error) { return other, nil }))
	if _, err := decodeWith(m3, p); err == nil || !strings.Contains(err.Error(), "decrypting") {
		t.Errorf("decode with another key: %v", err)
	}
}

type phpSecret struct{ Name string }

func (phpSecret) Handle(context.Context) error { return nil }

func TestEncryptedPHPPayload(t *testing.T) {
	// A job encrypted by the source framework: encrypt(serialize($job)).
	enc := testEncrypter(t)
	RegisterPHP(`App\Jobs\Secret`, func(o *phpserial.Object) (Handler, error) {
		name, _ := o.Get("name")
		s, _ := name.(string)
		return phpSecret{Name: s}, nil
	})
	t.Cleanup(func() { Unregister(`App\Jobs\Secret`) })
	s, err := enc.EncryptPHPString(`O:15:"App\Jobs\Secret":1:{s:4:"name";s:3:"Ada";}`)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _ := json.Marshal(s)
	m, _ := newTestManager(t, WithEncrypter(func() (*crypt.Encrypter, error) { return enc, nil }))
	h, err := decodeWith(m, &Payload{Data: JobData{CommandName: `App\Jobs\Secret`, Command: cmd}})
	if err != nil {
		t.Fatal(err)
	}
	if h.(phpSecret).Name != "Ada" {
		t.Errorf("decoded %#v", h)
	}
}

func TestMaxExceptions(t *testing.T) {
	// Source: QueueWorkerTest::testJobBasedMaxExceptions
	m, store := cachedManager(t)
	failed := record[JobFailed](m.events)
	c, _ := m.Connection("memory")
	if _, err := c.Push(context.Background(), flakyJob{Max: 2}, ""); err != nil {
		t.Fatal(err)
	}
	flakyRuns.Store(0)
	workOnce(t, m, "memory")
	if len(failed()) != 0 {
		t.Fatal("failed after one exception")
	}
	workOnce(t, m, "memory")
	if flakyRuns.Load() != 2 || len(failed()) != 1 {
		t.Fatalf("runs %d, failed %d", flakyRuns.Load(), len(failed()))
	}
	// The counter is gone once the limit is reached.
	if _, ok, _ := store.Get(context.Background(), exceptionsPrefix+failed()[0].Job.UUID()); ok {
		t.Error("counter kept")
	}
}

func TestMaxExceptionsWithoutCacheRetriesForever(t *testing.T) {
	m, _ := newTestManager(t)
	failed := record[JobFailed](m.events)
	c, _ := m.Connection("memory")
	_, _ = c.Push(context.Background(), flakyJob{Max: 1}, "")
	workOnce(t, m, "memory")
	workOnce(t, m, "memory")
	if len(failed()) != 0 {
		t.Error("failed without a cache to count in")
	}
}

func TestCrashesCountAsExceptions(t *testing.T) {
	// Source: QueueWorkerTest::testJobBasedMaxExceptionsCountsCrashes
	m, store := cachedManager(t)
	failed := record[JobFailed](m.events)
	c, _ := m.Connection("memory")
	if _, err := c.Push(context.Background(), flakyJob{Max: 1, Crash: true}, ""); err != nil {
		t.Fatal(err)
	}
	conn := c
	job, err := conn.Pop(context.Background(), "")
	if err != nil || job == nil {
		t.Fatal(job, err)
	}
	// The previous attempt died: its marker is still there.
	if err := store.Put(context.Background(), processingPrefix+job.UUID(), []byte("1"), time.Hour); err != nil {
		t.Fatal(err)
	}
	flakyRuns.Store(0)
	w := NewWorker(m, WorkerOptions{Connection: "memory", MaxTries: Unlimited})
	err = w.Process(context.Background(), "memory", job)
	var exceeded *MaxAttemptsExceededError
	if !errors.As(err, &exceeded) || flakyRuns.Load() != 0 || len(failed()) != 1 {
		t.Fatalf("err %v, runs %d, failed %d", err, flakyRuns.Load(), len(failed()))
	}
	// A normal attempt leaves no marker behind.
	_, _ = c.Push(context.Background(), flakyJob{Max: 5, Crash: true}, "")
	job, _ = conn.Pop(context.Background(), "")
	_ = w.Process(context.Background(), "memory", job)
	if _, ok, _ := store.Get(context.Background(), processingPrefix+job.UUID()); ok {
		t.Error("processing marker kept")
	}
}

func TestRestartSignal(t *testing.T) {
	// Source: QueueWorkerTest::testWorkerStopsWhenRestartSignalIsSet (the
	// daemon checks the queue:restart timestamp)
	clock := chrono.NewFake(time.Unix(1700000000, 0))
	m, store := cachedManager(t, WithClock(clock))
	c, _ := m.Connection("memory")
	job := script(t, func(ctx context.Context) error {
		clock.Travel(time.Second)
		return m.Restart(ctx)
	})
	_, _ = c.Push(context.Background(), job, "")
	_, _ = c.Push(context.Background(), recordJob{Value: "never"}, "")
	w := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Nanosecond})
	reason, err := w.Run(context.Background())
	if err != nil || reason != StopReceivedRestart {
		t.Fatalf("%v %v", reason, err)
	}
	if v, _, _ := store.Get(context.Background(), RestartKey); string(v) != "1700000001" {
		t.Errorf("signal %q", v)
	}
	if h := takeHandled(); len(h) != 0 {
		t.Errorf("ran after the restart: %v", h)
	}
	// A worker started after the signal keeps working.
	w2 := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Nanosecond, StopWhenEmpty: true})
	if reason, _ := w2.Run(context.Background()); reason != StopQueueEmpty {
		t.Errorf("second worker: %v", reason)
	}
	if h := takeHandled(); len(h) != 1 {
		t.Errorf("handled %v", h)
	}
}

func TestRestartDisabled(t *testing.T) {
	SetRestartable(false)
	t.Cleanup(func() { SetRestartable(true) })
	m, _ := cachedManager(t)
	c, _ := m.Connection("memory")
	_, _ = c.Push(context.Background(), script(t, func(ctx context.Context) error { return m.Restart(ctx) }), "")
	w := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Nanosecond, StopWhenEmpty: true})
	if reason, _ := w.Run(context.Background()); reason != StopQueueEmpty {
		t.Errorf("reason %v", reason)
	}
}

func TestPausedQueuesAreSkipped(t *testing.T) {
	// Source: QueueWorkerTest::testWorkerSkipsPausedQueues,
	// testWorkerRaisesPausedAndResumedEvents
	m, _ := cachedManager(t)
	ctx := context.Background()
	paused := record[QueuePaused](m.events)
	resumed := record[QueueResumed](m.events)
	wPaused := record[WorkerQueuePaused](m.events)
	wResumed := record[WorkerQueueResumed](m.events)
	c, _ := m.Connection("memory")
	_, _ = c.Push(ctx, recordJob{Value: "high"}, "high")
	_, _ = c.Push(ctx, recordJob{Value: "low"}, "low")
	if err := m.Pause(ctx, "memory", "high"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.IsPaused(ctx, "memory", "high"); !ok {
		t.Fatal("not paused")
	}
	w := NewWorker(m, WorkerOptions{Connection: "memory", Queues: []string{"high", "low"}, Sleep: time.Nanosecond})
	_ = w.RunNextJob(ctx)
	if h := takeHandled(); len(h) != 1 || h[0] != "low" {
		t.Fatalf("handled %v", h)
	}
	_ = w.RunNextJob(ctx)
	if h := takeHandled(); len(h) != 0 {
		t.Fatalf("handled a paused queue: %v", h)
	}
	if err := m.Resume(ctx, "memory", "high"); err != nil {
		t.Fatal(err)
	}
	_ = w.RunNextJob(ctx)
	if h := takeHandled(); len(h) != 1 || h[0] != "high" {
		t.Fatalf("handled %v", h)
	}
	if len(paused()) != 1 || len(resumed()) != 1 || len(wPaused()) != 1 || len(wResumed()) != 1 {
		t.Errorf("events %v %v %v %v", paused(), resumed(), wPaused(), wResumed())
	}
	if e := wPaused()[0]; e.Connection != "memory" || e.Queue != "high" {
		t.Errorf("worker event %+v", e)
	}
}

func TestPauseAllAndPauseFor(t *testing.T) {
	// Source: QueueManagerTest / PauseCommand --all, pauseFor
	m, store := cachedManager(t)
	ctx := context.Background()
	all := record[QueuesPaused](m.events)
	back := record[QueuesResumed](m.events)
	if err := m.PauseAll(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := m.PausedQueues(ctx, "memory", []string{"a", "b"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if ok, _ := m.IsPaused(ctx, "any", "queue"); !ok {
		t.Error("not paused by PauseAll")
	}
	if err := m.ResumeAll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(all()) != 1 || len(back()) != 1 {
		t.Error("events")
	}
	if err := m.PauseFor(ctx, "memory", "a", time.Hour); err != nil {
		t.Fatal(err)
	}
	got, _ = m.PausedQueues(ctx, "memory", []string{"a", "b"})
	if len(got) != 1 || got[0] != "a" {
		t.Errorf("paused %v", got)
	}
	// A false flag (PHP's serialized false) is not a pause.
	_ = store.Put(ctx, pausedKey("memory", "b"), []byte("b:0;"), 0)
	if ok, _ := m.IsPaused(ctx, "memory", "b"); ok {
		t.Error("b:0; is a pause")
	}
	// Disabled pausing: the worker ignores pauses.
	SetPausable(false)
	t.Cleanup(func() { SetPausable(true) })
	c, _ := m.Connection("memory")
	_, _ = c.Push(ctx, recordJob{Value: "a"}, "a")
	w := NewWorker(m, WorkerOptions{Connection: "memory", Queues: []string{"a"}, Sleep: time.Nanosecond})
	_ = w.RunNextJob(ctx)
	if h := takeHandled(); len(h) != 1 {
		t.Errorf("handled %v", h)
	}
}

func TestSignalsNeedACache(t *testing.T) {
	m, _ := newTestManager(t)
	ctx := context.Background()
	for name, err := range map[string]error{
		"restart":    m.Restart(ctx),
		"pause":      m.Pause(ctx, "c", "q"),
		"pause for":  m.PauseFor(ctx, "c", "q", time.Second),
		"pause all":  m.PauseAll(ctx),
		"resume":     m.Resume(ctx, "c", "q"),
		"resume all": m.ResumeAll(ctx),
	} {
		if !errors.Is(err, ErrNoCache) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := m.IsPaused(ctx, "c", "q"); !errors.Is(err, ErrNoCache) {
		t.Error(err)
	}
	if _, err := m.PausedQueues(ctx, "c", nil); !errors.Is(err, ErrNoCache) {
		t.Error(err)
	}
	// The worker runs without the signals.
	c, _ := m.Connection("memory")
	_, _ = c.Push(ctx, recordJob{Value: "x"}, "")
	w := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Nanosecond, StopWhenEmpty: true})
	if reason, _ := w.Run(ctx); reason != StopQueueEmpty {
		t.Errorf("reason %v", reason)
	}
}

// failingStore makes every cache call fail.
type failingStore struct{ cache.LockStore }

var errStore = errors.New("store down")

func (failingStore) Get(context.Context, string) ([]byte, bool, error) { return nil, false, errStore }
func (failingStore) Put(context.Context, string, []byte, time.Duration) error {
	return errStore
}
func (failingStore) Add(context.Context, string, []byte, time.Duration) (bool, error) {
	return false, errStore
}
func (failingStore) Forget(context.Context, string) (bool, error) { return false, errStore }
func (failingStore) Increment(context.Context, string, int64) (int64, error) {
	return 0, errStore
}

func TestSignalStoreErrors(t *testing.T) {
	store := failingStore{cache.NewMemory()}
	var reported atomic.Int32
	m, _ := newTestManager(t, WithCache(func() (cache.LockStore, error) { return store, nil }),
		WithReporter(func(context.Context, error) { reported.Add(1) }))
	ctx := context.Background()
	for _, err := range []error{m.Restart(ctx), m.Pause(ctx, "c", "q"), m.PauseAll(ctx), m.Resume(ctx, "c", "q"), m.ResumeAll(ctx)} {
		if !errors.Is(err, errStore) {
			t.Errorf("err %v", err)
		}
	}
	if _, err := m.IsPaused(ctx, "c", "q"); !errors.Is(err, errStore) {
		t.Error(err)
	}
	if _, err := m.PausedQueues(ctx, "c", []string{"q"}); !errors.Is(err, errStore) {
		t.Error(err)
	}
	// The worker reports store errors and keeps working.
	c, _ := m.Connection("memory")
	_, _ = c.Push(ctx, flakyJob{Max: 3, Crash: true}, "")
	w := NewWorker(m, WorkerOptions{Connection: "memory", Sleep: time.Nanosecond, StopWhenEmpty: true, MaxJobs: 1})
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if reported.Load() == 0 {
		t.Error("store errors not reported")
	}
}

func TestCacheResolvedOnce(t *testing.T) {
	calls := 0
	m, _ := newTestManager(t, WithCache(func() (cache.LockStore, error) { calls++; return cache.NewMemory(), nil }))
	_, _ = m.Cache()
	_, _ = m.Cache()
	if calls != 1 {
		t.Errorf("resolved %d times", calls)
	}
}

func TestTruthy(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "b:1;": true, "true": true, "": false, "0": false, "b:0;": false, "N;": false} {
		if truthy([]byte(v)) != want {
			t.Errorf("%q", v)
		}
	}
}
