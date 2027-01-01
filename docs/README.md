# Mischief documentation

[Quick start](../README.md#quick-start) · [Runnable examples](examples.md)

Start a local server with `mischief.NewServer(t)`, configure a route, then point your client at `srv.URL()`. Your client controls retries and timeouts. Mischief selects a response or transport failure for each matching request.

## Public API

| Type | What it controls | Related functions |
| --- | --- | --- |
| [InspectOptions](inspect-options.md) | Which request headers and bodies to keep and how many attempts to inspect |  |
| [Observation](observation.md) | Comparing captured data and identifying incomplete reads |  |
| [Response](response.md) | Status, headers and raw response bytes | `Status` |
| [Route](route.md) | Delays, initial failures, request inspection and response registration |  |
| [Server](server.md) | Server lifetime, HTTP clients, route matching, request counts and observation lookup | `NewServer` |
| [Step](step.md) | One response or [transport failure](step.md#transport-failures) in a sequence | `Status`, `JSON`, `XML`, `Disconnect`, `Truncate` |

## Common tasks

- [Check that a client stops retrying after recovery](examples.md#test-a-retrying-client)
- [Recover from a disconnect and a truncated body](examples.md#recover-from-transport-failures)
- [Test a custom response sequence](examples.md#test-a-custom-response-sequence)
- [Test timeouts and cancellation](examples.md#test-timeouts-and-cancellation)
- [Verify an idempotency key and body across retries](examples.md#check-a-retried-post)
- [Return a permanent rate limit](response.md#custom-headers-and-raw-bodies) or [recover after several different failures](step.md#response-sequences)
- [Send XML or deliberately malformed data](response.md#xml-and-malformed-responses)
- [Understand which requests count](server.md#matching-and-counting-requests)
