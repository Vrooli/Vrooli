import { Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useState } from "react";
import { useCards, useComputerWork, useKnocks } from "../../hooks/useComputers";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isHereCard, LEVELS } from "../../lib/computers";
import { go } from "../../lib/router";
import { Go, Press, Segments } from "../pieces/controls";
import { Back, Loaded, Title } from "../pieces/words";

/** The same three words on both screens. A person compares them, and nobody types a code. */
export const ThreeWords = ({ words }: { words: string[] }) => <ul className="threewords">{words.map((word) => <li key={word}>{word}</li>)}</ul>;

/** Your yes to a computer that wants to join. It is the only one: from then on everything there can be done from here, unless you set a limit. */
export function KnockScreen({ id }: { id: string }) {
  const [level, setLevel] = useState<Level>(Level.ANYTHING);
  const { off, during } = useComputerWork();
  const say = useNotice();
  const me = useCards().find(isHereCard)?.name ?? t("fit.thisComputer");
  useScene({ view: { at: "street" } });
  const answer = (name: string, yes: boolean): void => {
    void during(async (api) => {
      await api.answer(id, yes, yes ? level : undefined);
      say({ text: t(yes ? "knock.joined" : "knock.refused", { name }) });
      go("/computers");
    });
  };
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Loaded query={useKnocks()}>
        {(knocks) => {
          const knock = knocks.find((one) => one.id === id);
          if (!knock) return <><Title sub={t("knock.goneHint")}>{t("knock.gone")}</Title><div className="acts"><Go to="/computers" className="mainlink">{t("computers.see")}</Go></div></>;
          return (
            <>
              <Title sub={t("knock.compare")}>{t("knock.title", { name: knock.name })}.</Title>
              <ThreeWords words={knock.words} />
              <h2>{t("knock.may", { name: me })}</h2>
              <Segments label={t("knock.may", { name: me })} value={level} disabled={off} options={LEVELS.map((one) => ({ id: one.level, name: t(one.name) }))} onChange={setLevel} />
              <p className="fine">{t(`knock.level${level}`, { name: knock.name, me })}</p>
              <div className="acts">
                <Press look="main" disabled={off} onClick={() => { answer(knock.name, true); }}>{t("knock.yes")}</Press>
                <Press look="quiet" disabled={off} onClick={() => { answer(knock.name, false); }}>{t("knock.no")}</Press>
              </div>
            </>
          );
        }}
      </Loaded>
    </>
  );
}
