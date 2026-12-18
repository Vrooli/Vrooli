package voiceclone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

type engineFunc func(context.Context, string, []byte, int) ([]byte, error)

func (f engineFunc) Synthesize(ctx context.Context, text string, reference []byte, maxSamples int) ([]byte, error) {
	return f(ctx, text, reference, maxSamples)
}

func owner(subject string) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: subject, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Issuer: "fixture-issuer", Realm: "fixture-realm",
	})
}

func fixtureReference() []byte {
	return bytes.Repeat([]byte{21, 42}, minReferenceBytes/2)
}

func request(pcm []byte) Request {
	return Request{Purpose: Purpose, Provider: Provider, Model: Model, ReferenceID: "source-1",
		Text: "The folded map is on the desk.", ReferencePCM: pcm}
}

func approve(t *testing.T, s *Service, ctx context.Context, req Request) Receipt {
	t.Helper()
	receipt, err := s.ApproveOwnVoice(ctx, scopeFor(req))
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func scopeFor(req Request) Scope {
	return Scope{
		Purpose: req.Purpose, Provider: req.Provider, Model: req.Model,
		ReferenceID: req.ReferenceID, ProjectID: req.ProjectID,
		CharacterID: req.CharacterID, SHA256: sha256.Sum256(req.ReferencePCM),
	}
}

func TestApprovalAttemptStaysSpentAfterEveryTerminalPath(t *testing.T) {
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		return []byte{2, 4}, nil
	})
	principal := owner("owner")
	base := request(fixtureReference())
	scope := scopeFor(base)
	for _, path := range []string{"consumption", "receipt revocation", "attempt revocation", "cancel before approval"} {
		t.Run(path, func(t *testing.T) {
			if path == "cancel before approval" {
				if err := s.RevokeOwnVoiceAttempt(principal, path); err != nil {
					t.Fatal(err)
				}
			} else {
				receipt, err := s.ApproveOwnVoiceAttempt(principal, scope, path)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.RevokeOwnVoiceAttempt(owner("other"), path); err != nil {
					t.Fatal(err)
				}
				switch path {
				case "consumption":
					run := request(fixtureReference())
					run.Receipt = receipt.Token
					if _, err := s.Execute(principal, run); err != nil {
						t.Fatal(err)
					}
				case "receipt revocation":
					if err := s.Revoke(principal, receipt.Token); err != nil {
						t.Fatal(err)
					}
				case "attempt revocation":
					if err := s.RevokeOwnVoiceAttempt(principal, path); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := s.ApproveOwnVoiceAttempt(principal, scope, path); !errors.Is(err, ErrConsent) {
				t.Fatalf("terminal attempt accepted again: %v", err)
			}
		})
	}
}

func TestApprovalAttemptLimitIsOwnerScopedAndExistingAttemptsCanStillBeRevoked(t *testing.T) {
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		t.Fatal("no inference expected")
		return nil, nil
	})
	base := request(fixtureReference())
	scope := scopeFor(base)
	principal := owner("owner")
	if _, err := s.ApproveOwnVoiceAttempt(principal, scope, "active"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < maxAttemptsPerOwner; i++ {
		if err := s.RevokeOwnVoiceAttempt(principal, strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RevokeOwnVoiceAttempt(principal, "extra"); !errors.Is(err, ErrBusy) {
		t.Fatalf("unrecorded cancellation did not report saturated owner capacity: %v", err)
	}
	if _, err := s.ApproveOwnVoiceAttempt(owner("other"), scope, "extra"); err != nil {
		t.Fatalf("one owner's saturation blocked another: %v", err)
	}
	if err := s.RevokeOwnVoiceAttempt(principal, "active"); err != nil {
		t.Fatalf("existing attempt cannot be revoked at capacity: %v", err)
	}
}

func TestApprovalAttemptTotalLimitReturnsBusyAndExpires(t *testing.T) {
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) { return nil, nil })
	now := time.Now()
	s.consent.clock = func() time.Time { return now }
	for i := 0; i < maxAttempts; i++ {
		ctx := owner("fixture-" + strconv.Itoa(i/maxAttemptsPerOwner))
		if err := s.RevokeOwnVoiceAttempt(ctx, strconv.Itoa(i)); err != nil {
			t.Fatalf("cancel attempt %d: %v", i, err)
		}
	}
	if err := s.RevokeOwnVoiceAttempt(owner("additional-owner"), "new"); !errors.Is(err, ErrBusy) {
		t.Fatalf("unrecorded cancellation at total capacity did not report busy: %v", err)
	}
	if err := s.RevokeOwnVoiceAttempt(owner("fixture-0"), "0"); err != nil {
		t.Fatalf("known cancellation stopped working at total capacity: %v", err)
	}
	now = now.Add(approvalLifetime)
	if err := s.RevokeOwnVoiceAttempt(owner("additional-owner"), "new"); err != nil {
		t.Fatalf("expired attempts still consume capacity: %v", err)
	}
}

