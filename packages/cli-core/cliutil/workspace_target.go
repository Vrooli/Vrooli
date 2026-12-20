package cliutil

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const HeaderWorkspaceTargetCredential = "X-Vrooli-Workspace-Target-Credential"
const workspaceTargetCredentialPrefix = "aquila-native-target:v1:"
const workspaceTargetGrantPrefix = "aquila-native-target-grant:v1:"

var ErrWorkspaceTargetCredentialMissing = errors.New("no native workspace assignment for this target")
var errWorkspaceTargetCredentialUnavailable = errors.New("native workspace target authority unavailable")

var workspaceBrowserTarget = regexp.MustCompile(`^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
var workspaceDeviceTarget = regexp.MustCompile(`^(?:android-[a-f0-9]{16}|emulator-avd-[a-f0-9]{32})$`)

type WorkspaceTargetCredential struct {
	Token        string `json:"token"`
	GrantReceipt string `json:"grant_receipt"`
}

func IsWorkspaceTargetCredential(token string) bool {
	return strings.HasPrefix(token, workspaceTargetCredentialPrefix) && len(token) > len(workspaceTargetCredentialPrefix) &&
		len(token) <= 16<<10 && !strings.ContainsAny(token, " \r\n\t")
}

// ResolveWorkspaceTargetCredential asks the existing host broker for a
// credential limited to one human-shared target. The socket binds the real
// caller process. No environment value or caller-supplied PID identifies it.
func ResolveWorkspaceTargetCredential(ctx context.Context, kind, target string) (WorkspaceTargetCredential, error) {
	return resolveWorkspaceTargetCredential(ctx, WorkspaceTargetCredentialSocket(), kind, target)
}

// WorkspaceTargetCredentialSocket isolates native target test variants from
// the live broker. The variant selects a listener, never process authority.
func WorkspaceTargetCredentialSocket() string {
	// The Web Console app-server and Agent Manager can have different
	// invocation-specific TMPDIRs. Keep this rendezvous host-scoped.
	dir := filepath.Join("/tmp", "vrooli-agent-manager-"+strconv.Itoa(os.Getuid()))
	variant := OwnVariant()
	if variant == DefaultVariant || variant == "default" {
		return filepath.Join(dir, "workspace-targets.sock")
	}
	digest := sha256.Sum256([]byte(variant))
	return filepath.Join(dir, "targets-"+hex.EncodeToString(digest[:8])+".sock")
}

func resolveWorkspaceTargetCredential(ctx context.Context, socket, kind, target string) (WorkspaceTargetCredential, error) {
	var zero WorkspaceTargetCredential
	if !(kind == "browser" && workspaceBrowserTarget.MatchString(target) ||
		kind == "device" && workspaceDeviceTarget.MatchString(target)) {
		return zero, errors.New("invalid native workspace target")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	query := url.Values{"kind": {kind}, "target": {target}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/native-target-credential?"+query.Encode(), nil)
	if err != nil {
		return zero, errWorkspaceTargetCredentialUnavailable
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return zero, ErrWorkspaceTargetCredentialMissing
		}
		return zero, errWorkspaceTargetCredentialUnavailable
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		var answer struct {
			Code string `json:"code"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&answer) == nil && answer.Code == "native_target_not_enrolled" {
			return zero, ErrWorkspaceTargetCredentialMissing
		}
		return zero, errWorkspaceTargetCredentialUnavailable
	case http.StatusForbidden, http.StatusUnauthorized:
		return zero, errors.New("native workspace target assignment was refused")
	case http.StatusOK:
	default:
		return zero, errWorkspaceTargetCredentialUnavailable
	}
	var credential WorkspaceTargetCredential
	decoder := json.NewDecoder(io.LimitReader(response.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&credential) != nil || decoder.Decode(new(any)) != io.EOF ||
		!IsWorkspaceTargetCredential(credential.Token) || !strings.HasPrefix(credential.GrantReceipt, workspaceTargetGrantPrefix) ||
		len(credential.GrantReceipt) > 16<<10 || strings.ContainsAny(credential.GrantReceipt, " \r\n\t") {
		return zero, ErrInvalidAuthorityResponse
	}
	return credential, nil
}

// ValidateWorkspaceTargetRequest confines a native credential to the local
// provider's selected target routes and removes unrelated caller credentials.
// Callers using raw transports must also refuse redirects.
func ValidateWorkspaceTargetRequest(req *http.Request) error {
	if req == nil || !TrustedIdentityDestination(req) || (req.URL.Scheme != "http" && req.URL.Scheme != "https") ||
		req.URL.User != nil || req.URL.RawPath != "" || req.URL.RawQuery != "" {
		return errors.New("native workspace credential requires a local target provider")
	}
	tokens := req.Header.Values(HeaderWorkspaceTargetCredential)
	if len(tokens) != 1 || !IsWorkspaceTargetCredential(tokens[0]) {
		return errors.New("invalid native workspace credential")
	}
	parts := strings.Split(strings.TrimPrefix(req.URL.Path, "/"), "/")
	device := len(parts) == 7 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "device" &&
		parts[3] == "targets" && workspaceDeviceTarget.MatchString(parts[4]) && parts[5] == "agent" &&
		(req.Method == http.MethodGet && parts[6] == "frame" ||
			req.Method == http.MethodPost && (parts[6] == "attach" || parts[6] == "input" || parts[6] == "release"))
	browser := len(parts) == 6 && parts[0] == "api" && parts[1] == "v1" && parts[2] == "browser" &&
		parts[3] == "workspace-targets" && req.Method == http.MethodPost && browserWorkspaceTargetPath(parts[4], parts[5])
	if !device && !browser {
		return errors.New("native workspace credential requires an exact target operation")
	}
	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	req.Header.Del(HeaderAgentIdentityToken)
	req.Header.Del(HeaderAgentOperationToken)
	return nil
}

func browserWorkspaceTargetPath(selector, action string) bool {
	if action == "attach" {
		return workspaceBrowserTarget.MatchString(selector)
	}
	parts := strings.Split(selector, ".")
	return len(parts) == 3 && parts[0] == "workspace" && workspaceBrowserTarget.MatchString(parts[1]) &&
		workspaceBrowserTarget.MatchString(parts[2]) && (action == "observe" || action == "act" || action == "close")
}
