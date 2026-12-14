package main

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"

	"git-control-tower/internal/stagedmessages"

	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

type stagedMessageCompactResult struct {
	MessageScope            string   `json:"message_scope,omitempty"`
	MessageScopeExplanation string   `json:"message_scope_explanation,omitempty"`
	Title                   string   `json:"title"`
	Body                    string   `json:"body"`
	Trailers                []any    `json:"trailers"`
	CoveredFileIDs          []int    `json:"covered_file_ids"`
	SourceIDs               []string `json:"source_ids"`
	Unknowns                []string `json:"unknowns"`
}

type stagedMessageXMLResult struct {
	XMLName                 xml.Name `xml:"gct_message"`
	MessageScope            string   `xml:"message_scope"`
	MessageScopeExplanation string   `xml:"message_scope_explanation"`
	Title                   string   `xml:"title"`
	Body                    string   `xml:"body"`
	Trailers                []string `xml:"trailers>trailer"`
	CoveredFileIDs          []int    `xml:"covered_file_ids>id"`
	SourceIDs               []string `xml:"source_ids>id"`
	Unknowns                []string `xml:"unknowns>item"`
}

func decodeStagedMessageXMLResult(raw string) (stagedMessageCompactResult, error) {
	const (
		rootOpen  = "<gct_message>"
		rootClose = "</gct_message>"
	)
	if len(raw) > 48<<10 {
		return stagedMessageCompactResult{}, errors.New("XML message result exceeds owner bounds")
	}
	start := strings.Index(raw, rootOpen)
	if start < 0 || strings.Contains(raw[start+len(rootOpen):], rootOpen) {
		return stagedMessageCompactResult{}, errors.New("XML message result must contain exactly one gct_message element")
	}
	close := strings.Index(raw[start+len(rootOpen):], rootClose)
	if close < 0 || strings.Contains(raw[start+len(rootOpen)+close+len(rootClose):], rootClose) {
		return stagedMessageCompactResult{}, errors.New("XML message result has an absent or duplicate gct_message closing element")
	}
	end := start + len(rootOpen) + close + len(rootClose)
	var decoded stagedMessageXMLResult
	if err := xml.Unmarshal([]byte(raw[start:end]), &decoded); err != nil {
		return stagedMessageCompactResult{}, fmt.Errorf("invalid gct_message XML: %w", err)
	}
	if decoded.XMLName.Local != "gct_message" {
		return stagedMessageCompactResult{}, errors.New("XML message result has the wrong root element")
	}
	trailers := make([]any, len(decoded.Trailers))
	for i, trailer := range decoded.Trailers {
		trailers[i] = trailer
	}
	return stagedMessageCompactResult{
		MessageScope: decoded.MessageScope, MessageScopeExplanation: decoded.MessageScopeExplanation,
		Title: decoded.Title, Body: decoded.Body, Trailers: trailers,
		CoveredFileIDs: decoded.CoveredFileIDs, SourceIDs: decoded.SourceIDs, Unknowns: decoded.Unknowns,
	}, nil
}

func decodeBoundStagedMessageResult(execution *ampb.WorkflowExecution, canonical stagedmessages.DraftInput) (*v1.StagedMessageSuggestion, error) {
	return decodeStagedMessageResultWithEvidence(execution, canonical, nil)
}

func decodeStagedMessageResultWithEvidence(execution *ampb.WorkflowExecution, canonical stagedmessages.DraftInput, evidence map[int]bool) (*v1.StagedMessageSuggestion, error) {
	return decodeStagedMessageSynthesisResult(execution, canonical, evidence, nil)
}

