package previewconfirmation

import (
	"regexp"
	"testing"

	humancontrol "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/human_control"
)

func TestReviewBindsTheExactCommandAndServerPreview(t *testing.T) {
	p := &humancontrol.MutationPreview{Operation: "repo.stage", RepositoryId: "7", ExpectedRevision: "first", SubjectDigest: "subject"}
	args := []string{"one", "two"}
	err := Parse(args).Verify(p)
	if err == nil {
		t.Fatal("a missing acknowledgement must not advance the mutation")
	}
	flag := regexp.MustCompile(`--confirm-preview=[a-f0-9]{64}`).FindString(err.Error())
	if flag == "" {
		t.Fatal("missing reviewed command token", err)
	}
	review := Parse(append(args, flag))
	if err := review.Verify(p); err != nil {
		t.Fatal(err)
	}
	for _, changed := range [][]string{{"two", "one", flag}, {"one", flag}, {"one", "two", "--confirm-preview="}, {"one", flag, "two"}} {
		if Parse(changed).Verify(p) == nil {
			t.Errorf("accepted changed arguments %v", changed)
		}
	}
	p.ExpectedRevision = "second"
	if review.Verify(p) == nil {
		t.Fatal("accepted a stale revision")
	}
	p.ExpectedRevision = "first"
	p.Operation = "repo.unstage"
	if review.Verify(p) == nil {
		t.Fatal("accepted a different operation")
	}
	if review.Verify(nil) == nil {
		t.Fatal("accepted an unavailable preview")
	}
}
