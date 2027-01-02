package codecs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-manager/internal/adapters/runner"

	"github.com/google/uuid"
)

// TestCodexParseTranscriptLineSurfacesGoalOnLivePath proves the live codec path
// (not only the import seam) recognizes a Codex goal event and sets Result.Goal,
// so a Codex goal run can reach a goal terminal under Agent Manager.
func TestCodexParseTranscriptLineSurfacesGoalOnLivePath(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "codex_goal_updated.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	c := NewCodexForTest()
	parser := c.NewTranscriptParser()
	result := parser.ParseTranscriptLine(uuid.New(), string(raw))
	if result.Goal == nil {
		t.Fatal("live ParseTranscriptLine did not surface the goal marker")
	}
	if result.Goal.Objective != "complete the governed plan" || result.Goal.Status != runner.GoalStatusBudgetLimited {
		t.Fatalf("goal = %+v", result.Goal)
	}
}

// A tool request records intent. Only the matched accepted result can report
// its effect, even when the parser already knows the installed objective.
func TestCodexParseTranscriptLineDoesNotCompleteFromUpdateGoalRequest(t *testing.T) {
	c := NewCodexForTest()
	parser := c.NewTranscriptParser()
	runID := uuid.New()
	// The goal is installed with an active thread_goal_updated carrying the
	// objective.
	parser.ParseTranscriptLine(runID, `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"finish the plan","status":"active"}}}`)
	line := `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"const r = await tools.update_goal({status:\"complete\"})"}}`
	result := parser.ParseTranscriptLine(runID, line)
	if result.Goal != nil || result.Terminal != nil {
		t.Fatalf("update_goal request became accepted completion: %+v", result)
	}
}

// TestCodexParseTranscriptLineSurfacesCompleteGoal proves a completion status is
// surfaced with the complete vocabulary on the live path.
func TestCodexParseTranscriptLineSurfacesCompleteGoal(t *testing.T) {
	c := NewCodexForTest()
	parser := c.NewTranscriptParser()
	line := `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"finish the plan","status":"complete"}}}`
	result := parser.ParseTranscriptLine(uuid.New(), line)
	if result.Goal == nil || result.Goal.Status != runner.GoalStatusComplete {
		t.Fatalf("goal = %+v, want complete", result.Goal)
	}
}

// Missing parser history must not turn intent into a fabricated terminal.
func TestCodexParseTranscriptLineDoesNotCompleteFromRequestWithoutInstall(t *testing.T) {
	c := NewCodexForTest()
	parser := c.NewTranscriptParser()
	line := `{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","input":"const r = await tools.update_goal({status:\"complete\"})"}}`
	result := parser.ParseTranscriptLine(uuid.New(), line)
	if result.Goal != nil || result.Terminal != nil {
		t.Fatalf("request became completion without accepted evidence: %+v", result)
	}
}

func TestCodexGoalAcceptedReceiptAcrossConsumeSegments(t *testing.T) {
	path := filepath.Join("testdata", "codex_goal_accepted.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("fixture line count = %d", len(lines))
	}
	boundary := int64(len(strings.Join(lines[:3], "\n")) + 1)
	parser := NewCodexForTest().NewTranscriptParser()
	runID := uuid.New()
	cursor, terminal, err := runner.Consume(t.Context(), runner.ConsumeArgs{RunID: runID, Transcript: path, EndAt: boundary, ParseFn: parser.ParseTranscriptLine})
	if err != nil || terminal != nil || cursor != boundary {
		t.Fatalf("request segment became terminal: cursor=%d terminal=%+v err=%v", cursor, terminal, err)
	}
	var accepted *runner.GoalMarker
	_, terminal, err = runner.Consume(t.Context(), runner.ConsumeArgs{RunID: runID, Transcript: path, StartAt: cursor, ParseFn: parser.ParseTranscriptLine, OnGoalStatus: func(marker runner.GoalMarker) error { accepted = &marker; return nil }})
	if err != nil || terminal == nil || !terminal.Success || terminal.TerminalReason != "goal_complete" || accepted == nil || accepted.Objective != "complete the fixture" {
		t.Fatalf("matched native receipt across segments was lost: goal=%+v terminal=%+v err=%v", accepted, terminal, err)
	}
	// A rebuilt parser needs the request prefix; a result by itself is unknown.
	fresh := NewCodexForTest().NewTranscriptParser()
	if result := fresh.ParseTranscriptLine(runID, lines[3]); result.Goal != nil {
		t.Fatal("output-only segment fabricated request correlation")
	}
	for _, line := range lines[:3] {
		fresh.ParseTranscriptLine(runID, line)
	}
	if result := fresh.ParseTranscriptLine(runID, lines[3]); result.Goal == nil || result.Goal.Status != runner.GoalStatusComplete {
		t.Fatal("replayed request prefix did not restore goal correlation")
	}
}

