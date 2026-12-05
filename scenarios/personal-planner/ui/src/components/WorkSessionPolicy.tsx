import { useId, useState, type FormEvent } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import {
  setWorkSessionPolicy,
  workSessionPolicyQuery,
  type SessionPolicy,
  type SetWorkSessionPolicyInput,
  type WorkItem,
} from "../api/work";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import "./WorkSessionPolicy.css";

const copy = strings.workSessionPolicy;
const fields = [
  { key: "minimumMinutes", label: copy.minimum, min: 1, max: 480 },
  { key: "preferredMinutes", label: copy.preferred, min: 1, max: 480 },
  { key: "maximumMinutes", label: copy.maximum, min: 1, max: 480 },
  { key: "setupMinutes", label: copy.setup, min: 0, max: 120 },
] as const;
type Draft = Record<(typeof fields)[number]["key"], string> & { allowSplit: boolean; allowShortFinal: boolean };
type Feedback = { type: "status" | "alert"; message: (typeof copy)[keyof typeof copy]; reload?: boolean };
const suggested: Draft = {
  allowSplit: true,
  minimumMinutes: "25",
  preferredMinutes: "60",
  maximumMinutes: "90",
  setupMinutes: "0",
  allowShortFinal: true,
};

function toDraft(policy?: SessionPolicy): Draft {
  return policy ? {
    allowSplit: policy.allowSplit,
    minimumMinutes: String(policy.minimumMinutes),
    preferredMinutes: String(policy.preferredMinutes),
    maximumMinutes: policy.maximumMinutes ? String(policy.maximumMinutes) : "",
    setupMinutes: String(policy.setupMinutes),
    allowShortFinal: policy.allowShortFinal,
  } : suggested;
}

type Props = { workItem: Pick<WorkItem, "id" | "title">; disabled?: boolean; onSaved: () => void };

export function WorkSessionPolicyEditor(props: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return <details className="work-session-policy" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary tabIndex={0}>{t(strings.scheduleWorkPolicy.options)}</summary>
    {open && <PolicyForm key={props.workItem.id} {...props} />}
  </details>;
}

