package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

const deviceTargetPrepareActorPrefix = "web-console:device-target-prepare:"
const deviceTargetPrepareTimeout = 30 * time.Second

var ErrDeviceTargetPrepareForbidden = errors.New("screen preparation is not authorized for this target")

var (
	prepareTargetID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	prepareOwnerID  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type workspacePrepareOwnerKey struct{}

// WithWorkspacePrepareOwner records the owner verified on the local workspace
// gateway. Neither the browser request nor the public Device Control API sets it.
func WithWorkspacePrepareOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, workspacePrepareOwnerKey{}, owner)
}

// ConfigureWorkspacePrepareOwners optionally restricts workspace Prepare to
// exact target and owner pairs. Any malformed policy denies all prepares.
func (s *Service) ConfigureWorkspacePrepareOwners(raw string) error {
	owners, err := parseWorkspacePrepareOwners(raw)
	if err != nil {
		owners = map[string]string{}
	}
	s.mu.Lock()
	s.workspacePrepareOwners = owners
	s.mu.Unlock()
	return err
}

func parseWorkspacePrepareOwners(raw string) (map[string]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	invalid := errors.New("workspace Prepare owners must be a JSON object with unique exact target IDs and lowercase SHA-256 owner hashes")
	decoder := json.NewDecoder(strings.NewReader(raw))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, invalid
	}
	owners := make(map[string]string)
	for decoder.More() {
		key, err := decoder.Token()
		id, _ := key.(string)
		if err != nil || !prepareTargetID.MatchString(id) || owners[id] != "" {
			return nil, invalid
		}
		var owner string
		if decoder.Decode(&owner) != nil || !prepareOwnerID.MatchString(owner) {
			return nil, invalid
		}
		owners[id] = owner
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') || decoder.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	return owners, nil
}

func (s *Service) canPrepareDeviceTarget(ctx context.Context, record devicedomain.Record, owner string) bool {
	if !prepareOwnerID.MatchString(owner) || !localAndroidTarget(record) || deviceFromRecord(record).Kind != "physical" ||
		record.Status == "unauthorized" || firstNonEmpty(record.ADBSerialClaim(), record.Serial) == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	localOwner, local := ctx.Value(workspacePrepareOwnerKey{}).(string)
	if local && localOwner != owner {
		return false
	}
	if s.workspacePrepareOwners != nil {
		return s.workspacePrepareOwners[record.ID] == owner
	}
	return local
}

func knownDeviceTargetScreen(state strategy.DeviceState) bool {
	return (state.ScreenState == "on" || state.ScreenState == "off") &&
		(state.LockState == "unlocked" || state.LockState == "locked")
}

func deviceTargetPrepareRoute(record devicedomain.Record, route string, adapter strategy.Strategy) bool {
	_, canControl := adapter.(strategy.ScreenController)
	_, canRead := adapter.(strategy.StateReader)
	_, canUnlock := adapter.(strategy.Unlocker)
	if !canControl || !canRead || !canUnlock {
		return false
	}
	if len(record.Transports) != 0 {
		for _, profile := range record.Transports {
			if profile.StrategyID == "android-adb" && firstNonEmpty(profile.Name, profile.StrategyID) == route {
				return profile.Capabilities[strategy.CapScreenControl].Status == strategy.StatusAvailable
			}
		}
		return false
	}
	for _, cap := range record.Capabilities {
		if cap.Name == strategy.CapScreenControl && cap.Status == strategy.StatusAvailable {
			return true
		}
	}
	return false
}

func (s *Service) deviceTargetPrepareProfile(ctx context.Context, id string) string {
	if s.auth == nil || ctx.Err() != nil {
		return ""
	}
	candidate, reason := authdomain.UnlockCandidate(s.auth.List(ctx), id)
	if method, known := authdomain.LookupUnlockMethod(candidate.Method); reason != "" || !known || method.Secret == authdomain.SecretNone {
		return ""
	}
	status := s.auth.ProviderStatus(ctx, candidate)
	if !status.Configured || status.ProviderState != "available" {
		return ""
	}
	return candidate.ID
}

