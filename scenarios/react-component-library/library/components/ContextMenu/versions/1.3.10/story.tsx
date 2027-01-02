import { ContextMenu, type ContextMenuItem, type ContextMenuProps } from "./ContextMenu";

type PlainItem = Omit<ContextMenuItem, "onSelect" | "icon">;
type StoryProps = {
  args: Omit<ContextMenuProps, "items"> & { items: PlainItem[] };
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** Items in args are plain data; the specimen supplies the selection callback they cannot carry. */
const withHandlers = (items: PlainItem[], log: StoryProps["log"]): ContextMenuItem[] =>
  items.map((item) => ({ ...item, onSelect: () => log("select", item.id) }));

export function Menu({ args, log }: StoryProps) {
  return <ContextMenu {...args} items={withHandlers(args.items, log)} />;
}

/** An icon is a React node, which args cannot carry. */
export function WithIcon({ args, log }: StoryProps) {
  const [first, ...rest] = withHandlers(args.items, log);
  const icon = (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} aria-hidden="true">
      <rect x="9" y="9" width="11" height="11" rx="2" />
    </svg>
  );
  return <ContextMenu {...args} items={first ? [{ ...first, icon }, ...rest] : []} />;
}

/** A surface that opens the menu from a secondary press: it is not a popup control. */
export function SurfaceTrigger({ args, log }: StoryProps) {
  return (
    <ContextMenu {...args} open={false} items={withHandlers(args.items, log)}>
      <div data-testid="context-menu-surface">Right-click or long-press this surface</div>
    </ContextMenu>
  );
}

/** A button that opens the menu from itself announces a popup and its state. */
export function AnchorTrigger({ args, log }: StoryProps) {
  return (
    <ContextMenu {...args} open={false} triggers={["anchor"]} items={withHandlers(args.items, log)}>
      <button type="button" data-testid="context-menu-anchor">
        More actions
      </button>
    </ContextMenu>
  );
}
