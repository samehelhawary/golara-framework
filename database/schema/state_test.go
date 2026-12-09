package schema

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// fakeRunner records the processes it runs and answers from a script.
type fakeRunner struct {
	runs []Process
	// optionFiles holds the --defaults-extra-file contents seen per run.
	optionFiles []string
	// answer returns the output and error of a run (nil: no output).
	answer func(p Process) ([]byte, error)
}

func (f *fakeRunner) Run(_ context.Context, p Process, stderr io.Writer) ([]byte, error) {
	if len(p.Args) > 0 {
		if file, ok := strings.CutPrefix(p.Args[0], "--defaults-extra-file="); ok {
			b, _ := os.ReadFile(file)
			f.optionFiles = append(f.optionFiles, string(b))
			p.Args = p.Args[1:] // keep the golden strings free of temp paths
		}
	}
	f.runs = append(f.runs, p)
	if stderr != nil {
		_, _ = io.WriteString(stderr, "progress from "+p.Name+"\n")
	}
	if f.answer == nil {
		return nil, nil
	}
	out, err := f.answer(p)
	if err == nil && p.Stdout != "" {
		flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if p.Append {
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		file, ferr := os.OpenFile(p.Stdout, flags, 0o644)
		if ferr != nil {
			return nil, ferr
		}
		_, _ = file.Write(out)
		_ = file.Close()
		return nil, nil
	}
	return out, err
}

func stateConn(t *testing.T, raw map[string]any) *database.Connection {
	t.Helper()
	cfg, err := database.ParseConnectionConfig(raw["driver"].(string), raw)
	if err != nil {
		t.Fatal(err)
	}
	return database.NewConnection(cfg, nil, nil)
}

func mustState(t *testing.T, conn *database.Connection, opts StateOptions) State {
	t.Helper()
	s, err := StateFor(conn, opts)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStateFor(t *testing.T) {
	for _, d := range []string{"pgsql", "mysql", "mariadb", "sqlite"} {
		s := mustState(t, noDBConn(d, "", nil), StateOptions{})
		if s == nil {
			t.Errorf("%s: no state", d)
		}
	}
	if _, err := StateFor(noDBConn("sqlsrv", "", nil), StateOptions{}); err == nil ||
		!strings.Contains(err.Error(), `no schema state for driver "sqlsrv"`) {
		t.Errorf("sqlsrv = %v", err)
	}
	s := mustState(t, noDBConn("sqlite", "", nil), StateOptions{}).(SQLiteSchemaState)
	if s.opts.MigrationTable != "migrations" {
		t.Errorf("default migration table = %q", s.opts.MigrationTable)
	}
}

// Source: DatabaseMySqlSchemaStateTest::testConnectionString and
// DatabaseMariaDbSchemaStateTest::testConnectionString
func TestMySQLConnectionArgs(t *testing.T) {
	cases := []struct {
		name          string
		cfg           map[string]any
		mysql, maria  []string
		socket, sslCA string
	}{
		{
			name:  "default",
			cfg:   map[string]any{"username": "root", "host": "127.0.0.1", "database": "forge"},
			mysql: []string{"--user=root", "--host=127.0.0.1", "--port="},
		},
		{
			name:  "ssl_ca",
			cfg:   map[string]any{"username": "root", "database": "forge", "ssl_ca": "ssl.ca"},
			mysql: []string{"--user=root", "--host=", "--port=", "--ssl-ca=ssl.ca"},
		},
		{
			name: "ssl_cert_and_key",
			cfg: map[string]any{"username": "root", "database": "forge", "ssl_ca": "ssl.ca",
				"ssl_cert": "/path/to/client-cert.pem", "ssl_key": "/path/to/client-key.pem"},
			mysql: []string{"--user=root", "--host=", "--port=", "--ssl-ca=ssl.ca",
				"--ssl-cert=/path/to/client-cert.pem", "--ssl-key=/path/to/client-key.pem"},
		},
		{
			name:  "no_ssl",
			cfg:   map[string]any{"username": "root", "database": "forge", "ssl_verify_server_cert": false},
			mysql: []string{"--user=root", "--host=", "--port=", "--ssl-mode=DISABLED"},
			maria: []string{"--user=root", "--host=", "--port=", "--ssl=off"},
		},
		{
			name:  "unix socket",
			cfg:   map[string]any{"username": "root", "database": "forge", "unix_socket": "/tmp/mysql.sock"},
			mysql: []string{"--user=root", "--socket=/tmp/mysql.sock"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.cfg["driver"] = "mysql"
			cfg := stateConn(t, tc.cfg).Config()
			got := MySQLSchemaState{}.ConnectionArgs(cfg, ClientVersion{Version: "8.0.0"})
			if !slices.Equal(got, tc.mysql) {
				t.Errorf("mysql = %q, want %q", got, tc.mysql)
			}
			want := tc.maria
			if want == nil {
				want = tc.mysql
			}
			got = MySQLSchemaState{MariaDB: true}.ConnectionArgs(cfg, ClientVersion{Version: "11.8.3", MariaDB: true})
			if !slices.Equal(got, want) {
				t.Errorf("mariadb = %q, want %q", got, want)
			}
		})
	}
	old := MySQLSchemaState{}.ConnectionArgs(stateConn(t, map[string]any{"driver": "mysql", "ssl_verify_server_cert": false}).Config(), ClientVersion{Version: "5.7.10"})
	if old[len(old)-1] != "--ssl=off" {
		t.Errorf("old client = %q", old)
	}
}

// Source: DatabaseMySqlSchemaStateTest::testExecuteDumpProcessForDepth
func TestMySQLDumpRetriesAndDepth(t *testing.T) {
	r := &fakeRunner{answer: func(Process) ([]byte, error) { return nil, errors.New("unknown variable 'column-statistics=0'") }}
	s := MySQLSchemaState{baseState: baseState{StateOptions{Runner: r}}}
	if _, err := s.executeDump(context.Background(), Process{Name: "mysqldump"}, "", 31); !errors.Is(err, ErrDumpDepth) {
		t.Fatalf("depth = %v", err)
	}
	if _, err := s.executeDump(context.Background(), Process{Name: "mysqldump", Args: []string{"--column-statistics=0"}}, "", 0); !errors.Is(err, ErrDumpDepth) {
		t.Fatalf("endless retry = %v", err)
	}

	calls := 0
	r.answer = func(p Process) ([]byte, error) {
		calls++
		switch {
		case slices.Contains(p.Args, "--column-statistics=0"):
			return nil, errors.New("mysqldump: unknown variable 'column-statistics=0'")
		case slices.Contains(p.Args, "--set-gtid-purged=OFF"):
			return nil, errors.New("mysqldump: unknown option '--set-gtid-purged'")
		}
		return []byte("ok"), nil
	}
	out, err := s.executeDump(context.Background(), Process{Name: "mysqldump", Args: []string{"--column-statistics=0", "--set-gtid-purged=OFF", "db"}}, "", 0)
	if err != nil || string(out) != "ok" || calls != 3 {
		t.Fatalf("retries: %q %v after %d calls", out, err, calls)
	}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("access denied") }
	if _, err := s.executeDump(context.Background(), Process{Name: "mysqldump"}, "", 0); err == nil || err.Error() != "access denied" {
		t.Errorf("other error = %v", err)
	}
}

func TestMySQLProcesses(t *testing.T) {
	cfg := stateConn(t, map[string]any{"driver": "mysql", "host": "db", "port": 3306, "username": "u", "password": "p", "database": "app"}).Config()
	s := MySQLSchemaState{}
	v := ClientVersion{Version: "8.0.0"}
	if got := s.BaseDumpProcess(cfg, v).String(); got != "mysqldump --user=u --host=db --port=3306 --no-tablespaces --skip-add-locks --skip-comments --skip-set-charset --tz-utc --column-statistics=0 --set-gtid-purged=OFF app" {
		t.Errorf("mysql dump = %s", got)
	}
	if got := s.LoadProcess(cfg, "schema.sql", v).String(); got != "mysql --user=u --host=db --port=3306 --database=app < schema.sql" {
		t.Errorf("mysql load = %s", got)
	}
	m := MySQLSchemaState{MariaDB: true}
	if got := m.BaseDumpProcess(cfg, v).String(); got != "mariadb-dump --user=u --host=db --port=3306 --no-tablespaces --skip-add-locks --skip-comments --skip-set-charset --tz-utc app" {
		t.Errorf("mariadb dump = %s", got)
	}
	if got := m.LoadProcess(cfg, "schema.sql", v).String(); got != "mariadb --user=u --host=db --port=3306 --database=app < schema.sql" {
		t.Errorf("mariadb load = %s", got)
	}
}

func TestMySQLDetectClientVersion(t *testing.T) {
	r := &fakeRunner{}
	s := MySQLSchemaState{baseState: baseState{StateOptions{Runner: r}}}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("not found") }
	if v := s.DetectClientVersion(context.Background()); v != (ClientVersion{Version: "8.0.0"}) {
		t.Errorf("fallback = %+v", v)
	}
	r.answer = func(Process) ([]byte, error) {
		return []byte("mysql  Ver 15.1 Distrib 10.11.6-MariaDB, for debian-linux-gnu"), nil
	}
	if v := s.DetectClientVersion(context.Background()); v != (ClientVersion{Version: "10.11.6", MariaDB: true}) {
		t.Errorf("mariadb client = %+v", v)
	}
	m := MySQLSchemaState{baseState: baseState{StateOptions{Runner: r}}, MariaDB: true}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("nope") }
	if v := m.DetectClientVersion(context.Background()); v != (ClientVersion{Version: "10.5.2", MariaDB: true}) {
		t.Errorf("mariadb fallback = %+v", v)
	}
	if r.runs[len(r.runs)-1].String() != "mariadb --version" {
		t.Errorf("ran %s", r.runs[len(r.runs)-1])
	}
}

