package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	repocontract "github.com/vrooli/repo-contract-go"
	att "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/attestation"
	comp "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/composition"
	conf "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-plugin/v1/conformance"
)

const preparationPath = "/api/v1/preparation/{scenario}"

var fullRevision = regexp.MustCompile("^(?:[0-9a-f]{40}|[0-9a-f]{64})$")
var failureCode = regexp.MustCompile("PLG-[A-Z0-9-]+")

// Return public coordinates and normalized outcomes only. Never send host
// paths, scanner output, credentials or installer output to the browser.
type preparation struct {
	Scenario             string           `json:"scenario"`
	Version              string           `json:"version"`
	Tool                 string           `json:"tool,omitempty"`
	Eligible             bool             `json:"eligible"`
	ServiceClient        bool             `json:"service_client"`
	Blocker              string           `json:"blocker,omitempty"`
	Coordinate           string           `json:"coordinate,omitempty"`
	ProfileConfigured    bool             `json:"profile_configured"`
	ManagerConfigured    bool             `json:"manager_configured"`
	ProvenanceConfigured bool             `json:"provenance_configured"`
	SigningConfigured    bool             `json:"signing_configured"`
	ScannerConfigured    bool             `json:"scanner_configured"`
	Candidate            *preparedPackage `json:"candidate,omitempty"`
}

type preparedPackage struct {
	ID             string    `json:"id"`
	Version        string    `json:"version"`
	SourceRevision string    `json:"source_revision"`
	Digest         string    `json:"digest"`
	CheckedAt      time.Time `json:"checked_at"`
	Conformant     bool      `json:"conformant"`
	Rehearsed      bool      `json:"rehearsed"`
	SourceVerified bool      `json:"source_verified"`
	Attested       bool      `json:"attested"`
	Reported       bool      `json:"reported"`
	Blocker        string    `json:"blocker,omitempty"`
}

type preparationInput struct {
	Action         string `json:"action"`
	SourceRevision string `json:"source_revision"`
	PackageID      string `json:"package_id"`
	Digest         string `json:"digest"`
	Coordinate     string `json:"coordinate"`
}

func deploymentManagerBase() string {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_API_BASE")), "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return base
}

func configuredProfile(scenario string) string {
	var profiles map[string]string
	if json.Unmarshal([]byte(os.Getenv("PLUGIN_DEPLOYMENT_PROFILES")), &profiles) != nil {
		return ""
	}
	return strings.TrimSpace(profiles[scenario])
}

func (h *handler) preparationREST(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	app := mux.Vars(r)["scenario"]
	profile := r.URL.Query().Get("profile")
	m, _, err := h.read(app)
	if err != nil || profile == "" {
		writeJSON(w, map[string]string{"error": "Select a governed scenario and profile."}, 400)
		return
	}
	if r.Method == http.MethodGet && r.URL.Query().Has("download") {
		h.clientArchive(w, r, app)
		return
	}
	_, ready, _, err := h.readiness(app)
	if err != nil {
		writeJSON(w, map[string]string{"error": "Declaration unavailable."}, 503)
		return
	}
	result := pluginRequirements(app, profile, m)
	result.Eligible, result.Blocker = ready.Eligible, ready.BlockingPrerequisite
	if r.Method == http.MethodPost && result.Eligible {
		var q preparationInput
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || !q.valid() {
			writeJSON(w, map[string]string{"error": "Select a package or a full source revision."}, 400)
			return
		}
		if q.Action == "qualify" && !result.configuredFor(q.Coordinate) {
			result.Blocker = "PLG-DIST-CONFIG"
		} else {
			result.Candidate, result.Blocker = h.prepare(r.Context(), app, q)
		}
	}
	writeJSON(w, result, 200)
}

func pluginRequirements(app, profile string, m serviceManifest) preparation {
	result := preparation{Scenario: app, Version: m.Service.Version, ServiceClient: m.serviceClient() != nil,
		ProfileConfigured: configuredProfile(app) == profile, ManagerConfigured: deploymentManagerBase() != "",
		ProvenanceConfigured: provenanceKey() != nil,
		SigningConfigured:    os.Getenv("SCENARIO_TO_PLUGIN_ATTESTATION_DIR") != "",
		ScannerConfigured:    os.Getenv("SCENARIO_TO_PLUGIN_SCANNER_FINDINGS") != "" && digestPattern.MatchString(os.Getenv("SCENARIO_TO_PLUGIN_SCANNER_DIGEST"))}
	if m.Plugin != nil && m.Plugin.MCP != nil {
		result.Tool = m.Plugin.MCP.Name
	}
	if registry, err := newOCIRegistry(os.Getenv("PLUGIN_REGISTRY")); err == nil && strings.HasPrefix(registry.base, "https://") {
		result.Coordinate = registry.coordinate("stable")
	}
	return result
}

func (r preparation) configuredFor(coordinate string) bool {
	return r.ProfileConfigured && r.ManagerConfigured && r.ProvenanceConfigured && r.SigningConfigured && r.ScannerConfigured &&
		coordinate != "" && coordinate == r.Coordinate
}

func (q preparationInput) valid() bool {
	switch q.Action {
	case "compose":
		return (q.SourceRevision == "" || fullRevision.MatchString(q.SourceRevision)) && q.PackageID == "" && q.Digest == "" && q.Coordinate == ""
	case "verify", "qualify":
		return packageIDPattern.MatchString(q.PackageID) && digestPattern.MatchString(q.Digest) && (fullRevision.MatchString(q.SourceRevision) || q.Action == "verify" && q.SourceRevision == "working-tree")
	}
	return false
}

