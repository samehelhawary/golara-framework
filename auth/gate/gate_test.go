package gate_test

import (
	"context"
	stderrors "errors"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
)

// Ported from tests/Auth/AuthAccessGateTest.php. The source's class
// fixtures become hand-written PolicyHandlers here; generated ones are
// tested in internal/gen/gate.

type user struct {
	ID      int
	IsAdmin bool
}

type dummyIface interface{ isDummy() }

type dummy struct{ n int }

func (*dummy) isDummy() {}

type subDummy struct{ dummy }

func basicGate(isAdmin bool) *gate.Gate {
	return gate.New().ResolveUsersUsing(func(context.Context) (any, error) {
		return &user{ID: 1, IsAdmin: isAdmin}, nil
	})
}

func guestGate() *gate.Gate { return gate.New() }

var ctx = context.Background()

func allow(_ context.Context, _ any, _ []any) (gate.Response, error) { return gate.When(true), nil }
func deny(_ context.Context, _ any, _ []any) (gate.Response, error)  { return gate.When(false), nil }

// method is one policy method.
type method struct {
	fn     gate.Callback
	guests bool
}

// policy is a hand-written PolicyHandler, what gen policies writes.
type policy struct {
	before       func(ctx context.Context, user any, ability string, args []any) (gate.Response, error)
	beforeGuests bool
	methods      map[string]method
}

func camel(ability string) string {
	parts := strings.Split(ability, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			r := []rune(parts[i])
			r[0] = unicode.ToUpper(r[0])
			parts[i] = string(r)
		}
	}
	return strings.Join(parts, "")
}

func (p *policy) GateHas(ability string) bool {
	_, ok := p.methods[camel(ability)]
	return ok
}

func (p *policy) GateBefore(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
	if p.before == nil || (user == nil && !p.beforeGuests) {
		return gate.Response{}, nil
	}
	return p.before(ctx, user, ability, args)
}

func (p *policy) GateCall(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
	m, ok := p.methods[camel(ability)]
	if !ok || (user == nil && !m.guests) {
		return gate.Response{}, nil
	}
	return m.fn(ctx, user, args)
}

func isDummy(args []any) bool {
	if len(args) == 0 {
		return false
	}
	_, ok := args[0].(dummyIface)
	return ok
}

// testPolicy is AccessGateTestPolicy.
func testPolicy() *policy {
	return &policy{methods: map[string]method{
		"createAny": {fn: func(_ context.Context, _ any, args []any) (gate.Response, error) {
			b, _ := gate.Arg[bool](args, 0)
			return gate.When(b), nil
		}},
		"create": {fn: func(_ context.Context, u any, _ []any) (gate.Response, error) {
			if u.(*user).IsAdmin {
				return gate.Allow(), nil
			}
			return gate.Deny("You are not an admin."), nil
		}},
		"update": {fn: func(_ context.Context, u any, args []any) (gate.Response, error) {
			return gate.When(isDummy(args) && !u.(*user).IsAdmin), nil
		}},
		"updateDash": {fn: func(_ context.Context, u any, _ []any) (gate.Response, error) {
			_, ok := u.(*user)
			return gate.When(ok), nil
		}},
	}}
}

func TestBasicClosuresCanBeDefined(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", allow).Define("bar", deny)
	if !g.Check(ctx, []string{"foo"}) || g.Check(ctx, []string{"bar"}) {
		t.Fatal("check")
	}
}

func TestBeforeCanAllowGuests(t *testing.T) {
	g := guestGate()
	g.Before(func(context.Context, any, string, []any) (gate.Response, error) { return gate.When(true), nil }, gate.AllowGuests())
	if !g.Allows(ctx, "anything") {
		t.Fatal("before with guests")
	}
}

func TestAfterCanAllowGuests(t *testing.T) {
	g := guestGate()
	g.After(func(context.Context, any, string, gate.Response, []any) (gate.Response, error) {
		return gate.When(true), nil
	}, gate.AllowGuests())
	if !g.Allows(ctx, "anything") {
		t.Fatal("after with guests")
	}
}

func TestClosuresCanAllowGuestUsers(t *testing.T) {
	g := guestGate()
	g.Define("foo", allow, gate.AllowGuests())
	g.Define("bar", allow)
	if !g.Allows(ctx, "foo") || g.Allows(ctx, "bar") {
		t.Fatal("guest closures")
	}
}

