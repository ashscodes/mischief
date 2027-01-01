package mischief_test

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

const (
	routeMsg  = "mischief: route must be created using a Server"
	serverMsg = "mischief: server must be created using NewServer"
)

func TestInvalidReceivers(t *testing.T) {
	check := func(name, want string, call func()) {
		t.Run(name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r != want {
					t.Fatalf("panic = %v, want %q", r, want)
				}
			}()
			call()
		})
	}

	for name, srv := range map[string]*mischief.Server{
		"nil":  nil,
		"zero": {},
	} {
		check(name+"/Get", serverMsg, func() { srv.Get("/") })
		check(name+"/Post", serverMsg, func() { srv.Post("/") })
		check(name+"/Handle", serverMsg, func() { srv.Handle("PUT", "/") })
		check(name+"/Observation", serverMsg, func() { srv.Observation("GET", "/", 1) })
		check(name+"/Calls", serverMsg, func() { srv.Calls("GET", "/") })
		check(name+"/Client", serverMsg, func() { srv.Client() })
		check(name+"/URL", serverMsg, func() { srv.URL() })
		check(name+"/Delete", serverMsg, func() { srv.Delete("/") })
		check(name+"/Put", serverMsg, func() { srv.Put("/") })
	}

	for name, r := range map[string]*mischief.Route{
		"nil":  nil,
		"zero": {},
	} {
		check(name+"/FailFirst", routeMsg, func() { r.FailFirst(1, 503) })
		check(name+"/ThenJSON", routeMsg, func() { r.ThenJSON(200, nil) })
		check(name+"/ThenXML", routeMsg, func() { r.ThenXML(200, nil) })
		check(name+"/ThenResponse", routeMsg, func() {
			r.ThenResponse(mischief.Response{Status: 200})
		})
		check(name+"/ThenStatus", routeMsg, func() { r.ThenStatus(200) })
		check(name+"/Inspect", routeMsg, func() { r.Inspect(mischief.InspectOptions{}) })
		check(name+"/Delay", routeMsg, func() { r.Delay(0) })
		check(name+"/Sequence", routeMsg, func() { r.Sequence(mischief.Status(200)) })
	}
}

func TestMissing(t *testing.T) {
	s := mischief.NewServer(t)

	checkGET(t, s, "/missing", 404, "", "")
	got := s.Calls(http.MethodGet, "/missing")
	if got != 0 {
		t.Fatalf("missing route recorded %d calls", got)
	}
}

func TestRouteSnapshot(t *testing.T) {
	srv := mischief.NewServer(t)

	users := []string{"John"}
	srv.Get("/users").FailFirst(1, 503).ThenJSON(200, users)
	srv.Get("/health").ThenStatus(204)
	srv.Post("/users").ThenStatus(201)
	srv.Get("/unfinished")
	users[0] = "Changed"

	for _, testCase := range []struct {
		body        string
		contentType string
		path        string
		status      int
	}{
		{
			body:        "",
			contentType: "",
			path:        "/unfinished",
			status:      404,
		},
		{
			body:        "",
			contentType: "",
			path:        "/users/",
			status:      404,
		},
		{
			body:        "",
			contentType: "",
			path:        "/users?limit=1",
			status:      503,
		},
		{
			body:        "",
			contentType: "",
			path:        "/health",
			status:      204,
		},
		{
			body:        `["John"]`,
			contentType: "application/json",
			path:        "/users",
			status:      200,
		},
		{
			body:        `["John"]`,
			contentType: "application/json",
			path:        "/users",
			status:      200,
		},
	} {
		checkGET(t,
			srv,
			testCase.path,
			testCase.status,
			testCase.body,
			testCase.contentType)
	}

	got := srv.Calls(http.MethodGet, "/users")
	if got != 3 {
		t.Fatalf("GET /users calls = %d, want 3", got)
	}

	got = srv.Calls(http.MethodPost, "/users")
	if got != 0 {
		t.Fatalf("POST /users calls = %d, want 0", got)
	}
}

func checkGET(t *testing.T, s *mischief.Server, path string, status int, body, contentType string) {
	t.Helper()
	client := s.Client()
	client.Timeout = 2 * time.Second

	resp, err := client.Get(s.URL() + path)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	contentTypeHeader := resp.Header.Get("Content-Type")
	if resp.StatusCode != status ||
		string(data) != body ||
		contentTypeHeader != contentType {
		t.Fatalf("GET %s got %d %q %q, want %d %q %q",
			path,
			resp.StatusCode,
			data,
			contentTypeHeader,
			status,
			body,
			contentType)
	}
}
