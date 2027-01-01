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

// Step describes what happens on one request in a [Route.Sequence]. Use a
// [Response] or one of [Status], [JSON], [XML], [Disconnect] or [Truncate].
type Step interface{ sequenceStep() }

// JSON creates a [Step] that sends body as JSON with the given status and
// the content type application/json. [Route.Sequence] calls [json.Marshal]
// once during setup.
func JSON(status int, body any) Step {
	return encodedStep{
		body:        body,
		contentType: "application/json",
		format:      "JSON",
		marshal:     json.Marshal,
		status:      status,
	}
}

// Status creates a [Response] with the given HTTP status and an empty body. Use
// it in [Route.Sequence] when only the status matters.
func Status(status int) Response {
	return Response{Status: status}
}

// XML creates a [Step] that sends body as XML with the given status and the
// content type application/xml. [Route.Sequence] calls [xml.Marshal] once
// during setup.
func XML(status int, body any) Step {
	return encodedStep{
		body:        body,
		contentType: "application/xml",
		format:      "XML",
		marshal:     xml.Marshal,
		status:      status,
	}
}
