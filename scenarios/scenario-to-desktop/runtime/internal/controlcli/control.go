// Package controlcli implements the runtime control commands shared by the
// standalone tool and the bundled desktop entry point.
package controlcli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type config struct {
	host        string
	port        int
	appData     string
	tokenFile   string
	command     string
	commandArgs []string
	serviceID   string
	portName    string
	lines       int
	upload      bool
	uploadURL   string
}

// RunStandalone accepts an explicit runtime endpoint supplied by the caller.
func RunStandalone(args []string) {
	run(args, config{})
}

// RunLocal fixes the control endpoint and token path to the running bundle.
// Neither may be replaced by user-supplied flags.
func RunLocal(args []string, port int, tokenFile string) {
	run(args, localEndpoint(port, tokenFile))
}

func localEndpoint(port int, tokenFile string) config {
	return config{host: "127.0.0.1", port: port, tokenFile: tokenFile}
}

func run(args []string, endpoint config) {
	cfg, err := parseFlags(args, endpoint)
	if err == flag.ErrHelp {
		return
	}
	if err != nil {
		fail(err)
	}
	token, err := resolveToken(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve token: %v\n", err)
		os.Exit(1)
	}

	runCommand(cfg, token)
}

func parseFlags(argv []string, cfg config) (config, error) {
	flags := flag.NewFlagSet("runtimectl", flag.ContinueOnError)
	if cfg.host == "" {
		flags.StringVar(&cfg.host, "host", "127.0.0.1", "Runtime host")
		flags.IntVar(&cfg.port, "port", 47710, "Runtime port")
		flags.StringVar(&cfg.appData, "app-data", "", "App data directory (used to find auth token)")
		flags.StringVar(&cfg.tokenFile, "token-file", "", "Path to auth token (overrides app-data lookup)")
	}
	flags.StringVar(&cfg.serviceID, "service", "", "Service ID for log requests")
	flags.StringVar(&cfg.portName, "port-name", "http", "Port name for the port command")
	flags.IntVar(&cfg.lines, "lines", 200, "Lines for log tail")
	flags.BoolVar(&cfg.upload, "upload", false, "Upload telemetry to deployment-manager (requires upload URL)")
	flags.StringVar(&cfg.uploadURL, "upload-url", "", "Override telemetry upload URL")
	if err := flags.Parse(argv); err != nil {
		return cfg, err
	}
	args := flags.Args()
	if len(args) == 0 {
		return cfg, fmt.Errorf("expected health, ready, ports, status, port, logs, telemetry, credentials or shutdown")
	}
	cfg.command = args[0]
	if cfg.command == "credentials" {
		cfg.commandArgs = args[1:]
	} else {
		// Both documented forms share the same flag set. A bundled
		// command can never replace the endpoint or its credential.
		if err := flags.Parse(args[1:]); err != nil {
			return cfg, err
		}
		if flags.NArg() > 0 {
			return cfg, fmt.Errorf("unexpected arguments for %s", cfg.command)
		}
	}
	return cfg, nil
}

func runCommand(cfg config, token string) {
	switch cfg.command {
	case "health":
		callJSON(cfg, token, "/healthz")
	case "ready":
		callJSON(cfg, token, "/readyz")
	case "ports":
		callJSON(cfg, token, "/ports")
	case "status":
		if err := showStatus(cfg, token); err != nil {
			fail(err)
		}
	case "port":
		if err := showPort(cfg, token); err != nil {
			fail(err)
		}
	case "logs":
		if cfg.serviceID == "" {
			fmt.Fprintln(os.Stderr, "--service is required for logs")
			os.Exit(1)
		}
		path := fmt.Sprintf("/logs/tail?serviceId=%s&lines=%d", url.QueryEscape(cfg.serviceID), cfg.lines)
		callText(cfg, token, path)
	case "telemetry":
		if err := handleTelemetry(cfg, token); err != nil {
			fail(err)
		}
	case "credentials":
		if err := runCredentials(cfg, token); err != nil {
			fail(err)
		}
	case "shutdown":
		callJSON(cfg, token, "/shutdown")
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cfg.command)
		os.Exit(1)
	}
}

func runCredentials(cfg config, token string) error {
	if len(cfg.commandArgs) == 0 {
		return fmt.Errorf("credentials requires list, doctor, status, or provision")
	}
	subcommand := cfg.commandArgs[0]
	args := cfg.commandArgs[1:]
	switch subcommand {
	case "list", "doctor":
		if len(args) != 0 {
			return fmt.Errorf("credentials %s does not accept positional arguments", subcommand)
		}
		body, err := doRequest(cfg, token, "/credentials/"+subcommand)
		if err != nil {
			return err
		}
		return printJSON(body)
	case "status":
		identity, field, err := parseCredentialArgs(args)
		if err != nil {
			return err
		}
		path := "/credentials/status?identity=" + url.QueryEscape(identity) + "&field=" + url.QueryEscape(field)
		body, err := doRequest(cfg, token, path)
		if err != nil {
			return err
		}
		return printJSON(body)
	case "provision":
		identity, field, err := parseCredentialArgs(args)
		if err != nil {
			return err
		}
		value, err := io.ReadAll(io.LimitReader(os.Stdin, 64*1024+1))
		if err != nil {
			return fmt.Errorf("read credential value: %w", err)
		}
		if len(value) > 64*1024 {
			return fmt.Errorf("credential value exceeds 64 KiB limit")
		}
		payload, err := json.Marshal(map[string]string{"identity": identity, "field": field, "value": string(value)})
		if err != nil {
			return fmt.Errorf("encode credential request: %w", err)
		}
		body, err := doRequestMethod(cfg, token, http.MethodPost, "/credentials/provision", strings.NewReader(string(payload)))
		if err != nil {
			return err
		}
		return printJSON(body)
	default:
		return fmt.Errorf("unknown credentials command %q", subcommand)
	}
}

