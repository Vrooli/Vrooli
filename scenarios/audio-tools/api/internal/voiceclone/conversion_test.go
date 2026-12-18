package voiceclone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

type converterFunc func(context.Context, []byte, []byte, []byte, int) ([]byte, error)

func (f converterFunc) Convert(ctx context.Context, source, sourceReference, targetReference []byte, maximum int) ([]byte, error) {
	return f(ctx, source, sourceReference, targetReference, maximum)
}

func syntheticRequest(source, sourceReference, targetReference []byte) ConversionRequest {
	return ConversionRequest{
		SourcePCM: source, SourceReferencePCM: sourceReference, TargetReferencePCM: targetReference,
		Scope: ConversionScope{
			Purpose: ConversionPurpose, Provider: ConversionProvider, Model: ConversionModel,
			Source:          SyntheticAsset{"gate-recording", "espeak-en-us-m3", sha256.Sum256(source)},
			SourceReference: SyntheticAsset{"orchard-low", "espeak-en-us-m3", sha256.Sum256(sourceReference)},
			TargetReference: SyntheticAsset{"orchard-high", "espeak-en-us-f4", sha256.Sum256(targetReference)},
		},
	}
}

func testConversionRequest() ConversionRequest {
	return syntheticRequest(
		bytes.Repeat([]byte{47}, conversionMinBytes),
		bytes.Repeat([]byte{61}, conversionMinBytes),
		bytes.Repeat([]byte{29}, conversionMinBytes),
	)
}

func conversionService(t *testing.T, ctx context.Context, engine converterFunc, scopes ...ConversionScope) *ConversionService {
	t.Helper()
	principal, _ := identity.PrincipalFromContext(ctx)
	grants := make([]SyntheticGrant, 0, len(scopes))
	for _, scope := range scopes {
		grants = append(grants, SyntheticGrant{Owner: principal, Scope: scope})
	}
	service, err := NewSyntheticConversion(engine, grants)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return service
}

func TestConversionBindsIndependentHumanAndExactInputs(t *testing.T) {
	ctx := owner("synthetic-stock-owner")
	params := testConversionRequest()
	second := testConversionRequest()
	second.TargetReferencePCM[0]++
	second.Scope.TargetReference = SyntheticAsset{"alternate-orchard-high", "espeak-en-us-f4",
		sha256.Sum256(second.TargetReferencePCM)}
	var calls int
	converter := conversionService(t, ctx, func(_ context.Context, source, sourceRef, targetRef []byte, maximum int) ([]byte, error) {
		calls++
		if sha256.Sum256(source) != params.Scope.Source.SHA256 ||
			sha256.Sum256(sourceRef) != params.Scope.SourceReference.SHA256 ||
			sha256.Sum256(targetRef) != params.Scope.TargetReference.SHA256 ||
			maximum != len(source)/2+conversionHop {
			t.Fatal("bound worker inputs differ from the authorized scope")
		}
		return bytes.Clone(source), nil
	}, params.Scope, second.Scope)

	for name, caller := range map[string]context.Context{
		"anonymous":   context.Background(),
		"other human": owner("not-stock-owner"),
		"agent": provenance.NewContext(ctx, provenance.Provenance{
			Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "fixture",
		}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := converter.ApproveSynthetic(caller, params.Scope); !errors.Is(err, ErrConsent) {
				t.Fatalf("approval error = %v", err)
			}
		})
	}
	for name, mutate := range map[string]func(*ConversionScope){
		"other content": func(s *ConversionScope) { s.Source.SHA256[0] ^= 1 },
		"other source speaker": func(s *ConversionScope) {
			s.Source.Stock, s.SourceReference.Stock = "other-stock", "other-stock"
		},
		"target reference": func(s *ConversionScope) { s.TargetReference.ID = "unregistered-reference" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := params.Scope
			mutate(&invalid)
			if _, err := converter.ApproveSynthetic(ctx, invalid); !errors.Is(err, ErrConsent) {
				t.Fatalf("approval error = %v", err)
			}
		})
	}
	token, err := converter.ApproveSynthetic(ctx, params.Scope)
	if err != nil {
		t.Fatal(err)
	}
	assertDenied := func(caller context.Context, req ConversionRequest) {
		t.Helper()
		req.Receipt = token.Token
		if output, err := converter.Execute(caller, req); output != nil || !errors.Is(err, ErrConsent) || calls != 0 {
			t.Fatalf("unauthorized attempt executed: %v", err)
		}
		wiped(t, req.SourcePCM)
		wiped(t, req.SourceReferencePCM)
		wiped(t, req.TargetReferencePCM)
	}
	assertDenied(owner("different-human"), testConversionRequest())
	assertDenied(ctx, second) // This alternative is eligible but has no one-use receipt.
	clone := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		return nil, errors.New("unexpected clone dispatch")
	})
	cloneApproval := approve(t, clone, ctx, request(fixtureReference()))
	wrongOperation := testConversionRequest()
	wrongOperation.Receipt = cloneApproval.Token
	if output, err := converter.Execute(ctx, wrongOperation); output != nil || !errors.Is(err, ErrConsent) || calls != 0 {
		t.Fatalf("clone approval admitted conversion: %v", err)
	}
	for _, lane := range []func(*ConversionRequest) []byte{
		func(req *ConversionRequest) []byte { return req.SourcePCM },
		func(req *ConversionRequest) []byte { return req.SourceReferencePCM },
		func(req *ConversionRequest) []byte { return req.TargetReferencePCM },
	} {
		req := testConversionRequest()
		lane(&req)[0] ^= 1
		assertDenied(ctx, req)
	}

	params.Receipt = token.Token
	output, err := converter.Execute(ctx, params)
	if len(output) != conversionMinBytes+44 || err != nil || calls != 1 {
		t.Fatalf("approved attempt: bytes=%d calls=%d error=%v", len(output), calls, err)
	}
	wiped(t, params.SourcePCM)
	wiped(t, params.SourceReferencePCM)
	wiped(t, params.TargetReferencePCM)
	replay := testConversionRequest()
	replay.Receipt = token.Token
	if output, err := converter.Execute(ctx, replay); output != nil || !errors.Is(err, ErrConsent) || calls != 1 {
		t.Fatalf("spent receipt dispatched: %v", err)
	}
}

