package profiles

import (
	"encoding/json"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

// Settings are plain JSON in profile storage. Older Connect writes serialized
// the protobuf envelope instead. Decode those rows on read, including history,
// and use the canonical representation on the next successful mutation.
func decodeSettings(raw []byte, dest *any) error {
	if err := json.Unmarshal(raw, dest); err != nil {
		return err
	}
	obj, ok := (*dest).(map[string]any)
	if !ok || len(obj) != 1 || obj["fields"] == nil {
		return nil
	}
	var legacy commonv1.JsonObject
	if err := protojson.Unmarshal(raw, &legacy); err != nil {
		return nil
	}
	*dest = PlainSettings(&legacy)
	return nil
}

func PlainSettings(obj *commonv1.JsonObject) any {
	if obj == nil {
		return nil
	}
	return plainSetting(&commonv1.JsonValue{Kind: &commonv1.JsonValue_ObjectValue{ObjectValue: obj}})
}

func SettingsMessage(value any) *commonv1.JsonObject {
	return settingValue(value).GetObjectValue()
}

// settingValue converts an arbitrary decoded-JSON Go value into a JsonValue.
func settingValue(v interface{}) *commonv1.JsonValue {
	switch val := v.(type) {
	case nil:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}
	case bool:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_BoolValue{BoolValue: val}}
	case float64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_DoubleValue{DoubleValue: val}}
	case int64:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: val}}
	case int:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_IntValue{IntValue: int64(val)}}
	case string:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: val}}
	case []string:
		list := make([]any, len(val))
		for i, id := range val {
			list[i] = id
		}
		return settingValue(list)
	case []interface{}:
		values := make([]*commonv1.JsonValue, 0, len(val))
		for _, item := range val {
			values = append(values, settingValue(item))
		}
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_ListValue{ListValue: &commonv1.JsonList{Values: values}}}
	case map[string]interface{}:
		fields := make(map[string]*commonv1.JsonValue, len(val))
		for k, item := range val {
			fields[k] = settingValue(item)
		}
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_ObjectValue{ObjectValue: &commonv1.JsonObject{Fields: fields}}}
	default:
		return &commonv1.JsonValue{Kind: &commonv1.JsonValue_NullValue{NullValue: structpb.NullValue_NULL_VALUE}}
	}
}

// plainSetting converts a JsonValue back into a plain decoded-JSON Go value.
func plainSetting(v *commonv1.JsonValue) interface{} {
	if v == nil {
		return nil
	}
	switch k := v.Kind.(type) {
	case *commonv1.JsonValue_BoolValue:
		return k.BoolValue
	case *commonv1.JsonValue_IntValue:
		return k.IntValue
	case *commonv1.JsonValue_DoubleValue:
		return k.DoubleValue
	case *commonv1.JsonValue_StringValue:
		return k.StringValue
	case *commonv1.JsonValue_BytesValue:
		return k.BytesValue
	case *commonv1.JsonValue_ListValue:
		if k.ListValue == nil {
			return []interface{}{}
		}
		out := make([]interface{}, 0, len(k.ListValue.Values))
		for _, item := range k.ListValue.Values {
			out = append(out, plainSetting(item))
		}
		return out
	case *commonv1.JsonValue_ObjectValue:
		if k.ObjectValue == nil {
			return map[string]interface{}{}
		}
		out := make(map[string]interface{}, len(k.ObjectValue.Fields))
		for key, item := range k.ObjectValue.Fields {
			out[key] = plainSetting(item)
		}
		return out
	default:
		return nil
	}
}
