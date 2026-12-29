import { AskState, type JoinUse, Level, type Nearby } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useState } from "react";
import { useAsked, useComputers, useComputerWork, useNearby } from "../../hooks/useComputers";
import { useScene } from "../../hooks/usePicture";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { levelWord, USES } from "../../lib/computers";
import { go, useHere } from "../../lib/router";
import { ShapePicture } from "../house/Pictures";
import { Go, Slot } from "../pieces/controls";
import { Back, Loaded, Note, Title, Words } from "../pieces/words";
import { ThreeWords } from "./Knock";
import { isRecord, isStrings } from "../../lib/values";

/** What the page with the words needs. They are said once, and survive a reload. */
interface Asked {
  words: string[];
  name: string;
  use: JoinUse;
}

const isJoinRequest = (data: unknown): data is Asked =>
  isRecord(data) && isStrings(data.words) && typeof data.name === "string" && USES.some(({ use }) => use === data.use);

/** This computer joins another one. The only time that the kind of computer is a question. */
export function Join() {
  const { data: local } = useComputers();
  const nearby = useNearby();
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      {local && (!local.canDiscover || local.unavailable)
        ? <Title sub={local.unavailable || t("join.invitationHint")}>{t("join.invitation")}</Title>
        : <Loaded query={nearby}>{(found) => (found[0] ? <Uses nearby={found} first={found[0]} /> : <Title sub={t("join.noneHint")}>{t("join.none")}</Title>)}</Loaded>}
    </>
  );
}

function Uses({ nearby, first }: { nearby: Nearby[]; first: Nearby }) {
  const [id, setId] = useState(first.id);
  const [use, setUse] = useState<(typeof USES)[number]>();
  const { off, during } = useComputerWork();
  const { shown } = useWorld();
  const { name } = nearby.find((one) => one.id === id) ?? first;
  useScene({ house: { shape: use?.shape ?? "door", rooms: [] }, closed: true });
  const ask = (chosen: JoinUse): void => {
    void during((api) => api.askToJoin(id, chosen)).then((asked) => {
      if (asked) go(`/computers/join/${encodeURIComponent(asked.askId)}`, { data: { words: asked.words, name, use: chosen } satisfies Asked });
    });
  };
  return (
    <>
      <Title long={nearby.length > 1} sub={t("join.what")}>
        {nearby.length > 1 ? <><Slot question={t("join.which")} value={id} options={nearby.map((one) => ({ id: one.id, name: one.name }))} onChoose={setId} /> {t("join.isNearby")}</> : t("join.near", { name })}
      </Title>
      <p className="fine">{t("join.full", { name })}</p>
      <ul className="list">
        {USES.map((one) => (
          <li key={one.use}>
            <button type="button" className="row" disabled={off} onPointerEnter={() => { setUse(one); }} onFocus={() => { setUse(one); }} onClick={() => { ask(one.use); }}>
              <ShapePicture shape={one.shape} world={shown} /><Words name={t(one.name, { name })} note={t(one.note, { name })} />
            </button>
          </li>
        ))}
      </ul>
    </>
  );
}

/** Three words here, the same three there, and a yes at the other computer. */
export function JoinWords({ id }: { id: string }) {
  const { data } = useHere();
  const asked = isJoinRequest(data) ? data : undefined;
  const name = asked?.name ?? t("join.theOther");
  useScene({ house: { shape: USES.find((one) => one.use === asked?.use)?.shape ?? "door", rooms: [] }, closed: true });
  return (
    <>
      <Back to="/computers/join">{t("act.back")}</Back>
      <Loaded query={useAsked(id)}>
        {({ state, level }) => {
          if (state === AskState.YES) return <><Title sub={level === Level.ANYTHING ? t("join.fullNow", { name }) : t("join.mayNow", { name, level: levelWord(level) })}>{t("join.in")}</Title><div className="acts"><Go to="/computers" className="mainlink">{t("computers.see")}</Go></div></>;
          if (state !== AskState.WAITING) return <><Title>{t(state === AskState.NO ? "join.no" : "join.late", { name })}</Title><div className="acts"><Go to="/computers/join" className="mainlink">{t("act.tryAgain")}</Go></div></>;
          return <><Title sub={asked ? t("join.check") : undefined}>{t("join.sayYes", { name })}</Title>{asked ? <ThreeWords words={asked.words} /> : null}<Note>{t("join.waits")}</Note></>;
        }}
      </Loaded>
    </>
  );
}
