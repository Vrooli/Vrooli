package localmodel

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var identitySHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// RuntimeIdentity is the managed-runtime evidence OpenCode requires before it
// projects a non-Ollama local model. A healthy endpoint alone is not proof that
// the admitted process and artifact are serving there.
type RuntimeIdentity struct {
	RuntimeID                  string `json:"runtime_id"`
	RuntimeVersion             string `json:"runtime_version"`
	RuntimeCommit              string `json:"runtime_commit"`
	RuntimeSHA256              string `json:"runtime_sha256"`
	Model                      string `json:"model"`
	ArtifactSHA256             string `json:"artifact_sha256"`
	ProcessIncarnation         string `json:"process_incarnation"`
	Endpoint                   string `json:"endpoint"`
	Placement                  string `json:"placement"`
	Slots                      int    `json:"slots"`
	ContextTokens              int    `json:"context_tokens"`
	Ready                      bool   `json:"ready"`
	BuildReceiptRef            string `json:"build_receipt_ref"`
	BuildReceiptSHA256         string `json:"build_receipt_sha256"`
	ProcessReceiptRef          string `json:"process_receipt_ref"`
	ProcessReceiptSHA256       string `json:"process_receipt_sha256"`
	ModelReceiptRef            string `json:"model_receipt_ref"`
	ModelReceiptSHA256         string `json:"model_receipt_sha256"`
	ModelImportReceiptRef      string `json:"model_import_receipt_ref"`
	ModelImportReceiptSHA256   string `json:"model_import_receipt_sha256"`
	CapacityClaimID            string `json:"capacity_claim_id"`
	CapacityLeaseReceiptRef    string `json:"capacity_lease_receipt_ref"`
	CapacityLeaseReceiptSHA256 string `json:"capacity_lease_receipt_sha256"`
	ReadinessReceiptRef        string `json:"readiness_receipt_ref"`
	ReadinessReceiptSHA256     string `json:"readiness_receipt_sha256"`
}

type RuntimeIdentityExpectation struct {
	RuntimeID       string
	RuntimeCommit   string
	RuntimeSHA256   string
	Model           string
	ArtifactSHA256  string
	CapacityClaimID string
	Endpoint        string
	Slots           int
	ContextTokens   int
}

// Validate refuses endpoint-health evidence when any runtime or model identity
// differs from the exact selection and admission request. Only loopback HTTP
// endpoints are accepted for local-only runtimes.
func (got RuntimeIdentity) Validate(want RuntimeIdentityExpectation) error {
	if !got.Ready {
		return errors.New("managed runtime is not ready")
	}
	if strings.TrimSpace(got.RuntimeID) != strings.TrimSpace(want.RuntimeID) ||
		strings.TrimSpace(got.RuntimeCommit) != strings.TrimSpace(want.RuntimeCommit) ||
		strings.TrimSpace(got.RuntimeSHA256) != strings.TrimSpace(want.RuntimeSHA256) {
		return fmt.Errorf("managed runtime identity does not match the admitted runtime pin")
	}
	if !identitySHA256.MatchString(got.RuntimeSHA256) {
		return errors.New("managed runtime binary digest must be lowercase SHA-256")
	}
	if strings.TrimSpace(got.Model) != strings.TrimSpace(want.Model) ||
		strings.TrimSpace(got.ArtifactSHA256) != strings.TrimSpace(want.ArtifactSHA256) {
		return errors.New("managed runtime is serving a different model or artifact than admitted")
	}
	if strings.TrimSpace(got.CapacityClaimID) == "" {
		return errors.New("managed runtime capacity claim ID is required")
	}
	if strings.TrimSpace(want.CapacityClaimID) == "" || strings.TrimSpace(got.CapacityClaimID) != strings.TrimSpace(want.CapacityClaimID) {
		return errors.New("managed runtime identity is bound to a different capacity claim than the confirmed lease")
	}
	if !identitySHA256.MatchString(got.ArtifactSHA256) {
		return errors.New("served model artifact digest must be lowercase SHA-256")
	}
	if strings.TrimSpace(got.ProcessIncarnation) == "" {
		return errors.New("managed runtime process incarnation is required")
	}
	if err := loopbackHTTPEndpoint(got.Endpoint); err != nil {
		return err
	}
	if strings.TrimSpace(want.Endpoint) == "" || strings.TrimSpace(got.Endpoint) != strings.TrimSpace(want.Endpoint) {
		return errors.New("managed runtime endpoint differs from the owner-allocated endpoint")
	}
	if strings.TrimSpace(got.Placement) == "" {
		return errors.New("observed runtime placement is required")
	}
	if want.Slots <= 0 || got.Slots != want.Slots || want.ContextTokens <= 0 || got.ContextTokens != want.ContextTokens {
		return errors.New("managed runtime slot or context configuration differs from admitted request")
	}
	if strings.TrimSpace(got.RuntimeVersion) == "" {
		return errors.New("managed runtime version is required")
	}
	for _, receipt := range []struct{ name, path, digest string }{
		{"build", got.BuildReceiptRef, got.BuildReceiptSHA256},
		{"process", got.ProcessReceiptRef, got.ProcessReceiptSHA256},
		{"model", got.ModelReceiptRef, got.ModelReceiptSHA256},
		{"model import", got.ModelImportReceiptRef, got.ModelImportReceiptSHA256},
		{"capacity lease", got.CapacityLeaseReceiptRef, got.CapacityLeaseReceiptSHA256},
		{"readiness", got.ReadinessReceiptRef, got.ReadinessReceiptSHA256},
	} {
		if !filepath.IsAbs(receipt.path) || filepath.Clean(receipt.path) != receipt.path || !identitySHA256.MatchString(receipt.digest) {
			return fmt.Errorf("managed runtime %s lineage receipt reference and SHA-256 are required", receipt.name)
		}
	}
	return nil
}

func loopbackHTTPEndpoint(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("managed local runtime endpoint must be a plain loopback HTTP origin")
	}
	port := u.Port()
	if port == "" {
		return errors.New("managed local runtime endpoint must include a listening port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return errors.New("managed local runtime endpoint port must be between 1 and 65535")
	}
	host := strings.TrimSpace(u.Hostname())
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("managed local runtime endpoint must resolve to a loopback host")
	}
	return nil
}
