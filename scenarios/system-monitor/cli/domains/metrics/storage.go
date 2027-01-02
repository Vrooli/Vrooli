package metrics

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"system-monitor/cli/internal/support"
)

func storageRequest(mount, depth string, files bool) (*metricspb.GetDiskDetailRequest, error) {
	req := &metricspb.GetDiskDetailRequest{Mount: mount, VolumesOnly: depth == "", IncludeFiles: files}
	if req.VolumesOnly {
		if files {
			return nil, fmt.Errorf("--include-files requires --scan-depth 1..4")
		}
		return req, nil
	}
	n, err := strconv.Atoi(depth)
	if err != nil || n < 1 || n > 4 {
		return nil, fmt.Errorf("--scan-depth must be an integer from 1 to 4")
	}
	req.Depth = int32(n)
	return req, nil
}

func volumeLine(p *metricspb.DiskPartitionInfo) string {
	if p.GetStatus() != "measured" || p.GetSizeBytes() <= 0 || p.GetUsePercent() < 0 || p.GetUsePercent() > 100 {
		return fmt.Sprintf("%q  unavailable (%s) %s", p.GetMountPoint(), p.GetStatus(), p.GetReason())
	}
	return fmt.Sprintf("%q  %.1f%% used  %s available of %s  %s", p.GetMountPoint(), p.GetUsePercent(), p.GetAvailableHuman(), p.GetSizeHuman(), support.FormatTimestamp(p.GetObservedAt()))
}

func (h *handlers) storage(ctx cliapp.RunContext) error {
	req, err := storageRequest(ctx.Flag("mount"), ctx.Flag("scan-depth"), ctx.BoolFlag("include-files"))
	if err != nil {
		return err
	}
	resp, err := h.client.GetDiskDetail(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("read storage", err, nil)
	}
	data := resp.Msg.GetData()
	if data == nil {
		return fmt.Errorf("server returned no volume data")
	}
	if req.VolumesOnly && data.Depth != 0 {
		return fmt.Errorf("server does not support inventory-only storage reads")
	}
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("Storage · %s", support.FormatTimestamp(data.Timestamp))}, ResultsHeading: "Mounted volumes"}
	for _, volume := range data.Partitions {
		report.Results = append(report.Results, volumeLine(volume))
	}
	if !req.VolumesOnly {
		report.Summary = append(report.Summary, fmt.Sprintf("Scan of %q · depth %d", data.ActiveMount, data.Depth))
		report.ResultsHeading = "Volumes and scan results"
		for _, entry := range data.TopDirectories {
			report.Results = append(report.Results, fmt.Sprintf("Directory  %q  %s", entry.Path, entry.SizeHuman))
		}
		for _, entry := range data.LargestFiles {
			report.Results = append(report.Results, fmt.Sprintf("File  %q  %s", entry.Path, entry.SizeHuman))
		}
	}
	report.Results = append(report.Results, data.Notes...)
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}
