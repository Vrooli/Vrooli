package policycmd

import (
	"context"
	"flag"
	"fmt"
	"sort"
	"strings"

	sharedpolicy "github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
)

// Audit statuses. A model that is installed but not `ready` is refused at
// inference time; the report names the exact remediation instead of leaving the
// operator to discover the gate from a failed request.
const (
	auditReady        = "ready"
	auditUnbound      = "unbound"
	auditUnverified   = "unverified-rights"
	auditStale        = "stale"
	auditNotInstalled = "not-installed"
)

type auditModel struct {
	Model                string `json:"model"`
	Installed            bool   `json:"installed"`
	Status               string `json:"status"`
	LiveDigest           string `json:"live_digest,omitempty"`
	PolicyDigest         string `json:"policy_digest,omitempty"`
	RightsClassification string `json:"rights_classification,omitempty"`
	Remediation          string `json:"remediation,omitempty"`
}

type auditReport struct {
	SchemaVersion string         `json:"schema_version"`
	PolicyPath    string         `json:"policy_path"`
	PolicySHA256  string         `json:"policy_sha256"`
	Summary       map[string]int `json:"summary"`
	Models        []auditModel   `json:"models"`
}

// Audit reports, for every model the policy declares, whether it is installed
// and whether the two facts the gateway requires (rights and a runtime identity
// bound to the live digest) are present and current. It is read-only.
func (h *Handlers) Audit(args []string) error {
	fs := flag.NewFlagSet("policy audit", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	asJSON := fs.Bool("json", false, "Emit JSON")
	strict := fs.Bool("strict", false, "Exit nonzero when an installed model is not ready")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("policy audit accepts no positional arguments")
	}

	p, path, err := h.loadPolicy()
	if err != nil {
		return err
	}
	inventory := h.Inventory
	if inventory == nil {
		inventory = func(ctx context.Context) ([]ensure.ModelInfo, error) {
			return ensure.NewClient().ListModelInventory(ctx)
		}
	}
	models, err := inventory(context.Background())
	if err != nil {
		return fmt.Errorf("read live Ollama inventory: %w", err)
	}

	report := buildAuditReport(p, path, models)
	if *asJSON {
		if err := writeJSON(h.Stdout, report); err != nil {
			return err
		}
	} else {
		h.printAudit(report)
	}
	if *strict {
		if n := report.notReady(); n > 0 {
			return fmt.Errorf("%d installed model(s) are not ready for local inference; apply the remediations above", n)
		}
	}
	return nil
}

// buildAuditReport is pure so the classification rules are testable without a
// daemon. inventory is the live /api/tags view keyed by exact model name.
func buildAuditReport(p policy.Policy, path string, inventory []ensure.ModelInfo) auditReport {
	live := make(map[string]string, len(inventory))
	for _, item := range inventory {
		if name := strings.TrimSpace(item.Name); name != "" {
			live[name] = strings.TrimSpace(item.Digest)
		}
	}
	names := make([]string, 0, len(p.Models))
	for name := range p.Models {
		names = append(names, name)
	}
	sort.Strings(names)

	report := auditReport{
		SchemaVersion: p.SchemaVersion,
		PolicyPath:    path,
		PolicySHA256:  p.LoadedSHA256(),
		Summary:       map[string]int{},
		Models:        make([]auditModel, 0, len(names)),
	}
	for _, name := range names {
		model := p.Models[name]
		digest, installed := live[name]
		row := auditModel{
			Model:      name,
			Installed:  installed,
			LiveDigest: digest,
		}
		if model.Rights != nil {
			row.RightsClassification = string(model.Rights.Classification)
		}
		if model.RuntimeIdentity != nil {
			row.PolicyDigest = strings.TrimSpace(model.RuntimeIdentity.Digest)
		}
		switch {
		case !installed:
			row.Status = auditNotInstalled
			row.Remediation = "resource-ollama ensure --model " + name
		case model.Rights == nil ||
			model.Rights.Classification == sharedpolicy.RightsUnverified ||
			strings.TrimSpace(model.Rights.UnverifiedReason) != "":
			row.Status = auditUnverified
			row.Remediation = bindRemediation(name, model)
		case model.RuntimeIdentity == nil:
			row.Status = auditUnbound
			row.Remediation = bindRemediation(name, model)
		case strings.TrimSpace(model.RuntimeIdentity.Model) != name ||
			strings.TrimSpace(model.RuntimeIdentity.Digest) != digest ||
			strings.TrimSpace(model.RuntimeIdentity.ArtifactRevision) != strings.TrimSpace(model.Rights.Revision):
			row.Status = auditStale
			row.Remediation = bindRemediation(name, model)
		default:
			row.Status = auditReady
		}
		report.Summary[row.Status]++
		report.Models = append(report.Models, row)
	}
	return report
}

func bindRemediation(name string, model policy.Model) string {
	license, url, revision := "<SPDX>", "<pinned license URL>", "<40-or-64-hex source revision>"
	if model.Rights != nil {
		if value := strings.TrimSpace(model.Rights.LicenseID); value != "" {
			license = value
		}
		if value := strings.TrimSpace(model.Rights.Evidence.URL); value != "" {
			url = value
		}
		if value := strings.TrimSpace(model.Rights.Evidence.Revision); value != "" {
			revision = value
		}
	}
	return fmt.Sprintf(
		"python3 resources/ollama/tools/bind_model_identity.py --model %s --license %s --license-url %s --license-revision %s",
		name, license, url, revision,
	)
}

// notReady counts installed models that the gateway would refuse. A model that
// is simply not installed is not a gate failure; it needs acquisition, not
// binding.
func (r auditReport) notReady() int {
	count := 0
	for _, model := range r.Models {
		if model.Installed && model.Status != auditReady {
			count++
		}
	}
	return count
}

func (h *Handlers) printAudit(report auditReport) {
	fmt.Fprintf(h.Stdout, "%-42s %-9s %-18s %s\n", "MODEL", "INSTALLED", "STATUS", "DIGEST")
	for _, model := range report.Models {
		installed := "no"
		if model.Installed {
			installed = "yes"
		}
		digest := shortDigest(model.LiveDigest)
		fmt.Fprintf(h.Stdout, "%-42s %-9s %-18s %s\n", model.Model, installed, model.Status, digest)
	}
	fmt.Fprintf(h.Stdout, "\nsummary: ready=%d unbound=%d unverified-rights=%d stale=%d not-installed=%d\n",
		report.Summary[auditReady], report.Summary[auditUnbound], report.Summary[auditUnverified],
		report.Summary[auditStale], report.Summary[auditNotInstalled])
	remediations := 0
	for _, model := range report.Models {
		if model.Installed && model.Status != auditReady && model.Remediation != "" {
			if remediations == 0 {
				fmt.Fprintln(h.Stdout, "remediation:")
			}
			fmt.Fprintf(h.Stdout, "  %s: %s\n", model.Model, model.Remediation)
			remediations++
		}
	}
}

func shortDigest(digest string) string {
	if len(digest) > 12 {
		return digest[:12]
	}
	return digest
}
