import { Button, Note, LookAgain, SendingNote, Spinner, TextButton, amountOf, cx, doorFor, explain, useAgreement, useCompute, useComputers, useMonth, useOperations, useRefresh, useSay } from "@vrooli/compute-ui";
import type { CostDay, CostRow, Evidence, GetMonthResponse, Saving } from "@vrooli/proto-types/compute-manager/v1/costs/costs_pb";
import { OperationState, type Operation } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import type { Money } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { Basis } from "@vrooli/proto-types/compute-manager/v1/shared/money_pb";
import { CircleCheck, Clock, Wallet } from "lucide-react";
import { useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

import { StaleNote } from "../components/StaleNote";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { PageTitle } from "../layout/PageTitle";
import { useSavingWords } from "../savings/useSavingWords";

/** Noon on a calendar day, so it is the same day in the zone the server counted in. */
const noonOf = (date: string): Date => new Date(`${date.slice(0, 10)}T12:00:00Z`);
const daysIn = (month: string): string => {
  const [year = 0, number = 1] = month.split("-").map(Number);
  return `${month}-${String(new Date(Date.UTC(year, number, 0)).getUTCDate()).padStart(2, "0")}`;
};
const value = (money: Money | undefined): number => (money ? amountOf(money) : 0);
/** Less than this unused is rounding, not waste. */
const WORTH_SAYING = 0.5;

export default function CostsPage() {
  const { t } = useTranslation();
  const query = useMonth();
  const month = query.data;
  return (
    <>
      <PageTitle className="cm-only">{t(strings.costs.title)}</PageTitle>
      <StaleNote query={query} />
      {!month ? !query.isError && <div className="cm-box cm-bill cm-wait" aria-busy="true" />
        : month.nothingConnected && !month.rows.length ? <Nothing /> : (
          <>
            <Bill month={month} />
            <div className="cm-cols cm-even">
              <Savings month={month} />
              <Went month={month} />
            </div>
          </>
        )}
    </>
  );
}

function Nothing() {
  const { t } = useTranslation();
  const { open } = useCompute();
  return (
    <section className="cm-box cm-empty">
      <Wallet size={30} aria-hidden="true" />
      <h2>{t(strings.costs.emptyTitle)}</h2>
      <p>{t(strings.costs.emptyText)}</p>
      <Button look="go" onClick={() => { open({ kind: "app", name: "account" }); }}>{t(strings.common.connectAccount)}</Button>
    </section>
  );
}

function Bill({ month }: { month: GetMonthResponse }) {
  const { t } = useTranslation();
  const { f } = useSay();
  const charging = useComputers().data?.computers.filter((one) => one.stillCharging && one.rental?.price?.hourly) ?? [];
  const last = f.day(noonOf(daysIn(month.month)));
  // The month is this installation's. That only matters to someone reading it from another zone.
  const zone = month.timeZone && month.timeZone !== f.timeZone ? month.timeZone.split("_").join(" ") : "";
  const first = charging[0]?.rental?.price?.hourly;
  const rate = first && { ...first, micros: charging.reduce((sum, one) => sum + (one.rental?.price?.hourly?.micros ?? 0n), 0n) };
  return (
    <section className="cm-box cm-bill">
      <div>
        <p>{t(strings.costs.soFar, { month: f.month(noonOf(`${month.month}-01`)) })}</p>
        <b className="cm-sum" data-testid={selectors.costs.soFar}>{month.soFar ? f.money(month.soFar) : "–"}</b>
        {zone && <p>{t(strings.costs.zone, { zone })}</p>}
        {month.apart.length > 0 && <p><b>{month.apart.map((one) => `+ ${f.money(one)}`).join(" ")}</b></p>}
        {month.likely && (
          <p>
            {rate
              ? t(strings.costs.likelyLeak, { money: f.money(month.likely), day: last, rate: f.money(rate), names: f.list(charging.map((one) => one.name)) })
              : t(strings.costs.likely, { money: f.money(month.likely), day: last })}
          </p>
        )}
        {month.unused && value(month.unused) > WORTH_SAYING && <p className="cm-spare"><i className="cm-k2" />{t(strings.costs.unused, { money: f.money(month.unused) })}</p>}
      </div>
      {month.days.length > 0 && <Days month={month} days={month.days} />}
    </section>
  );
}

/** Each day of the month. Touch, hover or the arrow keys read one. */
function Days({ month, days }: { month: GetMonthResponse; days: readonly CostDay[] }) {
  const { t } = useTranslation();
  const { f } = useSay();
  const chart = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<number>();
  const last = days.length - 1;
  const index = at === undefined ? last : Math.min(at, last);
  const day = days[index];
  const today = (i: number) => i === last && days[i] !== undefined && f.daysAway(noonOf(days[i].date)) === 0;
  const peak = Math.max(1, Math.ceil(Math.max(...days.map((one) => value(one.used) + value(one.unused)))));
  const top = { currency: month.soFar?.currency ?? "USD", micros: BigInt(peak * 1_000_000) };
  if (!day) return null;
  const nameOf = (i: number, one: CostDay) => (today(i) ? t(strings.costs.todaySoFar) : f.day(noonOf(one.date)));
  const zero: Pick<Money, "currency" | "micros"> = { ...top, micros: 0n };
  const said = (money: Money | undefined) => f.money((money ?? zero) as Money);
  const shares = day.shares.filter((share) => value(share.cost) > 0);

  const point = (event: PointerEvent) => {
    const box = chart.current?.getBoundingClientRect();
    if (!box || box.width === 0) return;
    const across = document.documentElement.dir === "rtl" ? box.right - event.clientX : event.clientX - box.left;
    setAt(Math.max(0, Math.min(last, Math.floor((across / box.width) * days.length))));
  };
  const onKeyDown = (event: KeyboardEvent) => {
    const step = document.documentElement.dir === "rtl" ? -1 : 1;
    const moves: Record<string, number> = { ArrowLeft: index - step, ArrowRight: index + step, Home: 0, End: last };
    const next = moves[event.key];
    if (next === undefined) return;
    event.preventDefault();
    setAt(Math.max(0, Math.min(last, next)));
  };

  return (
    <figure className="cm-figure">
      <figcaption>
        {at === undefined
          ? <><span><i className="cm-k1" />{t(strings.costs.used)}</span><span><i className="cm-k2" />{t(strings.costs.nobody)}</span></>
          : <><span><b>{nameOf(index, day)}</b></span><span><i className="cm-k1" />{said(day.used)}</span><span><i className="cm-k2" />{said(day.unused)}</span></>}
      </figcaption>
      <div
        ref={chart}
        className="cm-days"
        role="slider"
        tabIndex={0}
        aria-label={t(strings.costs.chart, { month: f.month(noonOf(`${month.month}-01`)) })}
        aria-valuemin={1}
        aria-valuemax={days.length}
        aria-valuenow={index + 1}
        aria-valuetext={[
          t(strings.costs.dayText, { day: nameOf(index, day), used: said(day.used), unused: said(day.unused) }),
          shares.length ? f.list(shares.map((share) => t(strings.costs.share, { name: share.name || t(strings.costs.hourly), money: said(share.cost) }))) : t(strings.costs.nothing),
        ].join(" ")}
        data-testid={selectors.costs.chart}
        onKeyDown={onKeyDown}
        onPointerMove={point}
        onPointerDown={point}
        onPointerLeave={() => { setAt(undefined); }}
        onBlur={() => { setAt(undefined); }}
      >
        <small className="cm-scale" aria-hidden="true"><span className="cm-phone">{t(strings.costs.top)} </span>{f.money(top as Money)}</small>
        {days.map((one, i) => (
          <span key={one.date} className={cx(today(i) && "cm-today", at === i && "cm-read")} aria-hidden="true">
            <i className="cm-k2" style={{ height: `${String((value(one.unused) / peak) * 100)}%` }} />
            <i className="cm-k1" style={{ height: `${String((value(one.used) / peak) * 100)}%` }} />
          </span>
        ))}
      </div>
      <p className="cm-axis" aria-hidden="true"><span>{days[0] && f.day(noonOf(days[0].date))}</span><span>{today(last) ? t(strings.costs.today) : days[last] && f.day(noonOf(days[last].date))}</span></p>
    </figure>
  );
}

function Savings({ month }: { month: GetMonthResponse }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { f, w, clients } = compute;
  const refresh = useRefresh();
  const computers = useComputers().data?.computers;
  const operations = useOperations().data?.operations ?? [];
  const words = useSavingWords();
  const [opened, setOpened] = useState("");
  // Something already under way isn't offered again.
  const taken = operations.filter((one) => ["moveToSmaller", "deleteLeftover"].includes(one.change?.action.case ?? ""));
  const isTaken = (saving: Saving) => taken.some((one) => one.change?.action.case === "moveToSmaller" ? one.computerId === saving.subjectId
    : one.change?.action.case === "deleteLeftover" && saving.change?.action.case === "deleteLeftover" && one.change.action.value.leftoverId === saving.change.action.value.leftoverId);
  // One this app has no words for isn't shown, so it isn't counted either.
  const left = month.savings.filter((saving) => !isTaken(saving) && words(saving) !== undefined);
  const first = left.find((saving) => saving.monthly)?.monthly;
  const total = first && { ...first, micros: left.reduce((sum, saving) => sum + (saving.monthly?.currency === first.currency ? saving.monthly.micros : 0n), 0n) };
  const nameOf = (operation: Operation) => computers?.find((one) => one.id === operation.computerId)?.name ?? "";
  const failed = (error: unknown) => { compute.say(explain(error, w)); };
  return (
    <section className="cm-box" data-testid={selectors.costs.savings}>
      <h2>{total && amountOf(total) > 0 ? t(strings.costs.save, { money: f.money(total) }) : t(strings.costs.saveNone)}</h2>
      <ul className="cm-saves">
        {taken.map((operation) => {
          const action = operation.change?.action;
          const at = action?.case === "moveToSmaller" ? action.value.startAt : undefined;
          return (
            <li key={operation.id} className="cm-did">
              <Clock size={18} aria-hidden="true" />
              <span><b>{action?.case === "deleteLeftover" ? t(strings.costs.didLeftover) : t(strings.costs.didSmaller, { name: nameOf(operation), when: at ? f.when(at) : "" })}</b></span>
              {operation.state === OperationState.HELD && (
                <Button onClick={() => {
                  clients.rental.cancelOperation({ id: operation.id }).then(refresh)
                    .then(() => { compute.say(t(strings.one.smallerStays, { name: nameOf(operation) })); }).catch(failed);
                }}>{t(strings.common.dont)}</Button>
              )}
            </li>
          );
        })}
        {left.map((saving) => <SavingRow key={saving.id} saving={saving} row={month.rows.find((row) => row.id === saving.subjectId)} open={opened === saving.id} onOpen={(open) => { setOpened(open ? saving.id : ""); }} />)}
      </ul>
      {month.keep.map((one) => (
        <p key={one.computerId} className="cm-keep">
          <CircleCheck size={18} aria-hidden="true" />
          <span><b>{t(strings.costs.keep, { name: one.name })}</b> {one.pays && one.today && t(strings.costs.keepWhy, { pays: f.money(one.pays), today: f.money(one.today) })}</span>
        </p>
      ))}
      <p className="cm-fine">{t(strings.costs.checkedNightly)}</p>
    </section>
  );
}

function SavingRow({ saving, row, open, onOpen }: { saving: Saving; row: CostRow | undefined; open: boolean; onOpen: (open: boolean) => void }) {
  const { t } = useTranslation();
  const { f, open: openPanel, go } = useCompute();
  const words = useSavingWords()(saving);
  if (!words) return null;
  const { icon: Icon, title, why, action } = words;
  // Compute Manager only changes what it rented itself, and never deletes a disk, whose files it can't copy first.
  const outside = !saving.change && saving.kind !== "unused_computer";
  // The server only knows when a computer ended if it was a rental of ours.
  const ours = saving.evidence.some((one) => one.kind === "ended");
  const there = ours && saving.subjectId.split("/")[1] === "disk" ? strings.costs.saveDiskThere : strings.costs.saveLeftoverThere;
  const whose = saving.kind === "leftover" ? row?.providerName && t(there, { provider: row.providerName }) : t(strings.costs.saveOutsideWhy);
  return (
    <li data-saving={saving.kind}>
      <div className="cm-sv">
        <Icon size={20} aria-hidden="true" />
        <span><b>{title}</b>{why && <small>{why}</small>}{outside && <small>{f.dots([saving.subjectName || row?.name, whose])}</small>}</span>
        {saving.monthly && <strong>{f.money(saving.monthly)}</strong>}
      </div>
      {outside ? row?.providerUrl && (
        <TextButton onClick={() => { go({ to: "url", href: row.providerUrl }); }}>{t(strings.costs.saveOutsideDo, { provider: row.providerName })}</TextButton>
      ) : open ? <Sure saving={saving} action={action} onDone={() => { onOpen(false); }} /> : (
        <TextButton
          onClick={() => {
            if (saving.kind === "unused_computer") openPanel({ kind: "end", computerId: saving.subjectId });
            else onOpen(true);
          }}
        >
          {action}
        </TextButton>
      )}
    </li>
  );
}

/** The evidence, what happens, and one button to agree. */
function Sure({ saving, action, onDone }: { saving: Saving; action: string; onDone: () => void }) {
  const { t } = useTranslation();
  const compute = useCompute();
  const { w } = compute;
  const agreement = useAgreement(saving.change);
  const { review } = agreement;
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: "", providerName: "" }, compute) : undefined;
  const text = saving.kind === "smaller" ? t(strings.costs.saveSmallerSure) : t(strings.costs.saveLeftoverSure);
  const agree = async () => { if (await agreement.agree()) onDone(); };
  const evidence = saving.evidence.filter((one) => one.has > 0 && one.smallerHas > 0);
  return (
    <div className="cm-sure">
      {evidence.length > 0 && <Bars evidence={evidence} />}
      <p>{text}</p>
      {!review && !door && !agreement.error && <Spinner>{w.plan.pricing}</Spinner>}
      {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
      {door && <Note hot>{door.text}</Note>}
      <SendingNote of={agreement} />
      <div className="vc-pair">
        {agreement.again ? <LookAgain of={agreement} /> : door
          ? <Button look="go" onClick={door.open}>{door.action}</Button>
          : <Button look="go" disabled={!review} busy={agreement.busy} onClick={() => { void agree(); }}>{action}</Button>}
        <Button onClick={onDone}>{t(strings.common.notNow)}</Button>
      </div>
    </div>
  );
}

