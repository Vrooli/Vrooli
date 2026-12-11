import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useActionMutation } from "../lib/actionQueries";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  getGoogleClientProfile,
  listGoogleAuthorizationCandidates,
  putGoogleClientProfile,
  selectGoogleAuthorizationCandidate,
  startGoogleAuthorization,
  type GoogleAuthorizationCandidate,
  type GoogleClientProfile,
} from "../api/monetization";
import { strings } from "../consts/strings";
import { APIError } from "../lib/errors";

interface GoogleAccountSetupProps {
  onClose: () => void;
}

function errorKey(error: unknown) {
  const copy = strings.integrationsPanel.googleSetup;
  if (error instanceof APIError) {
    if (error.status === 401 || error.status === 403) return copy.identityError;
    if (error.status === 404) return copy.profileMissing;
  }
  return copy.requestError;
}

function safeAuthorizationURL(value: string): string | null {
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.hostname !== "accounts.google.com" || url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
}

function provisionCommand(profile: GoogleClientProfile): string | undefined {
  if (!profile.credential_ref || !profile.credential_field) return undefined;
  const quote = (value: string) => `'${value.replace(/'/g, "'\\''")}'`;
  return `vrooli credentials provision --identity ${quote(profile.credential_ref)} --field ${quote(profile.credential_field)}`;
}

