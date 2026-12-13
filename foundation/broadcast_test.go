package foundation

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type tenantShipped struct {
	ID int `json:"id"`
}

func (tenantShipped) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private("tenants.1")}
}

type tenant struct{ ID string }

// Source: BroadcastServiceProvider (the manager binding),
// ApplicationBuilder::withBroadcasting (the routes and channels),
// config/broadcasting.php.
func TestBroadcastWiring(t *testing.T) {
	env := map[string]string{"BROADCAST_CONNECTION": "log", "QUEUE_CONNECTION": "sync"}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }).
		WithRouting(func(r *routing.Router) {
			routing.RegisterBinding(r, "tenant", func(_ *http.Ctx, b routing.Binding) (*tenant, error) {
				return &tenant{ID: b.Value}, nil
			})
		}).
		WithBroadcasting(func(m *broadcast.Manager) {
			m.Channel("tenants.{tenant}", func(_ context.Context, _ any, p broadcast.Params) (any, error) {
				tn, _ := broadcast.Param[*tenant](p, "tenant")
				return tn != nil && tn.ID == "1", nil
			})
		}, broadcast.RouteMiddleware("api")))

	m := app.Broadcast()
	if m == nil || broadcast.Default() != m || m.DefaultDriver() != "log" {
		t.Fatalf("manager = %v (default %v)", m, broadcast.Default())
	}
	if got, err := container.Make[*broadcast.Manager](app.Container()); err != nil || got != m {
		t.Errorf("container binding = %v, %v", got, err)
	}
	for _, name := range []string{"log", "null"} {
		if _, err := m.Connection(name); err != nil {
			t.Errorf("connection %s: %v", name, err)
		}
	}
	if _, err := m.Connection("redis"); err != nil {
		t.Errorf("redis connection: %v", err)
	}
	if _, err := m.Connection("pusher"); err == nil || !strings.Contains(err.Error(), "Driver [pusher] is not supported") {
		t.Errorf("pusher without contrib = %v", err)
	}

	// Dispatched broadcast events go through the manager.
	rec := broadcast.NewRecorder()
	m.Set("log", rec)
	if err := events.DispatchTo(context.Background(), app.Events(), tenantShipped{ID: 9}); err != nil {
		t.Fatal(err)
	}
	if msgs := rec.Messages(); len(msgs) != 1 || msgs[0].Channels[0] != "private-tenants.1" {
		t.Errorf("broadcasts = %+v", msgs)
	}

	// Strata model broadcasts go through the manager too: booting the
	// application installs the broadcaster, which delivers on the
	// manager of the application in ctx.
	installed := strata.SetModelBroadcaster(nil)
	if installed == nil {
		t.Fatal("booting the application did not install the model broadcaster")
	}
	strata.SetModelBroadcaster(installed)
	ctx := WithApp(context.Background(), app)
	type post struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	if err := installed(ctx, strata.ModelBroadcast{
		Event: strata.Created, Name: "PostCreated", Channels: []string{"private-Post.7", "posts"},
		Model: &post{ID: 7, Title: "Hi"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := installed(ctx, strata.ModelBroadcast{
		Event: strata.Updated, Name: "post.saved", Channels: []string{"posts"},
		Payload: map[string]any{"id": 7}, AfterCommit: true,
	}); err != nil {
		t.Fatal(err)
	}
	msgs := rec.Messages()
	if len(msgs) != 3 {
		t.Fatalf("broadcasts = %+v", msgs)
	}
	created, saved := msgs[1], msgs[2]
	model, _ := created.Payload["model"].(map[string]any)
	if created.Event != "PostCreated" || strings.Join(created.Channels, ",") != "private-Post.7,posts" ||
		fmt.Sprint(model["id"]) != "7" || model["title"] != "Hi" {
		t.Errorf("model broadcast = %+v", created)
	}
	if saved.Event != "post.saved" || fmt.Sprint(saved.Payload["id"]) != "7" || saved.Payload["model"] != nil {
		t.Errorf("custom payload broadcast = %+v", saved)
	}

	// The auth route binds the channel parameter through the router.
	m.Set("log", broadcast.NewRedisBroadcaster(nil, "", ""))
	m.Channels().ResolveUsersUsing(func(*http.Ctx, string) (any, error) { return &tenant{ID: "u"}, nil })
	for channel, status := range map[string]int{"private-tenants.1": 200, "private-tenants.2": 403} {
		req := httptest.NewRequest(stdhttp.MethodPost, "/broadcasting/auth",
			strings.NewReader(url.Values{"channel_name": {channel}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, req)
		if w.Code != status {
			t.Errorf("%s: %d %s", channel, w.Code, w.Body.String())
		}
	}
}

func TestBroadcastDefaultConfig(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv))
	if app.Broadcast().DefaultDriver() != "null" {
		t.Errorf("default = %q", app.Broadcast().DefaultDriver())
	}
	cfg := broadcast.ConfigFromRepository(app.Config())
	pusher := cfg.Connections["pusher"]
	opts, _ := pusher["options"].(map[string]any)
	if pusher["driver"] != "pusher" || opts["host"] != "api-mt1.pusher.com" || opts["useTLS"] != true {
		t.Errorf("pusher config = %v", pusher)
	}
	if len(cfg.Connections) != 7 || cfg.Connections["mercure"]["driver"] != "mercure" {
		t.Errorf("connections = %v", cfg.Connections)
	}
}
