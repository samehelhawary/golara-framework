# Tutorial: a chat room over WebSockets

This tutorial builds a chat room with Golara's own [WebSocket server](../deeper/websockets.md). Signed-in users see who else is in the room, read each other's messages as they are sent, and see when someone is typing. Nothing is hosted elsewhere: the application and the WebSocket server are the same program, run twice, and the browsers use the standard Pusher JavaScript client.

On the way it uses each part of the server's protocol that a real-time page needs: a presence channel that the application authorizes, events the application broadcasts through the server, events one browser sends to the others directly, and leaving out the sender of a message. The tests run the WebSocket server inside the test and connect to it as two browsers would.

You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)). No external service or account is needed. This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs. Trying the chat yourself (step 9) needs two browser windows.

## How the pieces fit

Three programs take part:

- **The application** serves the pages, stores the messages and decides who may join the room. When a message is sent, it [broadcasts](../deeper/broadcasting.md) an event: the `pusher` driver sends it to the WebSocket server over the server's HTTP API.
- **The WebSocket server** (`ws:start`) holds a WebSocket connection to each open page. It delivers each broadcast to the pages subscribed to its channel, keeps the list of who is in a presence channel, and relays the events that pages send to each other.
- **The browser** connects to the WebSocket server with `pusher-js`. To join the room it asks the application to sign the subscription, at `/broadcasting/auth`, and hands the signature to the server, which checks it with the secret it shares with the application.

The server never asks the application anything: the shared secret is how it knows that a subscription was allowed. The room is a single presence channel, `presence-chat`. A presence channel is a private channel whose members see each other: each member is described by what the application returns when it authorizes them.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new chat --auth=plain --module=example.com/chat
cd chat
golara make:model Message -mf
golara make:event MessageSent --broadcast
golara make:controller ChatController
```

`--auth=plain` creates an application with registration and sign-in: the room is for signed-in users, and each member is shown by their name. The `make:` commands create the files that the next steps fill in: the message model with its migration and factory, the event that carries a message to the other browsers, and the controller.

## 2. Add the WebSocket server

The server and the broadcasting driver that talks to it are [separate modules](../reference/packages.md#separate-modules), so applications that do not use them do not build them:

<!-- tutorial-step -->
```sh
go get github.com/samehelhawary/golara-framework/contrib/wsserver
go get github.com/samehelhawary/golara-framework/contrib/pusher
```

In `bootstrap/app.go`, register the server's console command and the broadcasting driver:

<!-- tutorial-patch bootstrap/app.go
<<<<
	"github.com/samehelhawary/golara-framework/foundation"
====
	"github.com/samehelhawary/golara-framework/contrib/pusher"
	"github.com/samehelhawary/golara-framework/contrib/wsserver"
	"github.com/samehelhawary/golara-framework/foundation"
>>>>
<<<<
		WithCommands(routes.Commands()...).
====
		WithCommands(routes.Commands()...).
		// ws:start runs the WebSocket server.
		WithCommands(wsserver.Command()).
		Booting(func(app *foundation.App) error {
			// The "pusher" broadcasting driver publishes to the server.
			pusher.Register(app.Broadcast())
			return nil
		}).
>>>>
-->
```go ignore
import (
	...
	"github.com/samehelhawary/golara-framework/contrib/pusher"
	"github.com/samehelhawary/golara-framework/contrib/wsserver"
	"github.com/samehelhawary/golara-framework/foundation"
	...
)
...
		WithCommands(routes.Commands()...).
		// ws:start runs the WebSocket server.
		WithCommands(wsserver.Command()).
		Booting(func(app *foundation.App) error {
			// The "pusher" broadcasting driver publishes to the server.
			pusher.Register(app.Broadcast())
			return nil
		}).
