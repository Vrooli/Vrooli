package scenariocli

import (
	"bytes"
	"encoding/json"
	"io"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// writeScenarioStatusJSON renders the canonical scenario status payload with
// additive compatibility aliases. `state` mirrors the canonical `status` field
// and `health` mirrors the canonical `health_status` field; both are read from
// the same projection so no parallel status state exists. Consumers written
// against either spelling observe identical facts.
func writeScenarioStatusJSON(w io.Writer, msg proto.Message) error {
	compact, err := protojson.MarshalOptions{
		UseProtoNames:   true,
		EmitUnpopulated: true,
	}.Marshal(msg)
	if err != nil {
		return err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(compact, &envelope); err != nil {
		return err
	}
	if raw, ok := envelope["scenario"]; ok {
		aliased, err := addScenarioStatusAliases(raw)
		if err != nil {
			return err
		}
		envelope["scenario"] = aliased
	}
	if raw, ok := envelope["scenarios"]; ok {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		for index := range items {
			aliased, err := addScenarioStatusAliases(items[index])
			if err != nil {
				return err
			}
			items[index] = aliased
		}
		aliased, err := json.Marshal(items)
		if err != nil {
			return err
		}
		envelope["scenarios"] = aliased
	}
	out, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out, "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err = w.Write(buf.Bytes())
	return err
}

// addScenarioStatusAliases copies the canonical status and health_status values
// onto their compatibility key names without altering the canonical fields.
func addScenarioStatusAliases(raw json.RawMessage) (json.RawMessage, error) {
	var item map[string]json.RawMessage
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, err
	}
	if state, ok := item["status"]; ok {
		if _, exists := item["state"]; !exists {
			item["state"] = state
		}
	}
	if health, ok := item["health_status"]; ok {
		if _, exists := item["health"]; !exists {
			item["health"] = health
		}
	}
	return json.Marshal(item)
}
