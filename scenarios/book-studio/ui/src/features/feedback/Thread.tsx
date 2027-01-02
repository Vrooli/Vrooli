import { FileText } from "lucide-react";
import { useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";

import {
  attachmentUrl,
  fetchPropagation,
  fetchVerification,
  type Finding,
  type Flag,
  type Propagation,
  type QualityConfig,
  type Verification,
} from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { usePatchFinding, usePatchFlag } from "../../hooks/useStudioData";
import { formatDate } from "../../i18n/format";
import { useTranslation } from "../../i18n";
import { formatBytes } from "../../lib/bookFormat";
import { closedFlagStatuses, closedStatuses } from "../concepts/closedStatuses";
import { facetLabels, orderedRatings, ratingAspects } from "./aspects";
import { AssessorMark } from "./AssessorMark";
import { leafForMark, type Leaf } from "./leaves";
import { MarkThumb } from "./MarkThumb";
import { useReviewSession } from "./session";

/** Longer than this, a flag's text is cut to a few lines until asked for. */
const FLAG_PREVIEW_LENGTH = 140;

const UNFILED_FACET = "other";

/** The actor the API records for the operator working in this UI. */
const OPERATOR_ACTOR = "local";

function label(options: readonly { id: string; label: string }[], id: string | null | undefined): string {
  if (!id) return "";
  return options.find((option) => option.id === id)?.label ?? id;
}

function stamp(value: string | undefined): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : formatDate(date, { day: "numeric", month: "short", year: "numeric" });
}

interface ThreadProps {
  findings: readonly Finding[];
  /** Every flag in the ledger: the ones on this edition, and the ones this edition's feedback raised elsewhere. */
  flags: readonly Flag[];
  editionId: string;
  config: QualityConfig;
  leaves: readonly Leaf[];
}

/**
 * The conversation about one exact edition, oldest first so the newest
 * message sits just above the text box. Things other books' feedback says to
 * check here come first, because they are waiting on the operator.
 */
export function Thread({ findings, flags, editionId, config, leaves }: ThreadProps) {
  const { t } = useTranslation();
  const closed = closedStatuses(config);
  const flagClosed = closedFlagStatuses(config);
  const here = flags.filter((flag) => flag.edition_id === editionId);
  const toCheck = here.filter((flag) => !flagClosed.has(flag.status));
  const settled = here.filter((flag) => flagClosed.has(flag.status));
  const ordered = [...findings].sort((a, b) => a.created_at.localeCompare(b.created_at));

  return (
    <div className="thread" data-testid={selectors.feedback.thread}>
      {toCheck.length > 0 && (
        // Open while they are all there is to read; folded to one line once the operator has their own messages below.
        <details className="thread-flags" open={ordered.length === 0 ? true : undefined} data-testid={selectors.feedback.flags}>
          <summary className="thread-flags-summary">
            <span className="studio-eyebrow">{t(strings.feedback.flagsHeading, { count: toCheck.length })}</span>
          </summary>
          <p className="studio-muted">{t(strings.feedback.flagsExplain)}</p>
          <ul className="thread-list">
            {toCheck.map((flag) => <li key={flag.id}><FlagEntry flag={flag} config={config} closed={false} /></li>)}
          </ul>
        </details>
      )}
      {settled.length > 0 && (
        <details className="thread-flags" data-settled="true">
          <summary className="thread-flags-summary">
            <span className="studio-eyebrow">{t(strings.feedback.flagsSettled, { count: settled.length })}</span>
          </summary>
          <ul className="thread-list">
            {settled.map((flag) => <li key={flag.id}><FlagEntry flag={flag} config={config} closed /></li>)}
          </ul>
        </details>
      )}
      {ordered.length === 0
        ? (
          <div className="thread-empty">
            <p className="thread-empty-title">{t(strings.feedback.emptyTitle)}</p>
            <p className="studio-muted">{t(strings.feedback.emptyBody)}</p>
          </div>
        )
        : (
          <ol className="thread-list" aria-label={t(strings.feedback.threadLabel)}>
            {ordered.map((finding) => (
              <li key={finding.id}>
                <Message finding={finding} raised={flags.filter((flag) => flag.finding_id === finding.id)} config={config} closed={closed.has(finding.status)} leaves={leaves} />
              </li>
            ))}
          </ol>
        )}
    </div>
  );
}

