# InspectOptions

[Documentation](README.md) · [Quick start](../README.md#quick-start)

Pass `InspectOptions` to [Route.Inspect](route.md#inspect) to choose what each attempt records. The route copies the header names during setup.

```go
srv := mischief.NewServer(t)
srv.Post("/orders").Inspect(mischief.InspectOptions{
	BodyBytes:   64,
	Headers:     []string{"Idempotency-Key"},
	MaxAttempts: 2,
}).FailFirst(1, 503).ThenStatus(201)
```

## Inspection limits

Routes keep no request history by default. Set `MaxAttempts` and choose headers, a positive body limit or both. Use synthetic data. Observations retain selected values in memory even though `%v`, `%+v` and `%#v` hide them.

| Option | Behaviour |
| --- | --- |
| `BodyBytes int` | Zero skips bodies. Set 1–65,536 bytes to inspect complete bodies. Each read has a two-second deadline and may read one extra byte to detect overflow. |
| `Headers []string` | Select up to eight distinct valid HTTP header names of at most 128 bytes each. Names are case-insensitive. Go handles `Host` separately, so selecting it fails setup. |
| `MaxAttempts int` | Keep the first 1–64 matches per route in counter order. Later matches still advance the response sequence and leave earlier observations intact. |

If a body exceeds the limit or a read fails, Mischief keeps the read deadline in place and closes the connection after the response. This bounds how long Go can wait for missing bytes during cleanup. A complete body allows normal connection reuse.

The first two requests in the example share the same inspection limits and receive different responses. The third still counts and receives 201. Its data is skipped even if an earlier read failed.

See [Observation](observation.md) for truncation and comparison rules or [run the POST retry test](examples.md#check-a-retried-post).
