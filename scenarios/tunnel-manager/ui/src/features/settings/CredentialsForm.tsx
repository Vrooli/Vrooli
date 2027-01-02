import type { TFunction } from "i18next";
import {
  CheckState,
  Mode,
  type ConfigReadiness,
  type CredentialCheck,
  type CredentialFieldStatus,
} from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { StatusBadge, type StatusTone as BadgeTone } from "@vrooli/react-component-library/StatusBadge/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { ShieldCheck, Trash2, KeyRound } from "lucide-react";
import { useTranslation } from "../../i18n";
import type { useCredentials } from "./useCredentials";
function checkTone(state: CheckState): BadgeTone {
  if (state === CheckState.OK) return "success";
  if (state === CheckState.INSUFFICIENT_SCOPE || state === CheckState.INVALID) return "danger";
  if (state === CheckState.MISSING) return "warning";
  if (state === CheckState.UNAVAILABLE) return "warning";
  return "neutral";
}

function checkLabel(state: CheckState) {
  if (state === CheckState.OK) return strings.config.checkOk;
  if (state === CheckState.MISSING) return strings.config.checkMissing;
  if (state === CheckState.INVALID) return strings.config.checkInvalid;
  if (state === CheckState.INSUFFICIENT_SCOPE) return strings.config.checkInsufficientScope;
  if (state === CheckState.UNAVAILABLE) return strings.config.checkUnavailable;
  return strings.config.checkUnknown;
}

function capabilityLabelKey(name: string) {
  switch (name) {
    case "cloudflare_authentication":
      return strings.config.capabilityCloudflareAuthentication;
    case "remote_ingress":
      return strings.config.capabilityRemoteIngress;
    case "dns_automation":
      return strings.config.capabilityDnsAutomation;
    case "access_app_metadata":
      return strings.config.capabilityAccessAppMetadata;
    case "gated_ui_authentication":
      return strings.config.capabilityGatedUiAuthentication;
    default:
      return undefined;
  }
}

function capabilityLabel(name: string, t: TFunction) {
  const key = capabilityLabelKey(name);
  return key ? t(key) : name;
}

function hasReadOnlyCredentialField(fields: readonly CredentialFieldStatus[]) {
  return fields.some((field) => field.present && !field.writable);
}

function credentialNextActionKey(readiness: ConfigReadiness) {
  if (readiness.missingFields.length > 0) return strings.config.nextActionMissing;
  if (!readiness.remoteAvailable) return strings.config.nextActionUnavailable;
  if (readiness.desiredMode === Mode.REMOTE) return strings.config.nextActionRemote;
  return strings.config.nextActionReady;
}

