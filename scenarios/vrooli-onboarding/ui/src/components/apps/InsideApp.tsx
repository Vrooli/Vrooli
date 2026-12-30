import { type App, type AppDetail, AppState, Mode, Origin, PackageSourceKind, Shelf, UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useId } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useCards } from "../../hooks/useComputers";
import { useAppsHere, useOverview, usePackageProvenance, usePast } from "../../hooks/useLibrary";
import { useOpenApp } from "../../hooks/useOpenApp";
import { useOpenShared } from "../../hooks/useOpenShared";
import { usePicture, useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { cameFrom, canOpen, modesFor, modeWord, pathOf, statusOf } from "../../lib/apps";
import { appRefusal } from "../../lib/catalog";
import { mayWorkOn } from "../../lib/computers";
import { isAddress, isFromHome, useHere } from "../../lib/router";
import { few, sentence } from "../../lib/words";
import { AppJobs } from "../jobs/AppJobs";
import { KindPicture } from "../house/Pictures";
import { KeptCopies } from "./KeptCopies";
import { ResetData } from "./ResetData";
import { Act, Chooser, Go, Option, Press, Segments } from "../pieces/controls";
import { Back, Facts, Note, Title, Words } from "../pieces/words";

const names = (links: AppDetail["neededBy"]): string => few(links.map((link) => link.name));

/** The same screen for every app, filled from its own record. */
export function InsideApp({ app, detail }: { app: App; detail: AppDetail }) {
  const { data: overview } = useOverview();
  const { from } = useHere();
  const { ask, mayChange, wished, working } = useChange();
  const { opening, open, desktop } = useOpenApp();
  const { sharing, openShared } = useOpenShared();
  // Nothing can be opened on a computer that sleeps.
  const asleep = usePast() !== undefined;
  const { target } = useApi();
  const elsewhere = useCards().some((card) => card.target !== target && mayWorkOn(card)) && mayChange && !asleep;
  const sharedWorkspace = detail.canOpenSharedDataset && target !== LOCAL && !asleep && mayChange && canOpen(app) && app.state === AppState.ON;
  const sharedHint = useId();
  const connectedName = overview?.computer?.name || t("open.sharedComputer");
  const hasRoom = overview?.rooms.some((room) => room.id === app.id) ?? false;
  useScene(hasRoom ? { view: { at: "room", id: app.id }, spot: [app.id] } : {});

  const { name } = app;
  const provenance = usePackageProvenance(app.id, app.origin === Origin.PACKAGE);
  const came = provenance.data;
  const kindWord = came?.kind === PackageSourceKind.LOCAL_FILE ? t("source.kindLocal") : came?.kind === PackageSourceKind.HTTPS_LINK ? t("source.kindLink") : came?.kind === PackageSourceKind.OFFICIAL ? t("source.kindOfficial") : "";
  const busy = working(app.id);
  const mode = wished(app.id) ?? app.mode;
  const away = app.shelf === Shelf.PUT_AWAY;
  const need = overview?.attention.find((one) => one.appIds.includes(app.id));
  const modes = modesFor(app);
  const refused = appRefusal(app);
  const suggested = modes.some(({ mode }) => mode === detail.suggestedMode) && detail.suggestedMode !== mode && !app.lock && !away ? detail.suggestedMode : undefined;
  const setMode = (next: Mode): void => {
    void ask([wish.mode(app.id, next)], t(next === Mode.ALWAYS_ON ? "done.alwaysOn" : next === Mode.PUT_AWAY ? "done.putAway" : "done.whenNeeded", { name }));
  };

  return (
    <>
      {isFromHome(from) ? <Back to="/">{t("nav.home")}</Back> : <Back to="/apps">{t("nav.apps")}</Back>}
      <Title sub={sentence(app.line)}>{name}</Title>
      {app.lock ? <Note icon="lock">{t("app.locked", { mode: modeWord(app.mode), reason: sentence(app.lock.reason) })}</Note> : !modes.length ? null : (
        <Segments label={t("mode.question", { name })} value={mode} disabled={busy || !mayChange} options={modes.map((one) => ({ id: one.mode, name: modeWord(one.mode) }))} onChange={setMode} />
      )}
      {app.trouble || refused ? <Note tone="bad" icon="mind">{sentence(app.trouble || refused)}</Note> : null}
      <Facts
        facts={[
          [t("app.now"), busy ? t("state.working") : away ? t("mode.putAway") : asleep ? t("state.withComputer") : statusOf(app)],
          (!app.eligibility || detail.usesApps.length > 0 || detail.usesParts.length > 0) && [t("app.uses"), names([...detail.usesParts, ...detail.usesApps]) || t("app.usesNothing")],
          detail.neededBy.length > 0 && [t("app.neededBy"), names(detail.neededBy)],
        ]}
      />
      <Offers app={app} suggested={suggested} because={detail.suggestionReason} need={need?.id} onMode={setMode} />
      {app.eligibility && canOpen(app) && !desktop ? <Note icon="mind">{t("open.desktop")}</Note> : null}
      {away || asleep || app.eligibility ? null : <AppJobs app={app} />}
      <div className="acts">
        {away && modes.some(({ mode }) => mode === Mode.WHEN_NEEDED) ? <Act look="main" disabled={busy || !mayChange} onPress={() => { setMode(Mode.WHEN_NEEDED); }}>{t("act.bringBack")}</Act>
          : canOpen(app) && (!app.eligibility || desktop) && !asleep && !away ? <Act look="main" disabled={opening} onPress={() => { void open(app); }}>{opening ? t("open.waking") : t("act.open")}</Act> : null}
        {sharedWorkspace ? <Press look="plain" disabled={sharing} aria-describedby={sharedHint} onClick={() => { void openShared(app); }}>{sharing ? t("open.sharedOpening") : t("open.sharedOpen")}</Press> : null}
        {away || asleep || app.state === AppState.ASLEEP || app.eligibility?.canRestart === false ? null : <Act disabled={busy} onPress={() => { void ask([wish.restart(app.id)], t("done.restarted", { name })); }}>{t("act.restart")}</Act>}
      </div>
      {sharedWorkspace ? <p id={sharedHint} className="fine">{t("open.sharedGuidance", { name: connectedName })}</p> : null}
      <details className="more">
        <summary>{t("app.moreAbout", { name })}</summary>
        {detail.description && detail.description !== app.line ? <p className="fine">{sentence(detail.description)}</p> : null}
        <Facts
          facts={[
            cameFrom(app) && [t("app.from"), cameFrom(app)],
            detail.publisher && [t("app.madeBy"), detail.publisher],
            detail.version && [t("app.version"), detail.version],
            detail.platforms.length > 0 && [t("app.runsOn"), few(detail.platforms)],
            detail.keys.length > 0 && [t("app.keys"), few(detail.keys)],
            came?.publisher && [t("source.publisher"), came.publisher],
            Boolean(came?.kind) && [t("source.kind"), kindWord],
            came?.fingerprint && [t("source.fingerprint"), <code key="fingerprint">{came.fingerprint}</code>],
            came?.releaseId && [t("source.release"), came.releaseId],
          ]}
        />
        {detail.warnings.map((warning) => <p key={warning} className="fine">{sentence(warning)}</p>)}
        <div className="acts">
          {app.room && !away ? <AnotherRoom app={app} /> : null}
          {!app.lock && !away && elsewhere ? <Go to={`${pathOf(app.id)}/move`} className="chiplink">{t("move.act")}</Go> : null}
          {isAddress(detail.logsUrl) ? <a className="chiplink" href={detail.logsUrl} target="_blank" rel="noreferrer">{t("app.logs")}</a> : null}
          {app.origin === Origin.PACKAGE && (!app.eligibility || app.eligibility.canGoBack) ? <Act disabled={busy} onPress={() => { void ask([wish.goBack(app.id)], t("done.wentBack", { name })); }}>{t("act.goBack")}</Act> : null}
          {app.lock || away ? null : <ResetData app={app} disabled={busy} />}
          {app.lock ? null : <Act look="quiet" disabled={busy} onPress={() => { void ask([wish.remove(app.id)], t("done.removed", { name })); }}>{t("act.remove")}</Act>}
        </div>
      </details>
      <KeptCopies detail={detail} />
    </>
  );
}

/** What could be done about this app right now, best first. */
function Offers({ app, suggested, because, need, onMode }: { app: App; suggested?: Mode; because: string; need?: string; onMode: (mode: Mode) => void }) {
  const { ask, mayChange, busy } = useChange();
  const { name } = app;
  const update = app.update === UpdateState.AVAILABLE;
  const changed = app.update === UpdateState.CHANGED_HERE;
  if (!need && !update && !changed && suggested === undefined) return null;
  return (
    <div className="list">
      {need ? <Go to={`/needs/${encodeURIComponent(need)}`} className="row"><Words name={t("app.whatHappened")} /><span className="side">{t("act.see")}</span></Go> : null}
      {update ? (
        <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask([wish.update(app.id)], t("done.updated", { name })); }}>
          <Words name={t("app.newVersion")} note={t("app.newVersionNote")} /><span className="side">{t("act.update")}</span>
        </button>
      ) : null}
      {changed ? <Go to={`${pathOf(app.id)}/update`} className="row"><Words name={t("app.newVersion")} note={t("updates.changedHere")} /><span className="side">{t("act.choose")}</span></Go> : null}
      {suggested === undefined ? null : (
        <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { onMode(suggested); }}>
          <Words name={t("app.suggest", { mode: modeWord(suggested) })} note={sentence(because)} />
        </button>
      )}
    </div>
  );
}

