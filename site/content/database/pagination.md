# Pagination

Golara paginates query builder and Strata queries the way the source framework does: the page comes from the request's `page` query parameter, the links keep the path, and the JSON has the same shape (`current_page`, `data`, `per_page`, `next_page_url`...), so front ends written for the source framework keep working.

## Paginating Strata queries

```go gen=models group=pg
//golara:model
type Post struct {
	strata.IDModel
	Title string `db:"title" fillable:""`
}
```

```go group=pg
func index(c *http.Ctx) error {
	posts, err := strata.Query[*Post](c).Latest().Paginate(c, 15, 0)
	if err != nil {
		return err
	}
	return c.JSON(200, posts)
}
```

`Paginate(ctx, perPage, page)` runs one count query and one query for the page. A page of 0 reads it from the request in `ctx` (an `*http.Ctx` is a context), and a `perPage` of 0 means 15. The JSON response is:

```json
{
  "current_page": 1,
  "data": [{"id": 1, "title": "..."}],
  "first_page_url": "http://localhost/posts?page=1",
  "from": 1,
  "last_page": 4,
  "last_page_url": "http://localhost/posts?page=4",
  "links": [{"url": null, "label": "&laquo; Previous", "active": false}],
  "next_page_url": "http://localhost/posts?page=2",
  "path": "http://localhost/posts",
  "per_page": 15,
  "prev_page_url": null,
  "to": 15,
  "total": 50
}
```

### Simple and cursor pagination

`SimplePaginate` skips the count query: it only knows whether there is a next page, which is cheaper on large tables. `CursorPaginate` pages by the ordered columns instead of an offset, which stays fast deep into a table and does not skip or repeat rows when rows are inserted; its links carry a `cursor` parameter.

```go group=pg
func feeds(c *http.Ctx) error {
	simple, err := strata.Query[*Post](c).OrderBy("id").SimplePaginate(c, 15, 0)
	if err != nil {
		return err
	}
	cursor, err := strata.Query[*Post](c).OrderBy("id").CursorPaginate(c, 15, nil) // nil reads ?cursor=
	if err != nil {
		return err
	}
	_ = simple.HasMorePages()
	return c.JSON(200, cursor)
}
```

## Paginating the query builder

The query builder has the same three methods; they return pages of `database.Record`:

```go
func users(c *http.Ctx, conn *database.Connection) error {
	page, err := query.Table(conn, "users").Where("active", true).OrderBy("name").Paginate(c, 20, 0)
	if err != nil {
		return err
	}
	return c.JSON(200, page)
}
```

`PaginateWith` takes all the options (`query.PageOptions`): another page parameter name, the columns, or a known total that skips the count query.

## Working with paginators

| Method | Returns |
|---|---|
| `Items()` | the page's items |
| `Count()` | the number of items on this page |
| `CurrentPage()`, `LastPage()` | page numbers (`LastPage` not on simple paginators) |
| `Total()` | the number of matching rows (length-aware only) |
| `PerPage()` | the page size |
| `FirstItem()`, `LastItem()` | the positions of the first and last item (0 when empty) |
| `HasPages()`, `HasMorePages()`, `OnFirstPage()`, `OnLastPage()` | page checks |
| `NextPageURL()`, `PreviousPageURL()`, `URL(page)` | link URLs ("" when there is none) |

The URL of the links can be changed:

```go group=pg
func links(c *http.Ctx) error {
	posts, err := strata.Query[*Post](c).Paginate(c, 15, 0)
	if err != nil {
		return err
	}
	posts.WithPath("/admin/posts"). // another base path
					Appends("sort", "votes"). // add a query parameter
					WithQueryString().        // keep the request's query string
					WithFragment("posts")     // add #posts
	return c.JSON(200, posts)
}
```

`pagination.MapLengthAware(p, fn)` converts the items, keeping the page information, for example to resources.

## Displaying links in views

`Links()` renders the page links as HTML, styled for Tailwind by default:

```html
@props(posts *pagination.LengthAware[*models.Post])

@foreach(posts.Items() as post)
    <p>{{ post.Title }}</p>
@endforeach

{!! posts.Links() !!}
```

`pagination.UseBootstrapFive()` (or `UseBootstrapFour`, `UseBootstrapThree`) switches every paginator to the Bootstrap views; call it at boot. `OnEachSide(n)` sets how many links surround the current page (3 by default).

## Manual paginators

`pagination.NewLengthAware(ctx, items, total, perPage, currentPage, opts)`, `pagination.NewSimple` and `pagination.NewCursorPaginator` build paginators from items you already have:

```go
func manual(c *http.Ctx, all []string) error {
	perPage, page := 10, pagination.ResolveCurrentPage(c, "page")
	start := min((page-1)*perPage, len(all))
	end := min(start+perPage, len(all))
	p := pagination.NewLengthAware(c.Context(), all[start:end], len(all), perPage, page, pagination.Options{Path: "/items"})
	return c.JSON(200, p)
}
```

API reference: [`pagination`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/pagination).
