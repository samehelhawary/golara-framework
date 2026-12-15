# Workflows

<!-- go:prelude
type User struct {
	ID    int64
	Email string
}

func findUser(ctx context.Context, id int64) (*User, error) { return &User{ID: id}, nil }
func sendWelcome(ctx context.Context, u *User) error         { return nil }
func sendTips(ctx context.Context, u *User) error            { return nil }
func askManager(ctx context.Context, u *User, link string) error { return nil }
func escalate(ctx context.Context) error                     { return nil }

type Approval struct {
	Approved bool   `json:"approved"`
	By       string `json:"by"`
}
-->

A workflow is a process of several steps that may take minutes or months: onboard a user over a week, wait for a manager's approval, charge a card and retry until the gateway answers. The `workflow` package runs them on your queue workers. A workflow sleeps without holding a worker, retries a failed step later without starting over, and survives deploys and restarts, because every step's result is saved.

Use a [queued job](jobs.md) for one piece of work. Use a workflow when the work has several steps that must each happen once, waits in between, or depends on something outside your application, like a person's answer or a webhook.

## Writing a workflow

A workflow is a struct with a `Handle` method. The struct's exported fields are its input, saved with the run as JSON:

```go group=onboard
type Onboard struct {
	UserID int64 `json:"user_id"`
}

func (w Onboard) Handle(run *workflow.Run) error {
	user, err := workflow.Step(run, "load user", func(ctx context.Context) (*User, error) {
		return findUser(ctx, w.UserID)
	})
	if err != nil {
		return err
	}
	if err := run.Do("welcome mail", func(ctx context.Context) error {
		return sendWelcome(ctx, user)
	}); err != nil {
		return err
	}
	if err := run.Sleep(3 * 24 * time.Hour); err != nil {
		return err
	}
	return run.Do("tips mail", func(ctx context.Context) error {
		return sendTips(ctx, user)
	})
}

func init() { workflow.Register[Onboard]("onboard") }
```

`go run ./cmd/app make:workflow Onboard` writes such a file in `app/workflows`, with its registration. The registered name is saved with every run, so do not change it while runs are in flight.

### How a run advances

`Handle` does not run from start to end in one go. Each time the run moves forward, a queued job (an *advance*) calls `Handle` again, from the top. Every durable call (`Step`, `Do`, `Sleep`, `Now`, `WaitFor`) checks the run's history:

- A call that already happened returns its saved result at once, without running again. On the second advance, `load user` returns the saved user and `welcome mail` is skipped.
- The first new call runs, and its result is saved.
- A sleep, a wait, or a failed step that must wait for its retry ends the advance. A delayed job brings the run back when it is due.

So a three-day sleep holds no worker for three days, and a deploy in the middle changes nothing: the next advance runs the new code with the saved history.

### Keep Handle deterministic

Because `Handle` replays, the code between durable calls must make the same calls in the same order every time:

- Do side effects (database writes, mail, HTTP calls) inside steps, never directly in `Handle`.
- Use `run.Now()`, not `time.Now()`. It returns the time saved the first time the run got there.
- Do not branch on random numbers, the current time, or data read outside a step. Read it in a step and branch on the step's result.
- Give every step a name that is unique in the run. In a loop, add the index: `fmt.Sprintf("charge %d", i)`.