/** Rooms that fit this app, drawn as they would look. */
function AnotherRoom({ app }: { app: App }) {
  const { ask, mayChange, busy } = useChange();
  const { house } = usePicture();
  const { data: here } = useAppsHere();
  const { kind = "", alternatives = [], chosenHere = false } = app.room ?? {};
  const label = (id: string): string => here?.kinds.find((one) => one.id === id)?.label ?? house?.kinds.find((one) => one.id === id)?.name ?? id;
  const move = (next: string): void => { void ask([wish.room(app.id, next)], t("done.newRoom", { name: app.name })); };
  if (!alternatives.length && !chosenHere) return null;
  return (
    <Chooser question={t("app.whichRoom")} className="slot row-slot" disabled={!mayChange || busy} label={<span>{t("act.anotherRoom")}</span>}>
      <div className="rooms">
        {[...new Set([kind, ...alternatives])].map((id) => (
          <Option key={id} className="" chosen={id === kind} onChoose={() => { if (id !== kind) move(id); }}><KindPicture app={app} kind={id} /><span>{label(id)}</span></Option>
        ))}
      </div>
      {chosenHere ? <Option chosen={false} onChoose={() => { move(""); }}><Words name={t("app.firstRoom")} note={t("app.firstRoomNote")} /></Option> : null}
    </Chooser>
  );
}
