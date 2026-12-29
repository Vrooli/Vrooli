import { type App, AppState, type KeptApp, Mode, Shelf } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo, useState } from "react";
import type { AppList } from "../../api/library";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { selectors } from "../../consts/selectors";
import { useChange } from "../../hooks/useChange";
import { useKept } from "../../hooks/useKept";
import { useCards } from "../../hooks/useComputers";
import { useAppsHere, useOverview } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { noteOf } from "../../lib/computers";
import { broughtBy, DOZEN, isForgotten, MANY, modesFor, modeWord, pathOf, words } from "../../lib/apps";
import { go } from "../../lib/router";
import { size } from "../../lib/words";
import { AppLine, AppTabs, Gauge } from "../pieces/apps";
import { Act, Chip, Chips, Find, Go, ModeSlot, Slot } from "../pieces/controls";
import { Padlock } from "../pieces/icons";
import { Dozen, Fold } from "../pieces/lists";
import { Loaded, Title, Words } from "../pieces/words";

/** Fewer than this are not worth a row of their own. */
const WORTH_TIDYING = 5;
/** The most wishes one plan takes. */
const MOST_WISHES = 200;
const KINDS_SHOWN = 8;

type Show = "all" | "on" | "asleep";

const isOn = (app: App) => app.state === AppState.ON;
const isAsleep = (app: App) => app.state === AppState.ASLEEP;

export function YourApps() {
  const query = useAppsHere();
  const overview = useOverview();
  return (
    <>
      <ComputerTitle />
      <AppTabs at="/apps" />
      <Gauge memory={overview.data?.memory} />
      <Loaded query={query} inside>{(list) => <Shelves list={list} />}</Loaded>
    </>
  );
}

/** "Apps on Studio PC." With more than one computer the name can be changed. */
function ComputerTitle() {
  const { target } = useApi();
  const { data: overview } = useOverview();
  const cards = useCards().filter((card) => card.hasHouse);
  const name = overview?.computer?.name ?? "";
  if (!name) return <Title>{t("title.apps")}</Title>;
  if (cards.length < 2) return <Title>{t("apps.on", { name })}</Title>;
  return (
    <Title long>
      {t("apps.onStart")}{" "}
      <span className="keep">
        <Slot
          question={t("apps.whichComputer")}
          value={target}
          options={cards.map((card) => ({ id: card.target, name: card.name, hint: noteOf(card) }))}
          onChoose={(id) => { go("/apps", { target: id }); }}
        />.
      </span>
    </Title>
  );
}

