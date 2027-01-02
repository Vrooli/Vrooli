package library

import "context"

type relationshipPreview struct {
	RecordSequence            int      `json:"record_sequence"`
	AssetKey                  string   `json:"asset_key"`
	RecordKind                string   `json:"record_kind"`
	Outcome                   string   `json:"outcome"`
	FailureCode               string   `json:"failure_code,omitempty"`
	ReferenceKind             string   `json:"reference_kind,omitempty"`
	ReferenceLabel            string   `json:"reference_label,omitempty"`
	ReferenceOutcome          string   `json:"reference_outcome,omitempty"`
	DestinationState          string   `json:"destination_state,omitempty"`
	MappedDestinationFolderID string   `json:"mapped_destination_folder_id,omitempty"`
	AvailableChoices          []string `json:"available_choices,omitempty"`
}

// Keep legacy reference and authored-value previews working. The v2 CLI sends
// complete lines so it never needs its own copy of the catalog's type rules.
func (r *SQLRepository) previewRecords(ctx context.Context, owner, library string, records []PhotoDataImportRecordInput, mappings []PhotoDataImportFolderMapping) ([]relationshipPreview, error) {
	if !validRecordBatch(records, maxPhotoDataImportRecordCount) || !validPhotoDataImportFolderMappings(mappings) {
		return nil, ErrInvalid
	}
	folders := transferMappings(mappings)
	rows := make([]relationshipPreview, len(records))
	indices := make(map[int]int, len(records))
	var refs []PhotoDataImportReference
	var values []PhotoDataImportAuthoredValue
	for i, line := range records {
		p := parseRecord(line)
		indices[p.RecordSequence] = i
		row := relationshipPreview{RecordSequence: p.RecordSequence, AssetKey: p.AssetKey, RecordKind: p.Kind, Outcome: "preflight_valid"}
		switch {
		case p.value == nil:
			row.Outcome, row.FailureCode = "unsupported_kind", "unknown_record_kind"
		case p.failure != "":
			row.Outcome, row.FailureCode = "invalid_record", p.failure
		default:
			refs, values = p.observations(folders, refs, values)
		}
		rows[i] = row
	}
	if len(refs) > 0 {
		results, err := r.PreviewPhotoDataImportReferences(ctx, owner, library, refs)
		if err != nil {
			return nil, err
		}
		for _, ref := range results {
			rows[indices[ref.RecordSequence]].reference(ref)
		}
	}
	if len(values) > 0 {
		results, err := r.PreviewPhotoDataImportAuthoredValues(ctx, owner, library, values)
		if err != nil {
			return nil, err
		}
		for _, value := range results {
			row := &rows[indices[value.RecordSequence]]
			row.Outcome, row.AvailableChoices = value.Outcome, value.AvailableChoices
		}
	}
	return rows, nil
}

func (p portableRecord) observations(folders map[string]string, refs []PhotoDataImportReference, values []PhotoDataImportAuthoredValue) ([]PhotoDataImportReference, []PhotoDataImportAuthoredValue) {
	ref := PhotoDataImportReference{RecordSequence: p.RecordSequence, AssetKey: p.AssetKey, RecordKind: p.Kind}
	value := PhotoDataImportAuthoredValue{RecordSequence: p.RecordSequence, AssetKey: p.AssetKey, Kind: p.Kind}
	switch v := p.value.(type) {
	case *locationLine:
		ref.ReferenceKind, ref.Label, ref.SourceArchived, ref.DestinationFolderID = "folder", v.FolderLabel, v.FolderArchived, folders[v.FolderLabel]
	case *tagLine:
		if p.origin != "" || !v.userTag() {
			return refs, values
		}
		ref.ReferenceKind, ref.Label = "tag", v.Label
	case *albumLine:
		ref.ReferenceKind, ref.Label = "album", v.Label
	case *subjectLine:
		ref.ReferenceKind, ref.Label, ref.SubjectKind = "subject", v.Label, v.Kind
	case *categoryLine:
		ref.ReferenceKind, ref.Label = "category", v.Category
	case *reviewLine:
		value.Review = &v.PhotoDataImportReviewValue
		return refs, append(values, value)
	case *overrideLine:
		value.CategoryOverride = &v.PhotoDataImportOverrideValue
		return refs, append(values, value)
	default:
		return refs, values
	}
	return append(refs, ref), values
}

func (row *relationshipPreview) reference(ref PhotoDataImportReferenceResult) {
	row.ReferenceKind, row.ReferenceLabel, row.ReferenceOutcome = ref.ReferenceKind, ref.Label, ref.Outcome
	row.DestinationState, row.MappedDestinationFolderID = ref.DestinationState, ref.DestinationFolderID
	switch ref.Outcome {
	case "missing_reference":
		if ref.ReferenceKind == "album" || ref.ReferenceKind == "tag" {
			row.Outcome, row.ReferenceOutcome = "will_create_reference", "will_create_on_apply"
		} else {
			row.Outcome = "unresolved_reference"
		}
	case "will_create_on_apply":
		row.Outcome = "will_create_reference"
	case "destination_conflict":
		row.Outcome = "destination_conflict"
	case "unsupported_reference":
		row.Outcome = "invalid_reference"
	}
}