```

`wsserver.Command()` adds `ws:start` to the application's commands, so the same binary that serves the pages also runs the server: `go run ./cmd/app` for one, `go run ./cmd/app ws:start` for the other. `pusher.Register` adds the `pusher` driver, which publishes to any server that speaks the Pusher protocol: a hosted one, or this one.

Both sides read the same settings. In `.env`, select the `pusher` connection instead of `log`, and add its credentials and the server's address at the end:

<!-- tutorial-patch .env
<<<<
BROADCAST_CONNECTION=log
====
BROADCAST_CONNECTION=pusher
>>>>
<<<<

====

PUSHER_APP_ID=1
PUSHER_APP_KEY=chat-key
PUSHER_APP_SECRET=chat-secret
PUSHER_HOST=127.0.0.1
PUSHER_PORT=8080
PUSHER_SCHEME=http
WS_ENABLE_CLIENT_MESSAGES=true
>>>>
-->
```sh
BROADCAST_CONNECTION=pusher
...
PUSHER_APP_ID=1
PUSHER_APP_KEY=chat-key
PUSHER_APP_SECRET=chat-secret
PUSHER_HOST=127.0.0.1
PUSHER_PORT=8080
PUSHER_SCHEME=http
WS_ENABLE_CLIENT_MESSAGES=true
```

- The application publishes with the `PUSHER_*` values: the app ID, the key and the secret, and the server's host, port and scheme.
- `ws:start` takes the same app ID, key and secret, so the two agree without more configuration ([Configuration](../deeper/websockets.md#configuration)). It listens on port 8080.
- The key is public: the browser sends it when it connects. The secret stays on the server side, where it signs what the application publishes and the subscriptions it allows.
- `WS_ENABLE_CLIENT_MESSAGES` lets browsers send `client-` events to each other, which the typing indicator of step 8 uses.

## 3. Messages

A message has a sender and a text. Edit the `create_messages_table` file in `database/migrations` (its name starts with today's date):

<!-- tutorial-patch database/migrations/*_create_messages_table.go
<<<<
				t.ID()
				t.Timestamps()
====
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.Text("body")
				t.Timestamps()
>>>>
-->
```go ignore
			return s.Create(ctx, "messages", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.Text("body")
				t.Timestamps()
			})
```

Replace `app/models/message.go`:

<!-- tutorial-file app/models/message.go -->
```go ignore
package models

import (
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Message is one message of the chat room.
//
// Its factory is MessageFactory in database/factories.
//
//golara:model
type Message struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Body   string `db:"body"`
	User   *User  `rel:"belongsTo"`
}
```

Replace `database/factories/message_factory.go`. The tests make messages with it:

<!-- tutorial-file database/factories/message_factory.go -->
```go ignore
package factories

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	models "example.com/chat/app/models"
)

// MessageFactory makes messages. Each call creates a user to send them
// unless For names another sender.
var MessageFactory = factory.New(func(f *factory.F) *models.Message {
	return &models.Message{
		Body: f.Sentence(6),
	}
}).For(factory.Parent(models.MessageRel.User, UserFactory))
```

Generate the model code and run the migrations:

<!-- tutorial-step -->
```sh
golara gen models app/models
go run ./cmd/app migrate
```

## 4. The event

`MessageSent` carries a message to the other members of the room. Replace `app/events/message_sent.go`:

<!-- tutorial-file app/events/message_sent.go -->
```go ignore
package events

import (
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"

	"example.com/chat/app/models"
)

// MessageSent is dispatched when a member sends a message to the room.
type MessageSent struct {
	ID     int64     `json:"id"`
	Body   string    `json:"body"`
	UserID int64     `json:"user_id"`
	Name   string    `json:"name"`
	SentAt time.Time `json:"sent_at"`
}

// NewMessageSent is the event of a saved message sent by user.
func NewMessageSent(m *models.Message, user *models.User) MessageSent {
	return MessageSent{ID: m.ID, Body: m.Body, UserID: user.ID, Name: user.Name, SentAt: m.CreatedAt}
}

// BroadcastOn makes the event broadcast, on the room's presence channel.
func (MessageSent) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Presence("chat")}
}

// BroadcastAs is the name the browser listens for.
func (MessageSent) BroadcastAs() string { return "message.sent" }

