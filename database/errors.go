package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"modernc.org/sqlite"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

var (
	// ErrMultipleColumnsSelected is returned by Scalar when the query
	// selects more than one column.
	ErrMultipleColumnsSelected = errors.New("database: the query selected more than one column")
	// ErrNoTransaction is returned by Commit when no transaction is active
	// on the connection in the context.
	ErrNoTransaction = errors.New("database: no active transaction")
)

// QueryError wraps a driver error with the connection and the query that
// caused it.
type QueryError struct {
	Connection string
	SQL        string
	Bindings   []any
	Err        error
	// Redacted is set when the connection's redact_bindings option is
	// on (DB_REDACT_BINDINGS): the message shows the SQL with its
	// placeholders, not the values, which may be secrets (a session id, a
	// token), so they stay out of logs. Bindings still holds them.
	Redacted bool
	details  string
}

func (e *QueryError) Error() string {
	return fmt.Sprintf("%s (Connection: %s%s, SQL: %s)", e.Err.Error(), e.Connection, e.details, e.RawSQL())
}

func (e *QueryError) Unwrap() error { return e.Err }

// RawSQL returns the query with its bindings substituted for the "?"
// placeholders, unquoted, for messages.
//
// With Redacted set it returns the SQL with its placeholders.
func (e *QueryError) RawSQL() string {
	if e.Redacted {
		return e.SQL
	}
	return substituteBindings(e.SQL, e.Bindings)
}

// UniqueConstraintViolationError is the QueryError of an insert or update
// that violated a unique index.
type UniqueConstraintViolationError struct {
	*QueryError
	// Index is the index or constraint name, when the driver reports it.
	Index string
	// Columns are the columns of the index, when the driver reports them.
	Columns []string
}

func (e *UniqueConstraintViolationError) Unwrap() error { return e.QueryError }

// DeadlockError is returned by Transaction when a nested transaction hit a
// deadlock or a serialization failure. The whole outer transaction must be
// retried, so the error is not retried at the nested level.
type DeadlockError struct {
	Err error
}

func (e *DeadlockError) Error() string { return e.Err.Error() }
func (e *DeadlockError) Unwrap() error { return e.Err }

func newQueryError(c *Connection, query string, bindings []any, err error) error {
	redact, _ := toBool(c.cfg.Options["redact_bindings"])
	qe := &QueryError{Connection: c.name, SQL: query, Bindings: bindings, Err: err, Redacted: redact, details: c.errorDetails()}
	if index, cols, ok := uniqueViolation(err); ok {
		return &UniqueConstraintViolationError{QueryError: qe, Index: index, Columns: cols}
	}
	return qe
}

// errorDetails formats host, port and database for QueryError messages.
func (c *Connection) errorDetails() string {
	cfg := c.cfg
	var segs []string
	if cfg.Driver != "sqlite" {
		if cfg.Socket != "" {
			segs = append(segs, "Socket: "+cfg.Socket)
		} else {
			hosts := cfg.Hosts
			if len(cfg.Write) > 0 {
				hosts = cfg.Write[0].Hosts
			}
			port := ""
			if cfg.Port != 0 {
				port = fmt.Sprint(cfg.Port)
			}
			segs = append(segs, "Host: "+strings.Join(hosts, ", "), "Port: "+port)
		}
	}
	segs = append(segs, "Database: "+cfg.Database)
	return ", " + strings.Join(segs, ", ")
}

func substituteBindings(query string, bindings []any) string {
	if len(bindings) == 0 {
		return query
	}
	var b strings.Builder
	i := 0
	for {
		j := strings.IndexByte(query, '?')
		if j < 0 || i >= len(bindings) {
			b.WriteString(query)
			return b.String()
		}
		b.WriteString(query[:j])
		b.WriteString(bindingString(bindings[i]))
		i++
		query = query[j+1:]
	}
}

// bindingDateFormat is the layout of time bindings in messages: the
// DateFormat of the query grammars, so a time reads as the database sees
// it rather than with Go's monotonic clock reading.
const bindingDateFormat = "2006-01-02 15:04:05"

