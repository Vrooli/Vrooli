package projectcli

import (
	"fmt"
	"io"
	"strconv"

	projectapp "github.com/vrooli/vrooli/internal/app/project"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/maintenance"
	"github.com/vrooli/vrooli/internal/project"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/templatevalidation"
)

type StatusOptions struct {
	ResourcesOnly bool
	ScenariosOnly bool
}

type StatusResponse struct {
	Options StatusOptions
	Report  project.StatusReport
}

type OrphansResponse = projectapp.OrphansResponse

type LocksResponse = projectapp.LocksResponse

type TemplateValidationCleanupResponse struct {
	Result templatevalidation.CleanupResult
}

func RenderStatusReport(w io.Writer, format cliout.Format, resp StatusResponse) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteProtoJSON(w, ProjectStatusResponseMessage(resp.Report)) }, func(w io.Writer) error {
		if resp.Report.Notice != "" {
			_, _ = fmt.Fprintf(w, "%s\n\n", resp.Report.Notice)
		}
		if !resp.Options.ScenariosOnly {
			_, _ = fmt.Fprintln(w, "Resources")
			rows := make([][]string, 0, len(resp.Report.Resources))
			for _, item := range resp.Report.Resources {
				healthy := "n/a"
				if item.Healthy != nil {
					if *item.Healthy {
						healthy = "healthy"
					} else {
						healthy = "unhealthy"
					}
				}
				rows = append(rows, []string{
					item.Resource.Name,
					cliout.BoolLabel(item.Resource.Enabled),
					cliout.BoolLabel(item.Running),
					healthy,
					item.Message,
				})
			}
			_ = cliout.RenderTable(w, []string{"Name", "Enabled", "Running", "Health", "Status"}, rows)
			_, _ = fmt.Fprintln(w)
		}

		if !resp.Options.ResourcesOnly {
			_, _ = fmt.Fprintln(w, "Scenarios")
			rows := make([][]string, 0, len(resp.Report.Scenarios))
			for _, item := range resp.Report.Scenarios {
				health := ""
				if item.Health != nil {
					health = fmt.Sprint(item.Health)
				}
				rows = append(rows, []string{
					item.Name,
					item.Status,
					fmt.Sprintf("%d", item.Processes),
					health,
					item.Runtime,
				})
			}
			_ = cliout.RenderTable(w, []string{"Name", "Status", "Processes", "Health", "Runtime"}, rows)
			_, _ = fmt.Fprintln(w)
		}

		if resp.Report.Maintenance != nil {
			if total, ok := resp.Report.Summary["agent_sessions"]; ok {
				_, _ = fmt.Fprintf(w, "Agent sessions: %d live (%d in this tree); see `vrooli agent list`\n\n", total, resp.Report.Summary["agent_sessions_in_tree"])
			}
			_, _ = fmt.Fprintln(w, "Maintenance")
			health := resp.Report.Maintenance.HealthSnapshot()
			rows := [][]string{
				{"Tracked processes", strconv.Itoa(resp.Report.Maintenance.TrackedProcesses)},
				{"Running tracked", strconv.Itoa(resp.Report.Maintenance.RunningTracked)},
				{"Child processes", strconv.Itoa(resp.Report.Maintenance.ChildProcesses)},
				{"Zombie processes", strconv.Itoa(resp.Report.Maintenance.ZombieProcesses)},
				{"Orphan processes", strconv.Itoa(resp.Report.Maintenance.OrphanProcesses)},
				{"Overall health", health.OverallStatus},
			}
			_ = cliout.RenderTable(w, []string{"Check", "Value"}, rows)
		}
		return nil
	})
}

func RenderDoctorReport(w io.Writer, format cliout.Format, report project.DoctorReport) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteProtoJSON(w, ProjectDoctorResponseMessage(report.Checks)) }, func(w io.Writer) error {
		rows := make([][]string, 0, len(report.Checks))
		for _, item := range report.Checks {
			rows = append(rows, []string{item.Name, item.Status, item.Message})
		}
		return cliout.RenderTable(w, []string{"Check", "Status", "Message"}, rows)
	})
}

