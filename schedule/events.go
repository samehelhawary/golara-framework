package schedule

import "time"

// SkipReason is why a due event did not run, the source framework's
// ScheduledTaskSkipReason.
type SkipReason string

// The skip reasons.
const (
	ConditionNotMet    SkipReason = "condition_not_met"
	SkipPaused         SkipReason = "paused"
	RanOnAnotherServer SkipReason = "ran_on_another_server"
)

// TaskStarting is dispatched before a task runs, the source framework's
// ScheduledTaskStarting.
type TaskStarting struct{ Task *Event }

// TaskFinished is dispatched after a task ran, the source framework's
// ScheduledTaskFinished.
type TaskFinished struct {
	Task    *Event
	Runtime time.Duration
}

// TaskFailed is dispatched when a task fails, the source framework's
// ScheduledTaskFailed.
type TaskFailed struct {
	Task    *Event
	Err     error
	Runtime time.Duration
}

// TaskSkipped is dispatched when a due task does not run, the source
// framework's ScheduledTaskSkipped.
type TaskSkipped struct {
	Task   *Event
	Reason SkipReason
}

// BackgroundTaskFinished is dispatched when a task run in the background
// finishes, the source framework's ScheduledBackgroundTaskFinished.
type BackgroundTaskFinished struct{ Task *Event }

// Paused is dispatched by Pause, the source framework's SchedulePaused.
type Paused struct{}

// Resumed is dispatched by Resume, the source framework's
// ScheduleResumed.
type Resumed struct{}
