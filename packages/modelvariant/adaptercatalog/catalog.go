// Package adaptercatalog is the durable index of promoted text adapters and the
// serving targets that can actually load them.
//
// Text adapters are not small models. A LoRA/DoRA/LoHa/IA3 file modifies a
// specific base artifact and may be hot-loaded by one runtime, require a derived
// model in another, or require a merge before any runtime can serve it. The
// catalog records that distinction instead of projecting every adapter as if it
// were a full model.
//
// The catalog does not train, convert, merge, or serve. It records pins and a
// declarative compatibility matrix; the serving owner still runs the command.
package adaptercatalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

const (
	// Schema is the adapter catalog record version.
	Schema = "model-variant-adapter-catalog/v1"
)

var (
	idPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Kind is the adapter technique. All current kinds are PEFT-family weight
// modifiers; they share a lifecycle but not necessarily a runtime capability.
type Kind string

const (
	KindLoRA Kind = "lora"
	KindLoHa Kind = "loha"
	KindDoRA Kind = "dora"
	KindIA3  Kind = "ia3"
)

// Valid reports whether k is in the closed adapter vocabulary.
func (k Kind) Valid() bool {
	switch k {
	case KindLoRA, KindLoHa, KindDoRA, KindIA3:
		return true
	default:
		return false
	}
}

// Target is a serving owner that might load an adapter.
type Target string

const (
	TargetLlamaCPP   Target = "llama-cpp"
	TargetOllama     Target = "ollama"
	TargetVLLM       Target = "vllm"
	TargetAIGateway  Target = "ai-gateway"
	TargetImageTools Target = "image-tools"
)

// Valid reports whether t is a known serving target.
func (t Target) Valid() bool {
	switch t {
	case TargetLlamaCPP, TargetOllama, TargetVLLM, TargetAIGateway, TargetImageTools:
		return true
	default:
		return false
	}
}

// Mode is how a target can consume the adapter.
type Mode string

const (
	// ModeHotLoad means the target can load the adapter next to the base model
	// without rewriting the weights.
	ModeHotLoad Mode = "hot_load"
	// ModeDerivedModel means the target creates a new servable model from the
	// base plus adapter (for example an Ollama Modelfile ADAPTER).
	ModeDerivedModel Mode = "derived_model"
	// ModeMergeRequired means the target cannot load the adapter as-is.
	ModeMergeRequired Mode = "merge_required"
	// ModeViaProvider means a routing layer can only reach the adapter after a
	// provider has materialized it as a provider model.
	ModeViaProvider Mode = "via_provider"
	// ModeUnsupported means this target cannot consume this adapter format.
	ModeUnsupported Mode = "unsupported"
)

// Valid reports whether m is a known compatibility mode.
func (m Mode) Valid() bool {
	switch m {
	case ModeHotLoad, ModeDerivedModel, ModeMergeRequired, ModeViaProvider, ModeUnsupported:
		return true
	default:
		return false
	}
}

// Support is one target's compatibility fact. Command is a template: the
// placeholders <base>, <adapter>, <model>, and <modelfile> are filled by the
// owner or by serving.PlanAdapterRecipe.
type Support struct {
	Target         Target   `json:"target"`
	Mode           Mode     `json:"mode"`
	RequiresFormat []string `json:"requires_format,omitempty"`
	Evidence       string   `json:"evidence"`
	Command        []string `json:"command,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

// Adapter is one immutable promoted adapter record.
type Adapter struct {
	Schema        string                   `json:"schema"`
	ID            string                   `json:"id"`
	Name          string                   `json:"name,omitempty"`
	Kind          Kind                     `json:"kind"`
	BaseModelID   string                   `json:"base_model_id"`
	BaseDigest    string                   `json:"base_digest"`
	Architecture  string                   `json:"architecture,omitempty"`
	TargetModules []string                 `json:"target_modules"`
	Rank          int                      `json:"rank"`
	Alpha         int                      `json:"alpha"`
	Format        string                   `json:"format"`
	Serving       []Support                `json:"serving"`
	Artifact      modelvariant.ArtifactPin `json:"artifact"`
	Rights        modelvariant.RightsPin   `json:"rights"`
	JobID         string                   `json:"job_id"`
	VariantID     string                   `json:"variant_id"`
	Ready         bool                     `json:"ready"`
	Pending       string                   `json:"pending,omitempty"`
	Provenance    modelvariant.Provenance  `json:"provenance"`
	CreatedAt     time.Time                `json:"created_at"`
	Digest        string                   `json:"digest"`
}

// Store is a portable filesystem adapter catalog. Records are immutable once
// registered; a changed adapter must use a new id.
type Store struct {
	Root string
	Now  func() time.Time
}

// NewStore returns a catalog rooted at a data root. Records live in
// <root>/adapters.
func NewStore(root string) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" || !filepath.IsAbs(root) {
		return nil, errors.New("adapter catalog root must be absolute")
	}
	return &Store{Root: filepath.Clean(root), Now: time.Now}, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) dir() string { return filepath.Join(s.Root, "adapters") }

func (s *Store) path(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("adapter id %q is invalid", id)
	}
	return filepath.Join(s.dir(), id+".json"), nil
}

// Register writes a new adapter record. Re-registering the exact same content is
// idempotent; reusing an id for different content is refused.
func (s *Store) Register(ctx context.Context, adapter Adapter) (Adapter, error) {
	if err := ctx.Err(); err != nil {
		return Adapter{}, err
	}
	if adapter.Schema == "" {
		adapter.Schema = Schema
	}
	if adapter.CreatedAt.IsZero() {
		adapter.CreatedAt = s.now()
	}
	adapter.CreatedAt = adapter.CreatedAt.UTC()
	if err := Validate(adapter); err != nil {
		return Adapter{}, err
	}
	computed := contentDigest(adapter)
	if adapter.Digest != "" && adapter.Digest != computed {
		return Adapter{}, errors.New("adapter content digest does not match its record")
	}
	adapter.Digest = computed
	path, err := s.path(adapter.ID)
	if err != nil {
		return Adapter{}, err
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return Adapter{}, fmt.Errorf("create adapter catalog: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		body, marshalErr := json.MarshalIndent(adapter, "", "  ")
		if marshalErr == nil {
			body = append(body, '\n')
			if _, writeErr := file.Write(body); writeErr != nil {
				_ = file.Close()
				_ = os.Remove(path)
				return Adapter{}, writeErr
			}
			if syncErr := file.Sync(); syncErr != nil {
				_ = file.Close()
				_ = os.Remove(path)
				return Adapter{}, syncErr
			}
		}
		if closeErr := file.Close(); closeErr != nil {
			return Adapter{}, closeErr
		}
		if marshalErr != nil {
			_ = os.Remove(path)
			return Adapter{}, marshalErr
		}
		return adapter, nil
	}
	if !os.IsExist(err) {
		return Adapter{}, fmt.Errorf("create adapter record: %w", err)
	}
	existing, loadErr := s.loadPath(path)
	if loadErr != nil {
		return Adapter{}, loadErr
	}
	if existing.Digest != adapter.Digest {
		return Adapter{}, fmt.Errorf("adapter %q already exists with different content", adapter.ID)
	}
	return existing, nil
}

// Get reads one adapter record.
func (s *Store) Get(ctx context.Context, id string) (Adapter, error) {
	if err := ctx.Err(); err != nil {
		return Adapter{}, err
	}
	path, err := s.path(id)
	if err != nil {
		return Adapter{}, err
	}
	adapter, err := s.loadPath(path)
	if os.IsNotExist(err) {
		return Adapter{}, fmt.Errorf("adapter %q not found", id)
	}
	return adapter, err
}

// List returns every adapter in creation order.
func (s *Store) List(ctx context.Context) ([]Adapter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.dir())
	if os.IsNotExist(err) {
		return []Adapter{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list adapters: %w", err)
	}
	out := make([]Adapter, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		adapter, err := s.loadPath(filepath.Join(s.dir(), entry.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, adapter)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Store) loadPath(path string) (Adapter, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Adapter{}, err
	}
	var adapter Adapter
	if err := json.Unmarshal(body, &adapter); err != nil {
		return Adapter{}, fmt.Errorf("decode adapter %s: %w", filepath.Base(path), err)
	}
	if err := Validate(adapter); err != nil {
		return Adapter{}, err
	}
	if adapter.Digest != "" && adapter.Digest != contentDigest(adapter) {
		return Adapter{}, fmt.Errorf("adapter %q content digest does not match its record", adapter.ID)
	}
	return adapter, nil
}

// FromPlan builds the adapter record a promoted job implies. The artifact must
// already be the qualified output of the job; VerifyArtifact re-hashes it so a
// record cannot name bytes that are no longer present.
type FromPlanOptions struct {
	VariantID      string
	Now            time.Time
	VerifyArtifact bool
}

// TextAdapterRecipe reports whether a recipe produces an adapter for a text
// serving owner. Image adapters are owned by image-tools and use the adapter
// handoff instead of this catalog.
func TextAdapterRecipe(recipe modelvariant.Recipe) bool {
	for _, target := range recipe.Outputs.Serving {
		switch strings.ToLower(strings.TrimSpace(target)) {
		case "ollama", "llama-cpp-server", "llama-cpp", "vllm", "ai-gateway":
			return true
		}
	}
	return false
}

// FromPlan derives an adapter record from a job plan and its qualified artifact.
func FromPlan(plan modelvariant.Plan, artifact modelvariant.ArtifactPin, opts FromPlanOptions) (Adapter, error) {
	if err := modelvariant.ValidatePlan(plan); err != nil {
		return Adapter{}, fmt.Errorf("adapter source plan: %w", err)
	}
	if err := modelvariant.ValidateArtifactPin(artifact); err != nil {
		return Adapter{}, fmt.Errorf("adapter artifact: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(plan.Output.Kind), "adapter") {
		return Adapter{}, fmt.Errorf("plan %s output kind %q is not an adapter", plan.JobID, plan.Output.Kind)
	}
	if !TextAdapterRecipe(plan.Recipe) {
		return Adapter{}, fmt.Errorf("recipe %q produces an adapter for %s; image adapters use `variants adapter-manifest`", plan.Recipe.ID, strings.Join(plan.Recipe.Outputs.Serving, ", "))
	}
	variantID := strings.TrimSpace(opts.VariantID)
	if variantID == "" {
		variantID = plan.JobID
	}
	if !idPattern.MatchString(variantID) {
		return Adapter{}, fmt.Errorf("variant id %q is not a valid adapter id", variantID)
	}
	format := strings.ToLower(strings.TrimSpace(artifact.Format))
	if format == "" {
		format = strings.ToLower(strings.TrimSpace(plan.Output.Format))
	}
	kind := KindLoRA
	if strings.EqualFold(string(plan.Recipe.Kind), "distill") {
		kind = KindLoRA
	}
	params := plan.Recipe.Parameters
	baseDigest := baseDigest(plan)
	if baseDigest == "" {
		return Adapter{}, errors.New("adapter source plan has no base digest")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	adapter := Adapter{
		Schema: Schema, ID: variantID, Name: "Model Forge " + variantID,
		Kind: kind, BaseModelID: plan.Base.ModelID, BaseDigest: baseDigest,
		Architecture: artifact.Architecture, TargetModules: append([]string(nil), params.TargetModules...),
		Rank: params.Rank, Alpha: params.Alpha, Format: format,
		Serving:  ServingMatrix(kind, format),
		Artifact: artifact, Rights: artifact.Rights,
		JobID: plan.JobID, VariantID: variantID,
		Provenance: plan.Recipe.Provenance, CreatedAt: now.UTC(),
	}
	if len(adapter.TargetModules) == 0 {
		adapter.Ready = false
		adapter.Pending = "target modules are not pinned; no serving target can prove hot-load compatibility"
	} else if adapter.Rank <= 0 || adapter.Alpha <= 0 {
		adapter.Ready = false
		adapter.Pending = "rank and alpha must be pinned before the adapter can be served"
	} else if !hasUsableTarget(adapter.Serving) {
		adapter.Ready = false
		adapter.Pending = "no serving target can load this adapter format without a merge"
	} else {
		adapter.Ready = true
	}
	if opts.VerifyArtifact {
		if err := verifyArtifact(artifact); err != nil {
			return Adapter{}, fmt.Errorf("verify adapter artifact: %w", err)
		}
	}
	if err := Validate(adapter); err != nil {
		return Adapter{}, err
	}
	adapter.Digest = contentDigest(adapter)
	return adapter, nil
}

// SupportFor returns the compatibility fact for one target.
func SupportFor(kind Kind, format string, target Target) Support {
	format = strings.ToLower(strings.TrimSpace(format))
	if !kind.Valid() {
		return Support{Target: target, Mode: ModeUnsupported, Evidence: "unknown adapter kind"}
	}
	switch target {
	case TargetLlamaCPP:
		switch format {
		case "gguf":
			return Support{
				Target: TargetLlamaCPP, Mode: ModeHotLoad, RequiresFormat: []string{"gguf"},
				Evidence: "llama.cpp server loads a GGUF LoRA adapter with --lora next to the base model",
				Command:  []string{"llama-server", "--model", "<base>", "--lora", "<adapter>"},
				Notes:    []string{"Add host, port, context, and slot flags from the serving owner's policy."},
			}
		case "safetensors":
			return Support{
				Target: TargetLlamaCPP, Mode: ModeMergeRequired, RequiresFormat: []string{"safetensors"},
				Evidence: "llama.cpp loads GGUF LoRA adapters; a safetensors adapter must be converted or merged first",
				Notes: []string{
					"Export the adapter to GGUF with the managed llama.cpp tool, or run a merge recipe and serve the full model.",
					"Planning a safetensors adapter as a llama.cpp model would route to weights the server cannot load.",
				},
			}
		}
	case TargetOllama:
		switch format {
		case "safetensors", "gguf":
			return Support{
				Target: TargetOllama, Mode: ModeDerivedModel, RequiresFormat: []string{"safetensors", "gguf"},
				Evidence: "an Ollama Modelfile ADAPTER line creates a derived model through `ollama create`",
				Command:  []string{"ollama", "create", "<model>", "-f", "<modelfile>"},
				Notes: []string{
					"Ollama does not hot-load adapters into an existing tag; the derived tag is a new model entry.",
					"Keep the base tag and its digest in the review evidence so the derived model is reproducible.",
				},
			}
		}
	case TargetVLLM:
		if format == "safetensors" {
			return Support{
				Target: TargetVLLM, Mode: ModeHotLoad, RequiresFormat: []string{"safetensors"},
				Evidence: "vLLM serves LoRA adapters with --enable-lora and --lora-modules name=path",
				Command:  []string{"vllm", "serve", "<base>", "--enable-lora", "--lora-modules", "<model>=<adapter>"},
				Notes:    []string{"vLLM expects the base model's Hugging Face layout, not a GGUF file."},
			}
		}
	case TargetAIGateway:
		return Support{
			Target: TargetAIGateway, Mode: ModeViaProvider,
			Evidence: "AI Gateway routes to provider roles; it does not load adapter weights",
			Notes: []string{
				"Materialize the adapter in a provider first, then add that provider role to the gateway.",
				"Adding an adapter artifact directly to the gateway catalog would create a route with no loader.",
			},
		}
	case TargetImageTools:
		return Support{
			Target: TargetImageTools, Mode: ModeUnsupported,
			Evidence: "image-tools owns image LoRA/ControlNet adapters, not text PEFT adapters",
			Notes:    []string{"Use `variants adapter-manifest` for an image adapter."},
		}
	}
	return Support{
		Target: target, Mode: ModeUnsupported,
		Evidence: fmt.Sprintf("no compatibility rule for %s adapter format %q", kind, format),
	}
}

// ServingMatrix returns every known target in stable order.
func ServingMatrix(kind Kind, format string) []Support {
	targets := []Target{TargetLlamaCPP, TargetOllama, TargetVLLM, TargetAIGateway, TargetImageTools}
	out := make([]Support, 0, len(targets))
	for _, target := range targets {
		out = append(out, SupportFor(kind, format, target))
	}
	return out
}

// Validate checks one catalog record.
func Validate(adapter Adapter) error {
	if adapter.Schema != Schema {
		return fmt.Errorf("adapter schema must be %q", Schema)
	}
	if !idPattern.MatchString(adapter.ID) {
		return errors.New("adapter id is invalid")
	}
	if !adapter.Kind.Valid() {
		return fmt.Errorf("adapter kind %q is invalid", adapter.Kind)
	}
	if strings.TrimSpace(adapter.BaseModelID) == "" || !digestPattern.MatchString(adapter.BaseDigest) {
		return errors.New("adapter needs a base model id and exact base digest")
	}
	if strings.TrimSpace(adapter.Format) == "" {
		return errors.New("adapter format is required")
	}
	if !strings.EqualFold(adapter.Format, adapter.Artifact.Format) {
		return fmt.Errorf("adapter format %q does not match artifact format %q", adapter.Format, adapter.Artifact.Format)
	}
	if err := modelvariant.ValidateArtifactPin(adapter.Artifact); err != nil {
		return fmt.Errorf("adapter artifact: %w", err)
	}
	if strings.TrimSpace(adapter.Rights.Ref) == "" || !digestPattern.MatchString(adapter.Rights.SHA256) ||
		strings.TrimSpace(adapter.Rights.License) == "" || strings.TrimSpace(adapter.Rights.Classification) == "" {
		return errors.New("adapter rights are incomplete")
	}
	if adapter.Rights.Ref != adapter.Artifact.Rights.Ref || adapter.Rights.SHA256 != adapter.Artifact.Rights.SHA256 {
		return errors.New("adapter rights must be the same receipt as the artifact rights")
	}
	if adapter.Rank < 0 || adapter.Alpha < 0 {
		return errors.New("adapter rank and alpha cannot be negative")
	}
	if !adapter.Ready && strings.TrimSpace(adapter.Pending) == "" {
		return errors.New("a not-ready adapter must explain what is pending")
	}
	if len(adapter.Serving) == 0 {
		return errors.New("adapter has no serving compatibility facts")
	}
	seen := map[Target]bool{}
	for _, support := range adapter.Serving {
		if !support.Target.Valid() {
			return fmt.Errorf("adapter serving target %q is invalid", support.Target)
		}
		if seen[support.Target] {
			return fmt.Errorf("adapter serving target %q is duplicated", support.Target)
		}
		seen[support.Target] = true
		if !support.Mode.Valid() {
			return fmt.Errorf("adapter serving mode %q is invalid", support.Mode)
		}
		if strings.TrimSpace(support.Evidence) == "" {
			return fmt.Errorf("adapter serving target %q has no evidence", support.Target)
		}
	}
	if adapter.CreatedAt.IsZero() {
		return errors.New("adapter created_at is required")
	}
	return nil
}

func baseDigest(plan modelvariant.Plan) string {
	if plan.BaseRuntimeIdentity != nil && plan.BaseRuntimeIdentity.ArtifactSHA != "" {
		return plan.BaseRuntimeIdentity.ArtifactSHA
	}
	if digest := plan.BaseWeightsSHA(); digest != "" {
		return digest
	}
	return plan.PrimaryInputSHA()
}

func hasUsableTarget(serving []Support) bool {
	for _, support := range serving {
		switch support.Mode {
		case ModeHotLoad, ModeDerivedModel:
			return true
		}
	}
	return false
}

func contentDigest(adapter Adapter) string {
	payload := struct {
		Schema        string                   `json:"schema"`
		ID            string                   `json:"id"`
		Name          string                   `json:"name,omitempty"`
		Kind          Kind                     `json:"kind"`
		BaseModelID   string                   `json:"base_model_id"`
		BaseDigest    string                   `json:"base_digest"`
		Architecture  string                   `json:"architecture,omitempty"`
		TargetModules []string                 `json:"target_modules"`
		Rank          int                      `json:"rank"`
		Alpha         int                      `json:"alpha"`
		Format        string                   `json:"format"`
		Serving       []Support                `json:"serving"`
		Artifact      modelvariant.ArtifactPin `json:"artifact"`
		Rights        modelvariant.RightsPin   `json:"rights"`
		JobID         string                   `json:"job_id"`
		VariantID     string                   `json:"variant_id"`
		Ready         bool                     `json:"ready"`
		Pending       string                   `json:"pending,omitempty"`
		Provenance    modelvariant.Provenance  `json:"provenance"`
	}{
		Schema: adapter.Schema, ID: adapter.ID, Name: adapter.Name, Kind: adapter.Kind,
		BaseModelID: adapter.BaseModelID, BaseDigest: adapter.BaseDigest, Architecture: adapter.Architecture,
		TargetModules: adapter.TargetModules, Rank: adapter.Rank, Alpha: adapter.Alpha, Format: adapter.Format,
		Serving: adapter.Serving, Artifact: adapter.Artifact, Rights: adapter.Rights,
		JobID: adapter.JobID, VariantID: adapter.VariantID, Ready: adapter.Ready,
		Pending: adapter.Pending, Provenance: adapter.Provenance,
	}
	body, err := modelvariant.MarshalCanonical(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func verifyArtifact(artifact modelvariant.ArtifactPin) error {
	for _, pin := range artifact.Files {
		info, err := os.Lstat(pin.Path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("artifact file %s is not a regular non-symlink file", pin.Path)
		}
		if info.Size() != pin.Bytes {
			return fmt.Errorf("artifact file %s is %d bytes, expected %d", pin.Path, info.Size(), pin.Bytes)
		}
		file, err := os.Open(pin.Path)
		if err != nil {
			return err
		}
		hasher := sha256.New()
		if _, err := io.Copy(hasher, file); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		if got := hex.EncodeToString(hasher.Sum(nil)); got != pin.SHA256 {
			return fmt.Errorf("artifact file %s digest mismatch (got %s)", pin.Path, got)
		}
	}
	return nil
}
