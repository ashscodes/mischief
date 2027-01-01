# mischief

Mischief is a Go testing library for simulating slow or failing HTTP dependencies. Test retries, timeouts and recovery against a local HTTP server.

## Installation

Mischief requires Go 1.25 or later and uses only the standard library.

```sh
go get github.com/ashscodes/mischief
```

## Quick start

Save this as `retry_test.go` in a package named `users` and run `go test -v .`.

```go
package users_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestRecovery(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").FailFirst(1, 503).ThenStatus(200)

	client := srv.Client()
	client.Timeout = 2 * time.Second

	for _, want := range []int{http.StatusServiceUnavailable, http.StatusOK} {
		resp, err := client.Get(srv.URL() + "/users")
		if err != nil {
			t.Fatal(err)
		}

		resp.Body.Close()

		if resp.StatusCode != want {
			t.Fatalf("status = %d, want %d", resp.StatusCode, want)
		}
	}
}
```

The first request returns 503. Every later request returns 200. Your client decides when to retry. Mischief closes the server automatically when the test finishes.

## Documentation

Browse the [API reference](docs/README.md) or try the [runnable examples](docs/examples.md) for retry recovery, timeouts and checking idempotency keys.

## License

[MIT](LICENSE)
