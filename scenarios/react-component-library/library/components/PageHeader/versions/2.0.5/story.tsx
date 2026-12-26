import { PageHeader, type PageHeaderProps } from "./PageHeader";

/** Eyebrow, leading mark and actions are React nodes, which args cannot carry. */
export function WithSlots({ args }: { args: PageHeaderProps }) {
  return (
    <PageHeader
      {...args}
      eyebrow={<a href="#agents">Agents</a>}
      leading={
        <svg
          viewBox="0 0 24 24"
          width="24"
          height="24"
          fill="none"
          stroke="currentColor"
          strokeWidth={2}
          aria-hidden="true"
        >
          <rect x="4" y="8" width="16" height="12" rx="2" />
          <path d="M12 8V4M9 14h.01M15 14h.01" />
        </svg>
      }
      actions={
        <>
          <button type="button">Refresh</button>
          <button type="button">New agent</button>
        </>
      }
    />
  );
}

/** A wide window with a sidebar leaves this header pane narrower than the viewport. */
export function InNarrowPane({ args }: { args: PageHeaderProps }) {
  return (
    <div style={{ inlineSize: "28rem", maxInlineSize: "100%" }}>
      <PageHeader {...args} actions={<button type="button">New agent</button>} />
    </div>
  );
}
