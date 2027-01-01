package mischief

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
)

const (
	maxAttempts   = 64
	maxBodyBytes  = 64 << 10
	maxHeaders    = 8
	maxNameBytes  = 128
	maxValueBytes = 1024
)

// InspectOptions tells [Route.Inspect] what to save from incoming requests. Set
// MaxAttempts and choose headers, a body size limit, or both.
type InspectOptions struct {
	// BodyBytes sets the largest request body to save, in bytes. Choose 1 to
	// 65,536 or use zero to skip the body. The server may read one extra byte
	// to check the size. If the body is too large or the read fails, the server
	// discards the partial body and closes the connection after the reply.
	BodyBytes int

	// Headers lists up to eight different header names, each up to 128 bytes
	// long. Capitalisation makes no difference. Go handles Host separately, so
	// you cannot select it here.
	Headers []string

	// MaxAttempts sets how many requests to inspect, from 1 to 64. With a limit
	// of 2, the server saves the first two requests it counts. Later requests
	// still count without replacing the saved data.
	MaxAttempts int
}

// Observation lets you check what the client sent on one attempt. An empty
// Observation matches nothing. Printing one with %v, %+v or %#v hides the saved
// data. The values stay in memory, so use made-up test data.
type Observation struct {
	BodyReadFailed  bool // The server could not finish reading the body.
	BodyTruncated   bool // The body was too large, so the server discarded it.
	HeaderTruncated bool // A selected header had one value over 1,024 bytes. The server discarded it.

	body     []byte
	complete bool
	headers  map[string]string
}

// BodyMatches reports whether the entire saved body equals want, byte for byte.
// A saved empty body matches nil. If inspection skipped the body or could not
// save all of it, BodyMatches returns false.
func (o Observation) BodyMatches(want []byte) bool {
	return o.complete && bytes.Equal(o.body, want)
}

// GoString hides the saved request data when you use %#v.
func (o Observation) GoString() string {
	return o.String()
}

// HeaderMatches checks whether the selected header has exactly one value equal
// to want. The name can use any capitalisation. The value must match exactly.
// Missing, repeated, unselected and oversized headers never match.
func (o Observation) HeaderMatches(name, want string) bool {
	got, ok := o.headers[http.CanonicalHeaderKey(name)]
	return ok && got == want
}

// String hides the saved request data when you print an observation with %v
// or %+v.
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

	limit := in.opts.BodyBytes
	if limit > 0 {
		o.readBody(r.Body, limit)
		if !o.complete {
			w.Header().Set("Connection", "close")
		}
	}

	// Finish reading before taking the lock so a slow upload cannot block other
	// requests.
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
