import { Settings } from "lucide-react";
import { Outlet, useLocation, useNavigate } from "react-router-dom";

import { BottomNav, type BottomNavItem } from "@vrooli/react-component-library/BottomNav/1";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useConcepts } from "../hooks/useStudioData";
import { useTranslation } from "../i18n";
import { SECTIONS, SETTINGS_PATH, sectionForPath } from "./sections";
import "./studio.css";

/**
 * Document-level chrome: the skip link and the phone tab bar. Each section
 * page lays out its own list and detail through `StudioFrame`, because what
 * the sidebar holds is the section's own collection.
 */
export function StudioShell() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const concepts = useConcepts();
  const current = sectionForPath(pathname);
  const waiting = (concepts.data?.counts.awaiting ?? 0) + (concepts.data?.counts.attention ?? 0);

  const items: BottomNavItem[] = [
    ...SECTIONS.map((section): BottomNavItem => ({
      id: section.id,
      label: t(section.labelKey),
      icon: section.icon,
      href: section.path,
      active: current === section.id,
      testId: selectors.studio.phoneTab({ section: section.id }),
      badge: section.id === "review" && waiting > 0
        ? { value: waiting, tone: "warning", label: t(strings.studio.reviewWaiting, { count: waiting }) }
        : undefined,
    })),
    {
      id: "settings",
      label: t(strings.studio.settings),
      icon: <Settings aria-hidden="true" />,
      href: SETTINGS_PATH,
      active: pathname === SETTINGS_PATH,
      testId: selectors.studio.phoneTab({ section: "settings" }),
    },
  ];

  return (
    <div className="studio-shell" data-testid={selectors.studio.shell}>
      <a className="studio-skip" href="#studio-main" data-testid={selectors.studio.skip}>{t(strings.studio.skipToContent)}</a>
      <div className="studio-shell-body">
        <Outlet />
      </div>
      <div className="studio-phone-nav">
        <BottomNav
          items={items}
          label={t(strings.studio.phoneNavigation)}
          presentation="flow"
          safeArea="inset"
          onItemSelect={(item, event) => {
            if (!item.href) return;
            event.preventDefault();
            navigate(item.href);
          }}
        />
      </div>
    </div>
  );
}
