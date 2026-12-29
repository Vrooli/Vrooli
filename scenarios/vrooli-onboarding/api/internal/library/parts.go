package library

import (
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/controlplane"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var partStates = map[controlplane.State]libraryv1.PartState{
	controlplane.StateRunning:      libraryv1.PartState_PART_STATE_AWAKE,
	controlplane.StateStarting:     libraryv1.PartState_PART_STATE_AWAKE,
	controlplane.StateAsleep:       libraryv1.PartState_PART_STATE_ASLEEP,
	controlplane.StateOff:          libraryv1.PartState_PART_STATE_OFF,
	controlplane.StateStopped:      libraryv1.PartState_PART_STATE_TROUBLE,
	controlplane.StateTrouble:      libraryv1.PartState_PART_STATE_TROUBLE,
	controlplane.StateNotInstalled: libraryv1.PartState_PART_STATE_NOT_INSTALLED,
}

const notLookedYet = "Nobody has looked at it yet."

func (now *look) addParts(engines []controlplane.Engine) {
	users := map[string][]*libraryv1.Link{}
	for _, app := range now.apps {
		if !now.inUse(app) {
			continue
		}
		for _, engine := range now.files.apps[app.Id].engines {
			users[engine.id] = append(users[engine.id], linkTo(app, engine.required))
		}
	}
	for _, engine := range engines {
		record := now.files.engines[engine.ID]
		part := &libraryv1.Part{
			Id: engine.ID, Name: engine.Name, Product: engine.Product, Job: engine.Job, State: partStates[engine.State],
			Trouble: engine.Trouble, NeededBy: users[engine.ID],
		}
		if part.Product == "" {
			part.Product = record.product
		}
		if part.Name == "" {
			part.Name = part.Product
		}
		if record.memoryLimit > 0 {
			part.MemoryLimitBytes = proto.Uint64(record.memoryLimit)
		}
		if engine.Slow && part.State == libraryv1.PartState_PART_STATE_AWAKE {
			part.State, part.Trouble = libraryv1.PartState_PART_STATE_SLOW, engine.SlowReason
		}
		if engine.ObservedAt.IsZero() {
			part.State, part.Trouble = libraryv1.PartState_PART_STATE_UNSPECIFIED, notLookedYet
		} else {
			part.ObservedAt = timestamppb.New(engine.ObservedAt)
		}
		now.parts = append(now.parts, part)
	}
	slices.SortFunc(now.parts, func(a, b *libraryv1.Part) int { return named(a.Name, a.Id, b.Name, b.Id) })
}

// addToolbox lists the programs that only run when called, with who asks for
// them: an app itself, or an engine that the app uses.
func (now *look) addToolbox(here func(command string) bool) {
	users := map[string]map[string]*libraryv1.Link{}
	ask := func(tool string, app *libraryv1.App, required bool) {
		if users[tool] == nil {
			users[tool] = map[string]*libraryv1.Link{}
		}
		if known := users[tool][app.Id]; known == nil || required {
			users[tool][app.Id] = linkTo(app, required)
		}
	}
	for _, app := range now.apps {
		if !now.inUse(app) {
			continue
		}
		record := now.files.apps[app.Id]
		for _, tool := range record.tools {
			ask(tool.id, app, tool.required)
		}
		for _, engine := range record.engines {
			ask(engine.id, app, engine.required)
			for _, tool := range now.files.engines[engine.id].tools {
				ask(tool.id, app, engine.required && tool.required)
			}
		}
	}
	for _, record := range now.files.tools {
		tool := &libraryv1.Tool{Id: record.id, Name: record.name, Line: record.line, Installed: slices.ContainsFunc(record.commands, here)}
		for _, link := range users[record.id] {
			tool.NeededBy = append(tool.NeededBy, link)
		}
		slices.SortFunc(tool.NeededBy, func(a, b *libraryv1.Link) int { return named(a.Name, a.Id, b.Name, b.Id) })
		now.toolbox = append(now.toolbox, tool)
	}
	slices.SortFunc(now.toolbox, func(a, b *libraryv1.Tool) int { return named(a.Name, a.Id, b.Name, b.Id) })
}

func (now *look) part(id string) *libraryv1.Part {
	for _, part := range now.parts {
		if part.Id == id {
			return part
		}
	}
	return nil
}

// down reports whether nothing can use this part now.
func down(part *libraryv1.Part) bool {
	switch part.GetState() {
	case libraryv1.PartState_PART_STATE_TROUBLE, libraryv1.PartState_PART_STATE_OFF, libraryv1.PartState_PART_STATE_NOT_INSTALLED:
		return true
	default:
		return false
	}
}

// measure adds what was measured. What was not measured stays absent: there is
// no estimate to fall back on.
func (now *look) measure(reading Reading) {
	apps, engines := map[string]uint64{}, map[string]uint64{}
	memory := &libraryv1.Memory{TotalBytes: reading.TotalBytes, FreeBytes: reading.FreeBytes, MeasuredAt: timestamppb.New(reading.At)}
	for _, unit := range reading.Units {
		if unit.Engine {
			memory.PartsBytes += unit.Bytes
			if id := owner(unit.Name, enginePieces, now.files.engines); id != "" {
				engines[id] += unit.Bytes
			}
			continue
		}
		memory.AppsBytes += unit.Bytes
		if id := owner(unit.Name, appPieces, now.files.apps); id != "" {
			apps[id] += unit.Bytes
		}
	}
	if used := memory.FreeBytes + memory.PartsBytes + memory.AppsBytes; reading.Units != nil && used < memory.TotalBytes {
		memory.YoursBytes = memory.TotalBytes - used
	}
	now.memory = memory
	for _, app := range now.apps {
		if bytes, ok := apps[app.Id]; ok {
			app.MemoryBytes = proto.Uint64(bytes)
		}
	}
	for _, part := range now.parts {
		if bytes, ok := engines[part.Id]; ok {
			part.MemoryBytes = proto.Uint64(bytes)
		}
	}
}

// The control plane names a process group after its owner and what it does there.
var (
	appPieces    = []string{"-start-"}
	enginePieces = []string{"-service", "-companion-"}
)

// owner finds whose process group this is. A copy of an app that runs for a test
// has a longer name and is nobody's here, so it never adds to the app's own figure.
func owner[T any](unit string, pieces []string, known map[string]T) string {
	for _, piece := range pieces {
		for at := strings.Index(unit, piece); at > 0; {
			if _, ok := known[unit[:at]]; ok {
				return unit[:at]
			}
			next := strings.Index(unit[at+1:], piece)
			if next < 0 {
				break
			}
			at += 1 + next
		}
	}
	return ""
}
