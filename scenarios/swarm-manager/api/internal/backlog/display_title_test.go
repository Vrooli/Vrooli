package backlog

import "testing"

func TestDisplayTitle(t *testing.T) {
	tests := []struct {
		name string
		item BacklogItem
		want string
	}{
		{name: "trims display title", item: BacklogItem{Title: "  Plan review  ", Name: "plan-review"}, want: "Plan review"},
		{name: "blank title uses name verbatim", item: BacklogItem{Title: " \t ", Name: "  plan-review  "}, want: "  plan-review  "},
		{name: "empty title uses name", item: BacklogItem{Name: "plan-review"}, want: "plan-review"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DisplayTitle(tt.item); got != tt.want {
				t.Fatalf("DisplayTitle(%+v) = %q, want %q", tt.item, got, tt.want)
			}
		})
	}
}
