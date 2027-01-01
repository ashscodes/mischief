# Runnable examples

[Documentation](README.md) · [Quick start](../README.md#quick-start)

Each example is a complete test file. Use any of them in a package named `users` with [Mischief installed](../README.md#installation). Run `go test -v .` from that directory.

[Retry recovery](#test-a-retrying-client) · [Timeouts](#test-timeouts-and-cancellation) · [Retried POST](#check-a-retried-post) · [Transport failures](#recover-from-transport-failures) · [Custom sequence](#test-a-custom-response-sequence)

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

For a client you already have, point its base URL at `srv.URL()` and call it in place of `fetchUsers`. See [retry_test.go](../retry_test.go) for a test that runs out of attempts before the server recovers.

## Test timeouts and cancellation

Give the client a shorter deadline than the server's delay. Save this example as `timeout_test.go`.

```go
package users_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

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

To test explicit cancellation after the request reaches the server, wait for `srv.Calls(http.MethodGet, "/users")` to reach one before cancelling the request context. Use a deadline to bound that wait. See [TestCancelDuringDelay](../timing_test.go) for a complete example.

## Check a retried POST

A client can recover from a `503` while accidentally changing the idempotency key or sending an empty body on retry. Use `Inspect` to check both attempts. Save this test as `orders_test.go`.

```go
package users_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestOrderRetry(t *testing.T) {
	const key = "order-1"
	const body = "sku=42"

	srv := mischief.NewServer(t)
	srv.Post("/orders").
		Inspect(mischief.InspectOptions{
			MaxAttempts: 2,
			Headers:     []string{"Idempotency-Key"},
			BodyBytes:   64,
		}).
		Sequence(
			mischief.Status(503),
			mischief.Status(201))

	client := srv.Client()
	client.Timeout = 3 * time.Second

	for n := 1; n <= 3; n++ {
		// Give each attempt a fresh reader and reuse the same key.
		req, err := http.NewRequest(http.MethodPost, srv.URL()+"/orders", strings.NewReader(body))
		if err != nil {
			t.Fatal("could not build order request")
		}

		req.Header.Set("Idempotency-Key", key)

		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("attempt %d failed", n)
		}

		resp.Body.Close()

		if resp.StatusCode == http.StatusServiceUnavailable {
			continue
		}

		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("attempt %d returned HTTP %d", n, resp.StatusCode)
		}
		break
	}

	got := srv.Calls(http.MethodPost, "/orders")
	if got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}

	for n := 1; n <= 2; n++ {
		o, ok := srv.Observation(http.MethodPost, "/orders", n)
		if !ok ||
			o.HeaderTruncated ||
			o.BodyTruncated ||
			o.BodyReadFailed {
			t.Fatalf("attempt %d has incomplete inspection data", n)
		}

		if !o.HeaderMatches("Idempotency-Key", key) {
			t.Fatalf("attempt %d used an unexpected key", n)
		}

		if !o.BodyMatches([]byte(body)) {
			t.Fatalf("attempt %d sent an unexpected body", n)
		}
	}
}
```

The client has three attempts available and stops after the second. Checking `Calls` separately catches an extra retry beyond the two stored observations. These checks verify what the client sent. Verifying how many orders a service committed requires tracking that operation separately. See [inspection_http_test.go](../inspection_http_test.go) for changed keys, changed payloads and concurrent requests.

See [InspectOptions](inspect-options.md) for capture limits and [Observation](observation.md) for comparison rules.

## Recover from transport failures

Save this example as `fault_test.go`. The first request fails before final response headers. The second returns a response, so you must read its body to detect the failure. The next two requests confirm that recovery persists.

The helper uses a private transport with keep-alives disabled. This prevents an automatic retry on a reused connection from hiding the disconnect. The timeout bounds the test. A deadline or cancellation would fail the first assertion about the transport error.

```go
package users_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestFaultRecovery(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/feed").Sequence(
		mischief.Disconnect(),
		mischief.Truncate(200, []byte("abc")),
		mischief.Status(204),
	)

	client := faultClient(t)

	url := srv.URL() + "/feed"

	resp, err := client.Get(url)
	if resp != nil {
		resp.Body.Close()
		t.Fatal("disconnect returned final response headers")
	}

	if err == nil ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		t.Fatal("expected a transport failure before final response headers")
	}

	got := srv.Calls("GET", "/feed")
	if got != 1 {
		t.Fatalf("first request used %d attempts", got)
	}

	resp, err = client.Get(url)
	if err != nil {
		t.Fatal("expected response headers before truncation")
	}

	data, readErr := io.ReadAll(resp.Body)

	resp.Body.Close()

	if resp.Proto != "HTTP/1.1" ||
		resp.StatusCode != 200 ||
		resp.ContentLength != 4 {
		t.Fatal("incorrect response metadata")
	}

	if string(data) != "abc" || !errors.Is(readErr, io.ErrUnexpectedEOF) {
		t.Fatal("expected three bytes and unexpected EOF")
	}

	for _, n := range []int{3, 4} {
		resp, err = client.Get(url)
		if err != nil {
			t.Fatal("recovery failed")
		}

		resp.Body.Close()

		if resp.StatusCode != 204 || srv.Calls("GET", "/feed") != n {
			t.Fatalf("incorrect recovery at attempt %d", n)
		}
	}
}

func faultClient(t *testing.T) *http.Client {
	t.Helper()
	tr := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{
		Timeout:   3 * time.Second,
		Transport: tr,
	}
}
```

For a POST that commits before the connection drops, see [TestLostOrderResponse](../response_test.go). The test fixture records the order before handing the request to Mischief. It checks for one commit before retrying, then verifies two requests, one commit and one recognised replay. Both requests must carry the same key and payload. The fixture owns deduplication.

## Test a custom response sequence

Save this as `sequence_test.go`. The first request returns `429` with a custom body and `Retry-After: 5`. Mischief leaves the wait to the client. This test retries immediately to show that the next request advances the [sequence](step.md#response-sequences).

The second and third requests check that the final JSON response repeats without the rate-limit header.

```go
package users_test

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestRateLimitRecovery(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/items").Sequence(
		mischief.Response{
			Status:  429,
			Headers: http.Header{"Retry-After": {"5"}},
			Body:    []byte("slow down"),
		},
		mischief.JSON(200, []string{"ready"}),
	)

	client := srv.Client()
	client.Timeout = 2 * time.Second

	for i, want := range []struct {
		status      int
		retry, body string
	}{
		{429, "5", "slow down"},
		{200, "", `["ready"]`},
		{200, "", `["ready"]`},
	} {
		resp, err := client.Get(srv.URL() + "/items")
		if err != nil {
			t.Fatal(err)
		}

		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}

		if resp.StatusCode != want.status ||
			resp.Header.Get("Retry-After") != want.retry ||
			string(data) != want.body {
			t.Fatalf("unexpected response on attempt %d", i+1)
		}
	}
}
```
