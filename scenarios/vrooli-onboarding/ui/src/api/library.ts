import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { HeldCopyService } from "@vrooli/proto-types/data-backup-manager/v1/heldcopy/heldcopy_pb";
import { HouseService, type World } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import {
  LibraryService,
  type App,
  type KeptApp,
  type KindInfo,
  type Lift,
  type ListAppsResponse,
  type PackageProvenance,
  type PackageSourceOffer,
  type PlanChangeResponse,
  type Shelf,
  type Wish,
} from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { LOCAL, ownAnswer } from "./answer";
import { AppListChanged, AppPages } from "./appPages";
import { computersApi } from "./computers";
import { gitSourceApi } from "./gitsource";
import { hostCatalogApi } from "./hostCatalog";
import { jobsApi } from "./jobs";
import { keysApi } from "./keys";
import { liveChangesApi } from "./liveChanges";
import { questionsApi } from "./questions";
import { setupApi } from "./setup";
import { supportApi } from "./support";

/** Largest page the library gives. */
const FULL_PAGE = 500;

export interface AppFilter {
  shelves: Shelf[];
  kind?: string;
  query?: string;
}

export interface AppList {
  apps: App[];
  kinds: KindInfo[];
  unreadable: ListAppsResponse["unreadable"];
  /** Gone, with copies of what was made with them still here. */
  kept: KeptApp[];
  site?: ListAppsResponse["site"];
}

/** Every call of the screens, bound to one computer. */
export function createApi(transport: Transport, target: string) {
  const library = createClient(LibraryService, transport);
  const house = createClient(HouseService, transport);

  const own = ownAnswer(target);

  const page = async (filter: AppFilter, size: number, token = "", options?: CallOptions, refresh = false) =>
    own(await library.listApps(
      { target, shelves: filter.shelves, kind: filter.kind ?? "", query: filter.query ?? "", pageSize: size, pageToken: token, refresh: !token && refresh },
      options,
    ));

  return {
    target,
    computers: computersApi(transport),
    live: liveChangesApi(transport),
    gitSource: gitSourceApi(transport, target),
    hostCatalog: hostCatalogApi(transport, target),
    // The local backup app verifies the same owner's proof at its own boundary.
    backups: createClient(HeldCopyService, transport),
    jobs: jobsApi(transport, target),
    keys: keysApi(transport, target),
    questions: questionsApi(transport),
    setup: setupApi(transport, target),
    support: supportApi(transport),
    overview: async (options?: CallOptions) => own(await library.getOverview({ target }, options)),
    /** The same of the computer this product runs on, wherever we are. */
    overviewHere: async (options?: CallOptions) => ownAnswer(LOCAL)(await library.getOverview({ target: LOCAL }, options)),
    page,
    /** The whole list of what is set up here. Only for shelves a person filled. */
    async all(filter: AppFilter, options?: CallOptions): Promise<AppList> {
      const pages = new AppPages(FULL_PAGE);
      let token = "";
      // Same 64-page bound as the CLI and Portal. Never follow unbounded new cursors.
      for (let count = 0; count < 64; count++) {
        const answer = await page(filter, FULL_PAGE, token, options);
        pages.add(answer);
        token = answer.nextPageToken;
        if (!token && pages.first) {
          const { kinds, site, keptApps, unreadable } = pages.first;
          return { apps: pages.apps, kinds, site, kept: keptApps, unreadable };
        }
      }
      throw new AppListChanged();
    },
    app: async (appId: string, options?: CallOptions) => own(await library.getApp({ target, appId }, options)),
    parts: async (options?: CallOptions) => own(await library.listParts({ target }, options)),
    awaitChange: async (revision: string, waitSeconds: number, options?: CallOptions) =>
      own(await library.awaitChange({ target, revision, waitSeconds }, options)),
    open: async (appId: string) => own(await library.openApp({ target, appId })),
    /** The published shared workspace of an app on the selected other computer. Never local. */
    openShared: async (appId: string) => {
      if (target === LOCAL) throw new Error("A shared workspace needs another computer.");
      return own(await library.openApp({ target, appId, sharedDataset: true }));
    },
    /** An app of this computer, also while another computer is looked at. */
    openHere: async (appId: string) => ownAnswer(LOCAL)(await library.openApp({ target: LOCAL, appId })),
    plan: async (wishes: Wish[], options?: CallOptions) => own(await library.planChange({ target, wishes }, options)),
    /** Replan the exact wishes behind a short-lived opaque review handle, optionally allowing a lift. */
    planReview: async (reviewHandle: string, lifts: Lift[] = [], options?: CallOptions) => own(await library.planChange({ target, reviewHandle, lifts }, options)),
    apply: async (plan: PlanChangeResponse, idempotencyKey: string) =>
      own(await library.applyChange({ target, planId: plan.planId, planDigest: plan.planDigest, idempotencyKey })),
    change: async (changeId: string, options?: CallOptions) => own(await library.getChange({ target, changeId }, options)),
    past: async (pageSize: number, pageToken: string, options?: CallOptions) => own(await library.listChanges({ target, pageSize, pageToken }, options)),
    /** Verify one local package or HTTPS link. The location is never part of the answer. */
    inspectSource: async (appId: string, location: string, options?: CallOptions): Promise<PackageSourceOffer> =>
      own(await library.inspectPackageSource({ target, appId, location }, options)).offer ?? (() => { throw new Error("The package source answered with no details."); })(),
    provenance: async (appId: string, options?: CallOptions): Promise<PackageProvenance> =>
      own(await library.getPackageProvenance({ target, appId }, options)).provenance ?? (() => { throw new Error("The package source answered with no provenance."); })(),
    house: async (options?: CallOptions) => own(await house.getHouse({ target }, options)),
    setWorld: async (world: World, onlyTry: boolean) => own(await house.setWorld({ target, world, onlyTry })),
  };
}

export type Api = ReturnType<typeof createApi>;
