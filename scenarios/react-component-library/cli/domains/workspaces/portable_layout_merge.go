package workspaces

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxMergeLineProduct = 4_000_000

var (
	generatedRegionSourceOrigin  = regexp.MustCompile(`(?m)^ \* Generated from RCL workspace "([^"\r\n]+)" page "([^"\r\n]+)" display "([^"\r\n]*)" state "([^"\r\n]+)" revision ([0-9]+)\.$`)
	generatedRegionIDAttribute   = regexp.MustCompile(`data-rcl-region="([a-z][a-z0-9-]{0,63})"`)
	generatedRegionVerAttribute  = regexp.MustCompile(`data-rcl-region-version="([0-9]+)"`)
	generatedRegionMarker        = regexp.MustCompile(`data-rcl-region="([a-z][a-z0-9-]{0,63})"(?:[^<>"']|"[^"]*"|'[^']*')*data-rcl-region-version="([0-9]+)"`)
	generatedRegionMarkerReverse = regexp.MustCompile(`data-rcl-region-version="([0-9]+)"(?:[^<>"']|"[^"]*"|'[^']*')*data-rcl-region="([a-z][a-z0-9-]{0,63})"`)
)

type sourceMergeHunk struct {
	start       int
	end         int
	replacement []string
}

type sourceArtifactIdentity struct {
	WorkspaceID string
	PageID      string
	DisplayID   string
	StateID     string
	Revision    int
	RegionID    string
	RegionVer   int
}

type sourceMergeConflict struct {
	BaseStartLine int      `json:"baseStartLine"`
	BaseEndLine   int      `json:"baseEndLine"`
	Receiver      []string `json:"receiver"`
	Proposed      []string `json:"proposed"`
}

type sourceMergePlan struct {
	Schema           string                `json:"schema"`
	Status           string                `json:"status"`
	WorkspaceID      string                `json:"workspaceId"`
	PageID           string                `json:"pageId"`
	DisplayID        string                `json:"displayId"`
	StateID          string                `json:"stateId"`
	RegionID         string                `json:"regionId"`
	RegionVersion    int                   `json:"regionVersion"`
	BaseRevision     int                   `json:"baseRevision"`
	ProposedRevision int                   `json:"proposedRevision"`
	BaseSHA256       string                `json:"baseSha256"`
	ReceiverSHA256   string                `json:"receiverSha256"`
	ProposedSHA256   string                `json:"proposedSha256"`
	MergedSHA256     string                `json:"mergedSha256,omitempty"`
	MergedSource     string                `json:"mergedSource,omitempty"`
	Conflicts        []sourceMergeConflict `json:"conflicts"`
	Applied          bool                  `json:"applied,omitempty"`
	LineagePath      string                `json:"lineagePath,omitempty"`
	TargetPath       string                `json:"targetPath,omitempty"`
}

