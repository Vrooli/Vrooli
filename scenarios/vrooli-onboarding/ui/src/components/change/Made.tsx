import type { Change, Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { t } from "../../i18n";
import { momentOf, size } from "../../lib/words";
import { Slot } from "../pieces/controls";
import { Words } from "../pieces/words";

const NOW = "";

interface MadeProps {
  change: Change;
  /** The wish that caused the change. Only some can take another copy. */
  asked?: Wish;
  onWish: (wish: Wish) => void;
}

/** Which kept copy to go on with, when there is more than one way. What happens to the data is a sentence of the change itself. */
export function Made({ change: { subjectName: name, data, keptReleases }, asked, onWish }: MadeProps) {
  const wanted = asked?.wish;
  const back = wanted?.case === "goBack" ? wanted.value : undefined;
  const copies = data?.copies ?? [];
  const takesCopy = wanted?.case === "goBack" || (wanted?.case === "removeApp" && !wanted.value.deleteData && !wanted.value.deleteCopy) ? wanted : undefined;
  const chooseCopy = (dataCopy: string): void => {
    if (!asked || !takesCopy) return;
    onWish({ ...asked, wish: takesCopy.case === "goBack" ? { case: "goBack", value: { ...takesCopy.value, dataCopy } } : { case: "removeApp", value: { ...takesCopy.value, dataCopy } } });
  };
  return (
    <>
      {asked && back && keptReleases.length ? (
        <div className="row">
          <Words name={t("made.which", { name })} />
          <Slot row question={t("made.which", { name })} value={back.release} options={[{ id: NOW, name: t("made.before") }, ...keptReleases.map((one) => ({ id: one.release, name: t("made.yours", { version: one.version }), hint: [one.keptAt && momentOf(one.keptAt, undefined, true), t("made.files", { count: one.changedFiles })].filter(Boolean).join(", ") }))]} onChoose={(release) => { onWish({ ...asked, wish: { case: "goBack", value: { ...back, release } } }); }} />
        </div>
      ) : null}
      {takesCopy && copies.length ? (
        <div className="row">
          <Words name={t("made.with", { name })} />
          <Slot row question={t("made.whichData", { name })} value={takesCopy.value.dataCopy} options={[{ id: NOW, name: t("made.now") }, ...copies.map((one) => ({ id: one.id, name: one.keptAt ? t("made.from", { moment: momentOf(one.keptAt, undefined, true) }) : t("made.older"), hint: size(one.bytes) }))]} onChoose={chooseCopy} />
        </div>
      ) : null}
    </>
  );
}