// ShouldBroadcastNow sends the broadcast during the dispatch instead of
// queueing it.
func (MessageSent) ShouldBroadcastNow() bool { return true }
```

The event is what the browsers receive, as JSON: the message, and the name of its sender, so that a page can show it without asking the application.

- `BroadcastOn` makes the event broadcast when it is dispatched, on the presence channel `presence-chat`. `broadcast.Presence("chat")` adds the prefix.
- `BroadcastAs` names the event for the browser, which listens for `message.sent`.
- `ShouldBroadcastNow` publishes during the dispatch. Without it the broadcast is a queued job, and messages would wait for a [queue worker](../deeper/queues.md). See [In production](#in-production).

## 5. Who may join the room

A browser may subscribe to `presence-chat` only with the application's signature, which it asks for at `/broadcasting/auth`. The application answers according to a callback registered for the channel. In `bootstrap/app.go`, add `WithBroadcasting` before `WithMiddleware`, and its imports:

<!-- tutorial-patch bootstrap/app.go
<<<<
import (
	"os"
====
import (
	"context"
	"os"
>>>>
<<<<
	"github.com/samehelhawary/golara-framework/contrib/pusher"
====
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/contrib/pusher"
>>>>
<<<<
	"example.com/chat/config"
====
	"example.com/chat/app/models"
	"example.com/chat/config"
>>>>
<<<<
		WithMiddleware(func(m *foundation.Middleware) {
====
		WithBroadcasting(func(m *broadcast.Manager) {
			// Every signed-in user may join the room. A presence channel
			// returns what the other members see of the user.
			m.Channel("chat", broadcast.For(func(ctx context.Context, user *models.User, p broadcast.Params) (any, error) {
				if user == nil {
					return false, nil
				}
				return map[string]any{"id": user.ID, "name": user.Name}, nil
			}))
		}).
		WithMiddleware(func(m *foundation.Middleware) {
>>>>
-->
```go ignore
import (
	"context"
	...
	"github.com/samehelhawary/golara-framework/broadcast"
	...
	"example.com/chat/app/models"
	"example.com/chat/config"
	...
)
...
		WithBroadcasting(func(m *broadcast.Manager) {
			// Every signed-in user may join the room. A presence channel
			// returns what the other members see of the user.
			m.Channel("chat", broadcast.For(func(ctx context.Context, user *models.User, p broadcast.Params) (any, error) {
				if user == nil {
					return false, nil
				}
				return map[string]any{"id": user.ID, "name": user.Name}, nil
			}))
		}).
```

`WithBroadcasting` registers the callbacks and the `/broadcasting/auth` route, with the `web` middleware, so the session tells it who is asking. The pattern is matched without the `presence-` prefix. `broadcast.For` passes the signed-in user as a `*models.User`, or nil for a guest.

For a presence channel, the callback's answer is the member: anything but `false` or nil lets the user in, and the value is what every other member sees of them. The application signs it together with the user's ID and the connection's socket ID, so a browser cannot claim another name or join for another connection.

## 6. The controller

Replace `app/http/controllers/chat_controller.go`:

<!-- tutorial-file app/http/controllers/chat_controller.go -->
```go ignore
package controllers

import (
	"slices"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/database/strata"
	golaraevents "github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/validation"

	"example.com/chat/app/events"
	"example.com/chat/app/models"
	"example.com/chat/resources/views"
)

// ChatController shows the chat room and sends its messages.
type ChatController struct{ Controller }

// Index is the room, with its last 50 messages.
func (ChatController) Index(c *http.Ctx) error {
	messages, err := strata.Query[*models.Message](c).
		With(models.MessageRel.User).
		OrderByDesc(models.MessageColID).
		Limit(50).
		Get(c)
	if err != nil {
		return err
	}
	slices.Reverse(messages) // oldest first
	return http.RenderView(c, 200, views.Chat, views.ChatData{Messages: messages})
}

// Store saves a message and broadcasts it to the other members.
func (ChatController) Store(c *http.Ctx) error {
	user, err := currentUser(c)
	if err != nil {
		return err
	}
	input, err := validation.ValidateRequest(c, validation.Rules{
		"body": "required|string|max:500",
	})
	if err != nil {
		return err
	}
	message := &models.Message{UserID: user.ID, Body: input["body"].(string)}
	if err := strata.Save(c, message); err != nil {
		return err
	}
	sent := events.NewMessageSent(message, user)
	if err := golaraevents.Dispatch(broadcast.ToOthers(c), sent); err != nil {
		return err
	}
	return c.JSON(201, sent)
}
```

`golaraevents` is the framework's `events` package, imported under another name because the application's own package of events has the same name. `currentUser` is the starter's helper in `profile_controller.go`, in the same package.

`Index` renders the room with its last 50 messages, oldest first. `With(models.MessageRel.User)` loads the senders in one more query, for the names.

`Store` validates and saves the message, then dispatches `MessageSent`. The dispatch publishes it to the WebSocket server, which delivers it to every page in the room, except one: `broadcast.ToOthers(c)` leaves out the connection named by the request's `X-Socket-ID` header. The page sends its own socket ID there and adds its own message from the response, so the sender does not get it twice. The response is the event itself, with status 201.

## 7. The routes

In `routes/web.go`, register the room and its messages before `Auth(r)`:

<!-- tutorial-patch routes/web.go
<<<<
	Auth(r)
}
====
	r.Group(func(r *routing.Router) {
		r.Get("/chat", controllers.ChatController{}.Index).As("chat")
		r.Post("/chat/messages", controllers.ChatController{}.Store).As("chat.messages.store")
	}, routing.Middleware("auth"))

	Auth(r)
}
>>>>
-->
```go ignore
	r.Group(func(r *routing.Router) {
		r.Get("/chat", controllers.ChatController{}.Index).As("chat")
		r.Post("/chat/messages", controllers.ChatController{}.Store).As("chat.messages.store")
	}, routing.Middleware("auth"))
