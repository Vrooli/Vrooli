import type { WorldChoice } from "@vrooli/house-world";
import type { GetSupportResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/support/support_pb";
import { useEffect, useRef, useState } from "react";
import { useKept } from "../../hooks/useKept";
import { useMayChange } from "../../hooks/useLibrary";
import { usePicture } from "../../hooks/usePicture";
import { useAccount, useAccountWork, useSupport } from "../../hooks/useSupport";
import { useWorld } from "../../hooks/useWorld";
import { t } from "../../i18n";
import { go, useHere } from "../../lib/router";
import { isWebAddress, type Wanted } from "../../lib/support";
import { Go, Press, Segments } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";
import { Postcard } from "../world/Postcard";

/** The look that stands here while a person reads. The one they came with, or one of those that support opens. */
const SHOWN = { house: "castle", place: "clouds" } as const;

function useLook(): WorldChoice {
  const { data } = useHere();
  const { own, hold } = useWorld();
  const world = (data as Wanted | undefined)?.world ?? { ...own, ...SHOWN };
  const key = JSON.stringify(world);
  useEffect(() => {
    hold(JSON.parse(key) as WorldChoice);
    return () => { hold(undefined); };
  }, [key, hold]);
  return world;
}

/** One payment, all worlds, for good. Without something to pay for, nothing here asks. */
export function Support() {
  return <Loaded query={useSupport()}>{(support) => (support.supporter ? <Supporter through={support.through} /> : support.amounts.length ? <Ask support={support} /> : <Nothing />)}</Loaded>;
}

const Nothing = () => (
  <>
    <Back to="/world">{t("support.worlds")}</Back>
    <Title sub={t("support.nothing")}>{t("support.free")}</Title>
    <div className="acts"><Go to="/world" className="mainlink">{t("support.choose")}</Go></div>
  </>
);

const Supporter = ({ through }: { through: string }) => (
  <>
    <Back to="/world">{t("support.worlds")}</Back>
    <Title sub={t(through === "plan" ? "support.byPlan" : "support.allOpen")}>{t("support.is")}</Title>
    <div className="acts"><Go to="/world" className="mainlink">{t("support.choose")}</Go></div>
  </>
);

function Ask({ support: { amounts, signedIn } }: { support: GetSupportResponse }) {
  const world = useLook();
  const { house } = usePicture();
  const { busy, check, checkAgain } = useAccountWork();
  const mayChange = useMayChange();
  const [picked, setPicked] = useKept("amount", amounts[Math.floor(amounts.length / 2)]?.id ?? "");
  // A payment happens in another window. Coming back from there is the moment to look.
  const [left, setLeft] = useKept("paying", false);
  const [looked, setLooked] = useState(false);
  const amount = amounts.find((one) => one.id === picked) ?? amounts[0];

  const arrived = useRef<(supporter: boolean) => void>(() => undefined);
  arrived.current = (supporter) => {
    setLooked(true);
    if (supporter) go("/support/thanks", { replace: true, data: { world } satisfies Wanted });
  };
  useEffect(() => {
    if (!left || !signedIn) return;
    const look = (): void => {
      if (document.visibilityState === "visible") void checkAgain().then(({ supporter }) => { arrived.current(supporter); }, () => undefined);
    };
    document.addEventListener("visibilitychange", look);
    return () => { document.removeEventListener("visibilitychange", look); };
  }, [left, signedIn, checkAgain]);

  if (!amount) return null;
  return (
    <>
      <Back to="/world">{t("support.worlds")}</Back>
      <Title sub={t("support.either")}>{t("support.title")}</Title>
      {left ? (
        <>
          <Note icon={signedIn ? "tick" : "mind"}>{t(!signedIn ? "support.signInToCount" : looked ? "support.notYet" : "support.afterPaying")}</Note>
          <div className="acts">
            {signedIn ? <Press look="main" disabled={busy || !mayChange} onClick={() => { void check().then((answer) => { if (answer) arrived.current(answer.supporter); }); }}>{t("support.check")}</Press> : <Go to="/account" className="mainlink">{t("account.signIn")}</Go>}
            <Press look="quiet" onClick={() => { setLeft(false); }}>{t("support.another")}</Press>
          </div>
          {signedIn && looked ? <OtherEmail /> : null}
        </>
      ) : (
        <>
          {amounts.length > 1 ? <Segments label={t("support.howMuch")} value={amount.id} options={amounts.map((one) => ({ id: one.id, name: one.label }))} onChange={setPicked} /> : null}
          <p className="fine">{t(amounts.length > 1 ? "support.onceEach" : "support.once")}</p>
          <Facts facts={[
            house && [t("support.now"), t("support.all", { houses: house.houses.length, places: house.places.length })],
            [t("support.later"), t("support.everyNew")],
            [t("support.where"), t("support.everywhere")],
            [t("support.plan"), t("support.included")],
          ]} />
          <div className="acts stick">
            {isWebAddress(amount.payUrl) ? <a className="mainlink" href={amount.payUrl} target="_blank" rel="noreferrer" onClick={() => { setLeft(true); }}>{t("support.with", { amount: amount.label })}</a> : null}
            <Go to="/world" className="textbutton">{t("act.notNow")}</Go>
          </div>
          {signedIn ? null : <p className="fine">{t("support.paidBefore")} <Go to="/account" className="textlink">{t("account.signIn")}</Go></p>}
        </>
      )}
    </>
  );
}

/** A payment belongs to the email it was made with, and that may be another one than the one signed in here. */
function OtherEmail() {
  const { data: account } = useAccount();
  const { busy, signOut } = useAccountWork();
  const mayChange = useMayChange();
  if (!account?.email) return null;
  return (
    <>
      <Facts facts={[[t("account.as"), account.email]]} />
      <p className="fine">{t("support.otherEmail")}</p>
      <div className="acts"><Press disabled={busy || !mayChange} onClick={() => { void signOut(); }}>{t("account.out")}</Press></div>
    </>
  );
}

/** Lanterns go up over the house. Then it is over, and nobody asks again. */
export function Thanks() {
  const query = useSupport();
  return <Loaded query={query}>{({ supporter, signedIn }) => (supporter ? <Celebrate /> : (
    <>
      <Title sub={t(signedIn ? "support.notYet" : "support.signInToCount")}>{t("support.noneYet")}</Title>
      <div className="acts"><Go to={signedIn ? "/support" : "/account"} className="mainlink">{t(signedIn ? "support.check" : "account.signIn")}</Go></div>
    </>
  ))}</Loaded>;
}

function Celebrate() {
  const { data } = useHere();
  const { world } = usePicture();
  const { shown, keep } = useWorld();
  // The look they had in hand is theirs now.
  const wanted = useRef((data as Wanted | undefined)?.world);
  const once = useRef(keep);
  useEffect(() => {
    if (wanted.current) once.current(wanted.current);
    wanted.current = undefined;
  }, []);
  useEffect(() => { world?.celebrate(); }, [world]);
  return (
    <>
      <Title sub={t("support.thanksHint")}>{t("support.thanks")}</Title>
      <Postcard world={shown} main><Go to="/world" className="chiplink">{t("support.others")}</Go></Postcard>
    </>
  );
}
