import { Button } from "@vrooli/react-component-library/Button/2";
import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useActionQuery } from "../lib/actionQueries";
import {
  GoogleAccountConnect,
  type GoogleAccountCandidate,
  type GoogleAccountProfile,
  type GoogleAccountReturn,
  type GoogleConnectOutcome,
} from "@vrooli/react-component-library/GoogleAccountConnect/1";
import {
  bindGoogleMail,
  getGoogleClientProfile,
  listGoogleAuthorizationCandidates,
  putGoogleClientProfile,
  putGoogleClientSecret,
  registerGoogleMail,
  selectGoogleAuthorizationCandidate,
  startGoogleAuthorization,
  type GoogleClientProfile as ApiGoogleClientProfile,
} from "../api/monetization";
import { fetchScenarioLink } from "../api/notifications";
import { APIError } from "../lib/errors";
import { strings } from "../consts/strings";

const PROFILE_ID = "default";
const copy = strings.integrationsPanel.googleSetup;

interface GoogleAccountSetupProps {
  onClose: () => void;
  oauthReturn?: GoogleAccountReturn;
}

export function callbackURI(href = typeof window === "undefined" ? "" : window.location.href): string {
  try {
    const { origin, hostname, protocol, username, password } = new URL(href);
    const loopback = hostname === "localhost" || hostname === "[::1]" || /^127\.\d+\.\d+\.\d+$/.test(hostname);
    if (username || password || (protocol !== "https:" && !(protocol === "http:" && loopback))) return "";
    return `${origin}/api/v1/integrations/google/oauth/callback`;
  } catch {
    return "";
  }
}

function safeAuthorizationURL(value: string): string | null {
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.host !== "accounts.google.com" || url.pathname !== "/o/oauth2/v2/auth" || url.username || url.password) return null;
    return url.href;
  } catch {
    return null;
  }
}

export function readGoogleOAuthReturn(search = typeof window === "undefined" ? "" : window.location.search): GoogleAccountReturn | undefined {
  const params = new URLSearchParams(search);
  const status = params.get("google_oauth");
  if (status !== "connected" && status !== "error") return undefined;
  return {
    status,
    reason: params.get("reason") ?? undefined,
    candidateId: params.get("candidate_id") ?? undefined,
  };
}

export function stripGoogleOAuthReturn() {
  if (typeof window === "undefined") return;
  const url = new URL(window.location.href);
  for (const key of ["google_oauth", "reason", "candidate_id"]) url.searchParams.delete(key);
  window.history.replaceState({}, document.title, `${url.pathname}${url.search}${url.hash}`);
}

function toProfile(profile: ApiGoogleClientProfile): GoogleAccountProfile {
  return {
    id: profile.id,
    kind: profile.kind,
    clientId: profile.client_id,
    redirectUri: profile.redirect_uri,
    secretConfigured: Boolean(profile.secret_configured),
  };
}

function OwnerConsoleLink() {
  const { t } = useTranslation();
  const { data } = useActionQuery({
    queryKey: ["scenario-link", "web-console"],
    queryFn: () => fetchScenarioLink("web-console"),
    staleTime: 300_000,
    retry: false,
    meta: { operation: "integrations.scenario_link.get", context: { scenario: "web-console" } },
  });
  if (!data) return null;
  let target: URL;
  try {
    target = new URL(data);
  } catch {
    return null;
  }
  if (target.protocol !== "https:" || target.username || target.password || target.origin === window.location.origin) return null;
  return (
    <a className="underline" href={target.origin + "/settings/integrations?setup=gmail"} rel="noreferrer">
      {t(copy.connectGoogle)} · {target.host}
    </a>
  );
}

function setupError(error: unknown, translate: (key: string) => string): string {
  if (error instanceof APIError) {
    if (error.status === 401 || error.status === 403) return translate(copy.identityError);
    if (error.status === 503) return translate(copy.requestError);
    return error.message || translate(copy.requestError);
  }
  if (error instanceof Error && error.message.trim()) return error.message;
  return translate(copy.requestError);
}

