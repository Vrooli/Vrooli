import { type BringApp, BringState, type ComputerCard, type GetBringResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useRef, useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { refusal } from "../../hooks/useChange";
import { useBring, useCards, useComputers, useComputerWork, usePlanBring } from "../../hooks/useComputers";
import { useKept } from "../../hooks/useKept";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isHereCard, mayWorkOn } from "../../lib/computers";
import { lockWords } from "../../lib/lockWords";
import { go } from "../../lib/router";
import { few, sentence, size } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Facts, Loaded, Note, Title, Words } from "../pieces/words";
import { BackupRecovery } from "./BackupRecovery";

const fromPath = (target: string) => `/computers/bring/${encodeURIComponent(target)}`;
const oldOnes = (cards: ComputerCard[]) => cards.filter((card) => !isHereCard(card) && mayWorkOn(card));

/** A new computer takes over from an old one. While a house comes, this follows it. */
export function Bring() {
  useScene({ view: { at: "street" } });
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Loaded query={useBring()}>
        {(house) => (house.bringId && !house.finished ? <Coming house={house} /> : <><Choose />{house.bringId ? <Coming house={house} /> : null}</>)}
      </Loaded>
    </>
  );
}

function Choose() {
  const [backup, setBackup] = useKept("bring backup", false);
  return (
    <>
      <Title sub={backup ? undefined : t("bring.hint")}>{t("bring.title")}</Title>
      <div className="rows">
        <button type="button" className="row" aria-expanded={backup} onClick={() => { setBackup(!backup); }}>
          <Words name={t("backup.title")} note={t("backup.purpose")} />
          <i className="chevron" aria-hidden="true" />
        </button>
      </div>
      {backup ? <BackupRecovery /> : <OtherComputers />}
    </>
  );
}

function OtherComputers() {
  const query = useComputers();
  return (
    <Loaded query={query} inside>
      {({ computers }) => {
        const places = oldOnes(computers);
        if (places.length === 0) {
          return (
            <>
              <Note icon="mind">{`${t("bring.none")} ${t("bring.noneHint")}`}</Note>
              <div className="acts"><Go to="/computers/new" target={LOCAL} className="mainlink">{t("computers.add")}</Go></div>
            </>
          );
        }
        return (
          <Dozen name="bring from" className="list" items={places} render={(card) => (
            <li key={card.target}>
              <Go to={fromPath(card.target)} target={LOCAL} className="row">
                <Words name={card.name || card.target} note={[t("bring.onNetwork"), card.appCount === undefined ? "" : t("computers.apps", { count: card.appCount })].filter(Boolean).join(" ")} />
                <span className="side">{t("act.look")}</span>
              </Go>
            </li>
          )} />
        );
      }}
    </Loaded>
  );
}

/** What would come from one computer, and the yes to it. */
export function BringFrom({ from }: { from: string }) {
  useScene({ view: { at: "street" } });
  const name = useCards().find((card) => card.target === from)?.name;
  const query = usePlanBring(from);
  const { off, during } = useComputerWork();
  // The same press twice brings one house.
  const key = useRef<string>();
  const { computers } = useApi();
  // Why the old computer gave no keys. The person tries again, or goes without them.
  const [noKeys, setNoKeys] = useState("");
  const [asking, setAsking] = useState(false);
  const plan = query.data;
  const comes = plan?.apps.filter((app) => app.state !== BringState.STAYS) ?? [];
  const total = comes.every((app) => app.keptBytes !== undefined) ? comes.reduce((sum, app) => sum + (app.keptBytes ?? 0n), 0n) : undefined;
  // Keys first, inside this one press: the words are made here, the old computer
  // locks its keys with them, and both go to this computer with the yes.
  const bring = async (withKeys: boolean) => {
    if (!plan) return;
    setAsking(true);
    setNoKeys("");
    let keys: { keysFile: Uint8Array; words: string } | undefined;
    if (withKeys && plan.keyAddresses.length > 0) {
      try {
        const words = lockWords();
        keys = { words, keysFile: await computers.packKeys(from, plan.keyAddresses, words) };
      } catch (error) {
        setNoKeys(refusal(error).text);
        setAsking(false);
        return;
      }
    }
    const bringId = await during((api) => api.startBring(plan, key.current ??= crypto.randomUUID(), keys));
    setAsking(false);
    if (bringId) {
      key.current = undefined;
      go("/computers/bring", { target: LOCAL });
    } else void query.refetch();
  };
  const blocked = off || asking || !plan || plan.blockers.length > 0 || comes.length === 0;
  return (
    <>
      <Back to="/computers/bring">{t("title.bring")}</Back>
      <Title long>{t("bring.from", { name: plan?.fromName || name || t("move.there") })}</Title>
      <Loaded query={query} inside>
        {({ apps, blockers, keysAlong, keysHere, missingKeys }) => {
          const stays = apps.filter((app) => app.state === BringState.STAYS);
          if (blockers.length) return blockers.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>);
          return (
            <>
              <Fold name="bring comes" title={comes.length ? t("bring.comes", { count: comes.length }) : t("bring.comesNone")} reveal={comes.length > 0 && comes.length <= 6}>{() => <Dozen name="bring comes" className="list tight" items={comes} render={(app) => <AppRow key={app.appId} app={app} />} />}</Fold>
              {stays.length ? <Fold name="bring stays" title={t("bring.stays", { count: stays.length })}>{() => <Dozen name="bring stays" className="list tight" items={stays} render={(app) => <AppRow key={app.appId} app={app} />} />}</Fold> : null}
              {total ? <Facts facts={[[t("bring.size"), size(total)]]} /> : null}
              <Keys alongLabel={t("bring.keysAlong")} along={keysAlong} here={keysHere} missing={missingKeys} />
              <p className="fine">{t("bring.pause")}</p>
            </>
          );
        }}
      </Loaded>
      {noKeys ? <Note tone="bad" icon="mind">{`${sentence(noKeys)} ${t("bring.noKeys")}`}</Note> : null}
      <div className="acts">
        <Act look="main" disabled={blocked} onPress={() => { void bring(true); }}>{t(noKeys ? "bring.again" : "bring.yes")}</Act>
        {noKeys ? <Act look="plain" disabled={blocked} onPress={() => { void bring(false); }}>{t("bring.without")}</Act> : null}
        <Go to="/computers/bring" target={LOCAL} className="textbutton">{t("act.notNow")}</Go>
      </div>
    </>
  );
}

