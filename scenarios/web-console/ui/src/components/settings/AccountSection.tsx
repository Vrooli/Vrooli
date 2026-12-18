import { AccountEntry, AccountSurface } from "./horizon/AccountSurface";
import { Button } from "@vrooli/react-component-library/Button/2";
import { canStartMachineSignIn } from "../../lib/auth";
import { HostedAccount } from "./HostedAccount";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import PlanComparison from "./PlanComparison";
import { useEffect, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Check, KeyRound, ShieldCheck } from "lucide-react";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import { BoundedMeter } from "@vrooli/react-component-library/BoundedMeter/1";
import { ButtonGroup } from "@vrooli/react-component-library/ButtonGroup/1";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { InputGroup } from "@vrooli/react-component-library/InputGroup/1";
import { PasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { MonetizationAccountPanel, type PlanTier } from "@vrooli/react-component-library/MonetizationAccount/2";
import BusinessAccountUsageCard from "./BusinessAccountUsageCard";
import {
  getSubscriptionSession,
  getSubscriptionSummary,
  provisionOpenRouterKey,
  provisionSubscriptionSession,
  removeOpenRouterKey,
  testOpenRouterKey,
  type SubscriptionSummary,
  type SubscriptionSessionStatus,
} from "../../api/monetization";
import { useAuthStore } from "../../stores/authStore";
import { LANDING_PAGE_URL } from "../../shared/upgradeDestination";
import { errorReference, logActionFailure, type ErrorInfo } from "../../lib/errors";
import { distributionPolicy } from "../../lib/distribution";
import { clearBusinessAccountData, invalidateBusinessAccountData } from "../../hooks/useBusinessAccountData";

interface CreditSnapshot { balance: number | null; limit: number | null; }

function asNumber(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) ? value : null;
}

function creditSnapshot(value: unknown): CreditSnapshot {
  if (typeof value === "number") return { balance: value, limit: null };
  if (!value || typeof value !== "object") return { balance: null, limit: null };
  const record = value as Record<string, unknown>;
  const find = (keys: string[]) => keys.map((key) => asNumber(record[key])).find((candidate) => candidate !== null) ?? null;
  return { balance: find(["remaining", "balance", "balance_credits", "available", "value"]), limit: find(["limit", "monthly_limit", "included", "monthly_included_credits", "total"]) };
}

function formatNumber(value: number | null): string {
  return value === null ? "Unavailable" : new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 }).format(value);
}

function statusLabel(status: string | undefined, configured: boolean): string {
  if (status === "past_due") return "Payment needs attention";
  if (status === "canceled") return "Canceled";
  if (status === "active") return "Active";
  if (status === "trialing") return "Trial";
  if (status === "inactive") return "Inactive";
  return configured ? "Connected" : "Not connected";
}

function renewalLabel(value: string | undefined): string | undefined {
  if (!value) return undefined;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : `Access through ${date.toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" })}`;
}

function openAccountPage(path: string) {
  const destination = new URL(path, LANDING_PAGE_URL).toString();
  window.open(destination, "_blank", "noopener,noreferrer");
}

function accountErrorMessage(operation: string, error: unknown, fallback: string): string {
  const info = logActionFailure(operation, error);
  const reference = errorReference(info);
  return `${info.message || fallback}${reference ? ` (${reference})` : ""}`;
}

export default function AccountSection() {
  const pane = useWorkspaceStore(state => state.panes.find(item => item.sessionId === state.activePane));
  if (canStartMachineSignIn() || window.location.protocol !== "https:" || distributionPolicy.channel !== "web") return <MachineAccount />;
  if (!pane) return <>
    <Alert tone="info" title="No active terminal" description="Open a live terminal to check whether this installation supports account sign-in." />
    <MachineAccount />
  </>;
  return <HostedAccount key={pane.sessionId} workspace={pane.sessionId} name={pane.name}
    plans={distributionPolicy.billing === "web" ? <HostedPlans /> : undefined}>
    <MachineAccount />
  </HostedAccount>;
}

