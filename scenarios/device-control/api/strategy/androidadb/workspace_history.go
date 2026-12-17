package androidadb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ErrWorkspaceCaptureWithheld means Android could not establish a supported
// unprotected surface for durable history. Live observation is separate.
var ErrWorkspaceCaptureWithheld = errors.New("Android history capture was withheld")

var (
	historyFocusedWindow   = regexp.MustCompile(`(?m)^[\t ]*mCurrentFocus=Window\{([0-9a-f]+) u([0-9]+) ([A-Za-z0-9_.$]+/[A-Za-z0-9_.$]+)\}[\t ]*$`)
	historyWindowHeader    = regexp.MustCompile(`(?m)^[\t ]*Window #[0-9]+ Window\{([0-9a-f]+) u([0-9]+) ([^\n]+)\}:[\t ]*$`)
	historyAnyWindow       = regexp.MustCompile(`(?m)^[\t ]*Window #[^\n]*$`)
	historyWindowSection   = regexp.MustCompile(`(?m)^WINDOW MANAGER WINDOWS \(dumpsys window windows\)[\t ]*$`)
	historyFocusedApp      = regexp.MustCompile(`(?m)^[\t ]*mFocusedApp=([^\n]*)$`)
	historyActivityRecord  = regexp.MustCompile(`^ActivityRecord\{[0-9a-f]+ u([0-9]+) ([A-Za-z0-9_.$]+/[A-Za-z0-9_.$]+) t[0-9]+\}$`)
	historyLegacyAppToken  = regexp.MustCompile(`^AppWindowToken\{[0-9a-f]+ token=(Token\{[0-9a-f]+ (ActivityRecord\{[^{}]+\})\})\}$`)
	historyVisibleWindow   = regexp.MustCompile(`(?m)^\s*isVisible=(true|false)\b`)
	historyProtectedWindow = regexp.MustCompile(`\b(?:FLAG_SECURE|SECURE|FLAG_SENSITIVE_CONTENT|SENSITIVE_CONTENT)\b`)
	historyInputVisible    = regexp.MustCompile(`(?i)type=ime[^\n]*?visible=true\b`)
	historyFixedFrames     = regexp.MustCompile(`(?i)type=(statusBars|navigationBars)[^\n]*?frame=\[(-?\d+),\s*(-?\d+)\]\[(-?\d+),\s*(-?\d+)\][^\n]*?visible=(true|false)`)
	historyModernBars      = regexp.MustCompile(`(?i)\btype=(?:statusBars|navigationBars)\b`)
	historyOnScreen        = regexp.MustCompile(`(?m)^\s*isOnScreen=(true|false)\b`)
	historyWindowType      = regexp.MustCompile(`(?m)^[\t ]*mAttrs=\{[^\n]*\bty=([A-Z_]+)(?:[\t ]|\}|$)`)
	historyDisplay         = regexp.MustCompile(`(?m)^[\t ]*mDisplayId=([0-9]+)\b`)
	historyBarFrame        = regexp.MustCompile(`(?m)^\s*Frames:[^\n]*?\sframe=\[(-?\d+),\s*(-?\d+)\]\[(-?\d+),\s*(-?\d+)\]`)
	historyDreamOrBouncer  = regexp.MustCompile(`(?m)\b(?:mShowingDream|mDreamingLockscreen|mShowingBouncer|mInputShown)=true\b`)
	historyLegacyFrame     = regexp.MustCompile(`(?m)^[\t ]*mFrame=\[(-?\d+),[\t ]*(-?\d+)\]\[(-?\d+),[\t ]*(-?\d+)\][\t ]+last=`)
	historyLegacyDisplay   = regexp.MustCompile(`(?m)^[\t ]*Display: mDisplayId=0[\t ]*\n[\t ]*init=[^\n]*\bcur=([0-9]+)x([0-9]+)[\t ]+app=`)
	historyLegacyDisplayID = regexp.MustCompile(`(?m)^[\t ]*Display: mDisplayId=`)
	historyLegacyOwner     = regexp.MustCompile(`(?m)^[\t ]*mOwnerUid=[0-9]+[\t ]+mShowToOwnerOnly=(?:true|false)[\t ]+package=([^\s]+)[\t ]+appop=`)
	historyLegacyKeyguard  = regexp.MustCompile(`\bisStatusBarKeyguard=([^\s]+)`)
	historyLegacyUnstable  = regexp.MustCompile(`\b(?:showing|bouncerShowing|mKeyguardGoingAway|mKeyguardOccluded|mDisplayFrozen|mAnimatingExit|mRemoveOnExit|mDestroying|mRemoved|mAppFreezing|mOrientationChanging)=true\b|\bmPendingDestroySurface=`)
	historyLegacyAppMotion = regexp.MustCompile(`(?m)^[\t ]*mAppTransitionState=([^\n]*)$`)
	historyLegacyRotation  = regexp.MustCompile(`\bseamlesslyRotate: pending=([^\s]+)`)
	historyLegacyVisible   = regexp.MustCompile(`(?m)^[\t ]*mViewVisibility=0x0[\t ]+mHaveFrame=true\b`)
	historyLegacySurface   = regexp.MustCompile(`(?m)^[\t ]*mHasSurface=(true|false)\b`)
	historyLegacyShown     = regexp.MustCompile(`(?m)^[\t ]*Surface: shown=([^\s]+)`)
	historyLegacyBarInsets = regexp.MustCompile(`(?m)^[\t ]*surface=(\[[^\n]+\])[\t ]*$`)
	historyLegacyBarScale  = regexp.MustCompile(`\b(?:mHScale|mVScale|mGlobalScale)=`)
	historyAlertList       = regexp.MustCompile(`(?m)^[\t ]*Hiding System Alert Windows:[\t ]*$`)
	historyAlertWindow     = regexp.MustCompile(`(?m)^[\t ]*#[0-9]+ Window\{([0-9a-f]+) u([0-9]+) ([A-Za-z0-9_.$]+/[A-Za-z0-9_.$]+)\}:[\t ]*$`)
	historyAnyAlertWindow  = regexp.MustCompile(`(?m)^[\t ]*#[^\n]*$`)
	historyLegacyWallpaper = regexp.MustCompile(`\bmWallpaperVisible=(true|false)\b`)
)

