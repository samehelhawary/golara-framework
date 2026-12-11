package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// DatabasePayload is a notification stored by the database channel (the
// source framework's toDatabase); its data is stored as JSON.
type DatabasePayload interface {
	ToDatabase(ctx context.Context, notifiable any) (map[string]any, error)
}

// ArrayNotification gives the data of the database and broadcast
// channels when the notification has no ToDatabase or ToBroadcast (the
// source framework's toArray).
type ArrayNotification interface {
	ToArray(ctx context.Context, notifiable any) (map[string]any, error)
}

// DatabaseTyper gives the stored type (the source framework's
// databaseType); TypeName by default.
type DatabaseTyper interface{ DatabaseType(notifiable any) string }

// InitialReadAt gives the read_at of a new row (the source framework's
// initialDatabaseReadAtValue); nil (unread) by default.
type InitialReadAt interface {
	InitialDatabaseReadAtValue(notifiable any) *time.Time
}

// DatabaseRoute is a notifiable's database route: the morph type and key
// stored in notifiable_type and notifiable_id (the source framework's
// notifications() morphMany relation).
type DatabaseRoute struct {
	Type string
	ID   any
	// Connection is the database connection ("" is the default).
	Connection string
}

// ModelRoute returns the database route of the model m: its morph alias
// (strata.MorphAlias), else its queue class name, and its key.
//
//	func (u *User) RouteNotificationFor(ctx context.Context, channel string, n notify.Notification) any {
//		switch channel {
//		case notify.Mail:
//			return u.Email
//		case notify.Database:
//			return notify.ModelRoute(u)
//		}
//		return nil
//	}
func ModelRoute[T any](m T) DatabaseRoute {
	typ, err := strata.MorphAliasOf[T]()
	if err != nil {
		typ = strata.QueueableClass[T]()
	}
	return DatabaseRoute{Type: typ, ID: strata.Key(m)}
}

// ErrNoDatabaseRoute is returned when the database channel sends to a
// notifiable without a DatabaseRoute.
var ErrNoDatabaseRoute = errors.New("notify: the notifiable has no database route (RouteNotificationFor(ctx, \"database\", n) returning a notify.DatabaseRoute)")

// DatabaseChannel stores notifications in the notifications table (the
// source framework's DatabaseChannel).
type DatabaseChannel struct{}

