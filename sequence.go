package mischief

import (
	"encoding/json"
	"encoding/xml"
)

type encodedStep struct {
	status      int
	body        any
	format      string
	contentType string
	marshal     marshalFunc
}

func (encodedStep) sequenceStep() {}

// Step describes one outcome in a [Route.Sequence]. Use a [Response] or
// build a step with [Status], [JSON], [XML], [Disconnect] or [Truncate].
type Step interface{ sequenceStep() }

// JSON returns an application/json step. [Route.Sequence] encodes body
// once with [json.Marshal] during registration.
func JSON(status int, body any) Step {
	return encodedStep{
		body:        body,
		contentType: "application/json",
		format:      "JSON",
		marshal:     json.Marshal,
		status:      status,
	}
}

// Status returns a sequence step with an empty body.
func Status(status int) Response {
	return Response{Status: status}
}

// XML returns an application/xml step. [Route.Sequence] encodes body
// once with [xml.Marshal] during registration.
func XML(status int, body any) Step {
	return encodedStep{
		body:        body,
		contentType: "application/xml",
		format:      "XML",
		marshal:     xml.Marshal,
		status:      status,
	}
}
