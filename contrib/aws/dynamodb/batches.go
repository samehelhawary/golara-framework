package dynamodb

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/samehelhawary/golara-framework/bus"
	supportstr "github.com/samehelhawary/golara-framework/support/str"
)

// BatchOptions configures a BatchRepository.
type BatchOptions struct {
	// Application is the hash key value that separates applications
	// sharing the table.
	Application string
	// Table is the table name ("job_batches").
	Table string
	// TTL, when positive, sets TTLAttribute to now plus TTL on every
	// write, for DynamoDB's TTL to remove old batches (the source's
	// queue.batching.ttl, in seconds there).
	TTL time.Duration
	// TTLAttribute names the TTL attribute ("ttl").
	TTLAttribute string
	// Now is the clock (time.Now).
	Now func() time.Time
}

// BatchRepository is the source framework's DynamoBatchRepository:
// batches in a table keyed by application (hash) and id (range, an
// ordered UUID, so ids sort by creation). Old batches are removed by
// DynamoDB's TTL rather than pruned. Options are stored as JSON, as the
// database repository does, where the source stores serialized PHP.
type BatchRepository struct {
	c   API
	o   BatchOptions
	now func() time.Time
}

var _ bus.BatchRepository = (*BatchRepository)(nil)

// NewBatchRepository returns a repository on the client c.
func NewBatchRepository(c API, o BatchOptions) *BatchRepository {
	if o.Table == "" {
		o.Table = "job_batches"
	}
	if o.TTLAttribute == "" {
		o.TTLAttribute = "ttl"
	}
	r := &BatchRepository{c: c, o: o, now: o.Now}
	if r.now == nil {
		r.now = time.Now
	}
	return r
}

func (r *BatchRepository) key(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"application": s(r.o.Application), "id": s(id)}
}

func (r *BatchRepository) unix() string { return strconv.FormatInt(r.now().Unix(), 10) }

// Get returns up to limit batches, newest first, older than before when
// it is not empty.
func (r *BatchRepository) Get(ctx context.Context, limit int, before string) ([]*bus.Batch, error) {
	cond := "application = :application"
	vals := map[string]types.AttributeValue{":application": s(r.o.Application)}
	if before != "" {
		cond += " AND id < :id"
		vals[":id"] = s(before)
	}
	in := &ddb.QueryInput{
		TableName:                 aws.String(r.o.Table),
		KeyConditionExpression:    aws.String(cond),
		ExpressionAttributeValues: vals,
		ScanIndexForward:          aws.Bool(false),
	}
	if limit > 0 {
		in.Limit = aws.Int32(int32(min(limit, 1<<30))) //nolint:gosec // bounded
	}
	out, err := r.c.Query(ctx, in)
	if err != nil {
		return nil, err
	}
	batches := make([]*bus.Batch, 0, len(out.Items))
	for _, item := range out.Items {
		batches = append(batches, toBatch(item))
	}
	return batches, nil
}

// Find returns the batch id, or nil; a miss is read again consistently,
// as the source does.
func (r *BatchRepository) Find(ctx context.Context, id string) (*bus.Batch, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	for _, consistent := range []bool{false, true} {
		out, err := r.c.GetItem(ctx, &ddb.GetItemInput{
			TableName: aws.String(r.o.Table), Key: r.key(id), ConsistentRead: aws.Bool(consistent),
		})
		if err != nil {
			return nil, err
		}
		if out.Item != nil {
			return toBatch(out.Item), nil
		}
	}
	return nil, nil
}

// Store creates an empty batch.
func (r *BatchRepository) Store(ctx context.Context, name string, options bus.BatchOptions) (*bus.Batch, error) {
	opts, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	id := supportstr.OrderedUUID().String()
	item := map[string]types.AttributeValue{
		"application":    s(r.o.Application),
		"id":             s(id),
		"name":           s(name),
		"total_jobs":     n("0"),
		"pending_jobs":   n("0"),
		"failed_jobs":    n("0"),
		"failed_job_ids": &types.AttributeValueMemberL{Value: []types.AttributeValue{}},
		"options":        s(string(opts)),
		"created_at":     n(r.unix()),
		"cancelled_at":   &types.AttributeValueMemberNULL{Value: true},
		"finished_at":    &types.AttributeValueMemberNULL{Value: true},
	}
	if r.o.TTL > 0 {
		item[r.o.TTLAttribute] = n(r.expiry())
	}
	if _, err := r.c.PutItem(ctx, &ddb.PutItemInput{TableName: aws.String(r.o.Table), Item: item}); err != nil {
		return nil, err
	}
	return r.Find(ctx, id)
}

func (r *BatchRepository) expiry() string {
	return strconv.FormatInt(r.now().Add(r.o.TTL).Unix(), 10)
}

