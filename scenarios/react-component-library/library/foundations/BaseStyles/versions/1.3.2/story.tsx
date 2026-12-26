import { useEffect, useRef, useState, type CSSProperties } from "react";
import { BaseStyles } from "./BaseStyles";

/**
 * BaseStyles renders no DOM, so every specimen mounts it beside a probe that a
 * foundation rule is meant to style. The wrapper carries the subject test id.
 */
const SUBJECT = "foundations.base-styles";

/** Reads the probe's resolved padding and radius once the stylesheet has applied. */
function Probe({ label }: { label: string }) {
  const probeRef = useRef<HTMLDivElement>(null);
  const [measured, setMeasured] = useState({ padding: "pending", radius: "pending" });

  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      if (!probeRef.current) return;
      const style = getComputedStyle(probeRef.current);
      setMeasured({ padding: style.paddingTop, radius: style.borderTopLeftRadius });
    });
    return () => cancelAnimationFrame(frame);
  }, []);

  return (
    <>
      <div
        ref={probeRef}
        style={{ padding: "var(--space-md)", borderRadius: "var(--radius-panel)" }}
      >
        {label}
      </div>
      <output>
        padding={measured.padding}; radius={measured.radius}
      </output>
    </>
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
