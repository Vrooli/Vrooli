// Package releases provides the deployment-manager release lifecycle CLI.
// Production registration uses the generated ReleasesService client for
// typed release operations; the package keeps the REST compatibility route
// only for health, which has no typed RPC yet.
package releases

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"deployment-manager/cli/cmdutil"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
)

// Commands provides CLI commands for the release lifecycle.
type Commands struct {
	api             *cliutil.APIClient
	operationClient releasesconnect.ReleasesServiceClient
}

// NewWithOperationClient binds release operations to the generated Releases
// service while retaining the REST client for health and direct compatibility
// construction.
func NewWithOperationClient(api *cliutil.APIClient, client releasesconnect.ReleasesServiceClient) *Commands {
	return &Commands{api: api, operationClient: client}
}

func (c *Commands) list(in input) (*pb.ListReleasesResponse, error) {
	req := &pb.ListReleasesRequest{ProfileId: in.Positional("profile_id")}
	if in.FlagProvided("limit") {
		n, err := strconv.ParseUint(in.Flag("limit"), 10, 32)
		if err != nil {
			return nil, errors.New("invalid release limit")
		}
		req.Limit = uint32(n)
	}
	return call(c.operationClient.List, req)
}
func (c *Commands) get(in input) (*pb.GetReleaseResponse, error) {
	r, err := call(c.operationClient.Get, &pb.GetReleaseRequest{ReleaseId: in.Positional("release_id")})
	if err == nil && r.Release == nil {
		return nil, errors.New("missing release")
	}
	return r, err
}
func renderReleaseList(body []byte) error {
	var envelope struct {
		Releases []map[string]interface{} `json:"releases"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		fmt.Println(string(body))
		return nil
	}
	if len(envelope.Releases) == 0 {
		fmt.Println("No releases found.")
		return nil
	}
	headers := []string{"ID", "CHANNEL", "VERSION", "STATUS", "COMMIT", "CREATED"}
	rows := make([][]string, 0, len(envelope.Releases))
	for _, r := range envelope.Releases {
		if str(r["id"]) == "" {
			r["id"] = r["release_id"]
		}
		rows = append(rows, []string{
			truncate(str(r["id"]), 12),
			str(r["channel"]),
			str(r["release_version"]),
			str(r["status"]),
			truncate(str(r["git_commit_hash"]), 12),
			str(r["created_at"]),
		})
	}
	cmdutil.PrintTable(headers, rows)
	return nil
}

// renderReleaseDetail prints a release record (or {release: ...} envelope)
// as a human-readable report.
func renderReleaseDetail(body []byte) error {
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		fmt.Println(string(body))
		return nil
	}
	rel := raw
	if inner, ok := raw["release"].(map[string]interface{}); ok {
		rel = inner
	}
	if str(rel["id"]) == "" {
		rel["id"] = rel["release_id"]
	}
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Release: %s", str(rel["id"])),
			fmt.Sprintf("Profile: %s", str(rel["profile_id"])),
			fmt.Sprintf("Candidate: %s", str(rel["candidate_id"])),
			fmt.Sprintf("Destination revision: %s", str(rel["destination_revision_id"])),
			fmt.Sprintf("Review: %s", str(rel["readiness_review_key"])),
			fmt.Sprintf("Artifact manifest: %s", str(rel["artifact_digest"])),
			fmt.Sprintf("Channel: %s", str(rel["channel"])),
			fmt.Sprintf("Status: %s", str(rel["status"])),
			fmt.Sprintf("Version: %s", str(rel["release_version"])),
		},
		ResultsHeading: "Per-Platform State",
	}
	if platforms, ok := rel["platforms"].([]interface{}); ok && len(platforms) > 0 {
		for _, p := range platforms {
			pm, ok := p.(map[string]interface{})
			if !ok {
				continue
			}
			line := fmt.Sprintf("%s: %s", str(pm["platform"]), str(pm["status"]))
			if errMsg := str(pm["error"]); errMsg != "" {
				line += " (" + errMsg + ")"
			}
			report.Results = append(report.Results, line)
		}
	} else {
		report.Results = []string{"(no platform rows)"}
	}
	if evidence, ok := rel["verification_evidence"].([]interface{}); ok && len(evidence) > 0 {
		report.RetrievalHints = []string{
			fmt.Sprintf("Verified %d platform(s); use --format json for full evidence", len(evidence)),
		}
	}
	if receipts, ok := rel["publication_receipts"].([]interface{}); ok {
		report.RetrievalHints = append(report.RetrievalHints, fmt.Sprintf("Publication receipts: %d", len(receipts)))
	}
	if receipts, ok := rel["client_update_receipts"].([]interface{}); ok {
		report.RetrievalHints = append(report.RetrievalHints, fmt.Sprintf("Client update receipts: %d", len(receipts)))
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

// str converts an arbitrary value to a string for display.
func str(v interface{}) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

// truncate clips a string to max length with "..." appended on overflow.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
