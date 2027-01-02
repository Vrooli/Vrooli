package releases

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

func (c *Commands) dossier(in input) (*pb.GetReleaseDossierResponse, error) {
	r, err := call(c.operationClient.Dossier, &pb.GetReleaseDossierRequest{ReleaseId: in.Positional("release_id")})
	if err == nil && r.Dossier == nil {
		return nil, errors.New("missing release dossier")
	}
	return r, err
}
func renderDossier(body []byte) error {
	var dossier struct {
		Release struct {
			ID        string `json:"id"`
			ReleaseID string `json:"release_id"`
			Status    string `json:"status"`
		} `json:"release"`
		Health struct {
			Status              string   `json:"status"`
			SupportedControls   []string `json:"supported_controls"`
			UnsupportedControls []string `json:"unsupported_controls"`
		} `json:"health"`
		MissingProof []string `json:"missing_proof"`
	}
	if err := json.Unmarshal(body, &dossier); err != nil {
		fmt.Println(string(body))
		return nil
	}
	if dossier.Release.ID == "" {
		dossier.Release.ID = dossier.Release.ReleaseID
	}
	fmt.Printf("Dossier: %s\nRelease status: %s\nHealth: %s\nSupported recovery controls: %s\nUnavailable recovery controls: %s\n", dossier.Release.ID, dossier.Release.Status, dossier.Health.Status, strings.Join(dossier.Health.SupportedControls, ", "), strings.Join(dossier.Health.UnsupportedControls, ", "))
	if len(dossier.MissingProof) > 0 {
		fmt.Printf("Missing proof: %s\n", strings.Join(dossier.MissingProof, ", "))
	}
	return nil
}

func (c *Commands) health(in input) ([]byte, error) {
	return c.api.Get("/api/v1/releases/"+url.PathEscape(in.Positional("release_id"))+"/health", nil)
}
func renderHealthJSON(ctx cliapp.RunContext, body []byte) error {
	_, err := fmt.Fprintln(ctx.Stdout(), string(body))
	return err
}
func renderHealth(_ cliapp.RunContext, body []byte) error {
	var health struct {
		Status               string   `json:"status"`
		PublicationVerified  bool     `json:"publication_verified"`
		ClientUpdatesHealthy bool     `json:"client_updates_healthy"`
		RecoveryStanding     string   `json:"recovery_standing"`
		SupportedControls    []string `json:"supported_controls"`
		UnsupportedControls  []string `json:"unsupported_controls"`
		Alerts               []struct {
			Code       string `json:"code"`
			Severity   string `json:"severity"`
			Message    string `json:"message"`
			NextAction string `json:"next_action"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(body, &health); err != nil {
		fmt.Println(string(body))
		return nil
	}
	fmt.Printf("Health: %s\nPublication verified: %t\nClient updates healthy: %t\nRecovery: %s\nSupported recovery controls: %s\nUnavailable recovery controls: %s\n", health.Status, health.PublicationVerified, health.ClientUpdatesHealthy, health.RecoveryStanding, strings.Join(health.SupportedControls, ", "), strings.Join(health.UnsupportedControls, ", "))
	for _, alert := range health.Alerts {
		fmt.Printf("Alert [%s/%s]: %s\nNext action: %s\n", alert.Severity, alert.Code, alert.Message, alert.NextAction)
	}
	return nil
}
