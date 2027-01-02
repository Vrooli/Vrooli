import { t } from "../../i18n";
import { Go } from "../pieces/controls";
import { Title, Words } from "../pieces/words";

/** An address that leads nowhere. */
export const Lost = () => (
  <>
    <Title sub={t("lost.hint")}>{t("lost.title")}</Title>
    <div className="list"><Go to="/" className="row"><Words name={t("lost.home")} /></Go></div>
  </>
);
