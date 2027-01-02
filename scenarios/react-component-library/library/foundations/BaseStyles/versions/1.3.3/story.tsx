import type { CSSProperties } from "react";
import { BaseStyles } from "./BaseStyles";

/**
 * BaseStyles renders no DOM, so every specimen mounts it beside a probe that a
 * foundation rule is meant to style. The wrapper carries the subject test id.
 */
const SUBJECT = "foundations.base-styles";

/**
 * A panel whose padding comes from the spacing token: its height shows whether the foundation (or
 * a host override of it) supplied the value, so the story measures it from outside.
 */
function Probe({ label }: { label: string }) {
  return (
    <div
      data-testid="base-styles-probe"
      style={{ padding: "var(--space-md)", borderRadius: "var(--radius-panel)" }}
    >
      {label}
    </div>
  );
}

/** The foundation mounted with the library's own defaults, styling a library control. */
export function Mounted() {
  return (
    <div data-testid={SUBJECT}>
      <BaseStyles />
      <button data-rcl-control data-control-size="md" type="button">
        Control
      </button>
    </div>
  );
}

/**
 * A host that manages its own scrolling narrows the usable viewport and says
 * so through the contract; library surfaces then read the host's numbers.
 */
export function ViewportContractOverridden() {
  return (
    <div
      data-testid={SUBJECT}
      style={
        {
          "--rcl-viewport-height": "480px",
          "--rcl-safe-bottom": "34px",
          "--rcl-keyboard-inset": "280px",
        } as CSSProperties
      }
    >
      <BaseStyles />
      <div style={{ blockSize: "var(--rcl-viewport-height)" }}>Host-sized region</div>
    </div>
  );
}

/** Unlayered host declarations win over the library's layered defaults. */
export function UnlayeredOverride() {
  return (
    <div data-testid={SUBJECT} style={{ "--space-md": "7px" } as CSSProperties}>
      <BaseStyles />
      <Probe label="Scenario-owned token override" />
    </div>
  );
}

/** Proves the foundation alone, without kit CSS, supplies the canonical tokens. */
export function CanonicalTokenDefaults() {
  return (
    <div data-testid={SUBJECT}>
      <BaseStyles />
      <Probe label="Canonical defaults" />
    </div>
  );
}