type historySurface struct {
	window, user, component string
	bars                    [2]image.Rectangle
	display                 image.Rectangle
}

// CaptureWorkspaceHistory is deliberately narrower than ObserveBounded.
// Android screencap keeps the platform secure-layer policy in force. Before
// and after capturing it also requires matched evidence of the same supported
// foreground surface and absence of lock screen, keyboard or other overlays.
func (a *Adapter) CaptureWorkspaceHistory(ctx context.Context, byteLimit, pixelLimit int) (strategy.Frame, error) {
	check := func() (historySurface, bool) {
		window, err := a.readWindowDump(ctx, "-a")
		if err != nil {
			return historySurface{}, false
		}
		return workspaceHistorySurface(window)
	}
	before, ok := check()
	if !ok {
		return strategy.Frame{}, ErrWorkspaceCaptureWithheld
	}
	frame, err := a.ObserveBounded(ctx, byteLimit, pixelLimit)
	if err != nil {
		return strategy.Frame{}, err
	}
	after, ok := check()
	if !ok || after != before || !displayFrameVisible(frame.Bytes) {
		return strategy.Frame{}, ErrWorkspaceCaptureWithheld
	}
	// Re-encode after masking platform status/navigation pixels. This also
	// removes any payload attached to the source image or its metadata.
	decoded, _, err := image.Decode(bytes.NewReader(frame.Bytes))
	if err != nil {
		return strategy.Frame{}, err
	}
	bounds := decoded.Bounds()
	if !before.display.Empty() && bounds != before.display {
		return strategy.Frame{}, ErrWorkspaceCaptureWithheld
	}
	safe := image.NewRGBA(bounds)
	draw.Draw(safe, bounds, decoded, bounds.Min, draw.Src)
	for _, bar := range before.bars {
		if !bar.In(bounds) {
			return strategy.Frame{}, ErrWorkspaceCaptureWithheld
		}
		draw.Draw(safe, bar, image.Black, image.Point{}, draw.Src)
	}
	var result bytes.Buffer
	if err := png.Encode(&result, safe); err != nil {
		return strategy.Frame{}, err
	}
	if result.Len() > byteLimit {
		return strategy.Frame{}, errors.New("Android history frame exceeds the capture limit")
	}
	frame.Bytes, frame.MediaType = result.Bytes(), "image/png"
	return frame, nil
}

