package communication

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// BuildDecisionAsk builds a Hub decision without sending it. Packet blobs must
// already be uploaded to Hub. Before submission, the caller must use CheckAsk,
// inspect its findings, and persist the proposal-to-ask binding. An approval
// applies only after Mail rechecks that binding and the current snapshot.
func BuildDecisionAsk(proposalID string, snapshot Snapshot, review DecisionContext, deadline time.Time, packet []*conversations.AskAttachment) (*conversations.AskRequest, error) {
	if strings.TrimSpace(proposalID) == "" || deadline.IsZero() {
		return nil, ErrInvalidDecision
	}
	data, err := DecisionData(snapshot, review)
	if err != nil {
		return nil, err
	}
	if err := validatePacketFiles(data, packet); err != nil {
		return nil, err
	}
	sealedPacket := make([]*conversations.AskAttachment, 0, len(packet))
	for _, attachment := range packet {
		sealedPacket = append(sealedPacket, proto.Clone(attachment).(*conversations.AskAttachment))
	}
	templateData, err := structpb.NewStruct(data)
	if err != nil {
		return nil, ErrInvalidDecision
	}
	answerWindow := "deadline"
	request := &conversations.AskRequest{
		Question: review.Question, Deadline: deadline.UTC().Format(time.RFC3339Nano), SensitivityLabel: "private",
		Kind: "decision", TemplateName: "email-decision", TemplateData: templateData,
		Options:     []*conversations.AskOption{{Key: "approve", Label: "Approve this email"}, {Key: "decline", Label: "Do not send"}},
		Attachments: sealedPacket, AnswerWindow: &answerWindow,
	}
	// Bind idempotency to the full serialized request, not just the message
	// digest: changes to context, files, deadline or choices are new terms.
	key, err := decisionIdempotencyKey(proposalID, request)
	if err != nil {
		return nil, ErrInvalidDecision
	}
	request.IdempotencyKey = key
	return request, nil
}

func decisionIdempotencyKey(proposalID string, request *conversations.AskRequest) (string, error) {
	copyRequest := proto.Clone(request).(*conversations.AskRequest)
	copyRequest.IdempotencyKey = ""
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(copyRequest)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte("vrooli-mail-ask-v1\x00"))
	h.Write([]byte(proposalID))
	h.Write([]byte{0})
	h.Write(encoded)
	return "mail-" + hex.EncodeToString(h.Sum(nil)), nil
}

func validatePacketFiles(data map[string]any, packet []*conversations.AskAttachment) error {
	byName := make(map[string]*conversations.AskAttachment, len(packet))
	for _, a := range packet {
		if a == nil || a.Name == "" || strings.Contains(a.Name, "/") || byName[a.Name] != nil || a.Role == conversations.AskAttachment_ROLE_EXPLAINER {
			return ErrInvalidDecision
		}
		byName[a.Name] = a
	}
	for _, field := range []string{"reviewFiles", "attachments"} {
		files, _ := data[field].([]any)
		for _, item := range files {
			f, ok := item.(map[string]any)
			if !ok {
				return ErrInvalidDecision
			}
			ref, _ := f["ref"].(string)
			digest, _ := f["sha256"].(string)
			name, path, _ := strings.Cut(ref, "/")
			attachment := byName[name]
			if attachment == nil {
				return ErrInvalidDecision
			}
			matched := false
			if attachment.Kind == conversations.AskAttachment_KIND_FILE && path == "" && attachment.Sha256 == digest {
				matched = true
			}
			if attachment.Kind == conversations.AskAttachment_KIND_FOLDER && path != "" {
				for _, entry := range attachment.Entries {
					if entry != nil && entry.Path == path && entry.Sha256 == digest {
						matched = true
						break
					}
				}
			}
			if !matched {
				return errors.New("email decision file is missing or has a different digest")
			}
		}
	}
	return nil
}
