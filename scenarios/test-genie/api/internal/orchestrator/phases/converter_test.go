package phases

import (
	"testing"

	"test-genie/internal/shared"
)

type standardObservationFixture struct{}

func (standardObservationFixture) GetType() shared.ObservationType { return shared.ObservationWarning }
func (standardObservationFixture) GetIcon() string                 { return "⚠️" }
func (standardObservationFixture) GetMessage() string              { return "keep this finding" }

func TestObservationDataAliasPreservesConversion(t *testing.T) {
	data := ExtractStandardObservation(standardObservationFixture{})
	var canonical shared.ObservationData = data
	if want := (shared.ObservationData{Type: shared.ObservationWarning, Icon: "⚠️", Message: "keep this finding"}); canonical != want {
		t.Fatalf("extracted observation = %+v, want %+v", canonical, want)
	}

	got := ConvertObservationsGeneric([]standardObservationFixture{{}}, ExtractStandardObservation[standardObservationFixture])
	if want := []Observation{NewWarningObservation("keep this finding")}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("converted observations = %+v, want %+v", got, want)
	}
}
