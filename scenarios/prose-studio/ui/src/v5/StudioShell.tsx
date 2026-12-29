import { Suspense, useRef } from "react";
import { Link, NavLink, Outlet, ScrollRestoration } from "react-router-dom";
import { Menu, Plus, Search, X } from "lucide-react";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTheme } from "../theme/useTheme";
import { useManuscriptSize } from "./settings/useManuscriptSize";
import "./styles/style.css";
import "./styles/editor.css";
import "./styles/docx.css";
import "./styles/training.css";
import "./styles/proof.css";
import "./styles/library.css";
import "./styles/collect.css";
import "./styles/settings.css";
import "./styles/revision.css";
import "./styles/shell.css";

export function StudioShell() {
  const menu = useRef<HTMLDialogElement>(null);
  const { t } = useTranslation();
  const labels = strings.studioNav;
  const { choice, setTheme } = useTheme();
  useManuscriptSize();
  const day = choice === "light";
  const destinations = [
    ["/", t(labels.library)],
    ["/training", t(labels.training)],
    ["/settings", t(labels.settings)],
  ] as const;
  function toggleTheme() {
    setTheme(day ? "dark" : "light");
  }
  const themeLabel = day ? "☾ " + t(labels.night) : "☼ " + t(labels.day);
  return (
    <div className={day ? "v5 day" : "v5"}>
      <header className="mast">
        <Link to="/" className="brand" data-testid={selectors.app.title}>
          <i aria-hidden>¶</i> {t(strings.app.title)}
        </Link>
        <nav
          data-testid={selectors.studio.navigation}
          aria-label={t(strings.layout.sidebarLabel)}
        >
          {destinations.map(([to, label]) => (
            <NavLink key={to} to={to} className="nav">
              {label}
            </NavLink>
          ))}
        </nav>
        <Link
          data-testid={selectors.studio.search}
          to="/?search=1"
          className="push"
          aria-label={t(labels.search)}
        >
          <Search size={18} />
          <span className="wide">{t(labels.search)}</span>
        </Link>
        <button
          data-testid={selectors.studio.theme}
          className="wide"
          onClick={toggleTheme}
        >
          {themeLabel}
        </button>
        <Link
          data-testid={selectors.studio.newPiece}
          to="/new"
          className="primary"
        >
          <Plus size={18} />
          {t(labels.new)}
        </Link>
        <button
          data-testid={selectors.studio.menu}
          className="mobile"
          aria-label={t(labels.menu)}
          onClick={() => menu.current?.showModal()}
        >
          <Menu size={20} />
        </button>
      </header>
      <dialog className="studioMenu" ref={menu} aria-label={t(labels.menu)}>
        <form method="dialog">
          <button aria-label={t(labels.close)}>
            <X size={20} />
          </button>
        </form>
        {destinations.map(([to, label]) => (
          <NavLink key={to} to={to} onClick={() => menu.current?.close()}>
            {label}
          </NavLink>
        ))}
        <button onClick={toggleTheme}>{themeLabel}</button>
      </dialog>
      <Suspense fallback={<p role="status">{t(labels.loading)}</p>}>
        <Outlet />
      </Suspense>
      <ScrollRestoration />
    </div>
  );
}
