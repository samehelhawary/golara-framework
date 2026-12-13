# Write a custom validation rule

Use this when no built-in rule says what you need, and a closure in one rule list is not enough: the check is used in several places, its message must be translated, or it needs the database or the current request. [Validation](../basics/validation.md#custom-rules) shows the shortest rule type; this page builds two complete ones and tests them.

## A rule with a translated message

A rule is any type with a `Validate(v *validation.Value) error` method. A nil error passes; the error's text is the message. This one accepts email addresses at a list of domains:

```go group=rules
// AllowedDomain accepts email addresses at one of its domains.
type AllowedDomain struct {
	Domains []string
}

// RuleName names the rule in failures and message keys.
func (AllowedDomain) RuleName() string { return "allowed_domain" }

func (r AllowedDomain) Validate(v *validation.Value) error {
	email, _ := v.Value.(string)
	_, domain, _ := strings.Cut(email, "@")
	if slices.Contains(r.Domains, strings.ToLower(domain)) {
		return nil
	}
	return errors.New(translation.T(v.Context(), "validation.allowed_domain", translation.Args{
		"domains": strings.Join(r.Domains, ", "),
	}))
}
```

`v.Context()` is the context the validation runs with, so `translation.T` uses the request's locale. The message keeps its `:attribute` placeholder: the translator leaves it alone when no argument fills it, and the validator replaces it with the attribute's display name afterwards, so the names from `Attributes()` and the `attributes` entry of the language file apply.

Add the line to `lang/en/validation.json`. The framework's own lines stay: your file overrides them key by key.

```json
{
    "allowed_domain": "The :attribute must be an address at :domains."
}
```

Do the same for every other locale you serve, here `lang/fr/validation.json`:

```json
{
    "allowed_domain": "Le champ :attribute doit être une adresse chez :domains."
}
```

Without `RuleName`, a failure is named after the Go type (`rules.AllowedDomain`). With it, a form request's `Messages()` or `validation.WithMessages` overrides the message under the usual key, `"email.allowed_domain"`.

## A rule that needs the request and the database

A rule is a value, so give it fields for what it needs from the request, and build it in a form request's `Rules(c *http.Ctx)` method, which runs once per request. Queries use the validation's context to find the application and its connection. This rule refuses an invitation when the team in the URL is full:

```go group=rules
// TeamHasRoom fails when the team already has Max members.
type TeamHasRoom struct {
	TeamID string
	Max    int64
}

func (TeamHasRoom) RuleName() string { return "team_has_room" }

func (r TeamHasRoom) Validate(v *validation.Value) error {
	ctx := v.Context()
	conn, err := foundation.FromContext(ctx).DB().For(ctx)
	if err != nil {
		v.ReportError(err)
		return err
	}
	n, err := query.Table(conn, "team_members").Where("team_id", r.TeamID).Count(ctx)
	if err != nil {
		v.ReportError(err)
		return err
	}
	if n >= r.Max {
		return errors.New(translation.T(ctx, "validation.team_has_room", translation.Args{"max": r.Max}))
	}
	return nil
}

type InviteMemberRequest struct {
	Email string `json:"email"`
}

func (r *InviteMemberRequest) Rules(c *http.Ctx) validation.Rules {
	return validation.Rules{
		"email": []any{"required", "email",
			AllowedDomain{Domains: []string{"example.com"}},
			TeamHasRoom{TeamID: c.Param("team"), Max: 2},
		},
	}
}

func (r *InviteMemberRequest) Authorize(c *http.Ctx) error { return nil }

var _ validation.RequestRulesProvider = (*InviteMemberRequest)(nil)

func InviteMember(c *http.Ctx) error {
	req, err := validation.Validated[InviteMemberRequest](c)
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]any{"invited": req.Email})
}
```

`v.ReportError` marks the failure as an error of the server, not of the input: `Validated` returns the query error instead of a validation error, and the request gets a 500 rather than a misleading 422. Register the route as `r.Post("/teams/{team}/invitations", InviteMember)`, and add `"team_has_room": "This team already has :max members."` to the language file.

Every rule of an attribute runs, even after one has failed: `"nope"` gets three messages, and the team query runs for it. Start the list with `"bail"` to stop at the first failure, so the query only runs for a valid address at an allowed domain.

## Testing it

Check the message through a real request, and the translation with a validation run in another locale:

```go group=rules
func TestInvitationRules(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

	app.PostJSON("/api/teams/1/invitations", map[string]any{"email": "ann@elsewhere.org"}).
		AssertStatus(422).
		AssertJSONPath("errors.email.0", "The email must be an address at example.com.")

	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := query.Table(conn, "team_members").Insert(app.Context(),
		map[string]any{"team_id": 1, "email": "a@example.com"},
		map[string]any{"team_id": 1, "email": "b@example.com"},
	); err != nil {
		t.Fatal(err)
	}
	app.PostJSON("/api/teams/1/invitations", map[string]any{"email": "ann@example.com"}).
		AssertStatus(422).
		AssertJSONPath("errors.email.0", "This team already has 2 members.")
	app.PostJSON("/api/teams/2/invitations", map[string]any{"email": "ann@example.com"}).
		AssertCreated()
}

func TestAllowedDomainInFrench(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)
	rules := validation.Rules{
		"email": []any{AllowedDomain{Domains: []string{"example.com"}}},
	}.MustCompile()

	ctx := translation.WithLocale(app.Context(), "fr")
	got := rules.Validate(ctx, map[string]any{"email": "ann@elsewhere.org"}).Messages()["email"]
	if want := "Le champ email doit être une adresse chez example.com."; len(got) != 1 || got[0] != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
```

## Related

- [Validation](../basics/validation.md): rule strings, form requests and `validation.Extend` for rules used in rule strings.
- [Localization](../deeper/localization.md#validation-messages): the `validation` language file and its `attributes` and `custom` entries.
- [Query builder](../database/queries.md): the queries a rule can run.

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->