// The Nooch RC-001 rollout carried pause as a matched exec call/result pair,
// without a subsequent thread_goal_updated event. A successful receipt is
// nonterminal goal state evidence; the request alone is not.
func TestCodexGoalAcceptedPauseReceiptFromLiveWireShape(t *testing.T) {
	parser := NewCodexForTest().NewTranscriptParser()
	runID := uuid.New()
	threadID := "01a10043-3cea-7890-9594-782d91cc1879"
	objective := "Finish E1 with existing gates"
	install, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]any{"type": "thread_goal_updated", "threadId": threadID, "goal": map[string]any{"threadId": threadID, "objective": objective, "status": "active"}}})
	parser.ParseTranscriptLine(runID, string(install))
	request := goalRequestLine("pause-call", "const r = await tools.update_goal({status:\"paused\"});\ntext(r);\n")
	if got := parser.ParseTranscriptLine(runID, request); got.Goal != nil || got.Terminal != nil {
		t.Fatalf("pause request became accepted evidence: %+v", got)
	}
	goal, _ := json.Marshal(map[string]any{"goal": map[string]any{"threadId": threadID, "objective": objective, "status": "paused"}})
	output, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call_output", "call_id": "pause-call", "output": []map[string]string{{"type": "input_text", "text": "Script completed\nWall time 0.0 seconds\nOutput:\n"}, {"type": "input_text", "text": string(goal)}}}})
	got := parser.ParseTranscriptLine(runID, string(output))
	if got.Goal == nil || got.Goal.Status != runner.GoalStatusPaused || got.Terminal != nil {
		t.Fatalf("matched pause receipt was not nonterminal: %+v", got)
	}
	if duplicate := parser.ParseTranscriptLine(runID, string(output)); duplicate.Goal != nil {
		t.Fatalf("duplicate pause result changed state: %+v", duplicate)
	}
}

func TestCodexPauseReceiptRequiresMatchedAcceptedEvidence(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"unmatched":       func(v map[string]any) { v["call_id"] = "other-call" },
		"rejected":        func(v map[string]any) { v["isError"] = true },
		"wrong_session":   func(v map[string]any) { v["goal"].(map[string]any)["threadId"] = "other-thread" },
		"wrong_objective": func(v map[string]any) { v["goal"].(map[string]any)["objective"] = "other work" },
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"fixture-thread"}}`)
			parser.ParseTranscriptLine(runID, `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"threadId":"fixture-thread","objective":"finish","status":"active"}}}`)
			parser.ParseTranscriptLine(runID, goalRequestLine("pause-call", `text(await tools.update_goal({status:"paused"}));`))
			payload := map[string]any{"call_id": "pause-call", "goal": map[string]any{"threadId": "fixture-thread", "objective": "finish", "status": "paused"}}
			change(payload)
			goal, _ := json.Marshal(map[string]any{"goal": payload["goal"]})
			output, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call_output", "call_id": payload["call_id"], "isError": payload["isError"], "output": string(goal)}})
			if got := parser.ParseTranscriptLine(runID, string(output)); got.Goal != nil || got.Terminal != nil {
				t.Fatalf("unqualified pause changed state: %+v", got)
			}
		})
	}
}

func TestCodexGoalDelayedOldObjectiveCannotFinalizeNewGoal(t *testing.T) {
	parser := NewCodexForTest().NewTranscriptParser()
	runID := uuid.New()
	for _, line := range []string{
		`{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"old","status":"active"}}}`,
		`{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"new","status":"active"}}}`,
	} {
		parser.ParseTranscriptLine(runID, line)
	}
	old := parser.ParseTranscriptLine(runID, `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"old","status":"complete"}}}`)
	if old.Goal != nil || old.Terminal != nil {
		t.Fatalf("late old objective finalized current goal: %+v", old)
	}
	current := parser.ParseTranscriptLine(runID, `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"new","status":"paused"}}}`)
	if current.Goal == nil || current.Goal.Status != runner.GoalStatusPaused || current.Terminal != nil {
		t.Fatalf("current pause disappeared: %+v", current)
	}
}

func TestCodexGoalEvidenceRejectsRequestsQuotesAndUnmatchedResults(t *testing.T) {
	for name, line := range map[string]string{
		"request_only":      goalRequestLine("call-goal", `const r = await tools.update_goal({status:"complete"}); text(r);`),
		"assistant_quote":   `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"tools.update_goal({status:'complete'})"}]}}`,
		"user_quote":        `{"type":"event_msg","payload":{"type":"user_message","message":"tools.update_goal({status:'complete'})"}}`,
		"shell_output":      `{"type":"response_item","payload":{"type":"function_call_output","call_id":"shell-call","output":"tools.update_goal({status:'complete'})"}}`,
		"unmatched_receipt": goalReceiptLine("unknown-call", acceptedGoalReceipt()),
		"non_native_alias":  `{"type":"event_msg","payload":{"type":"update_goal","goal":{"objective":"quoted request","status":"complete"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			if result := parser.ParseTranscriptLine(uuid.New(), line); result.Goal != nil || result.Terminal != nil {
				t.Fatalf("unaccepted evidence became terminal: %+v", result)
			}
		})
	}
}

