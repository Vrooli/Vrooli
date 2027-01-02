import { type AppDetail, type KeptData, KeptWhy } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { wish } from "../../api/wishes";
import { t } from "../../i18n";
import { useChange } from "../../hooks/useChange";
import { useCopy } from "../../hooks/useCopy";
import { isHere } from "../../lib/apps";
import { plainMomentOf, size } from "../../lib/words";
import { Act, Press } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Note, Words } from "../pieces/words";

const whenKept = ({ keptAt }: KeptData): string => (keptAt ? t("kept.from", { moment: plainMomentOf(keptAt, undefined, true) }) : t("made.older"));

/** Why it was kept. Nothing when the library does not say, or says something we do not know. */
function whyKept({ why }: KeptData): string {
  switch (why) {
    case KeptWhy.TRIED: return t("kept.tried");
    case KeptWhy.CUT_OFF: return t("kept.cutOff");
    case KeptWhy.MADE_MEANWHILE: return t("kept.madeMeanwhile");
    case KeptWhy.REPLACED: return t("kept.replaced");
    case KeptWhy.BEFORE_ARRIVAL: return t("kept.beforeArrival");
    case KeptWhy.RESET: return t("kept.reset");
    default: return "";
  }
}

/** Older copies of what a person made with an app, also after the app itself is gone. One goes at a time, by its date. */
export function KeptCopies({ detail: { app, keptData, retainedBytes }, open, showCurrent = true }: { detail: AppDetail; open?: boolean; showCurrent?: boolean }) {
  const { ask, busy, mayChange } = useChange();
  const copy = useCopy();
  if (!app) return null;
  const current = showCurrent && retainedBytes !== undefined ? <Note icon="mind">{t("kept.current", { name: app.name, size: size(retainedBytes) })}</Note> : null;
  if (!keptData.length) return current;
  const bytes = keptData.reduce((sum, one) => sum + one.bytes, 0n);
  return (
    <>{current}<details className="more" open={open}>
      <summary>{t("kept.title", { count: keptData.length, name: app.name, size: size(bytes) })}</summary>
      <Dozen name={`copies ${app.id}`} className="list tight" items={keptData} render={(one) => {
        const from = whenKept(one);
        return (
          <li key={one.id} className="arow">
            <Words name={from} note={[size(one.bytes), whyKept(one)].filter(Boolean).join(". ")} />
            {isHere(app) && mayChange ? <Act small disabled={busy} aria-label={t("kept.putBackNamed", { from })} onPress={() => { void ask([wish.goBack(app.id, one.id)], t("kept.putBackDone")); }}>{t("kept.putBack")}</Act> : null}
            <Act small disabled={busy} aria-label={t("kept.deleteNamed", { from, size: size(one.bytes) })} onPress={() => { void ask([wish.deleteCopy(app.id, one.id)], t("kept.deleted")); }}>{t("kept.delete")}</Act>
            {one.folder ? <div className="folder"><code>{one.folder}</code><Press small look="quiet" aria-label={t("kept.copyFolderNamed", { from })} onClick={() => { void copy(one.folder); }}>{t("kept.copyFolder")}</Press></div> : null}
          </li>
        );
      }} />
    </details></>
  );
}
