package artwork

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

type Service struct {
	store    *SQLite
	provider Provider
	clock    schedule.Clock
	mu       sync.Mutex
	busy     map[string]struct{}
}

func NewService(store *SQLite, provider Provider, clock schedule.Clock) *Service {
	return &Service{store: store, provider: provider, clock: clock, busy: make(map[string]struct{})}
}

func (s *Service) Status(ctx context.Context, ws string) (Settings, error) {
	enabled, err := s.store.permission(ctx, ws)
	if err != nil {
		return Settings{}, err
	}
	_, err = s.provider.ReadyModel(ctx)
	settings := Settings{Enabled: enabled, ModelReady: err == nil}
	if settings.ModelReady {
		settings.Capability = "available"
		settings.CapabilityDetail = "A local Image Tools model is ready. Maximum provider charge is $0."
	} else if errors.Is(err, ErrUnavailable) {
		settings.Capability = "unavailable"
		settings.CapabilityDetail = "Image Tools has no ready local text-to-image model."
	} else {
		settings.Capability = "unknown"
		settings.CapabilityDetail = "Image Tools readiness could not be checked."
	}
	return settings, nil
}

func (s *Service) Settings(ctx context.Context, ws string) (Settings, error) {
	settings, err := s.Status(ctx, ws)
	if err != nil {
		return Settings{}, err
	}
	settings.Jobs, err = s.store.list(ctx, ws, false)
	return settings, err
}

func (s *Service) SetPermission(ctx context.Context, ws string, enabled bool) (Settings, error) {
	if err := s.store.setPermission(ctx, ws, enabled); err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx, ws)
}

func (s *Service) Active(ctx context.Context, ws string) ([]Job, error) {
	return s.store.list(ctx, ws, true)
}

func (s *Service) Image(ctx context.Context, ws, id string) (Image, error) {
	return s.store.Image(ctx, ws, id)
}

func (s *Service) Quote(ctx context.Context, ws string, target Target, summary, variation string) (Job, error) {
	summary = strings.TrimSpace(summary)
	if summary == "" || utf8.RuneCountInString(summary) > 500 ||
		(target.Kind != "meal" && target.Kind != "scene") ||
		(target.Appearance != "light" && target.Appearance != "evening") ||
		target.RecipeID == "" || target.Revision < 1 || len(variation) > 64 {
		return Job{}, ErrInvalid
	}
	enabled, err := s.store.permission(ctx, ws)
	if err != nil {
		return Job{}, err
	}
	if !enabled {
		return Job{}, ErrOff
	}
	recipeName, revisionCreatedAt, err := s.store.recipeRevision(ctx, ws, target)
	if err != nil {
		return Job{}, err
	}
	model, err := s.provider.ReadyModel(ctx)
	if err != nil {
		return Job{}, err
	}
	prompt := buildPrompt(target, summary)
	// The exact downstream request, recipe revision and visual treatment are
	// pinned to the quote. An explicit variation creates a separate attempt.
	fingerprintInput, _ := json.Marshal([]any{target, revisionCreatedAt, prompt, model.ID, model.URL, variation, "text_to_image/local_only/v1"})
	fingerprint := sha256.Sum256(fingerprintInput)
	now := s.clock.Now()
	return s.store.quote(ctx, Job{ID: uuid.NewString(), WorkspaceID: ws, Target: target,
		RecipeName: recipeName, revisionCreatedAt: revisionCreatedAt, Prompt: prompt, ModelID: model.ID, providerURL: model.URL, State: Quoted,
		Expires: now.Add(15 * time.Minute).Unix(), MaximumProviderChargeCents: 0},
		hex.EncodeToString(fingerprint[:]), now.Unix())
}

func buildPrompt(target Target, summary string) string {
	composition := "Editorial food photograph with the plated meal centered in frame."
	if target.Kind == "scene" {
		composition = "Wide editorial food photograph of the plated meal in a home kitchen, with clean counter space around the plate."
	}
	lighting := "Soft natural daylight."
	if target.Appearance == "evening" {
		lighting = "Warm, soft evening kitchen light."
	}
	return strings.Join([]string{composition, lighting, "Realistic food and textures. No people, lettering, logos, or interface elements.", summary}, " ")
}

type Action string

const (
	Accept     Action = "accept"
	Continue   Action = "continue"
	Cancel     Action = "cancel"
	Approve    Action = "approve"
	Reject     Action = "reject"
	Activate   Action = "activate"
	Deactivate Action = "deactivate"
)

