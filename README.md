# mischief

Mischief is a Go testing library for making an HTTP dependency fail on cue. Start a local server, decide how many requests should fail, then check how your client handles recovery.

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

Use `Handle(method, path)` for any HTTP method. Finish each route with `ThenStatus` or `ThenJSON` before sending requests. An unfinished chain registers nothing.

| Method | Behaviour |
| --- | --- |
| `FailFirst(n, status)` | Return an empty error response for the first `n` matches. Omit this call or use zero to serve the final response immediately. |
| `ThenStatus(status)` | Repeat the given status with an empty body. Use `ThenStatus(503)` for a permanent outage. |
| `ThenJSON(status, body)` | Encode the value once with `json.Marshal` and repeat those bytes with `Content-Type: application/json`. Later changes to the value have no effect. |

Invalid configuration fails the test during setup. Use a non-negative failure count, a failure status from 400 to 599 and a final status from 200 to 599. JSON responses require an encodable value and are unavailable for HEAD requests or statuses 204, 205 and 304.

Register each method and path pair once per server. Calling `FailFirst` twice or changing a finished route also fails the test.

## Matching and counting requests

Mischief matches the HTTP method and decoded URL path exactly. Register paths beginning with `/` and leave out the query string and fragment.

With only `srv.Get("/users")` configured, requests behave as follows.

| Request | Result |
| --- | --- |
| `GET /users?limit=2` | Shares the response sequence and counter for `GET /users`. |
| `GET /users/` or `GET /Users` | Empty 404. Trailing slashes and case matter. |
| `POST /users` or `HEAD /users` | Empty 404. Each method needs its own route. |

Read the count with `srv.Calls(http.MethodGet, "/users")`. Use the registered path without query parameters. Unknown keys return zero.

Each matching request increments its route's counter before the server writes the response. Concurrent requests share the same failure count. The order in which the server assigns attempt numbers determines which requests fail, even if the responses arrive in a different order.

## Server lifetime

`mischief.NewServer(t)` starts an HTTP server on a loopback address and registers cleanup with the test. Create a fresh server in each subtest to keep counters independent.

Each call to `srv.Client()` returns a new `*http.Client` sharing the server's transport. Set a timeout on the client you use. You can also use your own HTTP client with `srv.URL()`.

## License

[MIT](LICENSE)
