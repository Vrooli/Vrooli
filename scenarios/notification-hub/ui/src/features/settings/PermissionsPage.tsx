import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { getPermissionPolicy, PermissionPolicyError, updatePermissionPolicy, type PermissionPolicyRecord, type PermissionRecord } from "../../api/permissions";
import { QueryError } from "../../components/QueryNotice";
import { SkeletonRows } from "../../components/SkeletonRows";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Notice } from "./Notice";
import { OwnerGate } from "./OwnerGate";
import { SettingsScreen } from "./SettingsScreen";

const policyQuery = { queryKey: ["permission-policy"] as const, queryFn: getPermissionPolicy };

function dateLabel(value: string, locale: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.valueOf())) return value;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(date);
}

/** Owner-facing catalog and policy editor. Steward changes use a separate proposal path. */
export function PermissionsPage() {
  const { t } = useTranslation();
  return (
    <SettingsScreen title={t(strings.settings.section.permissions)} description={t(strings.settings.permissions.description)} backToSettings>
      <OwnerGate>
        <PermissionsContent />
      </OwnerGate>
    </SettingsScreen>
  );
}

function PermissionsContent() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [draft, setDraft] = useState<Record<string, boolean>>({});
  const policy = useQuery(policyQuery);
  const save = useMutation({
    mutationFn: (input: { expectedRevision: bigint; changes: { permissionId: string; enabled: boolean }[] }) =>
      updatePermissionPolicy(input.expectedRevision, input.changes),
    onSuccess: async (next) => {
      setDraft({});
      queryClient.setQueryData(policyQuery.queryKey, next);
    },
    onError: (error) => {
      if (error instanceof PermissionPolicyError && error.isRevisionConflict) {
        void queryClient.invalidateQueries({ queryKey: policyQuery.queryKey });
      }
    },
  });

  const changes = useMemo(() => policy.data?.permissions.flatMap((permission) => {
    const enabled = draft[permission.id];
    return enabled === undefined || enabled === permission.enabled ? [] : [{ permissionId: permission.id, enabled }];
  }) ?? [], [policy.data, draft]);

  if (policy.isPending) return <SkeletonRows rows={5} />;
  if (policy.isError && !policy.data) {
    return (
      <QueryError error={policy.error} title={t(strings.settings.permissions.loadFailed)} detail={t(strings.settings.permissions.loadFailedDetail)} onRetry={() => void policy.refetch()} retrying={policy.isFetching}>
        {policy.error instanceof PermissionPolicyError && <p>{t(strings.settings.permissions.errorCategory, { code: policy.error.code, reason: policy.error.reason || t(strings.settings.permissions.noReason) })}</p>}
      </QueryError>
    );
  }

  const current = policy.data as PermissionPolicyRecord;
  const stewardProposal = current.permissions.find((permission) => permission.id === "portfolio_steward.propose_permission_changes");
  const failure = save.error;
  const conflict = failure instanceof PermissionPolicyError && failure.isRevisionConflict;
  const formatDate = (date: string) => dateLabel(date, i18n.language);

  return (
    <div className="flex flex-col gap-4" data-testid="permission-policy-page">
      <section aria-label={t(strings.settings.permissions.policyStatus)} className="rounded-xl border border-app-border bg-app-surface p-4">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold">{t(strings.settings.permissions.policyStatus)}</h2>
            <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.settings.permissions.revision, { revision: current.revision.toString() })}</p>
          </div>
          <span className="rounded-full border border-app-border px-3 py-1 text-xs font-medium">{current.status || t(strings.settings.permissions.statusUnknown)}</span>
        </div>
        {current.diagnostic && <p className="mt-3 text-sm text-app-muted-foreground">{current.diagnostic}</p>}
        <dl className="mt-4 grid gap-3 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{t(strings.settings.permissions.updated)}</dt><dd className="text-app-muted-foreground">{formatDate(current.updatedAt) || t(strings.settings.permissions.notRecorded)}</dd></div>
          <div><dt className="font-medium">{t(strings.settings.permissions.updatedBy)}</dt><dd className="text-app-muted-foreground">{current.updatedBy || t(strings.settings.permissions.notRecorded)}</dd></div>
          <div className="sm:col-span-2"><dt className="font-medium">{t(strings.settings.permissions.catalogDigest)}</dt><dd className="break-all font-mono text-xs text-app-muted-foreground">{current.catalogDigest || t(strings.settings.permissions.notRecorded)}</dd></div>
        </dl>
        {current.stewardChangePermissionDisabledUntil && !stewardProposal?.enabled && (
          <Notice tone="warning" className="mt-4" title={t(strings.settings.permissions.stewardPaused)}>
            {t(strings.settings.permissions.stewardPausedUntil, { date: formatDate(current.stewardChangePermissionDisabledUntil) })}
          </Notice>
        )}
      </section>

      {policy.isError && policy.data && <Notice tone="warning" title={t(strings.settings.permissions.refreshFailed)}>{t(strings.settings.permissions.refreshFailedDetail)}</Notice>}
      {conflict && <Notice tone="warning" title={t(strings.settings.permissions.revisionConflict)}>{t(strings.settings.permissions.revisionConflictDetail)}</Notice>}
      {failure && !conflict && <Notice tone="danger" title={t(strings.settings.permissions.saveFailed)}>{failure instanceof PermissionPolicyError
        ? <>{t(strings.settings.permissions.errorCategory, { code: failure.code, reason: failure.reason || t(strings.settings.permissions.noReason) })} {failure.message}</>
        : t(strings.settings.permissions.saveFailedDetail, { code: "unknown", reason: t(strings.settings.permissions.noReason), message: failure.message })}</Notice>}
      {save.isSuccess && <Notice tone="success">{t(strings.settings.permissions.saved)}</Notice>}
      <Notice>
        {t(strings.settings.permissions.stewardBoundary)}
      </Notice>

      <section aria-labelledby="permission-catalog-heading" className="rounded-xl border border-app-border bg-app-surface p-4">
        <div className="flex flex-wrap items-end justify-between gap-2">
          <div>
            <h2 id="permission-catalog-heading" className="text-base font-semibold">{t(strings.settings.permissions.catalog)}</h2>
            <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.settings.permissions.catalogDescription)}</p>
          </div>
          <span className="text-sm text-app-muted-foreground">{t(strings.settings.permissions.permissionCount, { count: current.permissions.length })}</span>
        </div>
        {current.permissions.length === 0 ? <p className="mt-4 text-sm text-app-muted-foreground">{t(strings.settings.permissions.empty)}</p> : (
          <div className="mt-3 grid divide-y divide-app-border">
            {current.permissions.map((permission) => {
              const enabled = draft[permission.id] ?? permission.enabled;
              const active = (entry: PermissionRecord, configured: boolean) => configured && (!entry.disabledUntil || Date.parse(entry.disabledUntil) <= Date.now());
              const inheritedRead = permission.action === "read" && current.permissions.some((grant) =>
                grant.actor === permission.actor && grant.resource === permission.resource && grant.level === "write" && active(grant, draft[grant.id] ?? grant.enabled));
              const effectiveEnabled = active(permission, enabled) || inheritedRead;
              const cooldownActive = Boolean(permission.disabledUntil && new Date(permission.disabledUntil).valueOf() > Date.now());
              return (
                <article key={permission.id} className="grid gap-3 py-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-start" data-testid={`permission-${permission.id}`}>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <h3 className="font-medium">{permission.title || permission.id}</h3>
                      <span className="rounded-full border border-app-border px-2 py-0.5 text-xs">{effectiveEnabled ? t(strings.settings.permissions.enabled) : t(strings.settings.permissions.disabled)}</span>
                      {inheritedRead && !active(permission, enabled) && <span className="rounded-full border border-app-primary px-2 py-0.5 text-xs">{t(strings.settings.permissions.inheritedFromWrite)}</span>}
                      {enabled !== permission.enabled && <span className="rounded-full border border-app-primary px-2 py-0.5 text-xs">{t(strings.settings.permissions.unsavedChange)}</span>}
                      {permission.operatorApprovalRequired && <span className="rounded-full border border-app-warning px-2 py-0.5 text-xs">{t(strings.settings.permissions.approvalRequired)}</span>}
                    </div>
                    <p className="mt-1 text-sm text-app-muted-foreground">{permission.description}</p>
                    {permission.rationale && <p className="mt-2 text-sm"><span className="font-medium">{t(strings.settings.permissions.rationale)}: </span>{permission.rationale}</p>}
                    <dl className="mt-3 grid gap-x-4 gap-y-2 text-xs sm:grid-cols-2">
                      <div><dt className="font-medium">{t(strings.settings.permissions.actor)}</dt><dd className="break-all text-app-muted-foreground">{permission.actor || t(strings.settings.permissions.notRecorded)}</dd></div>
                      <div><dt className="font-medium">{t(strings.settings.permissions.resource)}</dt><dd className="break-all text-app-muted-foreground">{permission.resource || t(strings.settings.permissions.notRecorded)}</dd></div>
                      <div><dt className="font-medium">{t(strings.settings.permissions.action)}</dt><dd className="break-all text-app-muted-foreground">{permission.action || t(strings.settings.permissions.notRecorded)}</dd></div>
                      <div><dt className="font-medium">{t(strings.settings.permissions.accessLevel)}</dt><dd className="break-all text-app-muted-foreground">{permission.level || t(strings.settings.permissions.notRecorded)}</dd></div>
                      <div><dt className="font-medium">{t(strings.settings.permissions.disabledUntil)}</dt><dd className="text-app-muted-foreground">{formatDate(permission.disabledUntil) || t(strings.settings.permissions.notScheduled)}</dd></div>
                      <div><dt className="font-medium">{t(strings.settings.permissions.permissionId)}</dt><dd className="break-all font-mono text-app-muted-foreground">{permission.id}</dd></div>
                    </dl>
                  </div>
                  <label className="flex min-h-11 items-center gap-3 sm:justify-end">
                    <span className="text-sm">{t(strings.settings.permissions.enabledLabel, { title: permission.title || permission.id })}</span>
                    <Switch
                      checked={enabled}
                      disabled={save.isPending || policy.isFetching || (!permission.enabled && cooldownActive)}
                      onCheckedChange={(next) => setDraft((previous) => ({ ...previous, [permission.id]: next }))}
                    />
                  </label>
                </article>
              );
            })}
          </div>
        )}
      </section>

      <section aria-labelledby="permission-history-heading" className="rounded-xl border border-app-border bg-app-surface p-4">
        <h2 id="permission-history-heading" className="text-base font-semibold">{t(strings.settings.permissions.history)}</h2>
        {current.history.length === 0 ? <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.settings.permissions.noHistory)}</p> : (
          <ol className="mt-3 grid divide-y divide-app-border">
            {current.history.map((item) => (
              <li key={`${item.revision}-${item.changedAt}`} className="grid gap-1 py-3 text-sm">
                <p className="font-medium">{item.summary || t(strings.settings.permissions.changeAtRevision, { revision: item.revision })}</p>
                <p className="text-app-muted-foreground">{t(strings.settings.permissions.historyMeta, { date: formatDate(item.changedAt), actor: item.changedBy || t(strings.settings.permissions.notRecorded), revision: item.revision })}</p>
                {item.approvalAskId && <p className="text-app-muted-foreground">{t(strings.settings.permissions.approvalAsk, { askId: item.approvalAskId })}</p>}
              </li>
            ))}
          </ol>
        )}
      </section>

      {changes.length > 0 && (
        <div className="sticky bottom-0 z-10 -mx-4 mt-2 flex flex-col gap-2 border-t border-app-border bg-app-background px-4 py-3 sm:flex-row-reverse sm:justify-start">
          <Button type="button" variant="primary" disabled={save.isPending} onClick={() => save.mutate({ expectedRevision: current.revision, changes })}>
            {save.isPending ? t(strings.settings.action.saving) : t(strings.settings.permissions.saveChanges, { count: changes.length })}
          </Button>
          <Button type="button" variant="outline" disabled={save.isPending} onClick={() => { setDraft({}); save.reset(); }}>
            {t(strings.settings.action.discard)}
          </Button>
        </div>
      )}
    </div>
  );
}
