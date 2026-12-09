// Package session provides HTTP sessions: the Store holding a request's
// session data, the storage handlers (file, memory, null, cookie), the
// encrypted store, and a Manager configured from the "session" config
// section. It is the Golara form of the source framework's Session
// component.
//
// A Store implements http.Session. The StartSession middleware (in
// http/middleware) creates one per request with Manager.NewStore, calls
// Start, attaches it to the Ctx, and calls Save at the end of the request.
//
// # Data format
//
// Session data is a map[string]any stored as JSON, with the source
// framework's reserved keys: _token (the CSRF token), _flash.old and
// _flash.new (flash bookkeeping), _old_input (flashed input) and
// _previous.url. Golara always uses JSON serialization; PHP serialize() is
// not supported, so a Golara session cannot be read by a PHP app that uses
// the default "php" serialization, and the other way round.
//
// Numbers decoded from storage are float64, as with encoding/json.
//
// # The cookie driver
//
// The cookie driver keeps the whole session in a browser cookie. Its handler
// must see the request's cookies and queue response cookies, so it is used
// per request:
//
//	h := mgr.Handler()                         // the shared *CookieHandler
//	ch := h.(*session.CookieHandler).ForRequest(c.Cookie)
//	st := mgr.BuildStore(ch, idFromCookie)
//	_ = st.Start(c)
//	... handle the request ...
//	_ = st.Save(c)
//	for _, q := range ch.Queued() { set the cookie q.Name = q.Value }
//
// As in the source framework, the data cookie is named after the session ID
// and holds JSON {"data": <payload>, "expires": <unix seconds>}. A queued
// cookie with Minutes < 0 deletes the cookie; Minutes == 0 is a browser
// session cookie.
package session
