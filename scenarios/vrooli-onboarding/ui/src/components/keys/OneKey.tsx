import type { WayBack } from "@vrooli/api-base/client/way-back";
import type { Key } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { useEffect, useState } from "react";
import { useApi } from "../../api/context";
import type { KeyAddress } from "../../api/keys";
import { reason } from "../../lib/refusal";
import { useKeys, useKeyWork, useOneKey } from "../../hooks/useKeys";
import { useNotice } from "../../hooks/useNotice";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { isMissing, isRefused, isStored, keyId, lastTry } from "../../lib/keys";
import { useHere } from "../../lib/router";
import { few, sentence } from "../../lib/words";
import { Act, Go, Press } from "../pieces/controls";
import { Back, Facts, Loaded, Note, Title } from "../pieces/words";
import { WayBackTo } from "../pieces/WayBack";
import { PasteField } from "./Paste";

/** Somebody may come for a key before they have the app that wants it, so the list of keys is not enough. */
export function OneKey(address: KeyAddress) {
  useScene({ view: { at: "cellar", whole: true } });
  const { way } = useHere();
  const all = useKeys().data?.keys ?? [];
  return (
    <Loaded query={useOneKey(address)}>
      {(key) => key ? <Inside key={keyId(key)} item={key} keys={[key, ...all.filter((one) => keyId(one) !== keyId(key))]} way={way} /> : (
        <>
          <Back to="/keys">{t("nav.keys")}</Back>
          <Title sub={t("keys.unknownHint")}>{t("keys.unknown")}</Title>
          <div className="acts"><Go to="/keys" className="mainlink">{t("keys.seeAll")}</Go>{way ? <WayBackTo way={way} answer="none" className="textbutton">{t("act.notNow")}</WayBackTo> : null}</div>
        </>
      )}
    </Loaded>
  );
}

function Inside({ item, keys, way }: { item: Key; keys: Key[]; /** Where another app waits for the answer. */ way?: WayBack }) {
  const { busy, check } = useKeyWork();
  const [renewing, setRenewing] = useState(false);
  const [showing, setShowing] = useState(false);
  const missing = isMissing(item);
  const paste = missing || renewing || isRefused(item);
  const needs = item.wantedBy.filter((link) => link.required);
  const likes = item.wantedBy.filter((link) => !link.required);
  const waits = item.wantedBy[0]?.name;
  return (
    <>
      <Back to="/keys">{t("nav.keys")}</Back>
      <Title sub={sentence(item.line)}>{item.name}</Title>
      {isRefused(item) ? <Note tone="bad" icon="mind">{t("keys.refusedNote")}</Note> : null}
      <Facts
        facts={[
          !missing && [t("keys.tried"), item.canCheck || item.checkedAt ? lastTry(item) : t("keys.cannotTry")],
          needs.length > 0 && [t("keys.cannotWithout"), few(needs.map((link) => link.name))],
          likes.length > 0 && [t("keys.betterWith"), few(likes.map((link) => link.name))],
        ]}
      />
      {paste ? <PasteField keys={keys} fixed={item} onSaved={() => { setRenewing(false); }} /> : (
        <div className="acts">
          {way ? <WayBackTo way={way} answer={isStored(item) && item.checkedAt ? "works" : "saved"} className="mainlink">{waits ? t("keys.backTo", { name: waits }) : t("act.back")}</WayBackTo> : null}
          {item.canCheck ? <Act look={way || showing ? "plain" : "main"} disabled={busy} onPress={() => { void check(item); }}>{t("keys.try")}</Act> : null}
          <Act onPress={() => { setRenewing(true); }}>{t("keys.putNew")}</Act>
        </div>
      )}
      {paste && way ? <div className="acts"><WayBackTo way={way} answer="none" className="textbutton">{t("act.notNow")}</WayBackTo></div> : null}
      {missing ? null : <ShowOnce item={item} onOpen={setShowing} />}
      <p className="fine"><Go to="/keys/store" className="textlink">{t("keys.whereKept")}</Go></p>
    </>
  );
}

/** Long enough to copy it, too short to forget it on the screen. */
const SHOWN_MS = 30_000;

/** The value stays in this one component. It goes when the time is up, when the window is put away, or when the person leaves. */
function ShowOnce({ item, onOpen }: { item: Key; /** Its question has the one yellow button of the page. */ onOpen: (open: boolean) => void }) {
  const { keys } = useApi();
  const say = useNotice();
  const [asking, setAsking] = useState(false);
  const [value, setValue] = useState("");
  const open = asking || value !== "";
  useEffect(() => { onOpen(open); }, [open, onOpen]);
  useEffect(() => {
    if (!value) return;
    const hide = (): void => { setValue(""); };
    const away = (): void => { if (document.hidden) hide(); };
    const timer = setTimeout(hide, SHOWN_MS);
    document.addEventListener("visibilitychange", away);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", away);
    };
  }, [value]);

  const show = async (): Promise<void> => {
    setAsking(false);
    try {
      setValue(await keys.reveal(item));
    } catch (error) {
      say({ text: t("keys.notShown", { reason: reason(error) }) });
    }
  };

  if (value) {
    return (
      <div role="group" aria-label={t("keys.showOnce")}>
        <p className="secret" tabIndex={0}>{value}</p>
        <div className="acts"><Press look="main" onClick={() => { setValue(""); }}>{t("keys.hide")}</Press></div>
        <p className="fine">{t("keys.hidesItself")}</p>
      </div>
    );
  }
  if (!asking) return <div className="acts"><Act look="quiet" onPress={() => { setAsking(true); }}>{t("keys.showOnce")}</Act></div>;
  return (
    <div role="group" aria-label={t("keys.showOnce")}>
      <Note icon="mind">{t("keys.showWarning")}</Note>
      <div className="acts">
        <Act onPress={() => { void show(); }}>{t("keys.showYes")}</Act>
        <Press look="main" onClick={() => { setAsking(false); }}>{t("keys.keepHidden")}</Press>
      </div>
    </div>
  );
}
