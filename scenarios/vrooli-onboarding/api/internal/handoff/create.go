package handoff

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/internal/operatorstate"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func validateSelectionContract(selection *setupv1.Selection) error {
	if selection == nil {
		return fmt.Errorf("setup selection is required")
	}
	if err := setupcontract.ValidateSelectionVersion(selection.GetSchemaVersion()); err != nil {
		return err
	}
	return nil
}

func Here() Service {
	return Service{Create: createHandoff, Get: getHandoff}
}

func createHandoff(ctx context.Context, request *selectionv1.CreateHandoffRequest) (*selectionv1.CreateHandoffResponse, error) {
	if request == nil {
		return nil, fmt.Errorf("handoff request is required")
	}
	selection, err := effectiveHandoffSelection(ctx, request)
	if err != nil {
		return nil, err
	}
	if target := strings.TrimSpace(request.GetTarget()); target != "" {
		if selectedTarget := strings.TrimSpace(selection.GetTarget()); selectedTarget != "" && selectedTarget != target {
			// A caller contract error, not a server fault: the REST adapter maps
			// FailedPrecondition to 412 so callers stop reading it as a 500.
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("selection target %q does not match handoff target %q", selectedTarget, target))
		}
		selection.Target = target
	}
	// Without a deployment this only answers with the selection. A deployment
	// names itself and its target, so that nobody else can go on with its handoff.
	if strings.TrimSpace(request.GetDeploymentId()) == "" {
		return &selectionv1.CreateHandoffResponse{Selection: selection}, nil
	}
	if strings.TrimSpace(request.GetTarget()) == "" || strings.TrimSpace(request.GetMachineId()) == "" || strings.TrimSpace(request.GetNodeId()) == "" {
		return nil, fmt.Errorf("target, machine_id, and node_id are required for a durable handoff")
	}
	if request.GetEnrollmentGeneration() == 0 || request.GetDesiredRevision() == 0 {
		return nil, fmt.Errorf("enrollment_generation and desired_revision are required for a durable handoff")
	}
	actorScope, err := verifiedHandoffActor(ctx)
	if err != nil {
		return nil, err
	}
	selectionDigest, err := handoffSelectionDigest(selection)
	if err != nil {
		return nil, err
	}
	closureDigest, err := handoffClosureDigest(ctx, request, selection)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical handoff closure: %w", err)
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	for _, existing := range state.Handoffs {
		if existing.RequestKey == strings.TrimSpace(request.GetRequestKey()) && existing.RequestKey != "" && existing.DeploymentID == strings.TrimSpace(request.GetDeploymentId()) && existing.ActorScope == actorScope {
			if existing.Target != strings.TrimSpace(request.GetTarget()) || existing.MachineID != strings.TrimSpace(request.GetMachineId()) || existing.NodeID != strings.TrimSpace(request.GetNodeId()) || existing.NodeKind != strings.TrimSpace(request.GetNodeKind()) || existing.EnrollmentGeneration != request.GetEnrollmentGeneration() || existing.DesiredRevision != request.GetDesiredRevision() || existing.SelectionDigest != selectionDigest || existing.ClosureDigest != closureDigest {
				return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("handoff request key is already bound to a different target revision or selection"))
			}
			return &selectionv1.CreateHandoffResponse{Selection: selection, Handoff: handoffProto(existing)}, nil
		}
	}
	id, err := newHandoffID()
	if err != nil {
		return nil, err
	}
	now := installation.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	missing := sortedStrings(request.GetMissing())
	record := operatorstate.Handoff{
		ID: id, RequestKey: strings.TrimSpace(request.GetRequestKey()),
		DeploymentID: strings.TrimSpace(request.GetDeploymentId()), Target: strings.TrimSpace(request.GetTarget()),
		MachineID: strings.TrimSpace(request.GetMachineId()), NodeID: strings.TrimSpace(request.GetNodeId()), NodeKind: strings.TrimSpace(request.GetNodeKind()),
		EnrollmentGeneration: request.GetEnrollmentGeneration(), DesiredRevision: request.GetDesiredRevision(), ActorScope: actorScope,
		SelectionDigest: selectionDigest, ClosureDigest: closureDigest, Missing: missing, Selection: handoffSelection(selection), State: "pending", CreatedAt: now, UpdatedAt: now,
	}
	handoffs := make(map[string]operatorstate.Handoff, len(state.Handoffs)+1)
	for key, value := range state.Handoffs {
		handoffs[key] = value
	}
	handoffs[id] = record
	patch, err := json.Marshal(map[string]any{"handoffs": handoffs})
	if err != nil {
		return nil, err
	}
	if _, err := installation.SettingsStore().ApplyAtRevision(ctx, operatorstate.Revision(state), patch); err != nil {
		return nil, fmt.Errorf("persist onboarding handoff: %w", err)
	}
	return &selectionv1.CreateHandoffResponse{Selection: selection, Handoff: handoffProto(record)}, nil
}

