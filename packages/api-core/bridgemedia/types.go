// Package bridgemedia defines the typed first data frame shared by the
// control plane and node agent for a persistent device-media Bridge session.
// It carries no transport logic so both sides can decode the contract without
// importing one another.
package bridgemedia

const (
	ModeFrames = "frames"
	ModeH264   = "h264"
)

// Open asks the node agent to run the node-local persistent media stream for
// one observation lease. The lease token travels only inside the
// authenticated Bridge session stream, never in a URL.
type Open struct {
	DeviceID   string `json:"device_id"`
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
	Mode       string `json:"mode"`
}
