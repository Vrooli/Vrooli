import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { Link, useSearchParams } from "react-router-dom";
import { CheckCircle2, GitCompareArrows, Globe, RefreshCw, RotateCcw } from "lucide-react";
import { DomainSteps, PhoneHandoff } from "../features/overview/PhoneHandoff";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { QueryState } from "../components/ui/QueryState";
import { StatusBadge, type StatusTone as BadgeTone } from "@vrooli/react-component-library/StatusBadge/1";
import { configClient } from "../api/config";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { errorMessage } from "../lib/errorMessage";
import { OperatorPreferences } from "../features/settings/OperatorPreferences";
import { Mode } from "@vrooli/proto-types/tunnel-manager/v1/config/config_pb";
import { modeLabelKey, readinessTone } from "../features/settings/readiness";
import { useCredentials } from "../features/settings/useCredentials";
import { CredentialsForm } from "../features/settings/CredentialsForm";
const CONFIG_QUERY_KEY = ["config-state"] as const;

function syncSummary(resp: Awaited<ReturnType<typeof configClient.sync>>, t: TFunction) {
  if (resp.message) return resp.message;
  if (resp.setupRequired) {
    return t(strings.config.syncSetupRequired, { fields: resp.missingFields.join(", ") });
  }
  if (resp.noChanges) return t(strings.config.syncNoChanges);
  return t(strings.config.syncChanged, {
    added: resp.added.length,
    removed: resp.removed.length,
  });
}

/**
 * Settings page. Owns first-run setup and operator preferences: config
 * readiness, local/remote mode, ingress sync, theme, and locale.
 */
