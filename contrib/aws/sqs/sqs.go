// Package sqs is the source framework's SQS queue (SqsQueue, SqsJob and
// SqsConnector) for Golara's queue manager. Payloads are the queue
// package's JSON, the same as the source's, so PHP and Go workers can
// share a queue. Large payloads can overflow into a cache store, as the
// source's overflow storage does.
package sqs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	sqsapi "github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/contrib/aws/internal/awsconf"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/str"
)

// MaxPayloadSize is SQS's largest message (the source's
// MAX_SQS_PAYLOAD_SIZE): a payload this big overflows when overflow
// storage is enabled.
const MaxPayloadSize = 1048576

// OverflowPrefix is the cache key prefix of overflowed payloads (the
// source's EXTENDED_PAYLOAD_CACHE_PREFIX).
const OverflowPrefix = "laravel:sqs-payloads:"

// API is the part of the SQS client the driver uses; a *sqs.Client
// implements it.
type API interface {
	SendMessage(ctx context.Context, in *sqsapi.SendMessageInput, opts ...func(*sqsapi.Options)) (*sqsapi.SendMessageOutput, error)
	ReceiveMessage(ctx context.Context, in *sqsapi.ReceiveMessageInput, opts ...func(*sqsapi.Options)) (*sqsapi.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqsapi.DeleteMessageInput, opts ...func(*sqsapi.Options)) (*sqsapi.DeleteMessageOutput, error)
	ChangeMessageVisibility(ctx context.Context, in *sqsapi.ChangeMessageVisibilityInput, opts ...func(*sqsapi.Options)) (*sqsapi.ChangeMessageVisibilityOutput, error)
	GetQueueAttributes(ctx context.Context, in *sqsapi.GetQueueAttributesInput, opts ...func(*sqsapi.Options)) (*sqsapi.GetQueueAttributesOutput, error)
	PurgeQueue(ctx context.Context, in *sqsapi.PurgeQueueInput, opts ...func(*sqsapi.Options)) (*sqsapi.PurgeQueueOutput, error)
}

// Overflow is the source's overflow storage configuration: payloads of
// MaxPayloadSize bytes or more (all of them when Always) are put in a
// cache store and the message carries a pointer to them.
type Overflow struct {
	Enabled bool
	Always  bool
	// Store is the cache store name ("" for the default store).
	Store string
	// DeleteAfterProcessing removes the payload when the job is deleted.
	DeleteAfterProcessing bool
	// FlushOnClear flushes the store when the queue is cleared.
	FlushOnClear bool
}

// Options configures a Driver.
type Options struct {
	// Queue is the default queue ("default").
	Queue string
	// Prefix is the queue URL prefix (https://sqs.<region>.amazonaws.com/<account>).
	Prefix string
	// Suffix is appended to queue names (before .fifo).
	Suffix string
	// Overflow is the overflow storage.
	Overflow Overflow
	// Cache resolves the overflow cache store by name.
	Cache func(name string) (cache.Store, error)
}

// Driver is the source framework's SqsQueue.
type Driver struct {
	c API
	o Options
}

var (
	_ queue.Driver      = (*Driver)(nil)
	_ queue.Clearer     = (*Driver)(nil)
	_ queue.Monitorable = (*Driver)(nil)
)

// New returns a driver on the client c.
func New(c API, o Options) *Driver {
	if o.Queue == "" {
		o.Queue = "default"
	}
	return &Driver{c: c, o: o}
}

// QueueURL is the source's getQueue: a URL as it is, else the prefix, the
// name and the suffix (kept before a .fifo ending).
func (d *Driver) QueueURL(name string) string {
	if name == "" {
		name = d.o.Queue
	}
	if u, err := url.Parse(name); err == nil && u.Scheme != "" && u.Host != "" {
		return name
	}
	prefix := strings.TrimRight(d.o.Prefix, "/")
	if base, ok := strings.CutSuffix(name, ".fifo"); ok {
		return prefix + "/" + finish(base, d.o.Suffix) + ".fifo"
	}
	return prefix + "/" + finish(name, d.o.Suffix)
}

// finish is Str::finish: s ending with suffix once.
func finish(s, suffix string) string {
	if suffix == "" || strings.HasSuffix(s, suffix) {
		return s
	}
	return s + suffix
}

func (d *Driver) store() (cache.Store, error) {
	if d.o.Cache == nil {
		return nil, errors.New("sqs: overflow storage needs a cache (WithCache)")
	}
	return d.o.Cache(d.o.Overflow.Store)
}

// overflow is the source's willOverflow and overflow.
func (d *Driver) overflow(ctx context.Context, payload []byte) ([]byte, error) {
	if !d.o.Overflow.Enabled || (!d.o.Overflow.Always && len(payload) < MaxPayloadSize) {
		return payload, nil
	}
	var head struct {
		UUID string `json:"uuid"`
	}
	if json.Unmarshal(payload, &head) != nil || head.UUID == "" {
		head.UUID = str.UUID().String()
	}
	st, err := d.store()
	if err != nil {
		return nil, err
	}
	path := OverflowPrefix + head.UUID
	if err := st.Forever(ctx, path, payload); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]string{"@pointer": path})
}

