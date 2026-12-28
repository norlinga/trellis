package tickets

import "testing"

func TestAllowed(t *testing.T) {
	for _, tc := range []struct {
		count int
		want  bool
	}{
		{-1, false},
		{0, false},
		{1, true},
		{4, true},
		{5, false},
	} {
		if got := Allowed(tc.count); got != tc.want {
			t.Errorf("Allowed(%d) = %t, want %t", tc.count, got, tc.want)
		}
	}
}
