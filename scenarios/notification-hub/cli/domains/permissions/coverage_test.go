package permissions

import (
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions"
)

func TestPermissionServiceCoverage(t *testing.T) {
	raw, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	cliapp.RequireProtoServiceCoverage(t, raw, v1.File_notification_hub_v1_permissions_permissions_proto, "PermissionPolicyService")
}
