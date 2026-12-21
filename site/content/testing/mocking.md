# Mocking

Each fake replaces a service of the test application and records what it received, for assertions.

```go
func TestShipping(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	ev := gtest.FakeEvents(app)
	q := gtest.FakeQueue(app)
	mails := gtest.FakeMail(app)
	disk := gtest.FakeStorage(app, "public")
	http := gtest.FakeHTTP(app, client.FakeMap{"*": client.ResponseOf(map[string]any{"ok": true})})

	app.Post("/orders/1/ship", nil).AssertNoContent()

	events.AssertDispatched[OrderShipped](t, ev)
	queue.AssertPushed[ProcessShipment](t, q)
	disk.AssertExists(t, "labels/1.pdf")
	http.AssertSent(t, func(r *client.Request, _ *client.Response) bool { return true })
	_ = mails
}
```

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }

type OrderShipped struct{ OrderID int64 }

type OrderRefunded struct{ OrderID int64 }

type ProcessShipment struct {
	OrderID int64 `json:"order_id"`
}

func (ProcessShipment) Handle(ctx context.Context) error { return nil }

type PrintLabel struct {
	OrderID int64 `json:"order_id"`
}

func (PrintLabel) Handle(ctx context.Context) error { return nil }

type ShipmentMail struct{ OrderID int64 }

func (ShipmentMail) Envelope() mail.Envelope { return mail.Envelope{Subject: "Shipped"} }
func (ShipmentMail) Content() mail.Content   { return mail.Content{} }

type ShipmentNotice struct{ OrderID int64 }

func (ShipmentNotice) Via(ctx context.Context, notifiable any) []string {
	return []string{notify.Mail}
}

type Customer struct{ ID int64 }

type PaymentError struct{ Code string }

func (e *PaymentError) Error() string { return "payment failed: " + e.Code }

type Geocoder interface{ Locate(address string) (lat, lng float64) }

type stubGeocoder struct{}

func (stubGeocoder) Locate(string) (float64, float64) { return 52.37, 4.9 }
-->

| Fake | Replaces | Returns |
|---|---|---|
| `gtest.FakeEvents(app, opts...)` | The event dispatcher | `*events.EventFake` |
| `gtest.FakeBus(app, opts...)` | The job dispatcher | `*bus.BusFake` |
| `gtest.FakeQueue(app, opts...)` | Every queue connection | `*queue.QueueFake` |
| `gtest.FakeMail(app)` | The mailers | `*mail.MailFake` |
| `gtest.FakeNotifications(app)` | The notification manager | `*notify.NotificationFake` |
| `gtest.FakeStorage(app, disk, cfg...)` | One disk | `*filesystem.Adapter` |
| `gtest.FakeHTTP(app, rules...)` | The HTTP client | `*client.Factory` |
| `gtest.FakeProcesses(app, rules...)` | Processes | `*process.Factory` |
| `gtest.FakeExceptions(app, only...)` | Error reporting | `*errors.ReportFake` |
| `gtest.FakeSleep(app)` | `support.Sleep` | `*support.SleepFake` |

A fake lasts until the test ends. Install it before the code that should be faked runs.

