import type { IconName } from "../ui/Icon";
import type { SceneKey } from "../world/World";

/** The five destinations plus Settings. Focus, capture and what-if are modes, not places. */
export type PageKey = "today" | "inbox" | "calendar" | "goals" | "review" | "settings";

export type PageDef = { key: PageKey; path: string; icon: IconName; scene: SceneKey };

export const PAGES: Record<PageKey, PageDef> = {
  today: { key: "today", path: "/", icon: "today", scene: "today" },
  inbox: { key: "inbox", path: "/inbox", icon: "inbox", scene: "inbox" },
  calendar: { key: "calendar", path: "/calendar", icon: "cal", scene: "cal" },
  goals: { key: "goals", path: "/goals", icon: "goals", scene: "goals" },
  review: { key: "review", path: "/review", icon: "review", scene: "review" },
  settings: { key: "settings", path: "/settings", icon: "settings", scene: "settings" },
};

/** Desktop rail order. Settings sits apart at the foot of the rail. */
export const RAIL_PAGES: readonly PageKey[] = ["today", "inbox", "calendar", "goals", "review"];

/** Phone tab bar: capture sits in the thumb zone between Calendar and Inbox. */
export const TAB_PAGES: readonly (PageKey | "capture")[] = ["today", "calendar", "capture", "inbox", "goals"];

/** Height of one rail row, used to slide the indicator. */
export const RAIL_ROW = 42;
/** Below this app width the rail starts collapsed unless the user chose otherwise. */
export const RAIL_AUTO_MINI_WIDTH = 1100;

export function pageOfPath(pathname: string): PageKey {
  const first = pathname.split("/").filter(Boolean)[0] ?? "";
  return (Object.values(PAGES).find((p) => p.path === `/${first}`)?.key) ?? "today";
}
