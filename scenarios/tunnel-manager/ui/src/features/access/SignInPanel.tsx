import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import {
  RepairOutcome,
  SignInState,
  type AddressFinding,
  type RepairStep,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
import { QueryState } from "../../components/ui/QueryState";
import { accessClient } from "../../api/access";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";

const HISTORY_KEY = ["access-history"] as const;
const REFRESH_MS = 60_000;

const copy = strings.signIn;

type StateKey = (typeof copy.state)[keyof typeof copy.state];

/** stateOf gives an address its words and colour. */
function stateOf(finding: AddressFinding): { label: StateKey; tone: StatusTone } {
  if (finding.closure) return { label: copy.state.closed, tone: "warning" };
  if (finding.declaredPublic) return { label: copy.state.declared, tone: "info" };
  switch (finding.state) {
    case SignInState.ASKS:
      return { label: copy.state.asks, tone: "success" };
    case SignInState.OPEN:
      return { label: copy.state.open, tone: "danger" };
    case SignInState.OPEN_TO_SOME:
      return finding.outside?.state === SignInState.OPEN
        ? { label: copy.state.network, tone: "warning" }
        : { label: copy.state.some, tone: "warning" };
    default:
      return { label: copy.state.unknown, tone: "neutral" };
  }
}

function time(at: Timestamp | undefined): string {
  return at ? timestampDate(at).toLocaleString() : "";
}

function isFine(finding: AddressFinding): boolean {
  return finding.state === SignInState.ASKS && !finding.closure;
}

/**
 * SignInPanel says for each address whether a stranger has to sign in there,
 * and lets the person act where the check doesn't act by itself. It shows the
 * last look; "Check now" makes a new one.
 */
export function SignInPanel() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const history = useQuery({
    queryKey: HISTORY_KEY,
    queryFn: () => accessClient.getAccessHistory({}),
    refetchInterval: REFRESH_MS,
  });
  const refresh = () => queryClient.invalidateQueries({ queryKey: HISTORY_KEY });
  const check = useMutation({ mutationFn: () => accessClient.auditAccess({}), onSuccess: refresh });
  const restore = useMutation({
    mutationFn: (savedId: string) => accessClient.restoreAccess({ savedId }),
    onSettled: refresh,
  });

  const last = history.data?.lastAudit;
  // "Never" is an answer, and neither waiting for one nor failing to get it is.
  const lastLook = last
    ? t(copy.lastLook, { time: time(last.checkedAt) })
    : history.data
      ? t(copy.neverLooked)
      : t(history.error ? copy.notLoaded : copy.loading);
  // A switched-off route matters only when switching it on would open it.
  const shown = (last?.findings ?? []).filter((f) => f.published || !isFine(f));
  const attention = shown.filter((f) => !isFine(f));
  const fine = shown.filter(isFine);
  const removed = (history.data?.saved ?? []).filter((s) => s.application?.own && !s.restoredAt);
  const failed = check.error ?? restore.error;

  return (
    <section data-testid={selectors.signIn.panel} className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 flex-col gap-1">
          <h2 className="text-lg font-semibold">{t(copy.heading)}</h2>
          <p className="text-sm text-app-muted-foreground">
            {lastLook}
          </p>
        </div>
        <Button
          variant="outline"
          size="lg"
          data-testid={selectors.signIn.checkButton}
          disabled={check.isPending}
          onClick={() => check.mutate()}
        >
          {check.isPending ? t(copy.checking) : t(copy.check)}
        </Button>
      </div>

      {failed ? (
        <p role="alert" data-testid={selectors.signIn.error} className="text-sm text-app-danger">
          {errorMessage(failed, t)}
        </p>
      ) : null}

      <QueryState isLoading={history.isLoading} error={history.error} onRetry={() => void history.refetch()}>
        {attention.length > 0 ? (
          <ul className="flex flex-col gap-3">
            {attention.map((f) => (
              <Attention key={f.hostname} finding={f} onChanged={() => void refresh()} />
            ))}
          </ul>
        ) : null}

        {fine.length > 0 ? (
          <details
            data-testid={selectors.signIn.fine}
            className="rounded-panel border border-app-border bg-app-surface p-4"
          >
            <summary className="min-h-11 cursor-pointer content-center text-sm font-medium">
              {t(copy.fine, { count: fine.length })}
            </summary>
            <ul className="mt-2 flex flex-col gap-1 text-sm text-app-muted-foreground">
              {fine.map((f) => (
                <li key={f.hostname} className="break-words">
                  {f.hostname}
                </li>
              ))}
            </ul>
          </details>
        ) : null}

        {removed.length > 0 ? (
          <details className="rounded-panel border border-app-border bg-app-surface p-4">
            <summary className="min-h-11 cursor-pointer content-center text-sm font-medium">
              {t(copy.removed, { count: removed.length })}
            </summary>
            <ul className="mt-2 flex flex-col gap-3">
              {removed.map((s) => (
                <li
                  key={s.id}
                  data-testid={selectors.signIn.saved}
                  className="flex flex-wrap items-center justify-between gap-3 text-sm"
                >
                  <span className="min-w-0 break-words">
                    {s.application?.name} · {s.application?.address} · {time(s.savedAt)}
                  </span>
                  <Button
                    variant="outline"
                    size="lg"
                    data-testid={selectors.signIn.restoreButton}
                    disabled={restore.isPending}
                    onClick={() => restore.mutate(s.id)}
                  >
                    {t(copy.restore)}
                  </Button>
                </li>
              ))}
            </ul>
          </details>
        ) : null}
      </QueryState>
    </section>
  );
}