The events, bus, queue, mail, notifications, storage and exceptions fakes act on the application's own services. The HTTP client, process and sleep fakes travel in the context of the application's requests, its commands and `app.Context()`: work started with a context of its own, such as a goroutine that uses `context.Background()`, reaches the real service. Either way one test's fakes do not affect another test's application, so tests that use them can run in parallel. The exception is a fake disk; see [Storage](#storage).

Assertions come in two forms. Those that need a type argument are package functions (`events.AssertDispatched[E](t, fake)`); the others are methods of the fake (`fake.AssertNothingDispatched(t)`). Most typed assertions take optional predicates that narrow the match.

## Events

`gtest.FakeEvents(app)` stops listeners from running; `events.AssertDispatched`, `AssertNotDispatched`, `AssertDispatchedTimes`.

```go
app := gtest.NewApp(t, bootstrap.App)
fake := gtest.FakeEvents(app)

app.Post("/orders/1/ship", nil).AssertNoContent()

events.AssertDispatched(t, fake, func(e OrderShipped) bool { return e.OrderID == 1 })
events.AssertDispatchedOnce[OrderShipped](t, fake)
events.AssertNotDispatched[OrderRefunded](t, fake)

for _, e := range events.Dispatched[OrderShipped](fake) {
	t.Log(e.OrderID)
}
```

| Assertion | Passes when |
|---|---|
| `events.AssertDispatched[E](t, fake, pred...)` | An event of type `E` was dispatched |
| `events.AssertDispatchedOnce[E](t, fake)` | Exactly one was |
| `events.AssertDispatchedTimes[E](t, fake, n, pred...)` | Exactly `n` were |
| `events.AssertNotDispatched[E](t, fake, pred...)` | None was |
| `events.AssertListening[E](t, fake, listener)` | `E` has a listener with that label: a handler's type as `%T` prints it (`*listeners.SendMail`), `func` or `lazy` |
| `fake.AssertNothingDispatched(t)` | No event was dispatched |
| `fake.AssertDispatchedName(t, name, times...)` | A named (string) event was dispatched, `times` times when given |
| `fake.AssertNotDispatchedName(t, name)` | The named event was not dispatched |

`events.Dispatched[E](fake, pred...)` returns the recorded events of a type, `fake.DispatchedName(name)` the payloads of a named event, and `fake.Records()` everything.

To fake only some events, call `events.Fake(t, dispatcher, events.FakeOnly(...))`; the other events still reach their listeners. `events.FakeExcept(...)` does the opposite. `gtest.FakeEvents` takes the same options. A selector is `events.Type[E]()`, `events.Name(pattern)` or `events.Where(func(E) bool)`:

```go
app := gtest.NewApp(t, bootstrap.App)
fake := gtest.FakeEvents(app, events.FakeOnly(events.Type[OrderShipped]()))

app.Post("/orders/1/ship", nil)

events.AssertDispatched[OrderShipped](t, fake) // recorded; its listeners did not run
```

See [Events](../deeper/events.md) for dispatching and listeners.

## Queues and the bus

`gtest.FakeQueue(app)` and `gtest.FakeBus(app)`; `queue.AssertPushed`, `AssertPushedOn`, `AssertNotPushed`. [Jobs](../deeper/jobs.md#testing) lists the bus assertions, including those for chains and batches.

The two fakes sit at different levels. `FakeBus` records what the application dispatches: jobs, chains and batches, whether they would be queued or run at once. Nothing reaches the queue. `FakeQueue` leaves the bus alone and records what is pushed onto any queue connection, the `sync` one included, so it also sees queued listeners, mail and notifications. A recorded job does not run.

### The bus

```go
app := gtest.NewApp(t, bootstrap.App)
fake := gtest.FakeBus(app)

app.Post("/orders/1/ship", nil).AssertNoContent()

bus.AssertDispatched(t, fake, func(j ProcessShipment) bool { return j.OrderID == 1 })
bus.AssertDispatchedTimes[ProcessShipment](t, fake, 1)
bus.AssertNotDispatched[PrintLabel](t, fake)
fake.AssertNothingBatched(t)
```

| Assertion | Passes when |
|---|---|
| `bus.AssertDispatched[J]`, `AssertDispatchedOnce[J]`, `AssertDispatchedTimes[J]`, `AssertNotDispatched[J]` | A job of type `J` was dispatched: at all, once, `n` times, never |
| `bus.AssertDispatchedSync[J]`, `AssertDispatchedSyncTimes[J]`, `AssertNotDispatchedSync[J]` | The same, for jobs dispatched synchronously |
| `bus.AssertDispatchedAfterResponse[J]`, `AssertDispatchedAfterResponseTimes[J]`, `AssertNotDispatchedAfterResponse[J]` | The same, for jobs dispatched after the response |
| `bus.AssertDispatchedWithoutChain[J]` | A job of type `J` was dispatched with no chain |
| `fake.AssertChained(t, jobs...)` | The first job was dispatched with the others chained after it |
| `fake.AssertBatched(t, func(b) bool)`, `fake.AssertBatchCount(t, n)` | A recorded batch satisfies the function; `n` batches were dispatched |
| `fake.AssertNothingDispatched(t)`, `AssertNothingDispatchedSync(t)`, `AssertNothingDispatchedAfterResponse(t)`, `AssertNothingChained(t)`, `AssertNothingBatched(t)` | Nothing of that kind was dispatched |
| `fake.AssertNothingPlaced(t)` | No job and no batch was dispatched |

`bus.Dispatched[J](fake)`, `bus.DispatchedSync[J](fake)` and `bus.DispatchedAfterResponse[J](fake)` return the recorded jobs, and `fake.Batches()` the recorded batches.

### The queue

```go
app := gtest.NewApp(t, bootstrap.App)
fake := gtest.FakeQueue(app)

app.Post("/orders/1/ship", nil).AssertNoContent()

queue.AssertPushed(t, fake, func(j ProcessShipment) bool { return j.OrderID == 1 })
queue.AssertPushedOn[PrintLabel](t, fake, "printing")
queue.AssertPushedTimes[ProcessShipment](t, fake, 1)
fake.AssertCount(t, 2)
```

| Assertion | Passes when |
|---|---|
| `queue.AssertPushed[J](t, fake, pred...)` | A job of type `J` was pushed |
| `queue.AssertPushedOn[J](t, fake, queue, pred...)` | It was pushed onto the named queue |
| `queue.AssertPushedOnce[J]`, `queue.AssertPushedTimes[J](t, fake, n, pred...)` | Exactly one was pushed, or `n` |
| `queue.AssertNotPushed[J](t, fake, pred...)` | None was pushed |
| `queue.AssertPushedWithChain[J](t, fake, chain, pred...)` | It was pushed with exactly those chained jobs, compared by type and fields |
| `queue.AssertPushedWithChainOfTypes[J](t, fake, chain, pred...)` | The same, compared by type only |
| `queue.AssertPushedWithoutChain[J](t, fake, pred...)` | It was pushed with no chain |
| `fake.AssertCount(t, n)` | `n` jobs were pushed in all |
| `fake.AssertNothingPushed(t)` | No job was pushed |

`queue.Pushed[J](fake)` returns the pushed jobs of a type, and `queue.PushedRecords[J](fake)` the same with the queue each went to. `fake.Size(queue)`, `fake.Pending(queue)` and `fake.Delayed(queue)` read the fake as if it were a queue.

Both fakes take options: `bus.FakeOnly(...)` and `bus.FakeExcept(...)`, or `queue.FakeOnly(...)` and `queue.FakeExcept(...)`, limit the fake to some jobs, selected with `queue.Type[J]()` or `queue.Where(func(J) bool)`; the other jobs are dispatched or pushed for real. `SerializeAndRestore()` records each job after a round trip through the payload encoding, so a job that cannot be queued fails where it is dispatched.

```go
app := gtest.NewApp(t, bootstrap.App)
fake := gtest.FakeBus(app, bus.FakeExcept(queue.Type[PrintLabel]()), bus.SerializeAndRestore())

app.Post("/orders/1/ship", nil)

bus.AssertDispatched[ProcessShipment](t, fake) // PrintLabel ran for real
```

### Work on the deferred connection

Without a fake, a job pushed on the `deferred` connection runs after the response, in tests as in the application: when `app.Post` returns, it may not have run yet. The same goes for a mail or a notification sent through that connection, such as a channel that `ViaConnections` puts on `deferred`. Wait for the deferred work before asserting what it did:

```go
app := gtest.NewApp(t, bootstrap.App)
mails := gtest.FakeMail(app)

app.Post("/orders/1/ship", nil).AssertNoContent()

if err := app.WaitDeferred(context.Background()); err != nil {
	t.Fatal(err)
}
mails.AssertSentCount(t, 1)
```

## Mail

`gtest.FakeMail(app)` records mail instead of sending it; see [Mail](../deeper/mail.md#testing). `mail.Sent[T](fake)` returns the sent mailables of type `T` and `mail.Queued[T](fake)` the queued ones; both take an optional predicate to narrow the result.

```go
app := gtest.NewApp(t, bootstrap.App)
mails := gtest.FakeMail(app)

app.Post("/orders/1/ship", nil).AssertNoContent()

mail.AssertSent(t, mails, func(m ShipmentMail, sent *mail.Mail) bool {
	return m.OrderID == 1 && sent.HasTo("customer@example.com")
})
mail.AssertSentTimes[ShipmentMail](t, mails, 1)
mails.AssertNothingQueued(t)
```

A mailable that is queued is recorded as queued, not sent, so assert on the one the code uses. "Outgoing" means either.

| Assertion | Passes when |
|---|---|
| `mail.AssertSent[T](t, fake, pred...)`, `mail.AssertNotSent[T]` | A mailable of type `T` was sent, or was not |
| `mail.AssertQueued[T](t, fake, pred...)`, `mail.AssertNotQueued[T]` | It was queued, or was not |
| `mail.AssertNotOutgoing[T](t, fake, pred...)` | It was neither sent nor queued |
| `mail.AssertSentTimes[T](t, fake, n)`, `mail.AssertQueuedTimes[T](t, fake, n)` | Exactly `n` were sent, or queued |
| `fake.AssertSentCount(t, n)`, `AssertQueuedCount(t, n)`, `AssertOutgoingCount(t, n)` | `n` mails of any type were sent, queued, or either |
| `fake.AssertNothingSent(t)`, `AssertNothingQueued(t)`, `AssertNothingOutgoing(t)` | None was |

The predicate receives the mailable and its prepared `*mail.Mail`, which knows the recipients (`HasTo`, `HasCc`, `HasBcc`) and the subject. To check what a mailable renders, without sending it, use `mail.Assert(t, mailable)`; the [Mail](../deeper/mail.md#testing) page describes it.

## Notifications

`gtest.FakeNotifications(app)` records notifications instead of sending them; see [Notifications](../deeper/notifications.md#testing).

```go
app := gtest.NewApp(t, bootstrap.App)
sent := gtest.FakeNotifications(app)
customer := &Customer{ID: 7}

if err := notify.Send(app.Context(), customer, ShipmentNotice{OrderID: 1}); err != nil {
	t.Fatal(err)
}

notify.AssertSentTo(t, sent, customer, func(n ShipmentNotice, channels []string) bool {
	return n.OrderID == 1 && slices.Contains(channels, notify.Mail)
})
notify.AssertSentToTimes[ShipmentNotice](t, sent, customer, 1)
notify.AssertCount(t, sent, 1)
```

| Assertion | Passes when |
|---|---|
| `notify.AssertSentTo[N](t, fake, notifiable, pred...)` | A notification of type `N` was sent to the notifiable |
| `notify.AssertSentToTimes[N](t, fake, notifiable, n)` | Exactly `n` were |
| `notify.AssertNotSentTo[N](t, fake, notifiable, pred...)` | None was |
| `notify.AssertNothingSentTo(t, fake, notifiable)` | Nothing was sent to the notifiable |
| `notify.AssertSentTimes[N](t, fake, n)` | `n` notifications of type `N` were sent in all |
| `notify.AssertSentOnDemand(t, fake, pred...)`, `notify.AssertSentOnDemandTimes(t, fake, n, pred...)` | An on-demand notification was sent, or `n` of them |
| `notify.AssertCount(t, fake, n)` | `n` notifications were sent in all |
| `notify.AssertNothingSent(t, fake)` | None was sent |

`notify.Sent[N](fake, notifiable)` returns the records for one notifiable, or for every notifiable when it is `nil`, and `fake.All()` every record. A record holds the notifiable, the notification, its channels, locale and ID. A model notifiable matches by its type and key, so the assertions accept a copy of the row loaded again after the notification was sent; any other notifiable matches by identity (`==`).

## Storage

`gtest.FakeStorage(app, "public")` replaces a disk with a temporary one; the disk has `AssertExists`, `AssertMissing` and `AssertCount`. `gtest.FakeFile(name, content)` builds an upload.

```go
app := gtest.NewApp(t, bootstrap.App)
disk := gtest.FakeStorage(app, "public")

app.Post("/avatar", map[string]any{
	"avatar": gtest.FakeFile("me.png", []byte("\x89PNG\r\n\x1a\n")),
}).AssertRedirect()

disk.AssertExists(t, "avatars/me.png")
disk.AssertMissing(t, "avatars/old.png")
disk.AssertCount(t, "avatars", 1)
```

The fake is an empty local disk, whatever driver the real disk uses; an empty name fakes the default disk, and the optional `cfg` map adds to its configuration. Its temporary URLs are plain URLs with an `expiration` query parameter.

| Assertion | Passes when |
|---|---|
| `disk.AssertExists(t, path, content...)` | The path exists and, with `content`, the file holds it |
| `disk.AssertMissing(t, paths...)` | Nothing exists at each path |
| `disk.AssertCount(t, path, count, recursive...)` | The directory holds `count` files, counting those below it when `recursive` is `true` |
| `disk.AssertDirectoryEmpty(t, path)` | The directory has no files |
| `disk.AssertEmpty(t)` | The disk has no files |

The fake keeps its files in a temporary directory of its own, which is removed when the test ends, so parallel tests may fake the same disk. Faking a disk again in one test gives a new, empty one. See [File storage](../deeper/filesystem.md).

## HTTP client

`gtest.FakeHTTP(app, rules...)` answers the requests the application makes with the [HTTP client](../deeper/http-client.md#testing) and records them. Nothing reaches the network for a URL that matches a rule.

```go
app := gtest.NewApp(t, bootstrap.App)
api := gtest.FakeHTTP(app, client.FakeMap{
	"api.example.com/rates*": client.ResponseOf(map[string]any{"eur": 0.92}),
	"api.example.com/slow":   client.Sequence().PushStatus(503).Push(map[string]any{"ok": true}),
	"*":                      client.ResponseOf("not found", 404),
}).PreventStrayRequests()

app.Get("/prices").AssertOk()

api.AssertSent(t, func(r *client.Request, _ *client.Response) bool {
	return r.Method() == "GET" && strings.Contains(r.URL(), "/rates")
})
api.AssertSentCount(t, 1)
```

A rule is a `client.FakeMap` of URL patterns to answers, a `client.StubFunc`, or one answer for every URL. A pattern uses `*` as a wildcard and has an implied leading `*`; patterns are tried from the most specific to the least. An answer is a `client.ResponseOf(body, status...)`, a `client.Sequence()` for successive requests, an `int` status, a `string` or `[]byte` body, an `error` or `client.FailedConnection()` for a failed connection, or any other value, sent as JSON. With no rules every request gets an empty 200 response.

| Assertion | Passes when |
|---|---|
| `fake.AssertSent(t, func(req, resp) bool)` | A recorded request satisfies the function |
| `fake.AssertNotSent(t, func(req, resp) bool)` | None does |
| `fake.AssertSentCount(t, n)` | `n` requests were sent |
| `fake.AssertNothingSent(t)` | No request was sent |
| `fake.AssertSentInOrder(t, expected...)` | The recorded requests match the expectations in order; each is a URL or a function |
| `fake.AssertSequencesAreEmpty(t)` | Every response sequence was used up |

`fake.PreventStrayRequests()` makes a request that matches no rule fail with a `*client.StrayRequestError` instead of reaching the network; `AllowStrayRequests(patterns...)` lets some through. `fake.Recorded(nil)` returns every recorded request with its response.

Only requests made with a context from the test application are faked. Code that builds its request from `context.Background()` reaches the network.

## Processes

`gtest.FakeProcesses(app, rules...)` answers the [processes](../deeper/processes.md#testing) the application starts and records them.

```go
app := gtest.NewApp(t, bootstrap.App)
procs := gtest.FakeProcesses(app, process.FakeMap{
	"git *":       "Already up to date.",
	"./deploy.sh": process.FakeResult{Output: "done", ExitCode: 0},
	"*":           1, // any other command exits with 1
})

app.Command("app:deploy").AssertSuccessful()

procs.AssertRan(t, "git pull")
procs.AssertRanTimes(t, "./deploy.sh", 1)
procs.AssertNotRan(t, func(s process.Spec) bool { return strings.HasPrefix(s.Line, "rm ") })
```

A `process.FakeMap` maps command-line patterns to an answer: the output as a `string` or `[]string`, an exit code as an `int`, an `error`, a `process.FakeResult`, a `process.Sequence(...)` for repeated runs, or a `func(process.Spec) any`.

| Assertion | Passes when |
|---|---|
| `fake.AssertRan(t, m)` | A recorded process matches `m`: a command line, a `[]string` of program and arguments, a `func(process.Spec) bool` or a `func(process.Spec, *process.Result) bool` |
| `fake.AssertRanTimes(t, m, n)` | Exactly `n` match |
| `fake.AssertNotRan(t, m)`, `fake.AssertDidntRun(t, m)` | None matches |
| `fake.AssertRanInOrder(t, ms...)` | The recorded processes match `ms` one by one, in order |
| `fake.AssertNothingRan(t)` | No process ran |

`fake.PreventStrayProcesses()` makes a process that matches no rule fail with a `*process.StrayProcessError` instead of starting, and `fake.Recorded()` returns every record. As with the HTTP client, only processes run with a context from the test application are faked.

## Exceptions

`gtest.FakeExceptions(app)` makes the application's error handler record the errors it is asked to report instead of logging them. Requests still get their error responses.

```go
app := gtest.NewApp(t, bootstrap.App)
reported := gtest.FakeExceptions(app)

app.Post("/orders/1/pay", nil).AssertStatus(402)

errors.AssertReported(t, reported, func(e *PaymentError) bool { return e.Code == "declined" })
reported.AssertReportedCount(t, 1)
```

| Assertion | Passes when |
|---|---|
| `errors.AssertReported[E](t, fake, pred...)` | An error whose chain holds an `E` was reported |
| `errors.AssertNotReported[E](t, fake, pred...)` | None was |
| `fake.AssertReportedCount(t, n)` | `n` errors were reported |
| `fake.AssertNothingReported(t)` | No error was reported |

`errors.ReportedOf[E](fake)` returns the reported errors of a type, `fake.Reported()` all of them and `fake.FirstReported()` the first. `fake.FailOnReport()` makes every error reported from then on fail the test where it is reported.

With matchers, only the matching errors are faked and the others are reported as usual: `gtest.FakeExceptions(app, errors.Matches[*PaymentError]())`. An error the handler would not report anyway (one excluded with `errors.DontReport`, for example) is dropped, not recorded. Report callbacks and logging do not run for faked errors.

To make a request's error fail the test instead of asserting on it, see `WithoutExceptionHandling` in [HTTP tests](http.md#middleware-and-errors). See also [Errors](../basics/errors.md).

## Sleep

`gtest.FakeSleep(app)` makes `support.Sleep` and `support.SleepUntil` return at once and record the duration, for sleeps with a context from the test application. Retries with a pause, polling loops and rate limiters then run instantly.

```go
app := gtest.NewApp(t, bootstrap.App)
sleeps := gtest.FakeSleep(app).SyncClock(app.Clock())

app.Command("reports:poll").AssertSuccessful()

sleeps.AssertSleptTimes(t, 3)
sleeps.AssertSlept(t, 2*time.Second, 3)
sleeps.AssertSequence(t, 2*time.Second, 2*time.Second, 2*time.Second)
```

| Assertion | Passes when |
|---|---|
| `fake.AssertSlept(t, d, times)` | `d` was slept exactly `times` times |
| `fake.AssertSleptTimes(t, n)` | `Sleep` was called `n` times |
| `fake.AssertSequence(t, durations...)` | The sleeps happened in exactly this order |
| `fake.AssertNeverSlept(t)` | `Sleep` was never called |
| `fake.AssertInsomniac(t)` | Every sleep, if any, was for zero |

`fake.Slept()` returns the recorded durations. `SyncClock(app.Clock())` makes each recorded sleep move the application's clock forward by its duration, so code that sleeps until a deadline sees time pass; `WhenSleeping(fn)` runs a function after each sleep. Only `support.Sleep` is faked: a direct `time.Sleep` still pauses.

## Time

The test application reads a fake clock that the test can freeze and move with `app.FreezeTime()`, `app.Travel(d)` and `app.TravelTo(t)`. There is nothing to install. See [Time](time.md).

## Replacing a service

Replace any container service with the `gtest.Swap(value)` option. Use it for a service of your own, or a hand-written stub of one of the framework's. The type argument is the type the container resolves:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.Swap[Geocoder](stubGeocoder{}))

app.Get("/stores/nearest?address=Dam+1").AssertOk().AssertSee("52.37")
```

`gtest.Bindings(func(c *container.Container))` gives the container itself, for bindings that need more than an instance. See [Getting started](getting-started.md#options).

## Without the test application

The packages have their own fakes for tests that do not boot an application. Each takes the test and a manager, and restores the original when the test ends. A `nil` manager means the package's default one:

| Fake | Replaces |
|---|---|
| `events.Fake(t, nil)` | the default dispatcher |
| `bus.Fake(t, nil)` | the default bus |
| `queue.Fake(t, manager)` | every connection of a queue manager; the queue package has no default manager, so a `nil` one fails the test |
| `mail.Fake(t, nil)`, `notify.Fake(t, nil)` | the default mail and notification managers (one is created when there is none) |
| `filesystem.Fake(t, nil, "public")` | one disk, with a temporary directory that is removed after the test |
| `client.Fake(t, rules...)`, `process.Fake(t, rules...)` | the default HTTP client and process factories |
| `errors.Fake(t, handler)` | the reporting of one error handler |
| `support.FakeSleep(t)` | the package sleeper |
| `chrono.SetDefault(t, clock)` | the default clock |
| `vite.Fake(t)` | the default Vite, so pages render without built assets |

These fakes change process-wide defaults, so such tests must not run in parallel. Three of them have a form that travels in a context instead and is safe in parallel tests: `client.FakeContext(ctx, rules...)`, `process.FakeContext(ctx, rules...)` and `support.FakeSleepContext(ctx)` each return a new context and the fake; `chrono.WithClock(ctx, clock)` does the same for the clock.

```go
ctx, sleeps := support.FakeSleepContext(context.Background())

if err := support.Sleep(ctx, time.Minute); err != nil {
	t.Fatal(err)
}
sleeps.AssertSlept(t, time.Minute, 1)
```

## Related

- [Getting started](getting-started.md): the test application, and what is process-wide.
- [HTTP tests](http.md) and [Console tests](console.md): driving the code that uses the faked services.
- [Time](time.md): the fake clock.
- [Events](../deeper/events.md), [Jobs](../deeper/jobs.md#testing), [Queues](../deeper/queues.md), [Mail](../deeper/mail.md#testing), [Notifications](../deeper/notifications.md#testing), [File storage](../deeper/filesystem.md), [HTTP client](../deeper/http-client.md#testing) and [Processes](../deeper/processes.md#testing).

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing).