func TestPoliciesCanAllowGuests(t *testing.T) {
	beforeCalled := false
	newPolicy := func() *policy {
		return &policy{
			before: func(context.Context, any, string, []any) (gate.Response, error) {
				beforeCalled = true
				return gate.Response{}, nil
			},
			beforeGuests: true,
			methods: map[string]method{
				"edit":   {fn: allow, guests: true},
				"update": {fn: allow},
			},
		}
	}
	g := guestGate()
	gate.Policy[*dummy](g, newPolicy())
	if !g.Allows(ctx, "edit", &dummy{}) || g.Allows(ctx, "update", &dummy{}) || !beforeCalled {
		t.Fatal("guest policy")
	}

	g = basicGate(false)
	gate.Policy[*dummy](g, newPolicy())
	if !g.Allows(ctx, "edit", &dummy{}) || !g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("user policy")
	}
}

func TestPolicyBeforeNotCalledWithGuestsIfItDoesntAllowThem(t *testing.T) {
	beforeCalled := false
	g := guestGate()
	gate.Policy[*dummy](g, &policy{
		before: func(context.Context, any, string, []any) (gate.Response, error) {
			beforeCalled = true
			return gate.Response{}, nil
		},
		methods: map[string]method{"edit": {fn: allow, guests: true}, "update": {fn: allow}},
	})
	if !g.Allows(ctx, "edit", &dummy{}) || g.Allows(ctx, "update", &dummy{}) || beforeCalled {
		t.Fatal("non-guest before")
	}
}

func TestBeforeAndAfterCallbacksCanAllowGuests(t *testing.T) {
	var before, before2, after, after2 bool
	g := guestGate()
	g.Before(func(context.Context, any, string, []any) (gate.Response, error) {
		before = true
		return gate.Response{}, nil
	}, gate.AllowGuests())
	g.After(func(context.Context, any, string, gate.Response, []any) (gate.Response, error) {
		after = true
		return gate.Response{}, nil
	}, gate.AllowGuests())
	g.Before(func(context.Context, any, string, []any) (gate.Response, error) {
		before2 = true
		return gate.Response{}, nil
	})
	g.After(func(context.Context, any, string, gate.Response, []any) (gate.Response, error) {
		after2 = true
		return gate.Response{}, nil
	})
	g.Define("foo", allow, gate.AllowGuests())
	if !g.Allows(ctx, "foo") || !before || before2 || !after || after2 {
		t.Fatalf("before %v before2 %v after %v after2 %v", before, before2, after, after2)
	}
}

func resourcePolicy() *policy {
	return &policy{methods: map[string]method{
		"view": {fn: allow}, "create": {fn: allow},
		"update": {fn: allow}, "delete": {fn: allow},
		"foo": {fn: allow}, "bar": {fn: allow},
	}}
}

func TestResourceGatesCanBeDefined(t *testing.T) {
	g := basicGate(false)
	g.Resource("test", resourcePolicy(), nil)
	d := &dummy{}
	if !g.Allows(ctx, "test.view") || !g.Allows(ctx, "test.create") ||
		!g.Allows(ctx, "test.update", d) || !g.Allows(ctx, "test.delete", d) {
		t.Fatal("resource")
	}
	if !g.Has("test.viewAny") {
		t.Fatal("viewAny not defined")
	}
}

func TestCustomResourceGatesCanBeDefined(t *testing.T) {
	g := basicGate(false)
	g.Resource("test", resourcePolicy(), map[string]string{"ability1": "foo", "ability2": "bar"})
	if !g.Allows(ctx, "test.ability1") || !g.Allows(ctx, "test.ability2") {
		t.Fatal("custom resource")
	}
}

func TestResourceRunsPolicyBefore(t *testing.T) {
	var seen string
	p := resourcePolicy()
	p.before = func(_ context.Context, _ any, ability string, _ []any) (gate.Response, error) {
		seen = ability
		return gate.When(false), nil
	}
	g := basicGate(false).Resource("test", p, nil)
	if g.Allows(ctx, "test.view") || seen != "test.view" {
		t.Fatalf("before saw %q", seen)
	}
}

func TestBeforeCallbacksCanOverrideResultIfNecessary(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", allow)
	g.Before(func(_ context.Context, _ any, ability string, _ []any) (gate.Response, error) {
		if ability != "foo" {
			t.Errorf("ability = %q", ability)
		}
		return gate.When(false), nil
	})
	if g.Allows(ctx, "foo") {
		t.Fatal("before did not override")
	}
}

func TestBeforeCallbacksDontInterruptGateCheckIfNoValueIsReturned(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", allow)
	g.Before(func(context.Context, any, string, []any) (gate.Response, error) { return gate.Response{}, nil })
	if !g.Allows(ctx, "foo") {
		t.Fatal("before interrupted")
	}
}