```

and link the room from the navigation bar, in `resources/views/layouts/app.katana.html`:

<!-- tutorial-patch resources/views/layouts/app.katana.html
<<<<
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
====
<a href="{{ route("dashboard") }}" @class(["active" => routeIs(w, "dashboard")])>Dashboard</a>
<a href="{{ route("chat") }}" @class(["active" => routeIs(w, "chat")])>Chat</a>
>>>>
-->
```html
<a href="{{ route("chat") }}" @class(["active" => routeIs(w, "chat")])>Chat</a>
```

## 8. The page

Create `resources/views/chat.katana.html`:

<!-- tutorial-file resources/views/chat.katana.html -->
```html
@use("example.com/chat/app/models")
@props(messages []*models.Message)
@extends("layouts.app", {title: "Chat"})
@section("content")
<section class="panel">
<p class="muted">Online: <span id="members">-</span></p>
<ul id="messages">
@foreach(messages as m)
<li><strong>{{ m.User.Name }}</strong> {{ m.Body }}</li>
@endforeach
</ul>
<p class="muted" id="typing">&nbsp;</p>
<form id="send">
<input name="body" autocomplete="off" maxlength="500" required>
<button type="submit">Send</button>
</form>
<p class="muted" id="connection">Connecting...</p>
</section>
<script src="https://cdn.jsdelivr.net/npm/pusher-js@8.4.0/dist/web/pusher.min.js"></script>
<script>
const csrf = @json(csrf_token());
const pusher = new Pusher(@json(config("broadcasting.connections.pusher.key")), {
  wsHost: @json(config("broadcasting.connections.pusher.options.host")),
  wsPort: @json(config("broadcasting.connections.pusher.options.port")),
  forceTLS: false,
  enabledTransports: ["ws"],
  cluster: "",
  channelAuthorization: {
    endpoint: "/broadcasting/auth",
    transport: "ajax",
    headers: {"X-CSRF-TOKEN": csrf},
  },
});

const list = document.getElementById("messages");
const typing = document.getElementById("typing");
const connection = document.getElementById("connection");

function addMessage(name, body) {
  const item = document.createElement("li");
  const who = document.createElement("strong");
  who.textContent = name;
  item.append(who, " ", body);
  list.append(item);
}

pusher.connection.bind("state_change", (states) => {
  connection.textContent = states.current === "connected" ? "Live" : "Connecting...";
});

// Leave the room when the page is left. A page kept in the browser's
// back-forward cache would otherwise stay connected, and count as
// online, until the server's ping timed out.
window.addEventListener("pagehide", () => pusher.disconnect());
window.addEventListener("pageshow", (e) => {
  if (e.persisted) location.reload(); // back to the page: start afresh
});

const room = pusher.subscribe("presence-chat");

function showMembers() {
  const names = [];
  room.members.each((member) => names.push(member.info.name));
  document.getElementById("members").textContent = names.join(", ");
}
room.bind("pusher:subscription_succeeded", showMembers);
room.bind("pusher:member_added", showMembers);
room.bind("pusher:member_removed", showMembers);
room.bind("pusher:subscription_error", () => {
  connection.textContent = "Could not join the room";
});

room.bind("message.sent", (message) => {
  addMessage(message.name, message.body);
  typing.innerHTML = "&nbsp;";
});

let typingTimer;
room.bind("client-typing", (data, meta) => {
  const member = room.members.get(meta.user_id);
  typing.textContent = (member ? member.info.name : "Someone") + " is typing...";
  clearTimeout(typingTimer);
  typingTimer = setTimeout(() => { typing.innerHTML = "&nbsp;"; }, 3000);
});

