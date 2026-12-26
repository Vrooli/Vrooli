package uxcapture

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/browsercapture"

	"github.com/vrooli/cli-core/cliapp"
)

const maxHTMLBytes = 2 * 1024 * 1024

// CommandGroups exposes the canonical Device Control capture flow from the operator's
// existing Git Control Tower command surface. It forwards only the selected
// source and bounded options; local file paths never leave this process.
func CommandGroups() []cliapp.CommandGroup {
	return []cliapp.CommandGroup{{
		Title: "UX capture",
		Commands: []cliapp.Command{{
			Name:        "ux-capture",
			Description: "Capture a running scenario, public page, or local HTML file into a versioned UX bundle",
			Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
				{Name: "scenario", Description: "Name of a running local scenario"},
				{Name: "path", Description: "Scenario path; defaults to /"},
				{Name: "step", Repeated: true, Description: "State step such as click:Branches; repeat to apply more than one"},
				{Name: "wait-selector", Description: "Scenario CSS selector that must become visible before capture; scenario captures only"},
				{Name: "url", Description: "Public HTTP(S) page URL"},
				{Name: "file", Description: "Local .html/.htm file, including an exported claude.ai artifact"},
				{Name: "width", Description: "Viewport width, 320–2560; default 1280"},
				{Name: "height", Description: "Viewport height, 240–1600; default 720"},
				{Name: "theme", Description: "Color scheme: light, dark, or no-preference; default light"},
				{Name: "strict-tokens", Bool: true, Description: "Run the CSS custom-property sentinel diagnostic in the same scenario capture"},
				{Name: "evidence-profile", Description: "Optional scenario evidence profile: componenttests"},
				{Name: "region-selector", Description: "CSS region for the componenttests crop and style sample; scenario captures only"},
				{Name: "artifact-kind", Description: "Download one declared artifact from Device Control through its artifact owner"},
				{Name: "artifact-output", Description: "Destination file for --artifact-kind; both flags are required together"},
			}},
			RunCtx: run,
		}},
	}}
}