func workspaceHistorySurface(dump string) (historySurface, bool) {
	focus := historyFocusedWindow.FindAllStringSubmatch(dump, -1)
	if len(focus) != 1 || lockState(dump) != "unlocked" || historyInputVisible.MatchString(dump) || historyDreamOrBouncer.MatchString(dump) {
		return historySurface{}, false
	}
	surface := historySurface{window: focus[0][1], user: focus[0][2], component: canonicalHome(focus[0][3])}
	modern := historyModernBars.MatchString(dump)
	app := historyFocusedApp.FindAllStringSubmatch(dump, -1)
	if len(app) == 0 || len(app) > 2 || (modern && len(app) != 1) {
		return historySurface{}, false
	}
	record := strings.TrimSpace(app[0][1])
	if !modern {
		legacy := historyLegacyAppToken.FindStringSubmatch(record)
		display := historyLegacyDisplay.FindStringSubmatch(dump)
		if len(legacy) != 3 || len(display) != 3 || len(historyLegacyDisplayID.FindAllStringIndex(dump, -1)) != 1 || !legacyHistoryStable(dump) {
			return historySurface{}, false
		}
		// Android 10 can print the focused app again under Input Monitor.
		// Treat that record as corroboration only when the nested token matches exactly.
		if len(app) == 2 && strings.TrimSpace(app[1][1]) != legacy[1] {
			return historySurface{}, false
		}
		record = legacy[2]
		surface.display = historyRectangle([]string{"0", "0", display[1], display[2]})
		if surface.display.Empty() {
			return historySurface{}, false
		}
	}
	activity := historyActivityRecord.FindStringSubmatch(record)
	if len(activity) != 3 || activity[1] != surface.user || canonicalHome(activity[2]) != surface.component {
		return historySurface{}, false
	}
	// Restrict automatic retention to known Android system surfaces. Unknown
	// OEM screens, account pages, Wi-Fi detail/QR, and app data stay ephemeral.
	switch surface.component {
	case "com.android.settings/com.android.settings.homepage.SettingsHomepageActivity",
		"com.android.settings/com.android.settings.Settings",
		"com.android.settings/com.android.settings.Settings$NetworkDashboardActivity",
		"com.android.settings/com.android.settings.Settings$DisplaySettingsActivity",
		"com.android.settings/com.android.settings.Settings$SystemDashboardActivity":
	default:
		return historySurface{}, false
	}

	seenBar := [2]bool{}
	for _, match := range historyFixedFrames.FindAllStringSubmatch(dump, -1) {
		if match[6] != "true" {
			continue
		}
		index := 0
		if strings.EqualFold(match[1], "navigationBars") {
			index = 1
		}
		bar := historyRectangle(match[2:6])
		if bar.Empty() || (seenBar[index] && surface.bars[index] != bar) {
			return historySurface{}, false
		}
		surface.bars[index], seenBar[index] = bar, true
	}
	if modern && (!seenBar[0] || !seenBar[1]) {
		return historySurface{}, false
	}

	// Android also numbers animator records as windows. Only the windows
	// section reports the visibility and attributes needed by this policy.
	sections := historyWindowSection.FindAllStringIndex(dump, -1)
	if len(sections) != 1 {
		return historySurface{}, false
	}
	windowDetails, _, _ := strings.Cut(dump[sections[0][1]:], "\nWINDOW MANAGER ")
	alertLists := historyAlertList.FindAllStringIndex(windowDetails, -1)
	if len(alertLists) > 1 {
		return historySurface{}, false
	}
	if len(alertLists) == 1 {
		// This list repeats the Settings window requesting that system alerts be
		// hidden. Require the exact focused window and treat any other entry or
		// numbered window after the list marker as an ambiguous layout.
		auxiliary := windowDetails[alertLists[0][1]:]
		alert := historyAlertWindow.FindAllStringSubmatch(auxiliary, -1)
		if len(alert) != 1 || len(historyAnyAlertWindow.FindAllStringIndex(auxiliary, -1)) != 1 ||
			historyAnyWindow.MatchString(auxiliary) || historyProtectedWindow.MatchString(auxiliary) ||
			alert[0][1] != surface.window || alert[0][2] != surface.user || canonicalHome(alert[0][3]) != surface.component {
			return historySurface{}, false
		}
		windowDetails = windowDetails[:alertLists[0][0]]
	}
	windows := historyWindowHeader.FindAllStringSubmatchIndex(windowDetails, -1)
	if len(windows) != len(historyAnyWindow.FindAllStringIndex(windowDetails, -1)) {
		return historySurface{}, false
	}
	seenFocus := false
	for i, indices := range windows {
		end := len(windowDetails)
		if i+1 < len(windows) {
			end = windows[i+1][0]
		}
		details := windowDetails[indices[1]:end]
		visible := historyVisibleWindow.FindAllStringSubmatch(details, -1)
		onScreen := historyOnScreen.FindAllStringSubmatch(details, -1)
		if len(visible) != 1 || len(onScreen) != 1 {
			return historySurface{}, false
		}
		isVisible := visible[0][1] == "true"
		if visible[0][1] != onScreen[0][1] && (modern || isVisible || !legacyHistoryHiddenWallpaper(details)) {
			return historySurface{}, false
		}
		if !modern && !legacyHistoryVisibility(details, isVisible) {
			return historySurface{}, false
		}
		if !isVisible {
			continue
		}
		display := historyDisplay.FindAllStringSubmatch(details, -1)
		if len(display) != 1 || display[0][1] != "0" || historyProtectedWindow.MatchString(details) {
			return historySurface{}, false
		}
		user := windowDetails[indices[4]:indices[5]]
		title := windowDetails[indices[6]:indices[7]]
		if windowDetails[indices[2]:indices[3]] == surface.window {
			if seenFocus || user != surface.user || canonicalHome(title) != surface.component {
				return historySurface{}, false
			}
			if !modern {
				kind := historyWindowType.FindAllStringSubmatch(details, -1)
				owner := historyLegacyOwner.FindAllStringSubmatch(details, -1)
				if len(kind) != 1 || kind[0][1] != "BASE_APPLICATION" || len(owner) != 1 || owner[0][1] != "com.android.settings" {
					return historySurface{}, false
				}
			}
			seenFocus = true
			continue
		}
		barType := historyWindowType.FindAllStringSubmatch(details, -1)
		if len(barType) != 1 {
			return historySurface{}, false
		}
		index := 0
		switch barType[0][1] {
		case "STATUS_BAR":
		case "NAVIGATION_BAR":
			index = 1
		default:
			return historySurface{}, false
		}
		framePattern := historyBarFrame
		if !modern {
			framePattern = historyLegacyFrame
			owners := historyLegacyOwner.FindAllStringSubmatch(details, -1)
			insets := historyLegacyBarInsets.FindAllStringSubmatch(details, -1)
			expectedTitle := (index == 0 && title == "StatusBar") || (index == 1 && (title == "NavigationBar" || title == "NavigationBar0"))
			if seenBar[index] || !expectedTitle || len(owners) != 1 || owners[0][1] != "com.android.systemui" ||
				len(insets) != 1 || insets[0][1] != "[0,0][0,0]" || historyLegacyBarScale.MatchString(details) {
				return historySurface{}, false
			}
		}
		barFrame := framePattern.FindAllStringSubmatch(details, -1)
		if len(barFrame) != 1 {
			return historySurface{}, false
		}
		frame := historyRectangle(barFrame[0][1:])
		if frame.Empty() {
			return historySurface{}, false
		}
		if !modern {
			surface.bars[index], seenBar[index] = frame, true
		} else if !frame.In(surface.bars[index]) {
			return historySurface{}, false
		}
	}
	if !modern && (!seenBar[0] || !seenBar[1] || !legacyHistoryBarsFit(surface)) {
		return historySurface{}, false
	}
	return surface, seenFocus
}

