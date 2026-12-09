package foundation

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session/dbsession"
	"github.com/samehelhawary/golara-framework/validation"
)

type registerForm struct {
	Email string `json:"email"`
}

func (*registerForm) Rules() validation.RuleList {
	return validation.RuleList{{Attribute: "email", Rules: "required|email|unique:users,email"}}
}

// TestUniqueRuleAndDatabaseSessionThroughKernel runs the unique rule
// against a real SQLite table and keeps the session in the database
// across requests.
func TestUniqueRuleAndDatabaseSessionThroughKernel(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey, "DB_DATABASE": dbPath, "SESSION_DRIVER": "database"}, func(r *routing.Router) {
		r.Group(func(r *routing.Router) {
			r.Post("/register", func(c *http.Ctx) error {
				f, err := validation.Validated[registerForm](c)
				if err != nil {
					return err
				}
				return c.String(201, "welcome "+f.Email)
			})
		}, routing.Middleware("api"))
		r.Group(func(r *routing.Router) {
			r.Get("/visit", func(c *http.Ctx) error {
				n, _ := c.Session().Get("visits")
				count, _ := n.(float64)
				c.Session().Put("visits", count+1)
				b, _ := json.Marshal(count + 1)
				return c.String(200, string(b))
			})
		}, routing.Middleware("web"))
	})
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	ctx := context.Background()
	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	s := schema.For(conn)
	if err := s.Create(ctx, "users", func(t *schema.Blueprint) { t.ID(); t.String("email") }); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "sessions", dbsession.Columns); err != nil {
		t.Fatal(err)
	}
	if err := query.Table(conn, "users").Insert(ctx, map[string]any{"email": "taylor@laravel.com"}); err != nil {
		t.Fatal(err)
	}

	cl := &client{t: t, app: app, cookies: map[string]string{}}
	w := cl.do("POST", "/register", url.Values{"email": {"taylor@laravel.com"}}, "Accept", "application/json")
	if w.Code != 422 || !strings.Contains(w.Body.String(), "The email has already been taken.") {
		t.Fatalf("taken = %d %s", w.Code, w.Body.String())
	}
	if w = cl.do("POST", "/register", url.Values{"email": {"otwell@laravel.com"}}, "Accept", "application/json"); w.Code != 201 {
		t.Fatalf("free = %d %s", w.Code, w.Body.String())
	}

	// The session persists in the sessions table across requests.
	for _, want := range []string{"1", "2"} {
		if w = cl.do("GET", "/visit", nil); w.Body.String() != want {
			t.Fatalf("visit = %d %q, want %q", w.Code, w.Body.String(), want)
		}
	}
	n, err := query.Table(conn, "sessions").Count(ctx)
	if err != nil || n != 1 {
		t.Fatalf("sessions rows = %d %v", n, err)
	}
	rec, _, _ := query.Table(conn, "sessions").First(ctx)
	if rec.Value("ip_address") == nil || rec.Value("user_agent") == nil {
		t.Errorf("row = %v", rec.Map())
	}
}

func TestMakeSessionTable(t *testing.T) {
	a := consoleApp(t)
	out, code := call(t, a, "make:session-table")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Migration created successfully.")
	files, _ := filepath.Glob(filepath.Join(a.DatabasePath("migrations"), "*_create_sessions_table.go"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(files[0]), ".go")
	want := strings.ReplaceAll(strings.ReplaceAll(sessionTableStub, "{{ migration }}", name), "{{ table }}", "sessions")
	if string(got) != want {
		t.Errorf("migration =\n%s\nwant\n%s", got, want)
	}
	out, code = call(t, a, "session:table")
	if code != 1 {
		t.Errorf("second run code = %d", code)
	}
	wantContains(t, out, "Migration already exists.")
}
