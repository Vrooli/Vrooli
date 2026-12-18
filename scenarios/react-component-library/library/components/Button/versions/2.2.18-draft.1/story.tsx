import { Icon } from "@vrooli/react-component-library/Icon/1";
import { Button, type ButtonProps } from "./Button";

export function CornerBadge({ args }: { args: ButtonProps & { count?: string } }) {
  const { count = "99+", iconName = "menu", ...button } = args;
  return (
    <Button
      {...button}
      icon={
        <span
          style={{
            position: "relative",
            display: "inline-flex",
            inlineSize: "var(--space-lg)",
            blockSize: "var(--space-lg)",
          }}
        >
          <Icon name={iconName} size="sm" />
          <span
            data-story-corner-badge
            style={{
              position: "absolute",
              insetBlockEnd: 0,
              insetInlineEnd: 0,
              paddingInline: "var(--space-3xs)",
              borderRadius: "var(--radius-pill)",
              background: "var(--color-danger)",
              color: "var(--color-danger-foreground-inverse)",
              font: "var(--text-caption)",
              whiteSpace: "nowrap",
              pointerEvents: "none",
            }}
          >
            {count}
          </span>
        </span>
      }
    />
  );
}
