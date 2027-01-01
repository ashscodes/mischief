// Package mischief provides a local HTTP server for testing how clients handle
// failures, delays and recovery.
//
// This route returns two 503 responses followed by a repeating JSON response.
//
//	srv := mischief.NewServer(t)
//	srv.Get("/users").FailFirst(2, 503).ThenJSON(200, []string{"John"})
//
// Point the client under test at [Server.URL] and use [Server.Calls] to check
// how many requests it made. Enable [Route.Inspect] to compare headers and
// bodies across attempts with [Server.Observation].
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

// Server owns a loopback HTTP server and its per-route counters. Create it with
// [NewServer]. Its zero value is invalid. Do not copy a Server.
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

// Calls returns the number of requests matched by the registered method and
// path, or zero for an unknown route. Use the path without a query string.
// Requests count before inspection and delay, even if the client later cancels
// them. A counted request may still be undergoing inspection. A disconnect or
// truncated response counts once. Each automatic transport retry that reaches
// the route counts as another request.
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

// Client returns a new HTTP client with no timeout. Each client has its own
// timeout, redirect policy and cookie jar settings. Clients share a transport
// and can reuse each other's connections. For tests that require a fresh
// connection per request, use a private transport with DisableKeepAlives set.
func (srv *Server) Client() *http.Client {
	srv.mustBeValid()
	srv.t.Helper()
	return &http.Client{
		Transport: srv.upstream.Client().Transport,
	}
}

// Delete starts a DELETE route for path. See [Server.Handle] for matching
// rules.
func (srv *Server) Delete(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodDelete, path)
}

// Get starts a GET route for path. See [Server.Handle] for matching rules.
func (srv *Server) Get(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodGet, path)
}

// Handle starts a route matching method and the decoded URL path exactly. Query
// parameters are ignored. Case and trailing slashes matter. Unmatched requests
// receive an empty 404 response.
//
// The method must be a valid HTTP token. The path must start with a slash and
// contain neither a query string nor a fragment. Invalid input fails the test.
// Register the route once with [Route.Sequence], [Route.ThenStatus],
// [Route.ThenJSON], [Route.ThenXML] or [Route.ThenResponse].
func (srv *Server) Handle(method, path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.handle(method, path)
}

// Observation looks up a one-based attempt using the same method and decoded
// path as [Server.Calls]. Attempt numbers follow counter order, even when
// concurrent requests finish out of order.
//
// It returns false for unknown routes, disabled inspection, attempts outside
// the configured window and captures that have yet to finish. A true result
// means inspection finished. Check the observation flags for incomplete data.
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

// Post starts a POST route for path. See [Server.Handle] for matching rules.
func (srv *Server) Post(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPost, path)
}

// Put starts a PUT route for path. See [Server.Handle] for matching rules.
func (srv *Server) Put(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPut, path)
}

// URL returns the server's base URL, including the scheme and port, without
// a trailing slash.
func (srv *Server) URL() string {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.upstream.URL
}

// NewServer starts a server and registers its cleanup with t. The server allows
// two seconds to read each request, including headers and body. This also
// bounds reads of uninspected bodies during cleanup.
//
// Configure routes before sending requests. Subtests share the server's
// counters, failure budgets and observations. Cleanup interrupts delays before
// closing the server. NewServer panics if t is nil.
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

	// Keep idle connections independent of the request read timeout.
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
		// Let net/http abort the request without synthesising an empty 200.
		panic(http.ErrAbortHandler)

	case truncate:
		// The client expects one more byte than we will send.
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
		// A client may disconnect after the attempt has been counted.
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
