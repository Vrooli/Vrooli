package fullsetup

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"golang.org/x/mod/semver"
)

// Status is the read-only visible state of the full local setup owner.
type Status struct {
	Supported        bool
	Target           Target
	Detail           string
	Readiness        Readiness
	Recovery         RecoveryStatus
	Sources          []Source
	DefaultSourceID  string
	Profiles         []string
	SuggestedVersion string
}

type ConfirmRequest struct {
	Request
	ReviewSHA256 string
}

type Service struct {
	ThisComputer     func() *libraryv1.Computer
	Driver           Driver
	Authorize        func(context.Context) error
	SuggestedVersion func() string
}

func profiles() []string {
	return []string{ProfileDevelopment, ProfileProduction}
}

func classified(err error) error {
	if err == nil {
		return nil
	}
	var invalidErr *InvalidError
	var refusedErr *RefusedError
	var unavailableErr *UnavailableError
	if errors.As(err, &invalidErr) || errors.As(err, &refusedErr) || errors.As(err, &unavailableErr) {
		return err
	}
	return &RefusedError{Message: err.Error(), Cause: err}
}

func (s *Service) driver() (Driver, error) {
	if s == nil || s.Driver == nil {
		return nil, &UnavailableError{Message: "The signed full setup owner is not available on this computer."}
	}
	return s.Driver, nil
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	driver, err := s.driver()
	if err != nil {
		return Status{}, err
	}
	inspection, err := driver.Inspect(ctx)
	if err != nil {
		return Status{}, classified(err)
	}
	status := Status{
		Supported: inspection.Supported, Target: inspection.Target,
		Detail: inspection.Detail, Readiness: inspection.Readiness, Recovery: inspection.Recovery,
		Sources: driver.Sources(), Profiles: profiles(),
	}
	if len(status.Sources) > 0 {
		status.DefaultSourceID = status.Sources[0].ID
	}
	if s.SuggestedVersion != nil {
		status.SuggestedVersion = strings.TrimSpace(s.SuggestedVersion())
	}
	return status, nil
}

func validDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validPublisherPin(value string) bool {
	hexPart, ok := strings.CutPrefix(value, "sha256:")
	return ok && validDigest(hexPart)
}

func (s *Service) resolve(ctx context.Context, request Request) (Request, error) {
	driver, err := s.driver()
	if err != nil {
		return Request{}, err
	}
	request.SourceID = strings.TrimSpace(request.SourceID)
	if request.SourceID == "" {
		return Request{}, invalid("Choose a signed release location from the server-configured list.")
	}
	found := false
	for _, source := range driver.Sources() {
		if source.ID == request.SourceID {
			found = true
			if (strings.TrimSpace(source.ReleaseURL) == "") == (strings.TrimSpace(source.Files) == "") {
				return Request{}, &UnavailableError{Message: "The configured signed release location is incomplete. Fix this computer's release configuration."}
			}
			break
		}
	}
	if !found {
		return Request{}, invalid("Choose a signed release location from the server-configured list.")
	}
	request.Version = strings.TrimSpace(request.Version)
	if !semver.IsValid(request.Version) || semver.Canonical(request.Version) != request.Version || semver.Prerelease(request.Version) != "" || semver.Build(request.Version) != "" {
		return Request{}, invalid("Choose an exact fixed release tag such as v1.2.3.")
	}
	switch strings.TrimSpace(request.Profile) {
	case ProfileDevelopment:
		request.Profile = ProfileDevelopment
	case ProfileProduction:
		request.Profile = ProfileProduction
	default:
		return Request{}, invalid("Choose the development or production full setup profile.")
	}
	request.Revision = strings.TrimSpace(request.Revision)
	request.Publisher = strings.TrimSpace(request.Publisher)
	if request.Publisher != "" && !validPublisherPin(request.Publisher) {
		return Request{}, invalid("Choose a publisher fingerprint written as sha256:<64 lowercase hex>.")
	}
	return request, nil
}

func (s *Service) Review(ctx context.Context, request Request) (Plan, error) {
	resolved, err := s.resolve(ctx, request)
	if err != nil {
		return Plan{}, err
	}
	driver, _ := s.driver()
	plan, err := driver.Review(ctx, resolved)
	if err != nil {
		return Plan{}, classified(err)
	}
	return plan, nil
}

