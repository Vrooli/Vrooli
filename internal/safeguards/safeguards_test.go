package safeguards

import "testing"

func TestIntFromConfig(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  int
		ok    bool
	}{
		{name: "int", value: 12, want: 12, ok: true},
		{name: "int64", value: int64(13), want: 13, ok: true},
		{name: "float64", value: float64(14), want: 14, ok: true},
		{name: "trimmed string", value: " 15 ", want: 15, ok: true},
		{name: "invalid string", value: "fifteen"},
		{name: "unsupported type", value: true},
		{name: "nil"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := IntFromConfig(test.value)
			if got != test.want || ok != test.ok {
				t.Fatalf("IntFromConfig(%#v) = (%d, %t), want (%d, %t)", test.value, got, ok, test.want, test.ok)
			}
		})
	}
}
