# Response

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Response` describes the reply you want the client to receive. You can use it for every request with [Route.ThenResponse](route.md#repeating-responses) or for a single [Step](step.md) in a sequence.

```go
type Response struct {
	Body    []byte
	Headers http.Header
	Status  int
}

func Status(status int) Response
```

| Field | What it means |
| --- | --- |
| `Body` | The contents of the reply. You can send text, an image or any other bytes. Leave it empty for HEAD requests and statuses 204, 205 and 304. |
| `Headers` | Optional details about the reply, such as its format or how long to wait before trying again. |
| `Status` | The result of the request. Choose a code from 200 to 599, such as 200 for success. This field is required. |

If you only need a status code, `mischief.Status(204)` builds a reply with an empty body and no custom headers.

## Custom headers and raw bodies

Imagine a service that keeps refusing requests because the client has sent too many. Every request below gets `429 Too Many Requests`. The header `Retry-After: 5` asks the client to wait five seconds. The client decides whether to wait. Even after five seconds this route still returns 429. To make a later request succeed, use a [sequence](examples.md#test-a-custom-response-sequence).

```go
srv := mischief.NewServer(t)
srv.Get("/limited").ThenResponse(mischief.Response{
	Body: []byte("try again later"),
	Headers: http.Header{
		"Retry-After":  {"5"},
		"Content-Type": {"text/plain"},
	},
	Status: http.StatusTooManyRequests,
})
```

Mischief copies the headers and body when you call `ThenResponse` or `Sequence`. You can safely change the originals afterwards.

If a header has several values, put them under one name, as in `http.Header{"X-Tag": {"first", "second"}}`. Go treats `X-Tag` and `x-tag` as the same name. Supplying both spellings or an invalid name or value fails the test.

Set `Content-Type` if you need the client to recognise a particular format. Otherwise Go may choose a type from the body and add headers such as `Date`. Go manages the connection and message length itself. Setting `Content-Length`, `Transfer-Encoding`, `Connection`, `Trailer` or `Upgrade` fails the test.

## XML and malformed responses

To send a user profile as XML, tell Go what to call each part of the document. This example uses `encoding/xml`. It puts the user’s ID in the opening tag and their name inside a `name` element.

```go
type User struct {
	XMLName xml.Name `xml:"user"`
	ID      int      `xml:"id,attr"`
	Name    string   `xml:"name"`
}

srv := mischief.NewServer(t)
srv.Get("/users/42").ThenXML(http.StatusOK, User{ID: 42, Name: "John & Jo"})
```

The client gets `200 OK` and the XML below. Notice how Go writes the ampersand in the name as `&amp;` so the XML stays valid.

```xml
<user id="42"><name>John &amp; Jo</name></user>
```

A service can report success and still send broken data. To see whether your client catches that problem, add this route before sending requests. It sends an opening tag without the closing tag.

```go
srv.Get("/broken").ThenResponse(mischief.Response{
	Body:    []byte("<user>"),
	Headers: http.Header{"Content-Type": {"application/xml"}},
	Status:  http.StatusOK,
})
```

[TestMalformedXML](../xml_test.go) checks that the client receives the exact bytes and that Go’s XML reader (`xml.Unmarshal`) rejects them. [TestMalformedJSON](../custom_response_test.go) makes the same check for JSON.
