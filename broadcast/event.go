package broadcast

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
)

// ShouldBroadcast is an event that is broadcast when it is dispatched:
// the source framework's ShouldBroadcast contract. The events package
// hands it to the broadcast manager (see Install), which queues the
// broadcast as a job.
//
//	type OrderShipped struct{ Order *models.Order }
//
//	func (e OrderShipped) BroadcastOn() []broadcast.Channel {
//		return []broadcast.Channel{broadcast.Private("orders." + e.Order.Key())}
//	}
//
// Optional methods, with their source framework names:
//
//   - BroadcastAs() string: the event name (broadcastAs); the Go type
//     name by default.
//   - BroadcastWith() map[string]any: the payload (broadcastWith); by
//     default the event's JSON encoding.
//   - BroadcastWhen() bool: whether to broadcast at all (broadcastWhen).
//   - BroadcastQueue() string: the queue (broadcastQueue).
//   - BroadcastConnections() []string: the connections, "" being the
//     default (broadcastConnections, InteractsWithBroadcasting).
//   - ShouldBroadcastNow() bool: broadcast at once instead of queueing
//     (the ShouldBroadcastNow contract and shouldBroadcastNow).
//   - ShouldRescue(): report broadcasting errors instead of returning them
//     (ShouldRescue).
//   - Options() queue.Options: the job's connection, queue, tries,
//     timeout, backoff, max exceptions and after-commit setting (the
//     queue attributes and properties).
//   - queue.ShouldBeUnique, with queue.UniqueIDer and queue.UniqueForer:
//     only one such broadcast is queued at a time (ShouldBeUnique).
//   - BroadcastOnConnection(connection string) []Channel and
//     BroadcastWithConnection(connection string) map[string]any: other
//     channels or payload for one connection (the source's arrays keyed
//     by connection); nil keeps the default.
type ShouldBroadcast interface {
	BroadcastOn() []Channel
}

// The optional methods of a ShouldBroadcast event.
type (
	// Namer names the broadcast event.
	Namer interface{ BroadcastAs() string }
	// Payloader gives the payload.
	Payloader interface{ BroadcastWith() map[string]any }
	// Conditional decides whether the event is broadcast.
	Conditional interface{ BroadcastWhen() bool }
	// Queuer chooses the queue.
	Queuer interface{ BroadcastQueue() string }
	// Connector chooses the connections.
	Connector interface{ BroadcastConnections() []string }
	// NowBroadcaster broadcasts at once when ShouldBroadcastNow is true.
	NowBroadcaster interface{ ShouldBroadcastNow() bool }
	// Rescuer reports broadcasting errors instead of returning them.
	Rescuer interface{ ShouldRescue() }
	// ConnectionChanneler gives a connection its own channels.
	ConnectionChanneler interface {
		BroadcastOnConnection(connection string) []Channel
	}
	// MissingModelsDeleter decides whether the broadcast job is deleted
	// when a model it refers to is gone (true by default).
	MissingModelsDeleter interface{ DeleteWhenMissingModels() bool }
	// ConnectionPayloader gives a connection its own payload.
	ConnectionPayloader interface {
		BroadcastWithConnection(connection string) map[string]any
	}
)

// IsBroadcast reports whether an event is broadcast: it implements
// ShouldBroadcast. It is the match function Install gives the events
// package.
func IsBroadcast(event any) bool {
	_, ok := event.(ShouldBroadcast)
	return ok
}

// eventName returns the name an event is broadcast as: BroadcastAs, else
// its Go type name ("orders.OrderShipped").
func eventName(ev ShouldBroadcast) string {
	if n, ok := ev.(Namer); ok {
		return n.BroadcastAs()
	}
	return typeName(ev)
}

func typeName(v any) string { return strings.TrimPrefix(fmt.Sprintf("%T", v), "*") }