// previewRegionSourceMerge compares the last emitted RCL source, the current
// receiver source, and a new RCL source. It writes nothing: callers can persist
// this report for review before wiring an apply-and-receipt operation.
func previewRegionSourceMerge(base, receiver, proposed []byte) (sourceMergePlan, error) {
	if len(base) == 0 || len(receiver) == 0 || len(proposed) == 0 {
		return sourceMergePlan{}, errors.New("base, receiver, and proposed source must all be non-empty")
	}
	if len(base) > 2<<20 || len(receiver) > 2<<20 || len(proposed) > 2<<20 {
		return sourceMergePlan{}, errors.New("source merge inputs must not exceed 2 MiB each")
	}
	baseIdentity, err := parseSourceArtifactIdentity(base)
	if err != nil {
		return sourceMergePlan{}, fmt.Errorf("previous RCL source: %w", err)
	}
	receiverIdentity, err := parseSourceArtifactIdentity(receiver)
	if err != nil {
		return sourceMergePlan{}, fmt.Errorf("receiver source: %w", err)
	}
	proposedIdentity, err := parseSourceArtifactIdentity(proposed)
	if err != nil {
		return sourceMergePlan{}, fmt.Errorf("proposed RCL source: %w", err)
	}
	if baseIdentity.WorkspaceID != receiverIdentity.WorkspaceID || baseIdentity.WorkspaceID != proposedIdentity.WorkspaceID || baseIdentity.PageID != receiverIdentity.PageID || baseIdentity.PageID != proposedIdentity.PageID || baseIdentity.DisplayID != receiverIdentity.DisplayID || baseIdentity.DisplayID != proposedIdentity.DisplayID || baseIdentity.StateID != receiverIdentity.StateID || baseIdentity.StateID != proposedIdentity.StateID {
		return sourceMergePlan{}, errors.New("RCL workspace, page, display, or state identity changed; start a new source lineage instead of merging source locations")
	}
	if baseIdentity.RegionID != receiverIdentity.RegionID || baseIdentity.RegionID != proposedIdentity.RegionID || baseIdentity.RegionVer != receiverIdentity.RegionVer || baseIdentity.RegionVer != proposedIdentity.RegionVer {
		return sourceMergePlan{}, errors.New("region identity or version changed; start a new source lineage instead of merging regions")
	}
	if receiverIdentity.Revision != baseIdentity.Revision {
		return sourceMergePlan{}, errors.New("receiver source origin revision does not match the saved merge baseline")
	}
	if proposedIdentity.Revision < baseIdentity.Revision {
		return sourceMergePlan{}, errors.New("proposed RCL revision is older than the saved merge baseline")
	}
	baseLines := sourceLines(string(base))
	receiverLines := sourceLines(string(receiver))
	proposedLines := sourceLines(string(proposed))
	if len(baseLines)*len(receiverLines) > maxMergeLineProduct || len(baseLines)*len(proposedLines) > maxMergeLineProduct {
		return sourceMergePlan{}, errors.New("source is too large for bounded line merge; review the update manually")
	}
	receiverHunks := sourceDiffHunks(baseLines, receiverLines)
	proposedHunks := sourceDiffHunks(baseLines, proposedLines)
	receiverHunks, proposedHunks = mergeCompatibleSameLineEdits(baseLines, receiverHunks, proposedHunks)
	conflicts := sourceMergeConflicts(receiverHunks, proposedHunks)
	plan := sourceMergePlan{
		Schema:           "rcl.region-source-merge/v1",
		Status:           "clean",
		WorkspaceID:      baseIdentity.WorkspaceID,
		PageID:           baseIdentity.PageID,
		DisplayID:        baseIdentity.DisplayID,
		StateID:          baseIdentity.StateID,
		RegionID:         baseIdentity.RegionID,
		RegionVersion:    baseIdentity.RegionVer,
		BaseRevision:     baseIdentity.Revision,
		ProposedRevision: proposedIdentity.Revision,
		BaseSHA256:       digestHex(base),
		ReceiverSHA256:   digestHex(receiver),
		ProposedSHA256:   digestHex(proposed),
		Conflicts:        conflicts,
	}
	if len(conflicts) > 0 {
		plan.Status = "conflict"
		return plan, nil
	}
	merged := applySourceMergeHunks(baseLines, mergeSourceHunks(receiverHunks, proposedHunks))
	plan.MergedSource = strings.Join(merged, "")
	plan.MergedSHA256 = digestHex([]byte(plan.MergedSource))
	return plan, nil
}

