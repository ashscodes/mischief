package mischief

import (
	"math"
	"net/http"
	"strings"
	"testing"
)

func FuzzResponseSelection(f *testing.F) {
	const large int64 = 1 << 32
	f.Add(int64(1), int64(0))
	f.Add(int64(2), int64(2))
	f.Add(int64(3), int64(2))
	f.Add(large, large)
	f.Add(large+1, large)
	f.Add(int64(math.MaxInt64), int64(math.MaxInt64-1))

	f.Fuzz(func(t *testing.T, attempt, budget int64) {
		if attempt < 1 || budget < 0 {
			t.Skip()
		}

		budget = min(budget, int64(math.MaxInt))
		plan := scenario{
			failCount:  int(budget),
			failStatus: 503,
			final:      reply{status: 200},
		}

		check := func(n int64, want int) {
			t.Helper()
			got := plan.response(n).status
			if got != want {
				t.Fatalf("attempt %d, budget %d: got %d, want %d", n, budget, got, want)
			}
		}

		if attempt > budget {
			check(attempt, 200)
		} else {
			check(attempt, 503)
		}

		if budget > 0 {
			check(budget, 503)
		}

		if budget < math.MaxInt64 {
			check(budget+1, 200)
		}

		seq := scenario{steps: []reply{{status: 429}, {status: 503}, {status: 200}}}
		want := 200
		switch attempt {
		case 1:
			want = 429
		case 2:
			want = 503
		}

		got := seq.response(attempt).status
		if got != want {
			t.Fatalf("step %d: got %d, want %d", attempt, got, want)
		}
	})
}

func FuzzValidateKey(f *testing.F) {
	for _, tc := range [][2]string{
		{"GET", "/"},
		{"", "/"},
		{"POST", ""},
		{"GET", "relative"},
		{"GET", "/a%2Fb"},
		{"PATCH", "/café"},
		{"GET", "/x?q=1"},
		{"GET", "/x#part"},
		{"BAD METHOD", "/"},
		{"GET\x00", "/"},
	} {
		f.Add(tc[0], tc[1])
	}

	f.Fuzz(func(t *testing.T, method, path string) {
		// Go treats a blank method as GET. Mischief requires the caller to
		// choose one.
		_, err := http.NewRequest(method, "/", nil)
		validMethod := method != "" && err == nil
		validPath := strings.HasPrefix(path, "/") && !strings.ContainsAny(path, "?#")
		if (validateKey(method, path) == nil) != (validMethod && validPath) {
			t.Fatal("unexpected route validation result")
		}
	})
}
