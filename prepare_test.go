package mischief

import (
	"bytes"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestDuplicateHeaderNames(t *testing.T) {
	_, err := prepareHeaders(map[string][]string{
		"X-Tag": {"first"},
		"x-tag": {"second"},
	})

	if err == nil {
		t.Fatal("accepted two spellings of the same header")
	}
}

func TestExplicitContentType(t *testing.T) {
	h, err := prepareHeaders(map[string][]string{
		"content-type": {"application/xml"},
	})

	if err != nil {
		t.Fatal(err)
	}

	if h.Get("Content-Type") != "application/xml" {
		t.Fatal("lost explicit media type")
	}
}

func TestInvalidHeaders(t *testing.T) {
	const marker = "SYNTHETIC_MARKER"

	for label, h := range map[string]http.Header{
		"empty name":      {"": {"x"}},
		"space":           {"Bad Name": {"x"}},
		"colon":           {"Bad:Name": {"x"}},
		"unicode":         {"Café": {"x"}},
		"carriage return": {"X-Test": {marker + "\r"}},
		"line feed":       {"X-Test": {"ok", marker + "\n"}},
		"nul":             {"X-Test": {"\x00"}},
		"delete":          {"X-Test": {"\x7f"}},
	} {
		_, err := prepareHeaders(h)
		if err == nil {
			t.Errorf("%s: accepted invalid header", label)
			continue
		}

		if strings.Contains(err.Error(), marker) {
			t.Errorf("%s: leaked header value", label)
		}
	}

	_, err := prepareHeaders(http.Header{
		"X-Test": {"a\tb", ""},
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestReservedHeaders(t *testing.T) {
	for _, name := range []string{
		"content-length",
		"Transfer-Encoding",
		"CONNECTION",
		"Trailer",
		"Upgrade",
	} {
		_, err := prepareHeaders(http.Header{name: {"1"}})
		if err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestResponseSnapshot(t *testing.T) {
	// Start with a lowercase name to check that prepareResponse changes it to
	//  X-Tag.
	raw := map[string][]string{
		"x-tag": {"a", "b"},
	}

	input := Response{
		Status:  429,
		Headers: raw,
		Body:    []byte{0x00, 0xff, 0x01},
	}

	got, err := prepareResponse(http.MethodGet, input)
	if err != nil {
		t.Fatal(err)
	}

	raw["x-tag"][0] = "changed"
	delete(raw, "x-tag")
	input.Body[1] = 0

	if got.status != 429 ||
		!slices.Equal(got.headers.Values("X-Tag"), []string{"a", "b"}) {
		t.Fatal("snapshot lost its status or repeated headers")
	}

	if !bytes.Equal(got.body, []byte{0x00, 0xff, 0x01}) {
		t.Fatal("snapshot shares the caller's body")
	}
}