const form = document.getElementById("send");
let lastTyping = 0;
form.body.addEventListener("input", () => {
  if (room.subscribed && Date.now() - lastTyping > 2000) {
    room.trigger("client-typing", {});
    lastTyping = Date.now();
  }
});

form.addEventListener("submit", async (e) => {
  e.preventDefault();
  const response = await fetch(@json(route("chat.messages.store")), {
    method: "POST",
    headers: {
      "Accept": "application/json",
      "Content-Type": "application/json",
      "X-CSRF-TOKEN": csrf,
      "X-Socket-ID": pusher.connection.socket_id,
    },
    body: JSON.stringify({body: form.body.value}),
  });
  if (!response.ok) {
    connection.textContent = "The message was not sent (" + response.status + ")";
    return;
  }
  const message = await response.json();
  addMessage(message.name, message.body);
  form.reset();
  lastTyping = 0;
});
</script>
@endsection
```

The page renders the stored messages, then the script takes over. It loads `pusher-js` from a CDN to keep the tutorial short; an application with a [frontend build](../basics/assets.md) installs it from npm instead.

- **Connecting.** `new Pusher(key, options)` connects to the WebSocket server at the host and port of the `pusher` connection's configuration, which the view reads with `config(...)`. `@json` writes each value as a JavaScript literal. `channelAuthorization` is where `pusher-js` asks for the signatures of private and presence channels: `/broadcasting/auth`, with the page's CSRF token, since it is a `POST` to a `web` route.
- **Joining.** `pusher.subscribe("presence-chat")` asks the application to sign the subscription, then sends it to the server. Once the server accepts it, `room.members` holds everyone in the room, each with the `info` the channel callback of step 5 returned, and `pusher:member_added` and `pusher:member_removed` announce arrivals and departures. A user with two tabs open counts once.
- **Messages.** `room.bind("message.sent", ...)` receives the event of step 4. Each message is added with `textContent`, so a message cannot inject HTML into the page.
- **Typing.** While a member types, the page sends a `client-typing` event at most every two seconds. Client events go from the browser to the server and on to the other members, without passing through the application. On a presence channel the server adds the sender's `user_id`, so the receiving page looks the name up in `room.members` rather than trusting a name in the event.
- **Sending.** The form posts the message with `fetch`, with the CSRF token and `X-Socket-ID: pusher.connection.socket_id`, which is how `broadcast.ToOthers` in step 6 knows which connection to leave out. The page then shows the message from the response.
- **Leaving.** When the browser leaves the page it may keep it, frozen, in its back-forward cache, and with it the open connection: the user would stay in the room until the server's ping went unanswered, a minute and a half later. Disconnecting on `pagehide` makes them leave at once, and a page brought back from the cache reloads.

Compile the views and check the whole application:

<!-- tutorial-step -->
```sh
golara gen views
go build ./...
go vet ./...
```

## 9. Try it

In `database/seeders/database_seeder.go`, create two users instead of the starter's one:

<!-- tutorial-patch database/seeders/database_seeder.go
<<<<
import (
	"context"

====
import (
	"context"
	"strings"

>>>>
<<<<
	_, err := factories.UserFactory.CreateOne(ctx, map[string]any{
		"name":  "Test User",
		"email": "test@example.com",
	})
	return err
====
	for _, name := range []string{"Alice", "Bob"} {
		if _, err := factories.UserFactory.CreateOne(ctx, map[string]any{
			"name":  name,
			"email": strings.ToLower(name) + "@example.com",
		}); err != nil {
			return err
		}
	}
	return nil
>>>>
-->
```go ignore
func (DatabaseSeeder) Run(ctx context.Context) error {
	// _, err := factories.UserFactory.Count(10).Create(ctx)

	for _, name := range []string{"Alice", "Bob"} {
		if _, err := factories.UserFactory.CreateOne(ctx, map[string]any{
			"name":  name,
			"email": strings.ToLower(name) + "@example.com",
		}); err != nil {
			return err
		}
	}
	return nil
}
```

<!-- tutorial-step -->
```sh
go run ./cmd/app db:seed
```

Start the WebSocket server in one terminal:

<!-- tutorial-step
go run ./cmd/app help ws:start
-->
```sh
go run ./cmd/app ws:start
```

```text
   INFO  Starting server on 0.0.0.0:8080.
