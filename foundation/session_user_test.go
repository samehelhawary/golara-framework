package foundation

import (
	"context"
	"net/url"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/session/dbsession"
)

// The database session driver stores the signed-in user's id in user_id,
// and clears it when the user signs out, as the source framework does.
func TestDatabaseSessionsKnowTheirUser(t *testing.T) {
	for _, provider := range []string{"database", "strata"} {
		t.Run(provider, func(t *testing.T) {
			app, _ := authApp(t, provider, "database")
			ctx := context.Background()
			conn, err := app.DB().Connection()
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.For(conn).Create(ctx, "sessions", dbsession.Columns); err != nil {
				t.Fatal(err)
			}
			userIDs := func() []any {
				rows, err := query.Table(conn, "sessions").Pluck(ctx, "user_id")
				if err != nil {
					t.Fatal(err)
				}
				return rows
			}

			browser := &client{t: t, app: app, cookies: map[string]string{}}
			if w := browser.do("GET", "/login", nil); w.Code != 200 {
				t.Fatalf("login form = %d", w.Code)
			}
			if ids := userIDs(); len(ids) != 1 || ids[0] != nil {
				t.Fatalf("a guest's session has user_id %v, want nil", ids)
			}
			w := browser.do("POST", "/login", url.Values{"email": {"taylor@example.com"}, "password": {"secret"}})
			if w.Code != 302 {
				t.Fatalf("login = %d %s", w.Code, w.Body.String())
			}
			browser.do("GET", "/dashboard", nil)
			if ids := userIDs(); len(ids) != 1 || toInt(ids[0]) != 1 {
				t.Fatalf("after the login the session has user_id %v, want 1", ids)
			}
			browser.do("POST", "/logout", nil)
			found := false
			for _, id := range userIDs() {
				found = found || id != nil
			}
			if found {
				t.Fatalf("after the logout the sessions still have user_id %v", userIDs())
			}
		})
	}
}

func toInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	}
	return -1
}
