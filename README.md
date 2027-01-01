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

## Benchmarks

Mischief prepares responses during setup and keeps request inspection opt-in. Response selection, route lookup and concurrent attempt reservation recorded zero allocations in these benchmarks.

| Operation                      |  Time/op | Allocs/op |
| ------------------------------ | -------: | --------: |
| Response selection             |  5.41 ns |         0 |
| Route lookup                   | 18.10 ns |         0 |
| Concurrent attempt reservation | 72.18 ns |         0 |
| Pre-encoded JSON delivery      | 383.9 ns |         9 |
| HTTP loopback request          | 37.90 µs |        78 |

Times are medians of five two-second runs on an Apple M1 Pro (darwin/arm64). Results vary by hardware and Go version.

```sh
go test -run '^$' -bench . -benchmem -benchtime=2s -count=5
```

## Documentation

Browse the [API reference](docs/README.md) or try the [runnable examples](docs/examples.md) for retries, timeouts, custom sequences, request inspection and transport failures.

## License

[MIT](LICENSE)
