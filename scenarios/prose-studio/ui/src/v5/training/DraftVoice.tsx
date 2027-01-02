import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { deskKeys } from "../desk";
import { ModelError, useAction, useData } from "./api";
import { Notice } from "./common";

export type Voice = {
  jobId: string;
  role: string;
  model: string;
  receipt: string;
  verifiedAt: string;
};
type Current = Partial<Voice> & { pieceId: string; previousJobId?: string };
export function DraftVoice({
  pieceId,
  voice,
}: {
  pieceId: string;
  voice?: Voice;
}) {
  const { t } = useTranslation();

  const route = "drafts/" + encodeURIComponent(pieceId) + "/voice";
  const state = useData<Current>(route);
  const cache = useQueryClient();
  const action = useAction();
  const current = state.data;
  if (state.error)
    return (
      <>
        <Notice error={state.error} retry={state.refetch} />
        {state.error instanceof ModelError && state.error.status === 409 && (
          <button
            disabled={action.busy}
            className="outline"
            onClick={() => update("detach")}
          >
            {t(strings.studioCollector.detachVoice)}
          </button>
        )}
        <Notice error={action.error} />
      </>
    );
  if (!current)
    return <p role="status">{t(strings.studioCollector.checkingDraftVoice)}</p>;
  if (current.pieceId !== pieceId)
    return (
      <p className="tr-issue">
        {t(strings.studioCollector.theVoiceBelongsToAnotherDraft)}
      </p>
    );
  function update(mode: "attach" | "detach" | "rollback") {
    action.run(async (send) => {
      if (mode === "attach" && voice)
        await send(
          route,
          { jobId: voice.jobId, receipt: voice.receipt },
          undefined,
          "PUT",
        );
      if (mode === "detach") await send(route, {}, undefined, "DELETE");
      if (mode === "rollback") await send(route + "/rollback");
      await cache.invalidateQueries({ queryKey: deskKeys.piece(pieceId) });
    });
  }
  return (
    <>
      <hr />
      <span className="tag">{t(strings.studioCollector.privateModel)}</span>
      <p role="status">
        {current.model || t(strings.studioTraining.defaultWriter)}
      </p>
      <div className="row">
        {voice && voice.jobId !== current.jobId && (
          <button
            disabled={action.busy}
            className="primary"
            onClick={() => update("attach")}
          >
            {t(strings.studioCollector.useOnThisDraft)}
          </button>
        )}
        {current.jobId && (
          <button
            disabled={action.busy}
            className="outline"
            onClick={() => update("detach")}
          >
            {t(strings.studioCollector.detachVoice)}
          </button>
        )}
        {current.previousJobId && (
          <button disabled={action.busy} onClick={() => update("rollback")}>
            {t(strings.studioCollector.restorePreviousVoice)}
          </button>
        )}
        {voice ? (
          <Link to={"/pieces/" + encodeURIComponent(pieceId) + "/write"}>
            {t(strings.studioCollector.openDraft)}
          </Link>
        ) : (
          <Link to="/training">{t(strings.studioCollector.trainingSets)}</Link>
        )}
      </div>
      <Notice error={action.error} />
    </>
  );
}