func TestAfterCallbacksAreCalledWithResult(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", allow).Define("bar", deny)
	g.After(func(_ context.Context, _ any, ability string, r gate.Response, _ []any) (gate.Response, error) {
		switch ability {
		case "foo":
			if !r.Allowed() {
				t.Error("foo: want true")
			}
		case "bar":
			if !r.Decided() || r.Allowed() {
				t.Error("bar: want false")
			}
		default:
			if r.Decided() {
				t.Error("missing: want null")
			}
		}
		return gate.Response{}, nil
	})
	if !g.Allows(ctx, "foo") || g.Allows(ctx, "bar") || g.Allows(ctx, "missing") {
		t.Fatal("results")
	}
}

func TestAfterCallbacksCanAllowIfNull(t *testing.T) {
	g := basicGate(false)
	g.After(func(context.Context, any, string, gate.Response, []any) (gate.Response, error) {
		return gate.When(true), nil
	})
	if !g.Allows(ctx, "null") {
		t.Fatal("after did not allow")
	}
}

func TestAfterCallbacksDoNotOverridePreviousResult(t *testing.T) {
	g := basicGate(false)
	g.Define("deny", deny).Define("allow", allow)
	g.After(func(_ context.Context, _ any, _ string, r gate.Response, _ []any) (gate.Response, error) {
		return gate.When(!r.Allowed()), nil
	})
	if !g.Allows(ctx, "allow") || !g.Denies(ctx, "deny") {
		t.Fatal("after overrode")
	}
}

func TestAfterCallbacksDoNotOverrideEachOther(t *testing.T) {
	g := basicGate(false)
	g.After(func(_ context.Context, _ any, ability string, _ gate.Response, _ []any) (gate.Response, error) {
		return gate.When(ability == "allow"), nil
	})
	g.After(func(_ context.Context, _ any, _ string, r gate.Response, _ []any) (gate.Response, error) {
		return gate.When(!r.Allowed()), nil
	})
	if !g.Allows(ctx, "allow") || !g.Denies(ctx, "deny") {
		t.Fatal("afters overrode each other")
	}
}

type ability string

const viewDashboard ability = "view-dashboard"

func TestTypedStringAbilities(t *testing.T) {
	g := basicGate(false)
	g.Define(string(viewDashboard), allow)
	if !g.Allows(ctx, "view-dashboard") || !g.Allows(ctx, string(viewDashboard)) {
		t.Fatal("typed ability")
	}
}

func TestArrayAbilitiesInAllows(t *testing.T) {
	g := basicGate(false)
	g.Define("allow_1", allow).Define("allow_2", allow).Define("view-dashboard", allow).Define("deny", deny)
	if !g.Check(ctx, []string{"allow_1"}) || !g.Check(ctx, []string{"allow_1", "allow_2", "view-dashboard"}) ||
		g.Check(ctx, []string{"allow_1", "allow_2", "deny"}) || g.Check(ctx, []string{"deny", "allow_1", "allow_2"}) {
		t.Fatal("check all")
	}
}

func TestArrayAbilitiesInDenies(t *testing.T) {
	g := basicGate(false)
	g.Define("deny_1", deny).Define("deny_2", deny).Define("view-dashboard", deny).Define("allow", allow)
	denies := func(abs ...string) bool { return !g.Check(ctx, abs) }
	if !denies("deny_1") || !denies("deny_1", "deny_2", "view-dashboard") || !denies("deny_1", "allow") ||
		!denies("allow", "deny_1") || denies("allow") {
		t.Fatal("denies")
	}
}

func TestCurrentUserIsInjectedIntoCallbacks(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", gate.Func(func(_ context.Context, u *user) gate.Response {
		return gate.When(u.ID == 1)
	}))
	if !g.Allows(ctx, "foo") {
		t.Fatal("user not injected")
	}
}

func TestASingleArgumentCanBePassedWhenCheckingAbilities(t *testing.T) {
	g := basicGate(false)
	d := &dummy{}
	g.Before(func(_ context.Context, _ any, _ string, args []any) (gate.Response, error) {
		if len(args) != 1 || args[0] != d {
			t.Errorf("before args = %v", args)
		}
		return gate.Response{}, nil
	})
	g.Define("foo", gate.Func1(func(_ context.Context, _ *user, x *dummy) gate.Response {
		return gate.When(x == d)
	}))
	g.After(func(_ context.Context, _ any, _ string, _ gate.Response, args []any) (gate.Response, error) {
		if len(args) != 1 || args[0] != d {
			t.Errorf("after args = %v", args)
		}
		return gate.Response{}, nil
	})
	if !g.Allows(ctx, "foo", d) {
		t.Fatal("single argument")
	}
}

