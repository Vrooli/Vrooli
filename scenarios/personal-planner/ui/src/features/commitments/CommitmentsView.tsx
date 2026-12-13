import { useEffect, useId, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { createCommitment, fetchCommitmentRevisions, fetchCommitmentWorkLinks, replaceCommitmentWorkLinks, reviseCommitment, updateCommitmentState, type Commitment } from "../../api/commitments";
import { fetchWorkItemsForLinking, fetchWorkPrerequisites, type WorkItem } from "../../api/work";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const emptyPromise = {
  result: "",
  promisedBoundary: "",
  definitionOfDone: "",
  beneficiary: "",
  assumptions: "",
  scopeExclusions: "",
};

const copy = strings.commitmentEditor;

function acknowledgmentLabel(status: string, confirmed: string, unconfirmed: string) {
  if (status === "acknowledged") return confirmed;
  return status === "unknown" || !status ? unconfirmed : status.replace(/_/g, " ");
}

function useRefreshCommitments() {
  const queryClient = useQueryClient();
  return () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ["commitments"] }),
    queryClient.invalidateQueries({ queryKey: ["commitment-revisions"] }),
    queryClient.invalidateQueries({ queryKey: ["forecast"] }),
  ]);
}

function CommitmentHistory({ commitmentId }: { commitmentId: string }) {
  const { t } = useTranslation();
  const revisions = useQuery({
    queryKey: ["commitment-revisions", commitmentId],
    queryFn: ({ signal }) => fetchCommitmentRevisions(commitmentId, signal),
  });
  if (revisions.isPending) return <p role="status">{t(copy.historyLoading)}</p>;
  if (revisions.isError) return <p role="alert">{t(copy.historyUnavailable)} <button type="button" onClick={() => { void revisions.refetch(); }}>{t(copy.retry)}</button></p>;
  if (!revisions.data.length) return <p>{t(copy.historyEmpty)}</p>;
  return <ol className="commitment-history">
    {revisions.data.map((revision) => (
      <li key={revision.id}>
        <strong>{revision.revision === 1n ? t(copy.original) : t(copy.revision, { number: String(revision.revision) })}</strong>
        <p>{revision.promisedBoundary}</p>
        <p>{t(copy.ackText, { status: acknowledgmentLabel(revision.acknowledgmentStatus, t(copy.confirmed), t(copy.unconfirmed)) })}</p>
        {revision.revision !== 1n && revision.reason && <p>{revision.reason}</p>}
        {revision.assumptions && <p>{t(copy.assumptions)} {revision.assumptions}</p>}
        {revision.scopeExclusions && <p>{t(copy.exclusions)} {revision.scopeExclusions}</p>}
      </li>
    ))}
  </ol>;
}