export function SettingsPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [params] = useSearchParams();
  const requestedApp = params.get("phone") ?? "";
  const target = /^[a-z0-9][a-z0-9-]{0,62}$/.test(requestedApp) ? requestedApp : "";
  const setup = strings.overview.quickSetup;
  const configQuery = useQuery({ queryKey: CONFIG_QUERY_KEY, queryFn: () => configClient.getConfig({}) });
  const refreshConfig = () => queryClient.invalidateQueries({ queryKey: CONFIG_QUERY_KEY });

  const dryRunMutation = useMutation({
    mutationFn: () => configClient.sync({ dryRun: true }),
  });
  const syncMutation = useMutation({
    mutationFn: () => configClient.sync({ dryRun: false }),
    onSuccess: () => void refreshConfig(),
  });
  const switchModeMutation = useMutation({
    mutationFn: (targetMode: Mode) => configClient.switchMode({ targetMode }),
    onSuccess: () => void refreshConfig(),
  });
  const reconcileMutation = useMutation({
    mutationFn: () => configClient.sync({}),
    onSuccess: () => void refreshConfig(),
  });
  const publicExposureMutation = useMutation({
    mutationFn: (enabled: boolean) => configClient.setPublicExposure({ enabled }),
    onSuccess: () => void refreshConfig(),
  });

  const fields = useCredentials(refreshConfig);
  const { writeCredentials, verifyCredentialsMutation } = fields;
  const config = configQuery.data?.config;
  const readiness = configQuery.data?.readiness;
  const syncResult = syncMutation.data ?? dryRunMutation.data;
  const credentialMutationResult = writeCredentials.data;
  const actionError =
    dryRunMutation.error ??
    syncMutation.error ??
    switchModeMutation.error ??
    reconcileMutation.error ??
    writeCredentials.error ??
    publicExposureMutation.error;

  const actionPending =
    dryRunMutation.isPending ||
    syncMutation.isPending ||
    switchModeMutation.isPending ||
    reconcileMutation.isPending ||
    writeCredentials.isPending ||
    publicExposureMutation.isPending ||
    verifyCredentialsMutation.isPending;
  const reconcileResult = reconcileMutation.data;
  const settingsState = configQuery.isLoading
    ? "loading"
    : configQuery.error
      ? "error"
      : readiness
        ? "ready"
        : "empty";

  const credentials = config && readiness && (
    <CredentialsForm fields={fields} readiness={readiness} actionPending={actionPending} />
  );
  const feedback = (
    <>
      {credentialMutationResult && (
        <p className="text-sm text-app-muted-foreground">
          {credentialMutationResult === "save"
            ? t(strings.config.credentialSaved)
            : t(strings.config.credentialCleared)}
        </p>
      )}
      {actionError && (
        <p data-testid={selectors.settingsPage.actionError} role="alert" className="text-sm text-app-danger">
          {errorMessage(actionError, t)}
        </p>
      )}
    </>
  );

  if (target) {
    return (
      <Stack
        gap="lg"
        className="mx-auto w-full max-w-2xl"
        data-testid={selectors.pages.settings}
        data-experience-surface="settings-readiness"
        data-experience-state={settingsState}
      >
        <h2 className="text-2xl font-semibold">{t(setup.connect, { app: target })}</h2>
        <PhoneHandoff key={target} target={target}>
          <QueryState
            isLoading={configQuery.isLoading}
            error={configQuery.error}
            loadingLabel={t(strings.config.loading)}
            errorLabel={t(strings.config.error)}
          >
            {readiness && (!readiness.remoteAvailable || credentialMutationResult === "save") && (
              <Stack gap="lg">
                <p>{t(setup.firstRun)}</p>
                <DomainSteps />
                {credentials}
                {feedback}
              </Stack>
            )}
          </QueryState>
        </PhoneHandoff>
        <Link className="underline" to="/admin/settings">
          {t(setup.open)}
        </Link>
      </Stack>
    );
  }

  return (
    <section
      data-testid={selectors.pages.settings}
      data-experience-surface="settings-readiness"
      data-experience-state={settingsState}
      aria-labelledby="settings-heading"
      className="flex min-w-0 flex-col gap-6 [overflow-wrap:anywhere] [&_button]:h-auto [&_button]:max-w-full [&_button]:whitespace-normal"
    >
      <h2 id="settings-heading" className="text-2xl font-semibold">
        {t(strings.pages.settings.title)}
      </h2>

      <section
        data-testid={selectors.settingsPage.configPanel}
        className="flex flex-col gap-4 rounded-panel border border-app-border bg-app-surface p-4"
      >
        <div className="flex flex-col gap-1">
          <h3 className="text-lg font-semibold">{t(strings.config.setupHeading)}</h3>
          <p className="text-sm text-app-muted-foreground">{t(strings.config.setupDescription)}</p>
        </div>
        <QueryState
          isLoading={configQuery.isLoading}
          error={configQuery.error}
          loadingLabel={t(strings.config.loading)}
          errorLabel={t(strings.config.error)}
        >
          {config && readiness && (
            <>
              <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
                <ReadinessItem
                  label={t(strings.config.currentMode)}
                  value={t(modeLabelKey(config.mode))}
                  testId={selectors.settingsPage.currentMode}
                />
                <ReadinessItem
                  label={t(strings.config.remoteAvailability)}
                  value={readiness.remoteAvailable ? t(strings.config.available) : t(strings.config.unavailable)}
                  tone={readiness.remoteAvailable ? "success" : "warning"}
                  testId={selectors.settingsPage.remoteAvailable}
                />
                <ReadinessItem
                  label={t(strings.config.credentialSource)}
                  value={readiness.credentialSource || t(strings.config.none)}
                  testId={selectors.settingsPage.credentialSource}
                />
                <ReadinessItem
                  label={t(strings.config.syncReadiness)}
                  value={readiness.syncReady ? t(strings.config.ready) : t(strings.config.setupRequired)}
                  tone={readinessTone(readiness.remoteAvailable, readiness.syncReady)}
                  testId={selectors.settingsPage.syncReady}
                />
              </div>

              <dl className="grid gap-3 text-sm md:grid-cols-2">
                <Detail label={t(strings.config.tunnelId)} value={config.tunnelId || t(strings.config.notSet)} />
                <Detail label={t(strings.config.accountId)} value={config.accountId || t(strings.config.notSet)} />
                <Detail
                  label={t(strings.config.credentialRef)}
                  value={readiness.credentialRef || t(strings.config.notSet)}
                />
                <Detail
                  label={t(strings.config.localConfigPath)}
                  value={readiness.localConfigPath || t(strings.config.notSet)}
                />
                <Detail
                  label={t(strings.config.metricsEndpoint)}
                  value={config.promEndpoint || t(strings.config.notSet)}
                />
              </dl>

              {readiness.missingFields.length > 0 && (
                <p data-testid={selectors.settingsPage.missingFields} className="text-sm text-app-warning">
                  {t(strings.config.missingFields, { fields: readiness.missingFields.join(", ") })}
                </p>
              )}

              {credentials}

              <div className="flex flex-wrap gap-2 border-t border-app-border pt-4">
                <Button
                  type="button"
                  variant={config.mode === Mode.LOCAL ? "default" : "outline"}
                  disabled={actionPending || config.mode === Mode.LOCAL}
                  data-testid={selectors.settingsPage.localModeButton}
                  onClick={() => switchModeMutation.mutate(Mode.LOCAL)}
                  shape="square"
                  size="lg"
                >
                  <RotateCcw aria-hidden="true" className="mr-2 h-4 w-4" />
                  {t(strings.config.useLocalMode)}
                </Button>
                <Button
                  type="button"
                  variant={config.mode === Mode.REMOTE ? "default" : "outline"}
                  disabled={actionPending || config.mode === Mode.REMOTE || !readiness.remoteAvailable}
                  data-testid={selectors.settingsPage.remoteModeButton}
                  onClick={() => switchModeMutation.mutate(Mode.REMOTE)}
                  shape="square"
                  size="lg"
                >
                  <CheckCircle2 aria-hidden="true" className="mr-2 h-4 w-4" />
                  {t(strings.config.useRemoteMode)}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={actionPending}
                  data-testid={selectors.settingsPage.syncDryRunButton}
                  onClick={() => dryRunMutation.mutate()}
                  shape="square"
                  size="lg"
                >
                  <RefreshCw aria-hidden="true" className="mr-2 h-4 w-4" />
                  {t(strings.config.syncDryRun)}
                </Button>
                <Button
                  type="button"
                  disabled={actionPending || !readiness.syncReady}
                  data-testid={selectors.settingsPage.syncApplyButton}
                  onClick={() => syncMutation.mutate()}
                  shape="square"
                  size="lg"
                >
                  <CheckCircle2 aria-hidden="true" className="mr-2 h-4 w-4" />
                  {t(strings.config.syncApply)}
                </Button>
              </div>

              {syncResult && (
                <p data-testid={selectors.settingsPage.syncResult} className="text-sm text-app-muted-foreground">
                  {syncSummary(syncResult, t)}
                </p>
              )}

              <div className="flex flex-col gap-3 border-t border-app-border pt-4">
                <h4 className="text-sm font-semibold">{t(strings.config.reconcileHeading)}</h4>
                <p
                  data-testid={selectors.settingsPage.switchModeNote}
                  className="text-sm text-app-muted-foreground"
                >
                  {t(strings.config.switchModeNote)}
                </p>
                <div className="flex flex-wrap items-center gap-3">
                  <Button
                    type="button"
                    disabled={actionPending}
                    data-testid={selectors.settingsPage.reconcileNowButton}
                    onClick={() => reconcileMutation.mutate()}
                    shape="square"
                    size="lg"
                  >
                    <RefreshCw aria-hidden="true" className="mr-2 h-4 w-4" />
                    {t(strings.config.reconcileNow)}
                  </Button>
                  <Link
                    to="/drift"
                    data-testid={selectors.settingsPage.reviewDriftLink}
                    className="inline-flex items-center gap-2 text-sm text-app-primary underline-offset-2 hover:underline"
                  >
                    <GitCompareArrows aria-hidden="true" className="h-4 w-4" />
                    {t(strings.config.reviewDrift)}
                  </Link>
                </div>
                {reconcileResult && (
                  <p
                    data-testid={selectors.settingsPage.reconcileResult}
                    className="text-sm text-app-muted-foreground"
                  >
                    {t(strings.config.reconcileResult, {
                      added: reconcileResult.added.length,
                      removed: reconcileResult.removed.length,
                    })}
                  </p>
                )}
              </div>

              <div
                data-testid={selectors.settingsPage.publicExposurePanel}
                className="flex flex-col gap-3 border-t border-app-border pt-4"
              >
                <div className="flex flex-col gap-1">
                  <h4 className="text-sm font-semibold">{t(strings.config.publicExposureHeading)}</h4>
                  <p className="text-sm text-app-muted-foreground">{t(strings.config.publicExposureBody)}</p>
                </div>
                <div className="flex flex-wrap items-center gap-3">
                  <StatusBadge
                    tone={config.publicExposureEnabled ? "success" : "neutral"}
                    data-testid={selectors.settingsPage.publicExposureState}
                  >
                    {config.publicExposureEnabled
                      ? t(strings.config.publicExposureOn)
                      : t(strings.config.publicExposureOff)}
                  </StatusBadge>
                  <Button
                    type="button"
                    variant={config.publicExposureEnabled ? "outline" : "default"}
                    disabled={actionPending}
                    data-testid={selectors.settingsPage.publicExposureToggle}
                    onClick={() => publicExposureMutation.mutate(!config.publicExposureEnabled)}
                    shape="square"
                    size="lg"
                  >
                    <Globe aria-hidden="true" className="mr-2 h-4 w-4" />
                    {config.publicExposureEnabled
                      ? t(strings.config.publicExposureDisable)
                      : t(strings.config.publicExposureEnable)}
                  </Button>
                  <Link
                    to="/drift"
                    data-testid={selectors.settingsPage.publicExposureStatusLink}
                    className="inline-flex items-center gap-2 text-sm text-app-primary underline-offset-2 hover:underline"
                  >
                    <GitCompareArrows aria-hidden="true" className="h-4 w-4" />
                    {t(strings.config.publicExposureViewStatus)}
                  </Link>
                </div>
              </div>

              {feedback}
            </>
          )}
        </QueryState>
      </section>

      <OperatorPreferences />
    </section>
  );
}

function ReadinessItem({
  label,
  value,
  tone = "neutral",
  testId,
}: {
  label: string;
  value: string;
  tone?: BadgeTone;
  testId: string;
}) {
  return (
    <div className="flex flex-col gap-1 rounded-control border border-app-border bg-app-surface-muted p-3">
      <span className="text-xs uppercase text-app-muted-foreground">{label}</span>
      <StatusBadge tone={tone} data-testid={testId}>
        {value}
      </StatusBadge>
    </div>
  );
}

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs uppercase text-app-muted-foreground">{label}</dt>
      <dd className="break-words font-medium">{value}</dd>
    </div>
  );
}
