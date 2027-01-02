import { Code, ConnectError } from "@connectrpc/connect";
import { type ComputerCard, Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useApi } from "../../api/context";
import { LOCAL, WrongComputerError } from "../../api/answer";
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
  const { data: overview, isError, error, isFetching, dataUpdatedAt } = useOverview();
  const lookOnly = useLookOnly();
  const past = usePast();
  const cards = useCards();
  const silent = isError && overview !== undefined;
  const about = `/computers/${encodeURIComponent(target)}`;
  const isAbout = path === about;
  if (target === LOCAL && overview?.computer?.viaTunnel) {
    const name = overview.computer.name || t("fit.thisComputer");
    const notice = overview.tunnelState === "offline" ? t("elsewhere.offline", { name })
      : overview.tunnelState === "checking" && (isFetching || !error) ? t("elsewhere.checking", { name })
        : error ? connectionError(name, error)
          : t(mayChange ? "elsewhere.remoteOwner" : "elsewhere.remoteView", { name });
    return <div className="elsewhere only" role="status"><span>{notice}</span></div>;
  }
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

function connectionError(name: string, error: Error) {
  if (error instanceof WrongComputerError) return t("elsewhere.wrongHost", { name });
  const { code } = ConnectError.from(error);
  if (code === Code.Unauthenticated) return t("elsewhere.signInAgain", { name });
  if (code === Code.PermissionDenied) return t("elsewhere.denied", { name });
  return t("elsewhere.unreachable", { name });
}

/** The limit was set from here, so it goes from here, without a question anywhere. */
function Lift({ card }: { card: ComputerCard }) {
  const { off, set } = useLimit(card);
  return <Press look="quiet" small disabled={off} onClick={() => { set(Level.ANYTHING); }}>{t("limit.lift")}</Press>;
}
