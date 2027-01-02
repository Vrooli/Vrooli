import type { DiagnoseCredentialsResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/credentials/credentials_pb";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useKeyStore } from "../../hooks/useKeys";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { atMoment, sentence } from "../../lib/words";
import { Press } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";

/** Whether the place that keeps the keys can be read and written, and what mends it. */
export function KeyStore() {
  const query = useKeyStore();
  useScene({ view: { at: "cellar", whole: true } });
  return (
    <>
      <Back to="/keys">{t("nav.keys")}</Back>
      <Loaded query={query}>{(data) => <Verdict data={data} onAgain={() => { void query.refetch(); }} />}</Loaded>
    </>
  );
}

function Verdict({ data: { provider, recovery }, onAgain }: { data: DiagnoseCredentialsResponse; onAgain: () => void }) {
  const reads = provider?.available ?? false;
  const writes = reads && (provider?.writable ?? false);
  const why = reads ? provider?.writeExplanation : provider?.explanation;
  const mend = reads ? provider?.writeFix : provider?.fix;
  const sheet = recovery?.receiptExists ? new Date(recovery.exportedAt) : undefined;
  return (
    <>
      <Title sub={writes ? t("store.worksHint") : why ? sentence(why) : undefined}>{t(writes ? "store.works" : reads ? "store.readOnly" : "store.silent")}</Title>
      {!writes && mend ? <Note icon="mind">{sentence(mend)}</Note> : null}
      <Facts
        facts={[
          provider?.backend && [t("store.where"), provider.backend],
          provider?.sessionRepair && [t("store.mended"), sentence(provider.sessionRepair)],
          [t("store.sheet"), sheet && !Number.isNaN(sheet.getTime()) ? t("store.sheetMade", { moment: atMoment(timestampFromDate(sheet)) }) : t("store.noSheet")],
          recovery !== undefined && recovery.uncovered.length > 0 && [t("store.notOnSheet"), t("keys.countOf", { count: recovery.uncovered.length })],
        ]}
      />
      <div className="acts"><Press onClick={onAgain}>{t("store.lookAgain")}</Press></div>
    </>
  );
}
