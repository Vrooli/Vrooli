/**
 * Connects this machine to the user's Vrooli account from wherever they are.
 *
 * Both entry points ("Buy credits" and "I have an account") lead to the same
 * place: the deployed Vrooli sign-in, which creates the account when it is
 * new. Only the way back differs by where the browser is:
 *
 * - On this machine (desktop shell or a loopback address) sign-in returns by
 *   redirect, so the page navigates away and comes back; the saved intent
 *   reopens the sheet with the amount the user picked.
 * - Anywhere else (a phone on the tunnel) the server begins a hosted approval.
 *   The user approves in a Vrooli tab while this sheet waits and polls, so the
 *   workspace never navigates away. No credential reaches the browser.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { canStartMachineSignIn } from "../../lib/auth";
import { useAuthStore } from "../../stores/authStore";
import { errorReference } from "../../lib/errors";
import { MachineConnectError, machineConnect } from "../../api/machineConnect";
import { clearIntent, saveIntent, type ConnectPurpose } from "./continuationIntent";

export type ConnectPhase =
  | { phase: "idle" }
  | { phase: "leaving" }
  | { phase: "approving"; reference: string; url: string; expiresAt: number }
  | { phase: "failed"; message: string; reference?: string };

export interface ConnectRequest { purpose: ConnectPurpose; amount_cents?: number; currency?: string }

const MESSAGES = {
  unregistered: "Connecting from this device isn't set up on this computer yet. Open Aquila on the computer itself to sign in, or ask its owner to enable remote connection.",
  expired: "The approval link expired before it was used. Start again — it only takes a moment.",
  denied: "The connection was declined on Vrooli. Nothing changed.",
  not_owner: "Only the owner of this workspace can connect this computer to an account.",
  rejected: "Vrooli refused this request. Start again from here.",
  unavailable: "Connecting is temporarily unavailable. Try again in a moment.",
} as const;

export function useAccountConnect(workspace: string, onConnected: () => void, { remember = true }: { remember?: boolean } = {}) {
  const signIn = useAuthStore((state) => state.signIn);
  const [state, setState] = useState<ConnectPhase>({ phase: "idle" });
  const redirect = canStartMachineSignIn();
  const poll = useRef<number | undefined>(undefined);
  const connected = useRef(onConnected);
  connected.current = onConnected;

  const fail = useCallback((key: keyof typeof MESSAGES) => {
    clearIntent();
    setState({ phase: "failed", message: MESSAGES[key] });
  }, []);

  const settle = useCallback((status: string) => {
    if (status === "connected") { setState({ phase: "idle" }); connected.current(); return true; }
    if (status === "expired" || status === "denied" || status === "unregistered") { fail(status); return true; }
    if (status === "disconnected") { fail("expired"); return true; }
    return false;
  }, [fail]);

  // While an approval is open in another tab, ask the server whether it landed.
  const approving = state.phase === "approving";
  useEffect(() => {
    if (!approving) return;
    const controller = new AbortController();
    const check = () => {
      void machineConnect(workspace, "resume", controller.signal).then((view) => {
        if (view.status === "pending") { setState({ phase: "approving", reference: view.reference, url: view.approvalUrl, expiresAt: view.expiresAt }); return; }
        settle(view.status);
      }).catch((cause: unknown) => { if (!controller.signal.aborted) fail(cause instanceof MachineConnectError ? cause.reason : "unavailable"); });
    };
    poll.current = window.setInterval(check, 5_000);
    const onVisible = () => { if (document.visibilityState === "visible") check(); };
    document.addEventListener("visibilitychange", onVisible);
    return () => { controller.abort(); window.clearInterval(poll.current); document.removeEventListener("visibilitychange", onVisible); };
  }, [approving, fail, settle, workspace]);

  const start = useCallback((request: ConnectRequest) => {
    if (remember) saveIntent({ session_id: workspace, ...request });
    if (redirect) {
      setState({ phase: "leaving" });
      void signIn().then((error) => {
        if (!error) return;
        clearIntent();
        setState({ phase: "failed", message: [error.message, error.recovery].filter(Boolean).join(" "), reference: errorReference(error) });
      });
      return;
    }
    // Open the tab inside the tap so phone browsers allow it.
    const tab = window.open("", "_blank");
    setState({ phase: "leaving" });
    void machineConnect(workspace, "begin").then((view) => {
      if (view.status === "pending") {
        if (tab) { tab.opener = null; tab.location.href = view.approvalUrl; } else { window.location.assign(view.approvalUrl); }
        setState({ phase: "approving", reference: view.reference, url: view.approvalUrl, expiresAt: view.expiresAt });
        return;
      }
      tab?.close();
      settle(view.status);
    }).catch((cause: unknown) => {
      tab?.close();
      fail(cause instanceof MachineConnectError ? cause.reason : "unavailable");
    });
  }, [fail, redirect, remember, settle, signIn, workspace]);

  /** After a reload mid-approval, pick the pending request back up. */
  const resume = useCallback(() => {
    if (redirect) return;
    void machineConnect(workspace, "resume").then((view) => {
      if (view.status === "pending") setState({ phase: "approving", reference: view.reference, url: view.approvalUrl, expiresAt: view.expiresAt });
      else if (view.status === "connected") connected.current();
    }).catch(() => {});
  }, [redirect, workspace]);

  const cancel = useCallback(() => {
    clearIntent();
    setState({ phase: "idle" });
    void machineConnect(workspace, "cancel").catch(() => {});
  }, [workspace]);

  return { state, start, cancel, resume };
}
