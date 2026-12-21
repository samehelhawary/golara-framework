package migrate

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/support/str"
)

//go:embed stubs/*.stub
var stubs embed.FS

// StubFS returns the built-in migration stubs (migration.stub,
// migration.create.stub and migration.update.stub), for stub:publish.
func StubFS() fs.FS {
	sub, err := fs.Sub(stubs, "stubs")
	if err != nil {
		panic(err) // the embedded directory always exists
	}
	return sub
}

// Creator writes new migration files, the source framework's
// MigrationCreator. The files are Go source registering the migration from
// an init function (see the package documentation).
type Creator struct {
	// CustomStubPath is a directory whose migration.stub,
	// migration.create.stub and migration.update.stub replace the built-in
	// stubs when present.
	CustomStubPath string
	// Now returns the time used for the date prefix: the application's
	// clock, in its timezone. nil is the current time in UTC, the default
	// timezone; never the machine's local time, or migrations made on a
	// laptop and in a container would sort in the wrong order.
	Now func() time.Time

	postCreate []func(table, path string)
}

// AfterCreate registers a callback run after a migration file is written.
func (c *Creator) AfterCreate(fn func(table, path string)) {
	c.postCreate = append(c.postCreate, fn)
}

// CreateOptions choose the stub Creator.Create writes.
type CreateOptions struct {
	// Table is the table the migration is for; empty writes the blank
	// stub.
	Table string
	// Create picks the create-table stub instead of the update stub.
	Create bool
}

// Create writes the migration name (snake case, such as
// "create_posts_table") into dir and returns the file's path. A non-empty
// opts.Table picks the create stub (opts.Create is true) or the update
// stub; otherwise the blank stub is used. The file is named with the
// "Y_m_d_His" date prefix, moved forward a second at a time while another
// migration in dir already uses it, so migrations created in the same
// second keep their order.
func (c *Creator) Create(name, dir string, opts CreateOptions) (string, error) {
	table, create := opts.Table, opts.Create
	if err := c.ensureMigrationDoesntAlreadyExist(name, dir); err != nil {
		return "", err
	}
	stub, err := c.stub(table, create)
	if err != nil {
		return "", err
	}
	prefix := c.datePrefix(dir)
	path := filepath.Join(dir, prefix+"_"+name+".go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(populateStub(stub, prefix+"_"+name, table)), 0o644); err != nil {
		return "", err
	}
	for _, fn := range c.postCreate {
		fn(table, path)
	}
	return path, nil
}

var datePrefixed = regexp.MustCompile(`^\d{4}_\d{2}_\d{2}_\d{6}_(.+)\.go$`)

// ensureMigrationDoesntAlreadyExist fails when dir already has a migration
// with the same name, the equivalent of the source framework's class name
// check.
func (c *Creator) ensureMigrationDoesntAlreadyExist(name, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil //nolint:nilerr // a missing directory has no migrations
	}
	for _, e := range entries {
		if m := datePrefixed.FindStringSubmatch(e.Name()); m != nil && m[1] == name {
			return fmt.Errorf("A %s class already exists.", str.Studly(name)) //nolint:revive,staticcheck // the source framework's message
		}
	}
	return nil
}

func (c *Creator) stub(table string, create bool) (string, error) {
	file := "migration.stub"
	switch {
	case table == "":
	case create:
		file = "migration.create.stub"
	default:
		file = "migration.update.stub"
	}
	if c.CustomStubPath != "" {
		if b, err := os.ReadFile(filepath.Join(c.CustomStubPath, file)); err == nil {
			return string(b), nil
		}
	}
	b, err := stubs.ReadFile("stubs/" + file)
	return string(b), err
}

// populateStub fills the migration name and table placeholders.
func populateStub(stub, migration, table string) string {
	stub = strings.NewReplacer("{{ migration }}", migration, "{{migration}}", migration).Replace(stub)
	if table != "" {
		stub = strings.NewReplacer("DummyTable", table, "{{ table }}", table, "{{table}}", table).Replace(stub)
	}
	return stub
}

func (c *Creator) datePrefix(dir string) string {
	now := func() time.Time { return time.Now().UTC() }
	if c.Now != nil {
		now = c.Now
	}
	date := now()
	for {
		prefix := date.Format("2006_01_02_150405")
		if matches, _ := filepath.Glob(filepath.Join(dir, prefix+"_*.go")); len(matches) == 0 {
			return prefix
		}
		date = date.Add(time.Second)
	}
}

var (
	createPatterns = []*regexp.Regexp{
		regexp.MustCompile(`^create_(\w+)_table$`),
		regexp.MustCompile(`^create_(\w+)$`),
	}
	changePatterns = []*regexp.Regexp{
		regexp.MustCompile(`.+_(to|from|in)_(\w+)_table$`),
		regexp.MustCompile(`.+_(to|from|in)_(\w+)$`),
	}
)

// GuessTable guesses the table of a migration name and whether the
// migration creates it, the source framework's TableGuesser: a name like
// "create_users_table" creates "users", and one like
// "add_votes_to_users_table" changes "users". ok is false when no pattern
// matches.
func GuessTable(migration string) (table string, create, ok bool) {
	for _, p := range createPatterns {
		if m := p.FindStringSubmatch(migration); m != nil {
			return m[1], true, true
		}
	}
	for _, p := range changePatterns {
		if m := p.FindStringSubmatch(migration); m != nil {
			return m[2], false, true
		}
	}
	return "", false, false
}

// SnakeName normalizes a migration name given on the command line to snake
// case, as make:migration does.
func SnakeName(name string) string { return str.Snake(strings.TrimSpace(name)) }
