package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// failedQueueCommands are the failed-job and queue maintenance commands.
func failedQueueCommands(a *App) []console.Command {
	return []console.Command{
		&makeQueueFailedTableCommand{app: a},
		&queueFailedCommand{app: a},
		&queueRetryCommand{app: a},
		&queueForgetCommand{app: a},
		&queueFlushCommand{app: a},
		&queuePruneFailedCommand{app: a},
		&queueClearCommand{app: a},
		&queueMonitorCommand{app: a},
	}
}

// prohibitQueueCommands is set by ProhibitDestructiveQueueCommands.
var prohibitQueueCommands atomic.Bool

// ProhibitDestructiveQueueCommands prohibits (or allows again, with false)
// queue:clear and queue:flush: the source framework's ClearCommand::prohibit
// and FlushFailedCommand::prohibit, typically called in production from a
// provider's Boot method. It is process-wide.
func ProhibitDestructiveQueueCommands(prohibit ...bool) {
	prohibitQueueCommands.Store(len(prohibit) == 0 || prohibit[0])
}

func queueCommandProhibited(io *console.IO) bool {
	if !prohibitQueueCommands.Load() {
		return false
	}
	io.Components().Warn("This command is prohibited from running in this environment.")
	return true
}

// failedJobsConfig reads the "queue.failed" section; the file driver's
// path defaults to storage/framework/cache/failed-jobs.json.
func failedJobsConfig(a *App) queue.FailedConfig {
	r := a.config
	cfg := queue.FailedConfig{
		Driver:   config.Get[string](r, "queue.failed.driver"),
		Database: config.Get[string](r, "queue.failed.database"),
		Table:    config.Get[string](r, "queue.failed.table"),
		Path:     config.Get[string](r, "queue.failed.path"),
		Limit:    config.Get[int](r, "queue.failed.limit"),
	}
	cfg.Application = config.Get[string](r, "app.name")
	cfg.Options, _ = r.Map("queue.failed")
	if cfg.Path == "" {
		cfg.Path = a.StoragePath("framework", "cache", "failed-jobs.json")
	}
	return cfg
}

// failedJobProvider builds the failed-job store from "queue.failed". The
// source framework defaults to "database-uuids", whose table the
// application skeleton creates; Golara defaults to "file" until its
// skeleton ships the table, so failed jobs are kept without one. An
// unsupported driver gives a store that returns the error on every call.
func (a *App) failedJobProvider() queue.FailedJobProvider {
	p, err := queue.NewFailedJobProvider(failedJobsConfig(a), a.db, nil)
	if err != nil {
		return queue.FailedJobsError{Err: err}
	}
	if d, ok := p.(*queue.DatabaseFailedJobProvider); ok {
		d.WithClock(a.clock.Now)
	}
	if f, ok := p.(*queue.FileFailedJobProvider); ok {
		f.WithClock(a.clock.Now)
	}
	return p
}

// failedJobRepository returns the failed-job store, or an error when it
// cannot list jobs.
func (a *App) failedJobRepository() (queue.FailedJobRepository, error) {
	f := a.queue.Failer()
	if r, ok := f.(queue.FailedJobRepository); ok {
		return r, nil
	}
	return nil, console.Fail("The [%T] failed job storage driver does not support listing jobs.", f)
}

