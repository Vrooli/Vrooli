import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ArrowRight, MessageSquareText, Sparkles } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ApplicationLibrary } from "../features/surfaces/ApplicationLibrary";
import { ApplicationTiles } from "../features/surfaces/ApplicationTiles";
import { listChats, type Chat } from "../api/chat";
import { useChatAccess } from "../features/chat/ChatAccount";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import type { ApplicationTarget } from "../api/applications";
import { useStudioSession } from "../features/surfaces/StudioSession";

/** Studio Home: real Portal conversations and app inventory, with Chat as the primary action. */
export function HomePage() {
  const { t } = useTranslation();
  const access = useChatAccess();
  const navigate = useNavigate();
  const studioSession = useStudioSession();
  const [chats, setChats] = useState<Chat[]>([]);
  const [chatError, setChatError] = useState(false);

  useEffect(() => {
    let active = true;
    void listChats(access).then(result => {
      if (active) setChats(result.chats.slice(0, 3));
    }).catch(() => {
      if (active) setChatError(true);
    });
    return () => { active = false; };
  }, [access]);

  const openInChat = (application: ApplicationTarget) => {
    navigate("/chat", { state: { chatId: studioSession.selectedChatId, application } });
  };
  const startNewChat = (draft?: string) => {
    if (draft !== undefined) studioSession.setDraft(draft);
    studioSession.requestNewChat();
    navigate("/chat");
  };

  return <section className="studio-home" data-testid={selectors.pages.home} aria-labelledby="studio-home-heading">
    <div className="studio-home-hero" data-testid={selectors.studio.homeHero}>
      <div className="studio-home-copy">
        <p className="studio-eyebrow"><Sparkles size={14} aria-hidden /> {t(strings.app.title)}</p>
        <h1 id="studio-home-heading">{t(strings.studio.homeTitle)}<br /><span>{t(strings.studio.homeTitleSecondLine)}</span></h1>
        <p className="studio-home-description">{t(strings.studio.homeDescription)}</p>
        <RclButton type="button" className="studio-primary-link" data-testid={selectors.studio.homeStartChat} onClick={() => startNewChat()}><MessageSquareText size={17} aria-hidden /> {t(strings.studio.startChat)} <ArrowRight size={16} aria-hidden /></RclButton>
      </div>
      <div className="studio-home-composer-card">
        <div className="studio-composer-heading"><span className="studio-status-dot" /> <span>{t(strings.studio.ready)}</span></div>
        <RclButton type="button" data-testid={selectors.studio.homePrompt} className="studio-composer-prompt" onClick={() => startNewChat()}>{t(strings.studio.prompt)}</RclButton>
        <div className="studio-prompt-chips" aria-label={t(strings.studio.startersLabel)}>
          {[strings.studio.starterProject, strings.studio.starterScenario, strings.studio.starterNextStep].map(key => <Button  key={key} type="button" variant="secondary" size="sm" onClick={() => startNewChat(t(key))}>{t(key)}</Button>)}
        </div>
      </div>
      <div className="studio-home-collage" data-testid={selectors.studio.homeCollage} aria-label={t(strings.studio.homeAppsEyebrow)}>
        <ApplicationLibrary onOpenInChat={openInChat} layout="home" />
      </div>
    </div>

    <div className="studio-home-sections">
      <section className="studio-recent" aria-labelledby="recent-heading">
        <div className="studio-section-heading"><div><p className="studio-eyebrow" data-testid={selectors.studio.homeContinueEyebrow}>{t(strings.studio.recentEyebrow)}</p><h2 id="recent-heading">{t(strings.studio.recentConversations)}</h2></div><Link to="/chat">{t(strings.studio.continueChat)} <ArrowRight size={14} aria-hidden /></Link></div>
        {chatError ? <p role="status" className="studio-empty-note" data-testid={selectors.studio.homeHistoryUnavailable}>{t(strings.studio.historyUnavailable)}</p> : chats.length ? <ul className="studio-recent-list" data-testid={selectors.studio.recentConversationList}>{chats.map(chat => <li key={chat.id}><RclButton type="button" data-testid={selectors.studio.recentRowAction} onClick={() => navigate("/chat", { state: { chatId: chat.id } })}><span className="studio-recent-icon"><MessageSquareText size={17} aria-hidden /><span className="sr-only">{t(strings.studio.continueChat)}</span></span><span className="studio-recent-title">{chat.title || t(strings.studio.untitledConversation)}</span><ArrowRight size={15} aria-hidden /></RclButton></li>)}</ul> : <p className="studio-empty-note" data-testid={selectors.studio.homeHistoryEmpty}>{t(strings.studio.emptyHistory)}</p>}
      </section>
      <section className="studio-home-apps" aria-labelledby="home-apps-heading">
        <div className="studio-section-heading"><div><p className="studio-eyebrow">{t(strings.studio.homeAppsEyebrow)}</p><h2 id="home-apps-heading" className="sr-only">{t(strings.studio.findApp)}</h2></div><Link to="/apps">{t(strings.studio.browseApps)} <ArrowRight size={14} aria-hidden /></Link></div>
        <ApplicationTiles />
      </section>
    </div>
  </section>;
}
