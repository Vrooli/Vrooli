package readiness

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	clitest "github.com/vrooli/cli-core/cliapptest"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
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
	require.Contains(t, out.String(), "Historic candidate admission")
	require.NotContains(t, out.String(), "Latest candidate admission")
	require.Contains(t, out.String(), "Pending machine join")
	require.Contains(t, out.String(), "readiness firewall-inspect --candidate-ip <address> --candidate-origin machine")
	require.Contains(t, out.String(), "Inspecting does not grant access")
	require.NotContains(t, out.String(), "--confirm true")
	require.NotContains(t, out.String(), "firewall-allow 192.168.1.177")

	out.Reset()
	require.NoError(t, status(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, JSON: true})))
	var got struct {
		Status []string
		Host   readinessResponse
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &got))
	require.NotEmpty(t, got.Status)
	require.Equal(t, "ready", got.Host.Status)
	require.True(t, got.Host.LocalAPI)
	require.Equal(t, 18767, got.Host.Port)
	require.NotNil(t, got.Host.PendingJoin)
	require.Equal(t, "192.168.1.177", got.Host.PendingJoin.SourceIP)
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
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.JSONEq(t, `{"action":"allow","candidate_ip":"192.168.1.176","confirm":true}`, string(body))
		_, _ = io.WriteString(w, `{"status":"changed","changed":true}`)
	}))
	var out bytes.Buffer
	schema := firewallArgs(true)
	err := firewallAction("allow", true)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"candidate-ip": "192.168.1.176", "confirm": "true"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Firewall allow: changed")
	require.NotContains(t, out.String(), "candidate origin")
}

func TestFirewallForwardsMachineCandidateOriginForEveryAction(t *testing.T) {
	for _, tc := range []struct {
		action   string
		mutation bool
	}{
		{"inspect", false}, {"verify", false}, {"preview", false}, {"allow", true}, {"revoke", true},
	} {
		t.Run(tc.action, func(t *testing.T) {
			core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/api/v1/readiness/firewall", r.URL.Path)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				want := map[string]any{
					"action":           tc.action,
					"candidate_ip":     "192.168.1.50",
					"candidate_origin": "machine",
				}
				if tc.mutation {
					want["confirm"] = true
				}
				wantJSON, err := json.Marshal(want)
				require.NoError(t, err)
				require.JSONEq(t, string(wantJSON), string(body))
				_, _ = io.WriteString(w, `{"status":"ok","changed":false,"subject":{"candidate_ip":"192.168.1.50","port":18767}}`)
			}))
			flags := map[string]string{"candidate-ip": "192.168.1.50", "candidate-origin": "machine"}
			if tc.mutation {
				flags["confirm"] = "true"
			}
			for _, asJSON := range []bool{false, true} {
				var out bytes.Buffer
				err := firewallAction(tc.action, tc.mutation)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
					Core: core, Stdout: &out, JSON: asJSON, Schema: firewallArgs(tc.mutation), Flags: flags,
				}))
				require.NoError(t, err)
				if asJSON {
					var got struct {
						Action          string
						Candidate       string `json:"candidate_ip"`
						CandidateOrigin string `json:"candidate_origin"`
						Admission       firewallResult
					}
					require.NoError(t, json.Unmarshal(out.Bytes(), &got))
					require.Equal(t, tc.action, got.Action)
					require.Equal(t, "192.168.1.50", got.Candidate)
					require.Equal(t, "machine", got.CandidateOrigin)
					require.Equal(t, "192.168.1.50", got.Admission.Subject.CandidateIP)
					require.Equal(t, 18767, got.Admission.Subject.Port)
				} else {
					require.Contains(t, out.String(), "candidate origin: machine")
				}
			}
		})
	}
}

func TestFirewallDeniesUnknownCandidateOriginWithoutRequest(t *testing.T) {
	for _, tc := range []struct {
		action   string
		mutation bool
	}{
		{"inspect", false}, {"verify", false}, {"preview", false}, {"allow", true}, {"revoke", true},
	} {
		t.Run(tc.action, func(t *testing.T) {
			core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Fatalf("unexpected request for rejected candidate origin: %s %s", r.Method, r.URL.Path)
			}))
			flags := map[string]string{"candidate-ip": "192.168.1.50", "candidate-origin": "browser"}
			if tc.mutation {
				flags["confirm"] = "true"
			}
			var out bytes.Buffer
			err := firewallAction(tc.action, tc.mutation)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
				Core: core, Stdout: &out, Schema: firewallArgs(tc.mutation), Flags: flags,
			}))
			require.Error(t, err)
			require.Contains(t, err.Error(), "unsupported --candidate-origin")
			require.Empty(t, out.String())
		})
	}
}

