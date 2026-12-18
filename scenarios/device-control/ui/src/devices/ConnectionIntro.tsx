import { Play, RefreshCw, ShieldCheck } from "lucide-react";
import { Link } from "react-router-dom";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { PlayableHero } from "./tour/Hero";
import "./entry.css";

export function StudioAccess({
  retry,
  checking,
  attempted,
}: {
  retry: () => void;
  checking: boolean;
  attempted: boolean;
}) {
  const { t } = useTranslation();
  const { access } = strings;
  return (
    <section
      className="studio-access welcome"
      aria-label={t(access.heading)}
      data-testid={selectors.pages.ownerAccess}
    >
      <div className="welcome-hero">
        <div className="stack">
          <h1>{t(strings.welcome.title)}</h1>
          <p>{t(access.subtitle)}</p>
          <div className="stack tight">
            <Link to="/example" className="button primary explore">
              <Play size={17} fill="currentColor" aria-hidden />
              {t(access.try)}
            </Link>
            <small>{t(access.tryHint)}</small>
          </div>
        </div>
        <PlayableHero />
      </div>

      <div className="access-options">
        <div className="row wrap">
          <h2 className="grow">{t(access.title)}</h2>
          <small className="row">
            <ShieldCheck size={16} aria-hidden />
            {t(access.private)}
          </small>
        </div>
        <div className="access-paths">
          <p role="status">{t(attempted ? access.unavailable : access.ready)}</p>
          <button onClick={retry} disabled={checking}>
            <RefreshCw size={16} aria-hidden />
            {t(checking ? access.checking : access.check)}
          </button>
        </div>
      </div>
    </section>
  );
}
