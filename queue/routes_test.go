package queue

import "testing"

type routedJob interface{ Routed() }

type routed struct{ recordJob }

func (routed) Routed() {}

// Source: BusDispatcherTest::testCommandsAreDispatchedWithQueueRoute,
// testCommandsAreForwardedToConnectionByQueueName
func TestRoutes(t *testing.T) {
	var r Routes
	if r.Connection(recordJob{}, "") != "" || r.Queue(recordJob{}) != "" || r.ForwardedQueue("q", "") != "q" {
		t.Error("empty routes")
	}
	Route[recordJob](&r, "records")
	Route[routedJob](&r, "routed", "redis")
	if r.Queue(recordJob{}) != "records" || r.Connection(recordJob{}, "") != "" {
		t.Error("type route")
	}
	if r.Queue(routed{}) != "routed" || r.Connection(routed{}, "") != "redis" {
		t.Error("interface route")
	}
	r.Forward("reports", "processing", "cloud")
	r.Forward("any", "", "")
	if r.Connection(failingJob{}, "reports") != "cloud" || r.Connection(optionsJob{O: jsonOptions{Queue: "reports"}}, "") != "cloud" {
		t.Error("forwarded connection")
	}
	if r.ForwardedQueue("reports", "cloud") != "processing" || r.ForwardedQueue("reports", "other") != "reports" || r.ForwardedQueue("any", "x") != "any" {
		t.Error("forwarded queue")
	}
	var nilRoutes *Routes
	if nilRoutes.Connection(recordJob{}, "") != "" || nilRoutes.Queue(recordJob{}) != "" || nilRoutes.ForwardedQueue("q", "") != "q" {
		t.Error("nil routes")
	}
}
