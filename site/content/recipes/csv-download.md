# Stream a large table as a CSV download

Use this when users export a table that can hold more rows than you want in memory at once: all orders, a year of log entries. The handler reads the rows a chunk at a time and writes each one to the response as it goes, so memory stays flat however large the table is. [Responses](../basics/responses.md#streaming) introduces `Stream`; this page uses it for a download.

## The handler

```go gen=models group=csv
import "encoding/csv"

//golara:model
type Order struct {
	strata.IDModel
	Number string `db:"number"`
	Email  string `db:"email"`
	Total  int64  `db:"total"` // cents
}

func exportOrders(c *http.Ctx) error {
	c.SetHeader("Content-Disposition", http.ContentDisposition("attachment", "orders.csv"))
	return c.Stream(200, "text/csv; charset=utf-8", func(w io.Writer) error {
		out := csv.NewWriter(w)
		if err := out.Write([]string{"id", "number", "email", "total", "created_at"}); err != nil {
			return err
		}
		for order, err := range strata.Query[*Order](c).LazyByID(c, 500) {
			if err != nil {
				return err
			}
			if err := out.Write([]string{
				strconv.FormatInt(order.ID, 10),
				order.Number,
				order.Email,
				fmt.Sprintf("%d.%02d", order.Total/100, order.Total%100),
				order.CreatedAt.Format(time.DateTime),
			}); err != nil {
				return err
			}
		}
		out.Flush()
		return out.Error()
	})
}
```

Register it like any route: `r.Get("/orders/export", exportOrders).Middleware("auth")`.

`http.ContentDisposition` builds the header that makes the browser save the body as a file. It quotes the name when needed and adds a `filename*` form for names that are not ASCII. Set it before calling `Stream`, which sends the status and headers, then calls the function with the response as its writer.

## Memory use

`LazyByID` loads 500 orders, yields them, then asks for the next 500 with `where "orders"."id" > ? order by "orders"."id" limit 500`, so one chunk sits in memory at a time. Paging by key stays fast deep into the table, where `Lazy` uses offsets that get slower as they grow. The CSV writer keeps a small buffer and passes its output on to the response. The server sends the body with `Transfer-Encoding: chunked` as it is written, so the client starts receiving the file at once, and nothing holds the whole body.

`Cursor(ctx)` is the other choice: one query instead of one per chunk, with models decoded as the rows arrive. It keeps one database connection busy for the whole download.

When the client goes away, the request's context is cancelled: the next chunk's query fails with "context canceled", the loop returns it, and the download stops. That error is logged like any other; return nil when `c.Err() != nil` if you do not want those entries.

## Errors during the download

Once `Stream` has sent the headers, the status can no longer change. An error returned from the function after that is reported and logged like any handler error, but the client has already received a 200: the download just ends early, possibly in the middle of a line. Check what can fail (permissions, filters from the query string) before calling `Stream`, so those errors still produce a proper error response.

A file that already exists on disk does not need any of this: `c.Download(path, "orders.csv")` serves it as an attachment, and a storage disk's `Download` method does the same for its files ([File storage](../deeper/filesystem.md)).

## Testing it

The test client records the whole body, so a test reads it back with `encoding/csv`. Make more rows than one chunk to cover the paging:

```go group=csv
import "encoding/csv"

func TestExportOrders(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()
	for i := 1; i <= 1200; i++ {
		order := &Order{Number: fmt.Sprintf("A-%d", i), Email: "ann@example.com", Total: int64(i)}
		if err := strata.Save(ctx, order); err != nil {
			t.Fatal(err)
		}
	}
	user, err := factories.UserFactory.CreateOne(ctx)
	if err != nil {
		t.Fatal(err)
	}

	res := app.ActingAs(user).Get("/orders/export").
		AssertOk().
		AssertHeader("Content-Type", "text/csv; charset=utf-8").
		AssertHeader("Content-Disposition", "attachment; filename=orders.csv")

	rows, err := csv.NewReader(bytes.NewReader(res.Body())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1201 {
		t.Fatalf("got %d rows, want the header and 1200 orders", len(rows))
	}
	if got := rows[1200][1:4]; !slices.Equal(got, []string{"A-1200", "ann@example.com", "12.00"}) {
		t.Fatalf("last row = %q", got)
	}
}
```

## Related

- [Responses](../basics/responses.md#streaming): `Stream`, `StreamJSON` for a JSON array, and server-sent events.
- [Query builder](../database/queries.md#large-results): `Chunk`, `Lazy` and `LazyByID` on plain tables.
- [HTTP tests](../testing/http.md): the response assertions.

<!-- go:prelude
type User struct{ auth.Authenticatable }

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
