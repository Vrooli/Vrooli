package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

// [REQ:PLAN-P1-007]
func TestNoochPrepSharesCalendarConstraintsOnProductionWorkspace(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "nooch-prep-fixture-owner", testAudience, now.Add(time.Hour))
	other := workspaceJWT(t, key, "nooch-prep-fixture-other", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	cal := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	monday := now.AddDate(0, 0, 1)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	mealDate := monday.Format(time.DateOnly)
	active := 10
	first := sourceintake.Delivery{CommandKey: uuid.NewString(), Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{
			AppID: sourceintake.NutritionPlannerSource, ObjectType: "meal_prep", ObjectID: "nooch-disposable-meal",
			SourceRevision: "plan-1", Sequence: 1,
		},
		Title: "Meal preparation", Kind: "human_work", Attention: "exclusive",
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &active}},
		Timing: &sourceintake.Timing{Zone: "UTC", PreferredDate: mealDate},
		Constraints: &sourceintake.Constraints{
			Version: "plan-1", ValidatedAt: now, ValidUntil: now.Add(14 * 24 * time.Hour), AllowedActions: []string{"reserve_prep"},
		},
	}}
	revisedActive := 15
	second := first
	second.CommandKey = uuid.NewString()
	second.Intent.Source.Sequence = 2
	second.Intent.Source.SourceRevision = "plan-2"
	constraints := *first.Intent.Constraints
	constraints.Version = "plan-2"
	second.Intent.Constraints = &constraints
	second.Intent.Effort = &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &revisedActive}}
	fixturePayload := func(path string, dst *sourceintake.Delivery) json.RawMessage {
		t.Helper()
		if path == "" {
			payload, err := json.Marshal(dst)
			require.NoError(t, err)
			return payload
		}
		payload, err := os.ReadFile(path)
		require.NoError(t, err)
		*dst = sourceintake.Delivery{}
		require.NoError(t, json.Unmarshal(payload, dst))
		return payload
	}
	firstBytes := fixturePayload(os.Getenv("PLANNER_NOOCH_PREP_BEFORE"), &first)
	secondBytes := fixturePayload(os.Getenv("PLANNER_NOOCH_PREP_REVISED"), &second)
	require.Equal(t, first.Intent.Source.ObjectID, second.Intent.Source.ObjectID)
	require.Equal(t, sourceintake.NutritionPlannerSource, first.Intent.Source.AppID)
	require.Equal(t, sourceintake.NutritionPlannerSource, second.Intent.Source.AppID)
	require.Greater(t, second.Intent.Source.Sequence, first.Intent.Source.Sequence)
	mealDate = first.Intent.Timing.PreferredDate
	require.Equal(t, mealDate, second.Intent.Timing.PreferredDate)
	mealDay, err := time.Parse(time.DateOnly, mealDate)
	require.NoError(t, err)

	const unrelated = "Fixture confidential busy event"
	_, err = cal.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{
		IdempotencyKey: "nooch-unrelated-event", Event: &calv1.CalendarEvent{
			Title: unrelated, Availability: "busy", Timezone: "UTC",
			StartAt: mealDay.Add(10 * time.Hour).Format(time.RFC3339), EndAt: mealDay.Add(10*time.Hour + 30*time.Minute).Format(time.RFC3339),
		},
	}, owner))
	require.NoError(t, err)
	root := sourceintakeH.Root + "/intents"
	var entry sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root, owner, firstBytes, http.StatusOK, &entry)
	require.Equal(t, "pending", entry.State)
	reissued := first
	freshTiming := *first.Intent.Timing
	freshTiming.Zone = "Asia/Tokyo"
	reissued.Intent.Timing = &freshTiming
	retry := sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, root, owner, reissued, http.StatusOK, &retry)
	require.Equal(t, entry.ID, retry.ID, "the saved meal revision survives a producer browser timezone change")
	path := root + "/" + entry.ID
	noop := sourceCall(t, server, http.MethodPost, path+"/preview", owner,
		sourceintake.Placement{Date: mealDate, Start: 600}, http.StatusConflict, nil)
	require.NotContains(t, string(noop), unrelated)
	sourceCall(t, server, http.MethodPost, path+"/preview", owner,
		sourceintake.Placement{Date: mealDay.AddDate(0, 0, 1).Format(time.DateOnly), Start: 660}, http.StatusBadRequest, nil)
	slot := sourceintake.Placement{Date: mealDate, Start: 660}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, slot, http.StatusOK, &preview)
	require.Equal(t, *first.Intent.Effort.Remaining.Central, preview.Duration)
	apply := sourceintake.Apply{Placement: slot, CommandKey: "accept-nooch-prep", Digest: preview.Digest}

	sourceCall(t, server, http.MethodPost, root, owner, secondBytes, http.StatusOK, &entry)
	sourceCall(t, server, http.MethodPost, path+"/apply", owner, apply, http.StatusConflict, nil)
	getAllocations := func() []*calv1.Allocation {
		t.Helper()
		response, err := cal.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: mealDate, EndLocalDate: mealDate}, owner))
		require.NoError(t, err)
		return response.Msg.GetAllocations()
	}
	require.Empty(t, getAllocations())
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, slot, http.StatusOK, &preview)
	apply.Digest = preview.Digest
	sourceCall(t, server, http.MethodPost, path+"/apply", owner, apply, http.StatusOK, &entry)
	require.Equal(t, "scheduled", entry.State)
	require.Equal(t, second.Intent.Source.SourceRevision, entry.Reservation.SourceRevision)
	require.Equal(t, *second.Intent.Effort.Remaining.Central, entry.Reservation.Duration)
	accepted := getAllocations()
	require.Len(t, accepted, 1)
	require.Equal(t, entry.AllocationID, accepted[0].GetId())
	require.Equal(t, "Nooch meal prep", accepted[0].GetSourceLabel())

	var visible []sourceintake.Entry
	sourceCall(t, server, http.MethodGet, root+"?source="+sourceintake.AgentManagerSource, owner, nil, http.StatusOK, &visible)
	require.Empty(t, visible)
	sourceCall(t, server, http.MethodGet, root+"?source="+sourceintake.NutritionPlannerSource, owner, nil, http.StatusOK, &visible)
	require.Len(t, visible, 1)
	require.Equal(t, entry.ID, visible[0].ID)
	sourceCall(t, server, http.MethodGet, path+"?source="+sourceintake.NutritionPlannerSource, other, nil, http.StatusNotFound, nil)

	var replay sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path+"/apply", owner, apply, http.StatusOK, &replay)
	require.Equal(t, entry.AllocationID, replay.AllocationID)
	release := sourceintake.Release{CommandKey: "release-nooch-prep", AllocationRevision: entry.AllocationRevision}
	sourceCall(t, server, http.MethodPost, path+"/release", owner, release, http.StatusOK, nil)
	require.Empty(t, getAllocations())
}

