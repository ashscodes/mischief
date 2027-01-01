# Route

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Route` configures one method and path on a [Server](server.md). Start it with `Handle`, `Get`, `Post`, `Put` or `Delete`. Configure it on the test goroutine. Do not copy it or reuse it after registration.

```go
srv := mischief.NewServer(t)
srv.Get("/users").
	Delay(50*time.Millisecond).
	FailFirst(2, http.StatusServiceUnavailable).
	ThenJSON(http.StatusOK, []string{"John"})
```

Each request waits 50 ms. The first two receive an empty 503. The third and later requests receive a JSON array.

Call `Delay`, `FailFirst` and `Inspect` at most once each, in any order. Each returns the same route. Finish with one `Then` method or `Sequence`. An unfinished route registers nothing. Duplicate registrations and invalid settings fail the test during setup.

## Delay

```go
func (r *Route) Delay(d time.Duration) *Route
```

Wait after inspection and before sending final response headers or triggering a fault on each attempt, including repeated steps. Zero skips the wait. Negative durations fail setup. Cancelling a request during the delay consumes its attempt. See [timeouts and cancellation](examples.md#test-timeouts-and-cancellation).

## FailFirst

```go
func (r *Route) FailFirst(n, status int) *Route
```

Return an empty error response for the first `n` matches. Use a non-negative count and a status from 400 to 599. Zero skips the failures. All callers share the same count. Finish with a `Then` method for every subsequent response.

## Inspect

```go
func (r *Route) Inspect(opts InspectOptions) *Route
```

Record selected request data for the first few attempts. This works with both `FailFirst` and `Sequence`. See [InspectOptions](inspect-options.md) for limits and [Server.Observation](server.md#observation) for lookup.

## Repeating responses

```go
func (r *Route) ThenJSON(status int, body any)
func (r *Route) ThenResponse(resp Response)
func (r *Route) ThenStatus(status int)
func (r *Route) ThenXML(status int, body any)
```

| Method | Response |
| --- | --- |
| `ThenJSON` | `application/json` encoded once with `json.Marshal`. A nil body encodes as `null`. |
| `ThenResponse` | A [Response](response.md) with custom headers and raw bytes copied during setup. |
| `ThenStatus` | Empty body. Use `ThenStatus(503)` for a permanent outage. |
| `ThenXML` | `application/xml` encoded once with `xml.Marshal` without an XML declaration. |

Use statuses from 200 to 599. For HEAD requests and statuses 204, 205 and 304, use `ThenStatus` or `ThenResponse` with an empty body. Encoding errors fail setup.

## Sequence

```go
func (r *Route) Sequence(steps ...Step)
```

Supply at least one [Step](step.md). Each match advances the sequence until the final step, which repeats indefinitely. All steps must pass validation before the route is registered. Combining `Sequence` with `FailFirst` fails setup even when the failure count is zero.

A single fault repeats on every match. To recover, put a successful response after it.

```go
srv := mischief.NewServer(t)
srv.Get("/offline").Sequence(mischief.Disconnect())
srv.Get("/feed").Sequence(
	mischief.Disconnect(),
	mischief.Truncate(200, []byte("abc")),
	mischief.Status(204),
)
```

Every request to `/offline` loses the connection before final response headers. On `/feed`, the first match disconnects, the second sends a short body and all later matches return 204. Each fault consumes one attempt. Inspection and delay still run before delivery. See [transport failures](step.md#transport-failures) for the client-visible errors.
