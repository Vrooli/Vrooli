import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useParams } from "react-router-dom";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ArrowLeft, PlayCircle } from "lucide-react";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { reportClient } from "../../api/report";
import { manifestClient } from "../../api/manifest";
import { validationRunClient } from "../../api/validationRun";
import {
  TupleKind,
  Verdict,
  type ValidationRecord,
} from "../../api/validationRecord";
import { errorMessage } from "../../lib/errorMessage";
import { segmentToTupleKind, verdictToKind } from "../../lib/verdict";
import { ROUTES } from "../../routes.generated";
import { Button } from "../../shared/ui/primitives/Button";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Card, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { PanelHeader } from "../../shared/ui/composites/PanelHeader";
import { LoadingSkeleton } from "../../shared/ui/composites/LoadingSkeleton";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { MetadataList } from "../../shared/ui/composites/MetadataList";

const KIND_TO_BADGE_TONE: Record<string, "neutral" | "info" | "success" | "warning" | "danger"> = {
  pass: "success",
  stale: "warning",
  unexpected: "warning",
  failure: "danger",
  neutral: "neutral",
};

/**
 * Tuple detail surface — drill-down for a single (skill|tool, golden)
 * tuple. Wires three tabs: Diff (placeholder pending the
 * workspace-sandbox bridge), Manifest (active manifest pinning), and
 * History (chronological validation records).
 */
