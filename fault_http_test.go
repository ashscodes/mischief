package mischief_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

func TestFaultClosesConnection(t *testing.T) {
	srv := mischief.NewServer(t)

	srv.Get("/drop").Sequence(mischief.Disconnect())
	srv.Get("/short").Sequence(mischief.Truncate(200, []byte("abc")))

	u, err := url.Parse(srv.URL())
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/drop", "/short"} {
		t.Run(strings.TrimPrefix(path, "/"), func(t *testing.T) {
			conn, err := net.DialTimeout("tcp", u.Host, 3*time.Second)
			if err != nil {
				t.Fatal(err)
			}

			defer conn.Close()

			err = conn.SetDeadline(time.Now().Add(3 * time.Second))
			if err != nil {
				t.Fatal(err)
			}

			// HTTP/1.1 defaults to keep-alive. Let the server initiate closure.
			_, err = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: "+u.Host+"\r\n\r\n")
			if err != nil {
				t.Fatal(err)
			}

			wire, err := io.ReadAll(conn)
			if err != nil {
				t.Fatalf("expected connection EOF: %v", err)
			}

			if path == "/drop" && len(wire) != 0 {
				t.Fatal("unexpected bytes before disconnect")
			}

			if path == "/short" && !bytes.HasSuffix(wire, []byte("\r\n\r\nabc")) {
				t.Fatal("missing response prefix")
			}

			if srv.Calls("GET", path) != 1 {
				t.Fatal("wrong attempt count")
			}
		})
	}
}

func TestFaultRecovery(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/feed").Sequence(
		mischief.Disconnect(),
		mischief.Truncate(200, []byte("abc")),
		mischief.Status(204),
	)

	client := faultClient(t)

	url := srv.URL() + "/feed"

	resp, err := client.Get(url)
	if resp != nil {
		resp.Body.Close()
		t.Fatal("disconnect returned headers")
	}

	if err == nil ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		t.Fatal("expected a transport failure before headers")
	}

	got := srv.Calls("GET", "/feed")
	if got != 1 {
		t.Fatalf("first request used %d attempts", got)
	}

	resp, err = client.Get(url)
	if err != nil {
		t.Fatal("expected response headers before truncation")
	}

	data, readErr := io.ReadAll(resp.Body)

	resp.Body.Close()

	if resp.Proto != "HTTP/1.1" ||
		resp.StatusCode != 200 ||
		resp.ContentLength != 4 {
		t.Fatal("incorrect response metadata")
	}

	if string(data) != "abc" || !errors.Is(readErr, io.ErrUnexpectedEOF) {
		t.Fatal("expected three bytes and unexpected EOF")
	}

	for _, n := range []int{3, 4} {
		resp, err = client.Get(url)
		if err != nil {
			t.Fatal("recovery failed")
		}

		resp.Body.Close()

		if resp.StatusCode != 204 || srv.Calls("GET", "/feed") != n {
			t.Fatalf("incorrect recovery at attempt %d", n)
		}
	}
}

func TestRepeatedTruncation(t *testing.T) {
	srv := mischief.NewServer(t)
	srv.Get("/empty").Sequence(mischief.Truncate(200, nil))

	client := faultClient(t)

	for range 2 {
		resp, err := client.Get(srv.URL() + "/empty")
		if err != nil {
			t.Fatal("missing headers")
		}

		data, err := io.ReadAll(resp.Body)

		resp.Body.Close()

		if resp.ContentLength != 1 ||
			len(data) != 0 ||
			!errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal("expected an empty prefix and a missing byte")
		}
	}

	if srv.Calls("GET", "/empty") != 2 {
		t.Fatal("wrong attempt count")
	}
}

// Use a private connection pool so one Do cannot replay a request on a
// previously used connection. Leave the server's shared transport alone.
func faultClient(t *testing.T) *http.Client {
	t.Helper()
	tr := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{
		Timeout:   3 * time.Second,
		Transport: tr,
	}
}