func (h *handler) prepare(ctx context.Context, app string, q preparationInput) (*preparedPackage, string) {
	if q.Action == "compose" {
		target, err := repocontract.ScenarioCLIManifestPath(h.root, app)
		if err != nil {
			return nil, "PLG-COMPOSE-FAILED"
		}
		reply, err := h.Compose(ctx, connect.NewRequest(&comp.ComposeRequest{Scenario: app, SourceRevision: q.SourceRevision, TargetCliManifest: target}))
		if err != nil {
			if code := failureCode.FindString(err.Error()); code != "" {
				return nil, code
			}
			return nil, "PLG-COMPOSE-FAILED"
		}
		pkg := reply.Msg.Package
		q.PackageID, q.SourceRevision, q.Digest = pkg.Id, pkg.SourceRevision, pkg.Digest
	}
	p, err := h.loadPackageRecord(ctx, q.PackageID)
	if err != nil || p.Package.Scenario != app || p.Package.SourceRevision != q.SourceRevision || p.Package.Digest != q.Digest {
		return nil, "PLG-PACKAGE-CHANGED"
	}
	var manifest struct{ Version string }
	body, err := os.ReadFile(filepath.Join(p.Root, "plugin.json"))
	if err != nil || json.Unmarshal(body, &manifest) != nil || manifest.Version == "" {
		return nil, "PLG-CONF-SPEC"
	}
	c := &preparedPackage{ID: q.PackageID, Version: manifest.Version, SourceRevision: q.SourceRevision, Digest: q.Digest}
	c.Blocker = h.checkPrepared(ctx, p, c, q.Action == "qualify")
	c.CheckedAt = time.Now().UTC()
	return c, ""
}

func (h *handler) checkPrepared(ctx context.Context, p packageRecord, c *preparedPackage, qualify bool) string {
	check, err := h.Check(ctx, connect.NewRequest(&conf.CheckRequest{PackageId: c.ID}))
	if err != nil {
		return "PLG-CONF-UNAVAILABLE"
	}
	if !check.Msg.Passed {
		if len(check.Msg.Findings) > 0 {
			return check.Msg.Findings[0].Code
		}
		return "PLG-CONF-SPEC"
	}
	c.Conformant = true
	client, err := h.packagedClient(p)
	// Never fall back to a full application installer on the operator's host.
	if err != nil || client == nil {
		return "PLG-REHEARSE-ISOLATE"
	}
	run := h.rehearseClient(ctx, p, client)
	if !run.Msg.Passed {
		if len(run.Msg.Findings) > 0 {
			return run.Msg.Findings[0].Code
		}
		return "PLG-REHEARSE-COMMANDS"
	}
	c.Rehearsed = true
	if !qualify {
		return ""
	}
	return h.qualifyClient(ctx, p, c, run.Msg.JourneyManifest)
}

func (h *handler) qualifyClient(ctx context.Context, p packageRecord, c *preparedPackage, journey string) string {
	if !scannerBound(c.Digest) {
		return "PLG-ATTEST-SCAN"
	}
	result, err := h.Attest(ctx, connect.NewRequest(&att.AttestRequest{PackageId: c.ID}))
	if err != nil {
		return "PLG-ATTEST-TOOLING"
	}
	if !result.Msg.Passed {
		if len(result.Msg.Findings) > 0 {
			return result.Msg.Findings[0].Code
		}
		return "PLG-ATTEST-TOOLING"
	}
	c.Attested = true
	c.SourceVerified = true
	if err := h.reportRehearsalVerdict(ctx, p, journey); err != nil {
		return "PLG-REHEARSE-EVIDENCE"
	}
	c.Reported = true
	return ""
}

func scannerBound(digest string) bool {
	return os.Getenv("SCENARIO_TO_PLUGIN_SCANNER_FINDINGS") != "" && os.Getenv("SCENARIO_TO_PLUGIN_SCANNER_DIGEST") == digest
}

var errProducer = errors.New("configure the plugin evidence producer and deployment profile")

// clientArchive serves the exact local service-client bytes, never a
// caller-named file or an attestation directory. The checksum and package ID
// come from the prior private preparation receipt.
func (h *handler) clientArchive(w http.ResponseWriter, r *http.Request, app string) {
	q := r.URL.Query()
	id := q.Get("download")
	p, err := h.loadPackageRecord(r.Context(), id)
	digest := "sha256:" + q.Get("sha256")
	if err != nil || p.Package.Scenario != app || p.Package.Digest != digest || !localAsset(p.Root, ".agent-plugin.tar.gz") {
		writeJSON(w, map[string]string{"error": "Package changed. Check the private package again."}, 409)
		return
	}
	client, err := h.packagedClient(p)
	if err != nil || client == nil {
		writeJSON(w, map[string]string{"error": "A service client is required."}, 409)
		return
	}
	f, err := os.Open(filepath.Join(p.Root, ".agent-plugin.tar.gz"))
	if err != nil {
		writeJSON(w, map[string]string{"error": "Archive unavailable."}, 409)
		return
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, f)
	if err != nil || fmt.Sprintf("sha256:%x", hash.Sum(nil)) != digest {
		writeJSON(w, map[string]string{"error": "The private archive changed."}, 409)
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeJSON(w, map[string]string{"error": "Archive unavailable."}, 503)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename=plugin-"+id+".tar.gz")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	_, _ = io.Copy(w, f)
}
