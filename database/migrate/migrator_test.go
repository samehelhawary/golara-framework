package migrate

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func TestMigrate(t *testing.T) {
	// Source: MigratorTest::testMigrate
	m, db, out := newMigrator(t, peopleRegistry())
	ran, err := m.Run(context.Background(), RunOptions{})
	mustNil(t, err)
	eq(t, len(ran), 4)
	wantLines(t, out,
		"info: Running migrations.",
		"task: 2014_10_12_000000_create_people_table DONE",
		"task: 2015_10_04_000000_modify_people_table DONE",
		"task: 2016_10_04_000000_modify_people_table DONE",
		"task: 2017_10_04_000000_add_age_to_people SKIPPED",
	)
	s := schemaOf(t, db)
	eq(t, hasTable(t, s, "people"), true)
	eq(t, hasColumn(t, s, "people", "first_name"), true)
	eq(t, hasColumn(t, s, "people", "last_name"), true)
	eq(t, hasColumn(t, s, "people", "age"), false)
	// The skipped migration is not recorded.
	got, err := m.Repository().GetRan(context.Background())
	mustNil(t, err)
	eqSlice(t, got, []string{"2014_10_12_000000_create_people_table", "2015_10_04_000000_modify_people_table", "2016_10_04_000000_modify_people_table"})
}

func TestMigrateWithoutOutput(t *testing.T) {
	// Source: MigratorTest::testMigrateWithoutOutput
	m, db, _ := newMigrator(t, peopleRegistry())
	m.SetOutput(nil)
	_, err := m.Run(context.Background(), RunOptions{})
	mustNil(t, err)
	s := schemaOf(t, db)
	eq(t, hasColumn(t, s, "people", "last_name"), true)
	eq(t, hasColumn(t, s, "people", "age"), false)
}

func TestWithSkippedMigrations(t *testing.T) {
	// Source: MigratorTest::testWithSkippedMigrations
	m, db, _ := newMigrator(t, peopleRegistry())
	ctx := context.Background()
	m.WithoutMigrations("2015_10_04_000000_modify_people_table.php", "2016_10_04_000000_modify_people_table")
	_, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	s := schemaOf(t, db)
	eq(t, hasTable(t, s, "people"), true)
	eq(t, hasColumn(t, s, "people", "first_name"), false)
	eq(t, hasColumn(t, s, "people", "last_name"), false)

	m.WithoutMigrations()
	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	eq(t, hasColumn(t, s, "people", "first_name"), true)
	eq(t, hasColumn(t, s, "people", "last_name"), true)
}

func TestShouldSkip(t *testing.T) {
	// Source: MigratorTest::testShouldSkip
	reg := peopleRegistry()
	m, _, _ := newMigrator(t, reg)
	ctx := context.Background()
	first, _ := reg.Get("2014_10_12_000000_create_people_table")
	age, _ := reg.Get("2017_10_04_000000_add_age_to_people")
	skip, err := m.ShouldSkip(ctx, first)
	mustNil(t, err)
	eq(t, skip, false)
	skip, err = m.ShouldSkip(ctx, age)
	mustNil(t, err)
	eq(t, skip, true)
}

func TestRollback(t *testing.T) {
	// Source: MigratorTest::testRollback
	m, db, out := newMigrator(t, peopleRegistry())
	ctx := context.Background()
	conn, _ := db.Connection()
	mustNil(t, conn.Statement(ctx, "CREATE TABLE people(id INT, first_name VARCHAR, last_name VARCHAR);"))
	repo := m.Repository()
	mustNil(t, repo.Log(ctx, "2014_10_12_000000_create_people_table", 1))
	mustNil(t, repo.Log(ctx, "2015_10_04_000000_modify_people_table", 1))
	mustNil(t, repo.Log(ctx, "2016_10_04_000000_modify_people_table", 1))

	rolled, err := m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	eq(t, len(rolled), 3)
	wantLines(t, out,
		"info: Rolling back migrations.",
		"task: 2016_10_04_000000_modify_people_table DONE",
		"task: 2015_10_04_000000_modify_people_table DONE",
		"task: 2014_10_12_000000_create_people_table DONE",
	)
	eq(t, hasTable(t, schemaOf(t, db), "people"), false)
}

