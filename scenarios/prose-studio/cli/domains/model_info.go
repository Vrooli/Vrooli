package domains

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func modelInfo(core *cliapp.ScenarioApp, verb string, args []string) error {
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	machine := cliutil.JSONFlag(fs)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	path, view := "/models/roles", "writing"
	if verb == "receipt" {
		_, path = studioEndpoint("status", fs.Arg(0))
		if fs.NArg() != 1 || path == "" {
			return errors.New("usage: prose-studio write receipt RUN_ID [--json]")
		}
		view = "receipt"
	} else if fs.NArg() != 0 {
		return errors.New("usage: prose-studio write models [--json]")
	}
	raw, err := core.Request("GET", path, url.Values{"view": {view}}, nil)
	if err != nil {
		return err
	}
	if verb == "models" {
		return showModels(raw, *machine, os.Stdout)
	}
	return showReceipt(raw, *machine, os.Stdout)
}

func showModels(raw []byte, machine bool, w io.Writer) error {
	var data struct {
		InventoryComplete bool `json:"inventoryComplete"`
		Roles             []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
			Local       []struct {
				Model        string `json:"model"`
				Provider     string `json:"provider"`
				ResourceRole string `json:"resourceRole"`
				Status       string `json:"status"`
			} `json:"local,omitempty"`
		} `json:"roles"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if machine {
		return cliapp.PrintJSON(w, data)
	}
	fmt.Fprintln(w, "Local candidates from AI Gateway. Use write receipt RUN_ID to verify the actual model.")
	for _, role := range data.Roles {
		fmt.Fprintf(w, "%s · %s\n", role.ID, role.Label)
		for _, model := range role.Local {
			fmt.Fprintf(w, "  %s · %s/%s · %s\n", model.Model, model.Provider, model.ResourceRole, model.Status)
		}
	}
	if !data.InventoryComplete {
		fmt.Fprintln(w, "Local inventory incomplete. Check AI Gateway.")
	}
	return nil
}

type modelReceipt struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	LocalOnly     bool   `json:"localOnly"`
	RequestedRole string `json:"requestedRole"`
	RevisionOf    string `json:"revisionOf,omitempty"`
	Version       int    `json:"version,omitempty"`
	Steps         []struct {
		Name       string `json:"name"`
		Role       string `json:"role"`
		Provider   string `json:"provider"`
		Model      string `json:"model"`
		PromptHash string `json:"promptHash,omitempty"`
		Input      int    `json:"inputTokens"`
		Output     int    `json:"outputTokens"`
		Cost       int64  `json:"costMicros"`
	} `json:"steps"`
}

func showReceipt(raw []byte, machine bool, w io.Writer) error {
	var data modelReceipt
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if data.RequestedRole == "" {
		return errors.New("this server does not support private writing receipts")
	}
	if machine {
		return cliapp.PrintJSON(w, data)
	}
	data.print(w)
	return nil
}

func (data modelReceipt) print(w io.Writer) {
	fmt.Fprintf(w, "%s · %s · requested %s · local only %t\n", data.ID, data.Status, data.RequestedRole, data.LocalOnly)
	if data.RevisionOf != "" {
		fmt.Fprintf(w, "Based on %s · version %d\n", data.RevisionOf, data.Version)
	}
	if len(data.Steps) == 0 {
		fmt.Fprintln(w, "No model calls recorded.")
	}
	for _, step := range data.Steps {
		fmt.Fprintf(w, "%s · %s", step.Name, step.Role)
		if step.Model != "" {
			fmt.Fprintf(w, " · %s/%s", step.Provider, step.Model)
		}
		if step.Input > 0 || step.Output > 0 {
			fmt.Fprintf(w, " · tokens %d in, %d out", step.Input, step.Output)
		}
		if step.Cost > 0 {
			fmt.Fprintf(w, " · cost %d micro-USD", step.Cost)
		}
		fmt.Fprintln(w)
	}
}
