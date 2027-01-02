import type { ComponentType } from "react";

import type { ChannelDevice, ChannelIllustrationId } from "./steps";
import {
  CodeReceivedIllustration,
  ForwardingCodeIllustration,
  ForwardingIllustration,
  FullDiskAccessIllustration,
  KdeConnectPairIllustration,
  MacSignedInIllustration,
  ShortcutsAutomationIllustration,
  ShortcutsWebhookIllustration,
  SmsAccessIllustration,
  type NodeKind,
} from "./illustrations";

/**
 * The two lookups the setup surface needs from the illustration module: which
 * drawing belongs to a step, and which glyph belongs to a device in the hero.
 *
 * They live apart from the drawings themselves so `illustrations.tsx` exports
 * components only — that keeps fast refresh working while someone is iterating
 * on the art.
 */

/** Illustration registry — the step model names one, this resolves it. */
export const STEP_ILLUSTRATIONS: Readonly<Record<ChannelIllustrationId, ComponentType>> = {
  mac_signed_in: MacSignedInIllustration,
  full_disk_access: FullDiskAccessIllustration,
  forwarding: ForwardingIllustration,
  forwarding_code: ForwardingCodeIllustration,
  code_received: CodeReceivedIllustration,
  shortcuts_automation: ShortcutsAutomationIllustration,
  shortcuts_webhook: ShortcutsWebhookIllustration,
  kde_connect_pair: KdeConnectPairIllustration,
  sms_access: SmsAccessIllustration,
};

/** Hero node glyph per device. The hero appends the app node itself. */
export const HERO_DEVICE_KINDS: Readonly<Record<ChannelDevice, NodeKind>> = {
  mac: "mac",
  iphone: "phone",
  android: "android",
  computer: "computer",
};