func RenderStopReport(w io.Writer, format cliout.Format, report control.StopReport) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteProtoJSON(w, ProjectStopResponseMessage(report)) }, func(w io.Writer) error {
		for _, item := range report.Stopped {
			_, _ = fmt.Fprintf(w, "Stopped %s\n", item.Name)
		}
		for _, item := range report.Failed {
			_, _ = fmt.Fprintf(w, "Failed %s: %s\n", item.Name, item.Error)
		}
		writeObserved(w, report.Observed)
		return nil
	})
}

func RenderOrphansResponse(w io.Writer, format cliout.Format, resp OrphansResponse) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error {
		if resp.KillReport != nil {
			return cliout.WriteProtoJSON(w, ProjectStopResponseMessage(*resp.KillReport))
		}
		if resp.DryRun {
			return cliout.WriteProtoJSON(w, ProjectOrphansDryRunResponseMessage(resp.List))
		}
		return cliout.WriteProtoJSON(w, ProjectOrphansResponseMessage(resp.List))
	}, func(w io.Writer) error {
		if resp.KillReport != nil {
			typed := *resp.KillReport
			for _, item := range typed.Stopped {
				_, _ = fmt.Fprintf(w, "Stopped orphan PID %s (%s)\n", item.Name, item.Message)
			}
			for _, item := range typed.Failed {
				_, _ = fmt.Fprintf(w, "Failed orphan PID %s: %s\n", item.Name, item.Error)
			}
			writeObserved(w, typed.Observed)
			if len(typed.Stopped) == 0 && len(typed.Failed) == 0 && len(typed.Observed) == 0 {
				_, _ = fmt.Fprintln(w, "No orphaned Vrooli processes found.")
			}
		}
		if resp.DryRun {
			if len(resp.List) == 0 {
				_, _ = fmt.Fprintln(w, "[dry-run] No orphaned Vrooli processes would be killed.")
				return nil
			}
			_, _ = fmt.Fprintf(w, "[dry-run] %d orphaned Vrooli process(es) would be killed:\n", len(resp.List))
			rows := make([][]string, 0, len(resp.List))
			for _, item := range resp.List {
				rows = append(rows, []string{strconv.Itoa(item.PID), strconv.Itoa(item.PPID), item.Command})
			}
			if err := cliout.RenderTable(w, []string{"PID", "PPID", "Command"}, rows); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(w, "Re-run without --dry-run to send SIGTERM (then SIGKILL on unresponsive processes).")
			return nil
		}
		if len(resp.List) == 0 {
			_, _ = fmt.Fprintln(w, "No orphaned Vrooli processes found.")
			return nil
		}
		rows := make([][]string, 0, len(resp.List))
		for _, item := range resp.List {
			rows = append(rows, []string{strconv.Itoa(item.PID), strconv.Itoa(item.PPID), item.Command})
		}
		return cliout.RenderTable(w, []string{"PID", "PPID", "Command"}, rows)
	})
}

