package voiceclone

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"audio-tools/internal/audioformat"

	"github.com/vrooli/api-core/identity"
)

const (
	SampleRate        = 24_000
	maxReferenceBytes = SampleRate * 2 * 20
	minReferenceBytes = SampleRate * 2 * 5
	maxOutputSamples  = SampleRate * 7
	maxTextBytes      = 512
	maxInferenceTime  = 30 * time.Second
)

var ErrInference = errors.New("local voice audition failed")

// Engine is an isolated, on-demand CPU implementation. An engine must honor
// context cancellation, bound generation to maxSamples, and relinquish all
// reference and derived state before returning. Samples are mono PCM16LE at
// SampleRate. An engine must never retain the input slice or access the network.
type Engine interface {
	Synthesize(ctx context.Context, text string, referencePCM []byte, maxSamples int) ([]byte, error)
}

// Service is composed only for a separately authorized audition. It has no
// ordinary TTS provider resolution, cache, background queue or persistence.
type Service struct {
	*audition[Scope]
	engine        Engine
	projectGrants map[projectGrantAccess]struct{}
}

// ProjectSyntheticGrant is injected only by the owning scenario composition.
// Composition must establish the exact source's Audio Tools generation
// provenance and the project's authority before constructing this grant. The
// digest then binds that authority to one source. This type is not a grant for
// arbitrary uploads or human voice recordings, and it does not prove
// provenance by itself.
type ProjectSyntheticGrant struct {
	Owner identity.Principal
	Scope Scope
}

type projectGrantAccess struct {
	human approver
	scope Scope
}

func New(engine Engine) (*Service, error) {
	if engine == nil {
		return nil, ErrInference
	}
	return &Service{audition: newAudition[Scope](), engine: engine}, nil
}

// NewWithProjectSyntheticGrants composes the same bounded engine and one-slot
// audition boundary with an explicit allowlist of fictional, generated
// project-character sources. No default grants are installed. This internal
// API does not itself add an ingress route, persistence, or a reusable grant.
func NewWithProjectSyntheticGrants(engine Engine, grants []ProjectSyntheticGrant) (*Service, error) {
	if engine == nil || len(grants) == 0 || len(grants) > maxApprovals {
		return nil, ErrInput
	}
	s, err := New(engine)
	if err != nil {
		return nil, err
	}
	s.projectGrants = make(map[projectGrantAccess]struct{}, len(grants))
	for _, grant := range grants {
		who, err := human(identity.WithPrincipal(context.Background(), grant.Owner), s.consent.clock())
		if err != nil || !grant.Scope.valid() || !grant.Scope.projectSynthetic() {
			s.Close()
			return nil, ErrInput
		}
		s.projectGrants[projectGrantAccess{human: who, scope: grant.Scope}] = struct{}{}
	}
	return s, nil
}

// ApproveOwnVoice records a separate decision by the independently authenticated
// human who represents that the sample is their own voice and approves one
// local audition. Integration must present that purpose and the exact source
// to that human. This action does not prove the identity of a recorded speaker.
func (s *Service) ApproveOwnVoice(ctx context.Context, scope Scope) (Receipt, error) {
	if !scope.ownVoice() {
		return Receipt{}, ErrInput
	}
	return s.consent.approve(ctx, scope)
}

func (s *Service) ApproveOwnVoiceAttempt(ctx context.Context, scope Scope, attempt string) (Receipt, error) {
	if !scope.ownVoice() {
		return Receipt{}, ErrInput
	}
	return s.consent.approveAttempt(ctx, scope, attempt)
}

// ApproveProjectSynthetic records a separate, exact-source one-use approval
// for a fictional synthetic character authorized by this service's owner
// composition. It never asserts that the project maintainer is the voice.
func (s *Service) ApproveProjectSynthetic(ctx context.Context, scope Scope) (Receipt, error) {
	if err := s.authorizeProjectSynthetic(ctx, scope); err != nil {
		return Receipt{}, err
	}
	return s.consent.approve(ctx, scope)
}

func (s *Service) ApproveProjectSyntheticAttempt(ctx context.Context, scope Scope, attempt string) (Receipt, error) {
	if err := s.authorizeProjectSynthetic(ctx, scope); err != nil {
		return Receipt{}, err
	}
	return s.consent.approveAttempt(ctx, scope, attempt)
}

func (s *Service) authorizeProjectSynthetic(ctx context.Context, scope Scope) error {
	who, err := human(ctx, s.consent.clock())
	if err != nil {
		return ErrConsent
	}
	if !scope.valid() || !scope.projectSynthetic() {
		return ErrInput
	}
	if _, allowed := s.projectGrants[projectGrantAccess{human: who, scope: scope}]; !allowed {
		return ErrConsent
	}
	return nil
}

