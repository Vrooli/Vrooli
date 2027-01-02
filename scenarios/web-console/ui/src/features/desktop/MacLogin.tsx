import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import type RFB from "@novnc/novnc";
import { LockKeyhole, ChevronRight } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { authenticatedLocalFetch } from "../../api/client";
import { MacLoginKeyboard } from "./MacLoginKeyboard";
import "./MacLogin.css";

const path = "/api/v1/desktop-bridge/mac-login";
const availability = {
  ready: "Use the account linked to this Mac. We’ll switch to desktop control when it’s ready.",
  account_locked: "The Mac has temporarily locked this account. Wait for it to allow sign-in again.",
  password_change_required: "The Mac requires a password change. Complete it with macOS before opening this screen.",
  account_policy: "The Mac has blocked sign-in for this account. Ask the Mac administrator to review its sign-in settings.",
  account_mismatch: "The Mac is running Bridge under a different account name. Update the linked account before signing in.",
  account_restricted: "On your Mac, open General → Sharing → Screen Sharing. Add your linked account under “Allow access for”.",
  sharing_off: "On this Mac, open System Settings → General → Sharing. Turn on Screen Sharing and allow only your account. Leave the VNC password option off.",
  unsupported: "This Mac needs Apple Screen Sharing with Mac account sign-in. Leave the VNC password option off.",
  unavailable: "We couldn’t reach Screen Sharing. Check that the Mac is online and try again.",
  busy: "Screen Sharing is in use. End the other session or try again shortly.",
  unlinked: "Link this Mac to Bridge before signing in.",
};
const messages = {
  ...availability,
  credentials: "",
  screen: "",
  checking: "Checking Screen Sharing…",
  connecting: "Connecting to the Mac…",
  authorizing: "Signing in…",
  denied: "Apple Screen Sharing declined this sign-in. The Mac didn’t give a reason.",
  changed: "The linked Mac account changed. Check it before signing in again.",
  limited: "The Mac has paused sign-in after several attempts. Wait before trying again.",
  interrupted: "The connection closed before the Mac confirmed sign-in. Check the connection before trying again.",
  client_error: "This browser couldn’t submit your sign-in. Reload the page and try again.",
  ended: "Screen Sharing ended. You can reconnect here.",
  expired: "The five-minute Screen Sharing session ended. You can reconnect here.",
  insecure: "Open Web Console over HTTPS or on localhost to sign in.",
};
type Phase = keyof typeof messages;
const titles: Partial<Record<Phase, string>> = {
  account_restricted: "Allow this account",
  account_locked: "Sign-in paused",
  account_policy: "Check Mac access",
  password_change_required: "Password change needed",
  denied: "Sign-in declined",
  limited: "Sign-in paused",
  sharing_off: "Turn on Screen Sharing",
};
// A local setting is only a hint. Apple decides whether this sign-in succeeds.
const sharing = {
  member: "",
  managed: "We couldn’t confirm control for this account in Remote Management.",
  managed_control: "Remote Management lists control for this account.",
  managed_observe: "Remote Management lists this account as view only.",
  managed_unassigned: "We found no direct control permission for this account. A group may still allow access.",
  no_group: "",
  unknown: "",
};
type Policy = keyof typeof sharing;
type Credentials = { username: string; password: string };
type Permit = { state: "ready"; ticket: string; account: string; policy: Policy; refreshAt: number };
type Receipt = Permit | { state: Exclude<keyof typeof availability, "ready"> };
type Status = { state: keyof typeof availability; policy?: Policy; review?: Review };
const reviewNotes = {
  paired: "Screen Sharing received the linked account name. The Mac didn’t say why it declined sign-in.",
  missing_name: "Screen Sharing received no account name. Leave the password alone and check the connection.",
  different_name: "Screen Sharing received a different name. Check the linked account before signing in again.",
  private: "The Mac hid the account name. We can’t tell why sign-in failed.",
  no_event: "No matching Screen Sharing refusal was visible in the last 30 minutes.",
  unavailable: "The Mac couldn’t check the last sign-in. Your access settings haven’t changed.",
};
type Review = keyof typeof reviewNotes;
type Attempt = {
  controller: AbortController;
  viewer?: RFB;
  permit?: Permit;
  clearCredentials?: () => void;
};

