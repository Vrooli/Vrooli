import type {
  ChannelSetupPlatform,
  ChannelSetupStatus,
  ChannelSetupStatusProvider,
  ChannelSetupStepStatus,
} from "../../../api/channelSetup";

/**
 * Test doubles for the channel setup provider.
 *
 * The provider seam exists so this surface can be exercised — and demonstrated —
 * without the status endpoint. Nothing here is imported by production code.
 */

export function makeChannelSetupStep(
  overrides: Partial<ChannelSetupStepStatus> & Pick<ChannelSetupStepStatus, "id">,
): ChannelSetupStepStatus {
  return { status: "todo", ...overrides };
}

/** A typed default status: nothing connected, nothing reported. */
export function makeChannelSetupStatus(
  overrides: Partial<ChannelSetupStatus> = {},
): ChannelSetupStatus {
  return {
    kind: "phone",
    platform: "ios",
    steps: [],
    messages_signed_in: false,
    forwarding_enabled: false,
    fda_granted: false,
    last_message_at: null,
    ready: false,
    ...overrides,
  };
}

export interface MockChannelSetupStatusProvider extends ChannelSetupStatusProvider {
  /** Every platform queried, in order — lets a test assert the polled platform. */
  readonly calls: ChannelSetupPlatform[];
  /** Advance a scripted provider to its next response. */
  readonly advance: () => void;
}

/** A single status, a script of them, or a function that computes one. */
export type ChannelSetupStatusScript =
  | ChannelSetupStatus
  | ChannelSetupStatus[]
  | (() => ChannelSetupStatus);

/**
 * A scripted provider.
 *
 * Pass one status for a steady state, an array to drive a step from `todo` to
 * `done` (each call returns the next entry, holding the last one once the
 * script is exhausted), or a function for a fully computed answer.
 */
export function createMockChannelSetupStatusProvider(
  script: ChannelSetupStatusScript,
  options: { readonly name?: string } = {},
): MockChannelSetupStatusProvider {
  const calls: ChannelSetupPlatform[] = [];
  let index = 0;
  const next = (): ChannelSetupStatus => {
    if (typeof script === "function") return script();
    if (Array.isArray(script)) {
      const value = script[Math.min(index, script.length - 1)];
      if (index < script.length - 1) index += 1;
      return value ?? makeChannelSetupStatus();
    }
    return script;
  };
  return {
    name: options.name ?? "mock",
    calls,
    advance: () => {
      index += 1;
    },
    fetchStatus: (platform: ChannelSetupPlatform) => {
      calls.push(platform);
      return Promise.resolve(next());
    },
  };
}

/** A provider that always fails — the "endpoint is not deployed yet" case. */
export function createFailingChannelSetupStatusProvider(
  message = "setup status unavailable",
): ChannelSetupStatusProvider {
  return {
    name: "failing",
    fetchStatus: () => Promise.reject(new Error(message)),
  };
}
