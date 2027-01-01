# Response

[Documentation](README.md) · [Quick start](../README.md#quick-start)

Use a `Response` with [Route.ThenResponse](route.md#repeating-responses) for a fixed response or as a [Step](step.md) in a sequence.

```go
type Response struct {
	Body    []byte
	Headers http.Header
	Status  int
}

func Status(status int) Response
```

`Status` builds a response with an empty body and no custom headers. The `Status` field is required and accepts 200–599. `Body` and `Headers` are optional. Keep the body empty for HEAD and statuses 204, 205 and 304.

## Custom headers and raw bodies

This example simulates a permanently rate-limited endpoint. Every request returns `429 Too Many Requests` with a `Retry-After: 5` header. Mischief does not enforce the retry interval or automatically recover after five seconds. The client under test is responsible for interpreting the header.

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

Mischief copies the headers and body during registration. You can change the originals after `ThenResponse` returns. For repeated values, use one key and a slice, such as `http.Header{"X-Tag": {"first", "second"}}`.

Invalid header names or values and duplicate spellings such as `X-Tag` and `x-tag` fail setup. Mischief reserves `Content-Length`, `Transfer-Encoding`, `Connection`, `Trailer` and `Upgrade` for the HTTP transport. Set `Content-Type` explicitly when it matters. Go may otherwise infer it from the body and can add headers such as `Date`.

## XML and malformed responses

For a single XML document, use a tagged struct with a root element. This example uses the standard library's `encoding/xml` package.

```go
type User struct {
	XMLName xml.Name `xml:"user"`
	ID      int      `xml:"id,attr"`
	Name    string   `xml:"name"`
}

srv := mischief.NewServer(t)
srv.Get("/users/42").ThenXML(http.StatusOK, User{ID: 42, Name: "John & Jo"})
```

Each request returns `200` with this body.

```xml
<user id="42"><name>John &amp; Jo</name></user>
```

To test a decoding failure, add a second route to the same server before sending requests.

```go
srv.Get("/broken").ThenResponse(mischief.Response{
	Body:    []byte("<user>"),
	Headers: http.Header{"Content-Type": {"application/xml"}},
	Status:  http.StatusOK,
})
```

[TestMalformedXML](../xml_test.go) checks that the client receives the exact bytes and that `xml.Unmarshal` rejects them. [TestMalformedJSON](../custom_response_test.go) uses the same approach for JSON.
