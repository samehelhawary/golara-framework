package process

import (
	"context"
	"iter"
	"os"
	"strconv"
	"sync"
	"time"
)

// Pool is a set of processes run concurrently. Build one with NewPool (or
// Factory.Pool): each pending process the builder creates through the Pool
// joins it, keyed by its As name or else by its position.
type Pool struct {
	factory *Factory
	build   func(p *Pool)
	entries []poolEntry
	limit   int
}

type poolEntry struct {
	key     string
	pending *Pending
}

// NewPool returns a pool built by build on the default factory.
func NewPool(build func(p *Pool)) *Pool { return Default().Pool(build) }

// Pool returns a pool built by build.
func (f *Factory) Pool(build func(p *Pool)) *Pool { return &Pool{factory: f, build: build} }

// Concurrently builds a pool, runs it and waits for every process.
func Concurrently(ctx context.Context, build func(p *Pool), output ...PoolOutputFunc) (*PoolResults, error) {
	return Default().Concurrently(ctx, build, output...)
}

// Concurrently builds a pool, runs it and waits for every process.
func (f *Factory) Concurrently(ctx context.Context, build func(p *Pool), output ...PoolOutputFunc) (*PoolResults, error) {
	return f.Pool(build).Run(ctx, output...)
}

// PoolOutputFunc receives a pool process's output with its key.
type PoolOutputFunc func(typ OutputType, buffer, key string)

// Limit runs at most n processes at a time in Run (0, the default, runs
// them all at once). Start always starts every process.
func (p *Pool) Limit(n int) *Pool { p.limit = n; return p }

func (p *Pool) add(key string) *Pending {
	pe := p.factory.New()
	p.entries = append(p.entries, poolEntry{key: key, pending: pe})
	return pe
}

// As returns a pending process that joins the pool under name.
func (p *Pool) As(name string) *Pending { return p.add(name) }

// Command returns a pending process, running name with args, that joins
// the pool.
func (p *Pool) Command(name string, args ...string) *Pending { return p.add("").Command(name, args...) }

// Shell returns a pending process, running line, that joins the pool.
func (p *Pool) Shell(line string) *Pending { return p.add("").Shell(line) }

// Dir returns a pending process, running in dir, that joins the pool.
func (p *Pool) Dir(dir string) *Pending { return p.add("").Dir(dir) }

// Env returns a pending process with extra variables that joins the pool.
func (p *Pool) Env(env map[string]string) *Pending { return p.add("").Env(env) }

// Timeout returns a pending process with a timeout that joins the pool.
func (p *Pool) Timeout(d time.Duration) *Pending { return p.add("").Timeout(d) }

// Quietly returns a pending process without output that joins the pool.
func (p *Pool) Quietly() *Pending { return p.add("").Quietly() }

// Input returns a pending process reading input that joins the pool.
func (p *Pool) Input(input any) *Pending { return p.add("").Input(input) }

func (p *Pool) prepare() {
	if p.build != nil && p.entries == nil {
		p.build(p)
	}
	for i := range p.entries {
		if p.entries[i].key == "" {
			p.entries[i].key = strconv.Itoa(i)
		}
	}
}

// Start starts every process and returns the running pool. When a
// process cannot start, the ones already started are stopped.
func (p *Pool) Start(ctx context.Context, output ...PoolOutputFunc) (*RunningPool, error) {
	p.prepare()
	out := firstPoolOutput(output)
	rp := &RunningPool{}
	for _, e := range p.entries {
		r, err := e.pending.Start(ctx, keyed(out, e.key))
		if err != nil {
			rp.Stop(time.Second)
			return nil, err
		}
		rp.keys = append(rp.keys, e.key)
		rp.procs = append(rp.procs, r)
	}
	return rp, nil
}

