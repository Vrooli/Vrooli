import { type ComputerCard, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useApi } from "../../api/context";
import { LOCAL } from "../../api/answer";
import { useCards, useLimit } from "../../hooks/useComputers";
import { useMayChange, useOverview, usePast } from "../../hooks/useLibrary";
import { useLookOnly } from "../../hooks/useLookOnly";
import { t } from "../../i18n";
import { isHereCard, isLimited } from "../../lib/computers";
import { useHere } from "../../lib/router";
import { plainMomentOf } from "../../lib/words";
import { Go, Press } from "../pieces/controls";

/** Which computer this is, whenever it is not your own, how old the answer is when it does not answer now, and why nothing can be changed. */
export function Elsewhere() {
  const { target } = useApi();
  const { path } = useHere();
  const mayChange = useMayChange();
  const { data: overview, isError, dataUpdatedAt } = useOverview();
  const lookOnly = useLookOnly();
  const past = usePast();
  const cards = useCards();
  const silent = isError && overview !== undefined;
  const about = `/computers/${encodeURIComponent(target)}`;
  const isAbout = path === about;
  if (target === LOCAL && !silent && overview?.computer && !mayChange) return <div className="elsewhere only" role="note"><span>{lookOnly}</span></div>;
  // The street is about all of them.
  if ((target === LOCAL && !silent) || (path.startsWith("/computers") && !isAbout)) return null;
  const card = cards.find((one) => one.target === target);
  const name = overview?.computer?.name ?? card?.name ?? "";
  const seconds = BigInt(Math.floor(dataUpdatedAt / 1000));
  return (
    <div className="elsewhere" role="note">
      {target === LOCAL ? null : <Go to="/" target={LOCAL} className="textbutton">‹ {cards.find(isHereCard)?.name ?? t("elsewhere.home")}</Go>}
      <span>
        {past ? t(mayChange ? "elsewhere.asleep" : "elsewhere.asleepLook", { name })
          : silent ? t("elsewhere.silent", { moment: plainMomentOf({ $typeName: "google.protobuf.Timestamp", seconds, nanos: 0 }) })
            : mayChange ? t("elsewhere.here", { name }) : t(card?.level === Level.RUN_JOBS ? "elsewhere.jobsOnly" : "elsewhere.lookOnly")}
      </span>
      {isAbout ? null : card?.waitingCount ? <Go to={about} className="textbutton">{t("computers.waits", { count: card.waitingCount })}</Go>
        : card && isLimited(card) && !past ? (card.limitedThere ? <Go to={about} className="textbutton">{t("moreLevel.name")}</Go> : <Lift card={card} />) : null}
    </div>
  );
}

/** The limit was set from here, so it goes from here, without a question anywhere. */
function Lift({ card }: { card: ComputerCard }) {
  const { off, set } = useLimit(card);
  return <Press look="quiet" small disabled={off} onClick={() => { set(Level.ANYTHING); }}>{t("limit.lift")}</Press>;
}
