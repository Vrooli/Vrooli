import { Button, type ButtonProps } from "./Button";

/**
 * An icon button carrying an absolutely positioned count in its corner, as an
 * unread indicator does. The count is positioned against the button root, so the
 * label slot's single-line clipping must neither split nor cut it.
 */
export function CornerBadge({ args }: { args: ButtonProps & { count?: string } }) {
  const { count = "99+", ...button } = args;
  return (
    <Button {...button} style={{ position: "relative" }}>
      <span
        data-story-corner-badge
        style={{
          position: "absolute",
          insetBlockStart: "-4px",
          insetInlineEnd: "-4px",
          minInlineSize: "1rem",
          paddingInline: "4px",
          borderRadius: "999px",
          background: "var(--color-danger)",
          color: "var(--color-danger-foreground-inverse)",
          font: "var(--text-caption)",
        }}
      >
        {count}
      </span>
    </Button>
  );
}
