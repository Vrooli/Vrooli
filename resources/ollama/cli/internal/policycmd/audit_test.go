package policycmd

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	sharedpolicy "github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
)

func TestBuildAuditReportClassifiesBindingState(t *testing.T) {
	p := policy.Policy{
		SchemaVersion: "test",
		Models: map[string]policy.Model{
			"ready:latest": {
				Rights:          &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnrestricted, Revision: "rev-ready"},
				RuntimeIdentity: &sharedpolicy.RuntimeArtifactIdentity{Model: "ready:latest", Digest: "aaaa", ArtifactRevision: "rev-ready"},
			},
			"unbound:latest": {
				Rights: &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnrestricted, Revision: "rev-unbound"},
			},
			"stale:latest": {
				Rights:          &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnrestricted, Revision: "rev-stale"},
				RuntimeIdentity: &sharedpolicy.RuntimeArtifactIdentity{Model: "stale:latest", Digest: "bbbb", ArtifactRevision: "rev-stale"},
			},
			"unknown:latest": {
				Rights: &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnverified, UnverifiedReason: "no evidence", Revision: "rev-unknown"},
			},
			"absent:latest": {
				Rights: &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnrestricted, Revision: "rev-absent"},
			},
		},
	}
	inventory := []ensure.ModelInfo{
		{Name: "ready:latest", Digest: "aaaa"},
		{Name: "unbound:latest", Digest: "cccc"},
		{Name: "stale:latest", Digest: "dddd"},
		{Name: "unknown:latest", Digest: "eeee"},
	}

	report := buildAuditReport(p, "/tmp/policy.json", inventory)
	got := map[string]string{}
	for _, model := range report.Models {
		got[model.Model] = model.Status
	}
	want := map[string]string{
		"ready:latest":   auditReady,
		"unbound:latest": auditUnbound,
		"stale:latest":   auditStale,
		"unknown:latest": auditUnverified,
		"absent:latest":  auditNotInstalled,
	}
	for name, status := range want {
		if got[name] != status {
			t.Errorf("%s status = %q, want %q", name, got[name], status)
		}
	}
	if report.Summary[auditReady] != 1 || report.Summary[auditUnbound] != 1 ||
		report.Summary[auditStale] != 1 || report.Summary[auditUnverified] != 1 ||
		report.Summary[auditNotInstalled] != 1 {
		t.Fatalf("summary = %#v", report.Summary)
	}
	// An absent model needs acquisition, not binding, so it is not a gate
	// failure: only installed-but-not-ready models count.
	if n := report.notReady(); n != 3 {
		t.Fatalf("notReady = %d, want 3", n)
	}
	for _, model := range report.Models {
		if model.Installed && model.Status != auditReady && model.Remediation == "" {
			t.Errorf("%s is installed but not ready and has no remediation", model.Model)
		}
	}
}

func TestBuildAuditReportFlagsRevisionDrift(t *testing.T) {
	p := policy.Policy{
		SchemaVersion: "test",
		Models: map[string]policy.Model{
			"drift:latest": {
				Rights:          &sharedpolicy.ArtifactRights{Classification: sharedpolicy.RightsUnrestricted, Revision: "new-revision"},
				RuntimeIdentity: &sharedpolicy.RuntimeArtifactIdentity{Model: "drift:latest", Digest: "aaaa", ArtifactRevision: "old-revision"},
			},
		},
	}
	report := buildAuditReport(p, "/tmp/policy.json", []ensure.ModelInfo{{Name: "drift:latest", Digest: "aaaa"}})
	if report.Models[0].Status != auditStale {
		t.Fatalf("status = %q, want %q", report.Models[0].Status, auditStale)
	}
}

func TestAuditStrictFailsOnInstalledModelThatIsNotReady(t *testing.T) {
	policyPath := filepath.Join("..", "..", "..", "model-policy.json")
	h := &Handlers{
		GetEnv: func(key string) string {
			if key == "OLLAMA_MODEL_POLICY_PATH" {
				return policyPath
			}
			return ""
		},
		Stdout: io.Discard,
		Stderr: io.Discard,
		Inventory: func(context.Context) ([]ensure.ModelInfo, error) {
			// A digest that cannot match any real binding makes an installed
			// model stale without needing a daemon.
			return []ensure.ModelInfo{{Name: "gemma4:12b", Digest: strings.Repeat("0", 64)}}, nil
		},
	}
	if err := h.Audit(nil); err != nil {
		t.Fatalf("non-strict audit: %v", err)
	}
	if err := h.Audit([]string{"--strict"}); err == nil {
		t.Fatal("strict audit must fail when an installed model is stale")
	}
}