const stateWords = { [BringState.WAITING]: "bring.waiting", [BringState.COMING]: "bring.onWay", [BringState.ARRIVED]: "bring.here" } as const;

function AppRow({ app: { name, state, why, keptBytes }, progress }: { app: BringApp; progress?: boolean }) {
  const word = state === BringState.STAYS || state === BringState.UNSPECIFIED ? "" : t(stateWords[state]);
  return (
    <li className="row">
      <i className="dot" data-state={state === BringState.ARRIVED ? "on" : state === BringState.COMING ? "starting" : "asleep"} aria-hidden="true" />
      <Words name={name} note={why ? sentence(why) : undefined} />
      {progress && word ? <span className="side">{word}</span> : null}
      {!progress && keptBytes !== undefined ? <span className="side">{size(keptBytes)}</span> : null}
    </li>
  );
}

/** The keys of what comes: those that travel locked, those here already, and those to give. */
const Keys = ({ alongLabel, along, here, missing }: { alongLabel: string; along: string[]; here: string[]; missing: string[] }) => (
  <Facts facts={[along.length > 0 && [alongLabel, few(along)], here.length > 0 && [t("bring.keysHere"), few(here)], missing.length > 0 && [t("bring.keys"), few(missing)]]} />
);

/** App after app arrives. Stopping lets the one under way finish. */
function Coming({ house: { bringId, fromName, apps, finished, stopped, waiting, keysAlong, keysHere, missingKeys } }: { house: GetBringResponse }) {
  const { off, during } = useComputerWork();
  const names = { name: fromName };
  const coming = apps.filter((app) => app.state !== BringState.STAYS);
  const arrived = apps.filter((app) => app.state === BringState.ARRIVED).length;
  const stays = apps.filter((app) => app.state === BringState.STAYS);
  const under = apps.find((app) => app.state === BringState.COMING);
  const title = finished ? t("bring.arrived", names) : stopped && !under ? t("bring.stopped") : t("bring.coming", names);
  const count = t("bring.count", { arrived, count: coming.length });
  // What is on its way first, then what waits, then what is here.
  const order = [BringState.COMING, BringState.WAITING, BringState.ARRIVED];
  const rows = [...coming].sort((a, b) => order.indexOf(a.state) - order.indexOf(b.state));
  return (
    <>
      {finished ? <h2>{title}</h2> : <Title sub={stopped && !under ? t("bring.stoppedHint", names) : count}>{title}</Title>}
      {finished ? <p className="sub">{count}</p> : null}
      {waiting && !finished ? <Note icon="mind">{sentence(waiting)}</Note> : null}
      <Dozen name="bring rows" className="list" items={rows} render={(app) => <AppRow key={app.appId} app={app} progress />} />
      {stays.length ? <Fold name="bring stayed" title={t("bring.stays", { count: stays.length })}>{() => <Dozen name="bring stayed" className="list tight" items={stays} render={(app) => <AppRow key={app.appId} app={app} />} />}</Fold> : null}
      <Keys alongLabel={t("bring.keysCame")} along={keysAlong} here={keysHere} missing={missingKeys} />
      {stopped && !finished && keysAlong.length > 0 ? <p className="fine">{t("bring.keysStay")}</p> : null}
      {finished ? null : (
        <div className="acts">
          <Act look={stopped ? "main" : "plain"} disabled={off} onPress={() => { void during((api) => api.holdBring(bringId, !stopped)); }}>{t(stopped ? "bring.goOn" : "bring.stop")}</Act>
        </div>
      )}
    </>
  );
}
