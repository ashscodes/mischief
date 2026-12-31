package mischief

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

var errFixture = errors.New("SYNTHETIC_SECRET_MARKER")

type badFixture struct{}

func (badFixture) MarshalJSON() ([]byte, error) {
	return nil, errFixture
}

type badXMLFixture struct{}

func (badXMLFixture) MarshalXML(*xml.Encoder, xml.StartElement) error {
	return errFixture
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

func TestHeaderDiagnostic(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	r := srv.Get("/x")

	expectSetupFailure(t,
		owner,
		"GET /x: invalid response header value",
		func() {
			r.ThenResponse(Response{
				Status: 200,
				Headers: http.Header{
					"X-Test": {"SYNTHETIC_MARKER\n"},
				},
			})
		})

	if srv.lookup(r.key) != nil {
		t.Fatal("invalid response was published")
	}
}

func TestInvalidResponse(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	for _, tc := range []struct {
		method string
		status int
		want   string
	}{
		{
			method: "GET",
			status: 0,
			want:   "invalid final status 0",
		},
		{
			method: "GET",
			status: 199,
			want:   "invalid final status 199",
		},
		{
			method: "GET",
			status: 600,
			want:   "invalid final status 600",
		},
		{
			method: "HEAD",
			status: 200,
			want:   "response body is unavailable",
		},
		{
			method: "GET",
			status: 204,
			want:   "response body is unavailable",
		},
		{
			method: "GET",
			status: 205,
			want:   "response body is unavailable",
		},
		{
			method: "GET",
			status: 304,
			want:   "response body is unavailable",
		},
	} {
		r := srv.Handle(tc.method, "/x")
		expectSetupFailure(t, owner, tc.method+" /x: "+tc.want, func() {
			r.ThenResponse(Response{Status: tc.status, Body: []byte("x")})
		})

		if srv.lookup(r.key) != nil {
			t.Fatal("invalid response was published")
		}
	}

	r := srv.Get("/x")
	r.ThenResponse(Response{Status: 204})

	expectSetupFailure(t, owner, "GET /x: route already finished", func() {
		r.ThenResponse(Response{Status: 200})
	})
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
			_, err := encodedReply(200, "application/json", body, json.Marshal)
			if err == nil {
				t.Fatal("expected encoding to fail")
			}

			if name == "custom" && !errors.Is(err, errFixture) {
				t.Fatal("lost the original marshaler error")
			}
		})
	}
}

func TestXMLDiagnostic(t *testing.T) {
	_, err := encodedReply(200, "application/xml", badXMLFixture{}, xml.Marshal)
	if !errors.Is(err, errFixture) {
		t.Fatal("lost the original XML error")
	}

	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	r := srv.Get("/xml")

	expectSetupFailure(t, owner, "GET /xml: cannot encode XML response", func() {
		r.ThenXML(200, badXMLFixture{})
	})

	if srv.lookup(r.key) != nil {
		t.Fatal("failed XML route was published")
	}
}

func TestXMLSetup(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	for _, tc := range []struct {
		method string
		status int
	}{
		{"HEAD", 200},
		{"GET", 204},
		{"GET", 205},
		{"GET", 304},
	} {
		r := srv.Handle(tc.method, "/xml")
		expectSetupFailure(t, owner, tc.method+" /xml: response body is unavailable", func() {
			r.ThenXML(tc.status, badXMLFixture{})
		})
	}

	r := srv.Get("/xml")
	r.ThenStatus(200)

	expectSetupFailure(t, owner, "GET /xml: route already finished", func() {
		r.ThenXML(200, badXMLFixture{})
	})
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
