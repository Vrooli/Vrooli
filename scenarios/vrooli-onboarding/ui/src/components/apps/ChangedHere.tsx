import { UpdateState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useMemo } from "react";
import { wish } from "../../api/wishes";
import { useChange } from "../../hooks/useChange";
import { useApp, usePlan } from "../../hooks/useLibrary";
import { useScene } from "../../hooks/usePicture";
import { t } from "../../i18n";
import { pathOf } from "../../lib/apps";
import { Go } from "../pieces/controls";
import { few, sentence } from "../../lib/words";
import { Dozen, Fold } from "../pieces/lists";
import { Back, Loaded, Title, Words } from "../pieces/words";

/** An app changed on this computer, with a newer one on offer. Nothing is ever written over by itself. */
export function ChangedHere({ id }: { id: string }) {
  const query = useApp(id);
  const { ask, mayChange, busy } = useChange();
  const wishes = useMemo(() => [wish.update(id, true)], [id]);
  const mine = query.data?.detail?.app?.update === UpdateState.CHANGED_HERE;
  const { data: plan } = usePlan(wishes, mine && mayChange);
  useScene({ spot: [id] });
  return (
    <Loaded query={query}>
      {({ detail }) => {
        const name = detail?.app?.name ?? id;
        const waiting = detail?.app?.update === UpdateState.CHANGED_HERE;
        return (
          <>
            <Back to="/updates">{t("title.updates")}</Back>
            <Title sub={waiting ? t("changed.alsoNew") : undefined}>{waiting ? t("changed.title", { name }) : t("changed.settled", { name })}</Title>
            <ul className="list">
              <li>
                {waiting && detail.newVersion ? (
                  <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask([wish.keepMine(id, detail.newVersion)], t("done.keptMine", { name })); }}><Words name={t("changed.keep")} note={t("changed.keepNote")} /><span className="side">{t("changed.now")}</span></button>
                ) : <Go to={pathOf(id)} className="row"><Words name={t("changed.see", { name })} /></Go>}
              </li>
              {waiting ? (
                <li>
                  <button type="button" className="row" disabled={!mayChange || busy} onClick={() => { void ask(wishes, t("done.updated", { name })); }}>
                    <Words name={t("changed.take")} note={plan?.changes.length ? plan.changes.map((one) => sentence(one.sentence)).join(" ") : t("changed.takeNote")} />
                  </button>
                </li>
              ) : null}
            </ul>
            {waiting && detail.changedFiles.length ? (
              <Fold name="files" title={t("changed.files", { count: detail.changedFileCount })} note={few(detail.changedFiles, 1)}>
                {() => <Dozen name="files" className="paths" items={detail.changedFiles} render={(file) => <li key={file}>{file}</li>} />}
              </Fold>
            ) : null}
          </>
        );
      }}
    </Loaded>
  );
}
