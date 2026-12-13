# Send links that only work for one person

Use this when a mail carries a link that must work without signing in, but only for the recipient: an "unsubscribe" link, or a download link that should stop working after a day. A signed URL carries a signature made with `APP_KEY`; changing any part of it, such as the user id, breaks the signature. [URL generation](../basics/urls.md#signed-urls) lists the functions; this page uses them in a mail and tests the result.

## The routes

Both routes use the `signed` middleware, which answers 403 to a missing, wrong or expired signature before the handler runs:

```go group=signed
func Routes(r *routing.Router) {
	r.Get("/exports/{export}/download", downloadExport).
		As("exports.download").Middleware("signed")

	r.Get("/unsubscribe/{user}", func(c *http.Ctx) error {
		_, err := strata.Query[*User](c).Where("id", c.Param("user")).
			Update(c, map[string]any{"newsletter": false})
		if err != nil {
			return err
		}
		return c.String(200, "You will not get these emails any more.")
	}).As("newsletter.unsubscribe").Middleware("signed")
}
```

The handler can trust `c.Param("user")`: nobody can change it without the key. The example assumes a `newsletter` boolean column on `users`.

## The mail

Make the links where the mail is sent and pass them to the mailable as fields. A mail is often sent from a queued job, where there is no request, so the function takes a `context.Context` and builds URLs with the application's generator. `URL().For(nil)` makes absolute URLs from `APP_URL`; in a handler, `routing.URLFor(c)` does the same from the request:

```go group=signed
// ExportReady tells a user that their export can be downloaded.
type ExportReady struct {
	DownloadURL    string `json:"download_url"`
	UnsubscribeURL string `json:"unsubscribe_url"`
}

func (m ExportReady) Envelope() mail.Envelope {
	return mail.Envelope{Subject: "Your export is ready"}
}

func (m ExportReady) Content() mail.Content {
	return mail.Content{View: mail.View("mail.export-ready", map[string]any{
		"downloadURL":    m.DownloadURL,
		"unsubscribeURL": m.UnsubscribeURL,
	})}
}

// SendExportReady mails the links for an export to a user.
func SendExportReady(ctx context.Context, userID int64, email string, exportID int64) error {
	u := foundation.FromContext(ctx).URL().For(nil)
	download, err := u.TemporarySignedRouteFor("exports.download", 24*time.Hour, exportID)
	if err != nil {
		return err
	}
	unsubscribe, err := u.SignedRoute("newsletter.unsubscribe", map[string]any{"user": userID})
	if err != nil {
		return err
	}
	_, err = mail.To(email).Send(ctx, ExportReady{DownloadURL: download, UnsubscribeURL: unsubscribe})
	return err
}
```

`TemporarySignedRouteFor` adds an `expires` timestamp to the query and signs it too, so it cannot be pushed back. `SignedRoute` makes a link that works until `APP_KEY` changes. The view, `resources/views/mail/export-ready.katana.html`, prints them:

```html
@props(downloadURL string, unsubscribeURL string)
<p>Your export is ready. <a href="{{ downloadURL }}">Download it</a> within 24 hours.</p>
<p><a href="{{ unsubscribeURL }}">Unsubscribe</a> from these emails.</p>
```

The links look like `http://localhost/exports/7/download?expires=1797253718&signature=7403...` and `http://localhost/unsubscribe/1?signature=7808...`.

## Scheme and host are signed too

An absolute signed URL is checked against the URL the application sees, scheme and host included. A link made for `https://shop.example.com` gets 403 when the application sees `http://shop.example.com`, which is what happens behind a load balancer that ends TLS. Set `m.TrustProxies(...)` so the application sees the client's scheme and host ([Deployment](../getting-started/deployment.md#configure-for-production)). If the same link must work on several hosts, sign the path only with `SignedRoutePath`, prefix it with `u.To(path)`, and protect the route with `signed:relative`.

## Testing it

The fake mailer keeps the mailable, so the test reads the links from its fields and opens them. The fake clock makes the expiry testable:

```go group=signed
func TestSignedLinks(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	mails := gtest.FakeMail(app)
	user, err := factories.UserFactory.CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}
	app.FreezeTime()

	if err := SendExportReady(app.Context(), user.ID, user.Email, 7); err != nil {
		t.Fatal(err)
	}
	links := mail.Sent[ExportReady](mails)[0]

	app.Get(links.DownloadURL).AssertOk()
	app.Get(strings.Replace(links.DownloadURL, "/exports/7/", "/exports/8/", 1)).AssertForbidden()
	app.Get("/exports/7/download").AssertForbidden()

	app.Travel(25 * time.Hour)
	app.Get(links.DownloadURL).AssertForbidden()

	app.Get(links.UnsubscribeURL).AssertOk()
	app.AssertDatabaseHas("users", map[string]any{"id": user.ID, "newsletter": false})
}
```

The test client sends absolute URLs as they are, so their host is `APP_URL`'s (`http://localhost` in `.env.testing`).

## Related

- [URL generation](../basics/urls.md#signed-urls): `VerifySignature` in a handler, and ignoring query parameters added after signing.
- [Mail](../deeper/mail.md): mailables, views and the mail fake.
- [Email verification](../security/verification.md): the framework's own signed links.
- [Time](../testing/time.md): the fake clock.

<!-- go:prelude
type User struct {
	strata.IDModel
	Email string `db:"email"`
}

func downloadExport(c *http.Ctx) error { return nil }

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
