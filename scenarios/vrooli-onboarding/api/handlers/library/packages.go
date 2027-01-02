package library

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var errNoPackageSource = connect.NewError(connect.CodeFailedPrecondition, errors.New("package links and local files are not available on this computer"))

// InspectPackageSource verifies one package source without changing anything.
// The private location is never copied into the answer or an error.
func (h *connectHandler) InspectPackageSource(ctx context.Context, request *connect.Request[libraryv1.InspectPackageSourceRequest]) (*connect.Response[libraryv1.InspectPackageSourceResponse], error) {
	if h.library.Sources == nil {
		return nil, errNoPackageSource
	}
	if strings.TrimSpace(request.Msg.GetLocation()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("choose a local package or an HTTPS link"))
	}
	offer, err := h.library.Sources.InspectPackageSource(ctx, library.PackageSourceRequest{
		AppID:    request.Msg.GetAppId(),
		Location: request.Msg.GetLocation(),
	})
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(&libraryv1.InspectPackageSourceResponse{
		Computer: h.library.ThisComputer(),
		Offer:    wireOffer(offer),
	}), nil
}

// GetPackageProvenance says where the installed release of an app came from.
func (h *connectHandler) GetPackageProvenance(ctx context.Context, request *connect.Request[libraryv1.GetPackageProvenanceRequest]) (*connect.Response[libraryv1.GetPackageProvenanceResponse], error) {
	if h.library.Sources == nil {
		return nil, errNoPackageSource
	}
	provenance, err := h.library.Sources.PackageProvenance(ctx, request.Msg.GetAppId())
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(&libraryv1.GetPackageProvenanceResponse{
		Computer:   h.library.ThisComputer(),
		Provenance: wireProvenance(provenance),
	}), nil
}

func wireOffer(offer library.PackageSourceOffer) *libraryv1.PackageSourceOffer {
	return &libraryv1.PackageSourceOffer{
		AppId:         offer.AppID,
		Name:          offer.Name,
		Publisher:     offer.Publisher,
		Version:       offer.Version,
		Kind:          wireSourceKind(offer.Kind),
		Fingerprint:   offer.Fingerprint,
		ReleasedAt:    timestamppb.New(offer.ReleasedAt),
		DownloadBytes: offer.DownloadBytes,
		ExpandedBytes: offer.ExpandedBytes,
		Compatible:    offer.Compatible,
		Proof:         offer.Proof,
		Installed:     offer.Installed,
		CanUpdate:     offer.CanUpdate,
	}
}

func wireProvenance(provenance library.PackageProvenance) *libraryv1.PackageProvenance {
	return &libraryv1.PackageProvenance{
		Kind:        wireSourceKind(provenance.Kind),
		Fingerprint: provenance.Fingerprint,
		Publisher:   provenance.Publisher,
		Version:     provenance.Version,
		ReleaseId:   provenance.ReleaseID,
		Installed:   provenance.Installed,
	}
}

func wireSourceKind(kind library.PackageSourceKind) libraryv1.PackageSourceKind {
	switch kind {
	case library.PackageSourceOfficial:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_OFFICIAL
	case library.PackageSourceLocalFile:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE
	case library.PackageSourceHTTPSLink:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_HTTPS_LINK
	default:
		return libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_UNSPECIFIED
	}
}