func TestMigrateWithVerboseOutput(t *testing.T) {
	// Source: MigratorTest::testMigrateWithVerboseOutput
	m, db, out := newMigrator(t, peopleRegistry())
	out.verbose = true
	m.Listen(func(_ context.Context, e Event) {
		if e.Kind == MigrationStarted {
			out.lines = append(out.lines, "Output from "+e.Migration)
		}
	})
	_, err := m.Run(context.Background(), RunOptions{})
	mustNil(t, err)
	got := out.String()
	if !regexp.MustCompile(`detail: 2014_10_12_000000_create_people_table \| <fg=yellow;options=bold>RUNNING</>\nOutput from 2014_10_12_000000_create_people_table\ndetail: 2014_10_12_000000_create_people_table \| <fg=gray>\S+ms</> <fg=green;options=bold>DONE</>`).MatchString(got) {
		t.Errorf("verbose output:\n%s", got)
	}
	if !strings.Contains(got, "task: 2017_10_04_000000_add_age_to_people SKIPPED") || strings.Contains(got, "2017_10_04_000000_add_age_to_people | <fg=yellow;options=bold>RUNNING") {
		t.Errorf("skipped migration output:\n%s", got)
	}
	eq(t, hasColumn(t, schemaOf(t, db), "people", "last_name"), true)
}

func TestMigrateWithVerboseOutputWhenMigrationFails(t *testing.T) {
	// Source: MigratorTest::testMigrateWithVerboseOutputWhenMigrationFails
	reg := NewRegistry()
	reg.Register("2014_10_14_000000_failing_migration", func(context.Context, *schema.Builder) error {
		return errors.New("Jack ruined this migration")
	}, nil)
	m, _, out := newMigrator(t, reg)
	out.verbose = true
	var failed Event
	m.Listen(func(_ context.Context, e Event) {
		if e.Kind == MigrationFailed {
			failed = e
		}
	})
	_, err := m.Run(context.Background(), RunOptions{})
	if err == nil || err.Error() != "Jack ruined this migration" {
		t.Fatalf("err = %v", err)
	}
	if !regexp.MustCompile(`detail: 2014_10_14_000000_failing_migration \| <fg=yellow;options=bold>RUNNING</>\ndetail: 2014_10_14_000000_failing_migration \| <fg=gray>\S+</> <fg=red;options=bold>FAIL</>`).MatchString(out.String()) {
		t.Errorf("output:\n%s", out)
	}
	eq(t, failed.Migration, "2014_10_14_000000_failing_migration")
	eq(t, failed.Method, "up")
	ran, _ := m.Repository().GetRan(context.Background())
	eq(t, len(ran), 0)
}

func TestRollbackWithVerboseOutput(t *testing.T) {
	// Source: MigratorTest::testRollbackWithVerboseOutput
	m, db, out := newMigrator(t, peopleRegistry())
	ctx := context.Background()
	conn, _ := db.Connection()
	mustNil(t, conn.Statement(ctx, "CREATE TABLE people(id INT, first_name VARCHAR, last_name VARCHAR);"))
	mustNil(t, m.Repository().Log(ctx, "2014_10_12_000000_create_people_table", 1))
	out.verbose = true
	m.Listen(func(_ context.Context, e Event) {
		if e.Kind == MigrationStarted {
			out.lines = append(out.lines, "Output from "+e.Migration)
		}
	})
	_, err := m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	if !regexp.MustCompile(`RUNNING</>\nOutput from 2014_10_12_000000_create_people_table\ndetail: 2014_10_12_000000_create_people_table \| <fg=gray>\S+</> <fg=green;options=bold>DONE</>`).MatchString(out.String()) {
		t.Errorf("output:\n%s", out)
	}
	eq(t, hasTable(t, schemaOf(t, db), "people"), false)
}

