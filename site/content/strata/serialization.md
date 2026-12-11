# Serialization

`golara gen models` gives each model a `MarshalJSON` method that encodes it as the source framework's `toJson` does: column names as keys, relations that were loaded, and dates in ISO 8601.

```go gen=models group=ser
//golara:model hidden=updated_at appends=full_name
type Author struct {
	strata.IDModel
	First    string `db:"first"`
	Last     string `db:"last"`
	Password string `db:"password" hidden:""`
}

// FullName is added to the JSON as full_name.
func (a Author) FullName() string { return a.First + " " + a.Last }

func show(c *http.Ctx) error {
	a, err := strata.FindOrFail[*Author](c, c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(200, a) // {"id":1,"first":"Ann","last":"Lee","created_at":"...","full_name":"Ann Lee"}
}
```

- `hidden:""` on a field, or `hidden=a|b` in the directive (for columns without a field, such as `updated_at`), leaves keys out.
- `visible:""` / `visible=a|b` lists the only keys shown.
- `appends=full_name` calls the method `FullName()`.
- `format:"2006-01-02"` on a time field, or `dateformat=` in the directive, sets the date layout.
- `nojson` skips the generated method, to write your own.

For API responses with a different shape, use [resources](../basics/responses.md#strings-json-and-other-bodies) (`http/resource`) or a plain struct.