function HostedPlans() {
  const [open, setOpen] = useState(false);
  return <>
    <Button variant="secondary" onClick={() => setOpen(true)}>Compare plans</Button>
    {open && <PlanComparison onClose={() => setOpen(false)} />}
  </>;
}

function MachineAccount() {
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<SubscriptionSessionStatus>({ configured: false });
  const [summary, setSummary] = useState<SubscriptionSummary>({ configured: false });
  const [token, setToken] = useState<string | null>(null);
  const [importFailed, setImportFailed] = useState(false);
  const [key, setKey] = useState("");
  const [message, setMessage] = useState("");
  const [accountError, setAccountError] = useState("");
  const [keyCheck, setKeyCheck] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const auth = useAuthStore();
  const configured = status.configured;
  const interactive = canStartMachineSignIn();
  const canImport = interactive && !configured && status.canImportMachineToken === true;
  const credits = useMemo(() => creditSnapshot(summary.credits), [summary.credits]);
  const plan = (summary.plan_tier as PlanTier | undefined) ?? "free";
  const subscriptionStatus = summary.status ?? (configured ? "connected" : "signed_out");
  const renewal = renewalLabel(summary.not_after);
  const { store } = distributionPolicy;
  const [comparing, setComparing] = useState(false);
  const webBilling = distributionPolicy.billing === "web";

  const refresh = async () => {
    setBusy("refresh");
    try {
      const [session, account] = await Promise.all([getSubscriptionSession(), getSubscriptionSummary()]);
      if (session.configured || !session.canImportMachineToken) setToken(null);
      setStatus(session); setSummary(account); setMessage(""); setAccountError("");
      return session.configured;
    } catch (error) {
      setToken(null);
      setStatus(previous => ({ ...previous, canImportMachineToken: false }));
      logActionFailure("account.refresh", error);
      setAccountError("Account status is temporarily unavailable. Your local workspace remains available.");
    } finally { setBusy(null); }
  };

  useEffect(() => {
    void auth.initialize().then(refresh);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [auth.initialize]);

  const signIn = async () => {
    setToken(null);
    setBusy("sign-in");
    setAccountError("");
    try {
      await auth.signIn();
    } catch (error) { setAccountError(accountErrorMessage("account.sign_in", error, "Sign-in failed. Please try again.")); }
    finally { setBusy(null); }
  };

  const connectMachine = async () => {
    if (!canImport || busy || !token?.trim()) return;
    setMessage("");
    setAccountError("");
    setBusy("machine-import");
    setImportFailed(false);
    setToken("");
    try {
      await provisionSubscriptionSession(token.trim());
    } catch {
      // Never echo a credential authority response into the page or logs.
      setImportFailed(true);
      setBusy(null);
      return;
    }
    setToken(null);
    try {
      await invalidateBusinessAccountData(queryClient);
    } catch {
      clearBusinessAccountData(queryClient);
    }
    const connected = await refresh();
    if (connected) setMessage("Subscription connected securely on this machine.");
    if (connected === false) setAccountError("Machine connection is unconfirmed. Refresh account status before trying again.");
  };

  const signOut = async () => {
    setBusy("sign-out"); setAccountError("");
    try {
      const error = await auth.signOut();
      clearBusinessAccountData(queryClient);
      if (error) return;
      setStatus({ configured: false }); setSummary({ configured: false }); setMessage("Signed out. Local terminal use remains available.");
    } catch (error) { setAccountError(accountErrorMessage("account.sign_out", error, "Sign-out failed. Please try again.")); }
    finally { setBusy(null); }
  };

  const saveKey = async () => {
    if (!key.trim()) return;
    setBusy("key-save");
    try { await provisionOpenRouterKey(key.trim()); setKey(""); setMessage("OpenRouter key saved securely. The secret is never returned to this browser."); }
    catch (error) { setMessage(accountErrorMessage("account.openrouter_key.save", error, "Could not save the OpenRouter key.")); }
    finally { setBusy(null); }
  };

  const removeKey = async () => {
    setBusy("key-remove");
    try { await removeOpenRouterKey(); setMessage("OpenRouter key removed. The next available source will be used."); }
    catch (error) { setMessage(accountErrorMessage("account.openrouter_key.remove", error, "Could not remove the OpenRouter key.")); }
    finally { setBusy(null); }
  };

  const testKey = async () => {
    setBusy("key-test");
    try { const result = await testOpenRouterKey(); setKeyCheck(`${result.valid ? "Verified" : "Rejected"} · checked ${new Date(result.checked_at).toLocaleString()}`); }
    catch (error) { setKeyCheck(accountErrorMessage("account.openrouter_key.test", error, "Key verification failed")); }
    finally { setBusy(null); }
  };

  const authIssue = auth.error && (
    <div role="alert" data-testid="account-auth-error">
      <Alert tone="danger" title="Account authentication issue" description={formatAuthError(auth.error)} />
    </div>
  );
  const tools = <>
      {webBilling && comparing && <PlanComparison onClose={() => { setComparing(false); }} />}
      {canImport && (
        <div>
          <Button aria-expanded={token !== null} disabled={!!busy} onClick={() => {
            setImportFailed(false);
            setToken(token === null ? "" : null);
          }}>Connect with an administrator-provided token</Button>
          {token !== null && (
            <div className="space-y-3 py-3">
              <PasswordInput testId="account-refresh-token" value={token} onValueChange={setToken}
                label="Device-scoped refresh token" revealable={false} autoComplete="off"
                description="Other users of this machine may be able to use the subscription credits." />
              {importFailed && <p role="alert">Could not connect this machine. Check local access and ask your administrator for a valid device token.</p>}
              <Button disabled={!!busy || !token.trim()} onClick={() => void connectMachine()}>Connect machine</Button>
            </div>
          )}
        </div>
      )}
      {configured && authIssue}
      {credits.balance !== null && credits.limit !== null && credits.limit > 0 && <BoundedMeter label="AI credits" value={credits.balance} min={0} max={credits.limit} valueText={`${formatNumber(credits.balance)} remaining`} description="Credits are used only when Vrooli provides the inference service. Local Ollama and your own key stay outside this balance." tone={credits.balance / credits.limit < 0.1 ? "warning" : "success"} testId="account-credits-meter" />}
      <BusinessAccountUsageCard enabled={configured} />

      <Card data-testid="account-free-access-card"><CardHeader className="p-5"><CardTitle as="h3" className="flex items-center gap-2"><ShieldCheck className="h-4 w-4 text-wc-accent" aria-hidden="true" />Always available without an account</CardTitle><CardDescription className="mt-1">An account adds convenience; it never takes away the local-first experience.</CardDescription></CardHeader><CardContent className="grid gap-3 p-5 pt-0 sm:grid-cols-2">{["Full terminal workspace", "Local Ollama generation", "Your own OpenRouter key", "Local voice features", "Your own connected machines"].map((item) => <div key={item} className="flex items-center gap-2 text-sm text-wc-text-secondary"><span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-emerald-400/10 text-emerald-300"><Check className="h-3 w-3" aria-hidden="true" /></span>{item}</div>)}</CardContent></Card>

      <Card data-testid="account-key-card">
        <CardHeader className="p-5"><CardTitle as="h3" className="flex items-center gap-2"><KeyRound className="h-4 w-4 text-wc-accent" aria-hidden="true" />Bring your own OpenRouter key</CardTitle><CardDescription className="mt-1">Your key is tried before the Vrooli subscription and is stored by the credential authority—not in browser storage.</CardDescription></CardHeader>
        <CardContent className="space-y-4 p-5 pt-0">
          <div className="space-y-2">
            <label htmlFor="openrouter-key-input" className="block text-sm font-medium text-wc-text-primary">OpenRouter API key</label>
            <InputGroup testId="openrouter-key-group" size="lg">
              <InputGroup.Field>
                <Input id="openrouter-key-input" data-testid="openrouter-key-input" type="password" value={key} onChange={(event) => { setKey(event.target.value); }} aria-describedby="openrouter-key-description" placeholder="sk-or-…" autoComplete="off" className="text-wc-text-primary placeholder:text-wc-text-faint" />
              </InputGroup.Field>
              <InputGroup.Segment side="trailing" emphasis="solid" aria-label="Save OpenRouter key" onClick={() => void saveKey()} disabled={!key.trim() || busy !== null}>{busy === "key-save" ? "Saving…" : "Save"}</InputGroup.Segment>
            </InputGroup>
            <p id="openrouter-key-description" className="text-xs leading-5 text-wc-text-faint">The key is write-only here and will never be displayed again.</p>
          </div>
          <ButtonGroup label="OpenRouter key actions">
            <button type="button" onClick={() => void testKey()} disabled={busy !== null}>{busy === "key-test" ? "Testing…" : "Test key"}</button>
            <button type="button" onClick={() => void removeKey()} disabled={busy !== null}>Remove key</button>
          </ButtonGroup>
          {keyCheck && <Alert tone={keyCheck.startsWith("Verified") ? "success" : "danger"} title="OpenRouter key check" description={keyCheck} />}
          <Alert tone="info" title="How requests are resolved" description="Local Ollama → your OpenRouter key → Vrooli subscription. Only the final source uses subscription credits." />
        </CardContent>
      </Card>

      {message && <div role="status"><Alert tone="info" title="Account update" description={message} /></div>}
  </>;

  if (!configured) {
    return <div className="space-y-4">
      <AccountEntry busy={!!busy}
        description={interactive
          ? "Use your AI credits in Web Console. Others on this machine may also use those credits."
          : "Manage your subscription on Vrooli. To share AI credits on this machine, connect from the desktop app or a supported local address."}
        onSignIn={interactive ? () => void signIn() : undefined}
        onManage={webBilling ? () => openAccountPage("/account") : undefined}
        onCompare={webBilling ? () => setComparing(true) : undefined}>
        {authIssue}
        {accountError && <p role="alert">{accountError}</p>}
        {!webBilling && !store && <span>Subscription changes are unavailable in this edition.</span>}
        {!webBilling && store && <a href={store.url} target="_blank" rel="noopener noreferrer">Manage subscriptions with {store.name}</a>}
      </AccountEntry>
      <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-wc-text-secondary">
        <span>Local workspace features stay available without an account.</span>
        {!interactive && <Button variant="ghost" disabled={!!busy} onClick={() => void refresh()}>Refresh machine status</Button>}
      </div>
      {tools}
    </div>;
  }

  return <div className="space-y-4">
    <AccountSurface title="Your account" compact>
    <MonetizationAccountPanel
      configured={configured}
      plan={plan}
      status={subscriptionStatus}
      statusLabel={statusLabel(subscriptionStatus, configured)}
      creditsLabel={formatNumber(credits.balance)}
      renewalLabel={renewal}
      busyAction={busy}
      error={accountError}
      onSignIn={() => void signIn()}
      onSignOut={() => void signOut()}
      onRefresh={() => void refresh()}
      onManageAccount={webBilling ? () => { openAccountPage("/account"); } : undefined}
      onComparePlans={webBilling ? () => { setComparing(true); } : undefined}
      billingDetails={!webBilling && (store ? (
        <a href={store.url} target="_blank" rel="noopener noreferrer">
          Manage subscriptions with {store.name}
        </a>
      ) : <span>Subscription changes are unavailable in this edition.</span>)}
    />
    </AccountSurface>
    {tools}
  </div>;
}

function formatAuthError(error: ErrorInfo): string {
  const reference = errorReference(error);
  return `${error.message}${reference ? ` (${reference})` : ""}`;
}
