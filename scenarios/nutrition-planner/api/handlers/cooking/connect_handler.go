package cooking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cooking"

	internal "nutrition-planner/internal/cooking"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	"nutrition-planner/internal/planeligibility"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

type connectHandler struct {
	repo       internal.Repository
	recipes    recipe.Service
	profiles   profile.Service
	workspaces workspace.Service
	logger     *log.Logger
	clock      schedule.Clock
}

const expiryEventPrefix = "timer-expiry:"

func NewConnectHandler(repo internal.Repository, recipes recipe.Service, workspaces workspace.Service, logger *log.Logger, clocks ...schedule.Clock) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	clock := schedule.System()
	if len(clocks) > 0 && clocks[0] != nil {
		clock = clocks[0]
	}
	return &connectHandler{repo: repo, recipes: recipes, workspaces: workspaces, logger: logger, clock: clock}
}

func (h *connectHandler) scope(ctx context.Context, w string) error {
	ownerSubject := workspace.LocalOwnerSubject
	if w == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, w, ownerSubject); err != nil {
		var nf workspace.ErrNotFound
		var forbidden workspace.ErrForbidden
		if errors.As(err, &nf) {
			return connect.NewError(connect.CodeNotFound, err)
		}
		if errors.As(err, &forbidden) {
			return connect.NewError(connect.CodePermissionDenied, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *connectHandler) StartSession(ctx context.Context, req *connect.Request[v1.StartSessionRequest]) (*connect.Response[v1.SessionResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	scale, err := decimalx.Parse(m.Scale)
	if err != nil || scale.IsUnknown() || scale.IsZero() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("scale must be a known positive amount"))
	}
	zero, _ := decimalx.Parse("0")
	if cmp, _ := decimalx.Compare(scale, zero); cmp <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("scale must be positive"))
	}
	r, err := h.recipes.GetRevision(ctx, m.RecipeId, m.WorkspaceId, m.RecipeRevision)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	found := false
	for _, method := range r.Methods {
		if method.ID == m.MethodId {
			existing, lookupErr := h.repo.Get(ctx, m.WorkspaceId, m.SessionId)
			var sessionNotFound internal.ErrNotFound
			if lookupErr != nil && !errors.As(lookupErr, &sessionNotFound) {
				return nil, connect.NewError(connect.CodeInternal, lookupErr)
			}
			if lookupErr == nil && existing.RecipeID == r.ID && existing.RecipeRevision == r.Revision && existing.MethodID == method.ID && existing.Scale == m.Scale {
				if existing.Status == "abandoned" {
					return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this cooking session was abandoned; start a new session"))
				}
				if existing.Status == "paused" {
					existing.Status = "active"
					request, _ := json.Marshal(struct {
						Action  string `json:"action"`
						Session string `json:"session"`
						Version int64  `json:"version"`
					}{"resume", existing.ID, existing.Version})
					sum := sha256.Sum256(request)
					existing, lookupErr = h.repo.Save(ctx, m.WorkspaceId,
						fmt.Sprintf("resume:%s:%d", existing.ID, existing.Version), hex.EncodeToString(sum[:]), existing, existing.Version)
					if lookupErr != nil {
						return nil, connect.NewError(connect.CodeAborted, lookupErr)
					}
				}
				return connect.NewResponse(&v1.SessionResponse{Session: toProto(existing)}), nil
			}
			if method.MaxBatchServings != "" {
				if err := h.validateReviewedMethod(ctx, r, method, scale); err != nil {
					return nil, err
				}
			}
			found = true
			break
		}
	}
	if !found {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("method_id is not present in the pinned recipe revision"))
	}
	s, err := h.repo.Create(ctx, internal.Session{ID: m.SessionId, WorkspaceID: m.WorkspaceId, RecipeID: m.RecipeId, RecipeRevision: m.RecipeRevision, MethodID: m.MethodId, Scale: m.Scale, StartedAt: h.clock.Now().UTC()})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&v1.SessionResponse{Session: toProto(s)}), nil
}

func (h *connectHandler) validateReviewedMethod(ctx context.Context, item recipe.Recipe, method recipe.Method, scale decimalx.Decimal) error {
	if !method.FitsOneRun(scale, item.CanonicalYield) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the selected method's reviewed capacity is "+method.MaxBatchServings+" servings per run"))
	}
	var saved profile.Profile
	if h.profiles != nil {
		var err error
		saved, err = h.profiles.Get(ctx, item.WorkspaceID)
		var notFound profile.ErrNotFound
		if err != nil && !errors.As(err, &notFound) {
			return connect.NewError(connect.CodeInternal, err)
		}
	}
	decision := eligibility.Evaluate(planeligibility.ProfileEvidence(saved), planeligibility.CandidateEvidence(item))
	if !slices.Contains(decision.ViableMethodIDs, method.ID) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the selected method does not fit the saved kitchen equipment and rules"))
	}
	return nil
}

