package evalrun

import "testing"

func TestConstrainedRewrite(t *testing.T) {
	source := "On Monday, use `export` to save 3 files without changing the draft."
	cases := []struct {
		output string
		pass   bool
	}{
		{"Use `export` on Monday to save 3 files without changing the draft.", false}, // code now precedes date
		{"On Monday, save 3 files with `export` without changing the draft.", false},
		{"On Monday, run `export` to save 3 files without editing the draft.", true},
		{source, false},
		{"On Monday, run `export` to save 4 files without editing the draft.", false},
		{"On Monday, run `export` to save 3 files by editing the draft.", false},
		{"On Monday, run `import` to save 3 files without editing the draft.", false},
		{"Monday `export` 3 without", false},
		{"", false},
	}
	for _, c := range cases {
		ok, reason, err := (&graderSet{}).grade(t.Context(), Case{Input: source, Grader: GraderSpec{Kind: "rewrite_v1"}}, c.output)
		if err != nil || ok != c.pass {
			t.Errorf("%q = %t, %s, %v", c.output, ok, reason, err)
		}
	}
}
