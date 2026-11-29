package androidadb

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const settingsHistoryWindowDump = `
WINDOW MANAGER ANIMATOR STATE (dumpsys window animator)
      Window #0: WindowStateAnimator{96b643e com.android.systemui.wallpapers.ImageWallpaper}
    isKeyguardShowing=false
    mShowingDream=false mDreamingLockscreen=false
    mCurrentFocus=Window{8618442 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}
    mFocusedApp=ActivityRecord{133862147 u0 com.android.settings/.homepage.SettingsHomepageActivity t6}
    InsetsSource id=a24c0000 type=statusBars frame=[0,0][320,24] visible=true flags= sideHint=TOP
    InsetsSource id=d2da0001 type=navigationBars frame=[0,616][320,640] visible=true flags= sideHint=BOTTOM
    InsetsSource id=3 type=ime frame=[0,0][0,0] visible=false flags= sideHint=NONE
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{9c0450d u0 ScreenDecorOverlayBottom}:
    mDisplayId=0
    isOnScreen=false
    isVisible=false
  Window #2 Window{b8fb296 u0 Taskbar}:
    mDisplayId=0
    mAttrs={(0,0)(fillx24) gr=BOTTOM CENTER_VERTICAL ty=NAVIGATION_BAR fmt=TRANSLUCENT}
    Frames: parent=[0,0][320,640] display=[0,0][320,640] frame=[0,616][320,640] last=[0,616][320,640]
    isOnScreen=true
    isVisible=true
  Window #4 Window{295a1a1 u0 StatusBar}:
    mDisplayId=0
    mAttrs={(0,0)(fillx24) gr=TOP CENTER_VERTICAL ty=STATUS_BAR fmt=TRANSLUCENT}
    Frames: parent=[0,0][320,640] display=[0,0][320,640] frame=[0,0][320,24] last=[0,0][320,24]
    isOnScreen=true
    isVisible=true
  Window #7 Window{8618442 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:
    mDisplayId=0 taskId=12
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION fmt=TRANSLUCENT}
    isOnScreen=true
    isVisible=true
  Window #8 Window{96b643e u0 ImageWallpaper}:
    mDisplayId=0
    mAttrs={(0,0)(576x640) ty=WALLPAPER fmt=RGBX_8888}
    isOnScreen=false
    isVisible=false

  Hiding System Alert Windows:
  #0 Window{8618442 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:
    mDisplayId=0 taskId=12
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION fmt=TRANSLUCENT}
    isOnScreen=true
    isVisible=true
`

// Synthetic Android 10 layout using the frame, focus, ownership and
// visibility grammar from WindowManager. The handset receipt is counts only.
const legacySettingsHistoryDump = `
WINDOW MANAGER POLICY STATE (dumpsys window policy)
    isStatusBarKeyguard=false
    mShowingDream=false mDreamingLockscreen=false
WINDOW MANAGER DISPLAY CONTENTS (dumpsys window displays)
  Display: mDisplayId=0
    init=320x640 160dpi cur=320x640 app=320x592 rng=320x320-640x640
  mCurrentFocus=Window{ab12 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}
  mFocusedApp=AppWindowToken{ab23 token=Token{ab34 ActivityRecord{ab45 u0 com.android.settings/.homepage.SettingsHomepageActivity t6}}}
  mAppTransitionState=APP_STATE_IDLE
WINDOW MANAGER WINDOWS (dumpsys window windows)
  Window #0 Window{cd12 u0 InputMethod}:
    mDisplayId=0
    mAttrs={(0,0)(fillxfill) ty=INPUT_METHOD
      fl=NOT_FOCUSABLE}
    mHasSurface=false isReadyForDisplay()=false
    isOnScreen=false
    isVisible=false
  Window #1 Window{cd23 u0 NavigationBar0}:
    mDisplayId=0
    mOwnerUid=10101 mShowToOwnerOnly=false package=com.android.systemui appop=NONE
    mAttrs={(0,0)(fillx24) ty=NAVIGATION_BAR
      fl=NOT_FOCUSABLE}
    mViewVisibility=0x0 mHaveFrame=true mObscured=false
    mHasSurface=true isReadyForDisplay()=true
    mFrame=[0,616][320,640] last=[0,616][320,640]
     surface=[0,0][0,0]
    WindowStateAnimator{de12 NavigationBar0}:
      Surface: shown=true layer=0 alpha=1.0
    isOnScreen=true
    isVisible=true
  Window #2 Window{cd34 u0 StatusBar}:
    mDisplayId=0
    mOwnerUid=10101 mShowToOwnerOnly=false package=com.android.systemui appop=NONE
    mAttrs={(0,0)(fillx24) ty=STATUS_BAR
      fl=NOT_FOCUSABLE}
    mViewVisibility=0x0 mHaveFrame=true mObscured=false
    mHasSurface=true isReadyForDisplay()=true
    mFrame=[0,0][320,24] last=[0,0][320,24]
     surface=[0,0][0,0]
    WindowStateAnimator{de23 StatusBar}:
      Surface: shown=true layer=0 alpha=1.0
    isOnScreen=true
    isVisible=true
  Window #3 Window{ab12 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:
    mDisplayId=0 stackId=12
    mOwnerUid=10102 mShowToOwnerOnly=true package=com.android.settings appop=NONE
    mAttrs={(0,0)(fillxfill) ty=BASE_APPLICATION
      fl=LAYOUT_IN_SCREEN}
    mViewVisibility=0x0 mHaveFrame=true mObscured=false
    mHasSurface=true isReadyForDisplay()=true
    mFrame=[0,0][320,640] last=[0,0][320,640]
     surface=[0,0][0,0]
    WindowStateAnimator{de34 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:
      Surface: shown=true layer=0 alpha=1.0
    isOnScreen=true
    isVisible=true
`

