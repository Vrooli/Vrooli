package main

import (
	"testing"
	"time"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestQueueAdmissionResponseCarriesOnlyHandlerDuration(t *testing.T) {
	selection := &v1.QueuedWorktreeSelection{SelectionId: "fixture-selection"}
	result := queueAdmissionResponse(selection, 145*time.Millisecond+250*time.Microsecond)
	if result.Msg != selection || result.Header().Get("Server-Timing") != "rigel-queue;dur=145" {
		t.Fatalf("acknowledgement or timing changed: %v %v", result.Msg, result.Header())
	}
}
