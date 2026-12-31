package mischief_test

import (
	"encoding/xml"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ashscodes/mischief"
)

type countedXML struct {
	calls atomic.Int64
}

func (v *countedXML) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	v.calls.Add(1)
	return e.EncodeElement("ready", xml.StartElement{Name: xml.Name{Local: "state"}})
}

type xmlUser struct {
	XMLName xml.Name `xml:"user"`
	ID      int      `xml:"id,attr"`
	Name    string   `xml:"name"`
}

func TestMalformedXML(t *testing.T) {
	srv := mischief.NewServer(t)

	srv.Get("/broken").ThenResponse(mischief.Response{
		Body: []byte("<user>"),
		Headers: http.Header{
			"Content-Type": {"application/xml"},
		},
		Status: 200,
	})

	client := srv.Client()
	client.Timeout = 2 * time.Second

	status, h, body := readReply(t, client, srv.URL()+"/broken")

	if status != 200 ||
		h.Get("Content-Type") != "application/xml" ||
		string(body) != "<user>" {
		t.Fatal("expected the original malformed XML")
	}

	var user xmlUser
	if err := xml.Unmarshal(body, &user); err == nil {
		t.Fatal("expected an XML decoding error")
	}
}

func TestXMLMarshalOnce(t *testing.T) {
	srv := mischief.NewServer(t)
	v := new(countedXML)

	srv.Get("/state").ThenXML(200, v)
	if v.calls.Load() != 1 {
		t.Fatal("expected one XML encoding at setup")
	}

	for range 3 {
		checkGET(t, srv, "/state", 200, "<state>ready</state>", "application/xml")
	}

	n := v.calls.Load()
	if n != 1 {
		t.Fatalf("XML encodings = %d, want 1", n)
	}
}

func TestXMLResponse(t *testing.T) {
	srv := mischief.NewServer(t)

	user := &xmlUser{
		ID:   42,
		Name: "John & Jo",
	}

	srv.Get("/users/42").
		FailFirst(1, 503).
		ThenXML(200, user)

	user.Name = "Changed"

	checkGET(t, srv, "/users/42", 503, "", "")

	client := srv.Client()
	client.Timeout = 2 * time.Second

	for range 2 {
		status, h, body := readReply(t, client, srv.URL()+"/users/42")
		if status != 200 || h.Get("Content-Type") != "application/xml" {
			t.Fatal("expected HTTP 200 with XML")
		}

		var got xmlUser
		err := xml.Unmarshal(body, &got)
		if err != nil {
			t.Fatal(err)
		}

		if got.ID != 42 || got.Name != "John & Jo" {
			t.Fatal("unexpected XML snapshot")
		}
	}

	n := srv.Calls(http.MethodGet, "/users/42")
	if n != 3 {
		t.Fatalf("calls = %d, want 3", n)
	}
}
