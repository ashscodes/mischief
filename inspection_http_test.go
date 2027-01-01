package mischief_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestConcurrentInspection(t *testing.T) {
	const total, keep = 32, 16
	srv := mischief.NewServer(t)

	srv.Post("/orders").
		Inspect(mischief.InspectOptions{
			BodyBytes:   32,
			Headers:     []string{"Idempotency-Key"},
			MaxAttempts: keep,
		}).
		ThenStatus(201)

	client := srv.Client()
	client.Timeout = 3 * time.Second

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range total {
		wg.Go(func() {
			<-start
			id := fmt.Sprintf("order-%d", i)
			status, err := sendOrder(client, srv.URL()+"/orders", id, id)
			if err != nil || status != 201 {
				t.Error("POST failed")
			}

			o, ok := srv.Observation("POST", "/orders", 1)
			if ok && (o.BodyReadFailed || o.BodyTruncated) {
				t.Error("incomplete capture")
			}
		})
	}

	close(start)
	wg.Wait()

	if srv.Calls("POST", "/orders") != total {
		t.Fatal("wrong call count")
	}

	used := make(map[int]bool)

	for n := 1; n <= keep; n++ {
		o, ok := srv.Observation("POST", "/orders", n)
		if !ok {
			t.Fatalf("missing attempt %d", n)
		}

		found := false

		for i := range total {
			id := fmt.Sprintf("order-%d", i)
			if o.HeaderMatches("Idempotency-Key", id) &&
				o.BodyMatches([]byte(id)) &&
				!used[i] {
				used[i] = true
				found = true
				break
			}
		}

		if !found {
			t.Fatalf("mixed or repeated attempt %d", n)
		}
	}

	_, ok := srv.Observation("POST", "/orders", keep+1)
	if ok {
		t.Fatal("inspection exceeded cap")
	}
}

func TestInspectionIsolation(t *testing.T) {
	srv := mischief.NewServer(t)
	opts := mischief.InspectOptions{
		BodyBytes:   3,
		MaxAttempts: 1,
	}

	srv.Post("/a").Inspect(opts).FailFirst(1, 503).ThenStatus(201)
	srv.Post("/b").Inspect(opts).ThenStatus(201)
	srv.Post("/plain").ThenStatus(201)

	client := srv.Client()
	client.Timeout = 3 * time.Second

	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{
			path:   "/a?q=1",
			body:   "abc",
			status: 503,
		},
		{
			path:   "/a",
			body:   "xyz",
			status: 201,
		},
		{
			path:   "/b",
			body:   "abcd",
			status: 201,
		},
		{
			path:   "/plain",
			body:   "abc",
			status: 201,
		},
	} {
		got, err := sendOrder(client, srv.URL()+tc.path, "fixture", tc.body)
		if err != nil || got != tc.status {
			t.Fatal("unexpected POST result")
		}
	}

	a, ok := srv.Observation("POST", "/a", 1)
	if !ok ||
		!a.BodyMatches([]byte("abc")) ||
		a.HeaderMatches("Idempotency-Key", "fixture") ||
		srv.Calls("POST", "/a") != 2 {
		t.Fatal("first attempt lost")
	}

	b, ok := srv.Observation("POST", "/b", 1)
	if !ok ||
		!b.BodyTruncated ||
		b.BodyMatches([]byte("abc")) {
		t.Fatal("expected truncated body")
	}

	for _, path := range []string{"/plain", "/missing", "/a?q=1"} {
		_, ok := srv.Observation("POST", path, 1)
		if ok {
			t.Fatal("unexpected observation")
		}
	}

	for _, n := range []int{-1, 0, 2} {
		_, ok := srv.Observation("POST", "/a", n)
		if ok {
			t.Fatal("attempt outside window")
		}
	}

	_, ok = srv.Observation("GET", "/a", 1)
	if ok {
		t.Fatal("wrong method matched")
	}
}

func TestOrderRetry(t *testing.T) {
	const key = "order-1"
	const body = "sku=42"

	for _, tc := range []struct {
		name, key2, body2 string
		sameKey, sameBody bool
	}{
		{
			name:     "stable",
			key2:     key,
			body2:    body,
			sameKey:  true,
			sameBody: true,
		},
		{
			name:     "changed key",
			key2:     "order-2",
			body2:    body,
			sameKey:  false,
			sameBody: true,
		},
		{
			name:     "changed payload",
			key2:     key,
			body2:    "sku=43",
			sameKey:  true,
			sameBody: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mischief.NewServer(t)
			srv.Post("/orders").
				Inspect(mischief.InspectOptions{
					BodyBytes:   64,
					Headers:     []string{"Idempotency-Key"},
					MaxAttempts: 2,
				}).
				Sequence(
					mischief.Status(503),
					mischief.Status(201))

			client := srv.Client()
			client.Timeout = 3 * time.Second

			committed := make(map[string]bool)

			for n := 1; n <= 3; n++ {
				k, b := key, body
				if n > 1 {
					k, b = tc.key2, tc.body2
				}

				status, err := sendOrder(client, srv.URL()+"/orders", k, b)
				if err != nil {
					t.Fatalf("attempt %d failed", n)
				}

				if status == 503 {
					continue
				}

				if status != 201 {
					t.Fatalf("unexpected status %d", status)
				}

				committed[k] = true
				break
			}

			if srv.Calls("POST", "/orders") != 2 || len(committed) != 1 {
				t.Fatal("want two attempts and one fixture commit")
			}

			for n := 1; n <= 2; n++ {
				o, ok := srv.Observation("POST", "/orders", n)
				if !ok ||
					o.BodyReadFailed ||
					o.BodyTruncated ||
					o.HeaderTruncated {
					t.Fatalf("incomplete attempt %d", n)
				}

				wantKey := n == 1 || tc.sameKey
				wantBody := n == 1 || tc.sameBody
				if o.HeaderMatches("Idempotency-Key", key) != wantKey {
					t.Fatalf("attempt %d: unexpected key comparison", n)
				}

				if o.BodyMatches([]byte(body)) != wantBody {
					t.Fatalf("attempt %d: unexpected payload comparison", n)
				}

				if n == 2 &&
					(!o.HeaderMatches("Idempotency-Key", tc.key2) ||
						!o.BodyMatches([]byte(tc.body2))) {
					t.Fatal("retry data missing")
				}
			}
		})
	}
}

func sendOrder(client *http.Client, url, key, body string) (int, error) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return 0, err
	}

	req.Header.Set("Idempotency-Key", key)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, resp.Body.Close()
}
