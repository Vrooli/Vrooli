package workbench

import (
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"golang.org/x/text/language"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The reviewed request uses the same generated browser profile as execution
// and historical reports. Only anonymous test conditions are accepted here.
type browserEnvironment base.BrowserProfile

func (e *browserEnvironment) UnmarshalJSON(data []byte) error {
	return protojson.Unmarshal(data, (*base.BrowserProfile)(e))
}

func (e *browserEnvironment) MarshalJSON() ([]byte, error) {
	return protojson.Marshal((*base.BrowserProfile)(e))
}

var localeTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z][a-z]{3})?-[A-Z]{2}$`)

func validateTouchViewport(def *browser.WorkflowDefinitionV2, profile *base.BrowserProfile) error {
	settings := def.GetSettings()
	view := driver.Viewport{Width: int(settings.GetViewportWidth()), Height: int(settings.GetViewportHeight())}
	for _, fp := range []*base.FingerprintSettings{settings.GetBrowserProfile().GetFingerprint(), profile.GetFingerprint()} {
		if fp.GetViewportWidth() > 0 {
			view.Width = int(fp.GetViewportWidth())
		}
		if fp.GetViewportHeight() > 0 {
			view.Height = int(fp.GetViewportHeight())
		}
	}
	if !view.Phone() {
		for _, node := range def.GetNodes() {
			switch node.GetAction().GetGesture().GetGestureType() {
			case actions.GestureType_GESTURE_TYPE_DOUBLE_TAP, actions.GestureType_GESTURE_TYPE_LONG_PRESS:
				return invalid("Choose a phone screen size in Browser test conditions before replaying a long press or double tap.")
			}
		}
	}
	return nil
}

func (e *browserEnvironment) apply(def *browser.WorkflowDefinitionV2) (*base.BrowserProfile, error) {
	p := (*base.BrowserProfile)(e)
	if err := workflowservice.ValidateRunSimulation(def, p.GetSimulation()); err != nil {
		return nil, invalid(err.Error())
	}
	if p == nil {
		return nil, validateTouchViewport(def, nil)
	}
	allowed := &base.BrowserProfile{Simulation: p.Simulation, MotionPreference: p.MotionPreference}
	if p.MotionPreference != nil && p.GetMotionPreference() != "no-preference" && p.GetMotionPreference() != "reduce" {
		return nil, invalid("Choose normal or reduced motion.")
	}
	if fp := p.Fingerprint; fp != nil {
		allowed.Fingerprint = &base.FingerprintSettings{ViewportWidth: fp.ViewportWidth, ViewportHeight: fp.ViewportHeight,
			Locale: fp.Locale, TimezoneId: fp.TimezoneId, ColorScheme: fp.ColorScheme}
		if fp.ViewportWidth != nil || fp.ViewportHeight != nil {
			if fp.GetViewportWidth() < 320 || fp.GetViewportWidth() > 1920 || fp.GetViewportHeight() < 320 || fp.GetViewportHeight() > 1080 {
				return nil, invalid("Choose a viewport 320–1920 pixels wide and 320–1080 pixels tall.")
			}
			if def.Settings == nil {
				def.Settings = &browser.WorkflowSettingsV2{}
			}
			def.Settings.ViewportWidth, def.Settings.ViewportHeight = fp.ViewportWidth, fp.ViewportHeight
		}
		if fp.Locale != nil {
			if _, err := language.Parse(fp.GetLocale()); err != nil || !localeTag.MatchString(fp.GetLocale()) {
				return nil, invalid("Choose a browser language and region, such as en-US.")
			}
		}
		if fp.TimezoneId != nil {
			zone := fp.GetTimezoneId()
			if len(zone) > 64 || (zone != "UTC" && !strings.Contains(zone, "/")) {
				return nil, invalid("Choose an IANA time zone or UTC.")
			}
			if _, err := time.LoadLocation(zone); err != nil {
				return nil, invalid("Choose an IANA time zone or UTC.")
			}
		}
		if fp.ColorScheme != nil && fp.GetColorScheme() != "light" && fp.GetColorScheme() != "dark" {
			return nil, invalid("Choose light or dark appearance.")
		}
	}
	if !proto.Equal(p, allowed) || p.Simulation == nil {
		return nil, invalid("Use only display, language, time zone, motion, network and CPU settings for a fresh test run.")
	}
	return p, validateTouchViewport(def, p)
}
