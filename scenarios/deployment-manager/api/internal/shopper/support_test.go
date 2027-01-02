package shopper

import (
	"context"
	"deployment-manager/shared"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func supportAttempt(t *testing.T, s *Service, c Candidate, boot, fail string) *ramp.JourneyResult {
	t.Helper()
	guest := fresh()
	guest.isolation.BootID = boot
	guest.observe = func(id string, o *Observation) error {
		o.DownloadSHA256 = c.Digest
		o.CurrentVersion = c.Version
		if fail == id {
			o.Warning = true
			o.Found = false
		}
		return nil
	}
	r, err := New(s.db, guest).Run(t.Context(), c)
	require.NoError(t, err)
	if fail == "" {
		require.Equal(t, ramp.DispositionPass, r.Disposition)
	} else {
		require.Equal(t, ramp.DispositionFailed, r.Disposition)
	}
	return r
}

func TestSupportWalkLinks(t *testing.T) {
	ctx := t.Context()
	s := New(testDB(t), nil)
	original := supportAttempt(t, s, target, "original", "opens")
	id := original.Walk.ID
	_, err := s.PrepareRepair(ctx, id, "operator", func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) { return "repair", nil })
	require.NoError(t, err)
	read := func(ids []string) []shared.SupportWalk {
		rows, err := s.SupportWalks(ctx, target.App, target.Shop, ids)
		require.NoError(t, err)
		return rows
	}
	want := shared.SupportWalk{WalkID: id, Shop: target.Shop, Platform: target.Platform, Version: target.Version, Digest: target.Digest, Step: "opens", TaskID: "repair", State: "failed"}
	require.Equal(t, []shared.SupportWalk{want}, read(nil))
	require.Empty(t, read([]string{}))
	next := target
	next.Version = "3"
	next.Digest = strings.Repeat("d", 64)
	passed := supportAttempt(t, s, next, "retry", "")
	want.LatestVersion, want.LatestDigest, want.LatestWalkID, want.State = next.Version, next.Digest, passed.Walk.ID, "passed"
	for i := range 2 {
		c := target
		if i == 0 {
			c.Shop = "linux"
		} else {
			c.App = "other"
		}
		foreign := supportAttempt(t, s, c, fmt.Sprint(i), "opens")
		require.Equal(t, []shared.SupportWalk{want}, read([]string{id, foreign.Walk.ID, passed.Walk.ID}))
	}
	supportAttempt(t, s, next, "earlier failure", "finds")
	require.Equal(t, "unchecked", read([]string{id})[0].State)
	for i := range 11 {
		supportAttempt(t, s, next, fmt.Sprintf("failure-%d", i), "opens")
	}
	require.Len(t, read(nil), 10)
	require.Equal(t, "failed", read([]string{id})[0].State)
}

func TestSupportWalkRejectsInvalidRechecks(t *testing.T) {
	for name, change := range map[string]func(*ramp.JourneyResult, *ramp.JourneyResult){
		"same boot":  func(a, b *ramp.JourneyResult) { b.Walk.BootID = a.Walk.BootID },
		"overlap":    func(a, b *ramp.JourneyResult) { b.CreatedAt = a.CreatedAt },
		"identity":   func(a, b *ramp.JourneyResult) { b.ScenarioName = "other" },
		"action":     func(a, b *ramp.JourneyResult) { b.Steps[2].Action = "different" },
		"expected":   func(a, b *ramp.JourneyResult) { b.Steps[2].ExpectedState = "saved" },
		"incomplete": func(a, b *ramp.JourneyResult) { b.Steps[5].Evidence = nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := New(testDB(t), nil)
			a := supportAttempt(t, s, target, "first", "opens")
			b := supportAttempt(t, s, target, "next", "")
			change(a, b)
			require.NoError(t, s.finish(t.Context(), b))
			rows, err := s.SupportWalks(t.Context(), target.App, target.Shop, nil)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Equal(t, "unchecked", rows[0].State)
			a.Steps[2].Evidence = nil
			require.NoError(t, s.finish(t.Context(), a))
			rows, err = s.SupportWalks(t.Context(), target.App, target.Shop, nil)
			require.NoError(t, err)
			require.Empty(t, rows)
		})
	}
}

func TestDamagedFailureCannotDriveSupportOrRepair(t *testing.T) {
	for name, damage := range map[string]func(*ramp.JourneyResult){
		"wrong failure reason":     func(r *ramp.JourneyResult) { r.Steps[2].Decision.Reason = "Unrelated"; r.Walk.Reason = "Unrelated" },
		"missing measurement":      func(r *ramp.JourneyResult) { r.Steps[2].Decision.Measurements = nil },
		"partial log":              func(r *ramp.JourneyResult) { r.Walk.DestinationsIncomplete = true },
		"wrong file before launch": func(r *ramp.JourneyResult) { r.Walk.DownloadSHA256 = strings.Repeat("e", 64) },
		"missing offer":            func(r *ramp.JourneyResult) { r.Steps[0].Decision.Offer = nil },
		"reordered download":       func(r *ramp.JourneyResult) { r.Steps[1].StartedAt = r.CreatedAt.Add(-1) },
		"late failure":             func(r *ramp.JourneyResult) { r.Steps[2].CompletedAt = r.CompletedAt.Add(1) },
	} {
		t.Run(name, func(t *testing.T) {
			s := New(testDB(t), nil)
			r := supportAttempt(t, s, target, "original", "opens")
			damage(r)
			data, err := json.Marshal(r)
			require.NoError(t, err)
			_, err = s.db.ExecContext(t.Context(), "UPDATE shopper_walks SET result=? WHERE id=?", data, r.Walk.ID)
			require.NoError(t, err)
			choices, err := s.SupportWalks(t.Context(), target.App, target.Shop, nil)
			require.NoError(t, err)
			require.Empty(t, choices)
			_, err = s.PrepareRepair(t.Context(), r.Walk.ID, "operator", func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error) {
				t.Fatal("prepared an unverified task")
				return "", nil
			})
			require.ErrorIs(t, err, ErrRepairConflict)
		})
	}
}

func TestWrongDownloadRemainsRepairableAtDownloadStep(t *testing.T) {
	guest := fresh()
	guest.observe = func(id string, o *Observation) error {
		if id == "gets" {
			o.DownloadSHA256 = strings.Repeat("e", 64)
		}
		return nil
	}
	s := New(testDB(t), guest)
	r, err := s.Run(t.Context(), target)
	require.NoError(t, err)
	status, err := s.RepairStatus(t.Context(), r)
	require.NoError(t, err)
	require.NotNil(t, status)
	require.Equal(t, "gets", status.Step)
	choices, err := s.SupportWalks(t.Context(), target.App, target.Shop, nil)
	require.NoError(t, err)
	require.Len(t, choices, 1)
	require.Equal(t, "gets", choices[0].Step)
}