// update runs an UpdateItem with set, adding the TTL attribute when TTL is
// set.
func (r *BatchRepository) update(ctx context.Context, id, set string, vals map[string]types.AttributeValue, ret types.ReturnValue) (map[string]types.AttributeValue, error) {
	in := &ddb.UpdateItemInput{
		TableName:                 aws.String(r.o.Table),
		Key:                       r.key(id),
		ExpressionAttributeValues: vals,
		ReturnValues:              ret,
	}
	if r.o.TTL > 0 {
		set += ", #ttl = :ttl"
		vals[":ttl"] = n(r.expiry())
		in.ExpressionAttributeNames = map[string]string{"#ttl": r.o.TTLAttribute}
	}
	in.UpdateExpression = aws.String("SET " + set)
	out, err := r.c.UpdateItem(ctx, in)
	if err != nil {
		return nil, err
	}
	return out.Attributes, nil
}

// IncrementTotalJobs adds n pending jobs.
func (r *BatchRepository) IncrementTotalJobs(ctx context.Context, id string, amount int) error {
	_, err := r.update(ctx, id, "total_jobs = total_jobs + :val, pending_jobs = pending_jobs + :val",
		map[string]types.AttributeValue{":val": n(strconv.Itoa(amount))}, types.ReturnValueAllNew)
	return err
}

func counts(item map[string]types.AttributeValue) bus.UpdatedBatchJobCounts {
	p, _ := num(item, "pending_jobs")
	f, _ := num(item, "failed_jobs")
	return bus.UpdatedBatchJobCounts{PendingJobs: int(p), FailedJobs: int(f)}
}

// DecrementPendingJobs records a successful job.
func (r *BatchRepository) DecrementPendingJobs(ctx context.Context, id, _ string) (bus.UpdatedBatchJobCounts, error) {
	item, err := r.update(ctx, id, "pending_jobs = pending_jobs - :inc",
		map[string]types.AttributeValue{":inc": n("1")}, types.ReturnValueAllNew)
	if err != nil {
		return bus.UpdatedBatchJobCounts{}, err
	}
	return counts(item), nil
}

// IncrementFailedJobs records a failed job.
func (r *BatchRepository) IncrementFailedJobs(ctx context.Context, id, jobID string) (bus.UpdatedBatchJobCounts, error) {
	item, err := r.update(ctx, id, "failed_jobs = failed_jobs + :inc, failed_job_ids = list_append(failed_job_ids, :jobId)",
		map[string]types.AttributeValue{
			":inc":   n("1"),
			":jobId": &types.AttributeValueMemberL{Value: []types.AttributeValue{s(jobID)}},
		}, types.ReturnValueAllNew)
	if err != nil {
		return bus.UpdatedBatchJobCounts{}, err
	}
	return counts(item), nil
}

// MarkAsFinished sets the finish time.
func (r *BatchRepository) MarkAsFinished(ctx context.Context, id string) error {
	_, err := r.update(ctx, id, "finished_at = :timestamp",
		map[string]types.AttributeValue{":timestamp": n(r.unix())}, types.ReturnValueNone)
	return err
}

// Cancel cancels the batch and marks it finished.
func (r *BatchRepository) Cancel(ctx context.Context, id string) error {
	_, err := r.update(ctx, id, "cancelled_at = :timestamp, finished_at = :timestamp",
		map[string]types.AttributeValue{":timestamp": n(r.unix())}, types.ReturnValueNone)
	return err
}

// Delete removes the batch.
func (r *BatchRepository) Delete(ctx context.Context, id string) error {
	_, err := r.c.DeleteItem(ctx, &ddb.DeleteItemInput{TableName: aws.String(r.o.Table), Key: r.key(id)})
	return err
}

// Transaction runs fn: DynamoDB has no transactions over these updates,
// as in the source.
func (r *BatchRepository) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func timeOf(item map[string]types.AttributeValue, k string) *time.Time {
	v, ok := num(item, k)
	if !ok || v == 0 {
		return nil
	}
	t := time.Unix(v, 0)
	return &t
}

func toBatch(item map[string]types.AttributeValue) *bus.Batch {
	created, _ := num(item, "created_at")
	c := counts(item)
	total, _ := num(item, "total_jobs")
	f, _ := num(item, "failed_jobs")
	b := &bus.Batch{
		ID:           str(item, "id"),
		Name:         str(item, "name"),
		TotalJobs:    int(total),
		PendingJobs:  c.PendingJobs,
		FailedJobs:   int(f),
		FailedJobIDs: []string{},
		CreatedAt:    time.Unix(created, 0),
		CancelledAt:  timeOf(item, "cancelled_at"),
		FinishedAt:   timeOf(item, "finished_at"),
	}
	if l, ok := item["failed_job_ids"].(*types.AttributeValueMemberL); ok {
		for _, v := range l.Value {
			if sv, ok := v.(*types.AttributeValueMemberS); ok {
				b.FailedJobIDs = append(b.FailedJobIDs, sv.Value)
			}
		}
	}
	if opts := str(item, "options"); opts != "" {
		// Options that cannot be read (a PHP application's serialized
		// closures) are dropped, as the database repository does.
		_ = json.Unmarshal([]byte(opts), &b.Options)
	}
	return b
}
