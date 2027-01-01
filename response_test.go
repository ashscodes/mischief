package mischief

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLostOrderResponse(t *testing.T) {
	const key = "order-1"
	const body = "sku=42"
	srv := NewServer(t)

	srv.Post("/orders").
		Inspect(InspectOptions{
			BodyBytes:   64,
			Headers:     []string{"Idempotency-Key"},
			MaxAttempts: 2,
		}).
		Sequence(
			Disconnect(),
			Status(201))

	// The test service records orders so we can count orders separately from
	// requests.
	var mu sync.Mutex
	seen := make(map[string]bool)
	commits, replays := 0, 0
	orders := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := r.Header.Get("Idempotency-Key")
		if r.Method != "POST" ||
			r.URL.Path != "/orders" ||
			k == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		mu.Lock()
		if seen[k] {
			replays++
		} else {
			seen[k] = true
			commits++
		}
		mu.Unlock()

		// The service has saved the order before Mischief drops the first
		// reply.
		srv.serveHTTP(w, r)
	}))

	t.Cleanup(orders.Close)

	tr := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(tr.CloseIdleConnections)

	client := &http.Client{Transport: tr, Timeout: 3 * time.Second}

	post := func() (*http.Response, error) {
		req, err := http.NewRequest("POST", orders.URL+"/orders", strings.NewReader(body))
		if err != nil {
			t.Fatal("could not build order")
		}

		req.Header.Set("Idempotency-Key", key)
		return client.Do(req)
	}

	resp, err := post()
	if resp != nil {
		resp.Body.Close()
		t.Fatal("first attempt unexpectedly received headers")
	}

	if err == nil ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		t.Fatal("expected a lost response")
	}

	mu.Lock()
	committed := commits == 1 && seen[key] && replays == 0
	mu.Unlock()

	if !committed || srv.Calls("POST", "/orders") != 1 {
		t.Fatal("first attempt must commit before retry")
	}

	resp, err = post()
	if err != nil {
		t.Fatal("retry failed")
	}

	_, readErr := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if readErr != nil || resp.StatusCode != 201 {
		t.Fatal("expected complete retry response")
	}

	mu.Lock()
	deduplicated := commits == 1 && replays == 1 && len(seen) == 1
	mu.Unlock()

	if !deduplicated || srv.Calls("POST", "/orders") != 2 {
		t.Fatal("want two attempts, one commit and one replay")
	}

	for n := 1; n <= 2; n++ {
		o, ok := srv.Observation("POST", "/orders", n)
		if !ok ||
			!o.HeaderMatches("Idempotency-Key", key) ||
			!o.BodyMatches([]byte(body)) {
			t.Fatalf("attempt %d changed or lost order data", n)
		}
	}
}

func TestResponse(t *testing.T) {
	for _, tc := range []struct {
		attempt  int64
		failures int
		want     int
	}{
		{
			attempt:  1,
			failures: 0,
			want:     200,
		},
		{
			attempt:  1,
			failures: 1,
			want:     503,
		},
		{
			attempt:  2,
			failures: 0,
			want:     200,
		},
		{
			attempt:  2,
			failures: 2,
			want:     503,
		},
		{
			attempt:  3,
			failures: 2,
			want:     200,
		},
		{
			attempt:  100,
			failures: 2,
			want:     200,
		},
	} {
		s := scenario{
			failCount:  tc.failures,
			failStatus: 503,
			final:      reply{status: 200},
		}

		got := s.response(tc.attempt).status
		if got != tc.want {
			t.Errorf("failures=%d attempt=%d got=%d, want=%d",
				tc.failures,
				tc.attempt,
				got,
				tc.want)
		}
	}
}

func TestSequenceSelection(t *testing.T) {
	plan := scenario{steps: []reply{
		{status: 429},
		{status: 503},
		{status: 200},
	}}

	for _, tc := range []struct {
		attempt int64
		want    int
	}{
		{attempt: 1, want: 429},
		{attempt: 2, want: 503},
		{attempt: 3, want: 200},
		{attempt: 4, want: 200},
		{attempt: 1 << 40, want: 200},
	} {
		got := plan.response(tc.attempt).status
		if got != tc.want {
			t.Errorf("attempt %d = %d, want %d", tc.attempt, got, tc.want)
		}
	}
}
