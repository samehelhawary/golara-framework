package client

import (
	"context"
	"errors"
	"io"
	stdhttp "net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support"
)

// spyTB records assertion failures.
type spyTB struct {
	failed bool
	msgs   []string
}

func (s *spyTB) Helper()        {}
func (s *spyTB) Cleanup(func()) {}
func (s *spyTB) Errorf(f string, _ ...any) {
	s.failed = true
	s.msgs = append(s.msgs, f)
}

func mustOK(t *testing.T) func(r *Response, err error) *Response {
	t.Helper()
	return func(r *Response, err error) *Response {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return r
	}
}

func TestStubbedResponsesAndStatusHelpers(t *testing.T) {
	// Source: HttpClientTest::testStubbedResponsesAreReturnedAfterFaking,
	// testStatusCodeShorthand and the status helper tests
	ctx := t.Context()
	cases := []struct {
		status int
		check  func(r *Response) bool
	}{
		{200, (*Response).OK},
		{201, (*Response).Created},
		{202, (*Response).Accepted},
		{204, func(r *Response) bool { return r.NoContent() }},
		{301, (*Response).MovedPermanently},
		{302, (*Response).Found},
		{304, (*Response).NotModified},
		{400, (*Response).BadRequest},
		{401, (*Response).Unauthorized},
		{402, (*Response).PaymentRequired},
		{403, (*Response).Forbidden},
		{404, (*Response).NotFound},
		{408, (*Response).RequestTimeout},
		{409, (*Response).Conflict},
		{422, (*Response).UnprocessableEntity},
		{422, (*Response).UnprocessableContent},
		{429, (*Response).TooManyRequests},
	}
	for _, c := range cases {
		f := NewFactory().Fake(c.status)
		r := mustOK(t)(f.New().WithoutRedirecting().Get(ctx, "https://example.com"))
		if r.Status() != c.status || !c.check(r) {
			t.Errorf("status %d: helper false", c.status)
		}
	}
	f := NewFactory().Fake(FakeMap{"*": 500})
	r := mustOK(t)(f.New().Get(ctx, "https://example.com"))
	if !r.ServerError() || !r.Failed() || r.ClientError() || r.Successful() || r.Redirect() {
		t.Error("500 classification wrong")
	}
	if r.Reason() != "Internal Server Error" {
		t.Errorf("Reason = %q", r.Reason())
	}
	r = mustOK(t)(NewFactory().Fake(302).New().WithoutRedirecting().Get(ctx, "https://example.com"))
	if !r.Redirect() || r.Failed() {
		t.Error("302 classification wrong")
	}
	if !mustOK(t)(NewFactory().Fake(200).New().Get(ctx, "https://example.com")).NoContent(200) {
		t.Error("NoContent(200) with an empty body")
	}
}

func TestBodyShorthandsAndJSON(t *testing.T) {
	// Source: HttpClientTest::testBodyShorthands, testResponseBodyCasting,
	// testResponseCanBeReturnedAsCollection
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{
		"text.test/*": "Hello",
		"json.test/*": map[string]any{"result": map[string]any{"foo": "bar"}, "list": []any{1, 2}},
		"bad.test/*":  ResponseOf("not json"),
	})
	r := mustOK(t)(f.New().Get(ctx, "https://text.test/a"))
	if r.Body() != "Hello" || r.JSON() != nil {
		t.Errorf("text body = %q json %v", r.Body(), r.JSON())
	}
	r = mustOK(t)(f.New().Get(ctx, "https://json.test/a"))
	if r.JSON("result.foo") != "bar" || r.Header("Content-Type") != "application/json" {
		t.Errorf("json = %v, ct %q", r.JSON("result.foo"), r.Header("Content-Type"))
	}
	if r.JSONOr("missing", "def") != "def" || r.JSON("missing") != nil {
		t.Error("missing key defaults wrong")
	}
	if got := r.Collect("list"); len(got) != 2 || got[1] != float64(2) {
		t.Errorf("Collect(list) = %v", got)
	}
	if got := r.Collect("result"); len(got) != 1 || got[0] != "bar" {
		t.Errorf("Collect(result) = %v", got)
	}
	if got := r.Collect("result.foo"); len(got) != 1 {
		t.Errorf("Collect(scalar) = %v", got)
	}
	if got := r.Collect("nope"); len(got) != 0 {
		t.Errorf("Collect(missing) = %v", got)
	}
	var v struct {
		Result struct{ Foo string }
	}
	if err := r.Decode(&v); err != nil || v.Result.Foo != "bar" {
		t.Errorf("Decode = %+v %v", v, err)
	}
	r = mustOK(t)(f.New().Get(ctx, "https://bad.test/a"))
	if r.JSON() != nil || r.JSONOr("x", 1) != 1 {
		t.Error("invalid JSON should read as nil")
	}
	if r.EffectiveURI().String() != "https://bad.test/a" || r.TransferStats().URL == nil {
		t.Errorf("EffectiveURI = %v", r.EffectiveURI())
	}
	if _, err := io.ReadAll(r.Reader()); err != nil || r.Raw() == nil || r.Close() != nil {
		t.Error("Reader/Raw/Close")
	}
}

func TestURLsCanBeStubbedByPath(t *testing.T) {
	// Source: HttpClientTest::testUrlsCanBeStubbedByPath
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{
		"foo.com/*": map[string]any{"page": "foo"},
		"bar.com/*": map[string]any{"page": "bar"},
		"*":         map[string]any{"page": "fallback"},
	})
	for host, want := range map[string]string{"foo": "foo", "bar": "bar", "fallback": "fallback"} {
		r := mustOK(t)(f.New().Post(ctx, "http://"+host+".com/test"))
		if r.JSON("page") != want {
			t.Errorf("%s: page = %v", host, r.JSON("page"))
		}
	}
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.URL() == "http://foo.com/test" && r.HasHeader("Content-Type", "application/json")
	})
}

