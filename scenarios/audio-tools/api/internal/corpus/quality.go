//go:build audio_lab

package corpus

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	RequiredQualityClips         = 60
	RequiredQualityRefWords      = 3000
	RequiredQualitySpeakers      = 6
	RequiredAccentSpeakers       = 2
	RequiredAccentRefWords       = 500
	RequiredAccentConditionClips = 20
	RequiredCleanClips           = RequiredQualityClips
	RequiredNoisy20dBClips       = RequiredQualityClips
	RequiredNoisy10dBClips       = RequiredQualityClips
	RequiredQualityCorpusSplit   = SplitHeldOut
)

var requiredQualityAccents = []string{"uk", "us", "south_african"}

type QualityCondition string

const (
	QualityClean     QualityCondition = "clean"
	QualityNoisy20dB QualityCondition = "noisy_20db"
	QualityNoisy10dB QualityCondition = "noisy_10db"
)

// QualityCondition classifies a clip into a qualified condition. The empty
// result means its noise metadata is outside the held-out cohort contract.
func (c Clip) QualityCondition() QualityCondition {
	switch {
	case c.NoiseCondition == NoiseClean:
		return QualityClean
	case c.NoiseCondition == NoiseNoisy && math.Abs(c.SNRDB-20) < 0.01:
		return QualityNoisy20dB
	case c.NoiseCondition == NoiseNoisy && math.Abs(c.SNRDB-10) < 0.01:
		return QualityNoisy10dB
	default:
		return ""
	}
}

// QualityCohortReport is the provenance-only qualification of a corpus
// cohort. It does not grade WER; it proves that a later report is entitled to
// make a clean/noisy held-out quality claim.
type QualityCohortReport struct {
	Eligible        bool
	Revision        string
	ClipCount       int
	ReferenceWords  int
	SpeakerCount    int
	CleanCount      int
	Noisy20dBCount  int
	Noisy10dBCount  int
	LicensedCount   int
	DuplicateHashes int
	Reasons         []string
}

