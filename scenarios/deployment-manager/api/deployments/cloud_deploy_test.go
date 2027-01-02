package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCloudResumeRequiresExactOperationOnEveryRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		read   int32
		change func(*cloudOperationStanding)
	}{
		{"different operation", 1, func(s *cloudOperationStanding) { s.OperationID = "other" }},
		{"different deployment", 2, func(s *cloudOperationStanding) { s.DeploymentID = "other" }},
		{"different request", 2, func(s *cloudOperationStanding) { s.RequestKey = "other" }},
		{"unknown state", 2, func(s *cloudOperationStanding) { s.State = "unknown" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/vrooli.scenario_to_cloud.v1.operations.OperationsService/GetOperation" {
					t.Errorf("unexpected operation or deployment call %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				s := cloudOperationStanding{OperationID: "op", DeploymentID: "deployment", RequestKey: "stable", State: "running"}
				if reads.Add(1) == tc.read {
					s.State = "succeeded"
					tc.change(&s)
				}
				_ = json.NewEncoder(w).Encode(s)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			client := NewHTTPCloudHealthClientAt(server.URL, nil)
			client.pollInterval = time.Millisecond
			got, err := client.DeployCloud(ctx, &CloudDeploymentRequest{
				RequestKey: "stable", ExistingOperationID: "op", ExistingDeploymentID: "deployment", Manifest: json.RawMessage(`{}`),
			})
			if got != nil || !errors.Is(err, ErrCloudOperationAmbiguous) || reads.Load() != tc.read {
				t.Fatalf("got receipt=%+v err=%v after %d reads", got, err, reads.Load())
			}
		})
	}
}

func TestCloudRecoveryRequiresEffectProofImmediatelyAndAfterPolling(t *testing.T) {
	for _, poll := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			receipt := CloudRecoveryReceipt{SchemaVersion: 1, DeploymentID: "deployment", OperationID: "op", Action: "rollback",
				Outcome: "rolled_back", Health: "healthy", BundleSHA256: "bundle", ObservedAt: time.Now().UTC()}
			if poll && r.Method == http.MethodPost {
				receipt.Outcome = "running"
			}
			// Missing the external effect proof must always prevent success.
			_ = json.NewEncoder(w).Encode(map[string]any{"receipt": receipt})
		}))
		client := NewHTTPCloudHealthClientAt(server.URL, nil)
		got, err := client.RecoverCloud(t.Context(), &CloudRecoveryRequest{DeploymentID: "deployment", Action: "rollback"})
		server.Close()
		if err == nil || got != nil {
			t.Fatalf("poll=%v accepted recovery without external receipt: %+v", poll, got)
		}
	}
}
