// Package agents exposes the Agents surface: the list of agents (planets) the
// owner has met, the one name an agent keeps, and the switch that stops it. It
// lets Vrooli check and act on who may open what from a script.
package agents

import (
	"fmt"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type agentView struct {
	ID          string `json:"id"`
	Tool        string `json:"tool"`
	Project     string `json:"project,omitempty"`
	PrincipalID string `json:"principal_id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
}

type listResponse struct {
	Agents []agentView `json:"agents"`
}

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "agents",
		Description: "Show the agents you have met, name one, or stop one",
		Subcommands: []cliapp.Command{
			{Name: "list", NeedsAPI: true, Description: "List the agents you have met and what each is", Run: func(args []string) error { return runList(core, args) }},
			{Name: "name", NeedsAPI: true, Description: "Confirm the one name an agent keeps", Run: func(args []string) error { return runName(core, args) }},
			{Name: "stop", NeedsAPI: true, Description: "Stop an agent: end every grant it holds", Run: func(args []string) error { return runStop(core, args) }},
		},
	}
}

func runList(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("agents list")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	var response listResponse
	if err := support.GetJSON(core, "/agents", nil, &response); err != nil {
		return err
	}
	status := make([]string, 0, len(response.Agents))
	for _, agent := range response.Agents {
		where := strings.TrimSpace(agent.Tool)
		if project := strings.TrimSpace(agent.Project); project != "" {
			where = strings.TrimSpace(where + " on " + project)
		}
		line := fmt.Sprintf("%s — %s", agent.Name, agent.Status)
		if where != "" {
			line += " (" + where + ")"
		}
		status = append(status, line)
	}
	if len(status) == 0 {
		status = []string{"No agents yet."}
	}
	return support.PrintOperational(jsonOutput, response, cliapp.OperationalReport{
		Status:    status,
		NextSteps: []string{support.CLIName + " agents name <id> --name <name>"},
	})
}

func runName(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("agents name")
	id := fs.String("id", "", "agent identifier")
	name := fs.String("name", "", "the name this agent keeps")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*name) == "" {
		return fmt.Errorf("agents name requires --id and --name")
	}
	var agent agentView
	if err := support.RequestJSON(core, "PUT", "/agents/"+strings.TrimSpace(*id)+"/name", nil, map[string]string{"name": *name}, &agent); err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, agent, cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Named the agent %q", agent.Name)},
	})
}

func runStop(core *cliapp.ScenarioApp, args []string) error {
	fs := support.NewFlagSet("agents stop")
	id := fs.String("id", "", "agent identifier")
	yes := fs.Bool("yes", false, "confirm stopping the agent and ending every grant it holds")
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*id) == "" {
		return fmt.Errorf("agents stop requires --id")
	}
	if !*yes {
		return fmt.Errorf("agents stop requires --yes")
	}
	var agent agentView
	if err := support.RequestJSON(core, "POST", "/agents/"+strings.TrimSpace(*id)+"/stop", nil, nil, &agent); err != nil {
		return err
	}
	return support.PrintMutation(jsonOutput, agent, cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Stopped the agent %q", agent.Name)},
	})
}
