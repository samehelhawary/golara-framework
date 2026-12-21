package social_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"golang.org/x/oauth2"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/contrib/social"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

const testKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// idp is a fake OAuth 2.0 / OpenID Connect server. It checks the PKCE
// verifier against the challenge of the authorization request.
type idp struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string
	claims    map[string]any
	exchanged url.Values
}

func newIDP(t *testing.T, claims map[string]any) *idp {
	p := &idp{claims: claims}
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize",
			"token_endpoint": p.URL + "/token", "userinfo_endpoint": p.URL + "/userinfo",
		})
	})
	mux.HandleFunc("/token", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.exchanged = r.PostForm
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != p.challenge || r.PostForm.Get("code") != "the-code" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"at-1","token_type":"Bearer","refresh_token":"rt-1","expires_in":3600}`)
	})
	mux.HandleFunc("/userinfo", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if r.Header.Get("Authorization") != "Bearer at-1" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(p.claims)
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// newApp boots an application whose /auth routes use the package.
func newApp(t *testing.T, env map[string]string) *gtest.App {
	t.Helper()
	t.Cleanup(func() { social.SetDefault(nil) })
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }).
			WithRouting(func(r *routing.Router) {
				r.Group(func(r *routing.Router) {
					r.Get("/auth/{provider}/redirect", func(c *http.Ctx) error {
						return social.Redirect(c, c.Param("provider"), social.Scopes("groups"), social.With(map[string]string{"prompt": "login"}))
					})
					r.Get("/auth/{provider}/callback", func(c *http.Ctx) error {
						u, err := social.Callback(c, c.Param("provider"))
						switch {
						case errors.Is(err, social.ErrDenied):
							return c.String(200, "denied")
						case errors.Is(err, social.ErrInvalidState):
							return c.String(419, "invalid state")
						case errors.Is(err, social.ErrUnknownProvider):
							return c.String(404, "unknown")
						case err != nil:
							return err
						}
						return c.JSON(200, map[string]any{
							"provider": u.Provider, "id": u.ID, "name": u.Name, "email": u.Email,
							"verified": u.EmailVerified, "nickname": u.Nickname, "token": u.Token.AccessToken,
						})
					})
				}, routing.Middleware("web"))
			}).
			WithProviders(social.Provider{})
	}
	return gtest.NewApp(t, build, gtest.Config("app.key", testKey), gtest.Config("app.url", "http://localhost"))
}

func TestOIDCFlow(t *testing.T) {
	p := newIDP(t, map[string]any{"sub": "u-7", "name": "Ada", "email": "ada@example.com", "email_verified": true, "preferred_username": "ada"})
	app := newApp(t, map[string]string{"OIDC_ISSUER": p.URL, "OIDC_CLIENT_ID": "client-1", "OIDC_CLIENT_SECRET": "secret-1"})

	loc, err := url.Parse(app.Get("/auth/oidc/redirect").AssertRedirect().Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if loc.Path != "/authorize" || q.Get("client_id") != "client-1" || q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != "http://localhost/auth/oidc/callback" || q.Get("code_challenge_method") != "S256" ||
		q.Get("scope") != "openid profile email groups" || q.Get("prompt") != "login" || len(q.Get("state")) < 40 {
		t.Fatalf("authorization URL %s", loc)
	}
	p.challenge = q.Get("code_challenge")
	state := q.Get("state")

	// The service sends the user back with a code.
	app.Get("/auth/oidc/callback?code=the-code&state="+url.QueryEscape(state)).AssertOk().
		AssertJSONPath("provider", "oidc").AssertJSONPath("id", "u-7").AssertJSONPath("email", "ada@example.com").
		AssertJSONPath("verified", true).AssertJSONPath("nickname", "ada").AssertJSONPath("token", "at-1")
	if p.exchanged.Get("redirect_uri") != "http://localhost/auth/oidc/callback" {
		t.Errorf("exchanged with %v", p.exchanged)
	}

	// The state is used once.
	app.Get("/auth/oidc/callback?code=the-code&state=" + url.QueryEscape(state)).AssertStatus(419)
}

func TestCallbackRefusesForeignState(t *testing.T) {
	p := newIDP(t, map[string]any{"sub": "u-7"})
	app := newApp(t, map[string]string{"OIDC_ISSUER": p.URL, "OIDC_CLIENT_ID": "client-1"})
	// No Redirect in this session.
	app.Get("/auth/oidc/callback?code=the-code&state=forged").AssertStatus(419)
	// A Redirect for another state.
	app.Get("/auth/oidc/redirect").AssertRedirect()
	app.Get("/auth/oidc/callback?code=the-code&state=forged").AssertStatus(419)
	// The user declined at the service.
	app.Get("/auth/oidc/redirect").AssertRedirect()
	app.Get("/auth/oidc/callback?error=access_denied&error_description=nope").AssertOk().AssertSeeText("denied")
}

func TestUnknownProvider(t *testing.T) {
	app := newApp(t, map[string]string{"GITHUB_CLIENT_ID": ""})
	app.Get("/auth/github/redirect").AssertStatus(500)
	app.Get("/auth/gitlab/callback?code=x&state=y").AssertStatus(419)
	if got := social.Enabled(); len(got) != 0 {
		t.Errorf("enabled without credentials: %v", got)
	}
}

func TestGitHubDriver(t *testing.T) {
	var challenge string
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/login/oauth/access_token", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"gh-1","token_type":"bearer","scope":"read:user,user:email"}`)
	})
	mux.HandleFunc("/api/v3/user", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		fmt.Fprint(w, `{"id":583231,"login":"octocat","name":"The Octocat","email":"public@example.com","avatar_url":"https://example.com/a.png"}`)
	})
	mux.HandleFunc("/api/v3/user/emails", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		fmt.Fprint(w, `[{"email":"other@example.com","primary":false,"verified":true},{"email":"octo@example.com","primary":true,"verified":true}]`)
	})
	gh := httptest.NewServer(mux)
	defer gh.Close()
	app := newApp(t, map[string]string{"GITHUB_CLIENT_ID": "gh-client", "GITHUB_CLIENT_SECRET": "s"})
	// GitHub Enterprise: the endpoints of the server.
	cfg := social.ConfigFrom(nil, func(k string) (string, bool) {
		return map[string]string{"GITHUB_CLIENT_ID": "gh-client", "GITHUB_CLIENT_SECRET": "s"}[k], true
	})
	s := cfg.Services["github"]
	s.AuthURL, s.TokenURL, s.APIURL = gh.URL+"/login/oauth/authorize", gh.URL+"/login/oauth/access_token", gh.URL+"/api/v3"
	cfg.Services["github"] = s
	social.SetDefault(social.New(cfg))

	loc, _ := url.Parse(app.Get("/auth/github/redirect").AssertRedirect().Header().Get("Location"))
	if !strings.HasPrefix(loc.String(), gh.URL+"/login/oauth/authorize?") || loc.Query().Get("scope") != "read:user user:email groups" {
		t.Fatalf("authorization URL %s", loc)
	}
	challenge = loc.Query().Get("code_challenge")
	app.Get("/auth/github/callback?code=c&state="+url.QueryEscape(loc.Query().Get("state"))).AssertOk().
		AssertJSONPath("id", "583231").AssertJSONPath("nickname", "octocat").
		AssertJSONPath("email", "octo@example.com").AssertJSONPath("verified", true)
}

