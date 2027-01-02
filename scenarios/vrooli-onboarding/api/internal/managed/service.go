// Package managed owns the optional, current-account Windows connection that
// Cepheus reviews and confirms. It never grants access, pairs a computer or
// installs a service. The minimal profile is fixed; review changes no state.
package managed

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/companionchoice"
	"golang.org/x/mod/semver"
)

const (
	StateNone        = "none"
	StateInstalled   = "installed"
	StateDamaged     = "damaged"
	StateExternal    = "external"
	StateUnsupported = "unsupported"

	ActionInstall  = "install"
	ActionUpdate   = "update"
	ActionRepair   = "repair"
	ActionRollback = "rollback"
	ActionRemove   = "remove"
)

type Platform struct {
	OS   string
	Arch string
}

type Source struct {
	ID     string
	Name   string
	Detail string
}

type Version struct {
	Version        string
	Revision       string
	ManifestSHA256 string
	InstalledAt    string
	BinaryPath     string
	PreviousSHA256 string
	AgentSHA256    string
}

type Volume struct {
	ID           string
	Uses         []string
	Drive        string
	FreeBytes    uint64
	PeakBytes    uint64
	ReserveBytes uint64
}

type Plan struct {
	TargetOS       string
	TargetArch     string
	Profile        string
	Version        string
	Revision       string
	ManifestSHA256 string
	PreviousSHA256 string
	AcquiredBytes  uint64
	LocalBytes     uint64
	DownloadBytes  uint64
	RetainedBytes  uint64
	ReuseBytes     uint64
	Repair         bool
	Volumes        []Volume
	ReviewSHA256   string
	InstalledAt    string
	BinaryPath     string
}

type Request struct {
	Version  string
	Repair   bool
	SourceID string
}

type ConfirmRequest struct {
	Request
	ReviewSHA256 string
}

type Outcome struct {
	Plan      *Plan
	Installed *Version
}

type RollbackPlan struct {
	CurrentVersion         string
	CurrentManifestSHA256  string
	PreviousVersion        string
	PreviousManifestSHA256 string
	ReviewSHA256           string
}

type RollbackConfirm struct {
	CurrentManifestSHA256  string
	PreviousManifestSHA256 string
	ReviewSHA256           string
}

type RemovalItem struct {
	Label    string
	Detail   string
	Bytes    uint64
	HasBytes bool
}

type RemovalPlan struct {
	Version        string
	Revision       string
	ManifestSHA256 string
	PreviousSHA256 string
	BinaryPath     string
	InstallDir     string
	PreviousDir    string
	ReceiptPath    string
	RemovedBytes   uint64
	RetainedBytes  uint64
	Goes           []RemovalItem
	Retained       []RemovalItem
	ReviewSHA256   string
	InProgress     bool
}

type RemovalConfirm struct {
	ReviewSHA256        string
	ApproveIrreversible bool
}

type RemovalOutcome struct {
	Plan      RemovalPlan
	Removed   []RemovalItem
	Remaining []RemovalItem
	Retained  []RemovalItem
	Complete  bool
	Message   string
}

type RemovalVerification struct {
	Complete  bool
	Removed   []RemovalItem
	Remaining []RemovalItem
	Retained  []RemovalItem
	Message   string
}

type Inspection struct {
	Platform        Platform
	Supported       bool
	SupportedReason string
	External        bool
	ExternalReason  string
	Managed         bool
	Verified        bool
	Current         *Version
	Previous        *Version
	PreviousProblem string
	Damage          string
	// Removal says whether the verified managed runtime can be reviewed for
	// removal and, when not, why the choice is unavailable.
	RemovalAvailable bool
	RemovalReason    string
}

// Driver is the local release authority. It uses the authenticated release
// installer and the current account's receipt. It accepts no path, command or
// environment from the browser.
type Driver interface {
	Sources() []Source
	Inspect(ctx context.Context) (Inspection, error)
	Review(ctx context.Context, request Request) (Plan, error)
	Confirm(ctx context.Context, request ConfirmRequest) (Outcome, error)
	ReviewRollback(ctx context.Context) (RollbackPlan, error)
	ConfirmRollback(ctx context.Context, request RollbackConfirm) (Version, error)
	ReviewRemoval(ctx context.Context) (RemovalPlan, error)
	ConfirmRemoval(ctx context.Context, request RemovalConfirm) (RemovalOutcome, error)
	VerifyRemoval(ctx context.Context, review string) (RemovalVerification, error)
}

