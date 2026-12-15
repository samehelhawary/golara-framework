package social

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"golang.org/x/oauth2"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// The session keys of a sign-in in progress.
const (
	sessionProvider = "social.provider"
	sessionState    = "social.state"
	sessionVerifier = "social.verifier"
)

// errNoManager is returned when no Provider installed a manager.
var errNoManager = errors.New("social: no manager; add social.Provider{} to the application's providers")

// RedirectOption changes the authorization request.
type RedirectOption func(*redirectOptions)

type redirectOptions struct {
	scopes []string
	params map[string]string
}

// Scopes asks for more scopes than the driver's and the configured ones.
func Scopes(scopes ...string) RedirectOption {
	return func(o *redirectOptions) { o.scopes = append(o.scopes, scopes...) }
}

// With adds query parameters to the authorization URL, such as
// "prompt": "select_account" or Google's "hd" (hosted domain).
func With(params map[string]string) RedirectOption {
	return func(o *redirectOptions) {
		if o.params == nil {
			o.params = map[string]string{}
		}
		for k, v := range params {
			o.params[k] = v
		}
	}
}

// Redirect sends the user to the service to sign in. It keeps a random
// state and a PKCE verifier in the session, which Callback checks when the
// service sends the user back. The route needs the session (the "web"
// middleware group). A service that is not enabled is
// ErrUnknownProvider.
func Redirect(c *http.Ctx, provider string, opts ...RedirectOption) error {
	m := Default()
	if m == nil {
		return errNoManager
	}
	return m.Redirect(c, provider, opts...)
}

// Callback completes the sign-in on the callback route: it checks the state,
// exchanges the code for a token and reads the account. A user who
// declined is an *AuthError matching ErrDenied; a request that does not
// continue this session's Redirect is ErrInvalidState.
func Callback(c *http.Ctx, provider string) (*User, error) {
	m := Default()
	if m == nil {
		return nil, errNoManager
	}
	return m.Callback(c, provider)
}

// Enabled returns the services of the default manager that are
// enabled, for the sign-in buttons; nil without a manager.
func Enabled() []Service {
	if m := Default(); m != nil {
		return m.Enabled()
	}
	return nil
}

// Redirect is the package function Redirect, for m.
func (m *Manager) Redirect(c *http.Ctx, provider string, opts ...RedirectOption) error {
	sess := c.Session()
	if sess == nil {
		return errors.New("social: Redirect needs the session: put the route in the web middleware group")
	}
	var o redirectOptions
	for _, fn := range opts {
		fn(&o)
	}
	state, verifier := random(), oauth2.GenerateVerifier()
	callback := m.callbackURL(c, provider)
	var target string
	if _, ok := m.fake(provider); ok {
		if _, _, err := m.driver(provider); err != nil {
			return err
		}
		target = withQuery(callback, url.Values{"code": {"fake"}, "state": {state}})
	} else {
		cfg, err := m.oauth(c, provider, callback, o.scopes)
		if err != nil {
			return err
		}
		authOpts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(verifier)}
		for k, v := range o.params {
			authOpts = append(authOpts, oauth2.SetAuthURLParam(k, v))
		}
		target = cfg.AuthCodeURL(state, authOpts...)
	}
	sess.Put(sessionProvider, provider)
	sess.Put(sessionState, state)
	sess.Put(sessionVerifier, verifier)
	return c.Redirect(302, target)
}

// Callback is the package function Callback, for m.
func (m *Manager) Callback(c *http.Ctx, provider string) (*User, error) {
	sess := c.Session()
	if sess == nil {
		return nil, errors.New("social: Callback needs the session: put the route in the web middleware group")
	}
	// The state is used once, whatever happens.
	wantProvider, _ := sess.Pull(sessionProvider)
	wantState, _ := sess.Pull(sessionState)
	verifier, _ := sess.Pull(sessionVerifier)
	q := c.R.URL.Query()
	if code := q.Get("error"); code != "" {
		return nil, &AuthError{Provider: provider, Code: code, Description: q.Get("error_description")}
	}
	ws, _ := wantState.(string)
	wp, _ := wantProvider.(string)
	got := q.Get("state")
	if ws == "" || wp != provider || subtle.ConstantTimeCompare([]byte(ws), []byte(got)) != 1 {
		return nil, ErrInvalidState
	}
	code := q.Get("code")
	if code == "" {
		return nil, ErrInvalidState
	}
	if u, ok := m.fake(provider); ok {
		cp := *u
		cp.Provider = provider
		if cp.Token == nil {
			cp.Token = &oauth2.Token{AccessToken: "fake-token", TokenType: "Bearer"}
		}
		return &cp, nil
	}
	cfg, err := m.oauth(c, provider, m.callbackURL(c, provider), nil)
	if err != nil {
		return nil, err
	}
	d, _, err := m.driver(provider)
	if err != nil {
		return nil, err
	}
	ctx := context.WithValue(context.Context(c), oauth2.HTTPClient, m.client)
	v, _ := verifier.(string)
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(v))
	if err != nil {
		return nil, err
	}
	u, err := d.User(ctx, m.client, tok)
	if err != nil {
		return nil, err
	}
	u.Provider, u.Token = provider, tok
	return u, nil
}

// oauth is the OAuth 2.0 configuration of an enabled service.
func (m *Manager) oauth(ctx context.Context, provider, callback string, extra []string) (*oauth2.Config, error) {
	d, s, err := m.driver(provider)
	if err != nil {
		return nil, err
	}
	endpoint, scopes, err := d.Endpoint(ctx, m.client)
	if err != nil {
		return nil, err
	}
	all := append(append(append([]string(nil), scopes...), s.Scopes...), extra...)
	return &oauth2.Config{
		ClientID: s.ClientID, ClientSecret: s.ClientSecret,
		Endpoint: endpoint, RedirectURL: callback, Scopes: dedupe(all),
	}, nil
}

// callbackURL is the service's redirect URL: the configured one, made
// absolute, or /auth/{provider}/callback on the application.
func (m *Manager) callbackURL(c *http.Ctx, provider string) string {
	s, _ := m.Service(provider)
	u := s.RedirectURL
	switch {
	case u == "":
		return routing.URLFor(c).To("/auth/" + url.PathEscape(provider) + "/callback")
	case strings.HasPrefix(u, "/"):
		return routing.URLFor(c).To(u)
	}
	return u
}

func withQuery(u string, q url.Values) string {
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	return u + sep + q.Encode()
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// random returns a URL-safe random string of 256 bits.
func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
