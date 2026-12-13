package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	stdhttp "net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/str"
)

// FakeMap maps URL patterns to fake responses. A pattern matches the full
// request URL with '*' wildcards and an implied leading '*', so
// "github.com/*" matches "https://github.com/x". Values may be a
// *FakeResponse, a *ResponseSequence, a StubFunc, an int status, a string
// body, a []byte body, an error (a failed connection) or any other value,
// which is sent as a JSON body.
//
// Go maps have no order, so patterns are tried from the most specific
// (most literal characters) to the least; "*" is always last.
type FakeMap map[string]any

// StubFunc answers a faked request. Returning nil, nil means it does not
// handle the request, so the next stub is tried.
type StubFunc func(r *Request) (*FakeResponse, error)

// FakeResponse is a canned response for fakes, the source framework's
// Http::response.
type FakeResponse struct {
	status int
	header stdhttp.Header
	body   []byte
	err    error
}

// ResponseOf returns a fake response. body may be a string, []byte,
// io.Reader, nil or a value sent as JSON (with an application/json content
// type). The status defaults to 200.
func ResponseOf(body any, status ...int) *FakeResponse {
	r := &FakeResponse{status: stdhttp.StatusOK, header: stdhttp.Header{}}
	if len(status) > 0 && status[0] != 0 {
		r.status = status[0]
	}
	switch b := body.(type) {
	case nil:
	case string:
		r.body = []byte(b)
	case []byte:
		r.body = b
	case io.Reader:
		r.body, _ = io.ReadAll(b)
	default:
		js, err := json.Marshal(b)
		if err != nil {
			panic(fmt.Sprintf("client: fake response body: %v", err))
		}
		r.body = js
		r.header.Set("Content-Type", "application/json")
	}
	return r
}

// FailedConnection returns a fake that fails as a connection error. The
// message defaults to one naming the host.
func FailedConnection(message ...string) *FakeResponse {
	r := &FakeResponse{}
	if len(message) > 0 {
		r.err = fmt.Errorf("%s", message[0])
	}
	r.status = -1
	return r
}

// WithHeader sets a response header.
func (r *FakeResponse) WithHeader(name string, values ...string) *FakeResponse {
	r.header.Del(name)
	for _, v := range values {
		r.header.Add(name, v)
	}
	return r
}

// WithHeaders sets response headers.
func (r *FakeResponse) WithHeaders(h map[string]string) *FakeResponse {
	for k, v := range h {
		r.header.Set(k, v)
	}
	return r
}

func (r *FakeResponse) toHTTP(req *stdhttp.Request) (*stdhttp.Response, error) {
	if r.status == -1 {
		if r.err != nil {
			return nil, r.err
		}
		return nil, fmt.Errorf("could not resolve host: %s (faked connection failure) for %s", req.URL.Hostname(), req.URL)
	}
	h := r.header.Clone()
	if h == nil {
		h = stdhttp.Header{}
	}
	return &stdhttp.Response{
		Status:        fmt.Sprintf("%d %s", r.status, stdhttp.StatusText(r.status)),
		StatusCode:    r.status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		ContentLength: int64(len(r.body)),
		Request:       req,
	}, nil
}

// ResponseSequence answers successive requests with successive responses,
// the source framework's ResponseSequence. It is safe for concurrent use.
type ResponseSequence struct {
	mu            sync.Mutex
	responses     []any
	failWhenEmpty bool
	whenEmpty     *FakeResponse
}

// Sequence returns a sequence of the given responses (any FakeMap value).
func Sequence(responses ...any) *ResponseSequence {
	return &ResponseSequence{responses: slices.Clone(responses), failWhenEmpty: true}
}

// Push adds a response with the body and status (200 by default).
func (s *ResponseSequence) Push(body any, status ...int) *ResponseSequence {
	return s.PushResponse(ResponseOf(body, status...))
}

// PushStatus adds an empty response with the status.
func (s *ResponseSequence) PushStatus(status int) *ResponseSequence {
	return s.PushResponse(ResponseOf(nil, status))
}

