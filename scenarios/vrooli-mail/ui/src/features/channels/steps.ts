import type { ChannelSetupPlatform, ChannelSetupStatus, ChannelSetupStepState } from "../../api/channelSetup";
import { strings, type TranslationKey } from "../../consts/strings";

/**
 * The step model for connecting a phone (messages) channel.
 *
 * This is the reusable "connect a channel" pattern: a channel declares one or
 * more *paths* (how you could reach it), each path is an ordered list of
 * *steps*, and every step names the live signal that proves it. The UI renders
 * whatever the model declares — it never hardcodes a step.
 *
 * Step ids are the vocabulary the backend workstream's status endpoint answers
 * with. A step the service does not report falls back to its own signal, so the
 * page is complete before the endpoint lands and stays correct once it does.
 */

/** Which device a step happens on. Drives the grouping heading. */
export type ChannelDevice = "mac" | "iphone" | "android" | "computer";

export const CHANNEL_DEVICES: readonly ChannelDevice[] = ["mac", "iphone", "android", "computer"];

/** Every step the model can declare. */
export type ChannelStepId =
  | "mac_signed_in"
  | "full_disk_access"
  | "forwarding"
  | "forwarding_code"
  | "shortcuts_automation"
  | "shortcuts_webhook"
  | "kde_connect_pair"
  | "sms_access"
  | "code_received";

/** The illustration drawn beside a step. One per step id, plus the hero. */
export type ChannelIllustrationId = ChannelStepId;

export interface ChannelStep {
  readonly id: ChannelStepId;
  readonly device: ChannelDevice;
  readonly titleKey: TranslationKey;
  /** One line: why this step is needed at all. */
  readonly whyKey: TranslationKey;
  /** Optional exact route through a settings screen, for steps that have one. */
  readonly detailKey?: TranslationKey;
  /**
   * True when the live signals prove this step is finished. Used when the
   * service does not report the step directly. `undefined` means "the service
   * is the only witness", which reads as `todo` until it says otherwise.
   */
  readonly done?: (status: ChannelSetupStatus) => boolean;
}

/**
 * The ids the UI uses to address a path. `ios` and `ios_only` are two ways to
 * reach the same platform, so they share one status query.
 */
export type ChannelPathId = "ios" | "ios_only" | "android";

export const CHANNEL_PATH_IDS: readonly ChannelPathId[] = ["ios", "ios_only", "android"];

export interface ChannelPath {
  readonly id: ChannelPathId;
  /** The platform this path is queried as. */
  readonly platform: ChannelSetupPlatform;
  readonly labelKey: TranslationKey;
  readonly summaryKey: TranslationKey;
  /** Exactly one path per platform is recommended; it is listed first. */
  readonly recommended: boolean;
  readonly steps: readonly ChannelStep[];
}

const signedIn = (status: ChannelSetupStatus) => status.messages_signed_in;
const forwarding = (status: ChannelSetupStatus) => status.forwarding_enabled;
const fullDiskAccess = (status: ChannelSetupStatus) => status.fda_granted;
const messageSeen = (status: ChannelSetupStatus) => Boolean(status.last_message_at);

/**
 * iPhone with a Mac — the recommended path. Two actions on the Mac, two on the
 * iPhone, one test at the end. Ordered by device so the operator is not walking
 * between machines: everything on the Mac first, then everything on the phone.
 */
const IOS_STEPS: readonly ChannelStep[] = [
  {
    id: "mac_signed_in",
    device: "mac",
    titleKey: strings.channels.phone.steps.mac_signed_in.title,
    whyKey: strings.channels.phone.steps.mac_signed_in.why,
    detailKey: strings.channels.phone.steps.mac_signed_in.detail,
    done: signedIn,
  },
  {
    id: "full_disk_access",
    device: "mac",
    titleKey: strings.channels.phone.steps.full_disk_access.title,
    whyKey: strings.channels.phone.steps.full_disk_access.why,
    detailKey: strings.channels.phone.steps.full_disk_access.detail,
    done: fullDiskAccess,
  },
  {
    id: "forwarding",
    device: "iphone",
    titleKey: strings.channels.phone.steps.forwarding.title,
    whyKey: strings.channels.phone.steps.forwarding.why,
    detailKey: strings.channels.phone.steps.forwarding.detail,
    done: forwarding,
  },
  {
    id: "forwarding_code",
    device: "iphone",
    titleKey: strings.channels.phone.steps.forwarding_code.title,
    whyKey: strings.channels.phone.steps.forwarding_code.why,
    done: forwarding,
  },
  {
    id: "code_received",
    device: "iphone",
    titleKey: strings.channels.phone.steps.code_received.title,
    whyKey: strings.channels.phone.steps.code_received.why,
    detailKey: strings.channels.phone.steps.code_received.detail,
    done: messageSeen,
  },
];

/**
 * iPhone without a Mac — the fallback. One automation, one address, one test.
 * Fewer steps, but new messages only: the page says so rather than hiding it.
 */
