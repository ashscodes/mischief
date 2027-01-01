# mischief

Mischief is a Go library for testing how an app responds when a web service is slow, unavailable or sends an incomplete reply. It runs a small server on your computer, so you can try these situations without disrupting a real service.

For example, if a shopping app loses its connection just after you place an order, will the app try again? Will it send the same order details? Mischief lets you check both.

## Installation

Use Go 1.25 or later. Mischief uses only Go’s standard library. Run this command in your Go project to add it.

```sh
go get github.com/ashscodes/mischief
```

## Quick start

This test asks for a list of users twice. The server first says the service is unavailable (`503`), then reports success (`200`). The test passes if both replies arrive in that order.

Save the example as `retry_test.go` in a package named `users` and run `go test -v .`.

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

`FailFirst(1, 503)` makes just the first request fail. `ThenStatus(200)` sets the reply for every request after that. The test makes both requests itself. In a real app, your code decides whether to try again and how long to wait.

Mischief shuts down the server when the test ends.

## Benchmarks

How much work does the test server do? The table shows how long each operation took and how many times it asked Go for new memory. Choosing a reply, finding a route and counting an attempt required no new memory allocations in these runs.

| Operation | Time per operation | Allocations per operation |
| --- | --: | --: |
| Choose the next response | 5.45 ns | 0 |
| Find the matching route | 18.00 ns | 0 |
| Count a request while others arrive | 70.96 ns | 0 |
| Write a prepared JSON reply to a test recorder | 419.9 ns | 9 |
| Send a request and read the reply on the same computer | 38.22 µs | 78 |

Each time is the middle result (median) of five two-second runs using Go 1.27.5 on an Apple M1 Pro (darwin/arm64). A microsecond (µs) is 1,000 nanoseconds (ns). Results vary with hardware and Go version.

To record your Go version and repeat the measurements, run these commands from the Mischief repository.

```sh
go version
go test -run '^$' -bench . -benchmem -benchtime=2s -count=5
```

## Documentation

[Start with the guide](docs/README.md) for an explanation of how requests and replies work, or [run the examples](docs/examples.md) to test retries, timeouts, changing responses and broken connections.

## License

[MIT](LICENSE)
