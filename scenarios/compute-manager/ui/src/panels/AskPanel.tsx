import {
  Button, Consequences, HardwarePicture, LookAgain, Note, Panel, PanelLoading, SendingNote, agreedMonthly, agreedMost, amountOf, askedFor, askedSpan, doorFor, explain, keys, operationWhy, sendOnce, specs,
  useActivity, useAgents, useAgreement, useCompute, useComputers, useOffers, useRefresh, useSay, useTasks, useProblem, wasMoved, wasRefused, wasTurnedAway, whence,
} from "@vrooli/compute-ui";
import type { Entry } from "@vrooli/proto-types/compute-manager/v1/activity/activity_pb";
import type { Change, Offer, Operation } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { Gate, OperationState, Stock } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import type { Money } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { create } from "@bufbuild/protobuf";
import { ChangeSchema } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { useQuery } from "@tanstack/react-query";
import { CircleCheck, CircleX, Lock, ShieldCheck, Wallet } from "lucide-react";
import { useRef, useState } from "react";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

/** Enough to choose from, and few enough to answer at a glance. */
const CHEAPER = 3;

/** An agent wants something that needs the person's yes. */
export default function AskPanel({ operationId }: { operationId: string }) {
  const { t } = useTranslation();
  const { clients, w } = useCompute();
  const query = useQuery({
    queryKey: [...keys.all, "ask", operationId],
    queryFn: ({ signal }) => clients.rental.getOperation({ ref: { case: "id", value: operationId } }, { signal }),
    // It may be answered elsewhere, or close because nobody answered in time.
    refetchInterval: 30_000,
  });
  const entry = useActivity().data?.needsYou.find((one) => one.operationId === operationId);
  const operation = query.data?.operation;
  const title = t(strings.ask.title, { who: operation?.askedBy || entry?.by || "" });
  if (query.isPending) return <PanelLoading title={title} />;
  if (!operation) return <Panel title={title}><div role="alert"><Note hot>{explain(query.error, w)}</Note></div></Panel>;
  if (operation.state !== OperationState.WAITING_FOR_ANSWER) return <Answered title={title} operation={operation} />;
  return <Question title={title} operation={operation} entry={entry} />;
}

/** Answered already, here or elsewhere, or not in time. */
function Answered({ title, operation }: { title: string; operation: Operation }) {
  const { t } = useTranslation();
  const { w, close } = useCompute();
  const { state, reason, askedBy: who } = operation;
  const no = state === OperationState.REFUSED;
  const gone = state === OperationState.CANCELLED;
  return (
    <Panel title={title} footer={<Button onClick={close}>{w.common.close}</Button>}>
      <Note icon={no || gone ? CircleX : CircleCheck}>
        <b>{no ? reason || t(strings.ask.wasNo) : gone ? t(strings.ask.wasGone, { who }) : t(strings.ask.wasYes)}</b>
        {(no || gone) && ` ${t(strings.ask.nothing)}`}
      </Note>
    </Panel>
  );
}

const withOffer = (change: Change | undefined, offerId: string): Change | undefined => {
  if (!offerId || change?.action.case !== "rent") return change;
  return create(ChangeSchema, { ...change, action: { case: "rent", value: { ...change.action.value, offerId } } });
};

/** What costs less than this, with as much of what is hardest to do without. */
function useCheaper(change: Change | undefined, asked: Money | undefined) {
  const span = askedSpan(change);
  const rent = change?.action.case === "rent" ? change.action.value : undefined;
  // For tasks, an offer is priced the way its review will be.
  const offers = useOffers({ ...(rent?.term.case === "forTasks" ? { forTasks: rent.term.value } : span ? { duration: span } : { keep: true }), ...(rent?.startAt ? { startAt: rent.startAt } : {}), need: {} }).data?.offers ?? [];
  const wanted = rent?.offerId ?? "";
  const theirs = offers.find((offer) => offer.id === wanted);
  const least = ({ hardware }: Offer) => hardware?.gpuMemoryBytes || hardware?.memoryBytes || 0n;
  const most = ({ atMost }: Offer) => (atMost ? amountOf(atMost) : Infinity);
  const graphics = Boolean(theirs?.hardware?.gpuMemoryBytes);
  const cheaper = span && theirs ? offers.filter((offer) => (
    offer.id !== wanted && offer.gate === Gate.UNSPECIFIED && offer.stock !== Stock.SOLD_OUT
    && (!graphics || Boolean(offer.hardware?.gpuMemoryBytes)) && least(offer) >= least(theirs)
    && most(offer) < most(theirs) && (!asked || most(offer) <= amountOf(asked))
  )).sort((a, b) => most(a) - most(b)).slice(0, CHEAPER) : [];
  return { theirs, cheaper, graphics };
}

