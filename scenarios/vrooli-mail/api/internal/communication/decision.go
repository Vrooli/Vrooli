package communication

import (
	"errors"
	"strings"
	"time"
)

// ReviewFile identifies review-only evidence. Content and MediaType are set
// together for bytes supplied directly by an independent human.
type ReviewFile struct {
	Name, Ref, SHA256 string
	Content           []byte
	MediaType         string
}

type RecipientCheck struct {
	Status, Details string
	CheckedAt       *time.Time
}

type DecisionContext struct {
	Question, Why, FollowUpOwner, OnReply, OnSilence string
	FollowUpAgentRunID                               string
	Verification                                     RecipientCheck
	NotifyAccountOwner                               bool
	ReviewFiles                                      []ReviewFile
	// OutgoingRefs has exactly one Hub packet reference per snapshot attachment,
	// in the same order. Content hashes and names always come from the snapshot.
	OutgoingRefs []string
	// OutgoingSourceRefs are internal account-scoped draft references. Only
	// OutgoingRefs (packet names) are projected into the Hub decision.
	OutgoingSourceRefs []string
}

var ErrInvalidDecision = errors.New("email decision context is incomplete")

// DecisionData projects the same validated snapshot used for its digest into
// Notification Hub's email-decision template. It does not submit an ask or
// confer approval. The sender must still compare the approved digest at use.
func DecisionData(snapshot Snapshot, review DecisionContext) (map[string]any, error) {
	digest, err := snapshot.Digest()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(review.Question) == "" || strings.TrimSpace(review.Why) == "" || strings.TrimSpace(review.FollowUpOwner) == "" || strings.TrimSpace(review.OnReply) == "" || strings.TrimSpace(review.OnSilence) == "" || strings.TrimSpace(review.Verification.Details) == "" || len(review.OutgoingRefs) != len(snapshot.Attachments) {
		return nil, ErrInvalidDecision
	}
	switch review.Verification.Status {
	case "verified", "partial":
		if review.Verification.CheckedAt == nil || review.Verification.CheckedAt.IsZero() {
			return nil, ErrInvalidDecision
		}
	case "unverified":
	default:
		return nil, ErrInvalidDecision
	}
	recipients := make([]any, 0, len(snapshot.To)+len(snapshot.Cc)+len(snapshot.Bcc))
	for _, group := range []struct {
		kind   string
		values []string
	}{{"to", snapshot.To}, {"cc", snapshot.Cc}, {"bcc", snapshot.Bcc}} {
		for _, value := range group.values {
			recipients = append(recipients, map[string]any{"kind": group.kind, "address": value})
		}
	}
	files := make([]any, 0, len(review.ReviewFiles))
	for _, f := range review.ReviewFiles {
		if strings.TrimSpace(f.Name) == "" || strings.TrimSpace(f.Ref) == "" || !validSHA256(f.SHA256) {
			return nil, ErrInvalidDecision
		}
		files = append(files, map[string]any{"name": f.Name, "ref": f.Ref, "sha256": f.SHA256})
	}
	attachments := make([]any, 0, len(snapshot.Attachments))
	for i, a := range snapshot.Attachments {
		// Hub template data uses protobuf Struct numbers (IEEE 754); do not
		// round a byte count when projecting the reviewed snapshot.
		if strings.TrimSpace(review.OutgoingRefs[i]) == "" || a.SizeBytes > 1<<53 {
			return nil, ErrInvalidDecision
		}
		attachments = append(attachments, map[string]any{"name": a.Filename, "ref": review.OutgoingRefs[i], "sha256": a.SHA256, "mediaType": a.MediaType, "disposition": a.Disposition, "contentId": a.ContentID, "sizeBytes": a.SizeBytes})
	}
	verification := map[string]any{"status": review.Verification.Status, "details": review.Verification.Details}
	if review.Verification.CheckedAt != nil && !review.Verification.CheckedAt.IsZero() {
		verification["checkedAt"] = review.Verification.CheckedAt.UTC().Format(time.RFC3339Nano)
	}
	references := make([]any, 0, len(snapshot.References))
	for _, ref := range snapshot.References {
		references = append(references, ref)
	}
	followUp := map[string]any{"owner": review.FollowUpOwner, "onReply": review.OnReply, "onSilence": review.OnSilence}
	if review.FollowUpAgentRunID != "" {
		if !validFollowUpRunID(review.FollowUpAgentRunID) {
			return nil, ErrInvalidDecision
		}
		followUp["agentRunId"] = review.FollowUpAgentRunID
	}
	if review.NotifyAccountOwner {
		followUp["notifyAccountOwner"] = true
	}
	return map[string]any{"question": review.Question, "accountId": snapshot.AccountID, "providerId": snapshot.ProviderID, "providerAccountId": snapshot.ProviderAccountID, "bindingId": snapshot.BindingID, "sender": snapshot.Sender, "recipients": recipients, "subject": snapshot.Subject, "body": snapshot.TextBody, "htmlBody": snapshot.HTMLBody, "threadId": snapshot.ThreadID, "inReplyTo": snapshot.InReplyTo, "references": references, "context": review.Why, "verification": verification, "reviewFiles": files, "attachments": attachments, "followUp": followUp, "revision": digest, "options": []any{map[string]any{"key": "approve", "label": "Approve this email", "effect": "Authorize this exact revision through Mail."}, map[string]any{"key": "decline", "label": "Do not send", "effect": "Keep the message unsent."}}}, nil
}

func validFollowUpRunID(id string) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
