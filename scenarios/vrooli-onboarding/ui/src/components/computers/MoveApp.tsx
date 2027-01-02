import type { Step } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useEffect, useRef, useState } from "react";
import { useApi } from "../../api/context";
import { useCards, useComputerWork, useMove, usePlanMove } from "../../hooks/useComputers";
import { useApp } from "../../hooks/useLibrary";
import { usePicture, useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { pathOf } from "../../lib/apps";
import { mayWorkOn } from "../../lib/computers";
import type { SubjectProgress } from "../../lib/plan";
import { go, useHere } from "../../lib/router";
import { few, phrases, sentence } from "../../lib/words";
import { Steps } from "../change/Steps";
import { Act, Go, Slot } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";
import { isRecord } from "../../lib/values";

/** What the page of the move needs to name it. */
interface Moving {
  appId: string;
  app: string;
  to: string;
  computer: string;
}

const isMove = (data: unknown): data is Moving =>
  isRecord(data) && typeof data.appId === "string" && typeof data.app === "string" && typeof data.to === "string" && typeof data.computer === "string";

/** An app goes to another computer. The old one stays until the new one has answered. */
export function MoveApp({ appId }: { appId: string }) {
  const { target } = useApi();
  const { data } = useApp(appId);
  const places = useCards().filter((card) => card.target !== target && mayWorkOn(card));
  const [chosen, setChosen] = useState("");
  const to = places.find((card) => card.target === chosen) ?? places[0];
  const name = data?.detail?.app?.name ?? "";
  const query = usePlanMove(appId, target, to?.target ?? "");
  const { off, during } = useComputerWork();
  // The same press twice is one move.
  const key = useRef<string>();
  useScene({ view: { at: "street" } });
  if (!to) return <><Back to={pathOf(appId)}>{name || t("act.back")}</Back><Title sub={t("move.nowhereHint")}>{t("move.nowhere")}</Title></>;
  const plan = query.data;
  return (
    <>
      <Back to={pathOf(appId)}>{name || t("act.back")}</Back>
      <Title long>{t("move.title", { name })}{" "}<span className="keep"><Slot question={t("move.where")} value={to.target} options={places.map((card) => ({ id: card.target, name: card.name }))} onChoose={(next) => { key.current = undefined; setChosen(next); }} />.</span></Title>
      <Loaded query={query} inside>
        {({ goesAlong, missingThere, keysAlong, blockers, warnings }) => (
          <>
            {blockers.map((line) => <Note key={line} tone="bad" icon="mind">{sentence(line)}</Note>)}
            {warnings.map((line) => <Note key={line} icon="mind">{sentence(line)}</Note>)}
            <Facts facts={[goesAlong.length > 0 && [t("move.along"), phrases(goesAlong)], [t("move.missing"), few(missingThere) || t("move.nothing")], keysAlong.length > 0 && [t("nav.keys"), t("move.keysAlong", { count: keysAlong.length, names: phrases(keysAlong) })], [t("move.until"), t("move.stays")]]} />
          </>
        )}
      </Loaded>
      <div className="acts">
        <Act look="main" disabled={off || !plan || plan.blockers.length > 0} onPress={() => {
          if (!plan) return;
          void during((api) => api.startMove(plan, key.current ??= crypto.randomUUID())).then((moveId) => {
            key.current = undefined;
            if (moveId) go(`/moves/${encodeURIComponent(moveId)}`, { data: { appId, app: name, to: to.target, computer: to.name } satisfies Moving });
            else void query.refetch();
          });
        }}>{t("move.yes")}</Act>
        <Go to={pathOf(appId)} className="textbutton">{t("act.notNow")}</Go>
      </div>
    </>
  );
}

/** One app moves, so here each step is a row. Why one failed is said above them all. */
const rowOf = ({ change, state }: Step): SubjectProgress => ({ id: change?.id ?? "", name: sentence(change?.sentence ?? ""), state, kinds: [] });

/** The room flies over once, and the words say how far the app itself is. */
export function MoveScreen({ id }: { id: string }) {
  const { data } = useHere();
  const moving = isMove(data) ? data : undefined;
  const { world } = usePicture();
  const query = useMove(id);
  const flown = useRef(false);
  useScene({ view: { at: "street" } });
  const arrived = query.data?.finished === true && !query.data.wentBack;
  useEffect(() => {
    if (!world || !moving || !arrived || flown.current) return;
    flown.current = true;
    void world.send(moving.appId, moving.to).catch(() => undefined);
  }, [world, moving, arrived]);
  const names = { name: moving?.app ?? t("move.theApp"), computer: moving?.computer ?? t("move.there") };
  return (
    <Loaded query={query}>
      {({ steps, finished, wentBack, sentence: said }) => (
        <>
          <Title sub={said && (finished || wentBack) ? sentence(said) : t("change.canClose")}>{t(finished ? (wentBack ? "move.wentBack" : "move.moved") : wentBack ? "move.goingBack" : "move.moving", names)}</Title>
          <Steps rows={steps.map(rowOf)} done={t("move.stepDone")} />
          <div className="acts">
            {arrived && moving ? <Go to={pathOf(moving.appId)} target={moving.to} className="mainlink">{t("move.see", names)}</Go> : null}
            {finished ? <Go to="/" className="textbutton">{t("needs.home")}</Go> : null}
          </div>
        </>
      )}
    </Loaded>
  );
}