export function TupleDetail() {
  const { t } = useTranslation();
  const params = useParams<{ slug: string; tupleKind: string; subjectId: string }>();
  const slug = params.slug ?? "";
  const subjectId = params.subjectId ?? "";
  const tupleKind = segmentToTupleKind(params.tupleKind ?? "skill");
  const navigate = useNavigate();
  const [tab, setTab] = useState<"diff" | "manifest" | "history">("diff");

  const startRunMutation = useMutation({
    mutationFn: () =>
      validationRunClient.start({
        tupleKind,
        subjectId,
        goldenSlug: slug,
        force: true,
      }),
    onSuccess: (resp) => {
      if (resp.run?.id) {
        void navigate(ROUTES.runDetail(resp.run.id));
      }
    },
  });

  const historyQuery = useQuery({
    queryKey: ["tupleHistory", slug, tupleKind, subjectId] as const,
    queryFn: () =>
      reportClient.getTupleHistory({
        goldenSlug: slug,
        subjectId,
        tupleKind,
        pageSize: 25,
      }),
    enabled: slug.length > 0 && subjectId.length > 0,
  });

  const manifestQuery = useQuery({
    queryKey: ["manifest", subjectId, slug] as const,
    queryFn: () =>
      manifestClient.getManifest({ skillId: subjectId, goldenSlug: slug }),
    enabled: tupleKind === TupleKind.SKILL && slug.length > 0 && subjectId.length > 0,
    // 404 / not-found is expected for tool tuples; don't retry storms.
    retry: false,
  });

  const history = historyQuery.data?.history;
  const records: readonly ValidationRecord[] = history?.records ?? [];
  const latest = records[0];

  if (historyQuery.isLoading) {
    return (
      <LoadingSkeleton
        data-testid={selectors.goldens.loading}
        variant="card"
        count={3}
      />
    );
  }

  if (historyQuery.error) {
    return (
      <p data-testid={selectors.goldens.error} className="text-sm text-status-failure">
        {errorMessage(historyQuery.error, t)}
      </p>
    );
  }

  const latestKind = latest
    ? verdictToKind(latest.verdict, false)
    : "neutral";
  const latestBadgeTone = KIND_TO_BADGE_TONE[latestKind] ?? "neutral";

  return (
    <section
      data-testid={selectors.goldens.tupleDetail}
      aria-labelledby={selectors.goldens.tupleDetailHeading}
      className="flex flex-col gap-5"
    >
      <PanelHeader
        title={
          <span
            data-testid={selectors.goldens.tupleDetailHeading}
            id={selectors.goldens.tupleDetailHeading}
          >
            {t(strings.goldens.tupleDetailTitle, { subject: subjectId, slug })}
          </span>
        }
        actions={
          <div className="flex items-center gap-2">
            <Button
              data-testid={selectors.runs.runValidation}
              size="sm"
              onClick={() => startRunMutation.mutate()}
              disabled={startRunMutation.isPending}
            >
              <PlayCircle className="h-4 w-4" />
              {startRunMutation.isPending
                ? t(strings.runs.starting)
                : t(strings.runs.runValidation)}
            </Button>
            <Button
              data-testid={selectors.goldens.tupleDetailBack}
              size="sm"
              variant="ghost"
              onClick={() => void navigate(ROUTES.goldenDetail(slug))}
            >
              <ArrowLeft className="h-4 w-4" />
              {t(strings.goldens.tupleBack, { slug })}
            </Button>
          </div>
        }
      />
      {startRunMutation.error ? (
        <p
          data-testid={selectors.runs.startError}
          className="text-sm text-status-failure"
        >
          {errorMessage(startRunMutation.error, t)}
        </p>
      ) : null}

      {latest ? (
        <Card variant="surface" data-testid={selectors.goldens.tupleDetailRunSummary}>
          <CardHeader>
            <CardTitle>
              <span className="mr-2">{t(strings.goldens.tupleRunSummary)}</span>
              <Badge tone={latestBadgeTone}>
                {Verdict[latest.verdict] || "—"}
              </Badge>
            </CardTitle>
          </CardHeader>
          <MetadataList
            items={[
              ...(latest.startedAt
                ? [
                    {
                      label: t(strings.goldens.lastRegeneratedLabel),
                      value: formatDate(timestampDate(latest.startedAt), {
                        dateStyle: "medium",
                        timeStyle: "short",
                      }),
                    },
                  ]
                : []),
              {
                label: t(strings.goldens.tupleDurationLabel),
                value: `${latest.durationMs.toString()} ms`,
              },
              {
                label: t(strings.goldens.tupleTokensLabel),
                value: latest.tokensUsed.toString(),
              },
              {
                label: t(strings.goldens.tupleCostLabel),
                value: latest.costUsdMicro.toString(),
              },
              ...(latest.agentManagerRunId
                ? [
                    {
                      label: t(strings.goldens.tupleAgentRunLabel),
                      value: latest.agentManagerRunId,
                      mono: true,
                    },
                  ]
                : []),
            ]}
          />
        </Card>
      ) : (
        <EmptyState density="compact"
          title={t(strings.goldens.tupleRunSummary)}
          description={t(strings.goldens.tupleNoRuns)}
        />
      )}

      <Tabs
        items={[
          { id: "diff", label: t(strings.goldens.tupleTabDiff) },
          { id: "manifest", label: t(strings.goldens.tupleTabManifest) },
          { id: "history", label: t(strings.goldens.tupleTabHistory) },
        ]}
        active={tab}
        onChange={(value) => setTab(value as typeof tab)}
        ariaLabel={t(strings.goldens.tupleDetailTitle, { subject: subjectId, slug })}
        itemTestId={(value) => ({
          diff: selectors.goldens.tupleDetailDiff,
          manifest: selectors.goldens.tupleDetailManifest,
          history: selectors.goldens.tupleDetailHistory,
        })[value as typeof tab]}
        panels={{
          diff: latest && latest.diffHash ? (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.goldens.tupleDiffPlaceholder, { hash: latest.diffHash })}
            </p>
          ) : (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.goldens.tupleNoDiff)}
            </p>
          ),
          manifest: tupleKind === TupleKind.SKILL && manifestQuery.data?.manifest ? (
            <MetadataList
              items={[
                {
                  label: t(strings.manifests.allowedPathsLabel),
                  value: manifestQuery.data.manifest.allowedPaths.join(", ") || "—",
                  mono: true,
                },
                {
                  label: t(strings.manifests.wildcardAllowedLabel),
                  value: manifestQuery.data.manifest.wildcardAllowed ? "yes" : "no",
                },
                {
                  label: t(strings.manifests.pinningLabel, {
                    template: manifestQuery.data.manifest.templateVersionPinned || "—",
                    skill: manifestQuery.data.manifest.skillVersionPinned || "—",
                  }),
                  value: "",
                },
              ]}
            />
          ) : (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.goldens.tupleManifestEmpty)}
            </p>
          ),
          history: records.length === 0 ? (
            <p className="text-xs text-app-muted-foreground">
              {t(strings.goldens.tupleHistoryEmpty)}
            </p>
          ) : (
            <ul className="flex flex-col gap-2">
              {records.map((r) => {
                const kind = verdictToKind(r.verdict, false);
                const tone = KIND_TO_BADGE_TONE[kind] ?? "neutral";
                return (
                  <li
                    key={r.id}
                    className="flex items-center justify-between rounded-control border border-app-border bg-app-surface p-2"
                  >
                    <span className="font-mono text-xs text-app-muted-foreground">
                      {r.startedAt
                        ? formatDate(timestampDate(r.startedAt), {
                            dateStyle: "short",
                            timeStyle: "short",
                          })
                        : r.id}
                    </span>
                    <Badge tone={tone}>{Verdict[r.verdict] || "—"}</Badge>
                  </li>
                );
              })}
            </ul>
          ),
        }}
      />
    </section>
  );
}
