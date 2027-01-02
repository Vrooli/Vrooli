/**
 * @libraryId react-component-library:VersionRow
 * @displayName VersionRow
 * @description Selectable version history row with lifecycle, adoption, test health, and source identity details.
 * @version 1.0.11
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:VersionRow
 * @vrooliComponentSourceSlot data-display.version-row */
import { Fragment, forwardRef, useState } from "react";
import { AspectRatio } from "@vrooli/react-component-library/AspectRatio/1";
import { BoundedMeter } from "@vrooli/react-component-library/BoundedMeter/1";
import { CopyableText } from "@vrooli/react-component-library/CopyableText/1";
import { CaptureGrid, type CaptureCell } from "@vrooli/react-component-library/CaptureGrid/1";
import { FindingList, type Finding } from "@vrooli/react-component-library/FindingList/1";
import { ProgressiveImage } from "@vrooli/react-component-library/ProgressiveImage/1";
import { RelativeTime } from "@vrooli/react-component-library/RelativeTime/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { TrendSpark } from "@vrooli/react-component-library/TrendSpark/1";

export interface VersionRowProps {
  version: string;
  sha: string;
  status: string;
  createdAt?: string;
  releasedAt?: string;
  sourcePath?: string;
  requiredTokens?: string[];
  lifecycleState?: string;
  gatePassCount?: number;
  gateFailCount?: number;
  testRuns?: number;
  testPassRate?: number;
  fileCount?: number;
  linesOfCode?: number;
  dependencyCount?: number;
  adoptionCurrent?: number;
  adoptionPeak?: number;
  trend?: number[];
  captures?: CaptureCell[];
  thumbnail?: { src: string; alt: string };
  findings?: Finding[];
  adopters?: VersionAdopter[];
  previousVersion?: string;
  diffSummary?: VersionDiffSummary;
  selected?: boolean;
  onSelect?: () => void;
  onExpandedChange?: (expanded: boolean) => void;
  className?: string;
}

export interface VersionAdopter {
  scenario: string;
  adoptedVersion?: string;
  forkStatus?: string;
  statusDetail?: string;
}

export interface VersionDiffSummary {
  fromVersion: string;
  additions: number;
  removals: number;
  note?: string;
}

const styles = `
[data-rcl-version-row] { display: grid; box-sizing: border-box; overflow-wrap: break-word; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); min-inline-size: min(14rem, 100%); padding: var(--space-xs); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); background: var(--color-surface-raised); color: var(--color-foreground); text-align: start; }
[data-rcl-version-row][data-selected="true"] { border-color: var(--color-accent); box-shadow: 0 0 0 2px color-mix(in srgb, var(--color-accent) 18%, transparent); }
[data-rcl-version-row-main], [data-rcl-version-row-meta] { display: flex; align-items: center; gap: var(--space-xs); min-inline-size: 0; flex-wrap: wrap; }
[data-rcl-version-row-main] { justify-content: space-between; }
[data-rcl-version-row-main] > *, [data-rcl-version-row-meta] > * { min-inline-size: 0; max-inline-size: 100%; overflow-wrap: break-word; }
[data-rcl-version-row-meta], /* BoundedMeter draws its value as numeric Text (nowrap); this row supplies the wrapping a long value needs. Remove when BoundedMeter ships it. */
[data-rcl-version-row] [data-rcl-bounded-meter-value] { flex-wrap: wrap; min-inline-size: 0; }
[data-rcl-version-row] [data-rcl-bounded-meter-value] > *, [data-rcl-version-row] .rcl-text[data-text-numeric] { min-inline-size: 0; max-inline-size: 100%; white-space: normal; overflow-wrap: break-word; }
[data-rcl-version-row-details] { color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-version-row-version] { color: var(--color-foreground); font: var(--text-body); }
[data-rcl-version-row-details] { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(8rem, 100%), 1fr)); gap: var(--space-2xs) var(--space-sm); margin: 0; padding-block-start: var(--space-xs); border-block-start: var(--border-hairline) solid var(--color-border); }
[data-rcl-version-row-details] div { min-inline-size: 0; }
[data-rcl-version-row-details] dt { color: var(--color-muted-foreground); font-size: .7rem; overflow-wrap: break-word; }
[data-rcl-version-row-details] dd { margin: 0; color: var(--color-foreground); overflow-wrap: break-word; }
[data-rcl-version-row] > button { display: block; inline-size: 100%; border: 0; padding: 0; background: transparent; color: inherit; text-align: inherit; cursor: pointer; }
[data-rcl-version-row-expand] { justify-self: start; min-block-size: var(--tap-target-min); border: 0; padding: 0; background: transparent; color: var(--color-primary); font: var(--text-label); cursor: pointer; }
[data-rcl-version-row-expanded] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-sm); min-inline-size: 0; padding-block-start: var(--space-sm); border-block-start: var(--border-hairline) solid var(--color-border); }
[data-rcl-version-row-expanded-grid] { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(15rem, 100%), 1fr)); gap: var(--space-sm); min-inline-size: 0; }
[data-rcl-version-row-panel] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-xs); min-inline-size: 0; padding: var(--space-xs); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-control); background: var(--color-surface-muted); }
[data-rcl-version-row-panel] h4 { margin: 0; color: var(--color-foreground); font: var(--text-label); }
[data-rcl-version-row-thumbnail] { max-inline-size: 12rem; }
[data-rcl-version-row-adopters] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); margin: 0; padding: 0; list-style: none; }
[data-rcl-version-row-adopter] { display: flex; align-items: baseline; justify-content: space-between; gap: var(--space-xs); min-inline-size: 0; color: var(--color-foreground); }
[data-rcl-version-row-adopter] span:first-child { min-inline-size: 0; overflow-wrap: break-word; }
`;

