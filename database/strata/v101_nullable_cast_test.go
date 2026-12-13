package strata

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/internal/genkit"
)

// testMoney is a custom cast with value-receiver Value and MarshalJSON
// and a pointer-receiver Scan, held by a nullable *testMoney field.
type testMoney struct{ Cents int64 }

func (m testMoney) Value() (driver.Value, error) {
	return fmt.Sprintf("%d.%02d", m.Cents/100, m.Cents%100), nil
}

func (m testMoney) MarshalJSON() ([]byte, error) { return json.Marshal(m.Cents) }

func (m *testMoney) Scan(v any) error {
	var s string
	switch x := v.(type) {
	case nil:
		*m = testMoney{}
		return nil
	case string:
		s = x
	case []byte:
		s = string(x)
	default:
		return fmt.Errorf("testMoney: cannot scan %T", v)
	}
	var a, b int64
	if _, err := fmt.Sscanf(s, "%d.%d", &a, &b); err != nil {
		return err
	}
	*m = testMoney{Cents: a*100 + b}
	return nil
}

type testInvoice struct {
	IDModel
	Number   string
	Discount *testMoney
}

func (m *testInvoice) MarshalJSON() ([]byte, error) { return MarshalJSON(m) }

func init() {
	Register(&Meta[*testInvoice]{
		Name: "Invoice", Table: "invoices", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Track: true, Fillable: []string{"number", "discount"},
		Columns: []string{"id", "number", "discount"},
		Ptr: func(m *testInvoice, i int) any {
			return []any{&m.ID, &m.Number, &m.Discount}[i]
		},
		Value: func(m *testInvoice, i int) any {
			return []any{m.ID, m.Number, m.Discount}[i]
		},
		// What the generator writes for a nullable custom cast.
		Assign: func(m *testInvoice, i int, v any) (bool, error) {
			if i == 2 {
				return genkit.AssignPointer(&m.Discount, v)
			}
			return false, nil
		},
		Model: func(m *testInvoice) *Model { return &m.Model },
	})
}

func setupInvoices(t *testing.T) context.Context {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, `create table invoices (id integer primary key autoincrement, number text not null, discount text)`))
	return ctx
}

// A nil custom cast whose MarshalJSON has a value receiver is null, as
// encoding/json writes it.
func TestNullableCastMarshalJSON(t *testing.T) {
	b, err := json.Marshal(&testInvoice{Number: "A1"})
	must(t, err)
	if !strings.Contains(string(b), `"discount":null`) {
		t.Fatalf("json: %s", b)
	}
	b, err = json.Marshal(&testInvoice{Number: "A1", Discount: &testMoney{Cents: 250}})
	must(t, err)
	if !strings.Contains(string(b), `"discount":250`) {
		t.Fatalf("json: %s", b)
	}
}

// Saving a nil custom cast, then a set one, compares the nil pointer as
// NULL, as database/sql binds it.
func TestNullableCastSave(t *testing.T) {
	ctx := setupInvoices(t)
	inv := &testInvoice{Number: "A1"}
	must(t, Save(ctx, inv))
	if IsDirty(inv) {
		t.Fatalf("clean after save, dirty: %v", Dirty(inv))
	}
	inv.Discount = &testMoney{Cents: 250}
	if !IsDirty(inv, "discount") {
		t.Fatal("discount is dirty")
	}
	must(t, Save(ctx, inv))
	f, _, err := Find[*testInvoice](ctx, inv.ID)
	must(t, err)
	if f.Discount == nil || f.Discount.Cents != 250 {
		t.Fatalf("discount: %+v", f.Discount)
	}
	f.Discount = nil
	if !IsDirty(f, "discount") {
		t.Fatal("cleared discount is dirty")
	}
	must(t, Save(ctx, f))
	g, _, err := Find[*testInvoice](ctx, inv.ID)
	must(t, err)
	if g.Discount != nil {
		t.Fatalf("discount: %+v", g.Discount)
	}
	if equivalent((*testMoney)(nil), nil) != true || equivalent(nil, (*testMoney)(nil)) != true {
		t.Fatal("a nil *testMoney is NULL")
	}
	if equivalent(&testMoney{Cents: 1}, (*testMoney)(nil)) {
		t.Fatal("a set value is not NULL")
	}
}

// Fill allocates a nullable custom cast and scans into it; nil leaves the
// pointer nil.
func TestNullableCastFill(t *testing.T) {
	inv := &testInvoice{}
	must(t, Fill(inv, map[string]any{"discount": "2.50"}))
	if inv.Discount == nil || inv.Discount.Cents != 250 {
		t.Fatalf("discount: %+v", inv.Discount)
	}
	must(t, Fill(inv, map[string]any{"discount": nil}))
	if inv.Discount != nil {
		t.Fatalf("nil: %+v", inv.Discount)
	}
	must(t, Fill(inv, map[string]any{"discount": &testMoney{Cents: 7}}))
	if inv.Discount == nil || inv.Discount.Cents != 7 {
		t.Fatalf("pointer: %+v", inv.Discount)
	}
	must(t, Fill(inv, map[string]any{"discount": (*testMoney)(nil)}))
	if inv.Discount != nil {
		t.Fatalf("nil pointer: %+v", inv.Discount)
	}
	must(t, Fill(inv, map[string]any{"discount": testMoney{Cents: 9}}))
	if inv.Discount == nil || inv.Discount.Cents != 9 {
		t.Fatalf("value: %+v", inv.Discount)
	}
}

// A model generated before Meta.Assign existed gets an error that says
// to generate it again, and the field is left alone.
func TestNullableCastFillWithoutAssign(t *testing.T) {
	old := &Meta[*testInvoice]{
		Name: "Invoice", Columns: []string{"id", "number", "discount"},
		Ptr: func(m *testInvoice, i int) any {
			return []any{&m.ID, &m.Number, &m.Discount}[i]
		},
	}
	inv := &testInvoice{}
	err := old.assign(inv, 2, "2.50")
	if err == nil || !strings.Contains(err.Error(), "golara gen models") {
		t.Fatalf("err = %v", err)
	}
	if inv.Discount != nil {
		t.Fatalf("discount: %+v", inv.Discount)
	}
}
