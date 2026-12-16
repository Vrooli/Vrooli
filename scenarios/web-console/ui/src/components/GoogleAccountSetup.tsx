import { useEffect, useMemo, useState } from "react";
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
import { APIError } from "../lib/errors";
import { strings } from "../consts/strings";

const PROFILE_ID = "default";
const copy = strings.integrationsPanel.googleSetup;

interface GoogleAccountSetupProps {
  onClose: () => void;
  oauthReturn?: GoogleAccountReturn;
}

function callbackURI(): string {
  if (typeof window === "undefined") return "";
  try {
    const origin = new URL(window.location.href).origin;
    if (!/^https?:$/.test(new URL(origin).protocol)) return "";
    return `${origin}/api/v1/integrations/google/oauth/callback`;
  } catch {
    return "";
  }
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
  const profile = profileQuery.data ? toProfile(profileQuery.data) : null;

  const candidatesQuery = useActionQuery({
    queryKey: ["google-oauth-candidates"],
    queryFn: () => listGoogleAuthorizationCandidates(),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    meta: { operation: "google_account.authorization_candidates.list" },
  });

  useEffect(() => {
    if (profileQuery.error) setLocalError(setupError(profileQuery.error, translate));
  }, [profileQuery.error, translate]);

  useEffect(() => {
    if (candidatesQuery.error) setLocalError(setupError(candidatesQuery.error, translate));
  }, [candidatesQuery.error, translate]);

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
        reauthorize: options.reauthorize,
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

  const queryError = profileQuery.error ? setupError(profileQuery.error, translate) : undefined;

  return (
    <GoogleAccountConnect
      callbackUri={callbackUri}
      profileId={PROFILE_ID}
      profile={profile}
      profileLoading={profileQuery.isLoading}
      candidates={candidates}
      candidatesLoading={candidatesQuery.isLoading || candidatesQuery.isFetching}
      oauthReturn={oauthReturn}
      error={localError ?? queryError}
      onSaveProfile={saveProfile}
      onStartAuthorization={startAuthorization}
      onRefreshCandidates={refreshCandidates}
      onConnectAccount={connectAccount}
      onClose={onClose}
      onDone={onClose}
    />
  );
}
