package transport

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

func TestTypedRetirementIntent(t *testing.T) {
	h := &Handler{authorize: func(context.Context) error { return nil }}
	var action string
	h.releaseOperationTeardown = func(w http.ResponseWriter, r *http.Request) {
		action = r.URL.Query().Get("intent")
		_, _ = w.Write([]byte(`{"operation_id":"release-op-1","release_id":"1","profile_id":"web-console/staging","status":"canceled"}`))
	}
	call := func(intent releasesv1.CloudTeardownIntent) error {
		_, err := (releasesService{h}).RequestCloudTeardown(context.Background(), connect.NewRequest(&releasesv1.RequestCloudTeardownRequest{OperationId: "release-op-1", Intent: intent}))
		return err
	}
	for intent, want := range map[releasesv1.CloudTeardownIntent]string{
		releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CHECK:              "check",
		releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_CANCEL_RESERVATION: "cancel-reservation",
		releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_RETRY:              "retry",
		releasesv1.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_IMPORT_RETIREMENT:  "import-retirement",
	} {
		if err := call(intent); err != nil || action != want {
			t.Fatalf("action=%q want=%q: %v", action, want, err)
		}
	}
	action = ""
	if err := call(99); connect.CodeOf(err) != connect.CodeInvalidArgument || action != "" {
		t.Fatalf("unexpected handler invocation: %q %v", action, err)
	}
}
