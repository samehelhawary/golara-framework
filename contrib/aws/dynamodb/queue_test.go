package dynamodb

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
)

func endpointCfg(table string) map[string]any {
	return map[string]any{"key": "x", "secret": "y", "region": "us-east-1", "endpoint": os.Getenv("GOLARA_DYNAMODB_ENDPOINT"), "table": table}
}

// Source: DynamoDbFailedJobProviderTest::testCanProperlyLogFailedJob, testCanRetrieveAllFailedJobs,
// testASingleJobCanBeFound, testNullIsReturnedIfJobNotFound, testJobsCanBeDeleted.
func TestFailedJobProvider(t *testing.T) {
	c := client(t)
	table := tableName(t, c)
	ctx := context.Background()
	check(t, CreateFailedJobsTable(ctx, c, table))
	p, err := FailedJobProviderFrom(ctx, "golara", endpointCfg(table))
	check(t, err)
	// A current time: DynamoDB Local's TTL removes items whose
	// expires_at has passed.
	start := time.Now().Truncate(time.Second)
	clk := &clock{t: start}
	p.WithClock(clk.now)

	id, err := p.Log(ctx, "sqs", "default", []byte(`{"uuid":"first"}`), errors.New("boom"))
	if err != nil || id != "first" {
		t.Fatalf("log = %q %v", id, err)
	}
	clk.travel(time.Minute)
	if _, err := p.Log(ctx, "sqs", "emails", []byte(`{"uuid":"second"}`), errors.New("bang")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Log(ctx, "sqs", "x", []byte(`{}`), errors.New("x")); err == nil {
		t.Error("logged a payload without a uuid")
	}
	// Another application's jobs are not listed.
	other := NewFailedJobProvider(c, "other", table)
	if _, err := other.Log(ctx, "sqs", "default", []byte(`{"uuid":"theirs"}`), errors.New("x")); err != nil {
		t.Fatal(err)
	}

	all, err := p.All(ctx)
	check(t, err)
	if len(all) != 2 || all[0].ID != "second" || all[1].ID != "first" {
		t.Fatalf("all = %+v", all)
	}
	if j := all[1]; j.Connection != "sqs" || j.Queue != "default" || string(j.Payload) != `{"uuid":"first"}` ||
		j.Exception == "" || !j.FailedAt.Equal(start) {
		t.Errorf("job = %+v", j)
	}
	ids, err := p.IDs(ctx, "emails")
	check(t, err)
	if len(ids) != 1 || ids[0] != "second" {
		t.Errorf("ids = %v", ids)
	}
	ids, _ = p.IDs(ctx, "")
	if len(ids) != 2 {
		t.Errorf("all ids = %v", ids)
	}
	j, err := p.Find(ctx, "first")
	if err != nil || j == nil || j.Queue != "default" {
		t.Errorf("find = %+v %v", j, err)
	}
	if j, err := p.Find(ctx, "missing"); err != nil || j != nil {
		t.Errorf("find missing = %+v %v", j, err)
	}
	if ok, err := p.Forget(ctx, "first"); err != nil || !ok {
		t.Errorf("forget = %v %v", ok, err)
	}
	if ok, _ := p.Forget(ctx, "first"); ok {
		t.Error("forgot twice")
	}
	if !errors.Is(p.Flush(ctx, 0, ""), ErrFailedFlushUnsupported) {
		t.Error("flush")
	}
	if NewFailedJobProvider(c, "a", "").table != "failed_jobs" {
		t.Error("default table")
	}
}

func newBatches(t *testing.T, ttl time.Duration) (*BatchRepository, *clock) {
	c := client(t)
	table := tableName(t, c)
	ctx := context.Background()
	cfg := endpointCfg(table)
	if ttl > 0 {
		cfg["ttl"] = int(ttl / time.Second)
		cfg["ttl_attribute"] = "expires"
	}
	r, err := BatchRepositoryFrom(ctx, "golara", cfg)
	check(t, err)
	check(t, r.CreateBatchesTable(ctx, c))
	clk := &clock{t: time.Now().Truncate(time.Second)}
	r.now = clk.now
	return r, clk
}

// Source: DynamoBatchTest::test_running_a_batch, test_retrieve_batch_by_id,
// test_retrieve_non_existent_batch, test_delete_batch_by_id, test_delete_non_existent_batch,
// test_batch_with_failing_job, test_get_batches; DynamoBatchTestWithTTL.
func TestBatchRepository(t *testing.T) {
	for _, ttl := range []time.Duration{0, time.Hour} {
		t.Run(ttl.String(), func(t *testing.T) {
			r, clk := newBatches(t, ttl)
			ctx := context.Background()
			b, err := r.Store(ctx, "import", bus.BatchOptions{Queue: "imports", AllowFailures: true})
			if err != nil || b == nil {
				t.Fatalf("store = %v %v", b, err)
			}
			if b.Name != "import" || b.TotalJobs != 0 || len(b.FailedJobIDs) != 0 || b.Options.Queue != "imports" ||
				!b.Options.AllowFailures || !b.CreatedAt.Equal(clk.now()) || b.FinishedAt != nil || b.CancelledAt != nil {
				t.Errorf("stored = %+v", b)
			}
			check(t, r.IncrementTotalJobs(ctx, b.ID, 3))
			counts, err := r.DecrementPendingJobs(ctx, b.ID, "job-1")
			check(t, err)
			if counts.PendingJobs != 2 || counts.FailedJobs != 0 {
				t.Errorf("after success = %+v", counts)
			}
			counts, err = r.IncrementFailedJobs(ctx, b.ID, "job-2")
			check(t, err)
			if counts.PendingJobs != 2 || counts.FailedJobs != 1 {
				t.Errorf("after failure = %+v", counts)
			}
			clk.travel(time.Minute)
			check(t, r.MarkAsFinished(ctx, b.ID))
			got, err := r.Find(ctx, b.ID)
			check(t, err)
			if got.TotalJobs != 3 || got.PendingJobs != 2 || got.FailedJobs != 1 || len(got.FailedJobIDs) != 1 ||
				got.FailedJobIDs[0] != "job-2" || got.FinishedAt == nil || !got.FinishedAt.Equal(clk.now()) {
				t.Errorf("found = %+v", got)
			}
			check(t, r.Cancel(ctx, b.ID))
			if got, _ := r.Find(ctx, b.ID); got.CancelledAt == nil {
				t.Error("not cancelled")
			}

			// Get: newest first, before an id, limited.
			b2, err := r.Store(ctx, "second", bus.BatchOptions{})
			check(t, err)
			b3, err := r.Store(ctx, "third", bus.BatchOptions{})
			check(t, err)
			list, err := r.Get(ctx, 2, "")
			check(t, err)
			if len(list) != 2 || list[0].ID != b3.ID || list[1].ID != b2.ID {
				t.Errorf("get = %v", list)
			}
			list, err = r.Get(ctx, 10, b3.ID)
			check(t, err)
			if len(list) != 2 || list[0].ID != b2.ID || list[1].ID != b.ID {
				t.Errorf("get before = %v", list)
			}
			err = r.Transaction(ctx, func(ctx context.Context) error { return r.Delete(ctx, b2.ID) })
			check(t, err)
			if got, err := r.Find(ctx, b2.ID); err != nil || got != nil {
				t.Errorf("deleted batch = %v %v", got, err)
			}
			check(t, r.Delete(ctx, "missing"))
			if got, err := r.Find(ctx, " "); err != nil || got != nil {
				t.Errorf("blank id = %v %v", got, err)
			}
		})
	}
}
