package social

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	stdhttp "net/http"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

// Driver is one kind of service: its OAuth 2.0 endpoints and scopes,
// and how to read the account a token belongs to.
type Driver interface {
	// Endpoint returns the authorization and token endpoints and the
	// driver's scopes.
	Endpoint(ctx context.Context, client *stdhttp.Client) (oauth2.Endpoint, []string, error)
	// User reads the account the token belongs to. Provider and Token
	// are filled in by the caller.
	User(ctx context.Context, client *stdhttp.Client, token *oauth2.Token) (*User, error)
}

// Factory builds a Driver for a service's configuration (Manager.Extend).
type Factory func(cfg ServiceConfig) (Driver, error)

var factories = map[string]Factory{
	"github": newGitHub,
	"google": func(ServiceConfig) (Driver, error) {
		return userinfoDriver{endpoint: endpoints.Google, userinfo: "https://openidconnect.googleapis.com/v1/userinfo", trustVerified: true}, nil
	},
	"microsoft": newMicrosoft,
	"oidc":      newOIDC,
}

func override(e oauth2.Endpoint, cfg ServiceConfig) oauth2.Endpoint {
	if cfg.AuthURL != "" {
		e.AuthURL = cfg.AuthURL
	}
	if cfg.TokenURL != "" {
		e.TokenURL = cfg.TokenURL
	}
	return e
}

// getJSON reads a JSON document with the token.
func getJSON(ctx context.Context, client *stdhttp.Client, url string, token *oauth2.Token, out any) error {
	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if token != nil {
		req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != stdhttp.StatusOK {
		return fmt.Errorf("social: GET %s: %s: %s", url, resp.Status, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("social: GET %s: %w", url, err)
	}
	return nil
}

func str(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return ""
}

// github reads the account from the REST API: /user, and the primary
// address of /user/emails, which says whether it is verified.
type github struct {
	endpoint oauth2.Endpoint
	api      string
}

func newGitHub(cfg ServiceConfig) (Driver, error) {
	api := strings.TrimRight(cfg.APIURL, "/")
	if api == "" {
		api = "https://api.github.com"
	}
	return github{endpoint: override(endpoints.GitHub, cfg), api: api}, nil
}

func (g github) Endpoint(context.Context, *stdhttp.Client) (oauth2.Endpoint, []string, error) {
	return g.endpoint, []string{"read:user", "user:email"}, nil
}

func (g github) User(ctx context.Context, client *stdhttp.Client, token *oauth2.Token) (*User, error) {
	var raw map[string]any
	if err := getJSON(ctx, client, g.api+"/user", token, &raw); err != nil {
		return nil, err
	}
	u := &User{ID: str(raw, "id"), Nickname: str(raw, "login"), Name: str(raw, "name"), Email: str(raw, "email"), Avatar: str(raw, "avatar_url"), Raw: raw}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	// Without the user:email scope the list is refused; the public
	// address of /user is then kept, unverified.
	if getJSON(ctx, client, g.api+"/user/emails", token, &emails) == nil {
		for _, e := range emails {
			if e.Primary {
				u.Email, u.EmailVerified = e.Email, e.Verified
			}
		}
	}
	if u.ID == "" {
		return nil, fmt.Errorf("social: github: the account has no id")
	}
	return u, nil
}

// userinfoDriver reads the account from an OpenID Connect userinfo
// endpoint, over TLS from the service with the access token, so the
// claims need no signature check.
type userinfoDriver struct {
	endpoint      oauth2.Endpoint
	userinfo      string
	trustVerified bool
}

func (d userinfoDriver) Endpoint(context.Context, *stdhttp.Client) (oauth2.Endpoint, []string, error) {
	return d.endpoint, []string{"openid", "profile", "email"}, nil
}

func (d userinfoDriver) User(ctx context.Context, client *stdhttp.Client, token *oauth2.Token) (*User, error) {
	return userinfo(ctx, client, d.userinfo, token, d.trustVerified)
}

func userinfo(ctx context.Context, client *stdhttp.Client, url string, token *oauth2.Token, trustVerified bool) (*User, error) {
	var raw map[string]any
	if err := getJSON(ctx, client, url, token, &raw); err != nil {
		return nil, err
	}
	u := &User{ID: str(raw, "sub"), Nickname: str(raw, "preferred_username"), Name: str(raw, "name"), Email: str(raw, "email"), Avatar: str(raw, "picture"), Raw: raw}
	if trustVerified {
		switch v := raw["email_verified"].(type) {
		case bool:
			u.EmailVerified = v
		case string:
			u.EmailVerified = v == "true"
		}
	}
	if u.ID == "" {
		return nil, fmt.Errorf("social: %s: the account has no sub claim", url)
	}
	return u, nil
}

func newMicrosoft(cfg ServiceConfig) (Driver, error) {
	tenant := cfg.Tenant
	if tenant == "" {
		tenant = "common"
	}
	// The email claim of an Entra account is whatever its tenant's
	// administrators set, so it is never treated as verified.
	return userinfoDriver{endpoint: override(endpoints.AzureAD(tenant), cfg), userinfo: "https://graph.microsoft.com/oidc/userinfo"}, nil
}

// oidc is any OpenID Connect provider: its endpoints come from the
// issuer's discovery document, read on first use and kept once it was
// read (a failed read is tried again next time).
type oidc struct {
	cfg  ServiceConfig
	mu   sync.Mutex
	done bool
	doc  struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		UserinfoEndpoint      string `json:"userinfo_endpoint"`
	}
}

func newOIDC(cfg ServiceConfig) (Driver, error) {
	if cfg.Issuer == "" {
		return nil, fmt.Errorf("social: the oidc driver needs an issuer (OIDC_ISSUER)")
	}
	return &oidc{cfg: cfg}, nil
}

func (o *oidc) discover(ctx context.Context, client *stdhttp.Client) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done {
		return nil
	}
	url := strings.TrimRight(o.cfg.Issuer, "/") + "/.well-known/openid-configuration"
	if err := getJSON(ctx, client, url, nil, &o.doc); err != nil {
		return err
	}
	if o.doc.AuthorizationEndpoint == "" || o.doc.TokenEndpoint == "" || o.doc.UserinfoEndpoint == "" {
		return fmt.Errorf("social: %s lacks an authorization, token or userinfo endpoint", url)
	}
	o.done = true
	return nil
}

func (o *oidc) Endpoint(ctx context.Context, client *stdhttp.Client) (oauth2.Endpoint, []string, error) {
	if err := o.discover(ctx, client); err != nil {
		return oauth2.Endpoint{}, nil, err
	}
	e := oauth2.Endpoint{AuthURL: o.doc.AuthorizationEndpoint, TokenURL: o.doc.TokenEndpoint}
	return override(e, o.cfg), []string{"openid", "profile", "email"}, nil
}

func (o *oidc) User(ctx context.Context, client *stdhttp.Client, token *oauth2.Token) (*User, error) {
	if err := o.discover(ctx, client); err != nil {
		return nil, err
	}
	return userinfo(ctx, client, o.doc.UserinfoEndpoint, token, true)
}
