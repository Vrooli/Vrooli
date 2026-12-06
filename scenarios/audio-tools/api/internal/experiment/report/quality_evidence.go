//go:build audio_lab

package report

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"audio-tools/internal/acceptance"
	intcorpus "audio-tools/internal/corpus"
	inteval "audio-tools/internal/eval"
	intexp "audio-tools/internal/experiment"
	"audio-tools/internal/modelcatalog"
	trustfloor "audio-tools/internal/qualification"
)

// An empty accent is the aggregate condition, before the required subgroups.
var qualityAccents = trustfloor.CorpusQualityAccents()

type qualityCounts struct{ edits, words int }

type qualityGroup struct {
	condition intcorpus.QualityCondition
	accent    string
}

// QualityEvidenceForReport turns a completed report into one persisted
// transcript-free quality receipt per provider cell. expectedClipIDs is the
// recipe's selected corpus input set, before evaluation. Keeping it separate
// from measured rows lets the receipt fail closed when a report silently omits
// a requested clip; measured rows alone cannot establish their own denominator.
func QualityEvidenceForReport(clips []intcorpus.Clip, report inteval.EvalReport, build string, expectedClipIDs []string) []intexp.QualificationEvidence {
	cohortClips, missingMetadata := selectedCohortClips(clips, expectedClipIDs)
	cohort := intcorpus.AssessQualityCohort(cohortClips, acceptance.Cohort)
	out := make([]intexp.QualificationEvidence, 0, len(report.PerStrategy))
	for _, cell := range report.PerStrategy {
		passed, metrics, reasons := assessQualityCell(cohortClips, missingMetadata, expectedClipIDs, cell, report.QualityMeasured, cohort, build)
		capability := "unknown"
		canonicalModelID := cell.ModelID
		if model, ok := modelcatalog.Default().ByEngineModelID(cell.EngineID, cell.ModelID); !ok {
			passed = false
			reasons = append(reasons, "model id is not declared in the model catalog")
		} else {
			canonicalModelID = model.ID
			capability = string(model.Capability)
			if model.Capability != modelcatalog.CapabilitySTT {
				passed = false
				reasons = append(reasons, "corpus quality receipt requires an STT model")
			}
		}
		// Explicit provider-cell reports use an internal CellID to keep
		// otherwise-colliding rows distinct. The acceptance envelope, however,
		// joins on the canonical strategy declared by the cell. Do not leak the
		// internal lane-qualified identifier into the cross-run receipt key.
		strategy := string(cell.Strategy)
		if strings.TrimSpace(string(cell.BaseStrategy)) != "" {
			strategy = string(cell.BaseStrategy)
		}
		claims := map[string]any{
			"corpus-quality": map[string]any{
				"in_band":                  passed,
				"negative_controls_passed": passed,
			},
		}
		machine, err := acceptance.MachineJSONForCell(build, qualityDeviceProfile(cell.ReplayLane), acceptance.Cohort, acceptance.Policy, cell.EngineID, canonicalModelID, capability, strategy, claims)
		if err != nil {
			machine, _ = json.Marshal(map[string]any{
				"target_revision": acceptance.TargetRevision,
				"method":          acceptance.Method,
				"receipt_error":   err.Error(),
				"acceptance":      claims,
			})
			passed = false
			reasons = append(reasons, err.Error())
		}
		payload := map[string]any{
			"schema_version": trustfloor.CorpusQualityMeasurementSchema,
			"metrics":        metrics,
			"provider_cell": map[string]string{
				"engine_id": cell.EngineID, "model_id": canonicalModelID, "capability": capability,
				"strategy": strategy, "policy_profile": cell.PolicyProfile,
			},
			"corpus": map[string]any{
				"revision": cohort.Revision, "eligible": cohort.Eligible,
				"clip_count": cohort.ClipCount, "reference_words": cohort.ReferenceWords,
				"speaker_count": cohort.SpeakerCount, "clean_count": cohort.CleanCount,
				"noisy_20db_count": cohort.Noisy20dBCount, "noisy_10db_count": cohort.Noisy10dBCount,
			},
			"passed": passed, "reasons": reasons,
		}
		// Preserve the metrics alongside the exact target-aware envelope so the
		// receipt remains auditable without retaining transcript text.
		var envelope map[string]any
		if json.Unmarshal(machine, &envelope) == nil {
			envelope[trustfloor.CorpusQualityMeasurementField] = payload
			machine, _ = json.Marshal(envelope)
		}
		out = append(out, intexp.QualificationEvidence{
			EngineID: cell.EngineID, ModelID: canonicalModelID, Strategy: strategy,
			PolicyProfile: cell.PolicyProfile, Kind: trustfloor.QualificationCorpusQuality, Passed: passed,
			Notes:       "server-owned held-out corpus quality qualification; pass requires provenance, cohort coverage, and subgroup WER thresholds",
			MachineJSON: machine,
		})
	}
	return out
}

