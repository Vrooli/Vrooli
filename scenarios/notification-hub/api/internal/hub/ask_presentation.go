package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"
)

// OpenAskPresentationPatch changes the explanatory copy or classification.
type OpenAskPresentationPatch struct {
	Question         *string           `json:"question"`
	OptionLabels     map[string]string `json:"option_labels"`
	QuestionPrompts  map[string]string `json:"question_prompts"`
	DecisionKind     *string           `json:"decision_kind"`
	DecisionFamily   *string           `json:"decision_family"`
	DecisionCause    *string           `json:"decision_cause"`
	BigPicture       *string           `json:"big_picture"`
	TechnicalDetails *string           `json:"technical_details"`
	ExplainerSHA256  *string           `json:"explainer_sha256"`
	ExtendTo         *string           `json:"extend_to"`
}

// PatchOpenAskPresentation revises an exact open direct decision.
func (s *Service) PatchOpenAskPresentation(ctx context.Context, id string, revision int, patch OpenAskPresentationPatch) error {
	if patch.Question == nil && len(patch.OptionLabels) == 0 && len(patch.QuestionPrompts) == 0 && patch.DecisionKind == nil && patch.BigPicture == nil && patch.TechnicalDetails == nil && patch.ExplainerSHA256 == nil && patch.DecisionFamily == nil && patch.DecisionCause == nil && patch.ExtendTo == nil {
		return fmt.Errorf("%w: give at least one presentation field", ErrInvalidArgument)
	}
	var page AskAttachment
	var pageHTML []byte
	if patch.ExplainerSHA256 != nil {
		hash := normalizeBlobHash(*patch.ExplainerSHA256)
		if hash == "" {
			return fmt.Errorf("%w: give an uploaded explainer SHA-256", ErrInvalidArgument)
		}
		html, err := s.ReadAttachmentBlob(ctx, hash, MaxExplainerBytes)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrBlobTooLarge) || (err == nil && !htmlStartPattern.Match(html)) {
			return fmt.Errorf("%w: explainer must be an uploaded HTML document of at most 2 MiB", ErrInvalidArgument)
		}
		if err != nil {
			return err
		}
		pages, _, err := s.resolveAttachments(ctx, []AskAttachment{{Name: "explainer.html", Kind: AttachmentFile, Role: AttachmentRoleExplainer, SHA256: hash}}, false)
		if err != nil {
			return err
		}
		if len(pages) != 1 {
			return fmt.Errorf("%w: explainer upload is unavailable", ErrInvalidArgument)
		}
		page = pages[0]
		pageHTML = html
	}
	tx, err := s.beginWriteTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ask, err := openPresentationAsk(ctx, tx, id)
	if err != nil {
		return err
	}
	if ask.RevisionCount != revision {
		return ErrDecisionRevisionConflict
	}
	question := ask.Question
	if patch.Question != nil {
		question = strings.TrimSpace(*patch.Question)
		if question == "" {
			return fmt.Errorf("%w: question cannot be empty", ErrInvalidArgument)
		}
	}
	options := ask.Options
	var updatedOptionsJSON any
	if len(patch.OptionLabels) > 0 {
		options = append([]AskOption(nil), ask.Options...)
		changed, matched := false, 0
		for i := range options {
			label, ok := patch.OptionLabels[options[i].Key]
			if !ok {
				continue
			}
			matched++
			label = strings.TrimSpace(label)
			if label == "" || len(label) > maxAskOptionLabel {
				return fmt.Errorf("%w: option labels must have 1–%d bytes", ErrInvalidArgument, maxAskOptionLabel)
			}
			changed = changed || options[i].Label != label
			options[i].Label = label
		}
		if matched != len(patch.OptionLabels) {
			return fmt.Errorf("%w: option label refers to an unknown key", ErrInvalidArgument)
		}
		if changed {
			encoded, err := json.Marshal(options)
			if err != nil {
				return err
			}
			updatedOptionsJSON = string(encoded)
		}
	}
	deadline := ask.Deadline
	var oldDeadline, nextDeadline time.Time
	if patch.ExtendTo != nil {
		next, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(*patch.ExtendTo))
		oldDeadline, err = time.Parse(time.RFC3339Nano, ask.Deadline)
		if parseErr != nil || err != nil || ask.State != AskPending || !next.After(s.clock.Now()) || next.Before(oldDeadline) {
			return fmt.Errorf("%w: extend_to requires a pending decision and a future RFC 3339 time at or after its current deadline", ErrInvalidArgument)
		}
		nextDeadline = next
		deadline = storedTime(next)
	}
	family, cause := ask.DecisionFamily, ask.DecisionCause
	if patch.DecisionFamily != nil {
		family = strings.TrimSpace(*patch.DecisionFamily)
	}
	if patch.DecisionCause != nil {
		cause = normalizeExplanation(*patch.DecisionCause)
	}
	if patch.DecisionFamily != nil || patch.DecisionCause != nil {
		if err := validateDecisionFamily(family, cause, true); err != nil {
			return err
		}
	}
	kind, bigPicture, technicalDetails := ask.DecisionKind, ask.BigPicture, ask.TechnicalDetails
	if patch.DecisionKind != nil {
		kind = strings.ToLower(strings.TrimSpace(*patch.DecisionKind))
		switch kind {
		case "judge", "approve", "review", "do":
		default:
			return fmt.Errorf("%w: decision kind must be judge, approve, review, or do", ErrInvalidArgument)
		}
	}
	if patch.BigPicture != nil {
		bigPicture = normalizeExplanation(*patch.BigPicture)
	}
	if patch.TechnicalDetails != nil {
		technicalDetails = normalizeExplanation(*patch.TechnicalDetails)
	}
	attachmentsChanged := false
	if page.SHA256 != "" {
		attachments, err := loadAttachmentsFrom(ctx, tx, ask.ID)
		if err != nil {
			return err
		}
		index := -1
		var bytes int64
		for i, attachment := range attachments {
			if attachment.Role == AttachmentRoleExplainer && attachment.Kind == AttachmentFile {
				index = i
			}
			bytes += attachmentBytes(attachment)
		}
		if index < 0 {
			return fmt.Errorf("%w: this decision has no existing explainer to replace", ErrInvalidArgument)
		}
		old := attachments[index]
		if old.SHA256 != page.SHA256 {
			for _, question := range ask.Questions {
				if question.SectionsFrom == old.Name {
					return fmt.Errorf("%w: an answer question follows this explainer", ErrInvalidArgument)
				}
			}
			if bytes-old.SizeBytes+page.SizeBytes > maxAskAttachmentBytes {
				return fmt.Errorf("%w: replacement exceeds the decision's attachment budget", ErrInvalidArgument)
			}
			page.Name, page.Label = old.Name, old.Label
			attachments[index] = page
			spec := specFromAsk(ask, attachments)
			spec.Question = question
			spec.Options = options
			spec.BigPicture, spec.TechnicalDetails = bigPicture, technicalDetails
			spec.DecisionFamily, spec.DecisionCause = family, cause
			packetAttachments := make([]PacketAttachment, 0, len(attachments))
			for _, attachment := range attachments {
				packetAttachments = append(packetAttachments, PacketAttachment{Name: attachment.Name, SourcePath: attachment.SourcePath})
			}
			explainer := &PacketExplainer{
				Field: fmt.Sprintf("attachments[%d]", index), Name: page.Name,
				MediaType: page.MediaType, Size: page.SizeBytes, HTML: pageHTML,
			}
			for _, warning := range CheckPacket(spec, packetAttachments, explainer) {
				switch warning.Code {
				case WarnExplainerRestates, WarnPageUnreadable, WarnExplainerUnknownAttachment, WarnExplainerNetwork:
					return fmt.Errorf("%w: %s", ErrInvalidArgument, warning.Message)
				}
			}
			if err := replaceAttachmentsTx(ctx, tx, ask.ID, attachments); err != nil {
				return err
			}
			attachmentsChanged = true
		}
	}
	var updatedQuestionsJSON any
	if len(patch.QuestionPrompts) > 0 {
		questions := append([]AskQuestion(nil), ask.Questions...)
		changed, matched := false, 0
		for i := range questions {
			prompt, ok := patch.QuestionPrompts[questions[i].ID]
			if !ok {
				continue
			}
			matched++
			prompt = strings.TrimSpace(prompt)
			if err := checkText("form question prompt", prompt, 1, maxQuestionPrompt); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
			}
			if questions[i].Prompt != prompt {
				questions[i].Prompt = prompt
				changed = true
			}
		}
		if matched != len(patch.QuestionPrompts) {
			return fmt.Errorf("%w: form question prompt refers to an unknown ID", ErrInvalidArgument)
		}
		if changed {
			updatedQuestionsJSON = encodeQuestions(questions)
		}
	}
	if !attachmentsChanged && updatedQuestionsJSON == nil && updatedOptionsJSON == nil && ask.Question == question && ask.DecisionKind == kind && ask.BigPicture == bigPicture && ask.TechnicalDetails == technicalDetails && ask.DecisionFamily == family && ask.DecisionCause == cause && ask.Deadline == deadline {
		return nil
	}
	notification, err := notificationByIDTx(ctx, tx, ask.NotificationID)
	if err != nil {
		return err
	}
	now := storedTime(s.clock.Now().UTC())
	changes := presentationChangeLabels(ask, kind, family, cause, attachmentsChanged)
	if updatedOptionsJSON != nil {
		changes = append(changes, "options")
	}
	if updatedQuestionsJSON != nil {
		changes = append(changes, "questions")
	}
	if err := insertRevisionTx(ctx, tx, ask, notification, now, changes); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE asks SET question=?, options_json=COALESCE(?,options_json), questions_json=COALESCE(?,questions_json), decision_kind=?, big_picture=?, technical_details=?, decision_family=?, decision_cause=?, deadline=?, quality_grade='', quality_report='', revision_count=revision_count+1, updated_at=? WHERE id=?`, question, updatedOptionsJSON, updatedQuestionsJSON, kind, bigPicture, technicalDetails, family, cause, deadline, now, ask.ID)
	if err != nil {
		return err
	}
	if deadline != ask.Deadline || question != ask.Question || updatedOptionsJSON != nil {
		spec := specFromAsk(ask, nil)
		if patch.ExtendTo == nil {
			oldDeadline, _ = time.Parse(time.RFC3339Nano, ask.Deadline)
			nextDeadline = oldDeadline
		}
		spec.DefaultAnswer, spec.Deadline = ask.DefaultAnswer, oldDeadline
		body, title := notification.Body, notification.Title
		if body == renderAskBody(spec) {
			spec.Question, spec.Deadline, spec.Options = question, nextDeadline, options
			body = renderAskBody(spec)
		} else if question != ask.Question {
			firstLine, remaining, multiline := strings.Cut(body, "\n")
			if firstLine == ask.Question {
				body = question
				if multiline {
					body += "\n" + remaining
				}
			}
		}
		if title == ask.Question {
			title = question
		}
		if body != notification.Body || title != notification.Title {
			if _, err := tx.ExecContext(ctx, `UPDATE notifications SET title=?, body=?, updated_at=? WHERE id=?`, title, body, now, notification.ID); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	regradeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, _, err := s.ReassessStoredAsk(regradeCtx, ask.ID); err != nil {
		s.log.Printf("readiness: revise presentation %s: %v", ask.ID, err)
	}
	return nil
}

func presentationChangeLabels(ask AskRecord, kind, family, cause string, explainerChanged bool) []string {
	var changes []string
	if ask.DecisionKind != kind {
		changes = append(changes, "decision_kind")
	}
	if ask.DecisionFamily != family || ask.DecisionCause != cause {
		changes = append(changes, "decision_family")
	}
	if explainerChanged {
		changes = append(changes, "explainer")
	}
	return changes
}

// OpenAskPresentationRevision returns only the revision of an editable decision.
func (s *Service) OpenAskPresentationRevision(ctx context.Context, id string) (int, error) {
	ask, err := openPresentationAsk(ctx, s.db, id)
	return ask.RevisionCount, err
}

const editablePresentationWhere = `a.source_event_type='' AND a.kind='decision' AND a.state IN ('pending','escalated')`

// ResolveOpenAskPresentation resolves one known subject in the configured inbox.
func (s *Service) ResolveOpenAskPresentation(ctx context.Context, subject string) (string, int, error) {
	subject = strings.TrimSpace(subject)
	if !operatordecision.SubjectKeyRule.MatchString(subject) {
		return "", 0, fmt.Errorf("%w: subject_key is invalid", ErrInvalidArgument)
	}
	recipient := s.ResolveRecipient(ctx)
	if recipient == "" {
		return "", 0, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, askSelect+` WHERE `+editablePresentationWhere+
		` AND a.subject_key=? AND EXISTS (SELECT 1 FROM notifications n WHERE n.id=a.notification_id AND n.requested_by=?) LIMIT 2`, subject, recipient)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", 0, err
		}
		return "", 0, ErrNotFound
	}
	ask, err := scanAsk(rows)
	if err != nil {
		return "", 0, err
	}
	if rows.Next() {
		return "", 0, ErrAskIdentityConflict
	}
	if err := rows.Err(); err != nil {
		return "", 0, err
	}
	if ask.ProviderDecisionContext != nil {
		return "", 0, ErrNotFound
	}
	return ask.ID, ask.RevisionCount, nil
}

func openPresentationAsk(ctx context.Context, db dbTx, id string) (AskRecord, error) {
	ask, err := scanAsk(db.QueryRowContext(ctx, askSelect+` WHERE a.id=? AND `+editablePresentationWhere, strings.TrimSpace(id)))
	if err != nil {
		return AskRecord{}, err
	}
	if ask.ProviderDecisionContext != nil {
		return AskRecord{}, ErrNotFound
	}
	return ask, nil
}