type droppedSourceReply struct {
	transport http.RoundTripper
	lost      error
}

func (drop droppedSourceReply) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := drop.transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if err := response.Body.Close(); err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fixture import returned %d", response.StatusCode)
	}
	return nil, drop.lost
}

// [REQ:PLAN-P1-007]
func TestNoochPrepImportResumesAfterLostReplyAcrossBrowserTimezones(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "nooch-retry-owner", testAudience, now.Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	profiles := workspaceconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	profile, err := profiles.GetProfile(ctx, workspaceRequest(&workspacev1.GetProfileRequest{}, owner))
	require.NoError(t, err)
	_, err = profiles.UpdateProfile(ctx, workspaceRequest(&workspacev1.UpdateProfileRequest{
		Timezone: "America/New_York", WeekStart: "monday", DailyCapacityMinutes: 480,
		ReserveMinutes: 60, FocusSessionMinutes: 45, ExpectedRevision: profile.Msg.GetProfile().GetRevision(),
	}, owner))
	require.NoError(t, err)
	date := now.AddDate(0, 0, 3).Format(time.DateOnly)
	active := 10
	delivery := sourceintake.Delivery{CommandKey: uuid.NewString(), Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{
			AppID: sourceintake.NutritionPlannerSource, ObjectType: "meal_prep", ObjectID: uuid.NewString(),
			SourceRevision: "saved-meal-1", Sequence: 1,
		},
		Title: "Meal preparation", Kind: "human_work", Attention: "exclusive",
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &active}},
		Timing: &sourceintake.Timing{PreferredDate: date},
		Constraints: &sourceintake.Constraints{
			Version: "saved-meal-1", ValidatedAt: now, ValidUntil: now.Add(7 * 24 * time.Hour), AllowedActions: []string{"reserve_prep"},
		},
	}}

	path := sourceintakeH.Root + "/intents"
	payload, err := json.Marshal(delivery)
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, bytes.NewReader(payload))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+owner)
	request.Header.Set("Content-Type", "application/json")
	lost := errors.New("fixture discarded committed source response")
	client := http.Client{Transport: droppedSourceReply{transport: server.Client().Transport, lost: lost}}
	_, err = client.Do(request)
	require.ErrorIs(t, err, lost)

	var entries []sourceintake.Entry
	sourceCall(t, server, http.MethodGet, path+"?source="+sourceintake.NutritionPlannerSource, owner, nil, http.StatusOK, &entries)
	require.Len(t, entries, 1, "the lost reply had already committed")
	require.Empty(t, entries[0].Intent.Timing.Zone)
	retried := delivery
	retried.Intent.Timing = &sourceintake.Timing{PreferredDate: date, Zone: "Asia/Tokyo"}
	var entry sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path, owner, retried, http.StatusOK, &entry)
	require.Equal(t, entries[0].ID, entry.ID)
	require.Empty(t, entry.Intent.Timing.Zone)

	// Recreate the exact durable form written before browser timezone became
	// transport context. Preserve that receipt, then resume from a new client.
	legacy := delivery
	legacy.Intent.Timing = &sourceintake.Timing{PreferredDate: date, Zone: "UTC"}
	oldBody, err := json.Marshal(legacy.Intent)
	require.NoError(t, err)
	oldFingerprint := fmt.Sprintf("%x", sha256.Sum256(oldBody))
	files, err := filepath.Glob(filepath.Join(root, "workspaces", "*.db"))
	require.NoError(t, err)
	require.Len(t, files, 2)
	for _, file := range files {
		if filepath.Base(file) == "routing.db" {
			continue
		}
		db, err := sql.Open("sqlite", file)
		require.NoError(t, err)
		defer db.Close()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, "UPDATE scheduling_source_intents SET intent_json=? WHERE id=?", string(oldBody), entry.ID)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, "UPDATE scheduling_source_deliveries SET fingerprint=? WHERE source_id=? AND command_key=?",
			oldFingerprint, sourceintake.NutritionPlannerSource, legacy.CommandKey)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
	}
	sourceCall(t, server, http.MethodPost, path, owner, delivery, http.StatusOK, &entry)
	require.Equal(t, entries[0].ID, entry.ID)
	require.Equal(t, "UTC", entry.Intent.Timing.Zone, "the legacy record is retained")
	tampered := delivery
	tampered.Intent.Title = "Materially altered prep"
	sourceCall(t, server, http.MethodPost, path, owner, tampered, http.StatusConflict, nil)

	entryPath := path + "/" + entry.ID
	placement := sourceintake.Placement{Date: date, Start: 660}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, entryPath+"/preview", owner, placement, http.StatusOK, &preview)
	apply := sourceintake.Apply{Placement: placement, Digest: preview.Digest, CommandKey: uuid.NewString()}
	sourceCall(t, server, http.MethodPost, entryPath+"/apply", owner, apply, http.StatusOK, &entry)
	require.Equal(t, "America/New_York", entry.Reservation.Timezone)
	var replay sourceintake.Entry
	sourceCall(t, server, http.MethodPost, entryPath+"/apply", owner, apply, http.StatusOK, &replay)
	require.Equal(t, entry.AllocationID, replay.AllocationID)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	accepted, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, accepted.Msg.GetAllocations(), 1)
}