// Push sends payload to queue. A delay sets DelaySeconds on a standard
// queue (SQS allows 15 minutes at most); a FIFO queue gets the queue name
// as its message group and an ordered UUID as the deduplication id, the
// source's defaults for jobs that set neither.
func (d *Driver) Push(ctx context.Context, name string, payload []byte, delay time.Duration) (string, error) {
	if name == "" {
		name = d.o.Queue
	}
	body, err := d.overflow(ctx, payload)
	if err != nil {
		return "", err
	}
	in := &sqsapi.SendMessageInput{QueueUrl: aws.String(d.QueueURL(name)), MessageBody: aws.String(string(body))}
	fifo := strings.HasSuffix(name, ".fifo")
	if delay > 0 && !fifo {
		secs := int32(min((delay+time.Second-1)/time.Second, 1<<30)) //nolint:gosec // bounded
		in.DelaySeconds = secs
	}
	if fifo {
		in.MessageGroupId = aws.String(name)
		in.MessageDeduplicationId = aws.String(str.OrderedUUID().String())
	}
	out, err := d.c.SendMessage(ctx, in)
	if err != nil {
		return "", err
	}
	return aws.ToString(out.MessageId), nil
}

// Pop receives the next message of queue.
func (d *Driver) Pop(ctx context.Context, name string) (queue.RawJob, error) {
	u := d.QueueURL(name)
	out, err := d.c.ReceiveMessage(ctx, &sqsapi.ReceiveMessageInput{
		QueueUrl:                    aws.String(u),
		MaxNumberOfMessages:         1,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{types.MessageSystemAttributeNameApproximateReceiveCount},
	})
	if err != nil || len(out.Messages) == 0 {
		return nil, err
	}
	j := &Job{d: d, url: u, msg: out.Messages[0]}
	if err := j.load(ctx); err != nil {
		return nil, err
	}
	return j, nil
}

var sizeAttributes = []types.QueueAttributeName{
	types.QueueAttributeNameApproximateNumberOfMessages,
	types.QueueAttributeNameApproximateNumberOfMessagesDelayed,
	types.QueueAttributeNameApproximateNumberOfMessagesNotVisible,
}

func (d *Driver) attributes(ctx context.Context, name string, attrs ...types.QueueAttributeName) (int64, error) {
	out, err := d.c.GetQueueAttributes(ctx, &sqsapi.GetQueueAttributesInput{
		QueueUrl: aws.String(d.QueueURL(name)), AttributeNames: attrs,
	})
	if err != nil {
		return 0, err
	}
	var total int64
	for _, a := range attrs {
		v, _ := strconv.ParseInt(out.Attributes[string(a)], 10, 64)
		total += v
	}
	return total, nil
}

// Size counts the visible, delayed and in-flight messages.
func (d *Driver) Size(ctx context.Context, name string) (int64, error) {
	return d.attributes(ctx, name, sizeAttributes...)
}

// PendingSize counts the visible messages.
func (d *Driver) PendingSize(ctx context.Context, name string) (int64, error) {
	return d.attributes(ctx, name, sizeAttributes[0])
}

// DelayedSize counts the delayed messages.
func (d *Driver) DelayedSize(ctx context.Context, name string) (int64, error) {
	return d.attributes(ctx, name, sizeAttributes[1])
}

// ReservedSize counts the in-flight messages.
func (d *Driver) ReservedSize(ctx context.Context, name string) (int64, error) {
	return d.attributes(ctx, name, sizeAttributes[2])
}

// OldestPending is not supported by SQS, as in the source.
func (d *Driver) OldestPending(context.Context, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// Clear purges the queue and returns its size before, flushing the
// overflow store when FlushOnClear.
func (d *Driver) Clear(ctx context.Context, name string) (int64, error) {
	size, err := d.Size(ctx, name)
	if err != nil {
		return 0, err
	}
	if _, err := d.c.PurgeQueue(ctx, &sqsapi.PurgeQueueInput{QueueUrl: aws.String(d.QueueURL(name))}); err != nil {
		return 0, err
	}
	if d.o.Overflow.Enabled && d.o.Overflow.FlushOnClear {
		st, err := d.store()
		if err != nil {
			return size, err
		}
		return size, st.Flush(ctx)
	}
	return size, nil
}

// Job is a received message: the source's SqsJob.
type Job struct {
	d       *Driver
	url     string
	msg     types.Message
	body    []byte
	pointer string
}

// load reads the body, following an overflow pointer.
func (j *Job) load(ctx context.Context) error {
	raw := aws.ToString(j.msg.Body)
	j.body = []byte(raw)
	if !j.d.o.Overflow.Enabled || raw == "" {
		return nil
	}
	var p struct {
		Pointer *string `json:"@pointer"`
	}
	if json.Unmarshal(j.body, &p) != nil || p.Pointer == nil {
		return nil
	}
	st, err := j.d.store()
	if err != nil {
		return err
	}
	v, ok, err := st.Get(ctx, *p.Pointer)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("sqs: the overflowed payload [%s] is missing", *p.Pointer)
	}
	j.body, j.pointer = v, *p.Pointer
	return nil
}

