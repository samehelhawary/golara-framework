package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/schedule"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// scheduleCommands are the source framework's schedule:* commands.
func scheduleCommands(a *App) []console.Command {
	return []console.Command{
		&scheduleRunCommand{app: a},
		&scheduleWorkCommand{app: a},
		&scheduleListCommand{app: a},
		&scheduleTestCommand{app: a},
		&scheduleInterruptCommand{app: a},
		&scheduleClearCacheCommand{app: a},
		&schedulePauseCommand{app: a},
		&scheduleResumeCommand{app: a},
		&scheduleFinishCommand{app: a},
	}
}

// --- schedule:run ---

type scheduleRunCommand struct{ app *App }

func (*scheduleRunCommand) Signature() string {
	return `schedule:run
		{--whisper : Do not output message indicating that no jobs were ready to run}`
}

func (*scheduleRunCommand) Description() string { return "Run the scheduled commands" }

func (c *scheduleRunCommand) Handle(ctx context.Context, io *console.IO) error {
	return c.app.Schedule().RunDue(ctx, io, schedule.RunDueOptions{Whisper: io.OptionBool("whisper")})
}

// --- schedule:work ---

type scheduleWorkCommand struct{ app *App }

func (*scheduleWorkCommand) Signature() string {
	return `schedule:work
		{--run-output-file= : The file to direct <info>schedule:run</info> output to}
		{--whisper : Do not output message indicating that no jobs were ready to run}`
}

func (*scheduleWorkCommand) Description() string { return "Start the schedule worker" }

func (c *scheduleWorkCommand) Handle(ctx context.Context, io *console.IO) error {
	// Ctrl+C or SIGTERM stops the worker once the runs in flight are done.
	ctx, stop := stopOnSignal(ctx)
	defer stop()
	if c.app.Environment() == "local" || io.IsVerbose() {
		io.Components().Info("Running scheduled tasks.")
	}
	args := []string{}
	if io.OptionBool("whisper") {
		args = append(args, "--whisper")
	}
	file := io.Option("run-output-file")
	var mu sync.Mutex
	c.app.Schedule().Work(ctx, func(ctx context.Context, _ time.Time) {
		out, _, err := c.app.Console().Call(ctx, "schedule:run", args...)
		// Work the tasks deferred runs after each pass, not when the
		// worker exits.
		c.app.flushDeferred(ctx, err != nil)
		if err != nil {
			out += err.Error() + "\n"
		}
		mu.Lock()
		defer mu.Unlock()
		if file != "" {
			if werr := appendFile(file, out); werr != nil {
				c.app.Report(ctx, werr)
			}
			return
		}
		io.Write(out)
	})
	return nil
}

func appendFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // the path is the operator's
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// --- schedule:list ---

type scheduleListCommand struct{ app *App }

func (*scheduleListCommand) Signature() string {
	return `schedule:list
		{--timezone= : The timezone that times should be displayed in}
		{--next : Sort the listed tasks by their next due date}
		{--json : Output the scheduled tasks as JSON}
		{--environment= : Only list the tasks of an environment}`
}

func (*scheduleListCommand) Description() string { return "List all scheduled tasks" }

type scheduleListRow struct {
	Expression       string   `json:"expression"`
	Command          string   `json:"command"`
	Description      *string  `json:"description"`
	NextDueDate      string   `json:"next_due_date"`
	NextDueDateHuman string   `json:"next_due_date_human"`
	Timezone         string   `json:"timezone"`
	HasMutex         bool     `json:"has_mutex"`
	RepeatSeconds    *int     `json:"repeat_seconds"`
	Environments     []string `json:"environments"`
	OnOneServer      bool     `json:"on_one_server"`
	event            *schedule.Event
	next             time.Time
}

