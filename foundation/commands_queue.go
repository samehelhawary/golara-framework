package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

func queueCommands(a *App) []console.Command {
	return []console.Command{&queueWorkCommand{app: a}}
}

// queueWorkCommand is the source framework's queue:work (queue:listen is
// an alias: Go runs jobs in the worker process).
type queueWorkCommand struct {
	app      *App
	once     sync.Once
	mu       sync.Mutex
	started  map[*queue.Job]time.Time
	json     bool
	io       *console.IO
	nowClock func() time.Time
}

func (*queueWorkCommand) Signature() string {
	return `queue:work
		{connection? : The name of the queue connection to work}
		{--name=default : The name of the worker}
		{--queue= : The names of the queues to work}
		{--once : Only process the next job on the queue}
		{--stop-when-empty : Stop when no job is available (delayed jobs and jobs waiting for a retry are left queued)}
		{--stop-when-empty-for=0 : Stop when no jobs have been processed for the given number of seconds}
		{--backoff=0 : The number of seconds to wait before retrying a job that encountered an uncaught exception}
		{--max-jobs=0 : The number of jobs to process before stopping}
		{--max-time=0 : The maximum number of seconds the worker should run}
		{--force : Force the worker to run even in maintenance mode}
		{--memory=0 : The memory limit in megabytes (0 for none)}
		{--sleep=3 : The number of seconds to sleep when no job is available}
		{--rest=0 : The number of seconds to rest between jobs}
		{--timeout=60 : The number of seconds a job can run}
		{--tries=1 : The number of times to attempt a job before logging it failed}
		{--concurrency=1 : The number of jobs to run at once}
		{--json : Output the queue worker information as JSON}`
}

func (*queueWorkCommand) Description() string {
	return "Start processing jobs on the queue as a daemon"
}

func (*queueWorkCommand) Aliases() []string { return []string{"queue:listen"} }

func queueSeconds(io *console.IO, name string) (time.Duration, error) {
	v := io.Option(name)
	if v == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, console.Fail("The --%s option must be a number of seconds.", name)
	}
	return time.Duration(f * float64(time.Second)), nil
}

func queueIntOption(io *console.IO, name string) (int, error) {
	v := io.Option(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, console.Fail("The --%s option must be an integer.", name)
	}
	return n, nil
}

func (c *queueWorkCommand) options(io *console.IO) (queue.WorkerOptions, error) {
	o := queue.WorkerOptions{
		Name:          io.Option("name"),
		Connection:    io.Argument("connection"),
		Force:         io.OptionBool("force"),
		StopWhenEmpty: io.OptionBool("stop-when-empty"),
	}
	if o.Connection == "" {
		o.Connection = config.Get[string](c.app.config, "queue.default")
	}
	q := io.Option("queue")
	if q == "" {
		q = config.Get(c.app.config, "queue.connections."+o.Connection+".queue", "default")
	}
	o.Queues = strings.Split(q, ",")
	var err error
	durations := []struct {
		name string
		dst  *time.Duration
	}{
		{"stop-when-empty-for", &o.StopWhenEmptyFor}, {"max-time", &o.MaxTime},
		{"sleep", &o.Sleep}, {"rest", &o.Rest}, {"timeout", &o.Timeout},
	}
	for _, d := range durations {
		if *d.dst, err = queueSeconds(io, d.name); err != nil {
			return o, err
		}
	}
	if o.Timeout == 0 {
		o.Timeout = -1
	}
	if o.Sleep == 0 {
		o.Sleep = time.Nanosecond
	}
	backoff, err := queueSeconds(io, "backoff")
	if err != nil {
		return o, err
	}
	if backoff > 0 {
		o.Backoff = []time.Duration{backoff}
	}
	ints := []struct {
		name string
		dst  *int
	}{{"max-jobs", &o.MaxJobs}, {"memory", &o.MemoryMB}, {"tries", &o.MaxTries}, {"concurrency", &o.Concurrency}}
	for _, n := range ints {
		if *n.dst, err = queueIntOption(io, n.name); err != nil {
			return o, err
		}
	}
	if o.MaxTries == 0 {
		o.MaxTries = queue.Unlimited
	}
	return o, nil
}

func (c *queueWorkCommand) Handle(ctx context.Context, io *console.IO) error {
	// Ctrl+C or SIGTERM stops the worker gracefully: the jobs that are
	// running finish first.
	ctx, stop := stopOnSignal(ctx)
	defer stop()
	opts, err := c.options(io)
	if err != nil {
		return err
	}
	c.io, c.json, c.nowClock = io, io.OptionBool("json"), c.app.clock.Now
	w := queue.NewWorker(c.app.queue, opts)
	w.IsDownForMaintenance = c.app.IsDownForMaintenance
	if io.OptionBool("once") {
		if !opts.Force && w.IsDownForMaintenance() {
			w.Sleep(ctx, opts.Sleep)
			return nil
		}
		c.listen()
		return w.RunNextJob(ctx)
	}
	c.listen()
	if !c.json {
		label := "queue"
		if len(opts.Queues) > 1 {
			label = "queues"
		}
		io.Components().Info(fmt.Sprintf("Processing jobs from the [%s] %s.", strings.Join(opts.Queues, ","), label))
	}
	reason, err := w.Run(ctx)
	if err != nil {
		return err
	}
	if !c.json && reason != queue.StopInterrupted && io.IsVerbose() {
		io.Components().Info("Worker stopped: " + string(reason) + ".")
	}
	return nil
}

