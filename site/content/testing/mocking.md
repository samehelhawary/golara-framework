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

## Queues and the bus

`gtest.FakeQueue(app)` and `gtest.FakeBus(app)`; `queue.AssertPushed`, `AssertPushedOn`, `AssertNotPushed`.

## Storage

`gtest.FakeStorage(app, "public")` replaces a disk with a temporary one; the disk has `AssertExists`, `AssertMissing` and `AssertCount`. `gtest.FakeFile(name, content)` builds an upload.

## Others

`gtest.FakeMail`, `gtest.FakeNotifications`, `gtest.FakeHTTP`, `gtest.FakeProcesses`, `gtest.FakeExceptions` and `gtest.FakeSleep`. Replace any container service with the `gtest.Swap(value)` option.
