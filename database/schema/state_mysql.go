package schema

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

func init() {
	RegisterState("mysql", func(opts StateOptions) State { return mysqlSchemaState{baseState: baseState{opts}} })
	RegisterState("mariadb", func(opts StateOptions) State { return mysqlSchemaState{baseState: baseState{opts}, MariaDB: true} })
}

// ErrDumpDepth is returned when a mysqldump run keeps failing on options
// the server does not know, the source framework's "Dump execution
// exceeded maximum depth of 30.".
var ErrDumpDepth = errors.New("schema: dump execution exceeded maximum depth of 30")

// ClientVersion is the version of the mysql or mariadb client.
type ClientVersion struct {
	Version string
	MariaDB bool
}

// mysqlSchemaState dumps with mysqldump (mariadb-dump) and loads with mysql
// (mariadb), the source framework's MySqlSchemaState and
// MariaDbSchemaState.
type mysqlSchemaState struct {
	baseState
	// MariaDB uses the mariadb-dump and mariadb clients.
	MariaDB bool
}

var autoIncrementRe = regexp.MustCompile(`(?i)\s+AUTO_INCREMENT=[0-9]+`)

// Dump writes the schema (without AUTO_INCREMENT counters), then the
// migrations table rows, to path.
func (s mysqlSchemaState) Dump(ctx context.Context, conn *database.Connection, path string) error {
	cfg := conn.Config()
	version := s.DetectClientVersion(ctx)
	p := s.BaseDumpProcess(cfg, version)
	p.Args = append(p.Args, "--routines", "--result-file="+path, "--no-data")
	if _, err := s.executeDump(ctx, p, cfg.Password, 0); err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, autoIncrementRe.ReplaceAll(raw, nil), 0o644); err != nil {
		return err
	}
	has, err := s.hasMigrationTable(ctx, conn)
	if err != nil || !has {
		return err
	}
	data := s.BaseDumpProcess(cfg, version)
	data.Args = append(data.Args, s.migrationTable(conn),
		"--no-create-info", "--skip-extended-insert", "--skip-routines", "--compact", "--complete-insert")
	out, err := s.executeDump(ctx, data, cfg.Password, 0)
	if err != nil {
		return err
	}
	return appendFile(path, out)
}

// Load feeds the dump at path to the mysql (mariadb) client.
func (s mysqlSchemaState) Load(ctx context.Context, conn *database.Connection, path string) error {
	cfg := conn.Config()
	_, err := s.runWithPassword(ctx, s.LoadProcess(cfg, path, s.DetectClientVersion(ctx)), cfg.Password)
	return err
}

// LoadProcess returns the process Load runs.
func (s mysqlSchemaState) LoadProcess(cfg database.ConnectionConfig, path string, v ClientVersion) Process {
	name := "mysql"
	if s.MariaDB {
		name = "mariadb"
	}
	args := append(s.ConnectionArgs(cfg, v), "--database="+cfg.Database)
	return Process{Name: name, Args: args, Stdin: path}
}

// BaseDumpProcess is the source's baseDumpCommand: the dump tool with the
// connection and the options every dump uses, ending with the database.
func (s mysqlSchemaState) BaseDumpProcess(cfg database.ConnectionConfig, v ClientVersion) Process {
	name := "mysqldump"
	if s.MariaDB {
		name = "mariadb-dump"
	}
	args := append(s.ConnectionArgs(cfg, v),
		"--no-tablespaces", "--skip-add-locks", "--skip-comments", "--skip-set-charset", "--tz-utc")
	if !s.MariaDB {
		args = append(args, "--column-statistics=0", "--set-gtid-purged=OFF")
	}
	return Process{Name: name, Args: append(args, cfg.Database)}
}

