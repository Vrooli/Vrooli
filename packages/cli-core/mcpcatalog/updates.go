package mcpcatalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type UpdateResult struct {
	ID         string    `json:"id"`
	Pinned     string    `json:"pinned"`
	Latest     string    `json:"latest,omitempty"`
	State      string    `json:"state"`
	Message    string    `json:"message,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
}

// CheckUpdate reads package metadata only. It does not contact or start the
// MCP provider and never changes the pinned catalog definition.
func CheckUpdate(ctx context.Context, server Server, client *http.Client) UpdateResult {
	result := UpdateResult{ID: server.ID, Pinned: server.Version, State: "unknown"}
	if server.Package == "" || server.PackageURL == "" {
		result.Message = "no verified update metadata adapter"
		return result
	}
	requestURL, metadataHost, err := officialMetadataEndpoint(server)
	if err != nil {
		result.Message = err.Error()
		return result
	}
	client = metadataHTTPClient(client, metadataHost)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		result.Message = "could not prepare package metadata request"
		return result
	}
	response, err := client.Do(request)
	if err != nil {
		result.Message = "package metadata service unavailable"
		return result
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		result.Message = fmt.Sprintf("package metadata returned HTTP %d", response.StatusCode)
		return result
	}
	var packageName, latestVersion string
	decoder := json.NewDecoder(io.LimitReader(response.Body, 2<<20))
	switch server.UpdateSource {
	case "pypi":
		var metadata struct {
			Info struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"info"`
		}
		if err := decoder.Decode(&metadata); err == nil {
			packageName, latestVersion = metadata.Info.Name, metadata.Info.Version
		}
	case "npm":
		var metadata struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := decoder.Decode(&metadata); err == nil {
			packageName, latestVersion = metadata.Name, metadata.Version
		}
	default:
		result.Message = "no verified update metadata adapter"
		return result
	}
	if !strings.EqualFold(packageName, server.Package) || strings.TrimSpace(latestVersion) == "" {
		result.Message = "package metadata did not match the declared package"
		return result
	}
	result.Latest = latestVersion
	if result.Latest == result.Pinned {
		result.State = "current"
		result.Message = "pinned version matches package metadata"
	} else {
		result.State = "version_differs"
		result.Message = "review package release notes and terms before changing the pin"
	}
	return result
}

func metadataHTTPClient(client *http.Client, allowedHost string) *http.Client {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	copy := *client
	previousCheck := copy.CheckRedirect
	copy.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if request.URL.Scheme != "https" || request.URL.Host != allowedHost {
			return fmt.Errorf("package metadata redirect left the official HTTPS host")
		}
		if previousCheck != nil {
			return previousCheck(request, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 package metadata redirects")
		}
		return nil
	}
	return &copy
}

func officialMetadataEndpoint(server Server) (string, string, error) {
	switch server.UpdateSource {
	case "pypi":
		parsed, err := url.Parse(server.PackageURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host != "pypi.org" || parsed.Path != "/pypi/"+url.PathEscape(server.Package)+"/json" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", "", fmt.Errorf("PyPI metadata URL must use the declared package's official HTTPS endpoint")
		}
	case "npm":
		if !npmPackageName.MatchString(server.Package) {
			return "", "", fmt.Errorf("npm package name is invalid")
		}
		expected := "https://registry.npmjs.org/" + url.PathEscape(server.Package) + "/latest"
		if server.PackageURL != expected {
			return "", "", fmt.Errorf("npm metadata URL must use the declared package's official HTTPS endpoint")
		}
	default:
		return "", "", fmt.Errorf("no verified update metadata adapter")
	}
	return server.PackageURL, metadataHost(server.UpdateSource), nil
}

var npmPackageName = regexp.MustCompile(`^(?:@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)

func metadataHost(source string) string {
	if source == "npm" {
		return "registry.npmjs.org"
	}
	return "pypi.org"
}