func RenderLocksResponse(w io.Writer, format cliout.Format, resp LocksResponse) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error {
		if resp.CleanReport != nil {
			return cliout.WriteProtoJSON(w, ProjectStopResponseMessage(*resp.CleanReport))
		}
		return cliout.WriteProtoJSON(w, ProjectLocksResponseMessage(resp.RuntimeClaims))
	}, func(w io.Writer) error {
		if resp.CleanReport != nil {
			typed := *resp.CleanReport
			for _, item := range typed.Stopped {
				_, _ = fmt.Fprintf(w, "%s: %s\n", item.Name, item.Message)
			}
			for _, item := range typed.Failed {
				_, _ = fmt.Fprintf(w, "Failed %s: %s\n", item.Name, item.Error)
			}
			writeObserved(w, typed.Observed)
			if len(typed.Stopped) == 0 && len(typed.Failed) == 0 && len(typed.Observed) == 0 {
				_, _ = fmt.Fprintln(w, "No stale registry state found.")
			}
		}
		if len(resp.RuntimeClaims) == 0 {
			_, _ = fmt.Fprintln(w, "No registry port claims found.")
			return nil
		}
		if len(resp.RuntimeClaims) > 0 {
			visible := resp.RuntimeClaims
			hiddenExpired := 0
			if !resp.ShowAll {
				visible = make([]maintenance.RuntimeClaimInfo, 0, len(resp.RuntimeClaims))
				for _, item := range resp.RuntimeClaims {
					if item.ClaimStatus == scenarioruntime.ClaimStatusExpired {
						hiddenExpired++
						continue
					}
					visible = append(visible, item)
				}
			}
			_, _ = fmt.Fprintln(w, "Registry claims")
			rows := make([][]string, 0, len(visible))
			for _, item := range visible {
				rows = append(rows, []string{strconv.Itoa(item.Port), item.Scenario, item.InstanceStatus, item.ClaimStatus, item.ListenerStatus, item.RecommendationCode})
			}
			if err := cliout.RenderTable(w, []string{"Port", "Scenario", "Lease", "Claim", "Listener", "Recommendation"}, rows); err != nil {
				return err
			}
			if hiddenExpired > 0 {
				_, _ = fmt.Fprintf(w, "(+%d expired claims hidden — use --all)\n", hiddenExpired)
			}
		}
		return nil
	})
}

func RenderTemplateValidationCleanupResponse(w io.Writer, format cliout.Format, resp TemplateValidationCleanupResponse) error {
	result := resp.Result
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error {
		return cliout.WriteProtoJSONCamel(w, ProjectTemplateCleanupResponseMessage(result))
	}, func(w io.Writer) error {
		_, _ = fmt.Fprintln(w, "Template validation cleanup")
		_, _ = fmt.Fprintf(w, "Status: %s\n", result.Message)
		if len(result.Eligible) > 0 {
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprintln(w, "Eligible")
			for _, run := range result.Eligible {
				_, _ = fmt.Fprintf(w, "  %s  %s  age=%s  retained=%t  %s\n", run.Marker.RunID, run.Marker.Template, run.Age, run.Marker.Retained, run.Marker.TempRoot)
			}
		}
		if len(result.Removed) > 0 {
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprintln(w, "Removed")
			for _, run := range result.Removed {
				_, _ = fmt.Fprintf(w, "  %s  %s\n", run.Marker.RunID, run.Marker.TempRoot)
			}
		}
		if len(result.Skipped) > 0 {
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprintln(w, "Skipped")
			for _, skipped := range result.Skipped {
				label := skipped.Path
				if skipped.Run != nil {
					label = skipped.Run.Marker.RunID
				}
				_, _ = fmt.Fprintf(w, "  %s  %s\n", label, skipped.Reason)
			}
		}
		if len(result.Failures) > 0 {
			_, _ = fmt.Fprintln(w)
			_, _ = fmt.Fprintln(w, "Failures")
			for _, failure := range result.Failures {
				label := failure.Path
				if failure.Run != nil {
					label = failure.Run.Marker.RunID
				}
				if label == "" {
					label = "cleanup"
				}
				_, _ = fmt.Fprintf(w, "  %s  %s\n", label, failure.Error)
			}
		}
		if result.NeedsProtoGenerate {
			_, _ = fmt.Fprintln(w)
			if result.DryRun {
				_, _ = fmt.Fprintln(w, "Next steps: rerun without --dry-run to remove proto artifacts and regenerate packages/proto outputs.")
			} else if !result.ProtoGenerateRan {
				_, _ = fmt.Fprintln(w, "Next steps: run `cd packages/proto && make generate` to refresh proto outputs.")
			}
		}
		return nil
	})
}

