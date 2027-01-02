import { LinksInDraft, OriginalEvidence, SourceText } from "./Sources";
import { DraftVoice } from "../training/DraftVoice";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState, useRef, useEffect } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { studioApi } from "../../api/studio";
import type { Project, Note } from "../desk";
import type { Workspace } from "./useDraft";
import { fetchPiece, path, unique } from "./data";
import { AuthorChecks } from "./AuthorChecks";

type Props = { w: Workspace; tab: string; project: Project; selection: string };
export function Margin({ w, tab, project, selection }: Props) {
  const { t } = useTranslation();

  const { piece: p } = w;
  const [adding, setAdding] = useState(false);
  const [line, setLine] = useState("");
  const [message, setMessage] = useState("");
  const [peer, setPeer] = useState("");
  const [replacement, setReplacement] = useState("");

  const voice = useQuery({
    queryKey: ["voice", p.voice],
    queryFn: () => studioApi.voice(p.voice ?? ""),
    enabled: tab === "Voice" && !!p.voice,
  });
  const ambiguous = !!line && !unique(p.text, line);
  const persisted = w.saved;
  const currentChecks = persisted.currentChecks?.length
    ? [{ text: persisted.text, checks: persisted.currentChecks }]
    : undefined;
  return (
    <div id="marginbody">
      {tab === "Checks" ? (
        <>
          <AuthorChecks
            text={p.text}
            savedChecks={currentChecks}
            savedText={persisted.text}
            runId={p.runId}
          />
          <Link className="pfLink" to={path(p.id, "proof")}>
            <span>
              {t(strings.studioEditor.proofThisPiece)}
              <small>
                {t(strings.studioEditor.readEachSuggestionInContext)}
              </small>
            </span>
            →
          </Link>
          {[
            t(strings.studioEditor.aiDetection),
            t(strings.studioEditor.factsAndEvidence),
            t(strings.studioEditor.continuity),
            t(strings.studioEditor.spellingAndGrammar),
            t(strings.studioEditor.rhythm),
            t(strings.studioEditor.finalRead2),
          ].map((label, i) => (
            <Link
              className="edRow"
              key={label}
              to={path(
                p.id,
                "proof?mode=" +
                  String(
                    [
                      "AI",
                      "Evidence",
                      "Continuity",
                      "Language",
                      "Rhythm",
                      "Return",
                    ][i],
                  ),
              )}
            >
              {label}
              <span className="edEnd">→</span>
            </Link>
          ))}
          <p className="edInfo">
            {t(
              strings.studioEditor
                .readingLevelEstimatesUseEnglishSyllablesReadingTi,
            )}
          </p>
        </>
      ) : tab === "Voice" ? (
        <>
          <span className="tag">{t(strings.studioEditor.voiceReference)}</span>
          <h3>{p.voice || t(strings.studioEditor.noVoiceSelected)}</h3>
          {voice.error && <p role="alert">{voice.error.message}</p>}
          {voice.data?.exemplars?.map((example) => (
            <div className="quote" key={example}>
              {example}
            </div>
          ))}
          <p>{voice.data?.directives?.join(" ")}</p>
          <Link className="outline" to={path(p.id, "brief")}>
            {t(strings.studioEditor.chooseAVoice)}
          </Link>
          <Link to="/settings/voices">
            {t(strings.studioEditor.voiceReferences)}
          </Link>
          <DraftVoice pieceId={p.id} key={p.id} />
        </>
      ) : tab === "Sources" ? (
        <>
          <LinksInDraft text={p.text} />
          <hr />
          <span className="tag">{t(strings.studioEditor.privateMaterial)}</span>
          <div className="quote">
            <SourceText
              text={p.source || t(strings.studioEditor.noMaterialAttached)}
            />
          </div>
          <OriginalEvidence runId={p.runId} />
          <hr />
          <Link className="outline" to={path(p.id, "brief")}>
            {t(strings.studioEditor.editSources)}
          </Link>
          <Link to={path(p.id, "proof?mode=Evidence")}>
            {t(strings.studioEditor.checkFigures)}
          </Link>
        </>
      ) : tab === "Edit" ? (
        <>
          <h3>{t(strings.studioEditor.tryADifferentLine)}</h3>
          <label>
            {t(strings.studioEditor.selectAPassageOrPasteItHere)}
            <textarea
              rows={3}
              value={line || selection}
              onChange={(e) => setLine(e.target.value)}
            />
          </label>
          <label>
            {t(strings.studioEditor.replacement)}
            <textarea
              rows={4}
              value={replacement}
              onChange={(e) => setReplacement(e.target.value)}
            />
          </label>
          <button
            className="primary"
            disabled={!unique(p.text, line || selection)}
            onClick={() =>
              w.propose(
                p.text.replace(line || selection, () => replacement),
                t(strings.studioEditor.manualEdit),
                line || selection,
              )
            }
          >
            {t(strings.studioEditor.tryAsANewTake)}
          </button>
          <Link to={path(p.id, "takes")}>
            {t(strings.studioEditor.fullDrafts)}
          </Link>
          <p className="quiet">
            {t(strings.studioEditor.thePassageMustAppearExactlyOnce)}
          </p>
        </>
      ) : (
        <>
          {adding ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                w.save(
                  "/notes",
                  { quote: line, text: message, peerId: peer },
                  () => {
                    setAdding(false);
                    setLine("");
                    setMessage("");
                    setPeer("");
                  },
                );
              }}
            >
              <label>
                {t(strings.studioEditor.anchorPassage)}
                <textarea
                  rows={2}
                  value={line}
                  onChange={(e) => setLine(e.target.value)}
                />
              </label>
              {ambiguous && (
                <p role="alert">
                  {t(strings.studioEditor.chooseAUniquePassage)}
                </p>
              )}
              <label>
                {t(strings.studioEditor.whatNeedsAttention)}
                <textarea
                  rows={4}
                  value={message}
                  onChange={(e) => setMessage(e.target.value)}
                />
              </label>
              <label>
                {t(strings.studioEditor.relatedPiece)}
                <select value={peer} onChange={(e) => setPeer(e.target.value)}>
                  <option value="">
                    {t(strings.studioEditor.thisPieceOnly)}
                  </option>
                  {project.pieces
                    .filter((other) => other.id !== p.id && !other.cut)
                    .map((other) => (
                      <option key={other.id} value={other.id}>
                        {other.title}
                      </option>
                    ))}
                </select>
              </label>
              <button
                className="primary"
                disabled={!message.trim() || ambiguous || w.busy}
              >
                {t(strings.studioEditor.pinToManuscript)}
              </button>
              <button type="button" onClick={() => setAdding(false)}>
                {t(strings.studioEditor.cancel)}
              </button>
            </form>
          ) : (
            <>
              {!p.openNotes && (
                <span className="tag">
                  {t(strings.studioEditor.noOpenNotes)}
                </span>
              )}
              {p.notes
                .filter((n) => !n.resolved)
                .map((n) => (
                  <NoteCard key={n.id} n={n} w={w} project={project} />
                ))}
              <button
                onClick={() => {
                  setLine(selection);
                  setAdding(true);
                }}
              >
                {t(strings.studioEditor.addANote)}
              </button>
              <Link to={path(p.id, "proof")}>
                {t(strings.studioEditor.proofThisPiece2)}
              </Link>
              {p.notes
                .filter((n) => n.resolved)
                .map((n) => (
                  <NoteCard key={n.id} n={n} w={w} project={project} />
                ))}
            </>
          )}
        </>
      )}
    </div>
  );
}

