package client

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
)

// ErrQueued is returned by the verbs of a request built from a Pool: the
// request was queued, and its result is in the pool's PoolResults.
var ErrQueued = errors.New("client: request queued in a pool")

// Pool collects requests to send concurrently, the source framework's
// request pool. Requests built from the pool (As, Request, or the verb
// shortcuts) are queued instead of sent: their verbs return nil and
// ErrQueued, and the results come from the pool's PoolResults.
type Pool struct {
	f    *Factory
	mu   sync.Mutex
	jobs []poolJob
}

type poolJob struct {
	key string
	run func() (*Response, error)
}

// As returns a request whose result is stored under key.
func (p *Pool) As(key string) *PendingRequest {
	r := p.f.New()
	r.pool, r.poolKey = p, key
	return r
}

// Request returns a request whose result is stored under its position
// ("0", "1", ...).
func (p *Pool) Request() *PendingRequest { return p.As("") }

func (p *Pool) add(key string, run func() (*Response, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if key == "" {
		key = strconv.Itoa(len(p.jobs))
	}
	p.jobs = append(p.jobs, poolJob{key: key, run: run})
}

// PoolOption configures a pool run.
type PoolOption func(o *poolOptions)

type poolOptions struct {
	concurrency int
	onResult    func(key string, r *Response, err error)
}

// Concurrency limits how many requests run at once; 0 (the default) means
// no limit.
func Concurrency(n int) PoolOption { return func(o *poolOptions) { o.concurrency = n } }

// PoolResult is one pool request's outcome.
type PoolResult struct {
	Key      string
	Response *Response
	Err      error
}

// PoolResults holds a pool's outcomes in the order the requests were added.
type PoolResults struct {
	results []PoolResult
	index   map[string]int
}

// Get returns the response and error stored under key.
func (r *PoolResults) Get(key string) (*Response, error) {
	i, ok := r.index[key]
	if !ok {
		return nil, nil
	}
	return r.results[i].Response, r.results[i].Err
}

// Response returns the response stored under key, or nil.
func (r *PoolResults) Response(key string) *Response {
	resp, _ := r.Get(key)
	return resp
}

// Err returns the error stored under key, or nil.
func (r *PoolResults) Err(key string) error {
	_, err := r.Get(key)
	return err
}

// Keys returns the keys in order.
func (r *PoolResults) Keys() []string {
	keys := make([]string, len(r.results))
	for i, res := range r.results {
		keys[i] = res.Key
	}
	return keys
}

// Len returns the number of results.
func (r *PoolResults) Len() int { return len(r.results) }

// All returns the results in order.
func (r *PoolResults) All() []PoolResult { return slices.Clone(r.results) }

func (p *Pool) run(ctx context.Context, opts ...PoolOption) *PoolResults {
	var o poolOptions
	for _, fn := range opts {
		fn(&o)
	}
	p.mu.Lock()
	jobs := slices.Clone(p.jobs)
	p.mu.Unlock()
	res := &PoolResults{results: make([]PoolResult, len(jobs)), index: make(map[string]int, len(jobs))}
	for i, j := range jobs {
		res.index[j.key] = i
		res.results[i].Key = j.key
	}
	var cbMu sync.Mutex
	do := func(i int) {
		if err := ctx.Err(); err != nil {
			res.results[i].Err = err
			return
		}
		j := jobs[i]
		resp, err := j.run()
		res.results[i].Response, res.results[i].Err = resp, err
		if o.onResult != nil {
			cbMu.Lock()
			o.onResult(j.key, resp, err)
			cbMu.Unlock()
		}
	}
	workers := len(jobs)
	if o.concurrency > 0 && o.concurrency < workers {
		workers = o.concurrency
	}
	// Workers take the requests in order, so with a limit they start in the
	// order they were added.
	next := make(chan int, len(jobs))
	for i := range jobs {
		next <- i
	}
	close(next)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	wg.Wait()
	return res
}

// Batch sends a pool with lifecycle callbacks, the source framework's
// request batch. Callbacks run one at a time.
type Batch struct {
	f        *Factory
	fn       func(p *Pool)
	conc     int
	before   func(b *Batch)
	progress func(b *Batch, key string, r *Response)
	catch    func(b *Batch, key string, r *Response, err error)
	then     func(b *Batch, results *PoolResults)
	finally  func(b *Batch, results *PoolResults)

	total, pending, failed int
}

// TotalRequests returns how many requests the batch has.
func (b *Batch) TotalRequests() int { return b.total }

// PendingRequests returns how many requests have not finished yet.
func (b *Batch) PendingRequests() int { return b.pending }

// FailedRequests returns how many requests failed.
func (b *Batch) FailedRequests() int { return b.failed }

// Batch returns a batch of the requests fn queues.
func (f *Factory) Batch(fn func(p *Pool)) *Batch { return &Batch{f: f, fn: fn} }

// Before runs fn before any request is sent.
func (b *Batch) Before(fn func(b *Batch)) *Batch { b.before = fn; return b }

// Progress runs fn for each successful response.
func (b *Batch) Progress(fn func(b *Batch, key string, r *Response)) *Batch {
	b.progress = fn
	return b
}

// Catch runs fn for each failed response or error.
func (b *Batch) Catch(fn func(b *Batch, key string, r *Response, err error)) *Batch {
	b.catch = fn
	return b
}

// Then runs fn after all requests when none failed.
func (b *Batch) Then(fn func(b *Batch, results *PoolResults)) *Batch { b.then = fn; return b }

// Finally runs fn after all requests.
func (b *Batch) Finally(fn func(b *Batch, results *PoolResults)) *Batch { b.finally = fn; return b }

// Concurrency limits how many requests run at once.
func (b *Batch) Concurrency(n int) *Batch { b.conc = n; return b }

// ProcessedRequests returns how many requests finished.
func (b *Batch) ProcessedRequests() int { return b.total - b.pending }

// HasFailures reports whether a request failed.
func (b *Batch) HasFailures() bool { return b.failed > 0 }

// Send sends the batch and returns the results.
func (b *Batch) Send(ctx context.Context) *PoolResults {
	p := &Pool{f: b.f}
	b.fn(p)
	b.total = len(p.jobs)
	b.pending = b.total
	if b.before != nil {
		b.before(b)
	}
	res := p.run(ctx, Concurrency(b.conc), func(o *poolOptions) {
		o.onResult = func(key string, r *Response, err error) {
			b.pending--
			if err == nil && r != nil && !r.Failed() {
				if b.progress != nil {
					b.progress(b, key, r)
				}
				return
			}
			b.failed++
			if b.catch != nil {
				b.catch(b, key, r, err)
			}
		}
	})
	if !b.HasFailures() && b.then != nil {
		b.then(b, res)
	}
	if b.finally != nil {
		b.finally(b, res)
	}
	return res
}
