package mischief

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type endpoint struct {
	calls atomic.Int64
	plan  scenario
}

type routeKey struct {
	method string
	path   string
}

// Server owns a loopback HTTP server and its per-route counters. Create it with
// NewServer. Its zero value is invalid. Do not copy a Server.
type Server struct {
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

func (srv *Server) register(key routeKey, plan scenario) error {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.routes[key] != nil {
		return errors.New("route already registered")
	}

	srv.routes[key] = &endpoint{
		plan: plan,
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
	if result.json != nil {
		w.Header().Set("Content-Type", "application/json")
	}

	w.WriteHeader(result.status)
	if result.json != nil {
		// A client may disconnect after the attempt has been counted.
		_, err := w.Write(result.json)
		if err != nil {
			return
		}
	}
}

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

func (srv *Server) Client() *http.Client {
	srv.mustBeValid()
	srv.t.Helper()
	return &http.Client{
		Transport: srv.upstream.Client().Transport,
	}
}

func (srv *Server) Delete(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodDelete, path)
}

func (srv *Server) Get(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodGet, path)
}

func (srv *Server) Handle(method, path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.handle(method, path)
}

func (srv *Server) Post(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPost, path)
}

func (srv *Server) Put(path string) *Route {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.Handle(http.MethodPut, path)
}

func (srv *Server) URL() string {
	srv.mustBeValid()
	srv.t.Helper()
	return srv.upstream.URL
}

// NewServer starts a server and registers its cleanup with t. Configure routes
// before sending requests. Subtests sharing a server also share its counters
// and failure budgets.
func NewServer(t testing.TB) *Server {
	if t == nil {
		panic("mischief: NewServer requires a non-nil testing.TB")
	}

	t.Helper()

	srv := &Server{
		routes: make(map[routeKey]*endpoint),
		t:      t,
	}

	srv.upstream = httptest.NewServer(http.HandlerFunc(srv.serveHTTP))
	t.Cleanup(srv.upstream.Close)
	return srv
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
