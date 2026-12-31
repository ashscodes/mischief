# mischief

Mischief is a Go testing library for simulating slow or failing HTTP dependencies. Start a local server, configure how each route responds, then check how your client handles timeouts, retries and recovery.

```go
srv := mischief.NewServer(t)
srv.Get("/users").
	FailFirst(2, http.StatusServiceUnavailable).
	ThenJSON(http.StatusOK, []string{"John"})
```

The first two requests return an empty `503`. The third and every subsequent request return `200` with `["John"]`. Your client controls retries, timeouts and decoding. Mischief counts each matching request so you can catch an unnecessary retry even when the result looks right.

## Installation

Mischief requires Go 1.25 or later and uses only the standard library.

```sh
go get github.com/ashscodes/mischief
```

## Test a retrying client

Save this example as `users_test.go` in a package named `users` and run `go test -v .`. The client has four attempts available and should stop after three.

```go
package users_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestUsersRecover(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").
		FailFirst(2, http.StatusServiceUnavailable).
		ThenJSON(http.StatusOK, []string{"John"})

	client := srv.Client()
	client.Timeout = 2 * time.Second

	got, err := fetchUsers(client, srv.URL()+"/users", 4)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, []string{"John"}) {
		t.Fatalf("users = %q, want [John]", got)
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != 3 {
		t.Fatalf("attempts = %d, want 3", n)
	}
}

func fetchUsers(client *http.Client, url string, attempts int) ([]string, error) {
	for i := 1; i <= attempts; i++ {
		resp, err := client.Get(url)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode == http.StatusOK {
			var users []string
			err := json.NewDecoder(resp.Body).Decode(&users)
			resp.Body.Close()
			return users, err
		}

		resp.Body.Close()

		if resp.StatusCode != http.StatusServiceUnavailable || i == attempts {
			return nil, fmt.Errorf("attempt %d returned HTTP %d", i, resp.StatusCode)
		}
	}
	return nil, fmt.Errorf("at least one attempt is required")
}
```

For a client you already have, point its base URL at `srv.URL()` and call it in place of `fetchUsers`. See [retry_test.go](retry_test.go) for a test that runs out of attempts before the server recovers.

## Configure routes

```go
srv := mischief.NewServer(t)
srv.Get("/health").ThenStatus(http.StatusNoContent)
srv.Post("/users").ThenJSON(http.StatusCreated, map[string]int{"id": 42})
srv.Put("/users/42").FailFirst(1, 503).ThenStatus(http.StatusNoContent)
srv.Delete("/users/42").ThenStatus(http.StatusNoContent)
srv.Handle(http.MethodPatch, "/users/42").ThenStatus(http.StatusForbidden)
```

Use `Handle(method, path)` for any HTTP method. Finish each route with one of `Sequence`, `ThenStatus`, `ThenJSON`, `ThenXML` or `ThenResponse` before sending requests. An unfinished chain registers nothing.

| Method | Behaviour |
| --- | --- |
| `Delay(d)` | Wait for `d` before sending headers on every matching request, including initial failures. Zero skips the wait. |
| `FailFirst(n, status)` | Return an empty error response for the first `n` matches. Omit this call or use zero to serve the final response from the first request. |
| `Sequence(steps...)` | Serve one step per matching request, then repeat the last response indefinitely. |
| `ThenJSON(status, body)` | Encode the value once with `json.Marshal` and serve it as `application/json`. |
| `ThenResponse(resp)` | Repeat a custom status, headers and raw body bytes. |
| `ThenStatus(status)` | Repeat the given status with an empty body. Use `ThenStatus(503)` for a permanent outage. |
| `ThenXML(status, body)` | Encode the value once with `xml.Marshal` and serve it as `application/xml` without an XML declaration. |

Invalid configuration fails the test during setup.

- Register each method and path pair once per server. Call `Delay` and `FailFirst` at most once each, in either order, before finishing the route.
- Supply at least one step to `Sequence`. Combining it with `FailFirst` fails setup, even when the failure count is zero.
- Use a non-negative delay and failure count. `FailFirst` accepts statuses from 400 to 599. Each sequence step and each repeating response accepts statuses from 200 to 599.
- For HEAD requests and statuses 204, 205 and 304, use a status or a custom response with an empty body. JSON and XML require a response that permits a body and a value the encoder can marshal.

## Custom headers and raw bodies

This example simulates a permanently rate-limited endpoint. Every request returns `429 Too Many Requests` with a `Retry-After: 5` header. Mischief does not enforce the retry interval or automatically recover after five seconds. The client under test is responsible for interpreting the header.

```go
srv := mischief.NewServer(t)
srv.Get("/limited").ThenResponse(mischief.Response{
	Body: []byte("try again later"),
	Headers: http.Header{
		"Retry-After":  {"5"},
		"Content-Type": {"text/plain"},
	},
	Status: http.StatusTooManyRequests,
})
```

Mischief copies the headers and body during registration. You can change the originals after `ThenResponse` returns. For repeated values, use one key and a slice, such as `http.Header{"X-Tag": {"first", "second"}}`.

