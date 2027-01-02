import { type App, Origin, Shelf, type SiteStatus } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useState } from "react";
import { wish } from "../../api/wishes";
import { useApi } from "../../api/context";
import { selectors } from "../../consts/selectors";
import { useChange } from "../../hooks/useChange";
import { useKept } from "../../hooks/useKept";
import { useLater } from "../../hooks/useLater";
import { useAppPages, useAppsHere } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { MANY, pathOf, words } from "../../lib/apps";
import { DRAGGED, roomSpec } from "../../lib/house";
import { size } from "../../lib/words";
import { RoomPicture } from "../house/Pictures";
import { AppLine, AppTabs } from "../pieces/apps";
import { Act, Chip, Chips, Find, Go } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { appRefusal, hasList } from "../../lib/catalog";
import { CatalogCheck, CatalogExit } from "../pieces/Catalog";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** Keep the existing cards when fetching another page fails. Retry just that page. */
function NextPage({ query }: { query: ReturnType<typeof useAppPages> }) {
  if (!query.hasNextPage) return null;
  const left = (query.first?.total ?? 0) - query.apps.length;
  return (
    <>
      {query.isFetchNextPageError ? <Note tone="bad" icon="mind">{t("more.failed")}</Note> : null}
      <button type="button" className="textbutton" disabled={query.isFetchingNextPage} onClick={() => { void query.fetchNextPage(); }}>
        {query.isFetchNextPageError ? t("act.tryAgain") : t("list.moreLeft", { left })}
      </button>
    </>
  );
}

/** One list from two places: what is on this disk already, and what the site offers. */
export function MoreApps() {
  const { target } = useApi();
  const phone = useMediaQuery("(max-width: 699px)");
  const [find, setFind] = useKept("find", "");
  const [kind, setKind] = useKept("kind", "");
  const [unfinished, setUnfinished] = useKept("unfinished", false);
  const [peek, setPeek] = useState<App>();
  const query = useLater(find.trim());
  const typing = query !== find.trim();
  const offers = useAppPages({ shelves: [Shelf.AVAILABLE], query, kind }, phone ? 6 : 12);
  const raw = useAppPages({ shelves: [Shelf.UNFINISHED], query }, 12);
  const { data: here } = useAppsHere();
  useScene(!typing && peek && offers.apps.includes(peek) && !appRefusal(peek, offers.first?.site) ? { preview: roomSpec(peek) } : {});

  const needle = query.toLowerCase();
  const have = !typing && needle ? here?.apps.filter((app) => words(app).includes(needle)) ?? [] : [];
  const kinds = offers.first?.kinds ?? [];
  const everything = kinds.reduce((sum, one) => sum + one.count, 0);
  const rawTotal = typing ? 0 : raw.first?.total ?? 0;
  const site = offers.first?.site;
  const search = (next: string): void => { setFind(next); setKind(""); };

  return (
    <>
      <Title>{t(site?.viewOnly ? "more.viewOnly" : "more.title")}</Title>
      <AppTabs at="/apps/more" />
      <Find testId={selectors.apps.more} label={t("more.find")} value={find} onChange={search} />
      <CatalogCheck site={site} />
      {site?.viewOnly ? <CatalogExit onlyClose /> : null}
      {!typing && (everything > MANY || kind) ? (
        <Chips label={t("more.kind")}>
          <Chip on={!kind} onPress={() => { setKind(""); }}>{t("apps.all", { n: everything })}</Chip>
          {kinds.map((one) => <Chip key={one.id} on={kind === one.id} onPress={() => { setKind(one.id); }}>{t("more.kindCount", { label: one.label, n: one.count })}</Chip>)}
        </Chips>
      ) : null}
      {have.length ? <Dozen name="have" items={have} step={3} render={(app) => <AppLine key={app.id} app={app} note={t("more.youHave")} />} /> : null}
      <Loaded inside query={{ data: typing ? undefined : offers.first, error: typing ? null : offers.error, refetch: offers.refetch }}>
        {() => (
          <>
            <ul className="cards">{offers.apps.map((app) => <Card key={app.id} app={app} site={site} onPeek={setPeek} />)}</ul>
            <NextPage query={offers} />
            {!offers.apps.length && !have.length && !rawTotal && raw.first && !offers.isFetching && hasList(site) && !site?.refusedReason ? <p className="sub" role="status">{needle ? t("more.noMatch") : t("more.nothing")}</p> : null}
          </>
        )}
      </Loaded>
      {!site?.viewOnly ? <div className="acts"><Go to="/apps/source" className="textbutton">{t("source.open")}</Go>{target === "local" ? <Go to="/apps/git" className="textbutton">{t("git.open")}</Go> : null}</div> : null}
      {site?.desktop && here?.apps.some((app) => app.eligibility?.nativeVerified) ? (
        <Go to="/welcome/want" className="textbutton">{t("want.revisit")}</Go>
      ) : null}
      {raw.error && !raw.first ? <><Note icon="mind">{t("more.unfinishedFailed")}</Note><button type="button" className="textbutton" onClick={() => { void raw.refetch(); }}>{t("act.tryAgain")}</button></> : null}
      {rawTotal ? <Switch className="switch" checked={unfinished} onCheckedChange={setUnfinished} labelPlacement="end" label={t("more.unfinished", { count: rawTotal })} description={t("more.unfinishedNote")} /> : null}
      {unfinished && rawTotal ? (
        <>
          <ul className="rows">{raw.apps.map((app) => <RawLine key={app.id} app={app} />)}</ul>
          <NextPage query={raw} />
        </>
      ) : null}
    </>
  );
}

const RawLine = ({ app }: { app: App }) => <AppLine app={app} note={app.line}><AddButton app={app} /></AppLine>;

function AddButton({ app }: { app: App }) {
  const { ask, working } = useChange();
  return <Act small disabled={working(app.id)} aria-label={t("add.addNamed", { name: app.name })} onPress={() => { void ask([wish.add(app.id)], t("done.added", { name: app.name })); }}>{t("act.add")}</Act>;
}

function Card({ app, site, onPeek }: { app: App; site?: SiteStatus; onPeek: (app?: App) => void }) {
  const { working } = useChange();
  const far = app.origin === Origin.SITE;
  const why = appRefusal(app, site);
  const included = app.eligibility?.included;
  const waits = Boolean(why) || (far && !included && site?.reachable === false);
  const note = working(app.id) ? t("state.working") : why || (waits ? t("more.needsInternet") : included ? t("catalog.bundled") : !far ? t("more.onDisk") : app.downloadBytes === undefined ? "" : size(app.downloadBytes));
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
      <footer>{waits ? <Go to={pathOf(app.id)} className="textlink">{t("catalog.details")}</Go> : <AddButton app={app} />}{note ? <span>{note}</span> : null}</footer>
    </li>
  );
}