// PushFile adds a response whose body is the file's contents; it panics if
// the file cannot be read, a programming error in a test.
func (s *ResponseSequence) PushFile(path string, status ...int) *ResponseSequence {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("client: push file: %v", err))
	}
	return s.PushResponse(ResponseOf(b, status...))
}

// PushFailedConnection adds a connection failure.
func (s *ResponseSequence) PushFailedConnection(message ...string) *ResponseSequence {
	return s.PushResponse(FailedConnection(message...))
}

// PushResponse adds a response (any FakeMap value).
func (s *ResponseSequence) PushResponse(r any) *ResponseSequence {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responses = append(s.responses, r)
	return s
}

// WhenEmpty answers with r once the sequence is empty, instead of failing.
func (s *ResponseSequence) WhenEmpty(r *FakeResponse) *ResponseSequence {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failWhenEmpty, s.whenEmpty = false, r
	return s
}

// DontFailWhenEmpty answers with an empty 200 response once the sequence
// is empty.
func (s *ResponseSequence) DontFailWhenEmpty() *ResponseSequence {
	return s.WhenEmpty(ResponseOf(nil))
}

// IsEmpty reports whether all responses were used.
func (s *ResponseSequence) IsEmpty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.responses) == 0
}

func (s *ResponseSequence) next(r *Request) (*FakeResponse, error) {
	s.mu.Lock()
	if len(s.responses) == 0 {
		fail, empty := s.failWhenEmpty, s.whenEmpty
		s.mu.Unlock()
		if fail {
			return nil, ErrSequenceEmpty
		}
		if empty == nil {
			empty = ResponseOf(nil)
		}
		return empty, nil
	}
	v := s.responses[0]
	s.responses = s.responses[1:]
	s.mu.Unlock()
	fr, _, err := answer(v, r)
	return fr, err
}

type stub struct {
	pattern string // "" matches every URL
	value   any
}

// answer turns a rule value into a fake response. ok is false when the
// value declines the request (a StubFunc returning nil, nil).
func answer(v any, r *Request) (*FakeResponse, bool, error) {
	switch x := v.(type) {
	case *FakeResponse:
		return x, true, nil
	case *ResponseSequence:
		fr, err := x.next(r)
		return fr, true, err
	case StubFunc:
		fr, err := x(r)
		return fr, fr != nil || err != nil, err
	case func(*Request) (*FakeResponse, error):
		fr, err := x(r)
		return fr, fr != nil || err != nil, err
	case func(*Request) *FakeResponse:
		fr := x(r)
		return fr, fr != nil, nil
	case int:
		if x < 100 || x > 599 {
			panic("client: HTTP status code must be between 100 and 599")
		}
		return ResponseOf(nil, x), true, nil
	case error:
		// Keep the error itself, so errors.Is sees a stubbed
		// context.DeadlineExceeded (a timeout) or a *net.OpError.
		return &FakeResponse{status: -1, err: x}, true, nil
	default:
		return ResponseOf(x), true, nil
	}
}

// compileRules turns Fake/Stub arguments into ordered stubs and collects
// the sequences among them.
func compileRules(rules []any, seqs *[]*ResponseSequence) []stub {
	var out []stub
	track := func(v any) {
		if s, ok := v.(*ResponseSequence); ok && seqs != nil {
			*seqs = append(*seqs, s)
		}
	}
	for _, rule := range rules {
		switch m := rule.(type) {
		case FakeMap:
			keys := make([]string, 0, len(m))
			for k := range m {
				keys = append(keys, k)
			}
			slices.SortStableFunc(keys, func(a, b string) int {
				la, lb := literalLen(a), literalLen(b)
				if la != lb {
					return lb - la
				}
				return strings.Compare(a, b)
			})
			for _, k := range keys {
				track(m[k])
				out = append(out, stub{pattern: k, value: m[k]})
			}
		case map[string]any:
			out = append(out, compileRules([]any{FakeMap(m)}, seqs)...)
		default:
			track(rule)
			out = append(out, stub{value: rule})
		}
	}
	return out
}

