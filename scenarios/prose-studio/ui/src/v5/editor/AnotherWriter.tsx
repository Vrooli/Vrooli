import { useRef, useState } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { Workspace } from "./useDraft";
import "./anotherWriter.css";

const labels = strings.studioEditor;

type PieceText = {
  format: string;
  brief?: string;
  source?: string;
  text: string;
};
type AssignmentCopy = {
  intro: string;
  formatLine: string;
  readerLine: string;
  sourceHeading: string;
  draftHeading: string;
  instructions: string;
  closing: string;
};

function buildAssignment(
  p: PieceText,
  include: { source: boolean; draft: boolean },
  copy: AssignmentCopy,
) {
  const source = p.source?.trim() ?? "";
  const draft = p.text.trim();
  return [
    copy.intro,
    [copy.formatLine, copy.readerLine].join("\n"),
    include.source && source
      ? [copy.sourceHeading, source].join("\n\n")
      : "",
    include.draft && draft
      ? [copy.draftHeading, draft].join("\n\n")
      : "",
    copy.instructions,
    copy.closing,
  ]
    .filter(Boolean)
    .join("\n\n");
}

export function AnotherWriter({ w }: { w: Workspace }) {
  const { t } = useTranslation();
  const p = w.piece;
  const [open, setOpen] = useState(false);
  const [includeSource, setIncludeSource] = useState(false);
  const [includeDraft, setIncludeDraft] = useState(false);
  const [returned, setReturned] = useState("");
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");
  const preview = useRef<HTMLTextAreaElement>(null);

  const source = p.source?.trim() ?? "";
  const draft = p.text.trim();
  const assignment = buildAssignment(
    p,
    { source: includeSource, draft: includeDraft },
    {
      intro: t(labels.anotherWriterAssignmentIntro),
      formatLine: t(labels.anotherWriterFormat, {
        format: p.format.trim() || t(labels.anotherWriterNotSpecified),
      }),
      readerLine: t(labels.anotherWriterReader, {
        brief: p.brief?.trim() || t(labels.anotherWriterNotSpecified),
      }),
      sourceHeading: t(labels.anotherWriterSourceHeading),
      draftHeading: t(labels.anotherWriterDraftHeading),
      instructions: t(labels.anotherWriterInstructions),
      closing: t(labels.anotherWriterReturn),
    },
  );

  function fallbackCopy() {
    preview.current?.focus();
    preview.current?.select();
    setNotice(t(labels.assignmentCopyFallback));
  }

  async function copyAssignment() {
    setNotice("");
    try {
      const clipboard = navigator.clipboard as Clipboard | undefined;
      if (!clipboard?.writeText) return fallbackCopy();
      await clipboard.writeText(assignment);
      setNotice(t(labels.assignmentCopied));
    } catch {
      fallbackCopy();
    }
  }

  function compare() {
    if (!returned.trim()) {
      setProblem(t(labels.anotherWriterEmpty));
      return;
    }
    if (returned.trim() === draft) {
      setProblem(t(labels.anotherWriterIdentical));
      return;
    }
    setProblem("");
    w.propose(returned, t(labels.anotherWriterManualMessage));
  }

  return (
    <details
      className="awSection"
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>{t(labels.workWithAnotherWriter)}</summary>
      <div className="awBody">
        <p className="awIntro">{t(labels.anotherWriterIntro)}</p>
        <fieldset className="awChoices">
          <legend>{t(labels.anotherWriterInclude)}</legend>
          <div className="awChecks">
            <label className="awCheck">
              <input
                type="checkbox"
                checked={includeSource}
                disabled={!source}
                onChange={(e) => setIncludeSource(e.target.checked)}
              />
              {t(labels.includeSourceText)}
            </label>
            <label className="awCheck">
              <input
                type="checkbox"
                checked={includeDraft}
                disabled={!draft}
                onChange={(e) => setIncludeDraft(e.target.checked)}
              />
              {t(labels.includeCurrentDraft)}
            </label>
          </div>
        </fieldset>
        <p className="awPrivacy">{t(labels.anotherWriterPrivacy)}</p>
        <label>
          {t(labels.writingAssignmentPreview)}
          <textarea
            ref={preview}
            className="awPreview"
            dir="auto"
            rows={14}
            readOnly
            value={assignment}
          />
        </label>
        <div className="awActions">
          <button type="button" className="outline" onClick={() => void copyAssignment()}>
            {t(labels.copyAssignment)}
          </button>
          {notice && (
            <p className="awStatus" role="status" aria-live="polite">
              {notice}
            </p>
          )}
        </div>
        <div className="awCompare">
          <label>
            {t(labels.returnedVersion)}
            <textarea
              dir="auto"
              rows={8}
              value={returned}
              onChange={(e) => {
                setReturned(e.target.value);
                setProblem("");
              }}
            />
          </label>
          <p className="quiet">{t(labels.returnedVersionHint)}</p>
          {problem && (
            <p className="awError" role="alert">
              {problem}
            </p>
          )}
          <button
            type="button"
            className="primary"
            disabled={w.busy || !returned.trim()}
            aria-busy={w.busy}
            onClick={compare}
          >
            {t(labels.compareReturnedVersion)}
          </button>
        </div>
      </div>
    </details>
  );
}