type Action struct {
	ID        string
	Available bool
	Reason    string
}

type Status struct {
	State             string
	Platform          Platform
	Supported         bool
	Current           *Version
	Previous          *Version
	Detail            string
	Actions           []Action
	Sources           []Source
	DefaultSourceID   string
	RollbackAvailable bool
	SuggestedVersion  string
}

type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

type RefusedError struct {
	Message string
	Cause   error
}

func (e *RefusedError) Error() string { return e.Message }
func (e *RefusedError) Unwrap() error { return e.Cause }

// Service turns the local account state into the choices Cepheus can show.
type Service struct {
	ThisComputer func() *libraryv1.Computer
	Driver       Driver
	// Authorize confirms this is the current account's person with authority
	// to change the computer. Confirmation fails closed without it.
	Authorize func(context.Context) error
	// SuggestedVersion returns the fixed tag of the verified release running
	// on this computer. It is only a review default; the installer still
	// resolves and checks the tag the person submits.
	SuggestedVersion func() string
	// Companion is the separate per-account desktop availability choice. It is
	// off by default and never grants access.
	Companion *companionchoice.Service
}

func invalid(format string, args ...any) error {
	return &InvalidError{Message: fmt.Sprintf(format, args...)}
}

func refused(err error) error {
	if err == nil {
		return nil
	}
	var invalidErr *InvalidError
	var refusedErr *RefusedError
	if errors.As(err, &invalidErr) || errors.As(err, &refusedErr) {
		return err
	}
	return &RefusedError{Message: err.Error(), Cause: err}
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s.Driver == nil {
		return Status{}, errors.New("the managed connection is not available here")
	}
	inspection, err := s.Driver.Inspect(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read this account's managed connection: %w", err)
	}
	status := Status{
		Platform: inspection.Platform, Supported: inspection.Supported,
		Current: inspection.Current, Previous: inspection.Previous,
		Sources: s.Driver.Sources(),
	}
	if len(status.Sources) > 0 {
		status.DefaultSourceID = status.Sources[0].ID
	}
	if s.SuggestedVersion != nil {
		status.SuggestedVersion = strings.TrimSpace(s.SuggestedVersion())
	}
	unsupportedReason := inspection.SupportedReason
	if unsupportedReason == "" {
		unsupportedReason = "The managed connection is for Windows x64. Apps that work offline keep working without it."
	}
	switch {
	case !inspection.Supported:
		status.State = StateUnsupported
		status.Detail = unsupportedReason
		status.Actions = unavailable(unsupportedReason)
	case inspection.External:
		status.State = StateExternal
		status.Detail = inspection.ExternalReason
		if status.Detail == "" {
			status.Detail = "This account already has a different installation. The managed connection keeps it separate and does not replace it."
		}
		status.Actions = unavailable(status.Detail)
	case inspection.Managed && inspection.Verified:
		status.State = StateInstalled
		status.Detail = "The selected release is verified for this account. Apps that work offline keep working without it."
		rollback, rollbackReason := rollbackChoice(inspection)
		status.RollbackAvailable = rollback
		removeReason := inspection.RemovalReason
		if removeReason == "" {
			removeReason = "Review removing only this verified managed runtime and its receipt. Your apps' data stays."
		}
		status.Actions = []Action{
			{ID: ActionInstall, Available: false, Reason: "A managed connection is already installed for this account."},
			{ID: ActionUpdate, Available: true, Reason: "Review a newer fixed release to update."},
			{ID: ActionRepair, Available: false, Reason: "Only needed when the selected release is missing or damaged."},
			{ID: ActionRollback, Available: rollback, Reason: rollbackReason},
			{ID: ActionRemove, Available: inspection.RemovalAvailable, Reason: removeReason},
		}
	case inspection.Managed:
		status.State = StateDamaged
		status.Detail = inspection.Damage
		if status.Detail == "" {
			status.Detail = "The installed release is missing or damaged. Repair it or go back to the release kept before it."
		}
		rollback, rollbackReason := rollbackChoice(inspection)
		status.RollbackAvailable = rollback
		status.Actions = []Action{
			{ID: ActionInstall, Available: false, Reason: "This account already has a managed connection. Repair it or go back to the release kept before it."},
			{ID: ActionUpdate, Available: false, Reason: "Repair the selected release before changing versions."},
			{ID: ActionRepair, Available: true, Reason: "Review the same fixed release to restore the selected copy."},
			{ID: ActionRollback, Available: rollback, Reason: rollbackReason},
			{ID: ActionRemove, Available: inspection.RemovalAvailable, Reason: chooseString(inspection.RemovalAvailable, inspection.RemovalReason, "Repair the installed release before removing it; its damaged bytes cannot be verified safely.")},
		}
	default:
		status.State = StateNone
		status.Detail = "The managed connection is optional and small. It is fixed to the minimal setup and does not pair this computer or add access. Apps that work offline keep working without it."
		if len(status.Sources) == 0 {
			status.Detail = "No signed release location is available on this computer. Apps that work offline keep working without it."
			status.Actions = unavailable("No signed release location is available on this computer.")
		} else {
			status.Actions = []Action{
				{ID: ActionInstall, Available: true, Reason: "Install the minimal Windows connection from a fixed release."},
				{ID: ActionUpdate, Available: false, Reason: "Install the managed connection first."},
				{ID: ActionRepair, Available: false, Reason: "Only needed when an installed release is missing or damaged."},
				{ID: ActionRollback, Available: false, Reason: "No earlier release is kept on this account."},
				{ID: ActionRemove, Available: false, Reason: "Install the managed connection first."},
			}
		}
	}
	return status, nil
}