func (c *scheduleListCommand) Handle(ctx context.Context, io *console.IO) error {
	s := c.app.Schedule()
	events := s.Events()
	if env := io.Option("environment"); env != "" {
		events = s.EventsForEnvironments(env)
	}
	if len(events) == 0 {
		if io.OptionBool("json") {
			io.Writeln("[]")
			return nil
		}
		io.Components().Info("No scheduled tasks have been defined.")
		return nil
	}
	tzName := io.Option("timezone")
	if tzName == "" {
		tzName = config.Get[string](c.app.config, "app.timezone")
	}
	if tzName == "" {
		tzName = "UTC"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		return fmt.Errorf("schedule:list: %w", err)
	}
	now := c.app.clock.Now()
	hctx := chrono.WithClock(ctx, c.app.clock)
	rows := make([]scheduleListRow, 0, len(events))
	for _, e := range events {
		next := e.NextDueDate(now).In(loc)
		mutex, _ := s.EventMutex().Exists(ctx, e)
		r := scheduleListRow{
			Expression:       e.Expression(),
			Command:          e.Command(),
			NextDueDate:      next.Format("2006-01-02 15:04:05 -07:00"),
			NextDueDateHuman: chrono.Humanize(hctx, next),
			Timezone:         loc.String(),
			HasMutex:         mutex,
			Environments:     e.EnvironmentNames(),
			OnOneServer:      e.OnOneServerEnabled(),
			event:            e,
			next:             next,
		}
		if r.Command == "" {
			r.Command = e.Summary()
		}
		if d := e.Description(); d != "" {
			r.Description = &d
		}
		if e.IsRepeatable() {
			n := e.RepeatSeconds()
			r.RepeatSeconds = &n
		}
		if r.Environments == nil {
			r.Environments = []string{}
		}
		rows = append(rows, r)
	}
	if io.OptionBool("next") {
		slices.SortStableFunc(rows, func(a, b scheduleListRow) int { return a.next.Compare(b.next) })
	}
	if io.OptionBool("json") {
		b, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		io.Writeln(string(b))
		return nil
	}
	c.render(io, rows)
	return nil
}

func (c *scheduleListCommand) render(io *console.IO, rows []scheduleListRow) {
	var spacing []int
	repeatWidth := 0
	for _, r := range rows {
		for i, f := range strings.Fields(r.Expression) {
			if i >= len(spacing) {
				spacing = append(spacing, 0)
			}
			spacing[i] = max(spacing[i], console.Width(f))
		}
		if r.RepeatSeconds != nil {
			repeatWidth = max(repeatWidth, len(strconv.Itoa(*r.RepeatSeconds))+2)
		}
	}
	width := console.TerminalWidth()
	io.NewLine()
	for _, r := range rows {
		fields := strings.Fields(r.Expression)
		for i := range fields {
			fields[i] += strings.Repeat(" ", max(spacing[i]-console.Width(fields[i]), 0))
		}
		expression := strings.Join(fields, " ")
		repeat := ""
		if r.RepeatSeconds != nil {
			repeat = strconv.Itoa(*r.RepeatSeconds) + "s "
		}
		repeat += strings.Repeat(" ", max(repeatWidth-len(repeat), 0))
		command := r.Command
		if console.Width(command) > 1 {
			command += " "
		}
		next := r.NextDueDateHuman
		if io.IsVerbose() {
			next = r.NextDueDate
		}
		mutex := ""
		if r.HasMutex {
			mutex = "Has Mutex › "
		}
		label := "Next Due:"
		dots := strings.Repeat(".", max(width-console.Width(expression+repeat+command+label+next+mutex)-9, 0))
		line := fmt.Sprintf("  <fg=yellow>%s</> %s%s<fg=gray>%s %s%s %s</>", expression, repeat, command, dots, mutex, label, next)
		if io.IsVerbose() && r.Description != nil {
			line += "\n" + strings.Repeat(" ", console.Width(expression)+3) + "<fg=gray>⇁ " + *r.Description + "</>"
		}
		io.Writeln(line)
	}
	io.NewLine()
}

// --- schedule:test ---

type scheduleTestCommand struct{ app *App }

func (*scheduleTestCommand) Signature() string {
	return `schedule:test
		{--name= : The name of the scheduled command to run}`
}

func (*scheduleTestCommand) Description() string { return "Run a scheduled command" }

func (c *scheduleTestCommand) Handle(ctx context.Context, io *console.IO) error {
	events := c.app.Schedule().Events()
	if len(events) == 0 {
		io.Components().Info("No scheduled commands have been defined.")
		return nil
	}
	names := make([]string, len(events))
	for i, e := range events {
		names[i] = e.Summary()
		if cmd := e.Command(); cmd != "" {
			names[i] = cmd
		}
	}
	index := -1
	if name := io.Option("name"); name != "" {
		for i, n := range names {
			if strings.TrimSpace(n) == name {
				if index >= 0 {
					index = -2
					break
				}
				index = i
			}
		}
		if index < 0 {
			io.Components().Info("No matching scheduled command found.")
			return nil
		}
	} else {
		var err error
		if index, err = selectScheduled(io, names); err != nil {
			return err
		}
	}
	e := events[index]
	bg := ""
	if e.IsRunInBackground() {
		bg = " normally in background"
	}
	_ = io.Components().Task(fmt.Sprintf("Running [%s]%s", names[index], bg), func() error {
		x, err := e.RunNow(ctx)
		if err == nil && x.ExitCode != 0 {
			err = fmt.Errorf("exit code %d", x.ExitCode)
		}
		return err
	})
	if e.Kind() == schedule.KindCommand || e.Kind() == schedule.KindExec {
		io.Components().BulletList(e.Summary())
	}
	io.NewLine()
	return nil
}

