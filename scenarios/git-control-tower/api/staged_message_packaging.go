package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"git-control-tower/internal/stagedmessages"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

const stagedMessageDetailLimit = 64

type stagedMessageCount struct {
	Label string `json:"label"`
	Files int    `json:"files"`
}

type stagedMessageDetail struct {
	ID            int    `json:"file_id"`
	Path          string `json:"path"`
	OldPath       string `json:"old_path,omitempty"`
	Patch         string `json:"patch"`
	CompletePatch bool   `json:"complete_patch"`
}

type stagedMessageInventoryFile struct {
	ID             int    `json:"file_id"`
	Path           string `json:"path"`
	OldPath        string `json:"old_path,omitempty"`
	Status         string `json:"status,omitempty"`
	EditCount      int32  `json:"edit_count,omitempty"`
	OldMode        string `json:"old_mode,omitempty"`
	NewMode        string `json:"new_mode,omitempty"`
	Binary         bool   `json:"binary,omitempty"`
	OmissionReason string `json:"omission_reason,omitempty"`
}

type stagedMessageSource struct {
	ID                  string   `json:"id"`
	Revision            string   `json:"revision"`
	Kind                string   `json:"kind"`
	Status              string   `json:"status"`
	Title               string   `json:"title"`
	Excerpt             string   `json:"excerpt"`
	ExcerptTruncated    bool     `json:"excerpt_truncated"`
	MatchedPathExamples int      `json:"matched_path_examples"`
	MatchedEdits        int32    `json:"matched_edits"`
	FullMatch           bool     `json:"full_match"`
	Unknowns            []string `json:"unknowns"`
}

type stagedMessageDraftContext struct {
	ContractVersion      int                          `json:"contract_version,omitempty"`
	InvestigationMode    string                       `json:"investigation_mode"`
	EvidenceJobID        string                       `json:"evidence_job_id,omitempty"`
	PreviousTitle        string                       `json:"previous_title,omitempty"`
	PreviousBody         string                       `json:"previous_body,omitempty"`
	PreviouslyCoveredIDs []int                        `json:"previously_covered_ids,omitempty"`
	SnapshotDigest       string                       `json:"snapshot_digest"`
	RepositoryID         string                       `json:"repository_id"`
	FileCount            int                          `json:"file_count"`
	InventoryComplete    bool                         `json:"inventory_complete,omitempty"`
	Inventory            []stagedMessageInventoryFile `json:"inventory,omitempty"`
	ScopeCounts          []stagedMessageCount         `json:"scope_counts"`
	OmissionCounts       []stagedMessageCount         `json:"omission_counts"`
	Files                []stagedMessageDetail        `json:"files"`
	Contexts             []stagedMessageSource        `json:"contexts"`
	OperatorNote         string                       `json:"operator_note"`
	Limitations          []string                     `json:"limitations"`
}

type stagedMessageCompactInput struct {
	FormatVersion       int                       `json:"format_version"`
	DraftInputDigest    string                    `json:"draft_input_digest"`
	RepositoryDirectory string                    `json:"repository_directory"`
	DraftContext        stagedMessageDraftContext `json:"draft_context"`
}

