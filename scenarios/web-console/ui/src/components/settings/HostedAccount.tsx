import { AccountSurface } from "./horizon/AccountSurface";
import { useLayoutEffect, useMemo, useRef, useSyncExternalStore, useState, type ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { createHostedAccount } from "@vrooli/api-base/hosted-account";
import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/client";

const messages = {
  expired: "This connection expired. Sign in again to reconnect.",
  revoked: "Access was revoked. Sign in again to reconnect.",
  denied: "Sign-in was declined. You can start again.",
  disconnected: "Sign in to check your plan and credits.",
  pending: "Match this reference in your browser, approve access, then return here.",
  connected: "Connected",
};

// The parent keys this boundary by live pane. No account data or approval link
// survives a workspace switch. The server owns the pending request.
export function HostedAccount({ workspace, name, children, plans }: { plans?: ReactNode; workspace: string; name: string; children: ReactNode }) {
  const [machineOpened, setMachineOpened] = useState(false);
  const account = useMemo(() => createHostedAccount(buildApiUrl("/api/v1/auth/hosted/account", { baseUrl: API_BASE }), workspace), [workspace]);
  const { view, failed, busy, disconnectFailed } = useSyncExternalStore(account.subscribe, account.getSnapshot);
  const actions = useRef<HTMLDivElement>(null);
  function run(action: Parameters<typeof account.run>[0]) {
    // Keep keyboard focus in a stable place while the old controls unmount.
    const group = actions.current;
    if (group?.contains(document.activeElement)) group.focus({ preventScroll: true });
    return account.run(action);
  }
  useLayoutEffect(() => {
    const group = actions.current;
    if (!busy && group && document.activeElement === group) {
      group.querySelector<HTMLElement>("a[href], button:enabled")?.focus();
    }
  }, [busy, view, failed]);
  if (view?.status === "unsupported") return <div className="space-y-4">
    <p role="status" data-testid="workspace-account-status">Workspace sign-in isn’t enabled on this installation. You can still use local terminals and your own provider keys.</p>
    {children}
  </div>;
  const linked = view?.status === "connected" || view?.status === "pending";
  return <div className="space-y-4">
    <AccountSurface compact={linked} title={view?.status === "connected" ? "Your account" : "Workspace access"}>
    <Card>
      <CardHeader className="p-5">
        <CardTitle as="h3" className="break-words text-lg font-semibold">Vrooli account · {name}</CardTitle>
        <CardDescription>View your plan and credits for one hour. This connection can’t spend credits.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4 p-5 pt-0">
        <div role="status" data-testid="workspace-account-status">
          {view ? messages[view.status] : busy && "Checking account…"}
          {view?.status === "pending" && <p className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-wc-default bg-wc-surface-input px-4 py-3">
            <span className="text-sm text-wc-text-secondary">Request</span>
            <code className="font-mono text-lg font-semibold tracking-widest">{new URL(view.url).hash.slice(1, 9)}</code>
          </p>}
          {view?.status === "connected" && <>
            {view.reference && <p className="text-sm text-wc-text-secondary">Approved request <code className="font-mono tracking-wider">{view.reference}</code></p>}
            <p className="break-words">{view.plan || "Plan unavailable"} · {view.subscription || "Status unavailable"}</p>
            <p className="mt-2 break-words text-lg font-semibold tabular-nums">{view.balance}</p>
            <p className="mt-1 text-sm text-wc-text-secondary">Read-only access ends at <time dateTime={new Date(view.expires).toISOString()}>{new Date(view.expires).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"})}</time></p>
          </>}
        </div>
        {failed && <p role="alert" data-testid="workspace-account-error">{disconnectFailed
          ? "We couldn’t confirm the disconnect. Access may still be active. Check your connection and retry."
          : "We couldn’t verify this connection. Check that you own this live session and try again."}</p>}
        <div ref={actions} role="group" aria-label="Workspace account actions" tabIndex={-1} className="flex flex-wrap items-center gap-3">
          {view?.status === "pending" && <a data-testid="workspace-account-approval" href={view.url} target="_blank" rel="noopener noreferrer" className="inline-flex min-h-11 w-full items-center justify-center rounded-full bg-[var(--color-primary)] px-4 text-sm font-semibold text-[var(--color-primary-foreground)] focus-visible:outline focus-visible:outline-offset-4">Continue in browser</a>}
          {disconnectFailed
            ? <Button disabled={!!busy} onClick={() => void run("disconnect")}>Retry disconnect</Button>
            : linked || failed
            ? <Button variant={view?.status === "pending" ? "secondary" : "primary"} disabled={!!busy} onClick={() => void run("resume")}>{failed ? "Retry" : "Refresh"}</Button>
            : view && <Button onClick={() => void run("begin")} disabled={!!busy}>Sign in to Vrooli</Button>}
          {linked && <Button variant="ghost" disabled={busy === "disconnect"} onClick={() => void run("disconnect")}>{view.status === "pending" ? "Cancel sign-in" : "Disconnect"}</Button>}
        </div>
      </CardContent>
    </Card>
    {plans}
    </AccountSurface>
    <details onToggle={event => { if (event.currentTarget.open) setMachineOpened(true); }}>
      <summary className="cursor-pointer py-3">Machine subscription and provider keys</summary>
      {machineOpened && children}
    </details>
  </div>;
}
