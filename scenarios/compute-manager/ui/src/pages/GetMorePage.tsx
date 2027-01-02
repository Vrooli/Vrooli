import {
  Button, HardwarePicture, KindChips, NeedSteppers, Note, OfferList, Segments, Slider, Spinner, amountOf, isRented, needFrom, needsOf, toDate, useAccounts, useCompute, useComputers, useOffers, usePlaces,
  useTaskKinds, type Needs,
} from "@vrooli/compute-ui";
import { NeedBasis } from "@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb";
import { Gauge, Landmark } from "lucide-react";
import { useDeferredValue } from "react";
import { useSearchParams } from "react-router-dom";

import { StaleNote } from "../components/StaleNote";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { PageTitle } from "../layout/PageTitle";

const HOUR = 3_600_000;
const START: Needs = { cores: 8, memoryGb: 32, graphicsGb: 12, minutes: 0 };
const LONGEST = 24;

/** A whole number from the address, within reason. */
const asNumber = (value: string | null): number | undefined => {
  const number = value === null ? NaN : Number(value);
  return Number.isFinite(number) && number >= 0 && number <= 4096 ? number : undefined;
};

/**
 * Everything the person chose is kept in the address, so going off to connect
 * an account or raise the limit and coming back finds it all still there.
 */
function useChoices() {
  const known = useTaskKinds();
  const kinds = known.data?.kinds ?? [];
  const [params, setParams] = useSearchParams();
  const kind = kinds.find((one) => one.id === (params.get("for") ?? kinds[0]?.id));
  const usual = kind?.need ? needsOf(kind.need) : START;
  const needs: Needs = {
    cores: asNumber(params.get("cores")) ?? usual.cores,
    memoryGb: asNumber(params.get("memory")) ?? usual.memoryGb,
    graphicsGb: asNumber(params.get("graphics")) ?? usual.graphicsGb,
    minutes: 0,
  };
  const typed = ["cores", "memory", "graphics"].some((key) => params.has(key));
  const set = (values: Record<string, string | undefined>) => {
    setParams((old) => {
      const next = new URLSearchParams(old);
      for (const [key, value] of Object.entries(values)) {
        if (value === undefined) next.delete(key);
        else next.set(key, value);
      }
      return next;
    }, { replace: true });
  };
  return {
    kinds,
    // Without them there is nothing to pick a purpose from, only a size.
    sizeOnly: !known.isPending && kinds.length === 0,
    kindId: typed ? undefined : kind?.id ?? (params.get("for") === "" ? "" : undefined),
    needs,
    keep: params.has("keep") ? params.get("keep") === "1" : kind?.alwaysOn === true,
    hours: Math.min(LONGEST, Math.max(1, asNumber(params.get("hours")) ?? 3)),
    openId: params.get("open") ?? undefined,
    set,
  };
}

