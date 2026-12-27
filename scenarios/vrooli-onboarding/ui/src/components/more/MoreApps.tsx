import { type App, Origin, Shelf, type SiteStatus } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useState } from "react";
import { wish } from "../../api/wishes";
import { selectors } from "../../consts/selectors";
import { useChange } from "../../hooks/useChange";
import { useKept } from "../../hooks/useKept";
import { useLater } from "../../hooks/useLater";
import { useAppPages, useAppsHere } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { MANY, pathOf, words } from "../../lib/apps";
import { DRAGGED, roomSpec } from "../../lib/house";
import { plainMomentOf, sentence, size } from "../../lib/words";
import { RoomPicture } from "../house/Pictures";
import { AppLine, AppTabs } from "../pieces/apps";
import { Act, Chip, Chips, Find, Go, Press } from "../pieces/controls";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** Apps you already have that fit what you typed. More would hide the new ones. */
const HAVE_SHOWN = 3;

/** One list from two places: what is on this disk already, and what the site offers. */
export function MoreApps() {
  const phone = useMediaQuery("(max-width: 699px)");
  const [find, setFind] = useKept("find", "");
  const [kind, setKind] = useKept("kind", "");
  const [unfinished, setUnfinished] = useKept("unfinished", false);
  const [peek, setPeek] = useState<App>();
  const query = useLater(find.trim());
  const offers = useAppPages({ shelves: [Shelf.AVAILABLE], query, kind }, phone ? 6 : 12);
  const raw = useAppPages({ shelves: [Shelf.UNFINISHED], query }, 12);
  const { data: here } = useAppsHere();
  useScene(peek ? { preview: roomSpec(peek) } : {});

  const needle = query.toLowerCase();
  const have = needle ? here?.apps.filter((app) => words(app).includes(needle)).slice(0, HAVE_SHOWN) ?? [] : [];
  const kinds = offers.first?.kinds ?? [];
  const everything = kinds.reduce((sum, one) => sum + one.count, 0);
  const rawTotal = raw.first?.total ?? 0;
  const site = offers.first?.site;
  const left = (offers.first?.total ?? 0) - offers.apps.length;
  const search = (next: string): void => { setFind(next); setKind(""); };

  return (
    <>
      <Title>{t("more.title")}</Title>
      <AppTabs at="/apps/more" />
      <SiteNote site={site} />
      <Find testId={selectors.apps.more} label={t("more.find")} value={find} onChange={search} />
      {everything > MANY || kind ? (
        <Chips label={t("more.kind")}>
          <Chip on={!kind} onPress={() => { setKind(""); }}>{t("apps.all", { n: everything })}</Chip>
          {kinds.map((one) => <Chip key={one.id} on={kind === one.id} onPress={() => { setKind(one.id); }}>{t("more.kindCount", { label: one.label, n: one.count })}</Chip>)}
        </Chips>
      ) : null}
      {have.length ? <ul className="rows">{have.map((app) => <AppLine key={app.id} app={app} note={t("more.youHave")} />)}</ul> : null}
      <Loaded query={{ data: offers.first, error: offers.error, refetch: offers.refetch }}>
        {() => (
          <>
            <ul className="cards">{offers.apps.map((app) => <Card key={app.id} app={app} site={site} onPeek={setPeek} />)}</ul>
            {offers.hasNextPage ? <button type="button" className="textbutton" disabled={offers.isFetchingNextPage} onClick={() => { void offers.fetchNextPage(); }}>{t("list.moreLeft", { left })}</button> : null}
            {!offers.apps.length && !have.length && !rawTotal ? <p className="sub">{needle ? t("more.noMatch") : t("more.nothing")}</p> : null}
          </>
        )}
      </Loaded>
      {rawTotal ? <Switch className="switch" checked={unfinished} onCheckedChange={setUnfinished} labelPlacement="end" label={t("more.unfinished", { count: rawTotal })} description={t("more.unfinishedNote")} /> : null}
      {unfinished && rawTotal ? (
        <>
          <ul className="rows">{raw.apps.map((app) => <RawLine key={app.id} app={app} />)}</ul>
          {raw.hasNextPage ? <button type="button" className="textbutton" disabled={raw.isFetchingNextPage} onClick={() => { void raw.fetchNextPage(); }}>{t("list.moreLeft", { left: rawTotal - raw.apps.length })}</button> : null}
        </>
      ) : null}
    </>
  );
}

/** Without the site the library still opens. It says how old its list is. */
function SiteNote({ site }: { site?: SiteStatus }) {
  if (!site) return null;
  if (site.refusedReason) return <Note icon="lock">{t("more.refused", { reason: sentence(site.refusedReason) })}</Note>;
  if (site.reachable) return null;
  return <Note icon="lock">{site.listedAt ? t("more.offline", { moment: plainMomentOf(site.listedAt) }) : t("more.offlineNoList")}</Note>;
}

const RawLine = ({ app }: { app: App }) => <AppLine app={app} note={app.line}><AddButton app={app} /></AppLine>;

function AddButton({ app }: { app: App }) {
  const { ask, working } = useChange();
  return <Act small disabled={working(app.id)} aria-label={t("add.addNamed", { name: app.name })} onPress={() => { void ask([wish.add(app.id)], t("done.added", { name: app.name })); }}>{t("act.add")}</Act>;
}

function Card({ app, site, onPeek }: { app: App; site?: SiteStatus; onPeek: (app?: App) => void }) {
  const { working } = useChange();
  const far = app.origin === Origin.SITE;
  const waits = far && site?.reachable === false;
  const note = working(app.id) ? t("state.working") : waits ? t("more.needsInternet") : !far ? t("more.onDisk") : app.downloadBytes === undefined ? "" : size(app.downloadBytes);
  return (
    <li
      className="card"
      data-away={waits || undefined}
      draggable={!waits}
      onDragStart={(event) => { event.dataTransfer.setData(DRAGGED, JSON.stringify({ id: app.id, name: app.name })); }}
      onPointerEnter={() => { onPeek(app); }}
      onPointerLeave={() => { onPeek(undefined); }}
      onFocus={() => { onPeek(app); }}
      onBlur={() => { onPeek(undefined); }}
    >
      <RoomPicture app={app} width={190} height={112} />
      <Go to={pathOf(app.id)}><Words name={app.name} note={app.line} /></Go>
      <footer>{waits ? <Press small disabled>{t("more.later")}</Press> : <AddButton app={app} />}{note ? <span>{note}</span> : null}</footer>
    </li>
  );
}