func TestRequestBodies(t *testing.T) {
	// Source: HttpClientTest::testSendRequestBodyAsJsonByDefault,
	// testCanSendJsonData, testCanSendFormData, testCanSendMultipartData,
	// testFilesCanBeAttached, testSendStreamRequestBody
	ctx := t.Context()
	f := NewFactory().Fake()

	mustOK(t)(f.New().Post(ctx, "http://foo.com/json", map[string]any{"name": "Taylor", "title": "Laravel Developer"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.IsJSON() && r.Get("name") == "Taylor" && r.Body() == `{"name":"Taylor","title":"Laravel Developer"}`
	})

	mustOK(t)(f.New().AsForm().Post(ctx, "http://foo.com/form", map[string]any{"name": "Taylor Otwell", "tags": []any{"a", "b"}, "user": map[string]any{"id": 1}}))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		tags, _ := r.Get("tags").([]any)
		return r.URL() == "http://foo.com/form" && r.IsForm() && r.Get("name") == "Taylor Otwell" &&
			len(tags) == 2 && tags[1] == "b" && r.Get("user.id") == "1" &&
			strings.Contains(r.Body(), "name=Taylor+Otwell")
	})
	for _, data := range []any{url.Values{"a": {"1"}}, map[string]string{"a": "1"}, "a=1", Query{"a": 1}} {
		f2 := NewFactory().Fake()
		mustOK(t)(f2.New().AsForm().Post(ctx, "http://foo.com/f", data))
		f2.AssertSent(t, func(r *Request, _ *Response) bool { return r.Get("a") == "1" })
	}

	mustOK(t)(f.New().
		Attach("attachment", "photo", "photo.jpg", map[string]string{"X-Test": "yes"}).
		Attach("reader", strings.NewReader("streamed"), "r.txt").
		Post(ctx, "http://foo.com/multipart", map[string]any{"foo": "bar"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		parts := r.Parts()
		return r.URL() == "http://foo.com/multipart" && r.IsMultipart() &&
			r.HasFile("attachment", "photo", "photo.jpg") && r.HasFile("reader", "streamed") &&
			!r.HasFile("attachment", "other") && !r.HasFile("attachment", "", "x.jpg") &&
			!r.HasFile("missing") &&
			r.Get("foo") == "bar" && len(parts) == 3 && parts[1].Headers["X-Test"] == "yes"
	})
	mustOK(t)(f.New().AsMultipart().Post(ctx, "http://foo.com/parts", []Part{{Name: "a", Contents: []byte("1")}, {Name: "n", Contents: 7}}))
	mustOK(t)(f.New().AsMultipart().Post(ctx, "http://foo.com/parts2", map[string]string{"b": "2"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Get("a") == "1" && r.Get("n") == "7" })
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Get("b") == "2" && !r.HasFile("x") })
	if _, err := f.New().AsMultipart().Post(ctx, "http://foo.com/bad", 42); err == nil {
		t.Error("unsupported multipart data should fail")
	}

	mustOK(t)(f.New().WithBody("raw text", "text/plain").Post(ctx, "http://foo.com/raw", "ignored"))
	mustOK(t)(f.New().WithBody([]byte(`{"a":1}`)).Put(ctx, "http://foo.com/rawjson"))
	mustOK(t)(f.New().WithBody(strings.NewReader("r"), "text/plain").Patch(ctx, "http://foo.com/reader"))
	mustOK(t)(f.New().WithBody(42, "text/plain").Delete(ctx, "http://foo.com/num"))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.URL() == "http://foo.com/raw" && r.Body() == "raw text" && r.HasHeader("Content-Type", "text/plain") &&
			len(r.Data()) == 0
	})
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Get("a") == float64(1) && r.Method() == "PUT" })
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Body() == "42" && r.Method() == "DELETE" })

	mustOK(t)(f.New().Send(ctx, "options", "http://foo.com/opt", []byte("x")))
	mustOK(t)(f.New().Post(ctx, "http://foo.com/list", []any{"a"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Method() == "OPTIONS" && r.Body() == "x" })
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.Get("0") == "a" })
	if _, err := f.New().Post(ctx, "http://foo.com/bad", func() {}); err == nil {
		t.Error("unencodable JSON should fail")
	}
}

func TestParseQuery(t *testing.T) {
	got := parseQuery("a[b][c]=1&l[]=x&l[]=y&bad=%zz&%zz=v&&plain=p&odd[=q")
	if b, _ := got["a"].(map[string]any)["b"].(map[string]any); b["c"] != "1" {
		t.Errorf("nested = %v", got["a"])
	}
	if l, _ := got["l"].([]any); len(l) != 2 || l[1] != "y" {
		t.Errorf("list = %v", got["l"])
	}
	if got["bad"] != "%zz" || got["%zz"] != "v" || got["plain"] != "p" || got["odd["] != "q" {
		t.Errorf("raw values = %v", got)
	}
	if len(toMap("scalar")) != 0 {
		t.Error("toMap scalar")
	}
}

