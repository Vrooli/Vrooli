package driver

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Endpoint is shared by driver clients, health probes and callback admission.
func Endpoint() (string, error) {
	return ResolveEndpoint(os.Getenv(PlaywrightDriverEnv))
}

func managedEndpoint() string {
	port := strings.TrimSpace(os.Getenv("PLAYWRIGHT_DRIVER_PORT"))
	if port == "" {
		return DefaultDriverURL
	}
	return "http://127.0.0.1:" + port
}

// ResolveEndpoint returns a validated Playwright driver endpoint. By default
// only loopback hosts are allowed; production deployments may explicitly add
// trusted driver hosts through PLAYWRIGHT_DRIVER_ALLOWED_HOSTS.
func ResolveEndpoint(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = managedEndpoint()
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return "", fmt.Errorf("invalid Playwright driver endpoint")
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("Playwright driver endpoint must be an origin")
	}
	if port := parsed.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", fmt.Errorf("invalid Playwright driver port")
		}
	}
	if !isTrustedDriverHost(parsed.Hostname()) {
		return "", fmt.Errorf("untrusted Playwright driver host %q", parsed.Hostname())
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isTrustedDriverHost(host string) bool {
	if strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback() {
		return true
	}
	for _, candidate := range strings.Split(os.Getenv("PLAYWRIGHT_DRIVER_ALLOWED_HOSTS"), ",") {
		if strings.EqualFold(strings.TrimSpace(candidate), host) {
			return true
		}
	}
	return false
}
