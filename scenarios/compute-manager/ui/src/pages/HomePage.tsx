import {
  AttentionStrip, Button, ComputerCard, ComputerRow, EndedRow, Note, amountOf, cx, doing, isIdle, isRented, useAccounts, useCompute, useComputers, useEnded, useSay,
} from "@vrooli/compute-ui";
import type { Computer, SourceProblem } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ChevronDown, ChevronUp, Gauge, Landmark, LayoutGrid, Plug, Plus, Rows3, Search, type LucideIcon } from "lucide-react";
import { useState } from "react";
import { useHref, useSearchParams } from "react-router-dom";

import { isConnected } from "../account/connected";
import { paths } from "../app/paths";
import { StaleNote } from "../components/StaleNote";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { PageTitle } from "../layout/PageTitle";
import { readPreference, savePreference } from "../lib/preferences";

const TABS = ["all", "yours", "rented", "ended"] as const;
const TAB_WORDS = { all: strings.home.all, yours: strings.home.yours, rented: strings.home.rented, ended: strings.home.ended };
type Tab = (typeof TABS)[number];
type View = "cards" | "list";
const VIEW_KEY = "compute.view";
/** Beyond this many, a list is easier to read than pictures, and idle ones fold away. */
const CROWD = 12;

/** The other apps this list is made from. A provider has its own name in the list. */
const APPS: Record<string, string> = { "bridge": "Vrooli Bridge", "system-monitor": "System Monitor", "device-control": "Device Control" };
/** What this app reads for itself. */
const OWN_PARTS = new Set(["rentals", "found", "costs"]);

const asView = (value: string | null): View | undefined => (value === "cards" || value === "list" ? value : undefined);

export function HomePage() {
  const { t } = useTranslation();
  const compute = useCompute();
  const { f, open, go } = compute;
  const [params, setParams] = useSearchParams();
  const query = useComputers();
  const list = query.data?.computers;
  // Only a nearly empty list needs to know whether anything is connected.
  const few = list !== undefined && list.length < 2 && query.data?.endedCount === 0;
  const accounts = useAccounts(few).data?.accounts;
  const first = few && !accounts?.some(isConnected);

  if (!list) {
    return (
      <>
        <header className="cm-h"><div><PageTitle>{t(strings.home.title)}</PageTitle><p>{query.isError ? "" : t(strings.home.checking)}</p></div></header>
        {query.isError ? <StaleNote query={query} /> : <ul className="cm-grid cm-blank" aria-busy="true" data-testid={selectors.home.loading}>{[1, 2, 3, 4, 5, 6].map((n) => <li key={n}><i /><b /><b /></li>)}</ul>}
      </>
    );
  }

  const tab: Tab = TABS.find((one) => one === params.get("show")) ?? "all";
  const crowd = list.length > CROWD;
  const view = asView(params.get("view")) ?? asView(readPreference(VIEW_KEY)) ?? (crowd ? "list" : "cards");
  const set = (key: string, value: string) => {
    setParams((old) => {
      const next = new URLSearchParams(old);
      if (value) next.set(key, value);
      else next.delete(key);
      return next;
    }, { replace: true });
  };
  const choose = (next: View) => {
    savePreference(VIEW_KEY, next);
    set("view", next);
  };
  const soFar = query.data?.monthSoFar;
  const problems = query.data?.problems ?? [];
  // A rental has cost nothing yet in its first minutes. Only a list that could be read in full can say that there is none.
  const cost = soFar && (amountOf(soFar) > 0 || list.some(isRented)) ? t(strings.home.soFar, { money: f.money(soFar), month: f.month(compute.now) })
    : list.some(isRented) || problems.some(({ source }) => OWN_PARTS.has(source)) ? "" : t(strings.home.nothingRented);

  return (
    <>
      <header className="cm-h">
        <div>
          <PageTitle>{t(strings.home.title)}</PageTitle>
          <p>
            {t(strings.home.count, { count: list.length, shown: f.number(list.length) })}{" "}
            {cost}
          </p>
        </div>
        {!first && (
          <div className="cm-acts">
            <Button icon={Plug} onClick={() => { open({ kind: "connect" }); }}>{t(strings.home.connect)}</Button>
            <Button look="go" icon={Plus} onClick={() => { go({ to: "more" }); }}>{t(strings.nav.more)}</Button>
          </div>
        )}
      </header>
      <StaleNote query={query} />
      <Problems problems={problems} computers={list} />
      {first ? <Begin /> : <AttentionStrip data-testid={selectors.home.attention} />}
      {!few && (
        <div className="cm-bar">
          <div className="cm-tabs" role="group" aria-label={t(strings.home.show)}>
            {TABS.map((one) => (
              <button key={one} type="button" aria-pressed={one === tab} onClick={() => { set("show", one === "all" ? "" : one); }}>{t(TAB_WORDS[one])}</button>
            ))}
          </div>
          {crowd && tab !== "ended" && (
            <label className="cm-find">
              <Search size={18} aria-hidden="true" />
              <input
                type="search"
                value={params.get("q") ?? ""}
                placeholder={t(strings.home.find)}
                aria-label={t(strings.home.find)}
                data-testid={selectors.home.search}
                onChange={(event) => { set("q", event.target.value); }}
              />
            </label>
          )}
          {tab !== "ended" && (
            <div className="cm-view" role="group" aria-label={t(strings.home.layout)}>
              <button type="button" aria-pressed={view === "cards"} aria-label={t(strings.home.cards)} onClick={() => { choose("cards"); }}><LayoutGrid size={20} aria-hidden="true" /></button>
              <button type="button" aria-pressed={view === "list"} aria-label={t(strings.home.list)} onClick={() => { choose("list"); }}><Rows3 size={20} aria-hidden="true" /></button>
            </div>
          )}
        </div>
      )}
      {tab === "ended" ? <Ended /> : <Computers all={list} tab={tab} view={view} solo={few} text={(crowd ? params.get("q") ?? "" : "").trim()} fold={crowd} />}
    </>
  );
}