function Bars({ evidence }: { evidence: readonly Evidence[] }) {
  const { t } = useTranslation();
  const { f, w } = useSay();
  const labels: Record<string, string> = { cpu: w.parts.processor, memory: w.parts.memory, gpu_memory: w.parts.graphicsMemory };
  const amount = (one: Evidence, value: number) => (one.kind === "cpu" ? f.number(value) : f.bytes(value));
  const has = (one: Evidence) => (one.kind === "cpu" ? w.size.cores(one.has, f.number(one.has)) : f.bytes(one.has));
  return (
    <ul className="cm-ev">
      {evidence.map((one) => (
        <li key={one.kind}>
          <p><span>{labels[one.kind] ?? one.kind}</span><b>{t(strings.costs.evidence, { peak: amount(one, one.peak), has: has(one) })}</b></p>
          <u><i style={{ width: `${String((one.peak / one.has) * 100)}%` }} /><em style={{ insetInlineStart: `${String((one.smallerHas / one.has) * 100)}%` }} /></u>
        </li>
      ))}
      <li className="cm-cap"><i />{t(strings.costs.evidenceKey)}</li>
    </ul>
  );
}

function Went({ month }: { month: GetMonthResponse }) {
  const { t } = useTranslation();
  const { f } = useSay();
  const biggest = Math.max(1, ...month.rows.map((row) => value(row.soFar)));
  const own = [...new Set(month.rows.filter((row) => row.basis === Basis.OUR_COUNT && row.providerName).map((row) => row.providerName))];
  const state = (row: CostRow): string => {
    if (row.id === "hourly") return t(strings.costs.rentals, { count: row.rentals, shown: f.number(row.rentals) });
    const what = row.state === "ended" ? t(strings.costs.stateEnded)
      : row.state === "still_charging" ? t(strings.costs.stateCharging)
        : row.monthly ? t(row.state === "parked" ? strings.costs.stateParked : strings.costs.stateMonthly, { money: f.money(row.monthly) }) : "";
    return [row.providerName, what].filter(Boolean).join(", ");
  };
  return (
    <section className="cm-box" data-testid={selectors.costs.rows}>
      <h2>{t(strings.costs.where)}</h2>
      <ul className="cm-went">
        {month.rows.map((row) => {
          const spare = value(row.unused);
          return (
            <li key={row.id}>
              <p><b>{row.id === "hourly" ? t(strings.costs.hourly) : row.name}</b><strong>{row.soFar ? f.money(row.soFar) : "–"}</strong></p>
              <u aria-hidden="true">
                <i className="cm-k1" style={{ width: `${String(((value(row.soFar) - spare) / biggest) * 100)}%` }} />
                <i className="cm-k2" style={{ width: `${String((spare / biggest) * 100)}%` }} />
              </u>
              <small>{[state(row), row.unused && spare > WORTH_SAYING ? t(strings.costs.rowUnused, { money: f.money(row.unused) }) : ""].filter(Boolean).join(". ")}</small>
            </li>
          );
        })}
      </ul>
      <p className="cm-fine">
        {[
          month.checkedThrough ? t(strings.costs.fine, { day: f.day(noonOf(month.checkedThrough)) }) : t(strings.costs.fineCount),
          own.length > 0 && t(strings.costs.fineKey, { provider: f.list(own) }),
          month.converted && t(strings.costs.converted),
        ].filter(Boolean).join(" ")}
      </p>
    </section>
  );
}