export default function GoogleAccountSetup({ onClose, oauthReturn }: GoogleAccountSetupProps) {
  const { t } = useTranslation();
  const translate = useMemo(() => t as unknown as (key: string) => string, [t]);
  const queryClient = useQueryClient();
  const [localError, setLocalError] = useState<string>();
  const callbackUri = useMemo(callbackURI, []);

  const profileQuery = useActionQuery({
    queryKey: ["google-client-profile", PROFILE_ID],
    queryFn: async (): Promise<ApiGoogleClientProfile | null> => {
      try {
        return await getGoogleClientProfile(PROFILE_ID);
      } catch (error) {
        if (error instanceof APIError && error.status === 404) return null;
        throw error;
      }
    },
    staleTime: 0,
    gcTime: 0,
    retry: false,
    meta: { operation: "google_account.profile.load" },
  });
  const saved = profileQuery.data;
  const changed = Boolean(saved && (saved.kind !== "web" || saved.redirect_uri !== callbackUri));
  const profile = useMemo(() => saved && !changed ? toProfile(saved) : null, [saved, changed]);
  const refreshRequired = oauthReturn?.reason === "reauthorization_required";

  const candidatesQuery = useActionQuery({
    queryKey: ["google-oauth-candidates"],
    queryFn: () => listGoogleAuthorizationCandidates(),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    meta: { operation: "google_account.authorization_candidates.list" },
  });

  const candidates = useMemo<GoogleAccountCandidate[]>(() => {
    const items = (candidatesQuery.data?.candidates ?? []).map((candidate) => ({
      id: candidate.id,
      email: candidate.email,
      scopes: candidate.scopes,
      status: candidate.status,
      connectionId: candidate.connection_id,
    }));
    const preferred = oauthReturn?.candidateId;
    if (preferred) {
      items.sort((left, right) => Number(right.id === preferred) - Number(left.id === preferred));
    }
    return items;
  }, [candidatesQuery.data, oauthReturn?.candidateId]);

  async function saveProfile(input: {
    id: string;
    kind: "web" | "desktop";
    clientId: string;
    redirectUri: string;
    clientSecret: string;
  }) {
    setLocalError(undefined);
    if (input.clientId !== profile?.clientId && !input.clientSecret.trim()) {
      throw new Error(translate(copy.newSecret));
    }
    try {
      await putGoogleClientProfile({
        id: input.id,
        kind: input.kind,
        client_id: input.clientId,
        redirect_uri: input.redirectUri,
      });
      if (input.clientSecret.trim()) {
        await putGoogleClientSecret(input.id, input.clientSecret);
      }
      await queryClient.invalidateQueries({ queryKey: ["google-client-profile", PROFILE_ID] });
    } catch (error) {
      throw new Error(setupError(error, translate));
    }
  }

  async function startAuthorization(options: {
    requestSendAccess: boolean;
    requestModifyAccess: boolean;
    reauthorize: boolean;
  }) {
    setLocalError(undefined);
    let result;
    try {
      result = await startGoogleAuthorization({
        profile_id: PROFILE_ID,
        request_send_access: options.requestSendAccess,
        request_modify_access: options.requestModifyAccess,
        reauthorize: refreshRequired || options.reauthorize,
      });
    } catch (error) {
      throw new Error(setupError(error, translate));
    }
    const safeURL = safeAuthorizationURL(result.authorization_url);
    if (!safeURL) throw new Error(translate(copy.unsafeAuthorizationURL));
    window.location.assign(safeURL);
  }

  async function refreshCandidates() {
    setLocalError(undefined);
    const next = await candidatesQuery.refetch();
    if (next.error) setLocalError(setupError(next.error, translate));
  }

  async function connectAccount(candidateId: string, options: { useForMail: boolean }): Promise<GoogleConnectOutcome> {
    setLocalError(undefined);
    let selected;
    try {
      selected = await selectGoogleAuthorizationCandidate(candidateId);
    } catch (error) {
      throw new Error(setupError(error, translate));
    }
    const connectionId = selected.connection_id;
    let mailBound = false;
    let mailAccountId: string | undefined;
    if (options.useForMail && connectionId) {
      try {
        await bindGoogleMail(connectionId);
        mailBound = true;
      } catch (error) {
        throw new Error(`Gmail is connected, but binding it to Vrooli Mail failed: ${setupError(error, translate)}`);
      }
      try {
        const account = await registerGoogleMail(connectionId);
        mailAccountId = account.account_id;
      } catch (error) {
        throw new Error(`Gmail is connected and bound, but Vrooli Mail registration failed: ${setupError(error, translate)}`);
      }
    }
    await queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
    await candidatesQuery.refetch();
    return { connectionId: connectionId ?? undefined, mailBound, mailAccountId };
  }

  if (!callbackUri || (profileQuery.error && oauthReturn?.status !== "connected")) {
    return (
      <div className="grid gap-3">
        <p role="alert">{callbackUri ? setupError(profileQuery.error, translate) : t(copy.invalidOrigin)}</p>
        {profileQuery.error instanceof APIError && [401, 403].includes(profileQuery.error.status) && <OwnerConsoleLink />}
        <div className="flex flex-wrap gap-2">
          {callbackUri && <Button type="button" disabled={profileQuery.isFetching} onClick={() => { void profileQuery.refetch(); }}>{t(copy.retrySetup)}</Button>}
          <Button type="button" variant="secondary" onClick={onClose}>{t(copy.close)}</Button>
        </div>
      </div>
    );
  }

  return (
    <GoogleAccountConnect
      callbackUri={callbackUri}
      profileId={PROFILE_ID}
      profile={profile}
      profileLoading={profileQuery.isLoading}
      candidates={candidates}
      candidatesLoading={candidatesQuery.isLoading || candidatesQuery.isFetching}
      oauthReturn={refreshRequired ? undefined : oauthReturn}
      strings={{
        clientIntro: t(copy.clientGuide),
        instructionsConsent: t(copy.audienceGuide),
        accessIntro: t(copy.accessGuide),
      }}
      notice={refreshRequired ? t(copy.refreshRequired) : changed ? t(copy.changedClient) : undefined}
      error={localError ?? (candidatesQuery.error ? setupError(candidatesQuery.error, translate) : undefined)}
      onSaveProfile={saveProfile}
      onStartAuthorization={startAuthorization}
      onRefreshCandidates={refreshCandidates}
      onConnectAccount={connectAccount}
      onClose={onClose}
      onDone={onClose}
    />
  );
}