func parseCredentialArgs(args []string) (string, string, error) {
	parsed := flag.NewFlagSet("credentials", flag.ContinueOnError)
	parsed.SetOutput(io.Discard)
	identity := parsed.String("identity", "", "credential identity")
	field := parsed.String("field", "value", "credential field")
	if err := parsed.Parse(args); err != nil {
		return "", "", err
	}
	if parsed.NArg() != 0 {
		return "", "", fmt.Errorf("unexpected credential arguments: %s", strings.Join(parsed.Args(), " "))
	}
	if strings.TrimSpace(*identity) == "" {
		return "", "", fmt.Errorf("--identity is required")
	}
	return strings.TrimSpace(*identity), strings.TrimSpace(*field), nil
}

func printJSON(body []byte) error {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return fmt.Errorf("parse response: %w", err)
	}
	pretty, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("format response: %w", err)
	}
	fmt.Println(string(pretty))
	return nil
}

func showStatus(cfg config, token string) error {
	var ready struct {
		Ready   bool                      `json:"ready"`
		Details map[string]map[string]any `json:"details"`
	}
	if err := fetchJSON(cfg, token, "/readyz", &ready); err != nil {
		return err
	}

	var ports struct {
		Services map[string]map[string]int `json:"services"`
	}
	_ = fetchJSON(cfg, token, "/ports", &ports)

	status := map[string]interface{}{
		"ready":   ready.Ready,
		"details": ready.Details,
	}
	if len(ports.Services) > 0 {
		status["ports"] = ports.Services
	}
	pretty, _ := json.MarshalIndent(status, "", "  ")
	fmt.Println(string(pretty))
	return nil
}

func showPort(cfg config, token string) error {
	port, err := servicePort(cfg, token)
	if err != nil {
		return err
	}
	fmt.Println(port)
	return nil
}

// LocalPort reads the current allocation from the same authenticated endpoint
// used by the rest of the bundled commands.
func LocalPort(port int, tokenFile, serviceID, portName string) (int, error) {
	cfg := localEndpoint(port, tokenFile)
	cfg.serviceID, cfg.portName = serviceID, portName
	token, err := resolveToken(cfg)
	if err != nil {
		return 0, err
	}
	return servicePort(cfg, token)
}

func servicePort(cfg config, token string) (int, error) {
	if cfg.serviceID == "" {
		return 0, fmt.Errorf("--service is required for port lookup")
	}
	var ports struct {
		Services map[string]map[string]int `json:"services"`
	}
	if err := fetchJSON(cfg, token, "/ports", &ports); err != nil {
		return 0, err
	}
	servicePorts, ok := ports.Services[cfg.serviceID]
	if !ok {
		return 0, fmt.Errorf("service %q has no allocated ports", cfg.serviceID)
	}
	port, ok := servicePorts[cfg.portName]
	if !ok {
		return 0, fmt.Errorf("port %q not found for service %q", cfg.portName, cfg.serviceID)
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid allocation for service %q", cfg.serviceID)
	}
	return port, nil
}

func handleTelemetry(cfg config, token string) error {
	var info struct {
		Path      string `json:"path"`
		UploadURL string `json:"upload_url"`
	}
	if err := fetchJSON(cfg, token, "/telemetry", &info); err != nil {
		return err
	}
	if info.Path == "" {
		return fmt.Errorf("runtime did not report telemetry path")
	}
	fmt.Printf("telemetry file: %s\n", info.Path)

	uploadURL := cfg.uploadURL
	if uploadURL == "" {
		uploadURL = info.UploadURL
	}
	if !cfg.upload {
		if uploadURL != "" {
			fmt.Printf("upload url available: %s (pass --upload to send now)\n", uploadURL)
		}
		return nil
	}
	if uploadURL == "" {
		return fmt.Errorf("no upload URL available (use --upload-url)")
	}

	data, err := os.ReadFile(info.Path)
	if err != nil {
		return fmt.Errorf("read telemetry: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, uploadURL, strings.NewReader(string(data)))
	if err != nil {
		return fmt.Errorf("build upload request: %w", err)
	}
	req.Header.Set("Content-Type", "application/jsonl")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("upload telemetry: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload failed: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	fmt.Println("upload successful")
	return nil
}

func callJSON(cfg config, token, path string) {
	var out map[string]any
	if err := fetchJSON(cfg, token, path, &out); err != nil {
		fail(err)
	}
	pretty, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(pretty))
}

func callText(cfg config, token, path string) {
	body, err := fetchText(cfg, token, path)
	if err != nil {
		fail(err)
	}
	fmt.Println(body)
}

func fetchJSON(cfg config, token, path string, out interface{}) error {
	body, err := doRequest(cfg, token, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("parse response: %w", err)
	}
	return nil
}

func fetchText(cfg config, token, path string) (string, error) {
	body, err := doRequest(cfg, token, path)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func doRequest(cfg config, token, path string) ([]byte, error) {
	return doRequestMethod(cfg, token, http.MethodGet, path, nil)
}

func doRequestMethod(cfg config, token, method, path string, body io.Reader) ([]byte, error) {
	url := fmt.Sprintf("http://%s:%d%s", cfg.host, cfg.port, path)
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if token != "" && path != "/healthz" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	responseBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return responseBody, nil
}

func resolveToken(cfg config) (string, error) {
	if cfg.tokenFile != "" {
		data, err := os.ReadFile(cfg.tokenFile)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	}
	if cfg.appData == "" {
		return "", nil
	}
	path := filepath.Join(cfg.appData, "runtime", "auth-token")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(data)), nil
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
