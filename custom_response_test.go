package mischief_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

type countedJSON struct {
	calls atomic.Int64
}

func (v *countedJSON) MarshalJSON() ([]byte, error) {
	v.calls.Add(1)
	return []byte(`{"ok":true}`), nil
}

func TestBinaryResponse(t *testing.T) {
	srv := mischief.NewServer(t)
	data := []byte{0, 255, 10, 128}

	srv.Get("/blob").
		Delay(time.Millisecond).
		ThenResponse(mischief.Response{
			Status:  200,
			Headers: http.Header{"Content-Type": {"application/octet-stream"}},
			Body:    data,
		})

	checkGET(t, srv, "/blob", 200, string(data), "application/octet-stream")
}

func TestConcurrentResponse(t *testing.T) {
	const workers = 32

	srv := mischief.NewServer(t)

	srv.Get("/shared").ThenResponse(mischief.Response{
		Status:  200,
		Headers: http.Header{"X-Tag": {"one", "two"}},
		Body:    []byte{0, 255, 42},
	})

	client := srv.Client()
	client.Timeout = 5 * time.Second

	url := srv.URL() + "/shared"

	start := make(chan struct{})

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			<-start
			resp, err := client.Get(url)
			if err != nil {
				t.Error(err)
				return
			}

			defer resp.Body.Close()

			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Error(err)
				return
			}

			if resp.StatusCode != 200 ||
				!slices.Equal(resp.Header.Values("X-Tag"), []string{"one", "two"}) ||
				!bytes.Equal(b, []byte{0, 255, 42}) {
				t.Error("unexpected response snapshot")
			}
		})
	}

	close(start)
	wg.Wait()

	n := srv.Calls(http.MethodGet, "/shared")
	if n != workers {
		t.Fatalf("calls = %d, want %d", n, workers)
	}
}

func TestEmptyResponse(t *testing.T) {
	srv := mischief.NewServer(t)

	srv.Get("/nil").ThenResponse(mischief.Response{
		Status: 200,
	})

	srv.Get("/empty").ThenResponse(mischief.Response{
		Body:   []byte{},
		Status: 204,
	})

	checkGET(t, srv, "/nil", 200, "", "")
	checkGET(t, srv, "/empty", 204, "", "")
}

func TestHeadResponse(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Handle(http.MethodHead, "/file").ThenResponse(mischief.Response{
		Headers: http.Header{
			"X-Version": {"42"},
		},
		Status: 200,
	})

	client := srv.Client()
	client.Timeout = 2 * time.Second

	resp, err := client.Head(srv.URL() + "/file")
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != 200 ||
		resp.Header.Get("X-Version") != "42" ||
		len(body) != 0 {
		t.Fatal("expected a header-only HEAD response")
	}
}

func TestJSONMarshalOnce(t *testing.T) {
	srv := mischief.NewServer(t)
	v := new(countedJSON)

	srv.Get("/json").ThenJSON(200, v)

	if v.calls.Load() != 1 {
		t.Fatal("expected one encoding at setup")
	}

	for range 3 {
		checkGET(t, srv, "/json", 200, `{"ok":true}`, "application/json")
	}

	n := v.calls.Load()
	if n != 1 {
		t.Fatalf("encodings = %d, want 1", n)
	}
}

func TestJSONNull(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/json").ThenJSON(200, nil)
	checkGET(t, srv, "/json", 200, "null", "application/json")
}

func TestMalformedJSON(t *testing.T) {
	srv := mischief.NewServer(t)
	broken := []byte(`{"users":`)

	srv.Get("/users").ThenResponse(mischief.Response{
		Status:  http.StatusOK,
		Headers: http.Header{"Content-Type": {"application/json"}},
		Body:    broken,
	})

	client := srv.Client()
	client.Timeout = 2 * time.Second

	status, h, body := readReply(t, client, srv.URL()+"/users")

	if status != 200 ||
		h.Get("Content-Type") != "application/json" ||
		!bytes.Equal(body, broken) {
		t.Fatal("expected the original malformed JSON with HTTP 200")
	}

	var users any
	err := json.Unmarshal(body, &users)
	if err == nil {
		t.Fatal("expected a JSON decoding error")
	}
}

func TestRateLimit(t *testing.T) {
	srv := mischief.NewServer(t)
	headers := http.Header{
		"Retry-After":  {"5"},
		"Content-Type": {"text/plain"},
		"X-Tag":        {"first", "second"},
	}

	body := []byte("try again later")

	srv.Get("/limited").
		FailFirst(1, 503).
		ThenResponse(mischief.Response{
			Status:  http.StatusTooManyRequests,
			Headers: headers,
			Body:    body,
		})

	headers.Set("Retry-After", "99")
	headers["X-Tag"][0] = "changed"
	body[0] = 'X'

	client := srv.Client()
	client.Timeout = 2 * time.Second

	status, h, b := readReply(t, client, srv.URL()+"/limited")
	if status != 503 || len(b) != 0 {
		t.Fatalf("first response = %d with %d bytes", status, len(b))
	}

	for _, name := range []string{"Retry-After", "Content-Type", "X-Tag"} {
		if len(h.Values(name)) != 0 {
			t.Fatalf("503 inherited %s", name)
		}
	}

	for attempt := 2; attempt <= 3; attempt++ {
		status, h, b := readReply(t, client, srv.URL()+"/limited")
		if status != 429 ||
			h.Get("Retry-After") != "5" ||
			h.Get("Content-Type") != "text/plain" {
			t.Fatalf("attempt %d: expected 429 with original headers", attempt)
		}

		if !slices.Equal(h.Values("X-Tag"), []string{"first", "second"}) {
			t.Fatalf("attempt %d: repeated headers changed", attempt)
		}

		if string(b) != "try again later" {
			t.Fatalf("attempt %d: body changed", attempt)
		}
	}

	n := srv.Calls(http.MethodGet, "/limited")
	if n != 3 {
		t.Fatalf("calls = %d, want 3", n)
	}
}

func TestResponseIsolation(t *testing.T) {
	srv := mischief.NewServer(t)
	input := mischief.Response{
		Body: []byte("1"),
		Headers: http.Header{
			"X-Version": {"1"},
		},
		Status: 200,
	}

	srv.Get("/a").ThenResponse(input)
	input.Headers.Set("X-Version", "2")
	input.Body[0] = '2'

	srv.Get("/b").ThenResponse(input)
	input.Headers.Set("X-Version", "3")
	input.Body[0] = '3'

	client := srv.Client()
	client.Timeout = 2 * time.Second
	for path, want := range map[string]string{
		"/a": "1",
		"/b": "2",
	} {
		status, h, b := readReply(t, client, srv.URL()+path)
		if status != 200 ||
			h.Get("X-Version") != want ||
			string(b) != want {
			t.Errorf("%s lost its snapshot", path)
		}
	}
}

func readReply(t *testing.T, client *http.Client, url string) (int, http.Header, []byte) {
	t.Helper()

	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}
