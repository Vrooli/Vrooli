package asset

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog/catalog_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"react-component-library/cli/internal/scenariopath"
	"react-component-library/internal/catalogcoverage"
)

const GroupName = "asset"

type handlers struct {
	catalog      catalogClient
	buildCatalog func(string, string) error
}

type catalogClient interface {
	CheckAsset(context.Context, *connect.Request[catalogv1.CheckAssetRequest]) (*connect.Response[catalogv1.CheckAssetResponse], error)
	RecordGate(context.Context, *connect.Request[catalogv1.RunGateRequest]) (*connect.Response[catalogv1.RunGateResponse], error)
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	// Catalog build and scoped gates can legitimately take longer than the
	// ordinary CLI request budget. The server owns cancellation for the job;
	// the client must not disconnect while a valid asset verdict is finishing.
	httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(core, 20*time.Minute)
	h := &handlers{catalog: catalogconnect.NewCatalogServiceClient(httpClient, baseURL), buildCatalog: buildDerivedCatalog}
	group, err := cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"check":        h.check,
		"record-check": h.recordCheck,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("asset: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) check(ctx cliapp.RunContext) error {
	assetID := strings.TrimSpace(ctx.Positional("asset-id"))
	if assetID == "" {
		return exitError{code: 2, message: "usage: asset check <asset-id>"}
	}
	profile := strings.TrimSpace(ctx.Flag("profile"))
	if profile == "" {
		profile = "publish"
	}
	if profile != "publish" && profile != "edit" {
		return exitError{code: 2, message: "profile must be publish or edit"}
	}
	version := strings.TrimSpace(ctx.Flag("version"))
	resp, err := h.catalog.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: assetID, Version: version, Profile: profile}))
	if err != nil {
		return exitError{code: 2, message: cliapp.WrapAPIError("check asset", err, nil).Error()}
	}
	if resp == nil || resp.Msg == nil {
		return exitError{code: 2, message: "server returned no asset check verdict"}
	}
	if version != "" && resp.Msg.GetVerdict() == "PUBLISHABLE" &&
		(resp.Msg.GetAssetId() != assetID || resp.Msg.GetGateVersion() != version || resp.Msg.GetResolvedVersion() != version || resp.Msg.GetProfile() != profile) {
		return exitError{code: 2, message: fmt.Sprintf("RCL server did not attest the pinned check for %s at %s (asset=%q, gates=%q, resolved=%q, profile=%q)",
			assetID, version, resp.Msg.GetAssetId(), resp.Msg.GetGateVersion(), resp.Msg.GetResolvedVersion(), resp.Msg.GetProfile())}
	}
	if err := writeCheck(os.Stdout, resp.Msg, ctx.JSON() || ctx.BoolFlag("json")); err != nil {
		return err
	}
	switch resp.Msg.Verdict {
	case "PUBLISHABLE":
		return nil
	case "BLOCKED", "STALE_TESTS":
		return exitError{code: 1, message: fmt.Sprintf("asset %s: %s", assetID, resp.Msg.Verdict)}
	case "STALE_CATALOG":
		return exitError{code: 1, message: fmt.Sprintf("asset %s: %s; run `react-component-library asset record-check %s` to refresh and record evidence", assetID, resp.Msg.Verdict, assetID)}
	default:
		return exitError{code: 2, message: fmt.Sprintf("asset %s: %s", assetID, resp.Msg.Verdict)}
	}
}

// recordCheck is the explicit write path paired with check. It refreshes the
// derived catalog projections and records scoped gate evidence (including
// browser-backed appearance evidence when the configured executor is ready),
// then delegates the final verdict to the read-only API.
func (h *handlers) recordCheck(ctx cliapp.RunContext) error {
	assetID := strings.TrimSpace(ctx.Positional("asset-id"))
	if assetID == "" {
		return exitError{code: 2, message: "usage: asset record-check <asset-id>"}
	}
	root, err := findScenarioRoot()
	if err != nil {
		return err
	}
	return h.recordCheckAsset(assetID, root, ctx.JSON() || ctx.BoolFlag("json"))
}

