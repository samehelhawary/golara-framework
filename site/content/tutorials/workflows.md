# Tutorial: a durable workflow

This tutorial builds an expense approval. An employee files an expense through an API. Small amounts are approved at once; larger ones wait for a manager's decision, for up to three days, then the expense is paid or escalated. The process lives in a [workflow](../deeper/workflows.md): it waits without holding a worker, survives restarts of the worker in the middle, and every step happens once. Along the way you run it on a real worker, look inside a run, and test it, including the three days, in milliseconds.

It takes about 45 minutes. You need Go 1.27 and the `golara` CLI ([Installation](../getting-started/installation.md)), and it helps to have done the [background work tutorial](background-work.md). This page is replayed automatically from its own commands and listings on every change, so what it shows is what runs.

## 1. Create the application

<!-- tutorial-step -->
```sh
golara new expenses --module=example.com/expenses
cd expenses
```

A new application queues jobs on the `database` connection, which suits workflows: a workflow's sleeps and waits are delayed jobs, and the `sync` connection cannot delay a job. Add the workflow tables, then migrate:

<!-- tutorial-step -->
```sh
go run ./cmd/app make:workflow-tables
go run ./cmd/app migrate
```

The migration creates the `workflow_runs` table and the tables of each run's history: its steps, sleeps and waits, the payloads that resumed its waits, and its attributes.

## 2. The workflow

<!-- tutorial-step -->
```sh
go run ./cmd/app make:workflow ExpenseApproval
```

The command writes `app/workflows/expense_approval.go`, with a `Handle` method and the line that registers the workflow. Replace the file with the approval:

<!-- tutorial-file app/workflows/expense_approval.go -->
```go ignore
package workflows

import (
	"context"
	"errors"
	"time"

	"github.com/samehelhawary/golara-framework/log"
	"github.com/samehelhawary/golara-framework/workflow"
)

func init() { workflow.Register[ExpenseApproval]("workflows.ExpenseApproval") }

// ExpenseApproval approves an expense: at once up to AutoApproveLimit,
// else by a manager's decision within three days.
type ExpenseApproval struct {
	Employee string `json:"employee"`
	Amount   int    `json:"amount"` // in cents
	Reason   string `json:"reason"`
}

// AutoApproveLimit is the largest amount approved without a manager.
const AutoApproveLimit = 100_00

// Decision is the manager's answer, which resumes the run.
type Decision struct {
	Approved bool   `json:"approved"`
	By       string `json:"by"`
}

// Result is the run's output.
type Result struct {
	Status string `json:"status"` // approved, rejected or escalated
	By     string `json:"by,omitempty"`
	Paid   bool   `json:"paid"`
}

// Handle runs the approval. It is replayed from the top on every
// advance, with the saved results of the steps that already ran.
func (w ExpenseApproval) Handle(run *workflow.Run) error {
	if err := run.SetAttribute("employee", w.Employee); err != nil {
		return err
	}
	if w.Amount <= AutoApproveLimit {
		if err := w.pay(run); err != nil {
			return err
		}
		return run.SetOutput(Result{Status: "approved", By: "policy", Paid: true})
	}

	if err := run.Do("ask the manager", func(ctx context.Context) error {
		log.Info(ctx, "approval requested", "run", run.ID(), "employee", w.Employee, "amount", w.Amount)
		return nil
	}); err != nil {
		return err
	}

	decision, err := workflow.WaitFor[Decision](run, "manager decision", workflow.Within(72*time.Hour))
	if errors.Is(err, workflow.ErrTimedOut) {
		if err := run.Do("escalate", func(ctx context.Context) error {
			log.Warning(ctx, "no decision in three days, escalated", "run", run.ID())
			return nil
		}); err != nil {
			return err
		}
		return run.SetOutput(Result{Status: "escalated"})
	}
	if err != nil {
		return err
	}

	if !decision.Approved {
		return run.SetOutput(Result{Status: "rejected", By: decision.By})
	}
	if err := w.pay(run); err != nil {
		return err
	}
	return run.SetOutput(Result{Status: "approved", By: decision.By, Paid: true})
}

// pay pays the expense. A failed try is retried later, up to five
// times, without holding a worker in between.
func (w ExpenseApproval) pay(run *workflow.Run) error {
	return run.Do("pay", func(ctx context.Context) error {
		s, _ := workflow.CurrentStep(ctx)
		// A real payment API gets s.Key as its idempotency key: the
		// same on every try, so a retried payment is paid once.
		log.Info(ctx, "expense paid", "run", run.ID(), "employee", w.Employee, "amount", w.Amount, "key", s.Key)
		return nil
	}, workflow.Tries(5), workflow.Backoff(time.Minute, 10*time.Minute))
}
```

Three things make this a workflow rather than a long function:

