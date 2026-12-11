package sqs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	sqsapi "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/str"
)

// fakeAPI records the requests and answers from fields.
type fakeAPI struct {
	mu       sync.Mutex
	sent     []*sqsapi.SendMessageInput
	received []*sqsapi.ReceiveMessageInput
	deleted  []*sqsapi.DeleteMessageInput
	changed  []*sqsapi.ChangeMessageVisibilityInput
	attrIn   []*sqsapi.GetQueueAttributesInput
	purged   []string
	messages []types.Message
	attrs    map[string]string
	err      error
}

func (f *fakeAPI) SendMessage(_ context.Context, in *sqsapi.SendMessageInput, _ ...func(*sqsapi.Options)) (*sqsapi.SendMessageOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, in)
	return &sqsapi.SendMessageOutput{MessageId: aws.String("message-id")}, f.err
}

func (f *fakeAPI) ReceiveMessage(_ context.Context, in *sqsapi.ReceiveMessageInput, _ ...func(*sqsapi.Options)) (*sqsapi.ReceiveMessageOutput, error) {
	f.received = append(f.received, in)
	return &sqsapi.ReceiveMessageOutput{Messages: f.messages}, f.err
}

func (f *fakeAPI) DeleteMessage(_ context.Context, in *sqsapi.DeleteMessageInput, _ ...func(*sqsapi.Options)) (*sqsapi.DeleteMessageOutput, error) {
	f.deleted = append(f.deleted, in)
	return &sqsapi.DeleteMessageOutput{}, f.err
}

func (f *fakeAPI) ChangeMessageVisibility(_ context.Context, in *sqsapi.ChangeMessageVisibilityInput, _ ...func(*sqsapi.Options)) (*sqsapi.ChangeMessageVisibilityOutput, error) {
	f.changed = append(f.changed, in)
	return &sqsapi.ChangeMessageVisibilityOutput{}, f.err
}

func (f *fakeAPI) GetQueueAttributes(_ context.Context, in *sqsapi.GetQueueAttributesInput, _ ...func(*sqsapi.Options)) (*sqsapi.GetQueueAttributesOutput, error) {
	f.attrIn = append(f.attrIn, in)
	return &sqsapi.GetQueueAttributesOutput{Attributes: f.attrs}, f.err
}

func (f *fakeAPI) PurgeQueue(_ context.Context, in *sqsapi.PurgeQueueInput, _ ...func(*sqsapi.Options)) (*sqsapi.PurgeQueueOutput, error) {
	f.purged = append(f.purged, aws.ToString(in.QueueUrl))
	return &sqsapi.PurgeQueueOutput{}, f.err
}

const prefix = "https://sqs.someregion.amazonaws.com/1234567891011"

// Source: QueueSqsQueueTest::testGetQueueProperlyResolvesUrlWithPrefix and its
// fifo, without-prefix, suffix and suffixed-once variants.
func TestQueueURL(t *testing.T) {
	cases := []struct {
		o          Options
		name, want string
	}{
		{Options{Prefix: prefix}, "test", prefix + "/test"},
		{Options{Prefix: prefix}, "test.fifo", prefix + "/test.fifo"},
		{Options{Prefix: prefix + "/"}, "", prefix + "/default"},
		{Options{Prefix: prefix}, prefix + "/other", prefix + "/other"},
		{Options{Prefix: prefix}, prefix + "/other.fifo", prefix + "/other.fifo"},
		{Options{Prefix: prefix, Suffix: "-staging"}, "test", prefix + "/test-staging"},
		{Options{Prefix: prefix, Suffix: "-staging"}, "test.fifo", prefix + "/test-staging.fifo"},
		{Options{Prefix: prefix, Suffix: "-staging"}, "test-staging", prefix + "/test-staging"},
		{Options{Prefix: prefix, Suffix: "-staging"}, "test-staging.fifo", prefix + "/test-staging.fifo"},
	}
	for _, c := range cases {
		if got := New(&fakeAPI{}, c.o).QueueURL(c.name); got != c.want {
			t.Errorf("QueueURL(%q) with %+v = %q, want %q", c.name, c.o, got, c.want)
		}
	}
}

