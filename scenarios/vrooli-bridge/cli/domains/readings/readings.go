// Package readings is the command line view of each machine's four basics.
package readings

import (
	"context"
	"fmt"
	"strings"

	"vrooli-bridge/cli/internal/session"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"

	readingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings"
	readingsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings/readings_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

type handlers struct {
	client readingsconnect.ReadingsServiceClient
}

// Register builds the readings command group from the manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := session.NewConnectHTTPClient(core)
	h := &handlers{client: readingsconnect.NewReadingsServiceClient(httpClient, baseURL)}
	group, err := cliapp.LoadFromManifest(manifest, "readings", map[string]func(cliapp.RunContext) error{
		"ReadingsService.ListReadings": h.list,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("readings: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	req := &readingsv1.ListReadingsRequest{LatestOnly: !ctx.BoolFlag("history"), Looking: true}
	if node := ctx.Flag("node"); node != "" {
		req.NodeIds = []string{node}
	}
	resp, err := h.client.ListReadings(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("list readings", err, nil)
	}
	results := []string{}
	for _, node := range resp.Msg.GetNodes() {
		results = append(results, lines(node)...)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d machine(s).", len(resp.Msg.GetNodes()))},
		ResultsHeading: "Readings",
		Results:        results,
	})
}

func lines(node *readingsv1.NodeReadings) []string {
	if len(node.GetReadings()) == 0 {
		return []string{node.GetNodeId() + " · no readings"}
	}
	state := "now"
	if !node.GetCurrent() {
		state = "old, last seen " + node.GetLastSeenAt().AsTime().UTC().Format("2006-01-02 15:04:05Z")
	}
	out := make([]string, 0, len(node.GetReadings()))
	for _, r := range node.GetReadings() {
		out = append(out, fmt.Sprintf("%s · %s · %s", node.GetNodeId(), state, describe(r)))
	}
	return out
}

// describe says only what was read: a missing value prints as unknown.
func describe(r *sharedv1.BasicReading) string {
	cpu := "unknown"
	if r.CpuPercent != nil {
		cpu = fmt.Sprintf("%.0f%% of %.0f cores", r.GetCpuPercent(), r.GetCpuCores())
	}
	parts := []string{
		"cpu " + cpu,
		"memory " + capacity(r.MemoryUsedBytes, r.GetMemoryTotalBytes()),
		"storage " + capacity(r.DiskUsedBytes, r.GetDiskTotalBytes()),
	}
	if r.GetGpuName() != "" {
		parts = append(parts, r.GetGpuName()+" "+capacity(r.GpuMemoryUsedBytes, r.GetGpuMemoryTotalBytes()))
	}
	return strings.Join(parts, " · ")
}

func capacity(used *int64, total int64) string {
	const gib = 1 << 30
	switch {
	case total == 0:
		return "unknown"
	case used == nil:
		return fmt.Sprintf("unknown of %.0f GiB", float64(total)/gib)
	}
	return fmt.Sprintf("%.1f of %.0f GiB", float64(*used)/gib, float64(total)/gib)
}
