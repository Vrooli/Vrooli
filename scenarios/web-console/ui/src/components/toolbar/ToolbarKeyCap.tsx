import type { CSSProperties, ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useHoldRepeat } from "../../hooks/useHoldRepeat";

export const activeToolbarControlStyle: CSSProperties = {
  "--color-surface": "rgb(var(--wc-accent) / 0.2)",
  "--color-border": "rgb(var(--wc-accent))",
  "--color-foreground": "rgb(var(--wc-text-primary))",
} as CSSProperties;

interface KeyCapProps {
  label: string;
  children?: ReactNode;
  onPress?: (repeating?: boolean) => void;
  active?: boolean;
  repeat?: boolean;
  swipeable?: boolean;
  inert?: boolean;
  tabIndex?: number;
  testId?: string;
  className?: string;
  style?: CSSProperties;
}

/** A touch key that preserves the active input, independent of its transport. */
export function ToolbarKeyCap({ label, children, onPress, active, repeat, swipeable, inert, tabIndex, testId, className, style }: KeyCapProps) {
  const handlers = useHoldRepeat({ onFire: (repeating) => onPress?.(repeating), deferTouch: swipeable });
  return (
    <Button
      data-testid={testId}
      data-active={active ? "true" : undefined}
      tabIndex={tabIndex}
      type="button"
      aria-label={label}
      aria-pressed={active}
      title={label}
      variant="secondary"
      size="sm"
      density="compact"
      shape="square"
      className={className}
      style={{ ...style, ...(active ? activeToolbarControlStyle : undefined) }}
      {...(!inert && repeat ? handlers : undefined)}
      onPointerDown={inert ? undefined : repeat ? handlers.onPointerDown : (event) => { event.preventDefault(); }}
      onClick={inert ? undefined : (event) => {
        // Pointer repeat sends in the pointer handlers. Keyboard and AT
        // activation synthesize a click without a preceding pointer press.
        if (!repeat || (tabIndex !== -1 && event.detail === 0)) onPress?.();
      }}
    >
      {children ?? label}
    </Button>
  );
}