func TestPretendMigrate(t *testing.T) {
	// Source: MigratorTest::testPretendMigrate
	m, db, out := newMigrator(t, peopleRegistry())
	_, err := m.Run(context.Background(), RunOptions{Pretend: true})
	mustNil(t, err)
	got := out.String()
	for _, want := range []string{
		"info: Running migrations.",
		"detail: 2014_10_12_000000_create_people_table | ",
		`bullet: create table "people" ("id" integer primary key autoincrement not null, "name" varchar not null, "email" varchar not null, "password" varchar not null, "remember_token" varchar, "created_at" datetime, "updated_at" datetime)`,
		`bullet: create unique index "people_email_unique" on "people" ("email")`,
		"detail: 2015_10_04_000000_modify_people_table | ",
		`bullet: alter table "people" add column "first_name" varchar`,
		"detail: 2016_10_04_000000_modify_people_table | ",
		`bullet: alter table "people" add column "last_name" varchar`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	eq(t, hasTable(t, schemaOf(t, db), "people"), false)
	ran, _ := m.Repository().GetRan(context.Background())
	eq(t, len(ran), 0)
}

func TestPretendRollback(t *testing.T) {
	// Source: DatabaseMigrationRollbackCommandTest::testRollbackCommandCanBePretended
	m, db, out := newMigrator(t, peopleRegistry())
	ctx := context.Background()
	_, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	out.lines = nil
	_, err = m.Rollback(ctx, RollbackOptions{Pretend: true, Step: 1})
	mustNil(t, err)
	wantLines(t, out,
		"info: Rolling back migrations.",
		"detail: 2016_10_04_000000_modify_people_table | ",
		`bullet: alter table "people" drop column "last_name"`,
	)
	eq(t, hasColumn(t, schemaOf(t, db), "people", "last_name"), true)
}

func TestBasicMigrationOfSingleFolder(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testBasicMigrationOfSingleFolder
	m, db, _ := newMigrator(t, usersRegistry())
	ctx := context.Background()
	ran, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	s := schemaOf(t, db)
	eq(t, hasTable(t, s, "users"), true)
	eq(t, hasTable(t, s, "password_resets"), true)
	eq(t, strings.Contains(ran[0], "users"), true)
	eq(t, strings.Contains(ran[1], "password_resets"), true)
}

// usersRegistry is the source framework's tests/Database/migrations/one.
func usersRegistry() *Registry {
	r := NewRegistry()
	r.Register("2016_01_01_000000_create_users_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "users", func(t *schema.Blueprint) {
			t.Increments("id")
			t.String("email").Unique()
		})
	}, func(ctx context.Context, s *schema.Builder) error { return s.Drop(ctx, "users") })
	r.Register("2016_01_01_100000_create_password_resets_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "password_resets", func(t *schema.Blueprint) {
			t.String("email").Index()
			t.String("token").Index()
		})
	}, func(ctx context.Context, s *schema.Builder) error { return s.Drop(ctx, "password_resets") })
	return r
}

// flightsRegistry is the source framework's tests/Database/migrations/two.
func addFlights(r *Registry) *Registry {
	r.Register("2016_01_01_200000_create_flights_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "flights", func(t *schema.Blueprint) {
			t.Increments("id")
			t.String("name")
		})
	}, func(ctx context.Context, s *schema.Builder) error { return s.Drop(ctx, "flights") },
		Path("/app/database/migrations/two/2016_01_01_200000_create_flights_table.go"))
	return r
}

func TestMigrationsCanEachDefineConnection(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testMigrationsCanEachDefineConnection
	reg := NewRegistry()
	reg.Register("2016_01_01_000000_create_users_table", func(ctx context.Context, s *schema.Builder) error {
		if database.ConnectionName(ctx) != "other" {
			t.Errorf("ctx connection = %q", database.ConnectionName(ctx))
		}
		return s.Create(ctx, "users", func(t *schema.Blueprint) { t.Increments("id") })
	}, nil, Connection("other"))
	m, db, _ := newMigrator(t, reg)
	_, err := m.Run(context.Background(), RunOptions{})
	mustNil(t, err)
	eq(t, hasTable(t, schemaOf(t, db), "users"), false)
	eq(t, hasTable(t, schemaOf(t, db, "other"), "users"), true)
	// The migration is recorded on the migrator's connection.
	ran, _ := m.Repository().GetRan(context.Background())
	eq(t, len(ran), 1)
}

