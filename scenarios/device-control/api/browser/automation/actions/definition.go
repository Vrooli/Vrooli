// Package actions checks typed browser actions and defines their execution semantics.
package actions

import (
	"fmt"

	action "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// A protobuf oneof permits a payload whose type disagrees with the separate
// action enum. Validate that pairing at both the editor and compiler boundaries.
var paramsByType = func() map[action.ActionType]protoreflect.FieldDescriptor {
	fields := (&action.ActionDefinition{}).ProtoReflect().Descriptor().Oneofs().ByName("params").Fields()
	out := make(map[action.ActionType]protoreflect.FieldDescriptor, fields.Len())
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		kind := enums.StringToActionType(field.JSONName())
		if kind != action.ActionType_ACTION_TYPE_UNSPECIFIED {
			out[kind] = field
		}
	}
	return out
}()

func ParamsField(kind action.ActionType) protoreflect.FieldDescriptor { return paramsByType[kind] }

func ValidateDefinition(def *action.ActionDefinition) error {
	if def == nil {
		return fmt.Errorf("missing required action field")
	}
	if def.GetType() == action.ActionType_ACTION_TYPE_UNSPECIFIED {
		return fmt.Errorf("unspecified action type")
	}
	field := ParamsField(def.GetType())
	if field == nil {
		return fmt.Errorf("unknown action type %d", def.GetType())
	}
	msg := def.ProtoReflect()
	if !msg.Has(field) || !msg.Get(field).Message().IsValid() {
		return fmt.Errorf("%s requires a %s payload", def.GetType(), field.JSONName())
	}
	return nil
}

// These destinations represent explicit control transfers out of a loop body.
const (
	LoopContinueTarget = "__loop_continue__"
	LoopBreakTarget    = "__loop_break__"
)
