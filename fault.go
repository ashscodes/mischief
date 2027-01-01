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

// Disconnect returns a [Step] that closes the HTTP/1.1 connection before
// sending final response headers. If the request includes Expect: 100-continue,
// Go may send an informational 100 Continue when inspection reads the body.
//
// The transport may retry the request on a new connection. A retry that reaches
// the route consumes another attempt.
func Disconnect() Step {
	return faultStep{kind: disconnect}
}

// Truncate returns a [Step] that sends status and prefix, then closes the
// HTTP/1.1 connection one byte short of the advertised length. [Route.Sequence]
// copies prefix during registration. Reading the body to completion with
// [io.ReadAll] returns the prefix and [io.ErrUnexpectedEOF].
//
// Use a status from 200 to 599. HEAD requests and statuses 204, 205 and 304
// fail setup even for an empty prefix, which advertises one byte.
func Truncate(status int, prefix []byte) Step {
	return faultStep{kind: truncate, status: status, prefix: prefix}
}
