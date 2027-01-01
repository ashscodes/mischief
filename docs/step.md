# Step

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Step` describes one response in [Route.Sequence](route.md#sequence). Use the package helpers or supply a [Response](response.md) value or a non-nil `*Response`. Nil steps fail setup.

```go
func Status(status int) Response
func JSON(status int, body any) Step
func XML(status int, body any) Step
```

`Status` creates an empty response. `JSON` and `XML` use the same encoding rules as [ThenJSON and ThenXML](route.md#repeating-responses). Supply the status with each step. For HEAD and statuses 204, 205 and 304, choose `Status` or a `Response` with an empty body.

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

Mix `mischief.Status`, `mischief.JSON`, `mischief.XML` and `mischief.Response` in any order. When you call `Sequence`, Mischief validates every step, copies raw headers and bodies, and encodes JSON and XML once per step. You can change the source data after registration returns.

`Delay` applies to every step, including repeats. Concurrent callers share one sequence. The server assigns steps in the order it counts requests, so cancelling a request during the delay still consumes its step. See [sequence_http_test.go](../sequence_http_test.go) for examples of recovery, mixed formats and concurrent requests.
