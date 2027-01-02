package sourcebuild

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	scenarioPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
	versionPattern  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
	refPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)
)

var supportedPlatforms = map[string]bool{"linux": true, "windows": true, "macos": true}

// Location is the validated repository location. Supported locations are a
// local repository beneath a configured source root, or an HTTPS URL without
// embedded credentials. Everything else requires explicit prerequisites.
type Location struct {
	Kind  string
	Value string
}

func validateRequest(req Request, localRoots []string) (Request, Location, error) {
	req.Scenario = strings.TrimSpace(req.Scenario)
	req.Version = strings.TrimSpace(req.Version)
	req.Repository = strings.TrimSpace(req.Repository)
	req.Branch = strings.TrimSpace(req.Branch)
	req.Tag = strings.TrimSpace(req.Tag)
	req.Commit = strings.TrimSpace(req.Commit)
	req.Target = strings.ToLower(strings.TrimSpace(req.Target))
	req.Platform = strings.ToLower(strings.TrimSpace(req.Platform))
	req.ExecutionReviewSHA256 = strings.TrimSpace(req.ExecutionReviewSHA256)
	if req.ExecutionReviewSHA256 != "" {
		if len(req.ExecutionReviewSHA256) != 64 || strings.Trim(req.ExecutionReviewSHA256, "0123456789abcdef") != "" {
			return req, Location{}, newError(CodeInvalidRequest, "execution review must be a bare lowercase SHA256", nil)
		}
	}

	if !scenarioPattern.MatchString(req.Scenario) {
		return req, Location{}, newError(CodeInvalidRequest, "scenario must be a lowercase scenario slug", nil)
	}
	if req.Version != "" && (len(req.Version) > 64 || !versionPattern.MatchString(req.Version)) {
		return req, Location{}, newError(CodeInvalidRequest, "version must be an exact semantic version", nil)
	}
	if req.Target == "" {
		req.Target = TargetPackage
	}
	if req.Target != TargetPackage && req.Target != TargetDesktop {
		return req, Location{}, newError(CodeInvalidRequest, "target must be package or desktop", nil)
	}
	if nonEmptyRefs(req.Branch, req.Tag, req.Commit) > 1 {
		return req, Location{}, newError(CodeInvalidRequest, "choose either a branch, tag or commit, not more than one", nil)
	}
	if req.Branch != "" {
		if err := validateRefName(req.Branch); err != nil {
			return req, Location{}, newError(CodeInvalidRequest, "invalid branch name", err)
		}
	}
	if req.Tag != "" {
		if err := validateRefName(req.Tag); err != nil {
			return req, Location{}, newError(CodeInvalidRequest, "invalid tag name", err)
		}
	}
	if req.Commit != "" {
		if err := validateCommit(req.Commit); err != nil {
			return req, Location{}, newError(CodeInvalidRequest, "commit must be a full lowercase 40- or 64-character Git commit ID", err)
		}
	}
	if req.Target == TargetDesktop {
		if !supportedPlatforms[req.Platform] {
			return req, Location{}, newError(CodeInvalidRequest, "desktop target requires platform linux, windows or macos", nil)
		}
	} else if req.Platform != "" {
		return req, Location{}, newError(CodeInvalidRequest, "platform is only valid for the desktop target", nil)
	}
	location, err := parseLocation(req.Repository, localRoots)
	if err != nil {
		return req, Location{}, err
	}
	return req, location, nil
}

func nonEmptyRefs(values ...string) int {
	count := 0
	for _, value := range values {
		if value != "" {
			count++
		}
	}
	return count
}

func validateRefName(name string) error {
	if name == "" || len(name) > 255 || !refPattern.MatchString(name) {
		return fmt.Errorf("reference must be a non-empty Git branch or tag name")
	}
	if strings.HasPrefix(name, "-") || strings.HasPrefix(name, "refs/") ||
		strings.Contains(name, "..") || strings.Contains(name, "//") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") ||
		strings.HasSuffix(name, ".lock") || strings.ContainsAny(name, " ~^:?*[\\\x00") {
		return fmt.Errorf("reference contains unsafe Git revision syntax")
	}
	return nil
}

func parseLocation(raw string, localRoots []string) (Location, error) {
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\x00\r\n\t") {
		return Location{}, newError(CodeUnsupportedLocation, "repository location is required", nil)
	}
	if strings.HasPrefix(raw, "file://") {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host != "" && parsed.Host != "localhost" || parsed.Path == "" {
			return Location{}, newError(CodeUnsupportedLocation, "unsupported file repository location", err)
		}
		path, err := url.PathUnescape(parsed.Path)
		if err != nil || !filepath.IsAbs(path) {
			return Location{}, newError(CodeUnsupportedLocation, "file repository location must be an absolute path", err)
		}
		return localLocation(path, localRoots)
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" {
		switch {
		case parsed.Scheme != "https":
			return Location{}, newError(CodeUnsupportedLocation, fmt.Sprintf("repository location scheme %q is not supported; use https or a configured local source root", parsed.Scheme), nil)
		case parsed.User != nil:
			return Location{}, newError(CodeUnsupportedLocation, "repository location must not embed credentials", nil)
		case parsed.Host == "" || parsed.Path == "" || parsed.Path == "/":
			return Location{}, newError(CodeUnsupportedLocation, "https repository location requires a host and path", nil)
		case parsed.RawQuery != "" || parsed.Fragment != "":
			return Location{}, newError(CodeUnsupportedLocation, "repository location must not include a query or fragment", nil)
		default:
			return Location{Kind: "https", Value: parsed.String()}, nil
		}
	}
	if !filepath.IsAbs(raw) {
		return Location{}, newError(CodeUnsupportedLocation, "local repository location must be an absolute path", nil)
	}
	return localLocation(raw, localRoots)
}

func localLocation(path string, localRoots []string) (Location, error) {
	if len(localRoots) == 0 {
		return Location{}, newError(CodeUnsupportedLocation, "local repository locations require configured source roots; use a supported https repository or configure DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS", nil)
	}
	canonical, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return Location{}, newError(CodeUnsupportedLocation, "local repository location is not accessible", err)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return Location{}, newError(CodeUnsupportedLocation, "local repository location must be a directory", err)
	}
	for _, root := range localRoots {
		if isWithinRoot(root, canonical) {
			return Location{Kind: "local", Value: canonical}, nil
		}
	}
	return Location{}, newError(CodeUnsupportedLocation, "local repository location is outside the configured supported source roots", nil)
}

func canonicalRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if abs, err := filepath.Abs(root); err == nil {
			root = abs
		}
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
		out = append(out, filepath.Clean(root))
	}
	return out
}

func isWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
