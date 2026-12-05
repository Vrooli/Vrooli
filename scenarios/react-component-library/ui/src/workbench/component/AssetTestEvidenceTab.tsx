import { useQuery } from "@tanstack/react-query";
import { CircleAlert, Play, RotateCw } from "lucide-react";

import {
  getComponentTestReport,
  type ComponentTestReport,
  type ComponentTestResult,
} from "../../api/componentTests";
import { useTranslation } from "../../i18n";
import { formatRelative, timestampToDate, type ComponentBundle } from "../data";
import { Banner, Chip, Empty, WbButton } from "../primitives";
import { useTranslate } from "../translate";
import { asVerdict, verdictCount, verdictLabel, verdictTone, type Verdict } from "../verdicts";
import {
  reportCurrency,
  resultVerdict,
  readingLabel,
  staleLine,
  unknownCurrencyLine,
} from "./fixtureEvidence";
import { RunTestsStatus } from "./RunTestsStatus";
import { useRunComponentTest } from "./useRunComponentTest";

/** A result's heading: its stage and subject, and the reading it is when that is not the natural one. */
function resultLabel(result: ComponentTestResult): string {
  const reading = readingLabel(result);
  return `${result.stage} · ${result.subject}${reading ? ` · ${reading}` : ""}`;
}

/** A verdict as every evidence surface shows it: the one label, the one tone. */
function VerdictChip({ verdict }: { verdict: Verdict }) {
  const t = useTranslate();
  return <Chip tone={verdictTone(verdict)}>{verdictLabel(verdict, t)}</Chip>;
}

/** A stored report that is out of date, or could not be compared, says so beside its verdict. */
function CurrencyNote({ report }: { report: ComponentTestReport }) {
  const t = useTranslate();
  const { currency, reason } = reportCurrency(report);
  if (currency === "current") return null;
  return (
    <p className="wb-small" data-testid="report-currency" style={{ color: "var(--wb-amber)" }}>
      {currency === "unknown" ? unknownCurrencyLine(t) : staleLine(reason, t)}
    </p>
  );
}

/** Verdict counts in a stage's own words, worst first. */
const VERDICT_ORDER: readonly Verdict[] = ["fail", "warn", "unmeasured", "pass", "na"];

/** The marker beside a stage: red for a failure, amber for anything unproven, green only when all of it passed. */
function stageTone(counts: Partial<Record<Verdict, number>>): "red" | "amber" | "green" {
  if (counts.fail) return "red";
  if (counts.warn || counts.unmeasured) return "amber";
  return "green";
}

/**
 * A report holds one result per story for some stages, so the history card
 * lists each stage once with its verdict counts instead of the first eight
 * rows of whichever stage came first. Fixture results are also counted per
 * measured width, so a story's 320px and 390px readings are not summed into
 * its natural-size count. Counts are of each row's one verdict, so a warning or
 * a missing measurement is never filed under "passed".
 */
function stageSummaries(results: ComponentTestReport["results"]) {
  const byStage = new Map<string, { stage: string; counts: Partial<Record<Verdict, number>> }>();
  for (const result of results) {
    const reading = readingLabel(result);
    const label = reading ? `${result.stage} · ${reading}` : result.stage;
    const entry = byStage.get(label) ?? { stage: label, counts: {} };
    const verdict = resultVerdict(result);
    entry.counts[verdict] = (entry.counts[verdict] ?? 0) + 1;
    byStage.set(label, entry);
  }
  return [...byStage.values()].map(({ stage, counts }) => ({
    stage,
    counts: VERDICT_ORDER.filter((verdict) => counts[verdict]).map(
      (verdict) => [verdict, counts[verdict] as number] as const,
    ),
    tone: stageTone(counts),
  }));
}