/** Attention is one address that doesn't simply ask, with what can be done. */
function Attention({ finding, onChanged }: { finding: AddressFinding; onChanged: () => void }) {
  const { t } = useTranslation();
  const [declaring, setDeclaring] = useState(false);
  const [reason, setReason] = useState("");
  const { label, tone } = stateOf(finding);
  const hostname = finding.hostname;

  const plan = useMutation({ mutationFn: () => accessClient.repairAccess({ hostname, dryRun: true }) });
  const repair = useMutation({
    mutationFn: () => accessClient.repairAccess({ hostname }),
    onSuccess: () => plan.reset(),
    onSettled: onChanged,
  });
  const declare = useMutation({
    mutationFn: (openToEveryone: boolean) =>
      accessClient.declarePublic({ hostname, openToEveryone, reason: openToEveryone ? reason.trim() : "" }),
    onSuccess: () => setDeclaring(false),
    onSettled: onChanged,
  });

  const steps: RepairStep[] = repair.data?.steps ?? plan.data?.steps ?? [];
  const planned = steps.some((s) => s.outcome === RepairOutcome.PLANNED);
  const busy = plan.isPending || repair.isPending || declare.isPending;
  const failed = plan.error ?? repair.error ?? declare.error;
  const open = finding.state === SignInState.OPEN && finding.inManifest && !finding.declaredPublic;
  // A rule for some is a person's to judge, so its repair is offered here too.
  const repairable = open || (finding.state === SignInState.OPEN_TO_SOME && finding.inManifest);

  return (
    <li
      data-testid={selectors.signIn.address}
      className="flex flex-col gap-3 rounded-panel border border-app-border bg-app-surface p-4"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 break-words font-medium">{hostname}</span>
        <StatusBadge tone={tone} data-testid={selectors.signIn.state}>
          {t(label)}
        </StatusBadge>
        {finding.published || finding.closure ? null : (
          <StatusBadge tone="neutral">{t(copy.switchedOff)}</StatusBadge>
        )}
      </div>
      <p className="break-words text-sm text-app-muted-foreground">
        {finding.closure
          ? `${finding.closure.reason} ${finding.closure.comesBack}`
          : (finding.declaredPublic?.reason ?? finding.detail)}
      </p>

      {steps.length > 0 ? (
        <ul data-testid={selectors.signIn.steps} className="flex list-disc flex-col gap-1 pl-5 text-sm">
          {steps.map((s, i) => (
            <li key={`${s.action}-${i}`}>{s.detail}</li>
          ))}
        </ul>
      ) : null}
      {(plan.data ?? repair.data) && steps.length === 0 ? <p className="text-sm">{t(copy.nothing)}</p> : null}
      {failed ? (
        <p role="alert" className="text-sm text-app-danger">
          {errorMessage(failed, t)}
        </p>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {repairable && planned && !repair.data ? (
          <Button size="lg" data-testid={selectors.signIn.repairButton} disabled={busy} onClick={() => repair.mutate()}>
            {repair.isPending ? t(copy.repairing) : t(copy.repair)}
          </Button>
        ) : null}
        {repairable && !planned ? (
          <Button
            size="lg"
            data-testid={selectors.signIn.planButton}
            disabled={busy}
            onClick={() => {
              repair.reset();
              plan.mutate();
            }}
          >
            {t(copy.plan)}
          </Button>
        ) : null}
        {open && !declaring ? (
          <Button
            variant="outline"
            size="lg"
            data-testid={selectors.signIn.declareButton}
            disabled={busy}
            onClick={() => setDeclaring(true)}
          >
            {t(copy.declare)}
          </Button>
        ) : null}
        {finding.declaredPublic ? (
          <Button
            variant="outline"
            size="lg"
            data-testid={selectors.signIn.undeclareButton}
            disabled={busy}
            onClick={() => declare.mutate(false)}
          >
            {t(copy.undeclare)}
          </Button>
        ) : null}
      </div>

      {declaring ? (
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (reason.trim() !== "") declare.mutate(true);
          }}
        >
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">{t(copy.reasonLabel)}</span>
            <Input
              data-testid={selectors.signIn.reasonInput}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              aria-label={t(copy.reasonLabel)}
            />
          </label>
          <div className="flex flex-wrap gap-2">
            <Button
              type="submit"
              size="lg"
              data-testid={selectors.signIn.declareSubmit}
              disabled={busy || reason.trim() === ""}
            >
              {t(copy.declareSubmit)}
            </Button>
            <Button variant="outline" size="lg" onClick={() => setDeclaring(false)}>
              {t(copy.cancel)}
            </Button>
          </div>
        </form>
      ) : null}
    </li>
  );
}
