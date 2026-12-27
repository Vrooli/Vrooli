import { useGivenBack } from "../../hooks/useComputers";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { atMoment, sentence } from "../../lib/words";
import { Go } from "../pieces/controls";
import { Facts, Loaded, Note, Title } from "../pieces/words";

/** A rented computer that was given back. "Gone" is said only after its provider said so, because until then the bill may run. */
export function Gone({ id }: { id: string }) {
  useScene({ view: { at: "street" } });
  return (
    <Loaded query={useGivenBack(id)}>
      {({ providerConfirmed, status, cost, goneAt, files }) => (
        <>
          <Title sub={providerConfirmed ? [cost ? t("giveBack.inAll", { cost }) : "", t("giveBack.noMore")].filter(Boolean).join(" ") : t("giveBack.canClose")}>{t(providerConfirmed ? "giveBack.gone" : "giveBack.going")}</Title>
          {providerConfirmed ? null : <Note tone="bad" icon="mind">{sentence(status)}</Note>}
          <Facts facts={[files && [t("giveBack.files"), sentence(files)], !providerConfirmed && cost && [t("computers.soFar"), cost], goneAt && [t("giveBack.computer"), t("giveBack.confirmed", { moment: atMoment(goneAt) })]]} />
          <div className="acts"><Go to="/computers" className={providerConfirmed ? "mainlink" : "textbutton"}>{t(providerConfirmed ? "giveBack.good" : "computers.see")}</Go></div>
        </>
      )}
    </Loaded>
  );
}