- **Steps.** `run.Do` runs its function once in the run's life. Its result, here just "done", is saved. When the run comes back after the wait, `Handle` starts from the top again; `ask the manager` is already saved, so it does not run, or log, a second time.
- **The wait.** `workflow.WaitFor` ends the advance and frees the worker. The run sleeps in the database until a decision arrives or the three days pass, when it gets `workflow.ErrTimedOut`.
- **Determinism.** Everything outside the steps must make the same calls on every replay. `Handle` branches only on its input and on the saved decision; it never reads the clock or the database directly.

## 3. The API

The API starts runs, reads them, and resumes the wait with the manager's decision. Create `app/http/controllers/expense_controller.go`:

<!-- tutorial-file app/http/controllers/expense_controller.go -->
```go ignore
package controllers

import (
	"errors"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/workflow"

	"example.com/expenses/app/workflows"
)

// ExpenseController files expenses and records decisions on them.
type ExpenseController struct{}

// Store files an expense: it starts an approval and answers with its ID.
func (ExpenseController) Store(c *http.Ctx) error {
	in, err := http.BindJSON[workflows.ExpenseApproval](c)
	if err != nil {
		return err
	}
	if in.Employee == "" || in.Amount <= 0 {
		return c.JSON(422, map[string]string{"message": "An employee and a positive amount are required."})
	}
	id, err := workflow.Start(c, in, workflow.Attribute("employee", in.Employee))
	if err != nil {
		return err
	}
	return c.JSON(202, map[string]string{"id": id})
}

// Show answers with the approval's status and result.
func (ExpenseController) Show(c *http.Ctx) error {
	info, err := workflow.Find(c, c.Param("expense"))
	if errors.Is(err, workflow.ErrNotFound) {
		return c.JSON(404, map[string]string{"message": "No such expense."})
	}
	if err != nil {
		return err
	}
	var result *workflows.Result
	if len(info.Output) > 0 {
		result = &workflows.Result{}
		if err := info.DecodeOutput(result); err != nil {
			return err
		}
	}
	return c.JSON(200, map[string]any{"id": info.ID, "status": info.Status, "result": result})
}

// Decide resumes the approval's wait with the manager's decision.
func (ExpenseController) Decide(c *http.Ctx) error {
	d, err := http.BindJSON[workflows.Decision](c)
	if err != nil {
		return err
	}
	err = workflow.Resume(c, c.Param("expense"), "manager decision", d)
	switch {
	case errors.Is(err, workflow.ErrNotFound):
		return c.JSON(404, map[string]string{"message": "No such expense."})
	case errors.Is(err, workflow.ErrRunFinished), errors.Is(err, workflow.ErrWaitClosed):
		return c.JSON(409, map[string]string{"message": "The expense is no longer waiting for a decision."})
	case err != nil:
		return err
	}
	return c.JSON(202, map[string]bool{"accepted": true})
}
```

`workflow.Start` saves the run and queues its first advance; the request does not wait for any of the work. `workflow.Resume` saves the decision and queues an advance; a decision that arrives twice counts once.

In `routes/api.go`, import the controllers and add the routes at the end of `API`:

<!-- tutorial-patch routes/api.go
<<<<
	"github.com/samehelhawary/golara-framework/routing"
)
====
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/expenses/app/http/controllers"
)
>>>>
<<<<
	}).As("api.ping")
}
====
	}).As("api.ping")
	r.Post("/expenses", controllers.ExpenseController{}.Store).As("api.expenses.store")
	r.Get("/expenses/{expense}", controllers.ExpenseController{}.Show).As("api.expenses.show")
	r.Post("/expenses/{expense}/decision", controllers.ExpenseController{}.Decide).As("api.expenses.decide")
}
>>>>
-->
```go ignore
	r.Post("/expenses", controllers.ExpenseController{}.Store).As("api.expenses.store")
	r.Get("/expenses/{expense}", controllers.ExpenseController{}.Show).As("api.expenses.show")
	r.Post("/expenses/{expense}/decision", controllers.ExpenseController{}.Decide).As("api.expenses.decide")
```

The controller imports `app/workflows`, so the workflow's `init` registers it in every process of the application: the server that starts runs, and the workers that advance them.

<!-- tutorial-step -->
```sh
go build ./...
go vet ./...
```

## 4. File an expense

Start the application:

<!-- tutorial-step -->
```sh
go run ./cmd/app
```

In a second terminal, file a dinner of 240.00:

<!-- tutorial-step set=EXPENSE=id -->
```sh
curl -X POST http://localhost:8000/api/expenses \
  -H "Content-Type: application/json" \
  -d '{"employee":"ana","amount":24000,"reason":"Client dinner"}'
```

```text
{"id":"01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10"}
```

