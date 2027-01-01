package mischief

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestCancelledAttemptCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Call the server directly so the test can control time without network
		// traffic.
		srv := &Server{
			done:   make(chan struct{}),
			routes: make(map[routeKey]*endpoint),
			t:      t,
		}

		srv.Get("/users").FailFirst(2, 503).Delay(time.Second).ThenStatus(200)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/users", nil)
		rec := httptest.NewRecorder()
		rec.Code = 0 // Zero means the server has yet to send a status.
		finished := make(chan struct{})

		go func() {
			defer close(finished)
			srv.serveHTTP(rec, req)
		}()

		synctest.Wait()

		n := srv.Calls(http.MethodGet, "/users")
		if n != 1 {
			t.Fatalf("in flight = %d, want 1", n)
		}

		cancel()
		synctest.Wait()

		select {
		case <-finished:
		default:
			t.Fatal("handler still waiting after cancellation")
		}

		if rec.Code != 0 {
			t.Fatalf("wrote status %d after cancellation", rec.Code)
		}

		for _, want := range []int{503, 200} {
			w := httptest.NewRecorder()
			start := time.Now()
			srv.serveHTTP(w, httptest.NewRequest(http.MethodGet, "/users", nil))
			if w.Code != want || time.Since(start) != time.Second {
				t.Fatalf("got %d after %v, want %d after 1s", w.Code, time.Since(start), want)
			}
		}

		n = srv.Calls(http.MethodGet, "/users")
		if n != 3 {
			t.Fatalf("calls = %d, want 3", n)
		}
	})
}

func TestCancelledSequenceStep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := &Server{
			done:   make(chan struct{}),
			routes: make(map[routeKey]*endpoint),
			t:      t,
		}

		srv.Get("/users").
			Delay(time.Second).
			Sequence(
				Status(429),
				Status(503),
				Status(200))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		rec := httptest.NewRecorder()
		rec.Code = 0

		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/users", nil)
		finished := make(chan struct{})

		go func() {
			defer close(finished)
			srv.serveHTTP(rec, req)
		}()

		synctest.Wait()

		n := srv.Calls(http.MethodGet, "/users")
		if n != 1 {
			t.Fatalf("in flight = %d, want 1", n)
		}

		select {
		case <-finished:
			t.Fatal("first step skipped the delay")
		default:
		}

		cancel()
		synctest.Wait()

		select {
		case <-finished:
		default:
			t.Fatal("cancelled handler still waiting")
		}

		if rec.Code != 0 {
			t.Fatalf("cancelled request wrote %d", rec.Code)
		}

		for _, want := range []int{503, 200, 200} {
			w := httptest.NewRecorder()
			start := time.Now()
			srv.serveHTTP(w, httptest.NewRequest(http.MethodGet, "/users", nil))
			if w.Code != want || time.Since(start) != time.Second {
				t.Fatalf("got %d after %v, want %d after 1s", w.Code, time.Since(start), want)
			}
		}

		n = srv.Calls(http.MethodGet, "/users")
		if n != 4 {
			t.Fatalf("calls = %d, want 4", n)
		}
	})
}

func TestConcurrentCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const batch, total = 25, 100

		srv := &Server{
			t:      t,
			done:   make(chan struct{}),
			routes: make(map[routeKey]*endpoint),
		}

		srv.Get("/users").
			Delay(time.Second).
			ThenStatus(204)

		results := make(chan int, total)
		previous := 0

		observe := func(limit int) int {
			t.Helper()

			n := srv.Calls(http.MethodGet, "/users")
			if n < previous || n > limit {
				t.Fatalf("calls = %d, want %d..%d",
					n, previous, limit)
			}

			previous = n
			return n
		}

		for started := 1; started <= total; started++ {
			go func() {
				req := httptest.NewRequest(
					http.MethodGet, "/users", nil,
				)

				rec := httptest.NewRecorder()
				srv.serveHTTP(rec, req)
				results <- rec.Code
			}()

			observe(started)

			if started%batch == 0 {
				synctest.Wait()

				n := observe(started)
				if n != started {
					t.Fatalf("calls = %d, want %d", n, started)
				}

				if len(results) != 0 {
					t.Fatal("request completed before delay elapsed")
				}
			}
		}

		time.Sleep(time.Second)
		synctest.Wait()

		if len(results) != total {
			t.Fatalf("completed = %d, want %d", len(results), total)
		}

		for range total {
			if status := <-results; status != 204 {
				t.Fatalf("status = %d, want 204", status)
			}
		}
		observe(total)
	})
}

func TestDelayDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(
			t.Context(), time.Second,
		)
		defer cancel()

		start := time.Now()
		done := make(chan struct{})

		if waitForDelay(ctx, done, time.Minute) {
			t.Fatal("expected deadline to interrupt delay")
		}

		if ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("unexpected context error: %v", ctx.Err())
		}

		elapsed := time.Since(start)
		if elapsed != time.Second {
			t.Fatalf("elapsed = %v, want 1s", elapsed)
		}
	})
}

func TestWaitForDelay(t *testing.T) {
	for _, event := range []string{
		"expiry",
		"cancel",
		"shutdown",
	} {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				done := make(chan struct{})
				if !waitForDelay(ctx, done, 0) {
					t.Fatal("active request blocked")
				}

				result := make(chan bool, 1)

				go func() {
					result <- waitForDelay(ctx, done, time.Second)
				}()

				synctest.Wait()
				time.Sleep(time.Second - time.Nanosecond)
				synctest.Wait()

				select {
				case <-result:
					t.Fatal("wait ended early")
				default:
					// The timer still has one nanosecond left.
				}

				switch event {
				case "expiry":
					time.Sleep(time.Nanosecond)

				case "cancel":
					cancel()

				case "shutdown":
					close(done)
				}

				synctest.Wait()
				want := event == "expiry"

				select {
				case got := <-result:
					if got != want {
						t.Fatalf("got %v, want %v", got, want)
					}

				default:
					t.Fatal("wait did not end as expected")
				}

				if waitForDelay(ctx, done, 0) != want {
					t.Fatalf("wrong zero-delay result")
				}
			})
		})
	}
}
