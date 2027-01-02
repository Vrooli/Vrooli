package host

import (
	"context"
	"strings"
)

// CatalogItem is one row of the optional Advanced host setup list. Only
// operations with a real owner path are listed; every row also carries a
// sentence explaining what can and cannot be done from here.
type CatalogItem struct {
	ID            string
	Kind          string
	Name          string
	PlainName     string
	PlainLine     string
	Description   string
	Reason        string
	Notes         string
	Required      bool
	Selected      bool
	State         string
	StateDetail   string
	Remediation   string
	Risk          string
	Privilege     string
	Bundling      string
	Platforms     []string
	CostKnown     bool
	DownloadBytes uint64
	InstallBytes  uint64
	CostNote      string
	Operations    []string
	Actionability string
	Source        string
	ConfigSchema  map[string]any
	Config        map[string]any
}

// PortableCatalog is the catalog projection of the shared portable-media
// owner. It is observational: it never downloads, extracts or installs.
type PortableCatalog struct {
	Supported     bool
	State         string
	Detail        string
	Remediation   string
	CostKnown     bool
	DownloadBytes uint64
	InstallBytes  uint64
	CostNote      string
}

type PortableSource struct {
	// Kind is "pinned" (the owner-pinned HTTPS release) or "local_archive".
	Kind string
	// Path is a private local archive path. It is never returned or logged.
	Path string
}

type PortableStatus struct {
	Status         string
	Detail         string
	Remediation    string
	FFmpegReady    bool
	FFprobeReady   bool
	FFmpegVersion  string
	FFprobeVersion string
	InstallDir     string
	License        string
	SystemChanges  bool
	PathChanges    bool
}

type PortablePlan struct {
	ReviewSHA256    string
	Action          string
	Source          string
	Version         string
	ArchiveSHA256   string
	License         string
	DownloadBytes   uint64
	InstallBytes    uint64
	CostKnown       bool
	InstallDir      string
	Files           []string
	Summary         string
	Risk            string
	Privilege       string
	SystemChanges   bool
	PathChanges     bool
	NetworkRequired bool
	BlockedReason   string
	SourceNote      string
}

// AccountToolPlan is the transport-safe projection of one optional account-only
// tool review. It carries no filesystem paths, publisher, command or URL.
type AccountToolPlan struct {
	Name           string
	Version        string
	Action         string
	SHA256         string
	ReviewSHA256   string
	Reason         string
	DownloadBytes  uint64
	InstalledBytes uint64
	RequiredBytes  uint64
}

func (s Service) ListCatalog(ctx context.Context, target, query string) ([]CatalogItem, string, error) {
	if s.ListCatalogFn == nil {
		return nil, "", errf("host catalog provider is not configured")
	}
	return s.ListCatalogFn(ctx, target, query)
}

func (s Service) PortableSupported() bool {
	if s.PortableSupportedFn == nil {
		return false
	}
	return s.PortableSupportedFn()
}

func (s Service) PortableCatalog(ctx context.Context, target string) (PortableCatalog, error) {
	if s.PortableCatalogFn == nil {
		return PortableCatalog{}, errf("portable media catalog provider is not configured")
	}
	return s.PortableCatalogFn(ctx, strings.TrimSpace(target))
}

func (s Service) PortablePlan(ctx context.Context, target, operation string, source PortableSource) (PortablePlan, PortableStatus, error) {
	operation, err := validatePortableOperation(operation, source)
	if err != nil {
		return PortablePlan{}, PortableStatus{}, err
	}
	if s.PortablePlanFn == nil {
		return PortablePlan{}, PortableStatus{}, errf("portable media provider is not configured")
	}
	return s.PortablePlanFn(ctx, strings.TrimSpace(target), operation, source)
}

func (s Service) PortableApply(ctx context.Context, target, operation string, source PortableSource, review string, approve bool) (string, PortableStatus, error) {
	if !approve {
		return "", PortableStatus{}, errf("confirm the reviewed change before applying")
	}
	if !validReviewDigest(review) {
		return "", PortableStatus{}, errf("the reviewed plan digest is required")
	}
	operation, err := validatePortableOperation(operation, source)
	if err != nil {
		return "", PortableStatus{}, err
	}
	if s.PortableApplyFn == nil {
		return "", PortableStatus{}, errf("portable media provider is not configured")
	}
	return s.PortableApplyFn(ctx, strings.TrimSpace(target), operation, source, review, approve)
}

func (s Service) PortableRecheck(ctx context.Context, target string) (PortableStatus, error) {
	if s.PortableInspectFn == nil {
		return PortableStatus{}, errf("portable media inspection provider is not configured")
	}
	return s.PortableInspectFn(ctx, strings.TrimSpace(target))
}

func (s Service) AccountToolReview(ctx context.Context, target, name string) (AccountToolPlan, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AccountToolPlan{}, errf("choose an optional account tool to review")
	}
	if s.AccountToolReviewFn == nil {
		return AccountToolPlan{}, errf("account tool provider is not configured")
	}
	return s.AccountToolReviewFn(ctx, strings.TrimSpace(target), name)
}

func (s Service) AccountToolApply(ctx context.Context, target, name, review string, approve bool) (AccountToolPlan, error) {
	if !approve {
		return AccountToolPlan{}, errf("confirm the reviewed account tool change before applying")
	}
	review = strings.TrimSpace(review)
	if !validReviewDigest(review) {
		return AccountToolPlan{}, errf("the reviewed account tool plan digest is required")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return AccountToolPlan{}, errf("choose an optional account tool to apply")
	}
	if s.AccountToolApplyFn == nil {
		return AccountToolPlan{}, errf("account tool provider is not configured")
	}
	return s.AccountToolApplyFn(ctx, strings.TrimSpace(target), name, review, approve)
}

func validatePortableOperation(operation string, source PortableSource) (string, error) {
	switch strings.TrimSpace(operation) {
	case "", "install":
		if err := validatePortableSource(source); err != nil {
			return "", err
		}
		return "install", nil
	case "remove":
		if source.Kind != "" || strings.TrimSpace(source.Path) != "" {
			return "", errf("removal takes no source or archive path")
		}
		return "remove", nil
	default:
		return "", errf("choose install or remove")
	}
}

func validatePortableSource(source PortableSource) error {
	switch source.Kind {
	case "", "pinned":
		if strings.TrimSpace(source.Path) != "" {
			return errf("a local archive path is only used with the local archive source")
		}
		return nil
	case "local_archive":
		if strings.TrimSpace(source.Path) == "" {
			return errf("choose the exact local archive file")
		}
		return nil
	default:
		return errf("choose the pinned release or an exact local archive")
	}
}

type hostError string

func (e hostError) Error() string { return string(e) }

func errf(message string) error { return hostError(message) }

func validReviewDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}