// payloadOf returns the payload of an event: BroadcastWith (plus the
// "socket" key), else the event's JSON object (plus "socket"). socket is
// the socket ID to exclude, "" for none.
func payloadOf(ev ShouldBroadcast, socket string) (map[string]any, error) {
	var payload map[string]any
	if p, ok := ev.(Payloader); ok {
		if with := p.BroadcastWith(); with != nil {
			payload = maps.Clone(with)
		}
	}
	if payload == nil {
		data, err := json.Marshal(ev)
		if err != nil {
			return nil, fmt.Errorf("broadcast: encoding %T: %w", ev, err)
		}
		payload = map[string]any{}
		if len(data) > 0 && data[0] == '{' {
			if err := decodeJSON(data, &payload); err != nil {
				return nil, err
			}
		}
	}
	payload["socket"] = socketValue(socket)
	return payload, nil
}

func socketValue(socket string) any {
	if socket == "" {
		return nil
	}
	return socket
}

// decodeJSON decodes keeping numbers exact.
func decodeJSON(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return d.Decode(v)
}

// Delivery is the broadcast of an event on one connection.
type Delivery struct {
	// Connection is the connection name, "" for the default.
	Connection string         `json:"connection"`
	Channels   []string       `json:"channels"`
	Payload    map[string]any `json:"payload"`
}

// render computes what an event broadcasts: its name and one delivery per
// connection (BroadcastEvent::handle). connections overrides the event's
// (nil keeps them). An event without channels renders no deliveries.
func render(ev ShouldBroadcast, socket string, connections []string) (name string, deliveries []Delivery, err error) {
	name = eventName(ev)
	channels := ev.BroadcastOn()
	if len(channels) == 0 {
		return name, nil, nil
	}
	if connections == nil {
		if c, ok := ev.(Connector); ok {
			connections = c.BroadcastConnections()
		}
	}
	if len(connections) == 0 {
		connections = []string{""}
	}
	payload, err := payloadOf(ev, socket)
	if err != nil {
		return name, nil, err
	}
	for _, conn := range connections {
		d := Delivery{Connection: conn, Channels: channelNames(channels), Payload: payload}
		if cc, ok := ev.(ConnectionChanneler); ok {
			if chs := cc.BroadcastOnConnection(conn); chs != nil {
				d.Channels = channelNames(chs)
			}
		}
		if cp, ok := ev.(ConnectionPayloader); ok {
			if p := cp.BroadcastWithConnection(conn); p != nil {
				d.Payload = maps.Clone(p)
				if s, ok := payload["socket"]; ok && s != nil {
					d.Payload["socket"] = s
				}
			}
		}
		deliveries = append(deliveries, d)
	}
	return name, deliveries, nil
}

// JobName is the registered name of the broadcast job, the source
// framework's class.
const JobName = `Illuminate\Broadcasting\BroadcastEvent`

// UniqueJobName is the registered name of the unique broadcast job.
const UniqueJobName = `Illuminate\Broadcasting\UniqueBroadcastEvent`

// JobSettings are the queue settings a job takes from its event.
type JobSettings struct {
	Tries                 int             `json:"tries,omitempty"`
	Timeout               time.Duration   `json:"timeout,omitempty"`
	Backoff               []time.Duration `json:"backoff,omitempty"`
	MaxExceptions         int             `json:"maxExceptions,omitempty"`
	RetryUntil            time.Time       `json:"retryUntil,omitzero"`
	KeepWhenMissingModels bool            `json:"keepWhenMissingModels,omitempty"`
	AfterCommit           *bool           `json:"afterCommit,omitempty"`
}

