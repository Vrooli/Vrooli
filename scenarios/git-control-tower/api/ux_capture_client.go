package main

import (
	"context"
	"time"

	"github.com/vrooli/api-core/browsercapture"
)

// BrowserAutomationClient resolves the configured scenario variant over
// Device Control's owner socket on each request.
type BrowserAutomationClient struct{ capture browsercapture.Client }

func NewBrowserAutomationClient(timeout time.Duration) *BrowserAutomationClient {
	return &BrowserAutomationClient{capture: browsercapture.Owner(timeout)}
}

func (c *BrowserAutomationClient) CaptureScenarioBundle(ctx context.Context, scenario, route string, preset CapturePreset, waitSelector string) ([]byte, error) {
	return c.capture.ScenarioPixels(ctx, browsercapture.ScenarioRequest{
		Scenario: scenario, Route: route, Width: preset.Width, Height: preset.Height, Theme: preset.Theme,
		WaitSelector: waitSelector, WaitHiddenSelector: ".animate-spin", FullPagePixels: true,
	})
}
