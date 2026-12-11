import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { CalendarDays } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";

import { getWorkspaceSession, type WorkspaceSession } from "../../api/access";
import { bindWorkspace, WORKSPACE_RECHECK_EVENT } from "../../api/client";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { SessionContext, useWorkspaceSession } from "./workspaceSession";
import "./workspace-access.css";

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

  return (
    <main className="planner-access" aria-labelledby="planner-access-heading">
      <div className="planner-access-panel">
        <CalendarDays className="planner-access-icon" size={24} aria-hidden="true" />
        <h1 id="planner-access-heading">{t(strings.app.title)}</h1>
        {checking || session === undefined ? (
          <p role="status">{t(strings.workspaceAccess.checking)}</p>
        ) : (
          <>
            <p role="status">{t(message ?? strings.workspaceAccess.workspaceUnavailable)}</p>
            <Button type="button" variant="secondary" onClick={() => checkSession(true)}>{t(strings.workspaceAccess.retryStatus)}</Button>
          </>
        )}
      </div>
    </main>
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
  return <section className="planner-account" aria-labelledby="planner-account-heading">
    <div>
      <h2 id="planner-account-heading">{t(strings.workspaceAccess.account)}</h2>
      <p>{session.email ? t(strings.workspaceAccess.signedInAs, { email: session.email }) : t(strings.workspaceAccess.sessionActive)}</p>
    </div>
  </section>;
}
