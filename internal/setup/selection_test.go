package setup

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestValidateSelectionContractRejectsUnknownVersion(t *testing.T) {
	selection := &setupv1.Selection{SchemaVersion: "v99"}
	err := ValidateSelectionContract(selection)
	if err == nil || !strings.Contains(err.Error(), "unsupported setup selection schema version") {
		t.Fatalf("ValidateSelectionContract error = %v", err)
	}
}

func TestValidateSelectionContractRequiresCurrentVersion(t *testing.T) {
	if err := ValidateSelectionContract(&setupv1.Selection{SchemaVersion: SelectionSchemaVersion}); err != nil {
		t.Fatalf("current version rejected: %v", err)
	}
	for _, version := range []string{"", "v99"} {
		if err := ValidateSelectionContract(&setupv1.Selection{SchemaVersion: version}); err == nil {
			t.Fatalf("version %q accepted", version)
		}
	}
}

func TestDecodeSelectionB64RoundTripsTypedSelection(t *testing.T) {
	want := &setupv1.Selection{SchemaVersion: "v1", Target: "node-1", Scenarios: []string{"web", "worker"}, OptionalResources: []string{"redis"}, Apply: true}
	raw, err := protojson.Marshal(want)
	if err != nil {
		t.Fatalf("marshal selection: %v", err)
	}
	got, err := DecodeSelectionB64(base64.RawURLEncoding.EncodeToString(raw))
	if err != nil {
		t.Fatalf("DecodeSelectionB64: %v", err)
	}
	if got.GetSchemaVersion() != want.GetSchemaVersion() || got.GetTarget() != want.GetTarget() || !strings.EqualFold(strings.Join(got.GetScenarios(), ","), "web,worker") || got.GetOptionalResources()[0] != "redis" || !got.GetApply() {
		t.Fatalf("decoded selection = %+v", got)
	}
}

func TestDecodeSelectionB64RejectsUnsupportedVersion(t *testing.T) {
	raw, err := protojson.Marshal(&setupv1.Selection{SchemaVersion: "v99"})
	if err != nil {
		t.Fatalf("marshal selection: %v", err)
	}
	_, err = DecodeSelectionB64(base64.RawURLEncoding.EncodeToString(raw))
	if err == nil || !strings.Contains(err.Error(), "unsupported setup selection schema version") {
		t.Fatalf("DecodeSelectionB64 error = %v", err)
	}
}

func TestOperatorInputKindsStayAlignedWithWireEnum(t *testing.T) {
	for _, kind := range []operatorcapability.Kind{
		operatorcapability.KindSecret, operatorcapability.KindChoice, operatorcapability.KindConfirm,
		operatorcapability.KindPath, operatorcapability.KindEnum, operatorcapability.KindBoolean,
		operatorcapability.KindDuration, operatorcapability.KindConfirmation,
	} {
		if value, ok := OperatorInputKind(kind); !ok || value == setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_UNSPECIFIED {
			t.Fatalf("operator input kind %q has no wire enum", kind)
		}
	}
}