func TestLegacyWorkspaceHistoryRequiresProvableUnprotectedSurface(t *testing.T) {
	accepted, ok := workspaceHistorySurface(legacySettingsHistoryDump)
	require.True(t, ok)
	require.Equal(t, image.Rect(0, 0, 320, 640), accepted.display)
	require.Equal(t, [2]image.Rectangle{image.Rect(0, 0, 320, 24), image.Rect(0, 616, 320, 640)}, accepted.bars)
	for _, tc := range []struct {
		title, baseline, replacement string
	}{
		{"locked", "isStatusBarKeyguard=false", "isStatusBarKeyguard=true"},
		{"contradictory keyguard", "isStatusBarKeyguard=false", "isStatusBarKeyguard=false\n    showing=true"},
		{"unknown keyguard", "isStatusBarKeyguard=false", "unknownKeyguard=false"},
		{"unknown keyguard value", "isStatusBarKeyguard=false", "isStatusBarKeyguard=false-unknown"},
		{"mismatched app user", "ab45 u0", "ab45 u10"},
		{"mismatched focused window owner", "package=com.android.settings appop", "package=com.private.app appop"},
		{"unrecognized app token", "token=Token", "token=UnknownToken"},
		{"mixed inset layouts", "mAppTransitionState=APP_STATE_IDLE", "type=statusBars frame=[0,0][320,24] visible=false"},
		{"visible keyboard", "mHasSurface=false isReadyForDisplay()=false\n    isOnScreen=false\n    isVisible=false", "mViewVisibility=0x0 mHaveFrame=true\n    mHasSurface=true\n    Surface: shown=true\n    isOnScreen=true\n    isVisible=true"},
		{"hidden window with stale surface", "mHasSurface=false isReadyForDisplay()=false", "mHasSurface=false\n    Surface: shown=true"},
		{"transitioning window", "isOnScreen=false", "isOnScreen=true"},
		{"transient app transition", "APP_STATE_IDLE", "APP_STATE_RUNNING"},
		{"transient rotation", "APP_STATE_IDLE", "APP_STATE_IDLE\n    seamlesslyRotate: pending=rotation"},
		{"unknown surface", "Surface: shown=true", "Surface: unknown"},
		{"disputed window visibility", "isVisible=false", "isVisible=false\n    isVisible=true"},
		{"private activity", "com.android.settings.homepage.SettingsHomepageActivity", "com.android.settings.accounts.AccountDetailActivity"},
		{"secure activity", "fl=LAYOUT_IN_SCREEN", "fl=LAYOUT_IN_SCREEN SECURE"},
		{"unknown overlay", "ty=NAVIGATION_BAR", "ty=APPLICATION_OVERLAY"},
		{"untrusted system bar", "package=com.android.systemui appop", "package=com.private.app appop"},
		{"unknown system bar title", "u0 NavigationBar0}:", "u0 UnknownBar}:"},
		{"unpadded mask cannot cover bar surface", "surface=[0,0][0,0]", "surface=[0,0][10,0]"},
		{"scaled bar", "Surface: shown=true layer=0 alpha=1.0", "Surface: shown=true layer=0 alpha=1.0\n      mHScale=1.1"},
		{"duplicate type", "ty=NAVIGATION_BAR", "ty=STATUS_BAR"},
		{"unknown frame", "mFrame=[0,616][320,640]", "mFrame=unknown"},
		{"outside display", "mFrame=[0,616][320,640]", "mFrame=[0,616][321,640]"},
		{"expanded notification shade", "mFrame=[0,0][320,24]", "mFrame=[0,0][320,600]"},
		{"interior navigation frame", "mFrame=[0,616][320,640]", "mFrame=[0,610][320,639]"},
		{"secondary display", "mDisplayId=0 stackId=12", "mDisplayId=1 stackId=12"},
		{"second display topology", "Display: mDisplayId=0", "Display: mDisplayId=1\n  Display: mDisplayId=0"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			dump := strings.Replace(legacySettingsHistoryDump, tc.baseline, tc.replacement, 1)
			require.NotEqual(t, legacySettingsHistoryDump, dump)
			native := &scriptedRunner{responses: map[string][]byte{
				"adb -s fixture shell dumpsys window -a": []byte(dump),
			}}
			frame, err := NewWithRunner(native, "fixture").CaptureWorkspaceHistory(t.Context(), 1<<20, 320*640)
			require.ErrorIs(t, err, ErrWorkspaceCaptureWithheld)
			require.Empty(t, frame.Bytes)
			require.Equal(t, []string{"adb -s fixture shell dumpsys window -a"}, native.calls)
		})
	}
}

