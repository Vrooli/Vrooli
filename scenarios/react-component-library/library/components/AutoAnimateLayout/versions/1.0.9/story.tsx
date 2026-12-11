import { AutoAnimateLayout, type AutoAnimateLayoutProps } from "./AutoAnimateLayout";

type StoryProps = { args: Omit<AutoAnimateLayoutProps, "children"> & { children: string[] } };

/** The boundary around keyed rows: `children` carries the row labels, each row keyed by its label. */
export function Rows({ args }: StoryProps) {
  const { children, ...props } = args;
  return (
    <AutoAnimateLayout {...props}>
      <div style={{ display: "grid", gap: "var(--space-xs)" }}>
        {children.map((item) => (
          <div
            key={item}
            data-layout-key={item}
            style={{
              padding: "var(--space-xs) var(--space-sm)",
              border: "var(--border-hairline) solid var(--color-border)",
              borderRadius: "var(--radius-panel)",
              background: "var(--color-surface-muted)",
              font: "var(--text-label)",
            }}
          >
            {item}
          </div>
        ))}
      </div>
    </AutoAnimateLayout>
  );
}
