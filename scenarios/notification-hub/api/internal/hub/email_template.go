package hub

import (
	"fmt"
	"strings"
)

const emailDecisionTemplate = "email-decision"

// The visible decision and answer bar must describe the same choice. This
// check does not establish that the Mail revision digest is authentic; Mail
// must verify the approved snapshot before any provider action.
func validateEmailTemplateCover(spec AskSpec) error {
	data := spec.TemplateData
	options, _ := data["options"].([]any)
	if spec.Kind != "decision" || data["question"] != spec.Question || len(options) != len(spec.Options) {
		return fmt.Errorf("%w: email decision page must match its cover question and options", ErrInvalidArgument)
	}
	for i, option := range spec.Options {
		value, _ := options[i].(map[string]any)
		if value["key"] != option.Key || value["label"] != option.Label {
			return fmt.Errorf("%w: email decision option %d differs from its cover", ErrInvalidArgument, i+1)
		}
	}
	return nil
}

// checkEmailAttachments ensures each visible file opens the exact bytes in the
// sealed packet. Review files and proposed outgoing attachments remain separate
// presentation lists, although the same file may intentionally appear in both.
func checkEmailAttachments(spec AskSpec) []PacketWarning {
	if spec.TemplateName != emailDecisionTemplate {
		return nil
	}
	var warnings []PacketWarning
	for _, field := range []string{"reviewFiles", "attachments"} {
		files, _ := spec.TemplateData[field].([]any)
		for i, value := range files {
			file, _ := value.(map[string]any)
			ref, _ := file["ref"].(string)
			digest, _ := file["sha256"].(string)
			name, path, _ := strings.Cut(ref, "/")
			matched := false
			for _, attachment := range spec.Attachments {
				if attachment.Name != name || attachment.Role == AttachmentRoleExplainer {
					continue
				}
				if attachment.Kind == AttachmentFile && path == "" && attachment.SHA256 == digest {
					matched = true
				}
				if attachment.Kind == AttachmentFolder && path != "" {
					for _, entry := range attachment.Entries {
						if entry.Path == path && entry.SHA256 == digest {
							matched = true
							break
						}
					}
				}
			}
			if !matched {
				warnings = append(warnings, PacketWarning{Code: "email_attachment_mismatch", Field: fmt.Sprintf("template_data.%s[%d]", field, i), Severity: WarningBlocking, Message: "Attach the exact file and digest declared in the email review."})
			}
		}
	}
	return warnings
}
