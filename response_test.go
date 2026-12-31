package mischief

import "testing"

func TestResponse(t *testing.T) {
	for _, tc := range []struct {
		attempt  int64
		failures int
		want     int
	}{
		{
			attempt:  1,
			failures: 0,
			want:     200,
		},
		{
			attempt:  1,
			failures: 1,
			want:     503,
		},
		{
			attempt:  2,
			failures: 0,
			want:     200,
		},
		{
			attempt:  2,
			failures: 2,
			want:     503,
		},
		{
			attempt:  3,
			failures: 2,
			want:     200,
		},
		{
			attempt:  100,
			failures: 2,
			want:     200,
		},
	} {
		s := scenario{
			failCount:  tc.failures,
			failStatus: 503,
			final:      reply{status: 200},
		}

		got := s.response(tc.attempt).status
		if got != tc.want {
			t.Errorf("failures=%d attempt=%d got=%d, want=%d",
				tc.failures,
				tc.attempt,
				got,
				tc.want)
		}
	}
}
