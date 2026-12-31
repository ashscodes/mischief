package mischief

import (
	"errors"
	"fmt"
	"testing"
)


var errFixture = errors.New("SYNTHETIC_SECRET_MARKER")

type badFixture struct{}

func (badFixture) MarshalJSON() ([]byte, error) {
	return nil, errFixture
}

type setupFailure struct {
	testing.TB
	message string
}

func (f *setupFailure) Fatalf(format string, args ...any) {
	f.message = fmt.Sprintf(format, args...)
	panic(f)
}

func TestCompletedRoute(t *testing.T) {
	const want = "GET /done: route already finished"

	owner := &setupFailure{TB: t}
	route := NewServer(owner).Get("/done")
	route.ThenStatus(200)

	expectSetupFailure(t, owner, want, func() { route.FailFirst(1, 503) })
	expectSetupFailure(t, owner, want, func() { route.ThenJSON(200, nil) })
}

func TestJSONDiagnostic(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	route := srv.Get("/x")

	expectSetupFailure(t, owner, "GET /x: cannot encode JSON response", func() {
		route.ThenJSON(200, badFixture{})
	})

	if srv.lookup(route.key) != nil {
		t.Fatal("failed route was registered")
	}
}

func TestJSONEncodingErrors(t *testing.T) {
	cycle := map[string]any{}
	cycle["self"] = cycle

	for name, body := range map[string]any{
		"unsupported": make(chan int),
		"cyclic":      cycle,
		"custom":      badFixture{},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := jsonReply(200, body)
			if err == nil {
				t.Fatal("expected encoding to fail")
			}

			if name == "custom" && !errors.Is(err, errFixture) {
				t.Fatal("lost the original marshaler error")
			}
		})
	}
}

func expectSetupFailure(t *testing.T, owner *setupFailure, want string, call func()) {
	t.Helper()
	owner.message = ""

	defer func() {
		r := recover()
		if r != owner {
			t.Fatalf("expected Fatalf, recovered %T", r)
		}

		if owner.message != want {
			t.Fatal("unexpected setup diagnostic, contents withheld")
		}
	}()
	call()
}
