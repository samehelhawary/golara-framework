package dynamodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/samehelhawary/golara-framework/queue"
)

// ErrFailedFlushUnsupported is returned by FailedJobProvider.Flush, as the
// source refuses to flush DynamoDB failed-job storage.
var ErrFailedFlushUnsupported = errors.New("dynamodb: DynamoDb failed job storage may not be flushed. Please use DynamoDb's TTL features on your expires_at attribute")

// failedRetention is how long a failed job is kept before its expires_at:
// the source's addWeek.
const failedRetention = 7 * 24 * time.Hour

// FailedJobProvider is the source framework's DynamoDbFailedJobProvider:
// failed jobs in a table keyed by application (hash) and uuid (range),
// with an expires_at a week after the failure for DynamoDB's TTL.
type FailedJobProvider struct {
	c           API
	application string
	table       string
	now         func() time.Time
}

var _ queue.FailedJobRepository = (*FailedJobProvider)(nil)

// NewFailedJobProvider returns the provider for application's jobs in
// table ("failed_jobs" when empty).
func NewFailedJobProvider(c API, application, table string) *FailedJobProvider {
	if table == "" {
		table = "failed_jobs"
	}
	return &FailedJobProvider{c: c, application: application, table: table, now: time.Now}
}

// WithClock sets the clock.
func (p *FailedJobProvider) WithClock(now func() time.Time) *FailedJobProvider {
	p.now = now
	return p
}

func (p *FailedJobProvider) key(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"application": s(p.application), "uuid": s(id)}
}

// Log stores a failed job under the payload's uuid.
func (p *FailedJobProvider) Log(ctx context.Context, connection, queueName string, payload []byte, err error) (string, error) {
	var head struct {
		UUID string `json:"uuid"`
	}
	if jerr := json.Unmarshal(payload, &head); jerr != nil || head.UUID == "" {
		return "", fmt.Errorf("dynamodb: the failed job payload has no uuid")
	}
	at := p.now()
	_, perr := p.c.PutItem(ctx, &ddb.PutItemInput{
		TableName: aws.String(p.table),
		Item: map[string]types.AttributeValue{
			"application": s(p.application),
			"uuid":        s(head.UUID),
			"connection":  s(connection),
			"queue":       s(queueName),
			"payload":     s(string(payload)),
			"exception":   s(queue.FormatException(err)),
			"failed_at":   n(strconv.FormatInt(at.Unix(), 10)),
			"expires_at":  n(strconv.FormatInt(at.Add(failedRetention).Unix(), 10)),
		},
	})
	if perr != nil {
		return "", perr
	}
	return head.UUID, nil
}

// IDs returns the failed job ids, newest first, of queueName when it is
// not empty.
func (p *FailedJobProvider) IDs(ctx context.Context, queueName string) ([]string, error) {
	all, err := p.All(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, j := range all {
		if queueName == "" || j.Queue == queueName {
			ids = append(ids, j.ID)
		}
	}
	return ids, nil
}

// All returns the application's failed jobs, newest first.
func (p *FailedJobProvider) All(ctx context.Context) ([]queue.FailedJob, error) {
	var jobs []queue.FailedJob
	var start map[string]types.AttributeValue
	for {
		out, err := p.c.Query(ctx, &ddb.QueryInput{
			TableName:                 aws.String(p.table),
			Select:                    types.SelectAllAttributes,
			KeyConditionExpression:    aws.String("application = :application"),
			ExpressionAttributeValues: map[string]types.AttributeValue{":application": s(p.application)},
			ScanIndexForward:          aws.Bool(false),
			ExclusiveStartKey:         start,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range out.Items {
			jobs = append(jobs, failedJob(item))
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		start = out.LastEvaluatedKey
	}
	slices.SortStableFunc(jobs, func(a, b queue.FailedJob) int { return b.FailedAt.Compare(a.FailedAt) })
	return jobs, nil
}

func str(item map[string]types.AttributeValue, k string) string {
	if v, ok := item[k].(*types.AttributeValueMemberS); ok {
		return v.Value
	}
	return ""
}

func num(item map[string]types.AttributeValue, k string) (int64, bool) {
	v, ok := item[k].(*types.AttributeValueMemberN)
	if !ok {
		return 0, false
	}
	i, err := strconv.ParseInt(v.Value, 10, 64)
	return i, err == nil
}

func failedJob(item map[string]types.AttributeValue) queue.FailedJob {
	at, _ := num(item, "failed_at")
	return queue.FailedJob{
		ID:         str(item, "uuid"),
		Connection: str(item, "connection"),
		Queue:      str(item, "queue"),
		Payload:    []byte(str(item, "payload")),
		Exception:  str(item, "exception"),
		FailedAt:   time.Unix(at, 0),
	}
}

// Find returns the failed job id, or nil.
func (p *FailedJobProvider) Find(ctx context.Context, id string) (*queue.FailedJob, error) {
	out, err := p.c.GetItem(ctx, &ddb.GetItemInput{TableName: aws.String(p.table), Key: p.key(id)})
	if err != nil || out.Item == nil {
		return nil, err
	}
	j := failedJob(out.Item)
	return &j, nil
}

// Forget deletes the failed job id and reports whether it existed.
func (p *FailedJobProvider) Forget(ctx context.Context, id string) (bool, error) {
	out, err := p.c.DeleteItem(ctx, &ddb.DeleteItemInput{
		TableName: aws.String(p.table), Key: p.key(id), ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		return false, err
	}
	return len(out.Attributes) > 0, nil
}

// Flush is not supported, as in the source: it returns
// ErrFailedFlushUnsupported.
func (p *FailedJobProvider) Flush(context.Context, int, string) error {
	return ErrFailedFlushUnsupported
}
