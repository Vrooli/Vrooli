import { Link, MemoryRouter, Outlet, Route, Routes, useLocation } from "react-router-dom";
import { ChatPage } from "../pages/ChatPage";
import { HomePage } from "../pages/HomePage";
import { AppsPage } from "../pages/AppsPage";
import { ChatWorkspace } from "../features/chat/ChatWorkspace";
import { ChatAccountProvider } from "../features/chat/ChatAccount";
import { AgentTasksProvider } from "../features/chat/useAgentTask";
import { StudioSessionProvider, useStudioSession } from "../features/surfaces/StudioSession";
import { selectors } from "../consts/selectors";

export function StudioRouteHarness({ initialEntries = ["/"] }: { initialEntries?: string[] }) {
  return <StudioRouteTestRouter initialEntries={initialEntries} />;
}

function StudioRouteContent() {
  const location = useLocation();
  const session = useStudioSession();
  return <>
    <nav aria-label="Studio test navigation">
      <Link data-testid={selectors.layout.navLink({ key: "home" })} to="/">Home</Link>
      <Link data-testid={selectors.layout.navLink({ key: "chat" })} to="/chat">Chat</Link>
      <Link data-testid={selectors.layout.navLink({ key: "apps" })} to="/apps">Apps</Link>
    </nav>
    <Outlet />
    <div hidden={!location.pathname.startsWith("/chat")}>
      <ChatWorkspace activeChatId={session.selectedChatId} onConversationChange={session.selectConversation} draftValue={session.draft} onDraftChange={session.setDraft} applicationWidget={session.applicationWidget} onCloseApplicationWidget={session.closeApplication} />
    </div>
  </>;
}

export function StudioRouteTestRouter({ initialEntries = ["/"] }: { initialEntries?: string[] }) {
  return <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={initialEntries}>
    <ChatAccountProvider><StudioSessionProvider><AgentTasksProvider>
      <Routes><Route path="/" element={<StudioRouteContent />}>
        <Route index element={<HomePage />} />
        <Route path="chat" element={<ChatPage />} />
        <Route path="apps" element={<AppsPage />} />
      </Route></Routes>
    </AgentTasksProvider></StudioSessionProvider></ChatAccountProvider>
  </MemoryRouter>;
}