function NoteCard({
  n,
  w,
  project,
}: {
  n: Note;
  w: Workspace;
  project: Project;
}) {
  const { t } = useTranslation();

  const [params] = useSearchParams();
  const card = useRef<HTMLElement>(null);
  useEffect(() => {
    const item = card.current;
    const panel = item?.closest<HTMLElement>("#aside");
    if (params.get("note") !== n.id || !item || !panel) return;
    const bounds = panel.getBoundingClientRect();
    const rect = item.getBoundingClientRect();
    if (rect.top < bounds.top || rect.bottom > bounds.bottom)
      panel.scrollTop += rect.top - bounds.top;
  }, [params, n.id]);
  const [reason, setReason] = useState("");
  const [intent, setIntent] = useState(false);
  const peerId = n.peerId === w.piece.id ? n.pieceId : n.peerId;
  const peer = project.pieces.find((item) => item.id === peerId);
  const other = useQuery({
    queryKey: ["peer", peerId, peer?.generation],
    queryFn: () => fetchPiece(peerId ?? ""),
    enabled: !!peer && !n.resolved,
  });
  function decide() {
    w.save(
      "/notes/" + encodeURIComponent(n.id),
      { resolved: !n.resolved, reason: n.resolved ? n.reason : reason },
      undefined,
      "PATCH",
    );
  }
  return (
    <>
      <section className="pencil" ref={card}>
        <span className="tag">
          {n.resolved
            ? t(strings.studioEditor.decision)
            : peer
              ? t(strings.studioEditor.continuity)
              : t(strings.studioEditor.note)}
        </span>
        <h3>{n.text}</h3>
        {n.quote && (!peer || !n.anchored) && (
          <p className="quote">{n.quote}</p>
        )}
        {n.quote && !n.anchored && n.pieceId === w.piece.id && (
          <p>
            {t(
              strings.studioEditor.originalPassageChangedCheckTheCurrentWording,
            )}
          </p>
        )}
        {n.reason && <p>{n.reason}</p>}
        {peer && (
          <>
            <hr />
            <small>
              {peer.format} · {peer.title}
            </small>
            {other.error && <p>{other.error.message}</p>}
            {other.data && (
              <p className="quote">
                {other.data.text.slice(0, 190)}
                {other.data.text.length > 190 ? "…" : ""}
              </p>
            )}
            <Link to={path(peer.id, "write?tab=Notes")} className="link">
              {t(strings.studioEditor.readEditRelatedPiece)}
            </Link>
          </>
        )}
      </section>
      {intent && (
        <label>
          {t(strings.studioEditor.whyKeepThesePassages)}
          <textarea
            rows={3}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </label>
      )}
      <p className="row">
        <button
          className="primary"
          disabled={w.busy || (intent && !reason.trim())}
          onClick={decide}
        >
          {n.resolved
            ? t(strings.studioEditor.reopen)
            : intent
              ? t(strings.studioEditor.keepWithManuscript)
              : t(strings.studioEditor.resolve)}
        </button>
        {!n.resolved && (
          <button className="outline" onClick={() => setIntent(!intent)}>
            {intent
              ? t(strings.studioEditor.cancel)
              : t(strings.studioEditor.intentional)}
          </button>
        )}
      </p>
      <hr />
    </>
  );
}
