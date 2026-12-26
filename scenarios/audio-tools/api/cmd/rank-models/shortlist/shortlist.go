package shortlist

import (
	. "audio-tools/internal/catalog"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// ShortlistPolicyVersion identifies the ordering and gate semantics in a receipt.
const ShortlistPolicyVersion = "public-evidence-v12"

// ShortlistWorkload binds benchmark evidence to a serving workload.
type ShortlistWorkload string

const (
	WorkloadNativeStreaming ShortlistWorkload = "native-streaming"
	WorkloadReadAloud       ShortlistWorkload = "read-aloud"
	WorkloadOfflineBatch    ShortlistWorkload = "offline-batch"
)

// Comparison identifies one comparable benchmark group. Metric values are
// nonnegative integers in the declared unit, with lower values preferred.
type Comparison struct {
	Workload       ShortlistWorkload `json:"workload,omitempty"`
	Suite          string            `json:"suite"`
	Track          string            `json:"track"`
	DatasetVersion string            `json:"dataset_version"`
	ScorerVersion  string            `json:"scorer_version"`
	MetricUnit     string            `json:"metric_unit"`
}

func (c Comparison) complete() bool {
	return c.Suite != "" && c.Track != "" && c.DatasetVersion != "" &&
		c.ScorerVersion != "" && c.MetricUnit != ""
}

// ShortlistEvidence binds a public result to a catalog model and a target
// artifact. A variant or backend transfer requires separate evidence and may
// leave the quality bound unknown.
type ShortlistEvidence struct {
	ModelID           string     `json:"model_id"`
	Comparison        Comparison `json:"comparison"`
	ResultsURL        string     `json:"results_url"`
	ResultsRevision   string     `json:"results_revision"`
	EvaluatedVariant  string     `json:"evaluated_variant"`
	ArtifactDigest    string     `json:"artifact_digest"`
	RuntimeDigest     string     `json:"runtime_digest,omitempty"`
	CompositionDigest string     `json:"composition_digest,omitempty"`
	// GuardCosts carries secondary lower-is-better quality observations from the
	// same comparison group. Requested guards must be present to rank.
	GuardCosts       map[string]uint64 `json:"guard_costs,omitempty"`
	UpperQualityCost *uint64           `json:"upper_quality_cost"`
	PeakDiskBytes    uint64            `json:"peak_disk_bytes"`
}

const (
	DiskScopeRequiredData   = "required-data"
	DiskScopeFreshInstall   = "fresh-install"
	DiskScopePublishedGraph = "published-graph"
)

type ShortlistRequest struct {
	DiskScope              string              `json:"disk_scope,omitempty"`
	Capability             Capability          `json:"capability"`
	Language               string              `json:"language"`
	Platform               Platform            `json:"platform"`
	Comparison             Comparison          `json:"comparison"`
	QualityGuardCeilings   map[string]uint64   `json:"quality_guard_ceilings,omitempty"`
	MaxQualityCost         *uint64             `json:"max_quality_cost"`
	DiskBudgetBytes        uint64              `json:"disk_budget_bytes"`
	RequireRuntimeIdentity bool                `json:"require_runtime_identity,omitempty"`
	Evidence               []ShortlistEvidence `json:"evidence"`
}

// ArtifactFacts describes the selected resource owner target.
type ArtifactFacts struct {
	SHA256                    string
	RuntimeSHA256             string
	MinimumPeakDiskBytes      uint64
	RequiredDataPeakDiskBytes uint64
	FreshInstallPeakDiskBytes uint64
	FreshInstallIssue         string
	NativeStreaming           bool
	OfflineBatch              bool
}

type ShortlistEntry struct {
	ArtifactVerified          bool               `json:"-"`
	ModelID                   string             `json:"model_id"`
	Rank                      int                `json:"rank,omitempty"`
	Reason                    string             `json:"reason,omitempty"`
	PublishedGraphBytes       uint64             `json:"published_graph_bytes,omitempty"`
	Evidence                  *ShortlistEvidence `json:"evidence,omitempty"`
	OwnerRuntimeSHA256        string             `json:"owner_runtime_sha256,omitempty"`
	OwnerMinimumPeakDiskBytes uint64             `json:"owner_minimum_peak_disk_bytes,omitempty"`
	DiskScopeDetail           string             `json:"disk_scope_detail,omitempty"`
	EffectivePeakDiskBytes    uint64             `json:"effective_peak_disk_bytes,omitempty"`
}

// Shortlist produces a research order. This order carries no admission,
// default eligibility, or promotion authority.
func Rank(c *ModelCatalog, req ShortlistRequest, resolve func(Model, Platform) (ArtifactFacts, error)) ([]ShortlistEntry, error) {
	published := req.DiskScope == DiskScopePublishedGraph
	if resolve == nil && !published {
		return nil, fmt.Errorf("shortlist requires an owner artifact identity resolver")
	}
	if _, ok := CapabilityOrder(req.Capability); !ok {
		return nil, fmt.Errorf("unknown capability %q", req.Capability)
	}
	if !req.Comparison.complete() || req.Language == "" || req.MaxQualityCost == nil || req.DiskBudgetBytes == 0 {
		return nil, fmt.Errorf("shortlist requires a comparison group, language, and quality and disk ceilings")
	}
	if published {
		if req.RequireRuntimeIdentity || req.Comparison.Workload == WorkloadNativeStreaming {
			return nil, fmt.Errorf("published-graph discovery cannot require a serving runtime or native streaming")
		}
	} else if req.Platform.OS == "" || req.Platform.Arch == "" || req.Platform.RAMGB <= 0 ||
		(req.Platform.Accelerated && req.Platform.FreeVRAMGB <= 0) {
		return nil, fmt.Errorf("shortlist requires a bounded platform for managed artifacts")
	}
	if req.DiskScope != "" && req.DiskScope != DiskScopeRequiredData && req.DiskScope != DiskScopeFreshInstall && !published {
		return nil, fmt.Errorf("unknown shortlist disk scope %q", req.DiskScope)
	}
	switch req.Comparison.Workload {
	case "": // Unscoped research evidence remains replayable.
	case WorkloadNativeStreaming, WorkloadOfflineBatch:
		if req.Capability != CapabilitySTT {
			return nil, fmt.Errorf("%s workload requires STT capability", req.Comparison.Workload)
		}
	case WorkloadReadAloud:
		if req.Capability != CapabilityTTS {
			return nil, fmt.Errorf("read-aloud workload requires TTS capability")
		}
	default:
		return nil, fmt.Errorf("unknown shortlist workload %q", req.Comparison.Workload)
	}
	byID := make(map[string]*ShortlistEvidence, len(req.Evidence))
	for i := range req.Evidence {
		e := &req.Evidence[i]
		model, known := c.ByID(e.ModelID)
		if !known || model.Capability != req.Capability || byID[e.ModelID] != nil {
			return nil, fmt.Errorf("unknown, out-of-role, or duplicate evidence model %q", e.ModelID)
		}
		byID[e.ModelID] = e
	}

	var ranked, excluded []ShortlistEntry
	for _, model := range c.SortedForDisplay() {
		if model.Capability != req.Capability {
			continue
		}
		entry := ShortlistEntry{ModelID: model.ID, Evidence: byID[model.ID]}
		entry.Reason = shortlistExclusion(model, entry.Evidence, req)
		if entry.Reason == "" {
			if published {
				entry.Reason = entry.checkPublishedArtifact(model.Source.Published, req)
			} else {
				facts, err := resolve(model, req.Platform)
				entry.Reason = entry.checkArtifact(facts, err, req)
			}
		}
		if entry.Reason == "" {
			ranked = append(ranked, entry)
		} else {
			excluded = append(excluded, entry)
		}
	}
	slices.SortFunc(ranked, func(a, b ShortlistEntry) int {
		return cmp.Or(cmp.Compare(*a.Evidence.UpperQualityCost, *b.Evidence.UpperQualityCost),
			cmp.Compare(a.EffectivePeakDiskBytes, b.EffectivePeakDiskBytes),
			cmp.Compare(a.ModelID, b.ModelID))
	})
	for i := range ranked {
		ranked[i].Rank = i + 1
	}
	return append(ranked, excluded...), nil
}

func shortlistExclusion(model Model, e *ShortlistEvidence, req ShortlistRequest) string {
	switch {
	case req.DiskScope == DiskScopePublishedGraph && model.Source.Published == nil:
		return "no pinned published graph"
	case req.DiskScope != DiskScopePublishedGraph && (model.Readiness == ReadinessWatch || model.Artifact == nil):
		return "local catalog artifact unavailable"
	case model.Commercial != CommercialYes:
		return "commercial eligibility unresolved or denied"
	case !model.Speaks(req.Language):
		return "language outside catalog coverage"
	case req.DiskScope != DiskScopePublishedGraph && (len(model.Hardware.OSArch) == 0 || !model.RunnableOn(req.Platform)):
		return "target platform compatibility unresolved or unsupported"
	case e == nil:
		return "no submitted benchmark evidence"
	case e.Comparison != req.Comparison:
		return "benchmark group differs from the requested comparison"
	case e.ResultsURL == "" || e.ResultsRevision == "" || e.EvaluatedVariant == "" || e.ArtifactDigest == "":
		return "benchmark provenance or artifact identity missing"
	case !validShortlistDigest(e.ArtifactDigest):
		return "artifact identity is not a canonical SHA-256"
	case req.DiskScope != DiskScopePublishedGraph && model.BatchAdapterID == "sherpa-offline-pcm" &&
		e.CompositionDigest != model.RuntimeCompositionSHA256:
		return "evidence composition differs from the catalog offline decoder profile"
	case req.DiskScope != DiskScopePublishedGraph && model.BatchAdapterID != "sherpa-offline-pcm" &&
		model.RuntimeCompositionSHA256 != "" && e.ArtifactDigest != model.RuntimeCompositionSHA256:
		return "evidence artifact differs from the catalog runtime composition"
	default:
		return ""
	}
}

func (entry *ShortlistEntry) checkPublishedArtifact(published *PublishedArtifact, req ShortlistRequest) string {
	if entry.Evidence.ArtifactDigest != published.SHA256 {
		return "evidence artifact differs from the published graph"
	}
	if entry.Evidence.RuntimeDigest != "" || entry.Evidence.CompositionDigest != "" || entry.Evidence.PeakDiskBytes != 0 {
		return "published graph scope requires evidence without managed runtime or staging assertions"
	}
	entry.PublishedGraphBytes = published.Bytes
	return entry.checkNumeric(published.Bytes, 0, req)
}

func (entry *ShortlistEntry) checkArtifact(facts ArtifactFacts, err error, req ShortlistRequest) string {
	e := entry.Evidence
	switch {
	case err != nil:
		return "owner artifact identity unavailable: " + err.Error()
	case req.Comparison.Workload == WorkloadNativeStreaming && !facts.NativeStreaming:
		return "catalog artifact has no native streaming engine"
	case req.Comparison.Workload == WorkloadOfflineBatch && !facts.OfflineBatch:
		return "catalog artifact has no offline batch route"
	case facts.SHA256 != e.ArtifactDigest:
		return "evidence artifact differs from the owner acquisition target"
	}
	entry.OwnerRuntimeSHA256 = facts.RuntimeSHA256
	if req.DiskScope == DiskScopeFreshInstall {
		entry.DiskScopeDetail = facts.FreshInstallIssue
	}
	switch {
	case req.RequireRuntimeIdentity && e.RuntimeDigest == "":
		return "benchmark runtime identity missing"
	case e.RuntimeDigest != "" && !validShortlistDigest(e.RuntimeDigest):
		return "benchmark runtime identity is not a canonical SHA-256"
	case e.RuntimeDigest != "" && facts.RuntimeSHA256 == "":
		return "target runtime identity unresolved"
	case e.RuntimeDigest != "" && e.RuntimeDigest != facts.RuntimeSHA256:
		return "benchmark runtime differs from the owner runtime target"
	}
	ownerPeak := facts.MinimumPeakDiskBytes
	switch req.DiskScope {
	case DiskScopeRequiredData:
		ownerPeak = facts.RequiredDataPeakDiskBytes
		if ownerPeak == 0 {
			return "required data staging bound unresolved"
		}
	case DiskScopeFreshInstall:
		ownerPeak = facts.FreshInstallPeakDiskBytes
		if ownerPeak == 0 {
			return "fresh install staging bound unresolved"
		}
	}
	entry.OwnerMinimumPeakDiskBytes = ownerPeak
	return entry.checkNumeric(ownerPeak, e.PeakDiskBytes, req)
}

func (entry *ShortlistEntry) checkNumeric(floor, submitted uint64, req ShortlistRequest) string {
	e := entry.Evidence
	entry.ArtifactVerified = true
	guards := make([]string, 0, len(req.QualityGuardCeilings))
	for metric := range req.QualityGuardCeilings {
		guards = append(guards, metric)
	}
	slices.Sort(guards)
	for _, metric := range guards {
		cost, ok := e.GuardCosts[metric]
		if !ok {
			return fmt.Sprintf("required quality guard %q has no evidence", metric)
		}
		if cost > req.QualityGuardCeilings[metric] {
			return fmt.Sprintf("quality guard %q ceiling exceeded", metric)
		}
	}
	entry.EffectivePeakDiskBytes = max(submitted, floor)
	switch {
	case e.UpperQualityCost == nil:
		return "quality bound unknown"
	case entry.EffectivePeakDiskBytes == 0:
		return "peak disk unknown"
	case *e.UpperQualityCost > *req.MaxQualityCost:
		return "quality ceiling exceeded"
	case entry.EffectivePeakDiskBytes > req.DiskBudgetBytes:
		return "disk budget exceeded"
	default:
		return ""
	}
}

func validShortlistDigest(digest string) bool {
	if len(digest) != sha256.Size*2 || digest != strings.ToLower(digest) {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}
