package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	CodeTaskSourceIdentityPurpose      = "local-coding-benchmark-fixture/v1"
	CodeTaskSourceSubjectDigestVersion = "agent-manager-source-author-hmac/v1"
)

// CodeTaskSourceIdentityBinding is the exact metadata scope the owner receipt
// attests. It intentionally contains hashes and repository references only.
type CodeTaskSourceIdentityBinding struct {
	Purpose              string `json:"purpose"`
	RunID                string `json:"run_id"`
	EventID              string `json:"event_id"`
	Sequence             uint64 `json:"sequence"`
	ConversationID       string `json:"conversation_id"`
	MessageSHA256        string `json:"message_sha256"`
	TaskSpecSHA256       string `json:"task_spec_sha256"`
	RepositoryID         string `json:"repository_id"`
	RepositoryRevision   string `json:"repository_revision"`
	RepositoryTreeSHA256 string `json:"repository_tree_sha256"`
}

// CodeTaskSourceIdentityReceipt is safe to persist in corpus lineage: the
// actor is represented by an owner-keyed HMAC digest, and receipt integrity is
// separately HMAC-bound to this exact task/run/repository tuple.
type CodeTaskSourceIdentityReceipt struct {
	Binding                    CodeTaskSourceIdentityBinding `json:"binding"`
	ActorSubjectSHA256         string                        `json:"actor_subject_sha256"`
	ActorSubjectDigestVersion  string                        `json:"actor_subject_digest_version"`
	ActorIdentityReceiptID     string                        `json:"actor_identity_receipt_id"`
	ActorIdentityReceiptSHA256 string                        `json:"actor_identity_receipt_sha256"`
}

func CodeTaskSourceSubjectDigest(secret []byte, subject string) (string, error) {
	if len(secret) < 32 || strings.TrimSpace(subject) == "" {
		return "", fmt.Errorf("identity secret and verified subject are required")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(CodeTaskSourceSubjectDigestVersion + "\x00"))
	_, _ = mac.Write([]byte(subject))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func IssueCodeTaskSourceIdentityReceipt(secret []byte, binding CodeTaskSourceIdentityBinding, actorSubjectSHA256 string) (CodeTaskSourceIdentityReceipt, error) {
	if len(secret) < 32 || binding.Purpose != CodeTaskSourceIdentityPurpose ||
		strings.TrimSpace(binding.RunID) == "" || strings.TrimSpace(binding.EventID) == "" || strings.TrimSpace(binding.ConversationID) == "" ||
		!validDigest(binding.MessageSHA256) || binding.MessageSHA256 == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" || !validDigest(binding.TaskSpecSHA256) || binding.TaskSpecSHA256 != binding.MessageSHA256 ||
		strings.TrimSpace(binding.RepositoryID) == "" || !validGitRevision(binding.RepositoryRevision) || !validDigest(binding.RepositoryTreeSHA256) ||
		!validDigest(actorSubjectSHA256) {
		return CodeTaskSourceIdentityReceipt{}, fmt.Errorf("invalid source identity receipt binding")
	}
	canonical, err := json.Marshal(struct {
		Version                   string                        `json:"version"`
		Binding                   CodeTaskSourceIdentityBinding `json:"binding"`
		ActorSubjectSHA256        string                        `json:"actor_subject_sha256"`
		ActorSubjectDigestVersion string                        `json:"actor_subject_digest_version"`
	}{Version: "agent-manager-code-task-source-identity/v1", Binding: binding, ActorSubjectSHA256: actorSubjectSHA256, ActorSubjectDigestVersion: CodeTaskSourceSubjectDigestVersion})
	if err != nil {
		return CodeTaskSourceIdentityReceipt{}, fmt.Errorf("encode source identity receipt binding: %w", err)
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte("agent-manager/code-task-source-identity-receipt/v1\x00"))
	_, _ = mac.Write(canonical)
	return CodeTaskSourceIdentityReceipt{
		Binding: binding, ActorSubjectSHA256: actorSubjectSHA256,
		ActorSubjectDigestVersion:  CodeTaskSourceSubjectDigestVersion,
		ActorIdentityReceiptID:     "am-source-identity-v1:" + binding.EventID,
		ActorIdentityReceiptSHA256: hex.EncodeToString(mac.Sum(nil)),
	}, nil
}

func validDigest(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validGitRevision(value string) bool {
	if (len(value) != 40 && len(value) != 64) || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