function Shelves({ list: { apps, kinds, unreadable: files, kept: copies } }: { list: AppList }) {
  const [find, setFind] = useKept("find", "");
  const [filter, setShow] = useKept<Show>("show", "all", ["all", "on", "asleep"]);
  const [openKinds, setOpenKinds] = useKept("kinds", []);
  const { ask, wished, working } = useChange();
  const [looking, setLooking] = useState("");

  const labels = useMemo(() => new Map(kinds.map((kind) => [kind.id, kind.label])), [kinds]);
  const needle = find.trim().toLowerCase();
  const total = apps.length + files.length + copies.length;
  const shelf = useMemo(() => {
    const matches = (app: App) => !needle || words(app, labels.get(app.room?.kind ?? "") ?? t("apps.otherKind")).includes(needle);
    const yours = apps.filter((app) => app.shelf === Shelf.YOURS);
    const on = (which: Shelf) => apps.filter((app) => app.shelf === which && matches(app));
    return { yours, matches: yours.filter(matches), helpers: on(Shelf.HELPER), away: on(Shelf.PUT_AWAY), core: on(Shelf.CORE) };
  }, [apps, labels, needle]);
  const { yours } = shelf;
  const many = yours.length > MANY;
  const show = many ? filter : "all";
  const shown = show === "all" ? shelf.matches : shelf.matches.filter(show === "on" ? isOn : isAsleep);
  const unreadable = files.filter((one) => one.id.toLowerCase().includes(needle));
  const kept = copies.filter((one) => `${one.name} ${one.id}`.toLowerCase().includes(needle));
  const forgotten = many && !needle && show === "all" ? yours.filter(isForgotten).slice(0, MOST_WISHES) : [];

  const groups = () => {
    const made = new Map<string, App[]>();
    for (const app of shown) {
      const kind = app.room?.kind ?? "";
      const group = made.get(kind);
      if (group) group.push(app);
      else made.set(kind, [app]);
    }
    return [...made].sort((a, b) => b[1].length - a[1].length);
  };

  // In a big house the picture shows what the list shows.
  const lit = needle || show !== "all" ? shown : openKinds.length ? shown.filter((app) => openKinds.includes(app.room?.kind ?? "")) : [];
  useScene(looking ? { spot: [looking] } : many && lit.length ? { spot: lit.map((app) => app.id), only: true } : {});

  const setMode = (app: App, mode: Mode): void => { void ask([wish.mode(app.id, mode)], t(DONE[mode] ?? "done.changed", { name: app.name })); };
  const line = (app: App) => (
    <AppLine key={app.id} app={app} onLook={(looks) => { setLooking(looks && !many ? app.id : ""); }}>
      <ModeSlot app={app} mode={wished(app.id) ?? app.mode} disabled={working(app.id)} onMode={(mode) => { setMode(app, mode); }} />
    </AppLine>
  );
  const away = (app: App) => (
    <AppLine key={app.id} app={app} note={t("apps.asYouLeftIt")}>
      {modesFor(app).some(({ mode }) => mode === Mode.WHEN_NEEDED) ? <Act small disabled={working(app.id)} onPress={() => { setMode(app, Mode.WHEN_NEEDED); }}>{t("act.bringBack")}</Act> : null}
    </AppLine>
  );
  const left = (one: KeptApp) => (
    <li key={one.id}><Go to={pathOf(one.id)} className="row"><Words name={one.name} note={[one.retainedBytes !== undefined && t("apps.retained", { size: size(one.retainedBytes) }), one.copies > 0 && t("apps.left", { count: one.copies, size: size(one.bytes) })].filter(Boolean).join(" ")} /><span className="side">{t("act.see")}</span></Go></li>
  );
  const helper = (app: App) => <AppLine key={app.id} app={app} note={broughtBy(app)}><span className="side">{modeWord(app.mode)}</span></AppLine>;
  const core = (app: App) => (
    <li key={app.id}>
      <details className="why">
        <summary><Padlock /><Words name={app.name} note={app.eligibility ? t("apps.required") : modeWord(app.mode)} /></summary>
        <p>{app.lock?.reason}</p>
      </details>
    </li>
  );
  const unread = (one: (typeof unreadable)[number]) => <li key={one.id} className="arow"><Words name={one.id} note={one.reason} /></li>;

  const side = [
    { name: "away", title: t("apps.attic"), note: [shelf.away.length && t("apps.atticNote", { count: shelf.away.length }), kept.length && t("apps.leftNote", { count: kept.length })].filter(Boolean).join(". "), items: shelf.away, render: away, rest: kept },
    { name: "helpers", title: t("apps.helpers"), note: t("apps.count", { count: shelf.helpers.length }), items: shelf.helpers, render: helper },
    { name: "core", title: t("apps.core"), note: t("apps.count", { count: shelf.core.length }), items: shelf.core, render: core },
  ].filter((one) => one.items.length || one.rest?.length);

  const moreMatches = needle ? side.length > 0 || unreadable.length > 0 : shelf.away.length > 0 || kept.length > 0 || unreadable.length > 0;
  return (
    <>
      {total > DOZEN || find ? <Find testId={selectors.apps.find} label={t("apps.search")} value={find} onChange={setFind} /> : null}
      {many ? (
        <Chips label={t("apps.show")}>
          <Chip on={show === "all"} onPress={() => { setShow("all"); }}>{t("apps.all", { n: yours.length })}</Chip>
          <Chip on={show === "on"} onPress={() => { setShow("on"); }}>{t("apps.onOnly", { n: yours.filter(isOn).length })}</Chip>
          <Chip on={show === "asleep"} onPress={() => { setShow("asleep"); }}>{t("apps.asleepOnly", { n: yours.filter(isAsleep).length })}</Chip>
        </Chips>
      ) : null}
      {forgotten.length > WORTH_TIDYING ? (
        <div className="list">
          <TidyRow name={t("apps.tidy", { count: forgotten.length })} note={t("apps.tidyNote")} onTidy={() => { void ask(forgotten.map((app) => wish.mode(app.id, Mode.PUT_AWAY)), t("done.tidied", { count: forgotten.length })); }} />
        </div>
      ) : null}
      {!shown.length ? (moreMatches ? null : <p className="sub" role="status">{t(needle || yours.length ? "apps.noMatch" : "apps.none")}</p>)
        : many && !needle ? (
          <Dozen
            name="kinds"
            step={KINDS_SHOWN}
            className="folds"
            items={groups()}
            render={([kind, members]) => (
              <li key={kind}>
                <Fold
                  name={`kind ${kind}`}
                  title={labels.get(kind) ?? t("apps.otherKind")}
                  note={t("apps.kindNote", { count: members.length, on: members.filter(isOn).length })}
                  onToggle={(open) => { setOpenKinds(open ? [...openKinds, kind] : openKinds.filter((one) => one !== kind)); }}
                >
                  {() => <Dozen name={`kind ${kind}`} items={members} render={line} />}
                </Fold>
              </li>
            )}
          />
        ) : <Dozen name="yours" items={shown} render={line} />}
      {side.map(({ name, title, note, items, render, rest }) => {
        const rows = () => <><Dozen name={name} items={items} render={render} />{rest?.length ? <Dozen name="copies" className="list tight" items={rest} render={left} /> : null}</>;
        return many && !needle
          ? <Fold key={name} name={name} title={title} note={note}>{rows}</Fold>
          : <section key={name}><h2>{title}</h2>{rows()}</section>;
      })}
      {many && !needle ? (
        <div className="list">
          <TidyRow name={t("apps.tidyHouse")} note={t("apps.tidyHouseNote")} onTidy={() => { void ask([wish.tidy()], t("done.tidyHouse")); }} />
        </div>
      ) : null}
      {unreadable.length && needle ? <section><h2>{t("apps.unreadable")}</h2><Dozen name="unreadable" items={unreadable} render={unread} /></section> : unreadable.length ? (
        <Fold name="unreadable" title={t("apps.unreadable")} note={t("apps.unreadableNote", { count: unreadable.length })}>
          {() => <Dozen name="unreadable" items={unreadable} render={unread} />}
        </Fold>
      ) : null}
    </>
  );
}

const DONE: Partial<Record<Mode, string>> = {
  [Mode.ALWAYS_ON]: "done.alwaysOn",
  [Mode.WHEN_NEEDED]: "done.whenNeeded",
  [Mode.PUT_AWAY]: "done.putAway",
};

function TidyRow({ name, note, onTidy }: { name: string; note: string; onTidy: () => void }) {
  const { mayChange, busy } = useChange();
  return (
    <button type="button" className="row" disabled={!mayChange || busy} onClick={onTidy}>
      <Words name={name} note={note} />
      <span className="side">{t("act.tidy")}</span>
    </button>
  );
}