func TestMultipleArgumentsCanBePassedWhenCheckingAbilities(t *testing.T) {
	g := basicGate(false)
	d1, d2 := &dummy{1}, &dummy{2}
	g.Before(func(_ context.Context, _ any, _ string, args []any) (gate.Response, error) {
		if len(args) == 2 && args[1] != "x" && !slices.Equal(args, []any{d1, d2}) {
			t.Errorf("before args = %v", args)
		}
		return gate.Response{}, nil
	})
	g.Define("foo", gate.Func2(func(_ context.Context, _ *user, x, y *dummy) gate.Response {
		return gate.When(x == d1 && y == d2)
	}))
	if !g.Allows(ctx, "foo", d1, d2) {
		t.Fatal("multiple arguments")
	}
	if g.Allows(ctx, "foo", d1) || g.Allows(ctx, "foo", d1, "x") {
		t.Fatal("missing or mistyped arguments allowed")
	}
}

func TestTypedCallbacksSkipOtherUserTypes(t *testing.T) {
	g := gate.New().ResolveUsersUsing(func(context.Context) (any, error) { return "not a user", nil })
	g.Define("a", gate.Func(func(context.Context, *user) gate.Response { return gate.Allow() }))
	g.Define("b", gate.Func1(func(context.Context, *user, int) gate.Response { return gate.Allow() }))
	g.Define("c", gate.Func2(func(context.Context, *user, int, int) gate.Response { return gate.Allow() }))
	if g.Allows(ctx, "a") || g.Allows(ctx, "b", 1) || g.Allows(ctx, "c", 1, 2) {
		t.Fatal("typed callbacks ran for another user type")
	}
}

func TestTypedCallbacksGetZeroUserForGuests(t *testing.T) {
	g := guestGate()
	g.Define("foo", gate.Func(func(_ context.Context, u *user) gate.Response { return gate.When(u == nil) }), gate.AllowGuests())
	g.Define("bar", gate.Func1(func(_ context.Context, u *user, d *dummy) gate.Response {
		return gate.When(u == nil && d == nil)
	}), gate.AllowGuests())
	if !g.Allows(ctx, "foo") || !g.Allows(ctx, "bar", nil) {
		t.Fatal("guest typed callback")
	}
}

func TestPolicyClassesCanBeDefinedToHandleChecksForGivenType(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	if !g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("policy")
	}
}

func TestPolicyClassesHandleChecksForInterfaces(t *testing.T) {
	g := basicGate(false)
	gate.Policy[dummyIface](g, testPolicy())
	if !g.Allows(ctx, "update", &subDummy{}) || !g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("interface policy")
	}
}

func TestConcretePoliciesComeBeforeInterfacePolicies(t *testing.T) {
	g := basicGate(false)
	gate.Policy[dummyIface](g, &policy{methods: map[string]method{"update": {fn: deny}}})
	gate.Policy[*subDummy](g, &policy{methods: map[string]method{"update": {fn: allow}}})
	if !g.Allows(ctx, "update", &subDummy{}) || g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("policy precedence")
	}
	if got := g.Policies(); !slices.Equal(got, []string{"gate_test.dummyIface", "gate_test.subDummy"}) {
		t.Fatalf("Policies = %v", got)
	}
}

func TestPolicyRegisteredAgainIsReplaced(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, &policy{methods: map[string]method{"update": {fn: deny}}})
	gate.Policy[*dummy](g, &policy{methods: map[string]method{"update": {fn: allow}}})
	if !g.Allows(ctx, "update", &dummy{}) || len(g.Policies()) != 1 {
		t.Fatal("policy not replaced")
	}
}

func TestPolicyConvertsDashToCamel(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	if !g.Allows(ctx, "update-dash", &dummy{}) {
		t.Fatal("dash")
	}
}

func TestPolicyDefaultToFalseIfMethodDoesNotExistAndGateDoesNotExist(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	if g.Allows(ctx, "nonexistent_method", &dummy{}) {
		t.Fatal("nonexistent method allowed")
	}
}

func TestPolicyClassesCanBeDefinedToHandleChecksForGivenClassName(t *testing.T) {
	g := basicGate(true)
	gate.Policy[*dummy](g, testPolicy())
	if !g.Allows(ctx, "createAny", gate.Type[*dummy](), true) {
		t.Fatal("type argument")
	}
	if !g.Allows(ctx, "create", gate.Type[*dummy]()) {
		t.Fatal("type argument without extra")
	}
}

func TestPoliciesMayHaveBeforeMethodsToOverrideChecks(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, &policy{
		before:  func(context.Context, any, string, []any) (gate.Response, error) { return gate.When(true), nil },
		methods: map[string]method{"update": {fn: deny}},
	})
	if !g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("policy before")
	}
}

