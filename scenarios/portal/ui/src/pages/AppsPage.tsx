import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Link, useNavigate } from "react-router-dom";
import { ArrowUpRight, PanelsTopLeft } from "lucide-react";
import { ApplicationLibrary } from "../features/surfaces/ApplicationLibrary";
import { SurfaceCatalog } from "../features/surfaces/SurfaceCatalog";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import type { ApplicationTarget } from "../api/applications";
import { useStudioSession } from "../features/surfaces/StudioSession";

export function AppsPage() {
  const navigate = useNavigate();
  const studioSession = useStudioSession();
  const { t } = useTranslation();
  const openInChat = (application: ApplicationTarget) => {
    navigate("/chat", { state: { chatId: studioSession.selectedChatId, application } });
  };
  return <section className="studio-apps-page" data-testid={selectors.pages.apps} aria-labelledby="studio-apps-heading">
    <header className="studio-page-heading">
      <div><p className="studio-eyebrow"><PanelsTopLeft size={14} aria-hidden /> {t(strings.studio.appsEyebrow)}</p><h1 id="studio-apps-heading">{t(strings.appLibrary.title)}</h1><p>{t(strings.appLibrary.description)}</p></div>
        <div className="studio-page-actions">
        <Link className="studio-text-link" data-testid={selectors.studio.appsConnectedSurfacesAction} to="/apps#connected-surfaces" onClick={event => {
          event.preventDefault();
          navigate("/apps#connected-surfaces");
          requestAnimationFrame(() => document.getElementById("connected-surfaces")?.scrollIntoView({
            behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth",
            block: "start",
          }));
        }}>{t(strings.studio.connectedSurfaces)} <ArrowUpRight size={15} aria-hidden /></Link>
        <RclButton type="button" className="studio-text-link" data-testid={selectors.studio.appsChatAction} onClick={() => navigate("/chat")}>{t(strings.studio.continueChat)}</RclButton>
      </div>
    </header>
    <ApplicationLibrary onOpenInChat={openInChat} layout="gallery" />
    <section id="connected-surfaces" className="studio-connected-surfaces" aria-labelledby="connected-surfaces-heading"><div className="studio-section-heading"><div><p className="studio-eyebrow">{t(strings.studio.ownerIntegrations)}</p><h2 id="connected-surfaces-heading">{t(strings.studio.connectedSurfaces)}</h2></div></div><SurfaceCatalog /></section>
  </section>;
}
