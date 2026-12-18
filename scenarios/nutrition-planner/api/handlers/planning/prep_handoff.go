package planning

import (
	"time"

	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/workspace"
)

type prepHandoffSnapshot struct {
	Revision    string                    `json:"revision"`
	Sequence    int64                     `json:"sequence"`
	ValidatedAt time.Time                 `json:"validatedAt"`
	ValidUntil  time.Time                 `json:"validUntil"`
	Meals       []prepHandoffMeal         `json:"meals"`
	Withdrawn   []internal.PrepWithdrawal `json:"withdrawn,omitempty"`
}

type prepHandoffMeal struct {
	internal.PrepSlot
	ObjectID      string `json:"objectId"`
	ActiveMinutes int    `json:"activeMinutes"`
}

func savedPrepHandoff(owner workspace.Workspace, plan internal.SavedPlanSnapshot, kitchen profile.Snapshot, prep internal.PrepWorkload) *prepHandoffSnapshot {
	revision, sequence := internal.PrepObservationRevision(owner.Revision, plan.Revision, kitchen.Revision)
	canProjectActive := sequence > 0 && !plan.UpdatedAt.IsZero() && (kitchen.Revision == 0 || !kitchen.UpdatedAt.IsZero())
	if !canProjectActive {
		if len(plan.Withdrawals) == 0 {
			return nil
		}
		for _, withdrawal := range plan.Withdrawals {
			if withdrawal.Sequence > sequence {
				revision, sequence = withdrawal.Revision, withdrawal.Sequence
			}
		}
	}
	observedAt := plan.UpdatedAt
	for _, editedAt := range []time.Time{owner.UpdatedAt, kitchen.UpdatedAt} {
		if editedAt.After(observedAt) {
			observedAt = editedAt
		}
	}
	snapshot := &prepHandoffSnapshot{
		Revision:    revision,
		Sequence:    sequence,
		ValidatedAt: observedAt.UTC(),
		ValidUntil:  observedAt.UTC().Add(30 * 24 * time.Hour),
		Meals:       []prepHandoffMeal{},
		Withdrawn:   plan.Withdrawals,
	}
	if !canProjectActive {
		return snapshot
	}
	generations := make(map[internal.PrepSlot]int64, len(plan.Withdrawals))
	for _, withdrawn := range plan.Withdrawals {
		generations[withdrawn.PrepSlot] = withdrawn.Generation + 1
	}
	for _, day := range prep.Days {
		active := make(map[string]int)
		for _, task := range day.Tasks {
			active[task.SlotName] += task.ActiveMinutes
		}
		for _, meal := range day.Meals {
			minutes := active[meal.SlotName]
			if meal.Revision <= 0 || meal.LeftoverFrom != nil || meal.Unknown != "" || minutes < 1 || minutes > 480 {
				continue
			}
			slot := internal.PrepSlot{Date: day.Date, SlotName: meal.SlotName}
			snapshot.Meals = append(snapshot.Meals, prepHandoffMeal{
				PrepSlot:      slot,
				ObjectID:      internal.PrepObjectID(owner.ID, slot, generations[slot]),
				ActiveMinutes: minutes,
			})
		}
	}
	if len(snapshot.Meals) == 0 && len(snapshot.Withdrawn) == 0 {
		return nil
	}
	return snapshot
}
