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

// Response describes a fixed HTTP response for [Route.ThenResponse]. The route
// copies Body and Headers at registration. You can reuse or modify the
// originals after [Route.ThenResponse] returns.
type Response struct {
	// Body contains optional raw bytes. Leave it empty for HEAD requests and
	// statuses 204, 205 and 304.
	Body []byte

	// Headers contains optional response headers. Use one key per header and a
	// slice for repeated values.
	Headers http.Header

	// Status is required and must be between 200 and 599 inclusive.
	Status int
}

type reply struct {
	body    []byte
	headers http.Header
	status  int
}

type scenario struct {
	delay      time.Duration
	failCount  int
	failStatus int
	final      reply
}

func (s scenario) response(attempt int64) reply {
	if attempt <= int64(s.failCount) {
		return reply{
			status: s.failStatus,
		}
	}
	return s.final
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
			// valid character, do nothing

		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
			// valid character, do nothing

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
