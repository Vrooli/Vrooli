// Package catalogexperience adapts the live Experience Manager contract into
// catalog coverage evidence. It is intentionally best-effort: the catalog
// remains truthful when the manager is stopped by leaving these captures
// absent rather than manufacturing a pass.
package catalogexperience

import (
	"context"
	"strings"

	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/experience"
)

// Fetcher returns the latest reconciliation captures taken on the exact version
// of one library implementation.
func Fetcher(repoRoot string) catalogcoverage.ExperienceCaptureFetcher {
	return fetcher(experience.NewReader(repoRoot))
}

func fetcher(reader experience.Reader) catalogcoverage.ExperienceCaptureFetcher {
	return func(ctx context.Context, libraryID, version string) ([]catalogcoverage.ExperienceCapture, error) {
		name := strings.TrimPrefix(strings.TrimSpace(libraryID), "react-component-library:")
		snapshot, err := reader.Get(ctx, experience.Component{LibraryID: libraryID, Slug: name, Version: version})
		if err != nil {
			return nil, err
		}
		// Coverage status describes declared-state completeness, not whether
		// the manager answered. Only a manager that could not read the contract
		// or the evidence stream is skipped here.
		if snapshot.EvidenceStatus == "unavailable" || snapshot.EvidenceStatus == "not-configured" {
			return nil, nil
		}
		claimTypes := make(map[string]string, len(snapshot.Claims))
		for _, claim := range snapshot.Claims {
			claimTypes[claim.ID] = claim.Type
		}
		out := make([]catalogcoverage.ExperienceCapture, 0, len(snapshot.Evidence))
		for _, item := range snapshot.Evidence {
			// These captures gate one exact version. A capture of other source
			// (or one that records no version) says nothing about it.
			if !item.CapturedOn(strings.TrimSpace(version)) {
				continue
			}
			// Evidence is append-only in Experience Manager. A renamed story
			// must not let an older specimen with the same state poison the
			// current contract's gate result (for example, default -> ready).
			if !matchesCurrentState(snapshot, item) {
				continue
			}
			claimType := item.ClaimType
			// Older Experience Manager records did not persist claim_type. The
			// exact version contract is the authoritative fallback, while
			// unknown inherited floor claims remain intentionally unmapped.
			if claimType == "" {
				claimType = claimTypes[item.ClaimID]
			}
			out = append(out, catalogcoverage.ExperienceCapture{
				ClaimID:     item.ClaimID,
				ClaimType:   claimType,
				Verdict:     item.Verdict,
				StateID:     item.StateID,
				ExampleName: item.ExampleName,
				Viewport:    item.Viewport,
				CaptureRef:  item.CaptureRef,
				CheckedAt:   item.CheckedAt,
			})
		}
		return out, nil
	}
}

func matchesCurrentState(snapshot experience.Snapshot, item experience.Evidence) bool {
	for _, state := range snapshot.States {
		if state.ID != item.StateID {
			continue
		}
		return state.ExampleName == "" || item.ExampleName == state.ExampleName
	}
	return true
}
