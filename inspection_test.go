package mischief

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
)

func TestInspectionBody(t *testing.T) {
	var truncated Observation
	r := strings.NewReader("abcde")
	truncated.readBody(r, 3)
	if !truncated.BodyTruncated ||
		truncated.BodyMatches([]byte("abc")) ||
		r.Len() != 1 {
		t.Fatal("expected four bytes read and no prefix match")
	}

	for _, body := range []string{"", "abc"} {
		var exact Observation
		exact.readBody(strings.NewReader(body), 3)
		if !exact.BodyMatches([]byte(body)) {
			t.Fatal("expected a complete body")
		}
	}

	var failed Observation
	failed.readBody(iotest.ErrReader(errFixture), 3)
	if !failed.BodyReadFailed || failed.BodyMatches(nil) {
		t.Fatal("read error matched")
	}
}

func TestInspectionHeaders(t *testing.T) {
	names := []string{"x-key", "X-Large", "X-Multi", "X-Missing"}
	in, err := newInspector(InspectOptions{
		Headers:     names,
		MaxAttempts: 2,
	})

	if err != nil {
		t.Fatal(err)
	}

	names[0] = "X-Other"
	r := httptest.NewRequest("POST", "/", nil)
	marker := errFixture.Error()

	r.Header.Set("X-Key", marker)
	r.Header.Set("X-Other", marker)
	r.Header.Set("X-Large", strings.Repeat("x", 1025))
	r.Header.Add("X-Multi", "a")
	r.Header.Add("X-Multi", "b")

	in.capture(httptest.NewRecorder(), r, 2)
	r.Header.Set("X-Key", "changed")
	in.capture(httptest.NewRecorder(), r, 1)

	o, ok := in.get(2)
	if !ok ||
		!o.HeaderMatches("X-KEY", marker) ||
		!o.HeaderTruncated ||
		o.HeaderMatches("X-Other", marker) ||
		o.HeaderMatches("X-Missing", "") ||
		o.HeaderMatches("X-Multi", "a") ||
		o.BodyMatches(nil) ||
		len(o.headers) != 1 {
		t.Fatal("unexpected header snapshot")
	}

	if strings.Contains(fmt.Sprintf("%v %+v %#v", o, o, o), marker) {
		t.Fatal("observation leaked a value")
	}
}

func TestInspectionLimits(t *testing.T) {
	for name, opts := range map[string]InspectOptions{
		"zero":      {BodyBytes: 1},
		"too many":  {MaxAttempts: 65, BodyBytes: 1},
		"empty":     {MaxAttempts: 1},
		"negative":  {MaxAttempts: 1, BodyBytes: -1},
		"large":     {MaxAttempts: 1, BodyBytes: 65537},
		"duplicate": {MaxAttempts: 1, Headers: []string{"X-Key", "x-key"}},
		"host":      {MaxAttempts: 1, Headers: []string{"Host"}},
		"long":      {MaxAttempts: 1, Headers: []string{strings.Repeat("x", 129)}},
		"count":     {MaxAttempts: 1, Headers: make([]string, 9)},
	} {
		_, err := newInspector(opts)
		if err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	_, err := newInspector(InspectOptions{MaxAttempts: 64, BodyBytes: 65536})
	if err != nil {
		t.Fatal(err)
	}
}
