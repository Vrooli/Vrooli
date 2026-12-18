package identity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCodeTaskSourceIdentityDigestAndReceiptAreKeyedAndBodyFree(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	subject := "private-human-subject-42"
	digest, err := CodeTaskSourceSubjectDigest(key, subject)
	if err != nil {
		t.Fatal(err)
	}
	if digest == subject || len(digest) != 64 {
		t.Fatalf("subject digest=%q", digest)
	}
	other, err := CodeTaskSourceSubjectDigest([]byte("abcdef0123456789abcdef0123456789"), subject)
	if err != nil {
		t.Fatal(err)
	}
	if digest == other {
		t.Fatal("digest must be keyed by Agent Manager identity secret")
	}
	h := strings.Repeat("a", 64)
	binding := CodeTaskSourceIdentityBinding{
		Purpose: CodeTaskSourceIdentityPurpose, RunID: "00000000-0000-4000-8000-000000000001",
		EventID: "00000000-0000-4000-8000-000000000002", Sequence: 7,
		ConversationID: "00000000-0000-4000-8000-000000000003",
		MessageSHA256:  h, TaskSpecSHA256: h, RepositoryID: "vrooli",
		RepositoryRevision: strings.Repeat("b", 40), RepositoryTreeSHA256: strings.Repeat("c", 64),
	}
	receipt, err := IssueCodeTaskSourceIdentityReceipt(key, binding, digest)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{subject, "PRIVATE TASK BODY"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("receipt disclosed %q", forbidden)
		}
	}
	changed := binding
	changed.RepositoryRevision = strings.Repeat("d", 40)
	changedReceipt, err := IssueCodeTaskSourceIdentityReceipt(key, changed, digest)
	if err != nil {
		t.Fatal(err)
	}
	if changedReceipt.ActorIdentityReceiptSHA256 == receipt.ActorIdentityReceiptSHA256 {
		t.Fatal("receipt signature did not bind repository revision")
	}
	changed = binding
	changed.TaskSpecSHA256 = strings.Repeat("e", 64)
	if _, err := IssueCodeTaskSourceIdentityReceipt(key, changed, digest); err == nil {
		t.Fatal("receipt accepted a task digest different from the source message digest")
	}
}
