package bundleruntime

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

const (
	desktopDeviceControl  = "device-control"
	rendererProofHeader   = "X-Vrooli-Desktop-Renderer"
	rendererKeyEnv        = "VROOLI_DESKTOP_RENDERER_KEY"
	rendererProofLifetime = 15 * time.Second
)

// Packaged processes share a supervisor, never the lifecycle's live owner
// socket. The installation path identifies the instance without being a
// credential or exposing the path to a browser.
func (s *Supervisor) deviceControlVariant() string {
	digest := sha256.Sum256([]byte(s.appData))
	return fmt.Sprintf("desktop-%x", digest[:8])
}

func (s *Supervisor) bindDeviceControl(owner string, env map[string]string) {
	delete(env, rendererKeyEnv)
	if owner == "web-console" && s.opts.Manifest != nil && s.opts.Manifest.App.Scenario == "web-console" && s.portAllocator != nil {
		// The Web Console verifies the origin against its own UI allocation.
		if port := s.portAllocator.Map()["ui"]["ui"]; port > 0 {
			env["UI_PORT"] = strconv.Itoa(port)
		}
	}
	if owner == desktopDeviceControl || (owner == "web-console" && s.opts.Manifest != nil && s.opts.Manifest.EmbeddedOnly(desktopDeviceControl)) {
		// The private owner socket and storage must use the same variant.
		// Namespace includes the scenario, even when two peers share an app.
		key := scenarioruntime.InstanceKey{Scenario: owner, Variant: s.deviceControlVariant()}
		maps.Copy(env, key.Namespace().EnvVars)
		env["VROOLI_VARIANT_DEPENDENCIES"] = desktopDeviceControl
	}
}

// The launch key belongs only to Electron's main process and its supervisor.
// The renderer receives neither it nor an owner token. A proof authorizes a
// single request to the installed app, never a peer or an arbitrary origin.
type rendererProof struct {
	key  []byte
	port string
	mu   sync.Mutex
	used map[string]time.Time
}

func (p *rendererProof) accepts(r *http.Request, now time.Time) bool {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || (host != "127.0.0.1" && host != "localhost") || port != p.port || r.URL.IsAbs() || r.Header.Get("Upgrade") != "" ||
		len(r.Header.Values("Sec-Fetch-Site")) != 1 || r.Header.Get("Sec-Fetch-Site") != "same-origin" ||
		len(r.Header.Values(rendererProofHeader)) != 1 || len(p.key) != 32 {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) > 1 || (len(origins) == 1 && origins[0] != "http://"+r.Host) ||
		(r.Method != "GET" && r.Method != "HEAD" && len(origins) != 1) {
		return false
	}
	for _, header := range []string{"Authorization", "X-Vrooli-Local-Session", "X-Agent-Identity-Token", "X-Agent-Operation-Token", "X-Vrooli-Browser-Grant-Receipt", "X-Vrooli-Workspace-Target-Credential"} {
		if len(r.Header.Values(header)) > 0 {
			return false
		}
	}
	parts := strings.Split(r.Header.Get(rendererProofHeader), ".")
	if len(parts) != 3 || len(parts[1]) != 32 || len(parts[2]) != 64 {
		return false
	}
	timestamp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	issued := time.UnixMilli(timestamp)
	if issued.After(now.Add(time.Second)) || !issued.Add(rendererProofLifetime).After(now) {
		return false
	}
	supplied, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, p.key)
	fmt.Fprintf(mac, "%s\n%s\n%s\n%s\n%s", parts[0], parts[1], r.Method, r.Host, r.URL.RequestURI())
	if !hmac.Equal(mac.Sum(nil), supplied) {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, used := p.used[parts[1]]; used {
		return false
	}
	if len(p.used) >= 512 {
		for nonce, expires := range p.used {
			if !expires.After(now) {
				delete(p.used, nonce)
			}
		}
		if len(p.used) >= 8192 {
			return false
		}
	}
	p.used[parts[1]] = issued.Add(rendererProofLifetime)
	return true
}

func deviceControlAPI(path string) bool {
	return strings.HasPrefix(path, "/api/v1/") || strings.HasPrefix(path, "/vrooli.device_control.v1.") || strings.HasPrefix(path, "/browser_automation_studio.v1.")
}

func (s *Supervisor) privateRenderer(ui manifest.Service) http.Handler {
	m := s.opts.Manifest
	if m == nil || m.App.Scenario != desktopDeviceControl || ui.ID != "ui" {
		return nil
	}
	denied := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Device Control requires its desktop window", http.StatusForbidden)
	})
	if m.Authentication == nil || m.Authentication.Mode != "personal_local" || s.envReader == nil || s.portAllocator == nil {
		return denied
	}
	port, err := s.resolveUIPort(ui)
	if err != nil {
		return denied
	}
	key, err := hex.DecodeString(s.envReader.Getenv(rendererKeyEnv))
	if err != nil || len(key) != 32 {
		return denied
	}
	proof := &rendererProof{key: key, port: strconv.Itoa(port), used: map[string]time.Time{}}
	target, _ := url.Parse(localhttp.BaseURL)
	proxy := &httputil.ReverseProxy{
		Transport: localhttp.NewScenarioBrowserTransport(desktopDeviceControl + "@" + s.deviceControlVariant()),
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Header.Del(rendererProofHeader)
			request.Out.Header.Del("Cookie")
			request.Out.Header.Set("X-Vrooli-Experience-Opt-Out", "true")
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Set("Cache-Control", "no-store")
			response.Header.Del("Set-Cookie")
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		profile := s.activeDesktopProfile()
		if profile == nil || profile.Mode != "personal_local" || !proof.accepts(r, time.Now()) {
			denied(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
