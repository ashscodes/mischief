package mischief

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func BenchmarkJSONDelivery(b *testing.B) {
	srv := NewServer(b)
	srv.Get("/users").ThenJSON(200, []string{"John"})

	result := srv.lookup(routeKey{method: "GET", path: "/users"}).plan.response(1)

	for b.Loop() {
		w := httptest.NewRecorder()
		deliver(w, result)
	}
}

func BenchmarkLookup(b *testing.B) {
	key := routeKey{method: "GET", path: "/users"}
	srv := &Server{routes: map[routeKey]*endpoint{key: {}}}

	for b.Loop() {
		_ = srv.lookup(key)
	}
}

func BenchmarkLoopback(b *testing.B) {
	srv := NewServer(b)
	srv.Get("/users").ThenJSON(200, []string{"John"})

	client := srv.Client()
	client.Timeout = 3 * time.Second

	url := srv.URL() + "/users"

	for b.Loop() {
		resp, err := client.Get(url)
		if err != nil {
			b.Fatal(err)
		}

		_, readErr := io.Copy(io.Discard, resp.Body)
		closeErr := resp.Body.Close()
		if resp.StatusCode != http.StatusOK ||
			readErr != nil ||
			closeErr != nil {
			b.Fatal("incomplete response")
		}
	}
}

func BenchmarkReservation(b *testing.B) {
	var ep endpoint
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			ep.calls.Add(1)
		}
	})

	if ep.calls.Load() != int64(b.N) {
		b.Fatal("lost reservation")
	}
}

func BenchmarkSelection(b *testing.B) {
	plan := scenario{
		failCount:  2,
		failStatus: 503,
		final:      reply{status: 200},
	}

	var n int64
	for b.Loop() {
		n = n%3 + 1
		_ = plan.response(n)
	}
}
