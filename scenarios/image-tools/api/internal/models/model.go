package models

import (
	"encoding/json"
	"slices"
	"strings"

	"image-tools/internal/capability"
	"image-tools/internal/fetch"
)

// Tier ranks a model's quality/cost class. Lower tiers are the CPU-capable,
// commercial-clean defaults that ship enabled; "quality" tiers are heavier and
// seed disabled (opt-in).
type Tier string

const (
	TierDefault        Tier = "default"
	TierDefaultVariant Tier = "default-variant"
	TierQuality        Tier = "quality"
	TierNiceToHave     Tier = "nice-to-have"
)

func (t Tier) valid() bool {
	switch t {
	case TierDefault, TierDefaultVariant, TierQuality, TierNiceToHave:
		return true
	default:
		return false
	}
}

// rank orders tiers for selection. Higher is "better output" when the host can
// run it. Defaults sit above nice-to-have but below quality.
func (t Tier) rank() int {
	switch t {
	case TierQuality:
		return 3
	case TierDefaultVariant:
		return 2
	case TierDefault:
		return 1
	default: // nice-to-have / unknown
		return 0
	}
}

// CommercialUse classifies the model's commercial-use license posture.
type CommercialUse string

const (
	CommercialUseYes         CommercialUse = "yes"
	CommercialUseNo          CommercialUse = "no"
	CommercialUseConditional CommercialUse = "conditional"
)

func (c CommercialUse) valid() bool {
	switch c {
	case CommercialUseYes, CommercialUseNo, CommercialUseConditional:
		return true
	default:
		return false
	}
}

// Valid reports whether c is a known commercial-use enum member. Exported so the
// sibling adapter catalog (internal/adapters), which reuses CapabilityLabels, can
// validate its seed against this SSOT without duplicating the enum.
func (c CommercialUse) Valid() bool { return c.valid() }

// Hardware captures a model's host requirements. MinVRAMGB == 0 means "no
// dedicated VRAM required" (a CPU-capable tier), not "unknown".
type Hardware struct {
	CPUCapable  bool `json:"cpu_capable"`
	GPURequired bool `json:"gpu_required"`
	MinVRAMGB   int  `json:"min_vram_gb"`
	// ResidentVRAMGB is the VRAM a run needs to keep every stage GPU-resident
	// instead of streaming weights from host RAM. It is a preference above
	// MinVRAMGB (the streamed floor), never a requirement: admission asks for it
	// first, which lets the capacity broker reclaim idle resident models, and
	// falls back to the floor when it is not granted. Zero means the model has
	// no faster placement to ask for.
	ResidentVRAMGB int      `json:"resident_vram_gb,omitempty"`
	MinRAMGB       int      `json:"min_ram_gb"`
	OSArch         []string `json:"os_arch"`
	SpeedNote      string   `json:"speed_note"`
}

// IO describes native input/output dimensions and constraints.
type IO struct {
	NativeResolution string `json:"native_resolution"`
	NativeScale      string `json:"native_scale"`
	Notes            string `json:"notes"`
}

// CapabilityLabels carries the safety/license metadata surfaced to operators.
type CapabilityLabels struct {
	NSFWCapable        bool          `json:"nsfw_capable"`
	License            string        `json:"license"`
	CommercialUse      CommercialUse `json:"commercial_use"`
	CommercialUseNotes string        `json:"commercial_use_notes"`
	BaseModelLineage   string        `json:"base_model_lineage"`
	KnownRisks         string        `json:"known_risks"`
	// ExplicitUseOnly keeps an entry out of automatic selection: it runs only when a
	// caller names it (--model, a pinned per-operation default, a role). It is how an
	// uncensored or otherwise opt-in model stays installed and enabled without ever
	// being picked for an ordinary request that did not ask for it.
	ExplicitUseOnly bool `json:"explicit_use_only,omitempty"`
	// Provenance records how the entry entered the catalog. Empty for seed models;
	// ProvenanceUserImported for entries added via the guided import flow (plan
	// capability D). The safety tier gate consults it: a user-imported entry with
	// an unverified license is refused on the public/BYOK serving tier unless the
	// operator attested commercial rights (decision D4).
	Provenance string `json:"provenance,omitempty"`
}

// ProvenanceUserImported marks a catalog entry added via the guided model-import
// flow (not part of the license-verified seed). See CapabilityLabels.Provenance.
const ProvenanceUserImported = "user-imported"

type Checksum = fetch.Checksum

