package shared

import "testing"

func TestObservationCountIfKnown(t *testing.T) {
	count := uint32(4)
	tests := []struct {
		name         string
		count        *uint32
		observations []int
		want         uint32
		known        bool
	}{
		{name: "legacy unknown", known: false},
		{name: "known empty", observations: []int{}, want: 0, known: true},
		{name: "derive from observations", observations: []int{1, 2}, want: 2, known: true},
		{name: "retained count wins", count: &count, observations: []int{1, 2}, want: 4, known: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, known := ObservationCountIfKnown(tt.count, tt.observations)
			if got != tt.want || known != tt.known {
				t.Fatalf("ObservationCountIfKnown() = (%d, %t), want (%d, %t)", got, known, tt.want, tt.known)
			}
		})
	}
}
