package verification

import "time"

const (
	CapacityPath = Path + "/capacity"
	Ready        = "ready"
	Busy         = "busy"

	// A dedicated service response identifies the isolated deployment mode
	// and its original UTC cutoff. Neither header authenticates the host.
	IsolationHeader    = "X-Verification-Isolation"
	DedicatedIsolation = "dedicated-v1"
	LeaseCutoffHeader  = "X-Verification-Drain-At"
)

// The bounded pilot has one isolated worker. Compute Manager owns the
// lease, Scenario to Cloud supplies the exact UTC admission cutoff, and
// Device Control stops new work before the lease expires.
const (
	WorkerSlotsEnv    = "DEVICE_CONTROL_VERIFICATION_SLOTS"
	WorkerDrainAtEnv  = "DEVICE_CONTROL_VERIFICATION_DRAIN_AT"
	LeasedWorkerSlots = 1
	MaxWorkerLease    = time.Hour
	WorkerDrainWindow = 120 * time.Second
)

// Capacity describes this instant's admission slots. It reserves no work and
// conveys no ability to reach a particular site or complete an order.
type Capacity struct {
	Status    string `json:"status"`
	Slots     int    `json:"slots"`
	Available int    `json:"available"`
}

func (c Capacity) Valid() bool {
	switch c.Status {
	case Ready:
		return c.Available > 0 && c.Available <= c.Slots
	case Busy:
		return c.Available == 0 && c.Slots > 0
	case Unavailable:
		return c.Available == 0 && c.Slots == 0
	default:
		return false
	}
}
