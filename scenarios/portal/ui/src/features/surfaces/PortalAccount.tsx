import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
/* eslint-disable react-refresh/only-export-components */
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { operatorClient } from "../../api/desktop";
import { CircleUserRound } from "lucide-react";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

export type PortalAccount = { id: string; realm: string; token: string; refresh: string; expires: number; email: string };
type AuthMode = "login" | "register";
type PortalAccountContextValue = {
  account?: PortalAccount;
  busy: boolean;
  error: "authentication" | "logout" | "sessionExpired" | "mfa" | null;
  mfaChallenge: string;
  authenticate: (mode: AuthMode, email: string, password: string, secondFactor?: string) => Promise<"authenticated" | "mfa" | "failed">;
  signOut: () => Promise<void>;
  clearError: () => void;
};

const voiceSessionOptions = { headers: { "X-Portal-Voice-Session": "1" } };

const PortalAccountContext = createContext<PortalAccountContextValue | null>(null);

function accountFromResponse(account: { id?: string; realm?: string; email?: string } | undefined, tokens: { accessToken?: string; refreshToken?: string; accessTokenExpiresAt?: { seconds?: bigint | number | string } } | undefined): PortalAccount | null {
  const expires = Number(tokens?.accessTokenExpiresAt?.seconds ?? 0) * 1000;
  if (!account?.id || !tokens?.accessToken || !tokens.refreshToken || expires <= Date.now()) return null;
  return { id: account.id, realm: account.realm || "default", token: tokens.accessToken, refresh: tokens.refreshToken, expires, email: account.email || "" };
}

export function PortalAccountSessionProvider({ children }: { children: ReactNode }) {
  const [account, setAccount] = useState<PortalAccount>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<PortalAccountContextValue["error"]>(null);
  const [mfaChallenge, setMfaChallenge] = useState("");
  const accountRef = useRef(account);
  accountRef.current = account;
  const sessionGeneration = useRef(0);
  const refreshing = useRef<{ generation: number; account: PortalAccount; controller: AbortController } | null>(null);

  const commitAccount = useCallback((next: PortalAccount | undefined) => {
    accountRef.current = next;
    setAccount(next);
  }, []);

  const authenticate = useCallback(async (mode: AuthMode, email: string, password: string, secondFactor = "") => {
    if (busy) return "failed";
    const generation = ++sessionGeneration.current;
    refreshing.current?.controller.abort();
    refreshing.current = null;
    setBusy(true);
    setError(null);
    try {
      const credentials = { email: email.trim(), password, ...(mfaChallenge ? { mfaChallenge, totpCode: secondFactor.trim() } : {}) };
      const result = mode === "register"
        ? await operatorClient.register({ email: credentials.email, password }, voiceSessionOptions)
        : await operatorClient.login(credentials, voiceSessionOptions);
      if (generation !== sessionGeneration.current) return "failed";
      if ("mfaRequired" in result && result.mfaRequired) {
        setMfaChallenge(result.mfaChallenge || "pending");
        setError("mfa");
        return "mfa";
      }
      const next = accountFromResponse(result.account, result.tokens);
      if (!next) throw new Error("invalid account session");
      commitAccount(next);
      setMfaChallenge("");
      setError(null);
      return "authenticated";
    } catch {
      if (generation === sessionGeneration.current) setError("authentication");
      return "failed";
    } finally {
      if (generation === sessionGeneration.current) setBusy(false);
    }
  }, [busy, commitAccount, mfaChallenge]);

  const signOut = useCallback(async () => {
    const current = accountRef.current;
    if (!current || busy) return;
    const generation = ++sessionGeneration.current;
    refreshing.current?.controller.abort();
    refreshing.current = null;
    // Revoke local authority before waiting for the owner-side logout receipt.
    commitAccount(undefined);
    setMfaChallenge("");
    setBusy(true);
    setError(null);
    try {
      await operatorClient.logout({ accessToken: current.token }, voiceSessionOptions);
    } catch {
      // Stop using the local credential even if the remote logout receipt is
      // uncertain. Its owner remains scenario-authenticator.
      if (generation === sessionGeneration.current) setError("logout");
    } finally {
      if (generation === sessionGeneration.current) setBusy(false);
    }
  }, [busy, commitAccount]);

  useEffect(() => {
    if (!account || refreshing.current?.generation === sessionGeneration.current) return;
    const delay = Math.max(0, Math.min(2_147_000_000, account.expires - Date.now() - 15_000));
    const timer = window.setTimeout(() => {
      const generation = sessionGeneration.current;
      if (refreshing.current?.generation === generation || accountRef.current !== account) return;
      const controller = new AbortController();
      refreshing.current = { generation, account, controller };
      void operatorClient.refresh({ refreshToken: account.refresh }, { ...voiceSessionOptions, signal: controller.signal }).then(response => {
        if (generation !== sessionGeneration.current || accountRef.current !== account) return;
        const next = accountFromResponse({ id: account.id, realm: account.realm, email: account.email }, response.tokens);
        if (!next) throw new Error("invalid refreshed session");
        commitAccount(next);
        setError(null);
      }).catch(() => {
        if (generation !== sessionGeneration.current || accountRef.current !== account) return;
        ++sessionGeneration.current;
        refreshing.current = null;
        commitAccount(undefined);
        setMfaChallenge("");
        setError("sessionExpired");
      }).finally(() => {
        if (refreshing.current?.generation === generation) refreshing.current = null;
      });
    }, delay);
    return () => {
      window.clearTimeout(timer);
      if (refreshing.current?.account === account) refreshing.current.controller.abort();
    };
  }, [account, commitAccount]);

  const clearError = useCallback(() => setError(null), []);
  return <PortalAccountContext.Provider value={{ account, busy, error, mfaChallenge, authenticate, signOut, clearError }}>{children}</PortalAccountContext.Provider>;
}

