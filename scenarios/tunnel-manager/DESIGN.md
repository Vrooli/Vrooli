---
id: vrooli-default
version: 0.2.0
name: Tunnel Manager
description: Remote access for apps on this computer.
colors:
  primary: "#2459dd"
  secondary: "#0891b2"
  neutral: "#f8fafd"
  surface: "#ffffff"
  on-surface: "#152441"
  error: "#dc2626"
  success: "#16a34a"
  warning: "#d97706"
typography:
  body-md:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.5
    letterSpacing: 0em
  body-sm:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.45
    letterSpacing: 0em
  label-md:
    fontFamily: Inter
    fontSize: 14px
    fontWeight: "600"
    lineHeight: 1.25
    letterSpacing: 0em
  code-md:
    fontFamily: JetBrains Mono
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.5
    letterSpacing: 0em
rounded:
  sm: 0.625rem
  md: 1rem
  lg: 1rem
  full: 9999px
spacing:
  unit: 0.25rem
  touch: 44px
  sidebar: 15rem
  panel-gap: 1rem
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "#ffffff"
    typography: "{typography.label-md}"
    rounded: "{rounded.sm}"
    height: "{spacing.touch}"
    padding: 0 1rem
  button-primary-loading:
    backgroundColor: "{colors.primary}"
    textColor: "#ffffff"
    typography: "{typography.label-md}"
    rounded: "{rounded.sm}"
    height: "{spacing.touch}"
    padding: 0 1rem
  button-disabled:
    backgroundColor: "#dfe5ef"
    textColor: "#596983"
    typography: "{typography.label-md}"
    rounded: "{rounded.sm}"
    height: "{spacing.touch}"
    padding: 0 1rem
  input-error:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-surface}"
    typography: "{typography.body-md}"
    rounded: "{rounded.sm}"
    padding: 0.75rem
  alert-error:
    backgroundColor: "#fef2f2"
    textColor: "{colors.error}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.md}"
    padding: 1rem
  toast-success:
    backgroundColor: "#ecfdf5"
    textColor: "{colors.success}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.md}"
    padding: 0.75rem
  empty-state:
    backgroundColor: "#f1f5f9"
    textColor: "#596983"
    typography: "{typography.body-md}"
    rounded: "{rounded.md}"
    padding: 1.5rem
  skeleton:
    backgroundColor: "#e2e8f0"
    rounded: "{rounded.sm}"
    height: 1rem
  inline-progress:
    backgroundColor: "#dbeafe"
    textColor: "{colors.primary}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.full}"
    padding: 0.25rem 0.625rem
  retry-action:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    typography: "{typography.label-md}"
    rounded: "{rounded.sm}"
    height: "{spacing.touch}"
    padding: 0 0.75rem
tokens:
  color:
    background: "#f8fafd"
    shell: "#020617"
    surface: "#ffffff"
    surfaceMuted: "#f1f5f9"
    surfaceRaised: "#ffffff"
    foreground: "#152441"
    mutedForeground: "#596983"
    border: "#dfe5ef"
    primary: "#2459dd"
    primaryForeground: "#ffffff"
    accent: "#0891b2"
    success: "#16a34a"
    danger: "#dc2626"
    warning: "#d97706"
    info: "#0284c7"
    darkBackground: "#020617"
    darkSurface: "#152441"
    darkSurfaceMuted: "#1e293b"
    darkForeground: "#f8fafd"
    darkMutedForeground: "#94a3b8"
    darkBorder: "#334155"
  radius:
    control: "0.625rem"
    panel: "1rem"
    sheet: "1rem"
    pill: "9999px"
  typography:
    fontFamily: "Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif"
    monoFamily: "JetBrains Mono, Fira Code, SF Mono, Consolas, Liberation Mono, Menlo, monospace"
    baseSize: "14px"
    lineHeight: "1.5"
  spacing:
    unit: "0.25rem"
    touchTarget: "44px"
    desktopSidebar: "15rem"
    desktopSidebarMin: "15rem"
    desktopSidebarMax: "30rem"
constraints:
  letterSpacing: "-0.018em"
  cardRadiusMaximum: "1rem"
  defaultMode: "light"
  supportedModes: ["light", "dark", "system"]
  responsiveBaseline: "mobile-first"
  dominantPalette: "neutral-operational-with-blue-cyan-and-semantic-status"
---

# Tunnel Manager design

## Intent

Lead with the apps a person can open away from this computer. Use the same app name, address and end time from first setup through withdrawal. Connection details belong near the decision they affect.

## Layout

Atlas 3 uses a white 240 px sidebar and a centered workspace up to 1090 px wide. Overview opens with the remote access summary and an illustrated connection between the host and another device. The illustration explains the idea. Text carries the actual state. An unresolved address takes precedence over routine guidance.

Keep the navigation fixed as the inventory grows. Put search, filters and sorting in **Your apps**. At narrow widths, move navigation out of the sidebar and wrap actions before truncating app names or deadlines. Let long addresses break within their container.

Pocket 3 lives inside Web Console. Keep the settings navigation, host theme and current app. A person opening the app on a phone should see the address, sign-in expectation and way to stop access without visiting the full inventory.

## Color and typography

Use Inter for the workspace, a pale blue canvas, navy text and a blue primary action. Separate rows with fine borders. Reserve red for unresolved risk and actions that withdraw access. Pair each color with an icon or a text label. Keep the keyboard focus ring visible and targets at least 44 px high.

## Feedback & State

- **Empty** means a successful read found no matches. Distinguish the first app from a filter with no results.
- **Partial** means some checks failed. Identify which evidence is missing and keep the other results usable.
- **Stale** results can explain a previous state but cannot authorize another handoff.
- **Permission denied** needs a path to the owning account or provider. Preserve local work.
- **Success** names the app and the effective deadline or explicitly says that access stays on. If withdrawal is unconfirmed, say the app may still be reachable.

## Request Lifecycle

Keep the current app visible while loading or refreshing. Validate the date and acknowledge indefinite access before submitting. Guard repeated confirmation while a request is pending. Recheck the resulting address before offering a link. A retry after an uncertain result starts by reading current state.

## Accessibility

Name controls by purpose, return focus after closing a dialog, and preserve keyboard access to every decision. Show a readable address alongside the QR code. Respect reduced motion and verify that a phone-sized viewport can reach the last action.
