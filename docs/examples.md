# Runnable examples

[Documentation](README.md) · [Quick start](../README.md#quick-start)

Each example describes a problem, then shows a test that checks how the client handles it. To run one, [install Mischief](../README.md#installation), save the code in a Go package named `users` and run `go test -v .` in that directory. You can also put all five files in the same package.

[Retry recovery](#test-a-retrying-client) · [Timeouts](#test-timeouts-and-cancellation) · [Retried POST](#check-a-retried-post) · [Transport failures](#recover-from-transport-failures) · [Custom sequence](#test-a-custom-response-sequence)

## Test a retrying client

How do you know the client stops trying once it gets an answer? Give it four chances to fetch the list of users. The server reports that it’s unavailable for the first two requests and sends the list on the third. The test checks the list and the request count, so an unnecessary fourth request would fail the test.

Save this as `users_test.go`.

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

To test your own client, give it `srv.URL()` as the service address and call it in place of `fetchUsers`. This example only retries a `503` response. [TestUsersExhaustBudget](../retry_test.go) shows what happens when the client uses all its attempts before the server recovers.

## Test timeouts and cancellation

How long should the app wait for a reply? In `timeout_test.go`, the server waits a minute but the client gives up after 100 milliseconds. The test checks that the client reports a timeout.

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

The test checks why the request ended, so small differences in timing won’t make it fail. When the server learns that the client has cancelled the request, it stops waiting. Meanwhile, it can answer other requests.

You can also cancel a request yourself. Wait until `srv.Calls(http.MethodGet, "/users")` reaches one so you know the server received it, then cancel the request through its Go context. Set a time limit on that wait in case the request never arrives. See [TestCancelDuringDelay](../timing_test.go).

## Check a retried POST

If an app sends an order twice, how can the shop tell it’s the same order? The app sends a unique order reference called an **idempotency key**. A service that recognises the key can avoid creating a second order.

In `orders_test.go`, the first attempt gets `503` (service unavailable) and the retry gets `201` (created). The test checks that both attempts carry the same key and order details. A successful reply alone wouldn’t tell you if either had changed.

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
		// Read the order from the start each time and keep the same key.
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

The client can try three times. Mischief saves details for only the first two requests, so the separate `Calls` check catches an unwanted third attempt. See [inspection_http_test.go](../inspection_http_test.go) for tests where the key changes, the order changes or several requests arrive together.

Checking what the client sent is only half the story. [TestLostOrderResponse](../response_test.go) also counts the orders the service actually saves.

See [InspectOptions](inspect-options.md) to choose what to save and [Observation](observation.md) to compare the saved data.

## Recover from transport failures

A connection can fail at two different points. In `fault_test.go`, the first request gets no final reply. The second gets a success code, but the server sends only three of the four bytes it promised. The client only discovers the problem when it reads the body. The next two requests both succeed.

The helper opens a new connection for each request. If an existing connection breaks, Go might automatically try again and hide the first failure. Each request has a time limit, and the test rejects a timeout or cancellation as evidence of a dropped connection.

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

**What if the shop saved the order but the reply never arrived?** In [TestLostOrderResponse](../response_test.go), the test service saves the order before Mischief drops the connection. The client tries again with the same key and order details. The service recognises the key and skips the duplicate. The test checks that two requests produced just one order. The test service makes that decision. Mischief simulates the lost reply.

## Test a custom response sequence

A busy service can ask a client to slow down. In `sequence_test.go`, the first reply says `429 Too Many Requests`. The `Retry-After: 5` header asks the client to wait five seconds. Mischief leaves that choice to the client.

This test tries again immediately to show that the next request advances the [sequence](step.md#response-sequences). Both later requests get the same successful JSON reply. Neither carries the instruction to wait.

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