function CommitmentWorkLinksEditor({ commitmentId }: { commitmentId: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const links = useQuery({
    queryKey: ["commitment-work-links", commitmentId],
    queryFn: ({ signal }) => fetchCommitmentWorkLinks(commitmentId, signal),
  });
  const workItems = useQuery({ queryKey: ["work-items-for-linking"], queryFn: fetchWorkItemsForLinking });
  const [selected, setSelected] = useState<string[] | null>(null);
  const [message, setMessage] = useState("");
  const save = useMutation({
    mutationFn: (value: { workItemIds: string[]; expectedRevision: bigint }) => replaceCommitmentWorkLinks({ commitmentId, ...value }),
    onSuccess: (next) => {
      queryClient.setQueryData(["commitment-work-links", commitmentId], next);
      setSelected(null);
      setMessage(t(copy.linksSaved));
    },
    onError: async (error) => {
      const code = ConnectError.from(error).code;
      if (code === Code.Aborted || code === Code.FailedPrecondition) {
        await queryClient.invalidateQueries({ queryKey: ["commitment-work-links", commitmentId] });
        setSelected(null);
        setMessage(t(copy.linksStale));
      } else {
        setMessage(t(copy.linksUncertain));
      }
    },
  });
  const current = links.data?.workItemIds ?? [];
  const chosen = selected ?? current;
  const availableWorkIds = new Set(workItems.data?.map(({ id }) => id) ?? []);
  const unavailableLinkedIds = chosen.filter((id) => !availableWorkIds.has(id));
  return <section aria-label={t(copy.workLinks)} className="commitment-work-links">
    <h4>{t(copy.workLinks)}</h4>
    {links.isPending && <p role="status">{t(copy.linksLoading)}</p>}
    {links.isError && <p role="alert">{t(copy.linksUnavailable)} <button type="button" onClick={() => { void links.refetch(); }}>{t(copy.retry)}</button></p>}
    {workItems.isPending && <p role="status">{t(copy.workChoicesLoading)}</p>}
    {workItems.isError && <p role="alert">{t(copy.workChoicesUnavailable)} <button type="button" onClick={() => { void workItems.refetch(); }}>{t(copy.retry)}</button></p>}
    {links.data && workItems.data && <>
      {chosen.length === 0 && <p>{t(copy.noWorkLinks)}</p>}
      {workItems.data.filter((item) => chosen.includes(item.id)).map((item) => <WorkLinkSummary key={item.id} item={item} workItems={workItems.data} />)}
      <fieldset disabled={save.isPending}>
        <legend>{t(copy.chooseWork)}</legend>
        {workItems.data.map((item) => <label key={item.id} className="commitment-work-choice">
          <input type="checkbox" checked={chosen.includes(item.id)} onChange={(event) => {
            const base = selected ?? current;
            setSelected(event.target.checked ? [...base, item.id] : base.filter((id) => id !== item.id));
            setMessage("");
          }} /> {item.title}
        </label>)}
        {unavailableLinkedIds.map((id) => <label key={id} className="commitment-work-choice commitment-work-choice-unavailable">
          <input type="checkbox" checked onChange={() => {
            const base = selected ?? current;
            setSelected(base.filter((linkedId) => linkedId !== id));
            setMessage("");
          }} /> {t(copy.unavailableLinkedWork, { id })}
        </label>)}
        {workItems.data.length === 0 && <p>{t(copy.noWorkChoices)}</p>}
      </fieldset>
      <Button type="button" variant="secondary" pending={save.isPending} pendingLabel={t(copy.linksSaving)} disabled={save.isPending || links.isFetching || selected === null || sameIds(chosen, current)} onClick={() => save.mutate({ workItemIds: chosen, expectedRevision: links.data.revision })}>{t(copy.saveWorkLinks)}</Button>
    </>}
    {message && <p role="status">{message}</p>}
  </section>;
}

function sameIds(a: string[], b: string[]) { return a.length === b.length && a.every((id) => b.includes(id)); }

function WorkLinkSummary({ item, workItems }: { item: WorkItem; workItems: WorkItem[] }) {
  const { t } = useTranslation();
  const prerequisites = useQuery({
    queryKey: ["work-prerequisites", item.id],
    queryFn: ({ signal }) => fetchWorkPrerequisites(item.id, signal),
  });
  return <div className="commitment-work-summary">
    <h5>{item.title}</h5>
    {item.description && <p>{item.description}</p>}
    <p>{item.remainingMinutes > 0 ? t(copy.workEffort, { minutes: item.remainingMinutes }) : t(copy.workEffortUnknown)}</p>
    {prerequisites.isPending && <p role="status">{t(copy.prerequisitesLoading)}</p>}
    {prerequisites.isError && <p role="alert">{t(copy.prerequisitesUnavailable)}</p>}
    {prerequisites.data && <>
      <strong>{t(copy.prerequisites)}</strong>
      {prerequisites.data.prerequisites.length === 0 && <p>{t(copy.noPrerequisites)}</p>}
      <ul>{prerequisites.data.prerequisites.map((resolved, index) => {
        const dependency = resolved.dependency;
        let title = t(copy.prerequisiteUnknown);
        let timing = "";
        if (dependency?.prerequisite.case === "workItemId") {
          title = workItems.find(({ id }) => id === dependency.prerequisite.value)?.title ?? t(copy.prerequisiteUnavailable);
          if (dependency.lagMinutes > 0) timing = t(copy.prerequisiteLag, { minutes: dependency.lagMinutes });
        } else if (dependency?.prerequisite.case === "passiveWait") {
          title = dependency.prerequisite.value.label || t(copy.prerequisiteUnknown);
          const release = dependency.prerequisite.value.releaseLatest || dependency.prerequisite.value.releaseEarliest;
          timing = release ? t(copy.prerequisiteRelease, { release }) : t(copy.prerequisiteReleaseUnknown);
        }
        return <li key={`${item.id}-prerequisite-${index}`}>{title} · {t(copy.prerequisiteState, { state: resolved.state })}{timing && ` · ${timing}`}</li>;
      })}</ul>
    </>}
  </div>;
}

export function CommitmentCard({ commitment }: { commitment: Commitment }) {
  const { t } = useTranslation();
  const refresh = useRefreshCommitments();
  const historyId = useId();
  const reviseButtonRef = useRef<HTMLButtonElement>(null);
  const restoreRevisionFocus = useRef(false);
  const [showHistory, setShowHistory] = useState(false);
  const [draft, setDraft] = useState<{
    base: Commitment;
    promisedBoundary: string;
    reason: string;
    acknowledgmentStatus: string;
  } | null>(null);
  const boundaryInput = useRef<HTMLInputElement>(null);
  const editing = draft !== null;
  useEffect(() => {
    if (editing) boundaryInput.current?.focus();
  }, [editing]);
  const [message, setMessage] = useState("");
  const stateMutation = useMutation({
    mutationFn: () => updateCommitmentState(commitment, commitment.state === "proposed" ? "active" : "fulfilled"),
    onSuccess: async () => {
      await refresh();
      setMessage(t(copy.stateUpdated));
    },
    onError: async () => {
      await refresh();
      setMessage(t(copy.stateUncertain));
    },
  });
  const revisionMutation = useMutation({
    mutationFn: ({ base, ...value }: NonNullable<typeof draft>) => reviseCommitment(base, value),
    onSuccess: async () => {
      await refresh();
      restoreRevisionFocus.current = true;
      setDraft(null);
      setShowHistory(true);
      setMessage(t(copy.saved));
    },
    onError: async (error) => {
      const code = ConnectError.from(error).code;
      if (code === Code.InvalidArgument) {
        setMessage(t(copy.invalidBoundary));
        return;
      }
      await refresh();
      setMessage(code === Code.Aborted || code === Code.FailedPrecondition
        ? t(copy.stale)
        : t(copy.revisionUncertain));
    },
  });
  const active = commitment.state === "active";
  const actionable = active || commitment.state === "proposed";
  const pending = stateMutation.isPending || revisionMutation.isPending;
  const stale = draft !== null && draft.base.revision !== commitment.revision;
  useEffect(() => {
    if (editing || pending || !restoreRevisionFocus.current) return;
    restoreRevisionFocus.current = false;
    reviseButtonRef.current?.focus();
  }, [editing, pending]);
  return <article>
    <div className="commitment-card-heading">
      <div>
        <span className="card-kicker">{commitment.state.toUpperCase()}{commitment.risk && commitment.risk !== "unknown" && ` · ${commitment.risk.toUpperCase()} RISK`}</span>
        <h3>{commitment.result}</h3>
        <p>{t(commitment.timezone ? copy.promiseWithZone : copy.promise, { boundary: commitment.promisedBoundary, timezone: commitment.timezone })}</p>
        <p>{t(copy.ackText, { status: acknowledgmentLabel(commitment.acknowledgmentStatus, t(copy.confirmed), t(copy.unconfirmed)) })}</p>
        {commitment.definitionOfDone && <p><strong>{t(copy.doneSummary)}</strong> {commitment.definitionOfDone}</p>}
        {commitment.beneficiary && <p><strong>{t(copy.beneficiarySummary)}</strong> {commitment.beneficiary}</p>}
      </div>
      <div className="commitment-card-actions">
        {active && <Button ref={reviseButtonRef} type="button" variant="secondary" size="sm" disabled={pending || !!draft} onClick={() => {
          setMessage("");
          setDraft({ base: commitment, promisedBoundary: commitment.promisedBoundary, reason: "", acknowledgmentStatus: "unknown" });
        }}>{t(copy.revise)}</Button>}
        {actionable && <Button type="button" variant="secondary" size="sm" disabled={pending || !!draft} onClick={() => {
          setMessage("");
          stateMutation.mutate();
        }}>{t(active ? copy.fulfill : copy.accept)}</Button>}
        <Button type="button" variant="ghost" size="sm" aria-controls={historyId} aria-expanded={showHistory} onClick={() => setShowHistory(!showHistory)}>
          {t(showHistory ? copy.hideHistory : copy.viewHistory)}
        </Button>
      </div>
    </div>
    {draft && <form aria-label={t(copy.revise)} className="commitment-revision-form" onSubmit={(event) => {
      event.preventDefault();
      if (!stale && !pending && draft.promisedBoundary.trim()) revisionMutation.mutate(draft);
    }}>
      <FormField required label={t(copy.newBoundary)} control={<Input ref={boundaryInput} required disabled={pending} aria-label={t(copy.newBoundary)} placeholder={t(copy.boundaryExample)} value={draft.promisedBoundary} onChange={(event) => setDraft({ ...draft, promisedBoundary: event.target.value })} />} />
      <FormField label={t(copy.acknowledgment)} control={<Select aria-label={t(copy.acknowledgment)} disabled={pending} value={draft.acknowledgmentStatus} options={[{ value: "unknown", label: t(copy.unconfirmed) }, { value: "acknowledged", label: t(copy.confirmed) }]} onChange={(event) => setDraft({ ...draft, acknowledgmentStatus: event.target.value })} />} />
      <FormField label={t(copy.reason)} control={<Textarea rows={2} disabled={pending} aria-label={t(copy.reason)} value={draft.reason} onChange={(event) => setDraft({ ...draft, reason: event.target.value })} />} />
      <div className="commitment-card-actions">
        <Button type="submit" variant="primary" pending={revisionMutation.isPending} pendingLabel={t(copy.saving)} disabled={pending || stale || !draft.promisedBoundary.trim()}>{t(copy.saveRevision)}</Button>
        <Button type="button" variant="secondary" disabled={pending} onClick={() => {
          restoreRevisionFocus.current = true;
          setDraft(null);
        }}>{t(copy.cancelRevision)}</Button>
      </div>
    </form>}
    {message && <p role="status">{message}</p>}
    <CommitmentWorkLinksEditor commitmentId={commitment.id} />
    <div id={historyId} hidden={!showHistory}>
      {showHistory && <CommitmentHistory commitmentId={commitment.id} />}
    </div>
  </article>;
}

export function CommitmentsView({ commitments, selectedId, timezone }: {
  commitments: UseQueryResult<Commitment[]>;
  selectedId?: string | null;
  timezone: string;
}) {
  const { t } = useTranslation();
  const refresh = useRefreshCommitments();
  const [draft, setDraft] = useState(emptyPromise);
  const [state, setState] = useState("proposed");
  const [message, setMessage] = useState("");
  const allCommitments = commitments.data ?? [];
  const selected = selectedId ? allCommitments.find(({ id }) => id === selectedId) : undefined;
  const entries = selected ? [selected, ...allCommitments.filter(({ id }) => id !== selected.id)] : allCommitments;
  const create = useMutation({
    mutationFn: (workspaceTimezone: string) => createCommitment({ ...draft, state, timezone: workspaceTimezone }),
    onSuccess: async () => {
      setDraft(emptyPromise);
      setState("proposed");
      setMessage(t(copy.created));
      await refresh();
    },
    onError: async (error) => {
      if (ConnectError.from(error).code === Code.InvalidArgument) {
        setMessage(t(copy.invalidBoundary));
        return;
      }
      await refresh();
      setMessage(t(copy.creationUncertain));
    },
  });
  return <section className="plan-commitments-view" aria-labelledby="plan-commitments-heading">
    <h2 id="plan-commitments-heading">{t(copy.title)}</h2>
    {commitments.isPending && <p role="status">{t(copy.loading)}</p>}
    {commitments.isError && <p role="alert">{t(copy.unavailable)}</p>}
    {selectedId && commitments.isSuccess && !selected && <p role="status">{t(strings.plannerSearch.detailMissing)}</p>}
    {entries.length > 0 && <div className="plan-commitment-list">
      {entries.map((commitment) => <CommitmentCard key={commitment.id} commitment={commitment} />)}
    </div>}
    {commitments.data?.length === 0 && <EmptyState className="planner-empty-state" title={t(copy.none)} />}
    <form className="commitment-form" onSubmit={(event) => {
      event.preventDefault();
      if (!timezone || create.isPending) return;
      setMessage("");
      create.mutate(timezone);
    }}>
      <FormField required label={t(copy.result)} control={<Input required aria-label={t(copy.result)} value={draft.result} onChange={(event) => setDraft({ ...draft, result: event.target.value })} />} />
      <FormField required label={t(copy.boundary)} control={<Input required aria-label={t(copy.boundary)} placeholder={t(copy.boundaryExample)} value={draft.promisedBoundary} onChange={(event) => setDraft({ ...draft, promisedBoundary: event.target.value })} />} />
      <FormField label={t(copy.done)} control={<Textarea aria-label={t(copy.done)} rows={2} value={draft.definitionOfDone} onChange={(event) => setDraft({ ...draft, definitionOfDone: event.target.value })} />} />
      <FormField label={t(copy.beneficiary)} control={<Input aria-label={t(copy.beneficiary)} value={draft.beneficiary} onChange={(event) => setDraft({ ...draft, beneficiary: event.target.value })} />} />
      <FormField label={t(copy.assumptions)} control={<Textarea aria-label={t(copy.assumptions)} rows={2} value={draft.assumptions} onChange={(event) => setDraft({ ...draft, assumptions: event.target.value })} />} />
      <FormField label={t(copy.exclusions)} control={<Textarea aria-label={t(copy.exclusions)} rows={2} value={draft.scopeExclusions} onChange={(event) => setDraft({ ...draft, scopeExclusions: event.target.value })} />} />
      <FormField label={t(copy.startingState)} control={<Select aria-label={t(copy.startingState)} value={state} onChange={(event) => setState(event.target.value)} options={[{ value: "proposed", label: t(copy.proposed) }, { value: "active", label: t(copy.active) }]} />} />
      <Button type="submit" variant="secondary" pending={create.isPending} pendingLabel={t(copy.recording)} disabled={!timezone || create.isPending || !draft.result.trim() || !draft.promisedBoundary.trim()}>{t(copy.record)}</Button>
    </form>
    {message && <p role="status" className="plan-message">{message}</p>}
  </section>;
}
