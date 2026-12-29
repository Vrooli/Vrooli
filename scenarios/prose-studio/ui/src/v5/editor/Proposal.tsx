import { OriginalEvidence } from "./Sources";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { desk } from "../desk";
import {
  type Feedback,
  active,
  fetchPiece,
  path,
  piecePath,
  requestPath,
  useRequests,
  words,
  stamp,
  unique,
} from "./data";
import type { Workspace } from "./useDraft";
import { Diff } from "./Diff";
function feedbackUrl(id: string) {
  return "revise?request=" + encodeURIComponent(id);
}
const status = {
  queued: strings.studioEditor.statusQueued,
  running: strings.studioEditor.statusRunning,
  saved: strings.studioEditor.statusSaved,
  failed: strings.studioEditor.statusFailed,
  interrupted: strings.studioEditor.statusInterrupted,
  available: strings.studioEditor.statusAvailable,
  applied: strings.studioEditor.statusApplied,
  discarded: strings.studioEditor.statusDiscarded,
  cancelled: strings.studioEditor.statusCancelled,
};
export function Proposal({
  w,
  view,
  selection,
  clear,
  request: r,
}: {
  w: Workspace;
  view: string;
  selection: string;
  clear: () => void;
  request?: Feedback;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const navigate = useNavigate();
  const cache = useQueryClient();

  const requests = useRequests(p.id);
  const [message, setMessage] = useState(r?.message ?? "");
  const [scope, setScope] = useState(r ? (r.passage ?? "") : selection);
  const [newBrief, setNewBrief] = useState(r?.newBrief ?? false);
  const [count, setCount] = useState(
    view === "takes" || r?.count === 2 ? 2 : 1,
  );
  const [version, setVersion] = useState(r?.version || 1);
  const [editing, setEditing] = useState(false);
  const proposed = r?.candidates?.[version - 1];
  const [manual, setManual] = useState(p.text);
  const retry = useRef({ body: "", key: "" });
  const reviewing = !!r && proposed !== undefined && !editing;
  const ambiguous = !!scope && !unique(p.text, scope);
  const running = r && active(r);
  const unsupportedScope = !!scope && (!p.runId || newBrief);
  function submit(kind: "manual" | "saved" | "generate") {
    const body = {
      message: message.trim() || t(strings.studioEditor.manualEdit),
      passage: scope || undefined,
      newBrief: kind === "generate" && newBrief ? true : undefined,
      count: kind === "manual" ? 1 : count,
      saveOnly: kind === "saved",
      candidate: kind === "manual" ? manual : undefined,
    };
    w.run(async (current) => {
      const identity = JSON.stringify([current.generation, body]);
      if (identity !== retry.current.body)
        retry.current = { body: identity, key: crypto.randomUUID() };
      const next = await desk<Feedback>(
        piecePath(p.id) + "/requests",
        "POST",
        body,
        current.generation,
        retry.current.key,
      );

      cache.setQueryData(["feedback", next.id], next);
      w.commit(await fetchPiece(p.id));
      clear();
      navigate(path(p.id, feedbackUrl(next.id)));
    });
  }
  function decide(action: "discard" | "cancel") {
    if (!r) return;
    w.run(async (current) => {
      const next = await desk<Feedback>(
        requestPath(r.id) + "/decisions",
        "POST",
        { action },
        current.generation,
        crypto.randomUUID(),
      );
      cache.setQueryData(["feedback", r.id], next);
      w.commit(await fetchPiece(p.id));
      navigate(path(p.id, "revise"));
    });
  }
  return (
    <div className={"rvGrid" + (reviewing ? " rvReview" : "")}>
      <section className="rvRail rvForm">
        {reviewing ? (
          <>
            <span className="tag">{t(strings.studioEditor.yourFeedback)}</span>
            <h2>
              {r.status === "applied"
                ? t(strings.studioEditor.acceptedEdits)
                : t(strings.studioEditor.proposal)}
            </h2>
            <div className="rvNote">{r.message}</div>
            {r.passage && <div className="rvScope">{r.passage}</div>}
            {r.runId && <OriginalEvidence runId={r.runId} />}
            {(r.candidates?.length ?? 0) > 1 && (
              <div className="rvTabs">
                {r.candidates?.map((_, i) => (
                  <button
                    key={i}
                    aria-pressed={i + 1 === version}
                    onClick={() => setVersion(i + 1)}
                  >
                    {t(strings.studioEditor.take)} {i + 1}
                  </button>
                ))}
              </div>
            )}
            <button
              className="outline"
              onClick={() => {
                setManual(
                  version === r.version
                    ? (r.editedCandidate ?? proposed)
                    : proposed,
                );
                setEditing(true);
              }}
            >
              {t(strings.studioEditor.editProposal)}
            </button>
            <Link to={path(p.id, "revise")}>
              {t(strings.studioEditor.reviseAgain)}
            </Link>
            {r.status === "available" && (
              <button className="rvAside" onClick={() => decide("discard")}>
                {t(strings.studioEditor.setAside)}
              </button>
            )}
          </>
        ) : (
          <>
            <label htmlFor="rvNote">
              {t(strings.studioEditor.whatShouldChangeAndWhy)}
            </label>
            {scope && (
              <div className="rvScope">
                {scope}
                <button
                  onClick={() => {
                    clear();
                    setScope("");
                  }}
                >
                  {t(strings.studioEditor.useFullDraft)}
                </button>
              </div>
            )}
            {ambiguous && (
              <p role="alert">
                {t(
                  strings.studioEditor
                    .thatSelectionIsMissingOrAppearsMoreThanOnceSelect,
                )}
              </p>
            )}
            <textarea
              id="rvNote"
              rows={6}
              placeholder={t(
                strings.studioEditor
                  .theEndingExplainsTooMuchLetTheBellHaveTheLastWord,
              )}
              value={message}
              onChange={(e) => {
                setMessage(e.target.value);
              }}
            />
            <div className="rvQuick">
              {[
                t(strings.studioEditor.tighten),
                t(strings.studioEditor.breakUpLongSentences),
                t(strings.studioEditor.cutTheEnding),
              ].map((q) => (
                <button
                  key={q}
                  className="outline"
                  onClick={() =>
                    setMessage((m) => [m, q + "."].filter(Boolean).join(" "))
                  }
                >
                  {q}
                </button>
              ))}
            </div>
            <p className="quiet">
              {t(
                strings.studioEditor
                  .feedbackStaysWithThisPieceSuggestionsUseLocalInfe,
              )}
            </p>
            {unsupportedScope && (
              <p role="status">{t(strings.studioEditor.scopeHint)}</p>
            )}
            <div className="rvSubmit">
              <button
                className="primary"
                disabled={
                  w.busy ||
                  !message.trim() ||
                  ambiguous ||
                  running ||
                  unsupportedScope
                }
                onClick={() => submit("generate")}
              >
                {t(strings.studioEditor.suggestChanges)}
              </button>
              <button
                className="outline"
                disabled={w.busy || !message.trim() || ambiguous}
                onClick={() => submit("saved")}
              >
                {t(strings.studioEditor.saveFeedback)}
              </button>
            </div>
            <label className="takeCount">
              <input
                type="checkbox"
                checked={count === 2}
                onChange={(e) => setCount(e.target.checked ? 2 : 1)}
              />
              {t(strings.studioEditor.requestTwoTakes)}
            </label>
            {(p.runId || p.source) && (
              <label className="takeCount">
                <input
                  type="checkbox"
                  checked={newBrief}
                  onChange={(e) => setNewBrief(e.target.checked)}
                />
                {t(
                  strings.studioEditor
                    .useTheCurrentBriefVoiceAndPrivateSourcesForANewLo,
                )}
              </label>
            )}
            {r && (
              <div className="rvNote" role="status">
                {r.error ||
                  (running
                    ? t(strings.studioEditor.preparingSuggestions)
                    : r.status === "saved"
                      ? t(strings.studioEditor.feedbackSaved)
                      : t(status[r.status]))}
                {running && (
                  <>
                    <Link to={path(p.id)}>
                      {t(strings.studioEditor.keepWriting)}
                    </Link>
                    {r.status === "queued" && (
                      <button onClick={() => decide("cancel")}>
                        {t(strings.studioEditor.cancelRequest)}
                      </button>
                    )}
                  </>
                )}
              </div>
            )}
          </>
        )}
        {requests.error && <p role="alert">{requests.error.message}</p>}
        {!!requests.data?.length && (
          <details open={view === "takes"}>
            <summary>
              {t(strings.studioEditor.earlierFeedback)} {requests.data.length}
            </summary>
            {requests.data.map((item) => (
              <div key={item.id} className="rvOld">
                <Link to={path(p.id, feedbackUrl(item.id))}>
                  {stamp(item.createdAt)} · {t(status[item.status])}
                </Link>
                {item.message}
              </div>
            ))}
          </details>
        )}
      </section>
      <section className="rvSheet">
        <span className="tag">
          {p.format} / {words(p.text)} {t(strings.studioEditor.words)}
        </span>
        <h2>{p.title}</h2>
        {reviewing ? (
          <Diff
            key={version}
            w={w}
            request={r}
            input={{
              requestId: r.id,
              version,
              candidate: r.version === version ? r.editedCandidate : undefined,
            }}
          />
        ) : (
          <>
            <div className="rvRow">
              <label htmlFor="rvText">
                {t(strings.studioEditor.editByHand)}
              </label>
              <button
                className="outline"
                disabled={w.busy || ambiguous || p.text === manual}
                onClick={() => submit("manual")}
              >
                {t(strings.studioEditor.reviewChanges)}
              </button>
            </div>
            <textarea
              id="rvText"
              dir="auto"
              className="rvProse"
              rows={14}
              value={manual}
              onChange={(e) => {
                setManual(e.target.value);
              }}
            />
          </>
        )}
        <p className="quiet">
          {t(
            strings.studioEditor
              .yourWorkingDraftStaysIntactUntilYouAcceptChangesT,
          )}
        </p>
      </section>
    </div>
  );
}
