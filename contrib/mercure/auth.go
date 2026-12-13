package mercure

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/broadcast"
	ghttp "github.com/samehelhawary/golara-framework/http"
)

// maxTopics bounds the topics one subscriber token carries, so the cookie
// stays under the browsers' size limit; the oldest are dropped first.
const maxTopics = 32

// Authorization is the answer of the channel authorization endpoint: a
// subscriber token and what it grants. It is also set as the subscriber
// cookie unless the cookie is disabled.
type Authorization struct {
	// Token is the subscriber JWT.
	Token string `json:"token"`
	// Hub is the hub URL to subscribe to.
	Hub string `json:"hub"`
	// Topics are the topics of the channels just authorized.
	Topics []string `json:"topics"`
	// Granted are all the topics the token grants: Topics and those of
	// the request's earlier, still valid token for the same user.
	Granted []string `json:"granted"`
	// ExpiresAt is the token's expiry, in Unix seconds.
	ExpiresAt int64 `json:"expires_at"`
}

// AuthorizeOptions are the user data of a subscriber token.
type AuthorizeOptions struct {
	// Subject identifies the user (the token's "sub" claim). Topics of an
	// earlier token in the request's cookie are kept only when it has the
	// same subject.
	Subject string
	// Payload is the token's mercure.payload claim, which the hub shows
	// in its subscription events (presence channels put the member data
	// here).
	Payload any
}

type subscriberClaims struct {
	Exp     int64  `json:"exp"`
	Sub     string `json:"sub,omitempty"`
	Mercure struct {
		Subscribe []string `json:"subscribe"`
		Payload   any      `json:"payload,omitempty"`
	} `json:"mercure"`
}

// Auth authorizes a channel subscription with the channel callbacks, as
// the other drivers do; a granted channel gets a subscriber token for its
// topic (an Authorization, set as the subscriber cookie). Presence
// channels put {"user_id", "user_info"} in the token's payload.
func (b *Broadcaster) Auth(c *ghttp.Ctx, channels *broadcast.Channels) (any, error) {
	channel, ok := broadcast.ChannelName(c)
	if !ok {
		return nil, broadcast.ErrAccessDenied
	}
	name := broadcast.NormalizeChannelName(channel)
	return broadcast.AuthorizeGuarded(c, channels, channel, name, func(result any) (any, error) {
		user, err := channels.User(c, name)
		if err != nil {
			return nil, err
		}
		opts := AuthorizeOptions{}
		if id := broadcast.IdentifierOf(user); id != nil {
			opts.Subject = fmt.Sprint(id)
		}
		if strings.HasPrefix(channel, "presence-") {
			opts.Payload = map[string]any{"user_id": broadcast.IdentifierOf(user), "user_info": result}
		}
		return b.Authorize(c, opts, channel)
	})
}

// Authorize issues a subscriber token for the topics of channels, without
// asking the channel callbacks: for handlers that have checked access
// themselves. The token also grants the topics of the request's earlier
// valid token for the same subject, and is set as the subscriber cookie
// unless the cookie is disabled.
func (b *Broadcaster) Authorize(c *ghttp.Ctx, opts AuthorizeOptions, channels ...string) (*Authorization, error) {
	if b.cfg.SubscriberJWTSecret == "" {
		return nil, ErrNoSubscriberKey
	}
	key := []byte(b.cfg.SubscriberJWTSecret)
	now := b.now()
	topics := make([]string, 0, len(channels))
	for _, ch := range channels {
		topics = append(topics, b.Topic(ch))
	}
	var claims subscriberClaims
	if !b.cfg.Cookie.Disabled {
		if raw, ok := c.Cookie(b.cfg.Cookie.Name); ok {
			var old subscriberClaims
			if VerifyToken(key, raw, &old) == nil && old.Exp > now.Unix() && old.Sub == opts.Subject {
				claims.Mercure.Subscribe = old.Mercure.Subscribe
				claims.Mercure.Payload = old.Mercure.Payload
			}
		}
	}
	granted := slices.DeleteFunc(claims.Mercure.Subscribe, func(t string) bool { return slices.Contains(topics, t) })
	granted = append(granted, topics...)
	if len(granted) > maxTopics {
		granted = granted[len(granted)-maxTopics:]
	}
	claims.Exp = now.Add(b.cfg.SubscriberTTL).Unix()
	claims.Sub = opts.Subject
	claims.Mercure.Subscribe = granted
	if opts.Payload != nil {
		claims.Mercure.Payload = opts.Payload
	}
	token, err := SignToken(key, claims)
	if err != nil {
		return nil, fmt.Errorf("mercure: encoding subscriber claims: %w", err)
	}
	if !b.cfg.Cookie.Disabled {
		c.SetCookie(b.cookie(token))
	}
	return &Authorization{Token: token, Hub: b.cfg.PublicURL, Topics: topics, Granted: granted, ExpiresAt: claims.Exp}, nil
}

// cookie is the subscriber cookie holding token.
func (b *Broadcaster) cookie(token string) *http.Cookie {
	ck := b.cfg.Cookie
	return &http.Cookie{
		Name:     ck.Name,
		Value:    token,
		Path:     ck.Path,
		Domain:   ck.Domain,
		MaxAge:   int(b.cfg.SubscriberTTL.Seconds()),
		Secure:   *ck.Secure,
		HttpOnly: true,
		SameSite: ck.SameSite,
	}
}

// Discover adds the Link header that tells Mercure clients where the hub
// is (rel="mercure").
func (b *Broadcaster) Discover(c *ghttp.Ctx) {
	c.AddHeader("Link", "<"+b.cfg.PublicURL+`>; rel="mercure"`)
}
