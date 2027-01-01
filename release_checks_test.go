package mischief

import (
	"io"
	"net/http/httptest"
	"testing"
)

type closedWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *closedWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, io.ErrClosedPipe
}

func TestFailedResponseWrite(t *testing.T) {
	srv := NewServer(t)
	srv.Get("/users").ThenJSON(200, []string{"John"})

	w := &closedWriter{ResponseRecorder: httptest.NewRecorder()}

	srv.serveHTTP(w, httptest.NewRequest("GET", "/users", nil))
	if w.writes != 1 || srv.Calls("GET", "/users") != 1 {
		t.Fatal("expected one write and one matched request")
	}
}

func TestInvalidRoutePath(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)

	expectSetupFailure(t,
		owner,
		"use an absolute path without query or fragment",
		func() {
			srv.Get("relative")
		})
}

func TestNewServerNil(t *testing.T) {
	defer func() {
		if recover() != "mischief: NewServer requires a non-nil testing.TB" {
			t.Fatal("expected a descriptive nil owner panic")
		}
	}()
	NewServer(nil)
}
