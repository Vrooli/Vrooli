package approvals

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"

	"deployment-manager/cli/cmdutil"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func (c *Commands) gate(args []string) error {
	fs := flag.NewFlagSet("approvals gate", flag.ContinueOnError)
	commit := fs.String("commit", "", "Git commit hash (required)")
	format := fs.String("format", "", "Output format (json)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: approvals gate <profile-id> --commit <hash>\n\n")
		fs.PrintDefaults()
	}
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	remaining := fs.Args()
	if len(remaining) == 0 {
		return errors.New("profile ID is required")
	}
	if *commit == "" {
		return errors.New("--commit is required")
	}

	q := url.Values{}
	q.Set("commit", *commit)

	var body []byte
	var err error
	if c.connectClient != nil {
		body, err = c.typedRequest(map[string]interface{}{"profile_id": remaining[0], "git_commit_hash": *commit}, c.connectClient.CheckReleaseGate)
	} else {
		body, err = c.api.Get("/api/v1/profiles/"+remaining[0]+"/release-gate", q)
	}
	if err != nil {
		return err
	}

	formatVal := cmdutil.ResolveFormat(*format)
	if strings.ToLower(formatVal) == "json" {
		cliutil.PrintJSON(body)
		return nil
	}

	var gate map[string]interface{}
	if err := json.Unmarshal(body, &gate); err != nil {
		fmt.Println(string(body))
		return nil
	}

	ready, _ := gate["ready"].(bool)
	report := cliapp.OperationalReport{
		Status: []string{
			fmt.Sprintf("Profile: %s", remaining[0]),
			fmt.Sprintf("Commit: %s", *commit),
		},
	}
	if ready {
		report.Status = append([]string{"Release gate: READY"}, report.Status...)
	} else {
		report.Status = append([]string{"Release gate: BLOCKED"}, report.Status...)
	}

	if platforms, ok := gate["platforms"].([]interface{}); ok && len(platforms) > 0 {
		group := cliapp.TriageGroup{Heading: "Platform Breakdown"}
		for _, p := range platforms {
			pm, ok := p.(map[string]interface{})
			if !ok {
				continue
			}
			required := ""
			if req, ok := pm["required"].(bool); ok && req {
				required = " (required)"
			}
			group.Items = append(group.Items, fmt.Sprintf("%s %s%s", str(pm["platform"]), str(pm["status"]), required))
		}
		report.Triage = append(report.Triage, group)
	}

	if !ready {
		report.NextSteps = []string{
			"deployment-manager approvals create <profile-id> --commit <hash> --platform <platform>",
			"deployment-manager approvals decide <approval-id> --decision approved --reviewer <name>",
		}
	} else {
		report.NextSteps = []string{
			fmt.Sprintf("deployment-manager evidence list %s %s", remaining[0], *commit),
		}
	}

	return cliapp.RenderOperationalReport(os.Stdout, report)
}

func (c *Commands) platforms(args []string) error {
	if len(args) == 0 {
		return errors.New("platforms subcommand required: set, get")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "set":
		return c.platformsSet(rest)
	case "get":
		return c.platformsGet(rest)
	default:
		return fmt.Errorf("unknown platforms subcommand: %s", sub)
	}
}

