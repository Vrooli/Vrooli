import { SaveWork } from "../components/SaveWork";
import { FindingKind } from "@vrooli/proto-types/compute-manager/v1/reconcile/reconcile_pb";
import { FindingDetail, findingLabel, useOpenFindings } from "../components/ProviderFindings";
import { useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { InstanceState, ReleaseState, type Instance, type ReleaseReceipt } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { SpendReceipt, hasPriceEvidence, minor } from "../components/SpendReceipt";
import { milliseconds } from "../features/provider-setup/priceEvidence";
import { fetchUsage, fetchInstance, fetchSpendReceipt, releaseInstance } from "../api/compute";
import { InstanceStateLabel } from "../components/InstanceStateLabel";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import { deadline, InstanceDeadline, useDeadlineClock } from "../components/InstanceDeadline";


function matches(receipt: ReleaseReceipt, machine: Instance) {
  return receipt.instanceId === machine.id && receipt.provider === machine.provider &&
    receipt.providerInstanceId === machine.providerInstanceId && receipt.owner === machine.tenant;
}

function outcome(machine: Instance, receipt: ReleaseReceipt) {
  switch (receipt.state) {
    case ReleaseState.PENDING: return strings.pages.instance.pending;
    case ReleaseState.REFUSED: return strings.pages.instance.refused;
    case ReleaseState.FAILED: return strings.pages.instance.failed;
    case ReleaseState.RELEASED:
      if (machine.state !== InstanceState.DESTROYED) return strings.pages.instance.unknown;
      if (machine.provider === "adopted-vps") return strings.pages.instance.disconnected;
      return machine.provider === "local-qemu" ? strings.pages.instance.removed : strings.pages.instance.released;
    default: return strings.pages.instance.unknown;
  }
}

export function InstancePage() {
  const { id = "" } = useParams();
  return <InstanceDetail key={id} id={id} />;
}

function InstanceDetail({ id }: { id: string }) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: ["instance", id],
    queryFn: async () => {
      const response = await fetchInstance(id);
      const machine = response.instance;
      if (!machine || machine.id !== id || (response.releaseReceipt && !matches(response.releaseReceipt, machine))) {
        throw new Error("Instance identity mismatch");
      }
      return { machine, receipt: response.releaseReceipt, review: response.releaseReview };
    },
    retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const [phase, setPhase] = useState<"idle" | "review" | "sending" | "lost">("idle");
  const [confirmation, setConfirmation] = useState("");
  const sending = useRef(false);
  const reviewed = useRef("");
  const pending = phase === "sending";
  const details = query.isError ? undefined : query.data;
  const machine = details?.machine;
  const receipt = details?.receipt;
  const spendKey = machine?.spendIdempotencyKey;
  const showPurchase = !!spendKey && machine?.provider !== "adopted-vps" && machine?.provider !== "local-qemu";
  const purchase = useQuery({
    queryKey: ["instance-spend", id, spendKey, machine?.provider],
    enabled: showPurchase,
    queryFn: async () => {
      if (!spendKey || !machine) throw new Error("Missing purchase reference");
      const { receipt: spend } = await fetchSpendReceipt(spendKey);
      if (!spend || spend.idempotencyKey !== spendKey || spend.instanceId !== machine.id ||
          spend.provider !== machine.provider) throw new Error("Unmatched purchase");
      return spend;
    },
    retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const spend = purchase.isError ? undefined : purchase.data;
  const external = machine?.provider === "adopted-vps";
  const local = machine?.provider === "local-qemu";
  const rental = machine?.provider === "hetzner" || machine?.provider === "digitalocean";
  const start = milliseconds(machine?.createdAt);
  const end = milliseconds(machine?.destroyedAt);
  const closed = machine?.state === InstanceState.DESTROYED;
  const elapsed = query.dataUpdatedAt - start;
  const canReadUsage = rental && closed && !!machine.tenant && start > 0 && end >= start;
  const usage = useQuery({
    queryKey: ["settled-usage", id, machine?.tenant, machine?.provider, start, end],
    enabled: canReadUsage,
    queryFn: async () => {
      if (!machine || !canReadUsage) return null;
      const rows = (await fetchUsage(machine.id)).usage.filter(row =>
        row.instanceId === machine.id && row.tenant === machine.tenant &&
        milliseconds(row.startedAt) === start && milliseconds(row.endedAt) === end);
      const quantity = rows.length === 1 ? rows[0]?.quantity : undefined;
      return quantity && quantity > 0n ? quantity : null;
    },
    retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const checkFindings = !!machine?.providerInstanceId && !external && !local;
  const findings = useOpenFindings(checkFindings);
  const conflicts = checkFindings && !findings.isError ? findings.data?.findings.filter(row =>
    row.provider === machine.provider && row.providerInstanceId === machine.providerInstanceId &&
    (row.instanceId === machine.id || (!row.instanceId && row.kind === FindingKind.UNACCOUNTED_AT_PROVIDER))) ?? [] : [];
  const canRelease = machine && machine.state !== InstanceState.DESTROYED && details.review &&
    (!receipt || receipt.state === ReleaseState.REFUSED);
  const due = deadline(machine);
  const now = useDeadlineClock(machine ? [machine] : []);

  function reset() {
    setConfirmation("");
    setPhase("idle");
  }

  async function submit() {
    if (!canRelease || reviewed.current !== details.review || phase !== "review" || query.isFetching || sending.current || confirmation !== id) return;
    sending.current = true;
    setPhase("sending");
    try {
      const key = crypto.randomUUID();
      const result = await releaseInstance(id, key, details.review);
      const reply = result.receipt;
      if (!reply || reply.idempotencyKey !== key || reply.action !== "release" || !matches(reply, machine)) {
        throw new Error("Release target mismatch");
      }
      // Read the durable owner record. Never repeat the write to recover a reply.
      const updated = await query.refetch();
      if (checkFindings) void findings.refetch();
      if (updated.isError || updated.data?.receipt?.idempotencyKey !== key) throw new Error("Receipt unavailable");
      reset();
    } catch {
      setPhase("lost");
    } finally {
      sending.current = false;
    }
  }

  return (
    <section data-testid={selectors.pages.instance} className="flex max-w-3xl flex-col gap-space-md [overflow-wrap:anywhere]" aria-labelledby="instance-heading">
      <PageHeader headingId="instance-heading" title={t(strings.pages.instance.title)} description={t(strings.pages.instance.description)} />
      <div>
        <Button variant="secondary" disabled={pending || query.isFetching} onClick={() => {
          reset();
          void query.refetch();
          if (canReadUsage) void usage.refetch();
          if (checkFindings) void findings.refetch();
          if (showPurchase) void purchase.refetch();
        }}>{t(strings.pages.instance.refresh)}</Button>
      </div>
      {query.isError ? <p role="alert">{t(strings.pages.instance.error)}</p> : !machine ? <p role="status">{t(strings.pages.instance.loading)}</p> : <>
        <dl className="grid gap-space-md rounded-panel border border-border bg-surface p-space-md sm:grid-cols-2">
          <div><dt className="text-sm text-muted">{t(strings.pages.dashboard.identity)}</dt><dd className="font-semibold"><bdi>{machine.id}</bdi></dd></div>
          <div><dt className="text-sm text-muted">{t(strings.pages.instance.state)}</dt><dd><InstanceStateLabel provider={machine.provider} state={machine.state} /></dd></div>
          <div><dt className="text-sm text-muted">{t(strings.pages.instance.provider)}</dt><dd><bdi>{machine.provider}</bdi> · <bdi>{machine.providerInstanceId || "—"}</bdi></dd></div>
          <div><dt className="text-sm text-muted">{t(strings.pages.instance.address)}</dt><dd><bdi>{machine.address || "—"}</bdi></dd></div>
          {due && <div><dt className="text-sm text-muted">{t(strings.pages.dashboard.deadline)}</dt><dd>
            <InstanceDeadline due={due} now={now} detail showAdvice={!external && !local} />
          </dd></div>}
          {rental && machine.tenant && <div className="min-w-0">
            <dt className="text-sm text-muted">{t(strings.pages.instance.rentalOwner)}</dt>
            <dd className="break-all"><bdi>{machine.tenant}</bdi></dd>
          </div>}
          {rental && !closed && start > 0 && elapsed >= 0 && <div>
            <dt className="text-sm text-muted">{t(strings.pages.instance.elapsed)}</dt>
            <dd>{elapsed < 60000 ? t(strings.pages.instance.underMinute)
              : t(strings.pages.instance.minutesUsed, { minutes: Math.floor(elapsed / 60000) })}</dd>
          </div>}
          {rental && closed && <div>
            <dt className="text-sm text-muted">{t(strings.pages.instance.computeUsage)}</dt>
            <dd>{usage.isLoading ? t(strings.pages.instance.loading)
              : !usage.isError && usage.data ? t(strings.pages.instance.minutesUsed, { minutes: usage.data.toString() })
              : t(strings.pages.instance.unsettled)}</dd>
            <dd className="text-sm text-muted">{t(strings.pages.instance.separateInvoice)}</dd>
          </div>}
          {rental && machine.state === InstanceState.RUNNING && (
            <div className="border-t border-border pt-space-sm sm:col-span-2">
              <dt className="text-sm font-semibold">{t(strings.pages.instance.registration)}</dt>
              <dd className="mt-1 text-sm text-muted">{t(machine.bridgeMachineId ? strings.pages.instance.registered : strings.pages.instance.unregistered)}</dd>
            </div>
          )}
        </dl>
        {checkFindings && findings.isError && <p className="text-sm text-muted">{t(strings.pages.findings.error)}</p>}
        {conflicts.map(row => <section key={row.id} className="grid gap-space-sm rounded-panel border border-border p-space-md">
          <h2 className="font-semibold">{t(findingLabel(row.kind))}</h2>
          <FindingDetail row={row} />
        </section>)}
        {due && due > now && machine.state === InstanceState.RUNNING && !local && !external && !pending &&
          (!receipt || receipt.state === ReleaseState.REFUSED) &&
          <SaveWork key={due} id={machine.id} due={due} />}
        {showPurchase && <section className="grid gap-space-sm rounded-panel border border-border bg-surface p-space-md">
          <h2 id="purchase-heading" className="font-semibold">{t(strings.pages.instance.purchase)}</h2>
          {spend ? <>
            <p>{hasPriceEvidence(spend)
              ? <>{t(strings.pages.request.totalCost)} · <bdi className="font-semibold">{minor(spend.totalMinorPerMonth, spend.currency)}</bdi></>
              : t(strings.pages.request.priceUnavailable)}</p>
            <p className="text-sm text-muted">{t(strings.pages.instance.invoiceNote)}</p>
            <details>
              <summary className="cursor-pointer font-medium">{t(strings.pages.request.receiptHeading)}</summary>
              <SpendReceipt receipt={spend} heading="purchase-heading" />
            </details>
          </> : <p role="status">{t(purchase.isError ? strings.pages.instance.purchaseMissing : strings.pages.instance.loading)}</p>}
        </section>}
        {receipt ? <section role="status" className="grid gap-space-sm rounded-panel border border-border p-space-md">
          <h2 className="font-semibold">{t(strings.pages.instance.receipt)}</h2>
          <p>{t(conflicts.length && receipt.state === ReleaseState.RELEASED && machine.state === InstanceState.DESTROYED
            ? strings.pages.findings.releaseConflict : outcome(machine, receipt))}</p>
          <bdi className="text-sm text-muted">{receipt.idempotencyKey}</bdi>
        </section> : !local && !external && <p>{t(strings.pages.instance.noReceipt)}</p>}
        {canRelease && phase === "idle" && !query.isFetching && <div>
          <Button variant="secondary" onClick={() => { reviewed.current = details.review; setPhase("review"); }}>{t(external ? strings.pages.instance.disconnect : strings.pages.instance.review)}</Button>
        </div>}
        {canRelease && (phase === "review" || pending) && <div className="grid gap-space-md rounded-panel border border-border p-space-md">
          <p id="release-risk">{t(external ? strings.pages.instance.external : local ? strings.pages.instance.localRisk : strings.pages.instance.risk)}</p>
          <label htmlFor="confirm-instance">{t(strings.pages.instance.confirm)} <bdi className="font-semibold">{id}</bdi></label>
          <Input id="confirm-instance" autoComplete="off" aria-describedby="release-risk" disabled={pending}
            value={confirmation} onChange={event => setConfirmation(event.target.value)} />
          <div className="flex flex-wrap gap-space-sm">
            <Button variant="secondary" disabled={pending} onClick={reset}>{t(strings.pages.instance.cancel)}</Button>
            <Button variant="danger" disabled={confirmation !== id || pending || query.isFetching} pending={pending}
              pendingLabel={t(strings.pages.instance.submitting)} onClick={() => { void submit(); }}>{t(external ? strings.pages.instance.disconnect : strings.pages.instance.release)}</Button>
          </div>
        </div>}
      </>}
      {phase === "lost" && <p role="alert">{t(strings.pages.instance.lost)}</p>}
    </section>
  );
}
