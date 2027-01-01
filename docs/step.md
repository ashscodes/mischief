# Step

[Documentation](README.md) · [Quick start](../README.md#quick-start)

A `Step` tells the server what to do on one request. For example, it can reply “try again later”, send a list of users or close the connection. Put steps in the order you want them to happen with [Route.Sequence](route.md#sequence).

To create a step, use one of the functions below or supply a [Response](response.md) with your own headers and body. A pointer to a response (`*Response`) also works. A missing step (`nil`) fails the test during setup.

```go
func Status(status int) Response
func JSON(status int, body any) Step
func XML(status int, body any) Step
```

`Status` sends a status code with no body. `JSON` and `XML` turn the value you give them into a reply using the same rules as [ThenJSON and ThenXML](route.md#repeating-responses).

Use a status from 200 to 599. HEAD requests and statuses 204, 205 and 304 require an empty body. Use `Status` or a `Response` with no body for those cases.

## Response sequences

Suppose a service asks an app to slow down, then reports that it’s temporarily unavailable. What should the app see if it tries a third time? This example sends the list of users on the third request and every request after that.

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

| Request | What the status means | How long the server asks the client to wait | Body |
| --- | --- | --- | --- |
| First | 429 · Too many requests | 5 seconds | `slow down` |
| Second | 503 · Service unavailable | No suggestion | Empty |
| Third and later | 200 · Success | No suggestion | `["John"]` |

**Each request moves the sequence forward.** The client decides whether to follow the `Retry-After` instruction. It gets 503 on the second request whether it waits five seconds or tries again immediately.

You can mix replies and broken connections in the same sequence. During setup, Mischief checks each step, copies headers and body bytes, and converts JSON and XML values once. After `Sequence` returns, you can change the original data without affecting the replies.

All clients share the same sequence. The server chooses a step when it counts the request. If you set a `Delay`, the wait applies to every step, including repeats. Cancelling during that wait still uses the step. See [sequence_http_test.go](../sequence_http_test.go) for examples where several requests arrive together.

## Transport failures

```go
func Disconnect() Step
func Truncate(status int, prefix []byte) Step
```

A service might reply with an error like 503, or the connection itself might fail. A connection problem is called a **transport failure**. Mischief can close the local HTTP/1.1 connection at two points. The difference matters because a client can receive a success code and still lose part of the reply.

| Step | What happens | What to check on a fresh connection |
| --- | --- | --- |
| `Disconnect()` | The connection closes before the server sends final response headers. | `client.Get` returns an error and no response (`nil`). |
| `Truncate(200, []byte("abc"))` | The server reports success and says four bytes are coming, but sends only three. | `client.Get` succeeds. Reading the body with `io.ReadAll` gives you `abc` and `io.ErrUnexpectedEOF`. |
| `Truncate(200, nil)` | The server reports success and promises one byte, then sends none. | Reading the body gives you no bytes and `io.ErrUnexpectedEOF`. |

**Why might you see `100 Continue` before a disconnect?** A client can send `Expect: 100-continue` to ask whether it should go ahead with an upload. When Mischief starts reading the body for inspection, Go may first reply `100 Continue`. That gives the client permission to send the data. Mischief can then save it and close the connection before sending a final reply.

The `prefix` in `Truncate` is the part of the reply that reaches the client. The server sets `Content-Length` to one byte more than that. Go reports `io.ErrUnexpectedEOF` when the connection ends before all the promised bytes arrive.

`Sequence` copies the prefix during setup. You can change the original bytes afterwards. A truncated reply needs a body, so HEAD and statuses 204, 205 and 304 fail setup even with an empty prefix.

If the last step breaks the connection, the same thing happens on every later attempt. To test recovery, add a successful reply after it. [Recover from transport failures](examples.md#recover-from-transport-failures) shows how to check both failures and the next successful request.
