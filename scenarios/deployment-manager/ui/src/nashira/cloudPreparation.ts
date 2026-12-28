import { operatorApi } from "../api/operator";
import type {
  CandidateIntentInput,
  CandidatePreparationContext,
} from "../api/releaseContracts";
import {
  buildCloudCandidateRelease,
  createCandidateIntent,
  reserveCandidateIntent,
  getCandidateIntent,
  startCandidateQualification,
  type DeploymentProfile,
  type CloudDeploymentOption,
} from "../lib/api";
import type { CandidatePreparationLink } from "../features/releases/candidatePreparationLink";

export type CloudProps = {
  profile: DeploymentProfile;
  environment: string;
  target?: CloudDeploymentOption;
};

export function cloudBuildKind({ profile, environment, target }: CloudProps) {
  if (profile.scenario === "web-console" && environment === "staging")
    return profile.id === "web-console/staging" ? "staging" : "switch-profile";
  if (
    profile.scenario === "landing-page-business-suite" &&
    environment === "production" &&
    target
  )
    return "production";
  return "unavailable";
}

export type Draft = {
  commit: string;
  version: string;
  region: string;
  revision?: string;
  digest?: string;
  intent?: string;
  link?: CandidatePreparationLink;
};

export function preparationKey({ profile, environment, target }: CloudProps) {
  return (
    "deployment-manager:prepare:" +
    JSON.stringify([
      profile.scenario,
      profile.id,
      profile.version,
      environment,
      target?.deployment_id,
      target?.target_id,
    ])
  );
}

export function readDraft(key: string) {
  try {
    const draft = JSON.parse(
      sessionStorage.getItem(key) ?? "null",
    ) as Draft | null;
    if (
      draft &&
      /^[0-9a-f]{40}$/.test(draft.commit) &&
      typeof draft.version === "string" &&
      draft.version &&
      ["nbg1", "fsn1"].includes(draft.region)
    )
      return draft;
  } catch {
    /* The write check below runs before any work starts. */
  }
  return null;
}

// The service owns signing inputs and immutable bindings. Only save the lookup
// keys and user-selected version here, never the operator's contact details.
export function writeDraft(key: string, draft: Draft | null) {
  try {
    if (draft) sessionStorage.setItem(key, JSON.stringify(draft));
    else sessionStorage.removeItem(key);
  } catch {
    throw new Error(
      "Allow storage for this tab to keep the build recoverable, then try again.",
    );
  }
}

const digest = /^[a-f0-9]{64}$/;

type Options = CloudProps & {
  ctx: CandidatePreparationContext;
  draft: Draft;
  team: string;
  contact: string;
  phase: (step: string) => void;
  save: (draft: Draft) => void;
};

