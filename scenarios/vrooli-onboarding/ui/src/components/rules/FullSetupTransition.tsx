import type { FullSetupTransitionPlan } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../../i18n";
import { size } from "../../lib/words";
import { type Fact, Facts, Note } from "../pieces/words";
import { type PlanCost, clean, planCosts, profileName, type ReviewInput } from "./fullSetupCopy";
import {
  BlockerList,
  BoundariesSummary,
  CostCards,
  DependenciesSummary,
  PlanDetails,
  UnknownsSummary,
} from "./fullSetupParts";
import type { RecoveryDecision } from "./fullSetupTransitionCopy";

export type AskedTransition =
  | { kind: "upgrade"; input: ReviewInput; plan: FullSetupTransitionPlan }
  | { kind: "rollback"; plan: FullSetupTransitionPlan };

export function RecoveryNotice({ decision }: { decision: RecoveryDecision }) {
  if (!decision.notice) return null;
  return <Note tone={decision.tone} icon="mind">{decision.notice}</Note>;
}

export function TransitionPlanned({ asked }: { asked: AskedTransition }) {
  const { plan } = asked;
  const rollback = asked.kind === "rollback";
  const from = clean(plan.from?.version || "");
  const to = clean(plan.release?.version || "");
  const profile = clean(plan.profile || "");
  const footprint = plan.footprint;
  const acquisition = plan.acquisition;
  const unknowns = footprint?.unknowns ?? [];
  const dependencies = plan.dependencies;
  const boundaries = plan.approvalBoundaries;
  const retained = plan.retainedGeneration;
  const extra: PlanCost[] = [];
  if (rollback && retained && retained.bytes > 0n) {
    extra.push({ label: t("fullSetup.copyUsed"), value: size(retained.bytes), detail: t("fullSetup.copyUsedDetail") });
  }
  const costs = planCosts(acquisition, footprint, extra);
  const hasSizes = costs.length > 0 ||
    Boolean(acquisition && (acquisition.downloadBytes || acquisition.localBytes || acquisition.reuseBytes || acquisition.totalBytes)) ||
    Boolean(footprint && (footprint.sourceArchiveBytes || footprint.sourceExpandedBytes || footprint.installedBytes || footprint.reserveBytes || footprint.volumes.length));
  const facts: Fact[] = [];
  if (from) facts.push([t("fullSetup.nowVersion"), from]);
  if (to) facts.push([t(rollback ? "fullSetup.restoresVersion" : "fullSetup.changesTo"), to]);
  if (profile) facts.push([t("fullSetup.profileLabel"), profileName(profile)]);
  facts.push([t("fullSetup.ownedBy"), t("fullSetup.ownedValue")]);
  facts.push([t("fullSetup.stays"), t("fullSetup.staysValue")]);
  if (!rollback && from) facts.push([t("fullSetup.keptFor"), from]);
  const allPresent = dependencies.length > 0 && dependencies.every((dependency) => dependency.present);
  return (
    <>
      <BlockerList blockers={plan.blockers} friendly />
      <Facts facts={facts} />
      <CostCards costs={costs} />
      {!hasSizes && !unknowns.length ? <p className="fine">{t(rollback ? "fullSetup.noDownloadCost" : "fullSetup.unknownSizes")}</p> : null}
      <PlanDetails release={plan.release} acquisition={acquisition} footprint={footprint} reviewSha256={plan.reviewSha256} />
      <DependenciesSummary dependencies={dependencies} open={!allPresent} runSetup={Boolean(plan.selection?.runSetup)} />
      <UnknownsSummary unknowns={unknowns} />
      <BoundariesSummary boundaries={boundaries} />
      <p className="fine">{t(rollback ? plan.state === "recovering" ? "fullSetup.rollbackRecoverNote" : "fullSetup.rollbackNote" : "fullSetup.upgradeNote")}</p>
    </>
  );
}
