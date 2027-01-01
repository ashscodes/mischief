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

// Route configures one method and path on a [Server]. Obtain a route through
// [Server.Handle] or one of its shortcuts. Configure it on the test goroutine.
// Call [Route.Delay], [Route.FailFirst] and [Route.Inspect] at most once
// each, in any order. [Route.Sequence] cannot follow [Route.FailFirst].
//
// Register the route with [Route.Sequence], [Route.ThenStatus], [Route.ThenJSON],
// [Route.ThenXML] or [Route.ThenResponse]. Registering the same method and path
// twice fails the test. Do not copy a Route or reuse it after registration.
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

// Delay waits for d after request inspection and before sending final response
// headers or triggering a fault. It applies to every match, including initial
// failures.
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
// body. Later requests receive the response configured by [Route.ThenStatus],
// [Route.ThenJSON], [Route.ThenXML] or [Route.ThenResponse]. Concurrent callers
// share the same failure count.
//
// A negative count, a status outside 400–599 or a second call to FailFirst
// fails the test. A count of zero skips the initial failures. Calling
// [Route.Sequence] after FailFirst fails the test even when n is zero.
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

// Inspect records selected request data for [Server.Observation]. It copies the
// header names during setup. Routes omit request history by default.
//
// Call Inspect once before [Route.Sequence] or a Then method. Invalid options,
// repeated calls and calls after registration fail the test.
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

// Sequence registers an ordered list of responses and transport failures. Each
// matching request consumes one step, including [Disconnect] and [Truncate].
// The final step repeats indefinitely, even if it is a fault.
//
// Sequence requires at least one step and cannot be combined with
// [Route.FailFirst]. [Route.Delay] applies to every step, including repeats.
// Sequence prepares all steps before registering the route. If any step is
// invalid, setup fails without registering a partial sequence.
//
// Concurrent callers share the same sequence. A request cancelled after its
// attempt has been reserved still consumes that step.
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

// ThenJSON registers a repeating application/json response. It encodes body
// once with [json.Marshal] during setup. HEAD and statuses 204, 205 and 304
// cannot carry an encoded response.
func (r *Route) ThenJSON(status int, body any) {
	r.mustBeValid()
	r.srv.t.Helper()

	r.thenEncoded(status, body, "JSON", "application/json", json.Marshal)
}

// ThenResponse registers a repeating response and copies its headers and body.
// The status must be between 200 and 599. HEAD, 204, 205 and 304 require an
// empty body. Set Content-Type explicitly when the exact value matters. Use one
// spelling per header. Invalid headers and the transport-managed fields
// Content-Length, Transfer-Encoding, Connection, Trailer and Upgrade fail the
// test during setup.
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

// ThenStatus registers a repeating response with the given status and an empty
// body. A status outside 200–599 fails the test.
func (r *Route) ThenStatus(status int) {
	r.mustBeValid()
	r.srv.t.Helper()
	r.ThenResponse(Response{Status: status})
}

// ThenXML registers a repeating application/xml response. It encodes body once
// with [xml.Marshal] without adding an XML declaration. HEAD and statuses 204,
// 205 and 304 cannot carry an encoded response.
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
