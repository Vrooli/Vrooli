package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/api-core/storage"
)

func readBrief(work, label string) (map[string]any, error) {
	var result map[string]any
	err := doReq("GET", "/api/v1/works/"+url.PathEscape(work)+"/brief?label="+url.QueryEscape(label), nil, &result)
	return result, err
}

func briefRef(args []string) (string, string, error) {
	if len(args) == 1 && args[0] != "" && !strings.Contains(args[0], "--") && !strings.Contains(args[0], ":") {
		return args[0], "", nil
	}
	return parseVersionRef(args)
}

func cmdBrief(args []string) error {
	fs := newFS("brief")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	fs.Bool("json", true, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	work, label, err := briefRef(fs.Args())
	if err != nil {
		return err
	}
	b, err := readBrief(work, label)
	if err != nil {
		return err
	}
	printJSON(b)
	return nil
}

func inputPath(dir, label string) (string, error) {
	if label == "" || filepath.Base(label) != label || label == "." || label == ".." {
		return "", fmt.Errorf("invalid input label %q", label)
	}
	return filepath.Join(dir, ".studio", "inputs", label+".json"), nil
}

type savedRequest struct {
	ID, WorkID, ParentLabel, Prompt string
	Brief                           struct {
		Research, Motion, Ambition string
		Resources                  []struct{ Kind, ID, Revision, SpecimenID, SpecimenRevision string }
	}
}

func loadRequest(id, dir, label string) (savedRequest, error) {
	var req savedRequest
	cfg, err := readWorkConfig(dir)
	if err != nil {
		return req, err
	}
	if err = doReq("GET", "/api/v1/briefs/"+url.PathEscape(id), nil, &req); err != nil {
		return req, err
	}
	if req.ID != id || req.WorkID == "" || strings.TrimSpace(req.Prompt) == "" {
		return req, fmt.Errorf("invalid saved request %q", id)
	}
	if cfg.WorkID != req.WorkID || cfg.Revises != req.ParentLabel || cfg.Label != label || label == req.ParentLabel {
		return req, fmt.Errorf("work.json must match request %s (workId %q, revises %q) and use a distinct output label %q", id, req.WorkID, req.ParentLabel, label)
	}
	return req, nil
}

func composeInputs(args []string) error {
	fs := newFS("inputs compose")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	request := fs.String("request", "", "saved design brief ID")
	motion := fs.String("motion", "", "motion direction (defaults to agent choice)")
	ambition := fs.String("ambition", "", "creative ambition (standard, showpiece or first-principles)")
	research := fs.String("research", "online", "research instructions for the designer (online, local or off)")
	decisions := fs.String("decisions", "", "version 1 design decisions JSON file")
	agent := fs.String("agent", "", "designer or agent")
	posture := fs.String("posture", "adaptive", "design constraints")
	plan := fs.String("plan", "", "planned resources JSON array")
	skills := fs.String("skills", "", "comma-separated planned skills")
	from := fs.String("from", "", "prior work or work--label")
	files := []struct {
		kind, title, flag string
		path              *string
	}{
		{"brief", "Brief", "brief", nil}, {"direction", "Direction", "direction", nil}, {"facts", "Grounding", "grounding", nil}, {"refs", "References", "references", nil}, {"kit", "Design kit", "kit", nil},
	}
	for i, f := range files {
		files[i].path = fs.String(f.flag, "", f.title+" text file")
	}
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 2 || (*files[0].path == "") == (*request == "") {
		return fmt.Errorf("usage: web-studio inputs compose <folder> <label> (--brief FILE | --request ID)")
	}
	path, err := inputPath(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	if info, err := os.Stat(fs.Arg(0)); err != nil || !info.IsDir() {
		return fmt.Errorf("expected existing work folder %q", fs.Arg(0))
	}
	var blocks []map[string]any
	var sections, names []string
	add := func(kind, title, source, body string) {
		blocks = append(blocks, map[string]any{"id": kind, "kind": kind, "title": title, "source": source, "prompt": body, "tokens": (utf8.RuneCountInString(body) + 3) / 4})
		sections = append(sections, "## "+title+"\n"+body)
	}
	var req savedRequest
	if *request != "" {
		req, err = loadRequest(*request, fs.Arg(0), fs.Arg(1))
		if err != nil {
			return err
		}
		mode, ok := map[string]string{"Research first": "online", "Local references only": "local", "No research": "off", "online": "online", "local": "local", "off": "off", "": "online"}[req.Brief.Research]
		if !ok {
			return fmt.Errorf("unknown request research mode %q", req.Brief.Research)
		}
		parent := ""
		if req.ParentLabel != "" {
			parent = versionID(req.WorkID, req.ParentLabel)
		}
		fs.Visit(func(f *flag.Flag) {
			if (f.Name == "research" && *research != mode) || (f.Name == "from" && *from != parent) {
				err = fmt.Errorf("--%s conflicts with saved request", f.Name)
			}
		})
		if err != nil {
			return err
		}
		if req.Brief.Ambition != "" {
			if *ambition != "" && *ambition != req.Brief.Ambition {
				return fmt.Errorf("--ambition conflicts with saved request")
			}
			*ambition = req.Brief.Ambition
		}
		if req.Brief.Motion != "" {
			if *motion != "" && *motion != req.Brief.Motion {
				return fmt.Errorf("--motion conflicts with saved request")
			}
			*motion = req.Brief.Motion
		}
		*research, *from = mode, parent
	}
	var designDecisions json.RawMessage
	var decisionBody string
	if *decisions != "" {
		designDecisions, decisionBody, err = readDecisions(*decisions)
		if err != nil {
			return err
		}
		var settings struct{ Research string }
		if err = json.Unmarshal(designDecisions, &settings); err != nil {
			return err
		}
		if settings.Research != "" {
			var explicit bool
			fs.Visit(func(f *flag.Flag) {
				if f.Name == "research" {
					explicit = true
				}
			})
			if *request != "" && settings.Research != *research {
				return fmt.Errorf("--decisions research conflicts with saved request")
			}
			if explicit && settings.Research != *research {
				return fmt.Errorf("conflicting research modes in --decisions and --research")
			}
			*research = settings.Research
		}
	}
	instruction, err := researchInstruction(*research)
	if err != nil {
		return err
	}
	add("research", "Research plan", "--research", instruction)
	add("policy", "Design posture", "--posture", *posture+"\n"+strings.TrimSpace(designStandard))
	ambitionMode, ambitionBody, err := ambitionInstruction(*ambition, designDecisions)
	if err != nil {
		return err
	}
	add("ambition", "Ambition", ambitionMode, ambitionBody)
	motionMode, motionBody, err := motionInstruction(*motion, designDecisions)
	if err != nil {
		return err
	}
	add("motion", "Motion direction", motionMode, motionBody)
	if *request != "" {
		add("brief", "Brief", "web-studio briefs get "+req.ID, req.Prompt)
	}
	for _, f := range files {
		if *f.path == "" {
			continue
		}
		data, err := os.ReadFile(*f.path)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" {
			return fmt.Errorf("%s needs nonempty UTF-8 text", f.flag)
		}
		add(f.kind, f.title, filepath.Base(*f.path), string(data))
	}
	if decisionBody != "" {
		add("decisions", "Design decisions", filepath.Base(*decisions), decisionBody)
	}
	for _, name := range strings.Split(*skills, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		add("plannedSkills", "Planned skills", "--skills", strings.Join(names, ", "))
	}
	if *from != "" {
		w, l, err := briefRef([]string{*from})
		if err != nil {
			return err
		}
		prior, err := readBrief(w, l)
		if err != nil {
			return err
		}
		if l == "" {
			resolved, _ := prior["label"].(string)
			if resolved == "" {
				return fmt.Errorf("missing entry label for %s", w)
			}
			*from = versionID(w, resolved)
		}
		raw, err := json.MarshalIndent(prior, "", "  ")
		if err != nil {
			return err
		}
		add("feedback", "Prior review evidence", *from, string(raw))
	}
	var planned []resourceRef
	if *plan != "" {
		planned, err = readResources(*plan, false)
		if err != nil {
			return err
		}
	}
	// A selected reference is an intent, even if the agent never confirms using it.
	seen := map[[3]string]bool{}
	for _, ref := range planned {
		seen[[3]string{ref.Kind, ref.ID, ref.Revision}] = true
	}
	for _, r := range req.Brief.Resources {
		for _, ref := range []resourceRef{{Kind: r.Kind, ID: r.ID, Revision: r.Revision}, {Kind: "Specimens", ID: r.SpecimenID, Revision: r.SpecimenRevision}} {
			key := [3]string{ref.Kind, ref.ID, ref.Revision}
			if ref.ID != "" && ref.Kind != "" && ref.Revision != "" && !seen[key] {
				planned = append(planned, ref)
				seen[key] = true
			}
		}
	}
	if len(planned) > 0 {
		data, _ := json.MarshalIndent(planned, "", "  ")
		add("plannedResources", "Planned resources", "Brief and production plan", string(data))
	}
	prompt := strings.Join(sections, "\n\n")
	trace := map[string]any{"kind": "generation", "prompt": prompt, "blocks": blocks, "productionVersion": 1, "plannedSkills": names, "posture": *posture, "derivedFrom": *from, "agent": *agent, "runId": fmt.Sprintf("brief-%.12x", sha256.Sum256([]byte(prompt)))}
	if *request != "" {
		trace["requestId"] = req.ID
		trace["requestWorkId"] = req.WorkID
	}
	if planned != nil {
		trace["plannedResources"] = planned
	}
	prior, err := readInputs(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	if uses, ok := prior["resourceUses"]; ok {
		if prior["runId"] != trace["runId"] || prior["agent"] != trace["agent"] {
			return fmt.Errorf("this label has a production record; compose a new label or explicitly clear confirmed uses with inputs confirm and []")
		}
		trace["resourceUses"] = uses
		for _, key := range []string{"model", "executionId"} {
			if value, ok := prior[key]; ok {
				trace[key] = value
			}
		}
	}
	trace["research"] = *research
	trace["motion"] = motionMode
	trace["ambition"] = ambitionMode
	if designDecisions != nil {
		trace["designDecisions"] = designDecisions
	}
	raw, err := json.MarshalIndent(trace, "", "  ")
	if err != nil {
		return err
	}
	if err = storage.EnsureDirectory(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err = storage.WriteFileAtomic(path, raw, 0o600); err != nil {
		return err
	}
	fmt.Println(prompt)
	return nil
}

func readInputs(dir, label string) (map[string]any, error) {
	if label == "" {
		return nil, nil
	}
	path, err := inputPath(dir, label)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var trace map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) {
		return nil, fmt.Errorf("invalid input JSON in %s", path)
	}
	if err := decoder.Decode(&trace); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(trace) == 0 {
		return nil, fmt.Errorf("expected input object in %s", path)
	}
	return trace, nil
}

func revisionParent(trace map[string]any, work, label string) string {
	from, _ := trace["derivedFrom"].(string)
	if work == "" || trace["kind"] != "generation" || from == "" {
		return ""
	}
	source, parent, err := parseVersionRef([]string{from})
	if err == nil && source == work && parent != label {
		return parent
	}
	return ""
}

func syncInputs(dir, workID, label string, dry bool) (bool, error) {
	trace, err := readInputs(dir, label)
	if err != nil || trace == nil {
		return false, err
	}
	route := "/api/v1/versions/" + url.PathEscape(versionID(workID, label))
	var result struct {
		Version struct {
			SourceHash string
			Trace      map[string]any
		}
	}
	if err = doReq("GET", route, nil, &result); err != nil {
		return false, err
	}
	trace["sourceHash"] = result.Version.SourceHash
	a, _ := json.Marshal(trace)
	b, _ := json.Marshal(result.Version.Trace)
	if string(a) == string(b) {
		return false, nil
	}
	if dry {
		return true, nil
	}
	var out map[string]any
	return true, doReq("PUT", route+"/inputs", trace, &out)
}