// Source: QueueSqsQueueTest::testPushProperlyPushesJobOntoSqs,
// testDelayedPushProperlyPushesJobOntoSqs, testPushProperlyPushesJobStringOntoSqsFifoQueue,
// testDelayedPushProperlyPushesJobStringOntoSqsFifoQueueWithoutDelay.
func TestPush(t *testing.T) {
	f := &fakeAPI{}
	d := New(f, Options{Prefix: prefix})
	ctx := context.Background()
	id, err := d.Push(ctx, "", []byte(`{"uuid":"u"}`), 0)
	if err != nil || id != "message-id" {
		t.Fatalf("push = %q %v", id, err)
	}
	if _, err := d.Push(ctx, "emails", []byte("x"), 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Push(ctx, "jobs.fifo", []byte("y"), 10*time.Second); err != nil {
		t.Fatal(err)
	}
	s0, s1, s2 := f.sent[0], f.sent[1], f.sent[2]
	if aws.ToString(s0.QueueUrl) != prefix+"/default" || aws.ToString(s0.MessageBody) != `{"uuid":"u"}` || s0.DelaySeconds != 0 || s0.MessageGroupId != nil {
		t.Errorf("push = %+v", s0)
	}
	if aws.ToString(s1.QueueUrl) != prefix+"/emails" || s1.DelaySeconds != 2 {
		t.Errorf("delayed push = %+v", s1)
	}
	if s2.DelaySeconds != 0 || aws.ToString(s2.MessageGroupId) != "jobs.fifo" || len(aws.ToString(s2.MessageDeduplicationId)) != 36 {
		t.Errorf("fifo push = %+v", s2)
	}
	f.err = errors.New("boom")
	if _, err := d.Push(ctx, "x", []byte("z"), 0); err == nil {
		t.Error("push error swallowed")
	}
}

// Source: QueueSqsQueueTest::testPopProperlyPopsJobOffOfSqs, testPopProperlyHandlesEmptyMessage;
// QueueSqsJobTest::testDeleteRemovesTheJobFromSqs, testReleaseProperlyReleasesTheJobOntoSqs.
func TestPopDeleteRelease(t *testing.T) {
	f := &fakeAPI{}
	d := New(f, Options{Prefix: prefix})
	ctx := context.Background()
	j, err := d.Pop(ctx, "default")
	if err != nil || j != nil {
		t.Fatalf("empty pop = %v %v", j, err)
	}
	f.messages = []types.Message{{
		MessageId: aws.String("m1"), ReceiptHandle: aws.String("rh"), Body: aws.String(`{"job":"x"}`),
		Attributes: map[string]string{"ApproximateReceiveCount": "3"},
	}}
	j, err = d.Pop(ctx, "default")
	if err != nil || j == nil {
		t.Fatalf("pop = %v %v", j, err)
	}
	if got := f.received[1].MessageSystemAttributeNames; len(got) != 1 || got[0] != types.MessageSystemAttributeNameApproximateReceiveCount {
		t.Errorf("attribute names = %v", got)
	}
	if j.ID() != "m1" || string(j.Body()) != `{"job":"x"}` || j.Attempts() != 3 {
		t.Errorf("job = %s %s %d", j.ID(), j.Body(), j.Attempts())
	}
	if m := j.(*Job).Message(); aws.ToString(m.ReceiptHandle) != "rh" {
		t.Errorf("message = %+v", m)
	}
	if err := j.Release(ctx, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if c := f.changed[0]; aws.ToString(c.QueueUrl) != prefix+"/default" || aws.ToString(c.ReceiptHandle) != "rh" || c.VisibilityTimeout != 2 {
		t.Errorf("release = %+v", c)
	}
	if err := j.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if dl := f.deleted[0]; aws.ToString(dl.ReceiptHandle) != "rh" {
		t.Errorf("delete = %+v", dl)
	}
}

// Source: QueueSqsQueueTest::testSizeProperlyReadsSqsQueueSize, testPendingSize…,
// testDelayedSize…, testReservedSize…
func TestSizes(t *testing.T) {
	f := &fakeAPI{attrs: map[string]string{
		"ApproximateNumberOfMessages": "1", "ApproximateNumberOfMessagesDelayed": "2", "ApproximateNumberOfMessagesNotVisible": "4",
	}}
	d := New(f, Options{Prefix: prefix})
	ctx := context.Background()
	for _, c := range []struct {
		fn   func(context.Context, string) (int64, error)
		want int64
	}{{d.Size, 7}, {d.PendingSize, 1}, {d.DelayedSize, 2}, {d.ReservedSize, 4}} {
		if n, err := c.fn(ctx, ""); err != nil || n != c.want {
			t.Errorf("size = %d %v, want %d", n, err, c.want)
		}
	}
	if len(f.attrIn[0].AttributeNames) != 3 || len(f.attrIn[1].AttributeNames) != 1 {
		t.Errorf("attribute requests = %+v", f.attrIn)
	}
	if _, ok, err := d.OldestPending(ctx, ""); ok || err != nil {
		t.Error("oldest pending is not supported")
	}
	f.err = errors.New("boom")
	if _, err := d.Size(ctx, ""); err == nil {
		t.Error("size error swallowed")
	}
	if _, err := d.Clear(ctx, ""); err == nil {
		t.Error("clear error swallowed")
	}
}

func overflowStore() (*cache.Memory, func(string) (cache.Store, error), *[]string) {
	m := cache.NewMemory()
	var names []string
	return m, func(name string) (cache.Store, error) {
		names = append(names, name)
		return m, nil
	}, &names
}

// Source: QueueSqsQueueTest::testPushRawStoresPayloadToCacheWhenExceedingThreshold,
// testPushRawDoesNotStoreToCacheWhenBelowThreshold, testPushRawAlwaysStoresToCacheWhenAlwaysIsTrue,
// testPushRawDoesNotStoreToCacheWhenNotEnabled; QueueSqsJobTest::testGetRawBodyResolvesPointerFromCache,
// testDeleteCleansUpCacheKeyWhenCleanupEnabled, testDeleteDoesNotCleanUpWhenCleanupDisabled,
// testGetRawBodyReturnsPointerBodyWhenExtendedStoreIsDisabled.
func TestOverflow(t *testing.T) {
	ctx := context.Background()
	big := `{"uuid":"big-uuid","data":"` + strings.Repeat("x", MaxPayloadSize) + `"}`

	f := &fakeAPI{}
	if _, err := New(f, Options{Overflow: Overflow{Enabled: true}}).Push(ctx, "q", []byte(big), 0); err == nil {
		t.Error("overflow without a cache")
	}

	mem, resolve, names := overflowStore()
	d := New(f, Options{Prefix: prefix, Cache: resolve, Overflow: Overflow{Enabled: true, Store: "s3cache", DeleteAfterProcessing: true}})
	if _, err := d.Push(ctx, "q", []byte(big), 0); err != nil {
		t.Fatal(err)
	}
	body := aws.ToString(f.sent[len(f.sent)-1].MessageBody)
	if body != `{"@pointer":"laravel:sqs-payloads:big-uuid"}` || (*names)[0] != "s3cache" {
		t.Errorf("overflowed body = %s (store %v)", body, *names)
	}
	if v, ok, _ := mem.Get(ctx, OverflowPrefix+"big-uuid"); !ok || string(v) != big {
		t.Error("payload not in the cache")
	}
	if _, err := d.Push(ctx, "q", []byte(`{"uuid":"small"}`), 0); err != nil {
		t.Fatal(err)
	}
	if body := aws.ToString(f.sent[len(f.sent)-1].MessageBody); body != `{"uuid":"small"}` {
		t.Errorf("small body = %s", body)
	}
	always := New(f, Options{Cache: resolve, Overflow: Overflow{Enabled: true, Always: true}})
	if _, err := always.Push(ctx, "q", []byte(`not json`), 0); err != nil {
		t.Fatal(err)
	}
	if body := aws.ToString(f.sent[len(f.sent)-1].MessageBody); !strings.HasPrefix(body, `{"@pointer":"laravel:sqs-payloads:`) {
		t.Errorf("always body = %s", body)
	}

	// The job reads the payload back and removes it once deleted.
	f.messages = []types.Message{{MessageId: aws.String("m"), ReceiptHandle: aws.String("rh"), Body: aws.String(`{"@pointer":"laravel:sqs-payloads:big-uuid"}`)}}
	j, err := d.Pop(ctx, "q")
	if err != nil || string(j.Body()) != big {
		t.Fatalf("pop = %v", err)
	}
	if err := j.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := mem.Get(ctx, OverflowPrefix+"big-uuid"); ok {
		t.Error("payload kept after delete")
	}
	// A missing payload is an error; a disabled store returns the pointer.
	if _, err := d.Pop(ctx, "q"); err == nil {
		t.Error("missing payload")
	}
	plain := New(f, Options{})
	if j, err := plain.Pop(ctx, "q"); err != nil || !strings.Contains(string(j.Body()), "@pointer") {
		t.Errorf("disabled overflow body = %v", err)
	}
	f.messages[0].Body = aws.String(`{"job":"plain"}`)
	if j, err := d.Pop(ctx, "q"); err != nil || string(j.Body()) != `{"job":"plain"}` {
		t.Errorf("plain body = %v", err)
	}
}

// Source: QueueSqsQueueTest::testClearFlushesOverflowStoreWhenFlushOnClearEnabled,
// testClearDoesNotFlushOverflowStoreWhenFlushOnClearDisabled,
// testClearForwardsConfiguredStoreNameToFactory.
func TestClear(t *testing.T) {
	ctx := context.Background()
	f := &fakeAPI{attrs: map[string]string{"ApproximateNumberOfMessages": "5"}}
	mem, resolve, names := overflowStore()
	_ = mem.Put(ctx, "k", []byte("v"), 0)
	d := New(f, Options{Prefix: prefix, Cache: resolve, Overflow: Overflow{Enabled: true, FlushOnClear: true, Store: "big"}})
	if n, err := d.Clear(ctx, "q"); err != nil || n != 5 {
		t.Fatalf("clear = %d %v", n, err)
	}
	if f.purged[0] != prefix+"/q" || (*names)[0] != "big" {
		t.Errorf("purged %v from store %v", f.purged, *names)
	}
	if _, ok, _ := mem.Get(ctx, "k"); ok {
		t.Error("overflow store not flushed")
	}
	_ = mem.Put(ctx, "k", []byte("v"), 0)
	if _, err := New(f, Options{Cache: resolve, Overflow: Overflow{Enabled: true}}).Clear(ctx, "q"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := mem.Get(ctx, "k"); !ok {
		t.Error("store flushed without flush_on_clear")
	}
	if _, err := New(f, Options{Overflow: Overflow{Enabled: true, FlushOnClear: true}}).Clear(ctx, "q"); err == nil {
		t.Error("flush without a cache")
	}
}

func TestOptionsFrom(t *testing.T) {
	o := OptionsFrom(map[string]any{
		"queue": "jobs", "prefix": prefix, "suffix": "-x",
		"overflow": map[string]any{"enabled": true, "always": "true", "store": "s", "delete_after_processing": 1, "flush_on_clear": true},
	})
	if o.Queue != "jobs" || o.Prefix != prefix || o.Suffix != "-x" ||
		o.Overflow != (Overflow{Enabled: true, Always: true, Store: "s", DeleteAfterProcessing: true, FlushOnClear: true}) {
		t.Errorf("options = %+v", o)
	}
}

// endpoint returns the SQS endpoint of the integration tests, or skips.
func endpoint(t *testing.T) string {
	t.Helper()
	ep := os.Getenv("GOLARA_SQS_ENDPOINT")
	if ep == "" {
		t.Skip("set GOLARA_SQS_ENDPOINT (docker compose up -d sqs)")
	}
	return ep
}

type integrationJob struct {
	Name string `json:"name"`
}

var (
	ranMu sync.Mutex
	ran   []string
)

func (j *integrationJob) Handle(context.Context) error {
	ranMu.Lock()
	defer ranMu.Unlock()
	ran = append(ran, j.Name)
	return nil
}

func init() {
	queue.Register[*integrationJob]("Tests\\SqsIntegrationJob")
}

// TestIntegration runs jobs through the sqs driver against ElasticMQ: push,
// delay, release, attempts, size and clear.
func TestIntegration(t *testing.T) {
	ep := endpoint(t)
	ctx := context.Background()
	cfg := map[string]any{"key": "x", "secret": "y", "region": "elasticmq", "endpoint": ep}
	c, err := NewClient(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	name := "golara-" + strings.ToLower(str.Random(8))
	created, err := c.CreateQueue(ctx, &sqsapi.CreateQueueInput{QueueName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}
	u := aws.ToString(created.QueueUrl)
	t.Cleanup(func() { _, _ = c.DeleteQueue(context.Background(), &sqsapi.DeleteQueueInput{QueueUrl: aws.String(u)}) })
	qprefix := strings.TrimSuffix(u, "/"+name)

	m := queue.NewManager(queue.Config{Default: "sqs", Connections: map[string]map[string]any{
		"sqs": {"driver": "sqs", "key": "x", "secret": "y", "region": "elasticmq", "endpoint": ep, "prefix": qprefix, "queue": name},
	}})
	Register(m)
	conn, err := m.Connection("sqs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Push(ctx, &integrationJob{Name: "first"}, ""); err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Size(ctx, ""); err != nil || n != 1 {
		t.Fatalf("size = %d %v", n, err)
	}
	j, err := conn.Pop(ctx, "")
	if err != nil || j == nil {
		t.Fatalf("pop = %v %v", j, err)
	}
	if j.Attempts() != 1 {
		t.Errorf("attempts = %d", j.Attempts())
	}
	var p struct {
		DisplayName string `json:"displayName"`
	}
	if err := json.Unmarshal(j.Body(), &p); err != nil || p.DisplayName != "Tests\\SqsIntegrationJob" {
		t.Errorf("payload = %s", j.Body())
	}
	// A released job comes back with one more attempt.
	if err := j.Release(ctx, 0); err != nil {
		t.Fatal(err)
	}
	// The worker runs it (the second attempt) and deletes it.
	w := queue.NewWorker(m, queue.WorkerOptions{Connection: "sqs", Queues: []string{name}, MaxTries: 3})
	if err := w.RunNextJob(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Size(ctx, ""); err != nil || n != 0 {
		t.Errorf("size after the worker = %d %v", n, err)
	}
	ranMu.Lock()
	if len(ran) != 1 || ran[0] != "first" {
		t.Errorf("ran = %v", ran)
	}
	ranMu.Unlock()
	// A delayed job is invisible until its delay passes.
	if _, err := conn.Later(ctx, time.Second, &integrationJob{Name: "later"}, ""); err != nil {
		t.Fatal(err)
	}
	if j, err := conn.Pop(ctx, ""); err != nil || j != nil {
		t.Fatalf("delayed job popped early: %v %v", j, err)
	}
	d := conn.Driver().(*Driver)
	if n, _ := d.DelayedSize(ctx, ""); n != 1 {
		t.Errorf("delayed size = %d", n)
	}
	if n, err := d.Clear(ctx, ""); err != nil || n != 1 {
		t.Errorf("clear = %d %v", n, err)
	}
}