// Job broadcasts an event from the queue: the source framework's
// BroadcastEvent job. The broadcast is rendered when the event is
// dispatched (Go events are values, not serialized objects); an event
// type registered with RegisterEvent is carried too, and rendered again
// by the worker, with its Failed and Middleware methods.
type Job struct {
	Event      string      `json:"event"`
	Display    string      `json:"displayName"`
	Deliveries []Delivery  `json:"deliveries"`
	Settings   JobSettings `json:"settings"`
	// Type and Data carry a registered event (RegisterEvent).
	Type   string          `json:"type,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Socket string          `json:"socket,omitempty"`

	decoded ShouldBroadcast
}

// UnmarshalJSON decodes the job keeping payload numbers exact.
func (j *Job) UnmarshalJSON(data []byte) error {
	type plain Job
	var p plain
	if err := decodeJSON(data, &p); err != nil {
		return err
	}
	*j = Job(p)
	return nil
}

// Handle broadcasts on every connection with the manager in ctx (From).
func (j *Job) Handle(ctx context.Context) error {
	m := From(ctx)
	if m == nil {
		return fmt.Errorf("broadcast: no manager for %s", j.Display)
	}
	deliveries := j.Deliveries
	if ev, err := j.event(); err != nil {
		return err
	} else if ev != nil {
		var conns []string
		for _, d := range j.Deliveries {
			conns = append(conns, d.Connection)
		}
		if _, deliveries, err = render(ev, j.Socket, conns); err != nil {
			return err
		}
	}
	for _, d := range deliveries {
		b, err := m.Connection(d.Connection)
		if err != nil {
			return err
		}
		if err := b.Broadcast(ctx, d.Channels, j.Event, d.Payload); err != nil {
			return err
		}
	}
	return nil
}

// event decodes the registered event, once.
func (j *Job) event() (ShouldBroadcast, error) {
	if j.Type == "" || j.decoded != nil {
		return j.decoded, nil
	}
	t, ok := eventByName(j.Type)
	if !ok {
		return nil, fmt.Errorf("broadcast: event type %q is not registered", j.Type)
	}
	ev, err := t.decode(j.Data)
	if err != nil {
		return nil, err
	}
	j.decoded = ev
	return ev, nil
}

// DisplayName is the event's type, as the source's displayName.
func (j *Job) DisplayName() string { return j.Display }

// Options are the settings taken from the event.
func (j *Job) Options() queue.Options {
	s := j.Settings
	o := queue.Options{
		Tries: s.Tries, Timeout: s.Timeout, Backoff: s.Backoff,
		MaxExceptions: s.MaxExceptions, RetryUntil: s.RetryUntil,
		DeleteWhenMissingModels: !s.KeepWhenMissingModels, AfterCommit: s.AfterCommit,
	}
	return o
}

// Failed calls the registered event's Failed method, if any.
func (j *Job) Failed(ctx context.Context, err error) {
	ev, _ := j.event()
	if f, ok := ev.(queue.FailedHandler); ok {
		f.Failed(ctx, err)
	}
}

// Middleware returns the registered event's job middleware, if any.
func (j *Job) Middleware() []queue.Middleware {
	ev, _ := j.event()
	if m, ok := ev.(queue.HasMiddleware); ok {
		return m.Middleware()
	}
	return nil
}

// UniqueJob is the broadcast job of a ShouldBeUnique event, the source
// framework's UniqueBroadcastEvent.
type UniqueJob struct {
	Job
	ID  string        `json:"uniqueId"`
	For time.Duration `json:"uniqueFor,omitempty"`
}

// ShouldBeUnique marks the job unique.
func (*UniqueJob) ShouldBeUnique() {}

// UniqueID is the event's unique ID.
func (j *UniqueJob) UniqueID() string { return j.ID }

// UniqueFor is how long the event's lock is held.
func (j *UniqueJob) UniqueFor() time.Duration { return j.For }

// UnmarshalJSON decodes the job keeping payload numbers exact.
func (j *UniqueJob) UnmarshalJSON(data []byte) error {
	if err := j.Job.UnmarshalJSON(data); err != nil {
		return err
	}
	var u struct {
		ID  string        `json:"uniqueId"`
		For time.Duration `json:"uniqueFor"`
	}
	if err := json.Unmarshal(data, &u); err != nil {
		return err
	}
	j.ID, j.For = u.ID, u.For
	return nil
}

func init() {
	queue.Register[*Job](JobName)
	queue.Register[*UniqueJob](UniqueJobName)
}

// eventType is an event type registered with RegisterEvent.
type eventType struct {
	name   string
	is     func(ev any) bool
	decode func(data json.RawMessage) (ShouldBroadcast, error)
}

var eventRegistry struct {
	sync.RWMutex
	list []*eventType
}

// RegisterEvent registers the broadcast event type E under a stable name
// (the source framework's event class). Its broadcast job then carries
// the event as JSON, and the worker renders the broadcast again when it
// runs, calling the event's Failed and Middleware methods, as the source
// framework does with the serialized event. Unregistered events are
// rendered when dispatched. Registering a name twice panics.
func RegisterEvent[E ShouldBroadcast](name string) {
	t := &eventType{
		name: name,
		is:   func(ev any) bool { _, ok := ev.(E); return ok },
		decode: func(data json.RawMessage) (ShouldBroadcast, error) {
			var e E
			if err := decodeJSON(data, &e); err != nil {
				return nil, fmt.Errorf("broadcast: decoding event %s: %w", name, err)
			}
			return e, nil
		},
	}
	eventRegistry.Lock()
	defer eventRegistry.Unlock()
	for _, x := range eventRegistry.list {
		if x.name == name {
			panic("broadcast: event " + name + " registered twice")
		}
	}
	eventRegistry.list = append(eventRegistry.list, t)
}

// UnregisterEvent removes an event registration, for tests.
func UnregisterEvent(name string) {
	eventRegistry.Lock()
	defer eventRegistry.Unlock()
	for i, x := range eventRegistry.list {
		if x.name == name {
			eventRegistry.list = append(eventRegistry.list[:i:i], eventRegistry.list[i+1:]...)
			return
		}
	}
}

func eventByName(name string) (*eventType, bool) {
	eventRegistry.RLock()
	defer eventRegistry.RUnlock()
	for _, x := range eventRegistry.list {
		if x.name == name {
			return x, true
		}
	}
	return nil, false
}

func eventTypeOf(ev any) (*eventType, bool) {
	eventRegistry.RLock()
	defer eventRegistry.RUnlock()
	for _, x := range eventRegistry.list {
		if x.is(ev) {
			return x, true
		}
	}
	return nil, false
}

// newJob builds the broadcast job of an event: a UniqueJob for a
// queue.ShouldBeUnique event, else a Job. socket is the socket to exclude
// and connections overrides the event's connections (nil keeps them).
func newJob(ev ShouldBroadcast, socket string, connections []string) (queue.Handler, error) {
	name, deliveries, err := render(ev, socket, connections)
	if err != nil {
		return nil, err
	}
	j := Job{Event: name, Display: typeName(ev), Deliveries: deliveries, Socket: socket}
	if c, ok := ev.(queue.Configurable); ok {
		o := c.Options()
		j.Settings = JobSettings{
			Tries: o.Tries, Timeout: o.Timeout, Backoff: o.Backoff,
			MaxExceptions: o.MaxExceptions, RetryUntil: o.RetryUntil, AfterCommit: o.AfterCommit,
		}
	}
	// The source framework deletes a broadcast job whose models are gone,
	// unless the event says otherwise.
	if d, ok := ev.(MissingModelsDeleter); ok && !d.DeleteWhenMissingModels() {
		j.Settings.KeepWhenMissingModels = true
	}
	if j.Settings.AfterCommit == nil {
		if _, ok := ev.(queue.ShouldQueueAfterCommit); ok {
			t := true
			j.Settings.AfterCommit = &t
		}
	}
	if t, ok := eventTypeOf(ev); ok {
		data, err := json.Marshal(ev)
		if err != nil {
			return nil, fmt.Errorf("broadcast: encoding %s: %w", t.name, err)
		}
		j.Type, j.Data, j.decoded = t.name, data, ev
	}
	if _, ok := ev.(queue.ShouldBeUnique); !ok {
		return &j, nil
	}
	u := &UniqueJob{Job: j}
	if id, ok := ev.(queue.UniqueIDer); ok {
		u.ID = id.UniqueID()
	}
	if f, ok := ev.(queue.UniqueForer); ok {
		u.For = f.UniqueFor()
	}
	return u, nil
}
