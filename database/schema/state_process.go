package schema

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// Process is one run of a database command-line tool. The source
// framework builds shell command lines with "${:VAR}" placeholders; Golara
// runs the tool directly with its arguments, so nothing is interpreted by a
// shell, and does the source's "<", ">" and ">>" redirections itself.
type Process struct {
	// Name is the tool ("pg_dump", "mysql"...), before Binaries overrides.
	Name string
	// Args are the arguments, with every value already substituted.
	Args []string
	// Env holds the variables added to the environment (PGPASSWORD...).
	Env map[string]string
	// Stdin is a file fed to the tool's standard input ("<"), or "".
	Stdin string
	// Stdout is a file the standard output is written to (">"), or ""
	// to capture it.
	Stdout string
	// Append appends to Stdout instead of truncating it (">>").
	Append bool
}

// String renders the process as a command line, for messages and tests.
// Environment values are not shown.
func (p Process) String() string {
	var b strings.Builder
	b.WriteString(p.Name)
	for _, a := range p.Args {
		b.WriteByte(' ')
		b.WriteString(a)
	}
	switch {
	case p.Stdin != "":
		b.WriteString(" < " + p.Stdin)
	case p.Stdout != "" && p.Append:
		b.WriteString(" >> " + p.Stdout)
	case p.Stdout != "":
		b.WriteString(" > " + p.Stdout)
	}
	return b.String()
}

// ProcessRunner runs a Process. It returns the captured standard output
// (empty when Process.Stdout is set) and writes the tool's standard error
// to stderr. A failure's error message includes the standard error.
type ProcessRunner interface {
	Run(ctx context.Context, p Process, stderr io.Writer) ([]byte, error)
}

// ExecRunner runs processes with os/exec. Binaries maps tool names to
// paths; other tools are looked up on PATH.
type ExecRunner struct{ Binaries map[string]string }

// Run implements ProcessRunner.
func (r ExecRunner) Run(ctx context.Context, p Process, stderr io.Writer) ([]byte, error) {
	name := p.Name
	if bin := r.Binaries[name]; bin != "" {
		name = bin
	}
	cmd := exec.CommandContext(ctx, name, p.Args...)
	if len(p.Env) > 0 {
		env := os.Environ()
		keys := make([]string, 0, len(p.Env))
		for k := range p.Env {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			env = append(env, k+"="+p.Env[k])
		}
		cmd.Env = env
	}
	if p.Stdin != "" {
		in, err := os.Open(p.Stdin)
		if err != nil {
			return nil, err
		}
		defer in.Close()
		cmd.Stdin = in
	}
	var out bytes.Buffer
	if p.Stdout != "" {
		flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if p.Append {
			flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		f, err := os.OpenFile(p.Stdout, flags, 0o644)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		cmd.Stdout = f
	} else {
		cmd.Stdout = &out
	}
	var errBuf bytes.Buffer
	if stderr != nil {
		cmd.Stderr = io.MultiWriter(&errBuf, stderr)
	} else {
		cmd.Stderr = &errBuf
	}
	if err := cmd.Run(); err != nil {
		return nil, &ProcessError{Process: p, Err: err, Stderr: strings.TrimSpace(errBuf.String())}
	}
	return out.Bytes(), nil
}

// ProcessError is a failed tool run, the source framework's
// ProcessFailedException.
type ProcessError struct {
	Process Process
	Err     error
	Stderr  string
}

func (e *ProcessError) Error() string {
	msg := fmt.Sprintf("schema: the command %q failed: %v", e.Process.Name, e.Err)
	if e.Stderr != "" {
		msg += ": " + e.Stderr
	}
	return msg
}

func (e *ProcessError) Unwrap() error { return e.Err }

// baseState holds what every driver's State shares.
type baseState struct{ opts StateOptions }

func (s baseState) runner() ProcessRunner {
	if s.opts.Runner != nil {
		return s.opts.Runner
	}
	return ExecRunner{Binaries: s.opts.Binaries}
}

func (s baseState) run(ctx context.Context, p Process) ([]byte, error) {
	return s.runner().Run(ctx, p, s.opts.Output)
}

// hasMigrationTable reports whether the migrations table rows should be
// dumped: a table is configured and exists.
func (s baseState) hasMigrationTable(ctx context.Context, conn *database.Connection) (bool, error) {
	if s.opts.WithoutMigrationData || s.opts.MigrationTable == "" {
		return false, nil
	}
	return For(conn).HasTable(ctx, s.opts.MigrationTable)
}

// migrationTable is the prefixed migrations table.
func (s baseState) migrationTable(conn *database.Connection) string {
	return conn.TablePrefix() + s.opts.MigrationTable
}

// firstHost returns the first configured host, or "".
func firstHost(cfg database.ConnectionConfig) string {
	if len(cfg.Hosts) > 0 {
		return cfg.Hosts[0]
	}
	return ""
}

// portString returns the configured port, or "" when none is set.
func portString(cfg database.ConnectionConfig) string {
	if cfg.Port == 0 {
		return ""
	}
	return fmt.Sprint(cfg.Port)
}

// errNotFound reports whether err is a missing executable.
func errNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}

// appendFile appends data to the file at path.
func appendFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// sqlLiteral renders a scanned value for a SQL dump.
func sqlLiteral(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64:
		return fmt.Sprint(x)
	case float64:
		return fmt.Sprint(x)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case []byte:
		return "'" + strings.ReplaceAll(string(x), "'", "''") + "'"
	case sql.RawBytes:
		return "'" + strings.ReplaceAll(string(x), "'", "''") + "'"
	default:
		return "'" + strings.ReplaceAll(fmt.Sprint(x), "'", "''") + "'"
	}
}
