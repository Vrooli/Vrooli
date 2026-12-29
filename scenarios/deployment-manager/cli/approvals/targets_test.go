package approvals

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/structpb"
)

type scopedApprovalClient struct {
	fakeApprovalsClient
	writes int
}

func (f *scopedApprovalClient) GetRequiredPlatforms(_ context.Context, r *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	if !r.Msg.GetStructValue().Fields["include_targets"].GetBoolValue() {
		panic("expected target read")
	}
	value, _ := structpb.NewValue(map[string]any{"profile_id": "p", "targets": []any{}})
	return connect.NewResponse(value), nil
}
func (f *scopedApprovalClient) SetRequiredPlatforms(_ context.Context, r *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	f.writes++
	return connect.NewResponse(r.Msg), nil
}

func TestExactTargetsRequireCompatibleReader(t *testing.T) {
	args := []string{"platforms", "set", "p", "--targets-json", `[{"ramp":"scenario-to-desktop","platform":"desktop","device_kind":1,"os":"windows","delivery_target_id":"win-x64","format":"nsis","architecture":"amd64","installation_scope":"current-user"}]`}
	old := &fakeApprovalsClient{}
	if err := NewWithConnectClient(nil, old).Run(args); err == nil || old.lastMethod != "GetRequiredPlatforms" {
		t.Fatalf("legacy peer received mutation: %s, %v", old.lastMethod, err)
	}
	owner := &scopedApprovalClient{}
	cmd := NewWithConnectClient(nil, owner)
	if err := cmd.Run([]string{"platforms", "get", "p", "--targets"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(args); err != nil || owner.writes != 1 {
		t.Fatal(err, owner.writes)
	}
	if err := cmd.Run(append(args, "--platforms", "windows")); err == nil || owner.writes != 1 {
		t.Fatal("mixed platform update")
	}
	if err := cmd.Run([]string{"platforms", "set", "p", "--targets-json", "[]"}); err == nil || owner.writes != 1 {
		t.Fatal("empty scope accepted")
	}
}