func chooseString(ok bool, whenTrue, fallback string) string {
	if ok && whenTrue != "" {
		return whenTrue
	}
	return fallback
}

func rollbackChoice(inspection Inspection) (bool, string) {
	if inspection.Previous != nil && inspection.PreviousProblem == "" {
		return true, "Go back to the release kept before this one."
	}
	if inspection.PreviousProblem != "" {
		return false, inspection.PreviousProblem
	}
	return false, "No earlier release is kept on this account."
}

func unavailable(reason string) []Action {
	return []Action{
		{ID: ActionInstall, Available: false, Reason: reason},
		{ID: ActionUpdate, Available: false, Reason: reason},
		{ID: ActionRepair, Available: false, Reason: reason},
		{ID: ActionRollback, Available: false, Reason: reason},
		{ID: ActionRemove, Available: false, Reason: reason},
	}
}

func (s *Service) resolve(ctx context.Context, request Request) (Request, error) {
	if s.Driver == nil {
		return Request{}, errors.New("the managed connection is not available here")
	}
	version := strings.TrimSpace(request.Version)
	if !semver.IsValid(version) || semver.Canonical(version) != version {
		return Request{}, invalid("Choose a fixed release tag such as v1.2.3.")
	}
	request.Version = version
	request.SourceID = strings.TrimSpace(request.SourceID)
	sources := s.Driver.Sources()
	if len(sources) == 0 {
		return Request{}, invalid("No signed release location is available on this computer.")
	}
	if request.SourceID == "" {
		request.SourceID = sources[0].ID
	}
	for _, source := range sources {
		if source.ID == request.SourceID {
			return request, nil
		}
	}
	return Request{}, invalid("Choose a release location from the available list.")
}

func validReviewDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (s *Service) Review(ctx context.Context, request Request) (Plan, error) {
	resolved, err := s.resolve(ctx, request)
	if err != nil {
		return Plan{}, err
	}
	plan, err := s.Driver.Review(ctx, resolved)
	if err != nil {
		return Plan{}, refused(err)
	}
	return plan, nil
}

