package codex

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDynamicToolCallMustMatchCatalogThreadAndActiveTurn(t *testing.T) {
	catalog, err := NewDynamicToolCatalog([]DynamicToolSpec{{
		Name: "research_review_state", Description: "Read review state",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	owner := &ManagedOwner{ownerID: "owner-generation-1", threadID: "thread-1", dynamicTools: catalog}
	if !owner.MarkTurnStarted("thread-1", "turn-1") {
		t.Fatal("failed to record active provider turn")
	}
	params := `{"threadId":"thread-1","turnId":"turn-1","callId":"call-1","namespace":null,"tool":"research_review_state","arguments":{}}`
	call, err := owner.DecodeDynamicToolCall(json.RawMessage(params))
	if err != nil || call.CallID != "call-1" || call.TurnID != "turn-1" || call.Name != "research_review_state" {
		t.Fatalf("valid call=%+v err=%v", call, err)
	}
	for _, test := range []struct {
		name string
		body string
		want error
	}{
		{"foreign thread", `{"threadId":"thread-2","turnId":"turn-1","callId":"call-1","namespace":null,"tool":"research_review_state","arguments":{}}`, ErrGenerationChanged},
		{"stale turn", `{"threadId":"thread-1","turnId":"turn-old","callId":"call-1","tool":"research_review_state","arguments":{}}`, ErrTurnChanged},
		{"unlisted tool", `{"threadId":"thread-1","turnId":"turn-1","callId":"call-1","tool":"other","arguments":{}}`, nil},
		{"non-object args", `{"threadId":"thread-1","turnId":"turn-1","callId":"call-1","tool":"research_review_state","arguments":[]}`, nil},
		{"extra field", `{"threadId":"thread-1","turnId":"turn-1","callId":"call-1","tool":"research_review_state","arguments":{},"runId":"caller-selected"}`, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := owner.DecodeDynamicToolCall(json.RawMessage(test.body))
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error=%v, want %v", err, test.want)
			}
			if test.want == nil && err == nil {
				t.Fatal("invalid provider call was admitted")
			}
		})
	}
}

func TestDynamicToolCatalogSnapshotsOnlyOwnerDefinitions(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	specs := []DynamicToolSpec{{Name: "research_review_state", Description: "Read current review state", InputSchema: schema}}
	catalog, err := NewDynamicToolCatalog(specs)
	if err != nil {
		t.Fatal(err)
	}
	specs[0].Name = "other_tool"
	copy(schema, strings.Repeat(" ", len(schema)))

	var wire strings.Builder
	client := NewClient(writeCloser{&wire}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"thread":{"id":"bound-thread"}}}`+"\n"))
	thread, err := client.startThread(t.Context(), "/owner/workspace", catalog)
	if err != nil || thread.ID() != "bound-thread" {
		t.Fatalf("start = %+v, %v", thread, err)
	}
	var request struct {
		Method string
		Params struct {
			CWD          string
			DynamicTools []DynamicToolSpec
		}
	}
	if err := json.Unmarshal([]byte(wire.String()), &request); err != nil {
		t.Fatal(err)
	}
	definitions := request.Params.DynamicTools
	if request.Method != "thread/start" || request.Params.CWD != "/owner/workspace" || len(definitions) != 1 ||
		definitions[0].Name != "research_review_state" || string(definitions[0].InputSchema) != `{"type":"object","additionalProperties":false}` {
		t.Fatalf("unexpected start request: %s", wire.String())
	}
	owner := &ManagedOwner{dynamicTools: catalog}
	if !owner.HasDynamicTool("research_review_state") || owner.HasDynamicTool("other_tool") || (&ManagedOwner{}).HasDynamicTool("research_review_state") {
		t.Fatal("managed owner catalog membership did not preserve exact definitions")
	}
}

func TestDynamicToolCatalogNeverAddsImplicitOrResumeDefinitions(t *testing.T) {
	for _, method := range []string{"thread/start", "thread/resume"} {
		t.Run(method, func(t *testing.T) {
			var wire strings.Builder
			client := NewClient(writeCloser{&wire}, strings.NewReader(`{"jsonrpc":"2.0","id":1,"result":{"thread":{"id":"bound-thread"}}}`+"\n"))
			var err error
			if method == "thread/resume" {
				_, err = client.ResumeThread(t.Context(), "bound-thread")
			} else {
				_, err = client.StartThread(t.Context(), "/owner/workspace")
			}
			if err != nil || !strings.Contains(wire.String(), `"method":"`+method+`"`) || strings.Contains(wire.String(), "dynamicTools") {
				t.Fatalf("%s request = %s, %v", method, wire.String(), err)
			}
		})
	}
}

func TestDynamicToolCatalogRejectsDuplicateNamesAndNonObjectSchemas(t *testing.T) {
	valid := DynamicToolSpec{Name: "review", Description: "Read review", InputSchema: json.RawMessage(`{"type":"object"}`)}
	invalid := DynamicToolSpec{Name: "review", Description: "Read review", InputSchema: json.RawMessage(`{"type":"string"}`)}
	for _, specs := range [][]DynamicToolSpec{{valid, valid}, {invalid}} {
		if _, err := NewDynamicToolCatalog(specs); err == nil {
			t.Fatalf("invalid tool catalog accepted: %+v", specs)
		}
	}
}