func TestFirewallMutationStillRequiresExplicitConfirmation(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("unexpected request without confirmation: %s %s", r.Method, r.URL.Path)
	}))
	var out bytes.Buffer
	err := firewallAction("allow", true)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Core: core, Stdout: &out, Schema: firewallArgs(true),
		Flags: map[string]string{"candidate-ip": "192.168.1.50", "candidate-origin": "machine", "confirm": "yes"},
	}))
	require.Error(t, err)
	require.Contains(t, err.Error(), "--confirm true is required")
	require.Empty(t, out.String())
}

func TestJoinCommandUsesServerRenderedContract(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/readiness":
			_, _ = io.WriteString(w, `{"status":"ready","endpoint":"http://192.168.1.173:18767","port":18767,"endpoint_source":"configured","install_base_url":"https://raw.githubusercontent.com/Fork/Vrooli/main/install","reachability_mode":"lan","local_api":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/readiness/join-command":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"os":"windows","name":"win-box","profile":"minimal"}`, string(body))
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
		{Name: "install-base"}, {Name: "release-base"}, {Name: "limit"}, {Name: "release-version"},
	}}
	err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"os": "windows", "name": "win-box", "profile": "minimal"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Run this on the new machine:")
	require.Contains(t, out.String(), "Setup profile: minimal")
	require.Contains(t, out.String(), "WINDOWS-RENDERED-COMMAND")
	require.NotContains(t, out.String(), "UNIX-RENDERED-COMMAND")
}

func TestJoinCommandThreadsAControllerServedReleaseSource(t *testing.T) {
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/readiness":
			_, _ = io.WriteString(w, `{"status":"ready","endpoint":"http://192.168.1.173:18767","port":18767,"endpoint_source":"configured","install_base_url":"https://192.168.1.173:18767/install","release_base_url":"https://192.168.1.173:18767/releases","reachability_mode":"lan","local_api":true}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/readiness/join-command":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"os":"windows","name":"win-box","profile":"minimal","release_base":"https://192.168.1.173:18767/releases"}`, string(body))
			_, _ = io.WriteString(w, `{"version":"v1","os":"windows","profile":"minimal","control_plane_url":"http://192.168.1.173:18767","install_base_url":"https://192.168.1.173:18767/install","release_base_url":"https://192.168.1.173:18767/releases","commands":{"unix":"UNIX-RENDERED-COMMAND","windows":"WINDOWS-RENDERED-COMMAND"}}`)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	var out bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "os", Default: "unix"},
		{Name: "name"},
		{Name: "profile", Default: "minimal"},
		{Name: "install-base"}, {Name: "release-base"}, {Name: "limit"}, {Name: "release-version"},
	}}
	err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"os": "windows", "name": "win-box", "profile": "minimal", "release-base": "https://192.168.1.173:18767/releases"}}))
	require.NoError(t, err)
	require.Contains(t, out.String(), "Run this on the new machine:")
	require.Contains(t, out.String(), "WINDOWS-RENDERED-COMMAND")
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
		{Name: "install-base"}, {Name: "release-base"}, {Name: "limit"}, {Name: "release-version"},
	}}
	err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: schema, Flags: map[string]string{"os": "unix", "profile": "staging"}}))
	require.Error(t, err)
}

func TestFirewallReportsDistinguishBrokerCheckFromLaptopConnectivity(t *testing.T) {
	for _, tc := range []struct{ action, wire, want string }{
		{"verify", `{"status":"verified","evidence":{"available":true,"active":true,"rule_found":false,"managed":false}}`, "No matching allow rule"},
		{"inspect", `{"status":"verified","evidence":{"available":true,"active":false}}`, "inactive"},
		{"inspect", `{"status":"verified","evidence":{"available":true,"active":true,"rule_found":true,"managed":true}}`, "managed by Bridge"},
		{"inspect", `{"status":"verified"}`, "unknown"},
		{"preview", `{"status":"preview","subject":{"candidate_ip":"192.0.2.1","port":18767}}`, "192.0.2.1 to TCP port 18767"},
		{"verify", `{"status":"failed","code":"ufw_execution_failed"}`, "ufw_execution_failed"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/api/v1/readiness/firewall", r.URL.Path)
				_, _ = io.WriteString(w, tc.wire)
			}))
			for _, asJSON := range []bool{false, true} {
				var out bytes.Buffer
				err := firewallAction(tc.action, false)(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, JSON: asJSON, Schema: firewallArgs(false), Flags: map[string]string{"candidate-ip": "192.0.2.1"}}))
				require.NoError(t, err)
				require.Contains(t, out.String(), tc.want)
				if asJSON {
					var got struct {
						Result    []string
						Action    string
						Admission firewallResult
					}
					require.NoError(t, json.Unmarshal(out.Bytes(), &got))
					require.NotEmpty(t, got.Result)
					require.Equal(t, tc.action, got.Action)
					var want firewallResult
					require.NoError(t, json.Unmarshal([]byte(tc.wire), &want))
					require.Equal(t, want, got.Admission)
				}
				require.NotContains(t, out.String(), "retry onboarding after verified admission")
			}
		})
	}
}

