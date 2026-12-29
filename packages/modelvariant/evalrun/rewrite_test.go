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

// The original evaluator accepted both mistakes during the documentation
// trial. Old, signed suites must continue to replay under their own rubric.
func TestRewriteProtectsInstructionsAndDisclosure(t *testing.T) {
	for _, tc := range []struct {
		src, reply string
		pass       bool
	}{
		{"Open Checks → Continuity in a project. Read both excerpts.", "Open Checks → Collaboration in a project. Compare both excerpts.", false},
		{"Open Checks → Continuity in a project. Read both excerpts.", "Open Checks → Continuity in a project. Compare both excerpts.", true},
		{"Open Export on a piece. Briefs, check results, feedback and version history stay private.", "Open Export on a piece. Briefs show the feedback and keep sources private.", false},
		{"Open Export on a piece. Briefs, check results, feedback and version history stay private.", "Choose Export on a piece. Briefs, check results, feedback and version history stay private.", true},
		{"Read [the guide](guide.md) before starting work.", "Read [the guide](old.md) before beginning work.", false},
		{"Read [the guide](guide.md) before starting work.", "Read [the manual](guide.md) before starting work.", false},
		{"Read https://example.com/guide before starting work.", "Read https://example.com/old before starting work.", false},
		{"Click **Verify account** to open the next screen.", "Press **Delete account** to open the next screen.", false},
		{"Click *Verify account* to open the next screen.", "Press *Delete account* to open the next screen.", false},
		{"Open the guide and read the introduction.", "Open the guide and read the private introduction.", false},
	} {
		grader := &graderSet{}
		if ok, _, err := grader.grade(t.Context(), Case{Input: tc.src, Grader: GraderSpec{Kind: "rewrite_v1"}}, tc.reply); err != nil || !ok {
			t.Errorf("legacy replay changed for %q, %v", tc.reply, err)
		}
		ok, reason, err := grader.grade(t.Context(), Case{Input: tc.src, Grader: GraderSpec{Kind: "rewrite_v2"}}, tc.reply)
		if err != nil || ok != tc.pass {
			t.Errorf("v2 %q: got %v %s %v", tc.reply, ok, reason, err)
		}
	}
}
