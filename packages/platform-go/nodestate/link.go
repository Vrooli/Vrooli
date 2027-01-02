package nodestate

// DesktopLinkProof separates a controller's proof for one fresh SSH stream
// from signed jobs, commands and credentials. Both peers supply the node ID
// from the local enrollment, never from the other end of the stream.
func DesktopLinkProof(nodeID string, challenge [32]byte) []byte {
	return append([]byte("vrooli/desktop-link/v1\x00"+nodeID+"\x00"), challenge[:]...)
}

// MacLoginPurpose binds the proof to one operation. Neither a preflight
// nor a review of a refusal can be replayed as permission to open a viewer.
type MacLoginPurpose string

const (
	MacCheck  MacLoginPurpose = "check"
	MacReview MacLoginPurpose = "review"
	MacOpen   MacLoginPurpose = "open"
)

func MacLoginProof(nodeID string, challenge [32]byte, purpose MacLoginPurpose) []byte {
	return append([]byte("vrooli/mac-login/v2\x00"+string(purpose)+"\x00"+nodeID+"\x00"), challenge[:]...)
}