func selectedCohortClips(clips []intcorpus.Clip, expectedIDs []string) ([]intcorpus.Clip, []string) {
	byID := make(map[string]intcorpus.Clip, len(clips))
	for _, clip := range clips {
		byID[clip.ID] = clip
	}
	out := make([]intcorpus.Clip, 0, len(expectedIDs))
	missing := make([]string, 0)
	seen := make(map[string]struct{}, len(expectedIDs))
	for _, id := range expectedIDs {
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		clip, ok := byID[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		out = append(out, clip)
	}
	return out, missing
}

func assessQualityCell(clips []intcorpus.Clip, missingMetadata, expectedIDs []string, cell inteval.StrategyReport, measured bool, cohort intcorpus.QualityCohortReport, build string) (bool, []trustfloor.CorpusQualityMetric, []string) {
	reasons := append([]string(nil), cohort.Reasons...)
	for _, id := range missingMetadata {
		reasons = append(reasons, fmt.Sprintf("selected corpus clip %q is missing provenance metadata", id))
	}
	reasons = qualityCellPrerequisiteReasons(reasons, cell, measured, build)
	if reason := cell.IncompleteReason(); reason != "" {
		return false, nil, append(reasons, reason)
	}
	byID := make(map[string]intcorpus.Clip, len(clips))
	for _, clip := range clips {
		byID[clip.ID] = clip
	}
	seen := make(map[string]bool, len(cell.PerClip))
	groups := map[qualityGroup]qualityCounts{}
	for _, clip := range cell.PerClip {
		meta, ok := byID[clip.ClipID]
		if !ok {
			reasons = append(reasons, fmt.Sprintf("report contains unknown clip %q", clip.ClipID))
			continue
		}
		if seen[clip.ClipID] {
			reasons = append(reasons, fmt.Sprintf("report contains duplicate clip %q", clip.ClipID))
			continue
		}
		seen[clip.ClipID] = true
		condition := meta.QualityCondition()
		accent := qualityAccent(meta)
		keys := []qualityGroup{{condition: condition}, {condition, accent}}
		if accent == "" {
			reasons = append(reasons, fmt.Sprintf("clip %q has no recognized accent group", meta.ID))
			keys = keys[:1]
		}
		for _, key := range keys {
			g := groups[key]
			g.edits += clip.WER.EditCounts.Total()
			g.words += clip.WER.RefWords
			groups[key] = g
		}
	}
	expected := make(map[string]struct{}, len(expectedIDs))
	for _, id := range expectedIDs {
		expected[id] = struct{}{}
		if !seen[id] {
			reasons = append(reasons, fmt.Sprintf("report omits selected corpus clip %q", id))
		}
	}
	for id := range seen {
		if _, ok := expected[id]; !ok {
			reasons = append(reasons, fmt.Sprintf("report contains unselected corpus clip %q", id))
		}
	}
	if len(seen) != len(expected) {
		reasons = append(reasons, fmt.Sprintf("report covers %d of %d selected corpus clips", len(seen), len(expected)))
	}
	metrics := make([]trustfloor.CorpusQualityMetric, 0, 12)
	for _, accent := range qualityAccents {
		for _, spec := range []struct {
			condition intcorpus.QualityCondition
			max       float64
		}{{intcorpus.QualityClean, trustfloor.CorpusQualityCleanMaxWER}, {intcorpus.QualityNoisy20dB, trustfloor.CorpusQualityNoisyMaxWER}, {intcorpus.QualityNoisy10dB, trustfloor.CorpusQualityNoisyMaxWER}} {
			group := qualityGroup{spec.condition, accent}
			appendQualityMetric(&metrics, &reasons, group, groups[group], spec.max)
		}
	}
	return len(reasons) == 0, metrics, reasons
}

func appendQualityMetric(metrics *[]trustfloor.CorpusQualityMetric, reasons *[]string, group qualityGroup, counts qualityCounts, max float64) {
	name := string(group.condition)
	if group.accent != "" {
		name = "accent_noise:" + group.accent + ":" + strings.TrimPrefix(name, "noisy_")
	}
	metric := trustfloor.CorpusQualityMetric{Name: name, Condition: string(group.condition), Accent: group.accent, MaxWER: max, RefWords: counts.words, Available: counts.words > 0}
	switch group.condition {
	case intcorpus.QualityNoisy20dB:
		metric.SNRDB = 20
	case intcorpus.QualityNoisy10dB:
		metric.SNRDB = 10
	}
	if !metric.Available {
		*reasons = append(*reasons, "report has no measured "+name+" subgroup")
		*metrics = append(*metrics, metric)
		return
	}
	wer := float64(counts.edits) / float64(counts.words)
	metric.WER = &wer
	*metrics = append(*metrics, metric)
	if wer > max {
		*reasons = append(*reasons, fmt.Sprintf("%s WER %.4f exceeds %.4f", name, wer, max))
	}
}

func qualityAccent(clip intcorpus.Clip) string {
	if clip.AccentGroup != "" {
		if slices.Contains(qualityAccents, clip.AccentGroup) {
			return clip.AccentGroup
		}
		return ""
	}
	accent := ""
	for _, tag := range clip.Tags {
		if !strings.HasPrefix(tag, "accent_") {
			continue
		}
		candidate := strings.TrimPrefix(tag, "accent_")
		if candidate == "" || !slices.Contains(qualityAccents, candidate) {
			return ""
		}
		if accent != "" && accent != candidate {
			return ""
		}
		accent = candidate
	}
	return accent
}

func qualityCellPrerequisiteReasons(reasons []string, cell inteval.StrategyReport, measured bool, build string) []string {
	if !measured {
		reasons = append(reasons, "report did not measure quality")
	}
	if strings.TrimSpace(build) == "" || strings.EqualFold(strings.TrimSpace(build), "unknown") {
		reasons = append(reasons, "server build identity is unavailable")
	}
	if strings.TrimSpace(cell.EngineID) == "" || strings.TrimSpace(cell.ModelID) == "" || strings.TrimSpace(string(cell.Strategy)) == "" {
		reasons = append(reasons, "provider cell identity is incomplete")
	}
	// An omitted safety observation is also ineligible for promotion.
	if !cell.Safety.Passed {
		reasons = append(reasons, "report safety gate failed")
		reasons = append(reasons, cell.Safety.Reasons...)
	}
	return reasons
}

func qualityDeviceProfile(lane string) string {
	if strings.EqualFold(strings.TrimSpace(lane), "realtime") {
		return "D1"
	}
	// Replay lane is not a resource-profile declaration. In particular, a
	// deterministic/batch report does not prove the constrained D2 cell; that
	// profile requires its own owner-backed execution receipt. Keep the
	// provenance explicitly unqualified so a future quality pass cannot be
	// joined as native D2 evidence by inference.
	return "UNQUALIFIED"
}
