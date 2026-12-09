package sqlserver

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	mssql "github.com/microsoft/go-mssqldb"

	"github.com/samehelhawary/golara-framework/database"
)

// DefaultPort is the SQL Server port used when the configuration names
// none.
const DefaultPort = 1433

// Connector is the database.ConnectorFunc of the "sqlsrv" driver. It builds
// the go-mssqldb connector for one host and runs the session settings
// (isolation level) on every new connection.
func Connector(cfg database.ConnectionConfig, host string) (driver.Connector, error) {
	dsn, err := DSN(cfg, host)
	if err != nil {
		return nil, err
	}
	base, err := mssql.NewConnector(dsn)
	if err != nil {
		return nil, fmt.Errorf("database: connection [%s]: %w", cfg.Name, err)
	}
	stmts := sessionStatements(cfg)
	if len(stmts) == 0 {
		return base, nil
	}
	return database.SessionConnector(base, func(ctx context.Context, conn driver.Conn) error {
		for _, s := range stmts {
			if err := database.ExecDriverConn(ctx, conn, s); err != nil {
				return err
			}
		}
		return nil
	}), nil
}

// DSN builds the go-mssqldb connection URL of one host from a connection
// configuration. It maps the source framework's sqlsrv DSN keys:
//
//	database                 -> database
//	readonly                 -> applicationintent=ReadOnly
//	appname                  -> app name
//	encrypt                  -> encrypt
//	trust_server_certificate -> TrustServerCertificate
//	multi_subnet_failover    -> multisubnetfailover
//	column_encryption        -> columnencryption (Enabled/Disabled become true/false)
//	login_timeout            -> connection timeout (seconds)
//
// A host of the form "server\instance" selects a named instance. The
// "parameters" option (a map) passes any other go-mssqldb keys through.
func DSN(cfg database.ConnectionConfig, host string) (string, error) {
	if host == "" {
		host = "localhost"
	}
	instance := ""
	if i := strings.IndexByte(host, '\\'); i >= 0 {
		host, instance = host[:i], host[i+1:]
	}
	u := &url.URL{Scheme: "sqlserver", Host: host}
	if cfg.Port != 0 {
		u.Host = net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	} else if instance == "" {
		u.Host = net.JoinHostPort(host, strconv.Itoa(DefaultPort))
	}
	if instance != "" {
		u.Path = "/" + instance
	}
	if cfg.Username != "" || cfg.Password != "" {
		u.User = url.UserPassword(cfg.Username, cfg.Password)
	}

	q := url.Values{}
	if cfg.Database != "" {
		q.Set("database", cfg.Database)
	}
	if b, _ := toBool(cfg.Options["readonly"]); b {
		q.Set("applicationintent", "ReadOnly")
	}
	if v := cfg.String("appname"); v != "" {
		q.Set("app name", v)
	}
	if v := cfg.String("encrypt"); v != "" {
		q.Set("encrypt", v)
	}
	if v := cfg.String("trust_server_certificate"); v != "" {
		q.Set("TrustServerCertificate", v)
	}
	if v := cfg.String("multi_subnet_failover"); v != "" {
		q.Set("multisubnetfailover", v)
	}
	if v := cfg.String("column_encryption"); v != "" {
		switch strings.ToLower(v) {
		case "enabled":
			v = "true"
		case "disabled":
			v = "false"
		}
		q.Set("columnencryption", v)
	}
	if v := cfg.String("login_timeout"); v != "" {
		q.Set("connection timeout", v)
	}
	if extra, ok := cfg.Options["parameters"].(map[string]any); ok {
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			q.Set(k, fmt.Sprint(extra[k]))
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// sessionStatements returns the statements run on every new connection:
// "isolation_level" (SQL syntax, e.g. "READ COMMITTED") and
// "transaction_isolation" (the PDO constant form, e.g. "READ_COMMITTED").
func sessionStatements(cfg database.ConnectionConfig) []string {
	level := cfg.String("isolation_level")
	if level == "" {
		level = strings.ReplaceAll(cfg.String("transaction_isolation"), "_", " ")
	}
	if level == "" {
		return nil
	}
	return []string{"SET TRANSACTION ISOLATION LEVEL " + level}
}

// toBool converts a configuration value like PHP's truthiness of the
// common literal forms.
func toBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case int:
		return x != 0, true
	case int64:
		return x != 0, true
	case float64:
		return x != 0, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(x))
		if err != nil {
			return x != "" && x != "0", true
		}
		return b, true
	}
	return false, false
}