func TestFake(t *testing.T) {
	app := newApp(t, nil)
	social.Fake(t, &social.User{Provider: "google", ID: "g-1", Name: "Grace", Email: "grace@example.com", EmailVerified: true})
	if got := social.Enabled(); len(got) != 1 || got[0] != (social.Service{Name: "google", Label: "Google"}) {
		t.Errorf("enabled: %v", got)
	}
	loc := app.Get("/auth/google/redirect").AssertRedirect().Header().Get("Location")
	if !strings.HasPrefix(loc, "http://localhost/auth/google/callback?code=fake&state=") {
		t.Fatalf("the fake redirected to %s", loc)
	}
	u, _ := url.Parse(loc)
	app.Get(u.RequestURI()).AssertOk().AssertJSONPath("id", "g-1").AssertJSONPath("provider", "google").AssertJSONPath("token", "fake-token")
	// The state is still checked.
	app.Get("/auth/google/callback?code=fake&state=x").AssertStatus(419)
	app.Get("/auth/github/redirect").AssertStatus(500)
}

// A faked service needs none of its settings: an OpenID Connect provider
// without an issuer, say.
func TestFakeNeedsNoSettings(t *testing.T) {
	app := newApp(t, nil)
	social.SetDefault(social.New(social.Config{Services: map[string]social.ServiceConfig{
		"oidc": {Driver: "oidc", ClientID: "app", Label: "Company account"},
	}}))
	social.Fake(t, &social.User{Provider: "oidc", ID: "grace", Email: "grace@example.com", EmailVerified: true})
	loc := app.Get("/auth/oidc/redirect").AssertRedirect().Header().Get("Location")
	u, _ := url.Parse(loc)
	app.Get(u.RequestURI()).AssertOk().AssertJSONPath("id", "grace")
}