func TestPoliciesAlwaysOverrideClosuresWithSameName(t *testing.T) {
	g := basicGate(false)
	g.Define("update", func(context.Context, any, []any) (gate.Response, error) {
		t.Fatal("closure called")
		return gate.Response{}, nil
	})
	gate.Policy[*dummy](g, testPolicy())
	if !g.Allows(ctx, "update", &dummy{}) {
		t.Fatal("policy did not answer")
	}
}

func TestPoliciesDeferToGatesIfMethodDoesNotExist(t *testing.T) {
	g := basicGate(false)
	g.Define("nonexistent_method", allow)
	gate.Policy[*dummy](g, testPolicy())
	if !g.Allows(ctx, "nonexistent_method", &dummy{}) {
		t.Fatal("did not defer to the gate")
	}
}

func TestForUserMethodAttachesANewUserToANewGateInstance(t *testing.T) {
	g := basicGate(false)
	g.Define("foo", gate.Func(func(_ context.Context, u *user) gate.Response { return gate.When(u.ID == 2) }))
	if !g.ForUser(&user{ID: 2}).Allows(ctx, "foo") || g.Allows(ctx, "foo") {
		t.Fatal("ForUser")
	}
	if u, _ := g.ForUser(nil).User(ctx); u != nil {
		t.Fatal("ForUser(nil) is not a guest")
	}
}

func TestForUserMethodPreservesDefaultDenialResponse(t *testing.T) {
	g := basicGate(false)
	g.Define("view-secret", deny)
	g.DefaultDenialResponse(gate.DenyAsNotFound("Not found"))
	r, err := g.ForUser(&user{ID: 2}).Inspect(ctx, "view-secret")
	if err != nil || !r.Denied() || r.Message() != "Not found" || r.Status() != 404 {
		t.Fatalf("Inspect = %+v, %v", r, err)
	}
}

func TestAuthorizeThrowsUnauthorizedException(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	ae := authErr(t, g.Authorize(ctx, "create", &dummy{}))
	if ae.Message() != "You are not an admin." || ae.Code() != "" {
		t.Fatalf("error = %q %q", ae.Message(), ae.Code())
	}
}

func policyWithCode() *policy {
	return &policy{methods: map[string]method{
		"view": {fn: func(_ context.Context, u any, _ []any) (gate.Response, error) {
			if !u.(*user).IsAdmin {
				return gate.Deny("Not allowed to view as it is not published.").WithCode("unpublished"), nil
			}
			return gate.When(true), nil
		}},
	}}
}

func TestAuthorizeThrowsUnauthorizedExceptionWithCustomStatusCode(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, policyWithCode())
	ae := authErr(t, g.Authorize(ctx, "view", &dummy{}))
	if ae.Message() != "Not allowed to view as it is not published." || ae.Code() != "unpublished" {
		t.Fatalf("error = %q %q", ae.Message(), ae.Code())
	}
}

func TestAuthorizeWithPolicyThatReturnsDeniedResponseObjectThrowsException(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, &policy{methods: map[string]method{
		"create": {fn: func(context.Context, any, []any) (gate.Response, error) {
			return gate.Deny("Not allowed.").WithCode("some_code"), nil
		}},
	}})
	ae := authErr(t, g.Authorize(ctx, "create", &dummy{}))
	if ae.Message() != "Not allowed." || ae.Code() != "some_code" {
		t.Fatalf("error = %q %q", ae.Message(), ae.Code())
	}
}

func TestPolicyThatThrowsAuthorizationExceptionIsCaughtInInspect(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, &policy{methods: map[string]method{
		"create": {fn: func(context.Context, any, []any) (gate.Response, error) {
			return gate.Response{}, gate.NewAuthorizationError("Not allowed.", "some_code").AsNotFound()
		}},
	}})
	r, err := g.Inspect(ctx, "create", &dummy{})
	if err != nil || !r.Denied() || r.Allowed() || r.Message() != "Not allowed." || r.Code() != "some_code" || r.Status() != 404 {
		t.Fatalf("Inspect = %+v, %v", r, err)
	}
}

func TestAuthorizeReturnsAllowedResponse(t *testing.T) {
	g := basicGate(true)
	gate.Policy[*dummy](g, testPolicy())
	r, err := g.Inspect(ctx, "create", &dummy{})
	if err != nil || !r.Allowed() || r.Message() != "" || g.Authorize(ctx, "create", &dummy{}) != nil {
		t.Fatalf("Inspect = %+v, %v", r, err)
	}
}

