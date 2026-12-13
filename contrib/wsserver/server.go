package wsserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Server is a WebSocket server speaking the Pusher Channels protocol,
// with the Pusher HTTP API to publish events.
type Server struct {
	cfg   Config
	byKey map[string]*appState
	byID  map[string]*appState

	logger          *slog.Logger
	debug           bool
	pubsub          PubSub
	node            string
	sendBuffer      int
	writeTimeout    time.Duration
	shutdownTimeout time.Duration
	now             func() time.Time

	// store shares presence members between nodes; storeNode is the ID
	// this process records its subscriptions under (see restart).
	store      PresenceStore
	heartbeat  time.Duration
	nodeTTL    time.Duration
	nodeMu     sync.Mutex
	storeNode  string
	tickMu     sync.Mutex
	registered atomic.Bool
	dirty      atomic.Bool

	mu      sync.Mutex
	closing bool
	conns   sync.WaitGroup
	mux     *http.ServeMux
}

// Option configures New.
type Option func(*Server)

// WithLogger sets the logger of connection errors and debug frames
// (slog.Default by default).
func WithLogger(l *slog.Logger) Option { return func(s *Server) { s.logger = l } }

// WithDebug logs every frame sent and received, at debug level.
func WithDebug() Option { return func(s *Server) { s.debug = true } }

// WithPubSub shares events with the other server processes subscribed to
// ps, such as RedisPubSub: an event published to one process is
// delivered by all of them.
func WithPubSub(ps PubSub) Option { return func(s *Server) { s.pubsub = ps } }

// WithSendBuffer sets how many messages may wait for a slow client
// before it is disconnected (256 by default).
func WithSendBuffer(n int) Option { return func(s *Server) { s.sendBuffer = n } }

// WithWriteTimeout bounds the write of one message to a client (10s by
// default); a client that does not read in time is disconnected.
func WithWriteTimeout(d time.Duration) Option { return func(s *Server) { s.writeTimeout = d } }

// WithShutdownTimeout bounds the graceful shutdown of Run (10s by
// default).
func WithShutdownTimeout(d time.Duration) Option { return func(s *Server) { s.shutdownTimeout = d } }

// WithClock sets the clock that checks the auth_timestamp of HTTP API
// requests (time.Now by default).
func WithClock(now func() time.Time) Option { return func(s *Server) { s.now = now } }

// New returns a server for cfg's applications.
func New(cfg Config, opts ...Option) (*Server, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	s := &Server{
		cfg:             cfg,
		byKey:           map[string]*appState{},
		byID:            map[string]*appState{},
		node:            newSocketID(),
		sendBuffer:      256,
		writeTimeout:    10 * time.Second,
		shutdownTimeout: 10 * time.Second,
		now:             time.Now,
		heartbeat:       DefaultHeartbeat,
		nodeTTL:         DefaultNodeTTL,
		storeNode:       newSocketID(),
	}
	for _, a := range cfg.Apps {
		st := newAppState(a)
		s.byKey[a.Key], s.byID[a.ID] = st, st
	}
	for _, o := range opts {
		o(s)
	}
	if s.logger == nil {
		s.logger = slog.Default()
	}
	if s.sendBuffer < 1 {
		s.sendBuffer = 1
	}
	if s.heartbeat <= 0 {
		s.heartbeat = DefaultHeartbeat
	}
	if s.nodeTTL <= 0 {
		s.nodeTTL = DefaultNodeTTL
	}
	for _, a := range s.byID {
		a.shared = s.store != nil
	}
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /app/{key}", s.serveWS)
	s.mux.HandleFunc("GET /up", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("OK")) })
	s.routeAPI()
	return s, nil
}

// Handler returns the server's HTTP handler: the WebSocket endpoint
// /app/{key}, the HTTP API under /apps/{id} and the /up health check.
// When the server has a PubSub or a PresenceStore, call Subscribe as
// well (Run does).
func (s *Server) Handler() http.Handler { return s.mux }

// Run listens on the configured address and serves until ctx is done,
// then shuts down gracefully (see Shutdown).
func (s *Server) Run(ctx context.Context) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", s.cfg.Addr())
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Serve is Run on a listener.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	hs := &http.Server{Handler: s.mux, ReadHeaderTimeout: 10 * time.Second}
	subCtx, stopSub := context.WithCancel(ctx)
	defer stopSub()
	if s.store != nil {
		// Register the node and remove dead ones before serving.
		s.tick(ctx)
	}
	if s.pubsub != nil || s.store != nil {
		go func() { _ = s.Subscribe(subCtx) }()
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdownTimeout)
	defer cancel()
	err := errors.Join(s.Shutdown(sctx), hs.Shutdown(sctx))
	if serr := <-errc; serr != nil && !errors.Is(serr, http.ErrServerClosed) {
		err = errors.Join(err, serr)
	}
	return err
}

