# Server

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Server` is a temporary web service that runs on your computer. Give your app its address so you can test how the app behaves when the service is slow or unavailable. The server keeps a separate request count for each [route](route.md).

## NewServer, Client and URL

```go
func NewServer(t testing.TB) *Server
func (srv *Server) Client() *http.Client
func (srv *Server) URL() string
```

Start the server with `mischief.NewServer(t)` and set up your routes before sending requests. Pass the current test as `t`. Passing `nil` causes a panic. An empty `Server` cannot handle requests. Keep the pointer that `NewServer` returns and avoid copying the server.

`srv.URL()` gives you the full address, including the port. It ends without a slash, so you can add `"/health"` directly. `srv.Client()` creates an HTTP client with no time limit. This example gives the server two seconds to answer.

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

The method tells the server what the client wants to do. For example, `Get` usually asks for data and `Post` sends data. The path tells the server which resource the request concerns, such as `/users/42`.

Use `Handle` for any valid HTTP method, including PATCH and HEAD. Each shortcut supplies its uppercase method for you. Finish the [Route](route.md) with a reply or sequence. Invalid methods or paths fail the test during setup.

```go
srv := mischief.NewServer(t)
srv.Get("/health").ThenStatus(http.StatusNoContent)
srv.Post("/users").ThenJSON(http.StatusCreated, map[string]int{"id": 42})
srv.Put("/users/42").FailFirst(1, 503).ThenStatus(http.StatusNoContent)
srv.Delete("/users/42").ThenStatus(http.StatusNoContent)
srv.Handle(http.MethodPatch, "/users/42").ThenStatus(http.StatusForbidden)
```

## Matching and counting requests

A request matches when its method and decoded path are exactly the ones you chose. For instance, Go decodes `/a%2Fb` to `/a/b`. Use `/a/b` when setting up the route and checking its count.

Start the path with `/`. Leave out the query string (the part starting with `?`) and the fragment (the part starting with `#`).

Suppose you set up just one route with `srv.Get("/users").ThenStatus(200)`. Here’s what the server does.

| Request | Result |
| --- | --- |
| `GET /users?limit=2` | Returns 200. The extra options after `?` make no difference to the route or its count. |
| `GET /users/` or `GET /Users` | Returns 404 (not found) with an empty body. Capital letters and the final slash matter. |
| `POST /users` or `HEAD /users` | Returns an empty 404. Each method needs its own route. |

## Calls

```go
func (srv *Server) Calls(method, path string) int
```

`srv.Calls(http.MethodGet, "/users")` tells you how many times the server received a matching request. Use the same path you used during setup. An unknown method and path combination returns zero.

**The server counts a request as soon as it matches.** It then checks any data you asked it to save and waits for any delay. Cancelling during the wait still uses that attempt. With `FailFirst(1, 503)`, for example, cancelling the first request during the delay means the next one gets the usual reply. A request that never reaches the server cannot count.

A [dropped connection or incomplete response](step.md#transport-failures) counts once. When a reused connection breaks, Go may automatically repeat a request it considers safe to retry. A single `client.Do` can therefore produce two matching requests. The app may see only the second, successful reply.

All clients share the same count for a route. When several requests arrive together, the order in which the server counts them decides which ones fail. The replies can arrive in a different order.

## Observation

```go
func (srv *Server) Observation(method, path string, attempt int) (Observation, bool)
```

To check what the client sent, call [Route.Inspect](route.md#inspect) during setup. Then ask for a request by number. For example, `srv.Observation("POST", "/orders", 2)` looks up the second order request.

The second return value tells you whether the server has finished checking that request. You get `false` if the route is unknown, inspection is off, the attempt falls outside your chosen limit or the data isn’t ready yet.

`Calls` can increase while a request body is still arriving. Wait for the reply or simulated disconnect before checking the data. Even when the lookup returns `true`, check the [Observation fields](observation.md#compare-request-data) to see whether anything was too large or failed to arrive.

## Server lifetime

Go runs the server’s cleanup when the test finishes. Mischief ends any delays and closes the server. If two subtests use the same server, they share counts, saved requests and progress through any sequence. Give each subtest its own server for a fresh start.

The server has two seconds to read a request, including its headers and body. This applies even if no route matches or inspection is off. If a client sends only part of an upload, the server can stop waiting for the missing bytes during cleanup. This limit is separate from any delay you set and from the client’s timeout.

Use [Disconnect](step.md#transport-failures) to test a lost reply. Cleanup alone is unreliable for this test. If the server stops waiting and leaves the connection open, Go may send an empty `200 OK`.

Each call to `srv.Client()` lets you choose separate settings for timeouts, redirects and cookies. The clients share the part of Go that manages network connections (the transport), so a new client can reuse an existing connection.

To see each failure separately, give the client its own transport and open a fresh connection for every request. The [recovery example](examples.md#recover-from-transport-failures) shows how to do this without changing the transport shared by other clients.
