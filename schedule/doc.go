// Package schedule is the task scheduler, the source framework's
// Console\Scheduling: events defined at boot (console commands, shell
// commands, Go callbacks and queued jobs) with cron frequencies, time
// zones, conditions, hooks, overlap and one-server locks on the cache,
// sub-minute repetition, pausing and interrupting. The foundation
// package wires a Schedule to the application and provides the
// schedule:* commands.
package schedule