func TestCodexGoalAssignedCallAcceptsSerializedResultVariable(t *testing.T) {
	for name, render := range map[string]func(string) string{
		"json_stringify":          func(variable string) string { return "text(JSON.stringify(" + variable + "));" },
		"json_stringify_indented": func(variable string) string { return "text(JSON.stringify(" + variable + ", null, 2));" },
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			threadID := "fixture-thread"
			objective := "complete the fixture"
			parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"fixture-thread"}}`)
			install, _ := json.Marshal(map[string]any{
				"type": "event_msg",
				"payload": map[string]any{
					"type":     "thread_goal_updated",
					"threadId": threadID,
					"goal": map[string]any{
						"threadId":  threadID,
						"objective": objective,
						"status":    "active",
					},
				},
			})
			parser.ParseTranscriptLine(runID, string(install))
			request := "const r = await tools.update_goal({status:\"complete\"});\n" + render("r")
			if got := parser.ParseTranscriptLine(runID, goalRequestLine("call-goal", request)); got.Goal != nil || got.Terminal != nil {
				t.Fatalf("serialized update request became completion before its result: %+v", got)
			}
			result := parser.ParseTranscriptLine(runID, goalReceiptLine("call-goal", acceptedGoalReceipt()))
			if result.Goal == nil || result.Goal.Status != runner.GoalStatusComplete || result.Goal.Objective != objective {
				t.Fatalf("correlated serialized update receipt = %+v, want complete goal for current thread", result.Goal)
			}
		})
	}
}

func TestCodexGoalAssignedCallRequiresSameSerializedResultVariable(t *testing.T) {
	parser := NewCodexForTest().NewTranscriptParser()
	runID := uuid.New()
	threadID := "fixture-thread"
	objective := "complete the fixture"
	parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"fixture-thread"}}`)
	install, _ := json.Marshal(map[string]any{
		"type": "event_msg",
		"payload": map[string]any{
			"type":     "thread_goal_updated",
			"threadId": threadID,
			"goal": map[string]any{
				"threadId":  threadID,
				"objective": objective,
				"status":    "active",
			},
		},
	})
	parser.ParseTranscriptLine(runID, string(install))
	request := `const r = await tools.update_goal({status:"complete"});` + "\n" + `text(JSON.stringify(other));`
	if got := parser.ParseTranscriptLine(runID, goalRequestLine("call-goal", request)); got.Goal != nil || got.Terminal != nil {
		t.Fatalf("mismatched serialized result request became completion: %+v", got)
	}
	result := parser.ParseTranscriptLine(runID, goalReceiptLine("call-goal", acceptedGoalReceipt()))
	if result.Goal != nil || result.Terminal != nil {
		t.Fatalf("receipt for a request whose different variable was rendered completed the goal: %+v", result)
	}
}

