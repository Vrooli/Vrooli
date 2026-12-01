package research

import (
	"fmt"
	"strconv"
	"strings"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
)

func (h *ProverHandoff) takeSandbox(patch *workspacev1.GetSandboxDiffResponse) error {
	if !patch.GetSuccess() || patch.GetSandboxId() != h.SandboxID || patch.GetPatchSha256() != digest(patch.GetUnifiedDiff()) {
		return fmt.Errorf("%w: sandbox patch identity or hash is unavailable", ErrProverUnavailable)
	}
	for _, file := range patch.GetFiles() {
		switch file.GetPath() {
		case proofPath:
			if h.Proof != "" {
				continue
			}
			text, err := addedProverFile(patch.GetUnifiedDiff(), file, maxProofBytes)
			if err != nil {
				return err
			}
			h.Proof, h.ProofSource = text, "sandbox/"+proofPath
		case checkpointPath:
			if h.Checkpoint != "" {
				continue
			}
			text, err := addedProverFile(patch.GetUnifiedDiff(), file, maxHandoffBytes)
			if err != nil {
				return err
			}
			h.Checkpoint, h.CheckpointSource = text, "sandbox/"+checkpointPath
		}
	}
	return nil
}

// These artifact names start absent in the canonical checkout. Recover their
// exact bytes from the owner-indexed patch for either a live or archived sandbox.
func addedProverFile(patch string, file *workspacev1.DiffFile, limit int) (string, error) {
	path := file.GetPath()
	invalid := fmt.Errorf("%w: expected complete, nonempty added text at %s", ErrProverUnavailable, path)
	if file.GetChangeType() != "added" || file.GetSize() <= 0 || file.GetSize() > int64(limit) {
		return "", invalid
	}
	qualified := "scenarios/math-research/" + path
	header := "\ndiff --git a/" + qualified + " b/" + qualified + "\n"
	_, body, found := strings.Cut("\n"+patch, header)
	if !found || strings.Contains(body, header) {
		return "", invalid
	}
	section, _, _ := strings.Cut(body, "\ndiff --git ")
	lines := strings.Split(strings.TrimSuffix(section, "\n"), "\n")
	if len(lines) < 5 || (lines[0] != "new file mode 100644" && lines[0] != "new file mode 100755") ||
		lines[1] != "--- /dev/null" || lines[2] != "+++ b/"+qualified || !strings.HasPrefix(lines[3], "@@ -0,0 +1") {
		return "", invalid
	}
	added := lines[4:]
	missingNewline := added[len(added)-1] == `\ No newline at end of file`
	if missingNewline {
		added = added[:len(added)-1]
	}
	if lines[3] != "@@ -0,0 +1,"+strconv.Itoa(len(added))+" @@" && !(len(added) == 1 && lines[3] == "@@ -0,0 +1 @@") {
		return "", invalid
	}
	var content strings.Builder
	for _, line := range added {
		if !strings.HasPrefix(line, "+") {
			return "", invalid
		}
		content.WriteString(line[1:])
		content.WriteByte('\n')
	}
	text := content.String()
	if missingNewline {
		text = strings.TrimSuffix(text, "\n")
	}
	if int64(len(text)) != file.GetSize() || !usableArtifact(text, limit) {
		return "", invalid
	}
	return text, nil
}