// mergeCompatibleSameLineEdits handles generated JSX lines where RCL changes
// style properties while the receiver adds an independent attribute to the
// same element. The line-level diff sees one overlapping hunk even though the
// edits occupy disjoint byte ranges. Anything more complex stays a conflict.
func mergeCompatibleSameLineEdits(base []string, receiver, proposed []sourceMergeHunk) ([]sourceMergeHunk, []sourceMergeHunk) {
	consumedProposed := make(map[int]bool)
	mergedReceiver := append([]sourceMergeHunk(nil), receiver...)
	for receiverIndex := range mergedReceiver {
		for proposedIndex, incoming := range proposed {
			if consumedProposed[proposedIndex] || !sourceHunksOverlap(mergedReceiver[receiverIndex], incoming) {
				continue
			}
			local := mergedReceiver[receiverIndex]
			if local.start == incoming.start && local.end == incoming.end && equalSourceLines(local.replacement, incoming.replacement) {
				consumedProposed[proposedIndex] = true
				continue
			}
			combined, ok := mergeSameLineHunk(base, local, incoming)
			if !ok {
				continue
			}
			mergedReceiver[receiverIndex] = combined
			consumedProposed[proposedIndex] = true
		}
	}
	remainingProposed := make([]sourceMergeHunk, 0, len(proposed))
	for index, hunk := range proposed {
		if !consumedProposed[index] {
			remainingProposed = append(remainingProposed, hunk)
		}
	}
	return mergedReceiver, remainingProposed
}

func mergeSameLineHunk(base []string, receiver, proposed sourceMergeHunk) (sourceMergeHunk, bool) {
	if receiver.start != proposed.start || receiver.start < 0 || receiver.start >= len(base) || receiver.end != receiver.start+1 || len(receiver.replacement) != 1 || proposed.end <= proposed.start || len(proposed.replacement) == 0 {
		return sourceMergeHunk{}, false
	}
	mergedLine, ok := mergeDisjointTextEdits(base[receiver.start], receiver.replacement[0], proposed.replacement[0])
	if !ok {
		return sourceMergeHunk{}, false
	}
	replacement := append([]string(nil), proposed.replacement...)
	replacement[0] = mergedLine
	return sourceMergeHunk{start: proposed.start, end: proposed.end, replacement: replacement}, true
}

type textEdit struct {
	start       int
	end         int
	replacement string
}

func mergeDisjointTextEdits(base, receiver, proposed string) (string, bool) {
	if receiver == proposed {
		return receiver, true
	}
	if receiver == base {
		return proposed, true
	}
	if proposed == base {
		return receiver, true
	}
	local := oneSpanTextEdit(base, receiver)
	incoming := oneSpanTextEdit(base, proposed)
	if textEditsOverlap(local, incoming) {
		return "", false
	}
	edits := []textEdit{local, incoming}
	if edits[0].start < edits[1].start {
		edits[0], edits[1] = edits[1], edits[0]
	}
	for _, edit := range edits {
		base = base[:edit.start] + edit.replacement + base[edit.end:]
	}
	return base, true
}