// ID is the message id.
func (j *Job) ID() string { return aws.ToString(j.msg.MessageId) }

// Body is the payload.
func (j *Job) Body() []byte { return j.body }

// Attempts is the message's ApproximateReceiveCount.
func (j *Job) Attempts() int {
	n, _ := strconv.Atoi(j.msg.Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)])
	return n
}

// Message returns the SQS message (the source's getSqsJob).
func (j *Job) Message() types.Message { return j.msg }

// Delete deletes the message, and its overflowed payload when
// DeleteAfterProcessing.
func (j *Job) Delete(ctx context.Context) error {
	if _, err := j.d.c.DeleteMessage(ctx, &sqsapi.DeleteMessageInput{
		QueueUrl: aws.String(j.url), ReceiptHandle: j.msg.ReceiptHandle,
	}); err != nil {
		return err
	}
	if j.pointer != "" && j.d.o.Overflow.DeleteAfterProcessing {
		st, err := j.d.store()
		if err != nil {
			return err
		}
		_, err = st.Forget(ctx, j.pointer)
		return err
	}
	return nil
}

// Release makes the message visible again after delay, with
// ChangeMessageVisibility.
func (j *Job) Release(ctx context.Context, delay time.Duration) error {
	secs := int32(min((delay+time.Second-1)/time.Second, 1<<30)) //nolint:gosec // bounded
	_, err := j.d.c.ChangeMessageVisibility(ctx, &sqsapi.ChangeMessageVisibilityInput{
		QueueUrl: aws.String(j.url), ReceiptHandle: j.msg.ReceiptHandle, VisibilityTimeout: secs,
	})
	return err
}

// Option tunes the drivers Register builds.
type Option func(*registerOptions)

type registerOptions struct {
	httpClient aws.HTTPClient
	client     []func(*sqsapi.Options)
	cache      func(name string) (cache.Store, error)
}

// WithHTTPClient sets the SQS client's HTTP client.
func WithHTTPClient(c aws.HTTPClient) Option { return func(o *registerOptions) { o.httpClient = c } }

// WithClientOptions changes the SQS client options.
func WithClientOptions(fn func(*sqsapi.Options)) Option {
	return func(o *registerOptions) { o.client = append(o.client, fn) }
}

// WithCache sets the resolver of the overflow cache store, such as the
// application's cache manager's Store.
func WithCache(fn func(name string) (cache.Store, error)) Option {
	return func(o *registerOptions) { o.cache = fn }
}

// NewClient builds an SQS client from a connection configuration: key,
// secret, token, region and endpoint.
func NewClient(ctx context.Context, cfg map[string]any, opts ...Option) (*sqsapi.Client, error) {
	var o registerOptions
	for _, fn := range opts {
		fn(&o)
	}
	return newClient(ctx, cfg, &o)
}

func newClient(ctx context.Context, cfg map[string]any, o *registerOptions) (*sqsapi.Client, error) {
	ac, endpoint, err := awsconf.Load(ctx, cfg, o.httpClient)
	if err != nil {
		return nil, err
	}
	return sqsapi.NewFromConfig(ac, func(so *sqsapi.Options) {
		if endpoint != "" {
			so.BaseEndpoint = aws.String(endpoint)
		}
		for _, fn := range o.client {
			fn(so)
		}
	}), nil
}

// OptionsFrom reads a connection configuration: queue, prefix, suffix and
// overflow (enabled, always, store, delete_after_processing,
// flush_on_clear).
func OptionsFrom(cfg map[string]any) Options {
	o := Options{
		Queue:  awsconf.Str(cfg["queue"]),
		Prefix: awsconf.Str(cfg["prefix"]),
		Suffix: awsconf.Str(cfg["suffix"]),
	}
	if ov, ok := cfg["overflow"].(map[string]any); ok {
		o.Overflow = Overflow{
			Enabled:               awsconf.Bool(ov["enabled"]),
			Always:                awsconf.Bool(ov["always"]),
			Store:                 awsconf.Str(ov["store"]),
			DeleteAfterProcessing: awsconf.Bool(ov["delete_after_processing"]),
			FlushOnClear:          awsconf.Bool(ov["flush_on_clear"]),
		}
	}
	return o
}

// Register adds the "sqs" driver to the queue manager: the source's
// SqsConnector. Connection keys: key, secret, token, region, endpoint,
// queue, prefix, suffix, after_commit (read by the connection) and
// overflow.
func Register(m *queue.Manager, opts ...Option) {
	var ro registerOptions
	for _, fn := range opts {
		fn(&ro)
	}
	m.Extend("sqs", func(dc queue.DriverConfig) (queue.Driver, error) {
		c, err := newClient(context.Background(), dc.Options, &ro)
		if err != nil {
			return nil, fmt.Errorf("queue: connection [%s]: %w", dc.Name, err)
		}
		o := OptionsFrom(dc.Options)
		o.Cache = ro.cache
		return New(c, o), nil
	})
}