const IOS_ONLY_STEPS: readonly ChannelStep[] = [
  {
    id: "shortcuts_automation",
    device: "iphone",
    titleKey: strings.channels.phone.steps.shortcuts_automation.title,
    whyKey: strings.channels.phone.steps.shortcuts_automation.why,
    detailKey: strings.channels.phone.steps.shortcuts_automation.detail,
  },
  {
    id: "shortcuts_webhook",
    device: "iphone",
    titleKey: strings.channels.phone.steps.shortcuts_webhook.title,
    whyKey: strings.channels.phone.steps.shortcuts_webhook.why,
    detailKey: strings.channels.phone.steps.shortcuts_webhook.detail,
  },
  {
    id: "code_received",
    device: "iphone",
    titleKey: strings.channels.phone.steps.code_received.title,
    whyKey: strings.channels.phone.steps.code_received.why,
    detailKey: strings.channels.phone.steps.code_received.detail,
    done: messageSeen,
  },
];

/** Android — pair once, allow message access once, then prove it. */
const ANDROID_STEPS: readonly ChannelStep[] = [
  {
    id: "kde_connect_pair",
    device: "android",
    titleKey: strings.channels.phone.steps.kde_connect_pair.title,
    whyKey: strings.channels.phone.steps.kde_connect_pair.why,
    detailKey: strings.channels.phone.steps.kde_connect_pair.detail,
  },
  {
    id: "sms_access",
    device: "android",
    titleKey: strings.channels.phone.steps.sms_access.title,
    whyKey: strings.channels.phone.steps.sms_access.why,
    detailKey: strings.channels.phone.steps.sms_access.detail,
  },
  {
    id: "code_received",
    device: "android",
    titleKey: strings.channels.phone.steps.code_received.title,
    whyKey: strings.channels.phone.steps.code_received.why,
    detailKey: strings.channels.phone.steps.code_received.detail,
    done: messageSeen,
  },
];

/** Every path, recommended first. */
export const CHANNEL_PATHS: readonly ChannelPath[] = [
  {
    id: "ios",
    platform: "ios",
    labelKey: strings.channels.phone.path.ios,
    summaryKey: strings.channels.phone.path.iosSummary,
    recommended: true,
    steps: IOS_STEPS,
  },
  {
    id: "android",
    platform: "android",
    labelKey: strings.channels.phone.path.android,
    summaryKey: strings.channels.phone.path.androidSummary,
    recommended: false,
    steps: ANDROID_STEPS,
  },
  {
    id: "ios_only",
    platform: "ios",
    labelKey: strings.channels.phone.path.iosOnly,
    summaryKey: strings.channels.phone.path.iosOnlySummary,
    recommended: false,
    steps: IOS_ONLY_STEPS,
  },
];

export const CHANNEL_PATHS_BY_ID: Readonly<Record<ChannelPathId, ChannelPath>> = {
  ios: CHANNEL_PATHS[0] as ChannelPath,
  android: CHANNEL_PATHS[1] as ChannelPath,
  ios_only: CHANNEL_PATHS[2] as ChannelPath,
};

/** The platform the status endpoint is asked about for a given UI path. */
export function statusPlatformFor(path: ChannelPath): ChannelSetupPlatform {
  return path.platform;
}

/** Device heading keys, in the order devices appear in a path. */
export const CHANNEL_DEVICE_LABEL_KEYS: Readonly<Record<ChannelDevice, TranslationKey>> = {
  mac: strings.channels.phone.device.mac,
  iphone: strings.channels.phone.device.iphone,
  android: strings.channels.phone.device.android,
  computer: strings.channels.phone.device.computer,
};

export interface ResolvedStepState {
  readonly state: ChannelSetupStepState;
  /** Service-supplied explanation, when the step is blocked. */
  readonly detail?: string;
}

/**
 * What the service says about this step, falling back to the step's own signal.
 * A `blocked` report always wins — it is the service telling the operator
 * something the UI cannot infer.
 */
export function resolveStepState(
  step: ChannelStep,
  status: ChannelSetupStatus | undefined,
): ResolvedStepState {
  const reported = status?.steps.find((entry) => entry.id === step.id);
  if (reported) {
    return reported.detail ? { state: reported.status, detail: reported.detail } : { state: reported.status };
  }
  if (status && step.done?.(status)) return { state: "done" };
  return { state: "todo" };
}

export interface ChannelProgress {
  readonly done: number;
  readonly total: number;
  /** Index of the first step that is not done, or -1 when the path is complete. */
  readonly currentIndex: number;
  readonly blockedIndex: number;
}

export function resolveProgress(
  steps: readonly ChannelStep[],
  status: ChannelSetupStatus | undefined,
): ChannelProgress {
  const states = steps.map((step) => resolveStepState(step, status).state);
  const done = states.filter((state) => state === "done").length;
  return {
    done,
    total: steps.length,
    currentIndex: states.findIndex((state) => state !== "done"),
    blockedIndex: states.indexOf("blocked"),
  };
}

/** Steps grouped by device, preserving order, for the sectioned layout. */
export interface ChannelDeviceGroup {
  readonly device: ChannelDevice;
  readonly labelKey: TranslationKey;
  readonly steps: readonly ChannelStep[];
  /** 1-based number of the first step in this group. */
  readonly firstNumber: number;
}

export function groupStepsByDevice(steps: readonly ChannelStep[]): readonly ChannelDeviceGroup[] {
  const groups: ChannelDeviceGroup[] = [];
  steps.forEach((step, index) => {
    const last = groups.at(-1);
    if (last && last.device === step.device) {
      groups[groups.length - 1] = { ...last, steps: [...last.steps, step] };
      return;
    }
    groups.push({
      device: step.device,
      labelKey: CHANNEL_DEVICE_LABEL_KEYS[step.device],
      steps: [step],
      firstNumber: index + 1,
    });
  });
  return groups;
}
