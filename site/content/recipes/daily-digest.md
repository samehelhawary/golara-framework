# Send a daily digest email on a schedule

Use this when users should get one email a day that sums up what happened to them, instead of one email per event. The example mails each user the comments they received yesterday, every morning at seven. It uses a console command, a Markdown [mailable](../deeper/mail.md) and the [scheduler](../deeper/scheduling.md).

## The mailable and its view

`golara make:mail DailyDigest --markdown=mail.daily-digest` writes both files. The mailable carries everything the view shows, in exported fields, because it is queued as JSON:

```go group=digest
func init() { mail.Register[DailyDigest]("mail.daily-digest") }

// DailyDigest lists the comments a user received on one day.
type DailyDigest struct {
	Name     string              `json:"name"`
	Day      string              `json:"day"`
	Comments []map[string]string `json:"comments"`
}

func (d DailyDigest) Envelope() mail.Envelope {
	return mail.Envelope{Subject: "Your comments for " + d.Day}
}

func (d DailyDigest) Content() mail.Content {
	return mail.Content{Markdown: mail.View("mail.daily-digest", map[string]any{
		"name": d.Name, "day": d.Day, "comments": d.Comments,
	})}
}
```

`resources/views/mail/daily-digest.katana.html` declares the same data as props, then writes Markdown inside the mail components:

```html
@props(name string, day string, comments []map[string]string)
<x-mail::message>
# Hello {{ name }}

You received {{ len(comments) }} comments on {{ day }}.

@foreach(comments as comment)
- **{{ comment["author"] }}**: {{ comment["body"] }}
@endforeach
</x-mail::message>
```

Run `golara gen views` after changing it.

## The command

The command works out which day "yesterday" is in the digest's time zone, loads that day's comments in one query, groups them by user and queues one mail per user:

```go group=digest
// DigestZone is the time zone whose days the digest covers.
const DigestZone = "Europe/Amsterdam"

// SendDigests queues one digest per user who received comments yesterday.
type SendDigests struct{}

func (*SendDigests) Signature() string { return "digest:send" }

func (*SendDigests) Handle(ctx context.Context, io *console.IO) error {
	zone, err := time.LoadLocation(DigestZone)
	if err != nil {
		return err
	}
	today := chrono.StartOfDay(chrono.Now(ctx).In(zone))
	yesterday := today.AddDate(0, 0, -1)

	// Rows hold times in app.timezone, and SQLite compares them as text:
	// compare with times in the same zone.
	dbZone := strata.Location()
	comments, err := strata.Query[*Comment](ctx).
		Where("created_at", ">=", yesterday.In(dbZone)).
		Where("created_at", "<", today.In(dbZone)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return err
	}
	byUser := map[int64][]map[string]string{}
	for _, c := range comments {
		byUser[c.UserID] = append(byUser[c.UserID], map[string]string{"author": c.Author, "body": c.Body})
	}

	users, err := strata.Query[*User](ctx).WhereIn("id", slices.Collect(maps.Keys(byUser))).Get(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		digest := DailyDigest{Name: u.Name, Day: yesterday.Format("Monday 2 January"), Comments: byUser[u.ID]}
		if err := mail.To(mail.Addr(u.Email, u.Name)).Queue(ctx, digest); err != nil {
			return err
		}
	}
	io.Info("Queued " + strconv.Itoa(len(users)) + " digests.")
	return nil
}
```

Queueing keeps the scheduled run short: the command only decides who gets what, and queue workers render and send. The comparison times are converted with `strata.Location()`, the zone the application stores times in. Without it, SQLite compares `2026-03-10 00:00:00+01:00` with `2026-03-09 23:30:00+00:00` as text and gets the day wrong.

## The schedule

Add `&commands.SendDigests{}` to `Commands` in `routes/console.go`, and run it from `Schedule` in the same file:

```go group=digest
func Schedule(s *schedule.Schedule) {
	s.Command("digest:send").
		DailyAt("07:00").
		Timezone(DigestZone).
		WithoutOverlapping().
		OnOneServer()
}
```

`Timezone` makes 07:00 mean seven in Amsterdam, summer and winter, whatever `app.timezone` is. `WithoutOverlapping` skips a run while the last one still holds its lock, and `OnOneServer` lets only one server run it when several run `schedule:run`; both locks live in the cache, so every server must share a cache store such as `database` or `redis`. `go run ./cmd/app schedule:list` shows the task and its next run.

## Testing it

The test places comments just before, inside and just after yesterday with the fake clock, runs the command at seven, and checks what was queued and what it renders. `gtest.FakeMail` records the queued mail instead of pushing it:

```go group=digest
func TestDigestCoversYesterday(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()
	mails := gtest.FakeMail(app)
	zone, _ := time.LoadLocation(DigestZone)

	ann, _ := factories.UserFactory.CreateOne(ctx)
	bob, _ := factories.UserFactory.CreateOne(ctx)
	comment := func(at time.Time, u *User, body string) {
		app.TravelTo(at, func() {
			if err := strata.Save(ctx, &Comment{UserID: u.ID, Author: "Cy", Body: body}); err != nil {
				t.Fatal(err)
			}
		})
	}
	comment(time.Date(2026, 3, 9, 23, 30, 0, 0, zone), ann, "too early")
	comment(time.Date(2026, 3, 10, 0, 30, 0, 0, zone), ann, "first")
	comment(time.Date(2026, 3, 10, 23, 30, 0, 0, zone), ann, "second")
	comment(time.Date(2026, 3, 11, 0, 30, 0, 0, zone), bob, "too late")

	app.TravelTo(time.Date(2026, 3, 11, 7, 0, 0, 0, zone))
	app.Command("digest:send").ExpectsOutput("Queued 1 digests.").AssertSuccessful()

	mail.AssertQueued(t, mails, func(d DailyDigest, m *mail.Mail) bool {
		return m.HasTo(ann.Email) && len(d.Comments) == 2
	})
	mails.AssertQueuedCount(t, 1)
	mail.Assert(t, mail.Queued[DailyDigest](mails)[0]).
		HasSubject("Your comments for Tuesday 10 March").
		SeeInHTML("second")
}
```

The comments at 23:30 and 00:30 Amsterdam time are an hour away from midnight in UTC, so the test fails if the day boundaries are computed in the wrong zone.

## Related

- [Mail](../deeper/mail.md): Markdown mail, queueing and the mail fake.
- [Task scheduling](../deeper/scheduling.md): frequencies, time zones and overlap locks.
- [Console commands](../deeper/console.md) and [Console tests](../testing/console.md).
- [Time](../testing/time.md): the fake clock.

<!-- go:prelude
type User struct {
	strata.IDModel
	Name  string `db:"name"`
	Email string `db:"email"`
}

type Comment struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Author string `db:"author"`
	Body   string `db:"body"`
}

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
