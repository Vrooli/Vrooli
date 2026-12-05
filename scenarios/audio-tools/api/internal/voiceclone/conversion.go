package voiceclone

import (
	"context"
	"crypto/sha256"

	"github.com/vrooli/api-core/identity"
)

const (
	ConversionPurpose    = "audio-tools.local.synthetic-voice-conversion-audition"
	ConversionProvider   = "openvoice-v2"
	ConversionModel      = "openvoice-v2-tone-color-converter"
	ConversionSampleRate = 22_050

	conversionMinBytes = 2 * ConversionSampleRate * 2
	conversionMaxBytes = 12 * ConversionSampleRate * 2
	conversionHop      = 256
)

// SyntheticAsset is one owner-staged stock waveform. SHA256 binds its exact
// canonical mono PCM16LE bytes at ConversionSampleRate.
type SyntheticAsset struct {
	ID, Stock string
	SHA256    [sha256.Size]byte
}

func (a SyntheticAsset) valid() bool {
	return sourceID.MatchString(a.ID) && sourceID.MatchString(a.Stock) && a.SHA256 != ([sha256.Size]byte{})
}

// ConversionScope separates the source waveform, source-speaker reference,
// and target-speaker reference. OpenVoice conditions on both references.
type ConversionScope struct {
	Purpose, Provider, Model                 string
	Source, SourceReference, TargetReference SyntheticAsset
}

func (s ConversionScope) valid() bool {
	return s.Purpose == ConversionPurpose && s.Provider == ConversionProvider && s.Model == ConversionModel &&
		s.Source.valid() && s.SourceReference.valid() && s.TargetReference.valid() &&
		s.Source.Stock == s.SourceReference.Stock && s.Source.Stock != s.TargetReference.Stock &&
		s.Source.ID != s.SourceReference.ID && s.Source.ID != s.TargetReference.ID &&
		s.SourceReference.ID != s.TargetReference.ID &&
		s.Source.SHA256 != s.SourceReference.SHA256 && s.Source.SHA256 != s.TargetReference.SHA256 &&
		s.SourceReference.SHA256 != s.TargetReference.SHA256
}

// SyntheticGrant is supplied only by the owner composition for generated
// stock assets. It is never populated from an audition request and conveys no
// permission for an arbitrary upload or for a real person's voice.
type SyntheticGrant struct {
	Owner identity.Principal
	Scope ConversionScope
}

type ConversionEngine interface {
	// Convert must honor cancellation and the output bound. It must release
	// input and derived speaker state before returning and never use a network.
	Convert(ctx context.Context, source, sourceReference, targetReference []byte, maxSamples int) ([]byte, error)
}

// ConversionService has no discovery, HTTP route, cache, or persisted asset
// state. An explicitly staged owner can construct it for a synthetic audition.
type ConversionService struct {
	*audition[ConversionScope]
	engine ConversionEngine
	grants map[conversionAccess]struct{}
}

type conversionAccess struct {
	human approver
	scope ConversionScope
}

func NewSyntheticConversion(engine ConversionEngine, grants []SyntheticGrant) (*ConversionService, error) {
	if engine == nil || len(grants) == 0 || len(grants) > maxApprovals {
		return nil, ErrInput
	}
	service := &ConversionService{
		audition: newAudition[ConversionScope](), engine: engine,
		grants: make(map[conversionAccess]struct{}, len(grants)),
	}
	for _, grant := range grants {
		who, err := human(identity.WithPrincipal(context.Background(), grant.Owner), service.consent.clock())
		if err != nil || !grant.Scope.valid() {
			return nil, ErrInput
		}
		service.grants[conversionAccess{who, grant.Scope}] = struct{}{}
	}
	return service, nil
}

// ApproveSynthetic records the independent human's deliberate, one-use
// approval of an owner-authorized combination of generated stock assets.
func (s *ConversionService) ApproveSynthetic(ctx context.Context, scope ConversionScope) (Receipt, error) {
	if err := s.authorize(ctx, scope); err != nil {
		return Receipt{}, err
	}
	return s.consent.approve(ctx, scope)
}

func (s *ConversionService) authorize(ctx context.Context, scope ConversionScope) error {
	who, err := human(ctx, s.consent.clock())
	if err != nil {
		return ErrConsent
	}
	if !scope.valid() {
		return ErrInput
	}
	if _, allowed := s.grants[conversionAccess{who, scope}]; !allowed {
		return ErrConsent
	}
	return nil
}

type ConversionRequest struct {
	Scope                                             ConversionScope
	Receipt                                           string
	SourcePCM, SourceReferencePCM, TargetReferencePCM []byte
}

// Execute takes ownership of all three private input buffers, verifies their
// received bytes, and returns WAV only after approval is consumed at egress.
func (s *ConversionService) Execute(ctx context.Context, req ConversionRequest) ([]byte, error) {
	release := func() {
		clear(req.SourcePCM)
		clear(req.SourceReferencePCM)
		clear(req.TargetReferencePCM)
	}
	if err := s.authorize(ctx, req.Scope); err != nil {
		release()
		return nil, err
	}
	for _, input := range []struct {
		data    []byte
		binding SyntheticAsset
	}{
		{req.SourcePCM, req.Scope.Source},
		{req.SourceReferencePCM, req.Scope.SourceReference},
		{req.TargetReferencePCM, req.Scope.TargetReference},
	} {
		if !validPCM(input.data, conversionMinBytes, conversionMaxBytes) {
			release()
			return nil, ErrInput
		}
		if sha256.Sum256(input.data) != input.binding.SHA256 {
			release()
			return nil, ErrConsent
		}
	}
	samples := len(req.SourcePCM) / 2
	return s.run(ctx, req.Receipt, req.Scope, ConversionSampleRate, release,
		func(run context.Context) ([]byte, error) {
			return s.engine.Convert(run, req.SourcePCM, req.SourceReferencePCM, req.TargetReferencePCM, samples+conversionHop)
		}, func(audio []byte) bool {
			return validPCM(audio, 2*(samples-conversionHop), 2*(samples+conversionHop))
		})
}
