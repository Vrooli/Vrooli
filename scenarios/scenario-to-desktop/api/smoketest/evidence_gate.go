package smoketest

import (
	"fmt"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// EvidenceGateError means a valid, durable manifest failed release policy.
type EvidenceGateError struct {
	Name        deliveryramp.GateName
	Disposition deliveryramp.GateDisposition
}

func (e *EvidenceGateError) Error() string {
	return fmt.Sprintf("required desktop evidence gate %q is %s", e.Name, e.Disposition)
}