export async function prepareCloudBuild({
  profile,
  environment,
  target,
  ctx,
  draft,
  team,
  contact,
  phase,
  save,
}: Options) {
  const { commit, region } = draft;
  const channel = environment === "production" ? "stable" : environment;
  const kind = cloudBuildKind({ profile, environment, target });
  const webConsole = kind === "staging";
  if (kind === "switch-profile")
    throw new Error(
      "Open the Web Console staging profile to prepare signed updates.",
    );
  if (kind === "unavailable") {
    throw new Error(
      "This app and environment don’t have a signed release path yet.",
    );
  }
  if (
    !/^[a-f0-9]{40}$/.test(commit) ||
    ctx.profile_id !== profile.id ||
    ctx.profile_version !== profile.version ||
    ctx.scenario !== profile.scenario ||
    !ctx.linux_signer_ref
  )
    throw new Error(
      "Refresh the profile and check its Linux signing identity.",
    );
  save(draft);
  let revision = draft.revision;
  if (!revision) {
    phase("Confirming the destination and current policy…");
    const result = await operatorApi.prepareCloudDestination({
      profileId: profile.id,
      expectedProfileVersion: profile.version,
      environment,
      deploymentId: target?.deployment_id,
      targetId: target?.target_id,
      acquireRegion: target ? undefined : region,
    });
    const destination = result.destination?.revision;
    if (
      !destination?.destinationRevisionId ||
      destination.destinationRevisionId !==
        result.destination?.destinationRevisionId ||
      destination.kind !== (target ? "cloud" : "cloud-provision") ||
      destination.destinationId !==
        (target?.deployment_id || "staging.vrooli.com/" + region) ||
      destination.channel !== channel
    )
      throw new Error("The saved destination doesn’t match your selection.");
    revision = destination.destinationRevisionId;
    save((draft = { ...draft, revision }));
  }
  let source = draft.digest;
  if (!source) {
    phase("Building the clean Linux source bundle…");
    const build = await buildCloudCandidateRelease(
      commit,
      profile.scenario,
      "linux",
      "amd64",
    );
    if (
      !build.complete ||
      build.scenario_id !== profile.scenario ||
      build.source_commit !== commit ||
      !digest.test(build.release_digest) ||
      !digest.test(build.bundle_sha256) ||
      build.goos !== "linux" ||
      build.goarch !== "amd64"
    )
      throw new Error(
        "The cloud builder didn't confirm this app, source and Linux bundle. Try a fresh build.",
      );
    source = build.release_digest;
    save((draft = { ...draft, digest: source }));
  }
  const linux = {
    id: "linux-x64",
    platform: "linux",
    os: "linux",
    architecture: "x64",
    format: webConsole ? "tar.gz" : "appimage",
  };
  const input: CandidateIntentInput = {
    scenario: profile.scenario,
    profileId: profile.id,
    candidateCommit: commit,
    profileRevision: ctx.profile_revision,
    expectedLinuxSignerRef: ctx.linux_signer_ref,
    policyDigest: ctx.policy_digest,
    policyVersion: ctx.policy_version,
    targets: [linux],
    channel,
    authorizationEpoch: BigInt(profile.version),
    destinationRevisionId: revision,
    sourceReleaseDigest: source,
    capabilityDeclaration: {
      customer_contact: contact,
      support_owner: team,
      incident_owner: team,
      release_authority: team,
      rollback_authority: team,
      degraded_mode_authority: team,
    },
  };
  phase(
    draft.intent ? "Checking for a signed copy…" : "Saving your build request…",
  );
  const record = draft.intent
    ? await getCandidateIntent(draft.intent)
    : await reserveCandidateIntent(input);
  const id = record.candidate_intent?.candidate_intent_id;
  const stored = record.candidate_intent?.intent;
  if (
    !id ||
    (draft.intent && id !== draft.intent) ||
    !stored ||
    stored.scenario !== profile.scenario ||
    stored.profile_id !== profile.id ||
    stored.profile_revision !== ctx.profile_revision ||
    Number(stored.authorization_epoch) !== profile.version ||
    stored.expected_linux_signer_ref !== ctx.linux_signer_ref ||
    stored.policy_version !== ctx.policy_version ||
    stored.policy_digest !== ctx.policy_digest ||
    stored.destination_revision_id !== revision ||
    stored.candidate_commit !== commit ||
    stored.channel !== channel ||
    stored.source_release_digest !== source ||
    stored.targets?.length !== 1 ||
    Object.entries(linux).some(
      ([key, value]) =>
        stored.targets[0]?.[key as keyof typeof linux] !== value,
    ) ||
    !stored.capability_declaration?.customer_contact
  )
    throw new Error(
      "This request no longer matches your build, signer or policy. Start a new build.",
    );
  save((draft = { ...draft, intent: id }));
  phase("Signing the exact build with Scenario to Desktop…");
  const signed = record.candidate
    ? record
    : await createCandidateIntent({
        ...input,
        capabilityDeclaration: stored.capability_declaration,
      });
  const candidate = signed.candidate;
  if (
    !candidate?.candidate_id ||
    !candidate.artifact_manifest_digest ||
    id !== signed.candidate_intent?.candidate_intent_id ||
    candidate.candidate.source_revision !== commit
  )
    throw new Error("The signed build didn’t match the saved request.");
  if (
    draft.link &&
    draft.link.candidate_id === candidate.candidate_id &&
    draft.link.candidate_intent_id === id &&
    draft.link.artifact_manifest_digest ===
      candidate.artifact_manifest_digest &&
    draft.link.receipt_id
  )
    return { revision, link: draft.link };
  phase("Starting the Test Genie customer journey checks…");
  const qualification = await startCandidateQualification(
    candidate.candidate_id,
    id,
  );
  if (
    !qualification.receipt?.receipt_id ||
    qualification.candidate_id !== candidate.candidate_id ||
    qualification.candidate_intent_id !== id
  )
    throw new Error("Test Genie didn’t confirm a receipt for this build.");
  const link = {
    candidate_id: candidate.candidate_id,
    candidate_intent_id: id,
    artifact_manifest_digest: candidate.artifact_manifest_digest,
    receipt_id: qualification.receipt.receipt_id,
  };
  save({ ...draft, link });
  return { revision, link };
}
