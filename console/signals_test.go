package console

import (
	"os"
	"slices"
	"sync"
)

// chanSet records the channels registered through notify, so tests can
// deliver signals without sending real ones.
type chanSet struct {
	mu    sync.Mutex
	chans map[chan<- os.Signal][]os.Signal
}

func (s *chanSet) send(sig os.Signal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch, sigs := range s.chans {
		if slices.Contains(sigs, sig) {
			select {
			case ch <- sig:
			default:
			}
		}
	}
}

func (s *chanSet) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.chans)
}

// fakeSignals replaces notify and stopNotify with s and returns a restore
// function. Tests using it must not run in parallel.
func fakeSignals(s *chanSet) (restore func()) {
	s.chans = map[chan<- os.Signal][]os.Signal{}
	oldNotify, oldStop := notify, stopNotify
	notify = func(c chan<- os.Signal, sig ...os.Signal) {
		s.mu.Lock()
		s.chans[c] = append(s.chans[c], sig...)
		s.mu.Unlock()
	}
	stopNotify = func(c chan<- os.Signal) {
		s.mu.Lock()
		delete(s.chans, c)
		s.mu.Unlock()
	}
	return func() { notify, stopNotify = oldNotify, oldStop }
}
