package mischief

type faultKind uint8

const (
	noFault faultKind = iota
	disconnect
	truncate
)

type faultStep struct {
	kind   faultKind
	status int
	prefix []byte
}

func (faultStep) sequenceStep() {}

// Disconnect creates a [Step] that closes the HTTP/1.1 connection before the
// server sends final response headers. Use it to test how a client handles a
// missing reply.
//
// If the client sends Expect: 100-continue, Go may first send 100 Continue to
// invite it to send the body. This can happen when Mischief reads the body for
// inspection.
//
// The client may automatically try again on a new connection. Each retry that
// reaches the route counts as another attempt.
func Disconnect() Step {
	return faultStep{kind: disconnect}
}

// Truncate creates a [Step] that cuts an HTTP/1.1 reply short. The server sends
// the status and promises one more byte than it sends. For example, with a
// prefix of "abc", the client expects four bytes and receives three.
// [io.ReadAll] returns those three bytes and [io.ErrUnexpectedEOF].
//
// [Route.Sequence] copies prefix during setup. Use a status from 200 to 599.
// HEAD requests and statuses 204, 205 and 304 fail setup because they cannot
// carry a body. This also applies to an empty prefix, which promises one byte.
func Truncate(status int, prefix []byte) Step {
	return faultStep{kind: truncate, status: status, prefix: prefix}
}
