package profile

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // Bundled builds also need IANA data on hosts without it.
)

// TemporaryPriorities stores the relative weights and their local calendar scope.
type TemporaryPriorities struct {
	FromDate      string  `json:"fromDate"`
	ThroughDate   string  `json:"throughDate,omitempty"`
	SlotName      string  `json:"slotName,omitempty"`
	CostWeight    float64 `json:"costWeight"`
	EffortWeight  float64 `json:"effortWeight"`
	VarietyWeight float64 `json:"varietyWeight"`
	TimeZone      string  `json:"timeZone,omitempty"`
}

// Matches checks whether the saved scope covers a planner occurrence.
func (p *TemporaryPriorities) Matches(date, slot string) bool {
	return p != nil && p.FromDate <= date && date <= p.endDate() && (p.SlotName == "" || p.SlotName == slot)
}

// LocalDate resolves the current date in the override's time zone when set.
func (p *TemporaryPriorities) LocalDate(now time.Time) string {
	if p != nil && p.TimeZone != "" {
		if zone, err := time.LoadLocation(p.TimeZone); err == nil {
			now = now.In(zone)
		}
	}
	return now.Format(time.DateOnly)
}

func (p *TemporaryPriorities) Validate() error {
	if p == nil {
		return nil
	}
	from, fromErr := time.Parse(time.DateOnly, p.FromDate)
	through, throughErr := time.Parse(time.DateOnly, p.endDate())
	if fromErr != nil || throughErr != nil || from.Format(time.DateOnly) != p.FromDate || through.Format(time.DateOnly) != p.endDate() {
		return fmt.Errorf("%w: use YYYY-MM-DD local dates", ErrInvalidTemporaryPriorities)
	}
	if through.Before(from) || through.After(from.AddDate(0, 0, 30)) {
		return fmt.Errorf("%w: select an inclusive range of 1 to 31 days", ErrInvalidTemporaryPriorities)
	}
	if p.SlotName != "" && (!through.Equal(from) || p.SlotName != strings.TrimSpace(p.SlotName)) {
		return fmt.Errorf("%w: a meal slot requires one date and an exact slot name", ErrInvalidTemporaryPriorities)
	}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil || p.TimeZone == "Local" {
			return fmt.Errorf("%w: use an IANA time zone", ErrInvalidTemporaryPriorities)
		}
	}
	for _, value := range []float64{p.CostWeight, p.EffortWeight, p.VarietyWeight} {
		if !(value >= 0 && value <= 1) {
			return fmt.Errorf("%w: each weight must be between 0 and 1", ErrInvalidTemporaryPriorities)
		}
	}
	if p.CostWeight+p.EffortWeight+p.VarietyWeight == 0 {
		return fmt.Errorf("%w: at least one weight must be positive", ErrInvalidTemporaryPriorities)
	}
	return nil
}

func (p *TemporaryPriorities) endDate() string {
	if p.ThroughDate == "" {
		return p.FromDate
	}
	return p.ThroughDate
}