func oneSpanTextEdit(base, changed string) textEdit {
	baseRunes := []rune(base)
	changedRunes := []rune(changed)
	prefix := 0
	for prefix < len(baseRunes) && prefix < len(changedRunes) && baseRunes[prefix] == changedRunes[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(baseRunes)-prefix && suffix < len(changedRunes)-prefix && baseRunes[len(baseRunes)-suffix-1] == changedRunes[len(changedRunes)-suffix-1] {
		suffix++
	}
	start := len(string(baseRunes[:prefix]))
	end := len(string(baseRunes[:len(baseRunes)-suffix]))
	return textEdit{start: start, end: end, replacement: string(changedRunes[prefix : len(changedRunes)-suffix])}
}

func textEditsOverlap(left, right textEdit) bool {
	if left.start == left.end && right.start == right.end {
		return left.start == right.start && left.replacement != right.replacement
	}
	if left.start == left.end {
		return left.start >= right.start && left.start < right.end
	}
	if right.start == right.end {
		return right.start >= left.start && right.start < left.end
	}
	return max(left.start, right.start) < min(left.end, right.end)
}

func parseSourceArtifactIdentity(source []byte) (sourceArtifactIdentity, error) {
	origin := generatedRegionSourceOrigin.FindSubmatch(source)
	if len(origin) != 6 {
		return sourceArtifactIdentity{}, errors.New("missing generated RCL workspace/page/display/state identity and revision header")
	}
	revision, err := strconv.Atoi(string(origin[5]))
	if err != nil || revision < 1 {
		return sourceArtifactIdentity{}, errors.New("generated RCL workspace revision must be a positive integer")
	}
	regionMarkers := generatedRegionMarker.FindAllSubmatch(source, -1)
	regionMarkersReverse := generatedRegionMarkerReverse.FindAllSubmatch(source, -1)
	regionIDs := generatedRegionIDAttribute.FindAllSubmatch(source, -1)
	regionVersions := generatedRegionVerAttribute.FindAllSubmatch(source, -1)
	if len(regionMarkers)+len(regionMarkersReverse) != 1 || len(regionIDs) != 1 || len(regionVersions) != 1 {
		return sourceArtifactIdentity{}, errors.New("missing or ambiguous stable RCL region identity and version marker")
	}
	regionID, regionVersionValue := "", ""
	if len(regionMarkers) == 1 {
		regionID, regionVersionValue = string(regionMarkers[0][1]), string(regionMarkers[0][2])
	} else {
		regionVersionValue, regionID = string(regionMarkersReverse[0][1]), string(regionMarkersReverse[0][2])
	}
	regionVersion, err := strconv.Atoi(regionVersionValue)
	if err != nil || regionVersion < 1 {
		return sourceArtifactIdentity{}, errors.New("RCL region version must be a positive integer")
	}
	return sourceArtifactIdentity{
		WorkspaceID: string(origin[1]),
		PageID:      string(origin[2]),
		DisplayID:   string(origin[3]),
		StateID:     string(origin[4]),
		Revision:    revision,
		RegionID:    regionID,
		RegionVer:   regionVersion,
	}, nil
}

func sourceLines(value string) []string {
	if value == "" {
		return nil
	}
	return strings.SplitAfter(value, "\n")
}

func sourceDiffHunks(base, changed []string) []sourceMergeHunk {
	rows, cols := len(base)+1, len(changed)+1
	lcs := make([]int, rows*cols)
	index := func(i, j int) int { return i*cols + j }
	for i := len(base) - 1; i >= 0; i-- {
		for j := len(changed) - 1; j >= 0; j-- {
			if base[i] == changed[j] {
				lcs[index(i, j)] = 1 + lcs[index(i+1, j+1)]
			} else if lcs[index(i+1, j)] >= lcs[index(i, j+1)] {
				lcs[index(i, j)] = lcs[index(i+1, j)]
			} else {
				lcs[index(i, j)] = lcs[index(i, j+1)]
			}
		}
	}
	var hunks []sourceMergeHunk
	var active *sourceMergeHunk
	flush := func() {
		if active != nil {
			hunks = append(hunks, *active)
			active = nil
		}
	}
	i, j := 0, 0
	for i < len(base) || j < len(changed) {
		if i < len(base) && j < len(changed) && base[i] == changed[j] {
			flush()
			i++
			j++
			continue
		}
		if active == nil {
			active = &sourceMergeHunk{start: i, end: i}
		}
		if i < len(base) && (j == len(changed) || lcs[index(i+1, j)] >= lcs[index(i, j+1)]) {
			i++
			active.end = i
			continue
		}
		if j < len(changed) {
			active.replacement = append(active.replacement, changed[j])
			j++
		}
	}
	flush()
	return hunks
}

func sourceMergeConflicts(receiver, proposed []sourceMergeHunk) []sourceMergeConflict {
	conflicts := make([]sourceMergeConflict, 0)
	for _, local := range receiver {
		for _, incoming := range proposed {
			if !sourceHunksOverlap(local, incoming) {
				continue
			}
			if local.start == incoming.start && local.end == incoming.end && equalSourceLines(local.replacement, incoming.replacement) {
				continue
			}
			start := max(local.start, incoming.start)
			end := min(local.end, incoming.end)
			if local.start == local.end || incoming.start == incoming.end {
				start = min(local.start, incoming.start)
				end = max(local.end, incoming.end)
			}
			end = max(end, start+1)
			conflicts = append(conflicts, sourceMergeConflict{
				BaseStartLine: start + 1,
				BaseEndLine:   end,
				Receiver:      append([]string(nil), local.replacement...),
				Proposed:      append([]string(nil), incoming.replacement...),
			})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].BaseStartLine == conflicts[j].BaseStartLine {
			return conflicts[i].BaseEndLine < conflicts[j].BaseEndLine
		}
		return conflicts[i].BaseStartLine < conflicts[j].BaseStartLine
	})
	return conflicts
}

