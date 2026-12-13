# Add a custom notification channel

Use this when a notification must reach a place the built-in channels do not cover: a chat room, an incident tool, a partner's webhook. The example adds a `chat` channel that posts JSON to a webhook URL that each user sets. [Notifications](../deeper/notifications.md#custom-channels) describes the channel contract; this page builds a complete one with the [HTTP client](../deeper/http-client.md) and tests it.

## The channel

A channel is a value with a `Send(ctx, notify.Delivery) (any, error)` method. It reads its message from a method of the notification, found through an interface, and the destination from the notifiable's route:

```go group=chat
// ChatMessage is the JSON the chat channel posts.
type ChatMessage struct {
	Text  string `json:"text"`
	Color string `json:"color,omitempty"`
}

// ChatNotification is what the chat channel needs from a notification.
type ChatNotification interface {
	ToChat(ctx context.Context, notifiable any) (ChatMessage, error)
}

// ChatChannel posts notifications to the notifiable's webhook URL.
type ChatChannel struct {
	Timeout time.Duration
}

func (ch ChatChannel) Send(ctx context.Context, d notify.Delivery) (any, error) {
	n, ok := d.Notification.(ChatNotification)
	if !ok {
		return nil, notify.ErrMissingMethod
	}
	url, _ := d.Route(ctx).(string)
	if url == "" {
		return nil, nil // no webhook: nothing to send
	}
	msg, err := n.ToChat(ctx, d.Notifiable)
	if err != nil {
		return nil, err
	}
	resp, err := client.New().Timeout(ch.Timeout).Retry(3, time.Second).Post(ctx, url, msg)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	return resp.Status(), nil
}
```

`Post` encodes the message as JSON. With `Retry`, a server error or a failed connection is tried again after a second, up to three attempts, and a response that still fails comes back as a `*client.RequestError`; `notify.Send` returns it. The request uses the `ctx` the channel receives, which is what lets the test's HTTP fake see it. The first return value, the status, is handed to the `NotificationSent` event and to the notification's `AfterSending` method.

Register the channel under its name when the application boots, in `app/providers/app_service_provider.go`:

```go group=chat
type AppServiceProvider struct{}

func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	app.Notifications().Extend("chat", ChatChannel{Timeout: 5 * time.Second})
	return nil
}
```

## Routing per user

Each user stores a webhook URL in a nullable `chat_webhook_url` column (`t.String("chat_webhook_url").Nullable()` in a migration, and a `ChatWebhookURL *string` field on the model). The model's `RouteNotificationFor` returns it for the `chat` channel:

```go group=chat
func (u *User) RouteNotificationFor(_ context.Context, channel string, _ notify.Notification) any {
	switch channel {
	case notify.Mail:
		return u.Email
	case "chat":
		if u.ChatWebhookURL != nil {
			return *u.ChatWebhookURL
		}
	}
	return nil
}
```

For a destination that is not a user, such as the team's room, send on demand: `notify.Route("chat", url).Notify(ctx, n)` posts to `url`.

## A notification that uses it

The notification names the channel in `Via` and implements `ToChat`. Users without a webhook get an email instead; anyone else, including an on-demand route, gets the chat message:

```go group=chat
// DeploymentFinished reports the end of a deployment.
type DeploymentFinished struct {
	Version string
	OK      bool
}

func (n DeploymentFinished) Via(ctx context.Context, notifiable any) []string {
	if u, ok := notifiable.(*User); ok && u.ChatWebhookURL == nil {
		return []string{notify.Mail}
	}
	return []string{"chat"}
}

func (n DeploymentFinished) ToChat(ctx context.Context, notifiable any) (ChatMessage, error) {
	if !n.OK {
		return ChatMessage{Text: "Deploying " + n.Version + " failed.", Color: "danger"}, nil
	}
	return ChatMessage{Text: "Deployed " + n.Version + ".", Color: "good"}, nil
}

func (n DeploymentFinished) ToMail(ctx context.Context, notifiable any) (notify.MailContent, error) {
	return notify.NewMail().Line("Deployed " + n.Version + "."), nil
}
```

## Testing it

Test the channel itself with the HTTP client fake: the notification is really sent, and the fake answers the webhook. Here the first answer is a 503, so the test also checks the retry. `gtest.FakeSleep` makes the retry's pause return at once and records it:

```go group=chat
func TestChatChannelPostsJSON(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	sleeps := gtest.FakeSleep(app)
	chat := gtest.FakeHTTP(app, client.FakeMap{
		"chat.example.com/hooks/*": client.Sequence().PushStatus(503).Push("ok"),
	}).PreventStrayRequests()

	u, err := factories.UserFactory.Set("chat_webhook_url", "https://chat.example.com/hooks/T1").CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := notify.Send(app.Context(), u, DeploymentFinished{Version: "v1.4.0", OK: true}); err != nil {
		t.Fatal(err)
	}

	chat.AssertSentCount(t, 2) // the 503, then the retry
	chat.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
		return r.Method() == "POST" && r.URL() == "https://chat.example.com/hooks/T1" &&
			r.IsJSON() && r.Get("text") == "Deployed v1.4.0." && r.Get("color") == "good"
	})
	sleeps.AssertSequence(t, time.Second)
}
```

Code that only decides who is notified, and how, is tested with the notification fake instead. Nothing is sent; the fake records the channels `Via` chose:

```go group=chat
func TestDeploymentPicksTheChannel(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	sent := gtest.FakeNotifications(app)
	withChat, _ := factories.UserFactory.Set("chat_webhook_url", "https://chat.example.com/hooks/T1").CreateOne(app.Context())
	withoutChat, _ := factories.UserFactory.CreateOne(app.Context())

	n := DeploymentFinished{Version: "v1.4.0", OK: false}
	_ = notify.Send(app.Context(), withChat, n)
	_ = notify.Send(app.Context(), withoutChat, n)

	notify.AssertSentTo(t, sent, withChat, func(n DeploymentFinished, channels []string) bool {
		return slices.Equal(channels, []string{"chat"})
	})
	notify.AssertSentTo(t, sent, withoutChat, func(n DeploymentFinished, channels []string) bool {
		return slices.Equal(channels, []string{notify.Mail})
	})
}
```

## Related

- [Notifications](../deeper/notifications.md): channels, routes, queued notifications and the notification fake.
- [HTTP client](../deeper/http-client.md): requests, retries and the client fake.
- [Test code that calls an external API](fake-external-api.md): the HTTP fake in more depth.
- [Mocking](../testing/mocking.md): the sleep fake.

<!-- go:prelude
type User struct {
	strata.IDModel
	Email          string  `db:"email"`
	ChatWebhookURL *string `db:"chat_webhook_url"`
}

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
