import { Settings } from "lucide-react";
import type { ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";

import { Tabs } from "@vrooli/react-component-library/Tabs/1";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useBooks, useConcepts } from "../hooks/useStudioData";
import { useTranslation } from "../i18n";
import { BrandMark } from "./BrandMark";
import { SECTIONS, SETTINGS_PATH, type SectionId } from "./sections";

interface StudioFrameProps {
  section: SectionId | null;
  /** The section's collection, shown in the sidebar on desktop. */
  list: ReactNode;
  listLabel: string;
  /** Whether the route names one item; on a phone the list and the detail are separate screens. */
  hasDetail: boolean;
  /** Which pane a phone shows when no item is selected. The bookshelf is its own list. */
  phoneRoot?: "list" | "main";
  children: ReactNode;
}

/**
 * Two panes on desktop: a sidebar holding the brand, the section tabs and the
 * active section's list, then the working surface. One pane at a time on a
 * phone, chosen by `hasDetail`; the phone tab bar replaces the sidebar tabs.
 */
export function StudioFrame({ section, list, listLabel, hasDetail, phoneRoot = "list", children }: StudioFrameProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const concepts = useConcepts();
  const books = useBooks();
  const counts: Record<SectionId, number | undefined> = {
    concepts: concepts.data?.counts.concepts,
    review: concepts.data ? concepts.data.counts.awaiting + concepts.data.counts.attention : undefined,
    bookshelf: books.data?.counts.books,
  };
  const phonePane = hasDetail || phoneRoot === "main" ? "main" : "list";

  return (
    <div className="studio-frame" data-phone-pane={phonePane} data-section={section ?? "settings"}>
      <aside className="studio-sidebar" aria-label={listLabel} data-testid={selectors.studio.sidebar}>
        <header className="studio-brand">
          <Link to="/" className="studio-brand-link">
            <span className="studio-brand-mark"><BrandMark /></span>
            <span className="studio-brand-name" data-testid={selectors.app.title}>{t(strings.app.title)}</span>
          </Link>
          <Link to={SETTINGS_PATH} className="studio-icon-link" aria-label={t(strings.studio.settings)} data-testid={selectors.studio.settingsLink}>
            <Settings aria-hidden="true" />
          </Link>
        </header>
        <div className="studio-section-tabs">
          <Tabs
            variant="segmented"
            density="compact"
            mode="controlled"
            ariaLabel={t(strings.studio.sectionsLabel)}
            active={section ?? ""}
            onChange={(id) => {
              const target = SECTIONS.find((item) => item.id === id);
              if (target) navigate(target.path);
            }}
            itemTestId={(id) => selectors.studio.sectionTab({ section: id as SectionId })}
            items={SECTIONS.map((item) => ({
              id: item.id,
              label: t(item.labelKey),
              badge: counts[item.id] === undefined
                ? undefined
                : <span className="studio-tab-count" data-attention={item.id === "review" && (counts.review ?? 0) > 0}>{counts[item.id]}</span>,
            }))}
          />
        </div>
        <div className="studio-sidebar-body">{list}</div>
      </aside>
      <main id="studio-main" className="studio-main" tabIndex={-1} data-testid={selectors.studio.main}>
        {children}
      </main>
    </div>
  );
}
