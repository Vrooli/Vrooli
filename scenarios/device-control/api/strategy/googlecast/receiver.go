package googlecast

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
)

// SameReceiver accepts the two TCP discovery spellings of a Cast UUID.
func SameReceiver(left, right string) bool {
	if strings.EqualFold(left, right) {
		return left != ""
	}
	a, err := uuid.Parse(left)
	if err != nil {
		return false
	}
	b, err := uuid.Parse(right)
	return err == nil && a == b
}

// A retained signing key permits a direct, read-only check even when
// multicast is unavailable. First use and older profiles must resolve the
// selected ID again. Neither an endpoint nor a friendly name is an ID.
func (s *Strategy) probe(ctx context.Context, saved Device) (Device, error) {
	if _, err := identity.NewClaim(string(identity.CastID), saved.IdentityKey, s.ID(), "observed"); err != nil {
		return Device{}, errReceiverProof
	}
	tested := ""
	if saved.PeerSHA256 != "" {
		if raw, err := hex.DecodeString(saved.PeerSHA256); err != nil || len(raw) != sha256.Size {
			return Device{}, errReceiverProof
		}
	}
	if saved.PeerSHA256 != "" && saved.Endpoint != "" {
		if err := s.probeStatus(ctx, &saved); err == nil {
			return saved, nil
		}
		tested = saved.Endpoint
	}
	if err := ctx.Err(); err != nil {
		return Device{}, err
	}
	advertised, err := s.discoveredDevices(ctx)
	if err != nil {
		return Device{}, err
	}
	var match Device
	for _, d := range advertised {
		id := d.IdentityKey
		if id == "" {
			id = d.ID
		}
		if !SameReceiver(saved.IdentityKey, id) {
			continue
		}
		if match.Endpoint != "" && match.Endpoint != d.Endpoint {
			return Device{}, errors.New("multiple Cast services claim this receiver identity")
		}
		match = d
	}
	if match.Endpoint != "" {
		for _, d := range advertised {
			if d.Endpoint == match.Endpoint && d.InventoryID() != match.InventoryID() {
				return Device{}, errReceiverProof
			}
		}
	}
	if match.Endpoint == "" {
		return Device{}, errors.New("selected Cast receiver was not found")
	}
	match.IdentityKey = saved.IdentityKey
	match.PeerSHA256 = saved.PeerSHA256
	for _, endpoint := range append([]string{match.Endpoint}, match.alternatives...) {
		if err := ctx.Err(); err != nil {
			return Device{}, err
		}
		if endpoint == tested {
			continue
		}
		match.Endpoint = endpoint
		if err := s.probeStatus(ctx, &match); err == nil {
			return match, nil
		}
	}
	return Device{}, errReceiverProof
}

func (s *Strategy) probeStatus(ctx context.Context, d *Device) error {
	attempt, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	if s.client != nil {
		_, err := s.client.Status(attempt)
		return err
	}
	var key string
	c := wireClient{endpoint: d.Endpoint, expectedKey: d.PeerSHA256, recordKey: func(v string) { key = v }}
	reply, err := c.request(attempt, receiverNS, castRequest{Type: "GET_STATUS"}, "receiver-0")
	if err != nil {
		return err
	}
	if len(reply.Status) == 0 || key == "" {
		return errReceiverProof
	}
	status, _ := decodeCastStatus(reply.Status)
	_ = status
	d.PeerSHA256 = key
	return nil
}