interface MessageProps {
  finding: Finding;
  /** Flags this message raised on other books. */
  raised: readonly Flag[];
  config: QualityConfig;
  closed: boolean;
  leaves: readonly Leaf[];
}

function Message({ finding, raised, config, closed, leaves }: MessageProps) {
  const { t } = useTranslation();
  const session = useReviewSession();
  const patch = usePatchFinding();
  const [more, setMore] = useState(false);
  const [related, setRelated] = useState<Propagation | "loading" | "error" | null>(null);
  const [verification, setVerification] = useState<Verification | "loading" | "error" | null>(null);

  function loadRelated() {
    setRelated("loading");
    fetchPropagation(finding.id).then(setRelated).catch(() => { setRelated("error"); });
  }
  function verify() {
    setVerification("loading");
    fetchVerification(finding.id).then(setVerification).catch(() => { setVerification("error"); });
  }
  function link(editionId: string) {
    const linked = Array.from(new Set([...finding.linked_editions, editionId])).sort();
    patch.mutate({ id: finding.id, patch: { linked_editions: linked } });
  }

  const ratings = orderedRatings(ratingAspects(config, t(strings.feedback.overall)), finding.ratings);
  // "Other" is where a message lands when nothing says what it is about; saying so adds nothing.
  const filed = facetLabels(config, finding.facets.filter((facet) => facet !== UNFILED_FACET));
  const byOperator = finding.assessor ? finding.assessor === "operator" : !finding.actor || finding.actor === OPERATOR_ACTOR;

  return (
    <article className="message" data-closed={closed} data-verdict={finding.decision ?? undefined} data-testid={selectors.feedback.finding}>
      <header className="message-head">
        {finding.decision && <span className="message-verdict" data-verdict={finding.decision}>{label(config.decisions, finding.decision)}</span>}
        <span className="message-when">{stamp(finding.created_at)}</span>
        {!byOperator && <span className="message-who"><AssessorMark assessor="ai" />{t(strings.feedback.fromActor, { actor: finding.actor ?? "" })}</span>}
        <label className="message-status">
          <span className="studio-visually-hidden">{t(strings.feedback.statusLabel)}</span>
          <Select
            variant="toolbar"
            value={finding.status}
            disabled={patch.isPending}
            onValueChange={(status) => { patch.mutate({ id: finding.id, patch: { status } }); }}
            options={config.statuses.map((item) => ({ value: item.id, label: item.label }))}
          />
        </label>
      </header>

      {ratings.length > 0 && (
        <ul className="message-ratings" aria-label={t(strings.feedback.ratings)}>
          {ratings.map(({ aspect, value }) => (
            <li key={aspect.id}><span className="message-score">{value}</span>{aspect.label}</li>
          ))}
        </ul>
      )}

      {finding.statement && <p className="message-text">{finding.statement}</p>}

      {finding.marks.length > 0 && (
        <ul className="message-marks">
          {finding.marks.map((mark, index) => {
            const leaf = leafForMark(leaves, mark);
            return (
              <li key={mark.id ?? index}>
                <MarkThumb
                  mark={mark}
                  leaf={leaf}
                  src={mark.crop_attachment_id ? attachmentUrl(mark.crop_attachment_id) : null}
                  onOpen={leaf ? () => { session.showMark(leaf.id, mark); } : undefined}
                />
              </li>
            );
          })}
        </ul>
      )}

      {finding.attachments.length > 0 && (
        <ul className="message-files">
          {finding.attachments.map((file) => (
            <li key={file.id}>
              {/* A picture opens beside the page; anything else is saved, because the server will not render it in place. */}
              <a className="message-file" href={attachmentUrl(file.id)} {...(file.media_type.startsWith("image/") ? { target: "_blank", rel: "noreferrer" } : { download: file.name })}>
                <FileText aria-hidden="true" />
                <span className="message-file-name">{file.name}</span>
                <span className="studio-muted">{formatBytes(file.size)}</span>
              </a>
            </li>
          ))}
        </ul>
      )}

      <footer className="message-foot">
        {filed.length > 0 && <span>{t(strings.feedback.filedUnder, { aspects: filed.join(", ") })}</span>}
        {raised.length > 0 && <span className="message-raised">{t(strings.feedback.raisedFlags, { count: raised.length })}</span>}
        <button type="button" className="studio-text-link message-more" aria-expanded={more} onClick={() => { setMore((open) => !open); }}>
          {t(more ? strings.feedback.lessDetail : strings.feedback.moreDetail)}
        </button>
      </footer>

      {more && (
        <div className="message-detail">
          {raised.length > 0 && (
            <ul className="message-raised-list">
              {raised.map((flag) => (
                <li key={flag.id}>
                  <span className="message-raised-title">{flag.edition_title ?? flag.edition_id.slice(0, 8)}{flag.edition_version ? <span className="studio-mono"> {flag.edition_version}</span> : null}</span>
                  {flag.why && <span className="studio-muted">{flag.why}</span>}
                </li>
              ))}
            </ul>
          )}
          <label className="studio-field message-field">{t(strings.feedback.severityLabel)}
            <Select
              variant="compact"
              value={finding.severity}
              disabled={patch.isPending}
              onValueChange={(severity) => { patch.mutate({ id: finding.id, patch: { severity } }); }}
              options={config.severities.map((item) => ({ value: item.id, label: item.label }))}
            />
          </label>
          {finding.desired_outcome && <p className="message-note"><span className="studio-eyebrow">{t(strings.feedback.desiredLabel)}</span> {finding.desired_outcome}</p>}
          {finding.root_cause?.class && (
            <p className="studio-muted message-note">
              {t(strings.feedback.causeLine, { cause: label(config.root_cause_classes, finding.root_cause.class) })}
              {finding.root_cause.shared_entity ? <span className="studio-mono"> {finding.root_cause.shared_entity}</span> : null}
            </p>
          )}
          <div className="message-actions">
            <Button shape="square" variant="ghost" size="sm" pending={related === "loading"} onClick={loadRelated}>{t(strings.feedback.relatedAction)}</Button>
            {finding.fix_edition_id && <Button shape="square" variant="ghost" size="sm" pending={verification === "loading"} onClick={verify}>{t(strings.feedback.verifyAction)}</Button>}
          </div>
          {related === "error" && <p className="studio-notice" data-tone="error" role="alert">{t(strings.feedback.relatedError)}</p>}
          {related !== null && related !== "loading" && related !== "error" && (
            <div className="message-related" data-testid={selectors.feedback.related}>
              <p className="studio-eyebrow">{t(strings.feedback.relatedHeading, { count: related.count })}</p>
              {related.candidates.length === 0
                ? <p className="studio-muted">{t(strings.feedback.relatedEmpty)}</p>
                : (
                  <ul className="message-related-list">
                    {related.candidates.map((candidate) => {
                      const linked = finding.linked_editions.includes(candidate.edition_id);
                      return (
                        <li key={candidate.edition_id}>
                          <span className="message-raised-title">{candidate.title} <span className="studio-mono">{candidate.version}</span></span>
                          <span className="studio-muted">{candidate.why}</span>
                          <Button shape="square" variant="ghost" size="xs" disabled={linked || patch.isPending} onClick={() => { link(candidate.edition_id); }}>
                            {t(linked ? strings.feedback.relatedLinked : strings.feedback.relatedLink)}
                          </Button>
                        </li>
                      );
                    })}
                  </ul>
                )}
            </div>
          )}
          {verification === "error" && <p className="studio-notice" data-tone="error" role="alert">{t(strings.feedback.verifyError)}</p>}
          {verification !== null && verification !== "loading" && verification !== "error" && (
            <div className="message-related">
              <p className="studio-eyebrow">{t(strings.feedback.verifyHeading)}</p>
              <p>{verification.diff_summary ?? verification.note ?? verification.status}</p>
              <ul className="message-checks">
                {verification.checks.map((check) => (
                  <li key={check.id} data-passed={check.passed}>
                    <span>{check.passed ? t(strings.feedback.checkPassed) : t(strings.feedback.checkFailed)}</span> {check.detail}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
      {patch.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.feedback.saveError)}</p>}
    </article>
  );
}

function FlagEntry({ flag, config, closed }: { flag: Flag; config: QualityConfig; closed: boolean }) {
  const { t } = useTranslation();
  const patch = usePatchFlag();
  const flagClosed = closedFlagStatuses(config);
  const [note, setNote] = useState("");
  const [whole, setWhole] = useState(false);
  const [noting, setNoting] = useState(false);
  const statuses = config.flag_statuses ?? [];
  const facets = facetLabels(config, flag.finding_facets ?? (flag.finding_facet ? [flag.finding_facet] : []));
  const statement = flag.finding_statement ?? flag.finding_title ?? flag.finding_id;
  // A flag starts with a stock note; only what someone wrote since is worth showing.
  const touched = Boolean(flag.updated_at) && flag.updated_at !== flag.created_at;
  const operatorNote = flag.resolution_note ?? (touched ? flag.note : "");
  return (
    <article className="message message-flag" data-closed={closed} data-testid={selectors.feedback.flag}>
      <header className="message-head">
        <span className="message-verdict" data-verdict="flag">{facets.join(", ") || t(strings.feedback.flagBadge)}</span>
        {flag.source_edition_title && <span className="message-who">{t(strings.feedback.flagFrom, { title: flag.source_edition_title })}</span>}
        <span className="message-when">{stamp(flag.created_at)}</span>
      </header>
      <p className="message-text" data-clamped={!whole}>{statement}</p>
      {(statement.length > FLAG_PREVIEW_LENGTH || Boolean(flag.why)) && (
        <button type="button" className="studio-text-link message-more" aria-expanded={whole} onClick={() => { setWhole((open) => !open); }}>
          {t(whole ? strings.feedback.showLess : strings.feedback.showAll)}
        </button>
      )}
      {whole && flag.why && <p className="studio-muted message-note">{t(strings.feedback.flagWhy, { why: flag.why })}</p>}
      <div className="message-actions">
        <label className="message-status">
          <span className="studio-visually-hidden">{t(strings.feedback.flagStatusLabel)}</span>
          <Select
            variant="compact"
            value={flag.status}
            disabled={patch.isPending || statuses.length === 0}
            onValueChange={(status) => {
              const text = note.trim();
              patch.mutate({
                id: flag.id,
                patch: { status, ...(text ? (flagClosed.has(status) ? { resolution_note: text } : { note: text }) : {}) },
              });
            }}
            options={statuses.map((item) => ({ value: item.id, label: item.label }))}
          />
        </label>
        {!noting && (
          <button type="button" className="studio-text-link message-more" onClick={() => { setNoting(true); }}>{t(strings.feedback.flagAddNote)}</button>
        )}
      </div>
      {noting && (
        <label className="message-flag-note">
          <span className="studio-visually-hidden">{t(strings.feedback.flagNoteLabel)}</span>
          <Input value={note} placeholder={t(strings.feedback.flagNotePlaceholder)} onChange={(event) => { setNote(event.target.value); }} />
        </label>
      )}
      {operatorNote && <p className="studio-muted message-note">{operatorNote}</p>}
      {patch.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.feedback.saveError)}</p>}
    </article>
  );
}
