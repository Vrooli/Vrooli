package transport

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"deployment-manager/deployments"
	ledger "deployment-manager/internal/deployments"
	"deployment-manager/internal/testutil"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestDesktopRequirementsUseExistingApprovalPermissions(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(ledger.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := deployments.NewSQLApprovalsRepository(db)
	if err := repo.SetRequiredPlatforms(t.Context(), "p", []string{"linux"}); err != nil {
		t.Fatal(err)
	}
	permit := func(context.Context) error { return nil }
	deny := func(context.Context) error { return errors.New("refused") }
	h := &Handler{approvals: deployments.NewApprovalsHandler(repo, func(string, map[string]any) {}), authorize: deny, readAuthorize: deny}
	s := approvalsService{Handler: h}
	request := func(m map[string]any) *connect.Request[structpb.Value] {
		t.Helper()
		v, err := structpb.NewValue(m)
		if err != nil {
			t.Fatal(err)
		}
		return connect.NewRequest(v)
	}
	row := func(scope string) map[string]any {
		return map[string]any{"ramp": "scenario-to-desktop", "platform": "desktop", "os": "windows", "device_kind": 1, "delivery_target_id": "win-x64", "architecture": "amd64", "format": "nsis", "installation_scope": scope}
	}
	current, all := row("current-user"), row("all-users")
	set := func(rows ...any) error {
		_, err := s.SetRequiredPlatforms(t.Context(), request(map[string]any{"profile_id": "p", "targets": rows}))
		return err
	}
	get := func() (*connect.Response[structpb.Value], error) {
		return s.GetRequiredPlatforms(t.Context(), request(map[string]any{"profile_id": "p", "include_targets": true}))
	}
	if err := set(current, all); err == nil {
		t.Fatal("unverified writer accepted")
	}
	if _, err := get(); err == nil {
		t.Fatal("unverified reader accepted")
	}
	h.authorize = permit
	if err := set(current, all); err != nil {
		t.Fatal(err)
	}
	if err := set(current, all); err != nil {
		t.Fatal("repeat", err)
	}
	if _, err := get(); err == nil {
		t.Fatal("write authorization incorrectly supplied read permission")
	}
	h.readAuthorize = permit
	wrong := row("all-users")
	wrong["architecture"] = "arm64"
	for _, rows := range [][]any{nil, {}, {current}, {all, all}, {current, wrong}, {row("unspecified")}, {map[string]any{"ramp": "release"}}} {
		if err := set(rows...); err == nil {
			t.Fatal("accepted invalid or weaker declaration", rows)
		}
	}
	if _, err := s.SetRequiredPlatforms(t.Context(), request(map[string]any{"profile_id": "p", "targets": []any{current, all}, "platforms": []any{}})); err == nil {
		t.Fatal("mixed legacy platform mutation accepted")
	}
	got, err := get()
	if err != nil {
		t.Fatal(err)
	}
	rows := got.Msg.GetStructValue().Fields["targets"].GetListValue().Values
	if len(rows) != 3 || rows[0].GetStructValue().Fields["ramp"].GetStringValue() != "release" || rows[1].GetStructValue().Fields["installation_scope"].GetStringValue() != "all-users" || rows[2].GetStructValue().Fields["installation_scope"].GetStringValue() != "current-user" {
		t.Fatal("lost required profile coverage", rows)
	}
}