// RevokeProjectSyntheticAttempt cancels an in-flight project-source attempt
// only when the caller still has the exact owner grant for the same scope.
func (s *Service) RevokeProjectSyntheticAttempt(ctx context.Context, scope Scope, attempt string) error {
	if err := s.authorizeProjectSynthetic(ctx, scope); err != nil {
		return err
	}
	return s.consent.revokeAttempt(ctx, attempt)
}

func (s *Service) RevokeOwnVoiceAttempt(ctx context.Context, attempt string) error {
	return s.consent.revokeAttempt(ctx, attempt)
}

// CanAccess checks identity before transport starts reading any private audio.
func (s *Service) CanAccess(ctx context.Context) bool {
	_, err := human(ctx, s.consent.clock())
	return err == nil
}

type Request struct {
	Purpose, Provider, Model, ReferenceID string
	ProjectID, CharacterID                string
	Receipt, Text                         string
	ReferencePCM                          []byte
}

// Execute takes ownership of ReferencePCM and clears its backing bytes on all
// normal and panic unwinds. The caller must pass a private slice and must never
// read, mutate or reuse it concurrently. Container decoding, byte limits before
// reading a transport body, and actual authenticated source ownership belong to
// the ingress that prepares this canonical request.
func (s *Service) Execute(ctx context.Context, req Request) ([]byte, error) {
	release := func() { clear(req.ReferencePCM) }
	if !validPCM(req.ReferencePCM, minReferenceBytes, maxReferenceBytes) ||
		len(req.Text) > maxTextBytes || !utf8.ValidString(req.Text) || strings.TrimSpace(req.Text) == "" {
		release()
		return nil, ErrInput
	}
	scope := Scope{
		Purpose: req.Purpose, Provider: req.Provider, Model: req.Model,
		ReferenceID: req.ReferenceID, ProjectID: req.ProjectID,
		CharacterID: req.CharacterID, SHA256: sha256.Sum256(req.ReferencePCM),
	}
	if !scope.valid() {
		release()
		return nil, ErrInput
	}
	return s.run(ctx, req.Receipt, scope, SampleRate, release, func(run context.Context) ([]byte, error) {
		return s.engine.Synthesize(run, req.Text, req.ReferencePCM, maxOutputSamples)
	}, func(audio []byte) bool {
		return validPCM(audio, 2, maxOutputSamples*2)
	})
}

type audition[S consentScope] struct {
	consent *authority[S]
	slot    chan struct{}
	limit   time.Duration
}

func newAudition[S consentScope]() *audition[S] {
	return &audition[S]{consent: newAuthority[S](), slot: make(chan struct{}, 1), limit: maxInferenceTime}
}

func (s *audition[S]) Revoke(ctx context.Context, token string) error {
	return s.consent.revoke(ctx, token)
}

// Close drops pending approvals, cancels outstanding inference and waits for
// the engine to relinquish its request. A new owner starts with no approvals.
func (s *audition[S]) Close() {
	s.consent.close()
	s.slot <- struct{}{}
	<-s.slot
}

func (s *audition[S]) run(ctx context.Context, token string, scope S, sampleRate uint32,
	release func(), infer func(context.Context) ([]byte, error), accepts func([]byte) bool) ([]byte, error) {
	acquired := false
	defer func() {
		release()
		if acquired {
			<-s.slot
		}
	}()
	key, err := receiptKey(token)
	if err != nil {
		return nil, err
	}
	select {
	case s.slot <- struct{}{}:
		acquired = true
	default:
		return nil, ErrBusy
	}
	run, err := s.consent.begin(ctx, key, scope)
	if err != nil {
		return nil, err
	}
	defer s.consent.discard(key)
	run, cancel := context.WithTimeout(run, s.limit)
	defer cancel()
	audio, err := invoke(run, infer)
	defer clear(audio)
	if run.Err() != nil {
		return nil, run.Err()
	}
	if err != nil || !accepts(audio) {
		// An untrusted backend error can include request bytes or a filename.
		return nil, ErrInference
	}
	wav := audioformat.WAVFromPCM16Mono(audio, sampleRate)
	if err := s.consent.commit(run, key); err != nil {
		clear(wav)
		return nil, err
	}
	return wav, nil
}

func invoke(ctx context.Context, infer func(context.Context) ([]byte, error)) (audio []byte, err error) {
	// A backend panic may carry private inputs. Keep its payload out of
	// general API recovery logs.
	defer func() {
		if recover() != nil {
			err = ErrInference
		}
	}()
	return infer(ctx)
}

func validPCM(pcm []byte, minBytes, maxBytes int) bool {
	return len(pcm) >= minBytes && len(pcm) <= maxBytes && len(pcm)%2 == 0
}
