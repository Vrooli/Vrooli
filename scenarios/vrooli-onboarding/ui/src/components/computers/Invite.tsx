import type { CreateInviteResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { useEffect, useRef, useState } from "react";
import { useCards, useComputerWork, useNearby } from "../../hooks/useComputers";
import { useCopy } from "../../hooks/useCopy";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isHereCard } from "../../lib/computers";
import { invitationDetails } from "../../lib/invitations";
import { plainMomentOf } from "../../lib/words";
import { Go, Press, Segments } from "../pieces/controls";
import { Back, Facts, Note, Title, Words } from "../pieces/words";
import { Knocks } from "./Computers";
import { WindowsPaths } from "./WindowsPaths";

/** An older API can return a production command without describing it. */
function matchesSetup(invite: CreateInviteResponse): boolean {
  return invite.profile === "minimal" && invite.limit === "look-only" &&
    Boolean(invite.releaseVersion && invite.controlPlaneUrl && invite.installBaseUrl);
}

/** The command sets a ceiling at the new computer. Access still needs a person here. */
export function Invite() {
  const [invite, setInvite] = useState<CreateInviteResponse>();
  const review = useRef<HTMLElement>(null);
  const { off, during } = useComputerWork();
  const [system, setSystem] = useState<"unix" | "windows">("unix");
  const copy = useCopy();
  const me = useCards().find(isHereCard)?.name ?? t("fit.thisComputer");
  const { data: nearby = [] } = useNearby();
  useScene({ view: { at: "street" } });
  const windows = system === "windows";
  const described = invite?.invitation?.target === system ? invite.invitation : undefined;
  const address = described?.controlPlaneUrl || invite?.controlPlaneUrl;
  const line = invite && matchesSetup(invite) && (windows ? invite.windowsCommand : invite.command);
  // Review replaces the button that had focus. Keep the new facts in reach
  // without moving focus again when someone switches the operating system.
  useEffect(() => { review.current?.focus(); }, [invite]);
  return (
    <>
      <Back to="/computers">{t("nav.computers")}</Back>
      <Title sub={t("invite.hint", { name: me })}>{t("invite.title")}</Title>
      <Knocks />
      <Segments label={t("invite.which")} value={system} options={[{ id: "unix", name: t("invite.unix") }, { id: "windows", name: t("invite.windows") }]} onChange={setSystem} />
      <p className="fine">{t(windows ? "invite.powershell" : "invite.terminal")}</p>
      {windows ? <WindowsPaths onThisComputer={false} /> : null}
      {line ? (
        <section ref={review} className="invitation" tabIndex={-1} aria-label={t("invite.make")}>
          <Facts facts={[
            [t("invite.version"), invite.releaseVersion],
            [t("invite.connects"), <bdi dir="ltr">{address}</bdi>],
            described && described.controllerPublicKey ? [t("invite.controller"), <bdi dir="ltr">{described.controllerPublicKey}</bdi>] : undefined,
            described && described.target ? [t("invite.target"), t(`invite.${described.target === "windows" ? "windows" : "unix"}`)] : undefined,
            described && described.scopes.length > 0 ? [t("invite.scope"), described.scopes.join(", ")] : undefined,
            described && described.components.length > 0 ? [t("invite.components"), described.components.join(", ")] : undefined,
            [t("invite.source"), <bdi dir="ltr">{invite.installBaseUrl}</bdi>],
          ]} />
          {address?.startsWith("http:") ? <Note icon="mind">{t("invite.unencrypted")}</Note> : null}
          {described ? (
            <div className="acts">
              <Press look="main" disabled={off} onClick={() => { void copy(invitationDetails(described)); }}>{t("invite.copyDetails")}</Press>
            </div>
          ) : null}
          {address !== invite.controlPlaneUrl && invite.controlPlaneUrl.startsWith("http:") ? (
            <Note icon="mind">{t("invite.commandOnlyHttp", { address: invite.controlPlaneUrl })}</Note>
          ) : null}
          <details className="more">
            <summary>{t("invite.read")}</summary>
            <pre className="line" tabIndex={0}>{line}</pre>
          </details>
          <div className="acts"><Press look={described ? "quiet" : "main"} disabled={off} onClick={() => { void copy(line); }}>{t("invite.copy")}</Press></div>
          <Note icon="lock">{[t("invite.thenYes", { name: me }), invite.expiresAt ? t("invite.until", { moment: plainMomentOf(invite.expiresAt) }) : ""].filter(Boolean).join(" ")}</Note>
        </section>
      ) : (
        <>
          {invite ? <Note tone="bad" icon="mind">{t("invite.incomplete")}</Note> : null}
          <div className="acts"><Press look="main" disabled={off} onClick={() => { void during((api) => api.invite(system)).then(setInvite); }}>{t("invite.make")}</Press></div>
        </>
      )}
      <div className="list">
        <Go to="/computers/join" className="row">
          <Words name={t("invite.joinOther")} note={nearby.length ? t("invite.joinOtherNote", { name: nearby[0]?.name }) : t("invite.joinOtherNone")} />
        </Go>
      </div>
    </>
  );
}
