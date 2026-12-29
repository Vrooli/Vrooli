import { fromJson } from "@bufbuild/protobuf";
import { ValueSchema } from "@bufbuild/protobuf/wkt";
import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { HostService } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { SetupService } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { ownAnswer } from "./answer";

/** The one paragraph that describes this computer, what was changed on it, and the ways out. */
export function setupApi(transport: Transport, target: string) {
  const setup = createClient(SetupService, transport);
  const host = createClient(HostService, transport);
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
    leaving: async (options?: CallOptions) => own(await setup.getLeaving({ target }, options)),
    planLeaving: async (scope: string, keepData: boolean, options?: CallOptions) => own(await setup.planLeaving({ target, scope, keepData }, options)),
    confirmLeaving: async (planId: string, reviewVersion: string, confirmName: string, keepData: boolean) => own(await setup.confirmLeaving({ target, planId, reviewVersion, confirmName, keepData })),
    /** The changes to the computer itself that Vrooli knows how to make. */
    guards: async (options?: CallOptions) => own(await host.listHostRequirements({ target }, options)).safeguards,
    setGuard: async (name: string, key: string, value: string | number | boolean) => { await host.patchHostSafeguardConfig({ target, safeguardName: name, configKey: key, value: fromJson(ValueSchema, value) }); },
  };
}
