import { useQuery, useQueryClient } from "@tanstack/react-query";

import { currentEvidence, evidenceQueryOptions } from "../../api/evidence";

import {
  getFrontier,
  listFacets,
  listPinProposals,
  resolvePinProposal,
} from "../../api/operator";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1.3.1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ExperienceSurface, type ExperienceSurfaceState } from "@vrooli/react-component-library/ExperienceSurface/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";

export function OperatorReview() {
  const { t } = useTranslation();
  const client = useQueryClient();
  const facets = useQuery({ ...evidenceQueryOptions, queryKey: ["operator", "facets"], queryFn: listFacets });
  const frontier = useQuery({ ...evidenceQueryOptions, queryKey: ["operator", "frontier"], queryFn: getFrontier });
  const proposals = useQuery({ ...evidenceQueryOptions, queryKey: ["operator", "pin-proposals"], queryFn: listPinProposals });
  const frontierEvidence = currentEvidence(frontier);
  const proposalEvidence = currentEvidence(proposals);
  const facetEvidence = currentEvidence(facets);
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ["operator"] });
    void client.invalidateQueries({ queryKey: ["journal"] });
    void client.invalidateQueries({ queryKey: ["recall"] });
  };
  const error = facets.error ?? frontier.error ?? proposals.error;
  const frontierState: ExperienceSurfaceState = frontier.isFetching ? "loading" : frontier.error ? "error" : frontierEvidence?.nodes.length ? "ready" : "empty";
  const proposalState: ExperienceSurfaceState = proposals.isFetching ? "loading" : proposals.error ? "error" : proposalEvidence?.length ? "ready" : "empty";

  return (
    <section data-testid={selectors.pages.operator} aria-labelledby="operator-heading" className="flex flex-col gap-6">
      <div>
        <h2 id="operator-heading" className="text-2xl font-semibold">{t(strings.pages.operator.title)}</h2>
        <p className="text-app-muted-foreground">{t(strings.pages.operator.description)}</p>
      </div>
      {error && <p className="text-app-danger">{errorMessage(error, t)}</p>}
      <Card>
        <CardHeader><CardTitle>{t(strings.pages.operator.frontierTitle)}</CardTitle></CardHeader>
        <CardContent>
          {frontierEvidence && <p className="mb-3 text-sm text-app-muted-foreground">{t(strings.pages.operator.frontierCount, { eligible: frontierEvidence.eligibleCount, target: frontierEvidence.target })}</p>}
          <ExperienceSurface surfaceId="frontier" state={frontierState} data-testid={selectors.operator.frontierList}>
          {frontierEvidence?.nodes.length === 0 && <EmptyState title={t(strings.pages.operator.frontierEmpty)} />}
          {frontierEvidence && frontierEvidence.nodes.length > 0 && <ul className="space-y-2">
            {frontierEvidence.nodes.map((node) => <li key={node.id} className="rounded-control border border-app-border p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium">{node.facetId || t(strings.pages.operator.unclassified)}</span>
                <span className="text-sm text-app-muted-foreground">{node.childIds.length > 0 ? t(strings.pages.operator.summary, { depth: node.depth, span: node.childIds.length }) : t(strings.pages.operator.leaf, { depth: node.depth })}</span>
              </div>
              <p className="mt-1 break-all text-xs text-app-muted-foreground">{node.entryId || node.id}</p>
            </li>)}
          </ul>}
          </ExperienceSurface>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>{t(strings.pages.operator.correctionTitle)}</CardTitle></CardHeader>
        <CardContent className="space-y-3">
          {facetEvidence?.length === 0 && <EmptyState title={t(strings.pages.operator.facetsEmpty)} />}
          {facetEvidence && facetEvidence.length > 0 && <p className="text-sm text-app-muted-foreground">{t(strings.pages.operator.facetCount, { count: facetEvidence.length })}</p>}
          <p className="text-sm">{t(strings.pages.operator.correctionHint)}</p>
          <Button size="sm" variant="secondary" onClick={refresh}>{t(strings.pages.operator.refresh)}</Button>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>{t(strings.pages.operator.proposalsTitle)}</CardTitle></CardHeader>
        <CardContent>
          <ExperienceSurface surfaceId="proposals" state={proposalState} data-testid={selectors.operator.proposalList}>
          {proposalEvidence?.length === 0 && <EmptyState title={t(strings.pages.operator.proposalsEmpty)} />}
          {proposalEvidence && proposalEvidence.length > 0 && <ul className="space-y-3">
            {proposalEvidence.map((proposal) => <li key={proposal.id} className="rounded-control border border-app-border p-3">
              <p>{proposal.rationale}</p>
              <p className="mt-1 text-xs text-app-muted-foreground">{proposal.entryIds.length} {t(strings.pages.operator.entries)}</p>
              <div className="mt-2 flex gap-2"><Button size="sm" onClick={() => void resolvePinProposal(proposal.id, true).then(refresh)}>{t(strings.pages.operator.accept)}</Button><Button size="sm" variant="secondary" onClick={() => void resolvePinProposal(proposal.id, false).then(refresh)}>{t(strings.pages.operator.reject)}</Button></div>
            </li>)}
          </ul>}
          </ExperienceSurface>
        </CardContent>
      </Card>
    </section>
  );
}