// Source: DatabasePostgresSchemaStateTest::testBaseVariablesUseConfiguredConnectionByDefault
// and ::testBaseVariablesDoNotExportEmptySslMode
func TestPostgresVariables(t *testing.T) {
	cfg := stateConn(t, map[string]any{"driver": "pgsql", "host": "pooler-host", "port": "6432", "username": "root",
		"password": "secret", "database": "laravel", "sslmode": "prefer"}).Config()
	s := PostgresSchemaState{}
	if got := s.Variables(cfg); len(got) != 2 || got["PGPASSWORD"] != "secret" || got["PGSSLMODE"] != "prefer" {
		t.Errorf("variables = %v", got)
	}
	delete(cfg.Options, "sslmode")
	if got := s.Variables(cfg); len(got) != 1 || got["PGPASSWORD"] != "secret" {
		t.Errorf("without sslmode = %v", got)
	}
	if got := s.dumpProcess(cfg, "--schema-only").String(); got != "pg_dump --no-owner --no-acl --host=pooler-host --port=6432 --username=root --dbname=laravel --schema-only" {
		t.Errorf("dump = %s", got)
	}
	if got := s.LoadProcess(cfg, "dump.sql").String(); got != "psql --file=dump.sql --host=pooler-host --port=6432 --username=root --dbname=laravel" {
		t.Errorf("load sql = %s", got)
	}
	if got := s.LoadProcess(cfg, "dump.pgdump").String(); got != "pg_restore --no-owner --no-acl --clean --if-exists --host=pooler-host --port=6432 --username=root --dbname=laravel dump.pgdump" {
		t.Errorf("load archive = %s", got)
	}
}

