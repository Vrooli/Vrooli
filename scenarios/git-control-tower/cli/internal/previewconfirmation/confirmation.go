// Package previewconfirmation binds a human CLI acknowledgement to the reviewed
// command and server preview. The server independently verifies human authority
// and issues the one-time intent only after this acknowledgement.
package previewconfirmation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	humancontrol "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/human_control"
)

const flag = "--confirm-preview="

type Review struct {
	Args            []string
	acknowledgement string
}

func Parse(args []string) Review {
	// Only an appended acknowledgement is consumed, so other arguments stay
	// byte-for-byte identical between the preview and its confirmation.
	r := Review{Args: args}
	if len(args) > 0 && strings.HasPrefix(args[len(args)-1], flag) {
		r.Args = args[:len(args)-1]
		r.acknowledgement = strings.TrimPrefix(args[len(args)-1], flag)
	}
	return r
}

func (r Review) Verify(p *humancontrol.MutationPreview) error {
	if p.GetOperation() == "" || p.GetSubjectDigest() == "" {
		return fmt.Errorf("server returned an incomplete mutation preview")
	}
	fields := []string{p.RepositoryId, p.RepositoryPath, p.Branch, p.Operation, p.ExpectedRevision, p.SubjectDigest, p.SubjectContext}
	payload, err := json.Marshal(append(fields, r.Args...))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	expected := hex.EncodeToString(digest[:])
	if r.acknowledgement != expected {
		return fmt.Errorf("review the preview above, then repeat the same command with %s%s appended", flag, expected)
	}
	return nil
}
