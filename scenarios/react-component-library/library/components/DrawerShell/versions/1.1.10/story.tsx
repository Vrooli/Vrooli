import { DrawerShell, type DrawerShellProps } from "./DrawerShell";

/** The header extra slot takes a React node, which args cannot carry. */
export function WithHeaderExtra({ args }: { args: DrawerShellProps }) {
  return <DrawerShell {...args} headerExtra={<p>Updated just now</p>} />;
}