func TestCodexGoalOnlyMatchingSuccessfulReceiptQualifies(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"accepted":          func(map[string]any) {},
		"rejected":          func(r map[string]any) { r["error"] = "goal update refused" },
		"is_error":          func(r map[string]any) { r["isError"] = true },
		"snake_case_error":  func(r map[string]any) { r["is_error"] = true },
		"unsuccessful":      func(r map[string]any) { r["success"] = false },
		"missing_goal":      func(r map[string]any) { delete(r, "goal") },
		"wrong_status":      func(r map[string]any) { r["goal"].(map[string]any)["status"] = "blocked" },
		"missing_objective": func(r map[string]any) { r["goal"].(map[string]any)["objective"] = "" },
		"wrong_thread":      func(r map[string]any) { r["goal"].(map[string]any)["threadId"] = "other-thread" },
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"fixture-thread"}}`)
			request := goalRequestLine("call-goal", `const r = await tools.update_goal({status:"complete"}); text(r);`)
			if result := parser.ParseTranscriptLine(runID, request); result.Goal != nil {
				t.Fatal("request became completion before result")
			}
			receipt := acceptedGoalReceipt()
			mutate(receipt)
			if result := parser.ParseTranscriptLine(runID, goalReceiptLine("other-call", receipt)); result.Goal != nil {
				t.Fatal("unrelated call satisfied pending goal update")
			}
			result := parser.ParseTranscriptLine(runID, goalReceiptLine("call-goal", receipt))
			if (result.Goal != nil) != (name == "accepted") {
				t.Fatalf("receipt %s: goal=%+v", name, result.Goal)
			}
			if duplicate := parser.ParseTranscriptLine(runID, goalReceiptLine("call-goal", acceptedGoalReceipt())); duplicate.Goal != nil {
				t.Fatal("consumed/rejected call accepted a later duplicate result")
			}
		})
	}
}

func TestCodexGoalQuotedOrConditionalScriptCannotSupplyReceipt(t *testing.T) {
	for _, script := range []string{
		`text("tools.update_goal({status:'complete'})")`,
		`if (false) { await tools.update_goal({status:"complete"}); }`,
		`// tools.update_goal({status:"complete"})`,
		`const r = await tools.update_goal({status:"complete"}); text({goal:{status:"complete"}});`,
	} {
		parser := NewCodexForTest().NewTranscriptParser()
		runID := uuid.New()
		for _, line := range []string{goalRequestLine("call-goal", script), goalReceiptLine("call-goal", acceptedGoalReceipt())} {
			if result := parser.ParseTranscriptLine(runID, line); result.Goal != nil {
				t.Fatalf("unsupported script became accepted goal evidence: %q", script)
			}
		}
	}
}

