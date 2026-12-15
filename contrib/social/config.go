package social

import (
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
)

// Builtin are the services the module knows, in the order Enabled lists
// them.
var Builtin = []string{"github", "google", "microsoft", "oidc"}

// ServiceConfig configures one service.
type ServiceConfig struct {
	// Driver is the kind of service: "github", "google", "microsoft",
	// "oidc", or one added with Manager.Extend. It defaults to the
	// service's name.
	Driver string
	// Label is the service's name on buttons ("GitHub").
	Label string
	// ClientID and ClientSecret are the credentials the service issued.
	// A service without a ClientID is not enabled.
	ClientID, ClientSecret string
	// RedirectURL is the callback URL registered with the service: an
	// absolute URL, or a path on the application. It defaults to
	// /auth/{name}/callback.
	RedirectURL string
	// Scopes are requested in addition to the driver's own.
	Scopes []string
	// Issuer is the OpenID Connect issuer of the "oidc" driver, whose
	// /.well-known/openid-configuration lists the endpoints.
	Issuer string
	// Tenant is the Microsoft Entra tenant: "common" (the default) for
	// any account, "organizations", "consumers", or a tenant id.
	Tenant string
	// AuthURL, TokenURL and APIURL replace the endpoints of the github
	// driver, for GitHub Enterprise Server (APIURL is
	// https://HOST/api/v3); AuthURL and TokenURL replace any driver's.
	AuthURL, TokenURL, APIURL string
}

// Config configures a Manager: the services by name.
type Config struct {
	Services map[string]ServiceConfig
}

var labels = map[string]string{"github": "GitHub", "google": "Google", "microsoft": "Microsoft", "oidc": "Single sign-on"}

// Lookup reads an environment variable.
type Lookup func(key string) (string, bool)

// ConfigFrom builds the configuration of the built-in services from the
// environment ({NAME}_CLIENT_ID, {NAME}_CLIENT_SECRET,
// {NAME}_REDIRECT_URI; MICROSOFT_TENANT; OIDC_ISSUER and OIDC_LABEL),
// then applies the "social" configuration section, whose entries
// (social.{name}.client_id, driver, client_secret, redirect, scopes,
// label, issuer, tenant, auth_url, token_url, api_url) override them
// and add services.
func ConfigFrom(r *config.Repository, env Lookup) Config {
	c := Config{Services: map[string]ServiceConfig{}}
	get := func(k string) string {
		if env == nil {
			return ""
		}
		v, _ := env(k)
		return strings.TrimSpace(v)
	}
	for _, name := range Builtin {
		p := strings.ToUpper(name) + "_"
		s := ServiceConfig{
			Driver: name, Label: labels[name],
			ClientID: get(p + "CLIENT_ID"), ClientSecret: get(p + "CLIENT_SECRET"), RedirectURL: get(p + "REDIRECT_URI"),
		}
		switch name {
		case "microsoft":
			s.Tenant = get("MICROSOFT_TENANT")
		case "oidc":
			s.Issuer = get("OIDC_ISSUER")
			if l := get("OIDC_LABEL"); l != "" {
				s.Label = l
			}
		}
		c.Services[name] = s
	}
	if r == nil {
		return c
	}
	section, _ := r.Lookup("social")
	m, _ := section.(map[string]any)
	for name, v := range m {
		raw, ok := v.(map[string]any)
		if !ok {
			continue
		}
		s := c.Services[name]
		str := func(key string, dst *string) {
			if v, ok := raw[key]; ok {
				*dst, _ = v.(string)
			}
		}
		str("driver", &s.Driver)
		str("label", &s.Label)
		str("client_id", &s.ClientID)
		str("client_secret", &s.ClientSecret)
		str("redirect", &s.RedirectURL)
		str("issuer", &s.Issuer)
		str("tenant", &s.Tenant)
		str("auth_url", &s.AuthURL)
		str("token_url", &s.TokenURL)
		str("api_url", &s.APIURL)
		switch v := raw["scopes"].(type) {
		case []string:
			s.Scopes = slices.Clone(v)
		case []any:
			for _, x := range v {
				if str, ok := x.(string); ok {
					s.Scopes = append(s.Scopes, str)
				}
			}
		case string:
			s.Scopes = strings.Fields(strings.ReplaceAll(v, ",", " "))
		}
		if s.Driver == "" {
			s.Driver = name
		}
		if s.Label == "" {
			s.Label = name
		}
		c.Services[name] = s
	}
	return c
}
