import { useCallback, useEffect, useState } from "react";
import { Select } from "@vrooli/react-component-library/Select/2";
import { useTranslation } from "react-i18next";
import { createAIPrivacyConsent, listAIPrivacyConsent, revokeAIPrivacyConsent, AI_PRIVACY_CONSENT_SESSION_KEY, AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY, type AIPrivacyConsentGrant } from "../../api/ai";
import { strings } from "../../consts/strings";
import { errorReference, logActionFailure } from "../../lib/errors";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";

type RemoteSource = AIPrivacyConsentGrant["source"];

function reportFailure(operation: string, cause: unknown, fallback: string, context?: Record<string, string | number | boolean>): string {
  const error = logActionFailure(operation, cause, context);
  const reference = errorReference(error);
  return `${error.message || fallback}${reference ? ` (${reference})` : ""}`;
}

export function RemoteAIConsentSettings() {
  const { t, i18n } = useTranslation();
  const [source, setSource] = useState<RemoteSource>("own-key");
  const [grants, setGrants] = useState<AIPrivacyConsentGrant[]>([]);
  const [hasSessionGrant, setHasSessionGrant] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [storageError, setStorageError] = useState("");

  const refresh = useCallback(async () => {
    try {
      const status = await listAIPrivacyConsent();
      setGrants(status.grants);
      setError("");
    } catch (reason) {
      setError(reportFailure("ai.privacy_consent.list", reason, t(strings.terminalLauncher.privacyConsent.loadError)));
    }
  }, [t]);

  const readSessionGrant = useCallback((selectedSource: RemoteSource) => {
    try {
      const receipt = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SESSION_KEY);
      const source = window.sessionStorage.getItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY);
      setHasSessionGrant(Boolean(receipt) && source === selectedSource);
      setStorageError("");
    } catch (reason) {
      setHasSessionGrant(false);
      setStorageError(reportFailure(
        "ai.privacy_consent.session_receipt.read",
        reason,
        t(strings.terminalLauncher.privacyConsent.loadError),
      ));
    }
  }, [t]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    readSessionGrant(source);
  }, [readSessionGrant, source]);

  const grant = async () => {
    setBusy(true);
    setError("");
    try {
      const created = await createAIPrivacyConsent(source);
      try {
        window.sessionStorage.setItem(AI_PRIVACY_CONSENT_SESSION_KEY, created.receipt);
        window.sessionStorage.setItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY, source);
        setHasSessionGrant(true);
        setStorageError("");
      } catch (reason) {
        setHasSessionGrant(false);
        setStorageError(reportFailure(
          "ai.privacy_consent.session_receipt.write",
          reason,
          t(strings.terminalLauncher.privacyConsent.saveError),
          { resource_id: created.grant.id },
        ));
      }
      await refresh();
    } catch (reason) {
      setError(reportFailure("ai.privacy_consent.grant", reason, t(strings.terminalLauncher.privacyConsent.saveError)));
    } finally {
      setBusy(false);
    }
  };

  const revoke = async (id: string) => {
    setBusy(true);
    setError("");
    try {
      await revokeAIPrivacyConsent(id);
      setHasSessionGrant(false);
      try {
        window.sessionStorage.removeItem(AI_PRIVACY_CONSENT_SESSION_KEY);
        window.sessionStorage.removeItem(AI_PRIVACY_CONSENT_SOURCE_SESSION_KEY);
        setStorageError("");
      } catch (reason) {
        setStorageError(reportFailure(
          "ai.privacy_consent.session_receipt.remove",
          reason,
          t(strings.terminalLauncher.privacyConsent.revokeError),
          { resource_id: id },
        ));
      }
      await refresh();
    } catch (reason) {
      setError(reportFailure("ai.privacy_consent.revoke", reason, t(strings.terminalLauncher.privacyConsent.revokeError), { resource_id: id }));
    } finally {
      setBusy(false);
    }
  };

  const liveGrants = grants.filter((item) => !item.revoked_at && Date.parse(item.expires_at) > Date.now());
  const sourceLabel = (value: RemoteSource) => value === "own-key"
    ? t(strings.terminalLauncher.privacyConsent.ownKey)
    : t(strings.terminalLauncher.privacyConsent.credits);
  return (
    <section aria-labelledby="remote-ai-consent-title" data-testid="remote-ai-consent" className="mt-3 rounded-lg border border-wc-default bg-wc-surface p-3">
      <h3 id="remote-ai-consent-title" className="text-sm font-semibold text-wc-text-primary">{t(strings.terminalLauncher.privacyConsent.title)}</h3>
      <p className="mt-1 text-xs leading-5 text-wc-text-muted">
        {t(strings.terminalLauncher.privacyConsent.description)}
      </p>
      <label className="mt-3 block text-xs font-medium text-wc-text-primary" htmlFor="remote-ai-consent-source">{t(strings.terminalLauncher.privacyConsent.source)}</label>
      <Select
        id="remote-ai-consent-source"
        data-testid="remote-ai-consent-source"
        className="mt-1"
        value={source}
        options={[
          { value: "own-key", label: sourceLabel("own-key") },
          { value: "vrooli-credits", label: sourceLabel("vrooli-credits") },
        ]}
        onValueChange={(value) => {
          if (value !== "own-key" && value !== "vrooli-credits") return;
          setSource(value);
        }}
      />
      <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-wc-default pt-3">
        <Button type="button" size="sm" variant="secondary" disabled={busy} onClick={() => void grant()} data-testid="remote-ai-consent-grant" className="min-h-11"
          aria-label={busy ? undefined : t(strings.terminalLauncher.privacyConsent.allow, { source: sourceLabel(source) })}>
          {busy ? t(strings.terminalLauncher.privacyConsent.saving) : t(strings.terminalLauncher.privacyConsent.allowAction)}
        </Button>
        <span role="status" className="text-xs text-wc-text-muted">
          {hasSessionGrant ? t(strings.terminalLauncher.privacyConsent.receiptActive) : t(strings.terminalLauncher.privacyConsent.receiptInactive)}
        </span>
      </div>
      {liveGrants.length > 0 && (
        <ul className="mt-3 space-y-2 border-t border-wc-default pt-2" aria-label={t(strings.terminalLauncher.privacyConsent.activeGrants)}>
          {liveGrants.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 text-xs text-wc-text-muted">
              <span>{t(strings.terminalLauncher.privacyConsent.allowedUntil, { source: sourceLabel(item.source), date: new Date(item.expires_at).toLocaleDateString(i18n.resolvedLanguage) })}</span>
              <Button type="button" size="sm" variant="secondary" disabled={busy} onClick={() => void revoke(item.id)} data-testid={`remote-ai-consent-revoke-${item.id}`} className="min-h-11">{t(strings.terminalLauncher.privacyConsent.revoke)}</Button>
            </li>
          ))}
        </ul>
      )}
      {error && <p role="alert" className="mt-2 text-xs text-wc-error-text">{error}</p>}
      {storageError && <p role="alert" className="mt-2 text-xs text-wc-error-text">{storageError}</p>}
    </section>
  );
}
