package forecasts

import "personal-planner/internal/goals"

type initiativeProjection struct {
	outlooks   []InitiativeOutlook
	workGroups map[string][]int
}

func projectInitiatives(snapshot Snapshot, horizonEnd string) initiativeProjection {
	if len(snapshot.InitiativeLinks) == 0 {
		return initiativeProjection{}
	}
	work := make(map[string]WorkDemand, len(snapshot.Work))
	for _, item := range snapshot.Work {
		work[item.ID] = item
	}
	projection := initiativeProjection{workGroups: make(map[string][]int)}
	byGoal := make(map[string]int)
	for _, link := range snapshot.InitiativeLinks {
		item, ok := work[link.WorkItemID]
		if !ok {
			continue
		}
		index, exists := byGoal[link.GoalID]
		if !exists {
			cutoff := horizonEnd
			if link.TargetDate != "" {
				cutoff = min(cutoff, link.TargetDate)
			}
			index = len(projection.outlooks)
			byGoal[link.GoalID] = index
			projection.outlooks = append(projection.outlooks, InitiativeOutlook{ID: link.GoalID, Title: link.Title, ThroughDate: cutoff})
		}
		projection.workGroups[item.ID] = append(projection.workGroups[item.ID], index)
		if item.Known {
			projection.outlooks[index].KnownMinutes += item.Remaining
		} else {
			projection.outlooks[index].UnknownWorkCount++
		}
	}
	return projection
}

// Each credit comes from the one shared simulation. A task linked to
// multiple goals can contribute progress to each without spending time twice.
func (p *initiativeProjection) credit(workID, date string, minutes int64) {
	if p == nil {
		return
	}
	for _, index := range p.workGroups[workID] {
		outlook := &p.outlooks[index]
		if date <= outlook.ThroughDate {
			outlook.CoveredMinutes += minutes
		}
	}
}

func (p initiativeProjection) results() []InitiativeOutlook {
	for i := range p.outlooks {
		outlook := &p.outlooks[i]
		outlook.ShortfallMinutes = outlook.KnownMinutes - outlook.CoveredMinutes
	}
	return p.outlooks
}

func prioritizeInitiative(work []WorkDemand, links []goals.ForecastLink, id string) ([]WorkDemand, error) {
	linked := make(map[string]bool)
	for _, link := range links {
		if link.GoalID == id {
			linked[link.WorkItemID] = true
		}
	}
	ordered := make([]WorkDemand, 0, len(work))
	for _, item := range work {
		if linked[item.ID] {
			ordered = append(ordered, item)
		}
	}
	if len(ordered) == 0 {
		return nil, ErrInvalidInput{"the selected initiative has no open linked work in this workspace"}
	}
	for _, item := range work {
		if !linked[item.ID] {
			ordered = append(ordered, item)
		}
	}
	return ordered, nil
}