export default function GoogleAccountSetup({ onClose }: GoogleAccountSetupProps) {
  const { t } = useTranslation();
  const copy = strings.integrationsPanel.googleSetup;
  const queryClient = useQueryClient();
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [profileID, setProfileID] = useState("work");
  const [kind, setKind] = useState<GoogleClientProfile["kind"]>("web");
  const [clientID, setClientID] = useState("");
  const [redirectURI, setRedirectURI] = useState("");
  const [profile, setProfile] = useState<GoogleClientProfile>();
  const [authorizationURL, setAuthorizationURL] = useState<string>();
  const [expiresAt, setExpiresAt] = useState<string>();
  const [requestSendAccess, setRequestSendAccess] = useState(false);
  const [requestModifyAccess, setRequestModifyAccess] = useState(false);
  const [reauthorize, setReauthorize] = useState(false);
  const [candidates, setCandidates] = useState<GoogleAuthorizationCandidate[]>([]);
  const [nextAfter, setNextAfter] = useState<string>();
  const [message, setMessage] = useState<string>();
  const [error, setError] = useState<string>();

  const loadProfile = useActionMutation({
    mutationFn: () => getGoogleClientProfile(profileID.trim()),
    onSuccess: (value) => {
      setProfile(value);
      setKind(value.kind);
      setClientID(value.client_id);
      setRedirectURI(value.redirect_uri);
      setAuthorizationURL(undefined);
      setCandidates([]);
      setError(undefined);
      setMessage(t(copy.profileLoaded));
      setStep(2);
    },
    onError: (reason) => {
      setProfile(undefined);
      setError(t(errorKey(reason)));
    },
    meta: { operation: "google_account.profile.load" },
  });
  const saveProfile = useActionMutation({
    mutationFn: () => putGoogleClientProfile({
      id: profileID.trim(), kind, client_id: clientID.trim(), redirect_uri: redirectURI.trim(),
    }),
    onSuccess: (value) => {
      setProfile(value);
      setAuthorizationURL(undefined);
      setCandidates([]);
      setError(undefined);
      setMessage(t(copy.profileSaved));
      setStep(2);
    },
    onError: (reason) => { setError(t(errorKey(reason))); },
    meta: { operation: "google_account.profile.save" },
  });
  const startAuthorization = useActionMutation({
    mutationFn: () => startGoogleAuthorization({
      profile_id: profileID.trim(), request_send_access: requestSendAccess,
      request_modify_access: requestModifyAccess, reauthorize,
    }),
    onSuccess: (value) => {
      const safeURL = safeAuthorizationURL(value.authorization_url);
      setAuthorizationURL(safeURL ?? undefined);
      setExpiresAt(value.expires_at);
      setCandidates([]);
      setNextAfter(undefined);
      setError(safeURL ? undefined : t(copy.unsafeAuthorizationURL));
      setMessage(safeURL ? t(copy.authorizationStarted) : undefined);
    },
    onError: (reason) => { setError(t(errorKey(reason))); },
    meta: { operation: "google_account.authorization.start" },
  });
  const checkCandidates = useActionMutation({
    mutationFn: (after?: string) => listGoogleAuthorizationCandidates(after),
    onSuccess: (page, after) => {
      setCandidates((current) => after ? [...current, ...page.candidates] : page.candidates);
      setNextAfter(page.next_after);
      setError(undefined);
      if (!after && page.candidates.some((item) => item.status === "pending_selection")) setStep(3);
      if (!page.candidates.length && !after) setMessage(t(copy.noCandidates));
    },
    onError: (reason) => { setError(t(errorKey(reason))); },
    meta: { operation: "google_account.authorization_candidates.list" },
  });
  const selectCandidate = useActionMutation({
    mutationFn: (id: string) => selectGoogleAuthorizationCandidate(id),
    onSuccess: (selected) => {
      setCandidates((current) => current.map((candidate) => candidate.id === selected.id ? selected : candidate));
      setError(undefined);
      setMessage(t(copy.accountConnected));
      void queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
    },
    onError: (reason) => { setError(t(errorKey(reason))); },
    meta: { operation: "google_account.authorization_candidate.select" },
  });
  const busy = loadProfile.isPending || saveProfile.isPending || startAuthorization.isPending || checkCandidates.isPending || selectCandidate.isPending;
  const loadedProfile = profile?.id === profileID.trim() ? profile : undefined;
  const command = loadedProfile ? provisionCommand(loadedProfile) : undefined;

  const clearProfile = () => {
    setProfile(undefined);
    setAuthorizationURL(undefined);
    setCandidates([]);
    setMessage(undefined);
    setError(undefined);
    setStep(1);
  };

  return (
    <section id="google-account-setup" aria-label={t(copy.title)} data-testid="google-account-setup" className="mt-4 rounded-xl border border-wc-border bg-wc-surface p-4 sm:p-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="m-0 text-lg font-semibold">{t(copy.title)}</h2>
          <p className="mb-0 mt-1 max-w-2xl text-sm text-wc-text-muted">{t(copy.intro)}</p>
        </div>
        <Button type="button" size="sm" variant="ghost" onClick={onClose}>{t(copy.close)}</Button>
      </header>

      <ol aria-label={t(copy.progress)} className="my-4 grid gap-2 sm:grid-cols-3">
        {[copy.stepProfile, copy.stepConsent, copy.stepChoose].map((key, index) => {
          const number = index + 1;
          const current = step === number;
          return <li key={key} aria-current={current ? "step" : undefined} className={`rounded-lg border px-3 py-2 text-sm ${current ? "border-wc-accent bg-wc-surface-raised font-semibold" : "border-wc-border text-wc-text-muted"}`}>
            <span className="mr-2 inline-flex h-6 w-6 items-center justify-center rounded-full border border-current">{number}</span>{t(key)}
          </li>;
        })}
      </ol>

      {step === 1 && <div className="grid gap-4 md:grid-cols-2">
        <label className="block text-sm">{t(copy.profileID)}
          <span className="mt-1 flex flex-wrap gap-2">
            <input value={profileID} onChange={(event) => { setProfileID(event.target.value); clearProfile(); }} autoComplete="off" className="min-w-0 flex-1 rounded-md border border-wc-border bg-wc-surface px-3 py-2.5 text-base" data-testid="google-profile-id" />
            <Button type="button" size="sm" variant="secondary" disabled={busy || !profileID.trim()} onClick={() => { loadProfile.mutate(); }}>{loadProfile.isPending ? t(copy.loadingProfile) : t(copy.loadProfile)}</Button>
          </span>
        </label>
        <label className="block text-sm">{t(copy.clientKind)}
          <select value={kind} onChange={(event) => { setKind(event.target.value as GoogleClientProfile["kind"]); clearProfile(); }} className="mt-1 w-full rounded-md border border-wc-border bg-wc-surface px-3 py-2.5 text-base" data-testid="google-client-kind">
            <option value="web">{t(copy.webClient)}</option><option value="desktop">{t(copy.desktopClient)}</option>
          </select>
        </label>
        <label className="block text-sm">{t(copy.clientID)}
          <input value={clientID} onChange={(event) => { setClientID(event.target.value); clearProfile(); }} autoComplete="off" spellCheck={false} className="mt-1 w-full rounded-md border border-wc-border bg-wc-surface px-3 py-2.5 text-base" data-testid="google-client-id" />
        </label>
        <label className="block text-sm">{t(copy.redirectURI)}
          <input value={redirectURI} onChange={(event) => { setRedirectURI(event.target.value); clearProfile(); }} autoComplete="url" spellCheck={false} className="mt-1 w-full rounded-md border border-wc-border bg-wc-surface px-3 py-2.5 text-base" data-testid="google-redirect-uri" />
        </label>
        <div className="md:col-span-2">
          <p className="my-0 text-sm text-wc-text-muted">{t(copy.profileHint)}</p>
          <Button type="button" className="mt-3" disabled={busy || !profileID.trim() || !clientID.trim() || !redirectURI.trim()} onClick={() => { saveProfile.mutate(); }}>
            {saveProfile.isPending ? t(copy.savingProfile) : t(copy.saveProfile)}
          </Button>
        </div>
      </div>}

      {step === 2 && loadedProfile && <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(18rem,0.8fr)]">
        <div>
          <h3 className="m-0 text-base font-semibold">{t(copy.stepConsent)}</h3>
          <p className="mt-1 text-sm text-wc-text-muted">{t(copy.profileSummary, { id: loadedProfile.id, client: loadedProfile.client_id })}</p>
          {command && <div className="my-3 rounded-lg border border-wc-border bg-wc-surface-raised p-3">
            <p className="m-0 text-sm">{t(copy.secretInstruction)}</p>
            <code className="mt-2 block overflow-x-auto whitespace-pre-wrap break-all text-xs">{command}</code>
            <p className="mb-0 mt-2 break-all text-xs text-wc-text-muted">{loadedProfile.credential_ref} · {loadedProfile.credential_field}</p>
          </div>}
          <fieldset className="mt-4 space-y-3 border-0 p-0">
            <legend className="mb-2 text-sm font-medium">{t(copy.requestedPermissions)}</legend>
            <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={requestSendAccess} onChange={(event) => { setRequestSendAccess(event.target.checked); }} className="mt-1 h-4 w-4" /><span>{t(copy.consentSend)}</span></label>
            <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={requestModifyAccess} onChange={(event) => { setRequestModifyAccess(event.target.checked); }} className="mt-1 h-4 w-4" /><span>{t(copy.consentModify)}</span></label>
            <label className="flex items-start gap-2 text-sm"><input type="checkbox" checked={reauthorize} onChange={(event) => { setReauthorize(event.target.checked); }} className="mt-1 h-4 w-4" /><span>{t(copy.reauthorize)}</span></label>
          </fieldset>
          <div className="mt-4 flex flex-wrap gap-2">
            <Button type="button" disabled={busy} onClick={() => { setError(undefined); setMessage(undefined); startAuthorization.mutate(); }}>{startAuthorization.isPending ? t(copy.startingAuthorization) : t(copy.startAuthorization)}</Button>
            <Button type="button" size="sm" variant="secondary" disabled={busy} onClick={clearProfile}>{t(copy.changeProfile)}</Button>
          </div>
        </div>
        <aside className="rounded-lg border border-wc-border bg-wc-surface-raised p-4">
          <h3 className="m-0 text-base font-semibold">{t(copy.afterConsent)}</h3>
          <p className="mb-0 mt-1 text-sm text-wc-text-muted">{t(copy.afterConsentHint)}</p>
          {authorizationURL && <div className="mt-4">
            <a href={authorizationURL} target="_blank" rel="noopener noreferrer" className="inline-flex items-center justify-center rounded-md bg-wc-accent px-4 py-3 font-medium text-wc-accent-fg hover:brightness-95 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-wc-accent" data-testid="google-continue-authorization">{t(copy.continueGoogle)}</a>
            {expiresAt && <p className="mb-0 mt-2 text-xs text-wc-text-muted">{t(copy.attemptExpires, { time: new Date(expiresAt).toLocaleString() })}</p>}
          </div>}
          <Button type="button" size="sm" variant="secondary" className="mt-3" disabled={busy} onClick={() => { checkCandidates.mutate(undefined); }}>{checkCandidates.isPending ? t(copy.checkingCandidates) : t(copy.checkCandidates)}</Button>
        </aside>
      </div>}

      {step === 3 && <div>
        <h3 className="m-0 text-base font-semibold">{t(copy.chooseAccount)}</h3>
        <p className="mt-1 text-sm text-wc-text-muted">{t(copy.chooseAccountHint)}</p>
        <div className="grid gap-2">
          {candidates.map((candidate) => <div key={candidate.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-wc-border p-3" data-testid={`google-candidate-${candidate.id}`}>
            <div className="min-w-0"><strong className="break-all">{candidate.email}</strong><p className="m-0 text-xs text-wc-text-muted">{candidate.scopes.join(", ")}</p></div>
            {candidate.status === "selected" ? <span role="status" className="text-sm">{t(copy.candidateSelected)}</span> : <Button type="button" size="sm" disabled={busy || candidate.status !== "pending_selection"} onClick={() => { selectCandidate.mutate(candidate.id); }}>{selectCandidate.isPending ? t(copy.connectingAccount) : t(copy.connectAccount)}</Button>}
          </div>)}
        </div>
        {nextAfter && <Button type="button" size="sm" variant="secondary" className="mt-3" disabled={busy} onClick={() => { checkCandidates.mutate(nextAfter); }}>{t(copy.moreCandidates)}</Button>}
        <p className="mt-4 text-sm text-wc-text-muted">{t(copy.mailSeparate)}</p>
      </div>}

      {error && <p role="alert" className="mt-4 rounded-md border border-wc-danger/40 bg-wc-danger/10 p-3 text-sm">{error}</p>}
      {message && <p role="status" className="mt-4 rounded-md border border-wc-border p-3 text-sm">{message}</p>}
    </section>
  );
}
