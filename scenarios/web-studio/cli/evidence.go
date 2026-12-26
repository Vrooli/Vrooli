package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/vrooli/api-core/storage"
)

type resourceRef struct {
	Kind      string `json:"kind"`
	ID        string `json:"resourceId"`
	Revision  string `json:"revision"`
	Reason    string `json:"reason,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
}

func readResources(path string, confirm bool) ([]resourceRef, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var refs []resourceRef
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) {
		return nil, fmt.Errorf("invalid resource JSON in %s", path)
	}
	if err = dec.Decode(&refs); err != nil {
		return nil, err
	}
	if refs == nil {
		return nil, fmt.Errorf("expected resource array")
	}
	seen := map[[3]string]bool{}
	for i := range refs {
		r := &refs[i]
		r.Kind, r.ID, r.Revision = strings.TrimSpace(r.Kind), strings.TrimSpace(r.ID), strings.TrimSpace(r.Revision)
		if r.Kind == "" || r.ID == "" {
			return nil, fmt.Errorf("resource %d needs kind and resourceId", i+1)
		}
		switch strings.ToLower(r.Revision) {
		case "", "current", "latest", "unknown":
			return nil, fmt.Errorf("resource %s needs an exact revision", r.ID)
		}
		key := [3]string{r.Kind, r.ID, r.Revision}
		if seen[key] {
			return nil, fmt.Errorf("duplicate resource %v", key)
		}
		seen[key] = true
		if !confirm && r.Confirmed {
			return nil, fmt.Errorf("planned resources cannot be confirmed")
		}
		r.Confirmed = confirm
	}
	return refs, nil
}

func confirmInputs(args []string) error {
	fs := newFS("inputs confirm")
	model := fs.String("model", "", "actual generating model identifier")
	execution := fs.String("execution", "", "actual generation run ID")
	file := fs.String("uses", "", "complete JSON array of actual uses")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 2 || *file == "" {
		return fmt.Errorf("usage: web-studio inputs confirm <folder> <label> --uses FILE")
	}
	path, err := inputPath(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	trace, err := readInputs(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	if trace["kind"] != "generation" {
		return fmt.Errorf("compose generation inputs for this label first")
	}
	refs, err := readResources(*file, true)
	if err != nil {
		return err
	}
	for key, value := range map[string]string{"model": *model, "executionId": *execution} {
		if value = strings.TrimSpace(value); value != "" {
			trace[key] = value
		}
	}
	trace["productionVersion"] = 1
	trace["resourceUses"] = refs
	raw, err := json.MarshalIndent(trace, "", "  ")
	if err != nil {
		return err
	}
	if err = storage.WriteFileAtomic(path, raw, 0600); err != nil {
		return err
	}
	printJSON(refs)
	return nil
}

func cmdEvidence(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: web-studio evidence list|rate")
	}
	fs := newFS("evidence " + args[0])
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	fs.Bool("json", true, "JSON output")
	const route = "/api/v1/evidence"
	var out map[string]any
	switch args[0] {
	case "list":
		filters := map[string]*string{}
		for flag, key := range map[string]string{"version-id": "versionId", "kind": "kind", "resource-id": "resourceId", "revision": "revision", "context": "context"} {
			filters[key] = fs.String(flag, "", "filter by "+key)
		}
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("use named filters with evidence list")
		}
		q := url.Values{}
		for key, v := range filters {
			if *v != "" {
				q.Set(key, *v)
			}
		}
		path := route
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		if err := doReq("GET", path, nil, &out); err != nil {
			return err
		}
	case "rate":
		file := fs.String("file", "", "assessment JSON object")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || *file == "" {
			return fmt.Errorf("usage: web-studio evidence rate --file FILE")
		}
		raw, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		var assessment struct {
			Source string `json:"source"`
		}
		if json.Unmarshal(raw, &assessment) != nil || assessment.Source != "ai" {
			return fmt.Errorf("CLI evidence requires source ai. Submit operator assessments in Web Studio")
		}
		if err = doReq("POST", route, json.RawMessage(raw), &out); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown evidence command %q", args[0])
	}
	printJSON(out)
	return nil
}
