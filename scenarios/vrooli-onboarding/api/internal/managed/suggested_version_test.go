package managed

import (
	"testing"
)

func TestStatusCarriesTheRunningReleaseSuggestedVersion(t *testing.T) {
	service := &Service{
		Driver:           &fakeDriver{inspection: Inspection{Supported: true}},
		SuggestedVersion: func() string { return "  v1.2.3  " },
	}
	status, err := service.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if status.SuggestedVersion != "v1.2.3" {
		t.Fatalf("suggested version = %q, want v1.2.3", status.SuggestedVersion)
	}
	service.SuggestedVersion = nil
	status, err = service.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if status.SuggestedVersion != "" {
		t.Fatalf("suggested version without a running release = %q, want empty", status.SuggestedVersion)
	}
}