// bindingString formats a binding for a message: nil and nil pointers as
// null, times in bindingDateFormat, a driver.Valuer as its Value and any
// other pointer as the value it points to.
func bindingString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case []byte:
		return string(x)
	case string:
		return x
	case time.Time:
		return x.Format(bindingDateFormat)
	case Expression:
		return x.SQL
	case driver.Valuer:
		if (*[2]unsafe.Pointer)(unsafe.Pointer(&x))[1] == nil {
			// A nil pointer: database/sql binds it as NULL when its
			// Value has a value receiver, which cannot be called on it.
			return "null"
		}
		dv, err := x.Value()
		if err != nil {
			return "?"
		}
		return bindingString(dv)
	}
	if elem, ok := reflectx.Deref(v); ok {
		return bindingString(elem)
	}
	return fmt.Sprint(v)
}

var (
	sqliteUnique = regexp.MustCompile(`(?i)(column(s)? .* (is|are) not unique|UNIQUE constraint failed: .*)`)
	sqliteCols   = regexp.MustCompile(`(?i)UNIQUE constraint failed: ([^(]*)`)
	pgKeyCols    = regexp.MustCompile(`Key \((.*?)\)=`)
	mysqlKey     = regexp.MustCompile(`for key '([^']*)'`)
	sqlsrvUnique = regexp.MustCompile(`(?i)Cannot insert duplicate key(?: row)? in object`)
	sqlsrvIndex  = regexp.MustCompile(`(?i)(?:unique index|constraint) '([^']*)'`)
)

// IsUniqueConstraintViolation reports whether err was caused by a unique
// index violation.
func IsUniqueConstraintViolation(err error) bool {
	_, _, ok := uniqueViolation(err)
	return ok
}

func uniqueViolation(err error) (index string, columns []string, ok bool) {
	if err == nil {
		return "", nil, false
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if pg.Code != "23505" {
			return "", nil, false
		}
		if m := pgKeyCols.FindStringSubmatch(pg.Detail); m != nil {
			columns = splitColumns(m[1])
		}
		return pg.ConstraintName, columns, true
	}
	var my *mysql.MySQLError
	if errors.As(err, &my) {
		if my.Number != 1062 {
			return "", nil, false
		}
		if m := mysqlKey.FindStringSubmatch(my.Message); m != nil {
			index = m[1]
			if _, after, found := strings.Cut(index, "."); found {
				index = after
			}
		}
		return index, nil, true
	}
	msg := err.Error()
	var lite *sqlite.Error
	if (errors.As(err, &lite) && (lite.Code() == 2067 || lite.Code() == 1555)) || sqliteUnique.MatchString(msg) {
		if m := sqliteCols.FindStringSubmatch(msg); m != nil {
			for _, c := range splitColumns(m[1]) {
				if _, after, found := strings.Cut(c, "."); found {
					c = after
				}
				columns = append(columns, c)
			}
		}
		return "", columns, true
	}
	if sqlsrvUnique.MatchString(msg) {
		if m := sqlsrvIndex.FindStringSubmatch(msg); m != nil {
			index = m[1]
		}
		return index, nil, true
	}
	return "", nil, false
}

