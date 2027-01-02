package jsonvalue

import (
	"encoding/json"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestWrapPreservesIntegerPrecisionAndTypedFields(t *testing.T) {
	value := map[string]any{"largeID": json.Number("9007199254740993"), "fraction": json.Number("1.125"), "typed": map[string]any{"boolValue": true}}
	raw, err := json.Marshal(Wrap(value))
	if err != nil {
		t.Fatal(err)
	}
	var decoded commonv1.JsonValue
	if err := protojson.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	got := decoded.GetObjectValue().GetFields()
	if got["largeID"].GetIntValue() != 9007199254740993 || got["fraction"].GetDoubleValue() != 1.125 || !got["typed"].GetBoolValue() {
		t.Fatal("a workflow value changed during wrapping")
	}
	if value["largeID"] != json.Number("9007199254740993") {
		t.Fatal("caller-owned arguments were mutated")
	}
}

func TestWrapDoesNotRoundIntegerOverflow(t *testing.T) {
	raw, err := json.Marshal(Wrap(json.Number("9223372036854775808")))
	if err != nil {
		t.Fatal(err)
	}
	if err := protojson.Unmarshal(raw, &commonv1.JsonValue{}); err == nil {
		t.Fatal("overflow must reach the decoder as an invalid integer")
	}
}