func handoffClosureDigest(ctx context.Context, request *selectionv1.CreateHandoffRequest, selection *setupv1.Selection) (string, error) {
	root, models, err := selectionInputs()
	if err != nil {
		return "", err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return "", err
	}
	if request.GetDesiredSelection() != nil {
		selectedScenarios, selectedResources := map[string]bool{}, map[string]bool{}
		for _, name := range selection.GetScenarios() {
			selectedScenarios[strings.ToLower(strings.TrimSpace(name))] = true
		}
		for _, name := range selection.GetOptionalResources() {
			selectedResources[strings.ToLower(strings.TrimSpace(name))] = true
		}
		for i := range models {
			name := strings.ToLower(strings.TrimSpace(models[i].Name))
			models[i].Mode = ""
			if models[i].SystemRequired || selectedScenarios[name] {
				models[i].Mode = operatorstate.ModeAlwaysOn
			}
		}
		state.Resources = map[string]operatorstate.EnabledChoice{}
		for name := range selectedResources {
			enabled := true
			state.Resources[name] = operatorstate.EnabledChoice{Enabled: &enabled}
		}
	}
	return shippingDigest(root, models, state)
}

func effectiveHandoffSelection(ctx context.Context, request *selectionv1.CreateHandoffRequest) (*setupv1.Selection, error) {
	if request.GetDesiredSelection() != nil {
		selection := protoCloneSelection(request.GetDesiredSelection())
		if err := validateSelectionContract(selection); err != nil {
			return nil, err
		}
		normalizeHandoffSelection(selection)
		return selection, nil
	}
	if strings.TrimSpace(request.GetNodeId()) == "" {
		return nil, fmt.Errorf("node_id is required")
	}
	root, models, err := selectionInputs()
	if err != nil {
		return nil, err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	closure, err := installation.ClosureOf(root, models, state)
	if err != nil {
		return nil, err
	}
	requirements, err := hostcheck.For(root, state, closure)
	if err != nil {
		return nil, err
	}
	selection := &setupv1.Selection{SchemaVersion: setupcontract.SelectionSchemaVersion, Apply: true, OperatingMode: map[string]string{}}
	for _, model := range models {
		if model.Selected() {
			selection.Scenarios = append(selection.Scenarios, model.Name)
		}
		if model.Mode != "" {
			selection.OperatingMode[model.Name] = string(model.Mode)
		}
	}
	for _, member := range closure.Resources {
		if !member.Required {
			selection.OptionalResources = append(selection.OptionalResources, member.Name)
		}
	}
	for _, item := range requirements.Tools {
		if item.Status == "opted_in" {
			selection.HostTools = append(selection.HostTools, item.Name)
		}
	}
	for _, item := range requirements.Safeguards {
		if item.Status == "opted_in" {
			selection.HostSafeguards = append(selection.HostSafeguards, item.Name)
		}
	}
	normalizeHandoffSelection(selection)
	return selection, nil
}

func verifiedHandoffActor(ctx context.Context) (string, error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || strings.TrimSpace(principal.Subject) == "" || strings.TrimSpace(string(principal.Source)) == "" {
		return "", fmt.Errorf("verified actor scope is required for a durable handoff")
	}
	return strings.TrimSpace(string(principal.Source)) + ":" + strings.TrimSpace(principal.Subject), nil
}

func newHandoffID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate handoff identity: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func handoffSelectionDigest(selection *setupv1.Selection) (string, error) {
	encoded, err := protojson.Marshal(selection)
	if err != nil {
		return "", fmt.Errorf("encode handoff selection: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func normalizeHandoffSelection(selection *setupv1.Selection) {
	selection.SchemaVersion = setupcontract.SelectionSchemaVersion
	selection.Apply = true
	sort.Strings(selection.Scenarios)
	sort.Strings(selection.OptionalResources)
	sort.Strings(selection.HostTools)
	sort.Strings(selection.HostSafeguards)
	if len(selection.OperatingMode) == 0 {
		selection.OperatingMode = nil
	}
}

func sortedStrings(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	return result
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func protoCloneSelection(selection *setupv1.Selection) *setupv1.Selection {
	if selection == nil {
		return nil
	}
	return proto.Clone(selection).(*setupv1.Selection)
}

func handoffSelection(selection *setupv1.Selection) operatorstate.HandoffSelection {
	return operatorstate.HandoffSelection{SchemaVersion: selection.GetSchemaVersion(), Scenarios: append([]string(nil), selection.GetScenarios()...), OptionalResources: append([]string(nil), selection.GetOptionalResources()...), HostTools: append([]string(nil), selection.GetHostTools()...), HostSafeguards: append([]string(nil), selection.GetHostSafeguards()...), OperatingMode: cloneStringMap(selection.GetOperatingMode())}
}

func selectionFromHandoff(value operatorstate.HandoffSelection) *setupv1.Selection {
	return &setupv1.Selection{SchemaVersion: value.SchemaVersion, Apply: true, Scenarios: append([]string(nil), value.Scenarios...), OptionalResources: append([]string(nil), value.OptionalResources...), HostTools: append([]string(nil), value.HostTools...), HostSafeguards: append([]string(nil), value.HostSafeguards...), OperatingMode: cloneStringMap(value.OperatingMode)}
}

func handoffProto(value operatorstate.Handoff) *selectionv1.Handoff {
	return &selectionv1.Handoff{Id: value.ID, Reference: "vrooli-onboarding://handoffs/" + value.ID, DeploymentId: value.DeploymentID, Target: value.Target, MachineId: value.MachineID, NodeId: value.NodeID, NodeKind: value.NodeKind, EnrollmentGeneration: value.EnrollmentGeneration, DesiredRevision: value.DesiredRevision, ActorScope: value.ActorScope, SelectionDigest: value.SelectionDigest, Missing: append([]string(nil), value.Missing...), State: value.State, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, ClosureDigest: value.ClosureDigest}
}

func getHandoff(ctx context.Context, request *selectionv1.GetHandoffRequest) (*selectionv1.GetHandoffResponse, error) {
	actorScope, err := verifiedHandoffActor(ctx)
	if err != nil {
		return nil, err
	}
	id := strings.TrimPrefix(strings.TrimSpace(request.GetReference()), "vrooli-onboarding://handoffs/")
	if id == "" || id == strings.TrimSpace(request.GetReference()) {
		return nil, fmt.Errorf("handoff reference is invalid")
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, err
	}
	record, ok := state.Handoffs[id]
	if !ok {
		return nil, fmt.Errorf("handoff %q was not found", id)
	}
	if record.State != "pending" || record.ActorScope != actorScope || record.DeploymentID != strings.TrimSpace(request.GetDeploymentId()) || record.Target != strings.TrimSpace(request.GetTarget()) || record.EnrollmentGeneration != request.GetEnrollmentGeneration() || record.DesiredRevision != request.GetDesiredRevision() || record.SelectionDigest != strings.TrimSpace(request.GetSelectionDigest()) {
		return nil, fmt.Errorf("handoff %q is stale or outside the authorized target revision", id)
	}
	return &selectionv1.GetHandoffResponse{Handoff: handoffProto(record), Selection: selectionFromHandoff(record.Selection)}, nil
}

func selectionInputs() (string, []installation.App, error) {
	root, err := installation.Catalog()
	if err != nil {
		return "", nil, err
	}
	models, err := installation.Apps()
	if err != nil {
		return "", nil, err
	}
	return root, models, nil
}
