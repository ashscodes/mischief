# Step

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Step` describes one response or transport failure in [Route.Sequence](route.md#sequence). Use the package helpers or supply a [Response](response.md) value or a non-nil `*Response`. Nil steps fail setup.

```go
func Status(status int) Response
func JSON(status int, body any) Step
func XML(status int, body any) Step
```

`Status` creates an empty response. `JSON` and `XML` use the same encoding rules as [ThenJSON and ThenXML](route.md#repeating-responses). Response statuses must be between 200 and 599. For a HEAD response or status 204, 205 or 304, use `Status` or a `Response` with an empty body.

## Response sequences

Use `Sequence` when the response changes between attempts. This route rate-limits the first request, reports a temporary outage on the second and serves users from the third request onwards.

```go
srv := mischief.NewServer(t)
srv.Get("/users").Sequence(
	mischief.Response{
		Status:  http.StatusTooManyRequests,
		Headers: http.Header{"Retry-After": {"5"}},
		Body:    []byte("slow down"),
	},
	mischief.Status(http.StatusServiceUnavailable),
	mischief.JSON(http.StatusOK, []string{"John"}),
)
```

| Request         | Status | Retry-After | Body        |
| --------------- | ------ | ----------- | ----------- |
| First           | 429    | 5           | `slow down` |
| Second          | 503    | Absent      | Empty       |
| Third and later | 200    | Absent      | `["John"]`  |

**Requests advance the sequence.** The second request gets `503` even if it arrives immediately. Waiting five seconds alone doesn't advance the sequence. The client decides whether to honour `Retry-After`.

Mix response steps and transport failures in any order. When you call `Sequence`, Mischief validates every step, copies raw headers and bodies, and encodes JSON and XML once per step. You can change the source data after registration returns.

`Delay` applies to every step, including repeats. Concurrent callers share one sequence. The server assigns steps in the order it counts requests, so cancelling a request during the delay still consumes its step. See [sequence_http_test.go](../sequence_http_test.go) for examples of recovery, mixed formats and concurrent requests.

## Transport failures

```go
func Disconnect() Step
func Truncate(status int, prefix []byte) Step
```

Both faults close the loopback HTTP/1.1 connection. Choose the failure according to where you want the client to encounter it.

| Step | What the server sends | What the client observes on a fresh connection |
| --- | --- | --- |
| `Disconnect()` | Closes before final response headers | `client.Get` returns a nil response and a transport error. |
| `Truncate(200, []byte("abc"))` | Status 200, `Content-Length: 4` and three bytes | `client.Get` succeeds. `io.ReadAll(resp.Body)` returns `abc` and `io.ErrUnexpectedEOF`. |
| `Truncate(200, nil)` | Status 200, `Content-Length: 1` and zero bytes | Reading the body returns no bytes and `io.ErrUnexpectedEOF`. |

When a client sends `Expect: 100-continue`, Go may send an informational `100 Continue` as inspection starts reading the request body. Mischief can still capture the body before `Disconnect()` closes the connection without sending a final response.

`Truncate` takes the bytes to send. Mischief advertises one additional byte and copies the prefix when `Sequence` registers the route. You can change the original slice after registration. Truncation requires a body, so HEAD and statuses 204, 205 and 304 fail setup even with a nil prefix.

A final fault repeats until the server closes. For recovery, follow it with another step. See [Recover from transport failures](examples.md#recover-from-transport-failures) for a runnable test that checks both error paths and the subsequent response.
