import type {
  CandidateIntentIdentity,
  CandidateQualificationReceipt,
  ReleaseCandidate,
} from "../../api/releaseContracts";

// The read API verifies the durable output with Test Genie. Also bind the
// returned identity to the screen's selected release, since a link or a
// restored tab can refer to an entirely valid receipt for a different build.
type Selection = Pick<
  CandidateIntentIdentity,
  | "scenario"
  | "profile_id"
  | "candidate_commit"
  | "policy_version"
  | "channel"
  | "destination_revision_id"
  | "authorization_epoch"
  | "targets"
  | "source_release_digest"
> & { candidate_id: string; artifact_manifest_digest: string };

export function matchesQualification(
  receipt: CandidateQualificationReceipt | undefined,
  selection: Selection,
): boolean {
  const q = receipt?.release_qualification;
  const pkg = receipt?.s2d_candidate_artifact;
  const retained = pkg?.qualification;
  const target = selection.targets?.[0];
  if (
    !target ||
    selection.targets.length !== 1 ||
    !q ||
    !pkg ||
    !retained ||
    !pkg.target_artifact_digest ||
    !pkg.object_id ||
    !selection.candidate_id ||
    !selection.artifact_manifest_digest ||
    !selection.source_release_digest
  )
    return false;
  return (
    q.targets?.length === 1 &&
    q.targets[0] === target.id &&
    pkg.target === target.id &&
    pkg.platform === target.platform &&
    pkg.source_release_digest === selection.source_release_digest &&
    retained.target === target.id &&
    q.artifact_digest === selection.artifact_manifest_digest &&
    retained.artifact_manifest_digest === selection.artifact_manifest_digest &&
    [q, retained].every(
      (item) =>
        item.scenario === selection.scenario &&
        item.profile_id === selection.profile_id &&
        item.candidate_id === selection.candidate_id &&
        item.candidate_commit === selection.candidate_commit &&
        item.channel === selection.channel &&
        item.policy_version === selection.policy_version &&
        item.destination_revision_id === selection.destination_revision_id &&
        String(item.authorization_epoch) ===
          String(selection.authorization_epoch),
    )
  );
}

export function matchesPackage(
  receipt: CandidateQualificationReceipt,
  candidate: ReleaseCandidate,
  signer: string | undefined,
  scopes: string[] = [],
): boolean {
  const pkg = receipt.s2d_candidate_artifact;
  const a = candidate.artifacts?.[0];
  if (!pkg || !a || !signer || candidate.artifacts.length !== 1) return false;
  if (
    pkg.platform === "windows" &&
    (!pkg.inventory_digest ||
      !pkg.payload_digest ||
      pkg.inventory_digest !==
        candidate.build_inputs?.["windows.inventory_sha256"] ||
      pkg.payload_digest !== candidate.build_inputs?.["windows.payload_sha256"])
  )
    return false;
  return (
    a.target?.id === pkg.target &&
    a.target.platform === pkg.platform &&
    a.target.architecture === pkg.architecture &&
    a.target.format === pkg.format &&
    a.signer_ref === signer &&
    pkg.signer_ref === signer &&
    a.immutable_ref === "s2d-custody:" + pkg.object_id &&
    a.digest === pkg.target_artifact_digest &&
    !!a.signature_digest &&
    a.signature_digest === pkg.signature_digest &&
    Number(a.size_bytes) > 0 &&
    String(a.size_bytes) === String(pkg.size_bytes) &&
    JSON.stringify(pkg.installation_scopes ?? []) === JSON.stringify(scopes)
  );
}