// AssessQualityCohort applies the adopted voice-pilot-en-v1 corpus recipe to
// persisted clip metadata. Missing provenance is a hard failure; callers must
// not turn a partial/local corpus into an acceptance receipt.
func AssessQualityCohort(clips []Clip, revision string) QualityCohortReport {
	report := QualityCohortReport{Revision: strings.TrimSpace(revision)}
	type sourceIdentity struct{ reference, speaker, accent string }
	speakers := map[string]struct{}{}
	accentSpeakers := map[string]map[string]struct{}{}
	accentWords := map[string]int{}
	accentConditionCounts := map[string]map[QualityCondition]int{}
	hashes := map[string]int{}
	conditionsBySource := map[string]map[QualityCondition]int{}
	identityBySource := map[string]sourceIdentity{}
	if report.Revision == "" {
		report.Reasons = append(report.Reasons, "corpus revision is required")
	}
	for _, clip := range clips {
		condition := clip.QualityCondition()
		if clip.SourceID == "" {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no source id", clip.ID))
		} else {
			if conditionsBySource[clip.SourceID] == nil {
				conditionsBySource[clip.SourceID] = map[QualityCondition]int{}
			}
			conditionsBySource[clip.SourceID][condition]++
		}
		if clip.LicenseReference != "" {
			report.LicensedCount++
		}
		if clip.ContentSHA256 != "" {
			hashes[clip.ContentSHA256]++
		}
		if clip.CorpusRevision == "" || clip.CorpusRevision != report.Revision {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has a missing or mismatched corpus revision", clip.ID))
		}
		if clip.ReferenceReview == nil {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no human-reviewed reference", clip.ID))
		} else if err := clip.ReferenceReview.validateQualification(clip); err != nil {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q reference review is invalid: %v", clip.ID, err))
		}
		if clip.Split != RequiredQualityCorpusSplit {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q is not in the held-out split", clip.ID))
		}
		if clip.LicenseReference == "" {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no license reference", clip.ID))
		}
		if clip.SpeakerPseudonym == "" {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no speaker pseudonym", clip.ID))
		}
		if clip.ContentSHA256 == "" {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no content hash", clip.ID))
		}
		accent := strings.ToLower(strings.TrimSpace(clip.AccentGroup))
		if !isRequiredQualityAccent(accent) {
			report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has missing or unsupported accent group %q", clip.ID, clip.AccentGroup))
		}
		if clip.SourceID != "" {
			identity := sourceIdentity{reference: clip.ReferenceText, speaker: clip.SpeakerPseudonym, accent: accent}
			if previous, exists := identityBySource[clip.SourceID]; exists && previous != identity {
				report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("source %q has inconsistent transcript, speaker, or accent metadata across conditions", clip.SourceID))
			} else {
				identityBySource[clip.SourceID] = identity
			}
		}
		if accentConditionCounts[accent] == nil {
			accentConditionCounts[accent] = map[QualityCondition]int{}
		}
		accentConditionCounts[accent][condition]++
		switch condition {
		case QualityClean:
			report.CleanCount++
			report.ClipCount++
			report.ReferenceWords += len(strings.Fields(clip.ReferenceText))
			accentWords[accent] += len(strings.Fields(clip.ReferenceText))
			if accentSpeakers[accent] == nil {
				accentSpeakers[accent] = map[string]struct{}{}
			}
			if clip.SpeakerPseudonym != "" {
				speakers[clip.SpeakerPseudonym] = struct{}{}
				accentSpeakers[accent][clip.SpeakerPseudonym] = struct{}{}
			}
		case QualityNoisy20dB:
			report.Noisy20dBCount++
		case QualityNoisy10dB:
			report.Noisy10dBCount++
		default:
			if clip.NoiseCondition == NoiseNoisy {
				report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has noisy condition without 20 or 10 dB SNR", clip.ID))
			} else {
				report.Reasons = appendUnique(report.Reasons, fmt.Sprintf("clip %q has no clean/noisy condition", clip.ID))
			}
		}
	}
	report.SpeakerCount = len(speakers)
	for _, accent := range requiredQualityAccents {
		if len(accentSpeakers[accent]) < RequiredAccentSpeakers {
			report.Reasons = append(report.Reasons, fmt.Sprintf("accent %q requires at least %d clean speakers, got %d", accent, RequiredAccentSpeakers, len(accentSpeakers[accent])))
		}
		if accentWords[accent] < RequiredAccentRefWords {
			report.Reasons = append(report.Reasons, fmt.Sprintf("accent %q requires at least %d clean reference words, got %d", accent, RequiredAccentRefWords, accentWords[accent]))
		}
		for _, condition := range []QualityCondition{QualityClean, QualityNoisy20dB, QualityNoisy10dB} {
			count := accentConditionCounts[accent][condition]
			if count < RequiredAccentConditionClips {
				report.Reasons = append(report.Reasons, fmt.Sprintf("accent %q condition %q requires at least %d clips, got %d", accent, condition, RequiredAccentConditionClips, count))
			}
		}
	}
	for sourceID, conditions := range conditionsBySource {
		if conditions[QualityClean] != 1 {
			report.Reasons = append(report.Reasons, fmt.Sprintf("source %q requires exactly one clean clip, got %d", sourceID, conditions[QualityClean]))
		}
		if conditions[QualityNoisy20dB] != 1 {
			report.Reasons = append(report.Reasons, fmt.Sprintf("source %q requires exactly one 20 dB noisy clip, got %d", sourceID, conditions[QualityNoisy20dB]))
		}
		if conditions[QualityNoisy10dB] != 1 {
			report.Reasons = append(report.Reasons, fmt.Sprintf("source %q requires exactly one 10 dB noisy clip, got %d", sourceID, conditions[QualityNoisy10dB]))
		}
	}
	for _, count := range hashes {
		if count > 1 {
			report.DuplicateHashes += count - 1
		}
	}
	if report.ClipCount < RequiredQualityClips {
		report.Reasons = append(report.Reasons, fmt.Sprintf("requires at least %d clips, got %d", RequiredQualityClips, report.ClipCount))
	}
	if report.ReferenceWords < RequiredQualityRefWords {
		report.Reasons = append(report.Reasons, fmt.Sprintf("requires at least %d reference words, got %d", RequiredQualityRefWords, report.ReferenceWords))
	}
	if report.SpeakerCount < RequiredQualitySpeakers {
		report.Reasons = append(report.Reasons, fmt.Sprintf("requires at least %d speakers, got %d", RequiredQualitySpeakers, report.SpeakerCount))
	}
	if report.CleanCount < RequiredCleanClips || report.Noisy20dBCount < RequiredNoisy20dBClips || report.Noisy10dBCount < RequiredNoisy10dBClips {
		report.Reasons = append(report.Reasons, "requires clean, 20 dB noisy, and 10 dB noisy cohorts")
	}
	if report.DuplicateHashes > 0 {
		report.Reasons = append(report.Reasons, fmt.Sprintf("content hashes contain %d duplicate clip(s)", report.DuplicateHashes))
	}
	sort.Strings(report.Reasons)
	report.Eligible = len(report.Reasons) == 0
	return report
}

func isRequiredQualityAccent(accent string) bool {
	for _, required := range requiredQualityAccents {
		if accent == required {
			return true
		}
	}
	return false
}

func appendUnique(items []string, item string) []string {
	for _, existing := range items {
		if existing == item {
			return items
		}
	}
	return append(items, item)
}
