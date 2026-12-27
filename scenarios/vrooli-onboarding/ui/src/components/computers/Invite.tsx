import type { CreateInviteResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useState } from "react";
import { useCards, useComputerWork, useNearby } from "../../hooks/useComputers";
import { useCopy } from "../../hooks/useCopy";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isHereCard } from "../../lib/computers";
import { plainMomentOf } from "../../lib/words";
import { Go, Press, Segments } from "../pieces/controls";
import { Back, Note, Title, Words } from "../pieces/words";
import { Knocks } from "./Computers";

/** One line for the other computer. The yes is given here. */
export function Invite() {
  const [invite, setInvite] = useState<CreateInviteResponse>();
  const { off, during } = useComputerWork();
  const [windows, setWindows] = useState(false);
  const copy = useCopy();
  const me = useCards().find(isHereCard)?.name ?? t("fit.thisComputer");
  const { data: nearby = [] } = useNearby();
  useScene({ view: { at: "street" } });
  const both = Boolean(invite?.command && invite.windowsCommand);
  const line = invite && (both && windows ? invite.windowsCommand : invite.command || invite.windowsCommand);
  const only = line && !both ? t(invite.command ? "invite.unix" : "invite.windows") : "";
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Title sub={line ? undefined : [t("invite.hint"), t("invite.full", { name: me })].join(" ")}>{t(line ? "invite.run" : "invite.title")}</Title>
      <Knocks />
      {both ? <Segments label={t("invite.which")} value={windows ? "windows" : "unix"} options={[{ id: "unix", name: t("invite.unix") }, { id: "windows", name: t("invite.windows") }]} onChange={(id) => { setWindows(id === "windows"); }} /> : null}
      {only ? <p className="fine">{only}</p> : null}
      {line ? <pre className="line" tabIndex={0}>{line}</pre> : null}
      {line ? <Note>{[t("invite.thenYes"), invite.expiresAt ? t("invite.until", { moment: plainMomentOf(invite.expiresAt) }) : ""].filter(Boolean).join(" ")}</Note> : null}
      <div className="acts">
        {line ? <Press look="main" onClick={() => { void copy(line); }}>{t("copy.act")}</Press>
          : <Press look="main" disabled={off} onClick={() => { void during((api) => api.invite()).then(setInvite); }}>{t("invite.make")}</Press>}
      </div>
      {nearby.length ? <div className="list"><Go to="/computers/join" className="row"><Words name={t("invite.joinOther")} note={t("invite.joinOtherNote", { name: nearby[0]?.name })} /></Go></div> : null}
    </>
  );
}
