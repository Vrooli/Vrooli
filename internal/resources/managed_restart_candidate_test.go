package resources

import (
	"errors"
	"github.com/vrooli/binaryfetch"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestRestartPreflightUsesVerifiedReplacementOnFactDrift(t *testing.T) {
	c, m, path, _, _ := runningArtifactFixture(t)
	ctx := t.Context()
	old, err := binaryfetch.FileDigestContext(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	target := m.ManagedService.Acquisition.Targets[0]
	target.ArtifactSHA256 = target.SHA256
	target.Layout = "file"
	target.When = map[string]string{"os": runtime.GOOS}
	prior := binaryfetch.AcquisitionTarget{Layout: "file", ArtifactSHA256: old, SHA256: old, URL: target.URL}
	m.ManagedService.Acquisition.Targets = []binaryfetch.AcquisitionTarget{target, prior}
	verified, err := verifyManagedServiceTargetArtifact(ctx, path, m.ManagedService.Artifact, prior)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeInstallFacts(path, m.Name, binaryfetch.Facts{"os": "prior"}, prior, m.ManagedService.Artifact, verified, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := ensureManagedServiceArtifact(ctx, c, m); err != nil {
		t.Fatal(err)
	}
	if _, err := managedServiceArtifactForLaunch(ctx, c, m, path); !errors.Is(err, ErrFactDrift) {
		t.Fatalf("expected live placement drift, got %v", err)
	}
	a, err := managedServiceRestartArtifact(ctx, c, m, path)
	if err != nil || a.SHA256 != target.ArtifactSHA256 {
		t.Fatalf("replacement not selected: %s %v", a.SHA256, err)
	}
	pending := managedServiceArtifactPendingPath(path)
	if err := os.WriteFile(pending, []byte("changed"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := managedServiceRestartArtifact(ctx, c, m, path); err == nil {
		t.Fatal("changed candidate accepted")
	}
	if err := os.Remove(pending); err != nil {
		t.Fatal(err)
	}
	if _, err := managedServiceRestartArtifact(ctx, c, m, path); err == nil {
		t.Fatal("missing candidate accepted")
	}
	if got, err := binaryfetch.FileDigestContext(ctx, path); err != nil || got != old {
		t.Fatal("preflight mutated live artifact")
	}
}
