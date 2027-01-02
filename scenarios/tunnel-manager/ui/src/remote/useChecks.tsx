import { strings } from "../consts/strings";
import { getCurrentLocale, useTranslation } from "../i18n";
import { useQuery, useMutation } from "@tanstack/react-query";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { SignInState } from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";
import { accessClient } from "../api/access";
import { Icon } from "./parts";
import type { RemoteApp, SharedProps } from "./types";

export function host(app: RemoteApp) {
  const route = app.route;
  return route ? route.subdomain + "." + route.domain : "";
}
// Share the latest safety snapshot with the overview. Only the dedicated
// history page requests the complete bounded event window.
export function useAccessHistory(full = false, enabled = true) {
  const limit = full ? 1000 : 20;
  return useQuery({
    queryKey: ["access-history", limit],
    queryFn: () => accessClient.getAccessHistory({ limit }),
    staleTime: 15000,
    refetchInterval: 30000,
    enabled,
  });
}

export function useChecks({ apps, refresh }: SharedProps) {
  const { t } = useTranslation();
  const history = useAccessHistory();
  const check = useMutation({
    mutationFn: () => accessClient.auditAccess({}),
    onSuccess: refresh,
  });
  const audit = history.data?.lastAudit;
  const published = audit?.findings.filter((f) => f.published) ?? [];
  const pending = published.filter(
    (f) => !f.declaredPublic && f.state !== SignInState.ASKS,
  );
  const exposed = pending.filter((f) => f.state === SignInState.OPEN);
  const declared = published.filter((f) => f.declaredPublic);
  const missing = apps.filter(
    (a) => a.active && !published.some((f) => f.hostname === host(a)),
  );
  const warning = !!(
    pending.length ||
    missing.length ||
    declared.length ||
    history.error ||
    check.error
  );
  const title = exposed.length
    ? String(exposed.length) +
      " " +
      (exposed.length === 1
        ? t(strings.remote.addressIs)
        : t(strings.remote.addressesAre)) +
      t(strings.remote.openToEveryone)
    : pending.length
      ? t(strings.remote.signInNeedsAttention)
      : history.error || check.error
        ? t(strings.remote.checksUnavailable)
        : !audit
          ? history.isLoading
            ? t(strings.remote.loadingChecks)
            : t(strings.remote.noChecksYet)
          : missing.length
            ? t(strings.remote.someActiveAddressesNeedAFresh)
            : declared.length
              ? t(strings.remote.publicAddressesConfigured)
              : published.length
                ? t(strings.remote.signInChecksPassed)
                : t(strings.remote.noActiveManagedLinks);
  const detail = pending.length
    ? t(strings.remote.reviewAffectedAddressesBeforeSharingLocal)
    : warning
      ? t(strings.remote.reviewKnownAddressesAndRunChecks)
      : published.length
        ? t(strings.remote.checkedAddressesAskVisitorsToSign)
        : t(strings.remote.runChecksToTestSignIn);
  const time = audit?.checkedAt
    ? t(strings.remote.lastChecked) +
      timestampDate(audit.checkedAt).toLocaleString(getCurrentLocale())
    : t(strings.remote.noCheckRecorded);
  const run = (
    <button disabled={check.isPending} onClick={() => check.mutate()}>
      <Icon name="activity" />
      {check.isPending
        ? t(strings.remote.checking)
        : t(strings.remote.runChecks)}
    </button>
  );
  const error = check.error && (
    <p role="alert">{t(strings.remote.couldnTCompleteTheCheckReview)}</p>
  );
  return {
    warning,
    title,
    detail,
    time,
    pending,
    published,
    declared,
    exposed,
    run,
    error,
    audit,
    closed: history.data?.closed ?? [],
  };
}
