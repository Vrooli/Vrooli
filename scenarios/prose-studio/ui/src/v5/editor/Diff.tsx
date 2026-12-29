import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { desk, type Piece } from "../desk";
import {
  type Feedback,
  type Comparison,
  preview,
  fetchPiece,
  path,
  piecePath,
  requestPath,
} from "./data";
import type { Workspace } from "./useDraft";
type PickInput = { requestId?: string; version?: number; candidate?: string };
function compare(p: Piece, input: PickInput) {
  return desk<Comparison>(
    piecePath(p.id) + "/compare",
    "POST",
    input,
    p.generation,
  );
}
export function Diff({
  w,
  input,
  history,
  request,
}: {
  w: Workspace;
  input: PickInput;
  history?: string;
  request?: Feedback;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const query = useQuery({
    queryKey: ["compare", p.id, p.generation, input],
    queryFn: () => compare(p, input),
    refetchOnWindowFocus: false,
    retry: false,
  });
  const [tab, setTab] = useState("Changes");
  const [choice, setChoice] = useState<{ token: string; ids: string[] }>();
  const chain = useRef(Promise.resolve());
  const [problem, setProblem] = useState("");
  const cache = useQueryClient();
  const navigate = useNavigate();
  const diff = query.data;
  if (!diff)
    return (
      <p role="status">
        {query.error?.message ?? t(strings.studioEditor.opening)}
      </p>
    );
  const all = diff.hunks.map((h) => h.id);
  const ids =
    choice?.token === diff.token
      ? choice.ids
      : request?.token === diff.token && request.selected
        ? request.selected
        : history || diff.stale
          ? []
          : all;
  const selected = new Set(ids);
  const result = preview(diff, selected);
  const editable = !request || request.status === "available";
  function choose(next: string[], d: Comparison) {
    setChoice({ token: d.token, ids: next });
    if (request?.status === "available") {
      chain.current = chain.current
        .then(async () => {
          const updated = await desk<Feedback>(
            requestPath(request.id) + "/decisions",
            "POST",
            {
              action: "select",
              version: input.version,
              candidate: input.candidate,
              selected: next,
              token: d.token,
            },
            p.generation,
            crypto.randomUUID(),
          );
          cache.setQueryData(["feedback", request.id], updated);
          setProblem("");
        })
        .catch((err: unknown) => setProblem(String(err)));
    }
  }
  function apply(d: Comparison) {
    w.run(async (current) => {
      await chain.current;
      let r = request,
        token = d.token,
        selectedIds = ids,
        version = input.version;
      if (!r) {
        // A selective restore is a manual proposal. Freeze the chosen result
        // and verify that its fresh comparison still has the same preview.
        r = await desk<Feedback>(
          piecePath(p.id) + "/requests",
          "POST",
          {
            candidate: result,
            message: t(strings.studioEditor.restoreFeedback, {
              label: history ?? "",
            }),
          },
          current.generation,
          crypto.randomUUID(),
        );
        const next = await fetchPiece(p.id);
        w.commit(next);
        if (next.text !== d.currentText || next.generation !== r.generation)
          throw new Error(
            t(strings.studioEditor.theWorkingCopyChangedCompareAgain),
          );
        version = 1;
        const frozen = await compare(next, { requestId: r.id, version });
        if (frozen.stale || frozen.preview !== result)
          throw new Error(
            t(strings.studioEditor.thePreviewChangedCompareAgain),
          );
        token = frozen.token;
        selectedIds = frozen.hunks.map((h) => h.id);
        current = next;
      }
      const applied = await desk<Feedback>(
        requestPath(r.id) + "/decisions",
        "POST",
        {
          action: "apply",
          version,
          selected: selectedIds,
          token,
          candidate: request ? input.candidate : undefined,
        },
        current.generation,
        crypto.randomUUID(),
      );
      cache.setQueryData(["feedback", r.id], applied);
      w.commit(await fetchPiece(p.id));
      await navigate(path(p.id), {
        state: { receipt: ids.length, revision: r.baseId },
      });
    });
  }
  return (
    <>
      {diff.stale && (
        <section className="rvNote">
          <strong>{t(strings.studioEditor.thisDraftHasChanged)}</strong>{" "}
          {t(
            strings.studioEditor
              .compareTheOriginalCurrentAndProposedTextChooseEdi,
          )}{" "}
          <details>
            <summary>{t(strings.studioEditor.originalBase)}</summary>
            {diff.baseText}
          </details>
          <details>
            <summary>{t(strings.studioEditor.currentDraft)}</summary>
            {diff.currentText}
          </details>
          <details>
            <summary>{t(strings.studioEditor.proposal)}</summary>
            {diff.candidate}
          </details>
        </section>
      )}
      <div id="rvTools">
        {all.length ? (
          <>
            <div className="rvRow">
              <div className="rvTabs">
                {Object.entries({
                  Changes: strings.studioEditor.changes,
                  Clean: history
                    ? strings.studioEditor.savedText
                    : strings.studioEditor.proposal,
                  Preview: strings.studioEditor.preview,
                }).map(([label, key]) => (
                  <button
                    key={label}
                    aria-pressed={tab === label}
                    onClick={() => setTab(label)}
                  >
                    {t(key)}
                  </button>
                ))}
              </div>
              {editable && (
                <button
                  className="rvAll"
                  onClick={() =>
                    choose(ids.length === all.length ? [] : all, diff)
                  }
                >
                  {ids.length === all.length
                    ? t(strings.studioEditor.clearAll)
                    : t(strings.studioEditor.selectAll)}
                </button>
              )}
            </div>
            {tab === "Changes" && (
              <div className="rvKey">
                <span>{t(strings.studioEditor.workingText)}</span>
                <span>
                  {history
                    ? t(strings.studioEditor.savedText)
                    : t(strings.studioEditor.proposed)}
                </span>
                {editable &&
                  (history
                    ? t(strings.studioEditor.selectEditsToRestore)
                    : t(strings.studioEditor.selectEditsToKeep))}
              </div>
            )}
          </>
        ) : (
          <p className="quiet">
            {t(strings.studioEditor.theTextMatchesYourWorkingDraft)}
          </p>
        )}
      </div>
      <div dir="auto" className="rvProse" id="rvDiff">
        {tab === "Preview" ? (
          result
        ) : tab !== "Changes" ? (
          diff.candidate
        ) : (
          <>
            {diff.hunks.map((h, i) => (
              <span key={h.id}>
                {diff.currentText.slice(diff.hunks[i - 1]?.end ?? 0, h.start)}
                <button
                  type="button"
                  className="rvChange"
                  aria-pressed={selected.has(h.id)}
                  disabled={!editable}
                  aria-label={t(strings.studioEditor.editChange, {
                    number: i + 1,
                    before: h.before,
                    after: h.after,
                  })}
                  onClick={() =>
                    choose(
                      selected.has(h.id)
                        ? ids.filter((id) => id !== h.id)
                        : [...ids, h.id],
                      diff,
                    )
                  }
                >
                  <b>{selected.has(h.id) ? "✓" : "+"}</b>
                  {h.before && <del>{markSpaces(h.before)}</del>}
                  {h.after && <ins>{markSpaces(h.after)}</ins>}
                </button>
              </span>
            ))}
            {diff.currentText.slice(
              diff.hunks[diff.hunks.length - 1]?.end ?? 0,
            )}
          </>
        )}
      </div>
      {problem && <p role="alert">{problem}</p>}
      {editable && all.length > 0 && (!history || ids.length > 0) && (
        <div id="rvFoot">
          <span aria-live="polite">
            {ids.length} {t(strings.studioEditor.of)} {all.length}{" "}
            {t(strings.studioEditor.selected)}
          </span>
          <button
            className="primary"
            disabled={w.busy || !ids.length}
            onClick={() =>
              diff.stale && tab !== "Preview" ? setTab("Preview") : apply(diff)
            }
          >
            {diff.stale && tab !== "Preview"
              ? t(strings.studioEditor.previewChanges)
              : history
                ? t(strings.studioEditor.applyToDraft)
                : t(strings.studioEditor.acceptChanges)}
          </button>
        </div>
      )}
    </>
  );
}
function markSpaces(s: string) {
  return s.trim()
    ? s
    : s.replace(/ /g, "␣").replace(/\n/g, "↵\n").replace(/\t/g, "⇥");
}
