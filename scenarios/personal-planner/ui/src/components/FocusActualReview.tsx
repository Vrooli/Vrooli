import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";

import { recordManualActual, type FocusSession } from "../api/focus";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const copy = strings.focusActualReview;

export function FocusActualReview({ session, localDate, onSaved }: {
  session: FocusSession;
  localDate: string;
  onSaved: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  const [minutes, setMinutes] = useState("");
  const [note, setNote] = useState("");
  const minutesInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (editing) minutesInput.current?.focus();
  }, [editing]);
  const pending = useRef<Parameters<typeof recordManualActual>[0]>();
  const saving = useRef(false);
  const mutation = useMutation({
    mutationFn: recordManualActual,
    onSuccess: async () => {
      pending.current = undefined;
      await onSaved();
    },
    onError: (error) => {
      if (error instanceof ConnectError && [Code.InvalidArgument, Code.Aborted, Code.NotFound, Code.AlreadyExists, Code.FailedPrecondition].includes(error.code)) {
        pending.current = undefined;
        void onSaved();
      }
    },
    onSettled: () => { saving.current = false; },
  });
  const uncertain = mutation.isError && Boolean(pending.current);
  const submit = () => {
    if (saving.current || !minutes) return;
    pending.current ??= {
      title: session.title,
      localDate,
      reportedMinutes: Number(minutes),
      note,
      session: { id: session.id, revision: session.revision },
      overlapResolution: "replace_session",
      idempotencyKey: `focus-actual:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`,
    };
    saving.current = true;
    mutation.mutate(pending.current);
  };

  return (
    <article className="actual-row focus-actual-review">
      <div>
        <strong>{session.title}</strong>
        <span>{t(copy.unconfirmed, { minutes: Math.ceil(Number(session.unconfirmedSeconds) / 60) })}</span>
      </div>
      {editing ? (
        <form onSubmit={(event) => { event.preventDefault(); submit(); }}>
          <p>{t(copy.instructions)}</p>
          <FormField required label={t(copy.workedMinutes)} control={<Input ref={minutesInput} aria-label={t(copy.workedMinutes)} type="number" min="0" step="1"
            required value={minutes} onChange={(event) => setMinutes(event.target.value)} disabled={mutation.isPending || uncertain} />} />
          <FormField label={t(copy.note)} control={<Input aria-label={t(copy.note)} value={note} onChange={(event) => setNote(event.target.value)} disabled={mutation.isPending || uncertain} />} />
          {mutation.isError && <p role="alert">{t(uncertain ? copy.unconfirmedChange : copy.changed)}</p>}
          <div className="focus-actual-review-actions">
            <Button type="submit" variant="primary" disabled={mutation.isPending || !minutes}>{t(uncertain ? copy.retry : copy.save)}</Button>
            <Button type="button" variant="secondary" disabled={mutation.isPending || uncertain} onClick={() => setEditing(false)}>{t(copy.cancel)}</Button>
          </div>
        </form>
      ) : <Button type="button" variant="secondary" onClick={() => setEditing(true)}>{t(copy.open)}</Button>}
    </article>
  );
}
