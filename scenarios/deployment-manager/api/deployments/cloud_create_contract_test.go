package deployments

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

// Scenario to Cloud rejects unknown fields. In particular, the full readiness
// review is local to DM and is not a field on CreateDeploymentRequest.
func TestCloudCreateUsesOnlyOwnerStagingFields(t *testing.T) {
	fields := map[string]string{"candidate_release_digest": "candidate", "candidate_source_revision": "revision", "bundle_sha256": "checksum", "staging_operation_id": "operation", "staging_target_id": "machine:bridge"}
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]json.RawMessage
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/deployments" || json.NewDecoder(r.Body).Decode(&payload) != nil {
			http.Error(w, "invalid deployment request", 400)
			return
		}
		got := map[string]string{}
		for key, value := range payload {
			if key == "manifest" && string(value) == `{"scenario":"web-console"}` {
				continue
			}
			var item string
			if json.Unmarshal(value, &item) != nil {
				t.Errorf("unexpected create field %q", key)
				continue
			}
			got[key] = item
		}
		if _, ok := payload["manifest"]; !ok || !reflect.DeepEqual(got, fields) {
			t.Errorf("unexpected create contract: %v", got)
		}
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"deployment":{"id":"staging"}}`))
	}))
	defer owner.Close()
	request := &CloudDeploymentRequest{
		DeploymentCreatedForThisRelease: true, StagingOperationID: "operation", TargetID: "machine:bridge",
		CandidateReleaseDigest: "candidate", CandidateSourceRevision: "revision", BundleSHA256: "checksum",
		Manifest: json.RawMessage(`{"scenario":"web-console"}`), Review: &CloudReviewIdentity{ReviewKey: "original"},
	}
	id, err := NewHTTPCloudHealthClientAt(owner.URL, nil).ensureCloudDeployment(t.Context(), request)
	if err != nil || id != "staging" || request.Review.ReviewKey != "original" {
		t.Fatalf("staging create: id=%s err=%v", id, err)
	}
}
