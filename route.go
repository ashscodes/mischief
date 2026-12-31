package mischief

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Route configures one method and path on a [Server]. Obtain a route through
// [Server.Handle] or one of its shortcuts. Configure it on the test goroutine.
// [Route.Delay] and [Route.FailFirst] may appear in either order.
//
// Only [Route.ThenStatus] or [Route.ThenJSON] registers the route. Registering
// the same method and path twice fails the test. Do not copy a Route or reuse
// it after registration.
type Route struct {
	srv *Server

	delaySet     bool
	failFirstSet bool
	finished     bool
	key          routeKey
	plan         scenario
}

func (r *Route) checkDelay(d time.Duration) error {
	switch {
	case r.finished:
		return errors.New("route already finished")

	case r.delaySet:
		return errors.New("delay already set")

	case d < 0:
		return errors.New("negative delay")
	}
	return nil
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

// Delay waits for d before sending response headers for each matching request,
// including initial failures.
//
// A zero duration is valid. A negative duration or a second call to Delay fails
// the test.
func (r *Route) Delay(d time.Duration) *Route {
	r.mustBeValid()
	r.srv.t.Helper()

	err := r.checkDelay(d)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	r.delaySet = true
	r.plan.delay = d
	return r
}

// FailFirst makes the first n matching requests return status with an empty
// body. Later requests receive the response configured by [Route.ThenStatus]
// or [Route.ThenJSON]. Concurrent callers share the same failure count.
//
// A negative count, a status outside 400–599 or a second call to FailFirst
// fails the test. A count of zero skips the initial failures.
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

// ThenJSON registers a repeating response with the given status and an
// application/json content type. It encodes body once with [json.Marshal], so
// later changes to body do not affect the response.
//
// The test fails if encoding fails, the method is HEAD, or the status is
// outside 200–599 or is 204, 205 or 304.
func (r *Route) ThenJSON(status int, body any) {
	r.mustBeValid()
	r.srv.t.Helper()

	r.finish(status, body, true)
}

// ThenStatus registers a repeating response with the given status and an empty
// body. A status outside 200–599 fails the test.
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
