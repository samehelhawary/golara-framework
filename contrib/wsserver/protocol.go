package wsserver

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

// Pusher protocol error and close codes. Codes 4000-4099 tell the client
// not to reconnect, 4100-4199 to reconnect after a pause, 4200-4299 to
// reconnect at once.
const (
	// CodeAppNotFound: no application has the key of the connection URL.
	CodeAppNotFound = 4001
	// CodeUnauthorized: a subscription or client event was refused, an
	// origin is not allowed, or the connection was terminated.
	CodeUnauthorized = 4009
	// CodeOverCapacity: the application has MaxConnections connections.
	CodeOverCapacity = 4100
	// CodeUnavailable: the state the server processes share (see
	// PresenceStore) could not be reached; reconnect after a pause.
	CodeUnavailable = 4101
	// CodeReconnect: the server is shutting down, or the client was too
	// slow to read its messages; reconnect.
	CodeReconnect = 4200
	// CodePongTimeout: the client did not answer pusher:ping in time.
	CodePongTimeout = 4201
)

var channelRe = regexp.MustCompile(`\A[-a-zA-Z0-9_=@,.;]+\z`)

// validChannel reports a channel name the protocol allows.
func validChannel(name string) bool { return len(name) <= 200 && channelRe.MatchString(name) }

// channelKind classifies a channel by its prefix.
type channelKind int

const (
	public channelKind = iota
	private
	presence
	encrypted
)

func kindOf(name string) channelKind {
	switch {
	case strings.HasPrefix(name, "private-encrypted-"):
		return encrypted
	case strings.HasPrefix(name, "private-"):
		return private
	case strings.HasPrefix(name, "presence-"):
		return presence
	}
	return public
}

// frame is a message on the wire. Data is already JSON: a string for
// server events, any JSON value for client events.
type frame struct {
	Event   string          `json:"event"`
	Channel string          `json:"channel,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	UserID  string          `json:"user_id,omitempty"`
}

// incoming is a message a client sends.
type incoming struct {
	Event   string          `json:"event"`
	Channel string          `json:"channel"`
	Data    json.RawMessage `json:"data"`
}

// subscribeData is the data of pusher:subscribe and pusher:unsubscribe.
type subscribeData struct {
	Channel     string `json:"channel"`
	Auth        string `json:"auth"`
	ChannelData string `json:"channel_data"`
}

// signinData is the data of pusher:signin.
type signinData struct {
	Auth     string `json:"auth"`
	UserData string `json:"user_data"`
}

// encodeFrame encodes a frame; the fields are always encodable.
func encodeFrame(f frame) []byte {
	b, _ := json.Marshal(f)
	return b
}

// jsonString encodes s as a JSON string.
func jsonString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// jsonOf encodes v and then the result as a JSON string, the way the
// protocol double-encodes the data of its own events.
func jsonOf(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return jsonString(string(b))
}

// errorFrame is pusher:error with a code and a message.
func errorFrame(code int, message string) []byte {
	type errData struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	b, _ := json.Marshal(errData{code, message})
	return encodeFrame(frame{Event: "pusher:error", Data: b})
}

// sign is the hex HMAC-SHA256 of s.
func sign(secret, s string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// validAuth checks an "auth" value: "key:hex HMAC-SHA256(secret, s)".
func validAuth(app *App, auth, s string) bool {
	key, sig, ok := strings.Cut(auth, ":")
	if !ok || key != app.Key {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(sign(app.Secret, s)))
}

// userID returns the "id" or "user_id" of a JSON object as a string:
// numbers keep their JSON spelling.
func userID(raw json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	v, ok := m["user_id"]
	if !ok {
		v = m["id"]
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(v, &n) == nil {
		return n.String()
	}
	return ""
}
