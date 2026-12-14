// DOC: docs/internal/SEAMS.md#capability-registry-seam-api
// DOC: docs/internal/SEAMS.md#connected-scenarios-registry-seam-api-ui
import { useMemo, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery, useActionMutation } from "../lib/actionQueries";
import { ExternalLink } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { useCapabilities } from "../hooks/useCapabilities";
import { strings } from "../consts/strings";
import { runCapabilityAction, type CapabilityActionResponse, type CapabilityState } from "../api/capabilities";
import { fetchScenarioLink } from "../api/notifications";
import {
  getCommercialContext,
  getSubscriptionSummary,
  getConnections,
  checkProvider,
  isCommercialContentVisible,
  removeOpenRouterKey,
  safeCommercialDestination,
  testOpenRouterKey,
  type ManagedConnection,
} from "../api/monetization";
import { APIError } from "../lib/errors";
import { getAccessToken } from "../lib/auth";
import { PrivateBrowserLaunch } from "../features/desktop/PrivateBrowserLaunch";
import KeyControls from "./KeyControls";
import PublicMCPChecks from "./PublicMCPChecks";
import GoogleAccountSetup from "./GoogleAccountSetup";
import OptionalDependencies from "./OptionalDependencies";
import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import {
  IntegrationsOverview,
  type IntegrationGroup,
  type IntegrationItem,
  type IntegrationStatus,
  type IntegrationsOverviewStrings,
} from "@vrooli/react-component-library/IntegrationsOverview/1";

interface IntegrationsPanelProps {
  open: boolean;
  /** Shown above the summary on the overview, not on a detail view. */
  header?: ReactNode;
}

const P = strings.integrationsPanel;
type ProviderStatusMessage = typeof P.providerAccepted | typeof P.providerRejected | typeof P.providerPermissionDenied |
  typeof P.providerBillingRequired | typeof P.providerRateLimited | typeof P.providerQuotaExhausted |
  typeof P.providerUnavailable | typeof P.providerUnexpectedResponse;

function initialsOf(name: string): string {
  const words = name.replace(/[^A-Za-z0-9 ]+/g, " ").trim().split(/\s+/);
  return ((words[0]?.[0] ?? "") + (words[1]?.[0] ?? words[0]?.[1] ?? "")).toUpperCase();
}

