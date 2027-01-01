# Mischief documentation

[Quick start](../README.md#quick-start) · [Runnable examples](examples.md)

Imagine an app that asks a shop for its list of products. The shop is busy, so the app tries again. You want to know whether it stops once it gets the list.

Mischief stands in for the shop. You choose how it replies each time. Your test can then check exactly how many times the app asked.

## How a test works

1. **Start a local server.** `mischief.NewServer(t)` starts a temporary web service on your computer. The app sending requests is the _client_.
2. **Choose which requests to answer.** A _route_ pairs an action with a path. For example, `GET /products` asks for the products at `/products`.
3. **Choose the replies.** You could make the first request fail with `503 Service Unavailable` and the second succeed with `200 OK`. These numbers are HTTP status codes. They tell the client how a request went.
4. **Run the client and check its behaviour.** Give it the server’s address, `srv.URL()`. If `srv.Calls("GET", "/products")` returns 2, the server received two matching requests. The client decides when to retry.

A request or reply can carry **headers** and a **body**. Headers describe the message, for example which format it uses. The body holds the actual contents, such as a list of products. JSON and XML are two common ways to write down that data.

## Common tasks

- [Check that an app stops retrying after the service recovers](examples.md#test-a-retrying-client)
- [Check what happens when the app stops waiting](examples.md#test-timeouts-and-cancellation)
- [Check that a second attempt sends the same order details](examples.md#check-a-retried-post)
- [Simulate a dropped connection or a reply that ends early](examples.md#recover-from-transport-failures)
- [Return a “too many requests” error every time](response.md#custom-headers-and-raw-bodies) or [let the next request succeed](examples.md#test-a-custom-response-sequence)
- [Send XML or deliberately broken data](response.md#xml-and-malformed-responses)
- [Find out which requests count](server.md#matching-and-counting-requests)

## Public API

The API is the set of names you can use in Go to set up a test and check the results.

| Type | What you can do with it | Related functions |
| --- | --- | --- |
| [Server](server.md) | Start a test server, get its address and count requests | `NewServer` |
| [Route](route.md) | Choose how to handle one kind of request |  |
| [Response](response.md) | Set the status, headers and contents of a reply | `Status` |
| [Step](step.md) | Choose a reply or [break the connection](step.md#transport-failures) at a particular point in a sequence | `Status`, `JSON`, `XML`, `Disconnect`, `Truncate` |
| [InspectOptions](inspect-options.md) | Choose which parts of incoming requests to save and how much to keep |  |
| [Observation](observation.md) | Check what the client sent on one attempt |  |