export function AssetTestEvidenceTab({
  bundle,
  version,
  selectedReportID,
  onSelectReport,
}: {
  bundle: ComponentBundle;
  version: string;
  selectedReportID: string | null;
  onSelectReport?: (reportID: string | null) => void;
}) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const selectedInHistory = bundle.testReports.find((report) => report.id === selectedReportID);
  const selectedQuery = useQuery({
    queryKey: ["wb", "component-test-report", selectedReportID],
    queryFn: () => getComponentTestReport(selectedReportID as string),
    enabled: Boolean(selectedReportID) && !selectedInHistory,
    staleTime: 60_000,
    retry: 0,
  });
  const selectedReport = selectedInHistory ?? selectedQuery.data;
  const tests = useRunComponentTest(bundle.asset.id, version);
  const rerun = async (report: ComponentTestReport) => {
    const result = await tests.run({
      componentId: report.rootLibraryId,
      version: report.rootVersion,
      includeClosure: report.includeClosure,
    });
    if (result) onSelectReport?.(result.report.id);
  };

  return (
    <div className="wb-stack">
      <div className="wb-row-between">
        <span className="wb-caption">
          {t("workbench.component.testReports", { defaultValue: "Component test evidence" })}
        </span>
        <WbButton
          variant="ghost"
          size="sm"
          onClick={() => void tests.run()}
          disabled={tests.isPending}
        >
          {tests.isPending ? <RotateCw aria-hidden size={13} /> : <Play aria-hidden size={13} />}
          {tests.isPending
            ? t("workbench.component.running", { defaultValue: "Running…" })
            : t("workbench.component.runTests", { defaultValue: "Run tests" })}
        </WbButton>
      </div>
      <RunTestsStatus error={tests.error} outcome={tests.outcome} queue={tests.queue} />
      {selectedReportID && selectedQuery.isError ? (
        <Banner tone="amber" icon={<CircleAlert aria-hidden size={15} />}>
          {t("workbench.component.reportUnavailable", {
            defaultValue: "This report could not be loaded. Its ID is preserved in the URL.",
          })}
        </Banner>
      ) : null}
      {selectedReport ? (
        <section
          className="wb-panel"
          aria-label={t("workbench.component.selectedReport", {
            defaultValue: "Selected test report",
          })}
          style={{ padding: 12 }}
        >
          <div className="wb-row-between">
            <b className="wb-mono wb-small">{selectedReport.id}</b>
            <VerdictChip verdict={asVerdict(selectedReport.verdict)} />
          </div>
          <p className="wb-small wb-muted-2">
            {selectedReport.rootLibraryId}@{selectedReport.rootVersion} ·{" "}
            {selectedReport.includeClosure
              ? t("workbench.component.reportScopeClosure", { defaultValue: "dependency closure" })
              : t("workbench.component.reportScopeFocused", { defaultValue: "focused component" })}
          </p>
          <CurrencyNote report={selectedReport} />
          <WbButton
            variant="ghost"
            size="sm"
            aria-label={`${t("workbench.component.rerunReport", { defaultValue: "Rerun this report" })} ${selectedReport.id}`}
            onClick={() => void rerun(selectedReport)}
            disabled={tests.isPending}
          >
            {tests.isPending ? <RotateCw aria-hidden size={13} /> : <Play aria-hidden size={13} />}
            {tests.isPending
              ? t("workbench.component.rerunningReport", { defaultValue: "Rerunning report…" })
              : t("workbench.component.rerunReport", { defaultValue: "Rerun this report" })}
          </WbButton>
          <div className="wb-stack tight" style={{ marginTop: 10 }}>
            {selectedReport.results.map((result, index) => (
              <div
                key={`${result.stage}:${result.subject}:${index}`}
                className="wb-panel"
                style={{ padding: 10 }}
              >
                <div className="wb-row-between">
                  <b>{resultLabel(result)}</b>
                  <VerdictChip verdict={resultVerdict(result)} />
                </div>
                {result.message ? <p className="wb-small">{result.message}</p> : null}
                {result.remediation ? (
                  <p className="wb-small">
                    <b>{t("workbench.component.remediation", { defaultValue: "Remediation" })}:</b>{" "}
                    {result.remediation}
                  </p>
                ) : null}
              </div>
            ))}
          </div>
        </section>
      ) : null}
      {bundle.testReports.length === 0 && !selectedReport ? (
        <Empty
          title={t("workbench.component.noTests", {
            defaultValue: "No component test evidence yet",
          })}
        >
          {t("workbench.component.noTestsBody", {
            defaultValue:
              "A release without a current test report is not proven. Run the focused component test to produce one.",
          })}
        </Empty>
      ) : bundle.testReports.length > 0 ? (
        bundle.testReports.map((report) => (
          <div key={report.id} className="wb-panel" style={{ padding: 12 }}>
            <div className="wb-row-between">
              <span className="wb-mono wb-small">{report.id.slice(0, 12)}</span>
              <VerdictChip verdict={asVerdict(report.verdict)} />
              <span className="wb-small wb-muted-2">
                {formatRelative(timestampToDate(report.createdAt))}
              </span>
            </div>
            <CurrencyNote report={report} />
            <div className="wb-row" style={{ marginTop: 8 }}>
              <WbButton
                variant="ghost"
                size="sm"
                aria-label={`${t("workbench.component.viewReport", { defaultValue: "View report" })} ${report.id}`}
                onClick={() => onSelectReport?.(report.id)}
              >
                {t("workbench.component.viewReport", { defaultValue: "View report" })}
              </WbButton>
              <WbButton
                variant="ghost"
                size="sm"
                aria-label={`${t("workbench.component.rerunReport", { defaultValue: "Rerun this report" })} ${report.id}`}
                onClick={() => void rerun(report)}
                disabled={tests.isPending}
              >
                {t("workbench.component.rerunReport", { defaultValue: "Rerun this report" })}
              </WbButton>
            </div>
            <div className="wb-stack tight" style={{ marginTop: 8 }}>
              {stageSummaries(report.results).map(({ stage, counts, tone }) => (
                <div key={stage} className="wb-checkrow">
                  <span style={{ color: `var(--wb-${tone})` }}>●</span>
                  <span>{stage}</span>
                  <b>
                    {counts.map(([verdict, count]) => verdictCount(verdict, count, tr)).join(" · ")}
                  </b>
                </div>
              ))}
            </div>
          </div>
        ))
      ) : null}
    </div>
  );
}