export function CredentialsForm({
  fields,
  readiness,
  actionPending,
}: {
  fields: ReturnType<typeof useCredentials>;
  readiness: ConfigReadiness;
  actionPending: boolean;
}) {
  const { t } = useTranslation();
  const {
    accountId,
    setAccountId,
    tunnelId,
    setTunnelId,
    apiToken,
    setApiToken,
    writeCredentials,
    verifyCredentialsMutation,
  } = fields;
  const credentialFields = readiness.credentialFields;
  const hasReadOnlyCredential = hasReadOnlyCredentialField(credentialFields);
  const verification = verifyCredentialsMutation.data;
  const verificationPending = verifyCredentialsMutation.isPending;
  const verificationChecks = verification?.checks ?? [];
  const verificationCapabilities = verification?.capabilities ?? [];
  return (
    <form
      data-testid={selectors.settingsPage.credentialsForm}
      className="grid min-w-0 grid-cols-1 gap-3 border-t border-app-border pt-4 md:grid-cols-3"
      onSubmit={(event) => {
        event.preventDefault();
        writeCredentials.mutate("save");
      }}
    >
      <div className="md:col-span-3">
        <h4 className="text-sm font-semibold">{t(strings.config.credentialsHeading)}</h4>
        <p className="text-sm text-app-muted-foreground">{t(strings.config.credentialsDescription)}</p>
      </div>
      <div
        data-testid={selectors.settingsPage.credentialPolicy}
        className="flex gap-3 rounded-control border border-app-border bg-app-surface-muted p-3 text-sm md:col-span-3"
      >
        <ShieldCheck aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0 text-app-primary" />
        <div className="flex flex-col gap-1">
          <span className="font-medium">{t(strings.config.credentialPolicyTitle)}</span>
          <span className="text-app-muted-foreground">{t(strings.config.credentialPolicyBody)}</span>
          <span className="text-app-muted-foreground">{t(strings.config.cloudflareTokenHelp)}</span>
        </div>
      </div>
      <p
        data-testid={selectors.settingsPage.credentialNextAction}
        className="rounded-control border border-app-border bg-app-background p-3 text-sm text-app-muted-foreground md:col-span-3"
      >
        {t(credentialNextActionKey(readiness))}
      </p>
      {hasReadOnlyCredential && (
        <p
          data-testid={selectors.settingsPage.credentialShadowWarning}
          className="rounded-control border border-app-warning/40 bg-app-warning/10 p-3 text-sm text-app-warning md:col-span-3"
        >
          {t(strings.config.credentialReadOnlyWarning)}
        </p>
      )}
      <label className="flex min-w-0 flex-col gap-1 text-sm">
        {t(strings.config.accountId)}
        <Input
          value={accountId}
          onChange={(event) => setAccountId(event.target.value)}
          data-testid={selectors.settingsPage.accountIdInput}
          autoComplete="off"
        />
      </label>
      <label className="flex min-w-0 flex-col gap-1 text-sm">
        {t(strings.config.tunnelId)}
        <Input
          value={tunnelId}
          onChange={(event) => setTunnelId(event.target.value)}
          data-testid={selectors.settingsPage.tunnelIdInput}
          autoComplete="off"
        />
      </label>
      <label className="flex min-w-0 flex-col gap-1 text-sm">
        {t(strings.config.apiToken)}
        <Input
          type="password"
          value={apiToken}
          onChange={(event) => setApiToken(event.target.value)}
          data-testid={selectors.settingsPage.apiTokenInput}
          autoComplete="off"
        />
      </label>
      <p className="text-xs text-app-muted-foreground md:col-span-3">{t(strings.config.apiTokenHelp)}</p>
      <div className="flex flex-wrap gap-2 md:col-span-3">
        <Button
          type="submit"
          disabled={actionPending || (!accountId.trim() && !tunnelId.trim() && !apiToken.trim())}
          data-testid={selectors.settingsPage.credentialsSaveButton}
          shape="square"
          size="lg"
        >
          <KeyRound aria-hidden="true" className="mr-2 h-4 w-4" />
          {t(strings.config.saveCredentials)}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={actionPending}
          data-testid={selectors.settingsPage.credentialsClearButton}
          onClick={() => writeCredentials.mutate("clear")}
          shape="square"
          size="lg"
        >
          <Trash2 aria-hidden="true" className="mr-2 h-4 w-4" />
          {t(strings.config.clearCredentials)}
        </Button>
      </div>
      {credentialFields.length > 0 && (
        <ul
          data-testid={selectors.settingsPage.credentialFields}
          className="grid grid-cols-1 gap-2 text-sm md:col-span-3 md:grid-cols-3"
          aria-label={t(strings.config.credentialFields)}
        >
          {credentialFields.map((field) => (
            <CredentialFieldItem key={field.name} field={field} t={t} />
          ))}
        </ul>
      )}
      <section
        data-testid={selectors.settingsPage.credentialVerification}
        className="flex flex-col gap-3 border-t border-app-border pt-4 md:col-span-3"
        aria-labelledby="credential-verification-heading"
      >
        <div className="flex flex-col gap-1">
          <h4 id="credential-verification-heading" className="text-sm font-semibold">
            {t(strings.config.verificationHeading)}
          </h4>
          <p className="text-sm text-app-muted-foreground">{t(strings.config.verificationDescription)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="button"
            variant="outline"
            disabled={actionPending || verificationPending}
            data-testid={selectors.settingsPage.credentialVerificationButton}
            onClick={() => verifyCredentialsMutation.mutate()}
            shape="square"
            size="lg"
          >
            <ShieldCheck aria-hidden="true" className="mr-2 h-4 w-4" />
            {verificationPending
              ? t(strings.config.verifyCredentialsLoading)
              : t(strings.config.verifyCredentials)}
          </Button>
          {verification && (
            <StatusBadge tone={verification.ready ? "success" : "warning"}>
              {verification.ready
                ? t(strings.config.verificationReady)
                : t(strings.config.verificationNeedsAttention)}
            </StatusBadge>
          )}
        </div>
        {verifyCredentialsMutation.error && (
          <p
            role="alert"
            className="rounded-control border border-app-warning/40 bg-app-warning/10 p-3 text-sm text-app-warning"
          >
            {t(strings.config.verificationUnavailable)}
          </p>
        )}
        {verificationChecks.length > 0 && (
          <>
            {verificationCapabilities.length > 0 && (
              <ul
                className="grid grid-cols-1 gap-2 md:grid-cols-2"
                aria-label={t(strings.config.capabilityReadiness)}
              >
                {verificationCapabilities.map((capability) => (
                  <li
                    key={capability.name}
                    className="rounded-control border border-app-border bg-app-surface-muted p-3"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="break-words font-medium">{capabilityLabel(capability.name, t)}</span>
                      <StatusBadge
                        tone={capability.ready ? "success" : capability.required ? "danger" : "warning"}
                      >
                        {capability.ready
                          ? t(strings.config.capabilityReady)
                          : capability.required
                            ? t(strings.config.capabilityBlocked)
                            : t(strings.config.capabilityNeedsAttention)}
                      </StatusBadge>
                    </div>
                    <p className="mt-1 text-xs text-app-muted-foreground">
                      {capability.required
                        ? t(strings.config.capabilityRequired)
                        : t(strings.config.capabilityInformational)}
                    </p>
                    {capability.reason && <p className="mt-2 text-xs text-app-warning">{capability.reason}</p>}
                  </li>
                ))}
              </ul>
            )}
            <ul
              data-testid={selectors.settingsPage.credentialVerificationResult}
              className="grid grid-cols-1 gap-2 md:grid-cols-2"
            >
              {verificationChecks.map((check) => (
                <CredentialCheckItem key={`${check.name}-${check.detail}`} check={check} t={t} />
              ))}
            </ul>
          </>
        )}
      </section>
    </form>
  );
}
function formatCredentialField(field: CredentialFieldStatus, t: TFunction) {
  return t(strings.config.credentialFieldStatus, {
    name: field.name,
    state: field.present ? t(strings.config.credentialPresent) : t(strings.config.credentialMissing),
    source: field.source || t(strings.config.none),
    writable: field.writable ? t(strings.config.credentialWritable) : t(strings.config.credentialReadOnly),
  });
}

function CredentialFieldItem({ field, t }: { field: CredentialFieldStatus; t: TFunction }) {
  return (
    <li className="rounded-control border border-app-border bg-app-surface-muted p-3">
      <span className="block break-words font-medium text-app-foreground">{field.name}</span>
      <span className="block text-app-muted-foreground">{formatCredentialField(field, t)}</span>
    </li>
  );
}

function CredentialCheckItem({ check, t }: { check: CredentialCheck; t: TFunction }) {
  return (
    <li
      data-testid={selectors.settingsPage.credentialVerificationCheck}
      className="rounded-control border border-app-border bg-app-surface-muted p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="break-words font-medium">{check.name}</span>
        <div className="flex flex-wrap items-center justify-end gap-2">
          {!check.required && (
            <span className="text-xs text-app-muted-foreground">{t(strings.config.informational)}</span>
          )}
          <StatusBadge tone={checkTone(check.state)}>{t(checkLabel(check.state))}</StatusBadge>
        </div>
      </div>
      {check.capability && (
        <p className="mt-1 text-xs text-app-muted-foreground">
          {t(strings.config.checkCapability, { capability: capabilityLabel(check.capability, t) })}
        </p>
      )}
      {check.detail && <p className="mt-1 text-xs text-app-muted-foreground">{check.detail}</p>}
      {check.remediation && (
        <p className="mt-2 text-xs text-app-warning">
          {t(strings.config.checkRemediation, { remediation: check.remediation })}
        </p>
      )}
    </li>
  );
}
