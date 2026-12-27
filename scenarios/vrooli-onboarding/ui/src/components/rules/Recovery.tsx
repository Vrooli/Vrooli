import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import type { GetRecoveryResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useKeys, useKeyStore } from "../../hooks/useKeys";
import { useScene } from "../../hooks/usePicture";
import { usePractice, useRecovery } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { atMoment, few, momentOf, sentence } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";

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
  const [title, sub] = !available ? ["recovery.unknown", "recovery.unknownHint"] as const
    : practiceRunning ? ["recovery.practising", "recovery.practisingHint"] as const
      : practicedAt ? ["recovery.proven", undefined] as const
        : lastCopyAt ? ["recovery.unproven", "recovery.unprovenHint"] as const : ["recovery.noCopy", undefined] as const;
  return (
    <>
      <Title sub={sub ? t(sub) : practicedAt ? t("recovery.provenHint", { moment: atMoment(practicedAt) }) : undefined}>{t(title)}</Title>
      {trouble ? <Note tone="bad" icon="mind">{sentence(trouble)}</Note> : null}
      <Facts
        facts={[
          lastCopyAt && [t("recovery.lastCopy"), momentOf(lastCopyAt)],
          destination && [t("recovery.where"), destination],
          recovery && [t("store.sheet"), made && !Number.isNaN(Date.parse(made.exportedAt)) ? t("store.sheetMade", { moment: atMoment(timestampFromDate(new Date(made.exportedAt))) }) : t("store.noSheet")],
        ]}
      />
      {recovery && !made ? <p className="fine">{t("recovery.sheetMatters")}</p> : null}
      {made && made.uncovered.length > 0 ? <Newer addresses={made.uncovered} /> : null}
      <div className="acts">
        {available && lastCopyAt && !practiceRunning ? <Act look={practicedAt ? "plain" : "main"} onPress={() => { void practise(); }}>{t(practicedAt ? "recovery.again" : "recovery.practise")}</Act> : null}
        <Go to="/rules/recovery/sheet" className="textbutton">{t("recovery.print")}</Go>
        {/^https?:\/\//.test(manageHref) ? <a className="textbutton" href={manageHref} target="_blank" rel="noreferrer">{t("recovery.manage")}</a> : null}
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
