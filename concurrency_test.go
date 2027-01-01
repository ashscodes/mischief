package mischief_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestConcurrentBudget(t *testing.T) {
	const workers = 100

	srv := mischief.NewServer(t)
	srv.Get("/users").FailFirst(7, 503).ThenStatus(200)
	srv.Get("/health").ThenStatus(204)

	client := srv.Client()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	type result struct {
		err    error
		path   string
		status int
	}

	start := make(chan struct{})
	results := make(chan result, workers+1)

	var wg sync.WaitGroup
	launch := func(path string) {
		wg.Go(func() {
			<-start
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL()+path, nil)
			if err != nil {
				results <- result{
					err:  err,
					path: path,
				}
				return
			}

			resp, err := client.Do(req)
			if err != nil {
				results <- result{
					err:  err,
					path: path,
				}
				return
			}

			resp.Body.Close()
			results <- result{
				err:    nil,
				path:   path,
				status: resp.StatusCode,
			}
		})
	}

	for range workers {
		launch("/users")
	}

	launch("/health")
	close(start)

	go func() {
		wg.Wait()
		close(results)
	}()

	counts := make(map[int]int)
	previous := 0
	for res := range results {
		now := srv.Calls(http.MethodGet, "/users")
		if now < previous {
			t.Errorf("calls decreased from %d to %d", previous, now)
		}

		previous = now
		if res.err != nil {
			t.Errorf("%s: %v", res.path, res.err)
			continue
		}

		if res.path == "/health" {
			if res.status != 204 {
				t.Errorf("health = %d, want 204", res.status)
			}
			continue
		}
		counts[res.status]++
	}

	// All 100 requests share the same seven failures, regardless of arrival
	// order.
	if counts[503] != 7 || counts[200] != 93 {
		t.Errorf("users statuses = %v", counts)
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != workers {
		t.Errorf("users calls = %d", n)
	}

	n = srv.Calls(http.MethodGet, "/health")
	if n != 1 {
		t.Errorf("health calls = %d", n)
	}
}
