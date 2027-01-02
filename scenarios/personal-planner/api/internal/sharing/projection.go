package sharing

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	"google.golang.org/protobuf/proto"

	"personal-planner/internal/commitments"
	"personal-planner/internal/forecasts"
)

type InvalidDraft string

func (e InvalidDraft) Error() string { return string(e) }

func IsCode(value string) bool {
	return len(value) == 64 && strings.IndexFunc(value, func(c rune) bool {
		return !('0' <= c && c <= '9' || 'a' <= c && c <= 'f')
	}) < 0
}

func normalizeDraft(owner string, input *v.ShareDraft) (*v.ShareDraft, error) {
	if input == nil {
		return nil, InvalidDraft("choose a recipient, expiration, records and fields")
	}
	draft := proto.CloneOf(input)
	draft.RecipientCode = strings.ToLower(strings.TrimSpace(draft.RecipientCode))
	if !IsCode(draft.RecipientCode) || draft.RecipientCode == owner {
		return nil, InvalidDraft("enter another Planner account's recipient code")
	}
	if len(draft.Records) == 0 || len(draft.Records) > 50 {
		return nil, InvalidDraft("choose between one and 50 commitments")
	}
	slices.Sort(draft.Fields)
	draft.Fields = slices.Compact(draft.Fields)
	if len(draft.Fields) == 0 || draft.Fields[0] < v.SharedField_SHARED_FIELD_RESULT ||
		draft.Fields[len(draft.Fields)-1] > v.SharedField_SHARED_FIELD_HISTORY {
		return nil, InvalidDraft("choose supported fields to share")
	}
	seen := make(map[string]bool, len(draft.Records))
	for _, record := range draft.Records {
		id := record.GetCommitmentId()
		if id == "" || len(id) > 100 || seen[id] {
			return nil, InvalidDraft("choose distinct existing commitments")
		}
		seen[id] = true
		publicText := map[v.SharedField]*string{
			v.SharedField_SHARED_FIELD_RESULT:              &record.PublicResult,
			v.SharedField_SHARED_FIELD_COMPLETION_CRITERIA: &record.PublicCompletionCriteria,
			v.SharedField_SHARED_FIELD_REASON:              &record.PublicReason,
			v.SharedField_SHARED_FIELD_NOTE:                &record.PublicNote,
		}
		for field, value := range publicText {
			if !slices.Contains(draft.Fields, field) {
				*value = ""
				continue
			}
			*value = strings.TrimSpace(*value)
			if *value == "" || utf8.RuneCountInString(*value) > 500 {
				return nil, InvalidDraft("enter between one and 500 characters for every selected public text field")
			}
		}
		record.ProtoReflect().SetUnknown(nil)
	}
	draft.ProtoReflect().SetUnknown(nil)
	return draft, nil
}

func project(ctx context.Context, db *sql.Tx, ownerSubject string, draft *v.ShareDraft, clock schedule.Clock, at time.Time, allowMissing bool) (*v.ViewerProjection, error) {
	output := &v.ViewerProjection{}
	forecastByZone := make(map[string]map[string]string)
	for _, selection := range draft.Records {
		details, err := commitments.ReadShareDetails(ctx, db, selection.CommitmentId)
		if errors.Is(err, sql.ErrNoRows) {
			if allowMissing {
				continue
			}
			return nil, InvalidDraft("a selected commitment is no longer available")
		}
		if err != nil {
			return nil, err
		}
		record := &v.SharedCommitment{}
		for _, field := range draft.Fields {
			switch field {
			case v.SharedField_SHARED_FIELD_RESULT:
				record.Result = proto.String(selection.PublicResult)
			case v.SharedField_SHARED_FIELD_PROMISED_BOUNDARY:
				record.PromisedBoundary = &v.PromisedBoundary{Value: details.PromisedBoundary, Timezone: details.Timezone}
			case v.SharedField_SHARED_FIELD_STATUS:
				record.Status = proto.String(details.State)
			case v.SharedField_SHARED_FIELD_UPDATED_AT:
				record.UpdatedAtUnixSeconds = proto.Int64(details.UpdatedAt)
			case v.SharedField_SHARED_FIELD_FORECAST:
				dates, ok := forecastByZone[details.Timezone]
				if !ok {
					dates, err = forecasts.CommitmentFinishDates(ctx, db, clock, at, details.Timezone, ownerSubject)
					if err != nil {
						return nil, err
					}
					forecastByZone[details.Timezone] = dates
				}
				record.ForecastDate = proto.String(dates[selection.CommitmentId])
			case v.SharedField_SHARED_FIELD_COMPLETION_CRITERIA:
				record.CompletionCriteria = proto.String(selection.PublicCompletionCriteria)
			case v.SharedField_SHARED_FIELD_REASON:
				record.Reason = proto.String(selection.PublicReason)
			case v.SharedField_SHARED_FIELD_NOTE:
				record.Note = proto.String(selection.PublicNote)
			case v.SharedField_SHARED_FIELD_HISTORY:
				revisions, err := commitments.ReadShareRevisions(ctx, db, selection.CommitmentId)
				if err != nil {
					return nil, err
				}
				record.History = &v.SharedHistory{}
				for _, revision := range revisions {
					record.History.Revisions = append(record.History.Revisions, &v.SharedPromiseRevision{
						PromisedBoundary:      &v.PromisedBoundary{Value: revision.PromisedBoundary, Timezone: details.Timezone},
						RecordedAtUnixSeconds: revision.CreatedAt,
					})
				}
			}
		}
		output.Commitments = append(output.Commitments, record)
	}
	return output, nil
}
