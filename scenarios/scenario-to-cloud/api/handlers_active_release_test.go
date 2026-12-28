package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
	"scenario-to-cloud/reach/sshadapter"
)

func TestReceiptObservationRequiresCurrentTargetActivation(t *testing.T) {
	for _, change := range []string{"matching", "unreachable", "interrupted", "operation", "target", "bundle", "release", "fence", "changed during read", "foreign request"} {
		t.Run(change, func(t *testing.T) {
			srv, repo, _, _, _ := newPublicationTestServer(t, "late-"+strings.ReplaceAll(change, " ", "-"))
			op := admitReceiptOperation(t, repo, false, pubBundle, pubRelease)
			if err := finishReceiptOperation(t.Context(), repo, op, execplan.OpReleaseActivate); err != nil {
				t.Fatal(err)
			}
			stored, err := repo.GetOperation(t.Context(), op.ID)
			if err != nil {
				t.Fatal(err)
			}
			at := stored.TerminalAt.Add(3 * time.Hour)
			srv.publicationDeps.now = func() time.Time { return at }
			active := map[string]any{"active_release": pubRelease, "operation_id": op.ID, "fence": stored.Fence, "activated_at": stored.TerminalAt.Format(time.RFC3339Nano)}
			artifact := map[string]any{"digest": pubRelease, "bundle_sha256": pubBundle}
			view := map[string]any{"deployment_id": "dep-pub", "active": active, "releases": []any{artifact}}
			id := op.ID
			switch change {
			case "interrupted":
				view["interrupted_activation"] = map[string]string{"candidate": pubOther}
			case "operation":
				active["operation_id"] = "other"
			case "target":
				view["deployment_id"] = "dep-other"
			case "bundle":
				artifact["bundle_sha256"] = pubOther
			case "release":
				active["active_release"] = pubOther
			case "fence":
				active["fence"] = stored.Fence + 1
			case "foreign request":
				id = "previous"
			}
			reads := 0
			srv.sshRunner.(*FakeSSHRunner).Handler = func(command string) (sshadapter.Result, error, bool) {
				reads++
				if !strings.Contains(command, "release") || !strings.Contains(command, "list") || !strings.Contains(command, "dep-pub") {
					t.Errorf("wrong target read %s", command)
				}
				if change == "unreachable" {
					return sshadapter.Result{ExitCode: 1}, nil, true
				}
				if change == "changed during read" {
					if err := repo.UpdateDeploymentStatus(t.Context(), "dep-pub", domain.StatusStopped, nil, nil); err != nil {
						t.Error(err)
					}
				}
				raw, _ := json.Marshal(view)
				return sshadapter.Result{Stdout: string(raw)}, nil, true
			}
			old := readSignedOperation(t, srv, op.ID, pubRelease)
			if old.ObservedAt != stored.TerminalAt.UTC().Format(time.RFC3339Nano) || reads != 0 {
				t.Fatal("normal receipt changed its time or contacted the target")
			}
			path := "/api/v1/deployments/dep-pub/receipt?observe_active=true&operation_id=" + id + "&release_digest=" + pubRelease
			rec, _ := callJSON(t, srv, http.MethodGet, path, nil)
			if change != "matching" {
				if rec.Code != http.StatusConflict {
					t.Fatalf("accepted %s: %d %s", change, rec.Code, rec.Body.String())
				}
				if change == "foreign request" && reads != 0 {
					t.Fatal("contacted target for foreign operation")
				}
				return
			}
			var out struct{ Receipt domain.CloudDeploymentReceipt }
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Receipt.ObservedAt != at.Format(time.RFC3339Nano) || out.Receipt.OperationID != op.ID || out.Receipt.VerifySignature(t.Context(), srv.publicationDeps.signer) != nil || reads != 1 {
				t.Fatalf("missing current signed observation: %d %s (reads=%d)", rec.Code, rec.Body.String(), reads)
			}
			if next := readSignedOperation(t, srv, op.ID, pubRelease); next.ObservedAt != old.ObservedAt || reads != 1 {
				t.Fatal("historical activation changed after observation")
			}
		})
	}
}
