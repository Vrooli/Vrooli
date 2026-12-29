import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import {
  ExecuteGitSourceResponseSchema,
  GitSourceInspectionSchema,
  GitSourceService,
  ReferenceKind,
  RepositoryKind,
} from "@vrooli/proto-types/vrooli-onboarding/v1/gitsource/gitsource_pb";

export interface FakeGitSourceOptions {
  /** The pinned inspection returned by InspectGitSource. */
  gitSourceInspection?: MessageInitShape<typeof GitSourceInspectionSchema>;
  /** The build result returned by ExecuteGitSource. Defaults to a verified signed package. */
  gitSourceResult?: MessageInitShape<typeof ExecuteGitSourceResponseSchema>;
  /** The verified result after a successful bind. */
  gitSourceBoundResult?: MessageInitShape<typeof ExecuteGitSourceResponseSchema>;
  /** Called when the verify-release bind request reaches the server stub. */
  gitSourceOnBind?: () => void;
  /** Any source inspection is refused with this sentence. */
  gitSourceRefusal?: string;
}

const REVIEW = "gitreview-test";
const PACKAGE = "gitpkg-test";
const PLAN = "git-plan-1";

const inspection = {
  repositoryKind: RepositoryKind.OFFICIAL,
  reference: { kind: ReferenceKind.BRANCH, name: "agi", commit: "b".repeat(40) },
  sourceSnapshot: "pinned-git-commit",
  contentManifestSha256: "c".repeat(64),
  scenarioTreeSha256: "d".repeat(64),
  scenarioRoot: "scenarios/paint-box",
  fileCount: 12,
  scenarioVersion: "1.4.0",
  buildTarget: "package",
  os: "linux",
  arch: "amd64",
  builder: "vrooli scenario package",
  packaging: "desktop-component",
  signing: "separate-release-approval-or-bind",
  trust: "signed release package required",
  isolation: "workspace-sandbox protected",
  requirements: [
    { id: "git", satisfied: true, detail: "git is available for pinned acquisition" },
    { id: "workspace-sandbox", satisfied: true, detail: "protected isolation is configured" },
    { id: "builder-toolchain", satisfied: true, detail: "builder is configured" },
    { id: "release-signing", satisfied: false, detail: "separate release approval or bind is required" },
    { id: "trust-anchor", satisfied: true, detail: "publisher trust anchor is configured" },
  ],
};

const result = {
  status: "artifact_verified",
  packageHandle: PACKAGE,
  appId: "paint-box",
  appName: "Paint Box",
  version: "1.4.0",
  reference: { kind: ReferenceKind.BRANCH, name: "agi", commit: "b".repeat(40) },
  artifact: {
    kind: "signed-app-package",
    name: "component.tar.gz",
    sha256: "e".repeat(64),
    sizeBytes: 40n * 1024n * 1024n,
    entryName: "entry.signed.json",
    entrySha256: "f".repeat(64),
    signed: true,
    appId: "paint-box",
    appVersion: "1.4.0",
    appOs: "linux",
    appArch: "amd64",
    startupProof: true,
  },
  isolation: "workspace-sandbox · full · network-deny, filesystem-write-containment",
  outstanding: [],
  trust: "signed release package required",
  guidance: "The package is signed and verified. Review the installation before anything changes.",
  requirements: [],
};

/** A synthetic producer for the screens. The server covers the real wire boundary. */
export class FakeGitSource {
  constructor(private readonly options: FakeGitSourceOptions, private readonly onPlan: (planId: string) => void) {}

  routes(router: ConnectRouter): void {
    router.service(GitSourceService, {
      inspectGitSource: () => {
        if (this.options.gitSourceRefusal) throw new ConnectError(this.options.gitSourceRefusal, Code.FailedPrecondition);
        const override = this.options.gitSourceInspection as Record<string, unknown> | undefined;
        return { reviewHandle: REVIEW, inspection: create(GitSourceInspectionSchema, { ...inspection, ...(override ?? {}) }) };
      },
      executeGitSource: ({ reviewHandle }) => {
        if (reviewHandle !== REVIEW) throw new ConnectError("That source review is not one we made.", Code.InvalidArgument);
        const override = this.options.gitSourceResult as Record<string, unknown> | undefined;
        const artifact = override?.artifact as Record<string, unknown> | undefined;
        return create(ExecuteGitSourceResponseSchema, {
          ...result, ...(override ?? {}),
          artifact: artifact ? { ...result.artifact, ...artifact } : result.artifact,
        });
      },
      bindGitSource: ({ reviewHandle, entrySignedJson, componentArchiveBase64, startupJson }) => {
        this.options.gitSourceOnBind?.();
        if (reviewHandle !== REVIEW) throw new ConnectError("That source review is not one we made.", Code.InvalidArgument);
        if (!entrySignedJson.trim() || !componentArchiveBase64.trim()) throw new ConnectError("Choose a signed entry and archive to bind.", Code.InvalidArgument);
        const override = this.options.gitSourceResult as Record<string, unknown> | undefined;
        const desktop = Boolean((this.options.gitSourceInspection as Record<string, unknown> | undefined)?.requiresStartupProof);
        const startup = (startupJson ?? "").trim();
        if (startup.length > 1_000_000) throw new ConnectError("Choose a startup proof file that is 1 MB or smaller.", Code.InvalidArgument);
        if (!desktop && startup) throw new ConnectError("Startup proof applies only to a desktop build.", Code.InvalidArgument);
        if (desktop && (!startup || !startup.startsWith("{"))) {
          throw new ConnectError("Choose the matching startup proof from the reviewed release files.", Code.InvalidArgument);
        }
        const bound = this.options.gitSourceBoundResult as Record<string, unknown> | undefined;
        if (bound) {
          const artifact = bound.artifact as Record<string, unknown> | undefined;
          return create(ExecuteGitSourceResponseSchema, {
            ...result, ...bound,
            artifact: artifact ? { ...result.artifact, ...artifact } : result.artifact,
          });
        }
        if (desktop) {
          const artifact = override?.artifact as Record<string, unknown> | undefined;
          return create(ExecuteGitSourceResponseSchema, {
            ...result, ...(override ?? {}),
            status: "artifact_verified",
            packageHandle: PACKAGE,
            outstanding: [],
            artifact: {
              ...result.artifact, ...(artifact ?? {}),
              kind: "signed-app-package",
              name: "component.tar.gz",
              entryName: "entry.signed.json",
              entrySha256: "f".repeat(64),
              signed: true,
              startupProof: true,
            },
          });
        }
        return create(ExecuteGitSourceResponseSchema, { ...result, ...(override ?? {}) });
      },
      planGitSource: ({ packageHandle }) => {
        if (packageHandle !== PACKAGE) throw new ConnectError("That built package is not one we made.", Code.InvalidArgument);
        this.onPlan(PLAN);
        return { planId: PLAN, appId: "paint-box", appName: "Paint Box", version: "1.4.0", sourceFingerprint: "a".repeat(64) };
      },
    });
  }
}
