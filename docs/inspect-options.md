# InspectOptions

[Documentation](README.md) · [Quick start](../README.md#quick-start)

By default, Mischief counts requests without saving their contents. If you need to check what the app sent, pass `InspectOptions` to [Route.Inspect](route.md#inspect).

Suppose an app tries to place an order twice. You want to check the order reference (the `Idempotency-Key` header) and the details in the request body. This example saves both for the first two attempts, as long as the body fits in 64 bytes.

```go
srv := mischief.NewServer(t)
srv.Post("/orders").Inspect(mischief.InspectOptions{
	BodyBytes:   64,
	Headers:     []string{"Idempotency-Key"},
	MaxAttempts: 2,
}).FailFirst(1, 503).ThenStatus(201)
```

## Inspection limits

Set `MaxAttempts` and choose at least one header, a positive body size limit, or both. Mischief copies the header names during setup.

**Use made-up data.** The values you choose to save stay in memory, even though [Observation](observation.md#formatting) hides them when printed. Avoid real passwords, access tokens or customer details.

| Option | How to choose a value |
| --- | --- |
| `MaxAttempts int` | Choose a number from 1 to 64. The server saves data for that many requests, starting with the first one it counts. The order they finish in makes no difference. |
| `Headers []string` | Choose up to eight different HTTP header names, each up to 128 bytes long. Capitalisation makes no difference. Go handles `Host` separately, so choosing it fails setup. |
| `BodyBytes int` | Use zero to skip the body or choose a limit from 1 to 65,536 bytes. The server can read one extra byte to check whether the body fits. The [two-second request limit](server.md#server-lifetime) still applies. |

When a body is too large or the read fails, Mischief discards the partial body and tells the client that the connection will close. It can still save the headers you selected. A complete read allows the connection to be reused.

In the example, the first request gets `503 Service Unavailable` and the second gets `201 Created`. The third also gets 201 and brings the count to three. Mischief skips saving its data, even if it couldn’t read the first request. The third request never replaces an earlier one.

See [Observation](observation.md) to check what the server saved, or [run the order example](examples.md#check-a-retried-post).
