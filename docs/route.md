# Route

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Route` tells the [Server](server.md) how to answer one kind of request. For example, `GET /users` asks for the list of users. You can make the first two requests fail and let the third one succeed.

```go
srv := mischief.NewServer(t)
srv.Get("/users").
	Delay(50*time.Millisecond).
	FailFirst(2, http.StatusServiceUnavailable).
	ThenJSON(http.StatusOK, []string{"John"})
```

Every request waits 50 milliseconds. The first two get `503 Service Unavailable` with an empty body. The third and every later request get `200 OK` with the JSON list `["John"]`.

Set up the route in the test itself, before starting any other work that sends requests.

1. **Choose the request.** Start with `Get`, `Post`, `Put`, `Delete` or `Handle`.
2. **Choose any extra behaviour.** Call `Delay`, `FailFirst` and `Inspect` at most once each, in any order. Each gives you back the same route.
3. **Finish the route.** Call one `Then` method or `Sequence`. Until then the server has no instructions for that route.

Keep the original route and use it only during setup. Do not copy the route or reuse it after setup. Setting up the same method and path twice fails the test.

## Delay

```go
func (r *Route) Delay(d time.Duration) *Route
```

`Delay` makes every reply take longer, even when the server returns an error or drops the connection. The wait starts after the server checks the request and ends before it sends the final response headers or breaks the connection.

Zero skips the wait. A negative delay fails the test. Cancelling during a delay still counts as an attempt. See [timeouts and cancellation](examples.md#test-timeouts-and-cancellation).

## FailFirst

```go
func (r *Route) FailFirst(n, status int) *Route
```

Use `FailFirst` when you want the same error several times. Choose how many requests should fail (`n`) and an error code from 400 to 599. Those requests get that code with an empty body. Finish with a `Then` method to choose what happens next.

All clients share the same count. With `FailFirst(2, 503)`, two different clients could each see one error. Zero skips the errors. A negative count or an invalid status fails the test.

## Inspect

```go
func (r *Route) Inspect(opts InspectOptions) *Route
```

Use `Inspect` to check what the client sent, for example whether it used the same order number twice. Choose what to keep with [InspectOptions](inspect-options.md). Read the result for each attempt with [Server.Observation](server.md#observation). This works with both `FailFirst` and `Sequence`.

## Repeating responses

```go
func (r *Route) ThenJSON(status int, body any)
func (r *Route) ThenResponse(resp Response)
func (r *Route) ThenStatus(status int)
func (r *Route) ThenXML(status int, body any)
```

The server repeats the reply you choose here once any initial failures are over. JSON and XML are two formats for sending structured data such as a user profile.

| Method | What the client receives |
| --- | --- |
| `ThenJSON` | JSON (`application/json`). The server uses `json.Marshal` once during setup. A nil body becomes `null`. |
| `ThenResponse` | The [status, headers and exact body](response.md) you supply. The server copies them during setup. |
| `ThenStatus` | A status code with an empty body. Use `ThenStatus(503)` for a service that stays unavailable. |
| `ThenXML` | XML (`application/xml`). The server uses `xml.Marshal` once during setup and leaves out the XML declaration. |

Choose a status from 200 to 599. A HEAD request asks for just the headers. Statuses 204, 205 and 304 also require an empty body. In those cases use `ThenStatus` or `ThenResponse` with no body. If Go cannot convert a value to JSON or XML, the test fails during setup.

## Sequence

```go
func (r *Route) Sequence(steps ...Step)
```

Use `Sequence` when you want different results on successive attempts. Supply at least one [Step](step.md). The last step repeats for all later requests. The server checks every step before accepting the route. If any step is invalid, the whole setup fails.

Choose either `Sequence` or `FailFirst`. Combining them fails the test even if the failure count is zero.

What if a connection drops? A single `Disconnect` step drops every connection. To simulate a service that recovers, add a successful reply at the end.

```go
srv := mischief.NewServer(t)
srv.Get("/offline").Sequence(mischief.Disconnect())
srv.Get("/feed").Sequence(
	mischief.Disconnect(),
	mischief.Truncate(200, []byte("abc")),
	mischief.Status(204),
)
```

On `/offline`, the server always closes the connection before sending final response headers. On `/feed`, the client gets no final reply on the first attempt, part of the reply on the second and `204 No Content` from the third attempt onwards.

The server counts each attempt, checks any request data you selected and waits for any delay before carrying out the step. See [transport failures](step.md#transport-failures) for the errors the client sees.
