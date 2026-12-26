package readiness

import (
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	clitest "github.com/vrooli/cli-core/cliapptest"
)

func TestStatusRendersCanonicalEndpointAndCandidateEvidence(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/readiness", r.URL.Path)
		_, _ = io.WriteString(w, `{"status":"ready","endpoint":"http://192.168.1.173:18767","port":18767,"endpoint_source":"configured","reachability_mode":"lan","local_api":true,"last_candidate":{"host":"mac","state":"FAILED","category":"control_plane_unreachable","source_ip":"192.168.1.176"},"pending_join":{"host":"win-laptop","endpoint":"192.168.1.177","state":"pending","source_ip":"192.168.1.177"}}`)
	}))
	var out bytes.Buffer
	err := status(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "http://192.168.1.173:18767")
	require.Contains(t, out.String(), "candidate source: 192.168.1.176")
	require.Contains(t, out.String(), "Pending machine join")
	require.Contains(t, out.String(), "readiness firewall-allow --candidate-ip 192.168.1.177 --confirm true")
}

func TestConfigureSendsOnlyEndpointAndMode(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPut, r.Method)
		require.Equal(t, "/api/v1/readiness/endpoint", r.URL.Path)
		_, _ = io.WriteString(w, `{}`)
	}))
	var out bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "endpoint"}, {Name: "reachability-mode"}}}
	err := configure(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"endpoint": "https://bridge.example.test", "reachability-mode": "manual"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Bridge advertised endpoint configured")
}

func TestFirewallAllowSendsExplicitConfirmation(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/readiness/firewall", r.URL.Path)
		_, _ = io.WriteString(w, `{"status":"changed","changed":true}`)
	}))
	var out bytes.Buffer
	schema := firewallArgs(true)
	err := firewallAction("allow", true)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"candidate-ip": "192.168.1.176", "confirm": "true"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Firewall allow: changed")
}

func TestJoinCommandUsesServerRenderedContract(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/readiness":
			_, _ = io.WriteString(w, `{"status":"ready","endpoint":"http://192.168.1.173:18767","port":18767,"endpoint_source":"configured","install_base_url":"https://raw.githubusercontent.com/Fork/Vrooli/main/install","reachability_mode":"lan","local_api":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/readiness/join-command":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"os":"windows","name":"win-box","profile":"minimal","install_base":""}`, string(body))
			_, _ = io.WriteString(w, `{"version":"v1","os":"windows","profile":"minimal","control_plane_url":"http://192.168.1.173:18767","install_base_url":"https://raw.githubusercontent.com/Fork/Vrooli/main/install","commands":{"unix":"UNIX-RENDERED-COMMAND","windows":"WINDOWS-RENDERED-COMMAND"}}`)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	var out bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "os", Default: "unix"},
		{Name: "name"},
		{Name: "profile", Default: "minimal"},
		{Name: "install-base"},
	}}
	err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"os": "windows", "name": "win-box", "profile": "minimal"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Run this on the new machine:")
	require.Contains(t, out.String(), "Setup profile: minimal")
	require.Contains(t, out.String(), "WINDOWS-RENDERED-COMMAND")
	require.NotContains(t, out.String(), "UNIX-RENDERED-COMMAND")
}

func TestJoinCommandSurfacesServerValidationErrors(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/readiness" {
			_, _ = io.WriteString(w, `{"status":"ready","endpoint":"http://192.168.1.173:18767","port":18767,"endpoint_source":"configured","reachability_mode":"lan","local_api":true}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"invalid_argument","message":"unknown setup profile \\"staging\\""}`)
	}))
	var out bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "os", Default: "unix"},
		{Name: "name"},
		{Name: "profile", Default: "minimal"},
		{Name: "install-base"},
	}}
	err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"os": "unix", "profile": "staging"}}))
	require.Error(t, err)
}
