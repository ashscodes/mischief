package mischief

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Route configures one method and path on a Server. Obtain a route through
// Handle, Get, Post, Put or Delete. Finish setup on the test goroutine with
// ThenStatus or ThenJSON. Do not copy a Route or reuse it after registration.
type Route struct {
	srv *Server

	failFirstSet bool
	finished     bool
	key          routeKey
	plan         scenario
}

func (r *Route) checkFailure(n, status int) error {
	switch {
	case r.finished:
		return errors.New("route already finished")

	case r.failFirstSet:
		return errors.New("FailFirst already set")

	case n < 0:
		return errors.New("negative failure count")

	case status < 400 || status > 599:
		return fmt.Errorf("invalid failure status %d", status)
	}
	return nil
}

func (r *Route) checkFinal(status int, withJSON bool) error {
	if r.finished {
		return errors.New("route already finished")
	}

	if status < 200 || status > 599 {
		return fmt.Errorf("invalid final status %d", status)
	}

	if withJSON && (r.key.method == http.MethodHead ||
		status == 204 ||
		status == 205 ||
		status == 304) {
		return errors.New("JSON response is unavailable")
	}
	return nil
}

func (r *Route) finish(status int, body any, withJSON bool) {
	r.srv.t.Helper()
	err := r.checkFinal(status, withJSON)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	final := reply{status: status}
	if withJSON {
		final, err = jsonReply(status, body)
		if err != nil {
			r.srv.t.Fatalf("%s %s: cannot encode JSON response",
				r.key.method,
				r.key.path)
		}
	}

	r.plan.final = final
	err = r.srv.register(r.key, r.plan)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}
	r.finished = true
}

func (r *Route) mustBeValid() {
	if r == nil || r.srv == nil {
		panic("mischief: route must be created using a Server")
	}
}

func (r *Route) FailFirst(n, status int) *Route {
	r.mustBeValid()
	r.srv.t.Helper()

	err := r.checkFailure(n, status)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	r.failFirstSet = true
	r.plan.failCount, r.plan.failStatus = n, status
	return r
}

func (r *Route) ThenJSON(status int, body any) {
	r.mustBeValid()
	r.srv.t.Helper()

	r.finish(status, body, true)
}

func (r *Route) ThenStatus(status int) {
	r.mustBeValid()
	r.srv.t.Helper()

	r.finish(status, nil, false)
}

func jsonReply(status int, body any) (reply, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return reply{}, fmt.Errorf("failed to marshal JSON: %w", err)
	}

	return reply{
		json:   data,
		status: status,
	}, nil
}
