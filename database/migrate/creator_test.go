package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var fixedNow = func() time.Time { return time.Date(2026, 12, 9, 13, 4, 5, 0, time.UTC) }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBasicCreateMethodStoresMigrationFile(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testBasicCreateMethodStoresMigrationFile
	dir := t.TempDir()
	c := &Creator{Now: fixedNow}
	p, err := c.Create("create_bar", dir, CreateOptions{})
	mustNil(t, err)
	eq(t, p, filepath.Join(dir, "2026_12_09_130405_create_bar.go"))
	want := `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("2026_12_09_130405_create_bar",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return nil
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return nil
		},
	)
}
`
	eq(t, readFile(t, p), want)
}

func TestBasicCreateMethodCallsPostCreateHooks(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testBasicCreateMethodCallsPostCreateHooks
	dir := t.TempDir()
	c := &Creator{Now: fixedNow}
	var gotTable, gotPath string
	c.AfterCreate(func(table, path string) { gotTable, gotPath = table, path })
	p, err := c.Create("create_bar", dir, CreateOptions{Table: "baz"})
	mustNil(t, err)
	eq(t, gotTable, "baz")
	eq(t, gotPath, p)
}

func TestTableUpdateMigrationStoresMigrationFile(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testTableUpdateMigrationStoresMigrationFile
	dir := t.TempDir()
	p, err := (&Creator{Now: fixedNow}).Create("create_bar", dir, CreateOptions{Table: "baz"})
	mustNil(t, err)
	got := readFile(t, p)
	if !strings.Contains(got, `return s.Table(ctx, "baz", func(t *schema.Blueprint) {`) || strings.Contains(got, "{{") {
		t.Errorf("update stub:\n%s", got)
	}
	eq(t, strings.Count(got, `s.Table(ctx, "baz"`), 2)
}

func TestTableCreationMigrationStoresMigrationFile(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testTableCreationMigrationStoresMigrationFile
	dir := t.TempDir()
	p, err := (&Creator{Now: fixedNow}).Create("create_bar", dir, CreateOptions{Table: "baz", Create: true})
	mustNil(t, err)
	want := `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("2026_12_09_130405_create_bar",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "baz", func(t *schema.Blueprint) {
				t.ID()
				t.Timestamps()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "baz")
		},
	)
}
`
	eq(t, readFile(t, p), want)
}

func TestTableUpdateMigrationWontCreateDuplicateClass(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testTableUpdateMigrationWontCreateDuplicateClass
	dir := t.TempDir()
	c := &Creator{Now: fixedNow}
	_, err := c.Create("migration_creator_fake_migration", dir, CreateOptions{})
	mustNil(t, err)
	_, err = c.Create("migration_creator_fake_migration", dir, CreateOptions{})
	if err == nil || err.Error() != "A MigrationCreatorFakeMigration class already exists." {
		t.Errorf("err = %v", err)
	}
}

func TestMigrationsCreatedWithinTheSameSecondHaveIncreasingDatePrefixes(t *testing.T) {
	// Source: DatabaseMigrationCreatorTest::testMigrationsCreatedWithinTheSameSecondHaveIncreasingDatePrefixes
	dir := t.TempDir()
	c := &Creator{Now: fixedNow}
	a, err := c.Create("first", dir, CreateOptions{})
	mustNil(t, err)
	b, err := c.Create("second", dir, CreateOptions{})
	mustNil(t, err)
	d, err := c.Create("third", dir, CreateOptions{})
	mustNil(t, err)
	eq(t, filepath.Base(a), "2026_12_09_130405_first.go")
	eq(t, filepath.Base(b), "2026_12_09_130406_second.go")
	eq(t, filepath.Base(d), "2026_12_09_130407_third.go")
}

func TestCustomStubsAndDefaults(t *testing.T) {
	dir := t.TempDir()
	stubs := t.TempDir()
	mustNil(t, os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte("// {{migration}} creates DummyTable / {{table}}\n"), 0o644))
	p, err := (&Creator{CustomStubPath: stubs, Now: fixedNow}).Create("create_users_table", filepath.Join(dir, "nested"), CreateOptions{Table: "users", Create: true})
	mustNil(t, err)
	eq(t, readFile(t, p), "// 2026_12_09_130405_create_users_table creates users / users\n")

	// Without Now, the current time is used.
	p, err = (&Creator{}).Create("x", dir, CreateOptions{})
	mustNil(t, err)
	if !strings.HasPrefix(filepath.Base(p), time.Now().Format("2006_")) {
		t.Errorf("path = %s", p)
	}

	// A file in place of the directory fails.
	file := filepath.Join(dir, "file")
	mustNil(t, os.WriteFile(file, nil, 0o644))
	if _, err := (&Creator{}).Create("y", filepath.Join(file, "sub"), CreateOptions{}); err == nil {
		t.Error("expected an error")
	}
}

func TestMigrationIsProperlyParsed(t *testing.T) {
	// Source: TableGuesserTest::testMigrationIsProperlyParsed,
	// testMigrationIsProperlyParsedWithoutTableSuffix
	for name, want := range map[string]struct {
		table  string
		create bool
	}{
		"create_users_table":                        {"users", true},
		"add_status_column_to_users_table":          {"users", false},
		"add_is_sent_to_crm_column_to_users_table":  {"users", false},
		"change_status_column_in_users_table":       {"users", false},
		"drop_status_column_from_users_table":       {"users", false},
		"create_users":                              {"users", true},
		"add_status_column_to_users":                {"users", false},
		"add_is_sent_to_crm_column_column_to_users": {"users", false},
		"change_status_column_in_users":             {"users", false},
		"drop_status_column_from_users":             {"users", false},
	} {
		table, create, ok := GuessTable(name)
		if !ok || table != want.table || create != want.create {
			t.Errorf("GuessTable(%q) = %q, %v, %v", name, table, create, ok)
		}
	}
	if _, _, ok := GuessTable("something_else"); ok {
		t.Error("guessed a table for something_else")
	}
}

func TestSnakeName(t *testing.T) {
	// Source: DatabaseMigrationMakeCommandTest::testBasicCreateGivesCreatorProperArgumentsWhenNameIsStudlyCase
	eq(t, SnakeName(" CreateFoo "), "create_foo")
	eq(t, SnakeName("create_foo"), "create_foo")
}

// Without a clock, migrations are dated in UTC, not in the machine's
// local time.
func TestCreatorDatesInUTCWithoutAClock(t *testing.T) {
	dir := t.TempDir()
	before := time.Now().UTC().Truncate(time.Second)
	p, err := (&Creator{}).Create("create_bar", dir, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC()
	at, err := time.ParseInLocation("2006_01_02_150405", filepath.Base(p)[:17], time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if at.Before(before) || at.After(after) {
		t.Errorf("dated %v, want between %v and %v", at, before, after)
	}
}
