package capability

import (
	"encoding/json"
	"fmt"
	"maps"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var aiFields = (&sharedv1.AIParams{}).ProtoReflect().Descriptor().Fields()

// AISettings gives cards and agent calls one projection into AIParams. The
// second map is the typed run envelope, including model, routing and adapters.
// A parameter can be supplied in either shape, never in both.
func (m Manifest) AISettings(values, fields map[string]any) ([]byte, error) {
	custom, ok := fields["op_params"].(map[string]any)
	if fields["op_params"] != nil && !ok {
		return nil, fmt.Errorf("op_params must be an object")
	}
	// Callers can reuse a run envelope for previews, retries and adjacent steps.
	envelope := map[string]any{}
	maps.Copy(envelope, fields)
	nested := m.parameterBindings()
	params := map[string]any{}
	maps.Copy(params, custom)
	for k, v := range values {
		parameter, declared := nested[k]
		if !declared {
			return nil, fmt.Errorf("unknown %s setting %q", m.ID, k)
		}
		if k == "negative" {
			k = "negative_prompt"
		}
		_, top := envelope[k]
		_, sub := params[k]
		if top || sub {
			return nil, fmt.Errorf("duplicate setting %q", k)
		}
		if parameter {
			params[k] = v
		} else {
			envelope[k] = v
		}
	}
	if len(params) > 0 {
		envelope["op_params"] = params
	}
	return json.Marshal(envelope)
}

func (m Manifest) parameterBindings() map[string]bool {
	nested := map[string]bool{}
	for _, p := range m.IO.Inputs {
		if p.Kind == "text" {
			nested[p.Name] = false
		}
	}
	for _, s := range m.Settings {
		// Prompt and optional seed are read directly by the job system. An
		// omitted seed would otherwise replace an intentional zero with a
		// random value. Legacy scalar controls without presence keep their
		// nested form so zero also survives for those settings.
		field := aiFields.ByName(protoreflect.Name(s.ID))
		nested[s.ID] = s.Parameter && (field == nil || (!field.HasPresence() && field.Kind() != protoreflect.StringKind))
	}
	return nested
}
