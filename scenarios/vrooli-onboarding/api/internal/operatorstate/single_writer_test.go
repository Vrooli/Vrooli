package operatorstate_test

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

// [REQ:ONB-STATE-SINGLE-WRITER]
func TestSingleWriterEvidenceUsesTheSharedServiceBoundary(t *testing.T) {
	service := newService(t)
	if _, err := service.Apply(context.Background(), []byte(`{"apps":{"alpha":{"mode":"always_on"}}}`)); err != nil {
		t.Fatal(err)
	}
	loaded, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Scenarios["alpha"].Mode != operatorstate.ModeAlwaysOn {
		t.Fatal("shared writer did not persist the operator choice")
	}
}
