package control

import (
	"bytes"
	"context"
	"fmt"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
)

var (
	// ErrDeviceTargetLocked means the screen stayed locked because no saved
	// unlock method could open it. The repair is to save one.
	ErrDeviceTargetLocked = fmt.Errorf("%w: it is locked and needs its unlock method", ErrDeviceTargetUnavailable)
	// ErrDeviceTargetUnlockRejected means the device refused the saved code.
	// It is never entered again until its owner saves a new one. Both remain
	// an unavailable screen to callers that do not offer the repair.
	ErrDeviceTargetUnlockRejected = fmt.Errorf("%w: it did not accept the saved unlock code", ErrDeviceTargetUnavailable)
)

// Why a saved unlock method will not be used until its owner acts.
const (
	UnlockRejected     = "rejected"
	UnlockCodeMissing  = "code_missing"
	UnlockStoreOffline = "store_unavailable"
)

// DeviceUnlock is how one device's lock screen opens. It names the method and
// never carries the code, which stays in the credential store.
type DeviceUnlock struct {
	Method    string                    `json:"method"`
	Attention string                    `json:"attention,omitempty"`
	Methods   []authdomain.UnlockMethod `json:"methods"`
}

func unlockCredential(id string) string { return authdomain.CredentialNamespace + id + "/unlock" }

// DeviceUnlock reads the saved method. A device with nothing saved opens with
// a swipe, which is also what Studio tries first.
func (s *Service) DeviceUnlock(ctx context.Context, id, owner string) (DeviceUnlock, error) {
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceUnlock{}, err
	}
	if s.auth == nil || !s.canPrepareDeviceTarget(ctx, record, owner) {
		return DeviceUnlock{}, ErrDeviceTargetPrepareForbidden
	}
	out := DeviceUnlock{Method: authdomain.MethodSwipe, Methods: authdomain.UnlockMethods()}
	candidate, reason := authdomain.UnlockCandidate(s.auth.List(ctx), id)
	method, known := authdomain.LookupUnlockMethod(candidate.Method)
	if reason == authdomain.NoProfile || !known {
		return out, nil
	}
	out.Method = method.ID
	switch status := s.auth.ProviderStatus(ctx, candidate); {
	case reason != "":
		out.Attention = UnlockRejected
	case status.ProviderState != "available":
		out.Attention = UnlockStoreOffline
	case !status.Configured:
		out.Attention = UnlockCodeMissing
	}
	return out, nil
}

// SetDeviceUnlock saves how this device unlocks and replaces what was saved
// before. The code goes straight to the credential store and is cleared from
// memory. Choosing swipe removes any saved code.
func (s *Service) SetDeviceUnlock(ctx context.Context, id, owner, methodID string, secret []byte) (DeviceUnlock, error) {
	defer clear(secret)
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceUnlock{}, err
	}
	if s.auth == nil || !s.canPrepareDeviceTarget(ctx, record, owner) {
		return DeviceUnlock{}, ErrDeviceTargetPrepareForbidden
	}
	method, known := authdomain.LookupUnlockMethod(methodID)
	if !known || method.Check(secret) != nil {
		return DeviceUnlock{}, ErrDeviceTargetInput
	}
	actor := deviceTargetPrepareActorPrefix + owner
	var previous []authdomain.Profile
	for _, profile := range s.auth.List(ctx) {
		if profile.DeviceID == id && profile.Status == authdomain.ProfileActive {
			previous = append(previous, profile)
		}
	}
	if method.Secret != authdomain.SecretNone {
		created, err := s.CreateAuthProfile(ctx, authdomain.Profile{DeviceID: id, Method: method.ID, CredentialIdentity: unlockCredential(id), CredentialField: method.ID}, actor)
		if err != nil {
			return DeviceUnlock{}, fmt.Errorf("%w: %w", ErrDeviceTargetUnavailable, err)
		}
		if _, err := s.ProvisionAuthCredential(ctx, created.ID, bytes.NewReader(secret), actor); err != nil {
			_, _ = s.RevokeAuthProfile(ctx, created.ID, actor)
			return DeviceUnlock{}, fmt.Errorf("%w: %w", ErrDeviceTargetUnavailable, err)
		}
	}
	removed := map[string]bool{}
	for _, profile := range previous {
		// Only this device's own entry is removed. A code another profile
		// shares, or the one just saved, stays.
		stale := profile.CredentialIdentity == unlockCredential(id) && (method.Secret == authdomain.SecretNone || profile.CredentialField != method.ID)
		if stale && !removed[profile.CredentialField] {
			removed[profile.CredentialField] = true
			_, _ = s.DeleteAuthCredential(ctx, profile.ID, actor)
		}
		_, _ = s.RevokeAuthProfile(ctx, profile.ID, actor)
	}
	return s.DeviceUnlock(ctx, id, owner)
}
