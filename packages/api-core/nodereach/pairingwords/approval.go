package pairingwords

import (
	"encoding/binary"
	"errors"
	"time"

	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	"google.golang.org/protobuf/proto"
)

const ChallengeSize = 32

// ApprovalProof binds a fresh worker challenge to the controller's decision
// and the original request. The worker uses its own submitted facts here.
// The controller reconstructs those facts from the approved row. Neither
// peer trusts identity fields copied out of the other's polling message.
func ApprovalProof(requestID, nodeID string, ask *pairingv1.RequestPairingRequest, until time.Time, challenge []byte) ([]byte, error) {
	if requestID == "" || nodeID == "" || ask.GetNodePublicKey() == "" || until.IsZero() || len(challenge) != ChallengeSize {
		return nil, errors.New("incomplete pairing approval")
	}
	facts, err := (proto.MarshalOptions{Deterministic: true}).Marshal(ask)
	if err != nil {
		return nil, err
	}
	proof := []byte("vrooli/bridge-pairing-approval/v1\x00")
	for _, field := range [][]byte{[]byte(requestID), []byte(nodeID), []byte(until.UTC().Format(time.RFC3339Nano)), facts} {
		proof = binary.BigEndian.AppendUint64(proof, uint64(len(field)))
		proof = append(proof, field...)
	}
	return append(proof, challenge...), nil
}
