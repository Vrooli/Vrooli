package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmailDecisionCoverMustMatchPage(t *testing.T) {
	spec := AskSpec{Kind: "decision", Question: "Send?", Options: []AskOption{{Key: "approve", Label: "Approve"}, {Key: "decline", Label: "Decline"}}, TemplateData: map[string]any{
		"question": "Send?", "options": []any{map[string]any{"key": "approve", "label": "Approve"}, map[string]any{"key": "decline", "label": "Decline"}},
	}}
	if err := validateEmailTemplateCover(spec); err != nil {
		t.Fatal(err)
	}
	spec.TemplateData["question"] = "Different question?"
	if err := validateEmailTemplateCover(spec); err == nil {
		t.Fatal("mismatched question accepted")
	}
	spec.TemplateData["question"] = spec.Question
	spec.TemplateData["options"].([]any)[0].(map[string]any)["label"] = "Different label"
	if err := validateEmailTemplateCover(spec); err == nil {
		t.Fatal("mismatched option accepted")
	}
}

func TestEmailDecisionSchemaRequiresCheckDate(t *testing.T) {
	dir, err := notificationHubKitDir()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "samples", "email-decision.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err := json.Unmarshal(content, &data); err != nil {
		t.Fatal(err)
	}
	if _, err := RenderKitTemplate(emailDecisionTemplate, data); err != nil {
		t.Fatal(err)
	}
	delete(data["verification"].(map[string]any), "checkedAt")
	if _, err := RenderKitTemplate(emailDecisionTemplate, data); err == nil {
		t.Fatal("partial verification without a date was accepted")
	}
}

func TestEmailDecisionShowsOptionalAgentRunWithoutImplyingAuthority(t *testing.T) {
	dir, err := notificationHubKitDir()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "samples", "email-decision.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]any
	if err = json.Unmarshal(content, &data); err != nil {
		t.Fatal(err)
	}
	follow := data["followUp"].(map[string]any)
	follow["agentRunId"] = "run-123"
	rendered, err := RenderKitTemplate(emailDecisionTemplate, data)
	if err != nil || !strings.Contains(rendered, "run-123") || !strings.Contains(rendered, "not automatically woken or granted access") {
		t.Fatalf("agent target missing from review: %v", err)
	}
	follow["agentRunId"] = "../other"
	if _, err = RenderKitTemplate(emailDecisionTemplate, data); err == nil {
		t.Fatal("unsafe run ID accepted")
	}
}

func TestEmailDecisionFilesMustMatchSealedAttachments(t *testing.T) {
	const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	file := func(ref, digest string) map[string]any { return map[string]any{"ref": ref, "sha256": digest} }
	spec := AskSpec{TemplateName: emailDecisionTemplate, TemplateData: map[string]any{
		"reviewFiles": []any{file("review/document.pdf", hash)}, "attachments": []any{file("outgoing.pdf", hash)},
	}, Attachments: []AskAttachment{
		{Name: "review", Kind: AttachmentFolder, Entries: []AskAttachmentEntry{{Path: "document.pdf", SHA256: hash}}},
		{Name: "outgoing.pdf", Kind: AttachmentFile, SHA256: hash},
	}}
	if got := checkEmailAttachments(spec); len(got) != 0 {
		t.Fatalf("matching attachments: %+v", got)
	}
	spec.Attachments[0].Entries[0].SHA256 = "different"
	spec.Attachments[1].Role = AttachmentRoleExplainer
	warnings := checkEmailAttachments(spec)
	if len(warnings) != 2 {
		t.Fatalf("expected two blocking warnings: %+v", warnings)
	}
	for _, w := range warnings {
		if w.Severity != WarningBlocking {
			t.Fatalf("not blocking: %+v", w)
		}
	}
}
