package tinker_test

import (
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// tkUser is a model of the users table of newApp, written by hand as
// "golara gen models" would; its email is hidden.
type tkUser struct {
	strata.Model
	ID     int64
	Name   string
	Email  *string
	Active bool
}

func init() {
	strata.Register(&strata.Meta[*tkUser]{
		Name: "TinkerUser", Table: "users", PrimaryKey: "id", KeyType: strata.KeyInt, Incrementing: true,
		Columns: []string{"id", "name", "email", "active"},
		Hidden:  []string{"email"},
		Ptr: func(m *tkUser, i int) any {
			return [...]any{&m.ID, &m.Name, &m.Email, &m.Active}[i]
		},
		Value: func(m *tkUser, i int) any {
			return [...]any{m.ID, m.Name, m.Email, m.Active}[i]
		},
		Model: func(m *tkUser) *strata.Model { return &m.Model },
	})
	strata.MorphAlias[*tkUser]("tinker_user")
	// TinkerGhost's table does not exist.
	strata.Register(&strata.Meta[*tkGhost]{
		Name: "TinkerGhost", Table: "ghosts", PrimaryKey: "id", KeyType: strata.KeyInt, Incrementing: true,
		Columns: []string{"id"},
		Ptr:     func(m *tkGhost, _ int) any { return &m.ID },
		Value:   func(m *tkGhost, _ int) any { return m.ID },
		Model:   func(m *tkGhost) *strata.Model { return &m.Model },
	})
}

type tkGhost struct {
	strata.Model
	ID int64
}

func TestModelFunctions(t *stdtesting.T) {
	app := newApp(t)
	tests := []struct {
		expr string
		want []string
	}{
		{`model_find("TinkerUser", 2).name`, []string{"Grace"}},
		{`model_find("tinker_user", 1)`, []string{"{", `  "id": 1,`, `  "name": "Ada",`, `  "active": true`, "}"}},
		{`model_find("TinkerUser", 99)`, []string{"null"}},
		{`model_count("TinkerUser")`, []string{"3"}},
		{`model_count("TinkerUser", {"active": false})`, []string{"1"}},
		{`model_count("TinkerUser", nil)`, []string{"3"}},
		{`count(model_rows("TinkerUser", {}, 2))`, []string{"2"}},
		{`model_rows("TinkerUser", {"name": "Linus"})[0].id`, []string{"3"}},
		{`count(model_rows("TinkerUser", nil, 0))`, []string{"3"}},
	}
	for _, tt := range tests {
		t.Run(tt.expr, func(t *stdtesting.T) {
			app.Command("tinker", "-e", tt.expr).ExpectsOutput(tt.want...).AssertSuccessful()
		})
	}
	app.Command("tinker", "-e", `model_rows("TinkerUser")`).
		ExpectsTable([]string{"id", "name", "active"}, [][]string{{"1", "Ada", "true"}, {"2", "Grace", "true"}, {"3", "Linus", "false"}}).
		DoesntExpectOutputToContain("example.com").
		AssertSuccessful()
	app.Command("tinker", "-e", `models()`).ExpectsOutputToContain(`"TinkerUser"`).AssertSuccessful()
	app.Command("tinker", "-e", ":help").ExpectsOutputToContain("model_find(model, id)")
}

func TestModelFunctionErrors(t *stdtesting.T) {
	app := newApp(t)
	for _, src := range []string{
		`models(1)`, `model_find()`, `model_find(1, 1)`, `model_find("Nope", 1)`, `model_find("TinkerUser")`,
		`model_rows("TinkerUser", 5)`, `model_rows("TinkerUser", {}, -1)`, `model_rows("TinkerUser", {}, 1, 2)`,
		`model_count("TinkerUser", {}, 1)`, `model_count("TinkerUser", 5)`,
		`model_find("TinkerGhost", 1)`, `model_rows("TinkerGhost")`, `model_count("TinkerGhost")`,
	} {
		t.Run(src, func(t *stdtesting.T) {
			app.Command("tinker", "-e", src).ExpectsOutputToContain("Error:").AssertExitCode(1)
		})
	}
	app.Command("tinker", "-e", `model_find("Nope", 1)`).ExpectsOutputToContain("models() lists them")
}
