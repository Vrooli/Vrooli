import { ChevronLeft } from "lucide-react";
import { useMemo } from "react";
import { Link } from "react-router-dom";

import type { ConceptSummary, TrustRow } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useCauses, useConcepts, useFlags, useQualityConfig, useTrust } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { humanizeId, shortId } from "../../lib/bookFormat";
import { closedFlagStatuses } from "../concepts/closedStatuses";
import "./ledger.css";

const TRUST_LABEL = {
  verified: strings.ledger.trustVerified,
  "audit-passed": strings.ledger.trustAuditPassed,
  experimental: strings.ledger.trustExperimental,
} as const;

function useConceptByEdition(): (editionId: string) => ConceptSummary | undefined {
  const concepts = useConcepts();
  const index = useMemo(() => {
    const map = new Map<string, ConceptSummary>();
    for (const concept of concepts.data?.concepts ?? []) {
      for (const editionId of concept.edition_ids) map.set(editionId, concept);
    }
    return map;
  }, [concepts.data]);
  return (editionId) => index.get(editionId);
}

interface EditionLinkProps {
  editionId: string;
  title?: string;
  version?: string;
  conceptFor: (editionId: string) => ConceptSummary | undefined;
}

function EditionLink({ editionId, title, version, conceptFor }: EditionLinkProps) {
  const concept = conceptFor(editionId);
  const text = `${title ?? concept?.title ?? shortId(editionId, 12)}${version ? ` ${version}` : ""}`;
  if (!concept) return <span>{text}</span>;
  const query = concept.featured_edition_id === editionId ? "" : `?edition=${editionId}`;
  return <Link className="studio-text-link" to={`/review/${concept.key}${query}`}>{text}</Link>;
}

/**
 * The cross-book view of feedback: which books other books' feedback has
 * flagged, which shared causes sit behind open feedback, and how far each
 * template and cover style can be trusted. It answers "do I have to repeat
 * this on every book?" with what the ledger already carried across.
 */
