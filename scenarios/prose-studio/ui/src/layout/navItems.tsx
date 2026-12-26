import {
  BriefcaseBusiness,
  FileCheck2,
  Home,
  Settings,
} from "lucide-react";
import { strings } from "../consts/strings";

/**
 * Canonical nav-item list shared by `Sidebar` and `BottomNav` so the two
 * surfaces never drift. Replace these entries when this scenario's routes
 * change. `key` doubles as the selector parameter so tests can target a
 * specific link without binding to the translated label.
 */
export interface NavItem {
  /** Selector parameter; stable across locales. */
  key:
    | "dashboard"
    | "jobs"
    | "review"
    | "settings";
  /** Router path. */
  path: string;
  /** True when this is the index route (used for `<NavLink end>`). */
  end?: boolean;
  /** Translation key path. */
  labelKey: (typeof strings.layout.nav)[keyof typeof strings.layout.nav];
}

export const NAV_ITEMS: readonly NavItem[] = [
  { key: "dashboard", path: "/", end: true, labelKey: strings.layout.nav.dashboard },
  { key: "jobs", path: "/jobs", labelKey: strings.layout.nav.jobs },
  { key: "review", path: "/review", labelKey: strings.layout.nav.review },
  { key: "settings", path: "/settings", labelKey: strings.layout.nav.settings },
];

export function iconForItem(item: NavItem) {
  const iconClass = "h-5 w-5";
  switch (item.key) {
    case "jobs":
      return <BriefcaseBusiness aria-hidden className={iconClass} />;
    case "review":
      return <FileCheck2 aria-hidden className={iconClass} />;
    case "settings":
      return <Settings aria-hidden className={iconClass} />;
    case "dashboard":
      return <Home aria-hidden className={iconClass} />;
  }
}
