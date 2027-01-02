import { Shelf } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { Key, ListKeysResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { selectors } from "../../consts/selectors";
import { useKept } from "../../hooks/useKept";
import { useKeys } from "../../hooks/useKeys";
import { useAppsHere } from "../../hooks/useLibrary";
import { useOpenApp } from "../../hooks/useOpenApp";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { DOZEN } from "../../lib/apps";
import { isStored, keyId, keyNote, keysInWords, keyWord, pathOfKey, wantsYou } from "../../lib/keys";
import { few, sentence } from "../../lib/words";
import { Find, Go, Press } from "../pieces/controls";
import { Badge } from "../pieces/icons";
import { Dozen, Fold } from "../pieces/lists";
import { Loaded, Note, Title, Words } from "../pieces/words";

/** The keys a person has to bring. No screen but one key's own can show a value, and only when asked. */
export function Keys() {
  useScene({ view: { at: "cellar", whole: true } });
  return <Loaded query={useKeys()}>{(data) => <Ring data={data} />}</Loaded>;
}

const KeyRow = ({ item }: { item: Key }) => (
  <li>
    <Go to={pathOfKey(item)} className="row">
      <Badge on={isStored(item)} />
      <Words name={item.name} note={keyNote(item)} />
      <span className="side">{keyWord(item)}</span>
    </Go>
  </li>
);

function Ring({ data: { keys, ownCount, trouble } }: { data: ListKeysResponse }) {
  const { target } = useApi();
  const [find, setFind] = useKept("find key", "");
  const needle = find.trim().toLowerCase();
  const many = keys.length > DOZEN;
  const row = (key: Key) => <KeyRow key={keyId(key)} item={key} />;
  const groups = [
    { id: "here", items: keys.filter(isStored) },
    { id: "rest", items: keys.filter((key) => !isStored(key) && !wantsYou(key)) },
  ].filter((group) => group.items.length);
  const found = keys.filter((key) => `${key.name} ${keyNote(key)}`.toLowerCase().includes(needle));
  const first = keys.filter(wantsYou);
  return (
    <>
      <Title sub={keysInWords(keys)}>{t("keys.title")}</Title>
      {trouble ? <Note tone="bad" icon="mind">{sentence(trouble)} <Go to="/keys/store" className="textlink">{t("keys.whatIsWrong")}</Go></Note> : null}
      {many ? <Find testId={selectors.keys.find} label={t("apps.find", { count: keys.length })} value={find} onChange={setFind} /> : null}
      {!many ? <ul className="list tight">{keys.map(row)}</ul> : needle ? (
        found.length ? <Dozen name="found keys" className="list tight" items={found} render={row} /> : <p className="sub">{t("apps.noMatch")}</p>
      ) : (
        <>
          {first.length ? <Dozen name="first keys" className="list tight" items={first} render={row} /> : null}
          {groups.map(({ id, items }) => (
            <Fold key={id} name={`keys ${id}`} title={t(`keys.fold.${id}`)} note={few(items.map((key) => key.name), 2)}>
              {() => <Dozen name={`keys ${id}`} className="list tight" items={items} render={row} />}
            </Fold>
          ))}
        </>
      )}
      <Go to="/keys/new" className="row add"><i aria-hidden="true">+</i><Words name={t("keys.paste")} note={t("keys.pasteNote")} /></Go>
      <div className="acts">
        <Keeper />
        <Go to="/rules/recovery" className="textbutton">{t("keys.recovery")}</Go>
        {target === LOCAL ? <Go to="/keys/who" className="textbutton">{t("keys.who")}</Go> : null}
      </div>
      {ownCount ? <p className="fine">{t("keys.own", { count: ownCount })}</p> : null}
    </>
  );
}

/** The app that keeps the keys. Which one that is, its own record says: it is locked, and its room is a vault. */
function Keeper() {
  const { data } = useAppsHere();
  const { opening, open } = useOpenApp();
  const keeper = data?.apps.find((app) => app.shelf === Shelf.CORE && app.room?.kind === "vault" && app.hasScreen);
  return keeper ? <Press disabled={opening} onClick={() => { void open(keeper); }}>{t("keys.openKeeper", { name: keeper.name })}</Press> : null;
}
