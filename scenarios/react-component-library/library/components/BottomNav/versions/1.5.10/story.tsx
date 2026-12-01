import { Activity, Home, ListTodo, Plug, Settings, Users, type LucideIcon } from "lucide-react";

import { BottomNav, type BottomNavItem, type BottomNavProps } from "./BottomNav";

type ItemArg = Omit<BottomNavItem, "icon">;
type StoryArgs = Omit<BottomNavProps, "items" | "onItemSelect"> & { items: ItemArg[] };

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
  const items = args.items.map((item) => {
    const Icon = icons[item.id] ?? Plug;
    return { ...item, icon: <Icon aria-hidden="true" /> };
  });
  return <BottomNav {...args} items={items} />;
}