func TestResponseReturnsResponseWhenAbilityGranted(t *testing.T) {
	g := basicGate(true)
	gate.Policy[*dummy](g, policyWithCode())
	r, _ := g.Inspect(ctx, "view", &dummy{})
	if !r.Allowed() || r.Denied() || r.Message() != "" || r.Code() != "" {
		t.Fatalf("Inspect = %+v", r)
	}
}

func TestResponseReturnsResponseWhenAbilityDenied(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, policyWithCode())
	r, _ := g.Inspect(ctx, "view", &dummy{})
	if r.Allowed() || r.Message() != "Not allowed to view as it is not published." || r.Code() != "unpublished" {
		t.Fatalf("Inspect = %+v", r)
	}
}

func TestAuthorizeReturnsAnAllowedResponseForATruthyReturn(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	r, err := g.Inspect(ctx, "update", &dummy{})
	if err != nil || !r.Allowed() || r.Message() != "" {
		t.Fatalf("Inspect = %+v, %v", r, err)
	}
}

func TestAllowIf(t *testing.T) {
	g := basicGate(false)
	isUser1 := func(_ context.Context, u any) bool { return u.(*user).ID == 1 }

	for name, cond := range map[string]any{
		"true":     true,
		"callback": isUser1,
		"response": gate.Allow("foo").WithCode("bar"),
		"response callback": func(context.Context, any) gate.Response {
			return gate.Allow("quz").WithCode("qux")
		},
		"Callback": gate.Callback(allow),
	} {
		if _, err := g.AllowIf(ctx, cond, gate.Message("foo"), gate.Code("bar")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	r, _ := g.AllowIf(ctx, isUser1, gate.Message("foo"), gate.Code("bar"))
	if r.Message() != "foo" || r.Code() != "bar" {
		t.Errorf("callback response = %+v", r)
	}
	r, _ = g.AllowIf(ctx, func(context.Context, any) gate.Response { return gate.Allow("quz").WithCode("qux") }, gate.Message("foo"))
	if r.Message() != "quz" || r.Code() != "qux" {
		t.Errorf("response callback = %+v", r)
	}
	if _, err := g.ForUser(nil).AllowIf(ctx, true); err != nil {
		t.Error("guest with true:", err)
	}
	r, err := g.AllowIf(ctx, func(_ context.Context, u any) bool { return u != nil }, gate.AllowGuests())
	if err != nil || !r.Allowed() {
		t.Error("guests-accepting callback, authenticated")
	}
	r, err = g.ForUser(nil).AllowIf(ctx, func(_ context.Context, u any) bool { return u == nil }, gate.AllowGuests())
	if err != nil || !r.Allowed() {
		t.Error("guests-accepting callback, guest")
	}
}

func TestAllowIfFails(t *testing.T) {
	g := basicGate(false)
	check := func(name string, g *gate.Gate, cond any, msg, code string) {
		t.Helper()
		_, err := g.AllowIf(ctx, cond, gate.Message("foo"), gate.Code("bar"))
		ae, ok := errors.AsType[*gate.AuthorizationError](err)
		if !ok {
			t.Errorf("%s: err = %v", name, err)
			return
		}
		if ae.Message() != msg || ae.Code() != code {
			t.Errorf("%s: %q %q", name, ae.Message(), ae.Code())
		}
	}
	check("false", g, false, "foo", "bar")
	check("callback false", g, func(context.Context, any) bool { return false }, "foo", "bar")
	check("response denied", g, gate.Deny("foo").WithCode("bar"), "foo", "bar")
	check("callback response denied", g, func(context.Context, any) gate.Response {
		return gate.Deny("quz").WithCode("qux")
	}, "quz", "qux")
	check("Callback undecided", g, gate.Callback(func(context.Context, any, []any) (gate.Response, error) {
		return gate.Response{}, nil
	}), "foo", "bar")
	check("Callback denied response", g, gate.Callback(func(context.Context, any, []any) (gate.Response, error) {
		return gate.Deny("quz"), nil
	}), "quz", "")
	check("guest", g.ForUser(nil), func(context.Context, any) bool { return true }, "foo", "bar")

	if _, err := g.AllowIf(ctx, 42); err == nil {
		t.Error("unsupported condition accepted")
	}
	boom := stderrors.New("boom")
	if _, err := g.AllowIf(ctx, gate.Callback(func(context.Context, any, []any) (gate.Response, error) {
		return gate.Response{}, boom
	})); !stderrors.Is(err, boom) {
		t.Errorf("callback error = %v", err)
	}
}

func TestDenyIf(t *testing.T) {
	g := basicGate(false)
	r, err := g.DenyIf(ctx, func(_ context.Context, u any) bool { return u.(*user).ID != 1 }, gate.Message("foo"), gate.Code("bar"))
	if err != nil || !r.Allowed() || r.Message() != "foo" || r.Code() != "bar" {
		t.Fatalf("DenyIf callback false = %+v %v", r, err)
	}
	for name, cond := range map[string]any{
		"false":    false,
		"guest":    false,
		"response": gate.Allow("foo"),
	} {
		gg := g
		if name == "guest" {
			gg = g.ForUser(nil)
		}
		if _, err := gg.DenyIf(ctx, cond); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := g.DenyIf(ctx, true); err == nil {
		t.Error("DenyIf(true) passed")
	}
	_, err = g.DenyIf(ctx, gate.Deny("foo").WithCode("bar"))
	if ae := authErr(t, err); ae.Message() != "foo" || ae.Code() != "bar" {
		t.Error("DenyIf denied response")
	}
	_, err = g.ForUser(nil).DenyIf(ctx, func(context.Context, any) bool { return false }, gate.Message("foo"), gate.Code("bar"))
	if ae := authErr(t, err); ae.Message() != "foo" || ae.Code() != "bar" {
		t.Error("DenyIf guest")
	}
	r, err = g.ForUser(nil).DenyIf(ctx, func(_ context.Context, u any) bool { return u != nil }, gate.AllowGuests())
	if err != nil || !r.Allowed() {
		t.Error("DenyIf guest-accepting callback")
	}
}

func TestAnyAndNone(t *testing.T) {
	mixed := &policy{methods: map[string]method{"edit": {fn: deny}, "update": {fn: allow}}}
	all := &policy{methods: map[string]method{"edit": {fn: allow}, "update": {fn: allow}}}
	none := &policy{methods: map[string]method{"edit": {fn: deny}, "update": {fn: deny}}}
	abs := []string{"edit", "update"}
	for name, tc := range map[string]struct {
		p                   *policy
		any, none, everyone bool
	}{
		"all":   {all, true, false, true},
		"mixed": {mixed, true, false, false},
		"none":  {none, false, true, false},
	} {
		g := basicGate(false)
		gate.Policy[*dummy](g, tc.p)
		d := &dummy{}
		if g.Any(ctx, abs, d) != tc.any || g.None(ctx, abs, d) != tc.none || g.Check(ctx, abs, d) != tc.everyone {
			t.Errorf("%s: any %v none %v check %v", name, g.Any(ctx, abs, d), g.None(ctx, abs, d), g.Check(ctx, abs, d))
		}
	}
}

func TestHasAbilities(t *testing.T) {
	cases := []struct {
		set   map[string]string
		check []string
		want  bool
	}{
		{map[string]string{"foo": "foo", "bar": "bar"}, []string{"test.foo", "test.bar"}, true},
		{map[string]string{"foo": "foo", "bar": "bar"}, []string{"test.bar", "test.foo", "test.baz"}, false},
		{map[string]string{"foo": "foo", "bar": "bar"}, []string{"test.bar"}, true},
		{map[string]string{"foo": "foo", "bar": "bar"}, []string{"baz"}, false},
		{map[string]string{"foo": "foo", "bar": "bar"}, []string{""}, false},
		{map[string]string{"foo": "foo", "bar": "bar"}, nil, true},
		{nil, []string{""}, false},
		{nil, nil, true},
	}
	for i, tc := range cases {
		g := basicGate(false)
		if tc.set != nil {
			g.Resource("test", resourcePolicy(), tc.set)
		}
		if got := g.Has(tc.check...); got != tc.want {
			t.Errorf("%d: Has(%v) = %v", i, tc.check, got)
		}
	}
	g := basicGate(false).Resource("test", resourcePolicy(), map[string]string{"foo": "foo", "bar": "bar"})
	if got := g.Abilities(); !slices.Equal(got, []string{"test.bar", "test.foo"}) {
		t.Errorf("Abilities = %v", got)
	}
}

func TestDefineMethodForGuests(t *testing.T) {
	g := guestGate()
	p := &policy{methods: map[string]method{"foo": {fn: allow, guests: true}, "bar": {fn: allow}}}
	g.DefineMethod("foo", p, "foo").DefineMethod("bar", p, "bar").DefineMethod("absent", p, "absent")
	if !g.Allows(ctx, "foo") || g.Allows(ctx, "bar") || g.Allows(ctx, "absent") {
		t.Fatal("DefineMethod guests")
	}
}

func TestCanSetDenialResponse(t *testing.T) {
	g := guestGate()
	g.Define("foo", deny, gate.AllowGuests())
	g.DefaultDenialResponse(gate.DenyWithStatus(404, "not_found").WithCode("xyz"))
	r, err := g.Inspect(ctx, "foo", &dummy{})
	if err != nil || !r.Denied() || r.Message() != "not_found" || r.Code() != "xyz" || r.Status() != 404 {
		t.Fatalf("Inspect = %+v, %v", r, err)
	}
	r, _ = g.Inspect(ctx, "undefined")
	if r.Status() != 404 {
		t.Fatal("undecided does not use the default denial")
	}
}

func TestErrorsFailChecks(t *testing.T) {
	boom := stderrors.New("boom")
	var reported []error
	g := basicGate(false).ReportErrorsUsing(func(_ context.Context, err error) { reported = append(reported, err) })
	g.Define("fails", func(context.Context, any, []any) (gate.Response, error) { return gate.Response{}, boom })
	if g.Allows(ctx, "fails") || len(reported) != 1 || !stderrors.Is(reported[0], boom) {
		t.Fatalf("Allows; reported %v", reported)
	}
	if err := g.Authorize(ctx, "fails"); !stderrors.Is(err, boom) {
		t.Fatalf("Authorize = %v", err)
	}

	before := basicGate(false)
	before.Before(func(context.Context, any, string, []any) (gate.Response, error) { return gate.Response{}, boom })
	if _, err := before.Raw(ctx, "x"); !stderrors.Is(err, boom) {
		t.Fatalf("before error = %v", err)
	}
	after := basicGate(false)
	after.After(func(context.Context, any, string, gate.Response, []any) (gate.Response, error) {
		return gate.Response{}, boom
	})
	if _, err := after.Raw(ctx, "x"); !stderrors.Is(err, boom) {
		t.Fatalf("after error = %v", err)
	}
	resolver := gate.New().ResolveUsersUsing(func(context.Context) (any, error) { return nil, boom })
	if _, err := resolver.Inspect(ctx, "x"); !stderrors.Is(err, boom) {
		t.Fatalf("resolver error = %v", err)
	}
	if _, err := resolver.AllowIf(ctx, func(context.Context, any) bool { return true }); !stderrors.Is(err, boom) {
		t.Fatalf("AllowIf resolver error = %v", err)
	}
	if resolver.Allows(ctx, "x") {
		t.Fatal("allowed after a resolver error")
	}
}

// Ported from tests/Integration/Auth/GatePolicyResolutionTest.php.

func TestGateEvaluationEventIsFired(t *testing.T) {
	d := events.New()
	f := events.Fake(t, d)
	g := basicGate(false).UseEvents(d)
	g.Define("foo", allow)
	g.Allows(ctx, "foo", 1)
	events.AssertDispatched(t, f, func(e gate.Evaluated) bool {
		return e.Ability == "foo" && e.Result.Allowed() && e.User.(*user).ID == 1 && slices.Equal(e.Arguments, []any{1})
	})
}

func TestGateEvaluatedUsesContextDispatcher(t *testing.T) {
	d := events.New()
	var seen []string
	events.Listen(d, func(_ context.Context, e gate.Evaluated) error {
		seen = append(seen, e.Ability)
		return nil
	})
	g := basicGate(false)
	g.Allows(events.WithDispatcher(ctx, d), "x")
	if !slices.Equal(seen, []string{"x"}) {
		t.Fatalf("seen %v", seen)
	}

	boom := stderrors.New("listener failed")
	events.Listen(d, func(context.Context, gate.Evaluated) error { return boom })
	if _, err := g.Raw(events.WithDispatcher(ctx, d), "x"); !stderrors.Is(err, boom) {
		t.Fatalf("listener error = %v", err)
	}
}

func TestConcurrentChecksAndDefinitions(t *testing.T) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 100 {
			g.Define("a"+strings.Repeat("x", i%5), allow)
			g.Before(func(context.Context, any, string, []any) (gate.Response, error) { return gate.Response{}, nil })
		}
	}()
	for range 100 {
		g.Allows(ctx, "axx")
		g.Allows(ctx, "update", &dummy{})
	}
	<-done
}

func BenchmarkAllowsPolicy(b *testing.B) {
	g := basicGate(false)
	gate.Policy[*dummy](g, testPolicy())
	d := &dummy{}
	b.ReportAllocs()
	for b.Loop() {
		g.Allows(ctx, "update", d)
	}
}

func BenchmarkAllowsAbility(b *testing.B) {
	g := basicGate(false).Define("foo", allow)
	b.ReportAllocs()
	for b.Loop() {
		g.Allows(ctx, "foo")
	}
}
