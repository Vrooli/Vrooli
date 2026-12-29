import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import type { GetRecoveryResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useKeys, useKeyStore } from "../../hooks/useKeys";
import { useScene } from "../../hooks/usePicture";
import { usePractice, useRecovery } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { atMoment, few, momentOf, sentence } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";
import { WorkBackup } from "./WorkBackup";

/** If this computer dies. It is never called safe before a practice has worked. */
export function Recovery() {
  useScene({ view: { at: "cellar", whole: true } });
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Loaded query={useRecovery()}>{(data) => <Verdict data={data} />}</Loaded>
    </>
  );
}

function Verdict({ data }: { data: GetRecoveryResponse }) {
  const { available, destination, lastCopyAt, practicedAt, practiceRunning, trouble, manageHref } = data;
  const { data: store } = useKeyStore();
  const practise = usePractice();
  const recovery = store?.recovery;
  // A sheet made here has its own record. A recovery file made by hand counts too.
  const made = recovery?.sheet ?? (recovery?.receiptExists ? recovery : undefined);
  // A practice recovers a single item. An old success cannot clear a newer
  // warning, and the latest successful backup might be for a different item.
  const verdict = () => {
    if (!available) return <Title sub={t("recovery.unknownHint")}>{t("recovery.unknown")}</Title>;
    if (practiceRunning) return <Title sub={t("recovery.practisingHint")}>{t("recovery.practising")}</Title>;
    if (!lastCopyAt) return <Title>{t("recovery.noCopy")}</Title>;
    if (trouble) return <Title>{t("recovery.attention")}</Title>;
    if (practicedAt) return <Title sub={t("recovery.provenHint", { moment: atMoment(practicedAt) })}>{t("recovery.proven")}</Title>;
    return <Title sub={t("recovery.unprovenHint")}>{t("recovery.unproven")}</Title>;
  };
  return (
    <>
      {verdict()}
      {trouble ? <Note tone="bad" icon="mind">{sentence(trouble)}</Note> : null}
      <Facts
        facts={[
          lastCopyAt && [t("recovery.lastCopy"), momentOf(lastCopyAt)],
          practicedAt && (trouble || practiceRunning || !lastCopyAt) && [t("recovery.lastGoodTest"), momentOf(practicedAt)],
          destination && [t("recovery.where"), destination],
        ]}
      />
      <div className="acts">
        {available && lastCopyAt && !practiceRunning ? <Act look={practicedAt ? "plain" : "main"} onPress={() => { void practise(); }}>{t(practicedAt ? "recovery.again" : "recovery.practise")}</Act> : null}
        {/^https?:\/\//.test(manageHref) ? <a className="textbutton" href={manageHref} target="_blank" rel="noreferrer">{t("recovery.manage")}</a> : null}
      </div>
      <WorkBackup />
      <h2>{t("recovery.keysTitle")}</h2>
      <Facts facts={[
        recovery && [t("store.sheet"), made && !Number.isNaN(Date.parse(made.exportedAt)) ? t("store.sheetMade", { moment: atMoment(timestampFromDate(new Date(made.exportedAt))) }) : t("store.noSheet")],
      ]} />
      {recovery && !made ? <p className="fine">{t("recovery.sheetMatters")}</p> : null}
      {made && made.uncovered.length > 0 ? <Newer addresses={made.uncovered} /> : null}
      <div className="acts">
        <Go to="/rules/recovery/sheet" className="textbutton">{t("recovery.print")}</Go>
      </div>
    </>
  );
}

/** The keys that the sheet does not hold, by their names. */
function Newer({ addresses }: { addresses: string[] }) {
  const { data } = useKeys();
  // Not before the names are here: an address says nothing to a person.
  if (!data) return null;
  const names = addresses.map((address) => data.keys.find((key) => `${key.logicalId}:${key.field}` === address)?.name ?? address);
  return <p className="fine">{t("recovery.sheetOld", { count: names.length, names: few(names) })}</p>;
}