// The downloadable-weight vocabulary (ArtifactKind + Asset) lives in the shared
// internal/fetch spine so the model and adapter catalogs describe their artifacts
// with one type. The model catalog re-exports them under their historical names
// so the seed schema (registry.seed.json) and every consumer are unchanged.
type (
	// ArtifactKind classifies a downloadable weight artifact so the installer can
	// validate the bytes it fetched are actually that kind of file. See fetch.
	ArtifactKind = fetch.ArtifactKind
	// Asset is one downloadable artifact a model needs on disk. See fetch.Asset.
	Asset = fetch.Asset
)

const (
	// ArtifactGeneric applies the page/size guards but no format-specific magic.
	ArtifactGeneric = fetch.ArtifactGeneric
	// ArtifactONNX is an ONNX model (protobuf; starts with the ir_version tag).
	ArtifactONNX = fetch.ArtifactONNX
	// ArtifactGGUF is a llama.cpp/stable-diffusion.cpp GGUF weight.
	ArtifactGGUF = fetch.ArtifactGGUF
	// ArtifactSafetensors is a safetensors weight file.
	ArtifactSafetensors = fetch.ArtifactSafetensors
	// ArtifactNCNNParam / ArtifactNCNNBin are the ncnn model pair (realesrgan).
	ArtifactNCNNParam = fetch.ArtifactNCNNParam
	ArtifactNCNNBin   = fetch.ArtifactNCNNBin
	// ArtifactBinary is a standalone executable artifact.
	ArtifactBinary = fetch.ArtifactBinary
)

// Box orders a gateway vision model can declare.
const (
	BoxOrderXYXY = "xyxy"
	BoxOrderYXYX = "yxyx"
)

// VisionOperations are the operations a general vision model can serve through
// the gateway: each is a question asked of the image in words and answered in
// text that the provider parses into the operation's output contract.
var VisionOperations = capability.OperationsForBackend(capability.EngineAI, BackendGatewayVision)

// IsVisionOperation reports whether op is one a gateway vision model serves.
func IsVisionOperation(op string) bool {
	return slices.Contains(VisionOperations, op)
}

// GatewayServed reports whether this model's vision operations run through an AI
// Gateway role rather than weights image-tools manages: a local vision model the
// gateway reaches through Ollama (backend gateway-vision) or a hosted one (the
// openrouter backend with a gateway role).
func (m Model) GatewayServed() bool {
	return m.Backend == BackendGatewayVision || (m.Backend == BackendOpenRouter && strings.TrimSpace(m.Runtime.GatewayRole) != "")
}

// RepoSource is a HuggingFace-style multi-file model repository — the install
// shape diffusers models use. It is the shared fetch.RepoSpec, re-exported under
// the catalog's historical name so the seed schema is unchanged.
type RepoSource = fetch.RepoSpec

type Source = fetch.Source

// HasFetchStrategy reports whether a weight-backed model declares a concrete,
// auto-resolvable install source (direct assets, a pinned repo snapshot, or a
// local path). A model with none is installable only if it is honestly marked
// Manual; otherwise its download_url is a documentation page the installer must
// never fetch. Weightless models (builtin/computed/library) need no strategy.
func (m Model) HasFetchStrategy() bool {
	if !m.RequiresWeights() {
		return true
	}
	if strings.TrimSpace(m.Source.LocalPath) != "" || m.Source.HasRepo() || len(m.Source.Assets) > 0 {
		return true
	}
	return false
}

// Model is one registry entry: a concrete model/library backing one or more
// operations.
type Model struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	Operations       []string         `json:"operations"`
	DefaultFor       []string         `json:"default_for"`
	Architecture     Architecture     `json:"architecture,omitempty"`
	Tier             Tier             `json:"tier"`
	Backend          string           `json:"backend"`
	AltBackends      []string         `json:"alt_backends"`
	RequiresComfyUI  bool             `json:"requires_comfyui"`
	SizeMBApprox     int              `json:"size_mb_approx"`
	QuantVariants    []string         `json:"quant_variants"`
	Hardware         Hardware         `json:"hardware"`
	IO               IO               `json:"io"`
	CapabilityLabels CapabilityLabels `json:"capability_labels"`
	Source           Source           `json:"source"`
	// Rights carries the source-backed shared evaluator record. RawMessage keeps
	// unknown rights facts intact until the scenario can depend on the shared
	// evaluator package; selection must fail closed when this record is absent.
	Rights json.RawMessage `json:"rights"`
	// BuildProfile is a closed, built-in derivation recipe for an artifact that
	// the installer can deterministically build from pinned Source.Assets. It is
	// not a general-purpose command runner.
	BuildProfile *BuildProfile `json:"build_profile,omitempty"`
	Runtime      Runtime       `json:"runtime"`
	Enabled      bool          `json:"enabled"`
	// Disabled is the visible reason a seeded row is off. The seed requires it on
	// every enabled=false row and forbids it on enabled rows.
	Disabled *DisabledReason `json:"disabled,omitempty"`
}

