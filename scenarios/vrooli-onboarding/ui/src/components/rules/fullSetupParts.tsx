import type {
  FullSetupAcquisition,
  FullSetupBlocker,
  FullSetupDependency,
  FullSetupFootprint,
  FullSetupPlan,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../../i18n";
import { sentence, size } from "../../lib/words";
import { Facts, Note, Words } from "../pieces/words";
import {
  type PlanCost,
  clean,
  dependencyDetail,
  dependencyRequiredVersion,
  dependencyVersionNotice,
  short,
  toolName,
} from "./fullSetupCopy";

export function CostCards({ costs }: { costs: PlanCost[] }) {
  if (!costs.length) return null;
  return (
    <ul className="plan-costs" aria-label={t("fullSetup.costs")}>
      {costs.map((cost) => (
        <li key={cost.label}>
          <b>{cost.label}</b>
          <strong>{cost.value}</strong>
          {cost.detail ? <span>{cost.detail}</span> : null}
        </li>
      ))}
    </ul>
  );
}

function blockerKey(code: string): string {
  switch (code) {
    case "not-an-upgrade": return "notAnUpgrade";
    case "current-installation-not-ready": return "currentNotReady";
    case "incompatible-profile": return "incompatibleProfile";
    case "incompatible-target": return "incompatibleTarget";
    case "incompatible-location": return "incompatibleLocation";
    case "incompatible-source-location": return "incompatibleSource";
    case "insufficient-space": return "insufficientSpace";
    case "destination-occupied": return "destinationOccupied";
    case "already-at-retained-generation": return "alreadyRetained";
    case "no-retained-generation": return "noRetained";
    case "retained-generation-unavailable": return "retainedUnavailable";
    case "retained-generation-changed":
    case "retained-generation-mismatch": return "retainedChanged";
    case "missing-dependency": return "missingDependency";
    case "source-tree-changed": return "sourceChanged";
    case "unclear-ownership":
    case "unclear-evidence": return "unclearOwnership";
    case "transition-history-missing":
    case "transition-history-mismatch": return "missingHistory";
    case "full-setup-in-progress": return "setupInProgress";
    case "different-full-setup-in-progress": return "differentSetupInProgress";
    case "setup-failed": return "setupFailed";
    case "setup-not-completed": return "setupNotCompleted";
    case "go-toolchain-too-old": return "goToolchainTooOld";
    case "active-service": return "activeService";
    case "unsupported-target": return "unsupportedTarget";
    case "runtime-removal-in-progress": return "removalInProgress";
    default: return "";
  }
}

export function BlockerList({ blockers, friendly = false }: { blockers: FullSetupBlocker[]; friendly?: boolean }) {
  if (!blockers.length) return null;
  return (
    <div role="alert">
      {blockers.map((blocker) => {
        const key = friendly ? blockerKey(blocker.code) : "";
        const plain = key ? t(`fullSetup.blocker.${key}`) : "";
        const detail = clean(blocker.detail) || clean(blocker.code) || t("fullSetup.blockedReason");
        return (
          <div key={`${blocker.code}-${blocker.detail}`}>
            <Note tone="bad" icon="mind">{sentence(plain || detail)}</Note>
            {plain && detail !== plain ? <p className="fine">{sentence(detail)}</p> : null}
          </div>
        );
      })}
    </div>
  );
}

export function PlanDetails({ release, acquisition, footprint, reviewSha256 }: {
  release?: FullSetupPlan["release"];
  acquisition?: FullSetupAcquisition;
  footprint?: FullSetupFootprint;
  reviewSha256: string;
}) {
  return (
    <details className="more full-details">
      <summary>{t("fullSetup.details")}</summary>
      <Facts
        facts={[
          release?.revision && [t("managed.build"), short(release.revision)],
          acquisition && acquisition.totalBytes > 0n && [t("fullSetup.totalFiles"), size(acquisition.totalBytes)],
          footprint && footprint.sourceArchiveBytes > 0n && [t("fullSetup.sourceArchive"), size(footprint.sourceArchiveBytes)],
          footprint && footprint.sourceExpandedBytes > 0n && [t("fullSetup.sourceExpanded"), size(footprint.sourceExpandedBytes)],
          footprint && footprint.reserveBytes > 0n && [t("fullSetup.reserve"), size(footprint.reserveBytes)],
          [t("managed.reviewDigest"), <code key="digest">{reviewSha256}</code>],
        ]}
      />
    </details>
  );
}

export function DependencyList({ dependencies, runSetup = false, showVersionNote = true }: {
  dependencies: FullSetupDependency[];
  runSetup?: boolean;
  showVersionNote?: boolean;
}) {
  const notice = showVersionNote ? dependencyVersionNotice(dependencies, runSetup) : "";
  return (
    <>
      <ul className="list tight">
        {dependencies.map((dependency) => {
          const pinned = Boolean(dependencyRequiredVersion(dependency));
          const state = dependency.present ? (pinned ? "fullSetup.foundByName" : "fullSetup.found") : "fullSetup.missing";
          return (
            <li key={`${dependency.name}-${dependency.requiredBy}`}>
              <Words name={toolName(dependency.name)} note={dependencyDetail(dependency)} />
              <span className="side">{t(state)}</span>
            </li>
          );
        })}
      </ul>
      {notice ? <p className="fine">{notice}</p> : null}
      <details className="more dependency-proof">
        <summary>{t("fullSetup.dependencyProof")}</summary>
        {dependencies.map((dependency) => (
          <p className="fine" key={`${dependency.name}-${dependency.requiredBy}-proof`}>
            <b>{`${toolName(dependency.name)} ·`}</b>{" "}
            <code>{clean(dependency.requiredBy) || t("fullSetup.dependencyRequiredBy")}</code>{" · "}
            <code>{clean(dependency.detail) || t("fullSetup.checkDetailUnknown")}</code>
          </p>
        ))}
      </details>
    </>
  );
}

export function DependenciesSummary({ dependencies, open = true, runSetup = false }: {
  dependencies: FullSetupDependency[];
  open?: boolean;
  runSetup?: boolean;
}) {
  if (!dependencies.length) return null;
  const showVersionNote = Boolean(dependencyVersionNotice(dependencies, runSetup));
  return (
    <details className="more" open={open || showVersionNote}>
      <summary>{t("fullSetup.needs")}</summary>
      <DependencyList dependencies={dependencies} runSetup={runSetup} />
    </details>
  );
}

export function UnknownsSummary({ unknowns }: { unknowns: { item: string; why: string }[] }) {
  if (!unknowns.length) return null;
  return (
    <details className="more" open>
      <summary>{t("fullSetup.unknown")}</summary>
      <ul className="list tight">
        {unknowns.map((unknown) => (
          <li key={`${unknown.item}-${unknown.why}`}>
            <Words name={clean(unknown.item) || t("fullSetup.unknownItem")} note={clean(unknown.why) || t("fullSetup.unknownWhy")} />
          </li>
        ))}
      </ul>
    </details>
  );
}

export function BoundariesSummary({ boundaries }: { boundaries: FullSetupPlan["approvalBoundaries"] }) {
  if (!boundaries.length) return null;
  return (
    <details className="more" open>
      <summary>{t("fullSetup.notIncluded")}</summary>
      <ul className="list tight">
        {boundaries.map((boundary) => {
          const detail = clean(boundary.detail) || t("fullSetup.aBoundary");
          const scope = clean(boundary.scope) || clean(boundary.code);
          return (
            <li key={`${boundary.code}-${detail}`}>
              <Words name={sentence(detail)} note={scope || undefined} />
              <span className="side">{t(boundary.included ? "fullSetup.included" : boundary.requiresSeparateApproval ? "fullSetup.separate" : "fullSetup.noted")}</span>
            </li>
          );
        })}
      </ul>
    </details>
  );
}
