# Server

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Server` owns a loopback HTTP server, its routes and their counters. Create it with `NewServer`. The zero value is invalid. Do not copy a server.

## NewServer, Client and URL

```go
func NewServer(t testing.TB) *Server
func (srv *Server) Client() *http.Client
func (srv *Server) URL() string
```

Pass the current test to `NewServer`. A nil `testing.TB` causes a panic. Configure all routes before sending requests. `URL` includes the scheme and port with no trailing slash. `Client` starts with no timeout.

```go
srv := mischief.NewServer(t)
srv.Get("/health").ThenStatus(http.StatusNoContent)

client := srv.Client()
client.Timeout = 2 * time.Second
resp, err := client.Get(srv.URL() + "/health")
if err != nil {
	t.Fatal(err)
}

defer resp.Body.Close()
```

## Handle and method shortcuts

```go
func (srv *Server) Delete(path string) *Route
func (srv *Server) Get(path string) *Route
func (srv *Server) Handle(method, path string) *Route
func (srv *Server) Post(path string) *Route
func (srv *Server) Put(path string) *Route
```

Each shortcut calls `Handle` with the corresponding uppercase method. Use `Handle` for any valid HTTP method token, including PATCH and HEAD. Invalid methods and paths fail the test during setup. Finish the returned [Route](route.md) to register it.

```go
srv := mischief.NewServer(t)
srv.Get("/health").ThenStatus(http.StatusNoContent)
srv.Post("/users").ThenJSON(http.StatusCreated, map[string]int{"id": 42})
srv.Put("/users/42").FailFirst(1, 503).ThenStatus(http.StatusNoContent)
srv.Delete("/users/42").ThenStatus(http.StatusNoContent)
srv.Handle(http.MethodPatch, "/users/42").ThenStatus(http.StatusForbidden)
```

## Matching and counting requests

Mischief matches the HTTP method and decoded URL path exactly. Register paths beginning with `/` and leave out the query string and fragment.

With only `srv.Get("/users").ThenStatus(200)` registered, requests behave as follows.

| Request | Result |
| --- | --- |
| `GET /users?limit=2` | Shares the response sequence and counter for `GET /users`. |
| `GET /users/` or `GET /Users` | Empty 404. Trailing slashes and case matter. |
| `POST /users` or `HEAD /users` | Empty 404. Each method needs its own route. |

## Calls

```go
func (srv *Server) Calls(method, path string) int
```

Read the count with `srv.Calls(http.MethodGet, "/users")`. Use the registered path without query parameters. Unknown keys return zero.

Each match increments the counter **before inspection and delay**. Cancelling a request during the wait still uses its attempt. For example, with `FailFirst(1, 503)`, cancelling the first matched request leaves the next request eligible for the final response. A request cancelled before it reaches the handler consumes nothing.

A [disconnect or truncated response](step.md#transport-failures) counts once even if the client receives no usable response. On a reused connection, Go's transport may automatically retry a replayable request. If that retry reaches the route, it consumes another step. A single `client.Do` can therefore account for two matches and return the recovery response.

Concurrent requests share the same failure count. The order in which the server assigns attempt numbers determines which requests fail, even if the responses arrive in a different order.

## Observation

```go
func (srv *Server) Observation(method, path string, attempt int) (Observation, bool)
```

Enable [Route.Inspect](route.md#inspect) before registration. Use the same method and decoded path for `srv.Observation(method, path, attempt)`. Attempts start at one. Lookup returns false for unknown routes, disabled inspection, attempts outside the configured range and observations that are still pending. Because `Calls` can advance while the body is still arriving, check the observation after the response or simulated disconnect. Inspection finishes before Mischief delivers either fault. A true result means capture finished. Check the [Observation flags](observation.md) for incomplete data.

## Server lifetime

`mischief.NewServer(t)` starts an HTTP server on a loopback address and registers cleanup with the test. Cleanup interrupts pending delays before closing the server. Create a fresh server in each subtest to keep counters and observations independent.

The server allows two seconds to read each request, including headers and body. This applies even to unmatched requests and routes without inspection. It bounds how long Go can wait for missing upload bytes during cleanup. Response delays and client timeouts are independent of this read deadline.

Avoid using cleanup to simulate a specific transport failure because Go may send an empty `200 OK` if a handler returns without writing and the connection remains open.

Each call to `srv.Client()` returns a new `*http.Client` with its own timeout and redirect settings. Clients share the server's transport, so even a new client can reuse an existing connection. Set a timeout on the client you use.

To observe each fault separately, use `srv.URL()` with a [private transport that disables keep-alives](examples.md#recover-from-transport-failures). Leave the shared transport unchanged.
