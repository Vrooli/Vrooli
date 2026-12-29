import { BookDashed, PanelsTopLeft, FilePlus2, LibraryBig, PencilLine } from "lucide-react";
import type { ReactNode } from "react";

import { strings } from "../consts/strings";

/**
 * The places an operator works, as data. The sidebar links on desktop
 * and the tab bar on a phone both render this list, so they cannot drift.
 */
export type SectionId = "concepts" | "review" | "library" | "request" | "bookshelf";

export interface StudioSection {
  id: SectionId;
  path: string;
  labelKey: (typeof strings.studio.sections)[SectionId];
  icon: ReactNode;
}

export const SECTIONS: readonly StudioSection[] = [
  { id: "concepts", path: "/concepts", labelKey: strings.studio.sections.concepts, icon: <BookDashed aria-hidden="true" /> },
  { id: "review", path: "/review", labelKey: strings.studio.sections.review, icon: <PencilLine aria-hidden="true" /> },
  { id: "library", path: "/library", labelKey: strings.studio.sections.library, icon: <PanelsTopLeft aria-hidden="true" /> },
  { id: "bookshelf", path: "/bookshelf", labelKey: strings.studio.sections.bookshelf, icon: <LibraryBig aria-hidden="true" /> },
  { id: "request", path: "/request", labelKey: strings.studio.sections.request, icon: <FilePlus2 aria-hidden="true" /> },
];

export const SETTINGS_PATH = "/settings";

export function sectionForPath(pathname: string): SectionId | null {
  return SECTIONS.find((section) => pathname === section.path || pathname.startsWith(`${section.path}/`))?.id ?? null;
}