func (s *Service) Confirm(ctx context.Context, request ConfirmRequest) (Outcome, error) {
	if err := s.authorize(ctx); err != nil {
		return Outcome{}, err
	}
	resolved, err := s.resolve(ctx, request.Request)
	if err != nil {
		return Outcome{}, err
	}
	if !validReviewDigest(request.ReviewSHA256) {
		return Outcome{}, invalid("Review that exact fixed release before confirming it.")
	}
	outcome, err := s.Driver.Confirm(ctx, ConfirmRequest{Request: resolved, ReviewSHA256: request.ReviewSHA256})
	if err != nil {
		return Outcome{}, refused(err)
	}
	if outcome.Installed == nil || outcome.Plan == nil {
		return Outcome{}, &RefusedError{Message: "The release installer did not report the confirmed connection. Review it and try again."}
	}
	return outcome, nil
}

func (s *Service) ReviewRollback(ctx context.Context) (RollbackPlan, error) {
	if s.Driver == nil {
		return RollbackPlan{}, errors.New("the managed connection is not available here")
	}
	plan, err := s.Driver.ReviewRollback(ctx)
	if err != nil {
		return RollbackPlan{}, refused(err)
	}
	return plan, nil
}

func (s *Service) ConfirmRollback(ctx context.Context, request RollbackConfirm) (Version, error) {
	if err := s.authorize(ctx); err != nil {
		return Version{}, err
	}
	if s.Driver == nil {
		return Version{}, errors.New("the managed connection is not available here")
	}
	if !validReviewDigest(request.CurrentManifestSHA256) || !validReviewDigest(request.PreviousManifestSHA256) ||
		!validReviewDigest(request.ReviewSHA256) || request.CurrentManifestSHA256 == request.PreviousManifestSHA256 {
		return Version{}, invalid("Review the current release and the kept earlier release before going back.")
	}
	installed, err := s.Driver.ConfirmRollback(ctx, request)
	if err != nil {
		return Version{}, refused(err)
	}
	return installed, nil
}

// ReviewRemoval returns the verified managed runtime paths and retained app
// data without changing anything.
func (s *Service) ReviewRemoval(ctx context.Context) (RemovalPlan, error) {
	if s.Driver == nil {
		return RemovalPlan{}, errors.New("the managed connection is not available here")
	}
	plan, err := s.Driver.ReviewRemoval(ctx)
	if err != nil {
		return RemovalPlan{}, refused(err)
	}
	return plan, nil
}

// ConfirmRemoval removes only the reviewed managed runtime after a separate
// explicit irreversible approval and current-account authorization.
func (s *Service) ConfirmRemoval(ctx context.Context, request RemovalConfirm) (RemovalOutcome, error) {
	if err := s.authorize(ctx); err != nil {
		return RemovalOutcome{}, err
	}
	if s.Driver == nil {
		return RemovalOutcome{}, errors.New("the managed connection is not available here")
	}
	if !request.ApproveIrreversible {
		return RemovalOutcome{}, invalid("Separate explicit approval of irreversible removal is required.")
	}
	if !validReviewDigest(request.ReviewSHA256) {
		return RemovalOutcome{}, invalid("Review the exact managed runtime removal before confirming it.")
	}
	outcome, err := s.Driver.ConfirmRemoval(ctx, request)
	if err != nil {
		return RemovalOutcome{}, refused(err)
	}
	return outcome, nil
}

// VerifyRemoval independently observes a reviewed managed runtime removal.
func (s *Service) VerifyRemoval(ctx context.Context, review string) (RemovalVerification, error) {
	if s.Driver == nil {
		return RemovalVerification{}, errors.New("the managed connection is not available here")
	}
	if !validReviewDigest(review) {
		return RemovalVerification{}, invalid("Review the exact managed runtime removal before checking it.")
	}
	verification, err := s.Driver.VerifyRemoval(ctx, review)
	if err != nil {
		return RemovalVerification{}, refused(err)
	}
	return verification, nil
}

func (s *Service) authorize(ctx context.Context) error {
	if s.Authorize == nil {
		return &RefusedError{Message: "Confirming a release needs the person at this computer."}
	}
	if err := s.Authorize(ctx); err != nil {
		return err
	}
	return nil
}
