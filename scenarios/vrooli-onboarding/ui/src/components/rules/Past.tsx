import type { Past as PastChange } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { useApi } from "../../api/context";
import { refusal, useChange } from "../../hooks/useChange";
import { useNotice } from "../../hooks/useNotice";
import { useChangesMade } from "../../hooks/useSetup";
import { t } from "../../i18n";
import { momentOf, sentence } from "../../lib/words";
import { Act, Go } from "../pieces/controls";
import { Back, Loaded, Title, Words } from "../pieces/words";

/** What was changed lately, by whomever, newest first. */
export function Past() {
  const query = useChangesMade();
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = query;
  return (
    <>
      <Back to="/rules">{t("title.rules")}</Back>
      <Loaded query={query}>
        {({ pages }) => {
          const changes = pages.flatMap((page) => page.changes);
          return (
            <>
              <Title sub={changes.length ? undefined : t("past.none")}>{t("past.title")}</Title>
              <ul className="list tight">{changes.map((one) => <PastRow key={one.changeId} one={one} />)}</ul>
              {hasNextPage ? <button type="button" className="textbutton" disabled={isFetchingNextPage} onClick={() => { void fetchNextPage(); }}>{t("past.older")}</button> : null}
            </>
          );
        }}
      </Loaded>
    </>
  );
}

function PastRow({ one: { changeId, sentence: said, at, finished, failedCount, canUndo } }: { one: PastChange }) {
  const api = useApi();
  const say = useNotice();
  const { ask } = useChange();
  const [busy, setBusy] = useState(false);
  const undo = async (): Promise<void> => {
    setBusy(true);
    try {
      const { undo: back } = await api.change(changeId);
      if (back.length) await ask(back, t("change.undone"));
      else say({ text: t("past.noWayBack") });
    } catch (error) {
      say(refusal(error));
    } finally {
      setBusy(false);
    }
  };
  const how = !finished ? t("past.underWay") : failedCount ? t("past.failed", { count: failedCount }) : "";
  return (
    <li className="arow">
      <Go to={`/changes/${encodeURIComponent(changeId)}`} className="who"><Words name={sentence(said)} note={[at && momentOf(at), how].filter(Boolean).join(". ")} /></Go>
      {canUndo ? <Act small disabled={busy} aria-label={t("past.undoNamed", { sentence: said })} onPress={() => { void undo(); }}>{t("act.undo")}</Act> : null}
    </li>
  );
}