func sourceHunksOverlap(left, right sourceMergeHunk) bool {
	if left.start == left.end && right.start == right.end {
		return left.start == right.start
	}
	if left.start == left.end {
		return left.start >= right.start && left.start <= right.end
	}
	if right.start == right.end {
		return right.start >= left.start && right.start <= left.end
	}
	return max(left.start, right.start) < min(left.end, right.end)
}

func equalSourceLines(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func mergeSourceHunks(receiver, proposed []sourceMergeHunk) []sourceMergeHunk {
	out := append([]sourceMergeHunk(nil), receiver...)
	for _, candidate := range proposed {
		duplicate := false
		for _, existing := range out {
			if existing.start == candidate.start && existing.end == candidate.end && equalSourceLines(existing.replacement, candidate.replacement) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, candidate)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].start == out[j].start {
			return out[i].end > out[j].end
		}
		return out[i].start > out[j].start
	})
	return out
}

func applySourceMergeHunks(base []string, hunks []sourceMergeHunk) []string {
	merged := append([]string(nil), base...)
	for _, hunk := range hunks {
		updated := make([]string, 0, len(merged)-(hunk.end-hunk.start)+len(hunk.replacement))
		updated = append(updated, merged[:hunk.start]...)
		updated = append(updated, hunk.replacement...)
		updated = append(updated, merged[hunk.end:]...)
		merged = updated
	}
	return merged
}

func validateSourceMergePlan(plan sourceMergePlan) error {
	if plan.Schema != "rcl.region-source-merge/v1" || (plan.Status != "clean" && plan.Status != "conflict") {
		return fmt.Errorf("invalid source merge plan")
	}
	if strings.TrimSpace(plan.WorkspaceID) == "" || strings.TrimSpace(plan.PageID) == "" || strings.TrimSpace(plan.DisplayID) == "" || strings.TrimSpace(plan.StateID) == "" || !regionSourceSlotID.MatchString(plan.RegionID) || plan.RegionVersion < 1 || plan.BaseRevision < 1 || plan.ProposedRevision < plan.BaseRevision {
		return errors.New("source merge plan contains invalid or stale region lineage")
	}
	for _, digest := range []string{plan.BaseSHA256, plan.ReceiverSHA256, plan.ProposedSHA256} {
		if !isSHA256(digest) {
			return errors.New("source merge plan contains an invalid source digest")
		}
	}
	if plan.Status == "clean" && len(plan.Conflicts) != 0 {
		return errors.New("clean source merge plan contains conflicts")
	}
	if plan.Status == "conflict" && plan.MergedSource != "" {
		return errors.New("conflicted source merge plan must not include merged source")
	}
	if plan.Status == "clean" {
		if plan.MergedSource == "" || !isSHA256(plan.MergedSHA256) || digestHex([]byte(plan.MergedSource)) != plan.MergedSHA256 {
			return errors.New("clean source merge plan has a missing or mismatched merged-source digest")
		}
	}
	return nil
}