// selectScheduled asks which event to run; duplicate names are numbered
// as the source framework does.
func selectScheduled(io *console.IO, names []string) (int, error) {
	counts := map[string]int{}
	for _, n := range names {
		counts[n]++
	}
	options := make([]string, len(names))
	for i, n := range names {
		options[i] = n
		if counts[n] > 1 {
			options[i] = fmt.Sprintf("%s [%d]", n, i)
		}
	}
	choice, err := io.Choice("Which command would you like to run?", options, options[0])
	if err != nil {
		return 0, err
	}
	return max(slices.Index(options, choice), 0), nil
}

// --- schedule:interrupt ---

type scheduleInterruptCommand struct{ app *App }

func (*scheduleInterruptCommand) Signature() string { return "schedule:interrupt" }

func (*scheduleInterruptCommand) Description() string {
	return "Interrupt the current schedule run"
}

func (c *scheduleInterruptCommand) Handle(ctx context.Context, io *console.IO) error {
	s := c.app.Schedule()
	if !s.Interruptible() {
		io.Components().Error("Schedule interrupting is currently disabled.")
		return console.Exit(1)
	}
	if err := s.Interrupt(ctx); err != nil {
		return err
	}
	io.Components().Info("Broadcasting schedule interrupt signal.")
	return nil
}

// --- schedule:clear-cache ---

type scheduleClearCacheCommand struct{ app *App }

func (*scheduleClearCacheCommand) Signature() string { return "schedule:clear-cache" }

func (*scheduleClearCacheCommand) Description() string {
	return "Delete the cached mutex files created by scheduler"
}

func (c *scheduleClearCacheCommand) Handle(ctx context.Context, io *console.IO) error {
	s := c.app.Schedule()
	m := s.EventMutex()
	cleared := false
	for _, e := range s.Events() {
		ok, err := m.Exists(ctx, e)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		io.Components().Info(fmt.Sprintf("Deleting mutex for [%s]", e.Summary()))
		if err := m.Forget(ctx, e); err != nil {
			return err
		}
		cleared = true
	}
	if !cleared {
		io.Components().Info("No mutex files were found.")
	}
	return nil
}

// --- schedule:pause and schedule:resume ---

type schedulePauseCommand struct{ app *App }

func (*schedulePauseCommand) Signature() string { return "schedule:pause" }

func (*schedulePauseCommand) Description() string { return "Pause the scheduler" }

func (c *schedulePauseCommand) Handle(ctx context.Context, io *console.IO) error {
	s := c.app.Schedule()
	if !s.Pausable() {
		io.Components().Error("Schedule pausing is currently disabled.")
		return console.Exit(1)
	}
	if err := s.Pause(ctx); err != nil {
		return err
	}
	io.Components().Info("Scheduled task processing has been paused.")
	return nil
}

type scheduleResumeCommand struct{ app *App }

func (*scheduleResumeCommand) Signature() string { return "schedule:resume" }

func (*scheduleResumeCommand) Aliases() []string { return []string{"schedule:continue"} }

func (*scheduleResumeCommand) Description() string { return "Resume the paused scheduler" }

func (c *scheduleResumeCommand) Handle(ctx context.Context, io *console.IO) error {
	s := c.app.Schedule()
	if !s.Pausable() {
		io.Components().Error("Schedule pausing is currently disabled.")
		return console.Exit(1)
	}
	if err := s.Resume(ctx); err != nil {
		return err
	}
	io.Components().Info("Scheduled task processing has resumed.")
	return nil
}

// --- schedule:finish ---

type scheduleFinishCommand struct{ app *App }

func (*scheduleFinishCommand) Signature() string {
	return `schedule:finish
		{id : The ID of the scheduled event}
		{code=0 : The exit code of the scheduled event}`
}

func (*scheduleFinishCommand) Description() string {
	return "Handle the completion of a scheduled command"
}

func (*scheduleFinishCommand) Hidden() bool { return true }

func (c *scheduleFinishCommand) Handle(ctx context.Context, io *console.IO) error {
	code, err := strconv.Atoi(io.Argument("code"))
	if err != nil {
		return fmt.Errorf("schedule:finish: invalid code %q", io.Argument("code"))
	}
	s := c.app.Schedule()
	for _, e := range s.Events() {
		if e.MutexName() != io.Argument("id") {
			continue
		}
		if err := e.Finish(ctx, code); err != nil {
			c.app.Report(ctx, err)
		}
		if err := events.DispatchTo(ctx, c.app.events, schedule.BackgroundTaskFinished{Task: e}); err != nil {
			c.app.Report(ctx, err)
		}
	}
	return nil
}