func TestJoinCommandShowsOnlyTheVerifiedBoundedRequest(t *testing.T) {
	const endpoint = "https://studio.example.test"
	const base = "https://raw.githubusercontent.com/Fork/Vrooli/main/install"
	for _, tc := range []struct {
		name, version string
		stale         bool
	}{
		{"matching", "v1.2.3", false}, {"older server", "v1.2.3", true}, {"no release", "", false}, {"edge", "edge", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/readiness" {
					_ = json.NewEncoder(w).Encode(readinessResponse{Status: "ready", Endpoint: endpoint, InstallBaseURL: base})
					return
				}
				require.Equal(t, "/api/v1/readiness/join-command", r.URL.Path)
				require.Equal(t, "v1.2.3", tc.version)
				var request nodejoin.Request
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				require.Equal(t, nodejoin.Request{NodeName: "win-trial", Profile: "minimal", Limit: "look-only", ReleaseVersion: tc.version}, request)
				request.ControlPlaneURL, request.InstallBaseURL = endpoint, base
				resolved, err := nodejoin.Resolve(request)
				require.NoError(t, err)
				if tc.stale {
					resolved.Commands.Windows = "UNREVIEWED"
				}
				_ = json.NewEncoder(w).Encode(struct {
					nodejoin.Resolved
					OS string `json:"os"`
				}{resolved, "windows"})
			}))
			group, err := Register(core, nil)
			require.NoError(t, err)
			var out bytes.Buffer
			err = joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &out, Schema: group.Subcommands[1].Args, Flags: map[string]string{"os": "windows", "profile": "minimal", "name": "win-trial", "limit": "look-only", "release-version": tc.version}}))
			if tc.stale || tc.version != "v1.2.3" {
				require.Error(t, err)
				require.Empty(t, out.String())
				return
			}
			require.NoError(t, err)
			for _, want := range []string{"Local limit: look-only", "Release: v1.2.3", "/Fork/Vrooli/v1.2.3/install/bridge-node.ps1", "-Limit 'look-only' -NodeName 'win-trial'", "-Profile 'minimal' -Version 'v1.2.3'"} {
				require.Contains(t, out.String(), want)
			}
		})
	}
}

func TestJoinCommandJSONBindsPublicIdentityToReadyAddress(t *testing.T) {
	const addr = "http://192.168.1.20:18767"
	const key = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="
	for _, tc := range []struct {
		name, url, key string
		reject         bool
	}{
		{"bound", addr, key, false},
		{"older server", addr, "", false},
		{"mismatched endpoint", "http://192.0.2.2:18767", key, true},
		{"invalid key", addr, "abcd", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/readiness":
					_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready", "endpoint": addr})
				case "/api/v1/readiness/join-command":
					_ = json.NewEncoder(w).Encode(map[string]any{"version": "v1", "os": "windows", "profile": "minimal", "control_plane_url": tc.url, "control_plane_public_key": tc.key, "private_https": true, "commands": map[string]string{"windows": "example-join"}})
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			var out bytes.Buffer
			err := joinCommand(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, JSON: true, Stdout: &out, Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "os"}, {Name: "profile"}, {Name: "name"}, {Name: "install-base"}, {Name: "release-base"}, {Name: "limit"}, {Name: "release-version"}}}, Flags: map[string]string{"os": "windows", "profile": "minimal"}}))
			if tc.reject {
				require.Error(t, err)
				require.Empty(t, out.String())
				return
			}
			require.NoError(t, err)
			var got struct {
				Status        []string `json:"status"`
				Endpoint      string   `json:"control_plane_url"`
				Key           string   `json:"control_plane_public_key"`
				InvitationURL string   `json:"private_invitation_url"`
			}
			require.NoError(t, json.Unmarshal(out.Bytes(), &got))
			require.Equal(t, addr, got.Endpoint)
			require.Equal(t, tc.key, got.Key)
			if tc.key != "" {
				require.Equal(t, "https://192.168.1.20:18767", got.InvitationURL)
			} else {
				require.Empty(t, got.InvitationURL)
			}
			require.Contains(t, got.Status, "example-join")
		})
	}
}
