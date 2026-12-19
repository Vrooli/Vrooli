import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { getWorkspaceSession, type WorkspaceSession } from "../../api/access";
import { bindWorkspace, WORKSPACE_RECHECK_EVENT } from "../../api/client";
import { StandaloneScreen } from "../../components/StandaloneScreen";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { SessionContext, useWorkspaceSession } from "./workspaceSession";

type AccessMessage = (typeof strings.workspaceAccess)[keyof typeof strings.workspaceAccess];

/** Owns admission to the app router and the lifetime of its private cache. */
export function WorkspaceAccess({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const [session, setSession] = useState<WorkspaceSession | null>();
  const [checking, setChecking] = useState(false);
  const [message, setMessage] = useState<AccessMessage | null>(null);
  const sessionRef = useRef<WorkspaceSession | null>();
  const inFlight = useRef<Promise<void>>();

  const updateSession = useCallback((next: WorkspaceSession | null) => {
    sessionRef.current = next;
    bindWorkspace(next?.workspace ?? null);
    setSession(next);
  }, []);

  const checkSession = useCallback((lockWorkspace = false) => {
    if (lockWorkspace) {
      bindWorkspace(null);
      setChecking(true);
    }
    if (inFlight.current) return;
    inFlight.current = getWorkspaceSession().then((next) => {
      if (sessionRef.current && !next) setMessage(strings.workspaceAccess.sessionExpired);
      else setMessage(null);
      updateSession(next);
    }).catch(() => {
      updateSession(null);
      setMessage(strings.workspaceAccess.statusUnavailable);
    }).finally(() => {
      inFlight.current = undefined;
      setChecking(false);
    });
  }, [updateSession]);

  useEffect(() => {
    checkSession();
    const onFocus = () => checkSession();
    const onUnauthorized = () => checkSession(true);
    const onRestore = (event: PageTransitionEvent) => { if (event.persisted) checkSession(true); };
    const onVisible = () => { if (document.visibilityState === "visible") checkSession(); };
    const timer = window.setInterval(() => {
      if (sessionRef.current && document.visibilityState === "visible") checkSession();
    }, 60_000);
    window.addEventListener("focus", onFocus);
    window.addEventListener("pageshow", onRestore);
    window.addEventListener(WORKSPACE_RECHECK_EVENT, onUnauthorized);
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("pageshow", onRestore);
      window.removeEventListener(WORKSPACE_RECHECK_EVENT, onUnauthorized);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [checkSession]);

  if (session && !checking) {
    return <Workspace key={session.workspace} session={session}>{children}</Workspace>;
  }

  // Before admission the gate stands alone over the sky, in the app's own dress.
  return (
    <StandaloneScreen labelledBy="planner-access-heading">
      <img src="public/icon-192.png" alt="" width={44} height={44} />
      <h1 id="planner-access-heading" className="serif">{t(strings.app.title)}</h1>
      {checking || session === undefined ? (
        <p className="muted" role="status">{t(strings.workspaceAccess.checking)}</p>
      ) : (
        <>
          <p className="muted" role="status">{t(message ?? strings.workspaceAccess.workspaceUnavailable)}</p>
          <button type="button" className="btn" onClick={() => checkSession(true)}>{t(strings.workspaceAccess.retryStatus)}</button>
        </>
      )}
    </StandaloneScreen>
  );
}

function Workspace({ session, children }: { session: WorkspaceSession; children: ReactNode }) {
  const [client] = useState(() => new QueryClient());
  useEffect(() => () => client.clear(), [client]);
  return <QueryClientProvider client={client}>
    <SessionContext.Provider value={session}>{children}</SessionContext.Provider>
  </QueryClientProvider>;
}

export function WorkspaceAccount() {
  const session = useWorkspaceSession();
  const { t } = useTranslation();
  if (!session || session.local) return null;
  return (
    <div className="set-row" role="group" aria-label={t(strings.workspaceAccess.account)}>
      <span className="lab">{t(strings.workspaceAccess.account)}
        <small>{session.email ? t(strings.workspaceAccess.signedInAs, { email: session.email }) : t(strings.workspaceAccess.sessionActive)}</small>
      </span>
    </div>
  );
}