// Shutdown stops accepting connections, closes the open ones with code
// 4200 so that clients reconnect (to another process, or to this one
// once it is back), and waits for them to end or for ctx. With a
// PresenceStore, it then ends the node's heartbeat and removes its
// remaining members.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.store != nil {
		defer s.retire(ctx)
	}
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	for _, a := range s.byID {
		a.closeAll(CodeReconnect, "Server is shutting down")
	}
	done := make(chan struct{})
	go func() { s.conns.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		// Clients that did not answer the close handshake in time are
		// dropped.
		for _, a := range s.byID {
			a.dropAll()
		}
		return ctx.Err()
	}
}

// AppStats counts an application's connections and occupied channels.
type AppStats struct {
	ID          string
	Connections int
	Channels    int
}

// Stats counts the connections and channels of each application, in
// the order of the configuration.
func (s *Server) Stats() []AppStats {
	out := make([]AppStats, 0, len(s.cfg.Apps))
	for _, a := range s.cfg.Apps {
		out = append(out, s.byID[a.ID].stats())
	}
	return out
}

// Channels lists an application's occupied channels whose names start
// with prefix, on this process.
func (s *Server) Channels(appID, prefix string) []ChannelInfo {
	a := s.byID[appID]
	if a == nil {
		return nil
	}
	return a.channelInfos(prefix)
}

func (s *Server) logf(format string, args ...any) {
	if s.logger.Enabled(context.Background(), slog.LevelDebug) {
		s.logger.Debug("wsserver: " + fmt.Sprintf(format, args...))
	}
}

func (s *Server) debugFrame(dir, socket string, msg []byte) {
	if s.debug {
		s.logger.Debug("wsserver: "+dir, "socket_id", socket, "frame", string(msg))
	}
}

// serveWS upgrades a connection to an application and runs it.
func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		http.Error(w, "Server is shutting down", http.StatusServiceUnavailable)
		return
	}
	s.conns.Add(1)
	s.mu.Unlock()
	defer s.conns.Done()

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	a := s.byKey[r.PathValue("key")]
	reject := func(code int, msg string) {
		ctx, cancel := context.WithTimeout(context.Background(), s.writeTimeout)
		defer cancel()
		_ = ws.Write(ctx, websocket.MessageText, errorFrame(code, msg))
		_ = ws.Close(websocket.StatusCode(code), msg)
	}
	switch {
	case a == nil:
		reject(CodeAppNotFound, "Application does not exist")
		return
	case !originAllowed(a.AllowedOrigins, r.Header.Get("Origin")):
		reject(CodeUnauthorized, "Origin not allowed")
		return
	}
	ws.SetReadLimit(a.MaxMessageSize)
	c := &conn{srv: s, app: a, ws: ws, id: newSocketID(), send: make(chan []byte, s.sendBuffer),
		done: make(chan struct{}), channels: map[string]string{}}
	c.lastSeen.Store(time.Now().UnixNano())
	if !a.addConn(c) {
		reject(CodeOverCapacity, "Over capacity")
		return
	}
	defer s.disconnect(r.Context(), a, c)
	c.enqueue(encodeFrame(frame{Event: "pusher:connection_established", Data: jsonOf(struct {
		SocketID        string `json:"socket_id"`
		ActivityTimeout int    `json:"activity_timeout"`
	}{c.id, int(a.ActivityTimeout / time.Second)})}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.writeLoop()
	c.readLoop(ctx)
	c.close(int(websocket.StatusNormalClosure), "")
}

// disconnect forgets a connection that ended and, with a PresenceStore,
// its subscriptions in the store.
func (s *Server) disconnect(ctx context.Context, a *appState, c *conn) {
	left := a.removeConn(c)
	if s.store == nil {
		return
	}
	for name, user := range left {
		s.leaveShared(ctx, c.node, a.ID, name, user)
	}
}

// originAllowed matches an Origin header against host patterns.
func originAllowed(allowed []string, origin string) bool {
	if origin == "" || slices.Contains(allowed, "*") {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	for _, p := range allowed {
		p = strings.ToLower(p)
		for _, h := range []string{strings.ToLower(u.Hostname()), strings.ToLower(u.Host)} {
			if ok, _ := path.Match(p, h); ok {
				return true
			}
		}
	}
	return false
}
