package agenttranscript

import (
	"encoding/json"
	"testing"
)

func TestCodexRolloutWireTypesPreserveSharedFieldsAndSkipUnknownQuotaScalars(t *testing.T) {
	var payload CodexRolloutPayload
	line := []byte(`{"type":"token_count","id":"thread-1","turn_id":"turn-7","info":{"last_token_usage":{"input_tokens":12,"output_tokens":3}},"rate_limits":{"primary":{"used_percent":42.5,"window_minutes":300,"reset_at":17},"plan_type":"pro","credits":true}}`)
	if err := json.Unmarshal(line, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Type != "token_count" || payload.ID != "thread-1" || payload.TurnID != "turn-7" {
		t.Fatalf("rollout payload identity = %+v", payload)
	}
	if payload.Info == nil || payload.Info.LastTokenUsage == nil || payload.Info.LastTokenUsage.InputTokens != 12 || payload.Info.LastTokenUsage.OutputTokens != 3 {
		t.Fatalf("rollout token usage = %+v", payload.Info)
	}
	if len(payload.RateLimits) != 1 || payload.RateLimits["primary"].UsedPercent == nil || *payload.RateLimits["primary"].UsedPercent != 42.5 || payload.RateLimits["primary"].WindowMinutes != 300 {
		t.Fatalf("rollout quota windows = %+v", payload.RateLimits)
	}

	var message CodexRolloutPayload
	if err := json.Unmarshal([]byte(`{"type":"message","internal_chat_message_metadata_passthrough":{"content_item_kinds":["text","tool_use"],"content_item_metadata":[{"provenance":{"type":"operator"}},{"provenance":{"type":"assistant"}}]}}`), &message); err != nil {
		t.Fatal(err)
	}
	kinds, provenance := message.Metadata.SourceEvidence()
	if len(kinds) != 2 || kinds[1] != "tool_use" || len(provenance) != 2 || provenance[0] != "operator" || provenance[1] != "assistant" {
		t.Fatalf("message source evidence = %v / %v", kinds, provenance)
	}
}