func TestMigrationsDefaultConnectionCanBeChanged(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testMigrationsDefaultConnectionCanBeChanged
	m, db, _ := newMigrator(t, usersRegistry())
	ctx := context.Background()
	err := m.UsingConnection("other", func() error {
		_, err := m.Run(ctx, RunOptions{})
		return err
	})
	// The other connection has no migrations table yet.
	if err == nil {
		t.Fatal("expected a missing migrations table error")
	}
	other := m.Repository()
	other.SetSource("other")
	mustNil(t, other.CreateRepository(ctx))
	other.SetSource("")
	mustNil(t, m.UsingConnection("other", func() error {
		_, err := m.Run(ctx, RunOptions{})
		return err
	}))
	eq(t, hasTable(t, schemaOf(t, db), "users"), false)
	eq(t, hasTable(t, schemaOf(t, db, "other"), "users"), true)
	// Source: testConnectionPriorToMigrationIsNotChangedAfterMigration
	eq(t, m.Connection(), "")
	eq(t, m.Repository().Source(), "")
}

func TestMigrationsCanBeRolledBackAndReset(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testMigrationsCanBeRolledBack,
	// testMigrationsCanBeResetUsingAnString, testMigrationsCanBeResetUsingAnArray
	m, db, _ := newMigrator(t, usersRegistry())
	ctx := context.Background()
	_, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	s := schemaOf(t, db)
	rolled, err := m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	eq(t, hasTable(t, s, "users"), false)
	eq(t, hasTable(t, s, "password_resets"), false)
	eq(t, strings.Contains(rolled[0], "password_resets"), true)
	eq(t, strings.Contains(rolled[1], "users"), true)

	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	rolled, err = m.Reset(ctx, ResetOptions{})
	mustNil(t, err)
	eq(t, hasTable(t, s, "users"), false)
	eqSlice(t, rolled, []string{"2016_01_01_100000_create_password_resets_table", "2016_01_01_000000_create_users_table"})
}

