# Store a value object in a column with a custom cast

Use this when a column holds something richer than its SQL type: an amount of money kept as integer cents, a postcode, a colour. The model's field then has your own type, with its methods and checks, and Strata converts it on every read and write. [Mutators and casts](../strata/casts.md#custom-casts) introduces custom casts; this page builds a complete one, with parsing, a nullable column and JSON.

If the value is a struct stored as JSON, such as an address, you do not need a cast of your own: use `strata.JSON[Address]`. Write one when you choose the stored format.

## The value type

`Money` is an amount in cents. It is stored in an integer column, so no rounding happens in the database, and it is written as `"12.50"` everywhere else:

```go gen=models group=money
// Money is an amount in cents, stored in an integer column.
type Money struct {
	Cents int64
}

// ParseMoney reads "12.50" or "12".
func ParseMoney(s string) (Money, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if len(frac) > 2 {
		return Money{}, fmt.Errorf("money: %q has more than two decimals", s)
	}
	n, err := strconv.ParseInt(whole+(frac+"00")[:2], 10, 64)
	if err != nil {
		return Money{}, fmt.Errorf("money: %q is not an amount", s)
	}
	return Money{Cents: n}, nil
}

// String formats the amount as "12.50".
func (m Money) String() string {
	sign, c := "", m.Cents
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}
```

## Reading and writing the column

A cast is a type that implements `sql.Scanner` and `driver.Valuer`. `Scan` receives what the driver read, and also the values `strata.Fill` assigns from a form or JSON body. `Value` returns what is written:

```go group=money
// Scan reads the column, and the values strata.Fill assigns.
func (m *Money) Scan(src any) error {
	switch v := src.(type) {
	case int64:
		m.Cents = v
	case []byte: // some drivers return numbers as text
		n, err := strconv.ParseInt(string(v), 10, 64)
		m.Cents = n
		return err
	case string:
		p, err := ParseMoney(v)
		if err != nil {
			return err
		}
		*m = p
	case nil:
		return errors.New("money: NULL in a column that is not nullable")
	default:
		return fmt.Errorf("money: cannot scan %T", src)
	}
	return nil
}

// Value is what is written to the column.
func (m Money) Value() (driver.Value, error) { return m.Cents, nil }
```

`strata.Fill(inv, map[string]any{"total": "19.99"})` stores 1999 cents, and `"1.234"` returns Scan's error, prefixed with the model and column (`strata: Invoice.total: money: "1.234" has more than two decimals`). A JSON number such as `19.99` is decoded as a `float64`, which `Scan` refuses: send amounts as strings. Since `Money` is a `driver.Valuer`, it can also be a query argument: `Where(InvoiceColTotal, ">", Money{Cents: 1500})`.

## JSON

A model serializes a cast through its `MarshalJSON` method. Without one, `Money` would be written as `{"Cents":1250}`:

```go group=money
// MarshalJSON writes the amount as a string: "12.50".
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }
```

To decode request bodies into structs with `Money` fields, add an `UnmarshalJSON` that calls `ParseMoney` in the same way.

## Nullable columns

`Scan` refuses NULL, since a missing amount is not zero. For a nullable column, wrap the value in a type that records whether it is set, as `sql.NullInt64` does. Fill, dirty tracking and JSON then always handle a value, never a nil pointer:

```go group=money
// NullMoney is a Money that may be NULL.
type NullMoney struct {
	Money Money
	Valid bool // false for NULL
}

func (n *NullMoney) Scan(src any) error {
	if src == nil {
		*n = NullMoney{}
		return nil
	}
	n.Valid = true
	return n.Money.Scan(src)
}

func (n NullMoney) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.Money.Value()
}

func (n NullMoney) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return n.Money.MarshalJSON()
}
```

The model uses both, and the migration declares the columns with `t.BigInteger("total")` and `t.BigInteger("discount").Nullable()`:

```go group=money
//golara:model
type Invoice struct {
	strata.IDModel
	Number   string    `db:"number" fillable:""`
	Total    Money     `db:"total" fillable:""`
	Discount NullMoney `db:"discount" fillable:""`
}
```

An invoice is written as `{"id":1,...,"number":"A-1","total":"12.50","discount":null}`, and `strata.Fill(inv, map[string]any{"discount": nil})` clears the discount. Dirty tracking sees changes made in place: after `inv.Total.Cents += 100`, `strata.IsDirty(inv, InvoiceColTotal)` is true.

## Testing it

Check the stored form with the database assertions, and the serialized form with `json.Marshal`:

```go group=money
func TestMoneyCast(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()

	inv := &Invoice{Number: "A-1", Total: Money{Cents: 1250}}
	if err := strata.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	app.AssertDatabaseHas("invoices", map[string]any{"number": "A-1", "total": 1250, "discount": nil})

	if err := strata.Fill(inv, map[string]any{"total": "19.99", "discount": "2.50"}); err != nil {
		t.Fatal(err)
	}
	if err := strata.Save(ctx, inv); err != nil {
		t.Fatal(err)
	}
	app.AssertDatabaseHas("invoices", map[string]any{"number": "A-1", "total": 1999, "discount": 250})

	body, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"total":"19.99","discount":"2.50"`) {
		t.Fatalf("unexpected JSON: %s", body)
	}
}
```

## Related

- [Mutators and casts](../strata/casts.md): the built-in casts, `strata.CastSnapshotter` and `strata.CastComparer`.
- [Serialization](../strata/serialization.md): hidden and appended attributes.
- [Migrations](../database/migrations.md): column types.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->
