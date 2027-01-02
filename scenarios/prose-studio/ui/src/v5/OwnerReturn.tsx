import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { desk, deskKeys, type Piece } from "./desk";
import { piecePath, path, fetchPiece } from "./editor/data";
import type { Workspace } from "./editor/useDraft";

import "./styles/ownerReturn.css";

const copy = strings.ownerReturn;
function sourceChanged(error: unknown) {
  return error instanceof Error && "status" in error && error.status === 409;
}

type Target = {
  kind: "section" | "content-desk" | "";
  sourceId: string;
  documentId?: string;
  baseId: string;
  digest: string;
};
type Preview = { target: Target; text: string };

export function ContentIntake() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const cache = useQueryClient();
  const [params] = useSearchParams();
  const [id, setID] = useState(params.get("draftId") || "");
  const endpoint = "/content-desk/" + encodeURIComponent(id.trim());
  const preview = useMutation({ mutationFn: () => desk<Preview>(endpoint) });
  const open = useMutation({
    mutationFn: (target: Target) => desk<Piece>(endpoint, "POST", target),
    onSuccess: async (piece) => {
      await cache.invalidateQueries({ queryKey: deskKeys.all });
      await navigate(path(piece.id));
    },
  });
  const error = preview.error || open.error;
  return (
    <details className="owner-intake" open={!!params.get("draftId")}>
      <summary>{t(copy.open)}</summary>
      <p className="quiet">{t(copy.hint)}</p>
      <label>
        {t(copy.id)}
        <input
          value={id}
          disabled={open.isPending || preview.isPending}
          onChange={(e) => {
            setID(e.target.value);
            preview.reset();
            open.reset();
          }}
        />
      </label>
      <button
        className="outline"
        disabled={!id.trim() || open.isPending || preview.isPending}
        onClick={() => {
          open.reset();
          preview.mutate();
        }}
      >
        {t(copy.check)}
      </button>
      {error && (
        <p role="alert">
          {sourceChanged(error) ? t(copy.changed) : error.message}
        </p>
      )}
      {preview.data && (
        <>
          <p>
            {t(copy.revision)} {preview.data.target.baseId}
          </p>
          <textarea
            rows={5}
            aria-label={t(copy.body)}
            readOnly
            value={preview.data.text}
          />
          <button
            className="primary"
            disabled={open.isPending}
            onClick={() => open.mutate(preview.data.target)}
          >
            {t(copy.privateCopy)}
          </button>
        </>
      )}
    </details>
  );
}

export function ReturnToOwner({ w }: { w: Workspace }) {
  const { t } = useTranslation();
  const p = w.piece;
  const endpoint = piecePath(p.id);
  const query = useQuery({
    queryKey: [...deskKeys.piece(p.id), "destination"],
    queryFn: () => desk<Target>(endpoint + "/destination"),
    retry: false,
  });
  const [consent, setConsent] = useState("");
  const [message, setMessage] = useState("");
  const target = query.data;
  if (query.isError)
    return (
      <p role="alert">
        {t(copy.unavailable)}{" "}
        <button onClick={() => void query.refetch()}>{t(copy.retry)}</button>
      </p>
    );
  if (!target?.kind) return null;
  const section = target.kind === "section";

  const token = JSON.stringify([p.id, p.generation, target.baseId]);
  function send() {
    if (!target || consent !== token) return;
    setConsent("");
    setMessage("");
    w.run(async (current) => {
      if (current.generation !== p.generation || current.text !== p.text) {
        setMessage(t(copy.review));
        return;
      }
      try {
        const returned = await desk<Target>(
          endpoint + "/return",
          "POST",
          { target, consent: true },
          current.generation,
        );
        setMessage(t(copy.returned, { id: returned.baseId }));
      } catch (e) {
        setMessage(
          sourceChanged(e)
            ? t(copy.changed)
            : e instanceof Error
              ? e.message
              : t(copy.failed),
        );
      } finally {
        w.commit(await fetchPiece(p.id));
        await query.refetch();
      }
    });
  }
  return (
    <section className="owner-return">
      <h3>{t(section ? copy.docTitle : copy.draftTitle)}</h3>
      <details>
        <summary>
          {t(copy.revision)} · {target.baseId.slice(0, 8)}
        </summary>
        <p className="quiet">
          {target.documentId && (
            <>
              {t(copy.document)} {target.documentId}
              <br />
            </>
          )}
          {t(copy.original)} {target.sourceId} · {t(copy.revision)}{" "}
          {target.baseId}
        </p>
      </details>
      <label className="return-consent">
        <input
          type="checkbox"
          checked={consent === token}
          disabled={w.busy || w.dirty}
          onChange={(e) => setConsent(e.target.checked ? token : "")}
        />{" "}
        {t(section ? copy.docConsent : copy.draftConsent)}
      </label>
      <div className="row">
        <button
          className="outline"
          disabled={w.busy || w.dirty || consent !== token || !p.text.trim()}
          onClick={send}
        >
          {t(copy.send)}
        </button>

        {!section && (
          <Link
            to={
              "/new?mode=import&draftId=" + encodeURIComponent(target.sourceId)
            }
          >
            {t(copy.current)}
          </Link>
        )}
      </div>
      {message && <p role="status">{message}</p>}
    </section>
  );
}
