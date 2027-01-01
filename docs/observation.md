# Observation

[Documentation](README.md) · [Quick start](../README.md#quick-start)

An `Observation` lets you check the details of one request. For example, did the app send the same order reference and item number on its second attempt?

Choose what to save with [Route.Inspect](route.md#inspect) and [InspectOptions](inspect-options.md) before sending any requests. Then use [Server.Observation](server.md#observation) to look up an attempt. The first is number 1. In the example below, `ok` tells you whether the server has finished checking the second request.

```go
// Check the second request after the client receives its reply.
o, ok := srv.Observation(http.MethodPost, "/orders", 2)
if !ok || o.BodyReadFailed || o.BodyTruncated || o.HeaderTruncated {
	t.Fatal("incomplete second attempt")
}

if !o.HeaderMatches("Idempotency-Key", "order-1") || !o.BodyMatches([]byte("sku=42")) {
	t.Fatal("retry did not match the order")
}
```

## Compare request data

```go
func (o Observation) HeaderMatches(name, want string) bool
func (o Observation) BodyMatches(want []byte) bool
```

`HeaderMatches` ignores capitalisation in the header name. The value must match exactly. For example, `X-Tag` and `x-tag` name the same header, but the values `Blue` and `blue` are different. Missing headers, headers you didn’t select and headers with several values never match.

`BodyMatches` compares the whole body byte for byte. Even a single extra space matters. An empty body that the server read successfully matches `nil`. If you skipped the body or the server couldn’t read all of it, the comparison returns `false`.

### When a comparison fails

A failed comparison can mean the data was different or unavailable. Check these fields before deciding which happened. An empty `Observation` matches nothing.

| Field | What it means when true |
| --- | --- |
| `HeaderTruncated` | A selected header had a single value longer than 1,024 bytes. Mischief discarded that value. Other headers can still match. |
| `BodyTruncated` | The body exceeded the size you chose. Mischief discarded the whole body, including the part that fit. |
| `BodyReadFailed` | The server couldn’t finish reading the body, for example because the upload stalled. It discarded any partial data. |

## Formatting

```go
func (Observation) String() string
func (o Observation) GoString() string
```

Printing an observation with `%v`, `%+v` or `%#v` shows `mischief.Observation{redacted}`. Go uses `String` for the first two formats and `GoString` for the third. These methods hide the saved values in test output. The values still exist in memory.

Use made-up test data. If a comparison fails, report the attempt number and what went wrong, such as “attempt 2 used a different order reference”. Keep the actual reference out of the message.

See [Check a retried POST](examples.md#check-a-retried-post) for a complete example.