// Run runs every process (at most Limit at a time) and waits for them.
// The returned error is the first start or timeout error; the results of
// the other processes are still returned.
func (p *Pool) Run(ctx context.Context, output ...PoolOutputFunc) (*PoolResults, error) {
	if p.limit <= 0 {
		rp, err := p.Start(ctx, output...)
		if err != nil {
			return nil, err
		}
		return rp.Wait()
	}
	p.prepare()
	out := firstPoolOutput(output)
	res := &PoolResults{keys: make([]string, len(p.entries)), results: make([]*Result, len(p.entries))}
	sem := make(chan struct{}, p.limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for i, e := range p.entries {
		res.keys[i] = e.key
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r, err := e.pending.Run(ctx, keyed(out, e.key))
			mu.Lock()
			defer mu.Unlock()
			res.results[i] = r
			if err != nil && first == nil {
				first = err
			}
		}()
	}
	wg.Wait()
	return res, first
}

func firstPoolOutput(fns []PoolOutputFunc) PoolOutputFunc {
	for _, fn := range fns {
		if fn != nil {
			return fn
		}
	}
	return nil
}

func keyed(out PoolOutputFunc, key string) OutputFunc {
	if out == nil {
		return nil
	}
	return func(typ OutputType, buf string) { out(typ, buf, key) }
}

// RunningPool is a started pool.
type RunningPool struct {
	keys  []string
	procs []Running
}

// Len returns the number of processes.
func (rp *RunningPool) Len() int { return len(rp.procs) }

// Get returns the process with the key, or nil.
func (rp *RunningPool) Get(key string) Running {
	for i, k := range rp.keys {
		if k == key {
			return rp.procs[i]
		}
	}
	return nil
}

// All iterates over the keys and processes in order.
func (rp *RunningPool) All() iter.Seq2[string, Running] {
	return func(yield func(string, Running) bool) {
		for i, k := range rp.keys {
			if !yield(k, rp.procs[i]) {
				return
			}
		}
	}
}

// Running returns the processes still running.
func (rp *RunningPool) Running() []Running {
	var out []Running
	for _, r := range rp.procs {
		if r.Running() {
			out = append(out, r)
		}
	}
	return out
}

// Signal sends sig to every running process.
func (rp *RunningPool) Signal(sig os.Signal) {
	for _, r := range rp.Running() {
		_ = r.Signal(sig)
	}
}

// Stop stops every running process.
func (rp *RunningPool) Stop(timeout time.Duration, sig ...os.Signal) {
	var wg sync.WaitGroup
	for _, r := range rp.procs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Stop(timeout, sig...)
		}()
	}
	wg.Wait()
}

// Wait waits for every process. The returned error is the first timeout
// error; every result is returned.
func (rp *RunningPool) Wait() (*PoolResults, error) {
	res := &PoolResults{keys: rp.keys, results: make([]*Result, len(rp.procs))}
	var first error
	for i, r := range rp.procs {
		out, err := r.Wait()
		res.results[i] = out
		if err != nil && first == nil {
			first = err
		}
	}
	return res, first
}

// PoolResults holds the results of a pool, keyed like its processes.
type PoolResults struct {
	keys    []string
	results []*Result
}

// Len returns the number of results.
func (pr *PoolResults) Len() int { return len(pr.results) }

// Get returns the result with the key (a name, or a position for unnamed
// processes), or nil.
func (pr *PoolResults) Get(key string) *Result {
	for i, k := range pr.keys {
		if k == key {
			return pr.results[i]
		}
	}
	return nil
}

// At returns the i-th result.
func (pr *PoolResults) At(i int) *Result { return pr.results[i] }

// All iterates over the keys and results in order.
func (pr *PoolResults) All() iter.Seq2[string, *Result] {
	return func(yield func(string, *Result) bool) {
		for i, k := range pr.keys {
			if !yield(k, pr.results[i]) {
				return
			}
		}
	}
}

// Collect returns the results in order.
func (pr *PoolResults) Collect() []*Result { return append([]*Result(nil), pr.results...) }

// Successful reports whether every process succeeded.
func (pr *PoolResults) Successful() bool {
	for _, r := range pr.results {
		if r == nil || !r.Successful() {
			return false
		}
	}
	return true
}

// Failed reports whether any process failed.
func (pr *PoolResults) Failed() bool { return !pr.Successful() }
