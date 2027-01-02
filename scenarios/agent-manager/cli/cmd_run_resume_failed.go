package main

import (
	"flag"
	"fmt"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"regexp"
)

var recoveryRunID = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func (a *App) runResumeFromFailed(args []string) error {
	fs := flag.NewFlagSet("run resume-from-failed", flag.ContinueOnError)
	asJSON := cliutil.JSONFlag(fs)
	extra := fs.String("context", "", "Additional context for the recovery attempt")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !recoveryRunID.MatchString(fs.Arg(0)) {
		return fmt.Errorf("usage: agent-manager run resume-from-failed <id> [--context text] [--json]")
	}
	// The server binds the retained authority, original task and replay key.
	payload := map[string]string{"runId": fs.Arg(0)}
	if *extra != "" {
		payload["customContext"] = *extra
	}
	body, err := a.services.Runs.api.Request("POST", "/api/v1/runs/resume-from-failed", nil, payload)
	if err != nil {
		return err
	}
	var r apipb.CreateRunResponse
	if unmarshalProtoResponse(body, &r) != nil || !recoveryRunID.MatchString(r.GetRun().GetId()) || r.GetRun().GetId() == fs.Arg(0) {
		return fmt.Errorf("unconfirmed recovery response. Inspect the original task before retrying")
	}
	if *asJSON {
		cliutil.PrintJSON(body)
	} else {
		fmt.Println("Recovery run", r.GetRun().GetId())
	}
	return nil
}