// Send inserts the notification; the response is the stored
// *DatabaseNotification.
func (DatabaseChannel) Send(ctx context.Context, d Delivery) (any, error) {
	route, ok := d.Route(ctx).(DatabaseRoute)
	if !ok {
		return nil, ErrNoDatabaseRoute
	}
	data, err := databaseData(ctx, d)
	if err != nil {
		return nil, err
	}
	typ := TypeName(d.Notification)
	if t, ok := d.Notification.(DatabaseTyper); ok {
		typ = t.DatabaseType(d.Notifiable)
	}
	var readAt *time.Time
	if r, ok := d.Notification.(InitialReadAt); ok {
		readAt = r.InitialDatabaseReadAtValue(d.Notifiable)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	now := chrono.Now(ctx)
	row := map[string]any{
		"id":              d.ID,
		"type":            typ,
		"notifiable_type": route.Type,
		"notifiable_id":   route.ID,
		"data":            string(encoded),
		"read_at":         readAt,
		"created_at":      now,
		"updated_at":      now,
	}
	qctx := ctx
	if route.Connection != "" {
		qctx = database.WithConnection(ctx, route.Connection)
	}
	if err := strata.Query[*DatabaseNotification](qctx).Insert(qctx, row); err != nil {
		return nil, err
	}
	n := &DatabaseNotification{
		Type: typ, NotifiableType: route.Type, NotifiableID: fmt.Sprint(route.ID),
		Data: strata.JSON[map[string]any]{V: data}, ReadAt: readAt,
	}
	n.ID, n.CreatedAt, n.UpdatedAt = d.ID, now, now
	return n, nil
}

// databaseData is ToDatabase, else ToArray (getData).
func databaseData(ctx context.Context, d Delivery) (map[string]any, error) {
	if n, ok := d.Notification.(DatabasePayload); ok {
		return n.ToDatabase(ctx, d.Notifiable)
	}
	if n, ok := d.Notification.(ArrayNotification); ok {
		return n.ToArray(ctx, d.Notifiable)
	}
	return nil, fmt.Errorf("%w: %s is missing ToDatabase / ToArray", ErrMissingMethod, TypeName(d.Notification))
}

// DatabaseNotification is a stored notification (the source framework's
// DatabaseNotification model), in the notifications table.
//
//golara:model table=notifications unguarded
type DatabaseNotification struct {
	strata.UUIDModel
	Type           string                      `db:"type"`
	NotifiableType string                      `db:"notifiable_type"`
	NotifiableID   string                      `db:"notifiable_id"`
	Data           strata.JSON[map[string]any] `db:"data"`
	ReadAt         *time.Time                  `db:"read_at"`
}

// MarkAsRead sets read_at, when it is not set (the source framework's
// markAsRead).
func (n *DatabaseNotification) MarkAsRead(ctx context.Context) error {
	if n.ReadAt != nil {
		return nil
	}
	now := chrono.Now(ctx)
	n.ReadAt = &now
	return strata.Save(ctx, n)
}

// MarkAsUnread clears read_at, when it is set (the source framework's
// markAsUnread).
func (n *DatabaseNotification) MarkAsUnread(ctx context.Context) error {
	if n.ReadAt == nil {
		return nil
	}
	n.ReadAt = nil
	return strata.Save(ctx, n)
}

// Read reports whether the notification was read (the source
// framework's read()).
func (n *DatabaseNotification) Read() bool { return n.ReadAt != nil }

// Unread reports whether the notification was not read (unread()).
func (n *DatabaseNotification) Unread() bool { return n.ReadAt == nil }

// NotificationsOf queries the notifications of a database route, newest
// first (the source framework's HasDatabaseNotifications::notifications).
func NotificationsOf(ctx context.Context, route DatabaseRoute) *strata.Q[*DatabaseNotification] {
	if route.Connection != "" {
		ctx = database.WithConnection(ctx, route.Connection)
	}
	return strata.Query[*DatabaseNotification](ctx).
		Where(DatabaseNotificationColNotifiableType, route.Type).
		Where(DatabaseNotificationColNotifiableID, route.ID).
		Latest()
}

// UnreadNotificationsOf queries the unread notifications of route
// (unreadNotifications and the unread scope).
func UnreadNotificationsOf(ctx context.Context, route DatabaseRoute) *strata.Q[*DatabaseNotification] {
	return NotificationsOf(ctx, route).WhereNull(DatabaseNotificationColReadAt)
}

// ReadNotificationsOf queries the read notifications of route
// (readNotifications and the read scope).
func ReadNotificationsOf(ctx context.Context, route DatabaseRoute) *strata.Q[*DatabaseNotification] {
	return NotificationsOf(ctx, route).WhereNotNull(DatabaseNotificationColReadAt)
}

// MarkAllAsRead marks notifications read in one update (the source
// framework's DatabaseNotificationCollection::markAsRead).
func MarkAllAsRead(ctx context.Context, notifications []*DatabaseNotification) error {
	return markAll(ctx, notifications, true)
}

// MarkAllAsUnread marks notifications unread in one update (the
// collection's markAsUnread).
func MarkAllAsUnread(ctx context.Context, notifications []*DatabaseNotification) error {
	return markAll(ctx, notifications, false)
}

func markAll(ctx context.Context, ns []*DatabaseNotification, read bool) error {
	if len(ns) == 0 {
		return nil
	}
	ids := make([]any, len(ns))
	for i := range ns {
		ids[i] = ns[i].ID
	}
	var readAt *time.Time
	if read {
		now := chrono.Now(ctx)
		readAt = &now
	}
	_, err := strata.Query[*DatabaseNotification](ctx).WhereIn(DatabaseNotificationColID, ids).
		Update(ctx, map[string]any{DatabaseNotificationColReadAt: readAt})
	if err != nil {
		return err
	}
	for i := range ns {
		ns[i].ReadAt = readAt
	}
	return nil
}

// Columns builds the notifications table (the source framework's
// notifications table migration): a uuid key, the morph columns, the
// JSON data, read_at and the timestamps.
func Columns(t *schema.Blueprint) {
	t.UUID("id").Primary()
	t.String("type")
	t.Morphs("notifiable")
	t.Text("data")
	t.Timestamp("read_at").Nullable()
	t.Timestamps()
}