// ConnectionArgs is the source's connectionString: the user, the socket
// or host and port, and the SSL options. Unlike the source, the password is
// not an argument (where any user could read it from the process list): each
// run passes it in a temporary option file, see runWithPassword.
func (s mysqlSchemaState) ConnectionArgs(cfg database.ConnectionConfig, v ClientVersion) []string {
	args := []string{"--user=" + cfg.Username}
	if cfg.Socket != "" {
		args = append(args, "--socket="+cfg.Socket)
	} else {
		args = append(args, "--host="+firstHost(cfg), "--port="+portString(cfg))
	}
	if ca := cfg.String("ssl_ca"); ca != "" {
		args = append(args, "--ssl-ca="+ca)
	}
	if cert := cfg.String("ssl_cert"); cert != "" {
		args = append(args, "--ssl-cert="+cert)
	}
	if key := cfg.String("ssl_key"); key != "" {
		args = append(args, "--ssl-key="+key)
	}
	if verify, ok := cfg.Options["ssl_verify_server_cert"].(bool); ok && !verify {
		if !v.MariaDB && compareVersions(v.Version, "5.7.11") >= 0 {
			args = append(args, "--ssl-mode=DISABLED")
		} else {
			args = append(args, "--ssl=off")
		}
	}
	return args
}

var versionRe = regexp.MustCompile(`(\d+\.\d+\.\d+)`)

// DetectClientVersion runs "mysql --version" ("mariadb --version"). It
// falls back to 8.0.0 (MySQL) or 10.5.2 (MariaDB) when that fails.
func (s mysqlSchemaState) DetectClientVersion(ctx context.Context) ClientVersion {
	v := ClientVersion{Version: "8.0.0"}
	name := "mysql"
	if s.MariaDB {
		v, name = ClientVersion{Version: "10.5.2", MariaDB: true}, "mariadb"
	}
	out, err := s.runner().Run(ctx, Process{Name: name, Args: []string{"--version"}}, nil)
	if err != nil {
		return v
	}
	if m := versionRe.FindSubmatch(out); m != nil {
		v.Version = string(m[1])
	}
	if !s.MariaDB {
		v.MariaDB = strings.Contains(strings.ToLower(string(out)), "mariadb")
	}
	return v
}

// executeDump runs a dump, dropping --column-statistics=0 or
// --set-gtid-purged=OFF and retrying when the tool rejects them.
func (s mysqlSchemaState) executeDump(ctx context.Context, p Process, password string, depth int) ([]byte, error) {
	if depth > 30 {
		return nil, ErrDumpDepth
	}
	out, err := s.runWithPassword(ctx, p, password)
	if err == nil {
		return out, nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "column-statistics") || strings.Contains(msg, "column_statistics"):
		p.Args = slices.DeleteFunc(slices.Clone(p.Args), func(a string) bool { return a == "--column-statistics=0" })
	case strings.Contains(msg, "set-gtid-purged"):
		p.Args = slices.DeleteFunc(slices.Clone(p.Args), func(a string) bool { return a == "--set-gtid-purged=OFF" })
	default:
		return nil, err
	}
	return s.executeDump(ctx, p, password, depth+1)
}

// runWithPassword runs p with the password in a temporary option file
// (mode 0600, removed afterwards) passed as the first argument,
// --defaults-extra-file, as the MySQL and MariaDB clients require.
func (s mysqlSchemaState) runWithPassword(ctx context.Context, p Process, password string) ([]byte, error) {
	f, err := os.CreateTemp("", "golara-mysql-*.cnf")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		_ = f.Close()
		return nil, err
	}
	if _, err := f.WriteString(OptionFile(password)); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	p.Args = append([]string{"--defaults-extra-file=" + f.Name()}, p.Args...)
	return s.run(ctx, p)
}

// OptionFile returns a MySQL option file setting the client password. The
// value is double-quoted with the option-file escapes (\\, \", \n, \r,
// \t, \b), so any password round-trips, including "#", quotes and spaces.
func OptionFile(password string) string {
	return "[client]\npassword=\"" + optionEscaper.Replace(password) + "\"\n"
}

var optionEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "\b", `\b`)
