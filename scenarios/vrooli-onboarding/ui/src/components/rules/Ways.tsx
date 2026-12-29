import { t } from "../../i18n";
import { Go } from "../pieces/controls";
import { Back, Title, Words } from "../pieces/words";

const Chevron = () => (
  <svg viewBox="0 0 20 20" aria-hidden="true">
    <path d="M7.5 4.5 13 10l-5.5 5.5" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
);

/** The three ways to run Vrooli, without making the small default harder to find. */
export function Ways({ first = false }: { first?: boolean }) {
  const base = first ? "/welcome/ways" : "/rules";
  const small = first ? "/welcome/look" : "/";
  const windows = first ? `${base}/windows` : "/rules/platform";
  const full = first ? `${base}/full` : "/rules/full";
  const advanced = first ? `${base}/advanced` : "/rules/advanced";
  return (
    <>
      <Back to={first ? "/welcome" : "/rules"}>{t(first ? "ways.backWelcome" : "ways.backRules")}</Back>
      <Title sub={t("ways.hint")}>{t("ways.title")}</Title>
      <ul className="list ways">
        <li>
          <Go to={small} className="row way way-main">
            <Words name={t("ways.small")} note={t("ways.smallNote")} />
            <span className="way-side">
              <span className="way-badge">{t("ways.recommended")}</span>
              <span className="way-arrow"><Chevron /></span>
            </span>
          </Go>
        </li>
        <li>
          <Go to={windows} className="row way">
            <Words name={t("ways.windows")} note={t("ways.windowsNote")} />
            <span className="way-side">
              <span className="way-action">{t("ways.windowsSide")}</span>
              <span className="way-arrow"><Chevron /></span>
            </span>
          </Go>
        </li>
        <li>
          <Go to={full} className="row way">
            <Words name={t("ways.full")} note={t("ways.fullNote")} />
            <span className="way-side">
              <span className="way-action">{t("ways.fullSide")}</span>
              <span className="way-arrow"><Chevron /></span>
            </span>
          </Go>
        </li>
      </ul>
      <div className="way-notes">
        <p className="fine">{t("ways.note")}</p>
        <p className="fine">{t("ways.background")}</p>
        <p className="fine ways-advanced">{t("ways.advancedNote")} <Go to={advanced} className="textbutton">{t("ways.advanced")}</Go></p>
      </div>
    </>
  );
}