func TestNothingToDo(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testNoErrorIsThrownWhenNoOutstandingMigrationsExist,
	// testNoErrorIsThrownWhenNothingToRollback
	m, _, out := newMigrator(t, usersRegistry())
	ctx := context.Background()
	var kinds []EventKind
	m.Listen(func(_ context.Context, e Event) { kinds = append(kinds, e.Kind) })
	_, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	out.lines = nil
	kinds = nil
	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	_, err = m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	_, err = m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	rolled, err := m.Reset(ctx, ResetOptions{})
	mustNil(t, err)
	eq(t, len(rolled), 0)
	got := out.String()
	for _, want := range []string{"info: Nothing to migrate", "info: Nothing to rollback."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	eq(t, kinds[0], NoPendingMigrations)
	eq(t, kinds[len(kinds)-1], NoPendingMigrations)
}

func TestMigrationsAcrossMultiplePaths(t *testing.T) {
	// Source: DatabaseMigratorIntegrationTest::testMigrationsCanRunAcrossMultiplePaths,
	// testMigrationsCanBeRolledBackAcrossMultiplePaths, testMigrationsCanBeResetAcrossMultiplePaths,
	// testMigrationsCanBeProperlySortedAcrossMultiplePaths
	reg := addFlights(usersRegistry())
	m, db, _ := newMigrator(t, reg)
	ctx := context.Background()
	s := schemaOf(t, db)

	// Only the "two" directory.
	ran, err := m.Run(ctx, RunOptions{Paths: []string{"database/migrations/two"}})
	mustNil(t, err)
	eqSlice(t, ran, []string{"2016_01_01_200000_create_flights_table"})
	eq(t, hasTable(t, s, "users"), false)

	ran, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	eqSlice(t, ran, []string{"2016_01_01_000000_create_users_table", "2016_01_01_100000_create_password_resets_table"})

	// Rolling back only knows the selected migrations.
	out := &recorder{}
	m.SetOutput(out)
	rolled, err := m.Rollback(ctx, RollbackOptions{Paths: []string{"two"}})
	mustNil(t, err)
	eqSlice(t, rolled, nil)
	if !strings.Contains(out.String(), "2016_01_01_100000_create_password_resets_table | <fg=yellow;options=bold>Migration not found</>") {
		t.Errorf("output: %s", out)
	}
	rolled, err = m.Reset(ctx, ResetOptions{})
	mustNil(t, err)
	eqSlice(t, rolled, []string{"2016_01_01_100000_create_password_resets_table", "2016_01_01_000000_create_users_table", "2016_01_01_200000_create_flights_table"})
	eq(t, hasTable(t, s, "flights"), false)
}

func TestStepAndBatches(t *testing.T) {
	// Source: DatabaseMigrationMigrateCommandTest::testStepMayBeSet,
	// DatabaseMigrationRollbackCommandTest::testRollbackCommandCallsMigratorWithStepOption
	m, db, _ := newMigrator(t, addFlights(usersRegistry()))
	ctx := context.Background()
	_, err := m.Run(ctx, RunOptions{Step: true})
	mustNil(t, err)
	batches, err := m.Repository().GetMigrationBatches(ctx)
	mustNil(t, err)
	eq(t, batches["2016_01_01_000000_create_users_table"], 1)
	eq(t, batches["2016_01_01_100000_create_password_resets_table"], 2)
	eq(t, batches["2016_01_01_200000_create_flights_table"], 3)

	rolled, err := m.Rollback(ctx, RollbackOptions{Step: 2})
	mustNil(t, err)
	eqSlice(t, rolled, []string{"2016_01_01_200000_create_flights_table", "2016_01_01_100000_create_password_resets_table"})
	s := schemaOf(t, db)
	eq(t, hasTable(t, s, "users"), true)

	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	rolled, err = m.Rollback(ctx, RollbackOptions{Batch: 1})
	mustNil(t, err)
	eqSlice(t, rolled, []string{"2016_01_01_000000_create_users_table"})
	eq(t, hasTable(t, s, "users"), false)
	eq(t, hasTable(t, s, "flights"), true)
}

func TestStatus(t *testing.T) {
	// Source: StatusCommandTest::testMigrationsThatShouldNotRunAreReportedAsSkipped,
	// testSkippedMigrationsAreNotConsideredPending
	m, _, _ := newMigrator(t, peopleRegistry())
	ctx := context.Background()
	_, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	st, err := m.Status(ctx)
	mustNil(t, err)
	eq(t, len(st), 4)
	eq(t, st[0].Ran, true)
	eq(t, st[0].Batch, 1)
	eq(t, st[3].Skipped, true)
	eq(t, st[3].Pending, false)
}

func TestStatusShouldRunIsNotEvaluatedAfterPending(t *testing.T) {
	// Source: StatusCommandTest::testShouldRunIsNotEvaluatedAfterThePendingMigrationsItMayDependOn
	reg := NewRegistry()
	reg.Register("2024_01_01_000000_create_airlines_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "airlines", func(t *schema.Blueprint) { t.ID() })
	}, nil, ShouldRun(func(context.Context, *schema.Builder) bool { return false }))
	reg.Register("2024_01_02_000000_create_flights_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Create(ctx, "flights", func(t *schema.Blueprint) { t.ID() })
	}, nil)
	evaluated := false
	reg.Register("2024_01_03_000000_add_name_to_flights_table", func(ctx context.Context, s *schema.Builder) error {
		return s.Table(ctx, "flights", func(t *schema.Blueprint) { t.String("name").Nullable() })
	}, nil, ShouldRun(func(ctx context.Context, s *schema.Builder) bool {
		evaluated = true
		ok, _ := s.HasTable(ctx, "flights")
		return ok
	}))
	m, db, _ := newMigrator(t, reg)
	ctx := context.Background()
	st, err := m.Status(ctx)
	mustNil(t, err)
	eq(t, st[0].Skipped, true)
	eq(t, st[1].Pending, true)
	eq(t, st[2].Pending, true)
	eq(t, evaluated, false)

	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	s := schemaOf(t, db)
	eq(t, hasTable(t, s, "airlines"), false)
	eq(t, hasColumn(t, s, "flights", "name"), true)
}