func legacyHistoryHiddenWallpaper(details string) bool {
	windowType := historyWindowType.FindAllStringSubmatch(details, -1)
	wallpaper := historyLegacyWallpaper.FindAllStringSubmatch(details, -1)
	shown := historyLegacyShown.FindAllStringSubmatch(details, -1)
	return len(windowType) == 1 && windowType[0][1] == "WALLPAPER" &&
		len(wallpaper) == 1 && wallpaper[0][1] == "false" && len(shown) == 1 && shown[0][1] == "false"
}

func legacyHistoryStable(dump string) bool {
	keyguard := historyLegacyKeyguard.FindAllStringSubmatch(dump, -1)
	if len(keyguard) != 1 || keyguard[0][1] != "false" || historyLegacyUnstable.MatchString(dump) {
		return false
	}
	for _, match := range historyLegacyAppMotion.FindAllStringSubmatch(dump, -1) {
		if match[1] != "APP_STATE_IDLE" {
			return false
		}
	}
	for _, match := range historyLegacyRotation.FindAllStringSubmatch(dump, -1) {
		if match[1] != "null" {
			return false
		}
	}
	return true
}

// Android 10 reports both WindowManager visibility and the backing surface
// state. A stale visible buffer or a contradictory dump withholds history.
func legacyHistoryVisibility(details string, visible bool) bool {
	hasSurface := historyLegacySurface.FindAllStringSubmatch(details, -1)
	shown := historyLegacyShown.FindAllStringSubmatch(details, -1)
	if len(hasSurface) != 1 || len(shown) > 1 {
		return false
	}
	if visible {
		return hasSurface[0][1] == "true" && len(shown) == 1 && shown[0][1] == "true" && historyLegacyVisible.MatchString(details)
	}
	return (len(shown) == 1 && shown[0][1] == "false") || (len(shown) == 0 && hasSurface[0][1] == "false")
}