func (h *handlers) recordCheckAsset(assetID, root string, jsonOutput bool) error {
	build := h.buildCatalog
	if build == nil {
		build = buildDerivedCatalog
	}
	if err := build(root, assetID); err != nil {
		return exitError{code: 2, message: fmt.Sprintf("refresh derived catalog files: %v", err)}
	}
	resp, err := h.catalog.RecordGate(context.Background(), connect.NewRequest(&catalogv1.RunGateRequest{All: true, AssetId: assetID}))
	if err != nil {
		return exitError{code: 2, message: cliapp.WrapAPIError("record asset gate evidence", err, nil).Error()}
	}
	if resp == nil || resp.Msg == nil {
		return exitError{code: 2, message: "server returned no recorded gate result"}
	}
	checked, err := h.catalog.CheckAsset(context.Background(), connect.NewRequest(&catalogv1.CheckAssetRequest{AssetId: assetID, Profile: "publish"}))
	if err != nil {
		return exitError{code: 2, message: cliapp.WrapAPIError("check asset after recording evidence", err, nil).Error()}
	}
	if checked == nil || checked.Msg == nil {
		return exitError{code: 2, message: "server returned no asset check verdict"}
	}
	if !jsonOutput {
		fmt.Printf("recorded %d gate evidence row(s) for %s\n", resp.Msg.GetEvidenceRowsWritten(), assetID)
	}
	if err := writeCheck(os.Stdout, checked.Msg, jsonOutput); err != nil {
		return err
	}
	if checked.Msg.GetVerdict() == "PUBLISHABLE" {
		return nil
	}
	return exitError{code: 1, message: fmt.Sprintf("asset %s: %s", assetID, checked.Msg.GetVerdict())}
}

func writeCheck(out io.Writer, report *catalogv1.CheckAssetResponse, jsonOutput bool) error {
	if jsonOutput {
		data, err := protojson.MarshalOptions{UseProtoNames: true, Indent: "  "}.Marshal(report)
		if err != nil {
			return exitError{code: 2, message: err.Error()}
		}
		_, err = fmt.Fprintln(out, string(data))
		return err
	}
	if report.Profile != "" {
		gates := report.GateVersion
		if gates == "" {
			gates = "all versions"
		}
		fmt.Fprintf(out, "%s · profile %s · gate scope %s\n", report.AssetId, report.Profile, gates)
		if report.ResolvedVersion != "" {
			fmt.Fprintln(out, "Resolved component version", report.ResolvedVersion)
		}
	}
	for _, stage := range report.Stages {
		fmt.Fprintf(out, "%-9s %-7s %s (%.1f s)\n", stage.Name, stage.Status, stage.Detail, stage.Seconds)
	}
	for _, finding := range report.Findings {
		if !finding.GetBlocking() {
			continue
		}
		fmt.Fprintf(out, "  %s  %s\n", finding.Code, finding.Message)
		if finding.Remediation != "" {
			fmt.Fprintln(out, "   ", finding.Remediation)
		}
	}
	_, err := fmt.Fprintf(out, "verdict   %-11s (%.1f s)\n", report.Verdict, totalStageSeconds(report.Stages))
	return err
}

func buildDerivedCatalog(root, assetID string) error {
	implementations, err := catalogcoverage.LoadImplementations(filepath.Join(root, "library"))
	if err != nil {
		return err
	}
	var name string
	for _, implementation := range implementations {
		if implementation.CatalogID != assetID && implementation.LibraryID != assetID && implementation.Name != assetID {
			continue
		}
		if name != "" {
			return fmt.Errorf("asset %q has multiple implementations; cannot scope catalog refresh", assetID)
		}
		name = implementation.Name
	}
	if name == "" {
		return fmt.Errorf("asset %q has no library implementation; cannot scope catalog refresh", assetID)
	}
	cmd := exec.CommandContext(context.Background(), "node", "tooling/catalog-build.mjs", "--asset", name, "--releases")
	cmd.Dir = filepath.Join(root, "..", "..", "packages", "react-component-library")
	// The command's stdout is reserved for the final verdict, including JSON.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func findScenarioRoot() (string, error) {
	return scenariopath.Find()
}

func totalStageSeconds(stages []*catalogv1.AssetCheckStage) float64 {
	var total float64
	for _, stage := range stages {
		total += stage.Seconds
	}
	return total
}

type exitError struct {
	code    int
	message string
}

func (e exitError) Error() string { return e.message }
func (e exitError) ExitCode() int { return e.code }
