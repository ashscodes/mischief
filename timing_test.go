package mischief_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestCancelDuringDelay(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/slow").Delay(time.Minute).FailFirst(1, 503).ThenStatus(200)
	srv.Get("/health").ThenStatus(204)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	result := startSlow(t, srv, ctx, &wg)
	checkGET(t, srv, "/health", 204, "", "")

	select {
	case err := <-result:
		t.Fatalf("slow request ended before cancellation: %v", err)
	default:
	}

	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want cancellation", err)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("client did not return")
	}

	n := srv.Calls(http.MethodGet, "/slow")
	if n != 1 {
		t.Fatalf("slow calls = %d, want 1", n)
	}
}

func TestIsolation(t *testing.T) {
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := mischief.NewServer(t)
			srv.Get("/users").FailFirst(1, 503).ThenStatus(200)

			a, b := srv.Client(), srv.Client()
			a.Timeout = time.Second
			if b.Timeout != 0 {
				t.Fatal("clients share timeout settings")
			}

			checkGET(t, srv, "/users", 503, "", "")
			checkGET(t, srv, "/users", 200, "", "")
		})
	}
}

func TestServerCleanup(t *testing.T) {
	// Keep the request open so we can check that ending the subtest stops the
	// server.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	var result <-chan error

	ok := t.Run("owner", func(t *testing.T) {
		srv := mischief.NewServer(t)
		srv.Get("/slow").Delay(time.Minute).ThenStatus(204)
		result = startSlow(t, srv, ctx, &wg)

		select {
		case err := <-result:
			t.Fatalf("request ended before cleanup: %v", err)
		default:
		}
	})

	if !ok {
		return
	}

	select {
	case <-result:
		if ctx.Err() != nil {
			t.Fatal("client deadline released the handler")
		}

	case <-ctx.Done():
		t.Fatal("server cleanup did not release the handler")
	}
}

// Wait until the server counts the request so the test can cancel it during the
// delay.
func startSlow(t *testing.T,
	srv *mischief.Server,
	ctx context.Context,
	wg *sync.WaitGroup) <-chan error {
	t.Helper()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL()+"/slow", nil)
	if err != nil {
		t.Fatal(err)
	}

	client := srv.Client()
	result := make(chan error, 1)

	wg.Go(func() {
		resp, err := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		result <- err
	})

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()

	for srv.Calls(http.MethodGet, "/slow") == 0 {
		select {
		case err := <-result:
			t.Fatalf("request ended before reservation: %v", err)

		case <-ctx.Done():
			t.Fatal("request never reached /slow")

		case <-ticker.C:
		}
	}
	return result
}
