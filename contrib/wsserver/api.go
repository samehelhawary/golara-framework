package wsserver

import (
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // the Pusher protocol signs body_md5
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// maxBodySize bounds an HTTP API request body.
const maxBodySize = 10 << 20

// timestampWindow is how far auth_timestamp may be from the clock.
const timestampWindow = 600 * time.Second

var socketRe = regexp.MustCompile(`\A\d+\.\d+\z`)

// apiError is an HTTP API failure with its status.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(msg string) error { return &apiError{http.StatusBadRequest, msg} }

// apiHandler is an HTTP API endpoint of an authenticated application.
type apiHandler func(r *http.Request, a *appState, body []byte) (any, error)

func (s *Server) routeAPI() {
	s.mux.HandleFunc("POST /apps/{id}/events", s.api(s.postEvent))
	s.mux.HandleFunc("POST /apps/{id}/batch_events", s.api(s.postBatch))
	s.mux.HandleFunc("GET /apps/{id}/channels", s.api(s.getChannels))
	s.mux.HandleFunc("GET /apps/{id}/channels/{channel}", s.api(s.getChannel))
	s.mux.HandleFunc("GET /apps/{id}/channels/{channel}/users", s.api(s.getUsers))
	s.mux.HandleFunc("POST /apps/{id}/users/{user}/terminate_connections", s.api(s.terminate))
}

// api authenticates a request with the Pusher signature and writes the
// handler's answer as JSON.
func (s *Server) api(h apiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		res, err := s.serveAPI(w, r, h)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			status := http.StatusInternalServerError
			var ae *apiError
			if errors.As(err, &ae) {
				status = ae.status
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	}
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request, h apiHandler) (any, error) {
	a := s.byID[r.PathValue("id")]
	if a == nil {
		return nil, &apiError{http.StatusNotFound, "Unknown app"}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodySize))
	if err != nil {
		return nil, &apiError{http.StatusRequestEntityTooLarge, "Request body too large"}
	}
	if err := s.verify(r, a, body); err != nil {
		return nil, err
	}
	return h(r, a, body)
}

// verify checks the request signature: auth_key is the application's
// key, auth_timestamp is within ten minutes, body_md5 matches the body,
// and auth_signature is the HMAC-SHA256 of "METHOD\npath\nquery" with the
// parameters but auth_signature sorted by name.
func (s *Server) verify(r *http.Request, a *appState, body []byte) error {
	unauthorized := func(msg string) error { return &apiError{http.StatusUnauthorized, msg} }
	q := r.URL.Query()
	if q.Get("auth_key") != a.Key {
		return unauthorized("Unknown auth_key")
	}
	ts, err := strconv.ParseInt(q.Get("auth_timestamp"), 10, 64)
	if err != nil {
		return unauthorized("Invalid auth_timestamp")
	}
	if d := s.now().Sub(time.Unix(ts, 0)); d > timestampWindow || d < -timestampWindow {
		return unauthorized("Timestamp expired")
	}
	if len(body) > 0 {
		sum := md5.Sum(body) //nolint:gosec // protocol
		if q.Get("body_md5") != hex.EncodeToString(sum[:]) {
			return unauthorized("Invalid body_md5")
		}
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		if k != "auth_signature" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = strings.ToLower(k) + "=" + q.Get(k)
	}
	want := sign(a.Secret, r.Method+"\n"+r.URL.Path+"\n"+strings.Join(parts, "&"))
	if !hmac.Equal([]byte(q.Get("auth_signature")), []byte(want)) {
		return unauthorized("Invalid signature")
	}
	return nil
}

// eventBody is an event of /events or /batch_events.
type eventBody struct {
	Name     string          `json:"name"`
	Data     json.RawMessage `json:"data"`
	Channels []string        `json:"channels"`
	Channel  string          `json:"channel"`
	SocketID string          `json:"socket_id"`
	Info     string          `json:"info"`
}

// check validates an event and returns its channels and its data as a
// JSON string.
func (e *eventBody) check(a *appState) ([]string, json.RawMessage, error) {
	channels := e.Channels
	if e.Channel != "" {
		channels = append(channels, e.Channel)
	}
	switch {
	case e.Name == "" || len(e.Name) > 200:
		return nil, nil, badRequest("An event name of 1 to 200 characters is required")
	case len(channels) == 0 || len(channels) > 100:
		return nil, nil, badRequest("An event needs 1 to 100 channels")
	case e.SocketID != "" && !socketRe.MatchString(e.SocketID):
		return nil, nil, badRequest("Invalid socket_id")
	}
	for _, ch := range channels {
		if !validChannel(ch) {
			return nil, nil, badRequest("Invalid channel name " + ch)
		}
	}
	// data is a string; any other JSON value is sent as its text.
	var str string
	if json.Unmarshal(e.Data, &str) != nil {
		str = string(e.Data)
	}
	if int64(len(str)) > a.MaxMessageSize {
		return nil, nil, &apiError{http.StatusRequestEntityTooLarge, "Event data too large"}
	}
	return channels, jsonString(str), nil
}

