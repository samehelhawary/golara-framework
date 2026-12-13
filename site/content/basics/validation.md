# Validation

Golara ports the source framework's validator: the same rule names, the same messages and the same responses. Rules are written as strings, checked when they are compiled (once, at the start of the program, for static rules).

## Validating a request

```go
var storePostRules = validation.Rules{
	"title": "required|string|max:255",
	"body":  "required",
	"tags":  "array|max:5",
	"tags.*": "string|distinct",
}.MustCompile()

func store(c *http.Ctx) error {
	data, err := validation.ValidateRequest(c, storePostRules)
	if err != nil {
		return err
	}
	// data holds only the validated fields.
	return c.JSON(201, data)
}
```

When validation fails, `ValidateRequest` returns a `*validation.Error`. Return it: the error handler renders it like the source framework does.

- A request that wants JSON gets a 422 response: `{"message": "The body field is required. (and 1 more error)", "errors": {"body": ["The body field is required."], "title": ["The title field is required."]}}`.
- Any other request is redirected back, with the errors and the old input flashed to the session. Templates show them with `@error` and `katana.Old` ([Views](views.md#forms)).

### Rules as lists and objects

A rule value can also be a list, with rule objects from `validation/rule` and closures:

```go
var registerRules = validation.Rules{
	"name":     "required|string|max:255",
	"email":    []any{"required", rule.Email(), "unique:users,email"},
	"password": []any{"required", "confirmed", rule.Password(8).Letters().Numbers()},
	"role":     []any{"required", rule.In("admin", "editor", "viewer")},
	"avatar":   []any{"nullable", rule.ImageFile().Max("2mb")},
	"slug": []any{"required", validation.RuleFn(func(v *validation.Value) error {
		if s, _ := v.Value.(string); strings.Contains(s, " ") {
			return fmt.Errorf("The %s may not contain spaces.", v.Attribute)
		}
		return nil
	})},
}.MustCompile()
```

A map compiles in sorted attribute order. When the order of the error messages matters, use a `validation.RuleList` (a slice of `validation.Field{Attribute, Rules}`) instead.

### Available rules

All of the source framework's rules are available, among them: `accepted`, `active_url`, `after`, `alpha`, `alpha_dash`, `alpha_num`, `array`, `before`, `between`, `boolean`, `confirmed`, `date`, `date_format`, `decimal`, `different`, `digits`, `dimensions`, `distinct`, `email`, `ends_with`, `exclude_if`, `exists`, `file`, `filled`, `gt`, `gte`, `image`, `in`, `integer`, `ip`, `json`, `lowercase`, `lt`, `max`, `mimes`, `min`, `multiple_of`, `not_in`, `nullable`, `numeric`, `present`, `prohibited`, `regex`, `required`, `required_if`, `required_with`, `same`, `size`, `sometimes`, `starts_with`, `string`, `timezone`, `unique`, `uppercase`, `url`, `uuid`.

`exists` and `unique` query the database through the application's default connection.

### Conditional rules

```go
var orderRules = validation.Rules{
	"shipping": "required|in:pickup,delivery",
	"address":  "required_if:shipping,delivery|string",
	"notes":    validation.When(false, "required", "nullable"),
}.MustCompile()
```

## Form requests

A form request is a struct type that describes the input, its rules and its authorization. `golara make:request StorePostRequest` creates one. As in the source framework, the generated `Authorize` method refuses every request (403) until you write the check: return `nil` to allow the request, or delete the method when middleware or a policy already authorizes it. `validation.Validated` authorizes the request, validates it and returns the struct filled with the validated data:

```go
type StorePostRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (r *StorePostRequest) Rules() validation.Rules {
	return validation.Rules{
		"title": "required|string|max:255",
		"body":  "required",
	}
}

// Authorize is optional: an error refuses the request;
// validation.ErrUnauthorized answers 403.
func (r *StorePostRequest) Authorize(c *http.Ctx) error {
	return nil
}

// Messages is optional.
func (r *StorePostRequest) Messages() map[string]string {
	return map[string]string{"title.required": "A title is required."}
}

// The compiler checks the Rules method; Validated could only report it
// missing when the request arrives.
var _ validation.RulesProvider = (*StorePostRequest)(nil)

func storePost(c *http.Ctx) error {
	req, err := validation.Validated[StorePostRequest](c)
	if err != nil {
		return err
	}
	return c.String(201, "created "+req.Title)
}
```

Other optional methods: `Attributes() map[string]string` (attribute names in messages), `PrepareForValidation(c, data) map[string]any` (adjust the input first), and `After(r *validation.Result)` (extra checks after the rules). A `Rules(c *http.Ctx)` method builds the rules per request, for example to ignore the current record in a `unique` rule. The four accepted shapes of `Rules` are the interfaces `RulesProvider`, `RuleListProvider`, `RequestRulesProvider` and `RequestRuleListProvider`.

### Rules from struct tags

Instead of writing `Rules`, tag the fields and run `golara gen rules` in the package:

```go
type UpdateProfileRequest struct {
	Name  string   `json:"name" validate:"required|string|max:255"`
	Email string   `json:"email" validate:"required|email"`
	Tags  []string `json:"tags" validate:"array|max:5" each:"string|distinct"`
}
```

The generator writes `zz_generated_rules.go` with a `Rules() validation.RuleList` method and a `DecodeValidated` method that fills the struct without reflection. Without `DecodeValidated`, `Validated` fills the struct through `encoding/json`, so form fields that hold numbers need the `,string` option in their `json` tag.

## Validating other data

```go
func validateImport(ctx context.Context, row map[string]any) error {
	res := validation.Rules{
		"email": "required|email",
		"age":   "integer|min:18",
	}.MustCompile().Validate(ctx, row)
	if res.Fails() {
		for field, messages := range res.Messages() {
			slog.Warn("invalid row", "field", field, "messages", messages)
		}
		return res.Err()
	}
	return nil
}
```

`Result` also has `Passes`, `Validated` (the valid data), `Errors` (a message bag) and `FailedRules`.

## Custom rules

`make:rule` creates a rule type. A rule implements `Validate(v *validation.Value) error`:

```go
type Uppercase struct{}

func (Uppercase) Validate(v *validation.Value) error {
	if s, ok := v.Value.(string); ok && s != strings.ToUpper(s) {
		return fmt.Errorf("The %s must be uppercase.", v.Attribute)
	}
	return nil
}

var nameRules = validation.Rules{"name": []any{"required", Uppercase{}}}.MustCompile()
```

A named rule, usable in rule strings, is registered with `validation.Extend("name", fn)`.

## Messages

Messages come from the `validation` translation file of the current locale, as in the source framework. See [Localization](../deeper/localization.md#validation-messages). Override them per rule set with `validation.WithMessages(map[string]string{"title.required": "..."})`, or per form request with `Messages()`.

API reference: [`validation`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/validation), [`validation/rule`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/validation/rule).