func TestHeadersAndAuth(t *testing.T) {
	// Source: HttpClientTest::testItMergesMultipleHeaders,
	// testItCanReplaceHeaders, testItCanSendToken, testItCanSendUserAgent,
	// testItOnlySendsOneUserAgentHeader, testRequestHeadersAreCheckedCaseInsensitively
	ctx := t.Context()
	f := NewFactory().Fake()
	mustOK(t)(f.New().
		WithHeaders(map[string]string{"X-Test-Header": "foo"}).
		WithHeaders(map[string]string{"X-Test-Header": "bar"}).
		WithHeader("X-Test-Header", "baz", "qux").
		WithToken("token").
		WithUserAgent("Agent1").WithUserAgent("Agent2").
		AcceptJSON().
		Post(ctx, "http://foo.com/json"))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.HasHeaders(map[string][]string{"X-Test-Header": {"foo", "bar", "baz", "qux"}}) &&
			r.HasHeader("x-test-header", "foo") &&
			r.HasHeader("Authorization", "Bearer token") &&
			len(r.Header("User-Agent")) == 1 && r.HasHeader("User-Agent", "Agent2") &&
			r.HasHeader("Accept", "application/json") && len(r.Headers()) > 0 &&
			!r.HasHeader("Missing") && !r.HasHeader("X-Test-Header", "nope") &&
			!r.HasHeaders(map[string][]string{"X-Test-Header": {"nope"}})
	})
	mustOK(t)(f.New().WithHeaders(map[string]string{"X-A": "1"}).ReplaceHeaders(map[string]string{"X-A": "2"}).
		WithBasicAuth("u", "p").Get(ctx, "http://foo.com/replace"))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		u, p, ok := r.Raw().BasicAuth()
		return r.URL() == "http://foo.com/replace" && len(r.Header("X-A")) == 1 && r.HasHeader("X-A", "2") &&
			ok && u == "u" && p == "p"
	})
	mustOK(t)(f.New().WithToken("abc", "Token").Get(ctx, "http://foo.com/token"))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.HasHeader("Authorization", "Token abc") })
}

func TestQueryParametersAndURLs(t *testing.T) {
	// Source: HttpClientTest::testWithQueryParameters,
	// testWithQueryParametersAllowsOverridingParameterOnRequest,
	// testGetWithQuery, testGetWithArrayQueryParam, testWithBaseUrl,
	// testRequestUriMethod (URI templates)
	ctx := t.Context()
	f := NewFactory().Fake()
	mustOK(t)(f.New().WithQueryParameters(Query{"foo": "bar", "baz": "baz"}).Get(ctx, "https://laravel.com", Query{"baz": "qux"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.URL() == "https://laravel.com?baz=qux&foo=bar" })

	mustOK(t)(f.New().Get(ctx, "http://foo.com/get?foo=bar&page=1"))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.URL() == "http://foo.com/get?foo=bar&page=1" && r.Get("foo") == "bar" && r.Get("page") == "1"
	})

	mustOK(t)(f.New().Get(ctx, "http://foo.com/get?a=1#frag", Query{"foo": []any{"bar", "baz"}}))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.URL() == "http://foo.com/get?a=1&foo%5B0%5D=bar&foo%5B1%5D=baz#frag"
	})

	mustOK(t)(f.New().BaseURL("http://foo.com/api/").Head(ctx, "/users/", Query{"q": "x y"}))
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.Method() == "HEAD" && r.URL() == "http://foo.com/api/users/?q=x%20y"
	})
	mustOK(t)(f.New().
		WithURLParameters(map[string]any{"endpoint": "https://laravel.com", "page": "docs", "version": "12.x", "topic": "validation"}).
		Get(ctx, "{+endpoint}/{page}/{version}/{topic}"))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.URL() == "https://laravel.com/docs/12.x/validation" })
	// Source: HttpClientTest::testUrlsWithBracesAreNotExpandedWithoutUrlParameters
	mustOK(t)(f.New().Get(ctx, "https://api.test/files/{draft}.txt"))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.URL() == "https://api.test/files/%7Bdraft%7D.txt" })
	mustOK(t)(f.New().Get(ctx, "http://foo.com/x", Query{"skip": nil}))
	f.AssertSent(t, func(r *Request, _ *Response) bool { return r.URL() == "http://foo.com/x" })
}

func TestURITemplates(t *testing.T) {
	vars := map[string]any{"var": "value", "hello": "Hello World!", "path": "/foo/bar", "list": []string{"red", "green"}, "n": 3, "empty": "", "anys": []any{1, "a b"}}
	for tpl, want := range map[string]string{
		"{var}":            "value",
		"{hello}":          "Hello%20World%21",
		"{+hello}":         "Hello%20World!",
		"{+path}/here":     "/foo/bar/here",
		"{#path}":          "#/foo/bar",
		"X{.var}":          "X.value",
		"{/var,n}":         "/value/3",
		"{;var,empty}":     ";var=value;empty",
		"{?var,n}":         "?var=value&n=3",
		"?a=1{&var,empty}": "?a=1&var=value&empty=",
		"{list}":           "red,green",
		"{list*}":          "red,green",
		"{var:3}":          "value",
		"{undef}":          "",
		"{anys}":           "1,a%20b",
		"no template":      "no template",
		"broken {var":      "broken {var",
	} {
		if got := expandTemplate(tpl, vars); got != want {
			t.Errorf("%s = %q, want %q", tpl, got, want)
		}
	}
	if got := expandTemplate("{+pct}", map[string]any{"pct": "a%20b"}); got != "a%20b" {
		t.Errorf("reserved keeps percent-encoding: %q", got)
	}
}

