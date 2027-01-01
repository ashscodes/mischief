package mischief

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type marshalFunc func(any) ([]byte, error)

// Route tells the server how to handle requests for one method and path, such
// as GET /users. Start with [Server.Handle] or a shortcut such as [Server.Get].
// Set up the route in the test's own goroutine before sending requests.
//
// You can call [Route.Delay], [Route.FailFirst] and [Route.Inspect] once each
// in any order. Finish with [Route.ThenStatus], [Route.ThenJSON],
// [Route.ThenXML], [Route.ThenResponse] or [Route.Sequence]. Choose either
// FailFirst or Sequence.
//
// The server only starts matching the route once you finish setup. Setting up
// the same method and path twice fails the test. Do not copy a Route or reuse
// it after setup.
type Route struct {
	srv *Server

	delaySet     bool
	failFirstSet bool
	finished     bool
	inspection   *inspector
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

func (r *Route) checkFinal(status int, withBody bool) error {
	if r.finished {
		return errors.New("route already finished")
	}
	return validateResponse(r.key.method, status, withBody)
}

func (r *Route) finish(final reply) {
	r.srv.t.Helper()
	plan := r.plan
	plan.final = final
	r.publish(plan)
}

func (r *Route) mustBeValid() {
	if r == nil || r.srv == nil {
		panic("mischief: route must be created using a Server")
	}
}

func (r *Route) publish(plan scenario) {
	r.srv.t.Helper()
	err := r.srv.register(r.key, plan, r.inspection)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}
	r.finished = true
}

func (r *Route) thenEncoded(status int, body any, format, contentType string, marshal marshalFunc) {
	r.srv.t.Helper()
	err := r.checkFinal(status, true)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	final, err := encodedReply(status, contentType, body, marshal)
	if err != nil {
		r.srv.t.Fatalf("%s %s: cannot encode %s response", r.key.method, r.key.path, format)
	}
	r.finish(final)
}

// Delay makes the server wait for d on every matching request, including
// failures. The wait starts after inspection and ends before the server sends
// final response headers or simulates a connection failure.
//
// Zero skips the wait. A negative duration or a second call to Delay fails the
// test.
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

// FailFirst makes the first n requests return the given error status with an
// empty body. A Then method sets the response for all later requests. All
// clients share the same count. For example, FailFirst(2, 503) gives the first
// two requests a 503, even if they come from different clients.
//
// Use a status from 400 to 599. A negative count, an invalid status or a second
// call fails the test. Zero skips the failures. You cannot combine FailFirst
// with [Route.Sequence], even when n is zero.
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

// Inspect tells the server which parts of a request to save so you can check
// them later with [Server.Observation]. By default the server counts requests
// without keeping their contents.
//
// Inspect copies the header names when you call it. Call it once before
// [Route.Sequence] or a Then method. Invalid options, repeated calls and calls
// after setup fail the test.
func (r *Route) Inspect(opts InspectOptions) *Route {
	r.mustBeValid()
	r.srv.t.Helper()

	switch {
	case r.finished:
		r.srv.t.Fatalf("%s %s: route already finished", r.key.method, r.key.path)

	case r.inspection != nil:
		r.srv.t.Fatalf("%s %s: inspection already set", r.key.method, r.key.path)
	}

	in, err := newInspector(opts)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	r.inspection = in
	return r
}

// Sequence tells the server what to do on each successive request. The first
// request gets the first step, the second gets the next, and so on. The last
// step repeats, even when it is [Disconnect] or [Truncate].
//
// All clients share the sequence. Once the server counts a request, it uses
// that step even if the client cancels. [Route.Delay] applies to every step,
// including repeats.
//
// Supply at least one step. Combining Sequence with [Route.FailFirst] fails the
// test. The server checks all steps before adding the route. If any step is
// invalid, it leaves the whole route out and fails the test.
func (r *Route) Sequence(steps ...Step) {
	r.mustBeValid()
	r.srv.t.Helper()
	if r.finished {
		r.srv.t.Fatalf("%s %s: route already finished", r.key.method, r.key.path)
	}

	if r.failFirstSet {
		r.srv.t.Fatalf("%s %s: cannot combine FailFirst and Sequence", r.key.method, r.key.path)
	}

	replies, err := prepareSequence(r.key.method, steps)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}

	plan := r.plan
	plan.steps = replies
	r.publish(plan)
}

// ThenJSON sets the reply to a JSON document with the given status and the
// content type application/json. It converts body once during setup with
// [json.Marshal] and reuses the result.
//
// Use a status from 200 to 599. HEAD requests and statuses 204, 205 and 304
// cannot carry a JSON body. Invalid settings or a conversion error fail the
// test.
func (r *Route) ThenJSON(status int, body any) {
	r.mustBeValid()
	r.srv.t.Helper()

	r.thenEncoded(status, body, "JSON", "application/json", json.Marshal)
}

// ThenResponse sets the reply to a copy of resp, including its headers and
// body. Use a status from 200 to 599. Leave the body empty for HEAD requests
// and statuses 204, 205 and 304.
//
// Set Content-Type if the client expects a particular format. Use one spelling
// for each header name. Go manages Content-Length, Transfer-Encoding,
// Connection, Trailer and Upgrade. Setting these headers or supplying an
// invalid response fails the test.
func (r *Route) ThenResponse(resp Response) {
	r.mustBeValid()
	r.srv.t.Helper()
	if r.finished {
		r.srv.t.Fatalf("%s %s: route already finished", r.key.method, r.key.path)
	}

	final, err := prepareResponse(r.key.method, resp)
	if err != nil {
		r.srv.t.Fatalf("%s %s: %v", r.key.method, r.key.path, err)
	}
	r.finish(final)
}

// ThenStatus sets the reply to the given HTTP status with an empty body. A
// status below 200 or above 599 fails the test.
func (r *Route) ThenStatus(status int) {
	r.mustBeValid()
	r.srv.t.Helper()
	r.ThenResponse(Response{Status: status})
}

// ThenXML sets the reply to an XML document with the given status and the
// content type application/xml. It converts body once with [xml.Marshal] and
// reuses the result without adding an XML declaration.
//
// Use a status from 200 to 599. HEAD requests and statuses 204, 205 and 304
// cannot carry an XML body. Invalid settings or a conversion error fail the
// test.
func (r *Route) ThenXML(status int, body any) {
	r.mustBeValid()
	r.srv.t.Helper()
	r.thenEncoded(status, body, "XML", "application/xml", xml.Marshal)
}

func encodedReply(status int, contentType string, body any, marshal marshalFunc) (reply, error) {
	data, err := marshal(body)
	if err != nil {
		return reply{}, fmt.Errorf("failed to encode response: %w", err)
	}

	return reply{
		body: data,
		headers: http.Header{
			"Content-Type": {contentType},
		},
		status: status,
	}, nil
}