export function usePortalAccountSessionOptional() {
  return useContext(PortalAccountContext);
}

export function usePortalAccountSession() {
  const value = usePortalAccountSessionOptional();
  if (!value) throw new Error("PortalAccountSessionProvider is missing");
  return value;
}

/** Shell entry point for the scenario-authenticator account owner. The UI keeps its account tokens in memory. */
export function PortalAccountControl({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
  const session = usePortalAccountSession();
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<AuthMode>("login");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [secondFactor, setSecondFactor] = useState("");
  const triggerRef = useRef<HTMLButtonElement>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const wasOpen = useRef(false);

  useEffect(() => {
    if (open) {
      wasOpen.current = true;
      (session.account ? dialogRef.current?.querySelector<HTMLElement>("button:not([disabled])") : emailRef.current)?.focus();
    } else if (wasOpen.current) {
      wasOpen.current = false;
      triggerRef.current?.focus();
    }
  }, [open, session.account]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!open || !dialog) return;
    const handleDialogKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setOpen(false);
        return;
      }
      if (event.key !== "Tab") return;
      const focusable = Array.from(dialog.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled])'));
      if (!focusable.length) return;
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last?.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first?.focus();
      }
    };
    dialog.addEventListener("keydown", handleDialogKeyDown);
    return () => dialog.removeEventListener("keydown", handleDialogKeyDown);
  }, [open]);

  const submit = async () => {
    const outcome = await session.authenticate(mode, email, password, secondFactor);
    if (outcome === "authenticated") {
      setPassword("");
      setSecondFactor("");
      setOpen(false);
    } else if (outcome === "failed") {
      setPassword("");
    }
  };

  return <>
    <RclButton ref={triggerRef} type="button" data-testid={selectors.account.control} aria-label={session.account ? t(strings.account.signedIn, { email: session.account.email }) : t(strings.account.signIn)} title={session.account ? t(strings.account.signedIn, { email: session.account.email }) : t(strings.account.signIn)} className={compact ? "studio-account-compact min-h-11 rounded-control border border-app-border px-3 text-sm" : "min-h-11 w-full rounded-control border border-app-border px-3 text-left text-sm"} onClick={() => { session.clearError(); setOpen(true); }}>
      {compact && <CircleUserRound size={18} aria-hidden="true" />}
      <span className="studio-account-label">{session.account ? t(strings.account.signedIn, { email: session.account.email }) : t(strings.account.signIn)}</span>
    </RclButton>
    {open && <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="portal-account-heading" tabIndex={-1} data-testid={selectors.account.dialog} className="fixed inset-0 z-[70] grid place-items-center bg-black/50 p-4">
      <section className="w-full max-w-md space-y-4 rounded-xl border border-app-border bg-app-card p-5 shadow-xl">
        <div className="flex items-center justify-between gap-3"><h2 id="portal-account-heading" className="font-semibold">{t(session.account ? strings.account.accountHeading : strings.account.signInHeading)}</h2><RclButton type="button" className="min-h-11 min-w-11 rounded-control" onClick={() => setOpen(false)} aria-label={t(strings.account.close)}>×</RclButton></div>
        {session.account ? <>
          <p role="status">{t(strings.account.signedIn, { email: session.account.email })}</p>
          <RclButton type="button" data-testid={selectors.account.signOut} className="min-h-11 rounded-control border border-app-border px-4" disabled={session.busy} onClick={() => void session.signOut()}>{session.busy ? t(strings.account.signingOut) : t(strings.account.signOut)}</RclButton>
        </> : <RclForm aria-label={t(strings.account.signInHeading)} idleStatus={t(strings.account.signInHeading)} onSubmit={() => { void submit(); }}>
          <div className="space-y-3">
          <label className="block text-sm">{t(strings.account.email)}<RclInput ref={emailRef} data-testid={selectors.account.email} className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3" type="email" autoComplete="email" required maxLength={254} value={email} onChange={event => setEmail(event.target.value)} disabled={session.busy} /></label>
          <label className="block text-sm">{t(strings.account.password)}<RclInput data-testid={selectors.account.password} className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3" type="password" autoComplete={mode === "register" ? "new-password" : "current-password"} required minLength={8} maxLength={256} value={password} onChange={event => setPassword(event.target.value)} disabled={session.busy} /></label>
          {session.mfaChallenge && <label className="block text-sm">{t(strings.account.secondFactor)}<RclInput data-testid={selectors.account.secondFactor} className="mt-1 min-h-11 w-full rounded-control border border-app-border bg-app-background px-3" inputMode="numeric" autoComplete="one-time-code" value={secondFactor} onChange={event => setSecondFactor(event.target.value)} disabled={session.busy} /></label>}
          {session.error && <p role={session.error === "mfa" ? "status" : "alert"} data-testid={selectors.account.error}>{t(session.error === "mfa" ? strings.account.mfaRequired : session.error === "sessionExpired" ? strings.account.sessionExpired : session.error === "logout" ? strings.account.logoutError : strings.account.authenticationError)}</p>}
          <div className="flex flex-wrap gap-2"><RclButton type="submit" data-testid={selectors.account.submit} className="min-h-11 rounded-control bg-app-accent px-4 text-white" disabled={session.busy}>{session.busy ? t(strings.account.authenticating) : t(mode === "register" ? strings.account.register : strings.account.signIn)}</RclButton>
            <RclButton type="button" className="min-h-11 rounded-control border border-app-border px-4" disabled={session.busy} onClick={() => { setMode(mode === "login" ? "register" : "login"); session.clearError(); setPassword(""); setSecondFactor(""); }}>{t(mode === "login" ? strings.account.createAccount : strings.account.useExistingAccount)}</RclButton></div>
          </div>
        </RclForm>}
      </section>
    </div>}
  </>;
}
