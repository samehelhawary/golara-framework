package example

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
)

// TestGeneratedCastModel drives a generated model with cast fields through
// the runtime: the generator passes cast fields to database/sql as they
// are, and dirty tracking sees in-place changes to a JSON map.
func TestGeneratedCastModel(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	prevEnc := strata.CurrentEncrypter()
	strata.SetEncrypter(crypt.MustNew([]byte(strings.Repeat("k", 32)), crypt.AES256CBC))
	t.Cleanup(func() { strata.SetEncrypter(prevEnc) })
	ctx := context.Background()
	if err := database.Conn().Statement(ctx, `create table profiles (id integer primary key autoincrement, created_at datetime, updated_at datetime,
		settings text, roles text, secret text, balance numeric, birthday date, website text, ref blob, discount numeric)`); err != nil {
		t.Fatal(err)
	}

	bal, _ := strata.NewDecimal[strata.Scale2]("10.5")
	p := Profile{
		Settings: strata.NewJSON(map[string]any{"theme": "dark"}),
		Roles:    strata.NewJSON([]Role{"admin"}),
		Secret:   strata.NewEncrypted("hunter2"),
		Balance:  bal,
		Birthday: strata.DateOf(time.Date(1990, 1, 2, 3, 4, 5, 0, time.UTC)),
		Website:  strata.URIOf("https://golara.dev"),
		Ref:      strata.BinaryUUID{UUID: uuid.MustParse("0190d6a4-5a3b-7c2e-9f00-0123456789ab")},
	}
	if err := strata.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	got, err := strata.FindOrFail[*Profile](ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings.V["theme"] != "dark" || got.Roles.V[0] != "admin" || got.Secret.V != "hunter2" || got.Balance.String() != "10.50" ||
		got.Birthday.Day() != 2 || got.Website.Host() != "golara.dev" || got.Ref.String() != "0190d6a4-5a3b-7c2e-9f00-0123456789ab" {
		t.Fatalf("found = %+v", got)
	}
	if strata.IsDirty(got) {
		t.Fatalf("loaded model is dirty: %v", strata.Dirty(got))
	}
	got.Settings.V["theme"] = "light"
	if d := strata.Dirty(got); len(d) != 1 || d["settings"] == nil {
		t.Fatalf("dirty = %v", d)
	}
	if err := strata.Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	again, err := strata.FindOrFail[*Profile](ctx, p.ID)
	if err != nil || again.Settings.V["theme"] != "light" {
		t.Fatalf("after save = %+v, %v", again, err)
	}
}

// A nullable cast field (*Decimal) is filled through the generated
// Assign, which allocates it without reflection.
func TestGeneratedNullableCastFill(t *testing.T) {
	p := &Profile{}
	if err := strata.ForceFill(p, map[string]any{"discount": "2.5"}); err != nil {
		t.Fatal(err)
	}
	if p.Discount == nil || p.Discount.String() != "2.50" {
		t.Fatalf("discount = %v", p.Discount)
	}
	if err := strata.ForceFill(p, map[string]any{"discount": nil}); err != nil || p.Discount != nil {
		t.Fatalf("nil: %v, %v", p.Discount, err)
	}
}
