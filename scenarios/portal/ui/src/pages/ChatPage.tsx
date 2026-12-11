import { useEffect, useMemo } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { MessageSquareText, PanelsTopLeft, Search } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { validateApplicationTarget, type ApplicationTarget } from "../api/applications";
import { useStudioSession } from "../features/surfaces/StudioSession";

type ChatRouteState = { draft?: string; chatId?: string; application?: ApplicationTarget };

function parseRouteState(value: unknown): ChatRouteState {
  if (!value || typeof value !== "object") return {};
  const record = value as Record<string, unknown>;
  const application = validateApplicationTarget(record.application)?.target;
  return {
    ...(typeof record.draft === "string" ? { draft: record.draft } : {}),
    ...(typeof record.chatId === "string" ? { chatId: record.chatId } : {}),
    ...(application ? { application } : {}),
  };
}

export function ChatPage() {
  const location = useLocation();
  const navigate = useNavigate();
  const { t } = useTranslation();
  const state = useMemo(() => parseRouteState(location.state), [location.state]);
  const studioSession = useStudioSession();
  useEffect(() => {
    if (state.chatId) studioSession.selectConversation(state.chatId);
    if (state.application) studioSession.openApplication(state.application);
    if (state.draft !== undefined) studioSession.setDraft(state.draft);
  }, [state.application, state.chatId, state.draft, studioSession.openApplication, studioSession.selectConversation, studioSession.setDraft]);
  return <section className="studio-chat-page" data-testid={selectors.pages.chat} aria-labelledby="studio-chat-heading">
    <header className="studio-page-heading">
      <div><p className="studio-eyebrow"><MessageSquareText size={14} aria-hidden /> {t(strings.studio.chatEyebrow)}</p><h1 id="studio-chat-heading">{t(strings.studio.chatHeading)}</h1><p>{t(strings.studio.chatDescription)}</p></div>
      <div className="studio-page-actions">
        <Button  type="button" variant="secondary" data-testid={selectors.studio.chatSearchAction} onClick={studioSession.requestSearchFocus}><Search size={15} aria-hidden /> {t(strings.studio.sidebarSearch)}</Button>
        <Button  type="button" variant="secondary" data-testid={selectors.studio.chatAppsAction} onClick={() => navigate("/apps")}><PanelsTopLeft size={15} aria-hidden /> {t(strings.studio.browseApps)}</Button>
      </div>
    </header>
  </section>;
}
