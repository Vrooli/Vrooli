package componentrelease

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

func TestDesktopReviewBindsIsolatedCheckThroughSignature(t *testing.T) {
	key, publisher := releasetest.NewKey(t), &fixturePublisher{}
	tree, stage := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{
		".vrooli/service.json": `{"service":{"name":"tide-notes"},"components":{"api":{}}}`,
		"api/notes":            "fixture",
		"ui/index.html":        "fixture",
	} {
		path := filepath.Join(tree, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	facts := component.Entry{Version: "1.0.0", Publisher: component.VrooliPublisher, OS: "linux", Arch: "amd64", License: "MIT", ReleasedAt: "2026-12-24T00:00:00Z",
		Desktop: &component.DesktopLaunch{SchemaVersion: 1, Binary: "api/notes", UI: "ui", Health: "/health"}}
	e, err := component.PackApp(tree, filepath.Join(stage, "component.tar.gz"), facts)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "entry.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	req := AppRequest{StageDir: stage, Site: site, TrustAnchor: anchorOf(t, key), RemoteProfile: "shop"}
	if p, err := PlanApp(req); err != nil || p.Blocked == "" {
		t.Fatal("missing proof accepted", err)
	}
	check := component.StartCheck{SchemaVersion: 2, SHA256: e.SHA256, TreeSHA256: e.TreeSHA256, Started: true, CheckedAt: time.Now().UTC(), OS: e.OS, Arch: e.Arch, Isolation: "linux-bwrap-v1"}
	sayStarted(t, stage, check)
	digest := appDigest(t, req)
	check.CheckedAt = check.CheckedAt.Add(time.Minute)
	sayStarted(t, stage, check)
	signer := throwawaySigner{t: t, key: key}
	if _, err := PublishApp(t.Context(), signer, publisher, req, digest); !errors.Is(err, ErrPlanChanged) || publisher.calls != 0 {
		t.Fatal("changed proof reused approval", err)
	}
	if _, err := PublishApp(t.Context(), signer, publisher, req, appDigest(t, req)); err != nil {
		t.Fatal(err)
	}
	got := publisher.entry
	if err := got.Verify(string(key.PublicPEM)); err != nil || !got.Entry.HasDesktopProof() {
		t.Fatal("published without signed proof", err)
	}
	got.Entry.Startup = nil
	if err := got.Verify(string(key.PublicPEM)); err == nil {
		t.Fatal("signature did not cover proof")
	}
}
