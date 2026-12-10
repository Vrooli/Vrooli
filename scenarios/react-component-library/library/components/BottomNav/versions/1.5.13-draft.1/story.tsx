import type { CSSProperties } from "react";
import { Activity, Home, ListTodo, Plug, Settings, Users, type LucideIcon } from "lucide-react";

import { BottomNav, type BottomNavItem, type BottomNavProps } from "./BottomNav";

type ItemArg = Omit<BottomNavItem, "icon">;
type StoryArgs = Omit<BottomNavProps, "items" | "onItemSelect"> & {
  items: ItemArg[];
  fixtureSafeArea?: boolean;
};

/** Item icons are React nodes, which args cannot carry; the item id picks one. */
const icons: Record<string, LucideIcon> = {
  home: Home,
  tasks: ListTodo,
  settings: Settings,
  activity: Activity,
  team: Users,
};

/** The bar with icons attached to the item data. */
export function Bar({ args }: { args: StoryArgs }) {
  const { fixtureSafeArea, ...props } = args;
  const items = args.items.map((item) => {
    const Icon = icons[item.id] ?? Plug;
    return { ...item, icon: <Icon aria-hidden="true" /> };
  });
  const nav = <BottomNav {...props} items={items} />;
  return fixtureSafeArea ? (
    <div
      style={
        {
          "--rcl-safe-bottom": "var(--rcl-preview-device-safe-bottom, 34px)",
          "--rcl-safe-left": "var(--rcl-preview-device-safe-inline, 16px)",
          "--rcl-safe-right": "var(--rcl-preview-device-safe-inline, 8px)",
        } as CSSProperties
      }
    >
      {nav}
    </div>
  ) : (
    nav
  );
}
