// Package dbsession is the database session driver, the source
// framework's DatabaseSessionHandler. Sessions live in a table (by default
// "sessions") with the source framework's columns, so a table created by
// the PHP source works unchanged:
//
//	id            string primary key
//	user_id       foreign id, nullable, indexed
//	ip_address    string(45), nullable
//	user_agent    text, nullable
//	payload       long text (base64 of the session data)
//	last_activity integer (Unix seconds), indexed
//
// The application registers the driver at boot (SESSION_DRIVER=database);
// "golara make:session-table" writes the migration that creates the table.
package dbsession

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Resolver returns a database connection by name ("" is the default). A
// *database.Manager is one.
type Resolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// RequestInfo is implemented by request contexts (*http.Ctx) that the
// handler reads the client's IP address and user agent from.
type RequestInfo interface {
	IP() string
	UserAgent() string
}

// Handler stores sessions in a database table. It is safe for concurrent
// use; the current time comes from chrono.Now(ctx).
type Handler struct {
	db         Resolver
	connection string
	table      string
	lifetime   time.Duration
	userID     func(ctx context.Context) any
}

var _ session.Handler = (*Handler)(nil)

// Option configures a Handler.
type Option func(*Handler)

// WithUserResolver stores the authenticated user's id in the user_id
// column: fn returns the id for the request context, or nil for a guest.
// Without it the column is left alone, as the source framework does when
// no auth guard is bound.
func WithUserResolver(fn func(ctx context.Context) any) Option {
	return func(h *Handler) { h.userID = fn }
}

// New returns a handler for table on the named connection ("" is the
// default). A session is readable for minutes after its last write.
func New(db Resolver, connection, table string, minutes int, opts ...Option) *Handler {
	if table == "" {
		table = "sessions"
	}
	h := &Handler{db: db, connection: connection, table: table, lifetime: time.Duration(minutes) * time.Minute}
	for _, o := range opts {
		o(h)
	}
	return h
}

// Register installs the "database" driver on m, reading the connection,
// table and lifetime from m's configuration (session.connection,
// session.table, session.lifetime).
func Register(m *session.Manager, db Resolver, opts ...Option) {
	m.Extend("database", func(cfg session.Config) (session.Handler, error) {
		return New(db, cfg.Connection, cfg.Table, cfg.Lifetime, opts...), nil
	})
}

// Table returns the table name.
func (h *Handler) Table() string { return h.table }

func (h *Handler) query() (*query.Builder, error) {
	var (
		conn *database.Connection
		err  error
	)
	if h.connection == "" {
		conn, err = h.db.Connection()
	} else {
		conn, err = h.db.Connection(h.connection)
	}
	if err != nil {
		return nil, err
	}
	return query.Table(conn, h.table).UseWriteConnection(), nil
}

// Read returns the session's payload, or nil when the session does not
// exist or expired.
func (h *Handler) Read(ctx context.Context, id string) ([]byte, error) {
	if id == "" {
		return nil, nil
	}
	q, err := h.query()
	if err != nil {
		return nil, err
	}
	rec, ok, err := q.Where("id", id).First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	if last, ok := toInt64(rec.Value("last_activity")); ok && last < h.now(ctx)-int64(h.lifetime/time.Second) {
		return nil, nil
	}
	payload := toString(rec.Value("payload"))
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, nil //nolint:nilerr // an undecodable payload is an empty session, as base64_decode fails softly
	}
	return data, nil
}

// Write stores the payload with the current time, the user id and the
// request's IP address and user agent. It updates the row, inserts it
// when there is none, and updates again when a concurrent request
// inserted it first.
func (h *Handler) Write(ctx context.Context, id string, data []byte) error {
	payload := h.payload(ctx, data)
	q, err := h.query()
	if err != nil {
		return err
	}
	n, err := q.Clone().Where("id", id).Update(ctx, payload)
	if err != nil || n > 0 {
		return err
	}
	row := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		row[k] = v
	}
	row["id"] = id
	err = q.Clone().Insert(ctx, row)
	var dup *database.UniqueConstraintViolationError
	if errors.As(err, &dup) {
		// The row exists (MySQL reports no affected rows for an update
		// that changes nothing, and another request may have inserted it).
		_, err = q.Clone().Where("id", id).Update(ctx, payload)
	}
	return err
}

func (h *Handler) payload(ctx context.Context, data []byte) map[string]any {
	p := map[string]any{
		"payload":       base64.StdEncoding.EncodeToString(data),
		"last_activity": h.now(ctx),
	}
	if h.userID != nil {
		p["user_id"] = h.userID(ctx)
	}
	if r, ok := ctx.(RequestInfo); ok {
		p["ip_address"] = r.IP()
		p["user_agent"] = truncateAgent(r.UserAgent())
	}
	return p
}

// truncateAgent keeps the first 500 characters of a valid UTF-8 user
// agent, as the source framework does.
func truncateAgent(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	if utf8.RuneCountInString(s) <= 500 {
		return s
	}
	n := 0
	for i := range s {
		if n == 500 {
			return s[:i]
		}
		n++
	}
	return s
}

// Destroy deletes the session.
func (h *Handler) Destroy(ctx context.Context, id string) error {
	q, err := h.query()
	if err != nil {
		return err
	}
	_, err = q.Where("id", id).Delete(ctx)
	return err
}

// GC deletes the sessions whose last activity is maxLifetime or more ago
// and returns how many.
func (h *Handler) GC(ctx context.Context, maxLifetime time.Duration) (int, error) {
	q, err := h.query()
	if err != nil {
		return 0, err
	}
	n, err := q.Where("last_activity", "<=", h.now(ctx)-int64(maxLifetime/time.Second)).Delete(ctx)
	return int(n), err
}

func (h *Handler) now(ctx context.Context) int64 { return chrono.Now(ctx).Unix() }

func toInt64(v any) (int64, bool) {
	switch t := v.(type) {
	case int64:
		return t, true
	case int:
		return int64(t), true
	case int32:
		return int64(t), true
	case uint64:
		return int64(t), true //nolint:gosec // Unix seconds
	case float64:
		return int64(t), true
	case string:
		var n int64
		for _, c := range t {
			if c < '0' || c > '9' {
				return 0, false
			}
			n = n*10 + int64(c-'0')
		}
		return n, t != ""
	case []byte:
		return toInt64(string(t))
	}
	return 0, false
}

func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

// Columns defines the sessions table on a Blueprint, the source
// framework's sessions migration:
//
//	s.Create(ctx, "sessions", dbsession.Columns)
func Columns(t *schema.Blueprint) {
	t.String("id").Primary()
	t.ForeignID("user_id").Nullable().Index()
	t.String("ip_address", 45).Nullable()
	t.Text("user_agent").Nullable()
	t.LongText("payload")
	t.Integer("last_activity").Index()
}
