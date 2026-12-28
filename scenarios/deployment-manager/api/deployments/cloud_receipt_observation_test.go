package deployments

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/receiptsigning"
)

func TestDelayedCloudReceiptRequestsOnlyOneBoundObservation(t *testing.T) {
	for _, change := range []string{"fresh", "refreshed", "still stale", "wrong owner", "wrong first operation", "wrong release", "bad signature", "wrong observation", "unavailable"} {
		t.Run(change, func(t *testing.T) {
			digest := strings.Repeat("b", 64)
			owner := receiptsigning.NewDevelopmentSigner()
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				q := r.URL.Query()
				if n > 2 || r.Method != "GET" || r.URL.Path != "/api/v1/deployments/dep-gov/receipt" || q.Get("operation_id") != "op" || q.Get("release_digest") != digest || (q.Get("observe_active") == "true") != (n == 2) {
					t.Errorf("unexpected observation %d %s %s", n, r.Method, r.URL)
					http.Error(w, "unexpected", 400)
					return
				}
				receipt := governedCloudReceipt(digest, "host:vps.example")
				receipt.OperationID = "op"
				if n == 1 && change != "fresh" || change == "still stale" {
					receipt.ObservedAt = receipt.ObservedAt.Add(-3 * time.Hour)
				}
				switch change {
				case "wrong owner":
					receipt.ProducerRef = "unknown"
				case "wrong first operation":
					receipt.OperationID = "unrelated"
				case "wrong release":
					receipt.ReleaseDigest = strings.Repeat("c", 64)
				case "wrong observation":
					if n == 2 {
						receipt.OperationID = "other"
					}
				case "unavailable":
					if n == 2 {
						http.Error(w, "unavailable", 409)
						return
					}
				}
				raw, err := receipt.CanonicalJSON()
				if err != nil {
					t.Error(err)
					return
				}
				envelope, err := owner.Sign(r.Context(), receiptsigning.PurposeCloudEvidenceReceipt, raw)
				if err != nil {
					t.Error(err)
					return
				}
				receipt.Signature, err = json.Marshal(envelope)
				if err != nil {
					t.Error(err)
					return
				}
				if change == "bad signature" {
					receipt.DestinationDomain = "changed.example"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"receipt": receipt})
			}))
			defer server.Close()
			c := NewHTTPCloudHealthClientAt(server.URL, nil)
			c.receiptVerificationStrict = true
			c.receiptVerifier = owner
			run := cloudDeploymentRun{client: c, operationID: "op", deploymentID: "dep-gov", request: &CloudDeploymentRequest{TargetID: "host:vps.example", ExpectedReleaseDigest: digest, BundleSHA256: strings.Repeat("a", 64)}}
			receipt, err := run.readCloudReceipt(t.Context())
			want := int32(1)
			switch change {
			case "refreshed", "still stale", "wrong observation", "unavailable":
				want = 2
			}
			if got := calls.Load(); got != want {
				t.Errorf("reads=%d want %d error %v", got, want, err)
			}
			if change == "fresh" || change == "refreshed" {
				if err != nil || receipt == nil || time.Since(receipt.ObservedAt) > time.Minute {
					t.Fatalf("missing fresh observation: %+v %v", receipt, err)
				}
			} else if err == nil || receipt != nil {
				t.Fatal("accepted unconfirmed activation")
			}
		})
	}
}
