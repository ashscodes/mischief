# Observation

[Documentation](README.md) · [Quick start](../README.md#quick-start)

Use [Server.Observation](server.md#observation) to retrieve one attempt after configuring [Route.Inspect](route.md#inspect) with [InspectOptions](inspect-options.md). The zero value matches nothing.

```go
// After the client has received its second response.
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

Header names are case-insensitive. `HeaderMatches` requires a single parsed value that matches exactly. Missing, repeated and unselected headers never match. A single value over 1,024 bytes is discarded and sets `HeaderTruncated`. Other selected headers remain available.

`BodyMatches` compares bytes exactly, including whitespace. An inspected empty body matches `nil`. Oversized bodies set `BodyTruncated` and read errors set `BodyReadFailed`. In either case Mischief discards the partial body. A disabled, failed or truncated read never matches.

## Formatting

```go
func (Observation) String() string
func (o Observation) GoString() string
```

`String` hides request data for `%v` and `%+v`. `GoString` does the same for `%#v`. Both return `mischief.Observation{redacted}`. Use synthetic fixtures and report the attempt number in failure messages.

See [Check a retried POST](examples.md#check-a-retried-post) for a complete example.