// BuildProfile describes one reviewed model-export shape. Its values are
// validated against the single supported LaMa profile in validateModel.
type BuildProfile struct {
	Kind             string `json:"kind"`
	SourceAsset      string `json:"source_asset"`
	SourceSHA256     string `json:"source_sha256"`
	CheckpointAsset  string `json:"checkpoint_asset"`
	CheckpointSHA256 string `json:"checkpoint_sha256"`
	Resolution       int    `json:"resolution"`
	Opset            int    `json:"opset"`
	OutputFilename   string `json:"output_filename"`
	OutputSHA256     string `json:"output_sha256,omitempty"`
}

// BackendBuiltin is the backend name for deterministic, in-process models that
// ship in the binary and need no downloaded weights (e.g. the naturalize detail
// compositor). The ai package registers an always-available builtin provider
// under this name, and such models are always "installed" (RequiresWeights is
// false) so the install/provisioning flow skips them.
const BackendBuiltin = "builtin"

const (
	BackendComputed  = "computed"
	BackendLibraryGo = "library-go"
	// BackendDiffusers is the python diffusers sidecar backend. edit_instruct
	// models on this backend run through the generic _diffusers runner and so
	// must declare a registered, runnable runtime family (DoctorCatalog enforces).
	BackendDiffusers = "diffusers"
	// BackendOpenRouter is the BYOK cloud backend: image generation/editing
	// served by OpenRouter image-capable models. It holds no local weights (the
	// model lives on the provider), so it is always "installed"; runnability is
	// gated instead by the cloud provider's Available() (a usable API key).
	BackendOpenRouter = "openrouter"
	// BackendGatewayVision is a general vision-language model served locally by
	// AI Gateway (Ollama behind a gateway role). The weights belong to the
	// gateway's Ollama resource, not to image-tools managed acquisition, so the
	// row is always "installed"; runnability is gated by the gateway being
	// reachable and the role resolving to a model.
	BackendGatewayVision = "gateway-vision"
	// BackendMaskFill is the standalone builtin object-removal provider: a
	// deterministic membrane fill that is always available, so object-removal
	// works on a host with no iopaint. Ranked below iopaint for quality.
	BackendMaskFill = "mask-fill"
	// BackendTesseract is the Tesseract OCR command line.
	BackendTesseract = "tesseract"
)

// RequiresWeights reports whether a model needs downloaded artifacts on disk to
// run. In-process deterministic/Go-library models and the BYOK cloud backend
// have no local weights and are always considered installed; everything else
// must be fetched + artifact-validated by the Installer before an AI op will
// launch.
func (m Model) RequiresWeights() bool {
	switch m.Backend {
	case BackendBuiltin, BackendComputed, BackendLibraryGo, BackendOpenRouter, BackendGatewayVision, BackendMaskFill:
		return false
	default:
		return true
	}
}

// WeightlessInstallRecord is the install state of a model that downloads no
// weights (remote, builtin, computed and pure-Go providers): there is nothing to
// install, so it is installed from the start. The installer's install/lifecycle
// path and the wire list/get views all read this one rule, so `models list`
// cannot report not-installed for a model `models install` calls already
// installed.
func WeightlessInstallRecord(m Model) (InstallRecord, bool) {
	if m.RequiresWeights() {
		return InstallRecord{}, false
	}
	return InstallRecord{ID: m.ID, Installed: true}, true
}

// ServesOperation reports whether this model can run the given operation today:
// natively (declared) OR through a PROVEN derived technique of its architecture.
// A derived op whose technique is not yet Ready is intentionally NOT served (it
// is surfaced honestly elsewhere as derived_pipeline_unproven, never silently
// run). This is the literal-array gate's replacement — capability is now a
// derivation over the architecture table, not a hand-list.
func (m Model) ServesOperation(op string) bool {
	for _, eo := range m.EffectiveOps() {
		if eo.Op == op && eo.Offerable() {
			return true
		}
	}
	return false
}

// IsDefaultFor reports whether this model is the seeded default for op.
func (m Model) IsDefaultFor(op string) bool {
	return slices.Contains(m.DefaultFor, op)
}