func (c *Commands) platformsSet(args []string) error {
	fs := flag.NewFlagSet("approvals platforms set", flag.ContinueOnError)
	platforms := fs.String("platforms", "", "Comma-separated list of platforms")
	targets := fs.String("targets-json", "", "JSON array of exact desktop installation requirements")
	format := fs.String("format", "", "Output format (json)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: approvals platforms set <profile-id> --platforms win,mac,linux\n\n")
		fs.PrintDefaults()
	}
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	remaining := fs.Args()
	if len(remaining) == 0 {
		return errors.New("profile ID is required")
	}
	if *targets != "" {
		if *platforms != "" {
			return errors.New("provide either --platforms or --targets-json")
		}
		return c.desktopTargets(remaining[0], *targets)
	}
	if *platforms == "" {
		return errors.New("--platforms is required")
	}

	platList := strings.Split(*platforms, ",")
	for i := range platList {
		platList[i] = strings.TrimSpace(platList[i])
	}
	// The typed Connect request is built from a structpb.Value, which accepts
	// []interface{} but rejects a typed []string ("proto: invalid type:
	// []string"). Convert once so the legacy --platforms form encodes.
	platformValues := make([]any, len(platList))
	for i, platform := range platList {
		platformValues[i] = platform
	}

	payload := map[string]interface{}{
		"platforms": platformValues,
	}

	var body []byte
	var err error
	if c.connectClient != nil {
		payload["profile_id"] = remaining[0]
		body, err = c.typedRequest(payload, c.connectClient.SetRequiredPlatforms)
	} else {
		body, err = c.api.Request("PUT", "/api/v1/profiles/"+remaining[0]+"/required-platforms", nil, payload)
	}
	if err != nil {
		return err
	}

	formatVal := cmdutil.ResolveFormat(*format)
	if strings.ToLower(formatVal) == "json" {
		cliutil.PrintJSON(body)
		return nil
	}

	return cliapp.RenderMutationReport(os.Stdout, cliapp.MutationReport{
		Result: []string{
			fmt.Sprintf("Required platforms updated for %s", remaining[0]),
		},
		Changes: []string{
			fmt.Sprintf("Platforms: %s", strings.Join(platList, ", ")),
		},
		NextCommand: []string{
			fmt.Sprintf("deployment-manager approvals platforms get %s", remaining[0]),
		},
	})
}

func (c *Commands) platformsGet(args []string) error {
	fs := flag.NewFlagSet("approvals platforms get", flag.ContinueOnError)
	targets := fs.Bool("targets", false, "Read exact required targets as JSON")
	format := fs.String("format", "", "Output format (json)")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	remaining := fs.Args()
	if len(remaining) == 0 {
		return errors.New("profile ID is required")
	}
	if *targets {
		return c.desktopTargets(remaining[0], "")
	}

	var body []byte
	var err error
	if c.connectClient != nil {
		body, err = c.typedRequest(map[string]interface{}{"profile_id": remaining[0]}, c.connectClient.GetRequiredPlatforms)
	} else {
		body, err = c.api.Get("/api/v1/profiles/"+remaining[0]+"/required-platforms", nil)
	}
	if err != nil {
		return err
	}

	formatVal := cmdutil.ResolveFormat(*format)
	if strings.ToLower(formatVal) == "json" {
		cliutil.PrintJSON(body)
		return nil
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		fmt.Println(string(body))
		return nil
	}

	platforms, ok := resp["platforms"].([]interface{})
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Profile: %s", remaining[0]),
		},
		ResultsHeading: "Required Platforms",
		RetrievalHints: []string{
			fmt.Sprintf("deployment-manager approvals platforms set %s --platforms linux,macos,windows", remaining[0]),
		},
	}
	if !ok || len(platforms) == 0 {
		report.Results = []string{"(none configured)"}
		return cliapp.RenderListReport(os.Stdout, report)
	}
	for _, p := range platforms {
		report.Results = append(report.Results, str(p))
	}
	return cliapp.RenderListReport(os.Stdout, report)
}

// A legacy peer ignores unknown keys and could interpret a target request
// as clearing its platform list. Require a target-aware read before writing.
func (c *Commands) desktopTargets(id, raw string) error {
	if c.connectClient == nil {
		return errors.New("exact desktop requirements need the approvals Connect service")
	}
	var selected []any
	if raw != "" && (json.Unmarshal([]byte(raw), &selected) != nil || len(selected) == 0) {
		return errors.New("supply a non-empty array of desktop targets")
	}
	body, err := c.typedRequest(map[string]any{"profile_id": id, "include_targets": true}, c.connectClient.GetRequiredPlatforms)
	if err != nil {
		return err
	}
	check := func(body []byte, expected []any) bool {
		var reply struct {
			ID      string `json:"profile_id"`
			Targets []any  `json:"targets"`
		}
		return json.Unmarshal(body, &reply) == nil && reply.ID == id && reply.Targets != nil &&
			(expected == nil || reflect.DeepEqual(reply.Targets, expected))
	}
	if !check(body, nil) {
		return errors.New("the approvals service did not confirm target support for this profile")
	}
	if raw != "" {
		body, err = c.typedRequest(map[string]any{"profile_id": id, "targets": selected}, c.connectClient.SetRequiredPlatforms)
		if err != nil {
			return err
		}
		if !check(body, selected) {
			return errors.New("missing target acknowledgement, read the profile before retrying")
		}
	}
	cliutil.PrintJSON(body)
	return nil
}