export type MacLoginStage = "signing-in" | "live" | "switching" | "fallback";
export interface MacLoginProps {
  nodeId: string;
  stage?: MacLoginStage;
  nativeHelp?: string;
  onStart: () => void;
  onConnect: () => void;
  onEnd: () => void;
  onCheck: () => void;
  onRetryNative: () => void;
}

function request(nodeId: string, confirmed: false | "review", signal: AbortSignal): Promise<Status>;
function request(nodeId: string, confirmed: true, signal: AbortSignal): Promise<Receipt>;
async function request(nodeId: string, confirmed: boolean | "review", signal: AbortSignal): Promise<Receipt | Status> {
  const started = performance.now();
  const response = await authenticatedLocalFetch(path, {
    signal, method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify(confirmed === "review" ? { nodeId, inspectFailure: true } : confirmed ? { nodeId, confirmed } : { nodeId }),
  });
  const result = await response.json() as (Status & Partial<Omit<Permit, "state">>) | null;
  if (typeof result?.state !== "string" || !Object.prototype.hasOwnProperty.call(availability, result.state)) return { state: "unavailable" };
  if (result.state !== "ready") return { state: result.state };
  if (!response.ok) return { state: "unavailable" };
  const policy = result.policy && Object.prototype.hasOwnProperty.call(sharing, result.policy) ? result.policy : "unknown";
  if (confirmed === "review") {
    const review = result.review && Object.prototype.hasOwnProperty.call(reviewNotes, result.review) ? result.review : "unavailable";
    return { state: "ready", review, policy };
  }
  if (!confirmed) return { state: "ready", policy };
  if (typeof result.account !== "string" || !result.account || new TextEncoder().encode(result.account).length > 63) return { state: "unlinked" };
  if (typeof result.ticket !== "string" || !result.ticket) return { state: "unavailable" };
  return { state: "ready", ticket: result.ticket, account: result.account, policy, refreshAt: started + 15_000 };
}

