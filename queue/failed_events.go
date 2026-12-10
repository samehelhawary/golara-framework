package queue

// Events of the failed-job and monitoring commands.
type (
	// JobRetryRequested is dispatched by queue:retry before it pushes a
	// failed job back onto its queue.
	JobRetryRequested struct {
		Job FailedJob
	}
	// QueueBusy is dispatched by queue:monitor for a queue holding at
	// least the maximum number of jobs.
	QueueBusy struct { //nolint:revive // the source framework's event name
		Connection, Queue string
		Size              int64
	}
)

// RetryPayload is the failed job's payload, decoded; nil when it is not a
// job envelope.
func (e JobRetryRequested) RetryPayload() *Payload {
	p, err := DecodePayload(e.Job.Payload)
	if err != nil {
		return nil
	}
	return p
}