The examples below write the ID as `$EXPENSE`; paste yours. Ask about the expense:

<!-- tutorial-step -->
```sh
curl http://localhost:8000/api/expenses/$EXPENSE
```

```text
{"id":"01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10","result":null,"status":"pending"}
```

The run is saved, `pending`, and its first advance is a job in the `jobs` table. Nothing ran yet, because no worker is running. In the second terminal, run the queue until it is empty:

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:work --stop-when-empty
```

```text
   INFO  Processing jobs from the [default] queue.

  2026-12-15 10:04:31 workflow run 01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10  RUNNING
time=2026-12-15T10:04:31.204+00:00 level=INFO msg="approval requested" run=01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10 employee=ana amount=24000
  2026-12-15 10:04:31 workflow run 01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10  12.84ms DONE
```

The advance ran `ask the manager`, which logged `approval requested`, reached the wait, and ended. The worker is free; the run waits in the database. Look inside it:

<!-- tutorial-step -->
```sh
go run ./cmd/app workflow:show $EXPENSE
```

```text
  workflows.ExpenseApproval ............. 01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10
  Status ............................................................. waiting
  Input ........... {"employee":"ana","amount":24000,"reason":"Client dinner"}
  Wakes at ............................................... 2026-12-18 10:04:31
  Started at ............................................. 2026-12-15 10:04:30
  Attribute employee ..................................................... ana

+---+------+------------------+-----------+-------+-----------------------------+
| # | Kind | Name             | Status    | Tries | Result                      |
+---+------+------------------+-----------+-------+-----------------------------+
| 1 | step | ask the manager  | completed | 1     |                             |
| 2 | wait | manager decision | waiting   |       | (until 2026-12-18 10:04:31) |
+---+------+------------------+-----------+-------+-----------------------------+
```

"Wakes at" is the wait's timeout: a delayed job in the queue brings the run back then, unless a decision comes first.

## 5. Decide

The manager approves:

<!-- tutorial-step -->
```sh
curl -X POST http://localhost:8000/api/expenses/$EXPENSE/decision \
  -H "Content-Type: application/json" \
  -d '{"approved":true,"by":"maria"}'
```

```text
{"accepted":true}
```

The decision is saved and an advance is queued. Run the worker again:

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:work --stop-when-empty
```

This advance replayed `Handle` from the top: `ask the manager` returned its saved result without logging again, the wait returned maria's decision, and `pay` ran. The worker prints one line, `expense paid`, with the payment's idempotency key. Ask again:

<!-- tutorial-step -->
```sh
curl http://localhost:8000/api/expenses/$EXPENSE
```

```text
{"id":"01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10","result":{"status":"approved","by":"maria","paid":true},"status":"completed"}
```

A second decision is refused, because the run no longer waits:

<!-- tutorial-step status=409 -->
```sh
curl -X POST http://localhost:8000/api/expenses/$EXPENSE/decision \
  -H "Content-Type: application/json" \
  -d '{"approved":false,"by":"bob"}'
```

```text
{"message":"The expense is no longer waiting for a decision."}
```

A small expense needs no one:

<!-- tutorial-step set=TAXI=id -->
```sh
curl -X POST http://localhost:8000/api/expenses \
  -H "Content-Type: application/json" \
  -d '{"employee":"ana","amount":2500,"reason":"Taxi"}'
```

<!-- tutorial-step -->
```sh
go run ./cmd/app queue:work --stop-when-empty
go run ./cmd/app workflow:list --attribute=employee=ana
```

```text
+--------------------------------------+---------------------------+-----------+----------+---------------------+
| ID                                   | Workflow                  | Status    | Wakes at | Started at          |
+--------------------------------------+---------------------------+-----------+----------+---------------------+
| 01a27c31-0d2e-7b55-8a61-41c9e3f07d22 | workflows.ExpenseApproval | completed |          | 2026-12-15 10:06:02 |
| 01a27c2e-5a0b-7c41-9d37-2f1e8b6a4c10 | workflows.ExpenseApproval | completed |          | 2026-12-15 10:04:30 |
+--------------------------------------+---------------------------+-----------+----------+---------------------+
```

Stop the server with Ctrl+C.

## 6. Tests

Three days is too long to wait in a test, and a test should not need a worker. The `workflowtest` package runs a workflow with a fake clock and no queue: each advance still replays `Handle` from the top, so the test checks the workflow as the workers run it. Create `tests/feature/expense_test.go`:

<!-- tutorial-file tests/feature/expense_test.go -->
```go ignore
package feature

import (
	"testing"
	"time"

	gtest "github.com/samehelhawary/golara-framework/testing"
	"github.com/samehelhawary/golara-framework/workflow/workflowtest"

	"example.com/expenses/app/workflows"
	"example.com/expenses/bootstrap"
)

var dinner = workflows.ExpenseApproval{Employee: "ana", Amount: 240_00, Reason: "Client dinner"}

func TestSmallExpensesAreApprovedAtOnce(t *testing.T) {
	r := workflowtest.Start(t, workflows.ExpenseApproval{Employee: "ana", Amount: 25_00})
	r.AssertCompleted().
		AssertStepRan("pay").
		AssertStepNotRan("ask the manager").
		AssertOutput(workflows.Result{Status: "approved", By: "policy", Paid: true})
}

func TestTheManagerApproves(t *testing.T) {
	r := workflowtest.Start(t, dinner)
	r.AssertWaiting("manager decision").AssertStepNotRan("pay")

	r.Travel(24 * time.Hour).AssertWaiting("manager decision")
	r.Resume("manager decision", workflows.Decision{Approved: true, By: "maria"})

	r.AssertCompleted().
		AssertStepTries("pay", 1).
		AssertAttribute("employee", "ana").
		AssertOutput(workflows.Result{Status: "approved", By: "maria", Paid: true})
}

func TestTheManagerRejects(t *testing.T) {
	r := workflowtest.Start(t, dinner)
	r.Resume("manager decision", workflows.Decision{Approved: false, By: "maria"})
	r.AssertCompleted().AssertStepNotRan("pay").
		AssertOutput(workflows.Result{Status: "rejected", By: "maria"})
}

func TestNoDecisionInThreeDaysEscalates(t *testing.T) {
	r := workflowtest.Start(t, dinner)
	r.Travel(72 * time.Hour)
	r.AssertCompleted().AssertStepRan("escalate").AssertStepNotRan("pay").
		AssertOutput(workflows.Result{Status: "escalated"})
}

func TestAFailedPaymentIsRetried(t *testing.T) {
	r := workflowtest.Start(t, workflows.ExpenseApproval{Employee: "ana", Amount: 25_00},
		workflowtest.MockStep("pay", errBankDown))
	r.AssertSleeping().AssertStepTries("pay", 1)
	r.Travel(time.Minute).AssertStepTries("pay", 2)
	r.Travel(4 * 10 * time.Minute).AssertFailed(`step "pay" failed after 5 tries`, "bank down")
}

type bankError struct{}

func (bankError) Error() string { return "bank down" }

var errBankDown error = bankError{}

// The API starts an approval; workflowtest.Fake records it instead of
// running it.
func TestFilingAnExpenseStartsAnApproval(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)
	started := workflowtest.Fake(t)

	app.PostJSON("/api/expenses", map[string]any{"employee": "ana", "amount": 240_00, "reason": "Client dinner"}).
		AssertStatus(202)
	app.PostJSON("/api/expenses", map[string]any{"employee": "ana"}).AssertStatus(422)

	workflowtest.AssertStartedTimes(t, started, 1, func(w workflows.ExpenseApproval) bool {
		return w.Employee == "ana" && w.Amount == 240_00
	})
}
```

<!-- tutorial-step -->
```sh
go test ./...
```

What the tests show:

- `workflowtest.Start` runs the advances that are due at once. The dinner stops at the wait, as on the worker.
- `Travel` moves the fake clock and runs each advance when it comes due: a day is not enough to time out, three days are.
- `Resume` delivers the decision, as the controller does.
- `MockStep` answers a step instead of running it. An error fails the try; the run sleeps until the next try, and `Travel` gets it there. After five tries the step fails, and so does the run.
- `workflowtest.Fake` replaces the workflows of the application under test: the API's `workflow.Start` is recorded, and nothing runs.

## Running it in production

- **Workers.** Advances are ordinary jobs, so run `queue:work` as for any queue ([Queues](../deeper/queues.md#running-in-production)). Restart workers on deploy: a run that waits keeps waiting, and its next advance runs the new code against the saved history.
- **The scheduler.** An application with workflows schedules `workflow:resume-stalled` every minute. It finds runs whose queued advance was lost, such as a job deleted by hand, and queues them again. Run `schedule:work`, or `schedule:run` from cron.
- **Changing a workflow.** Runs in flight replay the new code against their saved history. Do not rename steps that runs may have saved. To add a step before the point some runs have reached, wrap it in `if run.Changed("...")` ([Changing a workflow](../deeper/workflows.md#changing-a-workflow-while-runs-are-in-flight)). A replay that no longer matches fails the run with `workflow.ErrNondeterministic`, and `workflow:retry` runs it again once the code fits.
- **Cleaning up.** `workflow:prune --days=30` deletes old finished runs; schedule it daily.

## Where next

- [Workflows](../deeper/workflows.md): retries and their policies, tokens and resume URLs for callers that do not know the run, cancellation, events and every command.
- [Background work](background-work.md): queued jobs, mail and events, for work of one step.