func TestSequences(t *testing.T) {
	// Source: HttpClientTest::testSequenceBuilder,
	// testSequenceBuilderCanKeepGoingWhenEmpty, testAssertSequencesAreEmpty,
	// testFakeSequence
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(file, []byte("This is a story.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFactory()
	f.Fake(FakeMap{"*": f.Sequence().
		Push("Ok", 201).
		Push(map[string]any{"fact": "Cats are great!"}).
		PushFile(file).
		PushStatus(403).
		PushFailedConnection()})
	r := mustOK(t)(f.New().Get(ctx, "https://example.com"))
	if r.Body() != "Ok" || r.Status() != 201 {
		t.Errorf("1: %q %d", r.Body(), r.Status())
	}
	r = mustOK(t)(f.New().Get(ctx, "https://example.com"))
	if r.JSON("fact") != "Cats are great!" || r.Header("Content-Type") != "application/json" {
		t.Error("2: json")
	}
	r = mustOK(t)(f.New().Get(ctx, "https://example.com"))
	if r.Body() != "This is a story.\n" {
		t.Errorf("3: %q", r.Body())
	}
	r = mustOK(t)(f.New().Get(ctx, "https://example.com"))
	if r.Body() != "" || r.Status() != 403 {
		t.Error("4: status")
	}
	var cerr *ConnectionError
	if _, err := f.New().Get(ctx, "https://example.com"); !errors.As(err, &cerr) || !strings.Contains(err.Error(), "example.com") {
		t.Errorf("5: %v", err)
	}
	f.AssertSequencesAreEmpty(t)
	if _, err := f.New().Get(ctx, "https://example.com"); !errors.Is(err, ErrSequenceEmpty) {
		t.Errorf("empty sequence: %v", err)
	}

	f2 := NewFactory()
	seq := f2.FakeSequence("example.com/*").PushStatus(200).DontFailWhenEmpty()
	for range 3 {
		if r := mustOK(t)(f2.New().Get(ctx, "https://example.com/x")); r.Status() != 200 {
			t.Error("keep going")
		}
	}
	if !seq.IsEmpty() {
		t.Error("IsEmpty")
	}
	f3 := NewFactory()
	f3.FakeSequence().Push("a").WhenEmpty(ResponseOf("fallback", 202))
	mustOK(t)(f3.New().Get(ctx, "https://x.test"))
	if r := mustOK(t)(f3.New().Get(ctx, "https://x.test")); r.Body() != "fallback" || r.Status() != 202 {
		t.Error("WhenEmpty")
	}
	f4 := NewFactory()
	f4.Sequence().Push("unused")
	spy := &spyTB{}
	f4.AssertSequencesAreEmpty(spy)
	if !spy.failed {
		t.Error("AssertSequencesAreEmpty should fail")
	}
	seq5 := Sequence(ResponseOf("a"), func(*Request) *FakeResponse { return ResponseOf("b") })
	f5 := NewFactory().Fake(seq5)
	if mustOK(t)(f5.New().Get(ctx, "https://x")).Body() != "a" || mustOK(t)(f5.New().Get(ctx, "https://x")).Body() != "b" {
		t.Error("sequence of mixed values")
	}
	seq6 := &ResponseSequence{}
	seq6.WhenEmpty(nil)
	if fr, err := seq6.next(nil); err != nil || fr.status != 200 {
		t.Error("nil WhenEmpty gives an empty 200")
	}
	defer func() {
		if recover() == nil {
			t.Error("PushFile of a missing file should panic")
		}
	}()
	Sequence().PushFile(filepath.Join(t.TempDir(), "missing"))
}

func TestFakeRuleKinds(t *testing.T) {
	// Source: HttpClientTest::testFakeConnectionException,
	// testFakeConnectionExceptionWithinFakeClosure,
	// testFakeConnectionExceptionWithinArray (status range check too)
	ctx := t.Context()
	f := NewFactory().Fake(
		FakeMap{
			"declined.test/*": StubFunc(func(*Request) (*FakeResponse, error) { return nil, nil }),
			"err.test/*":      errors.New("boom"),
			"fn.test/*":       func(r *Request) (*FakeResponse, error) { return ResponseOf(r.Method()), nil },
			"fnerr.test/*":    func(*Request) (*FakeResponse, error) { return nil, errors.New("fnerr") },
			"bytes.test/*":    []byte("bytes"),
			"hdr.test/*":      ResponseOf("x").WithHeader("X-A", "1", "2").WithHeaders(map[string]string{"X-B": "b"}),
			"failed.test/*":   FailedConnection("custom failure"),
		},
		map[string]any{"plain.test/*": "plain"},
		func(r *Request) *FakeResponse {
			if strings.Contains(r.URL(), "declined") {
				return ResponseOf("fallback")
			}
			return nil
		},
	)
	if r := mustOK(t)(f.New().Get(ctx, "https://declined.test/")); r.Body() != "fallback" {
		t.Errorf("declined stub should fall through, got %q", r.Body())
	}
	var cerr *ConnectionError
	if _, err := f.New().Get(ctx, "https://err.test/"); !errors.As(err, &cerr) || err.Error() != "boom" {
		t.Errorf("error rule: %v", err)
	}
	if _, err := f.New().Get(ctx, "https://failed.test/"); !errors.As(err, &cerr) || err.Error() != "custom failure" || cerr.Request == nil {
		t.Errorf("failed connection: %v", err)
	}
	if _, err := f.New().Get(ctx, "https://fnerr.test/"); err == nil {
		t.Error("func error")
	}
	if r := mustOK(t)(f.New().Delete(ctx, "https://fn.test/")); r.Body() != "DELETE" {
		t.Error("func rule")
	}
	if r := mustOK(t)(f.New().Get(ctx, "https://bytes.test/")); r.Body() != "bytes" {
		t.Error("bytes rule")
	}
	if r := mustOK(t)(f.New().Get(ctx, "https://plain.test/")); r.Body() != "plain" {
		t.Error("map[string]any rules")
	}
	r := mustOK(t)(f.New().Get(ctx, "https://hdr.test/"))
	if len(r.Headers().Values("X-A")) != 2 || r.Header("X-B") != "b" {
		t.Error("headers")
	}
	if ResponseOf(strings.NewReader("rd")).body == nil {
		t.Error("reader body")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("status 700 should panic")
			}
		}()
		_, _ = NewFactory().Fake(700).New().Get(ctx, "https://x")
	}()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("unencodable fake body should panic")
			}
		}()
		ResponseOf(func() {})
	}()
}