func TestPostgresDumpAndLoadWithoutMigrationTable(t *testing.T) {
	r := &fakeRunner{answer: func(Process) ([]byte, error) { return []byte("CREATE TABLE x ();\n"), nil }}
	conn := stateConn(t, map[string]any{"driver": "pgsql", "host": "h", "username": "u", "password": "pw", "database": "d"})
	path := filepath.Join(t.TempDir(), "schema.sql")
	var out bytes.Buffer
	s := mustState(t, conn, StateOptions{WithoutMigrationData: true, Runner: r, Output: &out})
	if err := s.Dump(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "CREATE TABLE x ();\n" {
		t.Errorf("file = %q", got)
	}
	if len(r.runs) != 1 || r.runs[0].String() != "pg_dump --no-owner --no-acl --host=h --port= --username=u --dbname=d --schema-only > "+path ||
		r.runs[0].Env["PGPASSWORD"] != "pw" || out.String() != "progress from pg_dump\n" {
		t.Errorf("runs = %v, output %q", r.runs, out.String())
	}
	if err := s.Load(context.Background(), conn, path); err != nil || r.runs[1].Name != "psql" {
		t.Errorf("load = %v, %v", err, r.runs)
	}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("pg_dump: connection refused") }
	if err := s.Dump(context.Background(), conn, path); err == nil {
		t.Error("dump error swallowed")
	}
}