func TestLegacyWorkspaceHistoryChecksInputMonitorAndOverlaySuppression(t *testing.T) {
	const focus = "    mFocusedApp=Token{ab34 ActivityRecord{ab45 u0 com.android.settings/.homepage.SettingsHomepageActivity t6}}"
	const alert = "  #0 Window{ab12 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:"
	dump := strings.Replace(legacySettingsHistoryDump, "  mAppTransitionState=APP_STATE_IDLE", "  mAppTransitionState=APP_STATE_IDLE\n"+focus, 1) + `
  Window #4 Window{ef12 u0 Wallpaper}:
    mAttrs={(0,0)(fillxfill) ty=WALLPAPER}
    mHasSurface=true
    Surface: shown=false layer=0 alpha=1.0
    mWallpaperVisible=false
    isOnScreen=true
    isVisible=false

  Hiding System Alert Windows:
` + alert + `
    mHasSurface=true
    isOnScreen=true
    isVisible=true
`
	_, ok := workspaceHistorySurface(dump)
	require.True(t, ok)
	for _, tc := range []struct {
		name, before, after string
	}{
		{"disagreeing input monitor token", focus, strings.Replace(focus, "ab34", "ab99", 1)},
		{"extra focus record", focus, focus + "\n" + focus},
		{"disagreeing alert window", alert, strings.Replace(alert, "ab12", "ab99", 1)},
		{"extra alert window", alert, alert + "\n" + strings.Replace(alert, "#0", "#1", 1)},
		{"wallpaper visible to window manager", "mWallpaperVisible=false", "mWallpaperVisible=true"},
		{"wallpaper visible to compositor", "Surface: shown=false", "Surface: shown=true"},
		{"other window type with contradictory visibility", "ty=WALLPAPER", "ty=INPUT_METHOD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(dump, tc.before, tc.after, 1)
			require.NotEqual(t, dump, changed)
			_, ok := workspaceHistorySurface(changed)
			require.False(t, ok)
		})
	}
}

func TestWorkspaceHistoryRequiresProvableUnprotectedSurface(t *testing.T) {
	const alert = "  #0 Window{8618442 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}:"
	accepted, ok := workspaceHistorySurface(settingsHistoryWindowDump)
	require.True(t, ok)
	require.Equal(t, image.Rect(0, 616, 320, 640), accepted.bars[1])

	for _, tc := range []struct {
		title, baseline, replacement string
	}{
		{"locked", "isKeyguardShowing=false", "isKeyguardShowing=true"},
		{"unknown lock", "isKeyguardShowing=false", ""},
		{"conflicting active application", "u0 com.android.settings/.homepage.SettingsHomepageActivity t6", "u0 com.sensitive.app/.PayActivity t6"},
		{"unknown windows section", "WINDOW MANAGER WINDOWS", "WINDOW MANAGER UNKNOWN"},
		{"malformed window header", "Window #0 Window{9c0450d u0 ScreenDecorOverlayBottom}:", "Window #0 unrecognized window"},
		{"keyboard", "type=ime frame=[0,0][0,0] visible=false", "type=ime frame=[0,0][0,0] visible=true"},
		{"dream", "mShowingDream=false", "mShowingDream=true"},
		{"account screen", "com.android.settings.homepage.SettingsHomepageActivity", "com.android.settings.accounts.AccountDetailActivity"},
		{"unknown focus", "8618442 u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}", "abcdefg u0 com.android.settings/com.android.settings.homepage.SettingsHomepageActivity}"},
		{"secure application", "ty=BASE_APPLICATION fmt=TRANSLUCENT", "ty=BASE_APPLICATION fmt=TRANSLUCENT fl=SECURE"},
		{"unknown overlay", "ty=NAVIGATION_BAR", "ty=APPLICATION_OVERLAY"},
		{"unmatched alert requester", alert, strings.Replace(alert, "8618442", "abcdef", 1)},
		{"extra alert requester", alert, alert + "\n  #1 Window{abcdef u0 com.private/.Overlay}:"},
		{"numbered window after the auxiliary list", alert, alert + "\n  Window #9 Window{abcdef u0 com.private/.Overlay}:"},
		{"protected marker in the repeated report", alert, alert + "\n    mAttrs={ty=BASE_APPLICATION fl=SECURE}"},
		{"oversized taskbar", "frame=[0,616][320,640] last=", "frame=[0,600][320,640] last="},
		{"unknown frame", "frame=[0,616][320,640] last=", "last="},
		{"unknown visibility", "isVisible=false", "isVisibility=UNKNOWN"},
		{"fading overlay", "isOnScreen=false", "isOnScreen=true"},
		{"secondary display", "mDisplayId=0 taskId=12", "mDisplayId=1 taskId=12"},
		{"conflicting duplicate insets", "type=ime frame=[0,0][0,0] visible=false", "type=navigationBars frame=[0,609][320,640] visible=true"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			dump := strings.Replace(settingsHistoryWindowDump, tc.baseline, tc.replacement, 1)
			require.NotEqual(t, dump, settingsHistoryWindowDump)
			_, ok := workspaceHistorySurface(dump)
			require.False(t, ok)
		})
	}
}

