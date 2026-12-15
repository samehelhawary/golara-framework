package workflow

import "time"

// Unlimited as Tries retries a step until it succeeds or returns Fatal.
const Unlimited = -1

// The default step policy: 3 tries, 10 seconds before the second and a
// minute before the third.
var (
	DefaultTries   = 3
	DefaultBackoff = []time.Duration{10 * time.Second, time.Minute}
)

type policy struct {
	tries   int // 0 for unlimited
	backoff []time.Duration
	timeout time.Duration
}

// wait is the backoff after the try-th failed try; the last value
// repeats.
func (p policy) wait(try int) time.Duration {
	if len(p.backoff) == 0 {
		return 0
	}
	if try-1 < len(p.backoff) {
		return p.backoff[try-1]
	}
	return p.backoff[len(p.backoff)-1]
}

// StepOption sets a step's policy.
type StepOption func(*policy)

// Tries sets the number of tries of a step, Unlimited for no limit.
func Tries(n int) StepOption {
	return func(p *policy) {
		if n == Unlimited || n <= 0 {
			p.tries = 0
		} else {
			p.tries = n
		}
	}
}

// Backoff sets the waits between a step's tries; the last value repeats.
func Backoff(waits ...time.Duration) StepOption {
	return func(p *policy) { p.backoff = waits }
}

// Timeout bounds each try of a step: its context ends after d.
func Timeout(d time.Duration) StepOption {
	return func(p *policy) { p.timeout = d }
}

func (r *Run) policy(opts []StepOption) policy {
	p := policy{tries: DefaultTries, backoff: DefaultBackoff}
	if r.opts.Tries != 0 {
		Tries(r.opts.Tries)(&p)
	}
	if r.opts.Backoff != nil {
		p.backoff = r.opts.Backoff
	}
	p.timeout = r.opts.Timeout
	for _, o := range opts {
		o(&p)
	}
	return p
}