function humanize(slug: string): string {
  const words = slug.replace(/[-_.]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

function formatTime(value: string | undefined, locale: string): string | undefined {
  if (!value) return undefined;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return undefined;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(date);
}

const ACCOUNT_STATUS: Record<ManagedConnection["status"], { status: IntegrationStatus; label: keyof typeof P.accountStatus }> = {
  connected: { status: "ready", label: "connected" },
  checking: { status: "checking", label: "checking" },
  needs_attention: { status: "limited", label: "needsAttention" },
  expired: { status: "limited", label: "expired" },
  insufficient_scope: { status: "limited", label: "insufficientScope" },
  offline: { status: "limited", label: "offline" },
  disconnected: { status: "off", label: "disconnected" },
  revoked: { status: "off", label: "revoked" },
  provider_unavailable: { status: "off", label: "providerUnavailable" },
  unknown: { status: "unknown", label: "unknown" },
};

function supportsCredentialActions(actions?: string[]): boolean {
  return Boolean(actions?.some((action) => action === "test" || action === "delete"));
}

function ConnectionActions({ supportedActions }: { supportedActions: string[] }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [message, setMessage] = useState<string>();
  const [confirmRemove, setConfirmRemove] = useState(false);
  const testMutation = useActionMutation({
    mutationFn: testOpenRouterKey,
    onSuccess: (result) => {
      setMessage(result.valid ? t(P.connectionVerified) : t(P.connectionTestFailed));
      void queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
    },
    onError: () => { setMessage(t(P.connectionTestUnavailable)); },
    meta: { operation: "integrations.openrouter_key.test" },
  });
  const removeMutation = useActionMutation({
    mutationFn: removeOpenRouterKey,
    onSuccess: () => {
      setMessage(t(P.connectionRemoved));
      void queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
    },
    onError: () => { setMessage(t(P.connectionRemoveFailed)); },
    meta: { operation: "integrations.openrouter_key.remove" },
  });
  const busy = testMutation.isPending || removeMutation.isPending;

  return (
    <div className="flex flex-wrap items-center gap-2">
      {supportedActions.includes("test") && (
        <Button type="button" size="sm" variant="secondary" disabled={busy} onClick={() => { setMessage(undefined); testMutation.mutate(); }}>
          {testMutation.isPending ? t(P.testingConnection) : t(P.testConnection)}
        </Button>
      )}
      {supportedActions.includes("delete") && (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() => { setConfirmRemove(true); }}
        >
          {removeMutation.isPending ? t(P.removingConnection) : t(P.removeConnection)}
        </Button>
      )}
      {message && <span role="status" className="text-sm text-wc-text-muted">{message}</span>}
      <AlertDialog open={confirmRemove} title={t(P.removeConnection)} description={t(P.connectionRemoveConfirm)} destructive busy={removeMutation.isPending} onCancel={() => { setConfirmRemove(false); }} onConfirm={() => { setMessage(undefined); removeMutation.mutate(undefined, { onSettled: () => { setConfirmRemove(false); } }); }} confirmLabel={t(P.removeConnection)} cancelLabel={t(P.keyCancel)} />
    </div>
  );
}

/** Resolved only when its detail view is open, so the overview costs no link lookups. */
function OpenScenarioLink({ slug, name }: { slug: string; name: string }) {
  const { t } = useTranslation();
  const link = useActionQuery({
    queryKey: ["scenario-link", slug],
    queryFn: () => fetchScenarioLink(slug),
    staleTime: 5 * 60_000,
    retry: false,
    meta: { operation: "integrations.scenario_link.get", context: { scenario: slug } },
  });
  if (!link.data) return null;
  return (
    <a
      href={link.data}
      target="_blank"
      rel="noopener noreferrer"
      data-testid={`integration-open-${slug}`}
      className="inline-flex min-h-11 items-center justify-center gap-1.5 self-center rounded-md px-3 text-sm font-medium text-wc-accent hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-wc-accent"
    >
      {t(P.openApp, { name })}
      <ExternalLink className="h-4 w-4" aria-hidden="true" />
    </a>
  );
}

interface ActionOutcome {
  capabilityId: string;
  success: boolean;
  text: string;
}

function dependencyDetails(
  cap: CapabilityState,
  pendingId: string | undefined,
  outcome: ActionOutcome | undefined,
  run: (cap: CapabilityState) => void,
  t: TFunction,
): Partial<IntegrationItem> {
  const unavailable = cap.status === "unavailable";
  const missing = unavailable && cap.dependencyKind === "resource" && cap.actionKind === "operator_command";
  const canRun = unavailable && (cap.dependencyKind === "scenario"
    ? cap.actionKind === "scenario_start" || cap.actionKind === "scenario_restart"
    : cap.actionKind === "operator_command");
  const unsupportedAction = unavailable && !missing && !canRun
    ? cap.operatorCommand
      ? t(P.unsupportedActionCommand, { command: cap.operatorCommand })
      : t(P.unsupportedActionUnavailable)
    : undefined;
  return {
    ...(unavailable && !missing ? { problem: { title: t(P.genericProblemTitle, { name: humanize(cap.name) }), description: [cap.message || cap.description, unsupportedAction].filter(Boolean).join(" ") } } : {}),
    ...(missing ? {status: "missing" as const} : {}),
    action: canRun ? { label: cap.actionLabel || t(P.startAction), pendingLabel: t(P.actionRunning), pending: pendingId === cap.id, onRun: () => { run(cap); } } : undefined,
    inlineAction: cap.dependencyKind === "resource",
    detail: cap.dependencyKind === "scenario" && cap.dependencySlug ? <OpenScenarioLink slug={cap.dependencySlug} name={humanize(cap.dependencySlug)} /> : undefined,
    message: outcome ? { text: outcome.text, tone: outcome.success ? "success" : "danger" } : undefined,
  };
}

function ProviderCheck({ id, connector, destination, state }: {
  id: string;
  connector: string;
  destination: string;
  state?: string;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const check = useActionMutation({
    mutationFn: () => checkProvider(id, connector),
    // A response can be lost after Hub has recorded the result. Always
    // reread the account and never replay a provider request automatically.
    onSettled: () => client.invalidateQueries({ queryKey: ["integration-connections"] }),
    retry: false,
    meta: { operation: "integrations.provider.check" },
  });
  const statusKey = state ? ({
    accepted: P.providerAccepted,
    rejected: P.providerRejected,
    permission_denied: P.providerPermissionDenied,
    billing_required: P.providerBillingRequired,
    rate_limited: P.providerRateLimited,
    quota_exhausted: P.providerQuotaExhausted,
    unavailable: P.providerUnavailable,
    unexpected_response: P.providerUnexpectedResponse,
  } as Record<string, ProviderStatusMessage>)[state] : undefined;

  return (
    <div className="grid gap-2 break-words">
      <p className="text-sm [overflow-wrap:anywhere]">{t(P.checkDestination, { destination })}</p>
      <Button type="button" size="sm" variant="secondary" disabled={check.isPending} onClick={() => { check.mutate(); }}>
        {check.isPending ? t(P.testingConnection) : t(P.checkProvider)}
      </Button>
      {check.isError && <p role="alert">{t(P.connectionTestUnavailable)}</p>}
      {!check.isPending && !check.isError && state && state !== "unchecked" && state !== "stale" && (
        <p role="status">{t(statusKey ?? P.providerFailed)}</p>
      )}
    </div>
  );
}

function accountItem(connection: ManagedConnection, t: TFunction, locale: string): IntegrationItem {
  const key = Boolean(connection.connector_id && connection.connector_id !== "gmail");
  const saved = key && connection.status === "connected";
  const unchecked = saved && (!connection.provider_state || connection.provider_state === "unchecked");
  const storageDue = saved && connection.freshness !== "fresh";
  const providerIssue = saved && !unchecked && connection.provider_state !== "accepted";
  const checkDue = unchecked && Boolean(connection.provider_check);
  const problem = storageDue || providerIssue;
  const guidance = [
    storageDue ? t(P.keyStorageDue) : undefined,
    checkDue ? t(P.providerUnchecked) : undefined,
    providerIssue || !saved ? connection.next_action : undefined,
  ].filter(Boolean).join(" ");
  const mapped = ACCOUNT_STATUS[problem ? "needs_attention" : connection.status];
  const managed = key && Boolean(connection.supported_actions?.length);
  const showControls = !key && connection.provider.toLowerCase() === "openrouter" && supportsCredentialActions(connection.supported_actions);
  const name = connection.connection_name || humanize(connection.provider);
  const verified = formatTime(connection.last_verified_at, locale);
  const providerChecked = formatTime(connection.provider_checked_at, locale);
  const subtitle = [connection.account_label, verified ? t(key ? P.keyChecked : P.accountVerified, { time: verified }) : undefined, providerChecked ? t(P.providerChecked, { time: providerChecked }) : undefined].filter(Boolean).join(" · ");
  const hasProblem = checkDue || mapped.status === "limited" || mapped.status === "off";
  return {
    id: `account:${connection.id}`,
    name,
    subtitle: subtitle || undefined,
    provider: humanize(connection.provider),
    initials: initialsOf(connection.provider),
    status: unchecked && !problem ? "unknown" : mapped.status,
    statusLabel: unchecked && !problem ? t(P.keySaved) : t(P.accountStatus[mapped.label]),
    problem: hasProblem ? { title: t(P.accountProblem, { name }), description: guidance || undefined } : undefined,
    facts: [
      ...(connection.provider_state === "accepted" && connection.next_action ? [{ label: t(P.checkProvider), value: connection.next_action }] : []),
      ...(connection.scopes?.length ? [{ label: t(P.facts.scopes), value: connection.scopes.join(", ") }] : []),
      ...(connection.bindings?.length ? [{ label: t(P.facts.usedBy), value: connection.bindings.join(", ") }] : []),
      ...(connection.freshness ? [{ label: t(P.facts.freshness), value: connection.freshness }] : []),
    ],
    detail: (connection.provider_check && connection.connector_id) || managed || showControls ? (
      <div className="grid gap-3">
        {connection.provider_check && connection.connector_id && (
          <ProviderCheck
            key={`provider:${connection.id}:${connection.connector_id}`}
            id={connection.id}
            connector={connection.connector_id}
            destination={connection.provider_check}
            state={connection.provider_state}
          />
        )}
        {managed && <KeyControls key={connection.id} connection={connection} />}
        {showControls && <ConnectionActions supportedActions={connection.supported_actions ?? []} />}
      </div>
    ) : undefined,
    selectable: true,
  };
}

const OVERVIEW_STRING_KEYS = [
  "summaryAllReady", "summarySomeReady", "summaryChecking", "summaryError", "checkedAt", "refresh", "refreshing",
  "back", "providedBy", "statusReady", "statusLimited", "statusOff", "statusMissing", "statusChecking",
  "statusUnknown", "featuresTitle", "featureUnavailable", "technicalDetails", "emptyGroup",
] as const satisfies readonly (keyof IntegrationsOverviewStrings & keyof typeof P.overview)[];

export default function IntegrationsPanel({ open, header }: IntegrationsPanelProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language;
  const capabilities = useCapabilities(open);
  const connections = useActionQuery({
    queryKey: ["integration-connections"],
    queryFn: getConnections,
    enabled: open,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    // Refresh only Hub metadata. Expiry and rotation can occur while the
    // settings panel is open. Leave signed-out and legacy sessions alone.
    refetchInterval: ({ state }) => {
      if (state.error instanceof APIError && [401, 403].includes(state.error.status)) return false;
      return state.data?.key_connectors?.length ? 60_000 : false;
    },
    meta: { operation: "integrations.connections.list" },
  });
  // Resolve auth through the existing owner when the tab opens. This also
  // reacquires an in-memory-only web bearer after a full page reload.
  const webAuth = useActionQuery({
    queryKey: ["web-access-token"], queryFn: getAccessToken,
    enabled: open, staleTime: 0, retry: false,
    meta: { operation: "integrations.web_auth.get" },
  });
  const subscription = useActionQuery({
    queryKey: ["subscription-summary"], queryFn: getSubscriptionSummary,
    enabled: open && Boolean(webAuth.data), staleTime: 30_000, retry: false,
    meta: { operation: "integrations.subscription_summary.get" },
  });
  const caps = useMemo(() => capabilities.data?.capabilities ?? [], [capabilities.data]);
  const commercialCapabilityId = caps.find((cap) => cap.status === "unavailable")?.id ?? "";
  const commercial = useActionQuery({
    queryKey: ["commercial-context", "integrations", commercialCapabilityId],
    queryFn: () => getCommercialContext("integrations", commercialCapabilityId),
    enabled: open && Boolean(webAuth.data),
    staleTime: 60_000,
    retry: false,
    meta: { operation: "integrations.commercial_context.get", context: { surface: "integrations" } },
  });
  const queryClient = useQueryClient();
  const [pendingId, setPendingId] = useState<string>();
  const [outcome, setOutcome] = useState<ActionOutcome>();
  const [dismissed, setDismissed] = useState<Set<string>>(() => new Set());
  const [googleSetupOpen, setGoogleSetupOpen] = useState(false);

  const action = useActionMutation({
    mutationFn: (cap: CapabilityState) => {
      if (!cap.actionKind) throw new Error("action kind missing");
      return runCapabilityAction(cap.id, cap.actionKind);
    },
    onMutate: (cap) => {
      setPendingId(cap.id);
      setOutcome(undefined);
    },
    onSuccess: (result: CapabilityActionResponse) => {
      setOutcome({
        capabilityId: result.capabilityId,
        success: result.success,
        text: result.success ? (result.message || t(P.actionSucceeded)) : t(P.actionFailed, { message: result.message || result.status }),
      });
      queryClient.setQueryData(["capabilities"], { capabilities: result.capabilities, timestamp: result.timestamp });
    },
    onError: (err, cap) => {
      setOutcome({ capabilityId: cap.id, success: false, text: t(P.actionFailed, { message: err instanceof Error ? err.message : String(err) }) });
    },
    onSettled: () => {
      setPendingId(undefined);
      void queryClient.invalidateQueries({ queryKey: ["capabilities"] });
    },
    meta: { operation: "integrations.capability_action.run" },
  });

  const run = (cap: CapabilityState) => {
    if (!action.isPending) action.mutate(cap);
  };

  const groups: IntegrationGroup[] = useMemo(() => {
    const accounts = connections.isError ? [] : (connections.data?.connections ?? []).map((connection) => accountItem(connection, t, locale));
    const result: IntegrationGroup[] = [
      {
        id: "accounts",
        label: t(P.groups.accounts),
        items: accounts,
        width: "half",
        emptyText: connections.isError
          ? (connections.error instanceof APIError && [401, 403].includes(connections.error.status) ? t(P.ownerRequired) : t(P.accountsUnavailable))
          : connections.isLoading ? t(P.accountsLoading) : t(P.accountsEmpty),
      },
      { id: "funding", label: t(P.modelSource), items: [{
        id: "vrooli-credits", name: t(P.creditsName),
        subtitle: subscription.isError ? t(P.creditsUnavailable)
          : subscription.isLoading ? t(P.creditsChecking)
          : subscription.data?.configured ? t(P.creditsConfigured)
          : t(P.creditsSignIn),
        status: subscription.isLoading ? "checking" : "unknown",
        selectable: false,
      }] },
    ];
    return result;
    // `run` closes over the mutation, which is stable for this render.

  }, [connections.data, connections.error, connections.isError, connections.isLoading, t, locale, subscription.data, subscription.isError, subscription.isLoading]);

  const overviewStrings = useMemo(
    () => Object.fromEntries(OVERVIEW_STRING_KEYS.map((key) => [key, t(P.overview[key])])) as Partial<IntegrationsOverviewStrings>,
    [t],
  );

  const recommendations = (commercial.data?.content ?? []).filter(
    (item) => isCommercialContentVisible(item, "integrations") && !dismissed.has(item.content_id),
  );
  const notices = recommendations.length > 0 ? (
    <section data-testid="commercial-context" className="grid gap-3 rounded-lg border border-wc-default bg-wc-surface-raised p-4">
      {recommendations.map((item) => {
        const destination = safeCommercialDestination(item.cta_destination);
        return (
          <div key={item.content_id} className="grid gap-1">
            <div className="flex items-start justify-between gap-3">
              <h3 className="m-0 text-sm font-semibold text-wc-text-primary">{item.title}</h3>
              {item.dismissible && (
                <Button type="button" size="sm" variant="ghost" onClick={() => { setDismissed((current) => new Set(current).add(item.content_id)); }}>
                  {t(P.dismissRecommendation)}
                </Button>
              )}
            </div>
            <p className="m-0 text-sm text-wc-text-muted">{item.description}</p>
            {destination && <a className="text-sm font-medium text-wc-accent hover:underline" href={destination}>{item.cta_label}</a>}
          </div>
        );
      })}
      {commercial.data?.stale && <p className="m-0 text-xs text-wc-text-faint">{t(P.staleCommercialContext)}</p>}
    </section>
  ) : null;

  return (
    <div data-testid="integrations-panel">
      <PrivateBrowserLaunch open={open} />
      <OptionalDependencies open={open} />
      {open && <PublicMCPChecks />}
      <div className="mb-3 flex justify-end">
        <Button type="button" size="sm" onClick={() => { setGoogleSetupOpen((value) => !value); }} aria-expanded={googleSetupOpen} aria-controls="google-account-setup">
          {t(P.googleSetup.connectGoogle)}
        </Button>
      </div>
      {open && !connections.isError && Boolean(connections.data?.key_connectors?.length) && <KeyControls connectors={connections.data?.key_connectors} />}
      {googleSetupOpen && <GoogleAccountSetup onClose={() => { setGoogleSetupOpen(false); }} />}
      <IntegrationsOverview
        header={header}
        groups={groups}
        dependencies={caps}
        decorateDependency={(dependency) => {
          const cap = caps.find((item) => item.id === dependency.id);
          return cap ? dependencyDetails(cap, pendingId, outcome?.capabilityId === cap.id ? outcome : undefined, run, t) : {};
        }}
        notices={notices}
        checkedAt={capabilities.data?.timestamp}
        loading={capabilities.isLoading}
        error={capabilities.isError ? t(P.loadFailed, { message: capabilities.error.message }) : null}
        refreshing={capabilities.isFetching || connections.isFetching}
        onRefresh={() => {
          void queryClient.invalidateQueries({ queryKey: ["capabilities"] });
          void queryClient.invalidateQueries({ queryKey: ["integration-connections"] });
          void queryClient.invalidateQueries({ queryKey: ["integration-mcp-checks"] });
        }}
        strings={overviewStrings}
        locale={locale}
      />
    </div>
  );
}
