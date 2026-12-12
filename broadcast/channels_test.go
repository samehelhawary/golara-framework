package broadcast

import (
	"context"
	stderrors "errors"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// user is a test user with an identifier.
type user struct{ ID int }

func (u *user) AuthIdentifier() any { return u.ID }

// broadcastUser has its own identifier for presence channels.
type broadcastUser struct{ user }

func (u *broadcastUser) AuthIdentifierForBroadcasting() any { return "b-" + string(rune('0'+u.ID)) }

// request returns a POST request ctx with form input and headers.
func request(t *testing.T, form url.Values, header map[string]string) (*http.Ctx, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(stdhttp.MethodPost, "/broadcasting/auth", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	c := httpKit.Acquire(w, r)
	t.Cleanup(func() { httpKit.Release(c) })
	return c, w
}

// usersBy returns a resolver answering per guard ("" the default) and
// recording the guards asked.
func usersBy(users map[string]any, asked *[]string) UserResolver {
	return func(_ *http.Ctx, guard string) (any, error) {
		if asked != nil {
			*asked = append(*asked, guard)
		}
		return users[guard], nil
	}
}

func isDenied(err error) bool {
	var he *errors.HTTPError
	return stderrors.As(err, &he) && he.Status == 403
}

// Source: BroadcasterTest::testChannelNameMatchPattern
func TestMatchesPattern(t *testing.T) {
	cases := []struct {
		channel, pattern string
		want             bool
	}{
		{"something", "something", true},
		{"something.23", "something.{id}", true},
		{"something.23.test", "something.{id}.test", true},
		{"something.23.test.42", "something.{id}.test.{id2}", true},
		{"something-23:test-42", "something-{id}:test-{id2}", true},
		{"something..test.42", "something.{id}.test.{id2}", false},
		{"23:string:test", "{id}:string:{text}", true},
		{"something.23", "something", false},
		{"something.23.test.42", "something.test.{id}", false},
		{"something-23-test-42", "something-{id}-test", false},
		{"23:test", "{id}:test:abcd", false},
		{"customer.order.1", "order.{id}", false},
		{"customerorder.1", "order.{id}", false},
		// UsePusherChannelsNamesTest::testChannelNamePatternMatching
		{"TestChannel", "Test.{id}", false},
	}
	for _, tc := range cases {
		if got := matchesPattern(tc.channel, tc.pattern); got != tc.want {
			t.Errorf("MatchesPattern(%q, %q) = %v", tc.channel, tc.pattern, got)
		}
	}
}

// Source: UsePusherChannelsNamesTest::testChannelNameNormalization,
// testIsGuardedChannel, testChannelNameNormalizationSpecialCase
func TestPusherConventions(t *testing.T) {
	prefixes := []struct {
		prefix  string
		guarded bool
	}{{"private-", true}, {"private-encrypted-", true}, {"presence-", true}, {"", false}}
	channels := []string{"test", "test-channel", "test-private-channel", "test-presence-channel", "abcd.efgh",
		"abcd.efgh.ijkl", "test.{param}", "test-{param}", "{a}.{b}", "{a}-{b}", "{a}-{b}.{c}"}
	type tc struct {
		name, normalized string
		guarded          bool
	}
	var cases []tc
	for _, p := range prefixes {
		for _, ch := range channels {
			cases = append(cases, tc{p.prefix + ch, ch, p.guarded})
		}
	}
	cases = append(cases,
		tc{"private-private-test", "private-test", true},
		tc{"private-presence-test", "presence-test", true},
		tc{"presence-private-test", "private-test", true},
		tc{"presence-presence-test", "presence-test", true},
		tc{"public-test", "public-test", false},
	)
	for _, c := range cases {
		if got := NormalizeChannelName(c.name); got != c.normalized {
			t.Errorf("NormalizeChannelName(%q) = %q, want %q", c.name, got, c.normalized)
		}
		if got := IsGuardedChannel(c.name); got != c.guarded {
			t.Errorf("IsGuardedChannel(%q) = %v", c.name, got)
		}
	}
	if got := NormalizeChannelName("private-encrypted-private-123"); got != "private-123" {
		t.Errorf("special case = %q", got)
	}
}

// Source: BroadcasterTest::testCanRegisterChannelsWithoutOptions,
// testCanRetrieveChannelsOptions,
// testCanRetrieveChannelsOptionsUsingAChannelNameContainingArgs,
// testCanRetrieveChannelsOptionsWhenMultipleChannelsAreRegistered,
// testDontRetrieveChannelsOptionsWhenChannelDoesntExists,
// testCanRegisterChannelsAsClasses
func TestChannelOptions(t *testing.T) {
	r := NewChannels()
	noop := func(context.Context, any, Params) (any, error) { return nil, nil }
	r.Channel("something", noop)
	r.Handle("somethingelse", ChannelFunc(noop))
	r.Channel("somechannel.{id}.test.{text}", noop, Guards("a", "b"))
	r.Channel("someotherchannel", noop, Guards("x"))
	if o := r.Options("something"); o.Guards != nil {
		t.Errorf("options = %+v", o)
	}
	if o := r.Options("somethingelse"); o.Guards != nil {
		t.Errorf("class options = %+v", o)
	}
	if o := r.Options("somechannel.23.test.mytext"); !reflect.DeepEqual(o.Guards, []string{"a", "b"}) {
		t.Errorf("args options = %+v", o)
	}
	if o := r.Options("someotherchannel"); !reflect.DeepEqual(o.Guards, []string{"x"}) {
		t.Errorf("multiple options = %+v", o)
	}
	if o := r.Options("unknown"); o.Guards != nil {
		t.Errorf("unknown options = %+v", o)
	}
	if got := r.Patterns(); !reflect.DeepEqual(got, []string{"something", "somethingelse", "somechannel.{id}.test.{text}", "someotherchannel"}) {
		t.Errorf("patterns = %v", got)
	}
	r.Channel("something", noop, Guards("again"))
	if o := r.Options("something"); !reflect.DeepEqual(o.Guards, []string{"again"}) || len(r.Patterns()) != 4 {
		t.Errorf("re-registered = %+v %v", o, r.Patterns())
	}
}

// Source: BroadcasterTest::testRetrieveUserWithoutGuard,
// testRetrieveUserWithOneGuardUsingAStringForSpecifyingGuard,
// testRetrieveUserWithMultipleGuardsAndRespectGuardsOrder,
// testRetrieveUserDontUseDefaultGuardWhenOneGuardSpecified,
// testRetrieveUserDontUseDefaultGuardWhenMultipleGuardsSpecified
func TestRetrieveUser(t *testing.T) {
	c, _ := request(t, nil, nil)
	noop := func(context.Context, any, Params) (any, error) { return nil, nil }
	u := &user{ID: 1}

	r := NewChannels()
	r.Channel("somechannel", noop)
	r.ResolveUsersUsing(usersBy(map[string]any{"": u}, nil))
	if got, _ := r.User(c, "somechannel"); got != u {
		t.Errorf("default guard user = %v", got)
	}

	r = NewChannels()
	r.Channel("somechannel", noop, Guards("myguard"))
	r.ResolveUsersUsing(usersBy(map[string]any{"myguard": u}, nil))
	if got, _ := r.User(c, "somechannel"); got != u {
		t.Errorf("one guard user = %v", got)
	}

	var asked []string
	r = NewChannels()
	r.Channel("somechannel", noop, Guards("myguard1", "myguard2"))
	r.Channel("someotherchannel", noop, Guards("myguard2", "myguard1"))
	r.ResolveUsersUsing(usersBy(map[string]any{"myguard2": u}, &asked))
	if got, _ := r.User(c, "somechannel"); got != u {
		t.Errorf("multiple guards user = %v", got)
	}
	if got, _ := r.User(c, "someotherchannel"); got != u {
		t.Errorf("reversed guards user = %v", got)
	}
	if !reflect.DeepEqual(asked, []string{"myguard1", "myguard2", "myguard2"}) {
		t.Errorf("guards asked = %v", asked)
	}

	asked = nil
	r = NewChannels()
	r.Channel("somechannel", noop, Guards("myguard"))
	r.ResolveUsersUsing(usersBy(map[string]any{}, &asked))
	if got, _ := r.User(c, "somechannel"); got != nil || !reflect.DeepEqual(asked, []string{"myguard"}) {
		t.Errorf("one guard: %v asked %v", got, asked)
	}

	asked = nil
	r = NewChannels()
	r.Channel("somechannel", noop, Guards("myguard1", "myguard2"))
	r.ResolveUsersUsing(usersBy(map[string]any{}, &asked))
	if got, _ := r.User(c, "somechannel"); got != nil || !reflect.DeepEqual(asked, []string{"myguard1", "myguard2"}) {
		t.Errorf("two guards: %v asked %v", got, asked)
	}

	r = NewChannels()
	r.ResolveUsersUsing(func(*http.Ctx, string) (any, error) { return nil, stderrors.New("guard failed") })
	r.Channel("g", noop, Guards("a"))
	if _, err := r.User(c, "g"); err == nil {
		t.Error("guard error lost")
	}
	r.ResolveUsersUsing(nil)
	if got, err := r.User(c, "g"); got != nil || err != nil {
		t.Error("nil resolver")
	}
}

// binder is a test Binder: "model" binds to "model.<value>.instance",
// "missing" is not found, "broken" fails.
type binder struct{}

func (binder) ResolveBinding(_ *http.Ctx, param, value string) (any, bool, error) {
	switch param {
	case "model", "model2":
		return "model." + value + ".instance", true, nil
	case "missing":
		return nil, true, ErrNotFound
	case "gone":
		return nil, true, errors.HTTP(404)
	case "broken":
		return nil, true, stderrors.New("database down")
	}
	return nil, false, nil
}

// Source: BroadcasterTest::testExtractingParametersWhileCheckingForUserAccess,
// testModelRouteBinding, testCanUseChannelClasses, testNotFoundThrowsHttpException
func TestParams(t *testing.T) {
	c, _ := request(t, nil, nil)
	r := NewChannels()
	r.SetBinder(binder{})
	r.ResolveUsersUsing(usersBy(map[string]any{"": &user{ID: 1}}, nil))
	var got Params
	capture := func(_ context.Context, _ any, p Params) (any, error) { got = p; return true, nil }
	r.Channel("asd.{model}.{nonModel}", capture)
	if _, err := r.Verify(c, "asd.1.something", func(any) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if v := got.Values(); !reflect.DeepEqual(v, []any{"model.1.instance", "something"}) {
		t.Errorf("values = %v", v)
	}
	if got.Len() != 2 || !reflect.DeepEqual(got.Names(), []string{"model", "nonModel"}) || got.String("model") != "1" {
		t.Errorf("params = %+v", got)
	}
	if m, ok := Param[string](got, "model"); !ok || m != "model.1.instance" {
		t.Errorf("Param = %q %v", m, ok)
	}
	if got.Value("nope") != nil || got.String("nope") != "" {
		t.Error("unknown param")
	}

	r.Channel("asd.{model}.{model2}.{nonModel}", capture)
	if _, err := r.Verify(c, "asd.1.uid.something", func(any) (any, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if v := got.Values(); !reflect.DeepEqual(v, []any{"model.1.instance", "model.uid.instance", "something"}) {
		t.Errorf("two models = %v", v)
	}

	r.Channel("asd", capture)
	if _, err := r.Verify(c, "asd", func(any) (any, error) { return nil, nil }); err != nil || got.Len() != 0 {
		t.Errorf("no params = %+v %v", got, err)
	}

	for _, ch := range []string{"miss.1", "gone.1"} {
		r.Channel("miss.{missing}", capture)
		r.Channel("gone.{gone}", capture)
		if _, err := r.Verify(c, ch, func(any) (any, error) { return nil, nil }); !isDenied(err) {
			t.Errorf("%s: not found = %v, want 403", ch, err)
		}
	}
	r.Channel("broken.{broken}", capture)
	if _, err := r.Verify(c, "broken.1", func(any) (any, error) { return nil, nil }); err == nil || isDenied(err) {
		t.Errorf("binder error = %v", err)
	}
}

// Source: BroadcasterTest::testUserAuthenticationWithValidUser,
// testUserAuthenticationWithInvalidUser, testUserAuthenticationWithoutResolve
func TestAuthenticatedUser(t *testing.T) {
	c, _ := request(t, url.Values{"socket_id": {"1234.1234"}}, nil)
	r := NewChannels()
	if u, err := r.AuthenticatedUser(c); u != nil || err != nil {
		t.Errorf("without resolver = %v %v", u, err)
	}
	r.ResolveAuthenticatedUserUsing(func(c *http.Ctx) (map[string]any, error) {
		return map[string]any{"id": "12345", "socket": SocketID(c)}, nil
	})
	u, err := r.AuthenticatedUser(c)
	if err != nil || !reflect.DeepEqual(u, map[string]any{"id": "12345", "socket": "1234.1234"}) {
		t.Errorf("user = %v %v", u, err)
	}
	r.ResolveAuthenticatedUserUsing(func(*http.Ctx) (map[string]any, error) { return nil, nil })
	if u, _ := r.AuthenticatedUser(c); u != nil {
		t.Errorf("invalid user = %v", u)
	}
}

// Verify follows the source's result rules: false denies, empty values
// fall through to the next pattern, other values grant.
func TestVerifyResults(t *testing.T) {
	c, _ := request(t, nil, nil)
	cases := []struct {
		result any
		denied bool
	}{
		{true, false}, {false, true}, {nil, true}, {"", true}, {"0", true}, {0, true}, {int64(0), true},
		{0.0, true}, {map[string]any{}, true}, {[]any{}, true}, {[]string{}, true}, {[]int{}, true},
		{"x", false}, {1, false}, {int64(2), false}, {1.5, false}, {map[string]any{"a": 1}, false},
		{[]any{1}, false}, {[]string{"a"}, false}, {[]int{1}, false}, {struct{}{}, false},
	}
	for _, tc := range cases {
		r := NewChannels()
		r.ResolveUsersUsing(nil)
		r.Channel("chan", func(context.Context, any, Params) (any, error) { return tc.result, nil })
		res, err := r.Verify(c, "chan", func(result any) (any, error) { return result, nil })
		if tc.denied != isDenied(err) {
			t.Errorf("result %#v: err = %v", tc.result, err)
		}
		if !tc.denied && !reflect.DeepEqual(res, tc.result) {
			t.Errorf("result %#v: response %v", tc.result, res)
		}
	}

	// An undecided pattern falls through to the next one.
	r := NewChannels()
	r.Channel("chan.{id}", func(context.Context, any, Params) (any, error) { return nil, nil })
	r.Channel("chan.{other}", func(context.Context, any, Params) (any, error) { return "second", nil })
	if res, err := r.Verify(c, "chan.1", func(result any) (any, error) { return result, nil }); err != nil || res != "second" {
		t.Errorf("fall through = %v %v", res, err)
	}
	// A callback error is returned.
	r.Channel("err", func(context.Context, any, Params) (any, error) { return nil, stderrors.New("boom") })
	if _, err := r.Verify(c, "err", func(any) (any, error) { return nil, nil }); err == nil || isDenied(err) {
		t.Errorf("callback error = %v", err)
	}
	r.Channel("guarded", func(context.Context, any, Params) (any, error) { return true, nil }, Guards("g"))
	r.ResolveUsersUsing(func(*http.Ctx, string) (any, error) { return nil, stderrors.New("guard down") })
	if _, err := r.Verify(c, "guarded", func(any) (any, error) { return nil, nil }); err == nil || isDenied(err) {
		t.Errorf("user error = %v", err)
	}
}

func TestForAndIdentifier(t *testing.T) {
	c, _ := request(t, nil, nil)
	var seen *user
	fn := For(func(_ context.Context, u *user, _ Params) (any, error) { seen = u; return true, nil })
	if _, err := fn.Join(c, &user{ID: 7}, Params{}); err != nil || seen == nil || seen.ID != 7 {
		t.Errorf("For user = %v", seen)
	}
	if _, _ = fn(c, "not a user", Params{}); seen != nil {
		t.Errorf("wrong type = %v", seen)
	}
	if IdentifierOf(&user{ID: 3}) != 3 || IdentifierOf(&broadcastUser{user{ID: 4}}) != "b-4" || IdentifierOf("x") != nil {
		t.Error("IdentifierOf")
	}
	// AuthUser without an auth manager is a guest.
	if u, err := authUser(c, "web"); u != nil || err != nil {
		t.Errorf("AuthUser = %v %v", u, err)
	}
}

func TestChannels(t *testing.T) {
	type model struct{ HasBroadcastChannel }
	m := modelChannel{"App.Models.User.1"}
	got := []Channel{Public("a"), Private("a"), Presence("a"), EncryptedPrivate("a"), PublicOf(m), PrivateOf(m), EncryptedPrivateOf(m)}
	want := []string{"a", "private-a", "presence-a", "private-encrypted-a", "App.Models.User.1", "private-App.Models.User.1", "private-encrypted-App.Models.User.1"}
	if names := channelNames(got); !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v", names)
	}
	if Private("x").String() != "private-x" {
		t.Error("String")
	}
	_ = model{}
}

type modelChannel struct{ name string }

func (m modelChannel) BroadcastChannel() string      { return m.name }
func (m modelChannel) BroadcastChannelRoute() string { return "App.Models.User.{user}" }
