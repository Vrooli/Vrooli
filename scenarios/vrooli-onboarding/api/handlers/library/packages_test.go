package library

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	sourcelib "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/encoding/protojson"
)

type fakeSources struct {
	offer      sourcelib.PackageSourceOffer
	provenance sourcelib.PackageProvenance
	err        error
	seen       sourcelib.PackageSourceRequest
}

func (f *fakeSources) InspectPackageSource(_ context.Context, req sourcelib.PackageSourceRequest) (sourcelib.PackageSourceOffer, error) {
	f.seen = req
	return f.offer, f.err
}
func (f *fakeSources) PlanPackageSource(context.Context, appinstall.Wish, string) (appinstall.Plan, error) {
	return appinstall.Plan{}, f.err
}
func (f *fakeSources) ApplyPackageSource(context.Context, appinstall.Wish, string, string, func(appinstall.Progress)) (appinstall.Outcome, error) {
	return appinstall.Outcome{}, f.err
}
func (f *fakeSources) PackageProvenance(context.Context, string) (sourcelib.PackageProvenance, error) {
	return f.provenance, f.err
}

func TestInspectPackageSourceAnswersWithoutThePrivateLocation(t *testing.T) {
	fake := &fakeSources{offer: sourcelib.PackageSourceOffer{
		AppID: "calc", Name: "Calculator", Publisher: "Vrooli", Version: "1.2.0",
		Kind: sourcelib.PackageSourceHTTPSLink, Fingerprint: strings.Repeat("a", 64), ReleasedAt: time.Unix(1_800_000_000, 0),
		DownloadBytes: 10, ExpandedBytes: 20, Compatible: true, Proof: true,
	}}
	service := sourcelib.New(sourcelib.Config{Computer: func() sourcelib.Computer { return sourcelib.Computer{Name: "Desk", System: "linux"} }})
	service.Sources = fake
	handler := NewConnectHandler(service, nil)
	location := "https://packages.example/private?token=secret"
	answer, err := handler.InspectPackageSource(t.Context(), connect.NewRequest(&libraryv1.InspectPackageSourceRequest{AppId: "calc", Location: location}))
	if err != nil {
		t.Fatal(err)
	}
	if fake.seen.Location != location || fake.seen.AppID != "calc" {
		t.Fatalf("request = %+v", fake.seen)
	}
	offer := answer.Msg.GetOffer()
	if offer.GetAppId() != "calc" || offer.GetPublisher() != "Vrooli" || offer.GetKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_HTTPS_LINK || !offer.GetCompatible() || !offer.GetProof() {
		t.Fatalf("offer = %+v", offer)
	}
	body, err := protojson.Marshal(answer.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "packages.example") || strings.Contains(string(body), "secret") {
		t.Fatalf("answer exposed the location: %s", body)
	}
}

func TestInspectPackageSourceRefusesAndNeverEchoesLocation(t *testing.T) {
	service := sourcelib.New(sourcelib.Config{Computer: func() sourcelib.Computer { return sourcelib.Computer{Name: "Desk", System: "linux"} }})
	service.Sources = &fakeSources{err: errors.New("That package could not be verified.")}
	handler := NewConnectHandler(service, nil)
	_, err := handler.InspectPackageSource(t.Context(), connect.NewRequest(&libraryv1.InspectPackageSourceRequest{Location: "C:\\private\\secret.json"}))
	if err == nil {
		t.Fatal("want a refusal")
	}
	if strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error exposed the location: %v", err)
	}
}

func TestInspectPackageSourceNeedsASourceOperator(t *testing.T) {
	service := sourcelib.New(sourcelib.Config{Computer: func() sourcelib.Computer { return sourcelib.Computer{Name: "Desk", System: "linux"} }})
	handler := NewConnectHandler(service, nil)
	_, err := handler.InspectPackageSource(t.Context(), connect.NewRequest(&libraryv1.InspectPackageSourceRequest{Location: "https://packages.example/a"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("code = %v, err = %v", connect.CodeOf(err), err)
	}
}

func TestPackageProvenanceAnswersWithoutThePrivateLocation(t *testing.T) {
	service := sourcelib.New(sourcelib.Config{Computer: func() sourcelib.Computer { return sourcelib.Computer{Name: "Desk", System: "linux"} }})
	service.Sources = &fakeSources{provenance: sourcelib.PackageProvenance{
		Kind: sourcelib.PackageSourceLocalFile, Fingerprint: strings.Repeat("b", 64), Publisher: "Vrooli", Version: "1.2.0", ReleaseID: "release-2", Installed: true,
	}}
	handler := NewConnectHandler(service, nil)
	answer, err := handler.GetPackageProvenance(t.Context(), connect.NewRequest(&libraryv1.GetPackageProvenanceRequest{AppId: "calc"}))
	if err != nil {
		t.Fatal(err)
	}
	got := answer.Msg.GetProvenance()
	if got.GetKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE || got.GetPublisher() != "Vrooli" || got.GetReleaseId() != "release-2" || !got.GetInstalled() {
		t.Fatalf("provenance = %+v", got)
	}
}
