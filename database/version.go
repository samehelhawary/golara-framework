package database

import (
	"context"
	"time"
)

// versionQueries are the statements that return the server version, by
// driver.
var versionQueries = map[string]string{
	"mysql":   "select version()",
	"mariadb": "select version()",
	"pgsql":   "show server_version",
	"sqlite":  "select sqlite_version()",
	"sqlsrv":  "select cast(serverproperty('ProductVersion') as varchar(128))",
}

// ServerVersion returns the database server version ("8.4.3",
// "11.8.2-MariaDB", "17.2"), the source framework's getServerVersion. It
// is read once from the write pool and cached; "" when it cannot be read
// (the connection fails, or the driver is unknown). It does not go
// through the query log or listeners. The MySQL grammar uses it to pick
// the group limit form of MySQL before 8.0.11.
func (c *Connection) ServerVersion() string {
	if v := c.version.Load(); v != nil {
		return *v
	}
	v := c.readServerVersion()
	if v != "" {
		c.version.Store(&v)
	}
	return v
}

func (c *Connection) readServerVersion() string {
	q, ok := versionQueries[c.driver]
	if !ok {
		return ""
	}
	w, err := c.Writer()
	if err != nil || w == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var v string
	if err := w.QueryRowContext(sqlContext(ctx), q).Scan(&v); err != nil {
		return ""
	}
	return v
}
