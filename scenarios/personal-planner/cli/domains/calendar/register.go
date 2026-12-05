package calendar

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

const GroupName = "calendar"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]cliapp.PrimitiveHandler{
		"CalendarService.ListTodayAllocations":        cliapp.ProtoList(h.todayCall, h.todayReport),
		"CalendarService.ListEvents":                  cliapp.ProtoList(h.listEventsCall, h.listEventsReport),
		"CalendarService.GetEvent":                    cliapp.ProtoList(h.getEventCall, h.eventReport),
		"CalendarService.GetEventCommandStatus":       cliapp.ProtoList(h.eventStatusCall, h.eventStatusReport),
		"CalendarService.CreateEvent":                 cliapp.ProtoMutation(h.createEventCall, h.createEventReport),
		"CalendarService.UpdateEvent":                 cliapp.ProtoMutation(h.updateEventCall, h.updateEventReport),
		"CalendarService.CreateAllocation":            cliapp.ProtoMutation(h.assignDayCall, h.assignDayReport),
		"CalendarService.ChangeAllocation":            cliapp.ProtoMutation(h.changeAllocationCall, h.changeAllocationReport),
		"CalendarService.UndoProposal":                cliapp.ProtoMutation(h.undoProposalCall, h.undoProposalReport),
		"CalendarService.CarryForwardAllocation":      cliapp.ProtoMutation(h.carryForwardCall, h.carryForwardReport),
		"CalendarService.PreviewAllocation":           cliapp.ProtoList(h.previewPlacementCall, h.previewPlacementReport),
		"CalendarService.ApplyAllocationProposal":     cliapp.ProtoMutation(h.applyPlacementCall, h.applyPlacementReport),
		"CalendarService.PreviewSchedule":             cliapp.ProtoList(h.previewScheduleCall, h.previewScheduleReport),
		"CalendarService.StartSchedulePreview":        cliapp.ProtoMutation(h.startSchedulePreviewCall, h.schedulePreviewMutationReport),
		"CalendarService.GetSchedulePreviewJob":       cliapp.ProtoList(h.getSchedulePreviewJobCall, h.schedulePreviewJobReport),
		"CalendarService.CancelSchedulePreviewJob":    cliapp.ProtoMutation(h.cancelSchedulePreviewJobCall, h.schedulePreviewMutationReport),
		"CalendarService.ApplyScheduleProposal":       cliapp.ProtoMutation(h.applyScheduleCall, h.applyScheduleReport),
		"CalendarService.ListRoutines":                cliapp.ProtoList(h.listRoutinesCall, h.listRoutinesReport),
		"CalendarService.CreateRoutine":               cliapp.ProtoMutation(h.createRoutineCall, h.createRoutineReport),
		"CalendarService.ListRoutineOccurrences":      cliapp.ProtoList(h.occurrencesCall, h.occurrencesReport),
		"CalendarService.SkipRoutineOccurrence":       cliapp.ProtoMutation(h.skipOccurrenceCall, h.skipOccurrenceReport),
		"CalendarService.RescheduleRoutineOccurrence": cliapp.ProtoMutation(h.rescheduleOccurrenceCall, h.rescheduleOccurrenceReport),
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("calendar: load from manifest: %w", err)
	}
	return group, nil
}