func service(t *testing.T, engine engineFunc) *Service {
	t.Helper()
	s, err := New(engine)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func wiped(t *testing.T, pcm []byte) {
	t.Helper()
	for _, b := range pcm {
		if b != 0 {
			t.Fatal("reference or rejected engine output was retained")
		}
	}
}

func TestApprovalRequiresIndependentVerifiedHumanAndExactScope(t *testing.T) {
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		return nil, errors.New("unexpected synthesis")
	})
	human := owner("speaker-a")
	agent := provenance.NewContext(human, provenance.Provenance{
		Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "fixture",
	})
	principal, _ := identity.PrincipalFromContext(human)
	failOpen := principal
	failOpen.Source = identity.SourceUIFailOpen
	expired := principal
	expired.ExpiresAt = time.Now().Add(-time.Second)
	req := request(fixtureReference())
	scope := scopeFor(req)
	for name, ctx := range map[string]context.Context{
		"anonymous": context.Background(), "agent behind human": agent,
		"fail-open":        identity.WithPrincipal(context.Background(), failOpen),
		"expired identity": identity.WithPrincipal(context.Background(), expired),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.ApproveOwnVoice(ctx, scope); !errors.Is(err, ErrConsent) {
				t.Fatalf("approval error = %v", err)
			}
		})
	}
	for _, mutate := range []func(*Scope){
		func(s *Scope) { s.Purpose = "remote-transfer" }, func(s *Scope) { s.Provider = "unknown" },
		func(s *Scope) { s.Model = "ordinary-tts" }, func(s *Scope) { s.ReferenceID = "../sample.wav" },
		func(s *Scope) { s.SHA256 = [sha256.Size]byte{} },
	} {
		invalid := scope
		mutate(&invalid)
		if _, err := s.ApproveOwnVoice(human, invalid); !errors.Is(err, ErrInput) {
			t.Fatalf("invalid scope error = %v", err)
		}
	}
}

