// Command model-studio is the operator CLI for the Model Studio API. It is a
// thin client: the scenario API owns the read projection and delegates every
// mutation to resource-model-forge.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "model-studio:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "help", "-h", "--help":
		return usage()
	case "url":
		fmt.Println(baseURL())
		return nil
	case "health":
		return request(http.MethodGet, "/health", nil, false)
	case "actions":
		return request(http.MethodGet, "/api/actions", nil, true)
	case "report":
		return report(args[1:])
	case "drilldown":
		return drilldown(args[1:])
	case "watch":
		return watch(args[1:])
	case "action":
		return action(args[1:])
	default:
		return fmt.Errorf("unknown command %q; run `model-studio help`", args[0])
	}
}

func usage() error {
	_, err := fmt.Fprintf(os.Stdout, `Model Studio

Usage:
  model-studio url                     Print the API base URL
  model-studio health                  Check the API and forge availability
  model-studio actions                 List supported actions
  model-studio report [--json]         Read the transformation report
  model-studio drilldown EXP [--json]  Show per-case evidence for an experiment
  model-studio watch JOB [--json]      Follow a job's durable progress stream
  model-studio action NAME [--data JSON] [--json]
                                       Run one supported model-forge action

Environment:
  MODEL_STUDIO_API_URL   API base override
  API_PORT               Port override

When neither is set, model-studio asks vrooli scenario port model-studio for
the assigned port and falls back to 17555.

Examples:
  model-studio report
  model-studio drilldown exp-workflow-1
  model-studio watch job-lora
  model-studio action experiments/compare --data '{"id":"exp-workflow-1"}'
  model-studio action adapters/materialize \
    --data '{"id":"job-lora","target":"ollama","base_model":"qwen3:1.7b"}'
`)
	return err
}

func report(args []string) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit raw JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("report accepts no positional arguments")
	}
	return request(http.MethodGet, "/api/report", nil, *asJSON)
}

func drilldown(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("drilldown needs an experiment id")
	}
	id := strings.TrimSpace(args[0])
	if id == "" {
		return fmt.Errorf("drilldown needs an experiment id")
	}
	fs := flag.NewFlagSet("drilldown", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit raw JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("drilldown accepts exactly one experiment id")
	}
	return request(http.MethodGet, "/api/experiments/"+url.PathEscape(id)+"/drilldown", nil, *asJSON)
}

func watch(args []string) error {
	return watchTo(os.Stdout, args)
}

func watchTo(w io.Writer, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("watch needs a job id")
	}
	id := strings.TrimSpace(args[0])
	if id == "" {
		return fmt.Errorf("watch needs a job id")
	}
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit raw event payloads")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("watch accepts exactly one job id")
	}
	// #nosec G704 -- baseURL is an operator-configured local API and the path is a closed client route.
	request, err := http.NewRequest(http.MethodGet, baseURL()+"/api/jobs/"+url.PathEscape(id)+"/events", nil)
	if err != nil {
		return err
	}
	// #nosec G704 -- the request targets the operator-configured local Model Studio API.
	response, err := (&http.Client{}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		payload, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(payload)))
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	event := ""
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
		case strings.HasPrefix(line, "data: "):
			payload := []byte(strings.TrimPrefix(line, "data: "))
			if event == "error" {
				return fmt.Errorf("watch error: %s", strings.TrimSpace(string(payload)))
			}
			if *asJSON {
				if _, err := w.Write(append(payload, '\n')); err != nil {
					return err
				}
				continue
			}
			var value any
			if err := json.Unmarshal(payload, &value); err != nil {
				_, _ = fmt.Fprintln(w, string(payload))
				continue
			}
			pretty, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(w, string(pretty))
		case line == "":
			event = ""
		}
	}
	return scanner.Err()
}

func action(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("action needs a name")
	}
	name := args[0]
	fs := flag.NewFlagSet("action", flag.ContinueOnError)
	data := fs.String("data", "{}", "JSON request body")
	asJSON := fs.Bool("json", false, "Emit raw JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("action accepts no positional arguments after the name")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(*data), &body); err != nil {
		return fmt.Errorf("--data must be a JSON object: %w", err)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return request(http.MethodPost, "/api/actions/"+name, payload, *asJSON)
}

func request(method, path string, body []byte, raw bool) error {
	return requestTo(os.Stdout, method, path, body, raw)
}

func requestTo(w io.Writer, method, path string, body []byte, raw bool) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	// #nosec G704 -- baseURL is an operator-configured local API and path is a closed client route.
	request, err := http.NewRequest(method, baseURL()+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 120 * time.Second}
	// #nosec G704 -- the request targets the operator-configured local Model Studio API.
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(payload)))
	}
	if raw {
		_, err = w.Write(payload)
		return err
	}
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		_, err = w.Write(payload)
		return err
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(pretty))
	return err
}

// discoverScenarioPort is a seam for tests. In production it reads the
// control-plane assignment through the supported scenario port command.
var discoverScenarioPort = func() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// #nosec G204 -- the executable and scenario name are constants.
	output, err := exec.CommandContext(ctx, "vrooli", "scenario", "port", "model-studio", "--json").Output()
	if err != nil {
		return ""
	}
	return parseScenarioPort(output)
}

func parseScenarioPort(output []byte) string {
	var payload struct {
		Ports []struct {
			Port int `json:"port"`
		} `json:"ports"`
	}
	if err := json.Unmarshal(output, &payload); err != nil {
		return ""
	}
	for _, port := range payload.Ports {
		if port.Port > 0 {
			return strconv.Itoa(port.Port)
		}
	}
	return ""
}

func baseURL() string {
	if value := strings.TrimSpace(os.Getenv("MODEL_STUDIO_API_URL")); value != "" {
		return strings.TrimRight(value, "/")
	}
	port := strings.TrimSpace(os.Getenv("API_PORT"))
	if port == "" {
		port = discoverScenarioPort()
	}
	if port == "" {
		port = "17555"
	}
	return "http://127.0.0.1:" + port
}