func literalLen(p string) int { return len(p) - strings.Count(p, "*") }

func (s stub) matches(url string) bool {
	if s.pattern == "" {
		return true
	}
	p := s.pattern
	if !strings.HasPrefix(p, "*") {
		p = "*" + p
	}
	return str.Is(p, url)
}

// RecordedPair is a recorded request and its response.
type RecordedPair struct {
	Request  *Request
	Response *Response
}

type fakeState struct {
	mu           sync.Mutex
	faking       bool
	recording    bool
	stubs        []stub
	sequences    []*ResponseSequence
	preventStray bool
	allowStray   []string
	recorded     []RecordedPair
}

func (s *fakeState) active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.faking || s.preventStray
}

func (s *fakeState) isRecording() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recording
}

// Fake answers requests with fakes and records them. Rules are FakeMaps,
// StubFuncs or single responses for every URL; with no rules every request
// gets an empty 200 response. Calling Fake again adds rules after the
// existing ones and clears the recorded requests.
func (f *Factory) Fake(rules ...any) *Factory {
	s := &f.fake
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faking, s.recording = true, true
	s.recorded = nil
	if len(rules) == 0 {
		rules = []any{ResponseOf(nil)}
	}
	s.stubs = append(s.stubs, compileRules(rules, &s.sequences)...)
	return f
}

// Record records requests and responses without faking them.
func (f *Factory) Record() *Factory {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	f.fake.recording = true
	return f
}

// Sequence returns a response sequence tracked by AssertSequencesAreEmpty.
func (f *Factory) Sequence(responses ...any) *ResponseSequence {
	seq := Sequence(responses...)
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	f.fake.sequences = append(f.fake.sequences, seq)
	return seq
}

// FakeSequence fakes the URL pattern ("*" when empty) with a new sequence
// and returns it.
func (f *Factory) FakeSequence(pattern ...string) *ResponseSequence {
	p := "*"
	if len(pattern) > 0 && pattern[0] != "" {
		p = pattern[0]
	}
	seq := Sequence()
	f.Fake(FakeMap{p: seq})
	return seq
}

// PreventStrayRequests makes requests that match no fake fail with a
// *StrayRequestError instead of reaching the network.
func (f *Factory) PreventStrayRequests(prevent ...bool) *Factory {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	f.fake.preventStray = len(prevent) == 0 || prevent[0]
	return f
}

// AllowStrayRequests lets unfaked requests to the URL patterns through
// while stray requests are prevented; with no patterns it allows all.
func (f *Factory) AllowStrayRequests(patterns ...string) *Factory {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	if len(patterns) == 0 {
		f.fake.preventStray, f.fake.allowStray = false, nil
		return f
	}
	f.fake.allowStray = slices.Clone(patterns)
	return f
}

// Recorded returns the recorded pairs for which fn returns true (all of
// them when fn is nil).
func (f *Factory) Recorded(fn func(r *Request, resp *Response) bool) []RecordedPair {
	f.fake.mu.Lock()
	pairs := slices.Clone(f.fake.recorded)
	f.fake.mu.Unlock()
	if fn == nil {
		return pairs
	}
	out := pairs[:0]
	for _, p := range pairs {
		if fn(p.Request, p.Response) {
			out = append(out, p)
		}
	}
	return out
}

// AssertSent fails the test unless a recorded request satisfies fn.
func (f *Factory) AssertSent(t TB, fn func(r *Request, resp *Response) bool) {
	t.Helper()
	if len(f.Recorded(fn)) == 0 {
		t.Errorf("An expected request was not recorded.")
	}
}

// AssertNotSent fails the test if a recorded request satisfies fn.
func (f *Factory) AssertNotSent(t TB, fn func(r *Request, resp *Response) bool) {
	t.Helper()
	if len(f.Recorded(fn)) > 0 {
		t.Errorf("An unexpected request was recorded.")
	}
}