func TestStrayRequests(t *testing.T) {
	// Source: HttpClientTest stray request tests (preventStrayRequests,
	// allowStrayRequests)
	ctx := t.Context()
	srv := newServer(t)
	f := NewFactory().Fake(FakeMap{"faked.test/*": "ok"}).PreventStrayRequests()
	mustOK(t)(f.New().Get(ctx, "https://faked.test/a"))
	var stray *StrayRequestError
	_, err := f.New().Get(ctx, "https://other.test/a")
	if !errors.As(err, &stray) || err.Error() != "Attempted request to [https://other.test/a] without a matching fake." {
		t.Errorf("stray: %v", err)
	}
	f.AllowStrayRequests(srv.URL + "/*")
	if r := mustOK(t)(f.New().Get(ctx, srv.URL+"/hello")); r.Body() != "hello" {
		t.Errorf("allowed stray = %q", r.Body())
	}
	f.AllowStrayRequests()
	mustOK(t)(f.New().Get(ctx, srv.URL+"/hello"))

	only := NewFactory().PreventStrayRequests()
	if _, err := only.New().Get(ctx, "https://x.test"); !errors.As(err, &stray) {
		t.Errorf("prevent without fake: %v", err)
	}
	only.PreventStrayRequests(false)
}

func TestAssertions(t *testing.T) {
	// Source: HttpClientTest::testSpecificRequestIsNotBeingSent,
	// testNoRequestIsNotBeingSent, testRequestCount,
	// testCanAssertAgainstOrderOfHttpRequestsWithUrlStrings,
	// testAssertionsSentOutOfOrderThrowAssertionFailed,
	// testWrongNumberOfRequestsThrowAssertionFailed,
	// testCanAssertAgainstOrderOfHttpRequestsWithCallables,
	// testRecordedCallsAreEmptiedWhenFakeIsCalled
	ctx := t.Context()
	f := NewFactory().Fake()
	f.AssertNothingSent(t)
	mustOK(t)(f.New().Get(ctx, "http://foo.com/1"))
	mustOK(t)(f.New().Post(ctx, "http://foo.com/2", map[string]any{"name": "Taylor"}))
	f.AssertSentCount(t, 2)
	f.AssertNotSent(t, func(r *Request, _ *Response) bool { return r.URL() == "http://foo.com/3" })
	f.AssertSentInOrder(t, "http://foo.com/1", func(r *Request, _ *Response) bool { return r.Get("name") == "Taylor" })
	f.AssertSentInOrder(t, func(r *Request) bool { return r.Method() == "GET" }, "http://foo.com/2")
	if n := len(f.Recorded(func(r *Request, _ *Response) bool { return r.Method() == "POST" })); n != 1 {
		t.Errorf("Recorded = %d", n)
	}

	for name, fn := range map[string]func(s *spyTB){
		"sent":        func(s *spyTB) { f.AssertSent(s, func(*Request, *Response) bool { return false }) },
		"not sent":    func(s *spyTB) { f.AssertNotSent(s, func(*Request, *Response) bool { return true }) },
		"nothing":     func(s *spyTB) { f.AssertNothingSent(s) },
		"count":       func(s *spyTB) { f.AssertSentCount(s, 3) },
		"order count": func(s *spyTB) { f.AssertSentInOrder(s, "http://foo.com/1") },
		"order":       func(s *spyTB) { f.AssertSentInOrder(s, "http://foo.com/2", "http://foo.com/1") },
		"order kind":  func(s *spyTB) { f.AssertSentInOrder(s, 1, 2) },
	} {
		s := &spyTB{}
		fn(s)
		if !s.failed {
			t.Errorf("%s: assertion should fail", name)
		}
	}
	f.Fake()
	f.AssertNothingSent(t)
}