When a replay asks for a different call than the one saved at its position, the run fails with `workflow.ErrNondeterministic`, rather than mixing up results. Tests replay too (see [Testing](#testing)), so this shows up before you deploy.

## Starting runs

```go group=onboard
func signup(ctx context.Context, user *User) (string, error) {
	return workflow.Start(ctx, Onboard{UserID: user.ID})
}
```

`Start` saves the run and queues its first advance. Inside a database transaction the run is saved in the transaction, and its first advance is queued when it commits; a rollback leaves no run.

`StartOnce` starts a run unless an unfinished run holds the same key, such as one onboarding per user:

```go group=onboard
func signupOnce(ctx context.Context, user *User) (string, error) {
	res, err := workflow.StartOnce(ctx, fmt.Sprint("onboard:", user.ID), Onboard{UserID: user.ID})
	if err != nil {
		return "", err
	}
	// res.Outcome is StartedNew, StartedExisting (the key's run is
	// still going) or StartedOnCommit (inside a transaction).
	return res.ID, nil
}
```

The key is released when its run completes, fails or is cancelled.

| Start option | Does |
|---|---|
| `workflow.OnConnection(name)`, `workflow.OnQueue(name)` | Queue the run's advances there, for its whole life |
| `workflow.Delay(d)`, `workflow.DelayUntil(t)` | Start later |
| `workflow.Attribute(key, value)` | Tag the run, to find it with `workflow:list --attribute` |
| `workflow.PurgeWhenCompleted()` | Delete the run and its history when it completes. Failed and cancelled runs are kept |

The queue connection must be able to delay jobs: database, Redis or SQS. The `sync` connection runs jobs at once and cannot hold a sleeping run, so a sleep or a retry on it fails with `workflow.ErrQueueCannotDelay`.

## Steps

`workflow.Step(run, name, fn)` runs `fn` once in the run's life and returns its result. The result is saved as JSON and decoded on every replay, so give it a type that survives a JSON round trip. `run.Do(name, fn)` is the same for a step with no result.

A step that returns an error is tried again later: 3 tries by default, 10 seconds after the first failure and a minute after the next. Between tries the run sleeps, and no worker waits. Set the policy per step:

```go group=onboard
type Charge struct {
	OrderID int64 `json:"order_id"`
}

func (w Charge) Handle(run *workflow.Run) error {
	_, err := workflow.Step(run, "charge", func(ctx context.Context) (string, error) {
		s, _ := workflow.CurrentStep(ctx)
		// s.Key is the same for every try: give it to the payment
		// gateway as the idempotency key, so a retried charge is
		// not charged twice.
		return chargeCard(ctx, w.OrderID, s.Key)
	},
		workflow.Tries(10),
		workflow.Backoff(time.Minute, 5*time.Minute, time.Hour),
		workflow.Timeout(30*time.Second),
	)
	var failed *workflow.StepError
	if errors.As(err, &failed) {
		// All tries failed: compensate, then fail the run.
		_ = run.Do("cancel order", func(ctx context.Context) error { return cancelOrder(ctx, w.OrderID) })
	}
	return err
}

func chargeCard(ctx context.Context, order int64, key string) (string, error) { return "ch_1", nil }
func cancelOrder(ctx context.Context, order int64) error                     { return nil }
```

| Option or error | Does |
|---|---|
| `workflow.Tries(n)` | Tries before the step fails; `workflow.Unlimited` never gives up |
| `workflow.Backoff(d...)` | Waits between tries; the last one repeats |
| `workflow.Timeout(d)` | Cancels a try's context after `d` |
| `return workflow.Fatal(err)` | Fails the step now, with no more tries |
| `return workflow.RetryAfter(d, err)`, `workflow.RetryAt(t, err)` | Tries again after `d`, or at `t`, such as a rate limit's reset |

A panic in a step counts as a failed try. A step whose tries are spent returns a `*workflow.StepError` to `Handle`, which can handle it, as above, or return it to fail the run.

A step runs at least once, and in rare cases twice: a worker that dies after the step's work but before its result is saved leaves the step to run again in the next advance. `CurrentStep(ctx)` gives the step's `Key` (the run's ID and the step's name) for the services it calls, and its `Try`.

A workflow can set defaults for all its steps and runs by implementing `workflow.Configurable`:

```go group=onboard
func (Charge) WorkflowOptions() workflow.Options {
	return workflow.Options{Queue: "payments", Tries: 5, Backoff: []time.Duration{time.Minute}}
}
```

### Parallel steps

`workflow.Go(run, name, fn)` starts a step and returns at once: its tries run in a goroutine while `Handle` goes on. `Wait` on the returned future gives its result:

```go group=onboard
type Quote struct {
	Item string `json:"item"`
}

func (w Quote) Handle(run *workflow.Run) error {
	a := workflow.Go(run, "price from A", func(ctx context.Context) (int, error) { return priceFrom(ctx, "a", w.Item) })
	b := workflow.Go(run, "price from B", func(ctx context.Context) (int, error) { return priceFrom(ctx, "b", w.Item) })
	pa, err := a.Wait()
	if err != nil {
		return err
	}
	pb, err := b.Wait()
	if err != nil {
		return err
	}
	return run.SetOutput(min(pa, pb))
}

func priceFrom(ctx context.Context, supplier, item string) (int, error) { return 100, nil }
```

- Each future is a step of its own, with its own tries and policy, saved in the order `Handle` called `Go`. A replay returns the saved results, as for `Step`.
- When one future's try fails and must wait for its next try, its `Wait` returns `workflow.ErrSuspended`: return it from `Handle`. The run comes back at the earliest wake time of its futures, and only the steps without a saved result run again.
- Wait for every future before a sleep or a wait, and before `Handle` returns nil. Otherwise the run fails with `workflow.ErrUnwaited`: a future left running across a suspension would save its result after the advance ended.


`run.Sleep(d)` and `run.SleepUntil(t)` suspend the run. The wake time is computed once and saved, so a replay does not push it back. `run.Now()` is the saved time of that point of the run.

## Waiting for the outside world

`workflow.WaitFor[T](run, name)` suspends the run until something resumes the wait called `name`, and returns the payload decoded into `T`. `workflow.Within(d)` gives the wait a timeout, after which it returns `workflow.ErrTimedOut`:

```go group=approval
type Expense struct {
	UserID int64 `json:"user_id"`
	Amount int   `json:"amount"`
}

func (w Expense) Handle(run *workflow.Run) error {
	approval, err := workflow.WaitFor[Approval](run, "manager", workflow.Within(7*24*time.Hour))
	if errors.Is(err, workflow.ErrTimedOut) {
		return run.Do("escalate", escalate)
	}
	if err != nil {
		return err
	}
	return run.SetOutput(approval)
}
```

Anything that knows the run's ID resumes the wait: a controller, a webhook handler, a job, or the command `workflow:resume`:

```go
func decide(c *http.Ctx) error {
	a, err := http.BindJSON[Approval](c)
	if err != nil {
		return err
	}
	if err := workflow.Resume(c, c.Param("run"), "manager", a); err != nil {
		return err
	}
	return c.NoContent(204)
}
```

- A resume that comes before the run reaches the wait is kept, and the wait returns it at once.
- Only the first resume of a wait counts; later ones return nil and change nothing, so a webhook delivered twice is harmless.
- A resume of a finished run returns `workflow.ErrRunFinished`; one for a wait that timed out returns `workflow.ErrWaitClosed`.

### Tokens and resume URLs

A service or a person that does not know the run gets a token. `run.NewToken(name)` makes one for the wait `name`, once, so every replay gets the same token. `workflow.ResumeURL(ctx, token)` is a link that resumes the wait with a `POST` of a JSON body:

```go group=approval
type Report struct {
	UserID int64 `json:"user_id"`
}

func (w Report) Handle(run *workflow.Run) error {
	tok, err := run.NewToken("manager")
	if err != nil {
		return err
	}
	if err := run.Do("ask the manager", func(ctx context.Context) error {
		link, err := workflow.ResumeURL(ctx, tok)
		if err != nil {
			return err
		}
		return askManager(ctx, &User{ID: w.UserID}, link)
	}); err != nil {
		return err
	}
	approval, err := workflow.WaitFor[Approval](run, "manager")
	if err != nil {
		return err
	}
	return run.SetOutput(approval)
}
```

The link's route is `POST /_workflow/resume/{token}`. It answers 202 when the wait is resumed, 404 for an unknown token, 409 when the run no longer waits, and 422 for a body that is not JSON. The token is the credential, so the route needs no session or CSRF token. Treat tokens as secrets. `workflow.ResumeToken(ctx, token, payload)` does the same from Go code.

## Changing a workflow while runs are in flight

A deploy changes the code that waiting runs replay. Changes after the point a run has reached are safe: it was never there. A change before that point would make the replay ask for other calls than the run saved, and the run fails with `workflow.ErrNondeterministic` instead of mixing up results.

`run.Changed(name)` lets old and new runs take different paths through the same code:

```go group=onboard
type Receipt struct {
	OrderID int64 `json:"order_id"`
}

func (w Receipt) Handle(run *workflow.Run) error {
	if err := run.Do("mail receipt", func(ctx context.Context) error { return nil }); err != nil {
		return err
	}
	// Added in a later deploy.
	if run.Changed("sms receipt") {
		if err := run.Do("sms receipt", func(ctx context.Context) error { return nil }); err != nil {
			return err
		}
	}
	if err := run.Sleep(24 * time.Hour); err != nil {
		return err
	}
	return run.Do("ask for a review", func(ctx context.Context) error { return nil })
}
```

- A run that gets to the call after the deploy records that, and `Changed` returns true, on this advance and on every replay.
- A run that had passed the point before the deploy (here: one already sleeping) has something else saved there. `Changed` returns false and takes no place in its history, so the run replays as before.
- Once no run from before the change is left (`workflow:list --status=sleeping --name=...`), delete the old path. The `Changed` call may go too: a replay passes over a saved marker that the code no longer asks for.

For a larger rework, register the new code under a new name, start new runs with it, and let the old runs finish on the old code.

## Output, failure and cancellation

`run.SetOutput(v)` sets the run's output, saved as JSON when `Handle` returns nil. `workflow.Find(ctx, id)` returns the run, its history and its attributes; `info.DecodeOutput(&v)` decodes the output.

A run fails when `Handle` returns an error. A workflow with a `Failed` method hears of it once:

```go group=onboard
func (w Onboard) Failed(ctx context.Context, info workflow.RunInfo, err error) error {
	slog.ErrorContext(ctx, "onboarding failed", "run", info.ID, "user", w.UserID, "error", err)
	return nil
}
```

- `workflow.Retry(ctx, id)` runs a failed run again. The steps that succeeded keep their results; the failed steps get new tries. Deploy the fix first, then retry.
- `workflow.Cancel(ctx, id)` stops a run. A step that is running finishes, and the run stops before its next step. `Failed` is not called.
- `run.SetAttribute(key, value)` tags a run from `Handle`, like the `Attribute` start option.

## Operating workflows

Create the tables, then migrate:

```sh
go run ./cmd/app make:workflow-tables
go run ./cmd/app migrate
```

| Command | Does |
|---|---|
| `make:workflow Name` | Writes a workflow in `app/workflows` |
| `workflow:list [--status=] [--name=] [--attribute=key=value] [--limit=50] [--json]` | Lists runs, newest first |
| `workflow:show {id} [--json]` | Shows a run: input, output, error, attributes and its history of steps, sleeps and waits |
| `workflow:retry {id*}`, `workflow:cancel {id*}` | Retries failed runs, cancels runs |
| `workflow:resume {id} {wait} [--payload=json]` | Resumes a wait by hand |
| `workflow:prune [--days=30]` | Deletes runs that finished more than that many days ago |
| `workflow:resume-stalled [--overdue=5]` | Queues runs whose queued advance was lost. An application with workflows schedules it every minute, so run the [scheduler](scheduling.md) |

Only one advance of a run works at a time: an advance holds the run with a lease of 15 minutes, renewed while it works. When a worker dies in the middle of an advance, the next advance takes the run over once the lease runs out. An advance also hands the run over after a minute of steps, so a long run does not hold a worker.

| Variable | Default | Does |
|---|---|---|
| `WORKFLOW_STORE` | `database` (`memory` when `APP_ENV=testing`) | Where runs are kept |
| `DB_WORKFLOW_CONNECTION` | the default connection | The database connection of the tables |
| `DB_WORKFLOW_PREFIX` | `workflow` | The tables' prefix: `workflow_runs`, `workflow_steps`, ... |
| `WORKFLOW_QUEUE_CONNECTION`, `WORKFLOW_QUEUE` | the queue's defaults | Where advances are queued |
| `WORKFLOW_ROUTES`, `WORKFLOW_PATH` | `true`, `_workflow` | The resume route |
| `WORKFLOW_RESUME_STALLED` | `true` | Schedule `workflow:resume-stalled` |

### Events

The application's event dispatcher receives `workflow.RunStarted`, `StepTrySucceeded`, `StepTryFailed` (each failed try; `Final` on the last), `RunSuspended`, `RunCompleted`, `RunFailed` and `RunCancelled`. Listeners run inside the advance, so keep them quick, or queue them.

## Testing

`workflowtest.Start` runs a workflow in a test, with no queue and no database: a memory store and a fake clock. Each advance replays `Handle` from the top, as on the workers, so a workflow that is not deterministic fails in its test.

```go group=onboard
func TestOnboard(t *testing.T) {
	r := workflowtest.Start(t, Onboard{UserID: 42},
		workflowtest.MockStep("welcome mail", nil),
		workflowtest.MockStep("tips mail", nil),
	)
	r.AssertStepRan("load user").AssertSleeping()
	r.Travel(3 * 24 * time.Hour)
	r.AssertCompleted().AssertStepRan("tips mail")
}
```

| Option or method | Does |
|---|---|
| `workflowtest.MockStep(name, result)` | Answers the step with `result` instead of running it; an `error` result fails the try |
| `workflowtest.At(t)`, `StartOptions(...)`, `Context(ctx)` | The start time, start options, and the context the steps get |
| `Travel(d)`, `TravelTo(t)` | Move the clock, running each advance as it comes due |
| `Resume(wait, payload)`, `ResumeToken(token, payload)`, `Token(wait)` | Resume waits |
| `Cancel()`, `Retry()` | Act on the run |
| `AssertCompleted()`, `AssertFailed(contains...)`, `AssertCancelled()`, `AssertSleeping()`, `AssertSleepingUntil(t)`, `AssertWaiting(wait)` | The run's state |
| `AssertOutput(v)`, `AssertStepRan(name)`, `AssertStepNotRan(name)`, `AssertStepTries(name, n)`, `AssertAttribute(k, v)` | Its results |
| `Info()`, `Output(&v)`, `Context()`, `Clock()` | Read the run |

To test code that starts workflows without running them, use `workflowtest.Fake`:

```go group=onboard
func TestSignupStartsOnboarding(t *testing.T) {
	f := workflowtest.Fake(t)
	if _, err := signup(context.Background(), &User{ID: 7}); err != nil {
		t.Fatal(err)
	}
	workflowtest.AssertStarted(t, f, func(w Onboard) bool { return w.UserID == 7 })
	workflowtest.AssertNotStarted[Charge](t, f)
}
```

For a whole application, the [tutorial](../tutorials/workflows.md) builds an expense approval with a workflow, a controller that resumes it, and its tests.