func TestProcessString(t *testing.T) {
	cases := map[string]Process{
		"sqlite3 db .schema":      {Name: "sqlite3", Args: []string{"db", ".schema"}},
		"sqlite3 db < in.sql":     {Name: "sqlite3", Args: []string{"db"}, Stdin: "in.sql"},
		"pg_dump > out.sql":       {Name: "pg_dump", Stdout: "out.sql"},
		"pg_dump -t m >> out.sql": {Name: "pg_dump", Args: []string{"-t", "m"}, Stdout: "out.sql", Append: true},
	}
	for want, p := range cases {
		if got := p.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}

func TestExecRunner(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "out.txt")
	ctx := context.Background()
	r := ExecRunner{Binaries: map[string]string{"gotool": gobin}}
	var stderr bytes.Buffer

	got, err := r.Run(ctx, Process{Name: "gotool", Args: []string{"env", "GOOS"}, Env: map[string]string{"GOOS": "plan9", "GOARCH": "amd64"}}, &stderr)
	if err != nil || strings.TrimSpace(string(got)) != "plan9" {
		t.Fatalf("captured = %q, %v", got, err)
	}
	for _, app := range []bool{false, true, true} {
		if _, err := r.Run(ctx, Process{Name: "gotool", Args: []string{"env", "GOOS"}, Stdout: out, Append: app}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(out); strings.Count(string(b), "\n") != 3 {
		t.Errorf("append = %q", b)
	}
	in := filepath.Join(dir, "in.txt")
	_ = os.WriteFile(in, []byte("ignored"), 0o644)
	if _, err := r.Run(ctx, Process{Name: "gotool", Args: []string{"version"}, Stdin: in}, nil); err != nil {
		t.Errorf("stdin: %v", err)
	}
	_, err = r.Run(ctx, Process{Name: "gotool", Args: []string{"no-such-command"}}, &stderr)
	var pe *ProcessError
	if !errors.As(err, &pe) || !strings.Contains(err.Error(), `the command "gotool" failed`) || pe.Stderr == "" || errors.Unwrap(err) == nil {
		t.Errorf("failure = %v", err)
	}
	if _, err := r.Run(ctx, Process{Name: "golara-no-such-tool"}, nil); !errNotFound(err) {
		t.Errorf("missing tool = %v", err)
	}
	if _, err := r.Run(ctx, Process{Name: "gotool", Stdin: filepath.Join(dir, "missing")}, nil); err == nil {
		t.Error("missing stdin file")
	}
	if _, err := r.Run(ctx, Process{Name: "gotool", Stdout: filepath.Join(dir, "no", "dir", "x")}, nil); err == nil {
		t.Error("bad stdout path")
	}
}

func TestSQLLiteral(t *testing.T) {
	for v, want := range map[any]string{nil: "NULL", int64(3): "3", 1.5: "1.5", true: "1", false: "0", "it's": "'it''s'"} {
		if got := sqlLiteral(v); got != want {
			t.Errorf("sqlLiteral(%v) = %s", v, got)
		}
	}
	if sqlLiteral([]byte("a'b")) != "'a''b'" || asString([]byte("x")) != "x" || asString(nil) != "" || asString(int64(2)) != "2" {
		t.Error("bytes")
	}
}

func TestMySQLDumpStripsAutoIncrementAndLoads(t *testing.T) {
	conn := stateConn(t, map[string]any{"driver": "mysql", "host": "h", "username": "u", "password": "p", "database": "d"})
	path := filepath.Join(t.TempDir(), "schema.sql")
	r := &fakeRunner{answer: func(p Process) ([]byte, error) {
		if p.Name == "mysql" {
			return []byte("mysql  Ver 8.4.0 for Linux"), nil
		}
		for _, a := range p.Args {
			if file, ok := strings.CutPrefix(a, "--result-file="); ok {
				return nil, os.WriteFile(file, []byte("CREATE TABLE `users` (\n  `id` bigint\n) ENGINE=InnoDB AUTO_INCREMENT=42 DEFAULT CHARSET=utf8mb4;\n"), 0o644)
			}
		}
		return nil, nil
	}}
	s := mustState(t, conn, StateOptions{WithoutMigrationData: true, Runner: r})
	if err := s.Dump(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "CREATE TABLE `users` (\n  `id` bigint\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;\n" {
		t.Errorf("dump = %q", got)
	}
	want := "mysqldump --user=u --host=h --port= --no-tablespaces --skip-add-locks --skip-comments --skip-set-charset --tz-utc --column-statistics=0 --set-gtid-purged=OFF d --routines --result-file=" + path + " --no-data"
	if r.runs[1].String() != want {
		t.Errorf("dump ran %s", r.runs[1])
	}
	if err := s.Load(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if last := r.runs[len(r.runs)-1]; last.String() != "mysql --user=u --host=h --port= --database=d < "+path {
		t.Errorf("load ran %s", last)
	}
	r.answer = func(Process) ([]byte, error) { return nil, errors.New("denied") }
	if err := s.Dump(context.Background(), conn, path); err == nil {
		t.Error("dump error swallowed")
	}
	if err := s.Dump(context.Background(), conn, filepath.Join(t.TempDir(), "never-written.sql")); err == nil {
		t.Error("missing result file accepted")
	}
}

func TestMySQLPasswordGoesInAnOptionFile(t *testing.T) {
	for pw, want := range map[string]string{
		"":                  "[client]\npassword=\"\"\n",
		"secret":            "[client]\npassword=\"secret\"\n",
		`p"a\s#s w'rd`:      "[client]\npassword=\"p\\\"a\\\\s#s w'rd\"\n",
		"line\nbreak\t\r\b": "[client]\npassword=\"line\\nbreak\\t\\r\\b\"\n",
	} {
		if got := OptionFile(pw); got != want {
			t.Errorf("OptionFile(%q) = %q, want %q", pw, got, want)
		}
	}

	var seen []string
	r := &fakeRunner{answer: func(p Process) ([]byte, error) {
		seen = append(seen, strings.Join(p.Args, " "))
		return nil, nil
	}}
	conn := stateConn(t, map[string]any{"driver": "mariadb", "host": "h", "username": "u", "password": "s3cret", "database": "d"})
	path := filepath.Join(t.TempDir(), "schema.sql")
	_ = os.WriteFile(path, nil, 0o644)
	s := mustState(t, conn, StateOptions{Runner: r})
	if err := s.Load(context.Background(), conn, path); err != nil {
		t.Fatal(err)
	}
	if len(r.optionFiles) != 1 || r.optionFiles[0] != "[client]\npassword=\"s3cret\"\n" {
		t.Errorf("option files = %q", r.optionFiles)
	}
	for _, args := range seen {
		if strings.Contains(args, "s3cret") {
			t.Errorf("password on the command line: %s", args)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "golara-mysql-*.cnf"))
	for _, m := range matches {
		if b, _ := os.ReadFile(m); strings.Contains(string(b), "s3cret") {
			t.Errorf("option file %s left behind", m)
		}
	}
}
