package apis

import (
	"fmt"
	"os"
	"strings"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func runEndpoints(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis endpoints")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis endpoints <api-id>")
	}
	id := fs.Arg(0)
	raw, err := core.Get("/apis/"+id+"/endpoints", nil)
	if err != nil {
		return err
	}
	var endpoints []map[string]interface{}
	if err := support.Decode(raw, &endpoints); err != nil {
		return err
	}

	rows := make([]string, 0, len(endpoints))
	for _, e := range endpoints {
		method := support.RenderValue(e["method"])
		path := support.RenderValue(e["path"])
		rows = append(rows, fmt.Sprintf("%s %s", method, path))
	}
	if len(rows) == 0 {
		rows = []string{"(no endpoints)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Endpoints for %s: %d", id, len(endpoints))},
		ResultsHeading: "Endpoints",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runNotes(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis notes")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis notes <api-id>")
	}
	id := fs.Arg(0)
	raw, err := core.Get("/apis/"+id+"/notes", nil)
	if err != nil {
		return err
	}
	var notes []support.Note
	if err := support.Decode(raw, &notes); err != nil {
		return err
	}
	rows := make([]string, 0, len(notes))
	for _, n := range notes {
		rows = append(rows, fmt.Sprintf("[%s] %s -- by %s", strings.ToUpper(n.Type), n.Content, support.OrDash(n.CreatedBy)))
	}
	if len(rows) == 0 {
		rows = []string{"(no notes)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Notes for %s: %d", id, len(notes))},
		ResultsHeading: "Notes",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runAddNote(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis add-note")
	noteType := fs.String("type", "tip", "Note type: gotcha|tip|warning|example|success|failure")
	createdBy := fs.String("created-by", "", "Override the created_by field")
	bodyFile := fs.String("body-file", "", "Path to JSON file with a full note body (overrides other flags)")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis add-note <api-id> <content...> | apis add-note <api-id> --body-file PATH")
	}
	id := fs.Arg(0)

	var body interface{}
	if strings.TrimSpace(*bodyFile) != "" {
		raw, err := support.ReadJSONFile(*bodyFile, true)
		if err != nil {
			return err
		}
		body = raw
	} else {
		if fs.NArg() < 2 {
			return fmt.Errorf("note content is required unless --body-file is provided")
		}
		content := strings.Join(fs.Args()[1:], " ")
		payload := map[string]interface{}{
			"content": content,
			"type":    *noteType,
		}
		if strings.TrimSpace(*createdBy) != "" {
			payload["created_by"] = *createdBy
		}
		body = payload
	}

	raw, err := core.Request("POST", "/apis/"+id+"/notes", nil, body)
	if err != nil {
		return err
	}
	var note support.Note
	if err := support.Decode(raw, &note); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Added note %s to API %s", note.ID, id)},
		Changes: []string{fmt.Sprintf("POST /apis/%s/notes", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runConfigure(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis configure")
	environment := fs.String("environment", "development", "Environment name")
	notes := fs.String("notes", "", "Configuration notes")
	bodyFile := fs.String("body-file", "", "Path to JSON file with full request body")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis configure <api-id> [--environment NAME] [--notes TEXT]")
	}
	id := fs.Arg(0)
	var body interface{}
	if strings.TrimSpace(*bodyFile) != "" {
		raw, err := support.ReadJSONFile(*bodyFile, true)
		if err != nil {
			return err
		}
		body = raw
	} else {
		body = map[string]interface{}{
			"environment": *environment,
			"notes":       *notes,
		}
	}
	if _, err := core.Request("POST", "/apis/"+id+"/configure", nil, body); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Marked %s as configured in %s", id, *environment)},
		Changes: []string{fmt.Sprintf("POST /apis/%s/configure", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runVersions(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis versions")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis versions <api-id>")
	}
	id := fs.Arg(0)
	raw, err := core.Get("/apis/"+id+"/versions", nil)
	if err != nil {
		return err
	}
	var versions []support.APIVersion
	if err := support.Decode(raw, &versions); err != nil {
		return err
	}
	rows := make([]string, 0, len(versions))
	for _, v := range versions {
		breaking := ""
		if v.BreakingChanges {
			breaking = " (breaking)"
		}
		ts := ""
		if v.CreatedAt != nil {
			ts = " @ " + support.FormatTimeValue(*v.CreatedAt)
		}
		rows = append(rows, fmt.Sprintf("%s%s%s -- %s", v.Version, breaking, ts, v.ChangeSummary))
	}
	if len(rows) == 0 {
		rows = []string{"(no version history)"}
	}
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Versions for %s: %d", id, len(versions))},
		ResultsHeading: "Versions",
		Results:        rows,
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

func runAddVersion(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis add-version")
	bodyFile := fs.String("body-file", "", "Path to JSON file with the new version payload")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis add-version <api-id> --body-file PATH")
	}
	id := fs.Arg(0)
	body, err := support.ReadJSONFile(*bodyFile, true)
	if err != nil {
		return err
	}
	if _, err := core.Request("POST", "/apis/"+id+"/versions", nil, body); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Recorded new version for %s", id)},
		Changes: []string{fmt.Sprintf("POST /apis/%s/versions", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runUpdateStatus(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis update-status")
	status := fs.String("status", "", "New status: active|deprecated|sunset|beta")
	sunsetDate := fs.String("sunset-date", "", "ISO8601 sunset date (optional)")
	bodyFile := fs.String("body-file", "", "Path to JSON file with the status request body")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis update-status <api-id> --status STATUS [--sunset-date DATE]")
	}
	id := fs.Arg(0)
	var body interface{}
	if strings.TrimSpace(*bodyFile) != "" {
		raw, err := support.ReadJSONFile(*bodyFile, true)
		if err != nil {
			return err
		}
		body = raw
	} else {
		if strings.TrimSpace(*status) == "" {
			return fmt.Errorf("--status is required unless --body-file is used")
		}
		payload := map[string]interface{}{"status": *status}
		if strings.TrimSpace(*sunsetDate) != "" {
			payload["sunset_date"] = *sunsetDate
		}
		body = payload
	}
	raw, err := core.Request("PUT", "/apis/"+id+"/status", nil, body)
	if err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Updated status for %s", id), string(support.DecodeRaw(raw))},
		Changes: []string{fmt.Sprintf("PUT /apis/%s/status", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}

func runUpdateTags(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("apis update-tags")
	tags := fs.String("tags", "", "Comma-separated tag list (replaces all tags)")
	bodyFile := fs.String("body-file", "", "Path to JSON file with the tags request body")
	jsonOutput := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: apis update-tags <api-id> --tags a,b,c")
	}
	id := fs.Arg(0)
	var body interface{}
	if strings.TrimSpace(*bodyFile) != "" {
		raw, err := support.ReadJSONFile(*bodyFile, true)
		if err != nil {
			return err
		}
		body = raw
	} else {
		body = map[string]interface{}{"tags": cliutil.ParseCSV(*tags)}
	}
	if _, err := core.Request("PUT", "/apis/"+id+"/tags", nil, body); err != nil {
		return err
	}
	report := cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Updated tags for %s", id)},
		Changes: []string{fmt.Sprintf("PUT /apis/%s/tags", id)},
	}
	if *jsonOutput {
		return cliapp.PrintReportJSON(os.Stdout, report)
	}
	return cliapp.RenderMutationReport(os.Stdout, report)
}