func stagedMessageInputDigest(in stagedmessages.DraftInput) (string, error) {
	if in.Contexts == nil {
		in.Contexts = []*v1.StagedMessageContext{}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Counts represent the entire immutable selection, including files whose paths
// and patches cannot fit in the model context. The last row retains the exact
// count of groups beyond the bounded display, rather than dropping their files.
func stagedMessageCounts(counts map[string]int, limit int) []stagedMessageCount {
	labels := make([]string, 0, len(counts))
	for label := range counts {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	rows := make([]stagedMessageCount, 0, limit+1)
	remaining := 0
	for i, label := range labels {
		if i < limit {
			rows = append(rows, stagedMessageCount{Label: stagedMessageBoundedText(label, 160), Files: counts[label]})
		} else {
			remaining += counts[label]
		}
	}
	if remaining > 0 {
		rows = append(rows, stagedMessageCount{Label: "additional groups (summarized)", Files: remaining})
	}
	return rows
}

func stagedMessageScope(path string) string {
	parts := strings.Split(path, "/")
	return strings.Join(parts[:min(2, len(parts))], "/")
}

// Prefer cheaper complete patches across scope groups, then make another pass
// through those groups. A large lexical edge file cannot crowd out all other
// details or force the selection to become empty.
func stagedMessageDetailOrder(candidates []stagedMessageDetail) []stagedMessageDetail {
	groups := map[string][]stagedMessageDetail{}
	costs := map[int]int{}
	for _, detail := range candidates {
		raw, _ := json.Marshal(detail)
		costs[detail.ID] = len(raw)
		group := stagedMessageScope(detail.Path)
		groups[group] = append(groups[group], detail)
	}
	keys := make([]string, 0, len(groups))
	for key, group := range groups {
		sort.SliceStable(group, func(i, j int) bool { return costs[group[i].ID] < costs[group[j].ID] })
		groups[key] = group
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := costs[groups[keys[i]][0].ID], costs[groups[keys[j]][0].ID]
		if a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})
	ordered := make([]stagedMessageDetail, 0, len(candidates))
	for row := 0; len(ordered) < len(candidates); row++ {
		for _, key := range keys {
			if row < len(groups[key]) {
				ordered = append(ordered, groups[key][row])
			}
		}
	}
	return ordered
}

func packageStagedMessageInput(in stagedmessages.DraftInput, directory string) (any, error) {
	if in.FormatVersion == 0 {
		// Preserve the exact original input shape and owner key on a lost legacy
		// acknowledgement. AM checks an existing idempotency key before the active
		// revision's input schema. A new v2 revision will truthfully reject a legacy
		// admission with no prior execution; it is never silently reinterpreted.
		if in.Contexts == nil {
			in.Contexts = []*v1.StagedMessageContext{}
		}
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		var legacy map[string]any
		if err := json.Unmarshal(raw, &legacy); err != nil {
			return nil, err
		}
		legacy["repository_directory"] = directory
		return legacy, nil
	}
	if (in.FormatVersion != 2 && in.FormatVersion != 3 && in.FormatVersion != 4) || in.Snapshot == nil || len(in.Snapshot.Files) > stagedmessages.MaxManifestFiles {
		return nil, errors.New("unsupported immutable draft format or file count")
	}
	mode := stagedmessagesMode(in)
	if mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK && mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP {
		return nil, errors.New("unsupported staged-message investigation mode")
	}
	if (in.FormatVersion == 4) != (mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP) {
		return nil, errors.New("deep mode and synthesis contract do not match")
	}
	digest, err := stagedMessageInputDigest(in)
	if err != nil {
		return nil, err
	}
	input := stagedMessageCompactInput{FormatVersion: in.FormatVersion, DraftInputDigest: digest, RepositoryDirectory: directory}
	context := &input.DraftContext
	context.InvestigationMode = "quick"
	if mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP {
		context.InvestigationMode = "deep"
	}
	if in.FormatVersion == 4 {
		context.ContractVersion = 5
	}
	context.SnapshotDigest, context.RepositoryID = in.Snapshot.Digest, in.Snapshot.RepositoryId
	context.FileCount, context.OperatorNote = len(in.Snapshot.Files), in.OperatorNote
	priorCovered := map[string]bool{}
	if in.FormatVersion >= 3 {
		if in.JobID == "" {
			return nil, errors.New("deep drafting requires its durable evidence job")
		}
		context.EvidenceJobID = in.JobID
		if in.ContinuationOfJobID != "" {
			if in.PriorResult == nil {
				return nil, errors.New("deep continuation requires its successful parent result")
			}
			context.InvestigationMode = "continuation"
			context.PreviousTitle = in.PriorResult.Title
			context.PreviousBody = in.PriorResult.Body
			for _, path := range in.PriorResult.GetCoverage().GetCoveredPaths() {
				priorCovered[path] = true
			}
		} else if in.FormatVersion != 4 || mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP || in.PriorResult != nil {
			return nil, errors.New("only direct deep drafting may omit a parent result")
		}
	}
	context.Files, context.Contexts = []stagedMessageDetail{}, []stagedMessageSource{}
	directDeep := in.FormatVersion == 4 && in.ContinuationOfJobID == "" && mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP && in.PriorResult == nil
	scopes, omissions := map[string]int{}, map[string]int{}
	var candidates []stagedMessageDetail
	paths := map[string]bool{}
	for i, file := range in.Snapshot.Files {
		if file == nil || file.Path == "" || paths[file.Path] {
			return nil, errors.New("immutable file manifest contains an absent path")
		}
		paths[file.Path] = true
		if priorCovered[file.Path] {
			context.PreviouslyCoveredIDs = append(context.PreviouslyCoveredIDs, i+1)
		}
		scopes[stagedMessageScope(file.Path)]++
		reason := file.OmissionReason
		if file.Binary {
			reason = "binary content unavailable"
		} else if reason == "" && file.Patch == "" {
			reason = "no staged patch supplied"
		}
		if reason != "" {
			omissions[reason]++
		}
		if file.Patch != "" && (in.FormatVersion < 3 || in.FormatVersion == 4) && !priorCovered[file.Path] {
			candidates = append(candidates, stagedMessageDetail{ID: i + 1, Path: file.Path, OldPath: file.OldPath, Patch: file.Patch, CompletePatch: reason == ""})
		}
	}
	context.ScopeCounts, context.OmissionCounts = stagedMessageCounts(scopes, 24), stagedMessageCounts(omissions, 12)
	if in.FormatVersion == 4 {
		context.Inventory = stagedMessageInventory(in.Snapshot.Files)
		context.InventoryComplete = true
	}
	for _, source := range in.Contexts {
		if source == nil || len(source.Id) > 256 || len(source.Revision) > 512 {
			return nil, errors.New("selected source identity exceeds supported bounds")
		}
		unknowns := []string{"Bounded source excerpt and scope counts; source relevance does not establish authorship or complete staged coverage."}
		for _, unknown := range source.Unknowns {
			if len(unknowns) == 4 {
				break
			}
			unknowns = append(unknowns, stagedMessageBoundedText(unknown, 160))
		}
		context.Contexts = append(context.Contexts, stagedMessageSource{ID: source.Id, Revision: source.Revision, Kind: stagedMessageBoundedText(source.Kind, 64), Status: stagedMessageBoundedText(source.Status, 96), Title: stagedMessageBoundedText(source.Title, 160), Excerpt: stagedMessageBoundedText(source.Body, 384), ExcerptTruncated: len(source.Body) > 384, MatchedPathExamples: len(source.MatchedPaths), MatchedEdits: source.MatchedEdits, FullMatch: source.FullMatch, Unknowns: unknowns})
	}
	candidates = stagedMessageDetailOrder(candidates)
	fit := func() ([]byte, bool) {
		context.Limitations = []string{
			fmt.Sprintf("The subject includes all %d staged files. Detailed representative patches are supplied for %d files; other files remain in scope but cannot be claimed fully covered.", context.FileCount, len(context.Files)),
			"Whole captured patches are preferred across scope groups within a byte budget. Any fallback excerpt is explicitly incomplete. Group counts summarize the complete selection, not proof of every edit.",
			"Only complete_patch=true file IDs may be claimed covered. All other and unspecified file IDs are expanded as uncovered by the server.",
		}
		if in.FormatVersion == 3 {
			context.Limitations = []string{"This is deeper investigation of the SAME complete immutable staged selection. Read remaining whole patches through the scoped evidence CLI; do not repeat the representative sample.", "Only previously covered IDs and complete patches actually supplied by evidence pages may be covered. Unread/binary/oversized/unavailable changes remain uncovered; previous text must be reconciled with newly examined changes."}
		}
		if directDeep {
			if context.InventoryComplete {
				context.Limitations = []string{"The complete immutable metadata inventory and any representative patches already captured for this exact selection are supplied below. Use those patches first; do not fetch inventory or reread supplied file IDs. The evidence CLI is supplemental when a consequential theme remains unclear. If it is unavailable, still write the best supported message from the supplied evidence and describe only the remaining uncertainty.", "Inventory edit_count is known only when positive; absent or zero means unmeasured, not no changes. Do not treat unsampled files as small. Covered IDs still mean complete inspected patches, never metadata-only reads."}
			} else {
				context.Limitations = []string{"The complete immutable staged selection and any representative patches already captured for it are supplied below; the full metadata inventory exceeds the workflow prompt bound. Use supplied patches first to draft the concrete behavior they show. The evidence CLI can supplement inventory or detail, but if it is unavailable still write the best supported suggestion from supplied evidence and state the remaining uncertainty briefly.", "Aggregate path counts are not file-level evidence. Missing or zero edit counts are unmeasured. Covered IDs still mean complete inspected patches, never metadata-only reads."}
			}
		} else if in.FormatVersion == 4 && context.InvestigationMode == "continuation" {
			if context.InventoryComplete {
				context.Limitations = []string{"The complete immutable inventory and any captured complete patches not already covered are supplied. Use supplied patches first and reconcile them with the previous draft; do not reread them. The scoped evidence CLI is supplemental for consequential unresolved themes. If unavailable, still write the best supported message from supplied patches and prior evidence, naming only remaining uncertainty.", "Prior text is context, not evidence for new files. Inventory edit_count is known only when positive; absent or zero means unmeasured. Only complete supplied or newly inspected patches may be covered."}
			} else {
				context.Limitations = []string{"The immutable selection is complete, but its full inventory exceeds the prompt bound. Any captured complete patches not already covered and the previous draft are supplied; use them first. The scoped evidence CLI can add inventory or patch detail, but if unavailable still write the best supported message from available evidence and state only consequential uncertainty.", "Prior text is context, not evidence for new files. Missing or zero edit counts are unmeasured. Only complete supplied or newly inspected patches may be covered."}
			}
		} else if in.FormatVersion == 4 {
			if context.InventoryComplete {
				context.Limitations = []string{"The complete immutable metadata inventory and any representative patches already captured for this exact selection are supplied below. Use those patches first; do not fetch inventory or reread supplied file IDs. The evidence CLI is supplemental when a consequential theme remains unclear. If it is unavailable, still write the best supported message from the supplied evidence and describe only the remaining uncertainty.", "Inventory edit_count is known only when positive; absent or zero means unmeasured, not no changes. Do not treat unsampled files as small. Covered IDs still mean complete inspected patches, never metadata-only reads."}
			} else {
				context.Limitations = []string{"The complete immutable staged selection and any representative patches already captured for it are supplied below; the full metadata inventory exceeds the workflow prompt bound. Use supplied patches first to draft the concrete behavior they show. The evidence CLI can supplement inventory or detail, but if it is unavailable still write the best supported suggestion from supplied evidence and state the remaining uncertainty briefly.", "Aggregate path counts are not file-level evidence. Missing or zero edit counts are unmeasured. Covered IDs still mean complete inspected patches, never metadata-only reads."}
			}
		}
		prompt, _ := json.Marshal(context)
		packaged, _ := json.Marshal(input)
		return packaged, len(prompt) <= stagedMessageMaxPromptBytes && len(packaged) <= stagedMessageMaxWorkflowInputBytes
	}
	for trim := 0; trim < 3; trim++ {
		context.Files = context.Files[:0]
		if _, fits := fit(); fits {
			included := map[int]bool{}
			// A complete whole patch always gets a chance before an excerpt.
			for _, detail := range candidates {
				if !detail.CompletePatch || len(context.Files) == stagedMessageDetailLimit {
					continue
				}
				context.Files = append(context.Files, detail)
				if _, fits := fit(); !fits {
					context.Files = context.Files[:len(context.Files)-1]
				} else {
					included[detail.ID] = true
				}
			}
			for _, detail := range candidates {
				if included[detail.ID] || len(context.Files) == stagedMessageDetailLimit {
					continue
				}
				detail.Patch = stagedMessageBoundedText(detail.Patch, 2048)
				detail.CompletePatch = false
				context.Files = append(context.Files, detail)
				if _, fits := fit(); !fits {
					context.Files = context.Files[:len(context.Files)-1]
				}
			}
			packaged, _ := fit()
			var value any
			err = json.Unmarshal(packaged, &value)
			return value, err
		}
		// Preserve every selected ID/revision while reducing only explanatory
		// excerpts. Large selected-source path lists were already replaced by counts.
		for i := range context.Contexts {
			source := &context.Contexts[i]
			bound := 128
			if trim > 0 {
				bound = 0
			}
			if len(source.Excerpt) > bound {
				source.ExcerptTruncated = true
			}
			source.Excerpt = stagedMessageBoundedText(source.Excerpt, bound)
			source.Title = stagedMessageBoundedText(source.Title, 64)
			source.Unknowns = source.Unknowns[:1]
		}
		context.ScopeCounts, context.OmissionCounts = stagedMessageCounts(scopes, 8), stagedMessageCounts(omissions, 4)
		if in.FormatVersion == 4 && context.InventoryComplete {
			context.Inventory = nil
			context.InventoryComplete = false
		}
	}
	return nil, errors.New("bounded source identities and operator note exceed the workflow envelope")
}

func stagedMessageInventory(files []*v1.StagedMessageFile) []stagedMessageInventoryFile {
	inventory := make([]stagedMessageInventoryFile, 0, len(files))
	for index, file := range files {
		if file == nil {
			continue
		}
		inventory = append(inventory, stagedMessageInventoryFile{
			ID: index + 1, Path: file.Path, OldPath: file.OldPath, Status: file.Status,
			EditCount: file.EditCount, OldMode: file.OldMode, NewMode: file.NewMode,
			Binary: file.Binary, OmissionReason: stagedMessageInventoryOmission(file),
		})
	}
	return inventory
}

func stagedMessageInventoryOmission(file *v1.StagedMessageFile) string {
	if file == nil {
		return "file metadata unavailable"
	}
	if file.Binary {
		return "binary content unavailable"
	}
	if file.OmissionReason != "" {
		return file.OmissionReason
	}
	if file.Patch == "" {
		return "no staged patch supplied"
	}
	return ""
}

func stagedmessagesMode(in stagedmessages.DraftInput) v1.StagedMessageMode {
	if in.Mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED && in.FormatVersion == 4 {
		// Older persisted format-4 jobs were continuations and predate the mode
		// field; preserve their original deep workflow contract on recovery.
		return v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP
	}
	if in.Mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_UNSPECIFIED {
		return v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK
	}
	return in.Mode
}
