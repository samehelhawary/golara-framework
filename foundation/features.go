package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/feature"
	"github.com/samehelhawary/golara-framework/katana"
)

// Features returns the application's feature flags manager. Define
// features on it from a service provider (or with feature.Define, as it
// is the package default):
//
//	app.Features().Define("new-dashboard", feature.Func(func(ctx context.Context, u *models.User) bool {
//		return u.IsAdmin
//	}))
func (a *App) Features() *feature.Manager { return a.features }

// defaultFeaturesConfig is the configuration of the feature flags. The
// default store is "array", as the application skeleton has no features
// table; FEATURE_STORE=database stores the values in it once
// make:features-table's migration ran.
func defaultFeaturesConfig(e *env.Env) map[string]any {
	return map[string]any{
		"default": e.String("FEATURE_STORE", "array"),
		"stores": map[string]any{
			"array": map[string]any{"driver": "array"},
			"database": map[string]any{
				"driver":     "database",
				"connection": e.String("DB_FEATURE_CONNECTION", ""),
				"table":      e.String("DB_FEATURE_TABLE", "features"),
			},
		},
	}
}

// featureStore builds the store the "features" configuration selects.
func (a *App) featureStore() (feature.Store, error) {
	name := config.Get(a.config, "features.default", "array")
	cfg, _ := a.config.Lookup("features.stores." + name)
	store, _ := cfg.(map[string]any)
	if store == nil {
		return nil, fmt.Errorf("foundation: feature store %q is not configured", name)
	}
	str := func(k string) string { s, _ := store[k].(string); return s }
	switch str("driver") {
	case "array":
		return feature.NewMemory(), nil
	case "database":
		return feature.NewDatabase(a.db, feature.DatabaseOptions{Connection: str("connection"), Table: str("table")}), nil
	default:
		return nil, fmt.Errorf("foundation: feature store %q: unknown driver %q", name, str("driver"))
	}
}

// registerFeatures builds the feature manager and makes it the package
// default: its checks are for the gate's user, report errors to the
// handler and dispatch their events on the application's dispatcher.
func (a *App) registerFeatures() error {
	store, err := a.featureStore()
	if err != nil {
		return err
	}
	m := feature.New(store).
		ResolveScopeUsing(func(ctx context.Context) (any, error) { return viewGate(ctx).User(ctx) }).
		ReportErrorsUsing(a.handler.Report).
		SetEvents(a.events)
	a.features = m
	container.Instance(a.container, m)
	feature.SetDefault(m)
	return nil
}

// Views answer @feature and @featureany with the manager of their render
// context's application, else the default one.
func init() { katana.SetFeatures(viewFeatures{}) }

type viewFeatures struct{}

func (viewFeatures) Value(ctx context.Context, name string) (any, error) {
	m := feature.Default()
	if a := FromContext(ctx); a != nil && a.features != nil {
		m = a.features
	}
	v, err := m.Value(ctx, name)
	if err != nil {
		if a := FromContext(ctx); a != nil {
			a.handler.Report(ctx, err)
		}
	}
	return v, err
}

func featureCommands(a *App) []console.Command {
	return []console.Command{&featurePurgeCommand{app: a}, &makeFeaturesTableCommand{app: a}}
}

// featurePurgeCommand removes stored feature values, so each scope
// resolves them again.
type featurePurgeCommand struct{ app *App }

func (*featurePurgeCommand) Signature() string {
	return `feature:purge
		{features?* : The features to purge (all when none is named)}
		{--except=* : The features to keep}
		{--except-registered : Keep the features the application defines}`
}

func (*featurePurgeCommand) Description() string { return "Purge features from storage" }

func (c *featurePurgeCommand) Handle(ctx context.Context, io *console.IO) error {
	m := c.app.features
	names := io.ArgumentArray("features")
	except := io.OptionArray("except")
	if io.OptionBool("except-registered") {
		except = append(except, m.Defined()...)
	}
	if len(except) > 0 {
		if len(names) == 0 {
			stored, err := m.Stored(ctx)
			if err != nil {
				return console.Fail("%s", err.Error())
			}
			names = stored
		}
		names = slices.DeleteFunc(names, func(n string) bool { return slices.Contains(except, n) })
		if len(names) == 0 {
			io.Components().Info("No features to purge from storage.")
			return nil
		}
	}
	if err := m.Purge(ctx, names...); err != nil {
		return console.Fail("%s", err.Error())
	}
	if len(names) == 0 {
		io.Components().Info("All features successfully purged from storage.")
	} else {
		io.Components().Info(fmt.Sprintf("[%s] successfully purged from storage.", strings.Join(names, "], [")))
	}
	return nil
}

// featuresTableStub is the migration of the features table of the
// database feature store.
const featuresTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "{{ table }}", func(t *schema.Blueprint) {
				t.ID()
				t.String("name")
				t.String("scope")
				t.Text("value")
				t.Timestamps()
				t.Unique([]string{"name", "scope"})
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

// makeFeaturesTableCommand writes the migration of the features table
// (alias features:table), named by the database store's configuration.
type makeFeaturesTableCommand struct{ app *App }

func (*makeFeaturesTableCommand) Signature() string { return "make:features-table" }

func (*makeFeaturesTableCommand) Description() string {
	return "Create a migration for the features database table"
}

func (*makeFeaturesTableCommand) Aliases() []string { return []string{"features:table"} }

func (c *makeFeaturesTableCommand) Handle(_ context.Context, io *console.IO) error {
	table := config.Get(c.app.config, "features.stores.database.table", "features")
	if table == "" {
		table = "features"
	}
	dir := c.app.DatabasePath("migrations")
	if matches, _ := filepath.Glob(filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")); len(matches) > 0 {
		io.Components().Error("Migration already exists.")
		return console.Exit(1)
	}
	stubs, err := os.MkdirTemp("", "golara-features-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(featuresTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
