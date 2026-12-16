package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

type accessRequest struct {
	ID       string
	RunID    string `json:"run_id"`
	State    string
	Harness  string `json:"harness_session"`
	Duration int    `json:"duration_seconds"`
	Policy   string
	Targets  []string
	Rules    []struct {
		Policy  string
		Targets []string
	}
	Binding struct{ PID int }
}

func pendingAccess(raw []byte, run string) (accessRequest, error) {
	var all []accessRequest
	var selected accessRequest
	if json.Unmarshal(raw, &all) != nil {
		return selected, fmt.Errorf("invalid authorization list")
	}
	for _, g := range all {
		if g.RunID != run || g.State != "pending" {
			continue
		}
		if selected.ID != "" || !recoveryRunID.MatchString(g.ID) || g.Binding.PID <= 1 || g.Duration <= 0 || g.Harness == "" || (len(g.Rules) == 0 && g.Policy == "") {
			return accessRequest{}, fmt.Errorf("expected one complete pending request")
		}
		selected = g
	}
	if selected.ID == "" {
		return selected, fmt.Errorf("no pending request for this run")
	}
	return selected, nil
}

func (a *App) runReviewAccess(args []string) error {
	fs := flag.NewFlagSet("run review-access", flag.ContinueOnError)
	expected := fs.String("request", "", "Require this exact request ID")
	owner := fs.Bool("local-owner", false, "Authenticate local operator")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if !*owner || fs.NArg() != 1 || !recoveryRunID.MatchString(fs.Arg(0)) {
		return fmt.Errorf("usage: agent-manager run review-access <id> --local-owner")
	}
	api, err := localOwnerAPIForResource(a.services.Runs.api, standingGrantResource)
	if err != nil {
		return err
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("interactive terminal required")
	}
	defer tty.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run := fs.Arg(0)
	raw, err := exec.CommandContext(ctx, "vrooli", "agent", "authorization", run).Output()
	if err != nil {
		return fmt.Errorf("cannot locate run permissions")
	}
	g, err := pendingAccess(raw, run)
	if err != nil {
		return err
	}
	if *expected != "" && *expected != g.ID {
		return fmt.Errorf("pending request differs from the expected request")
	}
	return reviewAccess(api, tty, tty, g)
}

type accessAPI interface {
	Request(string, string, url.Values, interface{}) ([]byte, error)
}

func reviewAccess(api accessAPI, in io.Reader, out io.Writer, lookup accessRequest) error {
	const path = "/api/v1/authorizations"
	raw, err := api.Request("GET", path, url.Values{"pid": {strconv.Itoa(lookup.Binding.PID)}}, nil)
	if err != nil {
		return err
	}
	g, err := pendingAccess(raw, lookup.RunID)
	if err != nil {
		return err
	}
	if g.ID != lookup.ID || g.Binding.PID != lookup.Binding.PID {
		return fmt.Errorf("request changed during review")
	}
	phrase := "approve " + g.ID[len(g.ID)-8:]
	fmt.Fprintf(out, "Run %s • session %q • PID %d\nRequest %s • %d seconds from approval\n", g.RunID, g.Harness, g.Binding.PID, g.ID, g.Duration)
	if len(g.Rules) == 0 {
		fmt.Fprintf(out, "%q %q\n", g.Policy, g.Targets)
	}
	for _, rule := range g.Rules {
		fmt.Fprintf(out, "%q %q\n", rule.Policy, rule.Targets)
	}
	fmt.Fprintf(out, "Approval replaces earlier session permissions. Type %q to grant access or press Enter to cancel.\n", phrase)
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil || line != phrase+"\n" {
		return fmt.Errorf("cancelled without approval")
	}
	raw, err = api.Request("POST", path+"/"+g.ID+"/approve", nil, nil)
	if err != nil {
		return err
	}
	var receipt accessRequest
	if json.Unmarshal(raw, &receipt) != nil || receipt.ID != g.ID || receipt.RunID != g.RunID || receipt.State != "approved" {
		return fmt.Errorf("approval unconfirmed. Check vrooli agent authorization %s", g.RunID)
	}
	fmt.Fprintln(out, "Run permissions approved.")
	return nil
}
