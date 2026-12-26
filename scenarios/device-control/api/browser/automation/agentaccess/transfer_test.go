package agentaccess

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

func TestTransferBudgetVerifiesLeasedDriverUsage(t *testing.T) {
	for _, tc := range []struct {
		name, body        string
		allowed, exceeded bool
	}{
		{"below", `{"transfer_bytes":99,"transfer_errors":0}`, true, false},
		{"boundary", `{"transfer_bytes":100,"transfer_errors":0}`, false, true},
		{"exhausted", `{"transfer_bytes":101,"transfer_errors":0}`, false, true},
		{"partial", `{"transfer_bytes":1,"transfer_errors":1}`, false, false},
		{"unavailable", `{}`, false, false},
		{"negative", `{"transfer_bytes":-1,"transfer_errors":0}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/session/session/status" || r.URL.Query().Get("execution_id") != "owner" || r.URL.Query().Get("lease_id") != "lease" {
					t.Error("wrong session binding")
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			client, err := driver.NewClientWithURL(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			verifier := DriverTransferBudget{Client: client}
			req := sessionpermission.ActionRequest{SessionID: "session", LeaseID: "lease", OwnerID: "owner"}
			err = verifier.AuthorizeBrowserBytes(context.Background(), req, 100)
			if (err == nil) != tc.allowed || errors.Is(err, ErrBrowserTransferBudgetExceeded) != tc.exceeded {
				t.Fatal(err)
			}
			req.LeaseID = ""
			if verifier.AuthorizeBrowserBytes(context.Background(), req, 100) == nil {
				t.Fatal("missing lease accepted")
			}
		})
	}
}
