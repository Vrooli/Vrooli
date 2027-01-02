---
id: brand-manager-manual
version: 0.2.0
name: Brand Manager · The Manual
description: A working standards manual for brand design, editing and delivery.
colors:
  primary: "#d92b13"
  secondary: "#1c7fb5"
  neutral: "#ffffff"
  surface: "#ffffff"
  on-surface: "#111111"
  error: "#c62209"
  success: "#16a34a"
  warning: "#d97706"
typography:
  body-md:
    fontFamily: Archivo
    fontSize: 16px
    fontWeight: "400"
    lineHeight: 1.5
    letterSpacing: 0em
  body-sm:
    fontFamily: Archivo
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.45
    letterSpacing: 0em
  label-md:
    fontFamily: Archivo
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
  sm: "0px"
  md: "0px"
  lg: "0px"
  full: "0px"
spacing:
  unit: 0.25rem
  touch: 44px
  sidebar: 14.5rem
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
    backgroundColor: "#cdd2d5"
    textColor: "#595959"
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
    textColor: "#595959"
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
    background: "#ffffff"
    shell: "#0f0f10"
    surface: "#ffffff"
    surfaceMuted: "#f1f5f9"
    surfaceRaised: "#ffffff"
    foreground: "#111111"
    mutedForeground: "#595959"
    border: "#cdd2d5"
    primary: "#d92b13"
    primaryForeground: "#ffffff"
    accent: "#1c7fb5"
    success: "#16a34a"
    danger: "#c62209"
    warning: "#d97706"
    info: "#0284c7"
    darkBackground: "#0f0f10"
    darkSurface: "#111111"
    darkSurfaceMuted: "#1e293b"
    darkForeground: "#ffffff"
    darkMutedForeground: "#94a3b8"
    darkBorder: "#334155"
  radius:
    control: "0px"
    panel: "0px"
    sheet: "0px"
    pill: "0px"
  typography:
    fontFamily: "Archivo, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, Segoe UI, sans-serif"
    monoFamily: "JetBrains Mono, Fira Code, SF Mono, Consolas, Liberation Mono, Menlo, monospace"
    baseSize: "16px"
    lineHeight: "1.5"
  spacing:
    unit: "0.25rem"
    touchTarget: "44px"
    desktopSidebar: "14.5rem"
    desktopSidebarMin: "11.25rem"
    desktopSidebarMax: "14.5rem"
constraints:
  letterSpacing: "0"
  cardRadiusMaximum: "0px"
  defaultMode: "light"
  supportedModes: ["light", "dark", "system"]
  responsiveBaseline: "mobile-first"
  dominantPalette: "paper-ink-red-and-measurement-blue"
---
# Brand Manager · The Manual

## Intent

Make it possible to judge artwork before opening the editor. Large type establishes the brand name. The mark sits on a measured drawing surface. Switch to a real placement to judge it at its intended size.

## Layout

Desktop uses a narrow left rail. The library heading and count share a baseline, followed by search, sorting and status controls. The wall gives each mark the same visual area. The board groups by stage. Phone navigation stays along the bottom. Long controls scroll within their own rows.

## Color and typography

Use Archivo for the shell, oversized headings and tabular counts. Black on white is the default. Red identifies the primary action and current selection. Blue construction lines show alignment, radius and scale. The editor also offers a dark surface. Typefaces ship with the application.

## Feedback & State

Use text alongside status colours. Keep the public version available while a draft is being edited. Check reports explain what users see, which problems affect release, and what a proposed repair changes. Keep any delivery failure distinct from an approval failure.

## Request Lifecycle

The library opens when the workspace and catalog are available. Queue changes per browser and keep unsaved edits available for retry. Never persist camera position, animated lights or an inferred layer cache as an edit. Use flat artwork for installed icons and placement scenes. Display pictures and clips deliberately include the selected lighting.

## Accessibility

Give icon buttons an accessible name and show keyboard focus. Respect reduced motion. The flat canvas is available without WebGL. Check phone controls in portrait and landscape and use the light and dark tab previews at their native size.