func (h *connectHandler) GetSession(ctx context.Context, req *connect.Request[v1.GetSessionRequest]) (*connect.Response[v1.SessionResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	s, err := h.repo.Get(ctx, req.Msg.WorkspaceId, req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&v1.SessionResponse{Session: toProto(s)}), nil
}

// SyncTimers uses the server clock to record elapsed timers. Concurrent
// requests converge through the same session version and event receipt.
func (h *connectHandler) SyncTimers(ctx context.Context, req *connect.Request[v1.GetSessionRequest]) (*connect.Response[v1.SessionResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	for range 3 {
		s, err := h.repo.Get(ctx, m.WorkspaceId, m.SessionId)
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		now := h.clock.Now().UTC()
		changed := false
		if s.Status == "active" {
			for i := range s.Timers {
				if s.Timers[i].PersistExpiry(now) {
					changed = true
				}
			}
		}
		if !changed {
			return connect.NewResponse(&v1.SessionResponse{Session: toProto(s), ServerNow: now.Format(time.RFC3339Nano)}), nil
		}
		event := fmt.Sprintf("%s%d", expiryEventPrefix, s.Version)
		receipt, _ := json.Marshal(s.Timers)
		sum := sha256.Sum256(receipt)
		saved, err := h.repo.Save(ctx, m.WorkspaceId, event, hex.EncodeToString(sum[:]), s, s.Version)
		if err == nil {
			return connect.NewResponse(&v1.SessionResponse{Session: toProto(saved), ServerNow: now.Format(time.RFC3339Nano)}), nil
		}
		var conflict internal.ErrConflict
		if !errors.As(err, &conflict) {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	return nil, connect.NewError(connect.CodeAborted, internal.ErrConflict{ID: m.SessionId})
}

func (h *connectHandler) ListSessions(ctx context.Context, req *connect.Request[v1.ListSessionsRequest]) (*connect.Response[v1.ListSessionsResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	ss, err := h.repo.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListSessionsResponse{Sessions: make([]*v1.CookingSession, 0, len(ss))}
	for _, s := range ss {
		out.Sessions = append(out.Sessions, toProto(s))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) SaveSession(ctx context.Context, req *connect.Request[v1.SaveSessionRequest]) (*connect.Response[v1.SessionResponse], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if strings.HasPrefix(m.EventId, expiryEventPrefix) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timer expiry events are assigned by the server"))
	}
	s, err := h.repo.Get(ctx, m.WorkspaceId, m.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	recipeRevision, err := h.recipes.GetRevision(ctx, s.RecipeID, m.WorkspaceId, s.RecipeRevision)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("pinned recipe revision is unavailable"))
	}
	var selected *recipe.Method
	for i := range recipeRevision.Methods {
		if recipeRevision.Methods[i].ID == s.MethodID {
			selected = &recipeRevision.Methods[i]
			break
		}
	}
	if selected == nil || m.CurrentStepIndex < 0 || int(m.CurrentStepIndex) > len(selected.Steps) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("current step is outside the pinned method"))
	}
	validSteps := map[string]bool{}
	for _, step := range selected.Steps {
		validSteps[step.ID] = true
	}
	for _, id := range m.CompletedSteps {
		if !validSteps[id] {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("completed step is outside the pinned method"))
		}
	}
	s.CurrentStepIndex = int(m.CurrentStepIndex)
	s.CompletedSteps = append([]string(nil), m.CompletedSteps...)
	priorTimers := make(map[string]internal.Timer, len(s.Timers))
	for _, timer := range s.Timers {
		priorTimers[timer.ID] = timer
	}
	s.Timers = make([]internal.Timer, 0, len(m.Timers))
	seenTimers := make(map[string]bool, len(m.Timers))
	for _, t := range m.Timers {
		if t == nil || t.Id == "" || seenTimers[t.Id] || !validSteps[t.StepId] || t.DurationSeconds <= 0 || t.ElapsedSeconds < 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timer must reference a pinned step and have a positive duration"))
		}
		seenTimers[t.Id] = true
		prior, exists := priorTimers[t.Id]
		original := prior.OriginalDurationSeconds
		if !exists {
			original = t.DurationSeconds
		}
		if (t.OriginalDurationSeconds != 0 && t.OriginalDurationSeconds != original) || original > t.DurationSeconds {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timer must preserve its original duration"))
		}
		started, e := time.Parse(time.RFC3339Nano, t.StartedAt)
		if e != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timer started_at must be RFC3339"))
		}
		timer := internal.Timer{ID: t.Id, StepID: t.StepId, DurationSeconds: t.DurationSeconds, OriginalDurationSeconds: original, StartedAt: started, ElapsedSeconds: t.ElapsedSeconds}
		if t.PausedAt != "" {
			timer.PausedAt, e = time.Parse(time.RFC3339Nano, t.PausedAt)
			if e != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("timer paused_at must be RFC3339"))
			}
		}
		if exists && timer.SameRun(prior) {
			timer.ExpiredAt = prior.ExpiredAt
		}
		s.Timers = append(s.Timers, timer)
	}
	if m.Finish {
		s.Status = "finished"
		s.ActualYield = m.ActualYield
		s.YieldUnit = m.YieldUnit
		if m.ActualYield != "" {
			amount, e := decimalx.Parse(m.ActualYield)
			if e != nil || amount.IsUnknown() || amount.IsZero() || m.YieldUnit == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("actual yield needs a known positive amount and unit"))
			}
			zero, _ := decimalx.Parse("0")
			if cmp, _ := decimalx.Compare(amount, zero); cmp <= 0 {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("actual yield must be positive"))
			}
		}
	} else {
		if m.ActualYield != "" || m.YieldUnit != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("yield can only be recorded while finishing"))
		}
		if m.Status != "" {
			if m.Status != "active" && m.Status != "paused" && m.Status != "abandoned" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session status must be active, paused, or abandoned"))
			}
			if m.Status == "abandoned" {
				if s.Status != "active" && s.Status != "paused" {
					return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only an active or paused session can be abandoned"))
				}
				h.pauseSessionTimers(s.Timers)
			}
			s.Status = m.Status
		}
		if s.Status == "paused" && m.Status == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("resume the session before editing its progress"))
		}
	}
	canonical, _ := json.Marshal(m)
	sum := sha256.Sum256(canonical)
	saved, err := h.repo.Save(ctx, m.WorkspaceId, m.EventId, hex.EncodeToString(sum[:]), s, m.ExpectedVersion)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewResponse(&v1.SessionResponse{Session: toProto(saved)}), nil
}

