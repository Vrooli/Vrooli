import type { MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import {
  type CheckReleaseResponseSchema,
  type CheckedReleaseSchema,
  ReleaseCheckOutcome,
  ReleaseService,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

export type FakeReleaseCheckOutcome =
  | "found"
  | "no_stable_release"
  | "unsupported"
  | "offline"
  | "stale"
  | "refused"
  | "unspecified";

export interface FakeReleaseDiscoveryOptions {
  /** The result of the next explicit human-initiated release check. */
  releaseCheck?: FakeReleaseCheckOutcome;
  /** Exact version returned when releaseCheck is found. */
  releaseCheckVersion?: string;
  /** UI-safe detail returned with the outcome. */
  releaseCheckDetail?: string;
  /** Wait for this promise before answering, to exercise busy and racing UI. */
  releaseCheckGate?: Promise<void>;
  /** Throw this transport error instead of returning an outcome. */
  releaseCheckError?: ConnectError;
  /** Simulate a malformed response with advice_only false. */
  releaseCheckNotAdviceOnly?: boolean;
  /** Simulate a response naming another source than the request. */
  releaseCheckSourceId?: string;
}

export interface ReleaseCheckCall {
  target: string;
  sourceId: string;
  profile: string;
  version: string;
}

const OUTCOMES: Record<Exclude<FakeReleaseCheckOutcome, "found">, ReleaseCheckOutcome> = {
  no_stable_release: ReleaseCheckOutcome.NO_STABLE_RELEASE,
  unsupported: ReleaseCheckOutcome.UNSUPPORTED,
  offline: ReleaseCheckOutcome.OFFLINE,
  stale: ReleaseCheckOutcome.STALE,
  refused: ReleaseCheckOutcome.REFUSED,
  unspecified: ReleaseCheckOutcome.UNSPECIFIED,
};

/** The shared explicit release check in memory. It installs and changes nothing. */
export class FakeReleaseDiscovery {
  readonly calls: ReleaseCheckCall[] = [];

  constructor(private readonly computer: () => Computer, private readonly options: FakeReleaseDiscoveryOptions = {}) {}

  routes = (router: ConnectRouter): void => {
    router.service(ReleaseService, {
      checkRelease: async ({ target, sourceId, profile, version }) => {
        this.calls.push({ target, sourceId, profile, version });
        await this.options.releaseCheckGate;
        if (this.options.releaseCheckError) throw this.options.releaseCheckError;
        if (target !== "" && target !== "local") throw new ConnectError("Only the local computer may check for a release.", Code.FailedPrecondition);
        if (!sourceId || !profile) throw new ConnectError("Choose a source and setup type first.", Code.InvalidArgument);
        const outcome = this.options.releaseCheck ?? "found";
        if (outcome === "found") {
          const release: MessageInitShape<typeof CheckedReleaseSchema> = {
            sourceId: this.options.releaseCheckSourceId ?? sourceId,
            version: this.options.releaseCheckVersion ?? "v2.0.0",
            revision: "0123456789abcdef",
            channel: "release",
            publisher: "Vrooli",
            manifestSha256: "a".repeat(64),
            targetOs: "windows",
            targetArch: "amd64",
            profile,
          };
          return {
            computer: this.computer(),
            outcome: ReleaseCheckOutcome.FOUND,
            adviceOnly: !this.options.releaseCheckNotAdviceOnly,
            detail: this.options.releaseCheckDetail ?? "",
            release,
          } satisfies MessageInitShape<typeof CheckReleaseResponseSchema>;
        }
        return {
          computer: this.computer(),
          outcome: OUTCOMES[outcome],
          adviceOnly: false,
          detail: this.options.releaseCheckDetail ?? "",
        } satisfies MessageInitShape<typeof CheckReleaseResponseSchema>;
      },
    });
  };
}