func TestEvents(t *testing.T) {
	m, _, _ := newMigrator(t, usersRegistry())
	ctx := context.Background()
	var seen []string
	m.Listen(func(_ context.Context, e Event) {
		seen = append(seen, map[EventKind]string{
			MigrationsStarted: "started", MigrationsEnded: "ended",
			MigrationStarted: "start", MigrationEnded: "end",
		}[e.Kind]+":"+e.Method+":"+e.Migration)
		if e.Kind == MigrationEnded && e.Duration < 0 {
			t.Error("MigrationEnded without a duration")
		}
	})
	_, err := m.Run(ctx, RunOptions{Step: true})
	mustNil(t, err)
	eqSlice(t, seen, []string{
		"started:up:",
		"start:up:2016_01_01_000000_create_users_table", "end:up:2016_01_01_000000_create_users_table",
		"start:up:2016_01_01_100000_create_password_resets_table", "end:up:2016_01_01_100000_create_password_resets_table",
		"ended:up:",
	})
}

func TestNilStepsAndHasRun(t *testing.T) {
	reg := NewRegistry()
	reg.Register("2020_01_01_000000_noop", nil, nil)
	m, _, _ := newMigrator(t, reg)
	ctx := context.Background()
	hasRun, err := m.HasRunAnyMigrations(ctx)
	mustNil(t, err)
	eq(t, hasRun, false)
	_, err = m.Run(ctx, RunOptions{})
	mustNil(t, err)
	hasRun, err = m.HasRunAnyMigrations(ctx)
	mustNil(t, err)
	eq(t, hasRun, true)
	q, err := m.Queries(ctx, reg.Migrations()[0], "down")
	mustNil(t, err)
	eq(t, len(q), 0)
	_, err = m.Rollback(ctx, RollbackOptions{})
	mustNil(t, err)
	mustNil(t, m.DeleteRepository(ctx))
	exists, err := m.RepositoryExists(ctx)
	mustNil(t, err)
	eq(t, exists, false)
	eq(t, m.Registry(), reg)
}

func TestUnknownConnection(t *testing.T) {
	reg := NewRegistry()
	reg.Register("2020_01_01_000000_elsewhere", func(context.Context, *schema.Builder) error { return nil }, nil, Connection("missing"))
	reg.Register("2019_01_01_000001_should", nil, nil, Connection("missing"), ShouldRun(func(context.Context, *schema.Builder) bool { return true }))
	m, _, _ := newMigrator(t, reg)
	ctx := context.Background()
	if _, err := m.Run(ctx, RunOptions{}); err == nil {
		t.Error("Run on a missing connection succeeded")
	}
	if _, err := m.Run(ctx, RunOptions{Pretend: true}); err == nil {
		t.Error("pretend on a missing connection succeeded")
	}
	if _, err := m.ShouldSkip(ctx, reg.Migrations()[0]); err == nil {
		t.Error("ShouldSkip on a missing connection succeeded")
	}
	if _, err := m.Status(ctx); err == nil {
		t.Error("Status on a missing connection succeeded")
	}
}

func TestRepositoryErrors(t *testing.T) {
	db := testDB(t)
	m := New(NewRegistry(), NewRepository(db, "missing_table"), db)
	ctx := context.Background()
	if _, err := m.Run(ctx, RunOptions{}); err == nil {
		t.Error("Run without a migrations table succeeded")
	}
	if _, err := m.Rollback(ctx, RollbackOptions{}); err == nil {
		t.Error("Rollback without a migrations table succeeded")
	}
	if _, err := m.Reset(ctx, ResetOptions{}); err == nil {
		t.Error("Reset without a migrations table succeeded")
	}
	if _, err := m.Status(ctx); err == nil {
		t.Error("Status without a migrations table succeeded")
	}
	if _, err := m.HasRunAnyMigrations(ctx); err != nil {
		t.Error(err)
	}
	if err := m.RunPending(ctx, NewRegistry().Migrations(), RunOptions{}); err != nil {
		t.Error(err)
	}
	reg := usersRegistry()
	if err := m.RunPending(ctx, reg.Migrations(), RunOptions{}); err == nil {
		t.Error("RunPending without a migrations table succeeded")
	}
	m.SetConnection("nope")
	if _, err := m.RepositoryExists(ctx); err == nil {
		t.Error("RepositoryExists on an unknown connection succeeded")
	}
}
