# Mocking

Each fake replaces a service of the test application and records what it received, for assertions.

```go ignore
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

## Events

`gtest.FakeEvents(app)` stops listeners from running; `events.AssertDispatched`, `AssertNotDispatched`, `AssertDispatchedTimes`.

To fake only some events, call `events.Fake(t, dispatcher, events.FakeOnly(...))`; the other events still reach their listeners. `events.FakeExcept(...)` does the opposite.

## Queues and the bus

`gtest.FakeQueue(app)` and `gtest.FakeBus(app)`; `queue.AssertPushed`, `AssertPushedOn`, `AssertNotPushed`. [Jobs](../deeper/jobs.md#testing) lists the bus assertions, including those for chains and batches.

## Storage

`gtest.FakeStorage(app, "public")` replaces a disk with a temporary one; the disk has `AssertExists`, `AssertMissing` and `AssertCount`. `gtest.FakeFile(name, content)` builds an upload.

## Mail

`gtest.FakeMail(app)` records mail instead of sending it; see [Mail](../deeper/mail.md#testing). `mail.Sent[T](fake)` returns the sent mailables of type `T` and `mail.Queued[T](fake)` the queued ones; both take an optional predicate to narrow the result.

## Notifications

`gtest.FakeNotifications(app)` records notifications instead of sending them; see [Notifications](../deeper/notifications.md#testing).

## Others

`gtest.FakeMail`, `gtest.FakeNotifications`, `gtest.FakeHTTP`, `gtest.FakeProcesses`, `gtest.FakeExceptions` and `gtest.FakeSleep`. Replace any container service with the `gtest.Swap(value)` option.

## Without the test application

The packages have their own fakes for tests that do not boot an application. Each takes the test and a manager, and restores the original when the test ends. A `nil` manager means the package's default one:

| Fake | Replaces |
|---|---|
| `events.Fake(t, nil)` | the default dispatcher |
| `bus.Fake(t, nil)`, `queue.Fake(t, nil)` | the default bus and queue manager (`queue.Fake` fails the test when there is none) |
| `mail.Fake(t, nil)`, `notify.Fake(t, nil)` | the default mail and notification managers (one is created when there is none) |
| `filesystem.Fake(t, nil, "public")` | one disk, with a temporary directory that is removed after the test |
| `vite.Fake(t)` | the default Vite, so pages render without built assets |

These fakes change process-wide defaults, so such tests must not run in parallel.
