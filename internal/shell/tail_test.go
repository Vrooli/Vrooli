package shell

import (
	"strings"
	"testing"
)

func TestTailKeepsTheEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		written []string
		limit   int
		want    string
	}{
		"all of it":       {[]string{"ab", "cd"}, 10, "abcd"},
		"the end":         {[]string{"abc", "def"}, 4, "cdef"},
		"one long piece":  {[]string{"x", strings.Repeat("a", 50) + "end"}, 4, "aend"},
		"half a letter":   {[]string{"aé"}, 1, ""},
		"nothing written": {nil, 4, ""},
	} {
		tail := &Tail{Limit: tc.limit}
		for _, text := range tc.written {
			if n, err := tail.Write([]byte(text)); n != len(text) || err != nil {
				t.Errorf("%s: wrote %d, %v", name, n, err)
			}
		}
		if got := tail.String(); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	tail := &Tail{Limit: 100}
	_, _ = tail.Write([]byte("# app\n\nmain.go:1: no\n  main.go:2: no \n\n"))
	if got := tail.LastLines(2); got != "main.go:1: no; main.go:2: no" {
		t.Errorf("last lines %q", got)
	}
	if got := (&Tail{Limit: 100}).LastLines(2); got != "" {
		t.Errorf("a silent command said %q", got)
	}
}
