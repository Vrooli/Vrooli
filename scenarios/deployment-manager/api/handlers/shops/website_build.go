package shops

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/vrooli/api-core/discovery"
)

// Read only the local lifecycle's published LPBS ports. Website addresses,
// headers and user-supplied paths never enter the loopback client. The running
// build may include uncommitted changes or predate the current Git checkout.
func localWebsiteBuild(ctx context.Context, port func(context.Context, string, string) (int, error)) string {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	transport := &http.Transport{DisableKeepAlives: true}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	probe := func(key, service string) string {
		const app = "landing-page-business-suite"
		p, err := port(ctx, app, key)
		if err != nil || p < 1 || p > 65535 {
			return ""
		}
		health := readHealth(ctx, client, "http://127.0.0.1:"+strconv.Itoa(p)+"/health", app+"-"+service)
		if !health.Ready {
			return ""
		}
		return health.Build
	}
	ui := probe("UI_PORT", "ui")
	if ui == "" || ui != probe("API_PORT", "api") {
		return ""
	}
	return ui
}

func inspectPublicAndLocal(ctx context.Context, client *http.Client, domain string) publicWebsite {
	local := make(chan string, 1)
	go func() { local <- localWebsiteBuild(ctx, discovery.ResolveScenarioPort) }()
	site := inspectWebsite(ctx, client, domain)
	if site.Build != "" {
		select {
		case site.LocalBuild = <-local:
		case <-ctx.Done():
		}
	}
	return site
}
