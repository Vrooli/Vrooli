import type { Key } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { PasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { useState } from "react";
import { selectors } from "../../consts/selectors";
import { useKeys, useKeyWork } from "../../hooks/useKeys";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { DOZEN } from "../../lib/apps";
import { forWhom, keyId, pathOfKey, whatItIs, whoseKey } from "../../lib/keys";
import { go } from "../../lib/router";
import { sentence } from "../../lib/words";
import { Act, Find } from "../pieces/controls";
import { Dozen } from "../pieces/lists";
import { Back, Loaded, Note, Title, Words } from "../pieces/words";

/** Paste first. Whose key it is, is worked out here, before anything leaves the page. */
export function PasteKey() {
  useScene({ view: { at: "cellar", whole: true } });
  return (
    <>
      <Back to="/keys">{t("nav.keys")}</Back>
      <Title>{t("keys.whose")}</Title>
      <Loaded query={useKeys()} inside>{({ keys }) => <PasteField keys={keys} onSaved={(key) => { go(pathOfKey(key), { replace: true }); }} />}</Loaded>
    </>
  );
}

/** The field, whose key it is, and the one yes. The value lives in this field and is dropped with it. */
export function PasteField({ keys, fixed, onSaved }: { keys: Key[]; /** The key a person came for. */ fixed?: Key; onSaved: (key: Key) => void }) {
  const [value, setValue] = useState("");
  const [picked, setPicked] = useState<Key>();
  const { busy, save } = useKeyWork();
  const pasted = value.trim();
  const known = whoseKey(pasted, keys);
  const owner = known ?? fixed ?? picked;
  const other = fixed && known && keyId(known) !== keyId(fixed) ? fixed : undefined;

  const keep = (key: Key): void => {
    void save(key, pasted).then((worked) => {
      setValue("");
      if (worked) onSaved(key);
    });
  };

  return (
    <>
      <div className="field">
        <PasswordInput testId={selectors.keys.paste} size="lg" name="key" label={t("keys.pasteHere")} optionalLabel="" autoComplete="off" spellCheck={false} data-1p-ignore data-lpignore="true" value={value} onValueChange={setValue} revealLabel={t("keys.showTyped")} concealLabel={t("keys.hideTyped")} capsLockWarning={false} />
      </div>
      <div aria-live="polite">
        {!pasted ? <Note icon="lock">{t("keys.goesStraight")}</Note>
          : known ? <Note>{whatItIs(known)}</Note>
            : fixed ? null : <Note icon="lock">{t("keys.notRecognised")}</Note>}
      </div>
      {pasted && !known && !fixed ? <PickKey keys={keys} picked={picked} onPick={setPicked} /> : null}
      <div className="acts">
        <Act look="main" disabled={!pasted || !owner || busy} onPress={() => { if (owner) keep(owner); }}>{owner && pasted ? t("keys.saveFor", { name: owner.name }) : t("keys.save")}</Act>
        {other ? <Act look="quiet" disabled={busy} onPress={() => { keep(other); }}>{t("keys.saveAnyway", { name: other.name })}</Act> : null}
      </div>
      <NoKeyYet of={fixed ?? known} />
    </>
  );
}

function PickKey({ keys, picked, onPick }: { keys: Key[]; picked?: Key; onPick: (key: Key) => void }) {
  const [find, setFind] = useState("");
  const shown = keys.filter((key) => `${key.name} ${forWhom(key)}`.toLowerCase().includes(find.trim().toLowerCase()));
  return (
    <>
      {keys.length > DOZEN ? <Find testId={selectors.keys.pick} label={t("apps.find", { count: keys.length })} value={find} onChange={setFind} /> : null}
      <div role="group" aria-label={t("keys.pick")}>
        <Dozen name="pick key" className="list tight" step={6} items={shown} render={(key) => (
          <li key={keyId(key)}>
            <button type="button" className="row" aria-pressed={picked !== undefined && keyId(picked) === keyId(key)} onClick={() => { onPick(key); }}><Words name={key.name} note={forWhom(key)} /></button>
          </li>
        )} />
      </div>
    </>
  );
}

/** Their own page is the best place to make one. */
function NoKeyYet({ of: key }: { of?: Key }) {
  if (!key?.obtainUrl.startsWith("https://")) return null;
  return (
    <details className="more">
      <summary>{t("keys.noneYet")}</summary>
      <div className="list">
        <a className="row" href={key.obtainUrl} target="_blank" rel="noreferrer"><Words name={t("keys.makeOne")} note={sentence(t("keys.makeOneNote", { site: new URL(key.obtainUrl).hostname }))} /><span className="side">{t("act.open")}</span></a>
      </div>
    </details>
  );
}
