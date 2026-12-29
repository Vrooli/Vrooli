// Package sourcebuild provides the CLI entry point for the developer source
// build path. It calls deployment-manager's authorized source-build owner.
package sourcebuild

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"deployment-manager/cli/cmdutil"

	"github.com/vrooli/cli-core/cliutil"
)

type requester func(method, path string, params url.Values, body any) ([]byte, error)

type Request struct {
	Scenario   string `json:"scenario"`
	Version    string `json:"version"`
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	Tag        string `json:"tag,omitempty"`
	Target     string `json:"target,omitempty"`
	Platform   string `json:"platform,omitempty"`
}

type Commands struct {
	request requester
	output  func(string, []byte)
}

func New(api *cliutil.APIClient) *Commands {
	return &Commands{
		request: func(method, path string, params url.Values, body any) ([]byte, error) {
			return api.Request(method, path, params, body)
		},
		output: cmdutil.PrintByFormat,
	}
}

func NewWithRequester(request requester, output func(string, []byte)) *Commands {
	return &Commands{request: request, output: output}
}

func (c *Commands) Run(args []string) error {
	fs := flag.NewFlagSet("source-build", flag.ContinueOnError)
	repository := fs.String("repository", "", "Git repository location (https URL or local path under a configured source root)")
	scenario := fs.String("scenario", "", "Exact scenario slug")
	version := fs.String("version", "", "Exact semantic version")
	branch := fs.String("branch", "", "Branch to pin (default: repository default)")
	tag := fs.String("tag", "", "Tag to pin (default: repository default)")
	target := fs.String("target", "package", "Build target: package or desktop")
	platform := fs.String("platform", "", "Desktop target platform: linux, windows or macos")
	format := fs.String("format", "", "Output format (json)")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: deployment-manager source-build --repository <url|path> --scenario <slug> --version <semver> [--branch <name> | --tag <name>] [--target package|desktop] [--platform <os>] [--format json]")
		fmt.Fprintln(os.Stderr, "\nAcquires the exact pinned commit and builds a scenario source package in managed isolation.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("source-build accepts flags only")
	}
	req, err := BuildRequest(*repository, *scenario, *version, *branch, *tag, *target, *platform)
	if err != nil {
		return err
	}
	body, err := c.request("POST", "/api/v1/source-builds", nil, req)
	if err != nil {
		return err
	}
	c.output(cmdutil.ResolveFormat(*format), body)
	return nil
}

// BuildRequest validates the required exact flags and resolves a relative
// local repository path before sending it to the API.
func BuildRequest(repository, scenario, version, branch, tag, target, platform string) (Request, error) {
	repository = strings.TrimSpace(repository)
	scenario = strings.TrimSpace(scenario)
	version = strings.TrimSpace(version)
	branch = strings.TrimSpace(branch)
	tag = strings.TrimSpace(tag)
	target = strings.ToLower(strings.TrimSpace(target))
	platform = strings.ToLower(strings.TrimSpace(platform))
	if repository == "" || scenario == "" || version == "" {
		return Request{}, errors.New("--repository, --scenario and --version are required")
	}
	if branch != "" && tag != "" {
		return Request{}, errors.New("choose either --branch or --tag, not both")
	}
	if !strings.Contains(repository, "://") && !strings.HasPrefix(repository, "file:") {
		abs, err := filepath.Abs(repository)
		if err != nil {
			return Request{}, fmt.Errorf("resolve repository path: %w", err)
		}
		repository = abs
	}
	if target == "" {
		target = "package"
	}
	if target != "package" && target != "desktop" {
		return Request{}, errors.New("--target must be package or desktop")
	}
	if target == "desktop" {
		if platform != "linux" && platform != "windows" && platform != "macos" {
			return Request{}, errors.New("--platform must be linux, windows or macos for --target desktop")
		}
	} else if platform != "" {
		return Request{}, errors.New("--platform is only valid with --target desktop")
	}
	return Request{
		Scenario: scenario, Version: version, Repository: repository,
		Branch: branch, Tag: tag, Target: target, Platform: platform,
	}, nil
}
