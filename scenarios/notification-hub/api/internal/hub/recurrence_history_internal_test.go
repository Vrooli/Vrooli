package hub

import "testing"

func TestRecurrenceDistinguishesWithdrawnReviewVersionsFromRepeatedRequests(t *testing.T) {
	spec := AskSpec{Question: "Review the revised campaign messages?", SubjectKey: "campaign-review"}
	history := []priorAsk{
		{question: "Approve the first campaign package?", subjectKey: spec.SubjectKey, state: AskWithdrawn},
		{question: "Review campaign messages from version five?", subjectKey: spec.SubjectKey, state: AskWithdrawn},
	}
	if warnings := checkRecurrence(spec, "Research Desk", history); len(warnings) != 0 {
		t.Fatalf("withdrawn versions should not trigger standing-policy advice: %+v", warnings)
	}
	for i := range history {
		history[i].question = spec.Question
	}
	if warnings := checkRecurrence(spec, "Research Desk", history); len(warnings) != 1 || warnings[0].Code != WarnRecurringSubject {
		t.Fatalf("recreating the same withdrawn question should still warn: %+v", warnings)
	}
}
