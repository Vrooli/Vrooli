import type { CandidateQualificationReceipt } from "../../api/releaseContracts";

export function qualifiedPackageFixture(args: {
  scenario: string;
  profile: string;
  candidate: string;
  manifest: string;
  source: string;
  commit: string;
  destination: string;
  epoch: number;
  signer: string;
  windows?: boolean;
}) {
  const target = args.windows
    ? {
        id: "win-x64",
        platform: "windows",
        os: "windows",
        architecture: "x64",
        format: "nsis",
      }
    : {
        id: "linux-x64",
        platform: "linux",
        os: "linux",
        architecture: "x64",
        format: "appimage",
      };
  const common = {
    scenario: args.scenario,
    profile_id: args.profile,
    candidate_commit: args.commit,
    candidate_id: args.candidate,
    channel: "stable",
    policy_version: 3,
    destination_revision_id: args.destination,
    authorization_epoch: args.epoch,
  };
  const bound = {
    signature_digest: "sha512:" + "a".repeat(128),
    signer_ref: args.signer,
    size_bytes: 8192,
  };
  const artifact = {
    ...bound,
    target,
    immutable_ref: "s2d-custody:fixture",
    digest: "sha256:" + "f".repeat(64),
  };
  const inventory = args.windows
    ? {
        "windows.inventory_sha256": "sha256:" + "1".repeat(64),
        "windows.payload_sha256": "sha256:" + "2".repeat(64),
      }
    : undefined;
  const receipt: Pick<
    CandidateQualificationReceipt,
    "release_qualification" | "s2d_candidate_artifact"
  > = {
    release_qualification: {
      ...common,
      artifact_digest: args.manifest,
      targets: [target.id],
    },
    s2d_candidate_artifact: {
      ...bound,
      object_id: "fixture",
      target_artifact_digest: artifact.digest,
      source_release_digest: args.source,
      target: target.id,
      platform: target.platform,
      architecture: target.architecture,
      format: target.format,
      qualification: {
        ...common,
        artifact_manifest_digest: args.manifest,
        target: target.id,
      },
      ...(inventory
        ? {
            inventory_digest: inventory["windows.inventory_sha256"],
            payload_digest: inventory["windows.payload_sha256"],
            installation_scopes: ["all-users", "current-user"],
          }
        : {}),
    },
  };
  return { target, artifact, inventory, receipt };
}