// PrepareDeviceTarget uses an exclusive transient lease and the exact native
// workspace route, with credential selection and fulfillment kept here.
func (s *Service) PrepareDeviceTarget(ctx context.Context, id, owner string) (DeviceTarget, error) {
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTarget{}, err
	}
	if !s.canPrepareDeviceTarget(ctx, record, owner) {
		return DeviceTarget{}, ErrDeviceTargetPrepareForbidden
	}
	before, err := s.prepareDeviceTargetScreen(ctx, id, owner, "ready")
	if err != nil {
		return DeviceTarget{}, err
	}
	if before.LockState == "locked" {
		// It was locked when this workspace opened it, so it is locked again
		// once nobody here is using it.
		s.locks.owe(id, owner, time.Now())
	}
	return s.GetDeviceTarget(ctx, id, owner)
}

// prepareDeviceTargetScreen runs one verified screen operation, "ready" or
// "sleep", and reports the state it found.
func (s *Service) prepareDeviceTargetScreen(ctx context.Context, id, owner, operation string) (before strategy.DeviceState, err error) {
	return before, s.deviceTargetScreen(ctx, id, owner, operation, &before)
}

func (s *Service) deviceTargetScreen(ctx context.Context, id, owner, operation string, before *strategy.DeviceState) (err error) {
	lease, err := s.acquireSession(ctx, id, deviceTargetPrepareActorPrefix+owner, deviceTargetTTL, false)
	if errors.Is(err, ErrDeviceTargetBusy) {
		return ErrDeviceTargetBusy
	}
	if err != nil {
		return ErrDeviceTargetUnavailable
	}
	defer func() {

		if _, releaseErr := s.ReleaseContext(ctx, lease.ID); releaseErr != nil {
			err = ErrDeviceTargetUnavailable
		}
	}()
	opCtx, finish, err := s.registerSessionOperation(ctx, lease, id, deviceTargetPrepareTimeout)
	if err != nil {
		return ErrDeviceTargetUnavailable
	}
	defer finish()
	record, err := s.deviceTarget(id)
	if err != nil {
		return err
	}
	if !s.canPrepareDeviceTarget(opCtx, record, owner) {
		return ErrDeviceTargetPrepareForbidden
	}
	adapter, route := s.deviceTargetAdapter(record, false)
	if adapter == nil {
		adapter, route = s.deviceTargetRoute(record, false, false)
	}
	if !deviceTargetPrepareRoute(record, route, adapter) {
		return ErrDeviceTargetUnavailable
	}
	if native, ok := adapter.(*androidadb.Adapter); ok && native.VerifyWorkspaceWirelessIdentity(opCtx) != nil {
		return ErrDeviceTargetUnavailable
	}
	profileID := s.deviceTargetPrepareProfile(opCtx, id)
	request := ScreenRequest{AuthProfileID: profileID}
	result := ScreenResult{DeviceID: id, Operation: operation, Status: "unavailable", Transport: route}
	result, err = s.applyScreenOperation(opCtx, request, result, lease, adapter, true)
	*before = result.Before
	switch {
	case opCtx.Err() != nil:
		return ErrDeviceTargetUnavailable
	case err == nil && result.Status == "verified":
		return nil
	case result.After.LockState != "locked":
		return ErrDeviceTargetUnavailable
	case profileID == "":
		// A swipe did not open it, so it has a code nobody saved or one the
		// device already refused.
		return ErrDeviceTargetLocked
	}
	if profile, _ := s.auth.Get(opCtx, profileID); profile.LastOutcome == authdomain.OutcomeWrongCredential {
		return ErrDeviceTargetUnlockRejected
	}
	return ErrDeviceTargetUnavailable
}