func decodeStagedMessageSynthesisResult(execution *ampb.WorkflowExecution, canonical stagedmessages.DraftInput, evidence, inventory map[int]bool) (*v1.StagedMessageSuggestion, error) {
	raw, err := json.Marshal(execution.GetInput().AsInterface())
	if err != nil {
		return nil, err
	}
	var input stagedMessageCompactInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	if input.FormatVersion == 0 {
		if canonical.FormatVersion != 0 || canonical.Snapshot == nil {
			return nil, errors.New("legacy workflow is not bound to this immutable draft")
		}
		var legacy map[string]any
		if err := json.Unmarshal(raw, &legacy); err != nil {
			return nil, err
		}
		delete(legacy, "repository_directory")
		var retained stagedmessages.DraftInput
		retainedRaw, _ := json.Marshal(legacy)
		if err := json.Unmarshal(retainedRaw, &retained); err != nil {
			return nil, err
		}
		expected, _ := stagedMessageInputDigest(canonical)
		actual, _ := stagedMessageInputDigest(retained)
		if expected != actual {
			return nil, errors.New("legacy workflow subject differs from the canonical draft")
		}
		return decodeStagedMessageResult(execution)
	}
	if (input.FormatVersion != 2 && input.FormatVersion != 3 && input.FormatVersion != 4) || canonical.FormatVersion != input.FormatVersion || canonical.Snapshot == nil || len(canonical.Snapshot.Files) == 0 || len(canonical.Snapshot.Files) > stagedmessages.MaxManifestFiles {
		return nil, errors.New("unsupported or mismatched workflow input format")
	}
	expected, err := stagedMessageInputDigest(canonical)
	if err != nil || input.DraftInputDigest != expected || input.DraftContext.SnapshotDigest != canonical.Snapshot.Digest || input.DraftContext.RepositoryID != canonical.Snapshot.RepositoryId || input.DraftContext.FileCount != len(canonical.Snapshot.Files) {
		return nil, errors.New("compact workflow subject differs from the canonical draft")
	}
	verifiedInventory := make(map[int]bool, len(inventory))
	for id, supplied := range inventory {
		if supplied {
			verifiedInventory[id] = true
		}
	}
	if canonical.FormatVersion == 4 {
		if input.DraftContext.InventoryComplete {
			want := stagedMessageInventory(canonical.Snapshot.Files)
			if len(input.DraftContext.Inventory) != len(want) || len(want) != len(canonical.Snapshot.Files) {
				return nil, errors.New("complete workflow inventory has the wrong file count")
			}
			for index, actual := range input.DraftContext.Inventory {
				if actual != want[index] {
					return nil, fmt.Errorf("workflow inventory differs from immutable file %d", index+1)
				}
				verifiedInventory[index+1] = true
			}
		} else if len(input.DraftContext.Inventory) != 0 {
			return nil, errors.New("incomplete workflow inventory cannot be supplied as a complete receipt")
		}
	} else if input.DraftContext.InventoryComplete || len(input.DraftContext.Inventory) != 0 {
		return nil, errors.New("legacy workflow cannot reinterpret inventory scope")
	}
	eligible := map[int]bool{}
	if canonical.FormatVersion >= 3 {
		directDeep := canonical.FormatVersion == 4 && canonical.ContinuationOfJobID == "" && canonical.Mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP && canonical.PriorResult == nil
		// Format 4 binds immutable captured patches directly into the compact
		// workflow input for both initial deep drafts and continuations. Older
		// format 3 continuations must continue to prove patch delivery through
		// durable evidence-page receipts.
		if (len(input.DraftContext.Files) != 0 && canonical.FormatVersion != 4) || input.DraftContext.EvidenceJobID != canonical.JobID {
			return nil, errors.New("deep workflow is not bound to its durable evidence job")
		}
		if directDeep {
			if input.DraftContext.InvestigationMode != "deep" || input.DraftContext.PreviousTitle != "" || input.DraftContext.PreviousBody != "" || len(input.DraftContext.PreviouslyCoveredIDs) != 0 {
				return nil, errors.New("direct deep workflow contains unsupported parent draft evidence")
			}
		} else if canonical.PriorResult == nil || input.DraftContext.PreviousTitle != canonical.PriorResult.Title || input.DraftContext.PreviousBody != canonical.PriorResult.Body {
			return nil, errors.New("deep workflow is not bound to its durable prior draft")
		}
		prior := map[string]bool{}
		if canonical.PriorResult != nil {
			for _, path := range canonical.PriorResult.GetCoverage().GetCoveredPaths() {
				prior[path] = true
			}
		}
		for i, file := range canonical.Snapshot.Files {
			if prior[file.Path] || evidence[i+1] {
				eligible[i+1] = true
			}
		}
		if len(input.DraftContext.PreviouslyCoveredIDs) != len(prior) {
			return nil, errors.New("deep prior coverage differs from durable draft")
		}
		seenPrior := map[int]bool{}
		for _, id := range input.DraftContext.PreviouslyCoveredIDs {
			if id < 1 || id > len(canonical.Snapshot.Files) || seenPrior[id] || !prior[canonical.Snapshot.Files[id-1].Path] {
				return nil, errors.New("deep prior coverage contains an unsupported file")
			}
			seenPrior[id] = true
		}
	}
	seen := map[int]bool{}
	paths := map[string]bool{}
	for _, file := range canonical.Snapshot.Files {
		if file == nil || file.Path == "" || paths[file.Path] {
			return nil, errors.New("canonical file manifest contains an absent or duplicate path")
		}
		paths[file.Path] = true
	}
	for _, detail := range input.DraftContext.Files {
		if detail.ID < 1 || detail.ID > len(canonical.Snapshot.Files) || seen[detail.ID] {
			return nil, errors.New("unknown or duplicated detailed file ID")
		}
		seen[detail.ID] = true
		file := canonical.Snapshot.Files[detail.ID-1]
		if detail.Path != file.Path || detail.OldPath != file.OldPath || !strings.HasPrefix(file.Patch, detail.Patch) || (detail.CompletePatch && (file.Patch == "" || detail.Patch != file.Patch || file.Binary || file.OmissionReason != "")) {
			return nil, errors.New("detailed file evidence differs from the immutable staged patch")
		}
		eligible[detail.ID] = detail.CompletePatch
	}
	sources := map[string]*v1.StagedMessageContext{}
	for _, source := range canonical.Contexts {
		if source == nil || source.Id == "" {
			return nil, errors.New("canonical selected source identity is absent")
		}
		sources[source.Id] = source
	}
	available := map[string]bool{}
	for _, source := range input.DraftContext.Contexts {
		canonical, ok := sources[source.ID]
		if !ok || canonical.Revision != source.Revision || available[source.ID] {
			return nil, errors.New("workflow source identity or revision differs from selected context")
		}
		if !strings.HasPrefix(canonical.Body, source.Excerpt) || !strings.HasPrefix(canonical.Title, source.Title) || !strings.HasPrefix(canonical.Kind, source.Kind) || !strings.HasPrefix(canonical.Status, source.Status) || source.MatchedEdits != canonical.MatchedEdits || source.FullMatch != canonical.FullMatch || source.MatchedPathExamples != len(canonical.MatchedPaths) || (!source.ExcerptTruncated && source.Excerpt != canonical.Body) {
			return nil, errors.New("workflow source excerpt or scope differs from selected context")
		}
		available[source.ID] = true
	}
	if len(available) != len(sources) {
		return nil, errors.New("workflow omitted a selected source identity")
	}
	output, ok := execution.GetOutput().AsInterface().(map[string]any)
	if !ok {
		return nil, errors.New("output unavailable")
	}
	resultRaw, err := json.Marshal(output["result"])
	if err != nil || len(resultRaw) > 60<<10 {
		return nil, errors.New("compact message output exceeds owner bounds")
	}
	var result stagedMessageCompactResult
	xmlOutput := false
	if resultText, ok := output["result"].(string); ok && strings.Contains(resultText, "<gct_message") {
		// New quick and deep declarations bind Agent Manager's raw final handoff
		// here. Older active revisions still return a structured JSON object,
		// which falls through to the compatibility decoder below.
		xmlOutput = true
		result, err = decodeStagedMessageXMLResult(resultText)
		if err != nil {
			return nil, err
		}
	} else if err := decodeStrictStagedMessageJSON(resultRaw, &result); err != nil {
		return nil, err
	}
	if canonical.FormatVersion == 4 && strings.TrimSpace(result.Body) == "" {
		if canonical.PriorResult == nil || strings.TrimSpace(canonical.PriorResult.Title) == "" || strings.TrimSpace(canonical.PriorResult.Body) == "" {
			return nil, errors.New("deep message body is empty")
		}
		// A continuation is allowed to improve a useful prior draft, never erase
		// it. Preserve that draft with an explicit limited result when the model
		// returns no message, while claiming only its already verified coverage.
		result.Title = canonical.PriorResult.Title
		result.Body = canonical.PriorResult.Body
		result.Trailers = []any{}
		result.SourceIDs = []string{}
		result.Unknowns = []string{"The continuation returned an empty message body; the previous draft was retained and no new themes are claimed."}
		result.CoveredFileIDs = nil
		priorPaths := map[string]bool{}
		for _, path := range canonical.PriorResult.GetCoverage().GetCoveredPaths() {
			priorPaths[path] = true
		}
		for index, file := range canonical.Snapshot.Files {
			if file != nil && priorPaths[file.Path] {
				result.CoveredFileIDs = append(result.CoveredFileIDs, index+1)
			}
		}
		result.MessageScope = "limited"
		result.MessageScopeExplanation = "The continuation produced no usable message, so the previous draft is retained while new themes remain unverified."
	}
	coverageLimit := stagedMessageDetailLimit
	maxBody, maxUnknowns, maxUnknownBytes := 8000, 31, 1000
	if canonical.FormatVersion >= 3 {
		coverageLimit = stagedmessages.MaxManifestFiles
		maxBody, maxUnknowns, maxUnknownBytes = 6000, 16, 500
	}
	switch {
	case strings.TrimSpace(result.Title) == "":
		return nil, errors.New("message title is empty")
	case len(result.Title) > 200:
		return nil, fmt.Errorf("message title is %d UTF-8 bytes; limit is 200", len(result.Title))
	case strings.ContainsAny(result.Title, "\r\n"):
		return nil, errors.New("message title contains a line break")
	case len(result.Body) > maxBody:
		return nil, fmt.Errorf("message body is %d UTF-8 bytes; limit is %d", len(result.Body), maxBody)
	case len(result.Trailers) != 0:
		return nil, fmt.Errorf("message returned %d trailers; trailers are not accepted", len(result.Trailers))
	case len(result.CoveredFileIDs) > coverageLimit && !xmlOutput:
		return nil, fmt.Errorf("message covers %d files; subject permits at most %d", len(result.CoveredFileIDs), coverageLimit)
	case len(result.SourceIDs) > 20:
		return nil, fmt.Errorf("message cites %d sources; limit is 20", len(result.SourceIDs))
	case len(result.Unknowns) > maxUnknowns:
		return nil, fmt.Errorf("message reports %d unknowns; limit is %d", len(result.Unknowns), maxUnknowns)
	}
	scope := v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_UNSPECIFIED
	if canonical.FormatVersion == 4 {
		if (input.DraftContext.ContractVersion != 4 && input.DraftContext.ContractVersion != 5) || strings.TrimSpace(result.MessageScopeExplanation) == "" || len(result.MessageScopeExplanation) > 1000 {
			return nil, errors.New("synthesis requires its explicit contract and bounded scope explanation")
		}
		switch result.MessageScope {
		case "whole_selection":
			scope = v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_WHOLE_SELECTION
		case "limited":
			scope = v1.StagedMessageScope_STAGED_MESSAGE_SCOPE_LIMITED
		default:
			return nil, errors.New("invalid synthesis message scope")
		}
	} else if result.MessageScope != "" || result.MessageScopeExplanation != "" {
		return nil, errors.New("legacy output cannot reinterpret message scope")
	}
	covered := map[int]bool{}
	invalidCoverageClaims := 0
	for _, id := range result.CoveredFileIDs {
		if !eligible[id] || covered[id] {
			if !xmlOutput {
				return nil, errors.New("unknown, duplicate or incompletely supplied covered file ID")
			}
			invalidCoverageClaims++
			continue
		}
		if xmlOutput && len(covered) >= coverageLimit {
			invalidCoverageClaims++
			continue
		}
		covered[id] = true
	}
	usedSources := map[string]bool{}
	for _, id := range result.SourceIDs {
		if !available[id] || usedSources[id] {
			return nil, errors.New("unknown or duplicate selected source")
		}
		usedSources[id] = true
	}
	for _, unknown := range result.Unknowns {
		if len(unknown) > maxUnknownBytes {
			return nil, errors.New("unknown disclosure exceeds bounds")
		}
	}
	coverage := &v1.StagedMessageCoverage{}
	for i, file := range canonical.Snapshot.Files {
		edits := max(file.EditCount, 1)
		coverage.TotalEdits += edits
		if covered[i+1] {
			coverage.CoveredPaths = append(coverage.CoveredPaths, file.Path)
			coverage.MatchedEdits += edits
		} else {
			coverage.UncoveredPaths = append(coverage.UncoveredPaths, file.Path)
		}
	}
	coverage.Partial = len(coverage.UncoveredPaths) > 0
	unknowns := []string{fmt.Sprintf("Drafting received representative file details for %d of %d staged files; %d files are not fully described. The immutable subject includes the entire selection.", len(input.DraftContext.Files), len(canonical.Snapshot.Files), len(coverage.UncoveredPaths))}
	if canonical.FormatVersion >= 3 {
		unknowns = []string{fmt.Sprintf("Deeper investigation supplied whole staged patches for %d files, in addition to previous verified draft coverage; %d of %d staged files remain not fully described.", len(evidence), len(coverage.UncoveredPaths), len(canonical.Snapshot.Files))}
	}
	if canonical.FormatVersion == 4 {
		unknowns = nil
	}
	unknowns = append(unknowns, result.Unknowns...)
	if invalidCoverageClaims > 0 {
		unknowns = append(unknowns, fmt.Sprintf("Ignored %d unsupported or duplicate detailed-coverage claims; only files backed by complete supplied patches are counted as covered.", invalidCoverageClaims))
	}
	suggestion := &v1.StagedMessageSuggestion{MessageScope: scope, MessageScopeExplanation: result.MessageScopeExplanation, Id: execution.Id, Title: result.Title, Body: result.Body, Coverage: coverage, SourceIds: result.SourceIDs, Unknowns: unknowns}
	canonical.InventoryEligibility = verifiedInventory
	stagedmessages.ConstrainSynthesisScope(canonical, suggestion)
	return suggestion, nil
}