export function MacLogin({ nodeId, stage, nativeHelp, onStart, onConnect, onEnd, onCheck, onRetryNative }: MacLoginProps) {
  const [phase, setPhase] = useState<Phase>("checking");
  const [capsLock, setCapsLock] = useState(false);
  const [review, setReview] = useState<Review>();
  const [policy, setPolicy] = useState<Policy>("unknown");
  const [expiresAt, setExpiresAt] = useState(0);
  const [remaining, setRemaining] = useState(0);
  const target = useRef<HTMLDivElement>(null);
  const active = useRef<Attempt>();
  const preflight = useRef<AbortController>();
  const check = useCallback((inspectFailure = false) => {
    setReview(undefined);
    preflight.current?.abort();
    const controller = new AbortController();
    preflight.current = controller;
    setPhase("checking");
    const timer = window.setTimeout(() => {
      if (controller.signal.aborted) return;
      controller.abort();
      setPhase("unavailable");
    }, 15_000);
    controller.signal.addEventListener("abort", () => { window.clearTimeout(timer); }, { once: true });
    void request(nodeId, inspectFailure ? "review" : false, controller.signal).then(({ state, review, policy }) => {
      if (controller.signal.aborted) return;
      setReview(review);
      setPolicy(policy ?? "unknown");
      setPhase(state === "ready" && !window.isSecureContext ? "insecure" : state);
    }).catch(() => {
      if (!controller.signal.aborted) setPhase("unavailable");
    }).finally(() => { window.clearTimeout(timer); });
  }, [nodeId]);

  const dispose = useCallback(() => {
    const attempt = active.current;
    active.current = undefined;
    attempt?.controller.abort();
    attempt?.clearCredentials?.();
    attempt?.viewer?.disconnect();
  }, []);

  const end = useCallback((next: Phase) => {
    if (!active.current) return;
    dispose();
    setExpiresAt(0);
    setPhase(next);
    onEnd();
  }, [dispose, onEnd]);

  useEffect(() => {
    check();
    return () => {
      preflight.current?.abort();
      dispose();
    };
  }, [check, dispose]);

  useEffect(() => {
    const leave = () => { end("ended"); };
    window.addEventListener("pagehide", leave);
    return () => { window.removeEventListener("pagehide", leave); };
  }, [end]);

  useEffect(() => {
    if (!expiresAt) return;
    const tick = () => {
      const seconds = Math.ceil((expiresAt - Date.now()) / 1000);
      if (seconds <= 0) end("expired");
      else setRemaining(seconds);
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => { window.clearInterval(timer); };
  }, [expiresAt, end]);

  const start = async () => {
    if (active.current || !window.isSecureContext) return;
    const attempt: Attempt = { controller: new AbortController() };
    const { signal } = attempt.controller;
    active.current = attempt;
    setReview(undefined);
    setPhase("connecting");
    onStart();
    try {
      const granted = await request(nodeId, true, signal);
      if (signal.aborted) return;
      if (granted.state !== "ready") {
        end(granted.state);
        return;
      }
      attempt.permit = granted;
      setPolicy(granted.policy);
      setCapsLock(false);
      setPhase("credentials");
    } catch {
      if (!signal.aborted) end("unavailable");
    }
  };

  // Wait for the operator before contacting Apple's service. No screen
  // connection or remote login timer runs while the form is open.
  const connect = async (attempt: Attempt, permit: Permit, credentials: Credentials) => {
    const { signal } = attempt.controller;
    try {
      const [{ default: Viewer }, grant] = await Promise.all([
        import("@novnc/novnc"),
        performance.now() < permit.refreshAt ? permit : request(nodeId, true, signal),
      ]);
      if (signal.aborted || !target.current) return;
      if (grant.state !== "ready") {
        end(grant.state);
        return;
      }
      if (grant.account !== permit.account) {
        end("changed");
        return;
      }
      const stream = new URL(path + "/stream", location.origin);
      stream.protocol = location.protocol === "https:" ? "wss:" : "ws:";
      const viewer = new Viewer(target.current, stream.href, { shared: true, wsProtocols: ["binary", "vrooli." + grant.ticket] });
      attempt.viewer = viewer;
      viewer.scaleViewport = true;
      viewer.background = "#090f18";
      setExpiresAt(Date.now() + 300_000);
      let submitted = false;
      viewer.addEventListener("credentialsrequired", ({ detail }) => {
        if (signal.aborted || submitted) return;
        const types = detail.types;
        if (!Array.isArray(types) || types.length !== 2 || !types.includes("username") || !types.includes("password")) {
          end("unsupported");
          return;
        }
        submitted = true;
        try { viewer.sendCredentials(credentials); }
        catch { end("client_error"); }
      });
      viewer.addEventListener("securityfailure", ({ detail }) => {
        if (signal.aborted) return;
        if (detail.status === 2 || /too many|try again later|temporarily locked/i.test(detail.reason ?? "")) end("limited");
        else end(submitted ? "denied" : "unavailable");
      });
      viewer.addEventListener("disconnect", () => {
        if (signal.aborted) return;
        attempt.viewer = undefined;
        end(attempt.clearCredentials ? "interrupted" : "ended");
      });
      viewer.addEventListener("connect", () => {
        if (signal.aborted) return;
        if (!submitted || !attempt.clearCredentials) {
          end("unsupported");
          return;
        }
        attempt.clearCredentials();
        attempt.clearCredentials = undefined;
        setPhase("screen");
        onConnect();
      });
    } catch {
      if (!signal.aborted) end("unavailable");
    }
  };

  useEffect(() => {
    if (phase === "screen") active.current?.viewer?.focus();
  }, [phase]);

  useEffect(() => {
    if (phase !== "connecting" && phase !== "authorizing") return;
    const timeout = window.setTimeout(() => { end("unavailable"); }, 20_000);
    return () => { window.clearTimeout(timeout); };
  }, [end, phase]);

  const signIn = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const attempt = active.current;
    if (!attempt?.permit || attempt.clearCredentials) return;
    const permit = attempt.permit;
    const form = event.currentTarget;
    const password = form.elements.namedItem("password");
    if (!(password instanceof HTMLInputElement)) return;
    // noVNC truncates each ARD field at 63 UTF-8 bytes. Never submit a partial value.
    if (new TextEncoder().encode(password.value).length > 63) {
      password.setCustomValidity("Apple Screen Sharing allows up to 63 bytes in this field.");
      password.reportValidity();
      return;
    }
    const credentials = { username: permit.account, password: password.value };
    attempt.permit = undefined;
    password.value = "";
    // noVNC retains this exact object. Clear it on success, failure or disposal.
    attempt.clearCredentials = () => { credentials.username = ""; credentials.password = ""; };
    setPhase("authorizing");
    void connect(attempt, permit, credentials);
  };

  const cancel = () => { end("ready"); };
  const sendKey = useCallback((keysym: number) => { active.current?.viewer?.sendKey(keysym); }, []);
  const pending = phase === "connecting" || phase === "authorizing";
  const canReview = !review && (phase === "ready" || phase === "denied");
  const canStart = !review &&
    (phase === "ready" || phase === "changed" || phase === "interrupted" || phase === "ended" || phase === "expired");
  const help = (phase === "ready" || phase === "denied") && sharing[policy];
  const message = review ? reviewNotes[review] : phase === "ready" && help ? help : messages[phase];
  const title = review ? "Last sign-in" : titles[phase] ?? "Sign in remotely";
  return <div className="mac-login" data-private data-screen={phase === "screen" || undefined} data-html2canvas-ignore="true">
    <div ref={target} className="mac-login-display" aria-label="Mac screen" hidden={phase !== "screen"} />
    {phase === "screen" ? <div className="mac-login-bar">
      <span role="status">{stage === "switching" ? "Switching to desktop…" : stage === "fallback" ? "Using Screen Sharing" : nativeHelp ?? "Finish signing in on the Mac screen."}</span>
      <span aria-label="Screen Sharing time left">{Math.floor(remaining / 60)}:{String(remaining % 60).padStart(2, "0")}</span>
      <MacLoginKeyboard onKey={sendKey} />
      {stage === "fallback" && <Button type="button" variant="secondary" onClick={onRetryNative}>Retry desktop</Button>}
      <Button type="button" variant="secondary" onClick={cancel}>End session</Button>
    </div> : <div className="mac-login-content">
      <LockKeyhole size={30} aria-hidden />
      {phase === "credentials" ? <form className="mac-login-form" onSubmit={signIn} method="post">
        <h3>Sign in to your Mac</h3>
        <label className="mac-paired-account">Linked Mac account<input aria-label="Mac account name" data-private readOnly tabIndex={-1} name="username" autoComplete="username" value={active.current?.permit?.account ?? ""} /></label>
        <label>Password<input data-private autoFocus type="password" name="password" autoCapitalize="none" spellCheck={false} autoComplete="current-password" required enterKeyHint="go" onKeyUp={e => { setCapsLock(e.getModifierState("CapsLock")); }} onInput={(e) => { e.currentTarget.setCustomValidity(""); }} /></label>
        {capsLock && <span className="mac-password-hint" role="status">Caps Lock is on</span>}
        <div className="desktop-control-actions">
          <Button type="submit">Sign in</Button>
          <Button type="button" variant="ghost" onClick={cancel}>Cancel</Button>
        </div>
      </form> : <>
        <h3>{title}</h3>
        <p role="status">{message}</p>
        {help && <details className="mac-login-permissions">
          <summary><ChevronRight size={16} aria-hidden />Check Mac permissions</summary>
          {message !== help && <p>{help}</p>}
          <ol>
            <li>On the Mac, open <strong>System Settings → General → Sharing</strong>.</li>
            <li>Open the info button beside <strong>Remote Management</strong>.</li>
            <li>Check <strong>Observe</strong> and <strong>Control</strong> for the linked account.</li>
          </ol>
        </details>}
        <div className="desktop-control-actions mac-login-options">
          {pending ? <Button type="button" variant="secondary" onClick={cancel}>Cancel</Button> : <>
            {canStart && <Button className="mac-login-start" type="button" onClick={() => { void start(); }}>Sign in to Mac</Button>}
            {canReview ? <Button type="button" variant={canStart ? "ghost" : "secondary"} onClick={() => { check(true); }}>
              Check last sign-in
            </Button> : null}
            <Button type="button" variant={canStart || canReview ? "ghost" : "secondary"} onClick={() => { check(); onCheck(); }} disabled={phase === "checking"} aria-label="Check now" title="Check now">
              Check now
            </Button>
          </>}
        </div>
      </>}
    </div>}
  </div>;
}
