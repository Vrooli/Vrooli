package hub_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	hub "notification-hub/internal/hub"
)

func TestPacketCheckFeatureDecisionFromStoredAttachments(t *testing.T) {
	for _, scenario := range []string{"valid", "disabled", "unreadable", "missing image"} {
		env := newAttachmentEnv(t)
		card, raw, page := hub.FeatureDecisionFixture(t)
		switch scenario {
		case "missing image":
			page = strings.Replace(page, "<img ", "<img hidden ", 1)
		case "unreadable":
			raw = "{"
		case "disabled":
			page = strings.Replace(page, "<button ", "<button disabled ", 1)
		}
		html := env.file(t, "decision.html", page)
		html.Role = hub.AttachmentRoleExplainer
		spec := subjectSpec(env.now, "feature-card")
		spec.SubjectKey, spec.Question, spec.Options = card.SubjectKey, card.Question, card.Options
		spec.Recommended, spec.RecommendationReason = card.Recommended, card.RecommendationReason
		spec.Attachments = []hub.AskAttachment{env.file(t, "decision.json", raw), html}
		result := askSubject(t, env.service, spec)
		var warnings []string
		for _, w := range result.Warnings {
			if w.Code == hub.WarnFeatureCardIncomplete || w.Code == hub.WarnFeatureCardInvalid {
				warnings = append(warnings, w.Code)
			}
		}
		if scenario != "valid" {
			require.Equal(t, []string{hub.WarnFeatureCardIncomplete}, warnings, scenario)
		} else {
			require.Empty(t, warnings)
		}
	}
}
