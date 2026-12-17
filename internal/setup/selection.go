package setup

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

const SelectionSchemaVersion = "v1"

// ValidateSelectionContract rejects an explicitly supplied selection version
// that this control plane cannot interpret. An empty version remains accepted
// for compatibility with older callers that predate the version field.
func ValidateSelectionContract(selection *setupv1.Selection) error {
	if selection == nil {
		return errors.New("setup selection is required")
	}
	version := strings.TrimSpace(selection.GetSchemaVersion())
	if version != "" && version != SelectionSchemaVersion {
		return fmt.Errorf("unsupported setup selection schema version %q; supported version is %q", version, SelectionSchemaVersion)
	}
	return nil
}

// DecodeSelectionB64 decodes the argv-safe setup/v1 handoff used by remote
// setup invocations. The selection is validated before setup can resolve or
// apply host requirements, so an unsupported contract fails closed.
func DecodeSelectionB64(encoded string) (*setupv1.Selection, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode setup selection: %w", err)
	}
	selection := &setupv1.Selection{}
	if err := protojson.Unmarshal(raw, selection); err != nil {
		return nil, fmt.Errorf("decode setup selection JSON: %w", err)
	}
	if err := ValidateSelectionContract(selection); err != nil {
		return nil, err
	}
	return selection, nil
}

// OperatorInputKind converts the control-plane vocabulary to the versioned
// wire enum. Keeping this mapping beside selection validation gives schema tests
// a single place to detect vocabulary drift.
func OperatorInputKind(kind operatorcapability.Kind) (setupv1.OperatorInputKind, bool) {
	values := map[operatorcapability.Kind]setupv1.OperatorInputKind{
		operatorcapability.KindSecret:       setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_SECRET,
		operatorcapability.KindChoice:       setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_CHOICE,
		operatorcapability.KindConfirm:      setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_CONFIRM,
		operatorcapability.KindPath:         setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_PATH,
		operatorcapability.KindEnum:         setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_ENUM,
		operatorcapability.KindBoolean:      setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_BOOLEAN,
		operatorcapability.KindDuration:     setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_DURATION,
		operatorcapability.KindConfirmation: setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_CONFIRMATION,
	}
	value, ok := values[kind]
	return value, ok
}
