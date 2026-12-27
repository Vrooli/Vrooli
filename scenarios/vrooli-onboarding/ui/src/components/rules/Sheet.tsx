import type { MakeRecoverySheetResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { Fragment, useState } from "react";
import { useApi } from "../../api/context";
import { refusal } from "../../hooks/useChange";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { useRefresh } from "../../hooks/useLibrary";
import { useRecovery } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { lockWords } from "../../lib/lockWords";
import { saveFile } from "../../lib/saveFile";
import { dateOf } from "../../lib/words";
import { Act } from "../pieces/controls";
import { Back, Facts, Note, Title } from "../pieces/words";

/**
 * The recovery sheet: words and a locked file. The words are made in this
 * window and never come back to it. Nothing keeps them, so leaving the page
 * loses them.
 */
export function Sheet() {
  useScene({ view: { at: "cellar", whole: true } });
  const { setup } = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  // Held here and nowhere else: not in the answers that are kept for later.
  const [sheet, setSheet] = useState<{ words: string; answer: MakeRecoverySheetResponse }>();
  const [busy, setBusy] = useState(false);
  const make = async () => {
    setBusy(true);
    try {
      const words = lockWords();
      setSheet({ words, answer: await setup.makeSheet(words) });
      await refresh();
    } catch (error) {
      say(refusal(error));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <Back to="/rules/recovery">{t("title.recovery")}</Back>
      {sheet ? <Made words={sheet.words} sheet={sheet.answer} /> : (
        <>
          <Title sub={t("sheet.hint")}>{t("sheet.title")}</Title>
          <p className="fine">{t("sheet.two")}</p>
          <div className="acts"><Act look="main" disabled={busy} onPress={() => { void make(); }}>{t(busy ? "sheet.making" : "sheet.make")}</Act></div>
        </>
      )}
    </>
  );
}

function Made({ words, sheet: { file, fileName, keyCount, madeAt, computer } }: { words: string; sheet: MakeRecoverySheetResponse }) {
  const { data: recovery } = useRecovery();
  const name = computer?.name ?? "";
  return (
    <>
      <Title>{t("sheet.title")}</Title>
      <Note icon="mind">{t("sheet.once")}</Note>
      <section className="paper" aria-label={t("sheet.of", { name })}>
        <h2>{t("sheet.of", { name })}</h2>
        {madeAt ? <p className="fine">{t("sheet.made", { date: dateOf(madeAt) })}</p> : null}
        <p className="fine">{t("sheet.words")}</p>
        <p className="secret">{words}</p>
        <Facts facts={[[t("sheet.file"), `${fileName}, ${t("sheet.holds", { count: keyCount })}`], recovery?.destination && [t("sheet.copies"), recovery.destination]]} />
        <p className="fine">{t("sheet.how")}</p>
        <p className="secret command">{t("sheet.command", { file: fileName }).split(" ").map((part, at) => <Fragment key={at}>{at ? " " : null}<span>{part}</span></Fragment>)}</p>
        <p className="fine">{t("sheet.after")}</p>
      </section>
      <div className="acts stick">
        <Act look="main" onPress={() => { saveFile(fileName, new Uint8Array(file), "application/octet-stream"); }}>{t("sheet.save")}</Act>
        <Act look="plain" onPress={() => { window.print(); }}>{t("sheet.print")}</Act>
      </div>
      <p className="fine">{t("sheet.again")}</p>
    </>
  );
}
