import type { ReactNode } from "react";

import { strings } from "../consts/strings";
import { NoochIcon } from "../nooch/icons";

/**
 * The scenario's navigation, as data. `AppShell` (the library's) renders this
 * list as the desktop column and the phone tab bar, so the two can never drift.
 *
 * Add a destination by appending an entry here and a route in
 * `app/routes.tsx`. `key` doubles as the selector parameter so tests can target
 * a link without binding to its translated label.
 */
export interface NavItem {
  /** Selector parameter; stable across locales. */
  key:
    | "nutrition"
    | "settings"
    | "today"
    | "week"
    | "groceries"
    | "meals"
    | "kitchen";
  /** Router path. */
  path: string;
  /** True when this is the index route (exact match for the active state). */
  end?: boolean;
  /** Translation key path for the full label. */
  labelKey: (typeof strings.layout.nav)[keyof typeof strings.layout.nav];
  /** Icon rendered by the shell at the size its density calls for. */
  icon: ReactNode;
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "today", path: "/", end: true, labelKey: strings.layout.nav.today, icon: <NoochIcon name="today" /> },
  { key: "week", path: "/week", labelKey: strings.layout.nav.week, icon: <NoochIcon name="week" /> },
  { key: "meals", path: "/meals", labelKey: strings.layout.nav.meals, icon: <NoochIcon name="meals" /> },
  { key: "groceries", path: "/groceries", labelKey: strings.layout.nav.groceries, icon: <NoochIcon name="shop" /> },
  { key: "kitchen", path: "/kitchen", labelKey: strings.layout.nav.kitchen, icon: <NoochIcon name="kitchen" /> },
  { key: "nutrition", path: "/nutrition", labelKey: strings.layout.nav.nutrition, icon: <NoochIcon name="fuel" /> },
  { key: "settings", path: "/settings", labelKey: strings.layout.nav.settings, icon: <NoochIcon name="settings" /> },
];

/** True when `pathname` is inside this item's route (exact for the index route). */
export function isNavItemActive(item: NavItem, pathname: string): boolean {
  return item.end ? pathname === item.path : pathname === item.path || pathname.startsWith(`${item.path}/`);
}
