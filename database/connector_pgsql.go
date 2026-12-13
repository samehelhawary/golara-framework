package database

import (
	"context"
	"database/sql/driver"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
)

func pgsqlConnector(cfg ConnectionConfig, host string) (driver.Connector, error) {
	pc, err := pgx.ParseConfig(pgsqlDSN(cfg, host))
	if err != nil {
		return nil, fmt.Errorf("database: connection [%s]: %w", cfg.Name, err)
	}
	if ka, ok := pgsqlKeepAlive(cfg); ok {
		d := &net.Dialer{Timeout: pc.ConnectTimeout, KeepAliveConfig: ka}
		if !ka.Enable {
			d.KeepAlive = -1
		}
		pc.DialFunc = d.DialContext
	}
	base := stdlib.GetConnector(*pc, stdlib.OptionAfterConnect(registerUTCTimestamp))
	return SessionConnector(base, statementSetup(pgsqlSession(cfg))), nil
}

// registerUTCTimestamp makes the connection write a time bound to a
// "timestamp" (without time zone) column in UTC. The driver writes the
// clock reading of the time and drops its zone, and reads the column back
// as a UTC time, so a time in another zone came back at another instant:
// 10:00+05:00 was read as 10:00 UTC. Converting to UTC first keeps the
// instant, as the MySQL driver does with its connection zone. "date" and
// "timestamptz" columns are not affected.
func registerUTCTimestamp(_ context.Context, conn *pgx.Conn) error {
	m := conn.TypeMap()
	ts := &pgtype.Type{Name: "timestamp", OID: pgtype.TimestampOID, Codec: utcTimestampCodec{&pgtype.TimestampCodec{}}}
	m.RegisterType(ts)
	m.RegisterType(&pgtype.Type{Name: "_timestamp", OID: pgtype.TimestampArrayOID, Codec: &pgtype.ArrayCodec{ElementType: ts}})
	return nil
}

// utcTimestampCodec is the driver's timestamp codec with times converted
// to UTC before they are encoded.
type utcTimestampCodec struct{ *pgtype.TimestampCodec }

func (c utcTimestampCodec) PlanEncode(m *pgtype.Map, oid uint32, format int16, value any) pgtype.EncodePlan {
	p := c.TimestampCodec.PlanEncode(m, oid, format, value)
	if p == nil {
		return nil
	}
	return utcTimestampPlan{p}
}

type utcTimestampPlan struct{ next pgtype.EncodePlan }

func (p utcTimestampPlan) Encode(value any, buf []byte) ([]byte, error) {
	v, ok := value.(pgtype.TimestampValuer)
	if !ok {
		return p.next.Encode(value, buf)
	}
	ts, err := v.TimestampValue()
	if err != nil {
		return nil, err
	}
	if ts.Valid && ts.InfinityModifier == pgtype.Finite && ts.Time.Location() != time.UTC {
		ts.Time = ts.Time.UTC()
	}
	return p.next.Encode(ts, buf)
}

// pgsqlDSN builds the keyword/value connection string.
func pgsqlDSN(cfg ConnectionConfig, host string) string {
	var b strings.Builder
	add := func(k, v string) {
		if v == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(k)
		b.WriteString("='")
		b.WriteString(strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v))
		b.WriteByte('\'')
	}
	add("host", host)
	// connect_via_* name a pooler (such as pgbouncer) in front of the server.
	port := cfg.String("connect_via_port")
	if port == "" && cfg.Port != 0 {
		port = strconv.Itoa(cfg.Port)
	}
	add("port", port)
	db := cfg.String("connect_via_database")
	if db == "" {
		db = cfg.Database
	}
	add("dbname", db)
	add("user", cfg.Username)
	add("password", cfg.Password)
	add("client_encoding", cfg.String("charset"))
	add("application_name", cfg.String("application_name"))
	for _, k := range []string{"sslmode", "sslcert", "sslkey", "sslrootcert", "sslpassword", "connect_timeout"} {
		add(k, cfg.String(k))
	}
	if opts, ok := cfg.Options["server_options"].(map[string]any); ok && len(opts) > 0 {
		names := slices.Sorted(maps.Keys(opts))
		parts := make([]string, 0, len(names))
		for _, n := range names {
			v, _ := toString(opts[n])
			v = strings.NewReplacer(`\`, `\\`, ` `, `\ `).Replace(v)
			parts = append(parts, "-c "+n+"="+v)
		}
		add("options", strings.Join(parts, " "))
	}
	return b.String()
}

// pgsqlKeepAlive maps the libpq keepalives_* keys onto the dialer.
func pgsqlKeepAlive(cfg ConnectionConfig) (net.KeepAliveConfig, bool) {
	keys := []string{"keepalives", "keepalives_idle", "keepalives_interval", "keepalives_count"}
	if !slices.ContainsFunc(keys, cfg.Has) {
		return net.KeepAliveConfig{}, false
	}
	ka := net.KeepAliveConfig{Enable: true, Idle: -1, Interval: -1, Count: -1}
	if v, ok := toInt(cfg.Options["keepalives"]); ok && v == 0 {
		ka.Enable = false
	}
	if v, ok := toInt(cfg.Options["keepalives_idle"]); ok {
		ka.Idle = time.Duration(v) * time.Second
	}
	if v, ok := toInt(cfg.Options["keepalives_interval"]); ok {
		ka.Interval = time.Duration(v) * time.Second
	}
	if v, ok := toInt(cfg.Options["keepalives_count"]); ok {
		ka.Count = v
	}
	return ka, true
}

// pgsqlSession returns the statements run on every new connection.
func pgsqlSession(cfg ConnectionConfig) []string {
	var out []string
	if v := cfg.String("isolation_level"); v != "" {
		out = append(out, "set session characteristics as transaction isolation level "+v)
	}
	if v := cfg.String("timezone"); v != "" {
		out = append(out, "set time zone '"+v+"'")
	}
	sp := cfg.Options["search_path"]
	if sp == nil {
		sp = cfg.Options["schema"]
	}
	if sp != nil {
		if path := ParseSearchPath(sp); len(path) > 0 {
			out = append(out, `set search_path to "`+strings.Join(path, `", "`)+`"`)
		}
	}
	if v := cfg.String("synchronous_commit"); v != "" {
		out = append(out, "set synchronous_commit to '"+v+"'")
	}
	return out
}

var searchPathToken = regexp.MustCompile(`[^\s,"']+`)

// ParseSearchPath splits a Postgres search_path given as a comma separated
// string or a list into schema names, without quotes.
func ParseSearchPath(v any) []string {
	switch x := v.(type) {
	case string:
		return searchPathToken.FindAllString(x, -1)
	default:
		list, _ := toStrings(x)
		out := make([]string, 0, len(list))
		for _, s := range list {
			out = append(out, strings.Trim(s, `'"`))
		}
		return out
	}
}

// pgsqlHasConn is a compile-time check that pgx's stdlib connections run
// statements without arguments directly.
var _ = func(c *stdlib.Conn) driver.ExecerContext { return c }