func TestRequestErrors(t *testing.T) {
	// Source: HttpClientTest::testRequestExceptionSummary,
	// testRequestExceptionTruncatedSummary,
	// testRequestExceptionWithoutTruncatedSummary,
	// testRequestExceptionWithCustomTruncatedSummary,
	// testRequestLevelTruncationLevelOnRequestException,
	// testNoTruncationOnRequestLevel, testRequestExceptionEmptyBody,
	// testExceptionAccessorOnSuccess, testExceptionAccessorOnFailure
	t.Cleanup(Truncate)
	ctx := t.Context()
	long := `{"error":{"code":403,"message":"The Request can not be completed because quota limit was exceeded. Please, check our support team to increase your limit"}}`
	f := NewFactory().Fake(FakeMap{"long.test/*": ResponseOf(long, 403), "empty.test/*": 500, "ok.test/*": "ok", "bin.test/*": ResponseOf([]byte{0, 1, 2}, 500)})

	r := mustOK(t)(f.New().Get(ctx, "https://long.test/"))
	err := r.Throw()
	var rerr *RequestError
	if !errors.As(err, &rerr) || rerr.Status() != 403 || rerr.Response != r {
		t.Fatalf("Throw = %v", err)
	}
	want := "HTTP request returned status code 403:\n" + long[:120] + " (truncated...)\n"
	if err.Error() != want {
		t.Errorf("truncated message = %q", err.Error())
	}
	TruncateAt(10)
	if got := r.ToError().Error(); got != "HTTP request returned status code 403:\n"+long[:10]+" (truncated...)\n" {
		t.Errorf("custom truncation = %q", got)
	}
	DontTruncate()
	if got := r.ToError().Error(); !strings.Contains(got, "HTTP/1.1 403 Forbidden\r\n") || !strings.HasSuffix(got, long+"\n") {
		t.Errorf("untruncated = %q", got)
	}
	Truncate()
	r = mustOK(t)(f.New().TruncateExceptionsAt(5).Get(ctx, "https://long.test/"))
	if got := r.ToError().Error(); got != "HTTP request returned status code 403:\n{\"err (truncated...)\n" {
		t.Errorf("request-level truncation = %q", got)
	}
	r = mustOK(t)(f.New().DontTruncateExceptions().Get(ctx, "https://long.test/"))
	if !strings.Contains(r.ToError().Error(), "increase your limit") {
		t.Error("request-level no truncation")
	}
	r = mustOK(t)(f.New().Get(ctx, "https://empty.test/"))
	if r.ToError().Error() != "HTTP request returned status code 500" {
		t.Errorf("empty body = %q", r.ToError().Error())
	}
	r = mustOK(t)(f.New().Get(ctx, "https://bin.test/"))
	if r.ToError().Error() != "HTTP request returned status code 500" {
		t.Errorf("binary body = %q", r.ToError().Error())
	}
	r = mustOK(t)(f.New().Get(ctx, "https://ok.test/"))
	if r.ToError() != nil || r.Throw() != nil {
		t.Error("success should not throw")
	}
	if got := bodySummary([]byte("ééé"), 3); got != "é (truncated...)" {
		t.Errorf("rune boundary = %q", got)
	}
}

func TestResponseThrowHelpers(t *testing.T) {
	// Source: HttpClientTest::testRequestExceptionIsThrownIfTheRequestFails,
	// testRequestExceptionIsThrownWithCallbackIfTheRequestFails,
	// testOnErrorCallsClosureOnClientError, testOnErrorDoesntCallClosureOnSuccess
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{"c.test/*": 404, "s.test/*": 503, "ok.test/*": 200})
	client := mustOK(t)(f.New().Get(ctx, "https://c.test/"))
	server := mustOK(t)(f.New().Get(ctx, "https://s.test/"))
	ok := mustOK(t)(f.New().Get(ctx, "https://ok.test/"))
	called := false
	if err := client.Throw(func(r *Response, e *RequestError) { called = r == client && e != nil }); err == nil || !called {
		t.Error("Throw callback")
	}
	checks := []struct {
		name string
		err  error
		want bool
	}{
		{"ThrowIf true", client.ThrowIf(true), true},
		{"ThrowIf false", client.ThrowIf(false), false},
		{"ThrowIfStatus hit", client.ThrowIfStatus(500, 404), true},
		{"ThrowIfStatus miss", client.ThrowIfStatus(500), false},
		{"ThrowUnlessStatus hit", client.ThrowUnlessStatus(404), false},
		{"ThrowUnlessStatus miss", ok.ThrowUnlessStatus(201), true},
		{"ThrowIfClientError", client.ThrowIfClientError(), true},
		{"ThrowIfServerError client", client.ThrowIfServerError(), false},
		{"ThrowIfServerError server", server.ThrowIfServerError(), true},
		{"ok Throw", ok.Throw(), false},
	}
	for _, c := range checks {
		if (c.err != nil) != c.want {
			t.Errorf("%s: err = %v", c.name, c.err)
		}
	}
	calls := 0
	client.OnError(func(*Response) { calls++ })
	ok.OnError(func(*Response) { calls++ })
	if calls != 1 {
		t.Errorf("OnError calls = %d", calls)
	}
}

func TestPendingRequestThrow(t *testing.T) {
	// Source: HttpClientTest::testRequestExceptionIsThrownIfThePendingRequestIsSetToThrowOnFailure
	// and the throwIf/throwUnless variants
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{"fail.test/*": 403, "ok.test/*": 200})
	var rerr *RequestError
	if _, err := f.New().Throw().Get(ctx, "https://ok.test/"); err != nil {
		t.Error("successful response should not throw")
	}
	called := false
	r, err := f.New().Throw(func(*Response, *RequestError) { called = true }).Get(ctx, "https://fail.test/")
	if !errors.As(err, &rerr) || r == nil || !called {
		t.Errorf("Throw: %v", err)
	}
	for name, p := range map[string]*PendingRequest{
		"ThrowIf true":          f.New().ThrowIf(true),
		"ThrowIfFunc true":      f.New().ThrowIfFunc(func(r *Response) bool { return r.Status() == 403 }),
		"ThrowUnless false":     f.New().ThrowUnless(false),
		"ThrowUnlessFunc false": f.New().ThrowUnlessFunc(func(*Response) bool { return false }),
	} {
		if _, err := p.Get(ctx, "https://fail.test/"); err == nil {
			t.Errorf("%s should throw", name)
		}
	}
	for name, p := range map[string]*PendingRequest{
		"ThrowIf false":        f.New().ThrowIf(false),
		"ThrowIfFunc false":    f.New().ThrowIfFunc(func(*Response) bool { return false }),
		"ThrowUnless true":     f.New().ThrowUnless(true),
		"ThrowUnlessFunc true": f.New().ThrowUnlessFunc(func(*Response) bool { return true }),
	} {
		if _, err := p.Get(ctx, "https://fail.test/"); err != nil {
			t.Errorf("%s should not throw: %v", name, err)
		}
	}
}

