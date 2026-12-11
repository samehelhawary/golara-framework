package notify

// NotificationSending is dispatched before a notification is sent on a
// channel; a listener registered with events.Respond that returns false
// skips the channel (the source framework's NotificationSending, whose
// listeners return false through Event::until).
type NotificationSending struct {
	Notifiable   any
	Notification Notification
	Channel      string
	ID           string
}

// NotificationSent is dispatched after a channel sent a notification,
// with the channel's response (the source framework's NotificationSent).
type NotificationSent struct {
	Notifiable   any
	Notification Notification
	Channel      string
	ID           string
	Response     any
}

// NotificationFailed is dispatched when a channel fails to send a
// notification; Err is the error the send returns (the source
// framework's NotificationFailed, with ['exception' => $e] as its data).
type NotificationFailed struct {
	Notifiable   any
	Notification Notification
	Channel      string
	ID           string
	Err          error
}

// NotificationSkipped is dispatched when a notification is not sent on a
// channel because Sendable or a NotificationSending listener refused it
// (the source framework's NotificationSkipped).
type NotificationSkipped struct {
	Notifiable   any
	Notification Notification
	Channel      string
	ID           string
}