// [REQ:PLAN-P1-007]
func TestNoochPrepWithdrawalPreservesHoldAndRetiresSourceIdentity(t *testing.T) {
	now := time.Now().UTC()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "retired-meal-owner", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	cal := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	date := now.AddDate(0, 0, 3).Format(time.DateOnly)
	active := 10
	first := sourceintake.Delivery{CommandKey: uuid.NewString(), Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{
			AppID: sourceintake.NutritionPlannerSource, ObjectType: "meal_prep", ObjectID: uuid.NewString(),
			SourceRevision: "saved-slot-1", Sequence: 1,
		},
		Title: "Meal preparation", Kind: "human_work", Attention: "exclusive",
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &active}},
		Timing: &sourceintake.Timing{PreferredDate: date},
		Constraints: &sourceintake.Constraints{
			Version: "saved-slot-1", ValidatedAt: now, ValidUntil: now.Add(14 * 24 * time.Hour), AllowedActions: []string{"reserve_prep"},
		},
	}}
	remove := sourceintake.Delivery{CommandKey: uuid.NewString(), Intent: sourceintake.Intent{
		SchemaVersion: 1, Removed: true, Source: first.Intent.Source,
	}}
	remove.Intent.Source.Sequence = 2
	remove.Intent.Source.SourceRevision = "retired-slot-2"
	replacement := first
	replacement.CommandKey = uuid.NewString()
	replacement.Intent.Source.ObjectID = uuid.NewString()
	replacement.Intent.Source.Sequence = 3
	replacement.Intent.Source.SourceRevision = "saved-slot-3"
	for _, fixture := range []struct {
		name     string
		delivery *sourceintake.Delivery
	}{
		{"PLANNER_NOOCH_RETIRE_ACTIVE", &first},
		{"PLANNER_NOOCH_RETIRE_WITHDRAWN", &remove},
		{"PLANNER_NOOCH_RETIRE_REPLACEMENT", &replacement},
	} {
		if fixturePath := os.Getenv(fixture.name); fixturePath != "" {
			payload, err := os.ReadFile(fixturePath)
			require.NoError(t, err)
			*fixture.delivery = sourceintake.Delivery{}
			require.NoError(t, json.Unmarshal(payload, fixture.delivery))
		}
	}
	date = first.Intent.Timing.PreferredDate
	require.Equal(t, first.Intent.Source.ObjectID, remove.Intent.Source.ObjectID)
	require.Greater(t, remove.Intent.Source.Sequence, first.Intent.Source.Sequence)
	require.NotEqual(t, first.Intent.Source.ObjectID, replacement.Intent.Source.ObjectID)
	require.Equal(t, date, replacement.Intent.Timing.PreferredDate)

	path := sourceintakeH.Root + "/intents"
	var pending sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path, owner, first, http.StatusOK, &pending)
	itemPath := path + "/" + pending.ID
	slot := sourceintake.Placement{Date: date, Start: 660}
	var preview sourceintake.Preview
	sourceCall(t, server, http.MethodPost, itemPath+"/preview", owner, slot, http.StatusOK, &preview)
	apply := sourceintake.Apply{Placement: slot, CommandKey: uuid.NewString(), Digest: preview.Digest}
	var accepted sourceintake.Entry
	sourceCall(t, server, http.MethodPost, itemPath+"/apply", owner, apply, http.StatusOK, &accepted)
	require.NotEmpty(t, accepted.AllocationID)

	var removed sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path, owner, remove, http.StatusOK, &removed)
	require.Equal(t, "needs_review", removed.State)
	require.Equal(t, accepted.AllocationID, removed.AllocationID)
	require.Equal(t, accepted.AllocationRevision, removed.AllocationRevision)
	sourceCall(t, server, http.MethodPost, itemPath+"/preview", owner, slot, http.StatusConflict, nil)
	var replay sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path, owner, remove, http.StatusOK, &replay)
	require.Equal(t, removed, replay)
	sourceCall(t, server, http.MethodPost, path, owner, first, http.StatusOK, &replay)
	require.Equal(t, removed, replay)

	occupancy := func() []*calv1.Allocation {
		t.Helper()
		out, err := cal.ListAllocations(t.Context(), workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
		require.NoError(t, err)
		return out.Msg.GetAllocations()
	}
	require.Len(t, occupancy(), 1)
	release := sourceintake.Release{CommandKey: uuid.NewString(), AllocationRevision: removed.AllocationRevision}
	var released sourceintake.Entry
	sourceCall(t, server, http.MethodPost, itemPath+"/release", owner, release, http.StatusOK, &released)
	require.Equal(t, "withdrawn", released.State)
	require.Empty(t, occupancy())
	var newMeal sourceintake.Entry
	sourceCall(t, server, http.MethodPost, path, owner, replacement, http.StatusOK, &newMeal)
	require.Equal(t, "pending", newMeal.State)
	require.NotEqual(t, released.ID, newMeal.ID)
	replay = sourceintake.Entry{}
	sourceCall(t, server, http.MethodPost, path, owner, first, http.StatusOK, &replay)
	require.Equal(t, released, replay)
	sourceCall(t, server, http.MethodPost, path+"/"+newMeal.ID+"/preview", owner, slot, http.StatusOK, &preview)
}
