package androidadb

import (
	"context"
	"regexp"

	wirev1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/wire"
	"google.golang.org/protobuf/proto"
)

const workspaceTVDisplayPowerProbe = "dumpsys display | grep -E '^[[:blank:]]+m(ScreenState|ScreenReady|ScreenUpdatePending|ActualState|StateChangeInProgress)='"

// readWorkspaceTVPower classifies the TV fast power path from the protobuf
// dump and the display-engine section already collected by the combined probe
// transaction. Only firmware where both fast sources are inconclusive pays the
// generic text power dump as a third shell call.
func (a *Adapter) readWorkspaceTVPower(ctx context.Context, power []byte, engineDump string) error {
	service := workspaceTVPowerService(power)
	display := workspaceTVDisplayPower([]byte(engineDump))
	switch {
	case service == ErrWorkspaceDisplayUnready || display == ErrWorkspaceDisplayUnready:
		return ErrWorkspaceDisplayUnready
	case service == nil && display == nil:
		return nil
	}
	return workspacePowerReady(string(a.readWorkspaceDisplayProbe(ctx, "shell", workspacePowerProbe)))
}

// The four scalar fields come from Android's PowerManagerServiceDumpProto.
// Android's ProtoOutputStream omits false booleans, so an absent
// is_wakefulness_changing is settled only when all positive fields are present.
// The generated bounded schema ignores the rest of the platform dump and keeps
// presence explicit, so an absent field is never mistaken for a zero value.
func workspaceTVPowerService(data []byte) error {
	var dump wirev1.AndroidPowerDump
	if err := proto.Unmarshal(data, &dump); err != nil {
		return ErrWorkspaceDisplayUnavailable
	}
	changing := uint64(0)
	if dump.IsWakefulnessChanging != nil {
		changing = *dump.IsWakefulnessChanging
	}
	state := uint64(0)
	if dump.Wakefulness != nil {
		state = *dump.Wakefulness
		if state == 0 || state == 3 {
			return ErrWorkspaceDisplayUnready
		}
	}
	if changing == 1 {
		return ErrWorkspaceDisplayUnready
	}
	interactive := uint64(0)
	if dump.IsInteractive != nil {
		interactive = *dump.IsInteractive
	}
	ready := uint64(0)
	if dump.IsDisplayReady != nil {
		ready = *dump.IsDisplayReady
	}
	if dump.Wakefulness == nil || (state != 1 && state != 2) || changing > 1 || interactive != 1 || ready != 1 {
		return ErrWorkspaceDisplayUnavailable
	}
	return nil
}

var workspaceTVDisplayFields = regexp.MustCompile(`(?m)^[[:blank:]]+m(ScreenState|ScreenReady|ScreenUpdatePending|ActualState|StateChangeInProgress)=([[:alpha:]_]+)\r?$`)

func workspaceTVDisplayPower(data []byte) error {
	want := map[string]string{
		"ScreenState":           "ON",
		"ScreenReady":           "true",
		"ScreenUpdatePending":   "false",
		"ActualState":           "ON",
		"StateChangeInProgress": "false",
	}
	fields := workspaceTVDisplayFields.FindAllStringSubmatch(string(data), -1)
	for _, field := range fields {
		expected, exists := want[field[1]]
		if !exists {
			// Multiple display power controllers need the existing text guard.
			return ErrWorkspaceDisplayUnavailable
		}
		if field[2] != expected {
			return ErrWorkspaceDisplayUnready
		}
		delete(want, field[1])
	}
	if len(want) != 0 {
		return ErrWorkspaceDisplayUnavailable
	}
	return nil
}
