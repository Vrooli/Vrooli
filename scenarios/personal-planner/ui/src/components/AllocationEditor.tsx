import { useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";

import { changeAllocation, type Allocation } from "../api/calendar";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { PlannerDialog } from "./PlannerDialog";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

const copy = strings.schedulePlanning;

type Change = "move" | "split" | "cancel";
type ChangeRequest = Parameters<typeof changeAllocation>[0];

function clock(minutes: number) {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

export function AllocationEditor({
  allocation,
  onClose,
  onSaved,
  onRefresh,
}: {
  allocation: Allocation;
  onClose: () => void;
  onSaved: (message: string) => void;
  onRefresh: () => void;
}) {
  const { t } = useTranslation();
  const [change, setChange] = useState<Change>("move");
  const [date, setDate] = useState(allocation.localDate);
  const [time, setTime] = useState(allocation.dated ? "09:00" : clock(allocation.startMinutes));
  const [minutes, setMinutes] = useState(String(allocation.durationMinutes));
  const [setup, setSetup] = useState("0");
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<"unknown" | "stale" | "rejected" | null>(null);
  const [feedback, setFeedback] = useState("");
  const request = useRef<ChangeRequest | null>(null);
  const sending = useRef(false);
  const fieldsDisabled = pending || failure === "unknown" || failure === "stale";
  const needsTime = change === "split" || (change === "move" && !allocation.dated);
  const actionLabel = change === "cancel" ? t(copy.cancel) : change === "split" ? t(copy.splitAction) : t(copy.moveAction);
  const options = [
    { value: "move", label: t(copy.move) },
    ...(allocation.dated ? [{ value: "split", label: t(copy.split) }] : []),
    { value: "cancel", label: t(copy.cancel) },
  ];
  const description = allocation.locked ? t(copy.lockedDescription) : change === "cancel"
    ? t(copy.cancelDescription)
    : change === "split"
      ? t(copy.splitDescription)
      : t(copy.moveDescription);

  async function save(operation: NonNullable<ChangeRequest["change"]>) {
    if (sending.current || failure === "stale") return;
    const pendingRequest = request.current ??= {
      allocationId: allocation.id,
      expectedRevision: allocation.revision,
      idempotencyKey: `allocation:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`,
      change: operation,
    };
    sending.current = true;
    setPending(true);
    setFeedback("");
    try {
      await changeAllocation(pendingRequest);
      const saved = pendingRequest.change ?? operation;
      onSaved(saved.case === "setLock" ? t(saved.value.locked ? copy.lockSaved : copy.unlockSaved)
        : saved.case === "cancel" ? t(copy.canceled)
        : saved.case === "split" ? t(copy.splitSaved)
        : t(copy.moved));
    } catch (error) {
      if (error instanceof ConnectError && [Code.Aborted, Code.NotFound].includes(error.code)) {
        request.current = null;
        setFailure("stale");
        setFeedback(t(copy.stale));
      } else if (error instanceof ConnectError && [Code.InvalidArgument, Code.FailedPrecondition, Code.AlreadyExists].includes(error.code)) {
        request.current = null;
        setFailure("rejected");
        setFeedback(error.rawMessage);
      } else {
        setFailure("unknown");
        setFeedback(t(copy.unknown));
      }
    } finally {
      setPending(false);
      sending.current = false;
    }
  }

  function saveAdjustment() {
    if (fieldsDisabled || allocation.locked) return;
    const [hour = 0, minute = 0] = time.split(":").map(Number);
    const startMinutes = needsTime ? hour * 60 + minute : 0;
    void save(change === "cancel" ? { case: "cancel", value: {} }
      : change === "split" ? { case: "split", value: { localDate: date, startMinutes, durationMinutes: Number(minutes), setupMinutes: Number(setup) } }
      : { case: "move", value: { localDate: date, startMinutes } });
  }

  const lockAction = {
    id: "set-placement-lock",
    label: t(allocation.locked ? copy.unlock : copy.lockAction),
    onSelect: () => void save({ case: "setLock", value: { locked: !allocation.locked } }),
    disabled: pending,
  };
  const actions = failure === "stale"
    ? overlayActions({ id: "refresh", label: t(copy.refresh), onSelect: onRefresh, primary: true })
    : failure === "unknown"
      ? overlayActions({
        id: "retry", label: t(copy.retry), primary: true, disabled: pending,
        onSelect: () => { if (request.current?.change) void save(request.current.change); },
      })
      : allocation.locked
        ? overlayActions({ ...lockAction, primary: true })
        : overlayActions(
          { id: "adjust", label: actionLabel, onSelect: submitForm("plan-adjust-placement"), primary: true, disabled: pending },
          lockAction,
        );

  return (
    <PlannerDialog
      open
      title={t(copy.adjustTitle, { title: allocation.title })}
      description={description}
      closeLabel={t(copy.close)}
      onClose={onClose}
      actions={actions}
    >
      {allocation.locked ? <p>{t(copy.locked)}</p> : (
        <form id="plan-adjust-placement" className="allocation-editor" onSubmit={(event) => { event.preventDefault(); saveAdjustment(); }}>
          <FormField label={t(copy.change)} required control={
            <Select aria-label={t(copy.change)} value={change} options={options} disabled={fieldsDisabled} onChange={(event) => {
              const next = event.target.value;
              if (next === "move" || next === "split" || next === "cancel") setChange(next);
            }} />
          } />
          {change !== "cancel" && (
            <FormField label={t(copy.date)} required control={<Input type="date" aria-label={t(copy.date)} required value={date} disabled={fieldsDisabled} onChange={(event) => setDate(event.target.value)} />} />
          )}
          {needsTime && (
            <FormField label={t(copy.start)} required control={<Input type="time" aria-label={t(copy.start)} required value={time} disabled={fieldsDisabled} onChange={(event) => setTime(event.target.value)} />} />
          )}
          {change === "split" && (
            <>
              <FormField label={t(copy.workMinutes)} required control={<Input type="number" aria-label={t(copy.workMinutes)} required min={1} max={allocation.durationMinutes} value={minutes} disabled={fieldsDisabled} onChange={(event) => setMinutes(event.target.value)} />} />
              <FormField label={t(copy.setupMinutes)} control={<Input type="number" aria-label={t(copy.setupMinutes)} min={0} value={setup} disabled={fieldsDisabled} onChange={(event) => setSetup(event.target.value)} />} />
            </>
          )}
          <button type="submit" hidden aria-hidden="true" />
        </form>
      )}
      {feedback && <p role="alert">{feedback}</p>}
    </PlannerDialog>
  );
}
