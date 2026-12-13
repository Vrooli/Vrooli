package fasting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type Schedule struct {
	ID              string
	Revision        int64
	WorkspaceID     string
	StartDate       string
	StartTime       string
	Timezone        string
	DurationMinutes int
	Weekdays        []int
	EndDate         string
	Active          bool
	CreatedAt       time.Time
	IdempotencyKey  string `json:"-"`
}

type ErrIdempotencyConflict struct{ Key string }

func (e ErrIdempotencyConflict) Error() string {
	return fmt.Sprintf("fast schedule idempotency key %q was reused with different content", e.Key)
}

type Occurrence struct {
	ScheduleID       string
	ScheduleRevision int64
	StartAt          time.Time
	EndAt            time.Time
	Timezone         string
}

type UpdateInput struct {
	WorkspaceID, ID      string
	ExpectedRevision     int64
	StartDate, StartTime string
	Timezone             string
	DurationMinutes      int
	Weekdays             []int
	EndDate              string
	Active               bool
}

type Repository interface {
	Create(context.Context, Schedule) (Schedule, error)
	List(context.Context, string) ([]Schedule, error)
	Update(context.Context, UpdateInput) (Schedule, error)
}

type ErrConflict struct {
	ID               string
	Expected, Actual int64
}

func (e ErrConflict) Error() string {
	return fmt.Sprintf("fast schedule %q revision conflict: expected %d, actual %d", e.ID, e.Expected, e.Actual)
}

type ErrNotFound struct{ ID string }

func (e ErrNotFound) Error() string { return fmt.Sprintf("fast schedule %q not found", e.ID) }

func Validate(schedule Schedule) error {
	if schedule.WorkspaceID == "" {
		return fmt.Errorf("workspace_id: required")
	}
	start, err := time.Parse(time.DateOnly, schedule.StartDate)
	if err != nil || start.Format(time.DateOnly) != schedule.StartDate {
		return fmt.Errorf("start_date: must be YYYY-MM-DD")
	}
	if _, err := time.Parse("15:04", schedule.StartTime); err != nil {
		return fmt.Errorf("start_time: must be HH:MM")
	}
	if _, err := time.LoadLocation(schedule.Timezone); err != nil {
		return fmt.Errorf("timezone: must be a valid IANA timezone")
	}
	if schedule.DurationMinutes < 1 || schedule.DurationMinutes > 2880 {
		return fmt.Errorf("duration_minutes: must be between 1 and 2880")
	}
	if schedule.EndDate != "" {
		if len(schedule.Weekdays) == 0 {
			return fmt.Errorf("end_date: one-off fasts do not repeat")
		}
		end, err := time.Parse(time.DateOnly, schedule.EndDate)
		if err != nil || end.Format(time.DateOnly) != schedule.EndDate || end.Before(start) {
			return fmt.Errorf("end_date: must be on or after start_date")
		}
	}
	seen := make(map[int]bool, len(schedule.Weekdays))
	for _, weekday := range schedule.Weekdays {
		if weekday < 0 || weekday > 6 || seen[weekday] {
			return fmt.Errorf("weekdays: values must be unique integers from 0 (Sunday) through 6 (Saturday)")
		}
		seen[weekday] = true
	}
	return nil
}

func Generate(schedules []Schedule, fromDate, toDate string) ([]Occurrence, error) {
	start, err := time.Parse(time.DateOnly, fromDate)
	if err != nil || start.Format(time.DateOnly) != fromDate {
		return nil, fmt.Errorf("from_date: must be YYYY-MM-DD")
	}
	end, err := time.Parse(time.DateOnly, toDate)
	if err != nil || end.Format(time.DateOnly) != toDate || end.Before(start) {
		return nil, fmt.Errorf("to_date: must be an ordered YYYY-MM-DD date")
	}
	if end.Sub(start) > 61*24*time.Hour {
		return nil, fmt.Errorf("date_range: fasting occurrences are limited to 62 days")
	}
	var out []Occurrence
	for _, schedule := range schedules {
		if !schedule.Active {
			continue
		}
		if err := Validate(schedule); err != nil {
			return nil, fmt.Errorf("schedule %s: %w", schedule.ID, err)
		}
		location, _ := time.LoadLocation(schedule.Timezone)
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			date := day.Format(time.DateOnly)
			if date < schedule.StartDate || schedule.EndDate != "" && date > schedule.EndDate {
				continue
			}
			if len(schedule.Weekdays) > 0 && !hasWeekday(schedule.Weekdays, int(day.Weekday())) {
				continue
			}
			clock, _ := time.Parse("15:04", schedule.StartTime)
			startAt := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, location)
			if startAt.Format("2006-01-02 15:04") != date+" "+schedule.StartTime {
				return nil, fmt.Errorf("schedule %s: start_time falls in a daylight-saving gap on %s", schedule.ID, date)
			}
			out = append(out, Occurrence{ScheduleID: schedule.ID, ScheduleRevision: schedule.Revision, StartAt: startAt, EndAt: startAt.Add(time.Duration(schedule.DurationMinutes) * time.Minute), Timezone: schedule.Timezone})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartAt.Before(out[j].StartAt) })
	return out, nil
}

func hasWeekday(weekdays []int, candidate int) bool {
	for _, day := range weekdays {
		if day == candidate {
			return true
		}
	}
	return false
}

func encode(schedule Schedule) (string, error) {
	raw, err := json.Marshal(schedule)
	return string(raw), err
}

func requestHash(schedule Schedule) (string, error) {
	schedule.ID = ""
	schedule.Revision = 0
	schedule.CreatedAt = time.Time{}
	schedule.IdempotencyKey = ""
	raw, err := json.Marshal(schedule)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

func decode(raw string) (Schedule, error) {
	var schedule Schedule
	err := json.Unmarshal([]byte(raw), &schedule)
	return schedule, err
}