func run(rc cliapp.RunContext) error {
	urlValue := strings.TrimSpace(rc.Flag("url"))
	fileValue := strings.TrimSpace(rc.Flag("file"))
	scenario := strings.TrimSpace(rc.Flag("scenario"))
	provided := 0
	for _, value := range []string{urlValue, fileValue, scenario} {
		if value != "" {
			provided++
		}
	}
	if provided != 1 {
		return fmt.Errorf("provide exactly one of --url, --file, or --scenario")
	}
	width, err := dimension(rc.Flag("width"), 320, 2560)
	if err != nil {
		return fmt.Errorf("width: %w", err)
	}
	height, err := dimension(rc.Flag("height"), 240, 1600)
	if err != nil {
		return fmt.Errorf("height: %w", err)
	}
	theme := strings.TrimSpace(rc.Flag("theme"))
	if theme == "" {
		theme = "light"
	}
	if theme != "light" && theme != "dark" && theme != "no-preference" {
		return fmt.Errorf("theme must be light, dark, or no-preference")
	}
	strictTokens := rc.BoolFlag("strict-tokens")
	if strictTokens && scenario == "" {
		return fmt.Errorf("--strict-tokens is available for --scenario captures only")
	}
	evidenceProfile := strings.TrimSpace(rc.Flag("evidence-profile"))
	if evidenceProfile != "" && evidenceProfile != "componenttests" {
		return fmt.Errorf("--evidence-profile must be componenttests")
	}
	if evidenceProfile != "" && scenario == "" {
		return fmt.Errorf("--evidence-profile is available for --scenario captures only")
	}
	regionSelector, err := validateRegionSelector(scenario, evidenceProfile, rc.Flag("region-selector"))
	if err != nil {
		return err
	}
	waitSelector, err := validateWaitSelector(scenario, rc.Flag("wait-selector"))
	if err != nil {
		return err
	}
	artifactKind := strings.TrimSpace(rc.Flag("artifact-kind"))
	artifactOutput := strings.TrimSpace(rc.Flag("artifact-output"))
	if (artifactKind == "") != (artifactOutput == "") {
		return fmt.Errorf("--artifact-kind and --artifact-output must be used together")
	}

	endpoint := "public"
	request := map[string]any{"width": width, "height": height, "theme": theme}
	switch {
	case fileValue != "":
		extension := strings.ToLower(filepath.Ext(fileValue))
		if extension != ".html" && extension != ".htm" {
			return fmt.Errorf("--file must name an .html or .htm file")
		}
		file, openErr := os.Open(fileValue)
		if openErr != nil {
			return openErr
		}
		defer file.Close()
		content, readErr := io.ReadAll(io.LimitReader(file, maxHTMLBytes+1))
		if readErr != nil {
			return readErr
		}
		if len(content) == 0 || len(content) > maxHTMLBytes {
			return fmt.Errorf("HTML file must contain between 1 byte and 2 MiB")
		}
		endpoint = "file"
		request["filename"], request["html"] = filepath.Base(fileValue), string(content)
	case scenario != "":
		endpoint = "scenario"
		request = buildScenarioRequest(scenario, strings.TrimSpace(rc.Flag("path")), rc.FlagValues("step"), width, height, theme, waitSelector, strictTokens, evidenceProfile, regionSelector)
	default:
		request["url"] = urlValue
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := browsercapture.Owner(2 * time.Minute)
	body, err := client.Capture(ctx, endpoint, request)
	if err != nil {
		return err
	}
	if artifactKind != "" {
		if err := downloadDeclaredArtifact(ctx, client, body, artifactKind, artifactOutput); err != nil {
			return err
		}
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, body, "", "  "); err != nil {
		return fmt.Errorf("Device Control returned invalid JSON: %w", err)
	}
	_, err = fmt.Fprintln(rc.Stdout(), pretty.String())
	return err
}

func downloadDeclaredArtifact(ctx context.Context, client browsercapture.Client, response []byte, kind, destination string) error {
	manifest, err := browsercapture.Decode(response)
	if err != nil {
		return err
	}
	content, err := client.Artifact(ctx, manifest, kind, 32<<20)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(destination), ".capture-artifact-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(content); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, destination)
}

func validateWaitSelector(scenario, value string) (string, error) {
	selector := strings.TrimSpace(value)
	if len(selector) > 512 {
		return "", fmt.Errorf("--wait-selector must be at most 512 characters")
	}
	if selector != "" && scenario == "" {
		return "", fmt.Errorf("--wait-selector is available for --scenario captures only")
	}
	return selector, nil
}

func validateRegionSelector(scenario, profile, value string) (string, error) {
	selector := strings.TrimSpace(value)
	if len(selector) > 256 || strings.HasPrefix(selector, "//") {
		return "", fmt.Errorf("--region-selector must be a CSS selector up to 256 characters")
	}
	if selector != "" && (scenario == "" || profile != "componenttests") {
		return "", fmt.Errorf("--region-selector requires --scenario and --evidence-profile componenttests")
	}
	return selector, nil
}

func buildScenarioRequest(scenario, route string, steps []string, width, height int, theme, waitSelector string, strictTokens bool, evidenceProfile, regionSelector string) map[string]any {
	request := map[string]any{
		"scenario": scenario,
		"route":    route,
		"steps":    steps,
		"width":    width,
		"height":   height,
		"theme":    theme,
	}
	if waitSelector != "" {
		request["wait_selector"] = waitSelector
	}
	if strictTokens {
		request["strict_tokens"] = true
	}
	if evidenceProfile != "" {
		request["evidence_profile"] = evidenceProfile
	}
	if regionSelector != "" {
		request["region_selector"] = regionSelector
	}
	return request
}

func dimension(value string, minimum, maximum int) (int, error) {
	if strings.TrimSpace(value) == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("must be an integer between %d and %d", minimum, maximum)
	}
	return parsed, nil
}
