package mischief

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxAttempts   = 64
	maxBodyBytes  = 64 << 10
	maxHeaders    = 8
	maxNameBytes  = 128
	maxValueBytes = 1024
)

// InspectOptions selects the request data to retain for [Route.Inspect].
// Set MaxAttempts and select at least one header or enable body inspection.
type InspectOptions struct {
	// BodyBytes limits each body to 0–65536 bytes. Zero disables body
	// inspection. Reads have a two-second deadline. Mischief reads up to
	// one extra byte to detect overflow. Truncated or failed reads discard
	// the partial body and prevent connection reuse.
	BodyBytes int

	// Headers selects up to eight distinct request header names, each at
	// most 128 bytes. Names are case-insensitive. Host is unsupported.
	Headers []string

	// MaxAttempts selects the first 1–64 matches in counter order.
	// Later requests still count and leave earlier observations intact.
	MaxAttempts int
}

// Observation holds selected data from one request for comparison.
// Its zero value matches nothing. Formatting with %v, %+v or %#v hides
// request data, but the observation retains the selected values in memory.
type Observation struct {
	BodyReadFailed  bool // The server could not inspect the complete body.
	BodyTruncated   bool // Body exceeded the limit. No prefix is retained.
	HeaderTruncated bool // A selected single-valued header exceeded 1024 bytes and was discarded.

	body     []byte
	complete bool
	headers  map[string]string
}

// BodyMatches compares the complete inspected body with want byte for byte.
// An empty body matches nil. Disabled, failed or truncated reads never match.
func (o Observation) BodyMatches(want []byte) bool {
	return o.complete && bytes.Equal(o.body, want)
}

// GoString omits request data from Go-syntax formatting.
func (o Observation) GoString() string {
	return o.String()
}

// HeaderMatches looks up name case-insensitively and compares its single
// parsed value with want exactly. Unselected, missing, repeated and
// oversized headers never match.
func (o Observation) HeaderMatches(name, want string) bool {
	got, ok := o.headers[http.CanonicalHeaderKey(name)]
	return ok && got == want
}

// String omits all request data.
func (Observation) String() string {
	return "mischief.Observation{redacted}"
}

type inspector struct {
	mu   sync.RWMutex
	opts InspectOptions
	seen map[int64]Observation
}

func (in *inspector) capture(w http.ResponseWriter, r *http.Request, n int64) {
	if n < 1 || n > int64(in.opts.MaxAttempts) {
		return
	}

	o := Observation{headers: make(map[string]string)}

	for _, name := range in.opts.Headers {
		values := r.Header.Values(name)
		if len(values) != 1 {
			continue
		}

		if len(values[0]) > maxValueBytes {
			o.HeaderTruncated = true
			continue
		}
		o.headers[name] = strings.Clone(values[0])
	}

	if limit := in.opts.BodyBytes; limit > 0 {
		rc := http.NewResponseController(w)
		err := rc.SetReadDeadline(time.Now().Add(2 * time.Second))
		if err != nil {
			o.BodyReadFailed = true
		} else {
			o.readBody(r.Body, limit)
			// net/http may drain unread bytes even when closing the connection.
			// Keep the deadline in force unless we reached the end of the body.
			if o.complete {
				err = rc.SetReadDeadline(time.Time{})
			}
		}

		if !o.complete || err != nil {
			w.Header().Set("Connection", "close")
		}
	}

	in.mu.Lock()
	in.seen[n] = o
	in.mu.Unlock()
}

func (in *inspector) get(n int64) (Observation, bool) {
	in.mu.RLock()
	defer in.mu.RUnlock()
	o, ok := in.seen[n]
	return o, ok
}

func (o *Observation) readBody(r io.Reader, limit int) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	switch {
	case err != nil:
		o.BodyReadFailed = true

	case len(data) > limit:
		o.BodyTruncated = true

	default:
		o.body = bytes.Clone(data)
		o.complete = true
	}
}

func newInspector(opts InspectOptions) (*inspector, error) {
	switch {
	case opts.MaxAttempts < 1 || opts.MaxAttempts > maxAttempts:
		return nil, errors.New("inspection requires 1 to 64 attempts")

	case opts.BodyBytes < 0 || opts.BodyBytes > maxBodyBytes:
		return nil, errors.New("invalid inspection body limit")

	case len(opts.Headers) > maxHeaders:
		return nil, errors.New("too many inspection headers")

	case len(opts.Headers) == 0 && opts.BodyBytes == 0:
		return nil, errors.New("nothing selected for inspection")
	}

	names := make([]string, 0, len(opts.Headers))
	seen := make(map[string]bool)

	for _, name := range opts.Headers {
		if len(name) > maxNameBytes ||
			!validHeaderName(name) ||
			strings.EqualFold(name, "Host") {
			return nil, errors.New("invalid inspection header")
		}

		name = http.CanonicalHeaderKey(name)
		if seen[name] {
			return nil, errors.New("duplicate inspection header")
		}

		seen[name] = true
		names = append(names, strings.Clone(name))
	}

	opts.Headers = names
	return &inspector{
		opts: opts,
		seen: make(map[int64]Observation),
	}, nil
}
