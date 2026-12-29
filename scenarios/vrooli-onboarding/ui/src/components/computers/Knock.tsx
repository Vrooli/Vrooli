import { timestampMs } from "@bufbuild/protobuf/wkt";
import { type Knock, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { Fragment, useState } from "react";
import { useCards, useComputerWork, useKnocks } from "../../hooks/useComputers";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isHereCard, LEVELS } from "../../lib/computers";
import { go } from "../../lib/router";
import { plainMomentOf } from "../../lib/words";
import { Go, Press, Segments } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";

/** The same three words on both screens. A person compares them, and nobody types a code. */
export const ThreeWords = ({ words }: { words: string[] }) => <ul className="threewords">{words.map((word, at) => <Fragment key={at}><li>{word}</li>{" "}</Fragment>)}</ul>;

export function KnockScreen({ id }: { id: string }) {
  useScene({ view: { at: "street" } });
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Loaded query={useKnocks()}>
        {(knocks) => {
          const knock = knocks.find((one) => one.id === id);
          if (!knock) return <><Title sub={t("knock.goneHint")}>{t("knock.gone")}</Title><div className="acts"><Go to="/computers" className="mainlink">{t("computers.see")}</Go></div></>;
          return <Decision key={knock.id} knock={knock} />;
        }}
      </Loaded>
    </>
  );
}

/** A broader choice belongs only to the request being reviewed. */
function Decision({ knock }: { knock: Knock }) {
  const [level, setLevel] = useState<Level>(Level.LOOK_ONLY);
  const { off, during } = useComputerWork();
  const say = useNotice();
  const me = useCards().find(isHereCard)?.name ?? t("fit.thisComputer");
  const { id, name, os, words, keyFingerprint, expiresAt } = knock;
  const wordsOk = id.trim() !== "" && words.length === 3 && words.every((word) => word.trim());
  const expired = Boolean(expiresAt && timestampMs(expiresAt) <= Date.now());
  const complete = wordsOk && !expired;
  const answer = (yes: boolean): void => {
    void during(async (api) => {
      await api.answer(id, yes, yes ? level : undefined);
      say({ text: t(yes ? "knock.joined" : "knock.refused", { name }) });
      go("/computers");
    });
  };
  return (
    <>
      <Title sub={t("knock.compare")}>{t("knock.title", { name })}.</Title>
      {wordsOk ? <ThreeWords words={words} /> : <Note tone="bad" icon="mind">{t("knock.missing")}</Note>}
      {expired ? <Note tone="bad" icon="mind">{t("knock.expired")}</Note> : expiresAt ? <p className="fine">{t("knock.until", { moment: plainMomentOf(expiresAt) })}</p> : null}
      <Facts facts={[
        [t("knock.request"), id],
        os && [t("knock.system"), os],
        keyFingerprint && [t("knock.fingerprint"), keyFingerprint],
      ]} />
      <h2>{t("knock.may", { name: me })}</h2>
      <Segments label={t("knock.may", { name: me })} value={level} disabled={off || !complete} options={LEVELS.map((one) => ({ id: one.level, name: t(one.name) }))} onChange={setLevel} />
      <p className="fine">{t(`knock.level${level}`, { name, me })}</p>
      {level !== Level.LOOK_ONLY ? <Note icon="mind">{t("knock.ceiling", { name })}</Note> : null}
      <div className="acts">
        <Press look="main" disabled={off || !complete} onClick={() => { answer(true); }}>{t("knock.yes")}</Press>
        <Press look="quiet" disabled={off} onClick={() => { answer(false); }}>{t("knock.no")}</Press>
      </div>
    </>
  );
}
