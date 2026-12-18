package control

import (
	"context"
	"errors"
	"testing"
)

type stubArtifacts struct {
	gotRun  string
	gotName string
	art     FleetArtifact
	err     error
}

func (s *stubArtifacts) Fetch(_ context.Context, runID, name string) (FleetArtifact, error) {
	s.gotRun, s.gotName = runID, name
	return s.art, s.err
}

func TestParseArtifactRef(t *testing.T) {
	runID, name, err := parseArtifactRef("bridge://run/run-7/frame.png")
	if err != nil || runID != "run-7" || name != "frame.png" {
		t.Fatalf("parse = %q/%q/%v, want run-7/frame.png", runID, name, err)
	}
	for _, bad := range []string{"", "artifact://x", "bridge://run/", "bridge://run/run-7", "bridge://run/run-7/a/b"} {
		if _, _, err := parseArtifactRef(bad); err == nil {
			t.Fatalf("ref %q must be rejected", bad)
		}
	}
}

// FetchFleetArtifact resolves the run and name from the ref and fetches the
// produced bytes through the Bridge artifact client.
func TestFetchFleetArtifactUsesRefAndClient(t *testing.T) {
	service := &Service{artifacts: &stubArtifacts{art: FleetArtifact{RunID: "run-7", Name: "frame.png", MediaType: "image/png", Data: []byte("PNG")}}}
	got, err := service.FetchFleetArtifact(context.Background(), "bridge://run/run-7/frame.png")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(got.Data) != "PNG" || got.MediaType != "image/png" {
		t.Fatalf("artifact = %+v, want the fetched bytes", got)
	}
	if service.artifacts.(*stubArtifacts).gotRun != "run-7" || service.artifacts.(*stubArtifacts).gotName != "frame.png" {
		t.Fatalf("client args = %q/%q, want the ref's run and name", service.artifacts.(*stubArtifacts).gotRun, service.artifacts.(*stubArtifacts).gotName)
	}
}

// A fetch with no Bridge artifact client configured is refused rather than
// silently returning nothing.
func TestFetchFleetArtifactRefusesWithoutClient(t *testing.T) {
	_, err := (&Service{}).FetchFleetArtifact(context.Background(), "bridge://run/run-7/frame.png")
	if !errors.Is(err, ErrFleetArtifactsUnavailable) {
		t.Fatalf("err = %v, want %v", err, ErrFleetArtifactsUnavailable)
	}
}
