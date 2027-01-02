package studio

import "testing"

func TestWorkSupport(t *testing.T) {
	high, low := 4, 2
	a := Assessment{ResourceUse: ResourceUse{Kind: "Styles", ResourceID: "x", Revision: "r", Context: "work", WorkID: "A"}, Source: "ai", Effectiveness: &high, UpdatedAt: "1"}
	b := a
	b.WorkID = "B"
	for _, change := range []func(*Assessment){func(e *Assessment) { e.Source = "operator" }, func(e *Assessment) { e.Context = "showcase" }, func(e *Assessment) { e.Revision = "s" }, func(e *Assessment) { e.WorkID = "A" }, func(e *Assessment) { e.Effectiveness = nil; e.Execution = &high }} {
		c := b
		change(&c)
		for _, s := range summarizeAssessments([]Assessment{a, a, c}) {
			if s.Dimensions["effectiveness"].Repeated {
				t.Fatal(s)
			}
		}
	}
	s := summarizeAssessments([]Assessment{a, b, a})[0]
	if !s.Dimensions["effectiveness"].Repeated || s.Works != 2 || len(s.Dimensions) != 1 {
		t.Fatal(s)
	}
	c := a
	c.Effectiveness = &low
	c.UpdatedAt = "2"
	if s := summarizeAssessments([]Assessment{c, b, a})[0].Dimensions["effectiveness"]; s.Repeated || s.Strong != 1 || s.Works != 2 {
		t.Fatal(s)
	}
}
