package mischief_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestConcurrentSequence(t *testing.T) {
	const workers = 100
	srv := mischief.NewServer(t)

	srv.Get("/shared").Sequence(
		mischief.Status(429),
		mischief.Status(503),
		mischief.Status(200))

	client := srv.Client()
	client.Timeout = 5 * time.Second

	url := srv.URL() + "/shared"

	start := make(chan struct{})
	results := make(chan int, workers)
	var wg sync.WaitGroup

	for range workers {
		wg.Go(func() {
			<-start
			resp, err := client.Get(url)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			results <- resp.StatusCode
		})
	}

	close(start)
	wg.Wait()
	close(results)

	counts := make(map[int]int)
	for status := range results {
		counts[status]++
	}

	if counts[429] != 1 ||
		counts[503] != 1 ||
		counts[200] != workers-2 {
		t.Fatalf("unexpected status totals: %v", counts)
	}

	n := srv.Calls(http.MethodGet, "/shared")
	if n != workers {
		t.Fatalf("calls = %d, want %d", n, workers)
	}
}

func TestSequenceFormats(t *testing.T) {
	srv := mischief.NewServer(t)
	j, x := new(countedJSON), new(countedXML)

	srv.Get("/state").Sequence(
		mischief.JSON(200, j),
		mischief.XML(200, x))

	if j.calls.Load() != 1 || x.calls.Load() != 1 {
		t.Fatal("expected both encoders to run during setup")
	}

	checkGET(t, srv, "/state", 200, `{"ok":true}`, "application/json")

	for range 2 {
		checkGET(t, srv, "/state", 200, "<state>ready</state>", "application/xml")
	}

	if j.calls.Load() != 1 || x.calls.Load() != 1 {
		t.Fatal("encoded again during delivery")
	}
}

func TestSequenceRecovery(t *testing.T) {
	srv := mischief.NewServer(t)

	headers := http.Header{"Retry-After": {"5"}}
	body := []byte("slow down")
	users := []string{"John"}

	steps := []mischief.Step{
		mischief.Response{
			Body:    body,
			Headers: headers,
			Status:  429,
		},
		mischief.Status(503),
		mischief.JSON(200, users),
	}

	srv.Get("/users").Sequence(steps...)

	headers.Set("Retry-After", "99")
	body[0] = 'X'
	users[0] = "Changed"
	steps[1] = mischief.Status(404)

	client := srv.Client()
	client.Timeout = 2 * time.Second

	for i, want := range []struct {
		status      int
		retry, body string
	}{
		{
			status: 429,
			retry:  "5",
			body:   "slow down",
		},
		{
			status: 503,
			retry:  "",
			body:   "",
		},
		{
			status: 200,
			retry:  "",
			body:   `["John"]`,
		},
		{
			status: 200,
			retry:  "",
			body:   `["John"]`,
		},
	} {
		status, h, b := readReply(t, client, srv.URL()+"/users")
		if status != want.status ||
			h.Get("Retry-After") != want.retry ||
			string(b) != want.body {
			t.Fatalf("attempt %d: unexpected response (status %d)", i+1, status)
		}

		if i >= 2 && h.Get("Content-Type") != "application/json" {
			t.Fatal("missing JSON content type")
		}
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != 4 {
		t.Fatalf("calls = %d, want 4", n)
	}
}

func TestSequenceSingleStep(t *testing.T) {
	srv := mischief.NewServer(t)
	step := &mischief.Response{
		Status: 503,
	}

	srv.Get("/down").Sequence(step)

	step.Status = 200

	for range 3 {
		checkGET(t, srv, "/down", 503, "", "")
	}
}
