// Package mischief lets you test how your Go program handles a slow or
// unavailable web service. It starts a local HTTP server so you can choose
// what happens on each request.
//
// In this example, the first two requests for /users fail with 503 (Service
// Unavailable). The third and all later requests succeed with 200 (OK) and a
// list containing John.
//
//	srv := mischief.NewServer(t)
//	srv.Get("/users").FailFirst(2, 503).ThenJSON(200, []string{"John"})
//
// Give your client the address from [Server.URL]. The client decides when to
// try again. Use [Server.Calls] to check how many requests reached the server.
// To check what the client sent each time, enable [Route.Inspect] and use
// [Server.Observation].
package mischief

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type endpoint struct {
	calls      atomic.Int64
	inspection *inspector
	plan       scenario
}

type routeKey struct {
	method string
	path   string
}

// Server runs on your computer and counts requests to each route. Create one
// with [NewServer]. An empty Server cannot serve requests. Do not copy a
// Server.
type Server struct {
	done     chan struct{}
	mu       sync.RWMutex
	routes   map[routeKey]*endpoint
	t        testing.TB
	upstream *httptest.Server
}

func (srv *Server) handle(method, path string) *Route {
	srv.t.Helper()
	err := validateKey(method, path)
	if err != nil {
		srv.t.Fatal(err)
	}

	return &Route{
		key: routeKey{
			method: method,
			path:   path,
		},
		srv: srv,
	}
}

func (srv *Server) lookup(key routeKey) *endpoint {
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	return srv.routes[key]
}

func (srv *Server) mustBeValid() {
	if srv == nil || srv.t == nil {
		panic("mischief: server must be created using NewServer")
	}
}

func (srv *Server) register(key routeKey, plan scenario, inspection *inspector) error {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.routes[key] != nil {
		return errors.New("route already registered")
	}

	srv.routes[key] = &endpoint{
		inspection: inspection,
		plan:       plan,
	}
	return nil
}

func (srv *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	ep := srv.lookup(routeKey{
		method: r.Method,
		path:   r.URL.Path,
	})

	if ep == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	// Give each request one number for both the reply and the saved data.
	attempt := ep.calls.Add(1)
	result := ep.plan.response(attempt)
	if ep.inspection != nil {
		ep.inspection.capture(w, r, attempt)
	}

	if !waitForDelay(r.Context(), srv.done, ep.plan.delay) {
		return
	}
	deliver(w, result)
}

// Calls reports how many requests reached a route. Use the same method and
// path you used to set it up, without a query string. An unknown route returns
// zero.
//
// The server counts each request before it reads the data you asked it to save
// or starts a delay. The request still counts if the client cancels it, the
// connection drops or the reply ends early. If the HTTP client automatically
// tries again, each retry that reaches the route counts separately.
func (srv *Server) Calls(method, path string) int {
	srv.mustBeValid()
	srv.t.Helper()
	ep := srv.lookup(routeKey{
		method: method,
		path:   path,
	})

	if ep == nil {
		return 0
	}
	return int(ep.calls.Load())
}

// Client returns a new HTTP client with no time limit. Set its Timeout to
// limit how long your test will wait.
//
// Each client has its own settings for timeouts, redirects and cookies.
// Clients share a transport, so they can reuse each other's connections. To
// open a new connection for every request, give your client its own
// [http.Transport] with DisableKeepAlives set to true.
func (srv *Server) Client() *http.Client {
	srv.mustBeValid()
	srv.t.Helper()
	return &http.Client{
		Transport: srv.upstream.Client().Transport,
	}
}

// Delete starts setting up a route for DELETE requests to path. See
// [Server.Handle] for how the server matches requests.
func (srv *Server) Delete(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodDelete, path)
}

// Get starts setting up a route for GET requests to path. See
// [Server.Handle] for how the server matches requests.
func (srv *Server) Get(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodGet, path)
}

