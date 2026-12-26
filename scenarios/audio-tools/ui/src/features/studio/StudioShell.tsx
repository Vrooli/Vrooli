import { useEffect, useRef } from "react";
import { NavLink, Outlet } from "react-router-dom";
import { ChevronDown, Check } from "lucide-react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useStudioConfig } from "./studioState";
import "./studio.css";

function WaveMark() {
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M3 10h1.5M6.5 6v8M10 3.5v13M13.5 7v6M17 10h-1.5" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
    </svg>
  );
}

const MORE_LINKS = [
  { to: "/diagnostics", labelKey: strings.studio.shell.diagnostics },
  { to: "/dictation-studio", labelKey: strings.studio.shell.dictationStudio },
  { to: "/voices", labelKey: strings.studio.shell.voiceMapping },
  { to: "/configuration", labelKey: strings.studio.shell.routingKeys },
  { to: "/status", labelKey: strings.studio.shell.status },
  { to: "/usage", labelKey: strings.studio.shell.usage },
  { to: "/docs", labelKey: strings.studio.shell.docs },
];

export function StudioShell() {
  const { t } = useTranslation();
  const { config } = useStudioConfig();
  const moreRef = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && moreRef.current?.open) {
        moreRef.current.open = false;
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);
  return (
    <div className="studio-app">
      <a className="st-skip" href="#studio-main">{t(strings.studio.common.skipToContent)}</a>
      <header className="st-header">
        <div className="st-header-inner">
          <NavLink to="/" className="st-brand" aria-label={t(strings.studio.shell.homeAria)}>
            <span className="st-brand-mark"><WaveMark /></span>
            <span>{t(strings.studio.shell.brand)}</span>
          </NavLink>
          <span className="st-header-spacer" />
          <nav className="st-nav" aria-label={t(strings.studio.shell.navAria)}>
            <NavLink to="/" end className="st-nav-link">{t(strings.studio.shell.home)}</NavLink>
            <NavLink to="/setup" className="st-nav-link">
              {config.completed ? (
                <span className="st-row" style={{ gap: 4 }}>
                  <Check size={14} aria-hidden="true" />
                  {t(strings.studio.shell.setup)}
                </span>
              ) : t(strings.studio.shell.setup)}
            </NavLink>
            <details className="st-more" ref={moreRef}>
              <summary>
                {t(strings.studio.shell.more)} <ChevronDown size={14} aria-hidden="true" />
              </summary>
              <div className="st-more-menu">
                <span className="st-more-label">{t(strings.studio.shell.advanced)}</span>
                {MORE_LINKS.map((link) => (
                  <a key={link.to} href={link.to}>{t(link.labelKey)}</a>
                ))}
              </div>
            </details>
          </nav>
        </div>
      </header>
      <main id="studio-main" className="st-main">
        <Outlet />
      </main>
    </div>
  );
}

export function StudioSetupFrame({ children }: { children: React.ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className="studio-app">
      <a className="st-skip" href="#studio-main">{t(strings.studio.common.skipToContent)}</a>
      <header className="st-header">
        <div className="st-header-inner">
          <NavLink to="/" className="st-brand" aria-label={t(strings.studio.shell.homeAria)}>
            <span className="st-brand-mark"><WaveMark /></span>
            <span>{t(strings.studio.shell.brand)}</span>
          </NavLink>
          <span className="st-header-spacer" />
          <NavLink to="/" className="st-nav-link">{t(strings.studio.common.allJobs)}</NavLink>
        </div>
      </header>
      <main id="studio-main" className="st-main st-main--setup">
        {children}
      </main>
    </div>
  );
}
