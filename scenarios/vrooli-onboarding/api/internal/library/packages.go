package library

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
)

// PackageSourceKind says where a verified package came from. It is safe to show.
type PackageSourceKind string

const (
	PackageSourceOfficial  PackageSourceKind = "official"
	PackageSourceLocalFile PackageSourceKind = "local_file"
	PackageSourceHTTPSLink PackageSourceKind = "https_link"
)

// PackageSourceRequest asks to verify one source. Location is private: local
// path or HTTPS link, never returned, logged, or stored in an answer.
type PackageSourceRequest struct {
	AppID    string
	Location string
}

// PackageSourceOffer is a verified source, never permission to run it.
type PackageSourceOffer struct {
	AppID         string
	Name          string
	Publisher     string
	Version       string
	Kind          PackageSourceKind
	Fingerprint   string
	ReleasedAt    time.Time
	DownloadBytes uint64
	ExpandedBytes uint64
	Compatible    bool
	Proof         bool
	Installed     bool
	CanUpdate     bool
}

// PackageProvenance is the recorded origin of an installed release, without
// the private path or link it came from.
type PackageProvenance struct {
	Kind        PackageSourceKind
	Fingerprint string
	Publisher   string
	Version     string
	ReleaseID   string
	Installed   bool
}

// PackageSources is the narrow surface the Onboarding transport and UI use.
// PlanPackageSource and ApplyPackageSource add the private location to the
// wish on the server side; plan JSON, progress, outcome, and errors never
// contain it.
type PackageSources interface {
	InspectPackageSource(ctx context.Context, req PackageSourceRequest) (PackageSourceOffer, error)
	PlanPackageSource(ctx context.Context, wish appinstall.Wish, location string) (appinstall.Plan, error)
	ApplyPackageSource(ctx context.Context, wish appinstall.Wish, location, digest string, report func(appinstall.Progress)) (appinstall.Outcome, error)
	PackageProvenance(ctx context.Context, appID string) (PackageProvenance, error)
}

// NewPackageSources adapts an installer that supports verified third-party
// sources. It returns nil when the operator cannot inspect or apply them, so
// the transport can answer that package sources are unavailable here.
func NewPackageSources(operator appinstall.Operator) PackageSources {
	source, ok := operator.(appinstall.SourceOperator)
	if !ok {
		return nil
	}
	return packageSources{source: source}
}

type packageSources struct {
	source appinstall.SourceOperator
}

var _ PackageSources = packageSources{}

func (s packageSources) InspectPackageSource(ctx context.Context, req PackageSourceRequest) (PackageSourceOffer, error) {
	offer, err := s.source.InspectSource(ctx, req.AppID, req.Location)
	if err != nil {
		return PackageSourceOffer{}, err
	}
	return PackageSourceOffer{
		AppID: offer.AppID, Name: offer.Name, Publisher: offer.Publisher, Version: offer.Version,
		Kind: sourceKind(offer.Kind), Fingerprint: offer.Fingerprint, ReleasedAt: offer.ReleasedAt,
		DownloadBytes: offer.DownloadBytes, ExpandedBytes: offer.ExpandedBytes,
		Compatible: offer.Compatible, Proof: offer.Proof, Installed: offer.Installed, CanUpdate: offer.CanUpdate,
	}, nil
}

func (s packageSources) PlanPackageSource(ctx context.Context, wish appinstall.Wish, location string) (appinstall.Plan, error) {
	if location != "" {
		wish.Source = location
	}
	return s.source.Plan(ctx, wish)
}

func (s packageSources) ApplyPackageSource(ctx context.Context, wish appinstall.Wish, location, digest string, report func(appinstall.Progress)) (appinstall.Outcome, error) {
	if location != "" {
		wish.Source = location
	}
	return s.source.Apply(ctx, wish, digest, report)
}

func (s packageSources) PackageProvenance(ctx context.Context, appID string) (PackageProvenance, error) {
	provenance, err := s.source.Provenance(ctx, appID)
	if err != nil {
		return PackageProvenance{}, err
	}
	return PackageProvenance{
		Kind: sourceKind(provenance.Kind), Fingerprint: provenance.Fingerprint,
		Publisher: provenance.Publisher, Version: provenance.Version, ReleaseID: provenance.ReleaseID,
		Installed: provenance.Installed,
	}, nil
}

func sourceKind(kind appinstall.SourceKind) PackageSourceKind {
	switch kind {
	case appinstall.SourceOfficial:
		return PackageSourceOfficial
	case appinstall.SourceLocalFile:
		return PackageSourceLocalFile
	case appinstall.SourceHTTPSLink:
		return PackageSourceHTTPSLink
	default:
		return ""
	}
}
