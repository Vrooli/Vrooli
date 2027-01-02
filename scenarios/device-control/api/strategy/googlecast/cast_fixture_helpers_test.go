package googlecast

import "encoding/json"

// parseStatus lets fixture tests load recorded JSON maps through the same typed
// production payload decoder the live wire path uses.
func parseStatus(payload map[string]any) ReceiverStatus {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ReceiverStatus{}
	}
	var typed castWirePayload
	if err := json.Unmarshal(encoded, &typed); err != nil {
		return ReceiverStatus{}
	}
	return receiverStatusFromPayload(typed)
}