func (s *Service) Update(ctx context.Context, ws, id string, action Action) (Job, error) {
	if !s.claim(id) {
		return Job{}, ErrConflict
	}
	defer s.release(id)
	j, err := s.store.get(ctx, ws, id)
	if err != nil {
		return Job{}, err
	}
	switch action {
	case Accept:
		err = s.accept(ctx, j)
	case Continue:
		err = s.resume(ctx, j)
	case Cancel:
		err = s.cancel(ctx, j)
	case Approve:
		err = s.transition(ctx, j, AwaitingReview, Approved)
	case Reject:
		err = s.transition(ctx, j, AwaitingReview, Rejected)
	case Activate:
		err = s.store.activate(ctx, j)
	case Deactivate:
		err = s.transition(ctx, j, Available, Approved)
	default:
		err = ErrInvalid
	}
	if err != nil {
		return Job{}, err
	}
	return s.store.get(ctx, ws, id)
}

func (s *Service) claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.busy[id]; exists {
		return false
	}
	s.busy[id] = struct{}{}
	return true
}

func (s *Service) release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
}

func (s *Service) accept(ctx context.Context, j Job) error {
	if j.State == Queued || j.State == Submitting {
		return s.submit(ctx, j)
	}
	if j.State != Quoted {
		return nil // The original acceptance is already durable.
	}
	now := s.clock.Now().Unix()
	if j.Expires <= now {
		return ErrExpired
	}
	if err := s.store.accept(ctx, j, now); err != nil {
		return s.explainPermission(ctx, j.WorkspaceID, err)
	}
	j.State = Queued
	return s.submit(ctx, j)
}

func (s *Service) resume(ctx context.Context, j Job) error {
	switch j.State {
	case Queued, Submitting:
		return s.submit(ctx, j)
	case Running:
		remote, err := s.provider.Inspect(ctx, j)
		if err != nil {
			return err
		}
		switch remote.State {
		case AwaitingReview:
			art, err := s.provider.Download(ctx, j, remote.Result)
			if errors.Is(err, ErrBadOutput) {
				return s.store.change(ctx, j, Failed, ErrBadOutput.Error(), remote, Image{})
			}
			if err != nil {
				return err
			}
			return s.store.change(ctx, j, AwaitingReview, "", remote, art)
		case Failed:
			return s.store.change(ctx, j, Failed, "Image Tools could not complete this generation.", remote, Image{})
		case Canceled:
			return s.store.change(ctx, j, Canceled, "", remote, Image{})
		default:
			return nil
		}
	case CancelPending:
		return s.cancel(ctx, j)
	default:
		return nil
	}
}

func (s *Service) submit(ctx context.Context, j Job) error {
	if err := s.store.start(ctx, j); err != nil {
		return s.explainPermission(ctx, j.WorkspaceID, err)
	}
	j.State = Submitting
	remote, err := s.provider.Submit(ctx, j)
	if err != nil {
		// A lost response cannot distinguish a rejected request from an
		// accepted job. Retain the reservation and replay only the same UUID.
		if detailErr := s.store.change(ctx, j, Submitting, ErrRemote.Error(), RemoteJob{}, Image{}); detailErr != nil {
			return errors.Join(err, detailErr)
		}
		return nil
	}
	return s.store.change(ctx, j, Running, "", remote, Image{})
}

func (s *Service) cancel(ctx context.Context, j Job) error {
	switch j.State {
	case Canceled:
		return nil
	case Quoted, Queued:
		return s.store.change(ctx, j, Canceled, "", RemoteJob{}, Image{})
	case Submitting:
		// The upstream job ID may have been lost after submission. A replay
		// could create a new job, so cancellation never replays submission.
		return s.store.change(ctx, j, CancelPending,
			"Submission status is unknown. Any result from this attempt will stay out of Nooch.", RemoteJob{}, Image{})
	case Running, CancelPending:
		if j.ProviderJobID == "" {
			return nil
		}
		if j.State == Running {
			if err := s.store.change(ctx, j, CancelPending, "Awaiting cancellation confirmation from Image Tools.", RemoteJob{}, Image{}); err != nil {
				return err
			}
			j.State = CancelPending
		}
		remote, err := s.provider.Cancel(ctx, j)
		if err != nil {
			return err
		}
		switch remote.State {
		case Canceled, AwaitingReview, Failed:
			return s.store.change(ctx, j, Canceled, "", remote, Image{})
		default:
			return nil
		}
	default:
		return ErrConflict
	}
}

func (s *Service) transition(ctx context.Context, j Job, from, to State) error {
	if j.State == to {
		return nil
	}
	if j.State != from {
		return ErrConflict
	}
	return s.store.change(ctx, j, to, "", RemoteJob{}, Image{})
}

func (s *Service) explainPermission(ctx context.Context, ws string, err error) error {
	if enabled, checkErr := s.store.permission(ctx, ws); checkErr == nil && !enabled {
		return ErrOff
	}
	return err
}
