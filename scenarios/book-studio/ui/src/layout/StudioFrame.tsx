import { Settings } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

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
 * Two panes on desktop: a sidebar holding the brand, the section links and the
 * active section's list, then the working surface. One pane at a time on a
 * phone, chosen by `hasDetail`; the phone tab bar replaces the sidebar links.
 */
export function StudioFrame({ section, list, listLabel, hasDetail, phoneRoot = "list", children }: StudioFrameProps) {
  const { t } = useTranslation();
  const concepts = useConcepts();
  const books = useBooks();
  const counts: Record<SectionId, number | undefined> = {
    concepts: concepts.data?.counts.concepts,
    review: concepts.data ? concepts.data.counts.awaiting + concepts.data.counts.attention : undefined,
    library: concepts.data?.counts.showcases,
    request: undefined,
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
        <nav className="studio-sections" aria-label={t(strings.studio.sectionsLabel)}>
          {SECTIONS.map(({ id, path, icon, labelKey }) => (
            <Link key={id} to={path} aria-current={section === id ? "page" : undefined}
              data-testid={selectors.studio.sectionTab({ section: id })}>
              {icon}{t(labelKey)}
              {counts[id] !== undefined && (
                <span className="studio-tab-count" data-attention={id === "review" && (counts.review ?? 0) > 0}>{counts[id]}</span>
              )}
            </Link>
          ))}
        </nav>
        <div className="studio-sidebar-body">{list}</div>
      </aside>
      <main id="studio-main" className="studio-main" tabIndex={-1} data-testid={selectors.studio.main}>
        {children}
      </main>
    </div>
  );
}