```

and the application in a second one:

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

The room needs two users, so two browsers that do not share cookies: a normal window and a private one, or two different browsers. In the first, open http://localhost:8000/login and sign in as `alice@example.com` with the password `password`, then click **Chat**. In the second, sign in as `bob@example.com` and open the chat as well.

- Both pages say "Live", and "Online: Alice, Bob". Alice's list changed by itself when Bob came in.
- Type in Bob's window: Alice's page shows "Bob is typing..." for three seconds.
- Send a message from Bob's window: it appears in both, once in each.
- Close Bob's window: Alice's list goes back to "Online: Alice".

### What goes over the wire

Stop the WebSocket server with Ctrl+C and start it again with `--debug`, which logs every frame it sends and receives:

```sh
go run ./cmd/app ws:start --debug
```

The pages reconnect by themselves. Send a message from Bob's window and the log shows, shortened:

```text
level=DEBUG msg="wsserver: send" socket_id=535883713.673180997 frame="{\"event\":\"message.sent\",\"channel\":\"presence-chat\",\"data\":\"{\\\"body\\\":\\\"Hi Alice\\\",\\\"id\\\":1,\\\"name\\\":\\\"Bob\\\",...}\"}"
```

One `send`, to Alice's connection: Bob's was left out. Typing gives a `receive` from Bob's connection and a `send` to Alice's, with `"user_id":"2"` added by the server. Joining shows the `pusher:subscribe` frame with the application's signature in `auth`, and the `pusher_internal:subscription_succeeded` answer with the members.

Stop both programs with Ctrl+C.

## 10. Tests

The first tests check the application's side with the test client, like any feature test. Create `tests/feature/chat_test.go`:

<!-- tutorial-file tests/feature/chat_test.go -->
```go ignore
package feature

import (
	"strings"
	"testing"

	golaraevents "github.com/samehelhawary/golara-framework/events"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/chat/app/events"
	"example.com/chat/bootstrap"
	"example.com/chat/database/factories"
)

func TestTheRoomIsForSignedInUsers(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	message, err := factories.MessageFactory.CreateOne(app.Context(), map[string]any{"body": "Good morning"})
	if err != nil {
		t.Fatal(err)
	}
	user, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	app.Get("/chat").AssertRedirect("/login")
	app.ActingAs(user).Get("/chat").
		AssertOk().
		AssertSee("Good morning").
		AssertSee(message.User.Name)
}

