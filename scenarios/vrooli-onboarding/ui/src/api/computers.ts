import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { ComputersService, MovingService, type JoinInvitation, type JoinUse, type Level, type PlanBringResponse, type PlanMoveResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import type { Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

/** All computers of a person. It is about the whole set, so no call is bound to the computer we are on. */
export function computersApi(transport: Transport) {
  const computers = createClient(ComputersService, transport);
  const moving = createClient(MovingService, transport);
  return {
    list: (options?: CallOptions) => computers.listComputers({}, options),
    invite: (target = "unix") => computers.createInvite({ target }),
    reviewJoin: (invitation: JoinInvitation) => computers.reviewJoin({ invitation }),
    startJoin: (invitation: JoinInvitation) => computers.startJoin({ invitation }),
    getJoin: (joinId: string, options?: CallOptions) => computers.getJoin({ joinId }, options),
    cancelJoin: async (joinId: string) => { await computers.cancelJoin({ joinId }); },
    knocks: async (options?: CallOptions) => (await computers.listKnocks({}, options)).knocks,
    answer: (id: string, yes: boolean, level?: Level) => computers.answerKnock({ id, yes, level }),
    waiting: async (target: string, options?: CallOptions) => (await computers.listWaiting({ target }, options)).waiting,
    /** Done when that computer wakes, in the order they were asked. */
    queue: async (target: string, wishes: Wish[], idempotencyKey: string) => (await computers.queueChange({ target, wishes, idempotencyKey })).waiting,
    cancel: async (id: string) => { await computers.cancelWaiting({ id }); },
    /** What of another computer's apps would come to this one. */
    planBring: (from: string, options?: CallOptions) => computers.planBring({ from }, options),
    /** Keys of the old computer in a file that only these words open. Asked as the person at this window. */
    packKeys: async (target: string, keys: string[], words: string) => (await moving.packKeys({ target, keys, words })).file,
    startBring: async ({ planId, planDigest }: PlanBringResponse, idempotencyKey: string, keys?: { keysFile: Uint8Array; words: string }) => (await computers.startBring({ planId, planDigest, idempotencyKey, ...keys })).bringId,
    bring: (options?: CallOptions) => computers.getBring({}, options),
    holdBring: async (bringId: string, stopped: boolean) => { await (stopped ? computers.stopBring({ bringId }) : computers.continueBring({ bringId })); },
    planMove: (appId: string, from: string, to: string, options?: CallOptions) => computers.planMove({ appId, from, to }, options),
    startMove: async ({ planId, planDigest }: PlanMoveResponse, idempotencyKey: string) => (await computers.startMove({ planId, planDigest, idempotencyKey })).moveId,
    move: (moveId: string, options?: CallOptions) => computers.getMove({ moveId }, options),
    /** With its name this is the yes that deletes it. Without a name it only asks how far that is. */
    giveBack: (target: string, confirmName = "", options?: CallOptions) => computers.giveBack({ target, confirmName }, options),
    nearby: async (options?: CallOptions) => (await computers.listNearby({}, options)).nearby,
    askToJoin: (nearbyId: string, use: JoinUse) => computers.askToJoin({ nearbyId, use }),
    ask: (askId: string, options?: CallOptions) => computers.getAsk({ askId }, options),
    askForMore: async (target: string, level: Level) => (await computers.askForMore({ target, level })).askId,
    /** Limits what is done there from here, or lifts such a limit, at once. */
    setLevel: async (target: string, level: Level) => { await computers.setLevel({ target, level }); },
    restart: async (target: string, confirmName: string) => { await computers.restartComputer({ target, confirmName }); },
    forget: async (target: string, confirmName: string) => { await computers.forgetComputer({ target, confirmName }); },
  };
}