func legacyHistoryBarsFit(surface historySurface) bool {
	status, navigation := surface.bars[0], surface.bars[1]
	display := surface.display
	if !status.In(display) || !navigation.In(display) || status.Overlaps(navigation) ||
		status.Min != display.Min || status.Max.X != display.Max.X || status.Dy() > display.Dy()/4 {
		return false
	}
	// The status bar may expand into the notification shade. Accept only
	// edge chrome with a remaining app area, including side navigation.
	if navigation.Max.Y != display.Max.Y {
		return false
	}
	if navigation.Min.X == display.Min.X && navigation.Max.X == display.Max.X {
		return navigation.Dy() <= display.Dy()/4
	}
	return navigation.Min.Y == status.Max.Y && navigation.Dx() <= display.Dx()/4 &&
		(navigation.Min.X == display.Min.X || navigation.Max.X == display.Max.X)
}

func historyRectangle(coordinates []string) image.Rectangle {
	var points [4]int
	for i, coordinate := range coordinates {
		parsed, err := strconv.Atoi(coordinate)
		if err != nil || parsed < 0 {
			return image.Rectangle{}
		}
		points[i] = parsed
	}
	return image.Rectangle{Min: image.Pt(points[0], points[1]), Max: image.Pt(points[2], points[3])}
}
