package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/harnesscontract"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/variantjobs"
)

// Handlers owns the runtime dependencies for the `models` subcommand group.
type Handlers struct {
	NewDaemon         func() Daemon
	NewLoopbackDaemon func() (Daemon, error)
	GetEnv            func(string) string
	Stdout            io.Writer
	Stderr            io.Writer
	// Retention holds the seams for retention, evict and reacquire.
	Retention RetentionDeps
	// GGUFImport replaces only the owner seams needed by import contract tests.
	GGUFImport GGUFImportDeps
	// VariantRunner must check the supported LM7 stage authority before any job work.
	VariantRunner interface {
		Run(context.Context, string) (variantjobs.Record, error)
	}
}

// Default returns Handlers wired to the real Ollama daemon client (the gateway
// SSOT) and the process environment.
func Default() *Handlers {
	return &Handlers{
		NewDaemon: func() Daemon { return ensure.NewClient() },
		NewLoopbackDaemon: func() (Daemon, error) {
			return ensure.NewLoopbackClient()
		},
		GetEnv:        os.Getenv,
		Stdout:        os.Stdout,
		Stderr:        os.Stderr,
		VariantRunner: ownerVariantRunner{getEnv: os.Getenv, stage: variantjobs.UnsupportedStageAuthority{}},
	}
}

func (h *Handlers) newLocalDaemon() (Daemon, error) {
	if h.NewLoopbackDaemon != nil {
		return h.NewLoopbackDaemon()
	}
	return h.NewDaemon(), nil
}

// Commands returns the `models` subcommand group for registration.
func Commands(h *Handlers) cliapp.SubcommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.SubcommandGroup{
		Name:        "models",
		Description: "Inspect, import, validate, and retain managed Ollama models (SSOT)",
		Subcommands: []cliapp.Command{
			{
				Name:        "pull-plan",
				Description: "Estimate cold model-store peak from a saved registry manifest",
				Usage:       "resource-ollama models pull-plan --manifest <path>",
				Run:         h.PullPlan,
			},
			{
				Name:        "verify-reacquire",
				Description: "Check the recovery manifest and blob sizes without downloading weights",
				Usage:       "resource-ollama models verify-reacquire <name> --expected-manifest-digest <sha256:hex> [--manifest <path>]",
				Run:         h.VerifyReacquire,
			},
			{
				Name:        "variant-jobs",
				Description: "Create and inspect durable, pinned model transformation jobs; run requires the supported LM7 stage authority",
				Usage:       "resource-ollama models variant-jobs (create --plan-file <json> [--json] | get <job-id> | list | run <job-id>)",
				Run:         h.VariantJobs,
			},
			{
				Name:        "import-gguf",
				Description: "Admit and import one exact local GGUF as a new managed Ollama tag",
				Usage:       "resource-ollama models import-gguf --file <path> --name <repo:tag> --sha256 <digest> [--license <label> --rights-source <url-or-id>] [--json]",
				Run:         h.ImportGGUFCommand,
			},
			{
				Name:        "list",
				Description: "List installed models from the live daemon",
				Usage:       "resource-ollama models list [--json]",
				Run:         h.List,
			},
			{
				Name:        "inventory",
				Description: "Report named model sizes, digests, and policy reachability",
				Usage:       "resource-ollama models inventory [--json]",
				Run:         h.Inventory,
			},
			{
				Name:        "probe-tools",
				Description: "Run the deterministic tool suite (call, arguments, result use, error reporting, no silent retry)",
				Usage:       "resource-ollama models probe-tools (--model <ref> | --role <role>) [--write-evidence <path>] [--json]",
				Run:         h.ProbeTools,
			},
			{
				Name:        "probe-vision",
				Description: "Run a live image-input smoke against a model or role",
				Usage:       "resource-ollama models probe-vision (--model <ref> | --role <role>) --image <path> [--json]",
				Run:         h.ProbeVision,
			},
			{
				Name:        "retention",
				Description: "Report each installed model's size, unique bytes, residency and whether disk eviction must keep it",
				Usage:       "resource-ollama models retention [--json]",
				Run:         h.RetentionInventory,
			},
			{
				Name:        "callers",
				Description: "Show which scenarios, resources, agents and processes send requests for each model",
				Usage:       "resource-ollama models callers [--model <name>] [--json]",
				Run:         h.Callers,
			},
			{
				Name:        "unload-idle",
				Description: "Release one idle model from memory while retaining its installed weights",
				Usage:       "resource-ollama models unload-idle --model <name> [--json]",
				Run:         h.UnloadIdle,
			},
			{
				Name:        "evict",
				Description: "Fenced disk eviction of one idle, non-required model; records the reacquire command first",
				Usage:       "resource-ollama models evict <name> --digest <digest> --size <bytes> [--reason <text>] [--requested-by <who>] [--require-exact-recovery] [--json]",
				Run:         h.Evict,
			},
			{
				Name:        "reacquire",
				Description: "Pull an evicted model back through ensure's disk admission",
				Usage:       "resource-ollama models reacquire <name> [--expected-manifest-digest <sha256:hex> [--manifest <path>]] [--timeout-seconds <n>]",
				Run:         h.Reacquire,
			},
			{
				Name:        "doctor",
				Description: "Validate role capabilities + live tool-calling against the daemon",
				Usage:       "resource-ollama models doctor (--role <role> | --all) [--json]",
				Run:         h.Doctor,
			},
		},
	}
}