func (s *Server) postEvent(r *http.Request, a *appState, body []byte) (any, error) {
	var e eventBody
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, badRequest("Invalid JSON")
	}
	channels, data, err := e.check(a)
	if err != nil {
		return nil, err
	}
	if err := s.publish(r.Context(), envelope{App: a.ID, Type: typeEvent, Channels: channels, Event: e.Name, Data: data, Except: e.SocketID}); err != nil {
		return nil, err
	}
	if e.Info == "" {
		return struct{}{}, nil
	}
	attrs, err := s.attributes(r, a, channels, e.Info)
	if err != nil {
		return nil, err
	}
	return map[string]any{"channels": attrs}, nil
}

func (s *Server) postBatch(r *http.Request, a *appState, body []byte) (any, error) {
	var b struct {
		Batch []eventBody `json:"batch"`
	}
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, badRequest("Invalid JSON")
	}
	envs := make([]envelope, 0, len(b.Batch))
	info := false
	for _, e := range b.Batch {
		channels, data, err := e.check(a)
		if err != nil {
			return nil, err
		}
		info = info || e.Info != ""
		envs = append(envs, envelope{App: a.ID, Type: typeEvent, Channels: channels, Event: e.Name, Data: data, Except: e.SocketID})
	}
	for _, env := range envs {
		if err := s.publish(r.Context(), env); err != nil {
			return nil, err
		}
	}
	if !info {
		return struct{}{}, nil
	}
	out := make([]map[string]any, len(b.Batch))
	for i, e := range b.Batch {
		out[i] = map[string]any{}
		if e.Info != "" {
			attrs, err := s.attributes(r, a, envs[i].Channels[:1], e.Info)
			if err != nil {
				return nil, err
			}
			out[i] = attrs[envs[i].Channels[0]]
		}
	}
	return map[string]any{"batch": out}, nil
}

// attributes describes channels with the attributes info asks for
// (user_count, subscription_count).
func (s *Server) attributes(r *http.Request, a *appState, channels []string, info string) (map[string]map[string]any, error) {
	want := strings.Split(info, ",")
	infos, err := s.channelInfos(r.Context(), a, "")
	if err != nil {
		return nil, err
	}
	byName := map[string]ChannelInfo{}
	for _, ci := range infos {
		byName[ci.Name] = ci
	}
	out := make(map[string]map[string]any, len(channels))
	for _, ch := range channels {
		attrs := map[string]any{}
		ci := byName[ch]
		if slices.Contains(want, "user_count") && kindOf(ch) == presence {
			attrs["user_count"] = ci.Users
		}
		if slices.Contains(want, "subscription_count") {
			attrs["subscription_count"] = ci.Subscriptions
		}
		out[ch] = attrs
	}
	return out, nil
}

func (s *Server) getChannels(r *http.Request, a *appState, _ []byte) (any, error) {
	prefix := r.URL.Query().Get("filter_by_prefix")
	info := r.URL.Query().Get("info")
	userCount := slices.Contains(strings.Split(info, ","), "user_count")
	if userCount && !strings.HasPrefix(prefix, "presence-") {
		return nil, badRequest("info=user_count needs filter_by_prefix=presence-")
	}
	infos, err := s.channelInfos(r.Context(), a, prefix)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, ci := range infos {
		attrs := map[string]any{}
		if userCount {
			attrs["user_count"] = ci.Users
		}
		out[ci.Name] = attrs
	}
	return map[string]any{"channels": out}, nil
}

func (s *Server) getChannel(r *http.Request, a *appState, _ []byte) (any, error) {
	name := r.PathValue("channel")
	want := strings.Split(r.URL.Query().Get("info"), ",")
	if slices.Contains(want, "user_count") && kindOf(name) != presence {
		return nil, badRequest("info=user_count needs a presence channel")
	}
	ci, err := s.channelInfo(r.Context(), a, name)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"occupied": ci.Subscriptions > 0}
	if slices.Contains(want, "user_count") {
		res["user_count"] = ci.Users
	}
	if slices.Contains(want, "subscription_count") {
		res["subscription_count"] = ci.Subscriptions
	}
	return res, nil
}

func (s *Server) getUsers(r *http.Request, a *appState, _ []byte) (any, error) {
	name := r.PathValue("channel")
	if kindOf(name) != presence {
		return nil, badRequest("Users are only listed for presence channels")
	}
	ids, err := s.users(r.Context(), a, name)
	if err != nil {
		return nil, err
	}
	users := make([]map[string]string, len(ids))
	for i, id := range ids {
		users[i] = map[string]string{"id": id}
	}
	return map[string]any{"users": users}, nil
}

func (s *Server) terminate(r *http.Request, a *appState, _ []byte) (any, error) {
	if err := s.publish(r.Context(), envelope{App: a.ID, Type: typeTerminate, UserID: r.PathValue("user")}); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}
