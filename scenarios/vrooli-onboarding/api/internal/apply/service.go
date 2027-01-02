// Package apply owns the transport-free apply contract used by the Connect
// handler and the onboarding composition root.
package apply

import (
	"context"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/servicecall"
)

// Action is one thing the engine can do. The setup flow and the library both
// plan in these, and one engine carries them out.
type Action string

const (
	InstallTool    Action = "install_tool"
	ApplySafeguard Action = "apply_safeguard"
	// SetEngine turns a shared part On or Off.
	SetEngine Action = "set_engine"
	// SetMode stores how an app runs and makes it so. Value is the mode.
	SetMode Action = "set_mode"
	// ClearMode takes the mode away, as if the app was never set up here.
	ClearMode Action = "clear_mode"
	// RestartApp starts an app again. Its mode stays.
	RestartApp Action = "restart_app"
	// AddPackage, UpdatePackage, GoBackPackage and RemovePackage change the files
	// of an added app. Value is the AgreedPackage.
	AddPackage    Action = "add_package"
	UpdatePackage Action = "update_package"
	GoBackPackage Action = "go_back_package"
	RemovePackage Action = "remove_package"
	// RemoveEngine takes a shared part away and keeps what is stored in it.
	RemoveEngine Action = "remove_engine"
	// GiveRoom makes an app one of yours. SetRoom picks its kind of room.
	// TidyHouse gives every room a new place.
	GiveRoom  Action = "give_room"
	SetRoom   Action = "set_room"
	TidyHouse Action = "tidy_house"
	// KeepMine stops asking about one release of an app. Value is that release.
	KeepMine Action = "keep_mine"
	// SetRule changes one house rule.
	SetRule Action = "set_rule"

	On  = "on"
	Off = "off"
)

type Item struct {
	ID            string
	Kind          string
	Name          string
	Action        Action
	Value         string
	Dependencies  []string
	Required      bool
	Privileged    bool
	ObservedState string
}

type Step struct {
	Item
	State         string
	LegacyOutcome string
	Disposition   string
	Error         string
	Remediation   string
	BlockedBy     string
	ErrorCode     string
	StartedAt     string
	CompletedAt   string
}

type Run struct {
	ID              string
	Status          string
	SelectionDigest string
	StartedAt       string
	CompletedAt     string
	Error           string
	Steps           []Step
	Blockers        []Blocker
	Degraded        []Blocker
	RunnerPID       int
	Heartbeat       string
}

type Blocker struct {
	Kind        string
	Name        string
	Reason      string
	Remediation string
}

type Plan struct {
	Items     []Item
	Target    string
	PlanID    string
	Digest    string
	Revision  string
	ExpiresAt string
}

type ReviewRequest struct {
	Target           string
	PlanID           string
	PlanDigest       string
	ExpectedRevision string
}

type Review struct {
	Target           string
	PlanID           string
	PlanDigest       string
	Revision         string
	ConsentReceiptID string
	ExpiresAt        string
}

type StartRequest struct {
	Target           string
	PlanID           string
	PlanDigest       string
	ExpectedRevision string
	ConsentReceiptID string
	IdempotencyKey   string
}

type Service struct {
	Start  func(context.Context, StartRequest) (Run, error)
	Cancel func(context.Context, string) (Run, error)
	Review func(context.Context, ReviewRequest) (Review, error)
	Get    func(context.Context, string) (Run, error)
	Plan   func(context.Context, string) (Plan, error)
}

func (s Service) CancelApply(ctx context.Context, id string) (Run, error) {
	return servicecall.Invoke(s.Cancel != nil, func() (Run, error) { return s.Cancel(ctx, id) }, Run{})
}

func (s Service) StartApply(ctx context.Context, request StartRequest) (Run, error) {
	return servicecall.Invoke(s.Start != nil, func() (Run, error) { return s.Start(ctx, request) }, Run{})
}

func (s Service) ReviewApply(ctx context.Context, request ReviewRequest) (Review, error) {
	return servicecall.Invoke(s.Review != nil, func() (Review, error) { return s.Review(ctx, request) }, Review{})
}

func (s Service) GetApplyRun(ctx context.Context, id string) (Run, error) {
	return servicecall.Invoke(s.Get != nil, func() (Run, error) { return s.Get(ctx, id) }, Run{})
}

func (s Service) GetApplyPlan(ctx context.Context, target string) (Plan, error) {
	return servicecall.Invoke(s.Plan != nil, func() (Plan, error) { return s.Plan(ctx, target) }, Plan{})
}