// failedQueueTableStub is the source framework's failed_jobs table
// migration stub, as a Go migration.
const failedQueueTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "{{ table }}", func(t *schema.Blueprint) {
				t.ID()
				t.String("uuid").Unique()
				t.String("connection")
				t.String("queue")
				t.LongText("payload")
				t.LongText("exception")
				t.Timestamp("failed_at").UseCurrent()

				t.Index([]string{"connection", "queue", "failed_at"})
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

// makeQueueFailedTableCommand is the source framework's
// make:queue-failed-table (alias queue:failed-table).
type makeQueueFailedTableCommand struct{ app *App }

func (*makeQueueFailedTableCommand) Signature() string { return "make:queue-failed-table" }

func (*makeQueueFailedTableCommand) Description() string {
	return "Create a migration for the failed queue jobs database table"
}

func (*makeQueueFailedTableCommand) Aliases() []string { return []string{"queue:failed-table"} }

func (c *makeQueueFailedTableCommand) Handle(_ context.Context, io *console.IO) error {
	table := config.Get[string](c.app.config, "queue.failed.table")
	if table == "" {
		table = "failed_jobs"
	}
	dir := c.app.DatabasePath("migrations")
	patterns := []string{filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")}
	if table == "failed_jobs" {
		// The application skeleton creates it with the jobs table.
		patterns = append(patterns, filepath.Join(dir, "0001_01_01_000002_create_jobs_table.go"))
	}
	for _, p := range patterns {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			io.Components().Error("Migration already exists.")
			return console.Exit(1)
		}
	}
	stubs, err := os.MkdirTemp("", "golara-failed-jobs-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(failedQueueTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}

// queueFailedCommand is the source framework's queue:failed.
type queueFailedCommand struct{ app *App }

func (*queueFailedCommand) Signature() string {
	return `queue:failed
		{--queue= : Only list the failed jobs for the specified queue}
		{--json : Output the failed jobs as JSON}`
}

func (*queueFailedCommand) Description() string { return "List all of the failed queue jobs" }

func (c *queueFailedCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, err := c.app.failedJobRepository()
	if err != nil {
		return err
	}
	all, err := repo.All(ctx)
	if err != nil {
		return err
	}
	type row struct {
		ID         string `json:"id"`
		Connection string `json:"connection"`
		Queue      string `json:"queue"`
		Class      string `json:"class"`
		FailedAt   string `json:"failed_at"`
	}
	rows := []row{}
	only := io.Option("queue")
	for _, j := range all {
		if only != "" && j.Queue != only {
			continue
		}
		at := ""
		if !j.FailedAt.IsZero() {
			at = j.FailedAt.Format("2006-01-02 15:04:05")
		}
		rows = append(rows, row{j.ID, j.Connection, j.Queue, queue.JobName(j.Payload), at})
	}
	if io.OptionBool("json") {
		b, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		io.Writeln(string(b))
		return nil
	}
	if len(rows) == 0 {
		io.Components().Info("No failed jobs found.")
		return nil
	}
	io.NewLine()
	for _, r := range rows {
		io.Components().TwoColumnDetail(
			fmt.Sprintf("<fg=gray>%s</> %s", r.FailedAt, r.ID),
			fmt.Sprintf("<fg=gray>%s@%s</> %s", r.Connection, r.Queue, r.Class),
		)
	}
	io.NewLine()
	return nil
}

// queueRetryCommand is the source framework's queue:retry.
type queueRetryCommand struct{ app *App }

func (*queueRetryCommand) Signature() string {
	return `queue:retry
		{id?* : The ID of the failed job or "all" to retry all jobs}
		{--queue= : Retry all of the failed jobs for the specified queue}
		{--range=* : Range of job IDs (numeric) to be retried (e.g. 1-5)}`
}

func (*queueRetryCommand) Description() string { return "Retry a failed queue job" }

var retryRange = regexp.MustCompile(`^[0-9]+-[0-9]+$`)

func (c *queueRetryCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, err := c.app.failedJobRepository()
	if err != nil {
		return err
	}
	ids, err := c.jobIDs(ctx, io, repo)
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		io.Components().Info("Pushing failed queue jobs back onto the queue.")
	}
	for _, id := range ids {
		job, err := repo.Find(ctx, id)
		if err != nil {
			return err
		}
		if job == nil {
			io.Components().Error(fmt.Sprintf("Unable to find failed job with ID [%s].", id))
			continue
		}
		if err := events.DispatchTo(ctx, c.app.events, queue.JobRetryRequested{Job: *job}); err != nil {
			return err
		}
		if err := io.Components().Task(id, func() error { return c.retry(ctx, job) }); err != nil {
			return err
		}
		if _, err := repo.Forget(ctx, id); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		io.NewLine()
	} else {
		io.Components().Info("No retryable jobs found.")
	}
	return nil
}

// jobIDs are the ids to retry: every one for "all", a queue's with
// --queue, else the arguments and the --range ranges.
func (c *queueRetryCommand) jobIDs(ctx context.Context, io *console.IO, repo queue.FailedJobRepository) ([]string, error) {
	ids := io.ArgumentArray("id")
	if len(ids) == 1 && ids[0] == "all" {
		return repo.IDs(ctx, "")
	}
	if q := io.Option("queue"); q != "" {
		found, err := repo.IDs(ctx, q)
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			io.Components().Error(fmt.Sprintf("Unable to find failed jobs for queue [%s].", q))
		}
		return found, nil
	}
	return expandRetryIDs(ids, io.OptionArray("range")), nil
}

// expandRetryIDs adds the ids of the "from-to" ranges to ids (counting
// down too, as PHP's range does) and drops duplicates and the ids PHP's
// array_filter drops ("" and "0").
func expandRetryIDs(ids, ranges []string) []string {
	for _, r := range ranges {
		if !retryRange.MatchString(r) {
			continue
		}
		from, to, _ := strings.Cut(r, "-")
		lo, err1 := strconv.Atoi(from)
		hi, err2 := strconv.Atoi(to)
		if err1 != nil || err2 != nil {
			continue
		}
		step := 1
		if hi < lo {
			step = -1
		}
		for n := lo; ; n += step {
			ids = append(ids, strconv.Itoa(n))
			if n == hi {
				break
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// retry pushes the failed job back onto its connection and queue.
func (c *queueRetryCommand) retry(ctx context.Context, job *queue.FailedJob) error {
	conn, err := c.app.queue.Connection(job.Connection)
	if err != nil {
		return err
	}
	payload, err := c.app.queue.RetryPayload(job.Payload)
	if err != nil {
		return err
	}
	_, err = conn.PushRaw(ctx, payload, job.Queue, 0)
	return err
}

// queueForgetCommand is the source framework's queue:forget.
type queueForgetCommand struct{ app *App }

func (*queueForgetCommand) Signature() string {
	return "queue:forget {id* : The IDs of the failed jobs}"
}

func (*queueForgetCommand) Description() string { return "Delete a failed queue job" }

func (c *queueForgetCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, err := c.app.failedJobRepository()
	if err != nil {
		return err
	}
	missing := false
	for _, id := range io.ArgumentArray("id") {
		ok, err := repo.Forget(ctx, id)
		if err != nil {
			return err
		}
		if ok {
			io.Components().Info(fmt.Sprintf("Failed job [%s] deleted successfully.", id))
		} else {
			io.Components().Error(fmt.Sprintf("No failed job matches the ID [%s].", id))
			missing = true
		}
	}
	if missing {
		return console.Exit(1)
	}
	return nil
}

// queueFlushCommand is the source framework's queue:flush.
type queueFlushCommand struct{ app *App }

func (*queueFlushCommand) Signature() string {
	return `queue:flush
		{--hours= : The number of hours to retain failed job data}
		{--queue= : Flush all of the failed jobs for the specified queue}`
}

func (*queueFlushCommand) Description() string { return "Flush the failed queue jobs" }

func (c *queueFlushCommand) Handle(ctx context.Context, io *console.IO) error {
	if queueCommandProhibited(io) {
		return nil
	}
	repo, err := c.app.failedJobRepository()
	if err != nil {
		return err
	}
	hours, err := queueIntOption(io, "hours")
	if err != nil {
		return err
	}
	q := io.Option("queue")
	if err := repo.Flush(ctx, hours, q); err != nil {
		return err
	}
	switch {
	case hours > 0 && q != "":
		io.Components().Info(fmt.Sprintf("All jobs on the [%s] queue that failed more than %d hours ago have been deleted successfully.", q, hours))
	case hours > 0:
		io.Components().Info(fmt.Sprintf("All jobs that failed more than %d hours ago have been deleted successfully.", hours))
	case q != "":
		io.Components().Info(fmt.Sprintf("All failed jobs on the [%s] queue have been deleted successfully.", q))
	default:
		io.Components().Info("All failed jobs deleted successfully.")
	}
	return nil
}

// queuePruneFailedCommand is the source framework's queue:prune-failed.
type queuePruneFailedCommand struct{ app *App }

func (*queuePruneFailedCommand) Signature() string {
	return `queue:prune-failed
		{--hours=24 : The number of hours to retain failed jobs data}`
}

func (*queuePruneFailedCommand) Description() string {
	return "Prune stale entries from the failed jobs table"
}

func (c *queuePruneFailedCommand) Handle(ctx context.Context, io *console.IO) error {
	f := c.app.queue.Failer()
	p, ok := f.(queue.PrunableFailedJobProvider)
	if !ok {
		io.Components().Error(fmt.Sprintf("The [%s] failed job storage driver does not support pruning.", strings.TrimPrefix(fmt.Sprintf("%T", f), "*")))
		return console.Exit(1)
	}
	hours, err := queueIntOption(io, "hours")
	if err != nil {
		return err
	}
	n, err := p.Prune(ctx, c.app.clock.Now().Add(-time.Duration(hours)*time.Hour))
	if err != nil {
		return err
	}
	io.Components().Info(fmt.Sprintf("%d entries deleted.", n))
	return nil
}

// queueClearCommand is the source framework's queue:clear.
type queueClearCommand struct{ app *App }

func (*queueClearCommand) Signature() string {
	return `queue:clear
		{connection? : The name of the queue connection to clear}
		{--queue= : The names of the queues to clear}
		{--force : Force the operation to run when in production}`
}

func (*queueClearCommand) Description() string {
	return "Delete all of the jobs from the specified queues"
}

func (c *queueClearCommand) Handle(ctx context.Context, io *console.IO) error {
	if queueCommandProhibited(io) {
		return console.Exit(1)
	}
	ok, err := confirmToProceed(c.app, io)
	if err != nil {
		return err
	}
	if !ok {
		return console.Exit(1)
	}
	name := io.Argument("connection")
	if name == "" {
		name = c.app.queue.DefaultConnection()
	}
	names := io.Option("queue")
	if names == "" {
		names = config.Get[string](c.app.config, "queue.connections."+name+".queue")
	}
	if names == "" {
		names = "default"
	}
	conn, err := c.app.queue.Connection(name)
	if err != nil {
		return err
	}
	clearer, ok := conn.Driver().(queue.Clearer)
	if !ok {
		io.Components().Error(fmt.Sprintf("Clearing queues is not supported on [%s]", driverName(conn.Driver())))
		return console.Exit(1)
	}
	var (
		queues []string
		seen   = map[string]bool{}
		count  int64
	)
	for _, q := range strings.Split(names, ",") {
		q = strings.TrimSpace(q)
		if q == "" || seen[q] {
			continue
		}
		seen[q] = true
		queues = append(queues, q)
		n, err := clearer.Clear(ctx, conn.QueueName(q))
		if err != nil {
			return err
		}
		count += n
	}
	io.Components().Info(fmt.Sprintf("Cleared %d %s from the [%s] %s",
		count, str.Plural("job", int(count)), strings.Join(queues, ", "), str.Plural("queue", len(queues))))
	return nil
}

// driverName is a driver's type name without its package, the source
// framework's short class name.
func driverName(d queue.Driver) string {
	n := fmt.Sprintf("%T", d)
	n = strings.TrimPrefix(n, "*")
	if i := strings.LastIndex(n, "."); i >= 0 {
		n = n[i+1:]
	}
	return n
}

// queueMonitorCommand is the source framework's queue:monitor.
type queueMonitorCommand struct{ app *App }

func (*queueMonitorCommand) Signature() string {
	return `queue:monitor
		{queues : The names of the queues to monitor}
		{--max=1000 : The maximum number of jobs that can be on the queue before an event is dispatched}
		{--json : Output the queue size as JSON}`
}

func (*queueMonitorCommand) Description() string { return "Monitor the size of the specified queues" }

// monitored is one queue's sizes; the optional ones are nil when the
// driver does not report them.
type monitored struct {
	Connection    string `json:"connection"`
	Queue         string `json:"queue"`
	Size          int64  `json:"size"`
	Pending       *int64 `json:"pending"`
	Delayed       *int64 `json:"delayed"`
	Reserved      *int64 `json:"reserved"`
	OldestPending *int64 `json:"oldest_pending"`
	Status        string `json:"status"`
}

func (c *queueMonitorCommand) Handle(ctx context.Context, io *console.IO) error {
	limit, err := queueIntOption(io, "max")
	if err != nil {
		return err
	}
	var queues []monitored
	for _, spec := range strings.Split(io.Argument("queues"), ",") {
		name, q, ok := strings.Cut(spec, ":")
		if !ok {
			name, q = c.app.queue.DefaultConnection(), spec
		}
		m, err := c.measure(ctx, name, q, int64(limit))
		if err != nil {
			return err
		}
		queues = append(queues, m)
	}
	if io.OptionBool("json") {
		b, err := json.Marshal(queues)
		if err != nil {
			return err
		}
		io.Writeln(string(b))
	} else {
		c.display(ctx, io, queues)
	}
	for _, m := range queues {
		if m.Status != "ALERT" {
			continue
		}
		if err := events.DispatchTo(ctx, c.app.events, queue.QueueBusy{Connection: m.Connection, Queue: m.Queue, Size: m.Size}); err != nil {
			return err
		}
	}
	return nil
}

func (c *queueMonitorCommand) measure(ctx context.Context, name, q string, limit int64) (monitored, error) {
	conn, err := c.app.queue.Connection(name)
	if err != nil {
		return monitored{}, err
	}
	size, err := conn.Size(ctx, q)
	if err != nil {
		return monitored{}, err
	}
	m := monitored{Connection: name, Queue: q, Size: size, Status: "OK"}
	if size >= limit {
		m.Status = "ALERT"
	}
	d, ok := conn.Driver().(queue.Monitorable)
	if !ok {
		return m, nil
	}
	qn := conn.QueueName(q)
	for _, part := range []struct {
		dst *(*int64)
		fn  func(context.Context, string) (int64, error)
	}{{&m.Pending, d.PendingSize}, {&m.Delayed, d.DelayedSize}, {&m.Reserved, d.ReservedSize}} {
		n, err := part.fn(ctx, qn)
		if err != nil {
			return monitored{}, err
		}
		*part.dst = &n
	}
	at, ok, err := d.OldestPending(ctx, qn)
	if err != nil {
		return monitored{}, err
	}
	if ok {
		ts := at.Unix()
		m.OldestPending = &ts
	}
	return m, nil
}

func (c *queueMonitorCommand) display(ctx context.Context, io *console.IO, queues []monitored) {
	na := func(n *int64) string {
		if n == nil {
			return "N/A"
		}
		return strconv.FormatInt(*n, 10)
	}
	io.NewLine()
	io.Components().TwoColumnDetail("<fg=gray>Queue name</>", "<fg=gray>Size / Status</>")
	for _, m := range queues {
		status := "<fg=green;options=bold>OK</>"
		if m.Status == "ALERT" {
			status = "<fg=yellow;options=bold>ALERT</>"
		}
		io.Components().TwoColumnDetail("["+m.Connection+"] "+m.Queue, "["+strconv.FormatInt(m.Size, 10)+"] "+status)
		io.Components().TwoColumnDetail("Pending jobs", na(m.Pending))
		io.Components().TwoColumnDetail("Delayed jobs", na(m.Delayed))
		io.Components().TwoColumnDetail("Reserved jobs", na(m.Reserved))
		oldest := "N/A"
		if m.OldestPending != nil {
			oldest = chrono.Humanize(chrono.WithClock(ctx, c.app.clock), time.Unix(*m.OldestPending, 0))
		}
		io.Components().TwoColumnDetail("Oldest pending job", oldest)
		io.Line("")
	}
	io.NewLine()
}
