package authn

import (
	"net/http/httptest"
	"testing"
)

// TestWriteOwnerStepUpRequiredNamesTheSeam pins the contract a CLI relies on:
// an owner-gated refusal is a 401 that carries the stable step-up marker, so a
// local operator can be asked to prove identity instead of dead-ending.
func TestWriteOwnerStepUpRequiredNamesTheSeam(t *testing.T) {
	recorder := httptest.NewRecorder()
	WriteOwnerStepUpRequired(recorder, "verified operator required")
	response := recorder.Result()
	defer response.Body.Close()

	if response.StatusCode != 401 {
		t.Fatalf("status = %d, want 401", response.StatusCode)
	}
	if got := response.Header.Get(OwnerStepUpHeader); got != OwnerStepUpRequired {
		t.Fatalf("%s = %q, want %q", OwnerStepUpHeader, got, OwnerStepUpRequired)
	}
}

// TestWriteOwnerStepUpRequiredToleratesNilWriter keeps a caller that guards its
// refusal behind a nil writer from panicking; the operation is still refused by
// the caller's return path.
func TestWriteOwnerStepUpRequiredToleratesNilWriter(t *testing.T) {
	WriteOwnerStepUpRequired(nil, "verified operator required")
}