export default function GetMorePage() {
  const { t } = useTranslation();
  const { f, open } = useCompute();
  const { kinds, sizeOnly, kindId, needs, keep, hours, openId, set } = useChoices();
  // Pulling the slider doesn't ask about every hour it passes.
  const askedHours = useDeferredValue(hours);
  const need = needFrom(needs, NeedBasis.TYPED);
  const offers = useOffers({
    need: { cores: need.cores, memoryBytes: need.memoryBytes, gpuMemoryBytes: need.gpuMemoryBytes },
    duration: { seconds: BigInt(askedHours * 3600), nanos: 0 }, keep, includeUnconnected: true,
  });
  // Kinds of tasks may only come after a sign-in, with sizes of their own. An offer someone opened before that stays.
  const pinned = sizeOnly ? { cores: String(needs.cores), memory: String(needs.memoryGb), graphics: String(needs.graphicsGb), keep: keep ? "1" : "0" } : {};
  const short = offers.data?.problems ?? [];
  // One whose prices are missing has no offers to take its name from.
  const accounts = useAccounts(short.length > 0).data?.accounts;
  const missing = [...new Set(short.map(({ source }) => accounts?.find((one) => one.providerId === source)?.providerName ?? ""))].filter(Boolean);

  return (
    <>
      <header className="cm-h">
        <div>
          <PageTitle>{t(strings.more.title)}</PageTitle>
          <p>{offers.data?.pricesCheckedAt ? t(strings.more.checked, { when: f.when(offers.data.pricesCheckedAt) }) : offers.isError ? "" : t(strings.more.checking)}</p>
        </div>
        <div className="cm-acts">
          <Button icon={Landmark} onClick={() => { open({ kind: "app", name: "account" }); }}>{t(strings.common.connectAccount)}</Button>
        </div>
      </header>
      <StaleNote query={offers} />
      <div className="cm-shop">
        <section className="cm-box cm-form">
          <h2>{t(sizeOnly ? strings.more.size : strings.more.what)}</h2>
          {kinds.length > 0 && (
            <KindChips
              kinds={kinds}
              value={kindId}
              onChange={(id) => { set({ for: id, cores: undefined, memory: undefined, graphics: undefined, keep: undefined, open: undefined }); }}
            />
          )}
          <NeedSteppers
            needs={needs}
            onChange={(next) => { set({ cores: String(next.cores), memory: String(next.memoryGb), graphics: String(next.graphicsGb), open: undefined }); }}
          />
          <Segments
            label={t(strings.more.howLong)}
            value={keep ? "keep" : "while"}
            options={[{ value: "while", label: t(strings.more.while) }, { value: "keep", label: t(strings.more.keep) }]}
            onChange={(value) => { set({ keep: value === "keep" ? "1" : "0", open: undefined }); }}
          />
          {!keep && (
            <div className="cm-slide">
              <span>{t(strings.more.howLong)}</span>
              <output>{f.span(hours * HOUR)}</output>
              <Slider label={t(strings.more.howLong)} value={hours} min={1} max={LONGEST} step={1} text={f.span(hours * HOUR)} onChange={(value) => { set({ hours: String(value) }); }} />
            </div>
          )}
        </section>
        <section className="cm-found" aria-busy={offers.isPlaceholderData || undefined}>
          <div className="cm-have">
            <Gauge size={26} aria-hidden="true" />
            <p><b>{t(strings.more.have)}</b><span>{t(strings.more.haveText)}</span></p>
            <Button onClick={() => { open({ kind: "plan" }); }}>{t(strings.more.haveDo)}</Button>
          </div>
          <AlreadyHere needs={needs} minutes={askedHours * 60} keep={keep} kindId={kindId} />
          {offers.data ? (
            <div data-testid={selectors.more.offers}>
              <OfferList offers={offers.data.offers} keep={keep} durationMs={askedHours * HOUR} openId={openId} onOpen={(id) => { set({ open: id, ...pinned }); }} />
            </div>
          ) : !offers.isError && <Spinner>{t(strings.more.checking)}</Spinner>}
          {short.length > 0 && accounts && <Note>{missing.length ? t(missing.length > 1 ? strings.more.shortMany : strings.more.short, { provider: f.list(missing) }) : t(strings.more.shortSome)}</Note>}
        </section>
      </div>
    </>
  );
}

/** A computer the person already has or pays for, before any is rented. */
function AlreadyHere({ needs, minutes, keep, kindId }: { needs: Needs; minutes: number; keep: boolean; kindId: string | undefined }) {
  const { t } = useTranslation();
  const { f, now, open } = useCompute();
  const computers = useComputers().data?.computers;
  const wanted = { ...needs, minutes: keep ? 0 : minutes };
  const places = usePlaces({ spec: { title: "", kindId: kindId ?? "", need: needFrom(wanted, NeedBasis.TYPED), alwaysOn: keep, when: { start: { case: "now", value: true } } }, includeOffers: false }).data?.placements;
  const free = places?.find((place) => place.fits && !place.offer && !(place.about && amountOf(place.about) > 0));
  const computer = computers?.find((one) => one.id === free?.id);
  if (!free || !computer) return null;
  const later = free.startsAt && toDate(free.startsAt) > new Date(now.getTime() + 60_000) ? free.startsAt : undefined;
  return (
    <div className="cm-have" data-testid={selectors.more.alreadyHere}>
      <HardwarePicture kind={computer.hardware?.picture} />
      <p>
        <b>{t(strings.more.canDo, { name: computer.name })}</b>
        <span>{later ? t(strings.more.roomAt, { when: f.when(later) }) : t(strings.more.roomNow)} {t(isRented(computer) ? strings.more.paidFor : strings.more.free)}</span>
      </p>
      <Button onClick={() => { open({ kind: "plan", computerId: computer.id, needs: { ...needs, minutes: keep ? 1440 : minutes }, ...(kindId === undefined ? {} : { kindId }) }); }}>{t(strings.more.use)}</Button>
    </div>
  );
}
