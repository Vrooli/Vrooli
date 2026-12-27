import type { GetLeavingResponse, LeavingItem } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { useCopy } from "../../hooks/useCopy";
import { useScene } from "../../hooks/usePicture";
import { useLeaving } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { few, sentence } from "../../lib/words";
import { Go, Press } from "../pieces/controls";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Loaded, Title, Words } from "../pieces/words";

/** The way out: what goes, what is put back, what stays. A person takes it in their own terminal, never here. */
export function Leaving() {
  useScene({ closed: true, dark: true });
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Loaded query={useLeaving()}>{(data) => <Plan data={data} />}</Loaded>
    </>
  );
}

function Plan({ data: { computer, goes, putBack, stays, cannotUndo, command } }: { data: GetLeavingResponse }) {
  const copy = useCopy();
  const lists = ([["goes", goes], ["putBack", putBack], ["stays", stays], ["cannotUndo", cannotUndo]] as const).filter(([, items]) => items.length);
  return (
    <>
      <Title>{t("leaving.title", { name: computer?.name || t("leaving.thisComputer") })}</Title>
      {lists.map(([id, items]) => (
        <Fold key={id} name={`leaving ${id}`} title={t(`leaving.${id}`)} note={few(items.map((item) => item.label), 1)}>
          {() => <Dozen name={`leaving ${id}`} items={items} render={(item) => <Item key={item.label} item={item} />} />}
        </Fold>
      ))}
      {command ? (
        <>
          <p className="sub">{t("leaving.how")}</p>
          <pre className="line" tabIndex={0}>{command}</pre>
        </>
      ) : null}
      <div className="acts">
        <Go to="/rules" className="mainlink">{t("leaving.stay")}</Go>
        {command ? <Press onClick={() => { void copy(command); }}>{t("copy.line")}</Press> : null}
      </div>
    </>
  );
}

const Item = ({ item: { label, detail } }: { item: LeavingItem }) => <li className="arow"><Words name={label} note={sentence(detail)} /></li>;
