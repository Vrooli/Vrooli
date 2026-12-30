// Package host is what a computer needs of itself, and the settings that change it.
package host

import (
	"context"
	"fmt"
	"strings"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

type Requirement struct {
	Name         string
	Required     bool
	Reason       string
	Notes        string
	Description  string
	PlainName    string
	PlainLine    string
	Risk         string
	Privilege    string
	Bundling     string
	Platforms    []string
	Commands     []string
	ConfigSchema map[string]any
	Config       map[string]any
	Status       string
	Disposition  string
	Detail       string
	Remediation  string
}

type Service struct {
	// ThisComputer signs an answer, so a reader knows which computer it is about.
	ThisComputer             func() *libraryv1.Computer
	ListRequirementsFn       func(context.Context, string) ([]Requirement, []Requirement, error)
	PatchSafeguardConfigFn   func(context.Context, string, string, string, any) error
	SetNotificationRecipient func(context.Context, string, string) error

	// Optional Advanced host setup catalog and portable media operations.
	ListCatalogFn       func(context.Context, string, string) ([]CatalogItem, string, error)
	PortableCatalogFn   func(context.Context, string) (PortableCatalog, error)
	PortableSupportedFn func() bool
	PortableInspectFn   func(context.Context, string) (PortableStatus, error)
	PortablePlanFn      func(context.Context, string, string, PortableSource) (PortablePlan, PortableStatus, error)
	PortableApplyFn     func(context.Context, string, string, PortableSource, string, bool) (string, PortableStatus, error)

	// Optional reviewed account-only tool operations. Local only; the owner
	// validates the exact pin, approval digest and installation state.
	AccountToolReviewFn func(context.Context, string, string) (AccountToolPlan, error)
	AccountToolApplyFn  func(context.Context, string, string, string, bool) (AccountToolPlan, error)
}

func (s Service) ListRequirements(ctx context.Context, target string) ([]Requirement, []Requirement, error) {
	if s.ListRequirementsFn == nil {
		return nil, nil, fmt.Errorf("host requirements provider is not configured")
	}
	return s.ListRequirementsFn(ctx, strings.TrimSpace(target))
}

func (s Service) PatchSafeguardConfig(ctx context.Context, target, name, key string, value any) error {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(key) == "" {
		return fmt.Errorf("safeguard name and config key are required")
	}
	if s.PatchSafeguardConfigFn == nil {
		return fmt.Errorf("host safeguard configuration provider is not configured")
	}
	return s.PatchSafeguardConfigFn(ctx, strings.TrimSpace(target), strings.TrimSpace(name), strings.TrimSpace(key), value)
}

func (s Service) SetRecipient(ctx context.Context, target, subject string) error {
	if strings.TrimSpace(subject) == "" {
		return fmt.Errorf("notification recipient is required")
	}
	if s.SetNotificationRecipient == nil {
		return fmt.Errorf("notification recipient provider is not configured")
	}
	return s.SetNotificationRecipient(ctx, strings.TrimSpace(target), strings.TrimSpace(subject))
}
