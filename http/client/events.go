package client

// RequestSending is dispatched before each request is sent (each retry
// attempt included), the source framework's RequestSending event. The
// events go to the factory's dispatcher (WithEvents), else the one in the
// request's ctx, else the default one. A listener error stops the request
// and is returned by the send.
type RequestSending struct {
	Request *Request
}

// ResponseReceived is dispatched for each response, each retry attempt
// included, the source framework's ResponseReceived event. A listener
// error is returned by the send instead of the response.
type ResponseReceived struct {
	Request  *Request
	Response *Response
}

// ConnectionFailed is dispatched when no response was received, the
// source framework's ConnectionFailed event. A listener error is returned
// by the send instead of the connection error, and stops retrying.
type ConnectionFailed struct {
	Request *Request
	Err     *ConnectionError
}

// listenerError carries an event listener's error out of the transport.
type listenerError struct{ err error }

func (e *listenerError) Error() string { return e.err.Error() }
func (e *listenerError) Unwrap() error { return e.err }