func (s *Service) Confirm(ctx context.Context, request ConfirmRequest) (Outcome, error) {
	if err := s.authorize(ctx); err != nil {
		return Outcome{}, err
	}
	if !validDigest(request.ReviewSHA256) {
		return Outcome{}, invalid("Review this exact full setup before confirming it.")
	}
	resolved, err := s.resolve(ctx, request.Request)
	if err != nil {
		return Outcome{}, err
	}
	driver, _ := s.driver()
	outcome, err := driver.Confirm(ctx, resolved, request.ReviewSHA256)
	if err != nil {
		return Outcome{}, classified(err)
	}
	if outcome.Verification.SchemaVersion == 0 {
		return Outcome{}, &RefusedError{Message: "The release installer did not report the confirmed full setup. Review it and try again."}
	}
	return outcome, nil
}

func (s *Service) ReviewUpgrade(ctx context.Context, request Request) (TransitionPlan, error) {
	resolved, err := s.resolve(ctx, request)
	if err != nil {
		return TransitionPlan{}, err
	}
	driver, _ := s.driver()
	plan, err := driver.ReviewUpgrade(ctx, resolved)
	if err != nil {
		return TransitionPlan{}, classified(err)
	}
	return plan, nil
}

func (s *Service) ConfirmUpgrade(ctx context.Context, request ConfirmRequest) (TransitionOutcome, error) {
	if err := s.authorize(ctx); err != nil {
		return TransitionOutcome{}, err
	}
	if !validDigest(request.ReviewSHA256) {
		return TransitionOutcome{}, invalid("Review this exact full setup upgrade before confirming it.")
	}
	resolved, err := s.resolve(ctx, request.Request)
	if err != nil {
		return TransitionOutcome{}, err
	}
	driver, _ := s.driver()
	outcome, err := driver.ConfirmUpgrade(ctx, resolved, request.ReviewSHA256)
	if err != nil {
		if outcome.Message != "" && outcome.Verification.SchemaVersion != 0 {
			outcome.Complete = false
			return outcome, nil
		}
		return TransitionOutcome{}, classified(err)
	}
	if outcome.Verification.SchemaVersion == 0 {
		return TransitionOutcome{}, &RefusedError{Message: "The release installer did not report the confirmed full setup upgrade. Review it and try again."}
	}
	return outcome, nil
}

func (s *Service) ReviewRollback(ctx context.Context) (TransitionPlan, error) {
	driver, err := s.driver()
	if err != nil {
		return TransitionPlan{}, err
	}
	plan, err := driver.ReviewRollback(ctx)
	if err != nil {
		return TransitionPlan{}, classified(err)
	}
	return plan, nil
}

type TransitionConfirmRequest struct {
	ReviewSHA256 string
}

func (s *Service) ConfirmRollback(ctx context.Context, request TransitionConfirmRequest) (TransitionOutcome, error) {
	if err := s.authorize(ctx); err != nil {
		return TransitionOutcome{}, err
	}
	if !validDigest(request.ReviewSHA256) {
		return TransitionOutcome{}, invalid("Review the retained signed full setup generation before rolling back.")
	}
	driver, err := s.driver()
	if err != nil {
		return TransitionOutcome{}, err
	}
	outcome, err := driver.ConfirmRollback(ctx, request.ReviewSHA256)
	if err != nil {
		if outcome.Message != "" && outcome.Verification.SchemaVersion != 0 {
			outcome.Complete = false
			return outcome, nil
		}
		return TransitionOutcome{}, classified(err)
	}
	if outcome.Verification.SchemaVersion == 0 {
		return TransitionOutcome{}, &RefusedError{Message: "The release installer did not report the confirmed full setup rollback. Review it and try again."}
	}
	return outcome, nil
}

func (s *Service) Verify(ctx context.Context) (Readiness, error) {
	driver, err := s.driver()
	if err != nil {
		return Readiness{}, err
	}
	readiness, err := driver.Verify(ctx)
	if err != nil {
		return Readiness{}, classified(err)
	}
	return readiness, nil
}

func (s *Service) authorize(ctx context.Context) error {
	if s == nil || s.Authorize == nil {
		return &RefusedError{Message: "Confirming a full setup needs the person at this computer."}
	}
	if err := s.Authorize(ctx); err != nil {
		return err
	}
	return nil
}