func TestConversionRevocationBeforeEgressWipesInputsAndWorkerOutput(t *testing.T) {
	ctx := owner("synthetic-stock-owner")
	req := testConversionRequest()
	started := make(chan struct{})
	work := bytes.Clone(req.SourcePCM)
	service := conversionService(t, ctx, func(run context.Context, _, _, _ []byte, _ int) ([]byte, error) {
		close(started)
		<-run.Done()
		return work, nil
	}, req.Scope)
	token, err := service.ApproveSynthetic(ctx, req.Scope)
	if err != nil {
		t.Fatal(err)
	}
	req.Receipt = token.Token
	stopped := make(chan error, 1)
	go func() {
		wav, err := service.Execute(ctx, req)
		if wav != nil {
			err = errors.New("revoked attempt emitted audio")
		}
		stopped <- err
	}()
	<-started
	if err := service.Revoke(ctx, token.Token); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatalf("revoked attempt error = %v", err)
	}
	wiped(t, req.SourcePCM)
	wiped(t, req.SourceReferencePCM)
	wiped(t, req.TargetReferencePCM)
	wiped(t, work)
}

func TestConversionRejectsOutOfWindowWorker(t *testing.T) {
	ctx := owner("synthetic-stock-owner")
	req := testConversionRequest()
	work := bytes.Repeat([]byte{2}, len(req.SourcePCM)+2*(conversionHop+1))
	service := conversionService(t, ctx, func(context.Context, []byte, []byte, []byte, int) ([]byte, error) {
		return work, nil
	}, req.Scope)
	token, err := service.ApproveSynthetic(ctx, req.Scope)
	if err != nil {
		t.Fatal(err)
	}
	req.Receipt = token.Token
	if output, err := service.Execute(ctx, req); output != nil || !errors.Is(err, ErrInference) {
		t.Fatalf("worker overrun escaped: %v", err)
	}
	wiped(t, work)
	replay := testConversionRequest()
	replay.Receipt = token.Token
	if output, err := service.Execute(ctx, replay); output != nil || !errors.Is(err, ErrConsent) {
		t.Fatalf("started approval remained usable: %v", err)
	}
}
