/**
 * Banner model — re-exported from the library.
 *
 * The vocabulary, arbitration, damping, and presentation all live in
 * `react-component-library:Banner` now. What stays here is the part that is
 * genuinely this app's: the priority ladder below, which encodes web-console's
 * own judgement about what outranks what.
 *
 * Importing through this module rather than reaching for the package directly
 * keeps the version decision in one file — a later upgrade is edited here, not
 * across eleven descriptor call sites.
 */
export type {
  BannerAction,
  BannerDescriptor,
  BannerTone,
  MaybeBanner,
} from "@vrooli/react-component-library/Banner";

/**
 * Priority ladder. Bands, highest first:
 *
 *   90+  blocking and actionable — the app cannot do its job
 *   50…70 recoverable with data at risk — something of yours is retained
 *   20…45 transient progress — work is in flight and can be abandoned
 *   0…19  informational — nothing is wrong, nothing is at risk
 *
 * Keep new entries inside a band rather than inventing values between them;
 * the band is the design decision, the number is just an ordering.
 */
export const BANNER_PRIORITY = {
  // A file notification is an explicit operator request. Keep its recovery
  // action visible even while unrelated background notices are present.
  fileLinkFailure: 91,
  connectionLost: 90,
  // Approvals waiting on a human are actionable and about work outside this
  // tab (a release, a run, a remediation). They sit just under a lost
  // connection — the app still works, but something elsewhere is blocked on
  // the operator — and above crash recovery, which is about this app's own
  // sessions. Raised only when pendingCount > 0.
  approvalsPending: 70,
  crashRecovery: 65,
  voiceRejection: 60,
  createError: 55,
  // A close the server refused. Sits just under createError: both are a direct
  // answer to something the operator just pressed, and only one can be current.
  closeError: 54,
  actionFailure: 53,
  roleActionFailure: 52,
  summarizeError: 50,
  voiceError: 45,
  voiceStaleMic: 42,
  sessionRecovery: 35,
  voiceFallback: 30,
  voiceTranscribing: 25,
  ttsSpeaking: 22,
  enableAudio: 20,
  // Informational: an optional side-feature is down. It sat at 70
  // — above `crashRecovery` — which said a degraded speech backend
  // outranked "sessions of yours survived a crash". Nothing of the
  // reader's is at risk here, and it is now raised only once they
  // have asked for audio, so it belongs at the top of the
  // informational band rather than in the at-risk one.
  audioUnavailable: 19,
  trackingDegraded: 10,
} as const;

export type BannerPriority = (typeof BANNER_PRIORITY)[keyof typeof BANNER_PRIORITY];