// AssertNothingSent fails the test if any request was recorded.
func (f *Factory) AssertNothingSent(t TB) {
	t.Helper()
	if n := len(f.Recorded(nil)); n > 0 {
		t.Errorf("Requests were recorded: %d.", n)
	}
}

// AssertSentCount fails the test unless exactly n requests were recorded.
func (f *Factory) AssertSentCount(t TB, n int) {
	t.Helper()
	if got := len(f.Recorded(nil)); got != n {
		t.Errorf("Expected %d requests to be recorded, got %d.", n, got)
	}
}

// AssertSentInOrder fails the test unless the recorded requests match the
// expectations in order: each is a URL string or a func(*Request,
// *Response) bool.
func (f *Factory) AssertSentInOrder(t TB, expected ...any) {
	t.Helper()
	pairs := f.Recorded(nil)
	if len(pairs) != len(expected) {
		t.Errorf("Expected %d requests to be recorded, got %d.", len(expected), len(pairs))
		return
	}
	for i, e := range expected {
		ok := false
		switch x := e.(type) {
		case string:
			ok = pairs[i].Request.URL() == x
		case func(*Request, *Response) bool:
			ok = x(pairs[i].Request, pairs[i].Response)
		case func(*Request) bool:
			ok = x(pairs[i].Request)
		}
		if !ok {
			t.Errorf("An expected request (#%d) was not recorded.", i+1)
		}
	}
}

// AssertSequencesAreEmpty fails the test unless every tracked sequence was
// used up.
func (f *Factory) AssertSequencesAreEmpty(t TB) {
	t.Helper()
	f.fake.mu.Lock()
	seqs := slices.Clone(f.fake.sequences)
	f.fake.mu.Unlock()
	for _, s := range seqs {
		if !s.IsEmpty() {
			t.Errorf("Not all response sequences are empty.")
			return
		}
	}
}

// fakeTransport answers requests from the stubs, then lets unmatched ones
// through unless stray requests are prevented.
type fakeTransport struct {
	f     *Factory
	stubs []stub
	next  stdhttp.RoundTripper
}

func (t *fakeTransport) RoundTrip(req *stdhttp.Request) (*stdhttp.Response, error) {
	view := newRequest(req)
	s := &t.f.fake
	s.mu.Lock()
	stubs := append(slices.Clone(t.stubs), s.stubs...)
	prevent, allow := s.preventStray, slices.Clone(s.allowStray)
	s.mu.Unlock()
	u := req.URL.String()
	for _, st := range stubs {
		if !st.matches(u) {
			continue
		}
		fr, ok, err := answer(st.value, view)
		if !ok {
			continue
		}
		if err != nil {
			return nil, err
		}
		return fr.toHTTP(req)
	}
	if prevent {
		allowed := false
		for _, p := range allow {
			if (stub{pattern: p}).matches(u) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, &StrayRequestError{URL: u}
		}
	}
	return t.next.RoundTrip(req)
}

// recorder records each request with its response.
type recorder struct {
	f    *Factory
	next stdhttp.RoundTripper
}

func (rc *recorder) RoundTrip(req *stdhttp.Request) (*stdhttp.Response, error) {
	view := newRequest(req)
	resp, err := rc.next.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	body, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if rerr != nil {
		return resp, rerr
	}
	copied := *resp
	copied.Body = http0
	rec := newResponse(&copied, body)
	rc.f.fake.mu.Lock()
	rc.f.fake.recorded = append(rc.f.fake.recorded, RecordedPair{Request: view, Response: rec})
	rc.f.fake.mu.Unlock()
	return resp, nil
}

var http0 = stdhttp.NoBody

// TB is the subset of testing.TB the assertions and Fake use.
type TB = support.TB

// Fake replaces the default factory with a faking one until the test ends
// and returns it, for assertions.
func Fake(t TB, rules ...any) *Factory {
	t.Helper()
	f := NewFactory().Fake(rules...)
	prev := SetDefault(f)
	t.Cleanup(func() { SetDefault(prev) })
	return f
}
