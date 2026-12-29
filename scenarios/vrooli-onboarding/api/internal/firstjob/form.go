package firstjob

import (
	"context"
	"strings"

	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// Form is the paragraph a person agrees to before the job starts, filled in with
// the best answers for this computer.
func (s *Service) Form(ctx context.Context, app string) (*firstjobv1.GetJobFormResponse, error) {
	job, ok := jobFor(func(job jobData) bool { return job.App == app })
	if !ok {
		return &firstjobv1.GetJobFormResponse{}, nil
	}
	helpers := s.Helpers(ctx)
	answer := &firstjobv1.GetJobFormResponse{JobId: job.ID, Helpers: setup.WireHelpers(helpers, "/app/"+app+"/job")}
	projects := s.Projects.Find(ctx)
	helper := s.helper(ctx, helpers, "")
	needs := s.requirements(ctx, true)
	if len(projects) == 0 {
		needs.common = append(needs.common, "We found no project with tests in your home folder. Add a project with a supported test command and try again.")
	}
	rules := map[string]*setupv1.Rule{}
	for _, words := range job.Rules {
		rule := &setupv1.Rule{Id: words.ID, Question: words.Question}
		switch words.ID {
		case "project":
			for _, project := range projects {
				rule.Choices = append(rule.Choices, &setupv1.Choice{Value: project.ID, Label: project.Name, Detail: project.ID + " · " + project.kit.shown() + " · " + ago(project.Changed, s.Now()), Available: true})
			}
			rule.Label = "no project"
		case "who":
			rule.Value, rule.Label = helper.ID, "no coding agent"
			for _, one := range helpers {
				choice := &setupv1.Choice{Value: one.ID, Label: one.Name, Detail: one.Cost, Available: helperReady(one)}
				if why := helperWhy(one); why != "" {
					choice.Detail, choice.Available = why, false
				}
				rule.Choices = append(rule.Choices, choice)
			}
		default:
			for _, choice := range words.Choices {
				option := &setupv1.Choice{Value: choice.Value, Label: choice.Label, Detail: choice.Detail, Available: true}
				if words.ID == "what" {
					if reasons := needs.forChoice(choice.Value); len(reasons) > 0 {
						option.Available, option.Detail = false, strings.Join(reasons, " ")
					}
				}
				rule.Choices = append(rule.Choices, option)
			}
		}
		if rule.Value == "" && len(rule.Choices) > 0 {
			rule.Value = rule.Choices[0].Value
		}
		for _, choice := range rule.Choices {
			if choice.Value == rule.Value {
				rule.Label = choice.Label
			}
		}
		rules[words.ID] = rule
		answer.Rules = append(answer.Rules, rule)
	}
	answer.Paragraph, _ = setup.Paragraph(job.Paragraph, rules)
	answer.Blockers = needs.missing(rules["what"].GetValue(), helper)
	return answer, nil
}