func TestCodexGoalCorrelationIsScopedAndInvalidatedByNewGoal(t *testing.T) {
	for _, change := range []string{"other_run", "other_thread", "new_goal", "changed_request", "wrong_output_type", "missing_call_id", "rejected_envelope"} {
		t.Run(change, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"fixture-thread"}}`)
			parser.ParseTranscriptLine(runID, goalRequestLine("call-goal", `text(await tools.update_goal({status:"complete"}));`))
			output := goalReceiptLine("call-goal", acceptedGoalReceipt())
			switch change {
			case "other_run":
				runID = uuid.New()
			case "other_thread":
				parser.ParseTranscriptLine(runID, `{"type":"session_meta","payload":{"id":"other-thread"}}`)
			case "new_goal":
				parser.ParseTranscriptLine(runID, `{"type":"event_msg","payload":{"type":"thread_goal_updated","goal":{"objective":"new work","status":"active"}}}`)
			case "changed_request":
				parser.ParseTranscriptLine(runID, goalRequestLine("call-goal", `text(await tools.update_goal({status:"blocked"}));`))
			case "wrong_output_type":
				output = strings.Replace(output, "custom_tool_call_output", "function_call_output", 1)
			case "missing_call_id":
				output = goalReceiptLine("", acceptedGoalReceipt())
			case "rejected_envelope":
				output = strings.Replace(output, `"payload":{`, `"payload":{"isError":true,`, 1)
			}
			if result := parser.ParseTranscriptLine(runID, output); result.Goal != nil {
				t.Fatalf("%s reused stale/unqualified correlation: %+v", change, result.Goal)
			}
		})
	}
}

func TestCodexGoalTypedCallAndReceiptCarryAcceptedStatus(t *testing.T) {
	for _, status := range []runner.GoalStatus{runner.GoalStatusComplete, runner.GoalStatusBlocked, runner.GoalStatusBudgetLimited, runner.GoalStatusUsageLimited} {
		t.Run(string(status), func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			request := `{"type":"response_item","payload":{"type":"function_call","name":"update_goal","call_id":"call-goal","arguments":"{\"status\":\"` + string(status) + `\"}"}}`
			if result := parser.ParseTranscriptLine(runID, request); result.Goal != nil {
				t.Fatal("typed request emitted completion")
			}
			receipt := acceptedGoalReceipt()
			receipt["goal"].(map[string]any)["status"] = status
			text, _ := json.Marshal(receipt)
			output, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "function_call_output", "call_id": "call-goal", "output": string(text)}})
			result := parser.ParseTranscriptLine(runID, string(output))
			if result.Goal == nil || result.Goal.Status != status || result.Goal.Objective != "complete the fixture" {
				t.Fatalf("accepted typed receipt lost status/objective: %+v", result.Goal)
			}
		})
	}
}

func TestCodexGoalMalformedOrAmbiguousReceiptStaysUnknown(t *testing.T) {
	for name, output := range map[string]any{
		"missing":        nil,
		"plain_error":    "goal update rejected",
		"quoted_receipt": `"{\"goal\":{\"objective\":\"complete the fixture\",\"status\":\"complete\"}}"`,
		"malformed":      `{"goal":`,
		"two_receipts":   []map[string]string{{"type": "input_text", "text": `{"goal":{"threadId":"fixture-thread","objective":"complete the fixture","status":"complete"}}`}, {"type": "input_text", "text": `{"goal":{"threadId":"fixture-thread","objective":"complete the fixture","status":"complete"}}`}},
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser()
			runID := uuid.New()
			parser.ParseTranscriptLine(runID, goalRequestLine("call-goal", `text(await tools.update_goal({status:"complete"}));`))
			data, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call_output", "call_id": "call-goal", "output": output}})
			if result := parser.ParseTranscriptLine(runID, string(data)); result.Goal != nil {
				t.Fatalf("%s receipt became completion: %+v", name, result.Goal)
			}
		})
	}
}

func acceptedGoalReceipt() map[string]any {
	return map[string]any{"goal": map[string]any{"threadId": "fixture-thread", "objective": "complete the fixture", "status": "complete"}}
}

func goalRequestLine(callID, script string) string {
	data, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call", "name": "exec", "call_id": callID, "input": script}})
	return string(data)
}

func goalReceiptLine(callID string, receipt map[string]any) string {
	text, _ := json.Marshal(receipt)
	data, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call_output", "call_id": callID, "output": []map[string]string{{"type": "input_text", "text": string(text)}}}})
	return string(data)
}

func TestCodexDefaultPrivacyStillInvalidatesGoalAcrossUserTurn(t *testing.T) {
	for _, userLine := range []string{
		`{"type":"event_msg","payload":{"type":"user_message","message":"private next task"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"private next task"}]}}`,
	} {
		parser := NewCodexForTest().NewTranscriptParser()
		id := uuid.New()
		parsed := parser.ParseTranscriptLine(id, userLine)
		if !parsed.UserTurnStarted || len(parsed.Events) != 0 {
			t.Fatalf("privacy or boundary lost: %+v", parsed)
		}
		path := filepath.Join(t.TempDir(), "native.jsonl")
		body := "{\"type\":\"event_msg\",\"payload\":{\"type\":\"thread_goal_updated\",\"goal\":{\"objective\":\"finish\",\"status\":\"complete\"}}}\n" + userLine + "\n"
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		fresh := NewCodexForTest().NewTranscriptParser()
		_, terminal, err := runner.Consume(t.Context(), runner.ConsumeArgs{RunID: id, Transcript: path, ParseFn: fresh.ParseTranscriptLine})
		if err != nil || terminal != nil {
			t.Fatalf("old completion survived private next turn: terminal=%+v err=%v", terminal, err)
		}
	}
}

func TestCodexGetGoalReadRequiresExactCallAndCurrentSessionGoal(t *testing.T) {
	const (
		expectedThread    = "fixture-thread"
		expectedObjective = "complete the fixture"
	)
	for name, tc := range map[string]struct {
		context bool
		request string
		callID  string
		goal    map[string]any
		isError bool
		want    bool
	}{
		"accepted_pinned_read_with_prompt_suffix": {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective + "\ninitial prompt context", "status": "complete"}, want: true},
		"accepted_direct_read_text":               {context: true, request: `text(await tools.get_goal({}));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}, want: true},
		"accepted_assigned_read_text":             {context: true, request: `const r = await tools.get_goal({}); text(r);`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}, want: true},
		"accepted_assigned_read_json":             {context: true, request: `let result = await tools.get_goal({}); text(JSON.stringify(result, null, 2));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}, want: true},
		"assigned_read_wrong_variable":            {context: true, request: `const r = await tools.get_goal({}); text(other);`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}},
		"assigned_read_wrong_stringify_variable":  {context: true, request: `const r = await tools.get_goal({}); text(JSON.stringify(other));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}},
		"assigned_read_conditional":               {context: true, request: `const r = await tools.get_goal({}); if (r) text(r);`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}},
		"assigned_read_other_call":                {context: true, request: `const r = await tools.get_goal({status:"complete"}); text(r);`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}},
		"assigned_read_too_large":                 {context: true, request: strings.Repeat(" ", 4097) + `const r = await tools.get_goal({}); text(r);`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective, "status": "complete"}},
		"wrong_session":                           {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: map[string]any{"threadId": "other-thread", "objective": expectedObjective, "status": "complete"}},
		"wrong_objective":                         {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": "other objective", "status": "complete"}},
		"wrong_prefix_without_delimiter":          {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: map[string]any{"threadId": expectedThread, "objective": expectedObjective + "suffix", "status": "complete"}},
		"unmatched_result":                        {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "different-call", goal: acceptedGoalReceipt()["goal"].(map[string]any)},
		"failed_result":                           {context: true, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: acceptedGoalReceipt()["goal"].(map[string]any), isError: true},
		"missing_run_context":                     {context: false, request: `text(JSON.stringify(await tools.get_goal({})));`, callID: "get-goal", goal: acceptedGoalReceipt()["goal"].(map[string]any)},
		"printed_json_is_not_a_tool_read":         {context: true, request: `text(JSON.stringify({goal:{threadId:"fixture-thread",objective:"complete the fixture",status:"complete"}}));`, callID: "get-goal", goal: acceptedGoalReceipt()["goal"].(map[string]any)},
	} {
		t.Run(name, func(t *testing.T) {
			parser := NewCodexForTest().NewTranscriptParser().(*codexTranscriptParser)
			runID := uuid.New()
			if tc.context {
				parser.SetGoalContext(runID, expectedThread, expectedObjective)
			}
			if got := parser.ParseTranscriptLine(runID, goalRequestLine("get-goal", tc.request)); got.Goal != nil || got.Terminal != nil {
				t.Fatalf("read request became evidence before its result: %+v", got)
			}
			receipt := map[string]any{"goal": tc.goal}
			if tc.isError {
				receipt["isError"] = true
			}
			got := parser.ParseTranscriptLine(runID, goalReceiptLine(tc.callID, receipt))
			if (got.Goal != nil) != tc.want {
				t.Fatalf("goal read result = %+v, want accepted=%v", got, tc.want)
			}
			if tc.want && (!codexGoalObjectiveMatches(got.Goal.Objective, expectedObjective) || got.Goal.Status != runner.GoalStatusComplete) {
				t.Fatalf("goal read = %+v, want pinned complete goal", got.Goal)
			}
		})
	}
}

