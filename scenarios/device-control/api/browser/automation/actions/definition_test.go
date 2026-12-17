package actions

import (
	"testing"

	"github.com/stretchr/testify/require"
	action "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestTypedActionMatchesExactlyOnePayload(t *testing.T) {
	checked := map[protoreflect.FieldNumber]action.ActionType{}
	for value, name := range action.ActionType_name {
		kind := action.ActionType(value)
		if kind == action.ActionType_ACTION_TYPE_UNSPECIFIED {
			continue
		}
		t.Run(name, func(t *testing.T) {
			field := ParamsField(kind)
			require.NotNil(t, field)
			require.NotNil(t, field.ContainingOneof())
			require.Equal(t, protoreflect.Name("params"), field.ContainingOneof().Name())
			require.NotContains(t, checked, field.Number())
			checked[field.Number()] = kind
			def := &action.ActionDefinition{Type: kind}
			require.Error(t, ValidateDefinition(def))
			def.ProtoReflect().Mutable(field)
			require.NoError(t, ValidateDefinition(def))
			def.Type = action.ActionType_ACTION_TYPE_CLICK
			if kind == def.Type {
				def.Type = action.ActionType_ACTION_TYPE_INPUT
			}
			require.Error(t, ValidateDefinition(def))
		})
	}
	descriptor := (&action.ActionDefinition{}).ProtoReflect().Descriptor()
	require.Len(t, checked, descriptor.Oneofs().ByName("params").Fields().Len())
}
