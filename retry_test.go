package mischief_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestOutage(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").
		FailFirst(2, 503).
		ThenJSON(200, []string{"John"})

	client := srv.Client()
	client.Timeout = 2 * time.Second

	for i, want := range []int{503, 503, 200, 200} {
		resp, err := client.Get(srv.URL() + "/users")
		if err != nil {
			t.Fatal(err)
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}

		t.Logf("attempt %d got %d %q", i+1, resp.StatusCode, body)

		expected := ""
		if want == 200 {
			expected = `["John"]`
		}

		if resp.StatusCode != want || string(body) != expected {
			t.Fatalf("attempt %d got %d %q, want %d %q",
				i+1, resp.StatusCode, body, want, expected)
		}
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != 4 {
		t.Fatalf("calls = %d, want 4", n)
	}
}

func TestUsersExhaustBudget(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").
		FailFirst(2, 503).
		ThenJSON(200, []string{"John"})

	client := srv.Client()
	client.Timeout = 2 * time.Second
	got, err := fetchUsers(client, srv.URL()+"/users", 2)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if err.Error() != "attempt 2 returned HTTP 503" {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(got) != 0 {
		t.Fatalf("expected no users, got %q", got)
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != 2 {
		t.Fatalf("attempts = %d, want 2", n)
	}
}

func TestUsersRecover(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/users").
		FailFirst(2, 503).
		ThenJSON(200, []string{"John"})

	client := srv.Client()
	client.Timeout = 2 * time.Second
	got, err := fetchUsers(client, srv.URL()+"/users", 3)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, []string{"John"}) {
		t.Fatalf("users = %q, want [John]", got)
	}

	n := srv.Calls(http.MethodGet, "/users")
	if n != 3 {
		t.Fatalf("attempts = %d, want 3", n)
	}
}

func fetchUsers(client *http.Client, url string, attempts int) ([]string, error) {
	if attempts < 1 {
		return nil, errors.New("at least one attempt is required")
	}

	for i := 1; ; i++ {
		resp, err := client.Get(url)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode == http.StatusOK {
			var users []string
			err := json.NewDecoder(resp.Body).Decode(&users)
			resp.Body.Close()
			return users, err
		}
		resp.Body.Close()

		if resp.StatusCode != http.StatusServiceUnavailable || i == attempts {
			return nil, fmt.Errorf("attempt %d returned HTTP %d", i, resp.StatusCode)
		}
	}
}
