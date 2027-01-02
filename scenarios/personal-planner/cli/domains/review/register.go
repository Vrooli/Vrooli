package review

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	reviewv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"

	"personal-planner/cli/internal/protobind"
)

// Commands whose request is exactly their flags use cli-core's
// descriptor-driven bindings, keeping manifest flags and proto fields coupled.
var (
	generatedMethods = []string{"CloseDay", "ListEstimateRatios", "GetEstimatePadding", "SetEstimatePadding",
		"GetWeeklyPriorities", "SetWeeklyPriorities", "GetReminderSettings", "SetReminderSettings", "ListDueReminders"}
	readMethods = map[string]bool{"ListEstimateRatios": true, "GetEstimatePadding": true, "GetWeeklyPriorities": true, "GetReminderSettings": true, "ListDueReminders": true}
)

const GroupName = "review"

func Register(c *cliapp.ScenarioApp, m []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(c)
	b := map[string]cliapp.PrimitiveHandler{
		"ReviewService.GetLearningReview":        cliapp.ProtoList(h.learningCall, h.learningReport),
		"ReviewService.RecordLearningEvidence":   cliapp.ProtoMutation(h.confirmLearningCall, h.confirmLearningReport),
		"ReviewService.DecideLearningAdjustment": cliapp.ProtoMutation(h.decideLearningCall, h.decideLearningReport),
		"ReviewService.GetDailySummary":          cliapp.ProtoList(h.dailyCall, h.dailyReport),
		"ReviewService.GetWeeklySummary":         cliapp.ProtoList(h.weeklyCall, h.weeklyReport),
		"ReviewService.GetReflection":            cliapp.ProtoList(h.reflectionCall, h.reflectionReport),
		"ReviewService.SaveReflection":           cliapp.ProtoMutation(h.saveReflectionCall, h.saveReflectionReport),
	}
	service := reviewv1.File_personal_planner_v1_review_review_proto.Services().ByName("ReviewService").FullName()
	if e := protobind.Bind(c, service, b, generatedMethods, readMethods); e != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("review: %w", e)
	}
	g, e := cliapp.LoadFromManifestPrimitives(m, GroupName, b)
	if e != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("review: load from manifest: %w", e)
	}
	return g, nil
}
