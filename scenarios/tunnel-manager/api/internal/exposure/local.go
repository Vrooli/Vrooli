package exposure

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"tunnel-manager/internal/cmdrunner"
)

var errOwner = ErrInvalidExposure{Field: "local_owner_id", Reason: "the local app owner could not be verified. Check the address again"}

// localOwner binds a single IPv4 loopback listener to a process incarnation.
// Reject ambiguous ownership, wildcard addresses and missing host tooling.
// Neither the process command nor its PID is sent to the browser.
func localOwner(ctx context.Context, port int) (string, error) {
	if err := validateLocalPort(port); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	p := strconv.Itoa(port)
	output, err := cmdrunner.Default(ctx, "lsof", "-nP", "-iTCP:"+p, "-sTCP:LISTEN", "-Fpn")
	if err != nil {
		return "", errOwner
	}
	fields := strings.Fields(string(output))
	if len(fields) != 2 || fields[1] != "n127.0.0.1:"+p || !strings.HasPrefix(fields[0], "p") {
		return "", errOwner
	}
	pid, err := strconv.Atoi(fields[0][1:])
	if err != nil || pid < 1 {
		return "", errOwner
	}
	process, err := cmdrunner.Default(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=", "-o", "comm=")
	if err != nil || len(process) == 0 {
		return "", errOwner
	}
	return fmt.Sprintf("%x", sha256.Sum256(append(output, process...))), nil
}

// CheckLocalApp never forwards credentials or follows a redirect. The listener
// must be owned by the same process before and after the response.
func CheckLocalApp(ctx context.Context, port int) (int, string, error) {
	owner, err := localOwner(ctx, port)
	if err != nil {
		return 0, "", err
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, fmt.Sprintf("http://127.0.0.1:%d/", port), nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", errors.New("no HTTP response from that local port")
	}
	defer resp.Body.Close()
	after, err := localOwner(ctx, port)
	if err != nil || after != owner {
		return 0, "", errOwner
	}
	return resp.StatusCode, owner, nil
}

func checkTarget(ctx context.Context, target, expected string) error {
	port, err := localTargetPort(target)
	if err != nil {
		return err
	}
	if expected == "" {
		return errOwner
	}
	_, owner, err := CheckLocalApp(ctx, port)
	if err != nil {
		return err
	}
	if owner != expected {
		return errOwner
	}
	return nil
}

func validateLocalPort(port int) error {
	if port < 1 || port > 65535 {
		return ErrInvalidExposure{Field: "port", Reason: "choose a port between 1 and 65535"}
	}
	switch port {
	case 22, 25, 2375, 2376, 3306, 5432, 6379, 9222:
		return ErrInvalidExposure{Field: "port", Reason: "reserved for a sensitive service. Choose a browser app instead"}
	}
	return nil
}

func localTargetPort(target string) (int, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return 0, ErrInvalidExposure{Field: "service_target", Reason: "use http://127.0.0.1:port"}
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return 0, ErrInvalidExposure{Field: "port", Reason: "choose a port"}
	}
	return port, nil
}
