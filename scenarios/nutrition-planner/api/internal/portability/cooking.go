package portability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/cooking"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/recipe"
)

const cookingSessionRecordKind = "cooking_session"
const cookingOmission = "cooking_sessions"

type CookingSnapshot struct {
	CapturedAt time.Time         `json:"capturedAt"`
	Sessions   []cooking.Session `json:"sessions"`
}

type cookingRecord struct {
	WorkspaceID      string          `json:"workspaceId"`
	RecipeID         string          `json:"recipeId"`
	RecipeRevision   int64           `json:"recipeRevision"`
	MethodID         string          `json:"methodId"`
	Scale            string          `json:"scale"`
	CurrentStepIndex int             `json:"currentStepIndex"`
	CompletedSteps   []string        `json:"completedSteps"`
	Timers           []cooking.Timer `json:"timers"`
	Status           string          `json:"status"`
	ActualYield      string          `json:"actualYield,omitempty"`
	YieldUnit        string          `json:"yieldUnit,omitempty"`
	CapturedAt       time.Time       `json:"capturedAt"`
	StartedAt        time.Time       `json:"startedAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
	FinishedAt       time.Time       `json:"finishedAt,omitzero"`
}

func readCookingSnapshot(ctx context.Context, db database.SQLExecutor, workspaceID string) (*CookingSnapshot, error) {
	sessions, err := cooking.ReadSessions(ctx, db, workspaceID)
	if err != nil {
		return nil, err
	}
	return &CookingSnapshot{Sessions: sessions}, nil
}

func appendCookingRecords(out *Export, workspaceID string, snapshot *CookingSnapshot) error {
	if snapshot == nil {
		return nil
	}
	out.Manifest.RecordKinds = append(out.Manifest.RecordKinds, cookingSessionRecordKind)
	for _, s := range snapshot.Sessions {
		if s.WorkspaceID != workspaceID {
			return fmt.Errorf("cooking session %q does not belong to the exported workspace", s.ID)
		}
		value := cookingRecord{
			WorkspaceID: s.WorkspaceID, RecipeID: s.RecipeID, RecipeRevision: s.RecipeRevision,
			MethodID: s.MethodID, Scale: s.Scale, CurrentStepIndex: s.CurrentStepIndex,
			CompletedSteps: s.CompletedSteps, Timers: s.Timers, Status: s.Status, ActualYield: s.ActualYield,
			YieldUnit: s.YieldUnit, StartedAt: s.StartedAt, UpdatedAt: s.UpdatedAt, FinishedAt: s.FinishedAt,
			CapturedAt: snapshot.CapturedAt.UTC(),
		}
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		record := Record{Kind: cookingSessionRecordKind, ID: s.ID, Revision: s.Version, Data: data}
		if err := validateCookingRecord(record); err != nil {
			return fmt.Errorf("cooking session %q: %w", s.ID, err)
		}
		out.Records = append(out.Records, record)
	}
	return nil
}

func validateCookingRecord(record Record) error {
	_, _, err := readCookingRecord(record)
	return err
}

func readCookingRecord(record Record) (cooking.Session, time.Time, error) {
	var value cookingRecord
	if err := json.Unmarshal(record.Data, &value); err != nil {
		return cooking.Session{}, time.Time{}, err
	}
	if strings.TrimSpace(record.ID) == "" || record.Revision < 1 || strings.TrimSpace(value.WorkspaceID) == "" ||
		strings.TrimSpace(value.RecipeID) == "" || value.RecipeRevision < 1 || strings.TrimSpace(value.MethodID) == "" ||
		!positiveCookingAmount(value.Scale) || value.CurrentStepIndex < 0 || value.CurrentStepIndex > math.MaxInt32 {
		return cooking.Session{}, time.Time{}, errors.New("invalid cooking session identity, recipe pin, scale or step")
	}
	if value.CapturedAt.IsZero() || value.StartedAt.IsZero() || value.UpdatedAt.Before(value.StartedAt) {
		return cooking.Session{}, time.Time{}, errors.New("invalid cooking session timestamps")
	}
	switch value.Status {
	case "active":
		if !value.FinishedAt.IsZero() || value.ActualYield != "" || value.YieldUnit != "" {
			return cooking.Session{}, time.Time{}, errors.New("an active cooking session cannot have finish facts")
		}
	case "finished":
		if value.FinishedAt.Before(value.StartedAt) || value.UpdatedAt.Before(value.FinishedAt) ||
			(value.ActualYield != "" && (strings.TrimSpace(value.YieldUnit) == "" || !positiveCookingAmount(value.ActualYield))) {
			return cooking.Session{}, time.Time{}, errors.New("invalid cooking session finish time or measured yield")
		}
	default:
		return cooking.Session{}, time.Time{}, errors.New("invalid cooking session status")
	}
	seenTimers := make(map[string]bool, len(value.Timers))
	for _, timer := range value.Timers {
		if strings.TrimSpace(timer.ID) == "" || seenTimers[timer.ID] || strings.TrimSpace(timer.StepID) == "" ||
			timer.DurationSeconds < 1 || timer.OriginalDurationSeconds < 0 || timer.OriginalDurationSeconds > timer.DurationSeconds ||
			timer.ElapsedSeconds < 0 || timer.StartedAt.IsZero() ||
			(!timer.ExpiredAt.IsZero() && (timer.ExpiredAt.Before(timer.StartedAt) || !timer.PausedAt.IsZero())) ||
			(!timer.PausedAt.IsZero() && timer.PausedAt.Before(timer.StartedAt)) {
			return cooking.Session{}, time.Time{}, errors.New("invalid cooking timer identity, time, elapsed seconds or duration")
		}
		seenTimers[timer.ID] = true
	}
	return cooking.Session{
		ID: record.ID, Version: record.Revision, WorkspaceID: value.WorkspaceID, RecipeID: value.RecipeID,
		RecipeRevision: value.RecipeRevision, MethodID: value.MethodID, Scale: value.Scale, CurrentStepIndex: value.CurrentStepIndex,
		CompletedSteps: value.CompletedSteps, Timers: value.Timers, Status: value.Status, ActualYield: value.ActualYield,
		YieldUnit: value.YieldUnit, StartedAt: value.StartedAt, UpdatedAt: value.UpdatedAt, FinishedAt: value.FinishedAt,
	}, value.CapturedAt, nil
}

func positiveCookingAmount(value string) bool {
	amount, err := decimalx.Parse(value)
	if err != nil {
		return false
	}
	ordered, err := decimalx.Compare(amount, decimalx.KnownInt(0))
	return err == nil && ordered > 0
}

func validateCookingReferences(envelope Export, sourceWorkspace string) error {
	if !containsString(envelope.Manifest.RecordKinds, cookingSessionRecordKind) {
		return nil
	}
	if containsString(envelope.Manifest.Omissions, cookingOmission) {
		return errors.New("workspace manifest both declares and omits cooking sessions")
	}
	type recipePin struct {
		id       string
		revision int64
	}
	recipes := make(map[recipePin][]recipe.Method)
	for _, record := range envelope.Records {
		if record.Kind != "recipe_revision" {
			continue
		}
		var revision Recipe
		if err := json.Unmarshal(record.Data, &revision); err != nil {
			return err
		}
		recipes[recipePin{revision.ID, revision.Revision}] = revision.Methods
	}
	sessions, err := cookingRecords(envelope, sourceWorkspace)
	if err != nil {
		return err
	}
	for _, captured := range sessions {
		session := captured.session
		if err := validateCookingMethod(session, recipes[recipePin{session.RecipeID, session.RecipeRevision}]); err != nil {
			return err
		}
	}
	return nil
}

type capturedCookingSession struct {
	session cooking.Session
	at      time.Time
}

func cookingRecords(envelope Export, sourceWorkspace string) ([]capturedCookingSession, error) {
	var sessions []capturedCookingSession
	seen := make(map[string]bool)
	for _, record := range envelope.Records {
		if record.Kind != cookingSessionRecordKind {
			continue
		}
		session, capturedAt, err := readCookingRecord(record)
		if err != nil {
			return nil, fmt.Errorf("cooking session %q: %w", record.ID, err)
		}
		if session.WorkspaceID != sourceWorkspace || seen[session.ID] {
			return nil, fmt.Errorf("cooking session %q has a mismatched workspace or duplicate identity", record.ID)
		}
		seen[session.ID] = true
		sessions = append(sessions, capturedCookingSession{session: session, at: capturedAt})
	}
	return sessions, nil
}

func validateCookingMethod(session cooking.Session, methods []recipe.Method) error {
	for _, method := range methods {
		if method.ID != session.MethodID {
			continue
		}
		if session.CurrentStepIndex > len(method.Steps) {
			return fmt.Errorf("cooking session %q has progress outside its pinned method", session.ID)
		}
		steps := make(map[string]bool, len(method.Steps))
		for _, step := range method.Steps {
			steps[step.ID] = true
		}
		for _, completed := range session.CompletedSteps {
			if !steps[completed] {
				return fmt.Errorf("cooking session %q has a completed step outside its pinned method", session.ID)
			}
		}
		for _, timer := range session.Timers {
			if !steps[timer.StepID] {
				return fmt.Errorf("cooking session %q has a timer outside its pinned method", session.ID)
			}
		}
		return nil
	}
	return fmt.Errorf("cooking session %q has an unavailable pinned recipe revision or method", session.ID)
}

func replaceCookingRecords(ctx context.Context, tx *sql.Tx, workspaceID string, envelope Export, recipeRemap map[string]string) error {
	if !containsString(envelope.Manifest.RecordKinds, cookingSessionRecordKind) {
		return nil
	}
	var sourceWorkspace string
	for _, record := range envelope.Records {
		if record.Kind == "workspace" {
			sourceWorkspace = record.ID
			break
		}
	}
	sessions, err := cookingRecords(envelope, sourceWorkspace)
	if err != nil {
		return err
	}
	repository := recipe.NewSQLiteRepository(tx, schedule.System())
	restored := make([]cooking.Session, 0, len(sessions))
	for _, captured := range sessions {
		session := captured.session
		if id := recipeRemap[session.RecipeID]; id != "" {
			session.RecipeID = id
		}
		pinned, err := repository.GetRevision(ctx, session.RecipeID, workspaceID, session.RecipeRevision)
		if err != nil {
			return fmt.Errorf("restore cooking session %q: %w", session.ID, err)
		}
		if err := validateCookingMethod(session, pinned.Methods); err != nil {
			return err
		}
		pauseRestoredTimers(&session, captured.at)
		restored = append(restored, session)
	}
	return cooking.ReplaceSessions(ctx, tx, workspaceID, restored)
}

func pauseRestoredTimers(session *cooking.Session, capturedAt time.Time) {
	// A running interval ends at capture. Transit and restore add no elapsed
	// time, and the original start and accumulated duration stay attributable.
	observedAt := capturedAt
	if session.Status == "finished" {
		observedAt = session.FinishedAt
	}
	for i := range session.Timers {
		timer := &session.Timers[i]
		if timer.PausedAt.IsZero() && timer.ExpiredAt.IsZero() {
			timer.PausedAt = observedAt
			if timer.PausedAt.Before(timer.StartedAt) {
				timer.PausedAt = timer.StartedAt
			}
		}
	}
}