function Question({ title, operation, entry }: { title: string; operation: Operation; entry: Entry | undefined }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { clients, f, w, close } = compute;
  const say = useSay();
  const refresh = useRefresh();
  const { id: operationId, askedBy: who, change } = operation;
  const [offerId, setOfferId] = useState("");
  const [answering, setAnswering] = useState<"yes" | "no">();
  const [problem, setProblem] = useProblem();
  const busy = useRef(false);
  const agreed = useAgreement(withOffer(change, offerId));
  const { review } = agreed;
  const look = agreed.again;
  const agreement = { ...agreed, again: look && (() => { setProblem(""); look(); }) };
  const asked = entry?.amount;
  const { theirs, cheaper, graphics } = useCheaper(change, asked);
  const computer = useComputers().data?.computers.find((one) => one.id === (operation.computerId || change?.computerId));
  const rent = change?.action.case === "rent" ? change.action.value : undefined;
  const taskIds = rent?.term.case === "forTasks" ? rent.term.value.taskIds : [];
  const names = (useTasks().data?.tasks ?? []).filter((task) => taskIds.includes(task.id)).map((task) => task.spec?.title ?? "").filter(Boolean);
  const allowance = useAgents().data?.allowances.find((one) => one.name === who);

  const chosen = cheaper.find((offer) => offer.id === offerId) ?? theirs;
  // For something without an end, the server compares the rest of this month.
  const most = agreedMost(review) ?? review?.atMost ?? review?.about;
  const costs = agreedMost(review);
  const monthly = agreedMonthly(review);
  const choices = theirs !== undefined && cheaper.length > 0;
  const dearer = asked !== undefined && most !== undefined && amountOf(most) > Math.max(0, amountOf(asked));
  const moved = !offerId && asked !== undefined && most !== undefined && !dearer && amountOf(most) !== amountOf(asked);
  const door = review || agreement.locked ? doorFor({
    review, locked: agreement.locked,
    providerId: chosen?.providerId ?? computer?.rental?.providerId ?? "", providerName: chosen?.providerName ?? computer?.rental?.providerName ?? "",
    toAnswer: true, asked: true,
  }, compute) : undefined;

  const answer = async (approve: boolean) => {
    if (busy.current) return;
    busy.current = true;
    setAnswering(approve ? "yes" : "no");
    setProblem("");
    try {
      const { operation: done } = await sendOnce(`answer:${operationId}`, () => clients.rental.answerRequest({ operationId, approve, offerId: approve ? offerId : "" }));
      await refresh();
      // A yes that came too late is closed already, and this says so now.
      if (approve && done?.state === OperationState.REFUSED) return;
      close();
      compute.say(t(approve ? strings.ask.saidYes : strings.ask.saidNo, { who }));
    } catch (error) {
      if (!wasMoved(error)) setProblem(wasRefused(error) || wasTurnedAway(error) ? explain(error, w) : w.change.unsureStill);
      if (approve) agreed.turnedDown(error);
      // It may have been answered elsewhere, or too late. Then that is what this shows.
      await refresh();
    } finally {
      busy.current = false;
      setAnswering(undefined);
    }
  };

  const left = allowance?.weekly && allowance.spentThisWeek ? Math.max(0, amountOf(allowance.weekly) - amountOf(allowance.spentThisWeek)) : undefined;
  const why = !allowance ? operationWhy(operation, w)
    : !allowance.enabled ? t(strings.ask.mayNot, { who })
      : asked && amountOf(asked) > 0 && allowance.askAbove && allowance.weekly && left !== undefined
        ? t(strings.ask.mayAlone, { who, above: f.money(allowance.askAbove), left: f.money({ ...allowance.weekly, micros: BigInt(Math.round(left * 1_000_000)) }) })
        : operationWhy(operation, w);

  // The one that is chosen has just been priced. The others have the price of the list.
  const priceOf = (offer: Offer, id: string) => {
    const price = id === offerId && most ? most : offer.atMost;
    return price && t(strings.ask.upTo, { money: f.money(price) });
  };
  const expected = (offer: Offer, id: string) => {
    const about = id === offerId && review ? review.about : offer.about;
    return about && amountOf(about) > 0 && w.price.about(f.money(about));
  };
  // The expected price is said once: beside the offers, or here when there are none to choose from.
  const price = monthly ? `${w.plan.monthlyUntil(f.money(monthly))}${review?.about ? ` ${w.plan.restOf(f.money(review.about), f.month(compute.clock()))}` : ""}`
    : !costs ? t(strings.ask.free)
      : !choices && review?.about && amountOf(review.about) > 0 && amountOf(review.about) < amountOf(costs) ? w.price.aboutMost(f.money(review.about), f.money(costs))
        : t(strings.ask.price, { money: f.money(costs) });
  // An offer named by what it is, as compute-ui's own rows show it: the name says
  // what the specs would, and the provider's name for the size goes below it.
  const named = (offer: Offer) => Boolean(offer.hardware?.memoryBytes && offer.name.includes(f.bytes(offer.hardware.memoryBytes)));
  const option = (offer: Offer, id: string) => (
    <li key={offer.id}>
      <button type="button" className="vc-opt" aria-pressed={id === offerId} disabled={answering !== undefined} onClick={() => { setOfferId(id); setProblem(""); agreed.reset(); }}>
        <HardwarePicture kind={offer.hardware?.picture} />
        <span><b>{offer.name}</b>{!named(offer) && <small>{specs(offer.hardware, say)}</small>}<small>{named(offer) ? f.dots([whence(offer, say), offer.size]) : whence(offer, say)}</small></span>
        <span className="vc-r"><strong>{priceOf(offer, id)}</strong><small>{expected(offer, id)}</small></span>
      </button>
    </li>
  );

  return (
    <Panel
      title={title}
      footer={(
        <>
          {problem ? <div role="alert"><Note hot>{problem}</Note></div>
            : agreed.error ? <div role="alert"><Note hot>{explain(agreed.error, w)}</Note></div>
              : <SendingNote of={agreement} />}
          {dearer && !problem ? <div role="alert"><Note hot>{t(strings.ask.dearer, { who, now: f.money(most), was: f.money(asked) })}</Note></div>
            : review && !problem && (
              <Note icon={ShieldCheck}>
                <b>{price}</b>
                {moved && ` ${t(strings.ask.was, { who, was: f.money(asked), now: f.money(most) })}`}
                {review.latestEndAt && ` ${t(strings.ask.until, { when: f.when(review.latestEndAt) })}`}
              </Note>
            )}
          {door && !dearer && <Note icon={Lock}>{door.text}</Note>}
          {agreement.again ? <LookAgain of={agreement} />
            : door && !dearer ? <Button look="go" onClick={door.open}>{door.action}</Button>
              : (
                <Button look="go" busy={answering === "yes"} disabled={!review || dearer || answering !== undefined} onClick={() => { void answer(true); }}>
                  {costs ? w.plan.approve(f.money(costs)) : monthly ? w.plan.approveMonthly(f.money(monthly)) : t(strings.ask.yes)}
                </Button>
              )}
          <Button busy={answering === "no"} disabled={answering !== undefined} onClick={() => { void answer(false); }}>{t(strings.ask.no)}</Button>
        </>
      )}
    >
      <p className="vc-for">
        <b>{askedFor(change, rent ? theirs?.name ?? "" : computer?.name ?? "", say)}</b>
        {[
          names.length > 0 && t(strings.ask.forTasks, { names: f.list(names) }), rent?.name && t(strings.ask.called, { name: rent.name }),
          operation.createdAt && t(strings.ask.asked, { when: f.when(operation.createdAt) }),
          operation.answerBy && t(strings.ask.answerBy, { when: f.when(operation.answerBy) }),
        ].filter(Boolean).join(" ")}
      </p>
      {why && <Note icon={Wallet}>{why}</Note>}
      <Consequences items={review?.consequences ?? []} />
      {choices && (
        <>
          <h3>{t(strings.ask.theirs, { who })}</h3>
          <ul className="vc-opts">{option(theirs, "")}</ul>
          <h3>{t(graphics ? strings.ask.instead : strings.ask.insteadPlain)}</h3>
          <ul className="vc-opts">{cheaper.map((offer) => option(offer, offer.id))}</ul>
        </>
      )}
    </Panel>
  );
}