func (h *connectHandler) pauseSessionTimers(timers []internal.Timer) {
	now := h.clock.Now().UTC()
	for i := range timers {
		timer := &timers[i]
		if !timer.PausedAt.IsZero() || !timer.ExpiredAt.IsZero() {
			continue
		}
		if timer.PersistExpiry(now) {
			continue
		}
		elapsed := timer.ElapsedSeconds + max(0, int64(now.Sub(timer.StartedAt)/time.Second))
		if elapsed > timer.DurationSeconds {
			elapsed = timer.DurationSeconds
		}
		timer.ElapsedSeconds = elapsed
		timer.StartedAt = now
		timer.PausedAt = now
	}
}

func toProto(s internal.Session) *v1.CookingSession {
	out := &v1.CookingSession{Id: s.ID, WorkspaceId: s.WorkspaceID, RecipeId: s.RecipeID, RecipeRevision: s.RecipeRevision, MethodId: s.MethodID, Scale: s.Scale, CurrentStepIndex: int32(s.CurrentStepIndex), // #nosec G115 -- scanSession rejects persisted indexes outside 0..MaxInt32.
		CompletedSteps: s.CompletedSteps, Status: s.Status, ActualYield: s.ActualYield, YieldUnit: s.YieldUnit, Version: s.Version, StartedAt: s.StartedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339Nano)}
	if !s.FinishedAt.IsZero() {
		out.FinishedAt = s.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	for _, t := range s.Timers {
		pt := ""
		if !t.PausedAt.IsZero() {
			pt = t.PausedAt.UTC().Format(time.RFC3339Nano)
		}
		timer := &v1.Timer{Id: t.ID, StepId: t.StepID, DurationSeconds: t.DurationSeconds, OriginalDurationSeconds: t.OriginalDurationSeconds, StartedAt: t.StartedAt.UTC().Format(time.RFC3339Nano), PausedAt: pt, ElapsedSeconds: t.ElapsedSeconds}
		if !t.ExpiredAt.IsZero() {
			timer.ExpiredAt = t.ExpiredAt.UTC().Format(time.RFC3339Nano)
		}
		out.Timers = append(out.Timers, timer)
	}
	return out
}
