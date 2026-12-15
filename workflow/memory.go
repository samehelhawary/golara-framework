package workflow

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"
)

// Memory is a Store in the process's memory: for tests and the sync
// queue. Its runs are lost when the process ends.
type Memory struct {
	mu   sync.Mutex
	runs map[string]*memRun
	keys map[string]string // key ط·آ·ط¢آ£ط·آ¢ط¢آ¢ط·آ£ط¢آ¢ط£آ¢أ¢â‚¬ع‘ط¢آ¬ط·آ¢ط¢آ ط·آ£ط¢آ¢ط£آ¢أ¢â‚¬ع‘ط¢آ¬ط£آ¢أ¢â‚¬â€چط¢آ¢ run ID
}

type memRun struct {
	rec        RunRecord
	key        string
	owner      string
	leaseUntil time.Time
	steps      map[int]StepRecord
	resumes    map[string]json.RawMessage
}

var _ Store = (*Memory)(nil)

// NewMemory returns an empty memory store.
func NewMemory() *Memory {
	return &Memory{runs: map[string]*memRun{}, keys: map[string]string{}}
}

// CreateRun implements Store.
func (s *Memory) CreateRun(_ context.Context, run RunRecord, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key != "" {
		if id, ok := s.keys[key]; ok {
			return id, false, nil
		}
		s.keys[key] = run.ID
	}
	s.runs[run.ID] = &memRun{rec: copyRun(run), key: key, steps: map[int]StepRecord{}, resumes: map[string]json.RawMessage{}}
	return run.ID, true, nil
}

// Run implements Store.
func (s *Memory) Run(_ context.Context, id string) (RunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return RunRecord{}, false, nil
	}
	rec := copyRun(r.rec)
	if r.owner != "" {
		rec.LeaseUntil = r.leaseUntil
	}
	return rec, true, nil
}

// Claim implements Store.
func (s *Memory) Claim(_ context.Context, id, owner string, now, until time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok || Finished(r.rec.Status) || (r.owner != "" && r.leaseUntil.After(now)) {
		return false, nil
	}
	r.owner, r.leaseUntil = owner, until
	r.rec.Status, r.rec.UpdatedAt = StatusRunning, now
	return true, nil
}

// Renew implements Store.
func (s *Memory) Renew(_ context.Context, id, owner string, until time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok || r.owner != owner {
		return false, nil
	}
	r.leaseUntil = until
	return true, nil
}

// Release implements Store.
func (s *Memory) Release(_ context.Context, id, owner string, u RunUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok || r.owner != owner {
		return nil
	}
	r.owner, r.leaseUntil = "", time.Time{}
	r.rec.Status, r.rec.Error, r.rec.WakeAt, r.rec.UpdatedAt = u.Status, u.Error, u.WakeAt, u.Now
	if u.Output != nil {
		r.rec.Output = slices.Clone(u.Output)
	}
	if Finished(u.Status) {
		r.rec.FinishedAt = u.Now
		if r.key != "" && s.keys[r.key] == id {
			delete(s.keys, r.key)
		}
	}
	return nil
}

// Steps implements Store.
func (s *Memory) Steps(_ context.Context, id string) ([]StepRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, nil
	}
	out := make([]StepRecord, 0, len(r.steps))
	for _, st := range r.steps {
		out = append(out, copyStep(st))
	}
	slices.SortFunc(out, func(a, b StepRecord) int { return a.Seq - b.Seq })
	return out, nil
}

// SaveStep implements Store.
func (s *Memory) SaveStep(_ context.Context, id string, st StepRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.runs[id]; ok {
		r.steps[st.Seq] = copyStep(st)
	}
	return nil
}

// AddResume implements Store.
func (s *Memory) AddResume(_ context.Context, id, name string, payload json.RawMessage, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return false, nil
	}
	if _, dup := r.resumes[name]; dup {
		return false, nil
	}
	r.resumes[name] = slices.Clone(payload)
	return true, nil
}

// Resume implements Store.
func (s *Memory) Resume(_ context.Context, id, name string) (json.RawMessage, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, false, nil
	}
	p, ok := r.resumes[name]
	return slices.Clone(p), ok, nil
}

func copyRun(r RunRecord) RunRecord {
	r.Input, r.Output = slices.Clone(r.Input), slices.Clone(r.Output)
	return r
}

func copyStep(s StepRecord) StepRecord {
	s.Result = slices.Clone(s.Result)
	return s
}
