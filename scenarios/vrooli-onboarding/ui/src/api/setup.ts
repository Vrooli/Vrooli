import { fromJson } from "@bufbuild/protobuf";
import { ValueSchema } from "@bufbuild/protobuf/wkt";
import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { WorkBackupService } from "@vrooli/proto-types/vrooli-onboarding/v1/backup/backup_pb";
import { HostService } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { FullSetupService, ManagedService, ReleaseService } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { SetupService } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { LOCAL, ownAnswer } from "./answer";

/** The one paragraph that describes this computer, what was changed on it, and the ways out. */
export function setupApi(transport: Transport, target: string) {
  const setup = createClient(SetupService, transport);
  const workBackup = createClient(WorkBackupService, transport);
  const host = createClient(HostService, transport);
  const managed = createClient(ManagedService, transport);
  const fullSetup = createClient(FullSetupService, transport);
  const releases = createClient(ReleaseService, transport);
  const own = ownAnswer(target);
  return {
    get: async (options?: CallOptions) => own(await setup.getSetup({ target }, options)),
    wants: async (options?: CallOptions, refresh = false) => own(await setup.listWants({ target, refresh }, options)),
    /** One plan for what a person wants and the rules they changed. The same kind of yes as any other plan. */
    plan: async (wants: string[], rules: Record<string, string>, options?: CallOptions) => own(await setup.planSetup({ target, setup: { wants, rules } }, options)),
    take: async (options?: CallOptions) => own(await setup.exportSetup({ target }, options)),
    recovery: async (options?: CallOptions) => own(await setup.getRecovery({ target }, options)),
    /** The keys, locked with the window's words, in this answer only. Nothing keeps it. */
    makeSheet: async (words: string) => own(await setup.makeRecoverySheet({ target, words })),
    practise: async () => (await setup.startPracticeRestore({ target })).started,
    workBackup: async (options?: CallOptions) => own(await workBackup.getWorkBackup({ target }, options)),
    planWorkBackup: async (destinationId: string, options?: CallOptions) => own(await workBackup.planWorkBackup({ target, destinationId }, options)),
    startWorkBackup: async (destinationId: string, planDigest: string, idempotencyKey: string) =>
      own(await workBackup.startWorkBackup({ target, destinationId, planDigest, idempotencyKey })),
    workBackupRun: async (runId: string, options?: CallOptions) => own(await workBackup.getWorkBackupRun({ target, runId }, options)),
    /** Freshness and what Data Backup Manager verified for this app-data place. Never a live restore. */
    workBackupCheck: async (destinationId: string, options?: CallOptions) => own(await workBackup.getWorkBackupCheck({ target, destinationId }, options)),
    /** Ask for Data Backup Manager's scratch-only practice restore for the saved copy. Same key, same check. */
    startWorkBackupCheck: async (destinationId: string, planDigest: string, idempotencyKey: string) =>
      own(await workBackup.startWorkBackupCheck({ target, destinationId, planDigest, idempotencyKey })),
    leaving: async (options?: CallOptions) => own(await setup.getLeaving({ target }, options)),
    planLeaving: async (scope: string, keepData: boolean, options?: CallOptions) => own(await setup.planLeaving({ target, scope, keepData }, options)),
    confirmLeaving: async (planId: string, reviewVersion: string, confirmName: string, keepData: boolean) => own(await setup.confirmLeaving({ target, planId, reviewVersion, confirmName, keepData })),
    /** Separately approved irreversible removal of one reviewed frozen plan. Confirmation alone never authorizes this. */
    executeLeaving: async (planId: string, reviewVersion: string, confirmName: string, keepData: boolean, scope: string, approveIrreversible: boolean) => own(await setup.executeLeaving({ target, planId, reviewVersion, confirmName, keepData, scope, approveIrreversible })),
    /** Read-only independent observation of one frozen plan. */
    verifyLeaving: async (planId: string, reviewVersion: string, keepData: boolean, scope: string) => own(await setup.verifyLeaving({ target, planId, reviewVersion, keepData, scope })),
    /** The changes to the computer itself that Vrooli knows how to make. */
    guards: async (options?: CallOptions) => own(await host.listHostRequirements({ target }, options)).safeguards,
    setGuard: async (name: string, key: string, value: string | number | boolean) => { await host.patchHostSafeguardConfig({ target, safeguardName: name, configKey: key, value: fromJson(ValueSchema, value) }); },
    /** The optional Windows connection for this account. It is fixed to the minimal setup. */
    managed: async (options?: CallOptions) => own(await managed.getManagedRuntime({ target }, options)),
    reviewManaged: async (version: string, repair: boolean, sourceId: string, options?: CallOptions) =>
      own(await managed.reviewManagedRuntime({ target, version, repair, sourceId }, options)),
    confirmManaged: async (version: string, repair: boolean, sourceId: string, reviewSha256: string) =>
      own(await managed.confirmManagedRuntime({ target, version, repair, sourceId, reviewSha256 })),
    reviewManagedRollback: async (options?: CallOptions) => own(await managed.reviewManagedRollback({ target }, options)),
    confirmManagedRollback: async (currentManifestSha256: string, previousManifestSha256: string, reviewSha256: string) =>
      own(await managed.confirmManagedRollback({ target, currentManifestSha256, previousManifestSha256, reviewSha256 })),
    /** Review removing only the verified managed runtime and its receipt; app data stays. */
    reviewManagedRemoval: async (options?: CallOptions) => own(await managed.reviewManagedRemoval({ target }, options)),
    /** Separately approved irreversible removal of the reviewed managed runtime. */
    confirmManagedRemoval: async (reviewSha256: string, approveIrreversible: boolean) =>
      own(await managed.confirmManagedRemoval({ target, reviewSha256, approveIrreversible })),
    /** Optional per-account desktop availability, always on the computer running this page. */
    companionChoice: async (options?: CallOptions) => ownAnswer(LOCAL)(await managed.getCompanionChoice({ target: LOCAL }, options)),
    reviewCompanionChoice: async (available: boolean, options?: CallOptions) =>
      ownAnswer(LOCAL)(await managed.reviewCompanionChoice({ target: LOCAL, available }, options)),
    confirmCompanionChoice: async (available: boolean, reviewSha256: string) =>
      ownAnswer(LOCAL)(await managed.confirmCompanionChoice({ target: LOCAL, available, reviewSha256 })),
    /** Explicit human-initiated metadata check shared by both managed and full setup. */
    checkRelease: async (sourceId: string, profile: string, version: string, options?: CallOptions) =>
      own(await releases.checkRelease({ target, sourceId, profile, version }, options)),
    /** The optional full local or developer installation for this account. */
    fullSetup: async (options?: CallOptions) => own(await fullSetup.getFullSetup({ target }, options)),
    reviewFullSetup: async (input: { sourceId: string; version: string; revision?: string; publisher?: string; profile: string; noResources: boolean; runSetup: boolean }, options?: CallOptions) =>
      own(await fullSetup.reviewFullSetup({ target, sourceId: input.sourceId, version: input.version, revision: input.revision ?? "", publisher: input.publisher ?? "", profile: input.profile, noResources: input.noResources, runSetup: input.runSetup }, options)),
    confirmFullSetup: async (input: { sourceId: string; version: string; revision?: string; publisher?: string; profile: string; noResources: boolean; runSetup: boolean; reviewSha256: string }) =>
      own(await fullSetup.confirmFullSetup({ target, sourceId: input.sourceId, version: input.version, revision: input.revision ?? "", publisher: input.publisher ?? "", profile: input.profile, noResources: input.noResources, runSetup: input.runSetup, reviewSha256: input.reviewSha256 })),
    verifyFullSetup: async (options?: CallOptions) => own(await fullSetup.verifyFullSetup({ target }, options)),
    /** Review moving a ready full copy to one newly chosen release. */
    reviewFullSetupUpgrade: async (input: { sourceId: string; version: string; revision?: string; publisher?: string; profile: string; noResources: boolean; runSetup: boolean }, options?: CallOptions) =>
      own(await fullSetup.reviewFullSetupUpgrade({ target, sourceId: input.sourceId, version: input.version, revision: input.revision ?? "", publisher: input.publisher ?? "", profile: input.profile, noResources: input.noResources, runSetup: input.runSetup }, options)),
    confirmFullSetupUpgrade: async (input: { sourceId: string; version: string; revision?: string; publisher?: string; profile: string; noResources: boolean; runSetup: boolean; reviewSha256: string }) =>
      own(await fullSetup.confirmFullSetupUpgrade({ target, sourceId: input.sourceId, version: input.version, revision: input.revision ?? "", publisher: input.publisher ?? "", profile: input.profile, noResources: input.noResources, runSetup: input.runSetup, reviewSha256: input.reviewSha256 })),
    /** Review restoring only the kept full copy; no release or source choice is sent. */
    reviewFullSetupRollback: async (options?: CallOptions) => own(await fullSetup.reviewFullSetupRollback({ target }, options)),
    confirmFullSetupRollback: async (reviewSha256: string) => own(await fullSetup.confirmFullSetupRollback({ target, reviewSha256 })),
  };
}