func TestRetries(t *testing.T) {
	// Source: HttpClientTest::testRequestExceptionIsThrownWhenRetriesExhausted
	// (+WithBackoffArray), testRequestExceptionIsThrownWithoutRetriesIfRetryNotNecessary,
	// testRequestExceptionIsNotThrownWhenDisabledAndRetriesExhausted,
	// testRequestCanBeModifiedInRetryCallback,
	// testRequestsWillBeWaitingSleepMillisecondsReceivedBeforeRetry,
	// testRequestsWillBeWaitingSleepMillisecondsReceivedInBackoffArray,
	// testTheRequestSendingAndResponseReceivedEventsAreFiredForEveryRetry
	ctx := t.Context()
	sleep := support.FakeSleep(t)

	f := NewFactory().Fake(FakeMap{"*": ResponseOf([]any{"error"}, 403)})
	_, err := f.New().Retry(2, time.Second).Get(ctx, "http://foo.com/get")
	var rerr *RequestError
	if !errors.As(err, &rerr) {
		t.Fatalf("exhausted retries: %v", err)
	}
	f.AssertSentCount(t, 2)
	if s := sleep.Slept(); len(s) != 1 || s[0] != time.Second {
		t.Errorf("slept %v", s)
	}

	f = NewFactory().Fake(FakeMap{"*": 403})
	_, err = f.New().Retry(1, 0, RetryBackoff(time.Millisecond, 2*time.Millisecond, 3*time.Millisecond)).Get(ctx, "http://foo.com/get")
	if !errors.As(err, &rerr) {
		t.Fatal("backoff exhausted")
	}
	f.AssertSentCount(t, 4)
	if s := sleep.Slept(); len(s) != 4 || s[3] != 3*time.Millisecond {
		t.Errorf("backoff sleeps %v", s)
	}

	f = NewFactory().Fake(FakeMap{"*": 403})
	_, err = f.New().Retry(2, time.Second, RetryWhen(func(error, *PendingRequest) bool { return false })).Get(ctx, "http://foo.com/get")
	if !errors.As(err, &rerr) {
		t.Error("not retried but thrown")
	}
	f.AssertSentCount(t, 1)

	f = NewFactory().Fake(FakeMap{"*": 403})
	r, err := f.New().Retry(3, 0, RetryThrow(false)).Get(ctx, "http://foo.com/get")
	if err != nil || r.Status() != 403 {
		t.Errorf("RetryThrow(false): %v", err)
	}
	f.AssertSentCount(t, 3)

	// The retry callback may change the request, here its token.
	f = NewFactory().Fake(func(r *Request) *FakeResponse {
		if r.HasHeader("Authorization", "Bearer TOKEN") {
			return ResponseOf("ok")
		}
		return ResponseOf(nil, 401)
	})
	r, err = f.New().WithToken("expired").Retry(2, time.Millisecond, RetryWhen(func(err error, p *PendingRequest) bool {
		var re *RequestError
		if !errors.As(err, &re) || re.Status() != 401 {
			return false
		}
		p.WithToken("TOKEN")
		return true
	})).Get(ctx, "http://foo.com/get")
	if err != nil || r.Body() != "ok" {
		t.Errorf("modified retry: %v", err)
	}

	var delays []int
	f = NewFactory().Fake(FakeMap{"*": 500})
	_, _ = f.New().Retry(3, 0, RetryDelay(func(attempt int, _ error) time.Duration {
		delays = append(delays, attempt)
		return time.Duration(attempt) * time.Millisecond
	})).Get(ctx, "http://foo.com/get")
	if len(delays) != 2 || delays[1] != 2 {
		t.Errorf("delay fn attempts %v", delays)
	}

	// Connection errors are retried, then returned.
	d := events.New()
	f = NewFactory(WithEvents(d)).Fake(FakeMap{"*": Sequence().PushFailedConnection().Push("ok")})
	var sending, received int
	events.Listen(d, func(context.Context, RequestSending) error { sending++; return nil })
	events.Listen(d, func(context.Context, ResponseReceived) error { received++; return nil })
	r, err = f.New().Retry(2, 0).Get(ctx, "http://foo.com/get")
	if err != nil || r.Body() != "ok" {
		t.Errorf("retried connection error: %v", err)
	}
	if sending != 2 || received != 1 {
		t.Errorf("events: sending %d received %d", sending, received)
	}
	d = events.New()
	f = NewFactory(WithEvents(d)).Fake(FakeMap{"*": FailedConnection()})
	failed := 0
	events.Listen(d, func(context.Context, ConnectionFailed) error { failed++; return nil })
	var cerr *ConnectionError
	if _, err := f.New().Retry(3, 0).Get(ctx, "http://foo.com/get"); !errors.As(err, &cerr) || failed != 3 {
		t.Errorf("connection retries: %v, failed events %d", err, failed)
	}
	// A canceled context stops retrying.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := NewFactory().Fake(FakeMap{"*": 500}).New().Retry(3, time.Second).Get(cctx, "http://foo.com/get"); err == nil {
		t.Error("canceled context should stop retries")
	}
}

