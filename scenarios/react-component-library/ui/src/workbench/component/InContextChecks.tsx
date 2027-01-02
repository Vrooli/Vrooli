import type { ReactNode } from "react";

import { useTranslation } from "../../i18n";
import { useTranslate } from "../translate";
import { contractLine, EVIDENCE_STATUS, type ExperienceSummary } from "../experienceSummary";
import { VERDICT_ICON, verdictLabel } from "../verdicts";
import { issueCount, type ContextCheckGroup, type ContextCheckRow } from "./contextChecks";
import type { FixtureRollup } from "./fixtureEvidence";
import { FixtureRollupSection } from "./FixtureRollupSection";
import "./incontext.css";

function CheckRow({ row }: { row: ContextCheckRow }) {
  const t = useTranslate();
  const Icon = VERDICT_ICON[row.verdict];
  return (
    <div className={`ic-check is-${row.verdict}`}>
      <span className="ic-check-icon" aria-hidden>
        <Icon size={12} />
      </span>
      <div className="ic-check-text">
        <b>{row.label}</b>
        <span>{row.detail}</span>
      </div>
      <span className="ic-check-verdict">{verdictLabel(row.verdict, t)}</span>
    </div>
  );
}

function CheckGroup({
  label,
  rows,
  children,
}: {
  label: string;
  rows: ContextCheckRow[];
  children?: ReactNode;
}) {
  if (rows.length === 0) return null;
  return (
    <section className="ic-check-group" aria-label={label}>
      <h3>{label}</h3>
      {rows.map((row) => (
        <CheckRow key={row.id} row={row} />
      ))}
      {children}
    </section>
  );
}

export interface ChecksPanelProps {
  /** This fixture's rows: component fit always, plus placement/page/human in context. */
  rows: ContextCheckRow[];
  /** Fixtures shows the shared fit rows; In context adds placement, page and human. */
  variant?: "context" | "fixture";
  /** What the latest component test says about every fixture of this version. */
  rollup: FixtureRollup;
  fixtureNames: Record<string, string>;
  contract: ExperienceSummary;
  runningTests: boolean;
  templateHref?: string;
  templateName?: string;
  onRunTests?: () => void;
  onOpenContext?: () => void;
  onViewCaptures?: () => void;
  onSelectFixture?: (storyId: string) => void;
}

/**
 * One check panel for both tabs.
 *
 * The component is the lead, in two visible scopes: this fixture (live harness
 * checks) and all fixtures (the latest component test). In context adds where
 * the component was placed. Page health, human judgement and the Experience
 * Manager contract are one disclosure away; Fixtures says where page health
 * lives instead of implying it was checked.
 */
export function InContextChecksPanel({
  rows,
  variant = "context",
  rollup,
  fixtureNames,
  contract,
  runningTests,
  templateHref,
  templateName,
  onRunTests,
  onOpenContext,
  onViewCaptures,
  onSelectFixture,
}: ChecksPanelProps) {
  const { t } = useTranslation();
  const tr = useTranslate();
  const inGroup = (group: ContextCheckGroup) => rows.filter((row) => row.group === group);
  const fitRows = inGroup("fit");
  const pageRows = inGroup("page");
  const pageIssues = issueCount(rows, "page");
  const hasContract = contract.status !== EVIDENCE_STATUS.notConfigured;

  return (
    <div className="ic-checks" data-testid="checks-panel">
      {fitRows.length > 0 ? (
        <CheckGroup
          label={t("workbench.component.ctxGroupFixture", { defaultValue: "This fixture" })}
          rows={fitRows}
        />
      ) : (
        <p className="ic-checks-empty" data-testid="checks-empty">
          {t("workbench.component.ctxChecksEmpty", {
            defaultValue: "Measurements appear once the frame has rendered.",
          })}
        </p>
      )}

      {inGroup("info").map((row) => (
        <p key={row.id} className="ic-type-note">
          {row.detail}
        </p>
      ))}

      <FixtureRollupSection
        rollup={rollup}
        fixtureNames={fixtureNames}
        running={runningTests}
        onRunTests={onRunTests}
        onSelectFixture={onSelectFixture}
      />

      <CheckGroup
        label={t("workbench.component.ctxGroupResponsive", {
          defaultValue: "At narrower widths (last test)",
        })}
        rows={inGroup("responsive")}
      />

      <CheckGroup
        label={t("workbench.component.ctxGroupStress", {
          defaultValue: "With long unbroken text (last test)",
        })}
        rows={inGroup("stress")}
      />

      <CheckGroup
        label={t("workbench.component.ctxGroupSqueeze", {
          defaultValue: "In a half-width row (last test)",
        })}
        rows={inGroup("squeeze")}
      />

      <CheckGroup
        label={t("workbench.component.ctxGroupAlias", {
          defaultValue: "Options claimed to be the same (last test)",
        })}
        rows={inGroup("alias")}
      />

      <CheckGroup
        label={t("workbench.component.ctxGroupPlacement", { defaultValue: "Placement" })}
        rows={inGroup("placement")}
      />

      <details className="ic-secondary">
        <summary>
          <span className="ic-secondary-label">
            {t("workbench.component.ctxSecondary", { defaultValue: "Page & evidence" })}
            {pageIssues > 0
              ? ` · ${t("workbench.component.ctxSecondaryIssues", {
                  defaultValue: "{{count}} issues",
                  count: pageIssues,
                })}`
              : ""}
          </span>
        </summary>
        {variant === "context" ? (
          <>
            <CheckGroup
              label={t("workbench.component.ctxGroupPageShort", { defaultValue: "Page" })}
              rows={pageRows}
            >
              {templateHref ? (
                <a className="ic-check-action" href={templateHref}>
                  {t("workbench.component.ctxOpenTemplate", {
                    defaultValue: "Open {{name}} template →",
                    name:
                      templateName ||
                      t("workbench.component.ctxTemplate", { defaultValue: "page" }),
                  })}
                </a>
              ) : null}
            </CheckGroup>
            <CheckGroup
              label={t("workbench.component.ctxGroupHumanShort", { defaultValue: "Human" })}
              rows={inGroup("human")}
            />
          </>
        ) : (
          <p className="ic-note">
            {onOpenContext ? (
              <button type="button" className="ic-inline-action" onClick={onOpenContext}>
                {t("workbench.component.ctxPageInContext", {
                  defaultValue: "Page health is checked in In context →",
                })}
              </button>
            ) : (
              t("workbench.component.ctxPageInContextPlain", {
                defaultValue: "Page health is checked in In context.",
              })
            )}
          </p>
        )}
        <p className="ic-note" data-testid="contract-line">
          {contractLine(contract, tr)}{" "}
          {hasContract && onViewCaptures ? (
            <button type="button" className="ic-inline-action" onClick={onViewCaptures}>
              {t("workbench.component.ctxViewCaptures", { defaultValue: "View captures →" })}
            </button>
          ) : null}
        </p>
      </details>

      {rows.some((row) => row.scored && row.verdict === "unmeasured") ? (
        <p className="ic-checks-note" data-testid="checks-note">
          {t("workbench.component.ctxChecksNote", {
            defaultValue: "N/M means a check did not run. It is not a pass.",
          })}
        </p>
      ) : null}
    </div>
  );
}