func splitColumns(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.Trim(strings.TrimSpace(p), `"`+"`"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var concurrencyMessages = []string{
	"Deadlock found when trying to get lock",
	"deadlock detected",
	"The database file is locked",
	"database is locked",
	"database table is locked",
	"A table in the database is locked",
	"has been chosen as the deadlock victim",
	"Lock wait timeout exceeded; try restarting transaction",
	"WSREP detected deadlock/conflict and aborted the transaction. Try restarting the transaction",
	"Record has changed since last read in table",
}

// IsConcurrencyError reports whether err was caused by a deadlock, a lock
// timeout or a serialization failure: a transaction that may succeed when
// retried.
func IsConcurrencyError(err error) bool {
	if err == nil {
		return false
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01") {
		return true
	}
	var my *mysql.MySQLError
	if errors.As(err, &my) && (string(my.SQLState[:]) == "40001" || my.Number == 1213 || my.Number == 1205) {
		return true
	}
	var lite *sqlite.Error
	if errors.As(err, &lite) && (lite.Code()&0xff == 5 || lite.Code()&0xff == 6) {
		return true
	}
	return containsAny(err.Error(), concurrencyMessages)
}

var lostConnectionMessages = []string{
	"server has gone away",
	"Server has gone away",
	"no connection to the server",
	"Lost connection",
	"is dead or not enabled",
	"Error while sending",
	"decryption failed or bad record mac",
	"server closed the connection unexpectedly",
	"SSL connection has been closed unexpectedly",
	"Error writing data to the connection",
	"Resource deadlock avoided",
	"Transaction() on null",
	"child connection forced to terminate due to client_idle_limit",
	"query_wait_timeout",
	"reset by peer",
	"Physical connection is not usable",
	"TCP Provider: Error code 0x68",
	"ORA-03114",
	"Packets out of order. Expected",
	"Adaptive Server connection failed",
	"Communication link failure",
	"connection is no longer usable",
	"Login timeout expired",
	"SQLSTATE[HY000] [2002] Connection refused",
	"running with the --read-only option so it cannot execute this statement",
	"The connection is broken and recovery is not possible. The connection is marked by the client driver as unrecoverable. No attempt was made to restore the connection.",
	"SQLSTATE[HY000] [2002] php_network_getaddresses: getaddrinfo failed: Try again",
	"SQLSTATE[HY000] [2002] php_network_getaddresses: getaddrinfo failed: Name or service not known",
	"SQLSTATE[HY000] [2002] php_network_getaddresses: getaddrinfo for",
	"SSL SYSCALL error: EOF detected",
	"SSL error: unexpected eof",
	"SQLSTATE[HY000] [2002] Connection timed out",
	"SSL: Connection timed out",
	"SQLSTATE[HY000]: General error: 1105 The last transaction was aborted due to Seamless Scaling. Please retry.",
	"Temporary failure in name resolution",
	"SQLSTATE[08S01]: Communication link failure",
	"SQLSTATE[08006] [7] could not connect to server: Connection refused Is the server running on host",
	"SQLSTATE[HY000]: General error: 7 SSL SYSCALL error: No route to host",
	"The client was disconnected by the server because of inactivity. See wait_timeout and interactive_timeout for configuring this behavior.",
	"SQLSTATE[08006] [7] could not translate host name",
	"TCP Provider: Error code 0x274C",
	"SQLSTATE[HY000] [2002] No such file or directory",
	"SSL: Operation timed out",
	"Reason: Server is in script upgrade mode. Only administrator can connect at this time.",
	"Unknown $curl_error_code: 77",
	"SSL: Handshake timed out",
	"SSL error: sslv3 alert unexpected message",
	"SSL error: ssl/tls alert unexpected message",
	"unrecognized SSL error code:",
	"SQLSTATE[HY000] [1045] Access denied for user",
	"SQLSTATE[HY000] [2002] No connection could be made because the target machine actively refused it",
	"SQLSTATE[HY000] [2002] A connection attempt failed because the connected party did not properly respond after a period of time, or established connection failed because connected host has failed to respond",
	"SQLSTATE[HY000] [2002] Network is unreachable",
	"SQLSTATE[HY000] [2002] The requested address is not valid in its context",
	"SQLSTATE[HY000] [2002] A socket operation was attempted to an unreachable network",
	"SQLSTATE[HY000] [2002] Operation now in progress",
	"SQLSTATE[HY000] [2002] Operation in progress",
	"SQLSTATE[HY000]: General error: 3989",
	"went away",
	"No such file or directory",
	"server is shutting down",
	"failed to connect to",
	"Channel connection is closed",
	"Connection lost",
	"Broken pipe",
	"SQLSTATE[25006]: Read only sql transaction: 7",
	"failed: Connection refused",
	"vtgate connection error: no healthy endpoints",
	"primary is not serving, there may be a reparent operation in progress",
	"current keyspace is being resharded",
	"no healthy tablet available",
	"transaction pool connection limit exceeded",
	"SSL operation failed with code 5",
	"vttablet: rpc error: code = Canceled desc = QueryList.TerminateAll()",
	"no primary available for branch",
	"no replica available for branch",
	"no running members available for branch",
	"failed to connect to upstream",
	"failed to send startup message",
	"failed to read startup message",
	"canceling statement due to conflict with recovery",
	// Go drivers.
	"invalid connection",
	"bad connection",
	"connection refused",
	"conn closed",
}

var lostConnectionDetector atomic.Pointer[func(error) bool]

// DetectLostConnectionsUsing adds a detector consulted before the built-in
// message list by IsLostConnection. Pass nil to remove it.
func DetectLostConnectionsUsing(fn func(error) bool) {
	if fn == nil {
		lostConnectionDetector.Store(nil)
		return
	}
	lostConnectionDetector.Store(&fn)
}

// IsLostConnection reports whether err was caused by a lost or refused
// connection to the database server.
func IsLostConnection(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if fn := lostConnectionDetector.Load(); fn != nil && (*fn)(err) {
		return true
	}
	if errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, mysql.ErrInvalidConn) {
		return true
	}
	return containsAny(err.Error(), lostConnectionMessages)
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