func RenderPortDiagnostic(w io.Writer, format cliout.Format, diagnostic maintenance.PortDiagnostic) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error {
		return cliout.WriteProtoJSON(w, ProjectPortDiagnosticResponseMessage(diagnostic))
	}, func(w io.Writer) error {
		_, _ = fmt.Fprintf(w, "Port %d\n", diagnostic.Port)
		if diagnostic.Scenario != "" {
			_, _ = fmt.Fprintf(w, "Scenario: %s\n", diagnostic.Scenario)
		}
		if diagnostic.ListenerInspection.Available {
			if diagnostic.ListenerInspection.Tool != "" {
				_, _ = fmt.Fprintf(w, "Listener inspection: available via %s\n", diagnostic.ListenerInspection.Tool)
			} else {
				_, _ = fmt.Fprintln(w, "Listener inspection: available")
			}
		} else {
			_, _ = fmt.Fprintf(w, "Listener inspection: unavailable (%s)\n", diagnostic.ListenerInspection.Reason)
		}
		if diagnostic.InUse {
			_, _ = fmt.Fprintln(w, "Listeners:")
			for _, listener := range diagnostic.Listeners {
				_, _ = fmt.Fprintf(w, "  PID %d  zombie=%t  %s\n", listener.PID, listener.Zombie, listener.Command)
			}
		} else {
			_, _ = fmt.Fprintln(w, "Listeners: none")
		}
		if len(diagnostic.RegistryClaims) > 0 {
			_, _ = fmt.Fprintln(w, "Registry claims:")
			for _, claim := range diagnostic.RegistryClaims {
				_, _ = fmt.Fprintf(w, "  %s  scenario=%s instance=%s lease=%s claim=%s\n", claim.ClaimID, claim.Scenario, claim.InstanceID, claim.InstanceStatus, claim.ClaimStatus)
			}
		} else {
			_, _ = fmt.Fprintln(w, "Registry claims: none")
		}
		if len(diagnostic.RegistryProcesses) > 0 {
			_, _ = fmt.Fprintln(w, "Registry process refs:")
			for _, ref := range diagnostic.RegistryProcesses {
				pid := ""
				if ref.PID != nil {
					pid = strconv.Itoa(*ref.PID)
				}
				_, _ = fmt.Fprintf(w, "  %s  pid=%s status=%s step=%s\n", ref.RefID, pid, ref.Status, ref.Step)
			}
		}
		if diagnostic.PortPolicy.EphemeralMin > 0 {
			band := diagnostic.PortPolicy.CanonicalBand
			if band == "" {
				band = "outside canonical bands"
			}
			_, _ = fmt.Fprintf(w, "OS ephemeral range: %d-%d (source=%s)\n",
				diagnostic.PortPolicy.EphemeralMin, diagnostic.PortPolicy.EphemeralMax, diagnostic.PortPolicy.EphemeralSource)
			_, _ = fmt.Fprintf(w, "Inside ephemeral range: %t\n", diagnostic.PortPolicy.InsideEphemeralRange)
			_, _ = fmt.Fprintf(w, "Canonical band: %s\n", band)
		}
		_, _ = fmt.Fprintf(w, "Host orphan Vrooli processes: %d (run `vrooli orphans` to list)\n", diagnostic.HostOrphanCount)
		_, _ = fmt.Fprintln(w, "Recommended actions:")
		for _, recommendation := range diagnostic.Recommendations {
			_, _ = fmt.Fprintf(w, "  - %s\n", recommendation)
		}
		return nil
	})
}

func writeObserved(w io.Writer, items []control.ResultItem) {
	for _, item := range items {
		_, _ = fmt.Fprintf(w, "Observed %s: %s\n", item.Name, item.Message)
	}
}
