package database

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql/driver"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	mysqlStrictModes       = "ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION"
	mysqlStrictModesLegacy = "ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_AUTO_CREATE_USER,NO_ENGINE_SUBSTITUTION"
)

func mysqlConnector(cfg ConnectionConfig, host string) (driver.Connector, error) {
	mc, err := mysqlConfig(cfg, host)
	if err != nil {
		return nil, err
	}
	base, err := mysql.NewConnector(mc)
	if err != nil {
		return nil, fmt.Errorf("database: connection [%s]: %w", cfg.Name, err)
	}
	return SessionConnector(base, func(ctx context.Context, conn driver.Conn) error {
		version := cfg.String("version")
		if version == "" && cfg.Driver == "mysql" && cfg.Has("strict") && !cfg.Has("modes") {
			v, err := queryDriverString(ctx, conn, "select version()")
			if err != nil {
				return err
			}
			version = v
		}
		setup := statementSetup(mysqlSession(cfg, version))
		if setup == nil { // no session settings configured
			return nil
		}
		return setup(ctx, conn)
	}), nil
}

// mysqlConfig builds the driver configuration for one host.
func mysqlConfig(cfg ConnectionConfig, host string) (*mysql.Config, error) {
	mc := mysql.NewConfig()
	mc.User = cfg.Username
	mc.Passwd = cfg.Password
	mc.DBName = cfg.Database
	mc.ParseTime = true
	if cfg.Socket != "" {
		mc.Net = "unix"
		mc.Addr = cfg.Socket
	} else {
		if host == "" {
			host = "127.0.0.1"
		}
		port := cfg.Port
		if port == 0 {
			port = 3306
		}
		mc.Net = "tcp"
		mc.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if v, ok := toInt(cfg.Options["connect_timeout"]); ok {
		mc.Timeout = time.Duration(v) * time.Second
	}
	if b, ok := toBool(cfg.Options["multi_statements"]); ok {
		mc.MultiStatements = b
	}
	if v := cfg.String("tls"); v != "" {
		mc.TLSConfig = v
	}
	if cfg.Has("ssl_ca") || cfg.Has("ssl_cert") {
		t, err := mysqlTLS(cfg)
		if err != nil {
			return nil, err
		}
		mc.TLS = t
	}
	return mc, nil
}

func mysqlTLS(cfg ConnectionConfig) (*tls.Config, error) {
	t := &tls.Config{MinVersion: tls.VersionTLS12}
	if v, ok := toBool(cfg.Options["ssl_verify_server_cert"]); ok && !v {
		t.InsecureSkipVerify = true //nolint:gosec // opt-in, mirrors the PDO option
	}
	if ca := cfg.String("ssl_ca"); ca != "" {
		pem, err := os.ReadFile(ca) //nolint:gosec // path comes from configuration
		if err != nil {
			return nil, fmt.Errorf("database: connection [%s]: ssl_ca: %w", cfg.Name, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("database: connection [%s]: ssl_ca holds no certificate", cfg.Name)
		}
		t.RootCAs = pool
	}
	if cert := cfg.String("ssl_cert"); cert != "" {
		pair, err := tls.LoadX509KeyPair(cert, cfg.String("ssl_key"))
		if err != nil {
			return nil, fmt.Errorf("database: connection [%s]: ssl_cert: %w", cfg.Name, err)
		}
		t.Certificates = []tls.Certificate{pair}
	}
	return t, nil
}

// mysqlSession returns the statements run on every new connection. version
// is the server version, used to pick the strict sql_mode.
func mysqlSession(cfg ConnectionConfig, version string) []string {
	var out []string
	if v := cfg.String("isolation_level"); v != "" {
		out = append(out, "SET SESSION TRANSACTION ISOLATION LEVEL "+v+";")
	}
	var parts []string
	if cs := cfg.String("charset"); cs != "" {
		if co := cfg.String("collation"); co != "" {
			parts = append(parts, fmt.Sprintf("NAMES '%s' COLLATE '%s'", cs, co))
		} else {
			parts = append(parts, fmt.Sprintf("NAMES '%s'", cs))
		}
	}
	if tz := cfg.String("timezone"); tz != "" {
		parts = append(parts, fmt.Sprintf("time_zone='%s'", tz))
	}
	if mode, ok := mysqlSQLMode(cfg, version); ok {
		parts = append(parts, fmt.Sprintf("SESSION sql_mode='%s'", mode))
	}
	if len(parts) > 0 {
		out = append(out, "SET "+strings.Join(parts, ", ")+";")
	}
	return out
}

func mysqlSQLMode(cfg ConnectionConfig, version string) (string, bool) {
	if cfg.Has("modes") {
		modes, _ := toStrings(cfg.Options["modes"])
		return strings.Join(modes, ","), true
	}
	if !cfg.Has("strict") {
		return "", false
	}
	if strict, _ := toBool(cfg.Options["strict"]); !strict {
		return "NO_ENGINE_SUBSTITUTION", true
	}
	if cfg.Driver == "mariadb" || versionAtLeast(version, 8, 0, 11) {
		return mysqlStrictModes, true
	}
	return mysqlStrictModesLegacy, true
}

// versionAtLeast compares the leading numeric parts of a server version
// such as "8.0.36-log" or "11.4.2-MariaDB".
func versionAtLeast(version string, want ...int) bool {
	parts := strings.FieldsFunc(version, func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	for i, w := range want {
		if i >= len(parts) {
			return false
		}
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return false
		}
		if n != w {
			return n > w
		}
	}
	return true
}
