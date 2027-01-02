package workspace

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

type Service interface {
	Get(context.Context) (Profile, error)
	Update(context.Context, UpdateInput) (Profile, error)
	ListAvailability(context.Context) (Availability, error)
	ReplaceAvailability(context.Context, AvailabilityInput) (Availability, error)
	GetPreferences(context.Context) (Preferences, error)
	UpdatePreferences(context.Context, UpdatePreferencesInput) (Preferences, error)
}

func (s *service) GetPreferences(ctx context.Context) (Preferences, error) {
	return s.repo.GetPreferences(ctx)
}

func (s *service) UpdatePreferences(ctx context.Context, in UpdatePreferencesInput) (Preferences, error) {
	return s.repo.UpdatePreferences(ctx, in)
}

func (s *service) ListAvailability(ctx context.Context) (Availability, error) {
	return s.repo.ListAvailability(ctx)
}

func (s *service) ReplaceAvailability(ctx context.Context, in AvailabilityInput) (Availability, error) {
	for i, w := range in.Windows {
		if w.Weekday < 1 || w.Weekday > 7 {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("windows[%d].weekday", i), "must be between 1 and 7"}
		}
		if w.StartMinute < 0 || w.EndMinute > 1440 || w.StartMinute >= w.EndMinute {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("windows[%d].interval", i), "must be within 00:00-24:00 and start before end"}
		}
		if w.Priority < math.MinInt32 || w.Priority > math.MaxInt32 {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("windows[%d].priority", i), "is outside the supported numeric range"}
		}
		if _, err := timeLoadLocation(w.Timezone); err != nil {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("windows[%d].timezone", i), "must be an IANA timezone"}
		}
	}
	for i, e := range in.Exceptions {
		if e.StartMinute < 0 || e.EndMinute > 1440 || e.StartMinute >= e.EndMinute {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("exceptions[%d].interval", i), "must be within 00:00-24:00 and start before end"}
		}
		if e.Kind != "protected" && e.Kind != "extra" {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("exceptions[%d].kind", i), "must be protected or extra"}
		}
		if _, err := time.Parse("2006-01-02", e.Date); err != nil {
			return Availability{}, ErrInvalidAvailability{fmt.Sprintf("exceptions[%d].date", i), "must be YYYY-MM-DD"}
		}
	}
	current, err := s.repo.Get(ctx)
	if err != nil {
		return Availability{}, err
	}
	// The reserve is kept on working days; a week with every day off has none.
	if longest := LongestDayMinutes(in.Windows); longest > 0 && current.ReserveMinutes > longest {
		return Availability{}, ErrInvalidAvailability{"windows", fmt.Sprintf("your longest day (%d minutes) is shorter than the %d-minute reserve; lower the reserve first", longest, current.ReserveMinutes)}
	}
	for i := range in.Windows {
		for j := i + 1; j < len(in.Windows); j++ {
			a, b := in.Windows[i], in.Windows[j]
			if a.Weekday == b.Weekday && a.EffectiveStartDate == b.EffectiveStartDate && a.EffectiveEndDate == b.EffectiveEndDate && a.StartMinute < b.EndMinute && b.StartMinute < a.EndMinute {
				return Availability{}, ErrInvalidAvailability{"windows", "overlapping intervals need distinct effective dates or priority"}
			}
		}
	}
	return s.repo.ReplaceAvailability(ctx, in)
}

type service struct{ repo Repository }

func NewService(repo Repository) Service { return &service{repo: repo} }

func (s *service) Get(ctx context.Context) (Profile, error) { return s.repo.Get(ctx) }

func (s *service) Update(ctx context.Context, in UpdateInput) (Profile, error) {
	if strings.TrimSpace(in.Timezone) == "" {
		return Profile{}, ErrInvalidProfile{"timezone", "required"}
	}
	if _, err := timeLoadLocation(in.Timezone); err != nil {
		return Profile{}, ErrInvalidProfile{"timezone", "must be an IANA timezone"}
	}
	if in.WeekStart != "monday" && in.WeekStart != "sunday" {
		return Profile{}, ErrInvalidProfile{"week_start", "must be monday or sunday"}
	}
	if in.FocusSessionMinutes < 5 || in.FocusSessionMinutes > 240 {
		return Profile{}, ErrInvalidProfile{"focus_session_minutes", "must be between 5 and 240"}
	}
	if in.DefaultFlexibleMinutes != 0 && (in.DefaultFlexibleMinutes < 5 || in.DefaultFlexibleMinutes > 480) {
		return Profile{}, ErrInvalidProfile{"default_flexible_minutes", "must be between 5 and 480"}
	}
	current, err := s.repo.Get(ctx)
	if err != nil {
		return Profile{}, err
	}
	if in.ReserveMinutes < 0 || in.ReserveMinutes > 24*60 || current.DailyCapacityMinutes > 0 && in.ReserveMinutes > current.DailyCapacityMinutes {
		return Profile{}, ErrInvalidProfile{"reserve_minutes", fmt.Sprintf("must be between 0 and your longest day (%d minutes)", current.DailyCapacityMinutes)}
	}
	return s.repo.Update(ctx, in)
}

var timeLoadLocation = func(name string) (*time.Location, error) { return time.LoadLocation(name) }

// LongestDayMinutes is the daily capacity the weekly hours imply (D2): the
// longest ISO weekday's merged working time, 0 when every day is off.
func LongestDayMinutes(windows []AvailabilityWindow) int {
	var days [8][1440]bool
	for _, w := range windows {
		if w.Weekday < 1 || w.Weekday > 7 {
			continue
		}
		for minute := max(w.StartMinute, 0); minute < min(w.EndMinute, 1440); minute++ {
			days[w.Weekday][minute] = true
		}
	}
	longest := 0
	for _, day := range days[1:] {
		total := 0
		for _, open := range day {
			if open {
				total++
			}
		}
		longest = max(longest, total)
	}
	return longest
}