// listen writes a line per job, as the source framework does.
func (c *queueWorkCommand) listen() {
	c.once.Do(func() {
		c.started = map[*queue.Job]time.Time{}
		d := c.app.events
		// Work a job deferred runs once the job was attempted, not when
		// the worker exits.
		events.Listen(d, func(ctx context.Context, e queue.JobAttempted) error {
			c.app.flushDeferred(ctx, e.Err != nil)
			return nil
		})
		events.Listen(d, func(_ context.Context, e queue.JobProcessing) error { c.write(e.Job, "starting", nil); return nil })
		events.Listen(d, func(_ context.Context, e queue.JobProcessed) error {
			if !e.Job.HasFailed() {
				c.write(e.Job, "success", nil)
			}
			return nil
		})
		events.Listen(d, func(_ context.Context, e queue.JobReleasedAfterError) error {
			c.write(e.Job, "released_after_exception", e.Err)
			return nil
		})
		events.Listen(d, func(_ context.Context, e queue.JobFailed) error { c.write(e.Job, "failed", e.Err); return nil })
	})
}

func (c *queueWorkCommand) write(job *queue.Job, status string, cause error) {
	io := c.io
	if io == nil || io.IsQuiet() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.nowClock()
	var took time.Duration
	if status == "starting" {
		c.started[job] = now
	} else {
		took = now.Sub(c.started[job])
		delete(c.started, job)
	}
	if c.json {
		c.writeJSON(job, status, cause, now, took)
		return
	}
	name := job.ResolveName()
	head := fmt.Sprintf("  <fg=gray>%s</> %s", now.Format("2006-01-02 15:04:05"), name)
	extra := 0
	if io.IsVerbose() {
		head += fmt.Sprintf(" <fg=gray>%s</> <fg=blue>%s</> <fg=blue>%s</>", job.ID(), job.ConnectionName(), job.Queue())
		extra = console.Width(job.ID()) + console.Width(job.ConnectionName()) + console.Width(job.Queue()) + 2
	}
	width := console.TerminalWidth()
	if status == "starting" {
		dots := max(width-console.Width(name)-extra-33, 0)
		io.Writeln(head + " <fg=gray>" + strings.Repeat(".", dots) + "</> <fg=yellow;options=bold>RUNNING</>")
		return
	}
	result, color := "FAIL", "red"
	switch {
	case status == "success" && job.IsReleased():
		result, color = "RELEASED", "yellow"
	case status == "success":
		result, color = "DONE", "green"
	case status == "released_after_exception":
		result, color = "FAIL", "yellow"
	}
	run := runTimeForHumans(took)
	dots := max(width-console.Width(name)-extra-console.Width(run)-console.Width(result)-27, 0)
	io.Writeln(head + " <fg=gray>" + strings.Repeat(".", dots) + " " + run + "</> <fg=" + color + ";options=bold>" + result + "</>")
}

func (c *queueWorkCommand) writeJSON(job *queue.Job, status string, cause error, now time.Time, took time.Duration) {
	level := "warning"
	if status == "starting" || status == "success" {
		level = "info"
	}
	result := ""
	switch {
	case job.IsDeleted():
		result = "deleted"
	case job.IsReleased():
		result = "released"
	case job.HasFailed():
		result = "failed"
	}
	log := map[string]any{
		"level": level, "id": job.ID(), "uuid": job.UUID(), "connection": job.ConnectionName(),
		"queue": job.Queue(), "job": job.ResolveName(), "status": status, "result": result,
		"attempts": job.Attempts(), "timestamp": now.Format("2006-01-02T15:04:05.000000-07:00"),
	}
	if cause != nil {
		log["exception"] = fmt.Sprintf("%T", cause)
		log["message"] = cause.Error()
	}
	if status != "starting" {
		log["duration"] = took.Seconds()
	}
	for k, v := range log {
		if v == "" || v == 0 {
			delete(log, k)
		}
	}
	b, _ := json.Marshal(log)
	c.io.Writeln(string(b))
}

// runTimeForHumans formats a job's run time as the source framework does.
func runTimeForHumans(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms < 1000 {
		return strconv.FormatFloat(ms, 'f', 2, 64) + "ms"
	}
	return strconv.FormatFloat(ms/1000, 'f', 2, 64) + "s"
}