interface ComputersProps {
  all: readonly Computer[];
  tab: Exclude<Tab, "ended">;
  view: View;
  solo: boolean;
  text: string;
  fold: boolean;
}

function Computers({ all, tab, view, solo, text, fold }: ComputersProps) {
  const { t } = useTranslation();
  const say = useSay();
  const { f } = say;
  const [unfolded, setUnfolded] = useState(false);
  const wanted = text.toLocaleLowerCase(f.locale);
  const shown = all
    .filter((c) => (tab === "yours" ? !isRented(c) : tab === "rented" ? isRented(c) : true))
    .filter((c) => !wanted || [c.name, c.rental?.providerName, c.hardware?.os, c.hardware?.gpuName, doing(c, say)].join(" ").toLocaleLowerCase(f.locale).includes(wanted));
  const idle = fold && !wanted ? shown.filter(isIdle) : [];
  const front = shown.filter((c) => !idle.includes(c));
  const draw = (computers: readonly Computer[]) => (
    <ul className={view === "list" ? "cm-lines" : cx("cm-grid", solo && "cm-solo")}>
      {computers.map((c) => <li key={c.id} data-computer={c.id}><Entry computer={c} view={view} /></li>)}
    </ul>
  );
  if (!shown.length) {
    return <p className="vc-none">{wanted ? t(strings.home.noMatch, { text }) : tab === "rented" ? t(strings.home.noneRented) : t(strings.home.none)}</p>;
  }
  return (
    <div data-testid={selectors.home.computers}>
      {front.length > 0 && draw(front)}
      {idle.length > 0 && (
        <>
          <button type="button" className="cm-fold" aria-expanded={unfolded} data-testid={selectors.home.idle} onClick={() => { setUnfolded(!unfolded); }}>
            <span>{t(strings.home.idle, { count: idle.length, shown: f.number(idle.length) })}</span>
            {unfolded ? <ChevronUp size={18} aria-hidden="true" /> : <ChevronDown size={18} aria-hidden="true" />}
          </button>
          {unfolded && draw(idle)}
        </>
      )}
    </div>
  );
}

function Entry({ computer, view }: { computer: Computer; view: View }) {
  const { go } = useCompute();
  const href = useHref(paths.computer(computer.id));
  const One = view === "list" ? ComputerRow : ComputerCard;
  return <One computer={computer} href={href} onOpen={() => { go({ to: "computer", id: computer.id }); }} />;
}

function Ended() {
  const { t } = useTranslation();
  const { open } = useCompute();
  const query = useEnded();
  if (!query.data) return query.isError ? <StaleNote query={query} /> : <p className="vc-none">{t(strings.home.checking)}</p>;
  if (!query.data.receipts.length) return <p className="vc-none">{t(strings.home.noneEnded)}</p>;
  return (
    <ul className="cm-lines">
      {query.data.receipts.map((receipt) => (
        <li key={receipt.rentalId}><EndedRow receipt={receipt} onOpen={() => { open({ kind: "receipt", rentalId: receipt.rentalId }); }} /></li>
      ))}
    </ul>
  );
}

/** Something that could not be read, so the list may be short or old. */
function Problems({ problems, computers }: { problems: readonly SourceProblem[]; computers: readonly Computer[] }) {
  const { t } = useTranslation();
  const { f } = useSay();
  if (!problems.length) return null;
  // A source without a name people know is never shown by its id.
  const names = [...new Set(problems.flatMap(({ source }) => APPS[source] ?? computers.find((c) => c.rental?.providerId === source)?.rental?.providerName ?? []))];
  return <Note hot>{names.length ? t(strings.common.partly, { name: f.list(names) }) : t(strings.common.partlyOwn)}</Note>;
}

/** The three ways to begin, for someone with one computer and nothing connected. */
function Begin() {
  const { t } = useTranslation();
  const { open } = useCompute();
  const steps: { icon: LucideIcon; title: string; text: string; label: string; run: () => void }[] = [
    { icon: Landmark, title: t(strings.home.startAccount), text: t(strings.home.startAccountText), label: t(strings.common.connectAccount), run: () => { open({ kind: "app", name: "account" }); } },
    { icon: Plug, title: t(strings.home.startComputer), text: t(strings.home.startComputerText), label: t(strings.home.startComputerDo), run: () => { open({ kind: "connect" }); } },
    { icon: Gauge, title: t(strings.home.startFit), text: t(strings.home.startFitText), label: t(strings.home.startFitDo), run: () => { open({ kind: "plan" }); } },
  ];
  return (
    <ul className="cm-begin" data-testid={selectors.home.begin}>
      {steps.map(({ icon: Icon, title, text, label, run }, index) => (
        <li key={title}>
          <Icon size={26} aria-hidden="true" />
          <h2>{title}</h2>
          <p>{text}</p>
          <Button look={index === 0 ? "go" : "plain"} onClick={run}>{label}</Button>
        </li>
      ))}
    </ul>
  );
}