func TestMiddlewareWhenFaked(t *testing.T) {
	// Source: HttpClientTest::testMiddlewareRunsWhenFaked,
	// testMiddlewareRunsAndCanChangeRequestOnAssertSent
	ctx := t.Context()
	f := NewFactory().Fake(func(*Request) *FakeResponse { return ResponseOf("fake") })
	f.GlobalOptions(func(p *PendingRequest) { p.WithHeader("X-Global", "1") })
	f.GlobalRequestMiddleware(func(r *stdhttp.Request) *stdhttp.Request {
		r.Header.Set("X-Global-Mw", "yes")
		return r
	})
	f.GlobalResponseMiddleware(func(r *stdhttp.Response) *stdhttp.Response {
		r.Header.Set("X-Global-Resp", "yes")
		return nil // nil keeps the response
	})
	var order []string
	r := mustOK(t)(f.New().
		WithMiddleware(func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
			return RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
				order = append(order, "mw")
				return next.RoundTrip(r)
			})
		}).
		WithRequestMiddleware(func(r *stdhttp.Request) *stdhttp.Request {
			r.Header.Set("X-Changed", "yes")
			return r
		}).
		WithResponseMiddleware(func(r *stdhttp.Response) *stdhttp.Response {
			r.Header.Set("X-Resp", "yes")
			return r
		}).
		BeforeSending(func(r *Request) {
			order = append(order, "before")
			r.Raw().Header.Set("X-Before", "yes")
		}).
		Get(ctx, "http://foo.com"))
	if r.Header("X-Resp") != "yes" || r.Header("X-Global-Resp") != "yes" || strings.Join(order, ",") != "mw,before" {
		t.Errorf("middleware order %v, headers %v", order, r.Headers())
	}
	f.AssertSent(t, func(r *Request, _ *Response) bool {
		return r.HasHeader("X-Changed", "yes") && r.HasHeader("X-Global", "1") &&
			r.HasHeader("X-Global-Mw", "yes") && r.HasHeader("X-Before", "yes")
	})
	// Request middleware returning nil keeps the request; failing middleware
	// is a connection error.
	f2 := NewFactory().Fake()
	_, err := f2.New().WithRequestMiddleware(func(*stdhttp.Request) *stdhttp.Request { return nil }).
		WithMiddleware(func(stdhttp.RoundTripper) stdhttp.RoundTripper {
			return RoundTripperFunc(func(*stdhttp.Request) (*stdhttp.Response, error) { return nil, errors.New("mw failed") })
		}).Get(ctx, "http://foo.com")
	var cerr *ConnectionError
	if !errors.As(err, &cerr) || cerr.Error() != "mw failed" || !errors.Is(err, cerr.Err) {
		t.Errorf("failing middleware: %v", err)
	}
	if _, err := f2.New().WithResponseMiddleware(func(r *stdhttp.Response) *stdhttp.Response { return r }).
		Stub(FakeMap{"*": FailedConnection("x")}).Get(ctx, "http://foo.com"); err == nil {
		t.Error("response middleware should pass errors")
	}
}

func TestFacade(t *testing.T) {
	ctx := t.Context()
	before := Default()
	t.Run("fake", func(t *testing.T) {
		f := Fake(t, FakeMap{"*": "faked"})
		if Default() != f {
			t.Fatal("Fake should install the factory")
		}
		for _, call := range []func() (*Response, error){
			func() (*Response, error) { return Get(ctx, "https://x.test") },
			func() (*Response, error) { return Head(ctx, "https://x.test") },
			func() (*Response, error) { return Post(ctx, "https://x.test", map[string]any{}) },
			func() (*Response, error) { return Put(ctx, "https://x.test") },
			func() (*Response, error) { return Patch(ctx, "https://x.test") },
			func() (*Response, error) { return Delete(ctx, "https://x.test") },
		} {
			mustOK(t)(call())
		}
		f.AssertSentCount(t, 6)
		res := RunPool(ctx, func(p *Pool) { _, _ = p.Request().Get(ctx, "https://x.test") })
		if res.Len() != 1 {
			t.Error("RunPool")
		}
	})
	if Default() != before {
		t.Error("Fake should restore the default factory")
	}
	f := NewFactory().Record()
	srv := newServer(t)
	mustOK(t)(f.New().Get(ctx, srv.URL+"/hello"))
	f.AssertSent(t, func(_ *Request, resp *Response) bool { return resp.Body() == "hello" })
}

func TestPoolVerbsReturnErrQueued(t *testing.T) {
	f := NewFactory()
	f.Fake(200)
	res := f.Pool(t.Context(), func(p *Pool) {
		resp, err := p.As("a").Get(t.Context(), "https://example.com")
		if resp != nil || !errors.Is(err, ErrQueued) {
			t.Errorf("pooled Get = %v, %v; want nil, ErrQueued", resp, err)
		}
	})
	if r := res.Response("a"); r == nil || r.Status() != 200 {
		t.Errorf("pool result = %v", r)
	}
}

// A stubbed error is returned as itself, wrapped in the ConnectionError:
// a stubbed context.DeadlineExceeded fails at once as a timeout.
func TestFakeErrorKeepsItsIdentity(t *testing.T) {
	f := NewFactory().Fake(FakeMap{"slow.test/*": context.DeadlineExceeded})
	_, err := f.New().Get(context.Background(), "http://slow.test/x")
	var ce *ConnectionError
	if !errors.As(err, &ce) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %#v", err)
	}
}