function PolicyForm({ workItem, disabled, onSaved }: Props) {
  const { t } = useTranslation();
  const inputId = useId();
  const client = useQueryClient();
  const query = workSessionPolicyQuery(workItem.id);
  const current = useQuery(query);
  const [edit, setEdit] = useState<{ draft: Draft; revision: bigint }>();
  const [feedback, setFeedback] = useState<Feedback>();
  const saveMutation = useMutation({
    mutationKey: ["work-session-policy"],
    mutationFn: setWorkSessionPolicy,
    onSuccess: async (saved) => {
      await client.cancelQueries({ queryKey: query.queryKey });
      client.setQueryData(query.queryKey, saved);
      setEdit(undefined);
      setFeedback({ type: "status", message: saved.policy ? copy.saved : copy.cleared });
      onSaved();
      await Promise.all([
        client.invalidateQueries({ queryKey: ["forecast"] }),
        client.invalidateQueries({ queryKey: ["forecast-history"] }),
      ]);
    },
    onError: (error) => {
      const { code } = ConnectError.from(error);
      if (code === Code.Aborted) {
        setFeedback({ type: "alert", message: copy.stale, reload: true });
      } else if (code === Code.InvalidArgument || code === Code.FailedPrecondition || code === Code.PermissionDenied || code === Code.NotFound) {
        setFeedback({ type: "alert", message: copy.rejected });
      } else {
        setFeedback({ type: "alert", message: copy.uncertain, reload: true });
      }
    },
  });
  if (!current.data) {
    return current.isError
      ? <><p role="alert">{t(copy.loadFailed)}</p><Button type="button" variant="secondary" disabled={current.isFetching} onClick={() => void current.refetch()}>{t(copy.reload)}</Button></>
      : <p role="status">{t(copy.loading)}</p>;
  }

  const { policy, revision } = current.data;
  const draft = edit?.draft ?? toDraft(policy);
  const locked = disabled || saveMutation.isPending || current.isFetching || feedback?.reload;

  function update(next: Partial<Draft>) {
    setEdit({ revision: edit?.revision ?? revision, draft: { ...draft, ...next } });
    setFeedback(undefined);
  }

  function save(change: NonNullable<SetWorkSessionPolicyInput["change"]>) {
    if (locked) return;
    setFeedback(undefined);
    saveMutation.mutate({ workItemId: workItem.id, expectedRevision: edit?.revision ?? revision, change });
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    if (locked || (policy && !edit)) return;
    const minimumMinutes = Number(draft.minimumMinutes);
    const preferredMinutes = Number(draft.preferredMinutes);
    const maximumMinutes = Number(draft.maximumMinutes);
    const setupMinutes = Number(draft.setupMinutes);
    if (fields.some(({ key, min, max }) => {
      if (key === "maximumMinutes" && draft[key] === "") return false;
      const value = Number(draft[key]);
      return draft[key] === "" || !Number.isInteger(value) || value < min || value > max;
    }) || minimumMinutes > preferredMinutes || (maximumMinutes > 0 && preferredMinutes > maximumMinutes)) {
      setFeedback({ type: "alert", message: copy.invalid });
      return;
    }
    save({
      case: "policy",
      value: { allowSplit: draft.allowSplit, minimumMinutes, preferredMinutes, maximumMinutes, setupMinutes, allowShortFinal: draft.allowShortFinal },
    });
  }

  async function reload() {
    const result = await current.refetch();
    if (result.error || !result.data) {
      setFeedback({ type: "alert", message: copy.loadFailed, reload: true });
      return;
    }
    setEdit(undefined);
    setFeedback(undefined);
  }

  return <form className="work-session-policy-form" aria-label={t(copy.forWork, { title: workItem.title })} onSubmit={submit} noValidate>
    <p>{t(policy ? copy.applies : copy.standard)}</p>
    <div className="work-session-policy-choice">
      <Checkbox id={`${inputId}-split`} checked={draft.allowSplit} disabled={locked} onCheckedChange={(allowSplit) => update({ allowSplit })} />
      <label htmlFor={`${inputId}-split`}>{t(copy.split)}</label>
    </div>
    <div className="work-session-policy-minutes">
      {fields.map(({ key, label, min, max }) => <FormField key={key} label={t(label)} required={key !== "maximumMinutes"} optionalLabel={null} control={
        <Input type="number" aria-label={t(label)} required={key !== "maximumMinutes"} min={min} max={max} step="1" value={draft[key]} disabled={locked}
          placeholder={key === "maximumMinutes" ? t(copy.noMaximum) : undefined}
          onChange={(event) => update({ [key]: event.target.value })} />
      } />)}
    </div>
    <div className="work-session-policy-choice">
      <Checkbox id={`${inputId}-short`} checked={draft.allowShortFinal} disabled={locked || !draft.allowSplit} onCheckedChange={(allowShortFinal) => update({ allowShortFinal })} />
      <label htmlFor={`${inputId}-short`}>{t(copy.shortFinal)}</label>
    </div>
    <div className="work-session-policy-actions">
      <Button type="submit" variant="primary" disabled={locked || Boolean(policy && !edit)} pending={saveMutation.isPending} pendingLabel={t(copy.saving)}>{t(copy.save)}</Button>
      {policy && <Button type="button" variant="secondary" disabled={locked} onClick={() => save({ case: "clear", value: true })}>{t(copy.clear)}</Button>}
      {feedback?.reload && <Button type="button" variant="secondary" disabled={current.isFetching} onClick={() => void reload()}>{t(copy.reload)}</Button>}
    </div>
    {feedback && <p role={feedback.type}>{t(feedback.message)}</p>}
  </form>;
}