type historyChangingWindowRunner struct {
	*scriptedRunner
	windowReads int
	after       string
}

func (r *historyChangingWindowRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if strings.Join(args, " ") == "-s fixture shell dumpsys window -a" {
		r.windowReads++
		if r.windowReads == 2 {
			return []byte(r.after), nil
		}
	}
	return r.scriptedRunner.Run(ctx, name, args...)
}

func TestWorkspaceHistoryMasksSystemChromeAndDiscardsAChangedWindow(t *testing.T) {
	ctx := t.Context()
	clear := color.RGBA{R: 0xab, G: 0xbc, B: 0xcd, A: 255}
	screen := image.NewRGBA(image.Rect(0, 0, 320, 640))
	draw.Draw(screen, screen.Bounds(), image.NewUniform(clear), image.Point{}, draw.Src)
	var buffer bytes.Buffer
	require.NoError(t, png.Encode(&buffer, screen))
	for _, tc := range []struct {
		name, dump, window string
	}{
		{"modern insets", settingsHistoryWindowDump, "8618442"},
		{"Android 10 frames", legacySettingsHistoryDump, "ab12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native := &scriptedRunner{responses: map[string][]byte{
				"adb -s fixture shell dumpsys window -a": []byte(tc.dump),
				"adb -s fixture exec-out screencap -p":   buffer.Bytes(),
			}}
			adapter := NewWithRunner(native, "fixture")
			frame, err := adapter.CaptureWorkspaceHistory(ctx, 1<<20, 320*640)
			require.NoError(t, err)
			require.Equal(t, "image/png", frame.MediaType)
			retained, err := png.Decode(bytes.NewReader(frame.Bytes))
			require.NoError(t, err)
			for _, p := range []image.Point{{X: 1, Y: 2}, {X: 1, Y: 630}} {
				require.Equal(t, color.RGBA{A: 255}, color.RGBAModel.Convert(retained.At(p.X, p.Y)))
			}
			require.Equal(t, clear, color.RGBAModel.Convert(retained.At(150, 250)))
			changed := &historyChangingWindowRunner{scriptedRunner: native, after: strings.ReplaceAll(tc.dump, tc.window, "aabbcc")}
			frame, err = NewWithRunner(changed, "fixture").CaptureWorkspaceHistory(ctx, 1<<20, 320*640)
			require.ErrorIs(t, err, ErrWorkspaceCaptureWithheld)
			require.Empty(t, frame.Bytes)
		})
	}
	// All masks still fit the larger image, but the display tuple proves
	// that these frame coordinates cannot safely describe those pixels.
	var oversized bytes.Buffer
	larger := image.NewRGBA(image.Rect(0, 0, 321, 640))
	draw.Draw(larger, larger.Bounds(), image.NewUniform(clear), image.Point{}, draw.Src)
	require.NoError(t, png.Encode(&oversized, larger))
	native := &scriptedRunner{responses: map[string][]byte{
		"adb -s fixture shell dumpsys window -a": []byte(legacySettingsHistoryDump),
		"adb -s fixture exec-out screencap -p":   oversized.Bytes(),
	}}
	frame, err := NewWithRunner(native, "fixture").CaptureWorkspaceHistory(ctx, 1<<20, 321*640)
	require.ErrorIs(t, err, ErrWorkspaceCaptureWithheld)
	require.Empty(t, frame.Bytes)
}
