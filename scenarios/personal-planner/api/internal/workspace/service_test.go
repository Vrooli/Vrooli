package workspace

import (
	"context"
	"errors"
	"math"
	"strconv"
	"testing"
	"time"
)

type fakeRepo struct {
	profile      Profile
	input        UpdateInput
	availability Availability
}

func (f *fakeRepo) Get(context.Context) (Profile, error) { return f.profile, nil }
func (f *fakeRepo) Update(_ context.Context, input UpdateInput) (Profile, error) {
	f.input = input
	f.profile.Revision++
	f.profile.Timezone = input.Timezone
	f.profile.WeekStart = input.WeekStart
	f.profile.ReserveMinutes = input.ReserveMinutes
	f.profile.FocusSessionMinutes = input.FocusSessionMinutes
	return f.profile, nil
}

func (f *fakeRepo) GetPreferences(context.Context) (Preferences, error) {
	return DefaultPreferences(), nil
}

func (f *fakeRepo) UpdatePreferences(context.Context, UpdatePreferencesInput) (Preferences, error) {
	return DefaultPreferences(), nil
}

func (f *fakeRepo) ListAvailability(context.Context) (Availability, error) {
	return f.availability, nil
}

func (f *fakeRepo) ReplaceAvailability(_ context.Context, input AvailabilityInput) (Availability, error) {
	f.availability = Availability{Windows: input.Windows, Exceptions: input.Exceptions, Revision: f.profile.Revision + 1}
	return f.availability, nil
}

func TestServiceUpdatePersistsExplicitPlanningProfile(t *testing.T) {
	repo := &fakeRepo{profile: Profile{Revision: 1, DailyCapacityMinutes: 420, UpdatedAt: time.Unix(1, 0)}}
	p, err := NewService(repo).Update(context.Background(), UpdateInput{
		Timezone: "America/New_York", WeekStart: "monday",
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Timezone != "America/New_York" || p.DailyCapacityMinutes != 420 || repo.input.ReserveMinutes != 60 {
		t.Fatalf("profile=%#v input=%#v", p, repo.input)
	}
}

func TestServiceRejectsAmbiguousAvailability(t *testing.T) {
	repo := &fakeRepo{profile: Profile{Revision: 3}}
	_, err := NewService(repo).ReplaceAvailability(context.Background(), AvailabilityInput{
		ExpectedRevision: 3,
		Windows: []AvailabilityWindow{
			{Weekday: 1, StartMinute: 540, EndMinute: 660, Timezone: "UTC"},
			{Weekday: 1, StartMinute: 600, EndMinute: 720, Timezone: "UTC"},
		},
	})
	if err == nil {
		t.Fatal("expected overlapping windows to be rejected")
	}
}

func TestServiceRejectsCrossMidnightAvailabilityWindowBeforeWrite(t *testing.T) {
	repo := &fakeRepo{profile: Profile{Revision: 3}}
	_, err := NewService(repo).ReplaceAvailability(context.Background(), AvailabilityInput{
		ExpectedRevision: 3,
		Windows: []AvailabilityWindow{{
			Weekday: 1, StartMinute: 22 * 60, EndMinute: 2 * 60, Timezone: "America/New_York",
		}},
	})
	var invalid ErrInvalidAvailability
	if !errors.As(err, &invalid) || invalid.Field != "windows[0].interval" {
		t.Fatalf("expected cross-midnight window to be rejected as an invalid interval, got %v", err)
	}
	if len(repo.availability.Windows) != 0 {
		t.Fatal("cross-midnight window reached the repository")
	}
}

func TestServiceAcceptsProtectedException(t *testing.T) {
	repo := &fakeRepo{profile: Profile{Revision: 3}}
	a, err := NewService(repo).ReplaceAvailability(context.Background(), AvailabilityInput{
		ExpectedRevision: 3,
		Windows:          []AvailabilityWindow{{Weekday: 1, StartMinute: 540, EndMinute: 1020, Timezone: "America/New_York"}},
		Exceptions:       []AvailabilityException{{Date: "2026-09-21", StartMinute: 720, EndMinute: 780, Kind: "protected", Reason: "school pickup"}},
	})
	if err != nil || len(a.Exceptions) != 1 || a.Exceptions[0].Kind != "protected" {
		t.Fatalf("availability=%#v err=%v", a, err)
	}
}

func TestServiceValidatesNativeAvailabilityPriorityBeforeWrite(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("native int already has the wire field's width")
	}
	repo := &fakeRepo{profile: Profile{Revision: 3}}
	invalid := []int64{math.MinInt32 - 1, math.MaxInt32 + 1}
	for _, value := range invalid {
		_, err := NewService(repo).ReplaceAvailability(t.Context(), AvailabilityInput{
			ExpectedRevision: 3,
			Windows: []AvailabilityWindow{
				{Weekday: 1, StartMinute: 540, EndMinute: 660, Timezone: "UTC", Priority: int(value)},
			},
		})
		var boundErr ErrInvalidAvailability
		if !errors.As(err, &boundErr) || boundErr.Field != "windows[0].priority" {
			t.Fatalf("expected invalid priority, got %v", err)
		}
	}
	if len(repo.availability.Windows) != 0 {
		t.Fatal("out-of-range priority reached the repository")
	}
}

func TestServiceRejectsUnsafeProfileValues(t *testing.T) {
	cases := []UpdateInput{
		{Timezone: "Not/AZone", WeekStart: "monday", ReserveMinutes: 60, FocusSessionMinutes: 45},
		{Timezone: "UTC", WeekStart: "tuesday", ReserveMinutes: 60, FocusSessionMinutes: 45},
		// The reserve may not exceed the longest day the hours allow (D2).
		{Timezone: "UTC", WeekStart: "monday", ReserveMinutes: 31, FocusSessionMinutes: 45},
		{Timezone: "UTC", WeekStart: "monday", ReserveMinutes: 60, FocusSessionMinutes: 4},
	}
	for _, input := range cases {
		if _, err := NewService(&fakeRepo{profile: Profile{DailyCapacityMinutes: 30}}).Update(context.Background(), input); err == nil {
			t.Fatalf("expected validation error for %#v", input)
		}
	}
}