func (h *Handlers) List(args []string) error {
	fs := flag.NewFlagSet("models list", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	asJSON := fs.Bool("json", false, "Emit a JSON object {\"models\":[...]}")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := List(context.Background(), h.NewDaemon())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(h.Stdout, res)
	}
	for _, m := range res.Models {
		if _, err := fmt.Fprintln(h.Stdout, m); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handlers) Inventory(args []string) error {
	fs := flag.NewFlagSet("models inventory", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	asJSON := fs.Bool("json", false, "Emit a JSON inventory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, _, err := h.loadPolicy()
	if err != nil {
		return err
	}
	res, err := Inventory(context.Background(), h.NewDaemon(), p)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(h.Stdout, res)
	}
	for _, model := range res.Models {
		if _, err := fmt.Fprintf(h.Stdout, "%s\t%d\t%s\tpolicy_reachable=%t\tregenerable=%t\n", model.Name, model.Size, model.Digest, model.PolicyReachable, model.Regenerable); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handlers) ProbeTools(args []string) error {
	fs := flag.NewFlagSet("models probe-tools", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	model := fs.String("model", "", "Model reference to probe")
	role := fs.String("role", "", "Role to resolve and probe")
	evidencePath := fs.String("write-evidence", "", "Merge the measured verdict into a harness evidence document")
	asJSON := fs.Bool("json", false, "Emit JSON result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*model) == "" && strings.TrimSpace(*role) == "" {
		return errors.New("--model or --role is required")
	}
	if strings.TrimSpace(*model) != "" && strings.TrimSpace(*role) != "" {
		return errors.New("--model and --role are mutually exclusive")
	}
	p, _, err := h.loadPolicy()
	if err != nil {
		return err
	}
	ref := strings.TrimSpace(*model)
	if ref != "" {
		resolved, resolveErr := p.ResolveModelReference(ref)
		if resolveErr != nil {
			return resolveErr
		}
		ref = resolved.Model
	} else {
		resolved, err := p.ResolveRole(*role)
		if err != nil {
			return err
		}
		ref = resolved.Model
	}
	if err := policy.CheckLocalInferenceRights(h.GetEnv, *role, ref); err != nil {
		return err
	}
	daemon, err := h.newLocalDaemon()
	if err != nil {
		return fmt.Errorf("verify local Ollama endpoint: %w", err)
	}
	authorize := func() error {
		digest, digestErr := CurrentModelDigest(context.Background(), daemon, ref)
		if digestErr != nil {
			return digestErr
		}
		return policy.AuthorizeLocalInferenceArtifact(h.GetEnv, *role, ref, digest)
	}
	res, probeErr := ProbeTools(context.Background(), daemon, ref, authorize)
	if strings.TrimSpace(*evidencePath) != "" {
		digest, _ := CurrentModelDigest(context.Background(), daemon, ref)
		if err := writeToolEvidence(*evidencePath, digest, res); err != nil {
			return err
		}
	}
	if *asJSON {
		if probeErr != nil && res.Error == "" {
			res.Error = probeErr.Error()
		}
		if err := writeJSON(h.Stdout, res); err != nil {
			return err
		}
		if !res.Passed {
			return errQuietFail
		}
		return nil
	}
	if probeErr != nil {
		return probeErr
	}
	if _, err := fmt.Fprintf(h.Stdout, "%s passed=%t — %s\n", res.Model, res.Passed, res.Evidence); err != nil {
		return err
	}
	if !res.Passed {
		return errQuietFail
	}
	return nil
}

// writeToolEvidence merges one measured verdict into the durable evidence
// document. A failed probe is still written: absence of a record must mean "not
// measured", while a failed record must remain visible as a refusal.
func writeToolEvidence(path, digest string, res ToolProbeResult) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	evidence := &harnesscontract.Evidence{SchemaVersion: harnesscontract.SchemaVersion, Models: map[string]harnesscontract.ModelEvidence{}}
	if existing, err := harnesscontract.LoadEvidence(path); err == nil {
		evidence = existing
	} else if !os.IsNotExist(err) {
		return err
	}
	probes := make(map[string]harnesscontract.ProbeResult, len(res.Checks))
	for _, check := range res.Checks {
		previous, ok := probes[check.ID]
		if ok && !previous.Pass {
			continue
		}
		probes[check.ID] = harnesscontract.ProbeResult{Pass: check.Pass, Detail: check.Detail}
	}
	evidence.Record(res.SuiteVersion, res.Model, harnesscontract.ModelEvidence{
		Harness:    "opencode",
		Digest:     digest,
		ObservedAt: time.Now().UTC(),
		Probes:     probes,
	})
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(evidence, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".harness-evidence-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (h *Handlers) ProbeVision(args []string) error {
	fs := flag.NewFlagSet("models probe-vision", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	model := fs.String("model", "", "Model reference to probe")
	role := fs.String("role", "", "Role to resolve and probe")
	image := fs.String("image", "", "Path to a PNG/JPEG/WEBP image")
	asJSON := fs.Bool("json", false, "Emit JSON result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*model) == "" && strings.TrimSpace(*role) == "" {
		return errors.New("--model or --role is required")
	}
	if strings.TrimSpace(*model) != "" && strings.TrimSpace(*role) != "" {
		return errors.New("--model and --role are mutually exclusive")
	}
	if strings.TrimSpace(*image) == "" {
		return errors.New("--image is required")
	}
	p, _, err := h.loadPolicy()
	if err != nil {
		return err
	}
	ref := strings.TrimSpace(*model)
	if ref != "" {
		resolved, resolveErr := p.ResolveModelReference(ref)
		if resolveErr != nil {
			return resolveErr
		}
		ref = resolved.Model
	} else {
		resolved, err := p.ResolveRole(*role)
		if err != nil {
			return err
		}
		ref = resolved.Model
	}
	if err := policy.CheckLocalInferenceRights(h.GetEnv, *role, ref); err != nil {
		return err
	}
	daemon, err := h.newLocalDaemon()
	if err != nil {
		return fmt.Errorf("verify local Ollama endpoint: %w", err)
	}
	authorize := func() error {
		digest, digestErr := CurrentModelDigest(context.Background(), daemon, ref)
		if digestErr != nil {
			return digestErr
		}
		return policy.AuthorizeLocalInferenceArtifact(h.GetEnv, *role, ref, digest)
	}
	imageBytes, err := os.ReadFile(*image)
	if err != nil {
		return fmt.Errorf("read image: %w", err)
	}
	res, probeErr := ProbeVision(context.Background(), daemon, ref, imageBytes, authorize)
	if *asJSON {
		if probeErr != nil && res.Error == "" {
			res.Error = probeErr.Error()
		}
		if err := writeJSON(h.Stdout, res); err != nil {
			return err
		}
		if !res.SupportsVision {
			return errQuietFail
		}
		return nil
	}
	if probeErr != nil {
		return probeErr
	}
	if _, err := fmt.Fprintf(h.Stdout, "%s supports_vision=%t — %s\n", res.Model, res.SupportsVision, res.Evidence); err != nil {
		return err
	}
	if !res.SupportsVision {
		return errQuietFail
	}
	return nil
}

func (h *Handlers) Doctor(args []string) error {
	fs := flag.NewFlagSet("models doctor", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	role := fs.String("role", "", "Role to validate, e.g. code.local")
	all := fs.Bool("all", false, "Validate every role in policy")
	asJSON := fs.Bool("json", false, "Emit JSON result")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*role) == "" && !*all {
		return errors.New("--role or --all is required")
	}
	p, _, err := h.loadPolicy()
	if err != nil {
		return err
	}
	opts := DoctorOptions{All: *all}
	if r := strings.TrimSpace(*role); r != "" {
		opts.Roles = []string{r}
	}
	authorize := func(role, model, digest string) error {
		return policy.AuthorizeLocalInferenceArtifact(h.GetEnv, role, model, digest)
	}
	daemon, err := h.newLocalDaemon()
	if err != nil {
		return fmt.Errorf("verify local Ollama endpoint: %w", err)
	}
	res, err := Doctor(context.Background(), daemon, p, opts, authorize)
	if err != nil {
		return err
	}
	if *asJSON {
		if err := writeJSON(h.Stdout, res); err != nil {
			return err
		}
		if !res.Pass {
			return errQuietFail
		}
		return nil
	}
	for _, m := range res.Models {
		verdict := "PASS"
		if !m.Pass {
			verdict = "FAIL"
		}
		if _, err := fmt.Fprintf(h.Stdout, "%s -> %s: %s\n", m.Role, m.Model, verdict); err != nil {
			return err
		}
		for _, c := range m.Checks {
			detail := ""
			if c.Detail != "" {
				detail = " (" + c.Detail + ")"
			}
			if _, err := fmt.Fprintf(h.Stdout, "  - %s: %s%s\n", c.Name, c.Status, detail); err != nil {
				return err
			}
		}
	}
	if !res.Pass {
		return errQuietFail
	}
	return nil
}

// errQuietFail signals a non-zero exit without re-printing an error message
// (the JSON/human report already conveyed the failure).
var errQuietFail = errors.New("one or more models failed validation")

func (h *Handlers) loadPolicy() (policy.Policy, string, error) {
	getenv := h.GetEnv
	if getenv == nil {
		getenv = os.Getenv
	}
	return policy.LoadDefaultFile(getenv)
}

func writeJSON(w io.Writer, v any) error {
	return cliout.NewEncoder(w).Encode(v)
}

func (h *Handlers) PullPlan(args []string) error {
	flags := flag.NewFlagSet("models pull-plan", flag.ContinueOnError)
	flags.SetOutput(h.Stderr)
	path := flags.String("manifest", "", "Saved registry manifest")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *path == "" || flags.NArg() != 0 {
		return errors.New("models pull-plan requires --manifest <path>")
	}
	manifest, err := ensure.ReadSavedRegistryManifest(*path)
	if err != nil {
		return err
	}
	peak, err := ensure.EstimateColdPullPeak(manifest)
	if err != nil {
		return err
	}
	return json.NewEncoder(h.Stdout).Encode(struct {
		ManifestDigest string `json:"manifest_digest"`
		ColdPeakBytes  int64  `json:"cold_peak_bytes"`
	}{fmt.Sprintf("sha256:%x", sha256.Sum256(manifest)), peak})
}

func (h *Handlers) VerifyReacquire(args []string) error {
	flags := flag.NewFlagSet("models verify-reacquire", flag.ContinueOnError)
	flags.SetOutput(h.Stderr)
	digest := flags.String("expected-manifest-digest", "", "Exact sha256:hex registry manifest digest")
	path := flags.String("manifest", "", "Saved exact registry manifest")
	name, rest := splitPositional(args)
	if err := flags.Parse(rest); err != nil {
		return err
	}
	if name == "" || flags.NArg() != 0 {
		return errors.New("models verify-reacquire requires a model name followed by --expected-manifest-digest")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var peak int64
	var err error
	if *path == "" {
		peak, err = ensure.VerifyRegistryManifest(ctx, name, *digest)
	} else {
		manifest, readErr := ensure.ReadSavedRegistryManifest(*path)
		if readErr != nil {
			return readErr
		}
		peak, err = ensure.VerifySavedRegistryManifest(ctx, name, *digest, manifest)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(h.Stdout).Encode(struct {
		Model          string `json:"model"`
		ManifestDigest string `json:"manifest_digest"`
		ColdPeakBytes  int64  `json:"cold_peak_bytes"`
		CheckedAt      string `json:"checked_at"`
	}{name, strings.ToLower(*digest), peak, time.Now().UTC().Format(time.RFC3339Nano)})
}
