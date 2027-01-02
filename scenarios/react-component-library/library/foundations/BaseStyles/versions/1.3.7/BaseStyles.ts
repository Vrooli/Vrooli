/**
 * @libraryId react-component-library:BaseStyles
 * @displayName Base Styles
 * @description A small global layer normalizing browser defaults, focus rings, scrolling, safe areas, reduced motion, forced colours, text selection, and print output, so no component compensates for browser inconsistency locally.
 * @version 1.3.7
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:BaseStyles */
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

/**
 * The published control reset, focus-visible ring, reduced-motion policy,
 * forced-colors policy, control-size ramp, direct-child icon scale, the
 * visually-hidden utility, and the host viewport contract.
 *
 * The viewport contract is the seam a host uses to tell the library what the
 * usable viewport actually is. A browser's `env(safe-area-inset-*)` and
 * `100dvh` describe the *layout* viewport, which an application that manages
 * its own scrolling and keyboard handling has usually already narrowed. When
 * the two disagree, an overlay that trusts the raw environment lands on
 * neither edge. The defaults below are the raw environment; a host that knows
 * better assigns these six properties on the document element and every
 * library surface follows it.
 */
export const baseStyles = `
/* rcl:canonical-tokens:begin */
/* Generated from templates/design/_base/tokens.css; sha256=fb72d066c78aaf6dfa299648056ba189a1f5e31c0385afeccdbe2a4f9ec48132. DO NOT EDIT. */
@layer rcl.tokens {
  :root {
    --app-background: var(--color-background);
    --app-foreground: var(--color-foreground);
    --app-muted-foreground: var(--color-muted-foreground);
    --app-shell: var(--color-shell);
    --app-surface: var(--color-surface);
    --app-surface-muted: var(--color-surface-muted);
    --app-surface-raised: var(--color-surface-raised);
    --badge-border: var(--color-border);
    --border-focus: 2px;
    --border-hairline: 1px;
    --border-medium: 2px;
    --border-strong: 2px;
    --border-thin: 1px;
    --breakpoint-md: 48rem;
    --color-accent: #0891b2;
    --color-accent-subtle: color-mix(in srgb, var(--color-accent) 14%, transparent);
    --color-background: #f8fafc;
    --color-border: #cbd5e1;
    --color-border-strong: color-mix(in srgb, var(--color-border) 72%, var(--color-foreground));
    --color-border-subtle: #e2e8f0;
    --color-danger: #dc2626;
    --color-danger-border: color-mix(in srgb, var(--color-danger) 38%, var(--color-border));
    --color-danger-foreground: color-mix(in srgb, var(--color-danger) 78%, var(--color-foreground));
    --color-danger-foreground-inverse: var(--color-primary-foreground);
    --color-danger-subtle: color-mix(in srgb, var(--color-danger) 12%, var(--color-surface));
    --color-field: var(--color-surface);
    --color-focus: #2563eb;
    --color-focus-ring: var(--color-focus);
    --color-foreground: #0f172a;
    --color-info: #0284c7;
    --color-info-foreground: color-mix(in srgb, var(--color-info) 68%, var(--color-foreground));
    --color-muted-foreground: #5b6b82;
    --color-on-primary: var(--color-primary-foreground);
    --color-overlay: var(--color-shell);
    --color-primary: #2563eb;
    --color-primary-foreground: #ffffff;
    --color-primary-hover: color-mix(in srgb, var(--color-primary) 88%, var(--color-foreground));
    --color-primary-strong: var(--color-primary);
    --color-primary-text: color-mix(in srgb, var(--color-primary) 76%, var(--color-foreground));
    --color-scrim: color-mix(in srgb, var(--color-shell) 52%, transparent);
    --color-shell: #020617;
    --color-success: #16a34a;
    --color-success-foreground: color-mix(in srgb, var(--color-success) 68%, var(--color-foreground));
    --color-surface: #f8fafc;
    --color-surface-muted: #f1f5f9;
    --color-surface-raised: #ffffff;
    --color-surface-sunken: color-mix(in srgb, var(--color-surface-muted) 72%, var(--color-background));
    --color-warning: #d97706;
    --color-warning-foreground: color-mix(in srgb, var(--color-warning) 68%, var(--color-foreground));
    --color-warning-subtle: color-mix(in srgb, var(--color-warning) 16%, var(--color-surface));
    --container-content: 72rem;
    --container-wide: 96rem;
    --content-min-height: 12rem;
    --control-border: 1px solid var(--color-border);
    --control-height: 2.75rem;
    --control-height-2xl: 3.5rem;
    --control-height-compact: 1.75rem;
    --control-height-lg: 3.25rem;
    --control-height-md: 2.5rem;
    --control-height-sm: 2.25rem;
    --control-height-tight: 2rem;
    --control-height-xl: 3rem;
    --control-icon-size-icon: 16px;
    --control-icon-size-lg: 18px;
    --control-icon-size-md: 16px;
    --control-icon-size-sm: 14px;
    --control-icon-size-xl: 20px;
    --control-icon-size-xs: 12px;
    --control-padding: var(--space-sm);
    --control-radius: var(--radius-control);
    --control-size-icon: 40px;
    --control-size-lg: 44px;
    --control-size-md: 40px;
    --control-size-sm: 36px;
    --control-size-xl: 48px;
    --control-size-xs: 32px;
    --corner-shape: round;
    --dur-deliberate: 400ms;
    --dur-enter: var(--dur-quick);
    --dur-fast: var(--dur-instant);
    --dur-instant: 120ms;
    --dur-moderate: 280ms;
    --dur-normal: var(--dur-moderate);
    --dur-quick: 180ms;
    --dur-slow: var(--dur-deliberate);
    --ease-enter: cubic-bezier(0, 0, 0, 1);
    --ease-exit: cubic-bezier(.3, 0, 1, 1);
    --ease-spring: cubic-bezier(0.2, 0.8, 0.2, 1.05);
    --ease-standard: cubic-bezier(.2, 0, 0, 1);
    --edge-fade: var(--color-surface);
    --edge-fade-width: 2rem;
    --elev-flat: none;
    --elev-floating: var(--elev-raised);
    --elev-modal: var(--elev-raised);
    --elev-overlay: var(--elev-raised);
    --elev-raised: 0 1px 2px color-mix(in srgb, var(--color-shell) 8%, transparent), 0 8px 24px color-mix(in srgb, var(--color-shell) 8%, transparent);
    --elev-subtle: 0 1px 2px color-mix(in srgb, var(--color-shell) 8%, transparent);
    --focus-ring: 0 0 0 3px color-mix(in srgb, var(--color-focus) 35%, transparent);
    --focus-ring-color: var(--color-focus);
    --focus-ring-offset: 2px;
    --focus-ring-width: 2px;
    --font-display: var(--font-sans);
    --font-input: var(--font-sans);
    --font-mono: "JetBrains Mono", "Fira Code", "SF Mono", Consolas, "Liberation Mono", Menlo, monospace;
    --font-sans: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    --font-size-lg: 18px;
    --font-size-sm: 14px;
    --glow-primary: rgba(51,214,255,.5);
    --icon-size-compact: 14px;
    --icon-size-lg: 24px;
    --icon-size-md: 20px;
    --icon-size-sm: 16px;
    --icon-size-xs: 12px;
    --layer-alert: 700;
    --layer-base: 0;
    --layer-dropdown: 200;
    --layer-menu: 610;
    --layer-modal: 400;
    --layer-overlay: 300;
    --layer-popover: 200;
    --layer-raised: 150;
    --layer-sticky: 100;
    --layer-toast: 500;
    --layer-tooltip: 600;
    --markdown-border: var(--color-border);
    --markdown-code-surface: var(--color-surface-muted);
    --markdown-code-text: var(--color-foreground);
    --markdown-error: var(--color-danger);
    --markdown-link: var(--color-primary);
    --markdown-muted: var(--color-muted-foreground);
    --motion-fast: var(--dur-quick);
    --motion-normal: var(--dur-moderate);
    --opacity-disabled: .40;
    --opacity-muted: .64;
    --opacity-scrim: .72;
    --overlay-dialog-lg: 48rem;
    --overlay-dialog-md: 36rem;
    --overlay-dialog-sm: 24rem;
    --overlay-drawer-top-gap: 32px;
    --overlay-grabber-block: 4px;
    --overlay-grabber-inline: 36px;
    --overlay-menu-align: 0px;
    --panel-padding: var(--space-md);
    --panel-radius: var(--radius-panel);
    --provenance-absent: var(--color-muted-foreground);
    --provenance-cached: var(--color-warning);
    --provenance-measured: var(--color-success);
    --provenance-sample: #b7a6ff;
    --radius-card: 0.75rem;
    --radius-control: 0.375rem;
    --radius-lg: 0.75rem;
    --radius-md: 0.5rem;
    --radius-none: 0;
    --radius-overlay: 1rem;
    --radius-panel: 0.5rem;
    --radius-pill: 9999px;
    --radius-sheet: 1rem;
    --radius-sm: 0.25rem;
    --radius-xl: 1.25rem;
    --rcl-keyboard-inset: 0px;
    --rcl-safe-bottom: env(safe-area-inset-bottom, 0px);
    --rcl-safe-left: env(safe-area-inset-left, 0px);
    --rcl-safe-right: env(safe-area-inset-right, 0px);
    --rcl-safe-top: env(safe-area-inset-top, 0px);
    --rcl-viewport-height: 100dvh;
    --scrollbar-thumb: #94a3b8;
    --scrollbar-thumb-hover: #64748b;
    --separator-thickness: 1px;
    --sidebar-max-width: 30rem;
    --sidebar-min-width: 16.25rem;
    --sidebar-width: 20rem;
    --skeleton-line-height: 1rem;
    --space-2xl: 48px;
    --space-2xs: 8px;
    --space-3xs: 4px;
    --space-4xl: 80px;
    --space-4xs: 4px;
    --space-lg: 32px;
    --space-md: 24px;
    --space-sm: 16px;
    --space-xl: 40px;
    --space-xs: 12px;
    --spinner-border: var(--color-border);
    --spring-expressive: cubic-bezier(.16, 1.2, .3, 1.05);
    --spring-subtle: cubic-bezier(.2, .8, .2, 1.05);
    --surface-border: var(--color-border);
    --tap-target-min: 44px;
    --text-body: 400 var(--text-body-size) / var(--text-body-line) var(--font-display);
    --text-body-line: 22px;
    --text-body-size: 14px;
    --text-body-sm: 400 var(--text-body-sm-size) / var(--text-body-sm-line) var(--font-display);
    --text-body-sm-line: 20px;
    --text-body-sm-size: 13px;
    --text-caption: 600 var(--text-caption-size) / var(--text-caption-line) var(--font-display);
    --text-caption-line: 16px;
    --text-caption-size: 11px;
    --text-code: 500 0.8125rem/1.25rem var(--font-mono);
    --text-display: 700 var(--text-display-size) / var(--text-display-line) var(--font-display);
    --text-display-line: 38px;
    --text-display-size: 32px;
    --text-heading: 600 var(--text-heading-size) / var(--text-heading-line) var(--font-display);
    --text-heading-lg: 600 20px / 26px var(--font-display);
    --text-heading-line: 24px;
    --text-heading-size: 18px;
    --text-heading-sm: 600 16px / 22px var(--font-display);
    --text-label: 500 var(--text-label-size) / var(--text-label-line) var(--font-display);
    --text-label-line: 16px;
    --text-label-size: 12px;
    --text-label-tracking: 0.005em;
    --text-overline: 700 var(--text-caption-size) / var(--text-caption-line) var(--font-display);
    --text-subheading-line: 20px;
    --text-subheading-size: 15px;
    --text-subtitle: 600 var(--text-subheading-size) / var(--text-subheading-line) var(--font-display);
    --text-subtitle-tracking: 0;
    --text-title: 700 var(--text-title-size) / var(--text-title-line) var(--font-display);
    --text-title-line: 30px;
    --text-title-size: 24px;
    --text-title-tracking: -.01em;
    --text-wall: clamp(5rem, 16vw, 20rem);
    --text-xs: 12px;
    --touch-target: 44px;
    --tracking-caps: .08em;
    --tracking-tight: -.02em;
    --weight-medium: 500;
    color-scheme: light;
  }
  :root[data-resolved-theme="dark"],
.dark {
    --color-background: #0B0D10;
    --color-shell: #0B0D10;
    --color-surface: #13161B;
    --color-surface-raised: #1A1E25;
    --color-surface-muted: #222730;
    --color-surface-sunken: #0B0D10;
    --color-foreground: rgba(255, 255, 255, .87);
    --color-muted-foreground: rgba(255, 255, 255, .60);
    --opacity-disabled: .38;
    --color-border: rgba(255, 255, 255, .08);
    --color-field: #0f172a;
    --color-border-strong: #64748b;
    --color-border-subtle: #1e293b;
    --color-primary: #60a5fa;
    --color-primary-foreground: #020617;
    --color-primary-hover: #93c5fd;
    --color-primary-strong: #bfdbfe;
    --color-primary-text: #84b9fa;
    --color-accent-subtle: color-mix(in srgb, var(--color-accent) 18%, var(--color-surface));
    --color-success-foreground: #86efac;
    --color-danger-foreground: #fca5a5;
    --color-danger-border: #f87171;
    --color-danger-subtle: #450a0a;
    --color-warning-foreground: #fcd34d;
    --color-warning-subtle: #451a03;
    --color-accent: #22d3ee;
    --color-success: #22c55e;
    --color-danger: #f87171;
    --color-warning: #f59e0b;
    --color-info: #38bdf8;
    --color-info-foreground: #75d1f9;
    --color-focus: #60a5fa;
    --scrollbar-thumb: #475569;
    --scrollbar-thumb-hover: #64748b;
    color-scheme: dark;
  }
  @media (prefers-color-scheme: dark) {
    :root:not([data-resolved-theme="light"]) {
      --color-background: #0B0D10;
      --color-shell: #0B0D10;
      --color-surface: #13161B;
      --color-surface-raised: #1A1E25;
      --color-surface-muted: #222730;
      --color-surface-sunken: #0B0D10;
      --color-foreground: rgba(255, 255, 255, .87);
      --color-muted-foreground: rgba(255, 255, 255, .60);
      --opacity-disabled: .38;
      --color-border: rgba(255, 255, 255, .08);
      --color-field: #0f172a;
      --color-border-strong: #64748b;
      --color-border-subtle: #1e293b;
      --color-primary: #60a5fa;
      --color-primary-foreground: #020617;
      --color-primary-hover: #93c5fd;
      --color-primary-strong: #bfdbfe;
      --color-primary-text: #84b9fa;
      --color-accent-subtle: color-mix(in srgb, var(--color-accent) 18%, var(--color-surface));
      --color-success-foreground: #86efac;
      --color-danger-foreground: #fca5a5;
      --color-danger-border: #f87171;
      --color-danger-subtle: #450a0a;
      --color-warning-foreground: #fcd34d;
      --color-warning-subtle: #451a03;
      --color-accent: #22d3ee;
      --color-success: #22c55e;
      --color-danger: #f87171;
      --color-warning: #f59e0b;
      --color-info: #38bdf8;
      --color-info-foreground: #75d1f9;
      --color-focus: #60a5fa;
      --scrollbar-thumb: #475569;
      --scrollbar-thumb-hover: #64748b;
      color-scheme: dark;
    }
  }
}
/* rcl:canonical-tokens:end */
/* Host themes can set one token to change every rounded surface. Browsers without
   corner-shape ignore this declaration and keep the existing border-radius fallback. */
:where(*) { corner-shape: var(--corner-shape, round); }
:where(input, textarea, select) { font-family: var(--font-input); }
:where([data-rcl-control]) { appearance: none; box-sizing: border-box; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); font: inherit; }
[data-rcl-control]:where(input, textarea, select) { font-family: var(--font-input); }
:where([data-rcl-control], [data-rcl-asset-detail], [data-rcl-asset-detail] *, [data-rcl-bottom-nav], [data-rcl-bottom-nav] *, [data-rcl-bottom-sheet], [data-rcl-bottom-sheet] *, [data-rcl-card], [data-rcl-card] *, [data-rcl-command-center], [data-rcl-command-center] *, [data-rcl-dialog], [data-rcl-dialog] *, [data-rcl-drawer-shell], [data-rcl-drawer-shell] *, [data-rcl-full-page-drawer], [data-rcl-full-page-drawer] *, [data-rcl-inspector-layout], [data-rcl-inspector-layout] *, [data-rcl-overlay-grabber], [data-rcl-resize-handle], [data-rcl-resize-handle] *, [data-rcl-responsive-dialog], [data-rcl-responsive-dialog] *, [data-rcl-responsive-panel], [data-rcl-responsive-panel] *, [data-rcl-sidebar-shell], [data-rcl-sidebar-shell] *, [data-rcl-sidebar-backdrop], [data-rcl-tabs], [data-rcl-tabs] *, [data-rcl-workspace-header], [data-rcl-workspace-header] *, [data-rcl-code-block], [data-rcl-code-block] *, [data-rcl-inline], [data-rcl-inline] *, [data-rcl-markdown], [data-rcl-markdown] *, [data-rcl-mermaid], [data-rcl-mermaid] *):focus-visible { outline: 3px solid color-mix(in srgb, var(--color-focus) 38%, transparent); outline-offset: 2px; }
[data-rcl-control] > svg, [data-rcl-control] > [data-rcl-icon] { inline-size: var(--control-icon-size); block-size: var(--control-icon-size); }
[data-rcl-control][data-control-size="xs"] { --control-icon-size: var(--control-icon-size-xs); } [data-rcl-control][data-control-size="sm"] { --control-icon-size: var(--control-icon-size-sm); } [data-rcl-control][data-control-size="md"], [data-rcl-control][data-control-size="default"] { --control-icon-size: var(--control-icon-size-md); } [data-rcl-control][data-control-size="lg"] { --control-icon-size: var(--control-icon-size-lg); } [data-rcl-control][data-control-size="xl"] { --control-icon-size: var(--control-icon-size-xl); } [data-rcl-control][data-control-size="icon"] { --control-icon-size: var(--control-icon-size-icon); }
:where(h1, h2, h3) { text-wrap: balance; } :where(p) { text-wrap: pretty; }
[data-rcl-stat] [data-rcl-stat-value], [data-rcl-data-table] td { font-variant-numeric: tabular-nums; }
[data-rcl-visually-hidden], .rcl-visually-hidden { position: absolute !important; inline-size: 1px !important; block-size: 1px !important; padding: 0 !important; margin: -1px !important; overflow: hidden !important; clip-path: inset(50%) !important; white-space: nowrap !important; border: 0 !important; }
@media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation-duration: .01ms !important; animation-iteration-count: 1 !important; scroll-behavior: auto !important; transition-property: opacity, transform !important; transition-duration: var(--dur-moderate), 0s !important; } }
@media (forced-colors: active) { :where([data-rcl-control], [data-rcl-asset-detail], [data-rcl-asset-detail] *, [data-rcl-bottom-nav], [data-rcl-bottom-nav] *, [data-rcl-bottom-sheet], [data-rcl-bottom-sheet] *, [data-rcl-card], [data-rcl-card] *, [data-rcl-command-center], [data-rcl-command-center] *, [data-rcl-dialog], [data-rcl-dialog] *, [data-rcl-drawer-shell], [data-rcl-drawer-shell] *, [data-rcl-full-page-drawer], [data-rcl-full-page-drawer] *, [data-rcl-inspector-layout], [data-rcl-inspector-layout] *, [data-rcl-overlay-grabber], [data-rcl-resize-handle], [data-rcl-resize-handle] *, [data-rcl-responsive-dialog], [data-rcl-responsive-dialog] *, [data-rcl-responsive-panel], [data-rcl-responsive-panel] *, [data-rcl-sidebar-shell], [data-rcl-sidebar-shell] *, [data-rcl-sidebar-backdrop], [data-rcl-tabs], [data-rcl-tabs] *, [data-rcl-workspace-header], [data-rcl-workspace-header] *, [data-rcl-code-block], [data-rcl-code-block] *, [data-rcl-inline], [data-rcl-inline] *, [data-rcl-markdown], [data-rcl-markdown] *, [data-rcl-mermaid], [data-rcl-mermaid] *) { border-color: CanvasText; color: CanvasText; } [data-rcl-control] { background: ButtonFace; color: ButtonText; } }
`;

/**
 * Mounts {@link baseStyles} once for the whole page and renders no DOM node.
 * The hook owns a single head node per key, so repeated mounts are free.
 */
export function BaseStyles() {
  useLibraryStyleSheet("react-component-library:BaseStyles", "1.3.7", baseStyles);
  return null;
}
