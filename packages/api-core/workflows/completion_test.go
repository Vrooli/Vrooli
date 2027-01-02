package workflows

import (
	"testing"

	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/proto"
)

func completionEntry(node string, kind actions.ActionType) *timeline.TimelineEntry {
	return &timeline.TimelineEntry{
		NodeId: proto.String(node), Action: &actions.ActionDefinition{Type: kind},
		Context: &base.EventContext{Origin: &base.EventContext_ExecutionId{ExecutionId: "exec"}, Success: proto.Bool(true)},
	}
}

func TestCheckCompletionFollowsRecordedCondition(t *testing.T) {
	def, err := DecodeDefinitionJSON([]byte(`{
		"nodes":[
			{"id":"yes","action":{"type":"ACTION_TYPE_WAIT"}},
			{"id":"no","action":{"type":"ACTION_TYPE_WAIT"}},
			{"id":"error","action":{"type":"ACTION_TYPE_WAIT"}},
			{"id":"branch","action":{"type":"ACTION_TYPE_CONDITIONAL"}}
		],
		"edges":[
			{"source":"branch","target":"yes","label":"true"},
			{"source":"branch","target":"no","label":"failure"},
			{"source":"branch","target":"error","label":"error"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	branch := completionEntry("branch", actions.ActionType_ACTION_TYPE_CONDITIONAL)
	branch.Context.Condition = &base.ConditionOutcome{Outcome: false}
	step := completionEntry("no", actions.ActionType_ACTION_TYPE_WAIT)
	result := &timeline.ExecutionTimeline{ExecutionId: "exec", Status: base.ExecutionStatus_EXECUTION_STATUS_COMPLETED, Entries: []*timeline.TimelineEntry{branch, step}}
	if err := CheckCompletion(def, "exec", result); err != nil {
		t.Fatal(err)
	}
	branch.Context.Condition.Outcome = true
	if err := CheckCompletion(def, "exec", result); err == nil {
		t.Fatal("accepted false branch on true condition")
	}
	branch.Context.Condition = nil
	if err := CheckCompletion(def, "exec", result); err == nil {
		t.Fatal("accepted missing condition evidence")
	}
	branch.Context.Success = proto.Bool(false)
	if err := CheckCompletion(def, "exec", result); err == nil {
		t.Fatal("accepted false branch as an exceptional branch")
	}
	step.NodeId = proto.String("error")
	if err := CheckCompletion(def, "exec", result); err != nil {
		t.Fatal(err)
	}
}

func TestCheckCompletionRequiresParentOutcomeForNestedActions(t *testing.T) {
	def, err := DecodeDefinitionJSON([]byte(`{
		"nodes":[
			{"id":"loop","action":{"type":"ACTION_TYPE_LOOP"}},
			{"id":"body","action":{"type":"ACTION_TYPE_WAIT"}},
			{"id":"end","action":{"type":"ACTION_TYPE_SUBFLOW"}}
		],
		"edges":[
			{"source":"loop","target":"body","sourceHandle":"loop_body"},
			{"source":"body","target":"loop","targetHandle":"loop_continue"},
			{"source":"loop","target":"end"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	result := &timeline.ExecutionTimeline{ExecutionId: "exec", Status: base.ExecutionStatus_EXECUTION_STATUS_COMPLETED, Entries: []*timeline.TimelineEntry{
		completionEntry("body", actions.ActionType_ACTION_TYPE_WAIT),
		completionEntry("body", actions.ActionType_ACTION_TYPE_WAIT),
		completionEntry("loop", actions.ActionType_ACTION_TYPE_LOOP),
		completionEntry("child", actions.ActionType_ACTION_TYPE_WAIT),
		completionEntry("end", actions.ActionType_ACTION_TYPE_SUBFLOW),
	}}
	if err := CheckCompletion(def, "exec", result); err != nil {
		t.Fatal(err)
	}
	result.Entries = result.Entries[:4]
	if err := CheckCompletion(def, "exec", result); err == nil {
		t.Fatal("child outcome cannot replace parent proof")
	}
}

func TestLoopHandleVocabulary(t *testing.T) {
	for want, names := range map[string][]string{
		"body":     {"loopbody", "loop_body", "body"},
		"continue": {"loopContinue", "loop_continue", "continue"},
		"break":    {"loopBreak", "loop_break", "break"},
		"after":    {"loopAfter", "loop_next", "after"},
		"":         {"", "notALoop", "other"},
	} {
		for _, name := range names {
			if got := LoopHandle(" " + name + " "); got != want {
				t.Errorf("LoopHandle(%q) = %q want %q", name, got, want)
			}
		}
	}
}