func TestProjectSyntheticGrantIsSeparateAndBoundToOwnerAndExactSource(t *testing.T) {
	fixture := fixtureReference()
	projectCtx := owner("project-owner")
	principal, _ := identity.PrincipalFromContext(projectCtx)
	scope := Scope{
		Purpose: ProjectSyntheticPurpose, Provider: Provider, Model: Model,
		ReferenceID: "farmer-master-v1", ProjectID: "av11",
		CharacterID: "minecraft-farmer", SHA256: sha256.Sum256(fixture),
	}
	var calls atomic.Int32
	s, err := NewWithProjectSyntheticGrants(engineFunc(func(_ context.Context, text string, ref []byte, maxSamples int) ([]byte, error) {
		calls.Add(1)
		if text != "The path bends back toward home." || maxSamples != SampleRate*7 || !bytes.Equal(ref, fixture) {
			t.Fatal("project source did not reach the bounded engine exactly as approved")
		}
		return []byte{27, 41}, nil
	}), []ProjectSyntheticGrant{{Owner: principal, Scope: scope}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	if _, err := s.ApproveOwnVoice(projectCtx, scope); !errors.Is(err, ErrInput) {
		t.Fatalf("self-voice operation accepted a synthetic project scope: %v", err)
	}
	if _, err := s.ApproveProjectSynthetic(owner("another-owner"), scope); !errors.Is(err, ErrConsent) {
		t.Fatalf("unlisted project owner received a grant: %v", err)
	}
	for _, edit := range []func(*Scope){
		func(s *Scope) { s.ProjectID = "other-project" },
		func(s *Scope) { s.CharacterID = "other-character" },
		func(s *Scope) { s.ReferenceID = "other-source" },
		func(s *Scope) { s.SHA256[0] ^= 1 },
	} {
		mutated := scope
		edit(&mutated)
		if _, err := s.ApproveProjectSynthetic(projectCtx, mutated); !errors.Is(err, ErrConsent) {
			t.Fatalf("altered project source escaped owner allowlist: %v", err)
		}
	}

	receipt, err := s.ApproveProjectSynthetic(projectCtx, scope)
	if err != nil {
		t.Fatal(err)
	}
	wrong := Request{Purpose: scope.Purpose, Provider: scope.Provider, Model: scope.Model,
		ReferenceID: scope.ReferenceID, ProjectID: scope.ProjectID, CharacterID: scope.CharacterID,
		Receipt: receipt.Token, Text: "The path bends back toward home.", ReferencePCM: bytes.Clone(fixture)}
	wrong.ReferencePCM[0] ^= 1
	if audio, err := s.Execute(projectCtx, wrong); audio != nil || !errors.Is(err, ErrConsent) {
		t.Fatalf("changed reference was dispatched or released: %v", err)
	}
	wiped(t, wrong.ReferencePCM)
	if calls.Load() != 0 {
		t.Fatal("wrong reference reached the synthetic engine")
	}

	valid := Request{Purpose: scope.Purpose, Provider: scope.Provider, Model: scope.Model,
		ReferenceID: scope.ReferenceID, ProjectID: scope.ProjectID, CharacterID: scope.CharacterID,
		Receipt: receipt.Token, Text: "The path bends back toward home.", ReferencePCM: bytes.Clone(fixture)}
	wav, err := s.Execute(projectCtx, valid)
	if err != nil || !bytes.HasPrefix(wav, []byte("RIFF")) || !bytes.Equal(wav[44:], []byte{27, 41}) {
		t.Fatalf("exact approved synthetic source did not complete: %v", err)
	}
	wiped(t, valid.ReferencePCM)
	if calls.Load() != 1 {
		t.Fatalf("engine calls = %d, want 1", calls.Load())
	}
}

func TestProjectSyntheticApprovalRevocationAndAttemptFence(t *testing.T) {
	fixture := fixtureReference()
	projectCtx := owner("project-owner")
	principal, _ := identity.PrincipalFromContext(projectCtx)
	scope := Scope{
		Purpose: ProjectSyntheticPurpose, Provider: Provider, Model: Model,
		ReferenceID: "farmer-master-v1", ProjectID: "av11",
		CharacterID: "minecraft-farmer", SHA256: sha256.Sum256(fixture),
	}
	var calls atomic.Int32
	s, err := NewWithProjectSyntheticGrants(engineFunc(func(context.Context, string, []byte, int) ([]byte, error) {
		calls.Add(1)
		return []byte{7, 9}, nil
	}), []ProjectSyntheticGrant{{Owner: principal, Scope: scope}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	receipt, err := s.ApproveProjectSyntheticAttempt(projectCtx, scope, "av11-attempt-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeProjectSyntheticAttempt(owner("another-owner"), scope, "av11-attempt-1"); !errors.Is(err, ErrConsent) {
		t.Fatalf("unlisted owner revoked project attempt: %v", err)
	}
	if err := s.RevokeProjectSyntheticAttempt(projectCtx, scope, "av11-attempt-1"); err != nil {
		t.Fatal(err)
	}
	req := Request{Purpose: scope.Purpose, Provider: scope.Provider, Model: scope.Model,
		ReferenceID: scope.ReferenceID, ProjectID: scope.ProjectID, CharacterID: scope.CharacterID,
		Receipt: receipt.Token, Text: "The path bends back toward home.", ReferencePCM: bytes.Clone(fixture)}
	if audio, err := s.Execute(projectCtx, req); audio != nil || !errors.Is(err, ErrConsent) {
		t.Fatalf("revoked project source released audio: %v", err)
	}
	wiped(t, req.ReferencePCM)
	if calls.Load() != 0 {
		t.Fatal("revoked project source reached inference")
	}
	if _, err := s.ApproveProjectSyntheticAttempt(projectCtx, scope, "av11-attempt-1"); !errors.Is(err, ErrConsent) {
		t.Fatalf("spent project attempt was reused: %v", err)
	}
}

func TestProjectSyntheticApprovalExpiresBeforeInference(t *testing.T) {
	fixture := fixtureReference()
	projectCtx := owner("project-owner")
	principal, _ := identity.PrincipalFromContext(projectCtx)
	scope := Scope{
		Purpose: ProjectSyntheticPurpose, Provider: Provider, Model: Model,
		ReferenceID: "farmer-master-v1", ProjectID: "av11",
		CharacterID: "minecraft-farmer", SHA256: sha256.Sum256(fixture),
	}
	var calls atomic.Int32
	s, err := NewWithProjectSyntheticGrants(engineFunc(func(context.Context, string, []byte, int) ([]byte, error) {
		calls.Add(1)
		return []byte{7, 9}, nil
	}), []ProjectSyntheticGrant{{Owner: principal, Scope: scope}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	receipt, err := s.ApproveProjectSynthetic(projectCtx, scope)
	if err != nil {
		t.Fatal(err)
	}
	// Advance the authority clock to the exact expiry boundary without waiting
	// for the timer goroutine; the execution gate must still reject it.
	s.consent.clock = func() time.Time { return receipt.ExpiresAt }
	req := Request{Purpose: scope.Purpose, Provider: scope.Provider, Model: scope.Model,
		ReferenceID: scope.ReferenceID, ProjectID: scope.ProjectID, CharacterID: scope.CharacterID,
		Receipt: receipt.Token, Text: "The path bends back toward home.", ReferencePCM: bytes.Clone(fixture)}
	if audio, err := s.Execute(projectCtx, req); audio != nil || !errors.Is(err, ErrConsent) {
		t.Fatalf("expired project-synthetic approval reached inference or returned audio: %v", err)
	}
	wiped(t, req.ReferencePCM)
	if calls.Load() != 0 {
		t.Fatal("expired project-synthetic approval reached the engine")
	}
}

func TestProjectSyntheticRevocationDuringInferenceInhibitsEgress(t *testing.T) {
	fixture := fixtureReference()
	projectCtx := owner("project-owner")
	principal, _ := identity.PrincipalFromContext(projectCtx)
	scope := Scope{
		Purpose: ProjectSyntheticPurpose, Provider: Provider, Model: Model,
		ReferenceID: "farmer-master-v1", ProjectID: "av11",
		CharacterID: "minecraft-farmer", SHA256: sha256.Sum256(fixture),
	}
	started := make(chan struct{})
	observedCancellation := make(chan struct{})
	allowFinish := make(chan struct{})
	var output []byte
	var calls atomic.Int32
	s, err := NewWithProjectSyntheticGrants(engineFunc(func(ctx context.Context, _ string, _ []byte, _ int) ([]byte, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		close(observedCancellation)
		<-allowFinish
		output = []byte{77, 55}
		return output, nil
	}), []ProjectSyntheticGrant{{Owner: principal, Scope: scope}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	receipt, err := s.ApproveProjectSyntheticAttempt(projectCtx, scope, "av11-live-attempt")
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Purpose: scope.Purpose, Provider: scope.Provider, Model: scope.Model,
		ReferenceID: scope.ReferenceID, ProjectID: scope.ProjectID, CharacterID: scope.CharacterID,
		Receipt: receipt.Token, Text: "The path bends back toward home.", ReferencePCM: bytes.Clone(fixture)}
	type result struct {
		wav []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		wav, err := s.Execute(projectCtx, req)
		done <- result{wav: wav, err: err}
	}()
	<-started
	if err := s.RevokeProjectSyntheticAttempt(projectCtx, scope, "av11-live-attempt"); err != nil {
		t.Fatal(err)
	}
	<-observedCancellation
	close(allowFinish)
	got := <-done
	if got.wav != nil || !errors.Is(got.err, context.Canceled) {
		t.Fatalf("revoked project-synthetic run released output: %d bytes, error %v", len(got.wav), got.err)
	}
	wiped(t, req.ReferencePCM)
	wiped(t, output)
	if calls.Load() != 1 {
		t.Fatalf("engine calls = %d, want one in-flight call", calls.Load())
	}
}

func TestMismatchedReferenceOwnerAndReplayDoNotReachInference(t *testing.T) {
	var calls int
	var result []byte
	s := service(t, func(_ context.Context, _ string, ref []byte, maxSamples int) ([]byte, error) {
		calls++
		if maxSamples != SampleRate*7 || !bytes.Equal(ref, fixtureReference()) {
			t.Fatal("wrong reference or output bound")
		}
		result = []byte{77, 55}
		return result, nil
	})
	ctx := owner("speaker-a")
	token := approve(t, s, ctx, request(fixtureReference())).Token
	mismatches := []struct {
		ctx  context.Context
		edit func(*Request)
	}{
		{owner("speaker-b"), func(*Request) {}},
		{ctx, func(r *Request) { r.ReferenceID = "source-2" }},
		{ctx, func(r *Request) { r.ReferencePCM[0] ^= 1 }},
		{ctx, func(r *Request) { r.Receipt = "" }},
		{ctx, func(r *Request) { r.Receipt = token[:len(token)-1] + "@" }},
	}
	for _, mismatch := range mismatches {
		req := request(fixtureReference())
		req.Receipt = token
		mismatch.edit(&req)
		if wav, err := s.Execute(mismatch.ctx, req); !errors.Is(err, ErrConsent) || wav != nil {
			t.Fatalf("mismatch released audio or unexpected error: %v", err)
		}
		wiped(t, req.ReferencePCM)
	}
	if err := s.Revoke(owner("speaker-b"), token); !errors.Is(err, ErrConsent) {
		t.Fatalf("foreign revoke error = %v", err)
	}
	req := request(fixtureReference())
	req.Receipt = token
	wav, err := s.Execute(ctx, req)
	if err != nil || !bytes.HasPrefix(wav, []byte("RIFF")) || !bytes.Equal(wav[44:], []byte{77, 55}) {
		t.Fatalf("valid approval did not release WAV: %v", err)
	}
	wiped(t, req.ReferencePCM)
	wiped(t, result)
	req.ReferencePCM = fixtureReference()
	if wav, err := s.Execute(ctx, req); !errors.Is(err, ErrConsent) || wav != nil || calls != 1 {
		t.Fatalf("replay released audio or unexpected error: %v, calls %d", err, calls)
	}
	wiped(t, req.ReferencePCM)
}

func TestReferenceAndOutputLimits(t *testing.T) {
	ctx := owner("speaker-a")
	var output []byte
	var calls int
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		calls++
		return output, nil
	})
	for _, size := range []int{0, minReferenceBytes - 2, minReferenceBytes + 1, maxReferenceBytes + 2} {
		req := request(bytes.Repeat([]byte{1}, size))
		if wav, err := s.Execute(ctx, req); !errors.Is(err, ErrInput) || wav != nil {
			t.Fatalf("size %d accepted: %v", size, err)
		}
		wiped(t, req.ReferencePCM)
	}
	req := request(fixtureReference())
	req.Receipt = approve(t, s, ctx, req).Token
	req.Text = string(bytes.Repeat([]byte{'x'}, maxTextBytes+1))
	if _, err := s.Execute(ctx, req); !errors.Is(err, ErrInput) || calls != 0 {
		t.Fatalf("text limit = %v after %d engine calls", err, calls)
	}
	wiped(t, req.ReferencePCM)
	for _, size := range []int{0, 1, maxOutputSamples*2 + 2} {
		output = bytes.Repeat([]byte{1}, size)
		req := request(bytes.Repeat([]byte{1}, maxReferenceBytes))
		req.Receipt = approve(t, s, ctx, req).Token
		if wav, err := s.Execute(ctx, req); !errors.Is(err, ErrInference) || wav != nil {
			t.Fatalf("engine output size %d released: %v", size, err)
		}
		wiped(t, req.ReferencePCM)
		wiped(t, output)
	}
}

func TestRevokeDuringInferenceInhibitsEgressAndBoundsConcurrency(t *testing.T) {
	ctx := owner("speaker-a")
	started := make(chan struct{})
	observedCancellation := make(chan struct{})
	allowFinish := make(chan struct{})
	var output []byte
	s := service(t, func(ctx context.Context, _ string, _ []byte, _ int) ([]byte, error) {
		close(started)
		<-ctx.Done()
		close(observedCancellation)
		<-allowFinish
		output = []byte{77, 55}
		return output, nil
	})
	req := request(fixtureReference())
	req.Receipt = approve(t, s, ctx, req).Token
	type response struct {
		wav []byte
		err error
	}
	done := make(chan response, 1)
	go func() {
		wav, err := s.Execute(ctx, req)
		done <- response{wav: wav, err: err}
	}()
	<-started
	other := request(fixtureReference())
	other.Receipt = approve(t, s, ctx, other).Token
	if wav, err := s.Execute(ctx, other); !errors.Is(err, ErrBusy) || wav != nil {
		t.Errorf("second simultaneous request error = %v", err)
	}
	wiped(t, other.ReferencePCM)
	if err := s.Revoke(ctx, req.Receipt); err != nil {
		t.Errorf("revoke: %v", err)
	}
	<-observedCancellation
	close(allowFinish)
	got := <-done
	if got.wav != nil || !errors.Is(got.err, context.Canceled) {
		t.Fatalf("revoked synthesis output = %d bytes, error %v", len(got.wav), got.err)
	}
	wiped(t, req.ReferencePCM)
	wiped(t, output)
}

func TestExpiredRevokedClosedAndDeadlineRefusal(t *testing.T) {
	ctx := owner("speaker-a")
	s := service(t, func(ctx context.Context, _ string, _ []byte, _ int) ([]byte, error) {
		<-ctx.Done()
		return []byte{77, 55}, ctx.Err()
	})
	s.limit = 5 * time.Millisecond
	req := request(fixtureReference())
	req.Receipt = approve(t, s, ctx, req).Token
	if wav, err := s.Execute(ctx, req); !errors.Is(err, context.DeadlineExceeded) || wav != nil {
		t.Fatalf("deadline: %v", err)
	}
	wiped(t, req.ReferencePCM)
	for _, action := range []string{"expired", "revoked", "closed"} {
		req = request(fixtureReference())
		staged := approve(t, s, ctx, req)
		req.Receipt = staged.Token
		if action == "expired" {
			s.consent.clock = func() time.Time { return staged.ExpiresAt }
		}
		if action == "revoked" {
			if err := s.Revoke(ctx, req.Receipt); err != nil {
				t.Fatal(err)
			}
		}
		if action == "closed" {
			s.Close()
		}
		if wav, err := s.Execute(ctx, req); !errors.Is(err, ErrConsent) || wav != nil {
			t.Fatalf("%s: %v", action, err)
		}
		wiped(t, req.ReferencePCM)
		s.consent.clock = time.Now
	}
}

func TestInferenceFailureAndPanicStillConsumeAndClear(t *testing.T) {
	ctx := owner("speaker-a")
	var attempts atomic.Int32
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		if attempts.Add(1) == 2 {
			panic("fixture panic")
		}
		return nil, errors.New("private backend detail")
	})
	req := request(fixtureReference())
	req.Receipt = approve(t, s, ctx, req).Token
	if _, err := s.Execute(ctx, req); err != ErrInference {
		t.Fatalf("backend detail was exposed or wrong error: %v", err)
	}
	wiped(t, req.ReferencePCM)
	req.ReferencePCM = fixtureReference()
	if _, err := s.Execute(ctx, req); err != ErrConsent {
		t.Fatalf("failed attempt could be reused: %v", err)
	}
	req.ReferencePCM = fixtureReference()
	req.Receipt = approve(t, s, ctx, req).Token
	if wav, err := s.Execute(ctx, req); wav != nil || err != ErrInference {
		t.Fatalf("backend panic was not contained: %v", err)
	}
	wiped(t, req.ReferencePCM)
	req.ReferencePCM = fixtureReference()
	if _, err := s.Execute(ctx, req); err != ErrConsent {
		t.Fatalf("panicked attempt could be reused: %v", err)
	}
}

func TestCloseWaitsForCanceledInferenceAndReferenceCleanup(t *testing.T) {
	ctx := owner("speaker-a")
	started := make(chan struct{})
	s := service(t, func(ctx context.Context, _ string, _ []byte, _ int) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return []byte{55, 44}, nil
	})
	req := request(fixtureReference())
	req.Receipt = approve(t, s, ctx, req).Token
	done := make(chan error, 1)
	go func() {
		wav, err := s.Execute(ctx, req)
		if wav != nil {
			t.Error("shutdown returned audio")
		}
		done <- err
	}()
	<-started
	s.Close()
	wiped(t, req.ReferencePCM)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown error = %v", err)
	}
}

func TestFreshApprovalIsCheckedAgainBeforeEgress(t *testing.T) {
	ctx := owner("speaker-a")
	var now = time.Now()
	var expired time.Time
	engineOutput := []byte{55, 44}
	s := service(t, func(context.Context, string, []byte, int) ([]byte, error) {
		// Advance only the authority clock, so cancellation cannot be the
		// reason the completed bytes are refused.
		now = expired
		return engineOutput, nil
	})
	s.consent.clock = func() time.Time { return now }
	req := request(fixtureReference())
	grant := approve(t, s, ctx, req)
	req.Receipt, expired = grant.Token, grant.ExpiresAt
	if wav, err := s.Execute(ctx, req); wav != nil || !errors.Is(err, ErrConsent) {
		t.Fatalf("stale egress authorization returned %d bytes, error %v", len(wav), err)
	}
	wiped(t, engineOutput)
	wiped(t, req.ReferencePCM)
}
