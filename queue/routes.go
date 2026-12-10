package queue

import "sync"

// Routes send jobs to a queue and connection by type, the source
// framework's Queue::route, and forward queue names to a connection.
type Routes struct {
	mu       sync.RWMutex
	routes   []route
	forwards map[string]forward
}

type route struct {
	match      func(Handler) bool
	queue      string
	connection string
}

type forward struct{ connection, queue string }

// Route sends jobs of type J (a job type or an interface jobs implement)
// to queue, and to connection when given.
func Route[J any](r *Routes, queue string, connection ...string) {
	rt := route{match: func(h Handler) bool { _, ok := any(h).(J); return ok }, queue: queue}
	if len(connection) > 0 {
		rt.connection = connection[0]
	}
	r.mu.Lock()
	r.routes = append(r.routes, rt)
	r.mu.Unlock()
}

// Forward sends jobs on queue to connection (and toQueue, when not "").
func (r *Routes) Forward(queue, toQueue, connection string) {
	r.mu.Lock()
	if r.forwards == nil {
		r.forwards = map[string]forward{}
	}
	r.forwards[queue] = forward{connection, toQueue}
	r.mu.Unlock()
}

func (r *Routes) find(job Handler) (route, bool) {
	for i := len(r.routes) - 1; i >= 0; i-- {
		if r.routes[i].match(job) {
			return r.routes[i], true
		}
	}
	return route{}, false
}

// Connection returns the connection routed for job: its route's, else
// the connection its queue (from its options) is forwarded to.
func (r *Routes) Connection(job Handler, queue string) string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if rt, ok := r.find(job); ok {
		return rt.connection
	}
	if queue == "" {
		queue = optionsOf(job).Queue
	}
	return r.forwards[queue].connection
}

// Queue returns the queue routed for job.
func (r *Routes) Queue(job Handler) string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	rt, _ := r.find(job)
	return rt.queue
}

// ForwardedQueue returns the queue that queue is forwarded to on
// connection, or queue.
func (r *Routes) ForwardedQueue(queue, connection string) string {
	if r == nil {
		return queue
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.forwards[queue]
	if !ok || (f.connection != "" && f.connection != connection) || f.queue == "" {
		return queue
	}
	return f.queue
}
