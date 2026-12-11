package androidadb

import (
	"context"
	"regexp"

	"google.golang.org/protobuf/encoding/protowire"
)

const workspaceTVDisplayPowerProbe = "dumpsys display | grep -E '^[[:blank:]]+m(ScreenState|ScreenReady|ScreenUpdatePending|ActualState|StateChangeInProgress)='"

func (a *Adapter) readWorkspacePower(ctx context.Context, tv bool) error {
	if tv {
		displayPower := make(chan []byte, 1)
		go func() { displayPower <- a.readWorkspaceDisplayProbe(ctx, "shell", workspaceTVDisplayPowerProbe) }()
		power := a.readWorkspaceDisplayProbe(ctx, "shell", "-T", "dumpsys", "power", "--proto")
		service := workspaceTVPowerService(power)
		display := workspaceTVDisplayPower(<-displayPower)
		switch {
		case service == ErrWorkspaceDisplayUnready || display == ErrWorkspaceDisplayUnready:
			return ErrWorkspaceDisplayUnready
		case service == nil && display == nil:
			return nil
		}
	}
	return workspacePowerReady(string(a.readWorkspaceDisplayProbe(ctx, "shell", workspacePowerProbe)))
}

// The four scalar fields come from Android's PowerManagerServiceDumpProto.
// Android's ProtoOutputStream omits false booleans, so an absent
// is_wakefulness_changing is settled only when all positive fields are present.
func workspaceTVPowerService(data []byte) error {
	const (
		wakefulness = 3
		changing    = 4
		interactive = 15
		ready       = 36
	)
	values := make(map[protowire.Number]uint64, 4)
	for len(data) > 0 {
		field, kind, tagSize := protowire.ConsumeTag(data)
		if tagSize < 0 {
			return ErrWorkspaceDisplayUnavailable
		}
		data = data[tagSize:]
		valueSize := protowire.ConsumeFieldValue(field, kind, data)
		if valueSize < 0 {
			return ErrWorkspaceDisplayUnavailable
		}
		switch field {
		case wakefulness, changing, interactive, ready:
			if kind != protowire.VarintType {
				return ErrWorkspaceDisplayUnavailable
			}
			if _, duplicate := values[field]; duplicate {
				return ErrWorkspaceDisplayUnavailable
			}
			values[field], _ = protowire.ConsumeVarint(data)
		}
		data = data[valueSize:]
	}
	state, hasState := values[wakefulness]
	if hasState && (state == 0 || state == 3) || values[changing] == 1 {
		return ErrWorkspaceDisplayUnready
	}
	if state != 1 && state != 2 || values[changing] > 1 || values[interactive] != 1 || values[ready] != 1 {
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