func TestSendingAMessage(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	fake := gtest.FakeEvents(app)
	user, err := factories.UserFactory.CreateOne(app.Context(), map[string]any{"name": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	app.ActingAs(user)

	app.PostJSON("/chat/messages", map[string]any{"body": ""}).AssertUnprocessable()
	app.PostJSON("/chat/messages", map[string]any{"body": strings.Repeat("x", 501)}).AssertUnprocessable()
	golaraevents.AssertNotDispatched[events.MessageSent](t, fake)

	app.PostJSON("/chat/messages", map[string]any{"body": "Hello"}).
		AssertCreated().
		AssertJSONPath("name", "Alice").
		AssertJSONPath("body", "Hello")

	app.AssertDatabaseHas("messages", map[string]any{"user_id": user.ID, "body": "Hello"})
	golaraevents.AssertDispatched(t, fake, func(e events.MessageSent) bool {
		return e.UserID == user.ID && e.Body == "Hello"
	})
}
```

- `TestTheRoomIsForSignedInUsers`: a guest is sent to the login page; a user sees the stored messages and their senders.
- `TestSendingAMessage` replaces the dispatcher with `gtest.FakeEvents`, which records events instead of broadcasting them. An empty or too long message is a 422 and dispatches nothing; a valid one is saved, answered with 201 and the event, and dispatched once.

The second file tests the real thing: the WebSocket server runs inside the test, and two connections play the part of Alice's and Bob's pages, speaking the Pusher protocol as `pusher-js` does. Create `tests/feature/realtime_test.go`:

<!-- tutorial-file tests/feature/realtime_test.go -->
```go ignore
package feature

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/samehelhawary/golara-framework/contrib/wsserver"
	gtest "github.com/samehelhawary/golara-framework/testing"

	"example.com/chat/app/models"
	"example.com/chat/bootstrap"
	"example.com/chat/database/factories"
)

// startServer runs the WebSocket server in the test, and points the
// application's "pusher" connection at it with the same credentials.
func startServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv, err := wsserver.New(wsserver.Config{Apps: []wsserver.App{{
		ID: "1", Key: "test-key", Secret: "test-secret", EnableClientMessages: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	u, _ := url.Parse(ts.URL)
	t.Setenv("BROADCAST_CONNECTION", "pusher")
	t.Setenv("PUSHER_APP_ID", "1")
	t.Setenv("PUSHER_APP_KEY", "test-key")
	t.Setenv("PUSHER_APP_SECRET", "test-secret")
	t.Setenv("PUSHER_HOST", u.Hostname())
	t.Setenv("PUSHER_PORT", u.Port())
	t.Setenv("PUSHER_SCHEME", "http")
	return ts
}

// frame is one message of the Pusher protocol.
type frame struct {
	Event   string          `json:"event"`
	Channel string          `json:"channel,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	UserID  string          `json:"user_id,omitempty"`
}

// decode reads the frame's data into v. The server sends its own data as
// a JSON string holding JSON, and client events as they were sent.
func (f frame) decode(t *testing.T, v any) {
	t.Helper()
	data := []byte(f.Data)
	var s string
	if json.Unmarshal(data, &s) == nil {
		data = []byte(s)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", f.Event, err)
	}
}

// browser is what pusher-js does in the page: one connection to the
// server, as one signed-in user.
type browser struct {
	t        *testing.T
	conn     *websocket.Conn
	frames   chan frame
	socketID string
}

func connect(t *testing.T, ts *httptest.Server) *browser {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/app/test-key?protocol=7", nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{t: t, conn: conn, frames: make(chan frame, 16)}
	go func() {
		defer close(b.frames)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var f frame
			if json.Unmarshal(data, &f) == nil {
				b.frames <- f
			}
		}
	}()
	t.Cleanup(func() { _ = conn.CloseNow() })

	var established struct {
		SocketID string `json:"socket_id"`
	}
	b.expect("pusher:connection_established").decode(t, &established)
	b.socketID = established.SocketID
	return b
}

func (b *browser) send(event, channel string, data any) {
	b.t.Helper()
	msg, _ := json.Marshal(map[string]any{"event": event, "channel": channel, "data": data})
	if err := b.conn.Write(context.Background(), websocket.MessageText, msg); err != nil {
		b.t.Fatal(err)
	}
}

// expect returns the next frame named event, skipping the others.
func (b *browser) expect(event string) frame {
	b.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case f, ok := <-b.frames:
			if !ok {
				b.t.Fatalf("the connection closed while waiting for %s", event)
			}
			if f.Event == event {
				return f
			}
		case <-timeout:
			b.t.Fatalf("no %s within 5s", event)
		}
	}
}

// expectNone fails if a frame named event arrives within a short wait.
func (b *browser) expectNone(event string) {
	b.t.Helper()
	timeout := time.After(300 * time.Millisecond)
	for {
		select {
		case f, ok := <-b.frames:
			if ok && f.Event == event {
				b.t.Fatalf("unexpected %s: %s", event, f.Data)
			}
		case <-timeout:
			return
		}
	}
}

// join subscribes to the room as user: the application signs the
// subscription, as /broadcasting/auth does for the page.
func (b *browser) join(app *gtest.App, user *models.User) {
	b.t.Helper()
	var signed struct {
		Auth        string `json:"auth"`
		ChannelData string `json:"channel_data"`
	}
	app.ActingAs(user).
		Post("/broadcasting/auth", map[string]any{"channel_name": "presence-chat", "socket_id": b.socketID}).
		AssertOk().
		DecodeJSON(&signed)
	b.send("pusher:subscribe", "", map[string]any{
		"channel": "presence-chat", "auth": signed.Auth, "channel_data": signed.ChannelData,
	})
	b.expect("pusher_internal:subscription_succeeded")
}

func TestTheRoomLive(t *testing.T) {
	ts := startServer(t)
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	alice, err := factories.UserFactory.CreateOne(app.Context(), map[string]any{"name": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	bob, err := factories.UserFactory.CreateOne(app.Context(), map[string]any{"name": "Bob"})
	if err != nil {
		t.Fatal(err)
	}

	// Alice joins, then Bob: Alice hears that Bob came in.
	a := connect(t, ts)
	a.join(app, alice)
	b := connect(t, ts)
	b.join(app, bob)
	var added struct {
		UserInfo struct {
			Name string `json:"name"`
		} `json:"user_info"`
	}
	a.expect("pusher_internal:member_added").decode(t, &added)
	if added.UserInfo.Name != "Bob" {
		t.Errorf("member_added for %q, want Bob", added.UserInfo.Name)
	}

	// Bob types: the server relays the client event to Alice, marked
	// with Bob's user ID.
	b.send("client-typing", "presence-chat", map[string]any{})
	if typing := a.expect("client-typing"); typing.UserID != jsonID(bob.ID) {
		t.Errorf("client-typing from %q, want Bob (%d)", typing.UserID, bob.ID)
	}

	// Bob sends a message from his page, which names its socket: Alice
	// receives it, and Bob's own connection does not.
	app.ActingAs(bob).
		WithHeader("X-Socket-ID", b.socketID).
		PostJSON("/chat/messages", map[string]any{"body": "Hi Alice"}).
		AssertCreated()
	var message struct {
		Body string `json:"body"`
		Name string `json:"name"`
	}
	a.expect("message.sent").decode(t, &message)
	if message.Body != "Hi Alice" || message.Name != "Bob" {
		t.Errorf("message.sent %+v", message)
	}
	b.expectNone("message.sent")

	// Bob closes his page: Alice hears that he left.
	_ = b.conn.Close(websocket.StatusGoingAway, "")
	a.expect("pusher_internal:member_removed")
}

func TestAGuestCannotJoinTheRoom(t *testing.T) {
	ts := startServer(t)
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	b := connect(t, ts)

	app.Post("/broadcasting/auth", map[string]any{"channel_name": "presence-chat", "socket_id": b.socketID}).
		AssertForbidden()

	// Without the application's signature the server refuses the
	// subscription.
	b.send("pusher:subscribe", "", map[string]any{
		"channel": "presence-chat", "auth": "test-key:forged", "channel_data": `{"user_id":"1"}`,
	})
	b.expect("pusher:error")
}

func jsonID(id int64) string { return strconv.FormatInt(id, 10) }
```

<!-- tutorial-step -->
```sh
go test ./...
```

- `startServer` builds the server with `wsserver.New` and serves its `Handler` with `httptest`, on a free port. Process environment variables take precedence over `.env.testing`, so `t.Setenv` points the application's `pusher` connection at it, with the server's credentials, before `gtest.NewApp` boots the application.
- `connect` opens a WebSocket connection to `/app/{key}`, as `pusher-js` does, and reads the socket ID from the server's first frame, `pusher:connection_established`. A goroutine reads the frames into a channel, and `expect` waits for the next frame of a given name.
- `join` does what `pusher-js` does for a presence channel: it asks the application to sign the subscription, here through the test client as the user, and sends `pusher:subscribe` with the signature to the server.
- `TestTheRoomLive` goes through the room's whole life: Alice hears Bob join, receives his typing event marked with his user ID, receives his message while his own connection does not, and hears him leave when his connection closes.
- `TestAGuestCannotJoinTheRoom` checks both locks: the application refuses to sign for a guest, and the server refuses a subscription whose signature was not made with the secret.

The test client and the WebSocket server run in the test's process, so the tests need no ports of their own and no running server.

## In production

- **Queue the broadcasts.** Remove `ShouldBroadcastNow` and run a [queue worker](../deeper/queues.md), so that a slow or restarting WebSocket server never delays or fails a request. The message is saved either way; the broadcast follows a moment later.
- **Run the server under a supervisor**, as for queue workers, and stop it with SIGTERM: it closes the connections with a code that tells the browsers to reconnect.
- **TLS and the browser's address.** Put the server behind the same reverse proxy as the application ([Behind a reverse proxy](../deeper/websockets.md#behind-a-reverse-proxy)). The browser then connects to your domain on port 443 with `forceTLS: true`, while the application keeps publishing to the server's internal address: give the page its own host and port instead of the `pusher` connection's.
- **Allowed origins.** Set `WS_ALLOWED_ORIGINS` to your domains, so that other sites cannot open connections with your key.
- **More than one server process.** Turn on [scaling with Redis](../deeper/websockets.md#scaling-with-redis): events, presence members and channel counts are then shared, and a member connected through two processes still counts once.

## Where next

- [WebSocket server](../deeper/websockets.md): configuration, the HTTP API, connection limits, scaling and testing.
- [Broadcasting](../deeper/broadcasting.md): channels, model broadcasting and the other drivers.
- The [live updates tutorial](live-updates.md) pushes changes to a page with server-sent events, which need no second program.
- [Events](../deeper/events.md): listeners, queued listeners and events dispatched after a transaction commits.