export function QualityLedger() {
  const { t } = useTranslation();
  const flags = useFlags();
  const causes = useCauses();
  const trust = useTrust();
  const config = useQualityConfig();
  const conceptFor = useConceptByEdition();
  const flagClosed = config.data ? closedFlagStatuses(config.data) : null;
  const openFlags = (flags.data ?? []).filter((flag) => !(flagClosed?.has(flag.status) ?? false));
  const facetLabel = (id: string | undefined) => config.data?.facets.find((facet) => facet.id === id)?.label ?? humanizeId(id);

  const trustTables = [
    { id: "templates", heading: t(strings.ledger.trustTemplates), rows: trust.data?.dimensions.templates?.items ?? [] },
    { id: "cover_styles", heading: t(strings.ledger.trustCoverStyles), rows: trust.data?.dimensions.cover_styles?.items ?? [] },
  ].filter((table) => table.rows.length > 0);

  return (
    <article className="studio-page ledger" aria-labelledby="ledger-title" data-testid={selectors.ledger.surface}>
      <Link className="studio-back" to="/review"><ChevronLeft aria-hidden="true" />{t(strings.studio.sections.review)}</Link>
      <header className="concept-head">
        <p className="slug">
          {trust.data && <span>{t(strings.ledger.totalEditions, { count: trust.data.totals.editions })}</span>}
          {trust.data && <span>{t(strings.ledger.totalOpen, { count: trust.data.totals.open_findings })}</span>}
          <span>{t(strings.ledger.totalFlags, { count: openFlags.length })}</span>
        </p>
        <h1 id="ledger-title" className="concept-title">{t(strings.ledger.title)}</h1>
        <p className="concept-subtitle">{t(strings.ledger.subtitle)}</p>
      </header>

      <section className="studio-section" aria-labelledby="ledger-flags" data-testid={selectors.ledger.flags}>
        <div className="studio-section-head"><h3 id="ledger-flags">{t(strings.ledger.flagsHeading)}</h3></div>
        <p className="studio-muted ledger-note">{t(strings.ledger.flagsNote)}</p>
        {flags.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.ledger.loadError)}</p>}
        {flags.isSuccess && openFlags.length === 0 && <p className="studio-muted">{t(strings.ledger.flagsEmpty)}</p>}
        {openFlags.length > 0 && (
          <ul className="ledger-rows">
            {openFlags.map((flag) => (
              <li key={flag.id} className="ledger-row">
                <span className="ledger-row-title"><EditionLink conceptFor={conceptFor} editionId={flag.edition_id} title={flag.edition_title} version={flag.edition_version} /></span>
                <span className="slug"><span>{(flag.finding_facets ?? [flag.finding_facet]).map(facetLabel).join(", ")}</span>{flag.finding_severity && <span>{flag.finding_severity}</span>}</span>
                <span className="ledger-row-body">{flag.finding_title ?? flag.finding_id}</span>
                {flag.why && <span className="studio-muted ledger-row-body">{flag.why}</span>}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="studio-section" aria-labelledby="ledger-causes" data-testid={selectors.ledger.causes}>
        <div className="studio-section-head"><h3 id="ledger-causes">{t(strings.ledger.causesHeading)}</h3></div>
        <p className="studio-muted ledger-note">{t(strings.ledger.causesNote)}</p>
        {causes.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.ledger.loadError)}</p>}
        {causes.data && causes.data.causes.length === 0 && <p className="studio-muted">{t(strings.ledger.causesEmpty)}</p>}
        {causes.data && causes.data.causes.length > 0 && (
          <ul className="ledger-causes">
            {causes.data.causes.map((cause) => (
              <li key={cause.key} className="ledger-cause" data-testid={selectors.ledger.cause}>
                <p className="slug">
                  {cause.blockers > 0 && <span className="ledger-blockers">{t(strings.ledger.causeBlockers, { count: cause.blockers })}</span>}
                  <span>{t(strings.ledger.causeOpen, { count: cause.open_findings })}</span>
                  <span>{t(strings.ledger.causeAffected, { count: cause.affected_edition_count })}</span>
                  {cause.facets.map((facet) => <span key={facet}>{facetLabel(facet)}</span>)}
                </p>
                <h4 className="ledger-cause-title">{cause.label}</h4>
                <p className="studio-mono studio-muted">{cause.key}{cause.owners.length > 0 ? ` · ${t(strings.ledger.causeOwner, { owner: cause.owners.join(", ") })}` : ""}</p>
                {cause.affected_editions.length > 0 && (
                  <p className="ledger-links">
                    {cause.affected_editions.map((edition) => <EditionLink key={edition.edition_id} conceptFor={conceptFor} editionId={edition.edition_id} title={edition.title} version={edition.version} />)}
                  </p>
                )}
                <ul className="ledger-cause-findings">
                  {cause.findings.slice(0, 5).map((finding) => <li key={finding.id}><span className="studio-mono">{finding.severity}</span> {finding.title}</li>)}
                </ul>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="studio-section" aria-labelledby="ledger-trust" data-testid={selectors.ledger.trust}>
        <div className="studio-section-head"><h3 id="ledger-trust">{t(strings.ledger.trustHeading)}</h3></div>
        <p className="studio-muted ledger-note">{t(strings.ledger.trustNote)}</p>
        {trust.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.ledger.loadError)}</p>}
        {trust.isSuccess && trustTables.length === 0 && <p className="studio-muted">{t(strings.ledger.trustEmpty)}</p>}
        {trustTables.map((table) => (
          <div key={table.id} className="ledger-table-wrap">
            <table className="ledger-table">
              <caption className="studio-eyebrow">{table.heading}</caption>
              <thead>
                <tr>
                  <th scope="col">{t(strings.ledger.columnId)}</th>
                  <th scope="col">{t(strings.ledger.columnEditions)}</th>
                  <th scope="col">{t(strings.ledger.columnAudit)}</th>
                  <th scope="col">{t(strings.ledger.columnOpen)}</th>
                  <th scope="col">{t(strings.ledger.columnRatings)}</th>
                  <th scope="col">{t(strings.ledger.columnState)}</th>
                </tr>
              </thead>
              <tbody>{table.rows.map((row) => <TrustTableRow key={row.id} row={row} />)}</tbody>
            </table>
          </div>
        ))}
      </section>
    </article>
  );
}

function TrustTableRow({ row }: { row: TrustRow }) {
  const { t } = useTranslation();
  const ratings = row.ratings;
  const average = ratings ? ratings.calibrated_average ?? ratings.average : null;
  const stateKey = row.trust_state in TRUST_LABEL ? TRUST_LABEL[row.trust_state as keyof typeof TRUST_LABEL] : strings.ledger.trustUnrecorded;
  return (
    <tr data-state={row.trust_state}>
      <th scope="row" className="studio-mono">{row.id}</th>
      <td>{row.editions}</td>
      <td>{t(strings.ledger.auditFraction, { passed: row.audit_passed, total: row.editions })}</td>
      <td>{row.open_findings}</td>
      <td>{ratings && ratings.count > 0 && average !== null ? t(strings.ledger.ratingSummary, { average, count: ratings.count }) : t(strings.ledger.noValue)}</td>
      <td>
        <span className="ledger-state">{t(stateKey)}</span>
        {row.reasons && row.reasons.length > 0 && <span className="studio-muted ledger-reasons">{row.reasons.join(" · ")}</span>}
      </td>
    </tr>
  );
}
