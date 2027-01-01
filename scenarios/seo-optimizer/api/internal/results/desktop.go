package results

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// DesktopStatus only inspects installation metadata. The reviewed connector
// owns the Google session. Trace never opens a credential file or logs an RPC.
func DesktopStatus() string {
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		return "unavailable"
	}
	local, err := mcpcatalog.Load(path)
	if err != nil {
		return "unavailable"
	}
	builtins, err := mcpcatalog.Load("")
	if err != nil {
		return "unavailable"
	}
	s, ok := local.Lookup("gsc")
	expected, found := builtins.Lookup("gsc")
	if !ok || !found || !reflect.DeepEqual(s, expected) || !s.Enabled || !s.ReadOnly || s.Env["GSC_ENABLE_WRITES"] != "0" || s.Command != "uvx" || !slices.Equal(s.Args, []string{desktopPackage}) {
		return "unavailable"
	}
	entry := (mcpcatalog.Catalog{Servers: []mcpcatalog.Server{s}}).Status(exec.LookPath)[0]
	if entry.Availability != "launcher_available" {
		return "unavailable"
	}
	return entry.AuthState
}

const desktopPackage = "open-gsc-mcp==1.4.0"

func Properties(base string) []string {
	site, err := url.Parse(base)
	if err != nil || site.Hostname() == "" || site.User != nil || site.Scheme != "https" && site.Scheme != "http" {
		return nil
	}
	return []string{site.Scheme + "://" + site.Host + "/", "sc-domain:" + site.Hostname()}
}

var desktopFailure = errors.New("Search Console could not verify this reading. Run the desktop connection check or import a CSV")

// Each explicit read gets one isolated, time-limited connector process.
// No browser-controlled value becomes an argument, path or environment value.
func DesktopCollect(ctx context.Context, base, property string, now time.Time) (Report, error) {
	if !slices.Contains(Properties(base), property) || DesktopStatus() != "credential_present_unverified" {
		return Report{}, desktopFailure
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "uvx", desktopPackage)
	cmd.Env = []string{"GSC_ENABLE_WRITES=0", "UV_OFFLINE=1"}
	for _, k := range []string{"PATH", "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "GSC_SERVICE_ACCOUNT_FILE", "GSC_TOKEN_FILE"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return Report{}, desktopFailure
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Report{}, desktopFailure
	}
	if cmd.Start() != nil {
		return Report{}, desktopFailure
	}
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	return desktopRead(in, out, base, property, now)
}

func desktopRead(in io.Writer, out io.Reader, base, property string, now time.Time) (Report, error) {
	if !slices.Contains(Properties(base), property) {
		return Report{}, desktopFailure
	}
	query, err := newQuery(base, now)
	if err != nil {
		return Report{}, err
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 65536), 12<<20)
	send := json.NewEncoder(in)
	rpc := func(id int, method string, params any) json.RawMessage {
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id != 0 {
			msg["id"] = id
		}
		if send.Encode(msg) != nil || id == 0 {
			return nil
		}
		for scanner.Scan() {
			var response struct {
				ID     *int
				Method string
				Result json.RawMessage
			}
			if json.Unmarshal(scanner.Bytes(), &response) != nil {
				return nil
			}
			if response.ID == nil && response.Method != "" {
				continue
			}
			if response.ID == nil || *response.ID != id {
				return nil
			}
			return response.Result
		}
		return nil
	}
	var hello struct {
		Protocol string `json:"protocolVersion"`
	}
	if json.Unmarshal(rpc(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]string{"name": "seo-optimizer", "version": "1"}, "capabilities": map[string]any{}}), &hello) != nil || hello.Protocol != "2025-06-18" {
		return Report{}, desktopFailure
	}
	rpc(0, "notifications/initialized", map[string]any{})
	call := func(id int, name string, args any) json.RawMessage {
		var result struct {
			IsError    bool
			Structured json.RawMessage `json:"structuredContent"`
		}
		if json.Unmarshal(rpc(id, "tools/call", map[string]any{"name": name, "arguments": args}), &result) != nil || result.IsError {
			return nil
		}
		return result.Structured
	}
	// The adapter resolves an unknown URL to a broader property. Require an
	// exact entry in this session's property cache before querying analytics.
	var list struct {
		Sites []struct {
			URL        string `json:"site_url"`
			Permission string `json:"permission_level"`
		}
	}
	if json.Unmarshal(call(2, "list_sites", map[string]any{}), &list) != nil {
		return Report{}, desktopFailure
	}
	matched := false
	for _, s := range list.Sites {
		if s.URL == property && slices.Contains([]string{"siteOwner", "siteFullUser", "siteRestrictedUser"}, s.Permission) {
			matched = true
			break
		}
	}
	if !matched {
		return Report{}, errors.New("This Google account has no verified access to that exact property. Check the property in Search Console")
	}
	raw := call(3, "query_search_analytics", map[string]any{
		"site_url": property, "dimensions": []string{"date", "page"}, "filters": []any{query.filter},
		"start_date": query.start, "end_date": query.end, "search_type": "web", "data_state": "final", "row_limit": 10001,
	})
	var data struct {
		URL        string `json:"site_url"`
		Start      string `json:"start_date"`
		End        string `json:"end_date"`
		State      string `json:"data_state"`
		Search     string `json:"search_type"`
		Count      int    `json:"row_count"`
		Dimensions []string
		Rows       []struct {
			Date, Page          string
			Clicks, Impressions *int
		}
	}
	if json.Unmarshal(raw, &data) != nil || data.URL != property || data.Start != query.start || data.End != query.end || data.State != "final" || data.Search != "web" || data.Count != len(data.Rows) || !slices.Equal(data.Dimensions, []string{"date", "page"}) {
		return Report{}, desktopFailure
	}
	var rows []datedRow
	for _, r := range data.Rows {
		if r.Clicks == nil || r.Impressions == nil || r.Page == "" || r.Date < query.start || r.Date > query.end {
			return Report{}, desktopFailure
		}
		rows = append(rows, datedRow{Date: r.Date, Row: Row{Page: r.Page, Clicks: *r.Clicks, Impressions: *r.Impressions}})
	}
	return normalize(base, "Search Console · "+property, raw, rows, now)
}
