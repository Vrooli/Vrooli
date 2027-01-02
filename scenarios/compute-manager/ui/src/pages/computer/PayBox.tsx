import {
  Button, EndControl, Facts, FilesAtEnd, Note, Spinner, TextButton, amountOf, cx, doorFor, explain, hereName, isRented, looksOnly, operationWhy, pill, providerOf, toMs, useAgreement, useCompute, useComputers, useMonth,
  useOperations, useRefresh, useSay, useWatcher, LookAgain, SendingNote,
} from "@vrooli/compute-ui";
import type { Computer } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ComputerState, Tenure } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { OperationState, type OperationStep } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { Payer } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { WatchState } from "@vrooli/proto-types/compute-manager/v1/watch/watch_pb";
import { CircleCheck, CircleX, Clock, LoaderCircle, Play, ShieldCheck } from "lucide-react";
import { useState } from "react";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useWhy } from "../../savings/useSavingWords";

/** What this computer costs and when that stops, for the state it is in. */
export function PayBox({ computer }: { computer: Computer }) {
  return <section className="cm-box cm-pay" data-testid={selectors.computer.pay}><Inside computer={computer} /></section>;
}

function Inside({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const say = useSay();
  const { f, w } = say;
  const { open } = useCompute();
  const rental = computer.rental;
  const provider = providerOf(computer, w);
  switch (computer.state) {
    case ComputerState.STILL_CHARGING:
      return (
        <>
          <h2>{t(strings.one.stuck)}</h2>
          <p>{rental?.soFar ? t(strings.one.stuckText, { provider, money: f.money(rental.soFar) }) : w.alert.stuckText(provider)}</p>
          <Button wide onClick={() => { open({ kind: "stuck", computerId: computer.id }); }}>{w.alert.stuckDo}</Button>
        </>
      );
    case ComputerState.ENDING:
    case ComputerState.PARKING:
      return <Steps computer={computer} />;
    case ComputerState.PARKED:
      return <Parked computer={computer} />;
    case ComputerState.RETURNING:
      return <><h2>{pill(computer, say).text}</h2><Spinner>{t(strings.one.waking, { name: computer.name })}</Spinner></>;
    case ComputerState.LEAVING:
      return <Leaving computer={computer} />;
    default:
      break;
  }
  if (!isRented(computer)) return <><h2>{t(strings.one.yours)}</h2><p>{t(computer.nodeId === "" || looksOnly(computer) ? strings.one.yoursOnly : strings.one.yoursText)}</p></>;
  return computer.tenure === Tenure.UNTIL ? <Until computer={computer} /> : <Monthly computer={computer} />;
}

function Steps({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { w } = useSay();
  const here = hereName(useComputers().data?.computers, w);
  const operation = useOperations().data?.operations.find((one) => one.computerId === computer.id && one.steps.length > 0);
  const provider = providerOf(computer, w);
  const parking = computer.state === ComputerState.PARKING;
  const words: Record<string, string> = {
    copy_files: t(strings.one.stepCopy, { place: here }),
    rest_tasks: t(strings.one.stepRest),
    save_image: t(strings.one.stepImage),
    ask_provider: t(strings.one.stepAsk, { provider }),
    confirm_gone: t(strings.one.stepGone, { provider }),
  };
  const steps = operation?.steps.filter((step) => words[step.kind]) ?? [];
  const icon = (step: OperationStep) => (step.state === "done" ? CircleCheck : step.state === "working" ? LoaderCircle : step.state === "failed" ? CircleX : Clock);
  return (
    <>
      <h2>{t(parking ? strings.one.parking : strings.one.ending)}</h2>
      {steps.length === 0 ? <Spinner>{words.ask_provider}</Spinner> : (
        <ul className="vc-proof">
          {steps.map((step) => {
            const Icon = icon(step);
            return (
              <li key={step.kind} className={cx(step.state === "working" && "vc-on", step.state === "todo" && "vc-todo")} {...(step.state === "working" ? { "aria-current": "step" as const } : {})}>
                <Icon size={18} aria-hidden="true" />
                <span><b>{words[step.kind]}</b>{step.state !== "done" && operation && step.detail === operation.reason ? operationWhy(operation, w, provider) : step.state === "failed" && step.detail}</span>
              </li>
            );
          })}
        </ul>
      )}
    </>
  );
}

function Parked({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { f, w } = compute;
  const agreement = useAgreement({ computerId: computer.id, action: { case: "bringBack", value: {} } });
  const { review } = agreement;
  const rental = computer.rental;
  const parkedPrice = rental?.price?.monthly;
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: rental?.providerId ?? "", providerName: providerOf(computer, w) }, compute) : undefined;
  // The review says what is added to the monthly bill. Together with today's price that is the full one.
  const back = review?.monthly && parkedPrice ? f.money({ ...parkedPrice, micros: parkedPrice.micros + review.monthly.micros }) : "";
  return (
    <>
      <h2>{t(strings.one.parked)}</h2>
      <p>{parkedPrice ? t(strings.one.parkedText, { money: f.money(parkedPrice) }) : t(strings.one.parkedPlain)}</p>
      {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
      <SendingNote of={agreement} />
      {agreement.again ? <LookAgain of={agreement} wide /> : door ? (
        <>
          <Note hot>{door.text}</Note>
          <Button look="go" wide onClick={door.open}>{door.action}</Button>
        </>
      ) : (
        <Button
          look="go"
          wide
          icon={Play}
          disabled={!review}
          busy={agreement.busy}
          onClick={() => {
            void agreement.agree().then((operation) => {
              if (!operation || !review) return;
              const ready = review.backIn ? f.span(toMs(review.backIn)) : review.readyAbout && f.span(Number(review.readyAbout.seconds) * 1000 - compute.clock().getTime());
              compute.say(ready ? t(strings.one.wakingIn, { name: computer.name, span: ready }) : t(strings.one.waking, { name: computer.name }));
            });
          }}
        >
          {back ? t(strings.one.wake, { money: back }) : t(strings.one.wakePlain)}
        </Button>
      )}
    </>
  );
}

function Leaving({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { f, w, clients } = compute;
  const say = useSay();
  const refresh = useRefresh();
  const held = useOperations().data?.operations.find((one) => one.computerId === computer.id && one.state === OperationState.HELD);
  const [asking, setAsking] = useState(false);
  const removed = computer.leaving?.how === "remove";
  const waits = computer.leaving?.waitsFor ?? [];
  const stay = async () => {
    setAsking(true);
    try {
      if (removed) await clients.computers.updateComputer({ id: computer.id, removeAfterTasks: false });
      else if (held) await clients.rental.cancelOperation({ id: held.id });
      await refresh();
      compute.say(t(strings.one.stays));
    } catch (error) {
      compute.say(explain(error, w));
    } finally {
      setAsking(false);
    }
  };
  return (
    <>
      <h2>{pill(computer, say).text}</h2>
      <p>{waits.length ? t(strings.one.leaving, { names: f.list(waits) }) : t(strings.one.leavingPlain)}</p>
      <Button wide busy={asking} disabled={!removed && !held} onClick={() => { void stay(); }}>{t(removed ? strings.one.stayListed : strings.one.stay)}</Button>
    </>
  );
}

function Until({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const { f, w } = useSay();
  const here = hereName(useComputers().data?.computers, w);
  const watcher = useWatcher().data?.watcher;
  const rental = computer.rental;
  const hourly = rental?.price?.hourly;
  const byHour = (rental?.price?.billingUnit ? toMs(rental.price.billingUnit) : 0) >= 3_600_000;
  const watched = rental?.watched === true && watcher?.state === WatchState.WATCHING;
  return (
    <>
      <h2>{t(rental?.endsWhenTasksFinish ? strings.one.endsAbout : strings.one.endsAt)}</h2>
      <EndControl computer={computer} />
      <Facts
        items={[
          rental?.soFar && [t(strings.one.soFar), f.money(rental.soFar)],
          rental?.atMost && [t(strings.one.atMost), f.money(rental.atMost)],
          hourly && [t(strings.one.price), t(byHour ? strings.one.fullHour : strings.one.anHour, { money: f.money(hourly) })],
          [t(strings.one.from), providerOf(computer, w)],
          rental?.payer === Payer.VROOLI_CREDIT && [t(strings.one.paidWith), t(strings.one.credit)],
        ]}
      />
      <FilesAtEnd computer={computer} />
      <p className="cm-safe">
        <ShieldCheck size={18} aria-hidden="true" />
        <span>{!watched ? t(strings.one.unwatched, { here }) : watcher.computerName ? t(strings.one.watchedFiles, { here, watcher: watcher.computerName }) : t(strings.one.watched, { here })}</span>
      </p>
    </>
  );
}

function Monthly({ computer }: { computer: Computer }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { f, w, now, clients, open, go } = compute;
  const refresh = useRefresh();
  const why = useWhy();
  const month = useMonth().data;
  const operations = useOperations().data?.operations;
  const rental = computer.rental;
  const monthly = rental?.price?.monthly;
  const soon = operations?.find((one) => one.computerId === computer.id && one.state === OperationState.HELD && one.change?.action.case === "moveToSmaller");
  const saving = computer.preferences?.neverSuggest ? undefined : month?.savings.find((one) => one.subjectId === computer.id);
  const when = soon?.change?.action.case === "moveToSmaller" ? soon.change.action.value.startAt : undefined;
  return (
    <>
      <h2>{monthly ? t(strings.one.monthly, { money: f.money(monthly) }) : t(strings.one.monthlyUnknown)}</h2>
      <p>
        {[
          t(strings.one.monthlyFrom, { provider: providerOf(computer, w) }),
          rental?.monthSoFar && t(strings.one.monthSoFar, { money: f.money(rental.monthSoFar), month: f.month(now) }),
          rental?.nextBillAt && t(strings.one.nextBill, { day: f.day(rental.nextBillAt) }),
          rental?.deploymentName && t(strings.one.deployment, { name: rental.deploymentName }),
        ].filter(Boolean).join(" ")}
      </p>
      {soon ? (
        <div className="cm-tip">
          <p><b>{t(strings.one.smaller, { when: when ? f.when(when) : t(strings.one.starts) })}</b></p>
          <Button onClick={() => {
            clients.rental.cancelOperation({ id: soon.id }).then(refresh)
              .then(() => { compute.say(t(strings.one.smallerStays, { name: computer.name })); })
              .catch((error: unknown) => { compute.say(explain(error, w)); });
          }}>{t(strings.common.dont)}</Button>
        </div>
      ) : saving?.monthly && amountOf(saving.monthly) > 0 && (
        <div className="cm-tip">
          <p><b>{t(strings.one.save, { money: f.money(saving.monthly) })}</b> {why(saving)}</p>
          {saving.kind === "unused_computer"
            ? <Button look="go" onClick={() => { open({ kind: "end", computerId: computer.id }); }}>{t(strings.one.choose)}</Button>
            : <Button look="go" onClick={() => { go({ to: "costs" }); }}>{t(strings.one.seeSaving)}</Button>}
        </div>
      )}
      {soon === undefined && saving === undefined && computer.state === ComputerState.STARTING && <TextButton onClick={() => { open({ kind: "end", computerId: computer.id }); }}>{t(strings.one.endIt)}</TextButton>}
    </>
  );
}