/** A path breaks after each slash, so a narrow cell wraps between segments rather than inside one. */
function BreakablePath({ path }: { path: string }) {
  const segments = path.split("/");
  return (
    <>
      {segments.map((segment, index) => (
        <Fragment key={index}>
          {segment}
          {index < segments.length - 1 ? (
            <>
              /<wbr />
            </>
          ) : null}
        </Fragment>
      ))}
    </>
  );
}

export const VersionRow = forwardRef<HTMLDivElement, VersionRowProps>(function VersionRow(
  {
    version,
    sha,
    status,
    createdAt,
    releasedAt,
    sourcePath,
    requiredTokens = [],
    lifecycleState,
    gatePassCount = 0,
    gateFailCount = 0,
    testRuns = 0,
    testPassRate = 0,
    fileCount = 0,
    linesOfCode = 0,
    dependencyCount = 0,
    adoptionCurrent = 0,
    adoptionPeak = 0,
    trend = [adoptionCurrent, adoptionPeak],
    captures = [],
    thumbnail,
    findings = [],
    adopters = [],
    previousVersion,
    diffSummary,
    selected = false,
    onSelect,
    onExpandedChange,
    className,
  },
  ref,
) {
  const strings = useStrings();
  const text = (key: string, fallback: string) =>
    strings(`data-display.version-row.${key}`, fallback);
  const unknown = text("unknown", "unknown");
  const [expanded, setExpanded] = useState(false);
  const health =
    testRuns > 0 ? `${Math.round(testPassRate * 100)}% ${text("pass", "pass")}` : unknown;
  const adoption = `${adoptionCurrent} ${text("current", "current")} · ${adoptionPeak} ${text("peak", "peak")}`;
  const main = (
    <div {...{ "data-rcl-version-row-main": "" }}>
      <strong {...{ "data-rcl-version-row-version": "" }}>
        v{version || text("no-version", "(no @version)")}
      </strong>
      <StatusBadge
        tone={
          (lifecycleState || status) === "released"
            ? "success"
            : (lifecycleState || status) === "deprecated"
              ? "warning"
              : "neutral"
        }
      >
        {lifecycleState || status || unknown}
      </StatusBadge>
    </div>
  );
  return (
    <div ref={ref} data-testid="data-display.version-row" className={className}>
      <StyleSheet libraryId="react-component-library:VersionRow" version="1.0.11" css={styles} />
      <div {...{ "data-rcl-version-row": "" }} data-selected={selected ? "true" : undefined}>
        {onSelect ? (
          <button
            type="button"
            aria-label={`${text("view-version", "View version")} ${version}`}
            onClick={onSelect}
          >
            {main}
          </button>
        ) : (
          main
        )}
        <div {...{ "data-rcl-version-row-meta": "" }}>
          <CopyableText value={sha.slice(0, 12)} />
          {createdAt ? <RelativeTime value={createdAt} /> : null}
          <span>{adoption}</span>
          <TrendSpark
            values={trend}
            label={`${version} ${text("adoption-trend", "adoption trend")}`}
            tone="success"
          />
        </div>
        <BoundedMeter
          label={text("health", "Health")}
          value={testRuns > 0 ? testPassRate * 100 : 0}
          max={100}
          valueText={health}
          status={
            testRuns > 0
              ? `${testRuns} ${text("test-runs", "test runs")}`
              : text("no-test-runs", "No test runs recorded")
          }
          tone={testRuns === 0 ? "neutral" : testPassRate >= 0.9 ? "success" : "warning"}
          testId={`version-health-meter-${version}`}
        />
        <dl {...{ "data-rcl-version-row-details": "" }}>
          <div>
            <dt>{text("lifecycle", "Lifecycle")}</dt>
            <dd>{lifecycleState || status || unknown}</dd>
          </div>
          <div>
            <dt>{text("health", "Health")}</dt>
            <dd data-testid={`version-health-${version}`}>{health}</dd>
          </div>
          <div>
            <dt>{text("gates", "Gates")}</dt>
            <dd>
              {gatePassCount} {text("pass", "pass")} · {gateFailCount} {text("fail", "fail")}
            </dd>
          </div>
          <div>
            <dt>{text("tests", "Tests")}</dt>
            <dd>
              {testRuns} {text("runs", "runs")}
            </dd>
          </div>
          <div>
            <dt>{text("adoption", "Adoption")}</dt>
            <dd>{adoption}</dd>
          </div>
          <div>
            <dt>{text("footprint", "Footprint")}</dt>
            <dd>
              {fileCount} {text("files", "files")} · {linesOfCode} {text("loc", "LOC")} ·{" "}
              {dependencyCount} {text("deps", "deps")}
            </dd>
          </div>
          <div>
            <dt>{text("released", "Released")}</dt>
            <dd>
              {releasedAt ? (
                <RelativeTime value={releasedAt} />
              ) : (
                text("not-released", "not released")
              )}
            </dd>
          </div>
          <div>
            <dt>{text("source", "Source")}</dt>
            <dd>{sourcePath ? <BreakablePath path={sourcePath} /> : unknown}</dd>
          </div>
        </dl>
        {requiredTokens.length > 0 && (
          <div data-testid={`version-required-tokens-${version}`}>
            <StatusBadge tone="warning">
              {text("requires", "Requires")} {requiredTokens.join(", ")}
            </StatusBadge>
          </div>
        )}
        <button
          type="button"
          {...{ "data-rcl-version-row-expand": "" }}
          aria-expanded={expanded}
          aria-controls={`version-row-expanded-${version}`}
          onClick={() =>
            setExpanded((value) => {
              const next = !value;
              onExpandedChange?.(next);
              return next;
            })
          }
        >
          {expanded
            ? text("hide-details", "Hide version details")
            : text("show-details", "Show version details")}
        </button>
        {expanded && (
          <div
            id={`version-row-expanded-${version}`}
            {...{ "data-rcl-version-row-expanded": "" }}
            data-testid={`version-expanded-${version}`}
          >
            <div {...{ "data-rcl-version-row-expanded-grid": "" }}>
              <section
                {...{ "data-rcl-version-row-panel": "" }}
                aria-label={`${version} ${text("captured-states", "captured states")}`}
              >
                <h4>{text("captured-states-heading", "Captured states")}</h4>
                {thumbnail ? (
                  <div {...{ "data-rcl-version-row-thumbnail": "" }}>
                    <AspectRatio ratio="4 / 3">
                      <ProgressiveImage
                        src={thumbnail.src}
                        alt={thumbnail.alt}
                        ratio="1"
                        loading="lazy"
                      />
                    </AspectRatio>
                  </div>
                ) : null}
                <CaptureGrid
                  cells={
                    captures.length
                      ? captures
                      : [
                          {
                            id: `${version}-missing`,
                            viewport: text("all-states", "All states"),
                            theme: "light",
                            status: "missing",
                          },
                        ]
                  }
                />
              </section>
              <section
                {...{ "data-rcl-version-row-panel": "" }}
                aria-label={`${version} ${text("failing-checks", "failing checks")}`}
              >
                <h4>{text("failing-checks-heading", "Failing checks")}</h4>
                <FindingList findings={findings} />
              </section>
              <section
                {...{ "data-rcl-version-row-panel": "" }}
                aria-label={`${version} ${text("adopters", "adopters")}`}
              >
                <h4>{text("adopted-by", "Adopted by")}</h4>
                {adopters.length ? (
                  <ul {...{ "data-rcl-version-row-adopters": "" }}>
                    {adopters.map((adopter) => (
                      <li
                        key={`${adopter.scenario}-${adopter.adoptedVersion ?? version}`}
                        {...{ "data-rcl-version-row-adopter": "" }}
                      >
                        <span>{adopter.scenario}</span>
                        <StatusBadge tone={adopter.forkStatus ? "warning" : "success"}>
                          {adopter.forkStatus || text("clean", "clean")}
                        </StatusBadge>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <span>{text("no-adopters", "No recorded adopters.")}</span>
                )}
              </section>
              <section
                {...{ "data-rcl-version-row-panel": "" }}
                aria-label={`${version} ${text("change-summary", "change summary")}`}
              >
                <h4>
                  {text("changed-from", "Changed from")}{" "}
                  {previousVersion || text("previous-version", "the previous version")}
                </h4>
                {diffSummary ? (
                  <div data-testid={`version-diff-summary-${version}`}>
                    <span>
                      +{diffSummary.additions} {text("additions", "additions")} · −
                      {diffSummary.removals} {text("removals", "removals")}
                    </span>
                    {diffSummary.note ? <p>{diffSummary.note}</p> : null}
                  </div>
                ) : (
                  <span data-testid={`version-diff-summary-${version}`}>
                    {text("no-comparison", "No comparison has been run.")}
                  </span>
                )}
              </section>
            </div>
          </div>
        )}
      </div>
    </div>
  );
});
