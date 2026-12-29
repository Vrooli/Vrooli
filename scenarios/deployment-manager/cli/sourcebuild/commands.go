// Package sourcebuild provides the CLI entry point for the developer source
// build path. Inspection is separate from explicitly reviewed execution; signed
// releases are imported as content for verification/binding only.
package sourcebuild

import (
	"encoding/base64"
	"encoding/json"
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

const (
	maxEntryBytes   = 1 << 20
	maxArchiveBytes = 512 << 20
)

type requester func(method, path string, params url.Values, body any) ([]byte, error)

type Request struct {
	Scenario              string `json:"scenario"`
	Version               string `json:"version"`
	Repository            string `json:"repository"`
	Branch                string `json:"branch,omitempty"`
	Tag                   string `json:"tag,omitempty"`
	Commit                string `json:"commit,omitempty"`
	Target                string `json:"target,omitempty"`
	Platform              string `json:"platform,omitempty"`
	ExecutionReviewSHA256 string `json:"execution_review_sha256,omitempty"`
}

// BindRequest is the content-only signed release import contract. Local files
// are read by the CLI and sent as content; no local path reaches the server.
type BindRequest struct {
	Scenario              string          `json:"scenario"`
	Version               string          `json:"version"`
	Repository            string          `json:"repository"`
	Branch                string          `json:"branch,omitempty"`
	Tag                   string          `json:"tag,omitempty"`
	Commit                string          `json:"commit,omitempty"`
	Target                string          `json:"target,omitempty"`
	Platform              string          `json:"platform,omitempty"`
	ExecutionReviewSHA256 string          `json:"execution_review_sha256"`
	EntrySigned           json.RawMessage `json:"entry_signed"`
	ComponentArchiveB64   string          `json:"component_archive_base64"`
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
	version := fs.String("version", "", "Exact semantic version (default: resolved from the pinned scenario manifest)")
	branch := fs.String("branch", "", "Branch to pin (default: repository default)")
	tag := fs.String("tag", "", "Tag to pin (default: repository default)")
	commit := fs.String("commit", "", "Full lowercase 40- or 64-character Git commit to pin")
	target := fs.String("target", "package", "Build target: package or desktop")
	platform := fs.String("platform", "", "Desktop target platform: linux, windows or macos")
	format := fs.String("format", "", "Output format (json)")
	inspect := fs.Bool("inspect", false, "Inspect the pinned source and return the execution review digest without building")
	executionReview := fs.String("execution-review", "", "Execution review SHA256 returned by --inspect; required to build or bind")
	bind := fs.Bool("bind", false, "Import and bind an already-signed release to the exact pinned source stage (never signs)")
	signedEntry := fs.String("signed-entry", "", "Local entry.signed.json file read by the CLI and sent as content for --bind")
	componentArchive := fs.String("component-archive", "", "Local component.tar.gz file read by the CLI and sent as content for --bind")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: deployment-manager source-build --inspect --repository <url|path> --scenario <slug> --version <semver> [...]")
		fmt.Fprintln(os.Stderr, "       deployment-manager source-build --execution-review <sha256> --repository <url|path> --scenario <slug> --version <semver> [...]")
		fmt.Fprintln(os.Stderr, "       deployment-manager source-build --bind --execution-review <sha256> --signed-entry <file> --component-archive <file> --repository <url|path> --scenario <slug> --version <semver> [...]")
		fmt.Fprintln(os.Stderr, "\nInspect pins and checks the source without executing it. Build stages unsigned packages in protected isolation and never signs. Bind verifies already-signed release content against the configured publisher anchor and the exact pinned source artifact.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("source-build accepts flags only")
	}
	if *inspect && *bind {
		return errors.New("choose either --inspect or --bind, not both")
	}
	if *inspect && strings.TrimSpace(*executionReview) != "" {
		return errors.New("choose either --inspect or --execution-review, not both")
	}
	if !*bind && (strings.TrimSpace(*signedEntry) != "" || strings.TrimSpace(*componentArchive) != "") {
		return errors.New("--signed-entry and --component-archive are only valid with --bind")
	}
	req, err := BuildRequest(*repository, *scenario, *version, *branch, *tag, *commit, *target, *platform, *executionReview)
	if err != nil {
		return err
	}
	if *inspect {
		req.ExecutionReviewSHA256 = ""
		body, err := c.request("POST", "/api/v1/source-builds/inspect", nil, req)
		if err != nil {
			return err
		}
		c.output(cmdutil.ResolveFormat(*format), body)
		return nil
	}
	if req.ExecutionReviewSHA256 == "" {
		return errors.New("--execution-review is required; run source-build --inspect first and pass its review_sha256")
	}
	if *bind {
		path := "/api/v1/source-builds/bind"
		if strings.TrimSpace(*signedEntry) == "" || strings.TrimSpace(*componentArchive) == "" {
			return errors.New("--bind requires --signed-entry and --component-archive")
		}
		entryBytes, err := readLocalBounded(*signedEntry, maxEntryBytes)
		if err != nil {
			return fmt.Errorf("read signed entry: %w", err)
		}
		archiveBytes, err := readLocalBounded(*componentArchive, maxArchiveBytes)
		if err != nil {
			return fmt.Errorf("read component archive: %w", err)
		}
		if !json.Valid(entryBytes) {
			return errors.New("signed entry is not valid JSON")
		}
		bindReq := BindRequest{
			Scenario: req.Scenario, Version: req.Version, Repository: req.Repository,
			Branch: req.Branch, Tag: req.Tag, Commit: req.Commit, Target: req.Target, Platform: req.Platform,
			ExecutionReviewSHA256: req.ExecutionReviewSHA256,
			EntrySigned:           json.RawMessage(entryBytes),
			ComponentArchiveB64:   base64.StdEncoding.EncodeToString(archiveBytes),
		}
		body, err := c.request("POST", path, nil, bindReq)
		if err != nil {
			return err
		}
		c.output(cmdutil.ResolveFormat(*format), body)
		return nil
	}
	body, err := c.request("POST", "/api/v1/source-builds", nil, req)
	if err != nil {
		return err
	}
	c.output(cmdutil.ResolveFormat(*format), body)
	return nil
}

func readLocalBounded(path string, limit int64) ([]byte, error) {
	path = strings.TrimSpace(path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("file is not a bounded regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, errors.New("file changed while reading")
	}
	return raw, nil
}

// BuildRequest validates the required exact flags and resolves a relative
// local repository path before sending it to the API.
func BuildRequest(repository, scenario, version, branch, tag, commit, target, platform, executionReview string) (Request, error) {
	repository = strings.TrimSpace(repository)
	scenario = strings.TrimSpace(scenario)
	version = strings.TrimSpace(version)
	branch = strings.TrimSpace(branch)
	tag = strings.TrimSpace(tag)
	commit = strings.TrimSpace(commit)
	target = strings.ToLower(strings.TrimSpace(target))
	platform = strings.ToLower(strings.TrimSpace(platform))
	executionReview = strings.TrimSpace(executionReview)
	if repository == "" || scenario == "" {
		return Request{}, errors.New("--repository and --scenario are required")
	}
	if countRefs(branch, tag, commit) > 1 {
		return Request{}, errors.New("choose only one of --branch, --tag or --commit")
	}
	if commit != "" && (len(commit) != 40 && len(commit) != 64 || strings.Trim(commit, "0123456789abcdef") != "") {
		return Request{}, errors.New("--commit must be the full lowercase 40- or 64-character Git commit ID")
	}
	if executionReview != "" && (len(executionReview) != 64 || strings.Trim(executionReview, "0123456789abcdef") != "") {
		return Request{}, errors.New("--execution-review must be a bare lowercase SHA256")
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
		Branch: branch, Tag: tag, Commit: commit, Target: target, Platform: platform,
		ExecutionReviewSHA256: executionReview,
	}, nil
}

func countRefs(values ...string) int {
	count := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			count++
		}
	}
	return count
}
