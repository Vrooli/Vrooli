import { LOCAL } from "../../api/answer";
import { t } from "../../i18n";
import { Go } from "../pieces/controls";

/** The inventory-only Windows connection and the separate Device Control choice, kept distinct. */
export function WindowsPaths({ onThisComputer }: { onThisComputer: boolean }) {
  return (
    <section className="windows-paths" aria-label={t("windowsPaths.title")}>
      <p className="fine">{t("windowsPaths.inventory")}</p>
      <p className="fine">{t("windowsPaths.desktop")}</p>
      {onThisComputer && <div className="acts">
        <Go to="/rules/platform" target={LOCAL} className="textbutton">{t("availability.link")}</Go>
        <Go to="/rules/full" target={LOCAL} className="textbutton">{t("windowsPaths.full")}</Go>
      </div>}
    </section>
  );
}
