import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { MessageSquare } from "lucide-react";
import { isApplicationStopped, listApplications } from "../api/applications";
import { listChats } from "../api/chat";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useChatAccess } from "../features/chat/ChatAccount";
import { usePinnedApplications } from "../features/surfaces/ApplicationLibrary";

/** Portal-owned navigation helpers; the app and chat records remain owner data. */
export function StudioSidebarSections() {
  const { t } = useTranslation();
  const access = useChatAccess();
  const chats = useQuery({
    queryKey: ["studio-sidebar-chats", access?.actor ?? "legacy"],
    queryFn: () => listChats(access),
    staleTime: 30_000,
    retry: false,
  });
  const catalog = useQuery({
    queryKey: ["application-library"],
    queryFn: ({ signal }) => listApplications(signal),
    staleTime: 15_000,
    retry: false,
  });
  const { pinned, toggle, isLoading: pinsLoading, isUpdating: pinsUpdating, error: pinsError, requiresAuthentication: pinsRequireAuthentication } = usePinnedApplications();

  const recent = (chats.data?.chats ?? []).slice(0, 5);

  return <div className="studio-sidebar-sections" data-testid={selectors.studio.sidebarSections}>
    <section className="studio-sidebar-section" aria-labelledby="studio-sidebar-pinned-heading" data-testid={selectors.studio.sidebarPinned}>
      <div className="studio-sidebar-section-heading"><h2 id="studio-sidebar-pinned-heading">{t(strings.studio.pinnedApps)}</h2><Link to="/apps" aria-label={t(strings.studio.browseApps)} data-testid={selectors.studio.sidebarBrowseApps}>+</Link></div>
      {pinsRequireAuthentication && <p role="status" className="studio-sidebar-empty">{t(strings.appLibrary.pinsAccountRequired)}</p>}
      {!pinsRequireAuthentication && pinsLoading && <p role="status" className="studio-sidebar-empty">{t(strings.appLibrary.pinsLoading)}</p>}
      {!pinsRequireAuthentication && pinsError && <p role="status" className="studio-sidebar-empty">{t(strings.appLibrary.pinsUnavailable)}</p>}
      {!pinsRequireAuthentication && !pinsLoading && !pinsError && pinned.length === 0 && <p className="studio-sidebar-empty">{t(strings.studio.noPinnedApps)}</p>}
      {pinned.length > 0 && <ul>{pinned.slice(0, 3).map(scenario => {
        const app = catalog.data?.applications.find(application => application.scenario === scenario);
        return <li key={scenario} className="studio-sidebar-pinned-item"><Link to={`/apps/${encodeURIComponent(scenario)}`} aria-label={app?.label ?? scenario}>{app?.label ?? scenario}</Link><span>{app ? t(app.runtimeState === "running" ? strings.appLibrary.running : isApplicationStopped(app.runtimeState) ? strings.appLibrary.stopped : strings.appLibrary.unknown) : t(strings.studio.pinnedUnavailable)}</span><RclButton type="button" aria-label={t(strings.studio.unpinApp, { name: app?.label ?? scenario })} onClick={() => toggle(scenario)} disabled={pinsLoading || pinsUpdating || pinsRequireAuthentication || Boolean(pinsError)}>−</RclButton></li>;
      })}</ul>}
    </section>

    <div className="studio-sidebar-section studio-sidebar-recent" data-testid={selectors.studio.sidebarRecent}>
      <div className="studio-sidebar-section-heading"><h2 id="studio-sidebar-recent-heading">{t(strings.studio.recentConversations)}</h2><Link to="/chat" aria-label={t(strings.studio.continueChat)}><MessageSquare size={14} aria-hidden /></Link></div>
      {chats.isPending && <p role="status" className="studio-sidebar-empty">{t(strings.studio.loadingRecent)}</p>}
      {chats.isError && <p role="status" className="studio-sidebar-empty">{t(strings.studio.historyUnavailable)}</p>}
      {!chats.isPending && !chats.isError && recent.length === 0 && <p className="studio-sidebar-empty">{t(strings.studio.emptyHistory)}</p>}
      {recent.length > 0 && <ul>{recent.map(chat => <li key={chat.id}><Link to="/chat" state={{ chatId: chat.id }} data-testid={selectors.studio.sidebarRecentChat({ id: chat.id })}>{chat.title || t(strings.studio.untitledConversation)}</Link></li>)}</ul>}
    </div>
  </div>;
}
