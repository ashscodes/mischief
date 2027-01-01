package mischief

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Response lets you choose the status, headers and exact bytes the server
// sends. Use it with [Route.ThenResponse] or as a step in [Route.Sequence].
// Both methods copy the headers and body so you can change the originals
// afterwards.
type Response struct {
	// Body holds the contents of the reply. Leave it empty for HEAD requests
	// and statuses 204, 205 and 304.
	Body []byte

	// Headers adds details such as the format of the reply. To send several
	// values for one header, list them under the same name.
	Headers http.Header

	// Status is the required HTTP status code, such as 200 for success. Choose
	// a value from 200 to 599.
	Status int
}

func (Response) sequenceStep() {}

type reply struct {
	body    []byte
	fault   faultKind
	headers http.Header
	status  int
}

type scenario struct {
	delay      time.Duration
	failCount  int
	failStatus int
	final      reply
	steps      []reply
}

func (s scenario) response(attempt int64) reply {
	if len(s.steps) > 0 {
		index := min(attempt, int64(len(s.steps))) - 1
		return s.steps[index]
	}

	if attempt <= int64(s.failCount) {
		return reply{
			status: s.failStatus,
		}
	}
	return s.final
}

func prepareFault(method string, step faultStep) (reply, error) {
	switch step.kind {
	case disconnect:
		return reply{fault: disconnect}, nil

	case truncate:
		err := validateResponse(method, step.status, true)
		if err != nil {
			return reply{}, err
		}
		return reply{
			body:   bytes.Clone(step.prefix),
			fault:  truncate,
			status: step.status,
		}, nil

	default:
		return reply{}, errors.New("invalid transport fault")
	}
}

func prepareHeaders(src http.Header) (http.Header, error) {
	if len(src) == 0 {
		return nil, nil
	}

	dst := make(http.Header, len(src))
	for name, values := range src {
		if !validHeaderName(name) {
			return nil, errors.New("invalid response header name")
		}

		key := http.CanonicalHeaderKey(name)

		switch key {
		case "Connection",
			"Content-Length",
			"Trailer",
			"Transfer-Encoding",
			"Upgrade":
			return nil, fmt.Errorf("%s is managed by net/http", key)
		}

		_, exists := dst[key]
		if exists {
			return nil, errors.New("duplicate response header name")
		}

		for _, value := range values {
			if !validHeaderValue(value) {
				return nil, errors.New("invalid response header value")
			}
		}

		dst[key] = slices.Clone(values)
	}

	return dst, nil
}

func prepareResponse(method string, resp Response) (reply, error) {
	err := validateResponse(method, resp.Status, len(resp.Body) > 0)
	if err != nil {
		return reply{}, err
	}

	headers, err := prepareHeaders(resp.Headers)
	if err != nil {
		return reply{}, err
	}

	return reply{
		body:    bytes.Clone(resp.Body),
		headers: headers,
		status:  resp.Status,
	}, nil
}

func prepareSequence(method string, steps []Step) ([]reply, error) {
	if len(steps) == 0 {
		return nil, errors.New("sequence cannot be empty")
	}

	out := make([]reply, len(steps))

	for i, step := range steps {
		result, err := prepareStep(method, step)
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		out[i] = result
	}
	return out, nil
}

func prepareStep(method string, step Step) (reply, error) {
	switch v := step.(type) {
	case faultStep:
		return prepareFault(method, v)

	case Response:
		return prepareResponse(method, v)

	case *Response:
		if v == nil {
			return reply{}, errors.New("nil response")
		}
		return prepareResponse(method, *v)

	case encodedStep:
		err := validateResponse(method, v.status, true)
		if err != nil {
			return reply{}, err
		}

		result, err := encodedReply(v.status, v.contentType, v.body, v.marshal)
		if err != nil {
			return reply{}, fmt.Errorf("cannot encode %s response", v.format)
		}
		return result, nil

	default:
		return reply{}, errors.New("invalid sequence step")
	}
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}

	for i := 0; i < len(name); i++ {
		c := name[i]

		switch {
		case 'a' <= c && c <= 'z',
			'A' <= c && c <= 'Z',
			'0' <= c && c <= '9':
			// Header names can contain letters and digits.

		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
			// HTTP also allows these punctuation marks in header names.

		default:
			return false
		}
	}
	return true
}

func validHeaderValue(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]

		if (c < 0x20 && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

func validateResponse(method string, status int, withBody bool) error {
	if status < 200 || status > 599 {
		return fmt.Errorf("invalid final status %d", status)
	}

	if withBody &&
		(method == http.MethodHead ||
			status == 204 ||
			status == 205 ||
			status == 304) {
		return errors.New("response body is unavailable")
	}
	return nil
}