func TestConfigFrom(t *testing.T) {
	env := map[string]string{"GOOGLE_CLIENT_ID": "g", "MICROSOFT_CLIENT_ID": "m", "MICROSOFT_TENANT": "organizations", "OIDC_LABEL": "Okta"}
	cfg := social.ConfigFrom(nil, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if s := cfg.Services["microsoft"]; s.ClientID != "m" || s.Tenant != "organizations" || s.Label != "Microsoft" {
		t.Errorf("microsoft: %+v", s)
	}
	if s := cfg.Services["oidc"]; s.Label != "Okta" || s.ClientID != "" {
		t.Errorf("oidc: %+v", s)
	}
	m := social.New(cfg)
	if got := m.Enabled(); len(got) != 2 || got[0].Name != "google" || got[1].Name != "microsoft" {
		t.Errorf("enabled: %v", got)
	}
}

// The "social" configuration section overrides the environment and adds
// services, whose drivers may be the application's own.
func TestConfigSectionAndExtend(t *testing.T) {
	r := config.New(map[string]any{"social": map[string]any{
		"github": map[string]any{"client_id": "from-config", "scopes": "repo, gist"},
		"acme":   map[string]any{"driver": "acme", "label": "Acme ID", "client_id": "a", "auth_url": "https://id.acme.test/auth", "token_url": "https://id.acme.test/token"},
	}})
	cfg := social.ConfigFrom(r, func(k string) (string, bool) {
		return map[string]string{"GITHUB_CLIENT_ID": "from-env"}[k], k == "GITHUB_CLIENT_ID"
	})
	if s := cfg.Services["github"]; s.ClientID != "from-config" || strings.Join(s.Scopes, " ") != "repo gist" || s.Driver != "github" {
		t.Errorf("github: %+v", s)
	}
	m := social.New(cfg, social.WithDriver("acme", func(s social.ServiceConfig) (social.Driver, error) { return acme{s}, nil }))
	if got := m.Enabled(); len(got) != 2 || got[0].Name != "github" || got[1] != (social.Service{Name: "acme", Label: "Acme ID"}) {
		t.Errorf("enabled: %v", got)
	}
	app := newApp(t, nil)
	social.SetDefault(m)
	loc := app.Get("/auth/acme/redirect").AssertRedirect().Header().Get("Location")
	if !strings.HasPrefix(loc, "https://id.acme.test/auth?") || !strings.Contains(loc, "scope=acme.profile+groups") {
		t.Errorf("redirected to %s", loc)
	}
}

type acme struct{ cfg social.ServiceConfig }

func (a acme) Endpoint(context.Context, *stdhttp.Client) (oauth2.Endpoint, []string, error) {
	return oauth2.Endpoint{AuthURL: a.cfg.AuthURL, TokenURL: a.cfg.TokenURL}, []string{"acme.profile"}, nil
}

func (acme) User(context.Context, *stdhttp.Client, *oauth2.Token) (*social.User, error) {
	return &social.User{ID: "1"}, nil
}