Invalid header names or values and duplicate spellings such as `X-Tag` and `x-tag` fail setup. Mischief reserves `Content-Length`, `Transfer-Encoding`, `Connection`, `Trailer` and `Upgrade` for the HTTP transport. Set `Content-Type` explicitly when it matters. Go may otherwise infer it from the body and can add headers such as `Date`.

## Response sequences

Use `Sequence` when the response changes between attempts. This route rate-limits the first request, reports a temporary outage on the second and serves users from the third request onwards.

```go
srv := mischief.NewServer(t)
srv.Get("/users").Sequence(
	mischief.Response{
		Status:  http.StatusTooManyRequests,
		Headers: http.Header{"Retry-After": {"5"}},
		Body:    []byte("slow down"),
	},
	mischief.Status(http.StatusServiceUnavailable),
	mischief.JSON(http.StatusOK, []string{"John"}),
)
```

| Request | Status | Retry-After | Body |
| --- | --- | --- | --- |
| First | 429 | 5 | `slow down` |
| Second | 503 | Absent | Empty |
| Third and later | 200 | Absent | `["John"]` |

**Requests advance the sequence.** The second request gets `503` even if it arrives immediately. Waiting five seconds alone doesn't advance the sequence. The client decides whether to honour `Retry-After`.

Mix `mischief.Status`, `mischief.JSON`, `mischief.XML` and `mischief.Response` in any order. When you call `Sequence`, Mischief validates every step, copies raw headers and bodies, and encodes JSON and XML once per step. You can change the source data after registration returns.

`Delay` applies to every step, including repeats. Concurrent callers share one sequence. The server assigns steps in the order it counts requests, so cancelling a request during the delay still consumes its step. See [sequence_http_test.go](sequence_http_test.go) for examples of recovery, mixed formats and concurrent requests.

## XML and malformed responses

For a single XML document, use a tagged struct with a root element. This example uses the standard library's `encoding/xml` package.

```go
type User struct {
	XMLName xml.Name `xml:"user"`
	ID      int      `xml:"id,attr"`
	Name    string   `xml:"name"`
}

srv := mischief.NewServer(t)
srv.Get("/users/42").ThenXML(http.StatusOK, User{ID: 42, Name: "John & Jo"})
```

Each request returns `200` with this body.

```xml
<user id="42"><name>John &amp; Jo</name></user>
```

To test a decoding failure after a successful HTTP request, send incomplete XML as raw bytes.

```go
srv.Get("/broken").ThenResponse(mischief.Response{
	Body:    []byte("<user>"),
	Headers: http.Header{"Content-Type": {"application/xml"}},
	Status:  http.StatusOK,
})
```

[TestMalformedXML](xml_test.go) checks that the client receives the exact bytes and that `xml.Unmarshal` rejects them. [TestMalformedJSON](custom_response_test.go) uses the same approach for JSON.

## Test timeouts and cancellation

Give the client a shorter deadline than the server's delay. Add this test to `users_test.go` above and include `"context"` and `"errors"` in its imports.

```go
func TestUsersTimeout(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").Delay(time.Minute).ThenJSON(http.StatusOK, []string{"John"})

	client := srv.Client()
	client.Timeout = 100 * time.Millisecond
	resp, err := client.Get(srv.URL() + "/users")
	if resp != nil {
		resp.Body.Close()
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GET /users returned %v, want deadline exceeded", err)
	}
}
```

The test checks the client's error without measuring elapsed time. The server stops waiting when the request context is cancelled. Other routes can respond while this one waits.

To test explicit cancellation after the request reaches the server, wait for `srv.Calls(http.MethodGet, "/users")` to reach one before cancelling the request context. Use a deadline to bound that wait. See [TestCancelDuringDelay](timing_test.go) for a complete example.

## Matching and counting requests

Mischief matches the HTTP method and decoded URL path exactly. Register paths beginning with `/` and leave out the query string and fragment.

With only `srv.Get("/users")` configured, requests behave as follows.

| Request | Result |
| --- | --- |
| `GET /users?limit=2` | Shares the response sequence and counter for `GET /users`. |
| `GET /users/` or `GET /Users` | Empty 404. Trailing slashes and case matter. |
| `POST /users` or `HEAD /users` | Empty 404. Each method needs its own route. |

Read the count with `srv.Calls(http.MethodGet, "/users")`. Use the registered path without query parameters. Unknown keys return zero.

Each match increments the counter **before the delay starts**. Cancelling a request during the wait still uses its attempt. For example, with `FailFirst(1, 503)`, cancelling the first matched request leaves the next request eligible for the final response. A request cancelled before it reaches the handler consumes nothing.

Concurrent requests share the same failure count. The order in which the server assigns attempt numbers determines which requests fail, even if the responses arrive in a different order.

## Server lifetime

`mischief.NewServer(t)` starts an HTTP server on a loopback address and registers cleanup with the test. Cleanup interrupts pending delays before closing the server. Create a fresh server in each subtest to keep counters independent.

Avoid using cleanup to simulate a specific transport failure because Go may send an empty `200 OK` if a handler returns without writing and the connection remains open.

Each call to `srv.Client()` returns a new `*http.Client` sharing the server's transport. Set a timeout on the client you use. You can also use your own HTTP client with `srv.URL()`.

## License

[MIT](LICENSE)
