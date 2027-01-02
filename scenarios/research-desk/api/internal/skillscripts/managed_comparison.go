package skillscripts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"

	"research-desk/internal/home"
)

// CodeRunner is implemented by Python for owner-internal helpers that must
// not expose an unauthenticated standalone write command.
type CodeRunner interface {
	RunCode(ctx context.Context, code string, args []string, stdin []byte) (Result, error)
}

type ManagedComparisonRegistration struct {
	CommissionID       string `json:"commission_id"`
	PlanPath           string `json:"plan_path"`
	RegisteredAt       string `json:"registered_at"`
	RegistrationSHA256 string `json:"registration_sha256"`
}

type ManagedComparisonVerification struct {
	CommissionID       string `json:"commission_id"`
	RegisteredAt       string `json:"registered_at"`
	RegistrationSHA256 string `json:"registration_sha256"`
	PacketSHA256       string `json:"packet_sha256"`
	ProtocolSHA256     string `json:"protocol_sha256"`
}

// ManagedComparisons runs the registration helper only after LaunchService
// has admitted and retained exact-object research.launch authority.
type ManagedComparisons struct {
	Paths       Paths
	Runner      Runner
	ResearchDir string
}

const registerManagedComparisonCode = `
import json, runpy, sys
from pathlib import Path
module = runpy.run_path(sys.argv[1])
payload = json.load(sys.stdin)
try:
    plan = module["register"](Path(sys.argv[2]), sys.argv[3], payload["spec"], payload["authority"], instance_lock_held=True)
    print(json.dumps({"ok": True, "plan": plan}, sort_keys=True))
except (module["Refused"], OSError) as exc:
    print(json.dumps({"ok": False, "error": str(exc)}, sort_keys=True))
    raise SystemExit(2)
`

const verifyManagedComparisonCode = `
import json, runpy, sys
from pathlib import Path
module = runpy.run_path(sys.argv[1])
try:
    plan = module["verify"](Path(sys.argv[2]), sys.argv[3])
    print(json.dumps({"ok": True, "found": plan is not None, "plan": plan or {}}, sort_keys=True))
except (module["Refused"], OSError) as exc:
    print(json.dumps({"ok": False, "error": str(exc)}, sort_keys=True))
    raise SystemExit(2)
`

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (m ManagedComparisons) Register(ctx context.Context, commissionID string, spec []byte, authority *home.EffectAuthority) (*ManagedComparisonRegistration, error) {
	if authority == nil || authority.Operation != "research.launch" || authority.Target != "research-desk:commission/"+commissionID {
		return nil, errors.New("missing exact research.launch authority for managed comparison registration")
	}
	runner, ok := m.Runner.(CodeRunner)
	if !ok {
		return nil, errors.New("Research Desk Python runner does not support owner-internal registration")
	}
	var raw json.RawMessage = spec
	if !json.Valid(raw) {
		return nil, errors.New("managed comparison input must be valid JSON")
	}
	input, err := json.Marshal(struct {
		Spec      json.RawMessage       `json:"spec"`
		Authority *home.EffectAuthority `json:"authority"`
	}{raw, authority})
	if err != nil {
		return nil, err
	}
	script := filepath.Join(m.Paths.Coordination(), "scripts", "managed_comparison.py")
	result, err := runner.RunCode(ctx, registerManagedComparisonCode,
		[]string{script, m.ResearchDir, commissionID}, input)
	if err != nil {
		return nil, err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Plan  struct {
			CommissionID       string `json:"commission_id"`
			RegisteredAt       string `json:"registered_at"`
			RegistrationSHA256 string `json:"registration_sha256"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(result.Stdout, &out); err != nil {
		return nil, fmt.Errorf("managed_comparison.py returned invalid JSON: %w", err)
	}
	if result.ExitCode != 0 || !out.OK {
		if out.Error == "" {
			out.Error = firstLine(result.Stderr)
		}
		return nil, fmt.Errorf("managed comparison registration refused: %s", out.Error)
	}
	if out.Plan.CommissionID != commissionID || !sha256Hex.MatchString(out.Plan.RegistrationSHA256) || out.Plan.RegisteredAt == "" {
		return nil, errors.New("managed comparison registration returned an incomplete or mismatched receipt")
	}
	return &ManagedComparisonRegistration{
		CommissionID: out.Plan.CommissionID, PlanPath: filepath.Join(m.ResearchDir, "cohorts", commissionID, "MANAGED-PLAN.json"),
		RegisteredAt: out.Plan.RegisteredAt, RegistrationSHA256: out.Plan.RegistrationSHA256,
	}, nil
}

// Verify returns nil when the commission has no registered pilot plan. A
// present plan must match the pinned protocol and all retained content hashes.
func (m ManagedComparisons) Verify(ctx context.Context, commissionID string) (*ManagedComparisonVerification, error) {
	runner, ok := m.Runner.(CodeRunner)
	if !ok {
		return nil, errors.New("Research Desk Python runner does not support owner-internal verification")
	}
	script := filepath.Join(m.Paths.Coordination(), "scripts", "managed_comparison.py")
	result, err := runner.RunCode(ctx, verifyManagedComparisonCode,
		[]string{script, m.ResearchDir, commissionID}, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Found bool   `json:"found"`
		Error string `json:"error"`
		Plan  struct {
			CommissionID       string `json:"commission_id"`
			RegisteredAt       string `json:"registered_at"`
			RegistrationSHA256 string `json:"registration_sha256"`
			PacketSHA256       string `json:"packet_sha256"`
			ProtocolSHA256     string `json:"protocol_sha256"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(result.Stdout, &out); err != nil {
		return nil, fmt.Errorf("managed_comparison.py returned invalid verification JSON: %w", err)
	}
	if result.ExitCode != 0 || !out.OK {
		if out.Error == "" {
			out.Error = firstLine(result.Stderr)
		}
		return nil, fmt.Errorf("managed comparison plan verification refused: %s", out.Error)
	}
	if !out.Found {
		return nil, nil
	}
	if out.Plan.CommissionID != commissionID || out.Plan.RegisteredAt == "" ||
		!sha256Hex.MatchString(out.Plan.RegistrationSHA256) || !sha256Hex.MatchString(out.Plan.PacketSHA256) ||
		!sha256Hex.MatchString(out.Plan.ProtocolSHA256) {
		return nil, errors.New("managed comparison verification returned an incomplete or mismatched receipt")
	}
	return &ManagedComparisonVerification{
		CommissionID: out.Plan.CommissionID, RegisteredAt: out.Plan.RegisteredAt,
		RegistrationSHA256: out.Plan.RegistrationSHA256, PacketSHA256: out.Plan.PacketSHA256,
		ProtocolSHA256: out.Plan.ProtocolSHA256,
	}, nil
}