// Handle starts setting up a route for one HTTP method and path. For example,
// GET /users?limit=2 matches GET /users. The server ignores the query string
// but checks the exact method, spelling and trailing slash. A request with no
// matching route gets 404 (Not Found) and an empty body.
//
// Use a valid HTTP method and a decoded path that starts with a slash. Leave
// out the query string and fragment. Invalid input fails the test. Finish setup
// with [Route.Sequence], [Route.ThenStatus], [Route.ThenJSON], [Route.ThenXML]
// or [Route.ThenResponse].
func (srv *Server) Handle(method, path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.handle(method, path)
}

// Observation returns the data saved for one request. Use the same method and
// path as [Server.Calls]. Attempts start at 1. The server numbers requests in
// the order it counts them, even if they finish in a different order.
//
// The second result is false if the route is unknown, inspection is off, the
// attempt is outside the chosen range or the data is not ready yet. A true
// result means inspection finished. Check [Observation] for missing or
// incomplete data.
func (srv *Server) Observation(method, path string, attempt int) (Observation, bool) {
	srv.mustBeValid()
	ep := srv.lookup(routeKey{
		method: method,
		path:   path,
	})

	if ep == nil || ep.inspection == nil {
		return Observation{}, false
	}
	return ep.inspection.get(int64(attempt))
}

// Post starts setting up a route for POST requests to path. See [Server.Handle]
// for how the server matches requests.
func (srv *Server) Post(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPost, path)
}

// Put starts setting up a route for PUT requests to path. See [Server.Handle]
// for how the server matches requests.
func (srv *Server) Put(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPut, path)
}

// URL returns the server's address, including the scheme and port. It ends
// without a slash, so you can add a path such as "/users" directly.
func (srv *Server) URL() string {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.upstream.URL
}

// NewServer starts a local HTTP server and closes it when the test finishes.
// Pass the current test as t. NewServer panics if t is nil.
//
// Set up routes before sending requests. Subtests that use the same server
// share request counts, initial failures, sequence steps and saved request
// data.
//
// The server allows two seconds to read each request, including headers and
// body. This limits how long it waits for missing data during cleanup, even
// when inspection is off. Cleanup interrupts any delays before closing the
// server.
func NewServer(t testing.TB) *Server {
	if t == nil {
		panic("mischief: NewServer requires a non-nil testing.TB")
	}

	t.Helper()

	srv := &Server{
		done:   make(chan struct{}),
		routes: make(map[routeKey]*endpoint),
		t:      t,
	}

	srv.upstream = httptest.NewUnstartedServer(http.HandlerFunc(srv.serveHTTP))
	srv.upstream.Config.ReadTimeout = 2 * time.Second

	// Let clients reuse an idle connection even after two seconds.
	srv.upstream.Config.IdleTimeout = -1
	srv.upstream.Start()
	t.Cleanup(func() {
		close(srv.done)
		srv.upstream.Close()
	})
	return srv
}

func deliver(w http.ResponseWriter, result reply) {
	switch result.fault {
	case disconnect:
		// Returning here would let Go send an empty 200 OK. Abort instead.
		panic(http.ErrAbortHandler)

	case truncate:
		// Promise one extra byte so the client can tell the reply ended early.
		w.Header().Set("Content-Length", strconv.FormatInt(int64(len(result.body))+1, 10))
		w.Header().Set("Connection", "close")
	}

	for name, values := range result.headers {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}

	w.WriteHeader(result.status)

	if len(result.body) > 0 {
		// The client may already have left. The request still counts.
		_, err := w.Write(result.body)
		if err != nil {
			return
		}
	}
}

func validateKey(method, path string) error {
	if method == "" {
		return errors.New("method cannot be empty")
	}

	_, err := http.NewRequest(method, "/", nil)
	if err != nil {
		return err
	}

	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return errors.New("use an absolute path without query or fragment")
	}
	return nil
}
