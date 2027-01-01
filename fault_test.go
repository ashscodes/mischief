package mischief

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDisconnectAbort(t *testing.T) {
	defer func() {
		got := recover()
		if got != http.ErrAbortHandler {
			t.Fatal("expected http.ErrAbortHandler")
		}
	}()

	deliver(httptest.NewRecorder(), reply{
		fault: disconnect,
	})
}

func TestFaultSetup(t *testing.T) {
	owner := &setupFailure{TB: t}
	srv := NewServer(owner)
	r := srv.Get("/broken")

	expectSetupFailure(t,
		owner,
		"GET /broken: step 2: response body is unavailable",
		func() {
			r.Sequence(Disconnect(), Truncate(204, []byte(errFixture.Error())))
		})

	if srv.lookup(r.key) != nil || r.finished {
		t.Fatal("partial sequence published")
	}
}

func TestPrepareFaults(t *testing.T) {
	prefix := []byte("abc")
	steps, err := prepareSequence("GET",
		[]Step{
			Disconnect(),
			Truncate(200, prefix),
			Status(204),
		})

	if err != nil {
		t.Fatal(err)
	}

	prefix[0] = 'X'
	plan := scenario{steps: steps}

	got := plan.response(1)
	if got.fault != disconnect || got.status != 0 {
		t.Fatal("disconnect must precede headers")
	}

	got = plan.response(2)
	if got.fault != truncate ||
		got.status != 200 ||
		string(got.body) != "abc" {
		t.Fatal("truncated response changed after setup")
	}

	for _, n := range []int64{3, 4} {
		got := plan.response(n)
		if got.fault != noFault || got.status != 204 {
			t.Fatal("fault carried into recovery")
		}
	}

	for _, tc := range []struct {
		method string
		step   Step
	}{
		{
			method: "HEAD",
			step:   Truncate(200, nil),
		},
		{
			method: "GET",
			step:   Truncate(199, nil),
		},
		{
			method: "GET",
			step:   Truncate(600, nil),
		},
		{
			method: "GET",
			step:   Truncate(204, nil),
		},
		{
			method: "GET",
			step:   Truncate(205, nil),
		},
		{
			method: "GET",
			step:   Truncate(304, nil),
		},
		{
			method: "GET",
			step:   faultStep{},
		},
	} {
		got, err := prepareSequence(tc.method, []Step{Disconnect(), tc.step})
		if got != nil ||
			err == nil ||
			!strings.HasPrefix(err.Error(), "step 2: ") {
			t.Fatal("expected rejection of the entire sequence at step 2")
		}
	}
}