func TestCodexGetGoalAssignedNativeReceiptUsesPairedStructuredResult(t *testing.T) {
	const thread = "01a170-native-thread"
	const objective = "finish the configured work"
	parser := NewCodexForTest().NewTranscriptParser().(*codexTranscriptParser)
	runID := uuid.New()
	parser.SetGoalContext(runID, thread, objective)
	request := goalRequestLine("assigned-native-read", `const r = await tools.get_goal({}); text(r);`)
	if got := parser.ParseTranscriptLine(runID, request); got.Goal != nil || got.Terminal != nil {
		t.Fatalf("native read request became evidence before its result: %+v", got)
	}
	output, err := json.Marshal(map[string]any{
		"type": "response_item",
		"payload": map[string]any{
			"type":    "custom_tool_call_output",
			"call_id": "assigned-native-read",
			"output": []map[string]string{
				{"type": "input_text", "text": "Script completed\nWall time 0.0 seconds\nOutput:\n"},
				{"type": "input_text", "text": `{"goal":{"threadId":"01a170-native-thread","objective":"finish the configured work","status":"complete","iteration":3}}`},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := parser.ParseTranscriptLine(runID, string(output))
	if got.Goal == nil || got.Goal.Status != runner.GoalStatusComplete || got.Goal.Iteration != 3 {
		t.Fatalf("paired assigned native goal result was not accepted: %+v", got)
	}
}

func TestCodexGetGoalReadMatchesOnlyLaunchNormalizedConfiguredObjective(t *testing.T) {
	const thread = "fixture-thread"
	configured := "complete  the\r\nfixture\twith exact spacing"
	parser := NewCodexForTest().NewTranscriptParser().(*codexTranscriptParser)
	runID := uuid.New()
	parser.SetGoalContext(runID, thread, configured)
	if got := parser.ParseTranscriptLine(runID, goalRequestLine("read-normalized", `const r = await tools.get_goal({}); text(r);`)); got.Goal != nil {
		t.Fatalf("request became evidence before result: %+v", got)
	}
	good := map[string]any{"goal": map[string]any{"threadId": thread, "objective": "complete  the fixture\twith exact spacing", "status": "complete"}}
	if got := parser.ParseTranscriptLine(runID, goalReceiptLine("read-normalized", good)); got.Goal == nil || got.Goal.Status != runner.GoalStatusComplete {
		t.Fatalf("launch-normalized native objective was not accepted: %+v", got)
	}
	for name, objective := range map[string]string{
		"space-collapsed": "complete the fixture with exact spacing",
		"tab-changed":     "complete  the fixture with exact spacing",
		"term-changed":    "complete  the fixture with changed spacing",
	} {
		t.Run(name, func(t *testing.T) {
			p := NewCodexForTest().NewTranscriptParser().(*codexTranscriptParser)
			id := uuid.New()
			p.SetGoalContext(id, thread, configured)
			p.ParseTranscriptLine(id, goalRequestLine("read-bad", `const r = await tools.get_goal({}); text(r);`))
			bad := map[string]any{"goal": map[string]any{"threadId": thread, "objective": objective, "status": "complete"}}
			if got := p.ParseTranscriptLine(id, goalReceiptLine("read-bad", bad)); got.Goal != nil || got.Terminal != nil {
				t.Fatalf("altered objective accepted: %+v", got)
			}
		})
	}
}

// A run whose until is longer than Codex keeps through compaction gets the
// short delegation as its native goal. The tail pins the run's until, so the
// delegation's completion receipt must still finish the run.
func TestCodexGoalReadAcceptsTheDelegationInstalledForALongUntil(t *testing.T) {
	const thread = "fixture-thread"
	configured := strings.Repeat("deliver the whole outcome ", 40)
	parser := NewCodexForTest().NewTranscriptParser().(*codexTranscriptParser)
	runID := uuid.New()
	parser.SetGoalContext(runID, thread, configured)
	parser.ParseTranscriptLine(runID, goalRequestLine("read-delegated", `const r = await tools.get_goal({}); text(r);`))
	receipt := map[string]any{"goal": map[string]any{"threadId": thread, "objective": runner.NativeGoalDelegation, "status": "complete"}}
	if got := parser.ParseTranscriptLine(runID, goalReceiptLine("read-delegated", receipt)); got.Goal == nil || got.Goal.Status != runner.GoalStatusComplete {
		t.Fatalf("the delegated native goal's completion was not accepted: %+v", got)
	}
}

func TestNamespacedCodexGoalReceipt(t *testing.T) {
	for _, tc := range []struct {
		call   string
		accept bool
	}{
		{`const r=await tools.goals__update_goal({status:"complete"}); text(r);`, true},
		{`const r = await tools.goals__update_goal({status:"complete"}); text(JSON.stringify(r));`, true},
		{`text(await tools.goals__update_goal({status:"complete"}))`, true},
		{`text(await tools.other__update_goal({status:"complete"}))`, false},
		{`const r=await tools.goals__update_goal({status:"complete"}); text(fake);`, false},
	} {
		parser := NewCodexForTest().NewTranscriptParser()
		id := uuid.New()
		parser.ParseTranscriptLine(id, goalRequestLine("id", tc.call))
		got := parser.ParseTranscriptLine(id, goalReceiptLine("id", acceptedGoalReceipt()))
		if (got.Goal != nil && got.Goal.Status == runner.GoalStatusComplete) != tc.accept {
			t.Errorf("wrong verdict for %s", tc.call)
		}
	}
}
