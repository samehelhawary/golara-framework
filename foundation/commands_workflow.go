package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/workflow"
)

func workflowOpsCommands(a *App) []console.Command {
	return []console.Command{
		&workflowListCommand{app: a}, &workflowShowCommand{app: a},
		&workflowRetryCommand{app: a}, &workflowCancelCommand{app: a},
		&workflowResumeCommand{app: a}, &workflowPruneCommand{app: a},
		&workflowResumeStalledCommand{app: a},
	}
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// workflowListCommand lists runs.
type workflowListCommand struct{ app *App }

func (*workflowListCommand) Signature() string {
	return `workflow:list
		{--status= : Only runs with this status (pending, running, sleeping, waiting, completed, failed, cancelled)}
		{--name= : Only runs of this workflow}
		{--attribute=* : Only runs with this attribute (key=value)}
		{--limit=50 : The most runs to list}
		{--json : Output the runs as JSON}`
}

func (*workflowListCommand) Description() string { return "List workflow runs, newest first" }

func (c *workflowListCommand) Handle(ctx context.Context, io *console.IO) error {
	q := workflow.Query{Status: io.Option("status"), Name: io.Option("name")}
	if n, err := strconv.Atoi(io.Option("limit")); err == nil {
		q.Limit = n
	}
	for _, kv := range io.OptionArray("attribute") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return console.Fail("The attribute %q is not key=value.", kv)
		}
		if q.Attributes == nil {
			q.Attributes = map[string]string{}
		}
		q.Attributes[k] = v
	}
	runs, err := c.app.workflows.Store().List(ctx, q)
	if err != nil {
		return err
	}
	if io.OptionBool("json") {
		type row struct {
			ID        string    `json:"id"`
			Name      string    `json:"name"`
			Status    string    `json:"status"`
			WakeAt    time.Time `json:"wake_at,omitzero"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}
		rows := make([]row, 0, len(runs))
		for _, r := range runs {
			rows = append(rows, row{r.ID, r.Name, r.Status, r.WakeAt, r.CreatedAt, r.UpdatedAt})
		}
		b, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		io.Writeln(string(b))
		return nil
	}
	if len(runs) == 0 {
		io.Components().Info("No workflow runs found.")
		return nil
	}
	rows := make([][]string, 0, len(runs))
	for _, r := range runs {
		rows = append(rows, []string{r.ID, r.Name, r.Status, fmtTime(r.WakeAt), fmtTime(r.CreatedAt)})
	}
	io.Table([]string{"ID", "Workflow", "Status", "Wakes at", "Started at"}, rows)
	return nil
}

// workflowShowCommand shows a run and its history.
type workflowShowCommand struct{ app *App }

func (*workflowShowCommand) Signature() string {
	return `workflow:show
		{id : The ID of the run}
		{--json : Output the run as JSON}`
}

func (*workflowShowCommand) Description() string { return "Show a workflow run and its history" }

func (c *workflowShowCommand) Handle(ctx context.Context, io *console.IO) error {
	info, err := c.app.workflows.Find(ctx, io.Argument("id"))
	if errors.Is(err, workflow.ErrNotFound) {
		return console.Fail("The workflow run %s was not found.", io.Argument("id"))
	}
	if err != nil {
		return err
	}
	if io.OptionBool("json") {
		b, err := json.Marshal(info)
		if err != nil {
			return err
		}
		io.Writeln(string(b))
		return nil
	}
	cmp := io.Components()
	io.NewLine()
	cmp.TwoColumnDetail("<fg=green;options=bold>"+info.Name+"</>", info.ID)
	cmp.TwoColumnDetail("Status", info.Status)
	cmp.TwoColumnDetail("Input", string(info.Input))
	if len(info.Output) > 0 {
		cmp.TwoColumnDetail("Output", string(info.Output))
	}
	if info.Error != "" {
		cmp.TwoColumnDetail("Error", "<fg=red>"+info.Error+"</>")
	}
	if !info.WakeAt.IsZero() {
		cmp.TwoColumnDetail("Wakes at", fmtTime(info.WakeAt))
	}
	if info.Key != "" {
		cmp.TwoColumnDetail("Key", info.Key)
	}
	cmp.TwoColumnDetail("Started at", fmtTime(info.CreatedAt))
	if !info.FinishedAt.IsZero() {
		cmp.TwoColumnDetail("Finished at", fmtTime(info.FinishedAt))
	}
	for k, v := range info.Attributes {
		cmp.TwoColumnDetail("Attribute "+k, v)
	}
	if len(info.Steps) > 0 {
		rows := make([][]string, 0, len(info.Steps))
		for _, s := range info.Steps {
			detail := s.Error
			switch {
			case detail != "":
			case s.Kind == workflow.KindStep || s.Kind == workflow.KindWait:
				detail = string(s.Result)
			case s.Kind == workflow.KindSleep:
				detail = "until " + fmtTime(s.WakeAt)
			}
			if (s.Status == workflow.StepRetrying || s.Status == workflow.StepWaiting) && !s.WakeAt.IsZero() {
				detail = strings.TrimSpace(detail + " (until " + fmtTime(s.WakeAt) + ")")
			}
			if len(detail) > 60 {
				detail = detail[:57] + "..."
			}
			tries := ""
			if s.Kind == workflow.KindStep {
				tries = strconv.Itoa(s.Tries)
			}
			rows = append(rows, []string{strconv.Itoa(s.Seq), s.Kind, s.Name, s.Status, tries, detail})
		}
		io.NewLine()
		io.Table([]string{"#", "Kind", "Name", "Status", "Tries", "Result"}, rows)
	}
	io.NewLine()
	return nil
}

// eachRun runs fn for each id argument, reporting each.
func eachRun(io *console.IO, done string, fn func(id string) error) error {
	failed := false
	for _, id := range io.ArgumentArray("id") {
		if err := fn(id); err != nil {
			io.Components().Error(err.Error()) // it names the run
			failed = true
			continue
		}
		io.Components().Info(fmt.Sprintf("Workflow run [%s] %s.", id, done))
	}
	if failed {
		return console.Exit(1)
	}
	return nil
}

// workflowRetryCommand retries failed runs.
type workflowRetryCommand struct{ app *App }

func (*workflowRetryCommand) Signature() string {
	return `workflow:retry
		{id* : The IDs of the failed runs}`
}

func (*workflowRetryCommand) Description() string { return "Retry failed workflow runs" }

func (c *workflowRetryCommand) Handle(ctx context.Context, io *console.IO) error {
	return eachRun(io, "queued for a retry", func(id string) error { return c.app.workflows.Retry(ctx, id) })
}

// workflowCancelCommand cancels runs.
type workflowCancelCommand struct{ app *App }

func (*workflowCancelCommand) Signature() string {
	return `workflow:cancel
		{id* : The IDs of the runs}`
}

func (*workflowCancelCommand) Description() string { return "Cancel workflow runs" }

func (c *workflowCancelCommand) Handle(ctx context.Context, io *console.IO) error {
	return eachRun(io, "cancelled", func(id string) error { return c.app.workflows.Cancel(ctx, id) })
}

// workflowResumeCommand resumes a wait by hand.
type workflowResumeCommand struct{ app *App }

func (*workflowResumeCommand) Signature() string {
	return `workflow:resume
		{id : The ID of the run}
		{wait : The name of the wait}
		{--payload= : The payload, as JSON}`
}

func (*workflowResumeCommand) Description() string { return "Resume a wait of a workflow run" }

func (c *workflowResumeCommand) Handle(ctx context.Context, io *console.IO) error {
	payload := json.RawMessage("null")
	if p := io.Option("payload"); p != "" {
		if !json.Valid([]byte(p)) {
			return console.Fail("The payload is not JSON.")
		}
		payload = json.RawMessage(p)
	}
	id, wait := io.Argument("id"), io.Argument("wait")
	if err := c.app.workflows.Resume(ctx, id, wait, payload); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info(fmt.Sprintf("The wait [%s] of workflow run [%s] was resumed.", wait, id))
	return nil
}

// workflowPruneCommand deletes old finished runs.
type workflowPruneCommand struct{ app *App }

func (*workflowPruneCommand) Signature() string {
	return `workflow:prune
		{--days=30 : Delete runs that finished more than this many days ago}`
}

func (*workflowPruneCommand) Description() string { return "Delete old finished workflow runs" }

func (c *workflowPruneCommand) Handle(ctx context.Context, io *console.IO) error {
	days, err := strconv.Atoi(io.Option("days"))
	if err != nil || days < 0 {
		return console.Fail("--days must be a number of days.")
	}
	n, err := c.app.workflows.Prune(ctx, c.app.clock.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return err
	}
	io.Components().Info(fmt.Sprintf("%d workflow runs deleted.", n))
	return nil
}

// workflowResumeStalledCommand queues the runs whose advance was lost;
// the schedule runs it every minute.
type workflowResumeStalledCommand struct{ app *App }

func (*workflowResumeStalledCommand) Signature() string {
	return `workflow:resume-stalled
		{--overdue=5 : Minutes a run must be overdue}`
}

func (*workflowResumeStalledCommand) Description() string {
	return "Queue workflow runs whose advance was lost"
}

func (c *workflowResumeStalledCommand) Handle(ctx context.Context, io *console.IO) error {
	mins, err := strconv.Atoi(io.Option("overdue"))
	if err != nil || mins < 0 {
		return console.Fail("--overdue must be a number of minutes.")
	}
	n, err := c.app.workflows.ResumeStalled(ctx, time.Duration(mins)*time.Minute)
	if err != nil {
		return err
	}
	if n > 0 || io.IsVerbose() {
		io.Components().Info(fmt.Sprintf("%d stalled workflow runs queued.", n))
	}
	return nil
}
